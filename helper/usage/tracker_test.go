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

// 样本取自 Claude Code 2.1.327 在手机上的一次真实 stream-json 输出（三轮：两条短消息、一次 /compact），
// 只留与用量有关的字段，会话号等换成了假的。用例和 Kotlin 的 UsageTrackerTest 一一对应。
const (
	start1 = `{"type":"stream_event","event":{"type":"message_start","message":{"model":"claude-opus-5-5","id":"msg_1","usage":{"input_tokens":2,"cache_creation_input_tokens":11329,"cache_read_input_tokens":13021,"output_tokens":4}}},"parent_tool_use_id":null}`
	delta1 = `{"type":"stream_event","event":{"type":"message_delta","usage":{"input_tokens":2,"cache_creation_input_tokens":11329,"cache_read_input_tokens":13021,"output_tokens":4}},"parent_tool_use_id":null}`
	// result 行的键序不固定：type 在后面
	result1  = `{"duration_api_ms":1468,"duration_ms":2100,"total_cost_usd":0.09332420000000001,"usage":{"input_tokens":2,"cache_creation_input_tokens":11329,"cache_read_input_tokens":13021,"output_tokens":4},"modelUsage":{"claude-opus-5-5":{"inputTokens":2,"outputTokens":4,"cacheReadInputTokens":13021,"cacheCreationInputTokens":11329,"costUSD":0.09332420000000001,"contextWindow":1000000}},"type":"result","subtype":"success"}`
	delta2   = `{"type":"stream_event","event":{"type":"message_delta","usage":{"input_tokens":2,"cache_creation_input_tokens":11482,"cache_read_input_tokens":15364,"output_tokens":4}},"parent_tool_use_id":null}`
	result2  = `{"total_cost_usd":0.188341,"usage":{"input_tokens":2,"cache_creation_input_tokens":11482,"cache_read_input_tokens":15364,"output_tokens":4},"modelUsage":{"claude-opus-5-5":{"inputTokens":4,"outputTokens":8,"cacheReadInputTokens":28385,"cacheCreationInputTokens":22811,"costUSD":0.188341,"contextWindow":1000000}},"type":"result","subtype":"success"}`
	boundary = `{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"manual","pre_tokens":26852,"post_tokens":7459,"cumulative_dropped_tokens":19393,"duration_ms":7070}}`
	// /compact 这一轮：result.usage 全是 0，压缩请求的花费只体现在累计里
	result3 = `{"is_error":false,"num_turns":0,"total_cost_usd":0.23370600000000002,"usage":{"input_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":0},"modelUsage":{"claude-opus-5-5":{"inputTokens":2164,"outputTokens":607,"cacheReadInputTokens":52750,"cacheCreationInputTokens":25295,"costUSD":0.23370600000000002,"contextWindow":1000000}},"subtype":"success","result":"","type":"result"}`
)

func observe(t *Tracker, lines ...string) {
	for _, l := range lines {
		t.Observe([]byte(l))
	}
}

func contextAnswer(totalTokens, maxTokens int64) []byte {
	return fmt.Appendf(nil, `{"subtype":"success","request_id":"zeta-9","response":{"totalTokens":%d,"maxTokens":%d,"model":"claude-opus-5-5"}}`, totalTokens, maxTokens)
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
	observe(meter, start1)
	eqPtr(t, "context", meter.Snapshot(nil).ContextTokens, 24356)
	observe(meter, delta1, result1, delta2)
	// 和压缩时 Claude Code 报的 pre_tokens 一致
	eqPtr(t, "context", meter.Snapshot(nil).ContextTokens, 26852)
	observe(meter, result2, boundary)
	after := meter.Snapshot(nil)
	eqPtr(t, "压缩后 context", after.ContextTokens, 7459)
	eq(t, "compactions", after.Compactions, 1)
	eq(t, "model", after.Model, "claude-opus-5-5")
	// 没问过 Claude Code 时用模型本身的窗口
	eqPtr(t, "window", after.ContextWindow, 1_000_000)
	// post_tokens 不含系统提示和工具：压缩后 Claude Code 的估算到了就换上
	eq(t, "estimated", after.ContextEstimated, true)
	meter.ContextUsageAnswered(contextAnswer(27040, 400_000))
	eqPtr(t, "估算的 context", meter.Snapshot(nil).ContextTokens, 27040)
	eq(t, "estimated", meter.Snapshot(nil).ContextEstimated, true)
	eqPtr(t, "Claude Code 的窗口", meter.Snapshot(nil).ContextWindow, 400_000)
	// 有实测数之后，估算不再覆盖它
	observe(meter, delta2)
	meter.ContextUsageAnswered(contextAnswer(30000, 400_000))
	eqPtr(t, "实测的 context", meter.Snapshot(nil).ContextTokens, 26852)
	eq(t, "estimated", meter.Snapshot(nil).ContextEstimated, false)
}

