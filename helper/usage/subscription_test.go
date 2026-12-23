package usage

import (
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestNormalizeModelAndKeys(t *testing.T) {
	cases := []struct {
		tool     string
		input    string
		wantNorm string
		wantKey  string
	}{
		{"claude", "Claude Fable 5.2", "claude-fable-5-2", "fable52"},
		{"claude", "Claude Mythos 5.2 (limited availability)", "claude-mythos-5-2", "mythos52"},
		{"claude", "Claude Opus 4.1 (retired, except on Bedrock)", "claude-opus-4-1", "opus41"},
		{"claude", "claude-opus-4-1-20250805", "claude-opus-4-1", "opus41"},
		{"claude", "claude-sonnet-4-6[1m]", "claude-sonnet-4-6", "sonnet46"},
		{"claude", "claude-opus-5-5-high", "claude-opus-5-5", "opus55"},
		{"claude", "Claude Haiku 5.5 (for prompts up to 100,000 tokens)", "claude-haiku-5-5", "haiku55"},
		{"codex", "GPT-5.4", "gpt-5.4", "gpt-5.4"},
		{"codex", "GPT-5.3 Codex", "gpt-5.3-codex", "gpt-5.3-codex"},
		{"codex", "gpt-5.4 (<272K context length)", "gpt-5.4", "gpt-5.4"},
		{"codex", "gpt-5.4-high", "gpt-5.4", "gpt-5.4"},
		{"codex", "gpt-5.4-2026-03-05", "gpt-5.4", "gpt-5.4"},
		{"codex", "gpt-4o-2024-05-13", "gpt-4o-2024-05-13", "gpt-4o-2024-05-13"},
		{"codex", "codex-auto-review", "gpt-5.4", "gpt-5.4"},
		{"codex", "gpt-daybreak-blue-latest", "gpt-5.6-sol", "gpt-5.6-sol"},
		{"codex", "gpt-daybreak-red-latest", "gpt-5.6-cyber", "gpt-5.6-cyber"},
		{"codex", "gpt-5.3-codex-spark", "gpt-5.3-codex-spark", "gpt-5.3-codex-spark"},
		{"agy", "Gemini 4 Neon (XHigh)", "gemini-4-neon", "gemini-4-neon"},
		{"agy", "Gemini Helium (High)", "gemini-helium", "gemini-helium"},
		{"agy", "Gemini Helium Tiered (XHigh)", "gemini-helium-tiered", "gemini-helium-tiered"},
		{"agy", "gemini-helium-tiered-xhigh", "gemini-helium-tiered", "gemini-helium-tiered"},
		{"agy", "helium-tiered", "gemini-helium-tiered", "gemini-helium-tiered"},
		{"agy", "gemini-4-helium-high", "gemini-helium", "gemini-helium"},
		{"agy", "gemini-4-helium-tiered-xhigh", "gemini-helium-tiered", "gemini-helium-tiered"},
		{"agy", "Gemini 4 Hydrogen Tiered (High)", "gemini-4-hydrogen-tiered", "gemini-4-hydrogen-tiered"},
		{"agy", "hydrogen-tiered", "gemini-4-hydrogen-tiered", "gemini-4-hydrogen-tiered"},
		{"agy", "flash-worker", "gemini-flash-worker-agy", "gemini-flash-worker-agy"},
		{"agy", "Orchestrator (Carbon)", "gemini-pro-orchestrator", "gemini-pro-orchestrator"},
		{"agy", "Orchestrator (Neon)", "gemini-pro-orchestrator-neon", "gemini-pro-orchestrator-neon"},
		{"agy", "Orchestrator (Argon)", "gemini-pro-orchestrator-argon", "gemini-pro-orchestrator-argon"},
		{"agy", "Orchestrator (Helium)", "gemini-pro-orchestrator-helium", "gemini-pro-orchestrator-helium"},
		{"agy", "orchestrator-helium", "gemini-pro-orchestrator-helium", "gemini-pro-orchestrator-helium"},
		{"agy", "orchestrator_carbon", "gemini-pro-orchestrator", "gemini-pro-orchestrator"},
		{"agy", "Orchestrator Carbon", "gemini-pro-orchestrator", "gemini-pro-orchestrator"},
		{"agy", "orchestrator-neon-high", "gemini-pro-orchestrator-neon", "gemini-pro-orchestrator-neon"},
		{"agy", "orchestrator-argon-20261201", "gemini-pro-orchestrator-argon", "gemini-pro-orchestrator-argon"},
		{"agy", "orchestrator-carbon[1m]", "gemini-pro-orchestrator", "gemini-pro-orchestrator"},
		{"agy", "gemini-pro-orchestrator-carbon-high", "gemini-pro-orchestrator", "gemini-pro-orchestrator"},
		{"agy", "Claude Opus 5.5 (Low)", "claude-opus-5-5", "opus55"},
		{"agy", "GPT-OSS 120B (Medium)", "gpt-oss-120b", "gpt-oss-120b"},
	}
	for _, tc := range cases {
		if got := NormalizeModel(tc.tool, tc.input); got != tc.wantNorm {
			t.Errorf("NormalizeModel(%q, %q) = %q, want %q", tc.tool, tc.input, got, tc.wantNorm)
		}
		if got := ModelKey(tc.tool, tc.input); got != tc.wantKey {
			t.Errorf("ModelKey(%q, %q) = %q, want %q", tc.tool, tc.input, got, tc.wantKey)
		}
	}
}

func TestPoolOf(t *testing.T) {
	cases := []struct {
		tool, model, tier string
		want              PoolInfo
	}{
		{"claude", "claude-opus-5-5", "standard", PoolInfo{"seven_day", true}},
		{"claude", "claude-opus-5-5", "", PoolInfo{"seven_day", true}},
		{"claude", "claude-opus-5-5", "fast", PoolInfo{"extra_usage", false}},
		{"claude", "claude-fable-5-2", "FAST", PoolInfo{"extra_usage", false}},
		{"codex", "gpt-5.4", "standard", PoolInfo{"codex", true}},
		{"codex", "gpt-6-astra", "fast", PoolInfo{"codex", true}},
		{"codex", "gpt-5.3-codex-spark", "standard", PoolInfo{"codex_bengalfox", true}},
		{"agy", "gemini-4-neon-high", "", PoolInfo{"gemini", true}},
		{"agy", "gemini-helium-tiered-xhigh", "", PoolInfo{"gemini", true}},
		{"agy", "gemini-3.8-flash-high", "", PoolInfo{"gemini", true}},
		{"agy", "Orchestrator (Carbon)", "", PoolInfo{"gemini", true}},
		{"agy", "claude-opus-5-5-low", "", PoolInfo{"claude_gpt", true}},
		{"agy", "claude-sonnet-5-5-high", "", PoolInfo{"claude_gpt", true}},
		{"agy", "gpt-oss-120b-medium", "", PoolInfo{"claude_gpt", true}},
	}
	for _, tc := range cases {
		if got := PoolOf(tc.tool, tc.model, tc.tier); got != tc.want {
			t.Errorf("PoolOf(%q, %q, %q) = %+v, want %+v", tc.tool, tc.model, tc.tier, got, tc.want)
		}
	}
	for _, model := range []string{"Neon", "Helium", "Carbon", "Argon", "hydrogen-tiered"} {
		if got := inferTool(model); got != "agy" {
			t.Errorf("inferTool(%q) = %q, want agy", model, got)
		}
	}
}

func TestAgyCarbonEffectiveDateAndMultipliers(t *testing.T) {
	toks := TokenCounts{FreshInput: 1_000_000, CachedInput: 1_000_000, Output: 100_000}
	before := time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)
	after := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	// Carbon: 2026-11-30 为 1.5x，2026-12-01 起为 3x（含 -tiered 与 Orchestrator (Carbon)）
	baseCarbon := (1_000_000*4.0 + 1_000_000*0.20 + 100_000*20.0) / 1e6
	for _, model := range []string{"gemini-4-carbon-high", "gemini-4-carbon-tiered-high", "carbon-tiered", "gemini-pro-orchestrator", "Orchestrator (Carbon)"} {
		gotBefore, ok := EstimateSubscriptionCost("agy", model, "standard", toks, before, false)
		if !ok || math.Abs(gotBefore-baseCarbon*1.5) > 1e-12 {
			t.Fatalf("%s before = %v (ok=%v), want %v", model, gotBefore, ok, baseCarbon*1.5)
		}
		gotAfter, ok := EstimateSubscriptionCost("agy", model, "standard", toks, after, false)
		if !ok || math.Abs(gotAfter-baseCarbon*3.0) > 1e-12 {
			t.Fatalf("%s after = %v (ok=%v), want %v", model, gotAfter, ok, baseCarbon*3.0)
		}
	}

	// Neon x1，Helium / Hydrogen（含 tiered、flash-worker 与 Orchestrator (Helium)）按 $1.5 / $0.075 / $7.5 与 x1 计价
	gotNeon, ok := EstimateSubscriptionCost("agy", "gemini-4-neon-xhigh", "standard", toks, after, false)
	wantNeon := (1_000_000*3.0 + 1_000_000*0.15 + 100_000*15.0) / 1e6
	if !ok || math.Abs(gotNeon-wantNeon) > 1e-12 {
		t.Fatalf("Neon = %v (ok=%v), want %v", gotNeon, ok, wantNeon)
	}
	wantMidTier := (1_000_000*1.5 + 1_000_000*0.075 + 100_000*7.5) / 1e6
	for _, model := range []string{
		"gemini-helium", "gemini-helium-tiered-xhigh", "helium-tiered",
		"gemini-4-helium-high", "gemini-4-helium-tiered-xhigh",
		"gemini-pro-orchestrator-helium", "Orchestrator (Helium)",
		"gemini-4-hydrogen", "gemini-4-hydrogen-tiered-high", "hydrogen-tiered",
		"gemini-pro-orchestrator-hydrogen", "gemini-flash-worker-agy", "flash-worker",
	} {
		got, ok := EstimateSubscriptionCost("agy", model, "standard", toks, after, false)
		if !ok || math.Abs(got-wantMidTier) > 1e-12 {
			t.Fatalf("%s = %v (ok=%v), want %v", model, got, ok, wantMidTier)
		}
	}

	// 守卫：sessionproto.AgyElements() 中的每个元素都必须能查到本体、-tiered 与 Orchestrator 基础单价及一致的订阅倍率
	for _, el := range sessionproto.AgyElements() {
		canonical, ok := agyElementBaseModel[el.Key]
		if !ok {
			t.Fatalf("AgyElement %q 缺少 agyElementBaseModel 映射", el.Key)
		}
		basePrice, ok := LookupBasePrice("agy", canonical, after)
		if !ok {
			t.Fatalf("AgyElement %q (%s) 缺少基础单价", el.Key, canonical)
		}
		baseRule := SubscriptionRuleFor("agy", canonical, "standard", after)
		for _, variant := range []string{canonical + "-tiered", el.Key + "-tiered", "Orchestrator (" + el.Name + ")"} {
			if got, ok := LookupBasePrice("agy", variant, after); !ok || got != basePrice {
				t.Fatalf("AgyElement %q 变体 %q 单价 = (%+v, %v), want (%+v, true)", el.Key, variant, got, ok, basePrice)
			}
			if gotRule := SubscriptionRuleFor("agy", variant, "standard", after); gotRule.ModelFactor != baseRule.ModelFactor {
				t.Fatalf("AgyElement %q 变体 %q 倍率 = %v, want %v", el.Key, variant, gotRule.ModelFactor, baseRule.ModelFactor)
			}
		}
	}

	// 守卫：非元素模型的 -tiered、未知代际与非规范 Orchestrator 键不得误命中定价
	for _, tc := range []struct{ tool, model string }{
		{"codex", "gpt-6.2-astra-tiered"},
		{"claude", "claude-sonnet-5-5-tiered"},
		{"agy", "gemini-3.5-flash-lite-tiered"},
		{"agy", "gemini-flash-worker-agy-tiered"},
		{"agy", "gemini-5-helium"},
		{"agy", "gemini-5-carbon"},
		{"agy", "gemini-3.5-neon"},
	} {
		if _, ok := LookupBasePrice(tc.tool, tc.model, after); ok {
			t.Errorf("LookupBasePrice(%q, %q) 不应命中", tc.tool, tc.model)
		}
	}
	if _, ok := LookupBasePriceNormalized("gemini-pro-orchestrator-carbon", after); ok {
		t.Error("LookupBasePriceNormalized(gemini-pro-orchestrator-carbon) 不应绕过规范键命中")
	}

	// agy 下 claude_gpt 池按 1x 计，不套用 Claude Code 订阅倍率
	gotAgySonnet, ok := EstimateSubscriptionCost("agy", "claude-sonnet-5-5-high", "standard", toks, after, false)
	wantAgySonnet := (1_000_000*2.0 + 1_000_000*0.10 + 100_000*10.0) / 1e6
	if !ok || math.Abs(gotAgySonnet-wantAgySonnet) > 1e-12 {
		t.Fatalf("agy Sonnet 5.5 = %v (ok=%v), want %v", gotAgySonnet, ok, wantAgySonnet)
	}
}

