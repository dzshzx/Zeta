package usage

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// TokenCounts 是一次请求的正交 token 计数（5 类计费 token 与仅作辅助展示的思考 token）。
// FreshInput 不含缓存读与缓存写；Reasoning 仅辅助展示，不与 Output 重复计价。
type TokenCounts struct {
	FreshInput   int64
	CachedInput  int64
	CacheWrite5m int64
	CacheWrite1h int64
	Output       int64
	Reasoning    int64
}

// TotalInput 返回包含缓存读与缓存在内的总输入 token 数，用于长上下文阈值与上下文分桶。
func (t TokenCounts) TotalInput() int64 {
	return t.FreshInput + t.CachedInput + t.CacheWrite5m + t.CacheWrite1h
}

// PoolInfo 描述一次请求归属的额度池与是否计入订阅额度池统计。
type PoolInfo struct {
	LimitID            string
	InSubscriptionPool bool
}

// PoolOf 返回 (工具, 模型, 档位) 对应的额度池与是否计入订阅池。
func PoolOf(tool, model, tier string) PoolInfo {
	t := normTool(tool)
	return PoolOfNormalized(t, NormalizeModel(t, model), tier)
}

// PoolOfNormalized 按已归一化的模型名返回 (工具, 模型, 档位) 对应的额度池与是否计入订阅池。
func PoolOfNormalized(tool, norm, tier string) PoolInfo {
	switch normTool(tool) {
	case "claude":
		if NormalizeTier(tier) == "fast" {
			return PoolInfo{LimitID: "extra_usage", InSubscriptionPool: false}
		}
		return PoolInfo{LimitID: "seven_day", InSubscriptionPool: true}
	case "codex":
		if strings.Contains(norm, "spark") || strings.Contains(norm, "bengalfox") {
			return PoolInfo{LimitID: "codex_bengalfox", InSubscriptionPool: true}
		}
		return PoolInfo{LimitID: "codex", InSubscriptionPool: true}
	case "agy":
		if strings.HasPrefix(norm, "claude") || strings.HasPrefix(norm, "gpt") ||
			strings.HasPrefix(norm, "o1") || strings.HasPrefix(norm, "o3") || strings.HasPrefix(norm, "o4") {
			return PoolInfo{LimitID: "claude_gpt", InSubscriptionPool: true}
		}
		return PoolInfo{LimitID: "gemini", InSubscriptionPool: true}
	default:
		return PoolInfo{}
	}
}

// SubscriptionRule 描述某个 (工具, 模型, 档位, 时刻) 下的订阅等值美元折算规则。
type SubscriptionRule struct {
	// ModelFactor 是相对基准模型的订阅倍率（如 Claude Sonnet 5.5 为 1.35、Fable 5.2 为 2.6、agy Carbon 2026-12-01 起为 3.0）。
	ModelFactor float64
	// TierFactor 是服务档位相对 standard 档的倍率（如 Codex 6/6.1 代 fast 为 2.5、ultrafast 为 8，Claude extra_usage fast 为 2.0）。
	TierFactor float64
	// CachedInputFactor 是相对官方 API 缓存读单价的调节系数（当前均为 1.0，便于实测后独立调整）。
	CachedInputFactor float64
	// CacheWriteFactor 是相对官方 API 缓存写单价的乘数（Codex 订阅免写缓存费，为 0；其余为 1.0）。
	CacheWriteFactor float64
	// LongContextPremium 表示订阅折算是否保留长上下文加价。
	LongContextPremium bool
	// FreeWhenAutoApproved 表示在自动审批免扣的请求上费用归零（Codex ChatGPT 登录为 true）。
	FreeWhenAutoApproved bool
}

// CostParts 是一次请求拆成新输入、读缓存、写缓存与输出四部分的折算美元。
type CostParts struct {
	FreshInput float64
	CacheRead  float64
	CacheWrite float64
	Output     float64
}

