// 入库：限额周期归并与同步上下文。
package usagestats

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/usage"
)

// fileState 是一个会话文件的解析状态，随读取进度存在 files.state 里（JSON）。
type fileState struct {
	Agent *string `json:"agent,omitempty"`
}

type cycleEntry struct {
	resets  int64
	maxUsed float64
}

// CycleIndex 把读数归到限额周期，周期以首次见到的 resets_at 为键。
//
// 两种情况下 resets_at 不同仍属同一周期：响应之间 1–2 秒的抖动；used_percent 还是 0 时
// 窗口尚未锚定，resets_at 随每次请求向后滚动。后者一旦出现非零读数就以当时的值定键。
type CycleIndex struct {
	db    *DB
	known map[[2]string][]*cycleEntry
}

func newCycleIndex(db *DB) (*CycleIndex, error) {
	rows, err := db.Query("SELECT source, limit_id, resets_at, MAX(used_percent) used FROM readings GROUP BY 1, 2, 3")
	if err != nil {
		return nil, err
	}
	idx := &CycleIndex{db: db, known: map[[2]string][]*cycleEntry{}}
	for _, r := range rows {
		k := [2]string{r.Str("source"), r.Str("limit_id")}
		idx.known[k] = append(idx.known[k], &cycleEntry{resets: r.Int("resets_at"), maxUsed: r.Float("used")})
	}
	return idx, nil
}

