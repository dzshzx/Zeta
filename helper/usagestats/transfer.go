// 多台机器之间同步用量时传的数据：版本向量、syncVersion = 5 消息格式与导出导入，以及 sync 两端各自的一边（编排在 sync.go）。
//
// 每行（请求或读数）只由它的出处机器产生和修改，所以每个出处就是一条序号单调递增的日志：本机入库的行 origin 为空、
// 带本机序号 seq（请求与读数共用一个序号空间，请求补全时换新序号）；同步来的行保留出处的库编号与出处内序号。
// 版本向量是「出处 → 已见过的最大序号」：本机自己那一项是本机最大序号，其余记在 origins 表里，因去重没写入的行也算见过。
// 发给对端的只有对端向量之后的行，所以两边已有同样数据时什么都不传；删库重建的一端向量为空，自然拿到全量；
// 第三台机器的行经中间一台照样传过去，同一行不会来回传。
//
// 消息：一串帧，每帧是 4 字节大端长度加一段 zstd 压缩的 JSON Lines，长度 0 的帧表示消息结束；没收到结束帧就断开的消息
// 视为不完整，整份不入库。各行（syncVersion = 5）：
//
//	{"t":"hello",…}  首行：格式、版本（5）、库编号、多工具账号映射表 (tool, account, account_id)、版本向量
//	["s", 文本]      字符串表的下一项（编号从 0 起）
//	["e", 工具, 账号, 账号id, 消息id, 时间差ms, 文件, 模型, 档位, 新输入, 读缓存, 5m写缓存, 1h写缓存, 输出, 推理, 自动审批, limit_id, 角色, effort, 出处, 序号差]
//	["r", 工具, 账号, 账号id, limit_id, 窗口分钟, ts, 已用百分比, 精度步长, 重置时刻, 回落前百分比, 出处, 序号差]
//
// 跨机导入时优先按 (tool, account_id) 稳定账号标识映射至接收方本地槽位（支持不同名同号对齐）；
// 若远端某 (tool, account_id) 在本机无对应槽位且与本机同名槽位指向不同账号，则拒绝导入。
// 请求不再按 limit_id 过滤，全量同步（含 Claude fast extra_usage 与三家工具各额度池），金额按收方价格与订阅倍率重算。
package usagestats

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/klauspost/compress/zstd"
)

const (
	syncFormat  = "agent-usage-sync"
	syncVersion = 5
	importBatch = 1000    // 导入时一条语句写入的请求数
	frameSize   = 1 << 20 // 每帧压缩前的字节数：收方收完一帧就能开始入库
)

// syncAccount 是 hello 里声明的一条多工具账号身份映射。
type syncAccount struct {
	Tool      string `json:"tool"`
	Account   string `json:"account"`
	AccountID string `json:"account_id"`
}

type hello struct {
	T        string           `json:"t"`
	Format   string           `json:"format"`
	Version  int              `json:"version"`
	Instance string           `json:"instance"`
	Accounts []syncAccount    `json:"accounts"`
	Vector   map[string]int64 `json:"vector"`
}

// importStats 是一次导入的结果；sync 的输出里每个方向一份。
type importStats struct {
	From          string `json:"from"`         // 发送方的库编号
	Received      int    `json:"received"`     // 收到的请求与读数行数（含已有、没再写的）
	EventsAdded   int    `json:"events_added"` // 新增或补全的请求；已有的、已记在别的账号下的不算
	ReadingsAdded int    `json:"readings_added"`
}

// readJSONFile 把 path 的 JSON 解析进 out；文件不存在时 out 不动、不算错。
func readJSONFile(path string, out any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(data, out)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// writeJSONLine 写一行 JSON：消息的 hello 行、对端回的导入结果。
func writeJSONLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err == nil {
		_, err = w.Write(append(b, '\n'))
	}
	return err
}

// switchAccounts 读 claude-switch 的 accounts.json（账号名 → 账号编号）；没有这个文件时为空。
func switchAccounts(args *Args) (map[string]string, error) {
	out := map[string]string{}
	return out, readJSONFile(filepath.Join(args.SwitchStateDir, "accounts.json"), &out)
}