func TestCodexSubscriptionRulesAndPricing(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	// 1. 免长上下文加价（>272K tokens 仍按短上下文价）与免缓存写费（CacheWrite5m/1h 不计费）、Reasoning 不重复计价
	longToks := TokenCounts{
		FreshInput:   300_000,
		CachedInput:  200_000,
		CacheWrite5m: 100_000,
		CacheWrite1h: 50_000,
		Output:       10_000,
		Reasoning:    4_000,
	}
	gotAstra, ok := EstimateSubscriptionCost("codex", "gpt-6-astra", "standard", longToks, at, false)
	wantAstra := (300_000*10.0 + 200_000*1.0 + 10_000*50.0) / 1e6
	if !ok || math.Abs(gotAstra-wantAstra) > 1e-12 {
		t.Fatalf("gpt-6-astra standard long = %v (ok=%v), want %v", gotAstra, ok, wantAstra)
	}

	// 2. 6/6.1 代模型 fast 档按 2.5x 计（API 为 2x）；覆盖自定义 PriceBook 基础价叠加路径
	gotAstraFast, ok := EstimateSubscriptionCost("codex", "gpt-6-astra", "fast", longToks, at, false)
	if !ok || math.Abs(gotAstraFast-wantAstra*2.5) > 1e-12 {
		t.Fatalf("gpt-6-astra fast = %v (ok=%v), want %v", gotAstraFast, ok, wantAstra*2.5)
	}
	rule61 := SubscriptionRuleFor("codex", "gpt-6.1-terra", "fast", at)
	if rule61.TierFactor != 2.5 || rule61.LongContextPremium || rule61.CacheWriteFactor != 0 {
		t.Fatalf("gpt-6.1 fast rule = %+v, want TierFactor=2.5 LongContextPremium=false CacheWriteFactor=0", rule61)
	}

	// 速度档倍率照官方订阅内额度一栏：6.2、6.3 代 fast 2x，6.2 代 ultrafast 6x，6、6.1 代 ultrafast 8x，不支持的模型统一 1x
	for _, tc := range []struct {
		model, tier string
		want        float64
	}{
		{"gpt-6.3-astra", "priority", 2},
		{"gpt-6.2-sol", "fast", 2},
		{"gpt-6.1-terra", "priority", 2.5},
		{"gpt-5.5", "priority", 2.5},
		{"gpt-5-mini", "priority", 1.8},
		{"gpt-4.1", "priority", 1.75},
		{"gpt-4o", "priority", 1.7},
		{"gpt-6-cyber", "priority", 1},
		{"gpt-5.5-pro", "priority", 1},
		{"gpt-5.4-nano", "priority", 1},
		{"o3-pro", "priority", 1},
		{"gpt-6.3-sol", "priority", 1},
		{"gpt-6.2-astra", "ultrafast", 6},
		{"gpt-6.2-sol", "Ultrafast", 6},
		{"gpt-6-astra", "ultrafast", 8},
		{"gpt-6.1-sol", "ultrafast", 8},
		{"gpt-6.3-astra", "ultrafast", 1},
		{"gpt-6.1-terra", "ultrafast", 1},
		{"gpt-6-cyber", "ultrafast", 1},
		{"gpt-4o", "ultrafast", 1},
		{"o3", "ultrafast", 1},
		{"gpt-6.3-sol", "ultrafast", 1},
		{"gpt-5.6-luna", "ultrafast", 1},
		{"gpt-6.2-sol", "default", 1},
	} {
		if got := SubscriptionRuleFor("codex", tc.model, tc.tier, at).TierFactor; got != tc.want {
			t.Errorf("%s %s 倍率 = %v，应为 %v", tc.model, tc.tier, got, tc.want)
		}
	}
	if gotAutoUltra, ok := EstimateSubscriptionCost("codex", "gpt-6.2-astra", "ultrafast", longToks, at, true); !ok || gotAutoUltra != 0 {
		t.Fatalf("codex ultrafast autoApproved = (%v, %v), want (0, true)", gotAutoUltra, ok)
	}

	// 3. gpt-5.6-sol 修正单价为 5 / 0.5 / 30（非旧 4 / 0.4 / 20）
	solToks := TokenCounts{FreshInput: 1_000_000, CachedInput: 1_000_000, Output: 100_000}
	gotSol, ok := EstimateSubscriptionCost("codex", "gpt-5.6-sol", "standard", solToks, time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), false)
	wantSol := (1_000_000*5.0 + 1_000_000*0.50 + 100_000*30.0) / 1e6
	if !ok || math.Abs(gotSol-wantSol) > 1e-12 {
		t.Fatalf("gpt-5.6-sol = %v (ok=%v), want %v", gotSol, ok, wantSol)
	}

	// 4. ChatGPT 登录下自动审批免费
	gotAuto, ok := EstimateSubscriptionCost("codex", "gpt-5.4", "standard", longToks, at, true)
	if !ok || gotAuto != 0 {
		t.Fatalf("codex autoApproved = %v (ok=%v), want 0 true", gotAuto, ok)
	}

	// 5. codex-auto-review 归一至 gpt-5.4
	gotReview, ok := EstimateSubscriptionCost("codex", "codex-auto-review", "standard", solToks, at, false)
	want54 := (1_000_000*2.50 + 1_000_000*0.25 + 100_000*15.0) / 1e6
	if !ok || math.Abs(gotReview-want54) > 1e-12 {
		t.Fatalf("codex-auto-review = %v (ok=%v), want %v", gotReview, ok, want54)
	}

	// 6. GPT-6.2 现役模型：gpt-6.2-astra 订阅倍率 1.5x，gpt-6.2-sol 按 1x 计
	got62Astra, ok := EstimateSubscriptionCost("codex", "gpt-6.2-astra", "standard", solToks, at, false)
	want62Astra := (1_000_000*8.0 + 1_000_000*0.40 + 100_000*40.0) / 1e6 * 1.5
	if !ok || math.Abs(got62Astra-want62Astra) > 1e-12 {
		t.Fatalf("gpt-6.2-astra = %v (ok=%v), want %v", got62Astra, ok, want62Astra)
	}
	got62Sol, ok := EstimateSubscriptionCost("codex", "gpt-6.2-sol", "standard", solToks, at, false)
	want62Sol := (1_000_000*2.0 + 1_000_000*0.10 + 100_000*10.0) / 1e6
	if !ok || math.Abs(got62Sol-want62Sol) > 1e-12 {
		t.Fatalf("gpt-6.2-sol = %v (ok=%v), want %v", got62Sol, ok, want62Sol)
	}

	// 7. gpt-6.3-astra 与 6.2 的 API 基础单价相同，订阅倍率单独校准
	got63Astra, ok := EstimateSubscriptionCost("codex", "gpt-6.3-astra", "standard", solToks, at, false)
	want63Astra := (1_000_000*8.0 + 1_000_000*0.40 + 100_000*40.0) / 1e6 * 0.55
	if !ok || math.Abs(got63Astra-want63Astra) > 1e-12 {
		t.Fatalf("gpt-6.3-astra = %v (ok=%v), want %v", got63Astra, ok, want63Astra)
	}
}

