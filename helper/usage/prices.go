package usage

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ModelPrice 描述一个模型按每百万 token 计的官方 API 基础单价（美元）。
// LongThreshold 大于 0 时，总输入超过该阈值按 Long* 单价计。
type ModelPrice struct {
	Input            float64
	CachedInput      float64
	CacheWrite5m     float64
	CacheWrite1h     float64
	Output           float64
	LongThreshold    int64
	LongInput        float64
	LongCachedInput  float64
	LongCacheWrite5m float64
	LongCacheWrite1h float64
	LongOutput       float64
}

type versionedPrice struct {
	validFrom time.Time
	price     ModelPrice
}

var (
	reBracketSuffix = regexp.MustCompile(`[\[(].*$`)
	reTrailingDate  = regexp.MustCompile(`-(\d{8}|\d{4}-\d{2}-\d{2})$`)
	reDigits        = regexp.MustCompile(`\d+`)
	reLetters       = regexp.MustCompile(`[a-z]+`)
)

func claudePrice(in, cached, out float64) ModelPrice {
	return ModelPrice{
		Input:        in,
		CachedInput:  cached,
		CacheWrite5m: in * 1.25,
		CacheWrite1h: in * 2.0,
		Output:       out,
	}
}

func geminiPrice(in, cached, out float64) ModelPrice {
	return ModelPrice{
		Input:        in,
		CachedInput:  cached,
		CacheWrite5m: in * 1.25,
		CacheWrite1h: in * 1.25,
		Output:       out,
	}
}

func openaiPrice(in, cached, out float64) ModelPrice {
	return ModelPrice{
		Input:       in,
		CachedInput: cached,
		Output:      out,
	}
}

func openaiLongPrice(in, cached, write, out float64, thresh int64, lin, lcached, lwrite, lout float64) ModelPrice {
	return ModelPrice{
		Input:            in,
		CachedInput:      cached,
		CacheWrite5m:     write,
		CacheWrite1h:     write,
		Output:           out,
		LongThreshold:    thresh,
		LongInput:        lin,
		LongCachedInput:  lcached,
		LongCacheWrite5m: lwrite,
		LongCacheWrite1h: lwrite,
		LongOutput:       lout,
	}
}