// localSyncAccounts 汇总本机各工具已知的 (tool, account, account_id) 映射表，供同步握手与跨机槽位对齐。
// 在单次 exchange / servePeer 握手期间复用缓存，避免同一轮握手重复扫表与重读 JSONL 日志。
func localSyncAccounts(ctx *Context) ([]syncAccount, error) {
	if ctx.syncAccountsCache && ctx.syncAccountsLoaded {
		return ctx.syncAccounts, nil
	}
	byKey := map[[2]string]string{}
	set := func(tool, acct, id string) {
		if id == "" || !validToolAccount(tool, acct) {
			return
		}
		byKey[[2]string{tool, acct}] = id
	}
	// 1. 库中已有事件与读数里记下的 account_id（优先级最低）
	rows, err := ctx.DB.Query(`SELECT DISTINCT tool, account, account_id FROM events WHERE account_id IS NOT NULL AND account_id != ''
UNION SELECT DISTINCT tool, account, account_id FROM readings WHERE account_id IS NOT NULL AND account_id != ''`)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		set(r.Str("tool"), r.Str("account"), r.Str("account_id"))
	}
	// 2. 统一会话日志与切换日志（较新记录覆盖旧记录）
	if sessions, _, err := acctlog.ReadSessions(ctx.Args.DataDir, ""); err == nil {
		for _, e := range sessions {
			if !e.Target {
				set(e.EffectiveTool(), e.Account, e.AccountID)
			}
		}
	}
	if switches, _, err := acctlog.ReadSwitches(ctx.Args.DataDir, ""); err == nil {
		for _, e := range switches {
			if !e.Target {
				set(e.Tool, e.Account, e.AccountID)
			}
		}
	}
	// 3. Claude 切号状态表（权威优先）
	claudeAccts, err := switchAccounts(ctx.Args)
	if err != nil {
		return nil, err
	}
	for name, id := range claudeAccts {
		set(acctlog.ToolClaude, name, id)
	}
	out := make([]syncAccount, 0, len(byKey))
	for k, id := range byKey {
		out = append(out, syncAccount{Tool: k[0], Account: k[1], AccountID: id})
	}
	slices.SortFunc(out, func(a, b syncAccount) int {
		if c := cmp.Compare(a.Tool, b.Tool); c != 0 {
			return c
		}
		return cmp.Compare(a.Account, b.Account)
	})
	if ctx.syncAccountsCache {
		ctx.syncAccounts = out
		ctx.syncAccountsLoaded = true
	}
	return out, nil
}

