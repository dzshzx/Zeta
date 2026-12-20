// Claude Code 历史只读来源与多工具来源注册发现：
// 已停止新增 ~/.claude/projects 扫描入库，保留历史 claude-* 行只读查询、静态价格解析与多工具共享符号。
package usagestats

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
	"github.com/dzshzx/Zeta/helper/reading"
	"github.com/dzshzx/Zeta/helper/usage"
)

// primaryAccount 是 Claude 主号：历史账号价格表与共享默认名。
const primaryAccount = reading.PrimaryAccount

// targetSource 收非账号目标（中转/API Key）的会话，不登记在 sources 里，报表与额度估算看不到，也不同步给对端；
// 留在库里是为了 resume 复制件能查到原件、不被归到订阅账号。名字带 @，不与任何真实账号冲突。
const targetSource = "@target"

// isAccountName：能当 Claude 报表来源的账号名（account.Valid；targetSource 不符合）。
func isAccountName(name string) bool { return account.Valid(name) }

var (
	primary   = newClaudeSource()
	targetSrc = primary.cloneAs(targetSource)
)

type toolSpec struct {
	primary       Source
	target        Source
	defaultAcct   string
	cloneAsSource func(acct string) Source
}

func specForTool(tool string) toolSpec {
	switch tool {
	case acctlog.ToolCodex:
		return toolSpec{
			primary:       codexPrimary,
			target:        codexTargetSrc,
			defaultAcct:   codexDefaultAccount,
			cloneAsSource: func(acct string) Source { return codexPrimary.cloneAs(acct) },
		}
	case acctlog.ToolAgy:
		return toolSpec{
			primary:       agyPrimary,
			target:        agyTargetSrc,
			defaultAcct:   agyDefaultAccount,
			cloneAsSource: func(acct string) Source { return agyPrimary.cloneAs(acct) },
		}
	default:
		return toolSpec{
			primary:       primary,
			target:        targetSrc,
			defaultAcct:   primaryAccount,
			cloneAsSource: func(acct string) Source { return primary.cloneAs(acct) },
		}
	}
}

