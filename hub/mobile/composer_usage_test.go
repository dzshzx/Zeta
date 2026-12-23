package mobile

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/usage"
)

func TestUsageViewTTFTAndSpeed(t *testing.T) {
	avgTTFT := int64(1200)
	tps := 42.4
	dur := int64(6000)
	u := usage.Usage{
		Total:           usage.Tokens{Input: 1000, Output: 200},
		AvgTTFTMs:       &avgTTFT,
		TokensPerSecond: &tps,
		Turns: []usage.Turn{
			{
				TurnID:     "t-1",
				Tokens:     usage.Tokens{Input: 1000, Output: 200},
				DurationMs: &dur,
				StepTiming: usage.StepTiming{TTFTMs: 1200, TTFTSteps: 1, DecodeMs: 4717, DecodeTokens: 200},
			},
		},
	}

	zh := usageView(u, 0, false, "zh-Hans")
	if zh.TTFT != "1.2 秒" || zh.Speed != "42 tok/s" {
		t.Fatalf("zh usageView = (ttft=%q, speed=%q), want (1.2 秒, 42 tok/s)", zh.TTFT, zh.Speed)
	}
	if len(zh.Turns) != 1 || zh.Turns[0].Detail != "输入 1K · 输出 200 · 首字 1.2 秒 · 42 tok/s" {
		t.Fatalf("zh turn detail = %+v", zh.Turns)
	}
	if got := zh.TurnStats["t-1"]; got != "1.2 秒 · 42 tok/s" {
		t.Fatalf("zh turn_stats[t-1] = %q, want 1.2 秒 · 42 tok/s", got)
	}

	en := usageView(u, 0, false, "en")
	if en.TTFT != "1.2 s" || en.Speed != "42 tok/s" {
		t.Fatalf("en usageView = (ttft=%q, speed=%q), want (1.2 s, 42 tok/s)", en.TTFT, en.Speed)
	}
	if len(en.Turns) != 1 || en.Turns[0].Detail != "In 1K · Out 200 · TTFT 1.2 s · 42 tok/s" {
		t.Fatalf("en turn detail = %+v", en.Turns)
	}
	if got := en.TurnStats["t-1"]; got != "1.2 s · 42 tok/s" {
		t.Fatalf("en turn_stats[t-1] = %q, want 1.2 s · 42 tok/s", got)
	}

	plain := usageView(usage.Usage{
		Total: usage.Tokens{Input: 100, Output: 50},
		Turns: []usage.Turn{{TurnID: "t-plain", Tokens: usage.Tokens{Input: 100, Output: 50}}},
	}, 0, false, "zh-Hans")
	if plain.TTFT != "" || plain.Speed != "" || len(plain.TurnStats) != 0 {
		t.Fatalf("无计时数据时应隐藏 ttft、speed 与 turn_stats，实际 (%q, %q) stats=%v", plain.TTFT, plain.Speed, plain.TurnStats)
	}
}

func TestUsageViewTurnStatsStableWithEarlierAndCodexInFlight(t *testing.T) {
	dur1, dur2, dur3 := int64(3000), int64(5000), int64(2000)
	u := usage.Usage{
		Total: usage.Tokens{Input: 300, Output: 90},
		Turns: []usage.Turn{
			{TurnID: "turn-1", Tokens: usage.Tokens{Input: 100, Output: 30}, DurationMs: &dur1},
			{
				TurnID:     "turn-2",
				Tokens:     usage.Tokens{Input: 100, Output: 30},
				DurationMs: &dur2,
				StepTiming: usage.StepTiming{TTFTMs: 800, TTFTSteps: 1, DecodeMs: 1000, DecodeTokens: 30},
			},
			{
				TurnID:     "turn-3",
				InFlight:   true,
				Tokens:     usage.Tokens{Input: 100, Output: 30},
				DurationMs: &dur3,
				StepTiming: usage.StepTiming{TTFTMs: 500, TTFTSteps: 1},
			},
		},
	}

	// 截断历史（earlier > 0）且 Codex 在途轮已进入 Turns 时：
	// 已完成轮次按稳定 TurnID 原位保留，不发生 +1 错位；在途轮在 busy=true 时不展示。
	busyView := usageView(u, 12, true, "zh-Hans")
	if busyView.TurnStats["turn-1"] != "3 秒" || busyView.TurnStats["turn-2"] != "0.8 秒 · 30 tok/s" {
		t.Fatalf("截断历史在途时已完成轮次统计错位：%v", busyView.TurnStats)
	}
	if _, ok := busyView.TurnStats["turn-3"]; ok {
		t.Fatalf("busy=true 时在途轮次不应出现在 turn_stats：%v", busyView.TurnStats)
	}

	// 进程空闲（如异常退出重开历史）或结算后，turn-3 按自身稳定标识展示。
	idleView := usageView(u, 12, false, "zh-Hans")
	if idleView.TurnStats["turn-3"] != "0.5 秒" {
		t.Fatalf("busy=false 时 turn-3 统计 = %q, want 0.5 秒", idleView.TurnStats["turn-3"])
	}
}

