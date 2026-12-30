package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func busFrame(t *testing.T, hdr bridgeproto.Header, body bridgeproto.Body) []byte {
	t.Helper()
	if hdr.Harness == "" {
		hdr.Harness = bridgeproto.HarnessAgy
	}
	raw, err := bridgeproto.EncodeFrame(hdr, body)
	if err != nil {
		t.Fatalf("EncodeFrame(%T): %v", body, err)
	}
	return raw
}

func contextBusAnswer(t *testing.T, r bridgeproto.ContextUsageResult) bridgeproto.ControlResponseBody {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return bridgeproto.ControlResponseBody{RequestID: "zeta-9", OK: true, Result: raw}
}

func settingsBusAnswer(t *testing.T, r bridgeproto.SettingsResult) bridgeproto.ControlResponseBody {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return bridgeproto.ControlResponseBody{RequestID: "zeta-3", OK: true, Result: raw}
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v，应为 %v", what, got, want)
	}
}

func eqPtr[T comparable](t *testing.T, what string, got *T, want T) {
	t.Helper()
	if got == nil {
		t.Errorf("%s 没有，应为 %v", what, want)
	} else if *got != want {
		t.Errorf("%s = %v，应为 %v", what, *got, want)
	}
}

func near(t *testing.T, what string, got *float64, want, tolerance float64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s 没有，应为 %v", what, want)
	} else if math.Abs(*got-want) > tolerance {
		t.Errorf("%s = %v，应为 %v", what, *got, want)
	}
}

func TestContextIsTheLastRequestAndCompactionShrinksIt(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.SessionInitBody{Model: "claude-opus-5-5"}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{
		Model:         "claude-opus-5-5",
		ContextUsed:   24356,
		ContextWindow: 1_000_000,
	}))
	eqPtr(t, "context", meter.Snapshot(nil).ContextTokens, 24356)
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 2100,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 2, OutputTokens: 4, CacheReadTokens: 13021, CacheWriteTokens: 11329},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"claude-opus-5-5": {ContextWindow: 1_000_000}},
	}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{ContextUsed: 26852}))
	eqPtr(t, "context", meter.Snapshot(nil).ContextTokens, 26852)

	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.CompactBoundaryBody{
		Trigger:    "manual",
		PreTokens:  26852,
		PostTokens: 7459,
	}))
	after := meter.Snapshot(nil)
	eqPtr(t, "压缩后 context", after.ContextTokens, 7459)
	eq(t, "compactions", after.Compactions, 1)
	eq(t, "model", after.Model, "claude-opus-5-5")
	// 没问过引擎时用模型本身的窗口
	eqPtr(t, "window", after.ContextWindow, 1_000_000)
	// post_tokens 不含系统提示和工具：压缩后引擎的估算到了就换上
	eq(t, "estimated", after.ContextEstimated, true)
	meter.ContextUsageAnsweredBus(contextBusAnswer(t, bridgeproto.ContextUsageResult{
		Model:       "claude-opus-5-5",
		TotalTokens: 27040,
		MaxTokens:   400_000,
	}))
	eqPtr(t, "估算的 context", meter.Snapshot(nil).ContextTokens, 27040)
	eq(t, "estimated", meter.Snapshot(nil).ContextEstimated, true)
	eqPtr(t, "引擎上报的窗口", meter.Snapshot(nil).ContextWindow, 400_000)
	// 有实测数之后，估算不再覆盖它
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{ContextUsed: 26852}))
	meter.ContextUsageAnsweredBus(contextBusAnswer(t, bridgeproto.ContextUsageResult{
		Model:       "claude-opus-5-5",
		TotalTokens: 30000,
		MaxTokens:   400_000,
	}))
	eqPtr(t, "实测的 context", meter.Snapshot(nil).ContextTokens, 26852)
	eq(t, "estimated", meter.Snapshot(nil).ContextEstimated, false)
}

func TestTurnsAndResetOnBusV2(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.SessionInitBody{Model: "gemini-4-neon"}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 2100,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 1000, OutputTokens: 100, CacheReadTokens: 10000, CacheWriteTokens: 200},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"gemini-4-neon": {ContextWindow: 1_000_000}},
	}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{ContextUsed: 11300}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.ConversationResetBody{NewSessionID: "s2"}))
	if c := meter.Snapshot(nil).ContextTokens; c != nil {
		t.Errorf("/clear 之后 context 应当没有，得到 %d", *c)
	}
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome: bridgeproto.OutcomeCompleted,
		Usage:   &bridgeproto.TokenUsage{InputTokens: 3, OutputTokens: 5, CacheWriteTokens: 900},
	}))
	turns := meter.Snapshot(nil).Turns
	if len(turns) != 2 {
		t.Fatalf("turns = %d, want 2", len(turns))
	}
	eqPtr(t, "turn 0 duration", turns[0].DurationMs, 2100)
	eq(t, "turn 1 tokens", turns[1].Tokens, Tokens{3, 5, 0, 900})
}

func TestSubagentFramesDoNotMoveTheContext(t *testing.T) {
	meter := New()
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{ContextUsed: 24356}))
	meter.Observe(busFrame(t, bridgeproto.Header{ParentAgentID: "toolu_1"}, bridgeproto.UsageUpdateBody{ContextUsed: 90015}))
	eqPtr(t, "context", meter.Snapshot(nil).ContextTokens, 24356)
}