// basePrices 为 Anthropic、Gemini（Antigravity）与 OpenAI（Codex）各模型的官方 API 基础单价。
// 键为 NormalizeModel 返回的归一模型名；历史生效日期条目按时间升序排列。
var basePrices = map[string][]versionedPrice{
	// Anthropic（来源：https://platform.claude.com/docs/en/about-claude/pricing.md）
	"claude-fable-5-2":  {{price: claudePrice(8.0, 0.20, 40.0)}},
	"claude-mythos-5-2": {{price: claudePrice(8.0, 0.20, 40.0)}},
	"claude-fable-5-1":  {{price: claudePrice(10.0, 0.25, 50.0)}},
	"claude-mythos-5-1": {{price: claudePrice(10.0, 0.25, 50.0)}},
	"claude-fable-5":    {{price: claudePrice(10.0, 1.0, 50.0)}},
	"claude-mythos-5":   {{price: claudePrice(10.0, 1.0, 50.0)}},
	"claude-opus-5-5":   {{price: claudePrice(4.0, 0.20, 20.0)}},
	"claude-opus-5":     {{price: claudePrice(5.0, 0.50, 25.0)}},
	"claude-opus-4-8":   {{price: claudePrice(5.0, 0.50, 25.0)}},
	"claude-opus-4-7":   {{price: claudePrice(5.0, 0.50, 25.0)}},
	"claude-opus-4-6":   {{price: claudePrice(5.0, 0.50, 25.0)}},
	"claude-opus-4-5":   {{price: claudePrice(5.0, 0.50, 25.0)}},
	"claude-opus-4-1":   {{price: claudePrice(15.0, 1.50, 75.0)}},
	"claude-opus-4":     {{price: claudePrice(15.0, 1.50, 75.0)}},
	"claude-sonnet-5-5": {{price: claudePrice(2.0, 0.10, 10.0)}},
	"claude-sonnet-5":   {{price: claudePrice(2.0, 0.20, 10.0)}},
	"claude-sonnet-4-6": {{price: claudePrice(3.0, 0.30, 15.0)}},
	"claude-sonnet-4-5": {{price: claudePrice(3.0, 0.30, 15.0)}},
	"claude-sonnet-4":   {{price: claudePrice(3.0, 0.30, 15.0)}},
	"claude-haiku-5-5": {{price: ModelPrice{
		Input: 0.10, CachedInput: 0.01, CacheWrite5m: 0.125, CacheWrite1h: 0.20, Output: 0.50,
		LongThreshold: 100_000, LongInput: 0.50, LongCachedInput: 0.05, LongCacheWrite5m: 0.625, LongCacheWrite1h: 1.0, LongOutput: 2.50,
	}}},
	"claude-haiku-4-5": {{price: claudePrice(1.0, 0.10, 5.0)}},

	// Gemini / Antigravity（输出价含思考 token，隐式缓存写入默认 1.25 倍；-tiered 与 Orchestrator 预设按元素本体推导，flash-worker 按 Gemini 4 Hydrogen）
	"gemini-4-carbon":         {{price: geminiPrice(4.0, 0.20, 20.0)}},
	"gemini-4-argon":          {{price: geminiPrice(4.0, 0.20, 20.0)}},
	"gemini-4-neon":           {{price: geminiPrice(3.0, 0.15, 15.0)}},
	"gemini-helium":           {{price: geminiPrice(1.5, 0.075, 7.5)}},
	"gemini-4-hydrogen":       {{price: geminiPrice(1.5, 0.075, 7.5)}},
	"gemini-flash-worker-agy": {{price: geminiPrice(1.5, 0.075, 7.5)}},
	"gemini-3.5-flash-lite":   {{price: geminiPrice(0.30, 0.03, 2.50)}},

	// OpenAI / Codex（来源：https://developers.openai.com/api/docs/pricing.md）
	// gpt-5.6-sol 已于 2026-12-02 下架，下架前价格按实测修正为 5 / 0.5 / 30（非旧促销价 4 / 0.4 / 20）。
	// gpt-5.2-codex / gpt-5.1-codex / gpt-5-codex 分别沿用同代 gpt-5.2 / gpt-5.1 / gpt-5 公开单价。
	// gpt-5.3-codex-spark（codex_bengalfox 独立桶）在官方 API 价目表无公开单价，暂不强行估算。
	"gpt-6.3-astra":     {{price: openaiLongPrice(8.0, 0.40, 10.0, 40.0, 272_000, 16.0, 0.80, 20.0, 60.0)}},
	"gpt-6.2-astra":     {{price: openaiLongPrice(8.0, 0.40, 10.0, 40.0, 272_000, 16.0, 0.80, 20.0, 60.0)}},
	"gpt-6.2-sol":       {{price: openaiLongPrice(2.0, 0.10, 2.50, 10.0, 272_000, 4.0, 0.20, 5.0, 15.0)}},
	"gpt-6.1-sol":       {{price: openaiLongPrice(2.0, 0.10, 2.50, 10.0, 272_000, 4.0, 0.20, 5.0, 15.0)}},
	"gpt-6.1-terra":     {{price: openaiLongPrice(1.0, 0.05, 1.25, 5.0, 272_000, 2.0, 0.10, 2.50, 7.50)}},
	"gpt-6-astra":       {{price: openaiLongPrice(10.0, 1.0, 12.5, 50.0, 272_000, 20.0, 2.0, 25.0, 75.0)}},
	"gpt-6-sol":         {{price: openaiLongPrice(2.0, 0.20, 2.50, 10.0, 272_000, 4.0, 0.40, 5.0, 15.0)}},
	"gpt-6-luna":        {{price: openaiLongPrice(0.10, 0.01, 0.125, 0.50, 272_000, 0.20, 0.02, 0.25, 0.75)}},
	"gpt-6-cyber":       {{price: openaiLongPrice(20.0, 2.0, 25.0, 100.0, 272_000, 40.0, 4.0, 50.0, 150.0)}},
	"gpt-5.6-sol":       {{price: openaiLongPrice(5.0, 0.50, 6.25, 30.0, 272_000, 10.0, 1.0, 12.5, 45.0)}},
	"gpt-5.6-terra":     {{price: openaiLongPrice(2.0, 0.20, 2.50, 12.0, 272_000, 4.0, 0.40, 5.0, 18.0)}},
	"gpt-5.6-luna":      {{price: openaiLongPrice(0.20, 0.02, 0.25, 1.20, 272_000, 0.40, 0.04, 0.50, 1.80)}},
	"gpt-5.6-cyber":     {{price: openaiLongPrice(12.5, 1.25, 15.625, 75.0, 0, 0, 0, 0, 0)}},
	"gpt-5.5":           {{price: openaiLongPrice(5.0, 0.50, 0, 30.0, 272_000, 10.0, 1.0, 0, 45.0)}},
	"gpt-5.5-pro":       {{price: openaiLongPrice(30.0, 30.0, 0, 180.0, 272_000, 60.0, 60.0, 0, 270.0)}},
	"gpt-5.5-cyber":     {{price: openaiPrice(12.5, 1.25, 75.0)}},
	"gpt-5.4":           {{price: openaiLongPrice(2.50, 0.25, 0, 15.0, 272_000, 5.0, 0.50, 0, 22.5)}},
	"gpt-5.4-mini":      {{price: openaiPrice(0.75, 0.075, 4.50)}},
	"gpt-5.4-nano":      {{price: openaiPrice(0.20, 0.02, 1.25)}},
	"gpt-5.4-pro":       {{price: openaiLongPrice(30.0, 30.0, 0, 180.0, 272_000, 60.0, 60.0, 0, 270.0)}},
	"gpt-5.3-codex":     {{price: openaiPrice(1.75, 0.175, 14.0)}},
	"gpt-5.2-codex":     {{price: openaiPrice(1.75, 0.175, 14.0)}},
	"gpt-5.2":           {{price: openaiPrice(1.75, 0.175, 14.0)}},
	"gpt-5.2-pro":       {{price: openaiPrice(21.0, 21.0, 168.0)}},
	"gpt-5.1":           {{price: openaiPrice(1.25, 0.125, 10.0)}},
	"gpt-5.1-codex":     {{price: openaiPrice(1.25, 0.125, 10.0)}},
	"gpt-5":             {{price: openaiPrice(1.25, 0.125, 10.0)}},
	"gpt-5-codex":       {{price: openaiPrice(1.25, 0.125, 10.0)}},
	"gpt-5-mini":        {{price: openaiPrice(0.25, 0.025, 2.0)}},
	"gpt-5-nano":        {{price: openaiPrice(0.05, 0.005, 0.40)}},
	"gpt-5-pro":         {{price: openaiPrice(15.0, 15.0, 120.0)}},
	"gpt-4.1":           {{price: openaiPrice(2.0, 0.50, 8.0)}},
	"gpt-4.1-mini":      {{price: openaiPrice(0.40, 0.10, 1.60)}},
	"gpt-4.1-nano":      {{price: openaiPrice(0.10, 0.025, 0.40)}},
	"gpt-4o":            {{price: openaiPrice(2.50, 1.25, 10.0)}},
	"gpt-4o-2024-05-13": {{price: openaiPrice(5.0, 5.0, 15.0)}},
	"gpt-4o-mini":       {{price: openaiPrice(0.15, 0.075, 0.60)}},
	"o3":                {{price: openaiPrice(2.0, 0.50, 8.0)}},
	"o3-pro":            {{price: openaiPrice(20.0, 20.0, 80.0)}},
	"o4-mini":           {{price: openaiPrice(1.10, 0.275, 4.40)}},
	"o3-mini":           {{price: openaiPrice(1.10, 0.55, 4.40)}},
	"o1":                {{price: openaiPrice(15.0, 7.50, 60.0)}},
	"o1-pro":            {{price: openaiPrice(150.0, 150.0, 600.0)}},
}