func TestTurnsAreDeltasOfTheProcessTotals(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	observe(meter, start1, delta1, result1, delta2, result2, boundary, result3)
	u := meter.Snapshot(nil)
	if len(u.Turns) != 3 {
		t.Fatalf("turns = %d，应为 3", len(u.Turns))
	}
	eq(t, "turn 0", u.Turns[0].Tokens, Tokens{2, 4, 13021, 11329})
	near(t, "turn 0 cost", u.Turns[0].CostUSD, 0.0933242, 1e-9)
	eqPtr(t, "turn 0 duration", u.Turns[0].DurationMs, 2100)
	eq(t, "turn 1", u.Turns[1].Tokens, Tokens{2, 4, 15364, 11482})
	near(t, "turn 1 cost", u.Turns[1].CostUSD, 0.188341-0.0933242, 1e-9)
	eq(t, "turn 2", u.Turns[2].Tokens, Tokens{2160, 599, 24365, 2484})
	near(t, "turn 2 cost", u.Turns[2].CostUSD, 0.233706-0.188341, 1e-9)
	near(t, "total cost", u.TotalCost, 0.233706, 1e-9)
	eq(t, "total", u.Total, Tokens{2164, 607, 52750, 25295})
	eq(t, "cost partial", u.CostPartial, false)
}

func TestResumedProcessWithoutCarriedTotalsKeepsCost(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	observe(meter, result1)
	near(t, "cost", meter.Snapshot(nil).Turns[0].CostUSD, 0.0933242, 1e-9)
}

func TestCountersThatStartOverDoNotGiveNegativeTurns(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	observe(meter, result1, result2, `{"type":"conversation_reset","new_conversation_id":"s2"}`)
	if c := meter.Snapshot(nil).ContextTokens; c != nil {
		t.Errorf("/clear 之后 context 应当没有，得到 %d", *c)
	}
	observe(meter, `{"type":"result","total_cost_usd":0.01,"usage":{"input_tokens":3,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":900},"modelUsage":{"claude-opus-5-5":{"inputTokens":3,"outputTokens":5,"cacheReadInputTokens":0,"cacheCreationInputTokens":900}}}`)
	turns := meter.Snapshot(nil).Turns
	last := turns[len(turns)-1]
	eq(t, "tokens", last.Tokens, Tokens{3, 5, 0, 900})
	near(t, "cost", last.CostUSD, 0.01, 1e-9)
}

func TestSubagentMessagesDoNotMoveTheContext(t *testing.T) {
	meter := New()
	observe(meter, delta1,
		`{"type":"stream_event","event":{"type":"message_delta","usage":{"input_tokens":5,"cache_read_input_tokens":90000,"output_tokens":10}},"parent_tool_use_id":"toolu_1"}`)
	eqPtr(t, "context", meter.Snapshot(nil).ContextTokens, 24356)
}

func TestClaudeWindowWinsAndIsRemembered(t *testing.T) {
	meter := New()
	observe(meter, result1)
	meter.ContextUsageAnswered([]byte(`{"subtype":"success","request_id":"zeta-2","response":{"totalTokens":12410,"maxTokens":400000,"rawMaxTokens":400000,"model":"claude-opus-5-5"}}`))
	u := meter.Snapshot(nil)
	eqPtr(t, "window", u.ContextWindow, 400_000)
	model, window, ok := meter.LearnedWindow()
	if !ok || model != "claude-opus-5-5" || window != 400_000 {
		t.Errorf("learned = %q %d %v", model, window, ok)
	}
	// result1 之前没有消息事件，上下文先用 Claude Code 的估算
	eqPtr(t, "context", u.ContextTokens, 12410)
	meter.SettingsAnswered([]byte(`{"subtype":"success","request_id":"zeta-3","response":{"effective":{},"applied":{"model":"claude-opus-5-5","effort":"xhigh"}}}`))
	eq(t, "applied effort", meter.Snapshot(nil).AppliedEffort, "xhigh")
}

var historyLines = []string{
	`{"type":"user","message":{"content":[{"type":"text","text":"a"}]}}`,
	`{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":2,"output_tokens":40,"cache_read_input_tokens":100,"cache_creation_input_tokens":10},"content":[{"type":"thinking","thinking":"x"}]}}`,
	`{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":2,"output_tokens":40,"cache_read_input_tokens":100,"cache_creation_input_tokens":10},"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]}}`,
	`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`,
	`{"type":"assistant","message":{"id":"m2","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":5,"cache_read_input_tokens":150,"cache_creation_input_tokens":20},"content":[{"type":"text","text":"done"}]}}`,
	`{"type":"user","message":{"content":[{"type":"text","text":"b"}]}}`,
	`{"type":"assistant","message":{"id":"m3","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":2,"cache_read_input_tokens":170,"cache_creation_input_tokens":8},"content":[{"type":"text","text":"ok"}]}}`,
}