// Canonical 返回读数所属周期的键（resets_at），必要时把未锚定周期的键改写到新值。
func (c *CycleIndex) Canonical(source, limitID string, window int64, resets int64, used float64) (int64, error) {
	k := [2]string{source, limitID}
	for _, e := range c.known[k] {
		if abs64(e.resets-resets) <= resetsJitterSeconds {
			e.maxUsed = math.Max(e.maxUsed, used)
			return e.resets, nil
		}
	}
	for _, e := range c.known[k] {
		if e.maxUsed == 0 && abs64(e.resets-resets) < window*60-resetsJitterSeconds {
			if used > 0 || resets > e.resets {
				for _, q := range []string{
					"UPDATE readings SET resets_at=? WHERE source=? AND limit_id=? AND resets_at=?",
					"UPDATE events SET cycle_resets=? WHERE source=? AND limit_id=? AND cycle_resets=?",
				} {
					if _, err := c.db.Exec(q, resets, source, limitID, e.resets); err != nil {
						return 0, err
					}
				}
				e.resets = resets
			}
			e.maxUsed = used
			return e.resets, nil
		}
	}
	c.known[k] = append(c.known[k], &cycleEntry{resets: resets, maxUsed: used})
	return resets, nil
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

type accountRow struct {
	ts        float64
	account   string
	accountID string
	target    bool
}

// Context 是一次运行的同步上下文：数据库、参数、警告与跨来源共享的状态。
type Context struct {
	DB       *DB
	Args     *Args
	Warnings []string
	Cycles   *CycleIndex
	books    map[string]*PriceBook
	// 本次运行已尝试过对齐的价格表来源 → 是否刷新成功：同一次运行里不再抓第二次（见 ensurePrices）
	priceAttempts map[string]bool
	localSynced   bool
	// 各工具本轮会话日志扫描结果缓存（按工具只扫一次，多账号复用）
	toolSync        map[string]*toolSyncStats
	sessionAccounts map[string][]accountRow
	claudeAdded     map[string]int
	claudeDeferred  []*Event
	attrib          map[string]*toolAttribution
	// 单次双向同步握手期间的本机账号映射缓存，导入远端新行或握手结束时失效
	syncAccounts       []syncAccount
	syncAccountsCache  bool
	syncAccountsLoaded bool
	// archivedLegacyCutoff 缓存各工具 <tool>-legacy 归档截止时间戳，防止删库重扫时旧无登记会话串入新首号 <tool>-a。
	archivedLegacyLoaded bool
	archivedLegacyCutoff map[string]float64
}

type toolSyncStats struct {
	SyncStats
	added map[string]int
}

func newContext(db *DB, args *Args) (*Context, error) {
	cycles, err := newCycleIndex(db)
	if err != nil {
		return nil, err
	}
	return &Context{
		DB:            db,
		Args:          args,
		Cycles:        cycles,
		books:         map[string]*PriceBook{},
		priceAttempts: map[string]bool{},
		toolSync:      map[string]*toolSyncStats{},
		claudeAdded:   map[string]int{},
		attrib:        map[string]*toolAttribution{},
	}, nil
}

func (ctx *Context) warn(msg string) { ctx.Warnings = append(ctx.Warnings, msg) }

func (ctx *Context) warnings() []string {
	if ctx.Warnings == nil {
		return []string{}
	}
	return ctx.Warnings
}

// Book 按价格表来源缓存：共用价格表的来源拿到同一本。
func (ctx *Context) Book(src Source, reload bool) (*PriceBook, error) {
	owner := priceOwner(src)
	if book, ok := ctx.books[owner.Name()]; ok && !reload {
		return book, nil
	}
	book, err := newPriceBook(ctx.DB, owner)
	if err != nil {
		return nil, err
	}
	ctx.books[owner.Name()] = book
	return book, nil
}

var testHookAddEvent func(ev *Event) error

// AddEvent 写入一次请求；后到的记录只在 output 计数更完整时覆盖计数，模型与速度档修正时也重算金额，
// 角色与 effort 只补空值。返回是否写入或更新了行。
func (ctx *Context) AddEvent(src Source, ev *Event) (bool, error) {
	if testHookAddEvent != nil {
		if err := testHookAddEvent(ev); err != nil {
			return false, err
		}
	}
	ev.Source = src.Name()
	if ev.Tool == "" {
		ev.Tool = src.Tool()
	}
	if ev.Account == "" {
		ev.Account = src.AccountName()
	}
	n, err := ctx.writeEvents([]*Event{ev}, true)
	return n > 0, err
}

// eventFields 是 events 表除 id 以外的全部列，顺序与 eventValues 一致。
var eventFields = []string{
	"source", "tool", "account", "account_id", "ukey", "ts", "file", "model", "tier",
	"fresh_input_tokens", "cached_input_tokens", "cache_write_5m_tokens", "cache_write_1h_tokens",
	"output_tokens", "reasoning_tokens", "auto_approved", "limit_id", "cycle_resets", "cost",
	"price_id", "agent", "effort", "origin", "seq",
}

var eventColumns = strings.Join(eventFields, ", ")

// eventUpsert：同一消息再次写入时的合并规则。真改了行（输出更完整、修正模型或 Codex 速度档、补上角色或 effort）才换序号，同步时这一行再传一遍；
// 一行只由它的出处、记在它的账号下改：本机日志与同步来的同一消息互不覆盖，已记在别的账号下的消息不再记（各账号之间只计一次）。
var eventUpsert = func() string {
	const more = "excluded.output_tokens > events.output_tokens"
	const newer = "(excluded.origin IS NULL OR excluded.seq > events.seq)"
	const modelChanged = "excluded.model IS NOT NULL AND events.model IS NOT excluded.model AND " + newer
	const tierChanged = "events.tool = 'codex' AND excluded.tier IS NOT events.tier AND excluded.output_tokens = events.output_tokens AND " + newer
	const reprice = more + " OR (" + modelChanged + ") OR (" + tierChanged + ")"
	var sets []string
	for _, f := range []string{"output_tokens", "reasoning_tokens"} {
		sets = append(sets, f+"=CASE WHEN "+more+" THEN excluded."+f+" ELSE events."+f+" END")
	}
	sets = append(sets, "model=CASE WHEN "+modelChanged+" THEN excluded.model ELSE events.model END")
	for _, f := range []string{"tier", "limit_id", "cost", "price_id"} {
		sets = append(sets, f+"=CASE WHEN "+reprice+" THEN excluded."+f+" ELSE events."+f+" END")
	}
	return " ON CONFLICT (ukey) DO UPDATE SET " + strings.Join(sets, ", ") +
		", agent=COALESCE(events.agent, excluded.agent), effort=COALESCE(events.effort, excluded.effort), seq=excluded.seq " +
		"WHERE (" + reprice + " OR (events.agent IS NULL AND excluded.agent IS NOT NULL) " +
		"OR (events.effort IS NULL AND excluded.effort IS NOT NULL)) AND events.origin IS excluded.origin AND events.source = excluded.source"
}()

func eventValues(args []any, ev *Event, boxed map[string]any) []any {
	text := func(s *string) any {
		if s == nil {
			return nil
		}
		v, ok := boxed[*s]
		if !ok {
			v = *s
			boxed[*s] = v
		}
		return v
	}
	var acctID *string
	if ev.AccountID != "" {
		acctID = &ev.AccountID
	}
	return append(args,
		text(&ev.Source), text(&ev.Tool), text(&ev.Account), text(acctID), ev.Ukey, ev.Ts,
		text(&ev.File), text(ev.Model), text(&ev.Tier),
		ev.FreshInputTokens, ev.CachedInputTokens, ev.CacheWrite5mTokens, ev.CacheWrite1hTokens,
		ev.OutputTokens, ev.ReasoningTokens, boolToInt(ev.AutoApproved),
		text(ev.LimitID), nullableInt(ev.CycleResets), nullable(ev.Cost), nullableInt(ev.PriceID),
		text(ev.Agent), text(ev.Effort), text(ev.Origin), ev.Seq,
	)
}

func fillEventToolAccount(ev *Event) {
	if ev.Tool != "" && ev.Account != "" {
		return
	}
	if isTargetSource(ev.Source) {
		if ev.Tool == "" {
			if rest, ok := strings.CutPrefix(ev.Source, targetSource+":"); ok && rest != "" {
				ev.Tool = rest
			} else {
				ev.Tool = acctlog.ToolClaude
			}
		}
		if ev.Account == "" {
			ev.Account = targetSource
		}
		return
	}
	tool, acct, ok := parseSourceKey(ev.Source)
	if ok {
		if ev.Tool == "" {
			ev.Tool = tool
		}
		if ev.Account == "" {
			ev.Account = acct
		}
		return
	}
	if ev.Tool == "" {
		ev.Tool = acctlog.ToolClaude
	}
	if ev.Account == "" {
		ev.Account = ev.Source
	}
}

func (ctx *Context) writeEvents(evs []*Event, merge bool) (int, error) {
	if len(evs) == 0 {
		return 0, nil
	}
	args := make([]any, 0, len(evs)*len(eventFields))
	boxed := map[string]any{}
	for _, ev := range evs {
		fillEventToolAccount(ev)
		ev.Tier = usage.NormalizeTier(ev.Tier)
		book, err := ctx.bookForTool(ev.Tool)
		if err != nil {
			return 0, err
		}
		ev.Cost, ev.PriceID = book.Cost(ev)
		if ev.Origin == nil {
			if ev.Seq, err = ctx.DB.nextSeq(); err != nil {
				return 0, err
			}
		}
		args = eventValues(args, ev, boxed)
	}
	row := "(" + placeholders(len(eventFields)) + ")"
	q := "INSERT INTO events (" + eventColumns + ") VALUES " + strings.TrimSuffix(strings.Repeat(row+", ", len(evs)), ", ")
	if merge {
		q += eventUpsert
	}
	res, err := ctx.DB.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func (ctx *Context) bookForTool(tool string) (*PriceBook, error) {
	return ctx.Book(specForTool(tool).primary, false)
}

// AddReading 写入一条额度读数（默认推断 Claude 整数步长兼容旧测试辅助）；完整字段走 AddReadingFull。
func (ctx *Context) AddReading(source, limitID string, window int64, ts, used float64, resets int64, droppedFrom *float64) (bool, error) {
	tool, acct, ok := parseSourceKey(source)
	if !ok {
		tool, acct = acctlog.ToolClaude, source
	}
	step := 0.0
	if used == math.Trunc(used) {
		step = 1.0
	}
	return ctx.addReading(source, tool, acct, "", limitID, window, ts, used, step, resets, droppedFrom, nil, 0)
}

// AddReadingFull 写入一条显式携带工具、账号 ID 与精度步长的本机额度读数。
func (ctx *Context) AddReadingFull(source, tool, account, accountID, limitID string, window int64, ts, used, step float64, resets int64, droppedFrom *float64) (bool, error) {
	return ctx.addReading(source, tool, account, accountID, limitID, window, ts, used, step, resets, droppedFrom, nil, 0)
}

func (ctx *Context) addReading(source, tool, account, accountID, limitID string, window int64, ts, used, step float64, resets int64, droppedFrom *float64, origin *string, seq int64) (bool, error) {
	resets, err := ctx.Cycles.Canonical(source, limitID, window, resets, used)
	if err != nil {
		return false, err
	}
	if origin == nil {
		if seq, err = ctx.DB.nextSeq(); err != nil {
			return false, err
		}
	}
	res, err := ctx.DB.Exec(
		"INSERT OR IGNORE INTO readings (source, tool, account, account_id, limit_id, window_minutes, ts, used_percent, step, resets_at, dropped_from, origin, seq) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		source, tool, account, nullableNonEmpty(accountID), limitID, window, ts, used, step, resets, nullable(droppedFrom), nullableStr(origin), seq)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ingestFunc 从 offset 起读一个文件，返回新 offset 与新增条数；state 可就地更新。
type ingestFunc func(ctx *Context, path, name string, offset int64, state *fileState) (int64, int, error)

// SyncFiles 增量读取各文件，进度与状态写回 files 表；finish 在全部文件读完、提交之前调用。
// 请求、读数、读取进度与 finish 的写入在同一事务里：中途出错整轮回滚，下次从上次的进度重读。
func (ctx *Context) SyncFiles(src Source, paths []string, nameOf func(string) string, ingest ingestFunc, finish func(*Context) error) (SyncStats, error) {
	var stats SyncStats
	err := ctx.DB.Tx(func() error { return ctx.syncFiles(src, paths, nameOf, ingest, finish, &stats) })
	return stats, err
}

func (ctx *Context) syncFiles(src Source, paths []string, nameOf func(string) string, ingest ingestFunc, finish func(*Context) error, stats *SyncStats) error {
	rows, err := ctx.DB.Query("SELECT * FROM files WHERE source=?", src.Name())
	if err != nil {
		return err
	}
	states := map[string]Row{}
	for _, r := range rows {
		states[r.Str("name")] = r
	}
	for _, path := range paths {
		stats.FilesScanned++
		name := nameOf(path)
		info, err := os.Stat(path)
		if err != nil {
			continue // 会话可能在扫描期间被归档或清理，下次同步补上
		}
		size := info.Size()
		var offset int64
		state := &fileState{}
		if row, ok := states[name]; ok {
			offset = row.Int("offset")
			if s := row.Str("state"); s != "" {
				if err := json.Unmarshal([]byte(s), state); err != nil {
					return err
				}
			}
		}
		if size == offset {
			continue
		}
		if size < offset { // 文件被重写，从头再读；唯一键保证不重复计数
			offset, state = 0, &fileState{}
		}
		stats.FilesRead++
		offset, n, err := ingest(ctx, path, name, offset, state)
		if err != nil {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				continue
			}
			return err
		}
		stats.EventsAdded += n
		encoded, err := json.Marshal(state)
		if err != nil {
			return err
		}
		if _, err := ctx.DB.Exec("INSERT OR REPLACE INTO files VALUES (?, ?, ?, ?)", src.Name(), name, offset, string(encoded)); err != nil {
			return err
		}
	}
	if finish != nil {
		return finish(ctx)
	}
	return nil
}

func eventFromRow(r Row) *Event {
	return &Event{
		Source: r.Str("source"), Tool: r.Str("tool"), Account: r.Str("account"), AccountID: r.Str("account_id"),
		Ukey: r.Str("ukey"), Ts: r.Float("ts"), File: r.Str("file"), Model: r.StrP("model"),
		Tier: r.Str("tier"), FreshInputTokens: r.Int("fresh_input_tokens"),
		CachedInputTokens: r.Int("cached_input_tokens"), CacheWrite5mTokens: r.Int("cache_write_5m_tokens"),
		CacheWrite1hTokens: r.Int("cache_write_1h_tokens"), OutputTokens: r.Int("output_tokens"),
		ReasoningTokens: r.Int("reasoning_tokens"), AutoApproved: r.Int("auto_approved") != 0,
		LimitID: r.StrP("limit_id"), CycleResets: r.IntP("cycle_resets"), Cost: r.FloatP("cost"),
		PriceID: r.IntP("price_id"), Agent: r.StrP("agent"), Effort: r.StrP("effort"),
		Origin: r.StrP("origin"), Seq: r.Int("seq"),
	}
}

// RepriceMissing 只给缺价的请求补算金额。
func (ctx *Context) RepriceMissing(src Source) error {
	reload := !priceOwner(src).BuiltInPricing()
	book, err := ctx.Book(src, reload)
	if err != nil {
		return err
	}
	type repriceUpdate struct {
		id      int64
		cost    float64
		priceID *int64
	}
	const q = `SELECT id, tool, account_id, ts, model, tier, auto_approved,
		fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens,
		output_tokens, reasoning_tokens
		FROM events WHERE source=? AND cost IS NULL`
	return ctx.DB.Tx(func() error {
		var updates []repriceUpdate
		ev := Event{Source: src.Name()}
		err := ctx.DB.Each(q, []any{src.Name()}, func(scan func(dest ...any) error) error {
			var (
				id                                              int64
				tool, acctID, model, tier                       sql.NullString
				ts                                              sql.NullFloat64
				autoApproved                                    sql.NullInt64
				fresh, cached, write5m, write1h, out, reasoning sql.NullInt64
			)
			if err := scan(&id, &tool, &acctID, &ts, &model, &tier, &autoApproved,
				&fresh, &cached, &write5m, &write1h, &out, &reasoning); err != nil {
				return err
			}
			ev.Tool = tool.String
			ev.AccountID = acctID.String
			ev.Ts = ts.Float64
			if model.Valid {
				ev.Model = &model.String
			} else {
				ev.Model = nil
			}
			ev.Tier = tier.String
			ev.AutoApproved = autoApproved.Int64 != 0
			ev.FreshInputTokens = fresh.Int64
			ev.CachedInputTokens = cached.Int64
			ev.CacheWrite5mTokens = write5m.Int64
			ev.CacheWrite1hTokens = write1h.Int64
			ev.OutputTokens = out.Int64
			ev.ReasoningTokens = reasoning.Int64
			amount, pid := book.Cost(&ev)
			if amount == nil {
				return nil
			}
			updates = append(updates, repriceUpdate{id: id, cost: *amount, priceID: pid})
			return nil
		})
		if err != nil {
			return err
		}
		for _, u := range updates {
			if _, err := ctx.DB.Exec("UPDATE events SET cost=?, price_id=? WHERE id=?", u.cost, nullableInt(u.priceID), u.id); err != nil {
				return err
			}
		}
		return nil
	})
}