// instanceID 是本库的编号：首次用到时随机生成，删库重建后是新编号。
func (d *DB) instanceID() (string, error) {
	v, err := d.meta("instance")
	if err != nil {
		return "", err
	}
	if v != nil {
		return *v, nil
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	// 不覆盖：两个进程同时给新库编号时，以先写进去的为准
	if _, err := d.Exec("INSERT OR IGNORE INTO meta (key, value) VALUES ('instance', ?)", hex.EncodeToString(b)); err != nil {
		return "", err
	}
	return d.instanceID()
}

// vector 是本库的版本向量：本机最大序号与各外来出处见过的最大序号。
func vector(db *DB) (string, map[string]int64, error) {
	instance, err := db.instanceID()
	if err != nil {
		return "", nil, err
	}
	own, err := db.ownSeq()
	if err != nil {
		return "", nil, err
	}
	vec := map[string]int64{instance: own}
	rows, err := db.Query("SELECT origin, seq FROM origins")
	if err != nil {
		return "", nil, err
	}
	for _, r := range rows {
		vec[r.Str("origin")] = r.Int("seq")
	}
	return instance, vec, nil
}

// syncLocal：本机三家工具会话日志与各账号的读数先入库，发出去的才是最新的用量。一次运行只做一次。
func (ctx *Context) syncLocal() error {
	if ctx.localSynced {
		return nil
	}
	for _, src := range []Source{primary, codexPrimary, agyPrimary} {
		if _, err := src.Sync(ctx); err != nil {
			return err
		}
	}
	for _, name := range sourceNames() {
		if err := sources[name].CollectReadings(ctx); err != nil {
			return err
		}
	}
	ctx.localSynced = true
	ctx.syncAccountsLoaded = false
	return nil
}

// export 把整份写到 w（对端向量为空），另一台用 import 读入。
func runExport(args *Args, w io.Writer) error {
	db, ctx, err := openContext(args, !args.NoSync)
	if err != nil {
		return err
	}
	defer db.Close()
	return writeMessage(ctx, newFrameWriter(w), map[string]int64{}, true)
}

func runImport(args *Args, r io.Reader) (*importStats, error) {
	db, ctx, err := openContext(args, false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	stats, _, err := readMessage(ctx, newFrameReader(r))
	return stats, err
}

// runPeer 是 sync 在对端执行的一边：收发起方的向量，发它缺的行，再收它发来的、本机缺的行，最后回导入结果。
func runPeer(args *Args, r io.Reader, w io.Writer) error {
	db, ctx, err := openContext(args, !args.NoSync)
	if err != nil {
		return err
	}
	defer db.Close()
	return servePeer(ctx, r, w)
}

// servePeer 是 peer 的本体，与发起方的 exchange 一问一答。
func servePeer(ctx *Context, r io.Reader, w io.Writer) error {
	ctx.syncAccountsCache, ctx.syncAccountsLoaded = true, false
	defer func() { ctx.syncAccountsCache, ctx.syncAccountsLoaded = false, false }()
	fr, fw := newFrameReader(r), newFrameWriter(w)
	_, theirs, err := readMessage(ctx, fr)
	if err != nil {
		return err
	}
	if err := writeMessage(ctx, fw, theirs, true); err != nil {
		return err
	}
	stats, _, err := readMessage(ctx, fr)
	if err != nil {
		return err
	}
	if err := writeJSONLine(fw, stats); err != nil {
		return err
	}
	return fw.end()
}

// exchange 是 sync 发起方的一边：先报本机的向量，收对端发来的、本机缺的行，再发对端缺的行，最后收对端的导入结果。
func exchange(ctx *Context, r io.Reader, w io.Writer) (pulled, pushed *importStats, err error) {
	ctx.syncAccountsCache, ctx.syncAccountsLoaded = true, false
	defer func() { ctx.syncAccountsCache, ctx.syncAccountsLoaded = false, false }()
	fr, fw := newFrameReader(r), newFrameWriter(w)
	if err := writeMessage(ctx, fw, nil, false); err != nil {
		return nil, nil, err
	}
	pulled, theirs, err := readMessage(ctx, fr)
	if err != nil {
		return nil, nil, err
	}
	if err := writeMessage(ctx, fw, theirs, true); err != nil {
		return pulled, nil, err
	}
	reply, err := io.ReadAll(fr.message())
	pushed = &importStats{}
	if err != nil || json.Unmarshal(reply, pushed) != nil {
		return pulled, nil, errors.New("对端没有回导入结果")
	}
	return pulled, pushed, nil
}

// writeMessage 写一条消息：hello 与对端向量之后的行；rows 为假时只写 hello（发起方先报向量）。
func writeMessage(ctx *Context, fw *frameWriter, theirs map[string]int64, rows bool) error {
	instance, mine, err := vector(ctx.DB)
	if err != nil {
		return err
	}
	accounts, err := localSyncAccounts(ctx)
	if err != nil {
		return err
	}
	h := hello{T: "hello", Format: syncFormat, Version: syncVersion, Instance: instance, Accounts: accounts, Vector: mine}
	if err := writeJSONLine(fw, h); err != nil {
		return err
	}
	if rows {
		x := &rowWriter{w: fw, strs: map[string]int{}}
		for origin := range mine {
			var o *string
			if origin != instance {
				o = &origin
			}
			if err := x.events(ctx.DB, o, origin, theirs[origin]); err != nil {
				return err
			}
			if err := x.readings(ctx.DB, o, origin, theirs[origin]); err != nil {
				return err
			}
		}
	}
	return fw.end()
}

// rowWriter 拼数组行并维护字符串表；时间差相对上一行请求，序号差相对上一行。
type rowWriter struct {
	w       *frameWriter
	strs    map[string]int
	line    []byte
	prevMs  int64
	prevSeq int64
}

func (x *rowWriter) flushLine() error {
	_, err := x.w.Write(x.line)
	return err
}

// ref 返回字符串在表里的编号，第一次出现时先写一行 ["s", 文本]；nil 为 -1（写成 null）。
func (x *rowWriter) ref(s *string) (int, error) {
	if s == nil {
		return -1, nil
	}
	if i, ok := x.strs[*s]; ok {
		return i, nil
	}
	line := appendJSONString([]byte(`["s",`), *s)
	if _, err := x.w.Write(append(line, "]\n"...)); err != nil {
		return 0, err
	}
	x.strs[*s] = len(x.strs)
	return len(x.strs) - 1, nil
}

func appendRef(b []byte, i int) []byte {
	if i < 0 {
		return append(b, "null"...)
	}
	return strconv.AppendInt(b, int64(i), 10)
}

func appendJSONString(b []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f || c == '"' || c == '\\' {
			enc, _ := json.Marshal(s)
			return append(b, enc...)
		}
	}
	return append(append(append(b, '"'), s...), '"')
}

// events 写出出处 o（nil 为本机）序号大于 from 的全量非目标请求（不再按 limit_id 过滤，5 类正交 token 直传）。
func (x *rowWriter) events(db *DB, o *string, origin string, from int64) error {
	const q = "SELECT source, tool, account, account_id, ukey, ts, file, model, tier, " +
		"fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, " +
		"output_tokens, reasoning_tokens, auto_approved, limit_id, agent, effort, seq " +
		"FROM events WHERE origin IS ? AND seq > ? ORDER BY seq"
	originRef, err := x.ref(&origin)
	if err != nil {
		return err
	}
	refs := make([]int, 9)
	return db.Each(q, []any{nullableStr(o), from}, func(scan func(...any) error) error {
		var ev Event
		var acctID *string
		var autoInt int64
		if err := scan(&ev.Source, &ev.Tool, &ev.Account, &acctID, &ev.Ukey, &ev.Ts, &ev.File, &ev.Model, &ev.Tier,
			&ev.FreshInputTokens, &ev.CachedInputTokens, &ev.CacheWrite5mTokens, &ev.CacheWrite1hTokens,
			&ev.OutputTokens, &ev.ReasoningTokens, &autoInt, &ev.LimitID, &ev.Agent, &ev.Effort, &ev.Seq); err != nil {
			return err
		}
		if isTargetSource(ev.Source) || !validToolAccount(ev.Tool, ev.Account) {
			return nil
		}
		strs := []*string{&ev.Tool, &ev.Account, acctID, &ev.File, ev.Model, &ev.Tier, ev.LimitID, ev.Agent, ev.Effort}
		for i, s := range strs {
			if refs[i], err = x.ref(s); err != nil {
				return err
			}
		}
		ms := int64(math.Round(ev.Ts * 1000))
		b := append(x.line[:0], `["e",`...)
		b = appendRef(b, refs[0])
		b = appendRef(append(b, ','), refs[1])
		b = appendRef(append(b, ','), refs[2])
		b = appendJSONString(append(b, ','), ev.Ukey)
		b = strconv.AppendInt(append(b, ','), ms-x.prevMs, 10)
		for _, r := range refs[3:6] {
			b = appendRef(append(b, ','), r)
		}
		for _, n := range []int64{
			ev.FreshInputTokens, ev.CachedInputTokens, ev.CacheWrite5mTokens, ev.CacheWrite1hTokens,
			ev.OutputTokens, ev.ReasoningTokens, autoInt,
		} {
			b = strconv.AppendInt(append(b, ','), n, 10)
		}
		for _, r := range refs[6:9] {
			b = appendRef(append(b, ','), r)
		}
		b = appendRef(append(b, ','), originRef)
		b = strconv.AppendInt(append(b, ','), ev.Seq-x.prevSeq, 10)
		x.line, x.prevMs, x.prevSeq = append(b, "]\n"...), ms, ev.Seq
		return x.flushLine()
	})
}

// readings 写出出处 o（nil 为本机）序号大于 from 的全量非目标读数（携带 limit_id、window_minutes 与 step）。
func (x *rowWriter) readings(db *DB, o *string, origin string, from int64) error {
	const q = "SELECT source, tool, account, account_id, limit_id, window_minutes, ts, used_percent, step, resets_at, dropped_from, seq " +
		"FROM readings WHERE origin IS ? AND seq > ? ORDER BY seq"
	originRef, err := x.ref(&origin)
	if err != nil {
		return err
	}
	refs := make([]int, 4)
	return db.Each(q, []any{nullableStr(o), from}, func(scan func(...any) error) error {
		var source, tool, acct, limitID string
		var acctID *string
		var windowMins, resets, seq int64
		var ts, used, step float64
		var dropped *float64
		if err := scan(&source, &tool, &acct, &acctID, &limitID, &windowMins, &ts, &used, &step, &resets, &dropped, &seq); err != nil {
			return err
		}
		if isTargetSource(source) || !validToolAccount(tool, acct) {
			return nil
		}
		for i, s := range []*string{&tool, &acct, acctID, &limitID} {
			if refs[i], err = x.ref(s); err != nil {
				return err
			}
		}
		b := append(x.line[:0], `["r",`...)
		for i, r := range refs {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendRef(b, r)
		}
		b = strconv.AppendInt(append(b, ','), windowMins, 10)
		b = strconv.AppendFloat(append(b, ','), ts, 'f', -1, 64)
		b = strconv.AppendFloat(append(b, ','), used, 'f', -1, 64)
		b = strconv.AppendFloat(append(b, ','), step, 'f', -1, 64)
		b = strconv.AppendInt(append(b, ','), resets, 10)
		if b = append(b, ','); dropped == nil {
			b = append(b, "null"...)
		} else {
			b = strconv.AppendFloat(b, *dropped, 'f', -1, 64)
		}
		b = appendRef(append(b, ','), originRef)
		b = strconv.AppendInt(append(b, ','), seq-x.prevSeq, 10)
		x.line, x.prevSeq = append(b, "]\n"...), seq
		return x.flushLine()
	})
}

// accountMapper 负责跨机 (tool, account_id) 到本地槽位名的映射及同名异号冲突校验。
type accountMapper struct {
	ctx          *Context
	localByID    map[[2]string]string
	localByName  map[[2]string]string
	remoteByName map[[2]string]string
}

func newAccountMapper(ctx *Context, ours, theirs []syncAccount) (*accountMapper, error) {
	m := &accountMapper{
		ctx:          ctx,
		localByID:    make(map[[2]string]string, len(ours)),
		localByName:  make(map[[2]string]string, len(ours)),
		remoteByName: make(map[[2]string]string, len(theirs)),
	}
	for _, a := range ours {
		if a.AccountID == "" {
			continue
		}
		m.localByID[[2]string{a.Tool, a.AccountID}] = a.Account
		m.localByName[[2]string{a.Tool, a.Account}] = a.AccountID
	}
	type conflictItem struct{ key, detail string }
	var items []conflictItem
	for _, a := range theirs {
		if a.AccountID == "" {
			continue
		}
		m.remoteByName[[2]string{a.Tool, a.Account}] = a.AccountID
		// 本机已有相同 (tool, account_id) 时可直接对齐至本机槽位，不视为命名冲突。
		if _, ok := m.localByID[[2]string{a.Tool, a.AccountID}]; ok {
			continue
		}
		if myID, ok := m.localByName[[2]string{a.Tool, a.Account}]; ok && myID != a.AccountID {
			key := sourceKey(a.Tool, a.Account)
			items = append(items, conflictItem{
				key:    key,
				detail: fmt.Sprintf("%s: 本机=%s 对端=%s", key, myID, a.AccountID),
			})
		}
	}
	if len(items) > 0 {
		slices.SortFunc(items, func(a, b conflictItem) int { return cmp.Compare(a.key, b.key) })
		conflicts := make([]string, len(items))
		details := make([]string, len(items))
		for i, it := range items {
			conflicts[i], details[i] = it.key, it.detail
		}
		return nil, fmt.Errorf("账号 %s 在两台机器上指向不同的账号标识（%s），没有导入；先在一边改名对齐后重试",
			strings.Join(conflicts, "、"), strings.Join(details, "；"))
	}
	return m, nil
}

func (m *accountMapper) resolve(tool, remoteAcct, rowAcctID string, ts float64) (localAcct, acctID string, err error) {
	acctID = rowAcctID
	if acctID == "" {
		acctID = m.remoteByName[[2]string{tool, remoteAcct}]
	}
	if acctID != "" {
		if mapped, ok := m.localByID[[2]string{tool, acctID}]; ok {
			return mapped, acctID, nil
		}
		cand := remoteAcct
		if cand == tool {
			cand = acctlog.FirstSlot(tool)
		}
		if myID, ok := m.localByName[[2]string{tool, cand}]; ok && myID != acctID {
			return "", "", fmt.Errorf("账号 %s 在两台机器上指向不同的账号标识（本机 %s，对端 %s），没有导入",
				sourceKey(tool, cand), myID, acctID)
		}
		return cand, acctID, nil
	}
	if remoteAcct == tool {
		if m.ctx != nil {
			return m.ctx.defaultAccountFor(tool, ts), "", nil
		}
		return acctlog.FirstSlot(tool), "", nil
	}
	return remoteAcct, acctID, nil
}

// readMessage 读一条消息合并进库，返回导入结果与发送方的版本向量。整条消息在一个事务里，出错或不完整时什么都不写。
func readMessage(ctx *Context, fr *frameReader) (*importStats, map[string]int64, error) {
	br := bufio.NewReaderSize(fr.message(), 1<<16)
	line, err := br.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil, nil, errors.New("收到的内容不完整（连 hello 行都没有）")
	}
	var h hello
	if json.Unmarshal(line, &h) != nil || h.T != "hello" || h.Format != syncFormat {
		return nil, nil, errors.New("收到的不是 agent-usage 的同步数据")
	}
	if h.Version != syncVersion {
		return nil, nil, fmt.Errorf("同步格式版本 %d，本机只认 %d：两边版本不同，先更新到同一版", h.Version, syncVersion)
	}
	own, err := ctx.DB.instanceID()
	if err != nil {
		return nil, nil, err
	}
	if h.Instance == own {
		return nil, nil, fmt.Errorf("两边的库编号相同（%s，库是从另一台拷贝来的），没有导入；在其中一台上执行 "+
			`sqlite3 %s "DELETE FROM meta WHERE key='instance'" 换一个编号后重试`, own, filepath.Join(ctx.Args.DataDir, "usage.db"))
	}
	ours, err := localSyncAccounts(ctx)
	if err != nil {
		return nil, nil, err
	}
	mapper, err := newAccountMapper(ctx, ours, h.Accounts)
	if err != nil {
		return nil, nil, err
	}
	in := &importer{
		ctx:      ctx,
		own:      own,
		mapper:   mapper,
		existing: -1,
		seen:     map[string]int64{},
		accounts: map[string]bool{},
		stats:    &importStats{From: h.Instance},
	}
	if err := ctx.DB.Tx(func() error { return in.lines(br) }); err != nil {
		return nil, nil, err
	}
	if in.stats.EventsAdded > 0 || in.stats.ReadingsAdded > 0 {
		ctx.syncAccountsLoaded = false
	}
	return in.stats, h.Vector, nil
}