func toolSource(tool, acct string) Source {
	sp := specForTool(tool)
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

// accountSource 按规范来源名（如 claude、claude-b、codex:codex、agy:work 或 @target*）返回来源实例。
func accountSource(name string) Source {
	if isTargetSource(name) {
		if rest, ok := strings.CutPrefix(name, targetSource+":"); ok {
			return toolSource(rest, targetSource)
		}
		return targetSrc
	}
	if s, ok := sources[name]; ok {
		return s
	}
	tool, acct, ok := parseSourceKey(name)
	if !ok {
		return primary.cloneAs(name)
	}
	return toolSource(tool, acct)
}

// discoverAccounts 把已知的各工具账号登记进 sources：
// 读数目录里每个 rate-limits*.jsonl（覆盖 claude/codex/agy），以及库里已有请求或读数的非目标来源。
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

type claudeSource struct {
	baseSource
}

func newClaudeSource() *claudeSource {
	return &claudeSource{
		baseSource: baseSource{
			name:               primaryAccount,
			tool:               acctlog.ToolClaude,
			account:            primaryAccount,
			currency:           "USD",
			symbol:             "$",
			pricingURL:         "https://platform.claude.com/docs/en/about-claude/pricing.md",
			longContextPremium: true,
		},
	}
}

var (
	retiredLinkRe = regexp.MustCompile(`\s*\(\[.*$`)
	// 按提示长度分档的模型在价格表里占两行，名字后带「(for prompts up to 100,000 tokens)」或「(… over …)」
	promptLengthRe  = regexp.MustCompile(`(?i)^(.+?)\s*\(for prompts (up to|over) ([\d,]+) tokens\)$`)
	fastModeHeaders = []string{"model", "input", "output"}
)

// ModelKey 复用 helper/usage 的统一模型名归一，将价格页展示名与 API id 归一为同一键。
func (s *claudeSource) ModelKey(model string) string {
	return usage.ModelKey(acctlog.ToolClaude, model)
}

type fastPrice struct {
	name   string
	input  float64
	output float64
}

func (s *claudeSource) ParsePrices(text string) []PriceRow {
	var order [][2]string
	rows := map[[2]string]PriceRow{}
	var fast []fastPrice
	var long []PriceRow
	for _, table := range markdownTables(text) {
		fastTable := slices.Equal(table.header, fastModeHeaders) && anyContains(table.context, "fast mode")
		for _, cells := range table.rows {
			col := zipColumns(table.header, cells)
			var names []string
			for _, n := range strings.Split(col["model"], " / ") {
				names = append(names, strings.TrimSpace(retiredLinkRe.ReplaceAllString(n, "")))
			}
			if _, ok := col["base input tokens"]; ok {
				long = append(long, standardRows(rows, &order, col, names)...)
			} else if fastTable {
				fast = append(fast, fastPrices(col, names)...)
			}
		}
	}
	longRows(rows, long)
	fastRows(rows, &order, fast)
	out := make([]PriceRow, 0, len(order))
	for _, k := range order {
		out = append(out, rows[k])
	}
	return out
}

func anyContains(lines []string, sub string) bool {
	for _, l := range lines {
		if strings.Contains(strings.ToLower(l), sub) {
			return true
		}
	}
	return false
}

// standardRows：标准档价格表的一行：同一行列出的几个模型名共用这组价格，已有的模型不覆盖。
// 按提示长度分档的模型，「up to N」一行是它的基础价；「over N」一行不进 rows，带着阈值返回，由 longRows 并进基础行。
func standardRows(rows map[[2]string]PriceRow, order *[][2]string, col map[string]string, names []string) []PriceRow {
	priceIn, priceOut := parseMoney(col["base input tokens"]), parseMoney(col["output tokens"])
	if priceIn == nil || priceOut == nil {
		return nil
	}
	var long []PriceRow
	for _, n := range names {
		model, over := promptLength(n)
		row := PriceRow{
			Model: model, Tier: "standard", Input: *priceIn,
			CachedInput:   parseMoney(col["cache hits and refreshes"]),
			CacheWrite:    parseMoney(col["5m cache writes"]),
			CacheWrite1h:  parseMoney(col["1h cache writes"]),
			Output:        *priceOut,
			LongThreshold: over,
		}
		if over != nil {
			long = append(long, row)
			continue
		}
		k := [2]string{model, "standard"}
		if _, ok := rows[k]; ok {
			continue
		}
		rows[k] = row
		*order = append(*order, k)
	}
	return long
}

func promptLength(name string) (string, *int64) {
	m := promptLengthRe.FindStringSubmatch(name)
	if m == nil {
		return name, nil
	}
	if !strings.EqualFold(m[2], "over") {
		return m[1], nil
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(m[3], ",", ""), 10, 64)
	if err != nil {
		return name, nil
	}
	return m[1], &n
}

// longRows：把「over N」一行的价格并进同名基础行，作为提示超过 N tokens 时的长上下文价；没有基础行的丢弃。
func longRows(rows map[[2]string]PriceRow, long []PriceRow) {
	for _, l := range long {
		k := [2]string{l.Model, "standard"}
		base, ok := rows[k]
		if !ok || base.LongThreshold != nil {
			continue
		}
		base.LongInput, base.LongOutput = floatp(l.Input), floatp(l.Output)
		base.LongCachedInput, base.LongCacheWrite, base.LongCacheWrite1h = l.CachedInput, l.CacheWrite, l.CacheWrite1h
		base.LongThreshold = l.LongThreshold
		rows[k] = base
	}
}

func fastPrices(col map[string]string, names []string) []fastPrice {
	priceIn, priceOut := parseMoney(col["input"]), parseMoney(col["output"])
	if priceIn == nil || priceOut == nil {
		return nil
	}
	out := make([]fastPrice, 0, len(names))
	for _, n := range names {
		out = append(out, fastPrice{n, *priceIn, *priceOut})
	}
	return out
}

// fastRows：fast mode 表只给输入输出价；缓存价按官方说明沿用标准档的倍率。
func fastRows(rows map[[2]string]PriceRow, order *[][2]string, fast []fastPrice) {
	for _, f := range fast {
		std, ok := rows[[2]string{f.name, "standard"}]
		if !ok || std.Input <= 0 {
			continue
		}
		scale := f.input / std.Input
		row := std
		row.Tier = "fast"
		row.Input = f.input
		row.Output = f.output
		for _, p := range []**float64{&row.CachedInput, &row.CacheWrite, &row.CacheWrite1h} {
			if *p != nil {
				*p = floatp(**p * scale)
			}
		}
		k := [2]string{f.name, "fast"}
		if _, ok := rows[k]; !ok {
			*order = append(*order, k)
		}
		rows[k] = row
	}
}

// Sync：Claude Code 已停止新增 ~/.claude/projects 扫描入库，保留空实现以兼容历史账号只读查询。
func (s *claudeSource) Sync(ctx *Context) (SyncStats, error) {
	if s != primary {
		return sessionStats(ctx, s)
	}
	ctx.toolSync[acctlog.ToolClaude] = &toolSyncStats{added: map[string]int{}}
	return SyncStats{}, nil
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
	if _, ok := ctx.toolSync[tool]; !ok {
		if _, err := specForTool(tool).primary.Sync(ctx); err != nil {
			return SyncStats{}, err
		}
	}
	cached := ctx.toolSync[tool]
	stats := cached.SyncStats
	stats.EventsAdded = cached.added[src.Name()]
	return stats, nil
}

// CollectReadings 读取本账号的 rate-limits*.jsonl 并增量入库。
func (s *claudeSource) CollectReadings(ctx *Context) error {
	return collectReadingsFor(ctx, s)
}

func (s *claudeSource) cloneAs(name string) *claudeSource {
	own := *s
	own.baseSource.name = name
	own.baseSource.tool = acctlog.ToolClaude
	own.baseSource.account = name
	own.baseSource.priceFrom = s.name
	return &own
}