func TestReportedWindowWinsAndIsRemembered(t *testing.T) {
	meter := New()
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 2, OutputTokens: 4, CacheReadTokens: 13021, CacheWriteTokens: 11329},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"claude-opus-5-5": {ContextWindow: 1_000_000}},
	}))
	meter.ContextUsageAnsweredBus(contextBusAnswer(t, bridgeproto.ContextUsageResult{
		TotalTokens: 12410,
		MaxTokens:   400_000,
		Model:       "claude-opus-5-5",
	}))
	u := meter.Snapshot(nil)
	eqPtr(t, "window", u.ContextWindow, 400_000)
	model, window, ok := meter.LearnedWindow()
	if !ok || model != "claude-opus-5-5" || window != 400_000 {
		t.Errorf("learned = %q %d %v", model, window, ok)
	}
	// 之前没有上下文实测数，先用引擎估算
	eqPtr(t, "context", u.ContextTokens, 12410)
	meter.SettingsAnsweredBus(settingsBusAnswer(t, bridgeproto.SettingsResult{
		Model:  "claude-opus-5-5",
		Effort: "xhigh",
	}))
	eq(t, "applied effort", meter.Snapshot(nil).AppliedEffort, "xhigh")
}

func buildSampleHistory(extra ...func(*Tracker)) *Tracker {
	h := New()
	h.BeginHistoryTurn("")
	// 同 MessageID 重复上报应去重覆盖
	h.RecordHistoryStep(HistoryStep{
		MessageID: "m1",
		Model:     "claude-opus-5-5",
		Usage:     &APITokens{Input: 2, Output: 40, CacheRead: 100, CacheWrite: 10},
	})
	h.RecordHistoryStep(HistoryStep{
		MessageID: "m1",
		Model:     "claude-opus-5-5",
		Usage:     &APITokens{Input: 2, Output: 40, CacheRead: 100, CacheWrite: 10},
	})
	for _, fn := range extra {
		fn(h)
	}
	h.RecordHistoryStep(HistoryStep{
		MessageID: "m2",
		Model:     "claude-opus-5-5",
		Usage:     &APITokens{Input: 1, Output: 5, CacheRead: 150, CacheWrite: 20},
	})
	h.BeginHistoryTurn("")
	h.RecordHistoryStep(HistoryStep{
		MessageID: "m3",
		Model:     "claude-opus-5-5",
		Usage:     &APITokens{Input: 1, Output: 2, CacheRead: 170, CacheWrite: 8},
	})
	h.FinishHistory()
	return h
}

func TestHistoryRestoresContextAndTurns(t *testing.T) {
	known, err := LoadWindows(filepath.Join(t.TempDir(), "context-windows.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := known.LearnFor("agy", "claude-opus-5-5", 400_000); err != nil {
		t.Fatal(err)
	}
	history := buildSampleHistory()
	restored := history.SnapshotFor(known, "agy")
	eqPtr(t, "context", restored.ContextTokens, 181)
	eqPtr(t, "window", restored.ContextWindow, 400_000)
	if len(restored.Turns) != 2 {
		t.Fatalf("turns = %d，应为 2", len(restored.Turns))
	}
	eq(t, "turn 0", restored.Turns[0].Tokens, Tokens{3, 45, 250, 30})
	near(t, "turn 0 cost", restored.Turns[0].CostUSD, 1202e-6, 1e-12)
	near(t, "turn 1 cost", restored.Turns[1].CostUSD, 142e-6, 1e-12)
	for i, turn := range restored.Turns {
		eq(t, fmt.Sprintf("turn %d estimated", i), turn.CostEstimated, true)
	}
	eq(t, "cost estimated", restored.CostEstimated, true)
	eq(t, "cost partial", restored.CostPartial, false)

	compacted := buildSampleHistory()
	compacted.RecordHistoryCompact(ptr(int64(60)))
	compacted.FinishHistory()
	eqPtr(t, "压缩后 context", compacted.Snapshot(nil).ContextTokens, 60)
	eq(t, "compactions", compacted.Snapshot(nil).Compactions, 1)
	// 重新打开后起了进程：压缩后的数是估算，换成引擎报的
	reopened := New()
	reopened.PrependHistory(compacted)
	reopened.ContextUsageAnsweredBus(contextBusAnswer(t, bridgeproto.ContextUsageResult{
		Model:       "claude-opus-5-5",
		TotalTokens: 24400,
		MaxTokens:   400_000,
	}))
	eqPtr(t, "重新打开后 context", reopened.Snapshot(nil).ContextTokens, 24400)

	live := New()
	live.ProcessStarted(0)
	live.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 2100,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 2, OutputTokens: 4, CacheReadTokens: 13021, CacheWriteTokens: 11329},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"claude-opus-5-5": {ContextWindow: 1_000_000}},
	}))
	live.PrependHistory(history)
	merged := live.Snapshot(nil)
	eq(t, "merged turns", len(merged.Turns), 3)
	eq(t, "merged turn 0", merged.Turns[0].Tokens, Tokens{3, 45, 250, 30})
	eqPtr(t, "merged context", merged.ContextTokens, 181)
}

func level(contextTokens, window *int64) Level {
	u := Usage{ContextTokens: contextTokens, ContextWindow: window}
	u.fill()
	return u.Level
}