type importer struct {
	ctx      *Context
	own      string // 本库编号
	mapper   *accountMapper
	existing int64 // 导入前库里的请求数；第一次写请求时才数，-1 为还没数
	strs     []string
	prevMs   int64
	prevSeq  int64
	accounts map[string]bool // 已核对过的来源名
	events   int             // 已收的请求数
	batch    []*Event
	seen     map[string]int64 // 各出处这条消息里出现过的最大序号，含没写入的
	stats    *importStats
	bulk     map[uint64]struct{}
	later    []*Event
}

// lines 逐行处理 hello 之后的内容，读到结束帧为止。
func (in *importer) lines(br *bufio.Reader) error {
	var cols [][]byte
	for n := 2; ; n++ {
		line, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return fmt.Errorf("第 %d 行太长", n)
		}
		if err != nil && err != io.EOF {
			return fmt.Errorf("收到的内容不完整（%v），整份没有写入", err)
		}
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var rowErr error
			if cols, rowErr = splitArray(line, cols[:0]); rowErr == nil {
				rowErr = in.row(cols)
			}
			if rowErr != nil {
				return fmt.Errorf("第 %d 行: %w", n, rowErr)
			}
		}
		if err == io.EOF {
			return in.finish()
		}
	}
}

// row 处理一个 syncVersion = 5 数组行；类型、列数或列的类型不对时报错。
func (in *importer) row(cols [][]byte) error {
	c := columns{cols: cols, strs: in.strs}
	switch kind := c.text(0); {
	case kind == "s" && len(cols) == 2:
		in.strs = append(in.strs, c.text(1))
		return c.err
	case kind == "e" && len(cols) == 21:
		return in.parseEventRow(&c)
	case kind == "r" && len(cols) == 13:
		return in.parseReadingRow(&c)
	default:
		return fmt.Errorf("不认识的行（类型 %q，%d 列）", kind, len(cols))
	}
}