// agyElementBaseModel 记录 Antigravity 各元素在 basePrices 中的规范本体模型 ID。
var agyElementBaseModel = map[string]string{
	"carbon":   "gemini-4-carbon",
	"argon":    "gemini-4-argon",
	"neon":     "gemini-4-neon",
	"helium":   "gemini-helium",
	"hydrogen": "gemini-4-hydrogen",
}

var modelAliases = map[string]string{
	"codex-auto-review":        "gpt-5.4",
	"gpt-daybreak-blue-latest": "gpt-5.6-sol",
	"gpt-daybreak-red-latest":  "gpt-5.6-cyber",
	"flash-worker":             "gemini-flash-worker-agy",
}

func resolveAgyElementAlias(s string) (string, bool) {
	if base, ok := strings.CutSuffix(s, "-tiered"); ok {
		if canonical, found := agyElementBaseModel[base]; found {
			return canonical + "-tiered", true
		}
	}
	// 计价侧仅放行无版本号与已核实的 4 代写法，避免未知代际（如 gemini-5-*）被静默借价并跳过 RepriceMissing。
	if el, ver, tiered, ok := sessionproto.ParseGeminiElement(s); ok && (ver == "" || ver == "4") {
		if canonical, found := agyElementBaseModel[el.Key]; found {
			if tiered {
				return canonical + "-tiered", true
			}
			return canonical, true
		}
	}
	return "", false
}