func TestClaudeSubscriptionMultipliersAndExtraUsage(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	toks := TokenCounts{
		FreshInput:   100_000,
		CachedInput:  1_000_000,
		CacheWrite5m: 10_000,
		CacheWrite1h: 20_000,
		Output:       50_000,
	}

	// Opus 5.5 x1（缓存读 0.05x = $0.20）
	opusWant := (100_000*4.0 + 1_000_000*0.20 + 10_000*5.0 + 20_000*8.0 + 50_000*20.0) / 1e6
	gotOpus, ok := EstimateSubscriptionCost("claude", "claude-opus-5-5-20261001", "standard", toks, at, false)
	if !ok || math.Abs(gotOpus-opusWant) > 1e-12 {
		t.Fatalf("Opus 5.5 = %v (ok=%v), want %v", gotOpus, ok, opusWant)
	}

	// Sonnet 5.5 x1.35（缓存读 0.05x = $0.10）
	sonnetAPI := (100_000*2.0 + 1_000_000*0.10 + 10_000*2.50 + 20_000*4.0 + 50_000*10.0) / 1e6
	gotSonnet, ok := EstimateSubscriptionCost("claude", "Claude Sonnet 5.5", "standard", toks, at, false)
	if !ok || math.Abs(gotSonnet-sonnetAPI*1.35) > 1e-12 {
		t.Fatalf("Sonnet 5.5 = %v (ok=%v), want %v", gotSonnet, ok, sonnetAPI*1.35)
	}

	// Fable 5.2 与 Mythos 5.2 别名均按 x2.6（按 4 周期高缓存真实长会话纯净区间实测校准）
	fableAPI := (100_000*8.0 + 1_000_000*0.20 + 10_000*10.0 + 20_000*16.0 + 50_000*40.0) / 1e6
	for _, m := range []string{"claude-fable-5-2", "claude-mythos-5-2", "Claude Mythos 5.2 (limited availability)"} {
		gotFable, ok := EstimateSubscriptionCost("claude", m, "standard", toks, at, false)
		if !ok || math.Abs(gotFable-fableAPI*2.6) > 1e-12 {
			t.Fatalf("%s = %v (ok=%v), want %v", m, gotFable, ok, fableAPI*2.6)
		}
	}

	// 旧系 4.x 保留 API 0.1x 缓存读价（Opus 4.8 input=$5 cached=$0.5）
	opus48Want := (100_000*5.0 + 1_000_000*0.50 + 10_000*6.25 + 20_000*10.0 + 50_000*25.0) / 1e6
	gotOpus48, ok := EstimateSubscriptionCost("claude", "claude-opus-4-8", "standard", toks, at, false)
	if !ok || math.Abs(gotOpus48-opus48Want) > 1e-12 {
		t.Fatalf("Opus 4.8 = %v (ok=%v), want %v", gotOpus48, ok, opus48Want)
	}

	// CachedInputFactor 独立可配：调整后只影响缓存读项
	baseOpus, _ := LookupBasePrice("claude", "claude-opus-5-5", at)
	ruleCustom := SubscriptionRuleFor("claude", "claude-opus-5-5", "standard", at)
	ruleCustom.CachedInputFactor = 0.62
	parts := ApplySubscriptionParts(baseOpus, ruleCustom, toks, false)
	wantCached := float64(1_000_000) * 0.20 * 0.62 / 1e6
	if math.Abs(parts.CacheRead-wantCached) > 1e-12 {
		t.Fatalf("custom CacheRead = %v, want %v", parts.CacheRead, wantCached)
	}
	totalParts := parts.FreshInput + parts.CacheRead + parts.CacheWrite + parts.Output
	if got := ApplySubscriptionCost(baseOpus, ruleCustom, toks, false); math.Abs(got-totalParts) > 1e-12 {
		t.Fatalf("ApplySubscriptionCost = %v, sum(parts) = %v", got, totalParts)
	}

	// fast 模式：归 extra_usage 非订阅池，仍按官方 API fast 2x 计价供日报与分段使用
	if p := PoolOf("claude", "claude-opus-5-5", "fast"); p.LimitID != "extra_usage" || p.InSubscriptionPool {
		t.Fatalf("Claude fast pool = %+v, want extra_usage non-subscription", p)
	}
	gotFast, ok := EstimateSubscriptionCost("claude", "claude-opus-5-5", "fast", toks, at, false)
	if !ok || math.Abs(gotFast-opusWant*2.0) > 1e-12 {
		t.Fatalf("Claude fast = %v (ok=%v), want %v", gotFast, ok, opusWant*2.0)
	}

	// Haiku 5.5 超过 100K 启用长上下文单价
	haikuLong := TokenCounts{FreshInput: 100_001, Output: 1000}
	gotHaiku, ok := EstimateSubscriptionCost("claude", "claude-haiku-5-5", "standard", haikuLong, at, false)
	wantHaiku := (100_001*0.50 + 1000*2.50) / 1e6
	if !ok || math.Abs(gotHaiku-wantHaiku) > 1e-12 {
		t.Fatalf("Haiku 5.5 >100K = %v (ok=%v), want %v", gotHaiku, ok, wantHaiku)
	}
}