func (in *importer) parseEventRow(c *columns) error {
	in.stats.Received++
	in.prevMs += c.int(5)
	in.prevSeq += c.int(20)
	acctID := ""
	if p := c.str(3); p != nil {
		acctID = *p
	}
	ev := &Event{
		Tool:               c.strOr(1),
		Account:            c.strOr(2),
		AccountID:          acctID,
		Ukey:               c.text(4),
		Ts:                 float64(in.prevMs) / 1000,
		File:               c.strOr(6),
		Model:              c.str(7),
		Tier:               c.strOr(8),
		FreshInputTokens:   c.int(9),
		CachedInputTokens:  c.int(10),
		CacheWrite5mTokens: c.int(11),
		CacheWrite1hTokens: c.int(12),
		OutputTokens:       c.int(13),
		ReasoningTokens:    c.int(14),
		AutoApproved:       c.int(15) != 0,
		LimitID:            c.str(16),
		Agent:              c.str(17),
		Effort:             c.str(18),
		Origin:             c.ref(19),
		Seq:                in.prevSeq,
	}
	if c.err != nil {
		return c.err
	}
	return in.event(ev)
}

func (in *importer) parseReadingRow(c *columns) error {
	in.stats.Received++
	in.prevSeq += c.int(12)
	tool, acct := c.strOr(1), c.strOr(2)
	acctID := ""
	if p := c.str(3); p != nil {
		acctID = *p
	}
	limitID := c.strOr(4)
	winMins := c.int(5)
	ts, used, step := c.num(6), c.num(7), c.num(8)
	resets := c.int(9)
	var dropped *float64
	if !c.null(10) {
		dropped = floatp(c.num(10))
	}
	origin := c.ref(11)
	if c.err != nil {
		return c.err
	}
	return in.reading(tool, acct, acctID, limitID, winMins, ts, used, step, resets, dropped, origin, in.prevSeq)
}

