// 来源接口、多工具来源标识与注册表；请求与价格行的数据结构。
package usagestats

import (
	"maps"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/reading"
	"github.com/dzshzx/Zeta/helper/usage"
)

// Event 是一次模型请求（events 表的一行），按 5 类正交 token 与辅助 reasoning_tokens 存储。
// 指针字段为 NULL 时是 nil。
type Event struct {
	Source             string
	Tool               string
	Account            string
	AccountID          string
	Ukey               string
	Ts                 float64
	File               string
	Model              *string
	Tier               string
	FreshInputTokens   int64
	CachedInputTokens  int64
	CacheWrite5mTokens int64
	CacheWrite1hTokens int64
	OutputTokens       int64
	ReasoningTokens    int64 // 仅辅助展示，不与 OutputTokens 重复计价
	AutoApproved       bool
	LimitID            *string
	CycleResets        *int64
	Cost               *float64
	PriceID            *int64
	Agent              *string
	Effort             *string
	Origin             *string // 从别的机器同步来的请求是那台机器的库编号；本机日志入库的为 nil
	Seq                int64   // 出处内的序号：同步来的请求带着出处给的值，本机入库时写入前现发
}

// TotalInputTokens 返回本次请求的总输入 token（5 类正交输入之和），用于长上下文阈值与上下文分桶。
func (e *Event) TotalInputTokens() int64 {
	return e.FreshInputTokens + e.CachedInputTokens + e.CacheWrite5mTokens + e.CacheWrite1hTokens
}

// PriceRow 是价格页解析出的一行（单位为每 1M tokens）。
type PriceRow struct {
	Model            string
	Tier             string
	Input            float64
	CachedInput      *float64
	CacheWrite       *float64
	CacheWrite1h     *float64
	Output           float64
	LongInput        *float64
	LongCachedInput  *float64
	LongCacheWrite   *float64
	LongCacheWrite1h *float64
	LongOutput       *float64
	LongThreshold    *int64
}

// priceFields 是 prices 表里的价格列，顺序与 PriceRow.values 一致。
var priceFields = []string{
	"input", "cached_input", "cache_write", "cache_write_1h", "output",
	"long_input", "long_cached_input", "long_cache_write", "long_cache_write_1h", "long_output", "long_threshold",
}

func (p PriceRow) values() []any {
	return []any{
		p.Input, nullable(p.CachedInput), nullable(p.CacheWrite), nullable(p.CacheWrite1h), p.Output,
		nullable(p.LongInput), nullable(p.LongCachedInput), nullable(p.LongCacheWrite), nullable(p.LongCacheWrite1h),
		nullable(p.LongOutput), nullableInt(p.LongThreshold),
	}
}