func TestUsageViewCacheDropAttribution(t *testing.T) {
	u := usage.Usage{
		Total: usage.Tokens{Input: 90_000, CacheRead: 80_000, Output: 500},
		Turns: []usage.Turn{
			{
				TurnID: "t-ok",
				Tokens: usage.Tokens{Input: 2_000, CacheRead: 80_000, Output: 200},
			},
			{
				TurnID:    "t-model",
				Tokens:    usage.Tokens{Input: 88_000, Output: 300},
				CacheDrop: &usage.CacheDrop{Reason: usage.CacheDropModelSwitch, FromModel: "gemini-4-neon", ToModel: "gemini-4-helium"},
			},
			{
				TurnID:    "t-effort",
				Tokens:    usage.Tokens{Input: 88_000, Output: 300},
				CacheDrop: &usage.CacheDrop{Reason: usage.CacheDropEffortSwitch, FromValue: "high", ToValue: "xhigh"},
			},
			{
				TurnID:    "t-idle",
				Tokens:    usage.Tokens{Input: 88_000, Output: 300},
				CacheDrop: &usage.CacheDrop{Reason: usage.CacheDropIdleTTL, GapSec: 380},
			},
		},
	}

	zh := usageView(u, 0, false, "zh-Hans")
	if len(zh.Turns) != 4 {
		t.Fatalf("len(zh.Turns) = %d, want 4", len(zh.Turns))
	}
	// usageView 按新在前排序
	if zh.Turns[0].CacheDrop != "缓存掉底 · 空闲 6 分 20 秒，超过服务端保活期" {
		t.Fatalf("zh idle CacheDrop = %q", zh.Turns[0].CacheDrop)
	}
	if zh.Turns[1].CacheDrop != "缓存掉底 · 切换思考强度（高 → 超高）" {
		t.Fatalf("zh effort CacheDrop = %q", zh.Turns[1].CacheDrop)
	}
	if zh.Turns[2].CacheDrop != "缓存掉底 · 切换模型（Neon → Helium）" {
		t.Fatalf("zh model CacheDrop = %q", zh.Turns[2].CacheDrop)
	}
	if zh.Turns[3].CacheDrop != "" {
		t.Fatalf("正常轮 CacheDrop 应为空，实际 %q", zh.Turns[3].CacheDrop)
	}

	en := usageView(u, 0, false, "en")
	if en.Turns[0].CacheDrop != "Cache drop · idle 6 min 20 s, past cache TTL" {
		t.Fatalf("en idle CacheDrop = %q", en.Turns[0].CacheDrop)
	}
	if en.Turns[1].CacheDrop != "Cache drop · effort switched (High → Extra high)" {
		t.Fatalf("en effort CacheDrop = %q", en.Turns[1].CacheDrop)
	}
	if en.Turns[2].CacheDrop != "Cache drop · model switched (Neon → Helium)" {
		t.Fatalf("en model CacheDrop = %q", en.Turns[2].CacheDrop)
	}

	// 同展示名不同原始模型变体（如 -tiered）回退展示原始标识，不输出 "Neon → Neon"
	sameDisp := usage.Usage{
		Total: usage.Tokens{Input: 88_000, Output: 300},
		Turns: []usage.Turn{
			{
				TurnID:    "t-variant",
				Tokens:    usage.Tokens{Input: 88_000, Output: 300},
				CacheDrop: &usage.CacheDrop{Reason: usage.CacheDropModelSwitch, FromModel: "gemini-4-neon", ToModel: "gemini-4-neon-tiered"},
			},
		},
	}
	v := usageView(sameDisp, 0, false, "zh-Hans")
	if v.Turns[0].CacheDrop != "缓存掉底 · 切换模型（gemini-4-neon → gemini-4-neon-tiered）" {
		t.Fatalf("same display name fallback = %q", v.Turns[0].CacheDrop)
	}
}

func TestUsageViewShowTotalsIncludesThoughtOnly(t *testing.T) {
	v := usageView(usage.Usage{TotalThoughtTokens: 120}, 0, false, "zh-Hans")
	if !v.ShowTotals {
		t.Fatalf("仅有 TotalThoughtTokens 增量时 ShowTotals 应为 true: %+v", v)
	}
	if v.ThoughtTokens != "120" {
		t.Fatalf("ThoughtTokens = %q, want 120", v.ThoughtTokens)
	}
}

func TestUsageViewEarlierDrivenByIncompleteAndShowsBackgroundAndInFlight(t *testing.T) {
	c1, bgCost := 1.2, 0.8
	u := usage.Usage{
		Incomplete: false,
		Total:      usage.Tokens{Input: 1500, CacheRead: 6000, Output: 250},
		TotalCost:  ptrFloat(2.0),
		Background: &usage.BackgroundUsage{
			Tokens:        usage.Tokens{Input: 500, CacheRead: 2000, Output: 50},
			ThoughtTokens: 30,
			CostUSD:       &bgCost,
			CostEstimated: true,
		},
		Turns: []usage.Turn{
			{
				Number:        56,
				TurnID:        "step-2004",
				InFlight:      true,
				Tokens:        usage.Tokens{Input: 1000, CacheRead: 4000, Output: 200},
				CostUSD:       &c1,
				CostEstimated: true,
			},
		},
	}

	// 即使消息分页 earlier=120，只要 Usage.Incomplete=false 就不得显示「未含更早的记录」
	v := usageView(u, 120, true, "zh-Hans")
	if v.Earlier {
		t.Fatalf("Incomplete=false 时 UsageView.Earlier 应为 false（不随消息分页 earlier=120 误报）")
	}
	if len(v.Turns) != 1 || v.Turns[0].N != 56 || !v.Turns[0].InFlight {
		t.Fatalf("TurnView 应保留真实轮号 56 与 InFlight 标记：%+v", v.Turns)
	}
	if v.Background == nil || v.Background.Cost != "≈$0.8000" || v.Background.ThoughtTokens != 30 {
		t.Fatalf("BackgroundView 不符：%+v", v.Background)
	}

	uInc := usage.Usage{Incomplete: true}
	if !usageView(uInc, 0, false, "zh-Hans").Earlier {
		t.Fatal("Incomplete=true 时 UsageView.Earlier 应为 true")
	}
}

func ptrFloat(v float64) *float64 { return &v }