func lookupBasePriceVersions(norm string) ([]versionedPrice, bool) {
	if versions, ok := basePrices[norm]; ok && len(versions) > 0 {
		return versions, true
	}
	// 仅对已知 Antigravity 元素模型的规范本体 ID 回退 -tiered，避免非元素模型带 -tiered 被误判为有价。
	if base, ok := strings.CutSuffix(norm, "-tiered"); ok {
		if el, ver, tiered, ok := sessionproto.ParseGeminiElement(base); ok && !tiered && (ver == "" || ver == "4") && agyElementBaseModel[el.Key] == base {
			if versions, ok := basePrices[base]; ok && len(versions) > 0 {
				return versions, true
			}
		}
	}
	// Orchestrator 仅接受规范键（例如 gemini-pro-orchestrator 而非 gemini-pro-orchestrator-carbon），与 agySubscriptionRule 保持一致。
	if normalized, ok := sessionproto.NormalizeOrchestratorModel(norm); ok && normalized == norm {
		if el, ok := sessionproto.OrchestratorPresetElement(norm, ""); ok {
			if canonical, found := agyElementBaseModel[el.Key]; found {
				if versions, ok := basePrices[canonical]; ok && len(versions) > 0 {
					return versions, true
				}
			}
		}
	}
	return nil, false
}

func normTool(tool string) string {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "antigravity", "agy":
		return "agy"
	case "codex", "openai":
		return "codex"
	case "claude", "anthropic":
		return "claude"
	default:
		return strings.ToLower(strings.TrimSpace(tool))
	}
}

func stripEffortSuffix(name string) string {
	// 计价还要认历史用量里的模式后缀，不据此推断模型支持的档位。
	if i := strings.LastIndexByte(name, '-'); i > 0 && sessionproto.IsCodexMode(name[i+1:]) {
		return name[:i]
	}
	if base, _, ok := sessionproto.SplitEffortVariant(name); ok {
		return base
	}
	return name
}

func collapseHyphens(s string) string {
	if !strings.ContainsAny(s, " \t_") && !strings.Contains(s, "--") && !strings.HasPrefix(s, "-") && !strings.HasSuffix(s, "-") {
		return s
	}
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '_' {
			return '-'
		}
		return r
	}, s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
}

// NormalizeModel 将不同来源（价格页展示名、API ID、带思考档位或日期后缀）的模型名归一为标准 ID。
func NormalizeModel(tool, model string) string {
	raw := strings.Trim(strings.TrimSpace(model), "`")
	if raw == "" {
		return ""
	}
	t := normTool(tool)
	if t == "" {
		t = inferTool(raw)
	}
	lower := strings.ToLower(raw)
	// 先处理 Antigravity Orchestrator 预设展示名与别名（括号里是系列名，不能按后缀剥掉）
	if norm, ok := sessionproto.NormalizeOrchestratorModel(lower); ok {
		return norm
	}
	if t == "agy" && strings.Contains(lower, "claude") {
		t = "claude"
	}
	stripped := lower
	if strings.ContainsAny(lower, "[(") {
		stripped = strings.TrimSpace(reBracketSuffix.ReplaceAllString(lower, ""))
	}
	if t == "claude" {
		return normalizeClaudeModel(stripped)
	}
	resolveKnown := func(s string) (string, bool) {
		if alias, ok := modelAliases[s]; ok {
			return alias, true
		}
		if norm, ok := sessionproto.NormalizeOrchestratorModel(s); ok {
			return norm, true
		}
		if canonical, ok := resolveAgyElementAlias(s); ok {
			return canonical, true
		}
		if _, ok := lookupBasePriceVersions(s); ok {
			return s, true
		}
		return "", false
	}
	resolveWithEffort := func(s string) (string, string, bool) {
		if resolved, ok := resolveKnown(s); ok {
			return resolved, s, true
		}
		s = stripEffortSuffix(s)
		if resolved, ok := resolveKnown(s); ok {
			return resolved, s, true
		}
		return "", s, false
	}
	name := collapseHyphens(stripped)
	resolved, next, ok := resolveWithEffort(name)
	if ok {
		return resolved
	}
	name = next
	if n := len(name); n >= 9 && name[n-1] >= '0' && name[n-1] <= '9' {
		if trimmed := reTrailingDate.ReplaceAllString(name, ""); trimmed != "" && trimmed != name {
			resolved, next, ok = resolveWithEffort(trimmed)
			if ok {
				return resolved
			}
			name = next
		}
	}
	return name
}