// Codex 会话计费身份：订阅会员按订阅等值美元计，官方 API Key 按 OpenAI API 标价计，第三方中转仅统计 token 不估价；空串保留给省略字段的增量通知沿用上下文。
const (
	CodexBillingSubscription = "subscription"
	CodexBillingAPI          = "api"
	CodexBillingRelay        = "relay"
)

// CodexTargetBilling 将非订阅目标的归属 AccountID 映射为官方 API 或第三方中转计费身份。
func CodexTargetBilling(accountID string) string {
	if sessionproto.IsAPIKeyAccountID(accountID) {
		return CodexBillingAPI
	}
	return CodexBillingRelay
}

// PricingBucketMs 将毫秒时间戳归入不跨越任何阶梯价格切换时刻（如 codexAPIUltrafastFullAt）的日内分桶起点。
func PricingBucketMs(tsMs int64) int64 {
	if tsMs <= 0 {
		return 0
	}
	const dayMs = int64(24 * time.Hour / time.Millisecond)
	day := tsMs - tsMs%dayMs
	cutoff := codexAPIUltrafastFullAt.UnixMilli()
	if day < cutoff && tsMs >= cutoff {
		return cutoff
	}
	return day
}

var (
	agyCarbonIncreaseAt     = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	codexAPIUltrafastFullAt = time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)
)

// SubscriptionRuleFor 返回 (工具, 模型, 档位) 在时刻 at 生效的订阅折算规则。
func SubscriptionRuleFor(tool, model, tier string, at time.Time) SubscriptionRule {
	t := normTool(tool)
	return SubscriptionRuleForNormalized(t, NormalizeModel(t, model), tier, at)
}

// SubscriptionRuleForNormalized 按已归一化的模型名返回 (工具, 模型, 档位) 在时刻 at 生效的订阅折算规则。
func SubscriptionRuleForNormalized(tool, norm, tier string, at time.Time) SubscriptionRule {
	t := normTool(tool)
	normTier := NormalizeTier(tier)

	rule := SubscriptionRule{
		ModelFactor:       1.0,
		TierFactor:        1.0,
		CachedInputFactor: 1.0,
		CacheWriteFactor:  1.0,
	}
	switch t {
	case "claude":
		return claudeSubscriptionRule(norm, normTier)
	case "codex":
		return codexSubscriptionRule(norm, normTier)
	case "agy":
		return agySubscriptionRule(norm, normTier, at)
	default:
		return rule
	}
}

// NormalizeTier 将各家日志中的服务档位名归一为 standard / fast / ultrafast / batch / flex。
func NormalizeTier(tier string) string {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "", "default", "auto", "standard":
		return "standard"
	case "priority", "fast", "fast mode":
		return "fast"
	case "ultrafast":
		return "ultrafast"
	case "batch":
		return "batch"
	case "flex":
		return "flex"
	default:
		return strings.ToLower(strings.TrimSpace(tier))
	}
}

func claudeSubscriptionRule(norm, normTier string) SubscriptionRule {
	rule := SubscriptionRule{
		ModelFactor:        1.0,
		TierFactor:         1.0,
		CachedInputFactor:  1.0,
		CacheWriteFactor:   1.0,
		LongContextPremium: true,
	}
	if normTier == "fast" {
		// Claude fast 扣额外用量（extra_usage），按官方 API fast 2x 计美元，不套用订阅池模型倍率。
		rule.TierFactor = 2.0
		return rule
	}
	switch norm {
	case "claude-sonnet-5-5":
		rule.ModelFactor = 1.35
	case "claude-fable-5-2", "claude-mythos-5-2":
		rule.ModelFactor = 2.6
	}
	return rule
}

func codexSubscriptionRule(norm, normTier string) SubscriptionRule {
	rule := SubscriptionRule{
		ModelFactor:          1.0,
		TierFactor:           1.0,
		CachedInputFactor:    1.0,
		CacheWriteFactor:     0,
		LongContextPremium:   false,
		FreeWhenAutoApproved: true,
	}
	switch norm {
	case "gpt-6.2-astra":
		rule.ModelFactor = 1.5
	case "gpt-6.3-astra":
		rule.ModelFactor = 0.55
	}
	rule.TierFactor = codexTierFactor(norm, normTier, time.Time{}, false)
	return rule
}

