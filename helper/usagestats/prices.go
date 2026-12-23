// 内建价格表与按请求订阅倍率计价。
package usagestats

import (
	"math"
	"time"

	"github.com/dzshzx/Zeta/helper/usage"
)

// PriceBook 承载单个工具的内建计价与模型名归一化缓存。
type PriceBook struct {
	tool      string
	resolved  map[string]resolvedModel
	normModel map[[2]string]string // (tool, rawModel) -> NormalizeModel 缓存，避免每条请求重复执行正则
}

type resolvedModel struct {
	name  *string
	exact bool
}

func newPriceBook(tool string) *PriceBook {
	return &PriceBook{
		tool:      tool,
		resolved:  map[string]resolvedModel{},
		normModel: map[[2]string]string{},
	}
}

// Resolve 返回 (规范化后的模型名, 是否命中内建价格表)。
func (b *PriceBook) Resolve(model *string) (*string, bool) {
	if model == nil || *model == "" {
		return nil, false
	}
	r, ok := b.resolved[*model]
	if !ok {
		r = b.resolve(*model)
		b.resolved[*model] = r
	}
	return r.name, r.exact
}

func (b *PriceBook) resolve(model string) resolvedModel {
	norm := b.normalizedModel(b.tool, model)
	if _, ok := usage.LookupBasePriceNormalized(norm, time.Time{}); ok {
		return resolvedModel{strp(norm), true}
	}
	return resolvedModel{}
}

func evTokens(ev *Event) usage.TokenCounts {
	return usage.TokenCounts{
		FreshInput:   ev.FreshInputTokens,
		CachedInput:  ev.CachedInputTokens,
		CacheWrite5m: ev.CacheWrite5mTokens,
		CacheWrite1h: ev.CacheWrite1hTokens,
		Output:       ev.OutputTokens,
		Reasoning:    ev.ReasoningTokens,
	}
}

func evTime(ts float64) time.Time {
	if ts <= 0 {
		return time.Time{}
	}
	sec, frac := math.Modf(ts)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC()
}

func (b *PriceBook) normalizedModel(tool, raw string) string {
	k := [2]string{tool, raw}
	if norm, ok := b.normModel[k]; ok {
		return norm
	}
	norm := usage.NormalizeModel(tool, raw)
	b.normModel[k] = norm
	return norm
}

func (b *PriceBook) lookup(ev *Event) (base usage.ModelPrice, rule usage.SubscriptionRule, ok bool) {
	if ev.Model == nil || *ev.Model == "" {
		return base, rule, false
	}
	tool := ev.Tool
	if tool == "" {
		tool = b.tool
	}
	isCodexTarget := tool == "codex" && isTargetSource(ev.Source)
	if isCodexTarget && (usage.CodexTargetBilling(ev.AccountID) != usage.CodexBillingAPI || usage.IsCodexRelayModel(*ev.Model)) {
		return base, rule, false
	}
	at := evTime(ev.Ts)
	norm := b.normalizedModel(tool, *ev.Model)
	normTier := usage.NormalizeTier(ev.Tier)
	if isCodexTarget {
		rule = usage.CodexAPIRuleForNormalized(norm, normTier, at)
		base, ok = usage.LookupBasePriceNormalized(norm, at)
		return base, rule, ok
	}
	rule = usage.SubscriptionRuleForNormalized(tool, norm, normTier, at)
	base, ok = usage.LookupBasePriceNormalized(norm, at)
	return base, rule, ok
}

// Cost 按请求当时生效的官方单价 × 订阅规则计算订阅等值美元；没有价格时两者都为 nil。
func (b *PriceBook) Cost(ev *Event) (*float64, *int64) {
	base, rule, ok := b.lookup(ev)
	if !ok {
		return nil, nil
	}
	amount := usage.ApplySubscriptionCost(base, rule, evTokens(ev), ev.AutoApproved)
	return floatp(amount), nil
}

// Parts 把一次请求的订阅等值美元拆成新输入、读缓存、写缓存与输出四部分；没有价格时为 nil。
func (b *PriceBook) Parts(ev *Event) *CostParts {
	base, rule, ok := b.lookup(ev)
	if !ok {
		return nil
	}
	p := usage.ApplySubscriptionParts(base, rule, evTokens(ev), ev.AutoApproved)
	return &CostParts{
		FreshInput: p.FreshInput,
		CacheRead:  p.CacheRead,
		CacheWrite: p.CacheWrite,
		Output:     p.Output,
	}
}

// PriceEntry 是 prices 子命令输出的一条价格。
type PriceEntry struct {
	Model            string   `json:"model"`
	Tier             string   `json:"tier"`
	Input            float64  `json:"input"`
	CachedInput      *float64 `json:"cached_input"`
	CacheWrite       *float64 `json:"cache_write"`
	CacheWrite1h     *float64 `json:"cache_write_1h"`
	Output           float64  `json:"output"`
	LongInput        *float64 `json:"long_input"`
	LongCachedInput  *float64 `json:"long_cached_input"`
	LongCacheWrite   *float64 `json:"long_cache_write"`
	LongCacheWrite1h *float64 `json:"long_cache_write_1h"`
	LongOutput       *float64 `json:"long_output"`
	LongThreshold    *int64   `json:"long_threshold"`
	ValidFrom        *string  `json:"valid_from"`
}

// PriceState 是一个来源的价格对齐状态。
type PriceState struct {
	URL           string   `json:"url"`
	LastAlignedAt *string  `json:"last_aligned_at"`
	AgeDays       *float64 `json:"age_days"`
	Models        int64    `json:"models"`
	LastAttemptAt *string  `json:"last_attempt_at"`
	LastAttemptOK *bool    `json:"last_attempt_ok"`
	LastError     *string  `json:"last_error"`
	RefreshedNow  bool     `json:"refreshed_now"`
}

func optRate(v float64) *float64 {
	if v <= 0 {
		return nil
	}
	return floatp(v)
}

func builtInPriceEntries(tool string, at time.Time) []PriceEntry {
	rows := usage.BuiltInPrices(tool, at)
	out := make([]PriceEntry, 0, len(rows))
	for _, r := range rows {
		e := PriceEntry{
			Model:        r.Model,
			Tier:         r.Tier,
			Input:        r.Input,
			CachedInput:  optRate(r.CachedInput),
			CacheWrite:   optRate(r.CacheWrite5m),
			CacheWrite1h: optRate(r.CacheWrite1h),
			Output:       r.Output,
		}
		if r.LongThreshold > 0 {
			e.LongThreshold = intp(r.LongThreshold)
			e.LongInput = floatp(r.LongInput)
			e.LongCachedInput = optRate(r.LongCachedInput)
			e.LongCacheWrite = optRate(r.LongCacheWrite5m)
			e.LongCacheWrite1h = optRate(r.LongCacheWrite1h)
			e.LongOutput = floatp(r.LongOutput)
		}
		if !r.ValidFrom.IsZero() {
			e.ValidFrom = strp(r.ValidFrom.UTC().Format(time.RFC3339))
		}
		out = append(out, e)
	}
	return out
}

func builtInPriceState(entries []PriceEntry) *PriceState {
	seen := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		seen[e.Model] = struct{}{}
	}
	return &PriceState{
		URL:    "builtin",
		Models: int64(len(seen)),
	}
}