func normalizeClaudeModel(stripped string) string {
	name := collapseHyphens(strings.ReplaceAll(stripped, ".", "-"))
	name = stripEffortSuffix(name)
	name = reTrailingDate.ReplaceAllString(name, "")
	return stripEffortSuffix(name)
}

// ModelKey 返回用于价格表匹配与跨写法对齐的模型对比键。
// claude 将展示名与 API ID 同归为「家族+数字」（如 opus41）；其余工具返回归一模型名。
func ModelKey(tool, model string) string {
	norm := NormalizeModel(tool, model)
	if norm == "" {
		return ""
	}
	if normTool(tool) == "claude" || strings.HasPrefix(norm, "claude-") {
		var letters strings.Builder
		for _, w := range reLetters.FindAllString(norm, -1) {
			if w != "claude" {
				letters.WriteString(w)
			}
		}
		return letters.String() + strings.Join(reDigits.FindAllString(norm, -1), "")
	}
	return norm
}

func inferTool(model string) string {
	lower := strings.ToLower(model)
	switch {
	case strings.Contains(lower, "claude"):
		return "claude"
	case strings.Contains(lower, "gemini"),
		strings.Contains(lower, "orchestrator"),
		strings.Contains(lower, "flash-worker"),
		sessionproto.HasAgyElementToken(lower):
		return "agy"
	default:
		return "codex"
	}
}

// BuiltInPriceRow 描述内建静态价目表里一条 (模型, 档位) 在时刻 at 生效的订阅等值单价（美元/百万 token）。
// 当工具规则启用长上下文加价且模型存在 LongThreshold 时，Long* 字段填充超阈值单价。
type BuiltInPriceRow struct {
	Model            string
	Tier             string
	Input            float64
	CachedInput      float64
	CacheWrite5m     float64
	CacheWrite1h     float64
	Output           float64
	LongThreshold    int64
	LongInput        float64
	LongCachedInput  float64
	LongCacheWrite5m float64
	LongCacheWrite1h float64
	LongOutput       float64
	ValidFrom        time.Time
}

func roundRate(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}

func lookupVersionedPrice(norm string, at time.Time) (versionedPrice, bool) {
	versions, ok := lookupBasePriceVersions(norm)
	if !ok {
		return versionedPrice{}, false
	}
	if at.IsZero() {
		return versions[len(versions)-1], true
	}
	picked := versions[0]
	for _, v := range versions {
		if !v.validFrom.After(at) {
			picked = v
		}
	}
	return picked, true
}

func matchesBuiltInTool(t, model string) bool {
	inferred := inferTool(model)
	switch t {
	case "codex":
		return inferred == "codex"
	case "agy":
		return inferred == "agy" || inferred == "claude"
	default:
		return false
	}
}

// BuiltInModelCount 返回指定工具（codex / agy）内建价目表覆盖的模型数，不展开档位或算价。
func BuiltInModelCount(tool string) int {
	t := normTool(tool)
	if t != "codex" && t != "agy" {
		return 0
	}
	n := 0
	for model, versions := range basePrices {
		if len(versions) > 0 && matchesBuiltInTool(t, model) {
			n++
		}
	}
	return n
}