func codexTierFactor(norm, normTier string, at time.Time, api bool) float64 {
	switch normTier {
	case "fast":
		return codexFastFactor(norm, api)
	case "ultrafast":
		return codexUltrafastFactor(norm, at, api)
	case "batch", "flex":
		return 0.5
	default:
		return 1.0
	}
}

// codexFastFactor 返回 Fast（priority）在订阅内额度（api=false）或官方 API 价表（api=true）的倍率。
// 不支持 Fast 的模型（如 -pro、-cyber、-nano 等）Codex 按标准速度跑，会话记录里仍可能写着 priority，按 1 计。
func codexFastFactor(norm string, api bool) float64 {
	switch norm {
	case "gpt-5.5":
		return 2.5
	case "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-6.1-sol", "gpt-6.1-terra":
		if api {
			return 2.0
		}
		return 2.5
	case "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol",
		"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna",
		"gpt-5.4", "gpt-5.4-mini", "gpt-5.3-codex",
		"gpt-5.2-codex", "gpt-5.2", "gpt-5.1-codex", "gpt-5.1", "gpt-5-codex", "gpt-5":
		return 2.0
	case "gpt-5-mini":
		return 1.8
	case "gpt-4.1", "gpt-4.1-mini":
		return 1.75
	case "gpt-4o":
		return 1.7
	case "gpt-4o-mini":
		if api {
			return 5.0 / 3.0
		}
		return 1.0
	default:
		return 1.0
	}
}

// codexUltrafastFactor 返回 Ultrafast 在订阅内额度（api=false）或官方 API 价表（api=true）的倍率。
// 模型不支持时 Codex 按标准跑，会话记录里却照写用户设的 ultrafast，仅支持的 4 个模型乘倍率，其余统一按 1 计。
func codexUltrafastFactor(norm string, at time.Time, api bool) float64 {
	switch norm {
	case "gpt-6-astra", "gpt-6.1-sol":
		if api {
			return 6
		}
		return 8
	case "gpt-6.2-astra", "gpt-6.2-sol":
		if api && !at.IsZero() && at.Before(codexAPIUltrafastFullAt) {
			return 3
		}
		return 6
	default:
		return 1
	}
}

func agyCarbonStep(norm string, at time.Time) (factor float64, validFrom time.Time, ok bool) {
	if strings.TrimSuffix(norm, "-tiered") != "gemini-4-carbon" && norm != "gemini-pro-orchestrator" {
		return 1.0, time.Time{}, false
	}
	if !at.IsZero() && at.Before(agyCarbonIncreaseAt) {
		return 1.5, time.Time{}, true
	}
	return 3.0, agyCarbonIncreaseAt, true
}

func agySubscriptionRule(norm, normTier string, at time.Time) SubscriptionRule {
	rule := SubscriptionRule{
		ModelFactor:        1.0,
		TierFactor:         1.0,
		CachedInputFactor:  1.0,
		CacheWriteFactor:   1.0,
		LongContextPremium: true,
	}
	if normTier == "fast" {
		rule.TierFactor = 2.0
	}
	if factor, _, ok := agyCarbonStep(norm, at); ok {
		rule.ModelFactor = factor
	}
	return rule
}

func effectiveRates(base ModelPrice, rule SubscriptionRule, totalInput int64) (in, cached, w5m, w1h, out float64) {
	in, cached, w5m, w1h, out = base.Input, base.CachedInput, base.CacheWrite5m, base.CacheWrite1h, base.Output
	if rule.LongContextPremium && base.LongThreshold > 0 && totalInput > base.LongThreshold {
		if base.LongInput > 0 {
			in = base.LongInput
		}
		if base.LongCachedInput > 0 {
			cached = base.LongCachedInput
		}
		if base.LongCacheWrite5m > 0 {
			w5m = base.LongCacheWrite5m
		}
		if base.LongCacheWrite1h > 0 {
			w1h = base.LongCacheWrite1h
		}
		if base.LongOutput > 0 {
			out = base.LongOutput
		}
	}
	scale := rule.ModelFactor * rule.TierFactor
	return in * scale, cached * scale * rule.CachedInputFactor, w5m * scale * rule.CacheWriteFactor, w1h * scale * rule.CacheWriteFactor, out * scale
}