// accept 核对工具与账号名、按 (tool, account_id) 映射本地槽位并记下出处见过的序号。
func (in *importer) accept(tool, remoteAcct, rowAcctID string, ts float64, origin *string, seq int64) (srcKey, localAcct, acctID string, outOrigin *string, err error) {
	if !validToolAccount(tool, remoteAcct) {
		return "", "", "", nil, fmt.Errorf("来源 (%q, %q) 不是合法账号名", tool, remoteAcct)
	}
	localAcct, acctID, err = in.mapper.resolve(tool, remoteAcct, rowAcctID, ts)
	if err != nil {
		return "", "", "", nil, err
	}
	srcKey = sourceKey(tool, localAcct)
	if !in.accounts[srcKey] {
		in.accounts[srcKey] = true
		toolSource(tool, localAcct)
	}
	if *origin == in.own {
		return srcKey, localAcct, acctID, nil, nil
	}
	in.seen[*origin] = max(in.seen[*origin], seq)
	return srcKey, localAcct, acctID, origin, nil
}

func (in *importer) event(ev *Event) error {
	srcKey, localAcct, acctID, origin, err := in.accept(ev.Tool, ev.Account, ev.AccountID, ev.Ts, ev.Origin, ev.Seq)
	if err != nil {
		return err
	}
	if ev.Ukey == "" {
		return errors.New("消息 id 是空的")
	}
	if ev.Tool == acctlog.ToolCodex && ev.Model != nil && strings.Contains(*ev.Model, "/") {
		// 未升级对端发来的第三方中转模型不写入订阅账号，已由 accept 推进同步位点。
		return nil
	}
	ev.Source, ev.Account, ev.AccountID, ev.Origin = srcKey, localAcct, acctID, origin
	in.events++
	if in.batch = append(in.batch, ev); len(in.batch) >= importBatch {
		return in.flush()
	}
	return nil
}