// BuiltInPrices 返回指定工具（codex / agy）在时刻 at 生效的内建订阅等值价目表，按模型名升序、档位固定顺序排列。
// agy 同时包含 Gemini 与挂在 claude_gpt 额度池下的 Anthropic 静态价格表；codex 除 standard 外附带模型实际支持的 fast / ultrafast 档。
func BuiltInPrices(tool string, at time.Time) []BuiltInPriceRow {
	t := normTool(tool)
	if t != "codex" && t != "agy" {
		return nil
	}
	models := slices.Sorted(maps.Keys(basePrices))
	rows := make([]BuiltInPriceRow, 0, len(models))
	for _, model := range models {
		if !matchesBuiltInTool(t, model) {
			continue
		}
		vp, ok := lookupVersionedPrice(model, at)
		if !ok {
			continue
		}
		tiers := []string{"standard"}
		if t == "codex" {
			if codexFastFactor(model, false) != 1.0 {
				tiers = append(tiers, "fast")
			}
			if codexUltrafastFactor(model, at, false) != 1.0 {
				tiers = append(tiers, "ultrafast")
			}
		}
		validFrom := vp.validFrom
		if t == "agy" {
			if _, stepAt, ok := agyCarbonStep(model, at); ok && stepAt.After(validFrom) {
				validFrom = stepAt
			}
		}
		for _, tier := range tiers {
			rule := SubscriptionRuleForNormalized(t, model, tier, at)
			in, cached, w5m, w1h, out := effectiveRates(vp.price, rule, 0)
			row := BuiltInPriceRow{
				Model:        model,
				Tier:         tier,
				Input:        roundRate(in),
				CachedInput:  roundRate(cached),
				CacheWrite5m: roundRate(w5m),
				CacheWrite1h: roundRate(w1h),
				Output:       roundRate(out),
				ValidFrom:    validFrom,
			}
			if rule.LongContextPremium && vp.price.LongThreshold > 0 {
				lin, lcached, lw5m, lw1h, lout := effectiveRates(vp.price, rule, vp.price.LongThreshold+1)
				row.LongThreshold = vp.price.LongThreshold
				row.LongInput = roundRate(lin)
				row.LongCachedInput = roundRate(lcached)
				row.LongCacheWrite5m = roundRate(lw5m)
				row.LongCacheWrite1h = roundRate(lw1h)
				row.LongOutput = roundRate(lout)
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// LookupBasePrice 查询模型在时刻 at 生效的官方 API 基础单价；at 为零值时取最新版本。
func LookupBasePrice(tool, model string, at time.Time) (ModelPrice, bool) {
	return LookupBasePriceNormalized(NormalizeModel(tool, model), at)
}

// LookupBasePriceNormalized 按已归一化的模型名查询时刻 at 生效的官方 API 基础单价；at 为零值时取最新版本。
func LookupBasePriceNormalized(norm string, at time.Time) (ModelPrice, bool) {
	vp, ok := lookupVersionedPrice(norm, at)
	if !ok {
		return ModelPrice{}, false
	}
	return vp.price, true
}

func priceOf(model string) (ModelPrice, bool) {
	return LookupBasePrice(inferTool(model), model, time.Time{})
}

// estimateCost 是模型 model 的一次请求按官方标价估算的美元数。模型不在表里或 usage 为空时 ok 为 false。
func estimateCost(model string, u *apiUsage) (usd float64, ok bool) {
	p, ok := priceOf(model)
	if !ok {
		return 0, false
	}
	t, ok := u.tokens()
	if !ok {
		return 0, false
	}
	var shortLived int64
	if u.CacheCreation != nil {
		shortLived = orZero(u.CacheCreation.Ephemeral5m)
	}
	return costOfTokens(p, t, shortLived, u.Speed == "fast"), true
}

func estimateTokensCost(model string, t Tokens) (float64, bool) {
	p, ok := priceOf(model)
	if !ok || t.Total() <= 0 {
		return 0, false
	}
	return costOfTokens(p, t, 0, false), true
}

func costOfTokens(p ModelPrice, t Tokens, shortLived int64, fast bool) float64 {
	write5m := min(max(shortLived, 0), t.CacheWrite)
	writeRest := t.CacheWrite - write5m
	standard := float64(t.Input)*p.Input +
		float64(t.Output)*p.Output +
		float64(t.CacheRead)*p.CachedInput +
		float64(write5m)*p.CacheWrite5m +
		float64(writeRest)*p.CacheWrite1h
	if fast {
		standard *= 2
	}
	return standard / 1_000_000
}