func readHistory(lines []string) *Tracker {
	h := New()
	for _, l := range lines {
		h.ObserveHistory([]byte(l))
	}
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
	history := readHistory(historyLines)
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

	compacted := readHistory(append(append([]string(nil), historyLines...),
		`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"manual","pre_tokens":181,"post_tokens":60}}`))
	eqPtr(t, "压缩后 context", compacted.Snapshot(nil).ContextTokens, 60)
	eq(t, "compactions", compacted.Snapshot(nil).Compactions, 1)
	// 重新打开后起了进程：压缩后的数是估算，换成 Claude Code 报的
	reopened := New()
	reopened.PrependHistory(compacted)
	reopened.ContextUsageAnswered(contextAnswer(24400, 400_000))
	eqPtr(t, "重新打开后 context", reopened.Snapshot(nil).ContextTokens, 24400)

	live := New()
	live.ProcessStarted(0)
	observe(live, result1)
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
	eq(t, "CompactNotice", CompactNotice([]byte(boundary)).String(), "上下文已压缩（压缩前 26.9K）")
	eq(t, "CompactNotice auto", CompactNotice([]byte(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto"}}`)).String(), "上下文已自动压缩")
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

// 压缩点：Claude Code 报的不含百分比，按百分比压到更早；关着时没有压缩点。
func TestCompactPointAndFractions(t *testing.T) {
	meter := New()
	meter.ProcessStarted(50)
	meter.ContextUsageAnswered([]byte(`{"response":{"totalTokens":100000,"maxTokens":400000,"isAutoCompactEnabled":true,"autoCompactThreshold":367000}}`))
	u := meter.Snapshot(nil)
	eqPtr(t, "compact at", u.CompactAt, 190_000)
	eqPtr(t, "auto compact", u.AutoCompact, true)
	eqPtr(t, "fraction", u.Fraction, 0.25)
	eqPtr(t, "compact fraction", u.CompactFraction, 0.475)
	eq(t, "level", u.Level, LevelNormal)
	u.ContextTokens = ptr[int64](152_000)
	u.fill()
	eq(t, "level near compact", u.Level, LevelWarning)

	// 40 万窗口（报的压缩点 367000）、70%：Claude Code 实际在 266000 压缩
	// （契约测试 helper/tests/contract/autocompact 的 TestPercentOverrideThresholdForA400kWindowAt70）
	eqPtr(t, "40 万的 70%", compactThreshold(ptr[int64](367_000), 70), 266_000)
	// 10 万的 29%：双精度算出 28999
	eqPtr(t, "29%", compactThreshold(ptr[int64](100_000-summaryBuffer), 29), 28_999)
	eqPtr(t, "百分比不在 1..100", compactThreshold(ptr[int64](5000), 0), 5000)

	meter.ContextUsageAnswered([]byte(`{"response":{"maxTokens":1000000,"isAutoCompactEnabled":false}}`))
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
		if !decode([]byte(s), &a) {
			t.Fatal(s)
		}
		return &a
	}
	plain := u(`{"input_tokens":1000000}`)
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
			t.Errorf("%s：%v %v，应为 %v", model, got, ok, want)
		}
	}
	for _, unknown := range []string{"claude-unknown-1", "gemini-3.8-flash"} {
		if _, ok := estimateCost(unknown, plain); ok {
			t.Errorf("不在表里的模型 %s 应当算不出来", unknown)
		}
	}
	// Gemini 3.5 Flash-Lite：输入 $0.30、缓存读 $0.03、输出 $2.50、默认缓存写 1.25 倍 ($0.375)
	gotLite, ok := estimateCost("gemini-3.5-flash-lite", u(`{"input_tokens":100000,"cache_read_input_tokens":1000000,"cache_creation_input_tokens":200000,"output_tokens":10000}`))
	wantLite := (100_000*0.30 + 1_000_000*0.03 + 200_000*0.30*1.25 + 10_000*2.50) / 1e6
	if !ok || math.Abs(gotLite-wantLite) > 1e-12 {
		t.Errorf("Gemini 3.5 Flash-Lite 费用 = %v (ok=%v)，应为 %v", gotLite, ok, wantLite)
	}
	if _, ok := estimateCost("claude-opus-5-5", u(`{}`)); ok {
		t.Error("空的 usage 应当算不出来")
	}
	// Claude：5 分钟档按 1.25 倍、其余按 2 倍；快速模式整体 2 倍
	got, _ := estimateCost("claude-opus-5-5", u(`{"cache_creation_input_tokens":1000000,"cache_creation":{"ephemeral_5m_input_tokens":400000},"speed":"fast"}`))
	if want := (400_000*4*1.25 + 600_000*4*2) * 2 / 1e6; math.Abs(got-want) > 1e-12 {
		t.Errorf("Claude 缓存写入 = %v，应为 %v", got, want)
	}
	// Gemini 4：输入 $3、缓存读 $0.15、输出 $15、默认缓存写 1.25 倍 ($3.75)
	gotGem, ok := estimateCost("gemini-4-neon-high", u(`{"input_tokens":100000,"cache_read_input_tokens":1000000,"cache_creation_input_tokens":200000,"output_tokens":10000}`))
	wantGem := (100_000*3 + 1_000_000*0.15 + 200_000*3*1.25 + 10_000*15) / 1e6
	if !ok || math.Abs(gotGem-wantGem) > 1e-12 {
		t.Errorf("Gemini 4 Neon 费用 = %v (ok=%v)，应为 %v", gotGem, ok, wantGem)
	}
}

func TestAgyMultiTurnEstimatesEveryTurn(t *testing.T) {
	meter := New()
	meter.Observe([]byte(`{"type":"assistant","message":{"model":"gemini-4-neon-high","usage":{"input_tokens":25000}}}`))
	meter.Observe([]byte(`{"type":"result","subtype":"success","usage":{"input_tokens":100000,"output_tokens":10000,"cache_read_input_tokens":500000,"cache_creation_input_tokens":0},"modelUsage":{"gemini-4-neon-high":{"inputTokens":100000,"outputTokens":10000,"cacheReadInputTokens":500000,"cacheCreationInputTokens":0,"contextWindow":512000}}}`))
	meter.Observe([]byte(`{"type":"assistant","message":{"model":"gemini-4-carbon-high","usage":{"input_tokens":40000}}}`))
	meter.Observe([]byte(`{"type":"result","subtype":"success","usage":{"input_tokens":50000,"output_tokens":5000,"cache_read_input_tokens":200000,"cache_creation_input_tokens":0},"modelUsage":{"gemini-4-carbon-high":{"inputTokens":150000,"outputTokens":15000,"cacheReadInputTokens":700000,"cacheCreationInputTokens":0,"contextWindow":512000}}}`))
	// 第 3 轮：抢占迟到轮次并入 modelUsage，使增量 tokens (80k/8k/300k) 大于单轮 usage (50k/5k/200k)，仍应按单模型增量估全额
	meter.Observe([]byte(`{"type":"assistant","message":{"model":"gemini-4-carbon-high","usage":{"input_tokens":50000}}}`))
	meter.Observe([]byte(`{"type":"result","subtype":"success","usage":{"input_tokens":50000,"output_tokens":5000,"cache_read_input_tokens":200000,"cache_creation_input_tokens":0},"modelUsage":{"gemini-4-carbon-high":{"inputTokens":230000,"outputTokens":23000,"cacheReadInputTokens":1000000,"cacheCreationInputTokens":0,"contextWindow":512000}}}`))

	snap := meter.Snapshot(nil)
	if len(snap.Turns) != 3 {
		t.Fatalf("turns = %d，应为 3", len(snap.Turns))
	}
	want1 := (100_000*3 + 500_000*0.15 + 10_000*15) / 1e6
	want2 := (50_000*4 + 200_000*0.20 + 5_000*20) / 1e6
	want3 := (80_000*4 + 300_000*0.20 + 8_000*20) / 1e6
	near(t, "turn 0 cost", snap.Turns[0].CostUSD, want1, 1e-12)
	near(t, "turn 1 cost", snap.Turns[1].CostUSD, want2, 1e-12)
	near(t, "turn 2 cost", snap.Turns[2].CostUSD, want3, 1e-12)
	near(t, "total cost", snap.TotalCost, want1+want2+want3, 1e-12)
	eq(t, "cost estimated", snap.CostEstimated, true)
	eq(t, "cost partial", snap.CostPartial, false)
}

func TestLiveAssistantIncludesMainAndSubagentBeforeResult(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	m1 := `{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1000,"output_tokens":200,"cache_read_input_tokens":10000,"cache_creation_input_tokens":0}},"parent_tool_use_id":null}`
	if !meter.Observe([]byte(m1)) {
		t.Fatal("首条主对话 assistant 应触发变化")
	}
	if meter.Observe([]byte(m1)) {
		t.Fatal("重复的同 id 同 usage 不应再次触发变化")
	}
	sub1 := `{"type":"assistant","message":{"id":"s1","model":"claude-sonnet-5-5","usage":{"input_tokens":500,"output_tokens":100,"cache_read_input_tokens":2000,"cache_creation_input_tokens":0}},"parent_tool_use_id":"toolu_1"}`
	if !meter.Observe([]byte(sub1)) {
		t.Fatal("子代理 assistant 应触发实时用量变化")
	}

	mid := meter.Snapshot(nil)
	eqPtr(t, "进行中 context 只看主对话", mid.ContextTokens, 11200)
	eq(t, "进行中 turns 为空", len(mid.Turns), 0)
	eq(t, "进行中 total 含主对话与子代理", mid.Total, Tokens{Input: 1500, Output: 300, CacheRead: 12000})
	wantMidCost := (1000*4+200*20+10000*0.20)/1e6 + (500*2+100*10+2000*0.10)/1e6
	near(t, "进行中估算费用", mid.TotalCost, wantMidCost, 1e-12)
	eq(t, "进行中费用标估算", mid.CostEstimated, true)

	// result 到达后清空 liveMsgs，以 Claude Code 权威累计结算，不重复计算
	meter.Observe([]byte(`{"type":"result","subtype":"success","total_cost_usd":0.05,"usage":{"input_tokens":1000,"output_tokens":200,"cache_read_input_tokens":10000,"cache_creation_input_tokens":0},"modelUsage":{"claude-opus-5-5":{"inputTokens":1000,"outputTokens":200,"cacheReadInputTokens":10000,"cacheCreationInputTokens":0},"claude-sonnet-5-5":{"inputTokens":500,"outputTokens":100,"cacheReadInputTokens":2000,"cacheCreationInputTokens":0}}}`))
	done := meter.Snapshot(nil)
	eq(t, "结算后 total 不重复", done.Total, Tokens{Input: 1500, Output: 300, CacheRead: 12000})
	near(t, "结算后费用用权威值", done.TotalCost, 0.05, 1e-12)
	eq(t, "结算后不再标估算", done.CostEstimated, false)

	sub2 := `{"type":"assistant","message":{"id":"s2","model":"claude-sonnet-5-5","usage":{"input_tokens":1000,"output_tokens":50,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}},"parent_tool_use_id":"toolu_bg"}`
	if !meter.Observe([]byte(sub2)) {
		t.Fatal("空闲期后台子代理应触发变化")
	}
	afterBg := meter.Snapshot(nil)
	eq(t, "后台增量并入 total", afterBg.Total, Tokens{Input: 2500, Output: 350, CacheRead: 12000})
	near(t, "后台增量并入费用", afterBg.TotalCost, 0.05+(1000*2+50*10)/1e6, 1e-12)
	eq(t, "含未结算估算标 estimated", afterBg.CostEstimated, true)
}

func TestExternalUsageBaselineAndLiveDelta(t *testing.T) {
	meter := New()
	h := readHistory([]string{
		`{"type":"user","message":{"content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"assistant","message":{"id":"h1","model":"gemini-4-neon-high","usage":{"input_tokens":1000,"output_tokens":100,"cache_read_input_tokens":5000,"cache_creation_input_tokens":0}}}`,
		`{"type":"subagent_usage","tool_use_id":"agy-children","models":[{"model":"gemini-4-hydrogen-high","usage":{"input_tokens":2000,"output_tokens":200,"cache_read_input_tokens":8000,"cache_creation_input_tokens":0}}]}`,
	})
	meter.PrependHistory(h)
	meter.SetExternalBaseline(ExternalUsage{
		MainTotal: Tokens{Input: 1000, Output: 100, CacheRead: 5000},
		Children:  map[string]Tokens{"gemini-4-hydrogen-high": {Input: 2000, Output: 200, CacheRead: 8000}},
	})
	baseSnap := meter.Snapshot(nil)

	meter.SetExternalUsage(ExternalUsage{
		MainTotal:       Tokens{Input: 1000, Output: 100, CacheRead: 5000},
		MainLatestModel: "gemini-4-neon-high",
		Children:        map[string]Tokens{"gemini-4-hydrogen-high": {Input: 2000, Output: 200, CacheRead: 8000}},
	})
	eq(t, "基线相等时不重复", meter.Snapshot(nil).Total, baseSnap.Total)

	if !meter.SetExternalUsage(ExternalUsage{
		MainTotal:       Tokens{Input: 1500, Output: 150, CacheRead: 7000},
		MainLatestModel: "gemini-4-neon-high",
		Children:        map[string]Tokens{"gemini-4-hydrogen-high": {Input: 5000, Output: 500, CacheRead: 18000}},
	}) {
		t.Fatal("落盘增长应触发变化")
	}
	liveSnap := meter.Snapshot(nil)
	eq(t, "实时增量精确叠加", liveSnap.Total, Tokens{Input: 6500, Output: 650, CacheRead: 25000})
	wantExtra := (500*3+50*15+2000*0.15)/1e6 + (3000*1.5+300*7.5+10000*0.075)/1e6
	near(t, "实时总费用含主会话进行中与子代理增量", liveSnap.TotalCost, *baseSnap.TotalCost+wantExtra, 1e-12)

	// 本轮主会话结束上报 result，mainSettled 追平后不得把主会话 500/50/2000 再算一遍，子代理增量仍保留
	meter.Observe([]byte(`{"type":"assistant","message":{"model":"gemini-4-neon-high","usage":{"input_tokens":7000}}}`))
	meter.Observe([]byte(`{"type":"result","subtype":"success","usage":{"input_tokens":500,"output_tokens":50,"cache_read_input_tokens":2000,"cache_creation_input_tokens":0},"modelUsage":{"gemini-4-neon-high":{"inputTokens":500,"outputTokens":50,"cacheReadInputTokens":2000,"cacheCreationInputTokens":0}}}`))
	settled := meter.Snapshot(nil)
	eq(t, "主会话结算后总量不变且不重复", settled.Total, liveSnap.Total)
	near(t, "主会话结算后总费用一致", settled.TotalCost, *liveSnap.TotalCost, 1e-12)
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
	observe(meter, start1, delta1, result1)
	data, err := json.Marshal(meter.Snapshot(nil))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, part := range []string{
		`"context_tokens":24356`, `"context_window":1000000`, `"model":"claude-opus-5-5"`,
		`"tokens":{"input":2,"output":4,"cache_read":13021,"cache_write":11329,"total":24356}`, `"duration_ms":2100`,
		`"total_cost":0.0933242`, `"fraction":0.024356`, `"level":"normal"`,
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

func TestMalformedLines(t *testing.T) {
	meter := New()
	if meter.Observe([]byte(`not json`)) {
		t.Error("不是 JSON 的行不该算变化")
	}
	observe(meter, `{"type":"stream_event","event":{"type":"message_delta","usage":{"input_tokens":"x","output_tokens":7}},"parent_tool_use_id":null}`)
	eqPtr(t, "context", meter.Snapshot(nil).ContextTokens, 7)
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
	lines := append([]string(nil), historyLines[:3]...)
	lines = append(lines, `{"type":"subagent_usage","tool_use_id":"t1","models":[`+
		`{"model":"claude-sonnet-5-5","usage":{"input_tokens":10,"output_tokens":100,"cache_read_input_tokens":1000,"cache_creation_input_tokens":0}},`+
		`{"model":"claude-unknown","usage":{"input_tokens":1,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}]}`)
	lines = append(lines, historyLines[3:]...)
	restored := readHistory(lines).Snapshot(nil)
	eqPtr(t, "context", restored.ContextTokens, 181)
	if len(restored.Turns) != 2 {
		t.Fatalf("turns = %d，应为 2", len(restored.Turns))
	}
	eq(t, "turn 0", restored.Turns[0].Tokens, Tokens{3 + 11, 45 + 100, 250 + 1000, 30})
	if restored.Turns[0].CostUSD != nil {
		t.Fatalf("turn 0 cost = %v，应估不出来", *restored.Turns[0].CostUSD)
	}

	priced := append([]string(nil), historyLines[:3]...)
	priced = append(priced, `{"type":"subagent_usage","tool_use_id":"t1","models":[`+
		`{"model":"claude-sonnet-5-5","usage":{"input_tokens":10,"output_tokens":100,"cache_read_input_tokens":1000,"cache_creation_input_tokens":0}}]}`)
	priced = append(priced, historyLines[3:]...)
	turn := readHistory(priced).Snapshot(nil).Turns[0]
	// 主对话的 1202e-6，加上 Sonnet 5.5 的 10×2 + 100×10 + 1000×0.1 = 1120（每百万）
	near(t, "turn 0 cost", turn.CostUSD, 1202e-6+1120e-6, 1e-12)
	eq(t, "estimated", turn.CostEstimated, true)
}

func TestLiveSubagentSurvivesZeroResultAndUnknownBaseResult(t *testing.T) {
	meter := New()
	observe(meter,
		`{"type":"assistant","parent_tool_use_id":"toolu_bg","message":{"id":"sub_1","model":"claude-sonnet-5-5","usage":{"input_tokens":100,"output_tokens":20,"cache_read_input_tokens":500,"cache_creation_input_tokens":0}}}`,
		`{"type":"result","subtype":"success","usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}`,
	)
	eq(t, "after zero result", meter.Snapshot(nil).Total, Tokens{Input: 100, Output: 20, CacheRead: 500})

	observe(meter,
		`{"type":"assistant","parent_tool_use_id":null,"message":{"id":"main_1","model":"claude-opus-5-5","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`,
		`{"type":"result","subtype":"success","total_cost_usd":0.01,"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},"modelUsage":{"claude-opus-5-5":{"inputTokens":900,"outputTokens":50,"cacheReadInputTokens":0,"cacheCreationInputTokens":0}}}`,
	)
	eq(t, "after unknown-base result", meter.Snapshot(nil).Total, Tokens{Input: 110, Output: 25, CacheRead: 500})
}

func TestObserveHistoryCacheCreationSpeedAndTurnDuration(t *testing.T) {
	lines := []string{
		`{"type":"user","message":{"content":[{"type":"text"}]}}`,
		`{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":1000000,"cache_creation":{"ephemeral_5m_input_tokens":1000000},"speed":"fast"}}}`,
		`{"type":"subagent_usage","tool_use_id":"t1","models":[` +
			`{"model":"claude-sonnet-5-5","usage":{"input_tokens":1000000,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}},` +
			`{"model":"claude-sonnet-5-5","usage":{"input_tokens":1000000,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"speed":"fast"}}]}`,
		`{"type":"system","subtype":"turn_duration","duration_ms":4250}`,
	}
	snap := readHistory(lines).Snapshot(nil)
	if len(snap.Turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(snap.Turns))
	}
	turn := snap.Turns[0]
	eqPtr(t, "duration_ms", turn.DurationMs, 4250)
	// 主对话：Opus 5.5 输入 4.0，5m 缓存写入 1.25x = 5.0，fast 2x = 10.0
	// 子代理：Sonnet 5.5 普通 1M input = 2.0，fast 1M input = 4.0
	near(t, "turn cost", turn.CostUSD, 16.0, 1e-9)
}

func TestCodexResultEstimatesCostFromModelUsageKey(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	// 首轮未先收到带 model 的 assistant，result 仅通过 modelUsage 携带模型键 gpt-6.2-astra
	observe(meter,
		`{"type":"result","subtype":"success","usage":{"input_tokens":100000,"output_tokens":10000,"cache_read_input_tokens":500000,"cache_creation_input_tokens":0},`+
			`"modelUsage":{"gpt-6.2-astra":{"inputTokens":200000,"outputTokens":20000,"cacheReadInputTokens":1000000,"cacheCreationInputTokens":0}}}`,
	)
	snap := meter.Snapshot(nil)
	eq(t, "model", snap.Model, "gpt-6.2-astra")
	// 200k * 8 + 1M * 0.4 + 20k * 40 = 1.6 + 0.4 + 0.8 = 2.8 USD
	near(t, "total cost", snap.TotalCost, 2.8, 1e-9)
	eq(t, "cost estimated", snap.CostEstimated, true)
	eq(t, "cost partial", snap.CostPartial, false)
}

func TestCodexUsageDuringHistoryLoadAndResume(t *testing.T) {
	history := New()
	history.ObserveCodex(CodexUsage{TurnID: "a", Model: "gpt-6.3-astra", Total: &Tokens{Input: 100, CacheRead: 500, Output: 50}})
	history.AddCodexChild(CodexUsage{TurnID: "a", Model: "gpt-5.4"}, Tokens{Input: 40, Output: 10})
	tracker := New()
	tracker.AwaitHistory()
	const update = `{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"a","total":{"input":150,"cache_read":600,"output":60},"last":{"input":50,"cache_read":100,"output":10}}}}`
	const result = `{"type":"result","codex_turn_id":"a","duration_ms":500,"usage":{"input_tokens":50,"output_tokens":10},"modelUsage":{"gpt-6.3-astra":{"inputTokens":150,"cacheReadInputTokens":600,"outputTokens":60}}}`
	tracker.Observe([]byte(update))
	tracker.Observe([]byte(result))
	tracker.PrependHistory(history)
	tracker.ProcessStarted(0)
	if tracker.Observe([]byte(update)) {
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
	tracker.Observe([]byte(`{"type":"conversation_reset"}`))
	tracker.ObserveCodex(CodexUsage{TurnID: "c", Model: "gpt-5.4", Total: &Tokens{Input: 8}})
	if got := tracker.Snapshot(nil); len(got.Turns) != 3 || got.Turns[2].Tokens.Input != 8 {
		t.Fatalf("清空后没有从零开始统计: %+v", got)
	}
}

func TestCodexClearAndCompactDuringLoad(t *testing.T) {
	history := New()
	history.ObserveCodex(CodexUsage{TurnID: "a", Model: "gpt-5.4", Window: 200000, Total: &Tokens{Input: 100}})
	meter := New()
	meter.AwaitHistory()
	observe(meter,
		`{"type":"system","subtype":"init"}`,
		`{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"a","total":{"input":110}}}}`,
		`{"type":"conversation_reset"}`,
		`{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"b","total":{"input":20}}}}`,
		`{"type":"system","subtype":"compact_boundary"}`)
	meter.PrependHistory(history)
	got := meter.Snapshot(nil)
	if got.Total.Input != 130 || len(got.Turns) != 2 || got.Turns[1].Tokens.Input != 20 || got.ContextTokens != nil || got.Compactions != 1 {
		t.Fatalf("清空、压缩顺序不对：%+v", got)
	}
}

func TestCodexLegacyResultAfterAdoption(t *testing.T) {
	for _, total := range []int{100, 130} {
		history := New()
		history.ObserveCodex(CodexUsage{TurnID: "a", Model: "gpt-5.4", Total: &Tokens{Input: 100}})
		meter := New()
		meter.PrependHistory(history)
		meter.ProcessStarted(0)
		const result = `{"type":"result","duration_ms":30,"usage":{"input_tokens":10},"modelUsage":{"gpt-5.4":{"inputTokens":%d}}}`
		observe(meter, fmt.Sprintf(result, total), `{"type":"system","subtype":"init"}`, fmt.Sprintf(result, total+40))
		got := meter.Snapshot(nil)
		if len(got.Turns) != 2 || got.Turns[0].Tokens.Input != int64(total) || got.Turns[1].Tokens.Input != 40 {
			t.Fatalf("接回旧进程时重复计入或丢失用量：%+v", got)
		}
	}
}

func TestCodexLatestWindowOverridesEarlierQuery(t *testing.T) {
	meter := New()
	meter.ContextUsageAnswered([]byte(`{"response":{"model":"gpt-5.4","maxTokens":200000}}`))
	meter.ObserveCodex(CodexUsage{TurnID: "a", Model: "gpt-5.4", Window: 475000, Total: &Tokens{Input: 237500}})
	got := meter.Snapshot(nil)
	if got.ContextWindow == nil || *got.ContextWindow != 475000 || got.Fraction == nil || *got.Fraction != 0.5 {
		t.Fatalf("窗口未更新：%+v", got)
	}
}

func TestCodexLegacyAdoptBeforeFirstUsage(t *testing.T) {
	history := New()
	history.ObserveCodex(CodexUsage{TurnID: "first", Model: "gpt-5.4", Total: &Tokens{Input: 100}})
	history.ResumeCodexTurn("second")
	meter := New()
	meter.PrependHistory(history)
	observe(meter, `{"type":"result","modelUsage":{"gpt-5.4":{"inputTokens":175}}}`)
	if got := meter.Snapshot(nil); len(got.Turns) != 2 || got.Turns[1].Tokens.Input != 75 {
		t.Fatalf("未收到读数的进行中轮次并入了上一轮：%+v", got)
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

	// 从 API Key / 中转历史切回 ChatGPT 订阅后，显式 CodexBillingSubscription 必须覆盖历史身份恢复 1.5x 倍率（含 AwaitHistory 异步到达场景）
	resumedSub := New()
	resumedSub.AwaitHistory()
	observe(resumedSub, `{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"b","model":"gpt-6.2-astra","billing":"subscription","total":{"input":200000}}}}`)
	resumedSub.PrependHistory(history)
	snapSubAfterAPI := resumedSub.Snapshot(nil)
	// turn 0 (API fast 100K): $1.60；turn 1 (Subscription standard 100K delta * $8/1M * 1.5x): $1.20 -> 合计 $2.80
	near(t, "resumed subscription after api history", snapSubAfterAPI.TotalCost, 2.80, 1e-12)
}

func TestHistoryAndLiveTurnIDsSkipZeroTokenTurnsWithoutShifting(t *testing.T) {
	hist := New()
	hist.BeginHistoryTurn("h1")
	hist.ObserveHistory([]byte(`{"type":"assistant","message":{"id":"m1","model":"claude-sonnet-4-6","usage":{"input_tokens":100,"output_tokens":20}}}`))
	// 中间插入一轮无模型调用（0 token），不应把下一轮的 TurnID 挤错位
	hist.BeginHistoryTurn("h2")
	hist.BeginHistoryTurn("h3")
	hist.ObserveHistory([]byte(`{"type":"assistant","message":{"id":"m2","model":"claude-sonnet-4-6","usage":{"input_tokens":200,"output_tokens":40}}}`))
	hist.FinishHistory()

	live := New()
	live.PrependHistory(hist)
	live.SetLiveTurnID("u4")
	observe(live, `{"type":"result","subtype":"success","duration_ms":3000,"usage":{"input_tokens":50,"output_tokens":10}}`)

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
	observe(meter, `{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"t1","model":"gpt-6.3-astra","total":{"input":100,"output":10}}}}`)
	observe(meter, `{"type":"conversation_reset"}`)

	if meter.liveTurnID != "" {
		t.Fatalf("conversation_reset 后 liveTurnID = %q, want empty", meter.liveTurnID)
	}
	// 再收到普通 result 时不应沿用清空前的 u1
	observe(meter, `{"type":"result","subtype":"success","usage":{"input_tokens":20,"output_tokens":5}}`)
	snap := meter.Snapshot(nil)
	if len(snap.Turns) != 2 || snap.Turns[1].TurnID != "" {
		t.Fatalf("conversation_reset 后新轮次不应沿用旧 TurnID：%+v", snap.Turns)
	}
}

func TestBridgeProtoV2UsageWithThoughtTokens(t *testing.T) {
	meter := New()
	meter.ProcessStarted(0)
	meter.SetLiveTurnID("u-v2-1")

	initLine, err := bridgeproto.EncodeFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-v2"}, bridgeproto.SessionInitBody{
		SessionID: "s-v2",
		Model:     "gemini-4-neon",
	})
	if err != nil {
		t.Fatal(err)
	}
	usageLine, err := bridgeproto.EncodeFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-v2"}, bridgeproto.UsageUpdateBody{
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
	if err != nil {
		t.Fatal(err)
	}
	resultLine, err := bridgeproto.EncodeFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-v2"}, bridgeproto.TurnResultBody{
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
	if err != nil {
		t.Fatal(err)
	}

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