func nullable(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullableInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullableStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullableNonEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Source 是一个用量来源（某家工具的一个账号）。
type Source interface {
	Name() string
	Tool() string
	AccountName() string
	Currency() string
	Symbol() string
	PricingURL() string
	// BuiltInPricing 为真表示使用内建单价与订阅倍率，不抓取外部价格页。
	BuiltInPricing() bool
	// 超过长上下文阈值的请求是否按长上下文价计
	LongContextPremium() bool
	// 与另一来源共用价格表时为那个来源名：价格只按它抓取、落库、对齐与计价
	PriceFrom() string
	ParsePrices(text string) []PriceRow
	ModelKey(model string) string
	Sync(ctx *Context) (SyncStats, error)
	// 日志之外的读数来源（记录文件、接口）在这里入库
	CollectReadings(ctx *Context) error
}

// SyncStats 是一次日志同步的统计。
type SyncStats struct {
	FilesScanned int `json:"files_scanned"`
	FilesRead    int `json:"files_read"`
	EventsAdded  int `json:"events_added"`
}

type baseSource struct {
	name               string
	tool               string
	account            string
	currency           string
	symbol             string
	pricingURL         string
	builtInPricing     bool
	longContextPremium bool
	priceFrom          string
}

func (b *baseSource) Name() string                 { return b.name }
func (b *baseSource) Tool() string                 { return b.tool }
func (b *baseSource) AccountName() string          { return b.account }
func (b *baseSource) Currency() string             { return b.currency }
func (b *baseSource) Symbol() string               { return b.symbol }
func (b *baseSource) PricingURL() string           { return b.pricingURL }
func (b *baseSource) BuiltInPricing() bool         { return b.builtInPricing }
func (b *baseSource) LongContextPremium() bool     { return b.longContextPremium }
func (b *baseSource) PriceFrom() string            { return b.priceFrom }
func (b *baseSource) ModelKey(model string) string { return model }

// builtInToolSource 承载采用内建价目表的工具来源（Codex / Antigravity），消除各工具对称空包装。
type builtInToolSource struct {
	baseSource
	primary *builtInToolSource
	syncFn  func(*Context) (SyncStats, error)
}

func newBuiltInToolSource(tool, acct string, longContextPremium bool, syncFn func(*Context) (SyncStats, error)) *builtInToolSource {
	name := sourceKey(tool, acct)
	if isTargetSource(acct) {
		name = targetSourceFor(tool)
	}
	s := &builtInToolSource{
		baseSource: baseSource{
			name:               name,
			tool:               tool,
			account:            acct,
			currency:           "USD",
			symbol:             "$",
			builtInPricing:     true,
			longContextPremium: longContextPremium,
		},
		syncFn: syncFn,
	}
	s.primary = s
	return s
}

func (s *builtInToolSource) cloneAs(acct string) *builtInToolSource {
	own := newBuiltInToolSource(s.tool, acct, s.longContextPremium, s.syncFn)
	own.primary = s.primary
	own.priceFrom = s.primary.name
	return own
}

func (s *builtInToolSource) ParsePrices(string) []PriceRow    { return nil }
func (s *builtInToolSource) ModelKey(model string) string     { return usage.ModelKey(s.tool, model) }
func (s *builtInToolSource) CollectReadings(c *Context) error { return collectReadingsFor(c, s) }
func (s *builtInToolSource) Sync(ctx *Context) (SyncStats, error) {
	if s != s.primary {
		return sessionStats(ctx, s)
	}
	return s.syncFn(ctx)
}

// validToolAccount 校验 tool 下的账号名格式：仅支持 Codex 与 Antigravity。
func validToolAccount(tool, name string) bool {
	switch tool {
	case acctlog.ToolCodex, acctlog.ToolAgy:
		return slotstore.ValidAccountName(name)
	default:
		return false
	}
}

// targetSource 收非账号目标（中转/API Key）的会话，不登记在 sources 里，报表与额度估算看不到，也不同步给对端；
// 留在库里是为了 resume 复制件能查到原件、不被归到订阅账号。名字带 @，不与任何真实账号冲突。
const targetSource = "@target"

type toolSpec struct {
	primary       Source
	target        Source
	defaultAcct   string
	cloneAsSource func(acct string) Source
}

func specForTool(tool string) (toolSpec, bool) {
	switch tool {
	case acctlog.ToolCodex:
		return toolSpec{
			primary:       codexPrimary,
			target:        codexTargetSrc,
			defaultAcct:   codexDefaultAccount,
			cloneAsSource: func(acct string) Source { return codexPrimary.cloneAs(acct) },
		}, true
	case acctlog.ToolAgy:
		return toolSpec{
			primary:       agyPrimary,
			target:        agyTargetSrc,
			defaultAcct:   agyDefaultAccount,
			cloneAsSource: func(acct string) Source { return agyPrimary.cloneAs(acct) },
		}, true
	default:
		return toolSpec{}, false
	}
}

func toolSource(tool, acct string) Source {
	sp, ok := specForTool(tool)
	if !ok {
		return nil
	}
	if isTargetSource(acct) {
		return sp.target
	}
	key := sourceKey(tool, acct)
	if s, ok := sources[key]; ok {
		return s
	}
	s := sp.primary
	if acct != sp.defaultAcct {
		s = sp.cloneAsSource(acct)
	}
	sources[key] = s
	return s
}

// accountSource 按规范来源名（如 codex:codex-a、agy:work 或 @target:<tool>）返回来源实例；未知工具返回 nil。
func accountSource(name string) Source {
	if isTargetSource(name) {
		if rest, ok := strings.CutPrefix(name, targetSource+":"); ok {
			return toolSource(rest, targetSource)
		}
		return nil
	}
	if s, ok := sources[name]; ok {
		return s
	}
	tool, acct, ok := parseSourceKey(name)
	if !ok {
		return nil
	}
	return toolSource(tool, acct)
}

// discoverAccounts 把已知的各工具账号登记进 sources：
// 读数目录里每个 rate-limits.<tool>.<account>.jsonl（覆盖 codex/agy），以及库里已有请求或读数的非目标来源。
func discoverAccounts(ctx *Context) error {
	logs, err := reading.ListLogs(ctx.Args.DataDir)
	if err != nil {
		return err
	}
	for _, lf := range logs {
		if validToolAccount(lf.Tool, lf.Account) {
			toolSource(lf.Tool, lf.Account)
		}
	}
	// 利用 events_ts(source, ts) 前缀索引按不同 source 跳跃扫描，避免每次打开库都全表扫 events。
	rows, err := ctx.DB.Query(`WITH RECURSIVE s(source) AS (
	SELECT MIN(source) FROM events
	UNION ALL
	SELECT (SELECT MIN(source) FROM events WHERE source > s.source)
	FROM s WHERE s.source IS NOT NULL
)
SELECT source FROM s WHERE source IS NOT NULL
UNION SELECT DISTINCT source FROM readings`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if tool, acct, ok := parseSourceKey(r.Str("source")); ok && validToolAccount(tool, acct) {
			toolSource(tool, acct)
		}
	}
	return nil
}

func sumAdded(m map[string]int) int {
	total := 0
	for _, n := range m {
		total += n
	}
	return total
}

func sessionStats(ctx *Context, src Source) (SyncStats, error) {
	tool := src.Tool()
	sp, ok := specForTool(tool)
	if !ok {
		return SyncStats{}, nil
	}
	if _, ok := ctx.toolSync[tool]; !ok {
		if _, err := sp.primary.Sync(ctx); err != nil {
			return SyncStats{}, err
		}
	}
	cached := ctx.toolSync[tool]
	stats := cached.SyncStats
	stats.EventsAdded = cached.added[src.Name()]
	return stats, nil
}

// sourceKey 返回 (tool, acct) 对应的规范来源名（"<tool>:<account>"）。
func sourceKey(tool, acct string) string {
	return tool + ":" + acct
}

// parseSourceKey 解析规范来源名为 (tool, account, ok)，仅接受 codex:<acct> 与 agy:<acct>。
func parseSourceKey(src string) (tool, acct string, ok bool) {
	head, rest, hasColon := strings.Cut(src, ":")
	if !hasColon {
		return "", "", false
	}
	switch head {
	case acctlog.ToolCodex, acctlog.ToolAgy:
		return head, rest, validToolAccount(head, rest)
	default:
		return "", "", false
	}
}

func isValidSourceName(src string) bool {
	_, _, ok := parseSourceKey(src)
	return ok
}

func targetSourceFor(tool string) string {
	return targetSource + ":" + tool
}

func isTargetSource(src string) bool {
	return src == targetSource || strings.HasPrefix(src, targetSource+":")
}

func isSubscriptionPool(limitID string) bool {
	return limitID != "" && limitID != "extra_usage"
}

func priceOwner(src Source) Source {
	if from := src.PriceFrom(); from != "" {
		if owner, ok := sources[from]; ok {
			return owner
		}
		if sp, ok := specForTool(src.Tool()); ok {
			return sp.primary
		}
	}
	return src
}

var sources = map[string]Source{}

func sourceNames() []string { return slices.Sorted(maps.Keys(sources)) }

func init() { resetSources() }

func resetSources() {
	clear(sources)
}