// ApplySubscriptionParts 按基础单价与订阅规则把正交 token 计数拆算为四部分等值美元。
func ApplySubscriptionParts(base ModelPrice, rule SubscriptionRule, tokens TokenCounts, autoApproved bool) CostParts {
	if rule.FreeWhenAutoApproved && autoApproved {
		return CostParts{}
	}
	in, cached, w5m, w1h, out := effectiveRates(base, rule, tokens.TotalInput())
	return CostParts{
		FreshInput: float64(tokens.FreshInput) * in / 1_000_000,
		CacheRead:  float64(tokens.CachedInput) * cached / 1_000_000,
		CacheWrite: (float64(tokens.CacheWrite5m)*w5m + float64(tokens.CacheWrite1h)*w1h) / 1_000_000,
		Output:     float64(tokens.Output) * out / 1_000_000,
	}
}

// ApplySubscriptionCost 按基础单价与订阅规则算出单次请求的订阅等值美元。
func ApplySubscriptionCost(base ModelPrice, rule SubscriptionRule, tokens TokenCounts, autoApproved bool) float64 {
	parts := ApplySubscriptionParts(base, rule, tokens, autoApproved)
	return parts.FreshInput + parts.CacheRead + parts.CacheWrite + parts.Output
}

// EstimateSubscriptionCost 按「带生效日期的官方 API 基础单价 × 订阅倍率/覆盖表」一步算出订阅等值美元；
// 找不到模型基础单价时 ok 为 false。
func EstimateSubscriptionCost(tool, model, tier string, tokens TokenCounts, at time.Time, autoApproved bool) (float64, bool) {
	t := normTool(tool)
	norm := NormalizeModel(t, model)
	base, ok := LookupBasePriceNormalized(norm, at)
	if !ok {
		return 0, false
	}
	rule := SubscriptionRuleForNormalized(t, norm, tier, at)
	return ApplySubscriptionCost(base, rule, tokens, autoApproved), true
}

// CodexAPIRuleForNormalized 按已归一化模型名返回 OpenAI 官方 API 标价规则（无订阅模型倍率，保留长上下文加价与写缓存费用，速度档按官方 API 价表）。
func CodexAPIRuleForNormalized(norm, tier string, at time.Time) SubscriptionRule {
	return SubscriptionRule{
		ModelFactor:        1.0,
		TierFactor:         codexTierFactor(norm, NormalizeTier(tier), at, true),
		CachedInputFactor:  1.0,
		CacheWriteFactor:   1.0,
		LongContextPremium: true,
	}
}

// EstimateCodexCost 按 Codex 会话计费身份（订阅会员、官方 API Key 或第三方中转）折算单次请求美元金额；
// 第三方中转或未知模型返回 ok 为 false。
func EstimateCodexCost(billing, model, tier string, tokens TokenCounts, at time.Time, autoApproved bool) (float64, bool) {
	if billing == CodexBillingRelay || IsCodexRelayModel(model) {
		return 0, false
	}
	norm := NormalizeModel("codex", model)
	base, ok := LookupBasePriceNormalized(norm, at)
	if !ok {
		return 0, false
	}
	var rule SubscriptionRule
	if billing == CodexBillingAPI {
		rule = CodexAPIRuleForNormalized(norm, tier, at)
	} else {
		rule = SubscriptionRuleForNormalized("codex", norm, tier, at)
	}
	return ApplySubscriptionCost(base, rule, tokens, autoApproved), true
}