func TestLevelsAndFormatting(t *testing.T) {
	eq(t, "100/1000", level(ptr[int64](100), ptr[int64](1000)), LevelNormal)
	eq(t, "800/1000", level(ptr[int64](800), ptr[int64](1000)), LevelWarning)
	eq(t, "950/1000", level(ptr[int64](950), ptr[int64](1000)), LevelCritical)
	eq(t, "950/?", level(ptr[int64](950), nil), LevelNormal)
	for value, want := range map[int64]string{
		26852: "26.9K", 26618: "26.6K", 123_456: "123K", 99_960: "100K", 7459: "7.5K", 1000: "1K",
		400_000: "400K", 1_000_000: "1M", 1_250_000: "1.25M", 812: "812",
	} {
		eq(t, fmt.Sprint("FormatTokens ", value), FormatTokens(value), want)
	}
	eq(t, "FormatCost", FormatCost(0.0933242), "$0.0933")
	eq(t, "FormatCost", FormatCost(1.5), "$1.50")
	manualBoundary := busFrame(t, bridgeproto.Header{}, bridgeproto.CompactBoundaryBody{
		Trigger:    "manual",
		PreTokens:  26852,
		PostTokens: 7459,
	})
	autoBoundary := busFrame(t, bridgeproto.Header{}, bridgeproto.CompactBoundaryBody{
		Trigger: "auto",
	})
	eq(t, "CompactNotice", CompactNotice(manualBoundary).String(), "上下文已压缩（压缩前 26.9K）")
	eq(t, "CompactNotice auto", CompactNotice(autoBoundary).String(), "上下文已自动压缩")
	eq(t, "CompactNoticeMeta", CompactNoticeMeta("auto", ptr(int64(26852))).String(), "上下文已自动压缩（压缩前 26.9K）")
}

// 进位照 Java 的 String.format：最短十进制写法上逢五进一。
func TestFixedRoundsHalfUpLikeJava(t *testing.T) {
	for _, c := range []struct {
		x      float64
		places int
		want   string
	}{
		{1.25, 1, "1.3"}, {0.125, 2, "0.13"}, {100.5, 0, "101"}, {9.995, 2, "10.00"}, {0.99995, 4, "1.0000"},
		{1.005, 2, "1.01"}, {26.852, 1, "26.9"}, {3, 2, "3.00"}, {0.0933242, 4, "0.0933"},
	} {
		eq(t, fmt.Sprint("fixed ", c.x, " ", c.places), fixed(c.x, c.places), c.want)
	}
	eq(t, "FormatTokens 1250", FormatTokens(1250), "1.3K")
}

func TestCacheHitRateAndFormatting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tokens Tokens
	}{
		{"all zero", Tokens{}},
		{"no cache read", Tokens{Input: 1000, Output: 500, CacheWrite: 200}},
		{"negative cache read clamped", Tokens{Input: 100, CacheRead: -50, CacheWrite: 20}},
		{"all negative clamped", Tokens{Input: -10, Output: -5, CacheRead: -20, CacheWrite: -30}},
	} {
		rate, ok := tc.tokens.CacheHitRate()
		if ok || rate != 0 {
			t.Errorf("%s: CacheHitRate() = (%v, %v), want (0, false)", tc.name, rate, ok)
		}
		eq(t, tc.name+" format", FormatCacheHitRate(tc.tokens), "")
	}

	for _, tc := range []struct {
		name     string
		tokens   Tokens
		wantRate float64
		wantText string
	}{
		{"97.3%", Tokens{Input: 27, Output: 999, CacheRead: 973, CacheWrite: 0}, 97.3, "97.3%"},
		{"includes cache write excludes output", Tokens{Input: 10, Output: 500, CacheRead: 80, CacheWrite: 10}, 80.0, "80.0%"},
		{"negative input and cache write clamped", Tokens{Input: -100, Output: 50, CacheRead: 50, CacheWrite: -20}, 100.0, "100.0%"},
		{"half-up .25 -> .3", Tokens{Input: 9875, CacheRead: 125}, 1.25, "1.3%"},
		{"half-up .45 -> .5", Tokens{Input: 8755, CacheRead: 1245}, 12.45, "12.5%"},
		{"half-up .55 -> .6", Tokens{Input: 8745, CacheRead: 1255}, 12.55, "12.6%"},
		{"99.96% -> 100.0%", Tokens{Input: 4, CacheRead: 9996}, 99.96, "100.0%"},
		{"0.04% -> 0.0%", Tokens{Input: 9996, CacheRead: 4}, 0.04, "0.0%"},
	} {
		rate, ok := tc.tokens.CacheHitRate()
		if !ok {
			t.Fatalf("%s: CacheHitRate() ok = false, want true", tc.name)
		}
		if math.Abs(rate-tc.wantRate) > 1e-9 {
			t.Errorf("%s: rate = %v, want %v", tc.name, rate, tc.wantRate)
		}
		eq(t, tc.name+" format", FormatCacheHitRate(tc.tokens), tc.wantText)
	}
	eq(t, "FormatTokens 0", FormatTokens(0), "0")
}