func (in *importer) reading(tool, remoteAcct, rowAcctID, limitID string, winMins int64, ts, used, step float64, resets int64, dropped *float64, origin *string, seq int64) error {
	srcKey, localAcct, acctID, outOrigin, err := in.accept(tool, remoteAcct, rowAcctID, ts, origin, seq)
	if err != nil {
		return err
	}
	limitID = normalizeReadingLimitID(tool, limitID)
	if winMins < minWeeklyWindowMinutes || !isSubscriptionPool(limitID) {
		return nil
	}
	added, err := in.ctx.addReading(srcKey, tool, localAcct, acctID, limitID, winMins, ts, used, step, resets, dropped, outOrigin, seq)
	if added {
		in.stats.ReadingsAdded++
	}
	return err
}

func (in *importer) flush() error {
	batch := in.batch
	in.batch = nil
	if len(batch) == 0 {
		return nil
	}
	if in.bulk == nil {
		if in.existing < 0 {
			n, err := in.ctx.DB.Scalar("SELECT COUNT(*) FROM events")
			if err != nil {
				return err
			}
			in.existing = toInt(n)
		}
		if int64(in.events) > in.existing {
			if err := in.startBulk(); err != nil {
				return err
			}
		}
	}
	if in.bulk == nil {
		return in.write(batch, true)
	}
	fresh := batch[:0]
	for _, ev := range batch {
		h := maphash.String(bulkSeed, ev.Ukey)
		if _, dup := in.bulk[h]; dup {
			in.later = append(in.later, ev)
			continue
		}
		in.bulk[h] = struct{}{}
		fresh = append(fresh, ev)
	}
	return in.write(fresh, false)
}

var bulkSeed = maphash.MakeSeed()

func (in *importer) write(evs []*Event, merge bool) error {
	n, err := in.ctx.writeEvents(evs, merge)
	in.stats.EventsAdded += n
	return err
}

func (in *importer) startBulk() error {
	if err := dropBulkIndexes(in.ctx.DB); err != nil {
		return err
	}
	in.bulk = map[uint64]struct{}{}
	return in.ctx.DB.Each("SELECT ukey FROM events", nil, func(scan func(...any) error) error {
		var ukey string
		err := scan(&ukey)
		in.bulk[maphash.String(bulkSeed, ukey)] = struct{}{}
		return err
	})
}

func (in *importer) endBulk() error {
	if err := createEventIndexes(in.ctx.DB); err != nil {
		return err
	}
	later := in.later
	for len(later) > 0 {
		n := min(len(later), importBatch)
		if err := in.write(later[:n], true); err != nil {
			return err
		}
		later = later[n:]
	}
	return nil
}

func (in *importer) finish() error {
	if err := in.flush(); err != nil {
		return err
	}
	if in.bulk != nil {
		if err := in.endBulk(); err != nil {
			return err
		}
	}
	for origin, seq := range in.seen {
		if _, err := in.ctx.DB.Exec("INSERT INTO origins (origin, seq) VALUES (?, ?) "+
			"ON CONFLICT (origin) DO UPDATE SET seq=MAX(seq, excluded.seq)", origin, seq); err != nil {
			return err
		}
	}
	return nil
}

// splitArray 拆开一个只含数、null 与字符串的 JSON 数组行，把各元素的原文（字符串带引号）追加到 out 后返回。
func splitArray(line []byte, out [][]byte) ([][]byte, error) {
	if len(line) < 2 || line[0] != '[' || line[len(line)-1] != ']' {
		return nil, errors.New("不是数组行")
	}
	body := line[1 : len(line)-1]
	for i := 0; i < len(body); {
		start := i
		if body[i] == '"' {
			for i++; i < len(body) && body[i] != '"'; i++ {
				if body[i] == '\\' {
					i++
				}
			}
			if i >= len(body) {
				return nil, errors.New("字符串没有结束")
			}
			i++
		} else {
			for i < len(body) && body[i] != ',' {
				i++
			}
		}
		out = append(out, body[start:i])
		if i < len(body) {
			if body[i] != ',' {
				return nil, errors.New("元素之间缺逗号")
			}
			i++
		}
	}
	return out, nil
}