func TestEstimateCodexCostSplitsSubscriptionAPIAndRelay(t *testing.T) {
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	shortToks := TokenCounts{FreshInput: 100_000, CachedInput: 50_000, CacheWrite5m: 10_000, Output: 10_000}

	// 1. 订阅会员：gpt-6.2-astra 乘 1.5x、免缓存写、自动审批归零
	subCost, ok := EstimateCodexCost(CodexBillingSubscription, "gpt-6.2-astra", "standard", shortToks, at, false)
	wantSub := (100_000*8.0 + 50_000*0.40 + 10_000*40.0) / 1e6 * 1.5
	if !ok || math.Abs(subCost-wantSub) > 1e-12 {
		t.Fatalf("subscription gpt-6.2-astra = %v (ok=%v), want %v", subCost, ok, wantSub)
	}
	if freeSub, ok := EstimateCodexCost(CodexBillingSubscription, "gpt-6.2-astra", "standard", shortToks, at, true); !ok || freeSub != 0 {
		t.Fatalf("subscription autoApproved = %v (ok=%v), want 0", freeSub, ok)
	}

	// 2. 官方 API Key：1.0x 基础单价、计入缓存写、自动审批不免除、超过 272K 启用长上下文加价
	apiCost, ok := EstimateCodexCost(CodexBillingAPI, "gpt-6.2-astra", "standard", shortToks, at, true)
	wantAPI := (100_000*8.0 + 50_000*0.40 + 10_000*10.0 + 10_000*40.0) / 1e6
	if !ok || math.Abs(apiCost-wantAPI) > 1e-12 {
		t.Fatalf("api gpt-6.2-astra = %v (ok=%v), want %v", apiCost, ok, wantAPI)
	}
	longToks := TokenCounts{FreshInput: 300_000, Output: 10_000}
	apiLong, ok := EstimateCodexCost(CodexBillingAPI, "gpt-6.2-astra", "standard", longToks, at, false)
	wantAPILong := (300_000*16.0 + 10_000*60.0) / 1e6
	if !ok || math.Abs(apiLong-wantAPILong) > 1e-12 {
		t.Fatalf("api >272K = %v (ok=%v), want %v", apiLong, ok, wantAPILong)
	}

	// 3. API 速度档倍率：gpt-6-astra Fast 为 2x（订阅为 2.5x）、Ultrafast 为 6x（订阅为 8x）；gpt-6.2-astra Ultrafast 2027-03-01T08:00:00Z 前 3x、后 6x
	oneM := TokenCounts{FreshInput: 100_000}
	if got, ok := EstimateCodexCost(CodexBillingAPI, "gpt-6-astra", "priority", oneM, at, false); !ok || math.Abs(got-1.0*2.0) > 1e-12 {
		t.Fatalf("api gpt-6-astra fast = %v (ok=%v), want 2.0", got, ok)
	}
	if got, ok := EstimateCodexCost(CodexBillingAPI, "gpt-6-astra", "ultrafast", oneM, at, false); !ok || math.Abs(got-1.0*6.0) > 1e-12 {
		t.Fatalf("api gpt-6-astra ultrafast = %v (ok=%v), want 6.0", got, ok)
	}
	if got, ok := EstimateCodexCost(CodexBillingAPI, "gpt-6.2-astra", "ultrafast", oneM, time.Date(2027, 3, 1, 7, 59, 59, 0, time.UTC), false); !ok || math.Abs(got-0.8*3.0) > 1e-12 {
		t.Fatalf("api gpt-6.2-astra ultrafast promo = %v (ok=%v), want 2.4", got, ok)
	}
	if got, ok := EstimateCodexCost(CodexBillingAPI, "gpt-6.2-astra", "ultrafast", oneM, time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC), false); !ok || math.Abs(got-0.8*6.0) > 1e-12 {
		t.Fatalf("api gpt-6.2-astra ultrafast full = %v (ok=%v), want 4.8", got, ok)
	}

	// 4. 第三方中转：无论模型名是否带前缀均不估价
	if got, ok := EstimateCodexCost(CodexBillingRelay, "gpt-6.2-astra", "priority", shortToks, at, false); ok || got != 0 {
		t.Fatalf("relay unprefixed = (%v, %v), want (0, false)", got, ok)
	}
	if got, ok := EstimateCodexCost(CodexBillingSubscription, "cpa/gpt-6.2-astra", "standard", shortToks, at, false); ok || got != 0 {
		t.Fatalf("prefixed relay model = (%v, %v), want (0, false)", got, ok)
	}
	// 无时间戳（at.IsZero()）按永久全价 6x 计，不永久滞留在过期促销价 3x
	if got, ok := EstimateCodexCost(CodexBillingAPI, "gpt-6.2-astra", "ultrafast", oneM, time.Time{}, false); !ok || math.Abs(got-0.8*6.0) > 1e-12 {
		t.Fatalf("api gpt-6.2-astra ultrafast zero time = %v (ok=%v), want 4.8", got, ok)
	}
}