// 压缩点：上报的不含百分比，按百分比压到更早；关着时没有压缩点。
func TestCompactPointAndFractions(t *testing.T) {
	meter := New()
	meter.ProcessStarted(50)
	meter.ContextUsageAnsweredBus(contextBusAnswer(t, bridgeproto.ContextUsageResult{
		TotalTokens:          100000,
		MaxTokens:            400000,
		IsAutoCompactEnabled: true,
		AutoCompactThreshold: 367000,
	}))
	u := meter.Snapshot(nil)
	eqPtr(t, "compact at", u.CompactAt, 190_000)
	eqPtr(t, "auto compact", u.AutoCompact, true)
	eqPtr(t, "fraction", u.Fraction, 0.25)
	eqPtr(t, "compact fraction", u.CompactFraction, 0.475)
	eq(t, "level", u.Level, LevelNormal)
	u.ContextTokens = ptr[int64](152_000)
	u.fill()
	eq(t, "level near compact", u.Level, LevelWarning)

	// 40 万窗口（报的压缩点 367000）、70%：实际在 266000 压缩
	// （契约测试 helper/tests/contract/autocompact 的 TestPercentOverrideThresholdForA400kWindowAt70）
	eqPtr(t, "40 万的 70%", compactThreshold(ptr[int64](367_000), 70), 266_000)
	// 10 万的 29%：双精度算出 28999
	eqPtr(t, "29%", compactThreshold(ptr[int64](100_000-summaryBuffer), 29), 28_999)
	eqPtr(t, "百分比不在 1..100", compactThreshold(ptr[int64](5000), 0), 5000)

	meter.ContextUsageAnsweredBus(contextBusAnswer(t, bridgeproto.ContextUsageResult{
		MaxTokens:            1000000,
		IsAutoCompactEnabled: false,
		AutoCompactThreshold: 367000,
	}))
	u = meter.Snapshot(nil)
	if u.CompactAt != nil || u.CompactFraction != nil {
		t.Errorf("自动压缩关着时不该有压缩点：%v %v", u.CompactAt, u.CompactFraction)
	}
	eqPtr(t, "auto compact", u.AutoCompact, false)
	meter.ProcessStarted(50)
	if meter.Snapshot(nil).AutoCompact != nil {
		t.Error("新进程还没报开关")
	}
}

func TestEstimatedCostFollowsThePriceTable(t *testing.T) {
	u := func(s string) *apiUsage {
		var a apiUsage
		if err := json.Unmarshal([]byte(s), &a); err != nil {
			t.Fatal(s, err)
		}
		return &a
	}
	plain := u(`{"input_tokens":1000000}`)
	plainAPI := APITokens{Input: 1_000_000}
	for model, want := range map[string]float64{
		"claude-opus-5-5":                4,
		"claude-opus-5-5-20261001":       4,
		"claude-opus-5-5[1m]":            4,
		"claude-opus-5-5-high":           4,
		"claude-sonnet-5-5-medium":       2,
		"claude-haiku-5-5":               0.1,
		"gemini-4-carbon":                4,
		"gemini-4-carbon-high":           4,
		"gemini-4-argon":                 4,
		"gemini-4-argon-high":            4,
		"gemini-4-neon":                  3,
		"gemini-4-neon-xhigh":            3,
		"gemini-helium":                  1.5,
		"gemini-helium-xhigh":            1.5,
		"gemini-helium-tiered-xhigh":     1.5,
		"gemini-4-helium-medium":         1.5,
		"gemini-4-hydrogen-medium":       1.5,
		"gemini-4-hydrogen-tiered-low":   1.5,
		"gemini-flash-worker-agy":        1.5,
		"gemini-3.5-flash-lite":          0.3,
		"gemini-pro-orchestrator":        4,
		"gemini-pro-orchestrator-argon":  4,
		"gemini-pro-orchestrator-neon":   3,
		"gemini-pro-orchestrator-helium": 1.5,
		"gpt-5.4-persistent":             2.5,
		"gpt-5.4-ultra":                  2.5,
		"gpt-5.4-ultra-20261101":         2.5,
		"gpt-6.3-astra":                  8,
		"gpt-6.2-astra":                  8,
		"gpt-6.2-sol":                    2,
		"gpt-6.1-sol":                    2,
		"gpt-6.1-terra":                  1,
		"gpt-6-sol":                      2,
		"gpt-6-luna":                     0.1,
		"gpt-6-cyber":                    20,
		"gemini-4-neon-xhigh-20261101":   3,
		"claude-opus-5-5-ultra-20261101": 4,
	} {
		got, ok := estimateCost(model, plain)
		if !ok || got != want {
			t.Errorf("%s estimateCost：%v %v，应为 %v", model, got, ok, want)
		}
		gotAPI, okAPI := estimateAPITokensCost(model, plainAPI)
		if !okAPI || gotAPI != want {
			t.Errorf("%s estimateAPITokensCost：%v %v，应为 %v", model, gotAPI, okAPI, want)
		}
	}
	for _, unknown := range []string{"claude-unknown-1", "gemini-3.8-flash"} {
		if _, ok := estimateCost(unknown, plain); ok {
			t.Errorf("不在表里的模型 %s 应当算不出来", unknown)
		}
		if _, ok := estimateAPITokensCost(unknown, plainAPI); ok {
			t.Errorf("不在表里的模型 %s (APITokens) 应当算不出来", unknown)
		}
	}
	// Gemini 3.5 Flash-Lite：输入 $0.30、缓存读 $0.03、输出 $2.50、默认缓存写 1.25 倍 ($0.375)
	gotLite, ok := estimateAPITokensCost("gemini-3.5-flash-lite", APITokens{Input: 100_000, CacheRead: 1_000_000, CacheWrite: 200_000, Output: 10_000})
	wantLite := (100_000*0.30 + 1_000_000*0.03 + 200_000*0.30*1.25 + 10_000*2.50) / 1e6
	if !ok || math.Abs(gotLite-wantLite) > 1e-12 {
		t.Errorf("Gemini 3.5 Flash-Lite 费用 = %v (ok=%v)，应为 %v", gotLite, ok, wantLite)
	}
	if _, ok := estimateCost("claude-opus-5-5", u(`{}`)); ok {
		t.Error("空的 usage 应当算不出来")
	}
	if _, ok := estimateAPITokensCost("claude-opus-5-5", APITokens{}); ok {
		t.Error("全零 APITokens 应当算不出来")
	}
	// Claude：5 分钟档按 1.25 倍、其余按 2 倍；快速模式整体 2 倍
	got, _ := estimateAPITokensCost("claude-opus-5-5", APITokens{
		CacheWrite:    1_000_000,
		CacheCreation: &CacheCreation{Ephemeral5m: 400_000},
		Speed:         "fast",
	})
	if want := (400_000*4*1.25 + 600_000*4*2) * 2 / 1e6; math.Abs(got-want) > 1e-12 {
		t.Errorf("Claude 缓存写入 = %v，应为 %v", got, want)
	}
	// Gemini 4：输入 $3、缓存读 $0.15、输出 $15、默认缓存写 1.25 倍 ($3.75)
	gotGem, ok := estimateAPITokensCost("gemini-4-neon-high", APITokens{Input: 100_000, CacheRead: 1_000_000, CacheWrite: 200_000, Output: 10_000})
	wantGem := (100_000*3 + 1_000_000*0.15 + 200_000*3*1.25 + 10_000*15) / 1e6
	if !ok || math.Abs(gotGem-wantGem) > 1e-12 {
		t.Errorf("Gemini 4 Neon 费用 = %v (ok=%v)，应为 %v", gotGem, ok, wantGem)
	}
}