// columns 按位置取数组行的值，第一个类型错误记在 err 里。
type columns struct {
	cols [][]byte
	strs []string
	err  error
}

func (c *columns) fail(i int, want string) {
	if c.err == nil {
		c.err = fmt.Errorf("第 %d 列应是%s，实际是 %s", i+1, want, c.cols[i])
	}
}

func (c *columns) null(i int) bool { return string(c.cols[i]) == "null" }

func (c *columns) text(i int) string {
	raw := c.cols[i]
	if len(raw) < 2 || raw[0] != '"' {
		c.fail(i, "字符串")
		return ""
	}
	if !bytes.ContainsRune(raw, '\\') {
		return string(raw[1 : len(raw)-1])
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		c.fail(i, "字符串")
	}
	return s
}

func (c *columns) num(i int) float64 {
	f, err := strconv.ParseFloat(string(c.cols[i]), 64)
	if err != nil {
		c.fail(i, "数")
	}
	return f
}

func (c *columns) int(i int) int64 {
	n, err := strconv.ParseInt(string(c.cols[i]), 10, 64)
	if err != nil {
		c.fail(i, "整数")
	}
	return n
}

func (c *columns) str(i int) *string {
	if c.null(i) {
		return nil
	}
	n, err := strconv.Atoi(string(c.cols[i]))
	if err != nil || n < 0 || n >= len(c.strs) {
		c.fail(i, "字符串表编号")
		return nil
	}
	return &c.strs[n]
}

func (c *columns) ref(i int) *string {
	s := c.str(i)
	if s == nil {
		c.fail(i, "字符串表编号")
	}
	return s
}

func (c *columns) strOr(i int) string {
	if s := c.ref(i); s != nil {
		return *s
	}
	return ""
}

// frameWriter 把写入的字节攒成帧：攒够 frameSize 压一帧发出；end 发完剩下的并写长度 0 的结束帧。
type frameWriter struct {
	w   io.Writer
	buf []byte
	out []byte
	enc *zstd.Encoder
}

func newFrameWriter(w io.Writer) *frameWriter {
	enc, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
	return &frameWriter{w: w, enc: enc}
}

func (f *frameWriter) Write(p []byte) (int, error) {
	f.buf = append(f.buf, p...)
	if len(f.buf) >= frameSize {
		return len(p), f.frame()
	}
	return len(p), nil
}

func (f *frameWriter) frame() error {
	if len(f.buf) == 0 {
		return nil
	}
	f.out = f.enc.EncodeAll(f.buf, append(f.out[:0], 0, 0, 0, 0))
	binary.BigEndian.PutUint32(f.out, uint32(len(f.out)-4))
	f.buf = f.buf[:0]
	_, err := f.w.Write(f.out)
	return err
}

func (f *frameWriter) end() error {
	if err := f.frame(); err != nil {
		return err
	}
	_, err := f.w.Write([]byte{0, 0, 0, 0})
	return err
}

// frameReader 读帧；message 返回下一条消息的内容，读到结束帧时是 io.EOF，结束帧之前断开时是 io.ErrUnexpectedEOF。
type frameReader struct {
	r     io.Reader
	dec   *zstd.Decoder
	raw   []byte
	plain []byte
}

func newFrameReader(r io.Reader) *frameReader {
	dec, _ := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
	return &frameReader{r: r, dec: dec}
}

func (f *frameReader) message() io.Reader { return &messageReader{f: f} }

type messageReader struct {
	f    *frameReader
	buf  []byte
	done bool
}

func (m *messageReader) Read(p []byte) (int, error) {
	for len(m.buf) == 0 {
		if m.done {
			return 0, io.EOF
		}
		f := m.f
		var n [4]byte
		if _, err := io.ReadFull(f.r, n[:]); err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		size := int(binary.BigEndian.Uint32(n[:]))
		if size == 0 {
			m.done = true
			continue
		}
		f.raw = slices.Grow(f.raw[:0], size)[:size]
		if _, err := io.ReadFull(f.r, f.raw); err != nil {
			return 0, io.ErrUnexpectedEOF
		}
		var err error
		if f.plain, err = f.dec.DecodeAll(f.raw, f.plain[:0]); err != nil {
			return 0, err
		}
		m.buf = f.plain
	}
	n := copy(p, m.buf)
	m.buf = m.buf[n:]
	return n, nil
}