func TestBuiltInPrices(t *testing.T) {
	if got := BuiltInPrices("unknown", time.Time{}); len(got) != 0 {
		t.Fatalf("unknown tool prices = %+v, want empty", got)
	}

	pre := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	post := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	find := func(rows []BuiltInPriceRow, model, tier string) (BuiltInPriceRow, bool) {
		for _, r := range rows {
			if r.Model == model && r.Tier == tier {
				return r, true
			}
		}
		return BuiltInPriceRow{}, false
	}

	agyPre := BuiltInPrices("agy", pre)
	if r, ok := find(agyPre, "gemini-4-carbon", "standard"); !ok || r.Input != 6.0 || r.CachedInput != 0.3 || r.Output != 30.0 || !r.ValidFrom.IsZero() {
		t.Fatalf("agy pre-Dec Carbon = %+v (ok=%v)", r, ok)
	}
	agyPost := BuiltInPrices("agy", post)
	if r, ok := find(agyPost, "gemini-4-carbon", "standard"); !ok || r.Input != 12.0 || r.CachedInput != 0.6 || r.Output != 60.0 || !r.ValidFrom.Equal(agyCarbonIncreaseAt) {
		t.Fatalf("agy post-Dec Carbon = %+v (ok=%v)", r, ok)
	}
	if r, ok := find(agyPost, "claude-haiku-5-5", "standard"); !ok || r.LongThreshold != 100_000 || r.LongInput != 0.5 || r.LongOutput != 2.5 || r.CacheWrite5m != 0.125 || r.CacheWrite1h != 0.2 {
		t.Fatalf("agy claude-haiku-5-5 = %+v (ok=%v)", r, ok)
	}
	if _, ok := find(agyPost, "gpt-5.4", "standard"); ok {
		t.Fatal("agy BuiltInPrices should not include Codex OpenAI models")
	}

	codexRows := BuiltInPrices("codex", post)
	if r, ok := find(codexRows, "gpt-6.3-astra", "standard"); !ok || r.Input != 4.4 || r.CachedInput != 0.22 || r.Output != 22.0 || r.CacheWrite5m != 0 || r.LongThreshold != 0 {
		t.Fatalf("codex gpt-6.3-astra standard = %+v (ok=%v)", r, ok)
	}
	if r, ok := find(codexRows, "gpt-6.3-astra", "fast"); !ok || r.Input != 8.8 || r.CachedInput != 0.44 || r.Output != 44.0 {
		t.Fatalf("codex gpt-6.3-astra fast = %+v (ok=%v)", r, ok)
	}
	if _, ok := find(codexRows, "gpt-6.3-astra", "ultrafast"); ok {
		t.Fatal("gpt-6.3-astra does not support ultrafast")
	}
	if r, ok := find(codexRows, "gpt-6.2-astra", "ultrafast"); !ok || r.Input != 72.0 || r.CachedInput != 3.6 || r.Output != 360.0 {
		t.Fatalf("codex gpt-6.2-astra ultrafast = %+v (ok=%v)", r, ok)
	}
	if _, ok := find(codexRows, "gemini-4-neon", "standard"); ok {
		t.Fatal("codex BuiltInPrices should not include Gemini models")
	}

	distinct := func(rows []BuiltInPriceRow) int {
		seen := map[string]struct{}{}
		for _, r := range rows {
			seen[r.Model] = struct{}{}
		}
		return len(seen)
	}
	if got, want := BuiltInModelCount("agy"), distinct(agyPost); got != want {
		t.Fatalf("BuiltInModelCount(agy) = %d, want %d", got, want)
	}
	if got, want := BuiltInModelCount("codex"), distinct(codexRows); got != want {
		t.Fatalf("BuiltInModelCount(codex) = %d, want %d", got, want)
	}
	if got := BuiltInModelCount("unknown"); got != 0 {
		t.Fatalf("BuiltInModelCount(unknown) = %d, want 0", got)
	}
}