func TestAgyMultiTurnEstimatesEveryTurn(t *testing.T) {
	meter := New()
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{Model: "gemini-4-neon-high", ContextUsed: 25000}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 100000, OutputTokens: 10000, CacheReadTokens: 500000},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"gemini-4-neon-high": {ContextWindow: 512000}},
	}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{Model: "gemini-4-carbon-high", ContextUsed: 40000}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 50000, OutputTokens: 5000, CacheReadTokens: 200000},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"gemini-4-carbon-high": {ContextWindow: 512000}},
	}))

	snap := meter.Snapshot(nil)
	if len(snap.Turns) != 2 {
		t.Fatalf("turns = %d，应为 2", len(snap.Turns))
	}
	want1 := (100_000*3 + 500_000*0.15 + 10_000*15) / 1e6
	want2 := (50_000*4 + 200_000*0.20 + 5_000*20) / 1e6
	near(t, "turn 0 cost", snap.Turns[0].CostUSD, want1, 1e-12)
	near(t, "turn 1 cost", snap.Turns[1].CostUSD, want2, 1e-12)
	near(t, "total cost", snap.TotalCost, want1+want2, 1e-12)
	eq(t, "cost estimated", snap.CostEstimated, true)
	eq(t, "cost partial", snap.CostPartial, false)
}

func TestKnownWindowsAreKeptPerHost(t *testing.T) {
	dir := t.TempDir()
	local, _ := LoadWindows(filepath.Join(dir, "local", "context-windows.json"))
	remote, _ := LoadWindows(filepath.Join(dir, "r-00000001", "context-windows.json"))
	if err := local.LearnFor("agy", "claude-fable-5-2", 400_000); err != nil {
		t.Fatal(err)
	}
	if err := remote.LearnFor("agy", "claude-fable-5-2", 500_000); err != nil {
		t.Fatal(err)
	}
	if w, _ := local.WindowFor("agy", "claude-fable-5-2"); w != 400_000 {
		t.Errorf("local = %d", w)
	}
	if w, _ := remote.WindowFor("agy", "claude-fable-5-2"); w != 500_000 {
		t.Errorf("remote = %d", w)
	}
	other, err := LoadWindows(filepath.Join(dir, "r-00000002", "context-windows.json"))
	if _, ok := other.WindowFor("agy", "claude-fable-5-2"); ok || err != nil {
		t.Errorf("别的主机不该有：%v", err)
	}

	path := filepath.Join(dir, "local", "context-windows.json")
	second, _ := LoadWindows(path)
	if err := second.LearnFor("agy", "claude-opus-5-5", 1_000_000); err != nil {
		t.Fatal(err)
	}
	if err := local.LearnFor("codex", "claude-sonnet-5-5", 200_000); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadWindows(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{
		"agy:claude-fable-5-2":    400_000,
		"agy:claude-opus-5-5":     1_000_000,
		"codex:claude-sonnet-5-5": 200_000,
	}
	if !reflect.DeepEqual(reloaded.known, want) {
		t.Errorf("文件里是 %v，应为 %v", reloaded.known, want)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("目录里不该留临时文件：%v", entries)
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken, err := LoadWindows(path)
	if err == nil {
		t.Error("坏文件应当报出原因")
	}
	if _, ok := broken.WindowFor("agy", "claude-fable-5-2"); ok {
		t.Error("坏文件应当当空的用")
	}
}

func TestUsageJSON(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.UsageUpdateBody{
		Model:         "claude-opus-5-5",
		ContextUsed:   24356,
		ContextWindow: 1_000_000,
	}))
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 2100,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 2, OutputTokens: 4, CacheReadTokens: 13021, CacheWriteTokens: 11329},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"claude-opus-5-5": {ContextWindow: 1_000_000}},
	}))
	data, err := json.Marshal(meter.Snapshot(nil))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, part := range []string{
		`"context_tokens":24356`, `"context_window":1000000`, `"model":"claude-opus-5-5"`,
		`"tokens":{"input":2,"output":4,"cache_read":13021,"cache_write":11329,"total":24356}`, `"duration_ms":2100`,
		`"fraction":0.024356`, `"level":"normal"`,
	} {
		if !strings.Contains(got, part) {
			t.Errorf("JSON 里没有 %s：%s", part, got)
		}
	}
	for _, absent := range []string{"compact_at", "auto_compact", "cost_partial", "context_estimated", "applied_effort"} {
		if strings.Contains(got, absent) {
			t.Errorf("JSON 里不该有 %s：%s", absent, got)
		}
	}
}

func TestMalformedAndLegacyLinesIgnored(t *testing.T) {
	meter := New()
	if meter.Observe([]byte(`not json`)) {
		t.Error("不是 JSON 的行不该算变化")
	}
	// 旧 stream-json 格式已彻底移除，Observe 应忽略
	if meter.Observe([]byte(`{"type":"stream_event","event":{"type":"message_delta","usage":{"input_tokens":100,"output_tokens":7}}}`)) {
		t.Error("旧 stream-json 行不应再被消费")
	}
	if meter.Snapshot(nil).ContextTokens != nil {
		t.Error("非法/旧格式行不应修改 ContextTokens")
	}
}

func TestUsageRoundTripsThroughJSON(t *testing.T) {
	cost := 0.25
	u := Usage{ContextTokens: ptr(int64(1200)), Model: "claude-opus-5-5",
		Turns: []Turn{{Tokens: Tokens{Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4}, CostUSD: &cost}}}
	u.fill()
	b, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	var back Usage
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, u) {
		t.Fatalf("读回来是 %+v，要 %+v", back, u)
	}
}

func TestHistorySubagentUsageCountsInItsTurn(t *testing.T) {
	restored := buildSampleHistory(func(h *Tracker) {
		h.RecordHistorySubagent("t1", []SubagentUsageModel{
			{Model: "claude-sonnet-5-5", Usage: APITokens{Input: 10, Output: 100, CacheRead: 1000}},
			{Model: "claude-unknown", Usage: APITokens{Input: 1}},
		})
	}).Snapshot(nil)
	eqPtr(t, "context", restored.ContextTokens, 181)
	if len(restored.Turns) != 2 {
		t.Fatalf("turns = %d，应为 2", len(restored.Turns))
	}
	eq(t, "turn 0", restored.Turns[0].Tokens, Tokens{3 + 11, 45 + 100, 250 + 1000, 30})
	if restored.Turns[0].CostUSD != nil {
		t.Fatalf("turn 0 cost = %v，应估不出来", *restored.Turns[0].CostUSD)
	}

	turn := buildSampleHistory(func(h *Tracker) {
		h.RecordHistorySubagent("t1", []SubagentUsageModel{
			{Model: "claude-sonnet-5-5", Usage: APITokens{Input: 10, Output: 100, CacheRead: 1000}},
		})
	}).Snapshot(nil).Turns[0]
	// 主对话的 1202e-6，加上 Sonnet 5.5 的 10×2 + 100×10 + 1000×0.1 = 1120（每百万）
	near(t, "turn 0 cost", turn.CostUSD, 1202e-6+1120e-6, 1e-12)
	eq(t, "estimated", turn.CostEstimated, true)
}

func TestHistoryCacheCreationSpeedAndTurnDuration(t *testing.T) {
	h := New()
	h.BeginHistoryTurn("")
	h.RecordHistoryStep(HistoryStep{
		MessageID: "m1",
		Model:     "claude-opus-5-5",
		Usage: &APITokens{
			CacheWrite:    1_000_000,
			CacheCreation: &CacheCreation{Ephemeral5m: 1_000_000},
			Speed:         "fast",
		},
	})
	h.RecordHistorySubagent("t1", []SubagentUsageModel{
		{Model: "claude-sonnet-5-5", Usage: APITokens{Input: 1_000_000}},
		{Model: "claude-sonnet-5-5", Usage: APITokens{Input: 1_000_000, Speed: "fast"}},
	})
	h.RecordHistoryTurnDuration(4250)
	h.FinishHistory()

	snap := h.Snapshot(nil)
	if len(snap.Turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(snap.Turns))
	}
	turn := snap.Turns[0]
	eqPtr(t, "duration_ms", turn.DurationMs, 4250)
	// 主对话：Opus 5.5 输入 4.0，5m 缓存写入 1.25x = 5.0，fast 2x = 10.0
	// 子代理：Sonnet 5.5 普通 1M input = 2.0，fast 1M input = 4.0
	near(t, "turn cost", turn.CostUSD, 16.0, 1e-9)
}

func TestTurnResultEstimatesCostFromModelUsageKey(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	// 首轮未先收到 SessionInit/UsageUpdate，TurnResultBody 仅通过 ModelUsage 携带模型键 gpt-6.2-astra
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 200000, OutputTokens: 20000, CacheReadTokens: 1000000},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"gpt-6.2-astra": {InputTokens: 200000, OutputTokens: 20000, CacheReadTokens: 1000000}},
	}))
	snap := meter.Snapshot(nil)
	eq(t, "model", snap.Model, "gpt-6.2-astra")
	// 200k * 8 + 1M * 0.4 + 20k * 40 = 1.6 + 0.4 + 0.8 = 2.8 USD
	near(t, "total cost", snap.TotalCost, 2.8, 1e-9)
	eq(t, "cost estimated", snap.CostEstimated, true)
	eq(t, "cost partial", snap.CostPartial, false)
}

func TestCodexUsageResumeAndReset(t *testing.T) {
	history := New()
	history.ObserveCodex(CodexUsage{TurnID: "a", Model: "gpt-6.3-astra", Total: &Tokens{Input: 100, CacheRead: 500, Output: 50}})
	history.AddCodexChild(CodexUsage{TurnID: "a", Model: "gpt-5.4"}, Tokens{Input: 40, Output: 10})
	history.ResumeCodexTurn("a")

	tracker := New()
	tracker.PrependHistory(history)
	tracker.ProcessStarted(0)
	update := busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "a"}, bridgeproto.UsageUpdateBody{
		LastUsage:  &bridgeproto.TokenUsage{InputTokens: 50, CacheReadTokens: 100, OutputTokens: 10},
		TotalUsage: &bridgeproto.TokenUsage{InputTokens: 150, CacheReadTokens: 600, OutputTokens: 60},
	})
	result := busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "a"}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 500,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 50, OutputTokens: 10},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{"gpt-6.3-astra": {InputTokens: 150, CacheReadTokens: 600, OutputTokens: 60}},
	})
	if !tracker.Observe(update) {
		t.Fatal("新累计通知应计入")
	}
	tracker.Observe(result)
	if tracker.Observe(update) {
		t.Fatal("重复的累计通知不应再次计入")
	}
	u := tracker.Snapshot(nil)
	if len(u.Turns) != 1 || u.Total != (Tokens{Input: 190, CacheRead: 600, Output: 70}) || u.Turns[0].DurationMs == nil || *u.Turns[0].DurationMs != 500 || u.ContextTokens == nil || *u.ContextTokens != 150 || u.CostPartial {
		t.Fatalf("恢复时重复计入或丢失用量: %+v", u)
	}
	tracker.ObserveCodex(CodexUsage{TurnID: "b", Total: &Tokens{Input: 180, CacheRead: 680, Output: 72}})
	v := tracker.Snapshot(nil)
	if len(v.Turns) != 2 || v.Turns[1].Tokens != (Tokens{Input: 30, CacheRead: 80, Output: 12}) {
		t.Fatalf("第二轮未按主会话增量计入: %+v", v)
	}
	tracker.Observe(busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessCodex}, bridgeproto.ConversationResetBody{}))
	tracker.ObserveCodex(CodexUsage{TurnID: "c", Model: "gpt-5.4", Total: &Tokens{Input: 8}})
	if got := tracker.Snapshot(nil); len(got.Turns) != 3 || got.Turns[2].Tokens.Input != 8 {
		t.Fatalf("清空后没有从零开始统计: %+v", got)
	}
}

func TestCodexLatestWindowOverridesEarlierQuery(t *testing.T) {
	meter := New()
	meter.ContextUsageAnsweredBus(contextBusAnswer(t, bridgeproto.ContextUsageResult{Model: "gpt-5.4", MaxTokens: 200000}))
	meter.ObserveCodex(CodexUsage{TurnID: "a", Model: "gpt-5.4", Window: 475000, Total: &Tokens{Input: 237500}})
	got := meter.Snapshot(nil)
	if got.ContextWindow == nil || *got.ContextWindow != 475000 || got.Fraction == nil || *got.Fraction != 0.5 {
		t.Fatalf("窗口未更新：%+v", got)
	}
}

func TestCodexAutoReviewFreeInTracker(t *testing.T) {
	meter := New()
	meter.ObserveCodex(CodexUsage{TurnID: "a", Model: "codex-auto-review", Tier: "priority", Total: &Tokens{Input: 100000, Output: 10000}})
	meter.AddCodexChild(CodexUsage{TurnID: "a", Model: "gpt-5.4", Tier: "priority", AutoApproved: true}, Tokens{Input: 50000, Output: 5000})
	snap := meter.Snapshot(nil)
	near(t, "auto review cost", snap.TotalCost, 0, 1e-12)
}

func TestCodexTrackerBillingModesAndHistoryPrepend(t *testing.T) {
	// API Key 会话：增量通知不重复传 Billing 时沿用已记身份，PrependHistory 后继续按官方 API 计费（无 1.5x 倍率）
	history := New()
	history.ObserveCodex(CodexUsage{TurnID: "a", Model: "gpt-6.2-astra", Tier: "priority", Billing: CodexBillingAPI, Total: &Tokens{Input: 100_000}})
	live := New()
	live.PrependHistory(history)
	live.ObserveCodex(CodexUsage{TurnID: "b", Tier: "priority", Total: &Tokens{Input: 150_000}})
	snapAPI := live.Snapshot(nil)
	// 150K input * $8/1M * API fast 2.0x = $2.40（若误套订阅 1.5x 则为 $3.60）
	near(t, "api total cost", snapAPI.TotalCost, 2.4, 1e-12)

	// 无前缀第三方中转：保留 token 统计，不生成虚假订阅美元
	relay := New()
	relay.ObserveCodex(CodexUsage{TurnID: "r1", Model: "gpt-6.2-astra", Tier: "priority", Billing: CodexBillingRelay, Total: &Tokens{Input: 100_000, Output: 20_000}})
	snapRelay := relay.Snapshot(nil)
	if snapRelay.Total != (Tokens{Input: 100_000, Output: 20_000}) {
		t.Fatalf("relay tokens = %+v", snapRelay.Total)
	}
	if snapRelay.TotalCost != nil || len(snapRelay.Turns) != 1 || snapRelay.Turns[0].CostUSD != nil {
		t.Fatalf("relay session should have nil CostUSD, got %+v", snapRelay)
	}

	// 从 API Key / 中转历史切回 ChatGPT 订阅后，显式 CodexBillingSubscription 必须覆盖历史身份恢复 1.5x 倍率
	resumedSub := New()
	resumedSub.PrependHistory(history)
	resumedSub.ObserveCodex(CodexUsage{TurnID: "b", Model: "gpt-6.2-astra", Billing: CodexBillingSubscription, Total: &Tokens{Input: 200_000}})
	snapSubAfterAPI := resumedSub.Snapshot(nil)
	// turn 0 (API fast 100K): $1.60；turn 1 (Subscription standard 100K delta * $8/1M * 1.5x): $1.20 -> 合计 $2.80
	near(t, "resumed subscription after api history", snapSubAfterAPI.TotalCost, 2.80, 1e-12)
}

func TestHistoryAndLiveTurnIDsSkipZeroTokenTurnsWithoutShifting(t *testing.T) {
	hist := New()
	hist.BeginHistoryTurn("h1")
	hist.RecordHistoryStep(HistoryStep{
		MessageID: "m1",
		Model:     "claude-sonnet-4-6",
		Usage:     &APITokens{Input: 100, Output: 20},
	})
	// 中间插入一轮无模型调用（0 token），不应把下一轮的 TurnID 挤错位
	hist.BeginHistoryTurn("h2")
	hist.BeginHistoryTurn("h3")
	hist.RecordHistoryStep(HistoryStep{
		MessageID: "m2",
		Model:     "claude-sonnet-4-6",
		Usage:     &APITokens{Input: 200, Output: 40},
	})
	hist.FinishHistory()

	live := New()
	live.PrependHistory(hist)
	live.SetLiveTurnID("u4")
	live.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 3000,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 50, OutputTokens: 10},
	}))

	snap := live.Snapshot(nil)
	if len(snap.Turns) != 3 {
		t.Fatalf("turns len = %d, want 3: %+v", len(snap.Turns), snap.Turns)
	}
	if snap.Turns[0].TurnID != "h1" || snap.Turns[1].TurnID != "h3" || snap.Turns[2].TurnID != "u4" {
		t.Fatalf("turn IDs = [%q, %q, %q], want [h1, h3, u4]", snap.Turns[0].TurnID, snap.Turns[1].TurnID, snap.Turns[2].TurnID)
	}
}

func TestConversationResetClearsLiveTurnID(t *testing.T) {
	meter := New()
	meter.SetLiveTurnID("u1")
	meter.Observe(busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "t1"}, bridgeproto.UsageUpdateBody{
		Model:      "gpt-6.3-astra",
		TotalUsage: &bridgeproto.TokenUsage{InputTokens: 100, OutputTokens: 10},
	}))
	meter.Observe(busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessCodex}, bridgeproto.ConversationResetBody{}))

	if meter.liveTurnID != "" {
		t.Fatalf("conversation_reset 后 liveTurnID = %q, want empty", meter.liveTurnID)
	}
	// 再收到普通 TurnResultBody 时不应沿用清空前的 u1
	meter.Observe(busFrame(t, bridgeproto.Header{}, bridgeproto.TurnResultBody{
		Outcome: bridgeproto.OutcomeCompleted,
		Usage:   &bridgeproto.TokenUsage{InputTokens: 20, OutputTokens: 5},
	}))
	snap := meter.Snapshot(nil)
	if len(snap.Turns) != 2 || snap.Turns[1].TurnID != "" {
		t.Fatalf("conversation_reset 后新轮次不应沿用旧 TurnID：%+v", snap.Turns)
	}
}

func TestBridgeProtoV2UsageWithThoughtTokens(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	meter.SetLiveTurnID("u-v2-1")

	initLine := busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-v2"}, bridgeproto.SessionInitBody{
		SessionID: "s-v2",
		Model:     "gemini-4-neon",
	})
	usageLine := busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-v2"}, bridgeproto.UsageUpdateBody{
		ContextUsed:   42000,
		ContextWindow: 1_000_000,
		Model:         "gemini-4-neon",
		TurnUsage: &bridgeproto.TokenUsage{
			InputTokens:           2000,
			OutputTokens:          500,
			ThoughtTokens:         320,
			CacheReadTokens:       40000,
			OutputIncludesThought: true,
		},
		Timing: &bridgeproto.StepTiming{TTFTMs: 250, DurationMs: 1000, OutputTokens: 500},
	})
	resultLine := busFrame(t, bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-v2"}, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		StopReason: bridgeproto.StopReasonEndTurn,
		DurationMs: 1800,
		Usage: &bridgeproto.TokenUsage{
			InputTokens:           2000,
			OutputTokens:          500,
			ThoughtTokens:         320,
			CacheReadTokens:       40000,
			OutputIncludesThought: true,
		},
		ModelUsage: map[string]bridgeproto.ModelUsageEntry{
			"gemini-4-neon": {
				InputTokens:           2000,
				OutputTokens:          500,
				ThoughtTokens:         320,
				CacheReadTokens:       40000,
				ContextWindow:         1_000_000,
				OutputIncludesThought: true,
			},
		},
	})

	meter.Observe(initLine)
	if !meter.Observe(usageLine) {
		t.Fatal("UsageUpdateBody should update tracker")
	}
	if !meter.Observe(resultLine) {
		t.Fatal("TurnResultBody should update tracker")
	}
	snap := meter.Snapshot(nil)
	if snap.ContextTokens == nil || *snap.ContextTokens != 42000 {
		t.Fatalf("ContextTokens = %v, want 42000", snap.ContextTokens)
	}
	if snap.ContextWindow == nil || *snap.ContextWindow != 1_000_000 {
		t.Fatalf("ContextWindow = %v, want 1000000", snap.ContextWindow)
	}
	if len(snap.Turns) != 1 || snap.Turns[0].ThoughtTokens != 320 || snap.TotalThoughtTokens != 320 {
		t.Fatalf("ThoughtTokens mismatch: %+v", snap)
	}
	if snap.Total != (Tokens{Input: 2000, Output: 500, CacheRead: 40000}) {
		t.Fatalf("Total mismatch: %+v", snap.Total)
	}
}
