package usage

import (
	"math"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestStepTimerSpansStreamsUntilUsageArrives(t *testing.T) {
	var timer StepTimer
	// 第 1 段：100→380（280ms，含 120ms TTFT），随后 380→500 为段间等待不计入
	timer.MarkRequestStart(100)
	timer.RecordToken(220)
	timer.RecordToken(380)
	timer.LockLastToken()
	if got := timer.TakeTTFT(); got != NewTTFTStep(120) {
		t.Fatalf("首字延迟 = %+v", got)
	}
	// 第 2 段：无 reqStart，500→720（220ms）
	timer.RecordToken(500)
	timer.LockEnd(720)
	// 第 3 段：1000→1500（500ms，含 200ms TTFT）
	timer.MarkRequestStart(1000)
	timer.RecordToken(1200)
	timer.RecordToken(1500)
	// 端到端累计耗时：280 + 220 + 500 = 1000ms
	want := NewTTFTStep(200).Add(StepTiming{DecodeMs: 1000, DecodeTokens: 100})
	if got := timer.Settle(1500, 100); got != want {
		t.Fatalf("跨段计时 = %+v，期望 %+v", got, want)
	}
	if got := timer.Settle(1600, 0); got != (StepTiming{}) {
		t.Fatalf("重复结算 = %+v", got)
	}
}

func TestFormatSpeedAndTTFT(t *testing.T) {
	speedCases := []struct {
		tps  float64
		want string
	}{
		{-1, ""},
		{0, ""},
		{math.NaN(), ""},
		{math.Inf(1), ""},
		{0.04, "0 tok/s"},
		{0.84, "0.8 tok/s"},
		{5.0, "5 tok/s"},
		{7.34, "7.3 tok/s"},
		{9.94, "9.9 tok/s"},
		{9.96, "10 tok/s"},
		{10.0, "10 tok/s"},
		{42.4, "42 tok/s"},
		{42.5, "43 tok/s"},
		{128.6, "129 tok/s"},
	}
	for _, tc := range speedCases {
		if got := FormatSpeed(tc.tps); got != tc.want {
			t.Errorf("FormatSpeed(%v) = %q, want %q", tc.tps, got, tc.want)
		}
	}

	ttftCases := []struct {
		lang string
		ms   int64
		want string
	}{
		{"zh-Hans", -1, ""},
		{"zh-Hans", 0, "0 ms"},
		{"zh-Hans", 45, "45 ms"},
		{"zh-Hans", 99, "99 ms"},
		{"zh-Hans", 100, "0.1 秒"},
		{"zh-Hans", 820, "0.8 秒"},
		{"zh-Hans", 1250, "1.3 秒"},
		{"zh-Hans", 5000, "5 秒"},
		{"zh-Hans", 59949, "59.9 秒"},
		{"zh-Hans", 59950, "1 分 00 秒"},
		{"zh-Hans", 65000, "1 分 05 秒"},
		{"en", 45, "45 ms"},
		{"en", 100, "0.1 s"},
		{"en", 820, "0.8 s"},
		{"en", 5000, "5 s"},
		{"en", 65000, "1 min 05 s"},
	}
	for _, tc := range ttftCases {
		if got := FormatTTFT(tc.lang, tc.ms); got != tc.want {
			t.Errorf("FormatTTFT(%q, %d) = %q, want %q", tc.lang, tc.ms, got, tc.want)
		}
	}
}

func TestStreamTimingSingleAndMultiStep(t *testing.T) {
	tr := New()

	// 第 1 步：1000ms 发请求，1800ms 吐首个 thinking chunk（TTFT 800ms），2800ms message_delta 结算 100 output tokens（1000ms -> 100 tok/s）
	tr.MarkRequestStart(1000)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1000}}}}`), 1750)
	if !tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"先分析"}}}`), 1800) {
		t.Fatal("首字到达应触发用量变化以暴露实时 TTFT")
	}
	// 进行中轮次尚未结算 decode 时，TTFT 已经可见，速度尚不可用
	live1 := tr.Snapshot(nil)
	eqPtr(t, "live ttft", live1.AvgTTFTMs, 800)
	if live1.TokensPerSecond != nil {
		t.Fatalf("未结算 decode 前不应有 tok/s，实际 %v", *live1.TokensPerSecond)
	}

	// 中间块结束后的 assistant 事件早于最终 message_delta 到达时，不得抢先锁死 settled
	tr.ObserveAt([]byte(`{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1000,"output_tokens":20}}}`), 2000)

	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"调用工具"}}}`), 2600)
	if !tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_delta","usage":{"output_tokens":100}}}`), 2800) {
		t.Fatal("message_delta 结算应触发用量变化")
	}
	// 同 msgID 的 assistant 回放不得重复计入 decode
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_stop"}}`), 2810)
	tr.ObserveAt([]byte(`{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1000,"output_tokens":100}}}`), 2820)

	// 中间工具跑了 10 秒（2800ms -> 12800ms），有两个并行工具结果先后返回（10000ms 和 12800ms）
	// 在工具执行期间打开用量弹窗，本对话累计应已实时显示第 1 步的 TTFT 与端到端 tok/s（100 / 1.8s）
	mid := tr.Snapshot(nil)
	eqPtr(t, "mid ttft", mid.AvgTTFTMs, 800)
	if mid.TokensPerSecond == nil || math.Abs(*mid.TokensPerSecond-100.0/1.8) > 0.01 {
		t.Fatalf("mid tps = %v, want ~55.56", mid.TokensPerSecond)
	}

	tr.ObserveAt([]byte(`{"type":"user","message":{"content":[{"type":"tool_result"}]}}`), 10000)
	tr.ObserveAt([]byte(`{"type":"user","message":{"content":[{"type":"tool_result"}]}}`), 12800)

	// 第 2 步：以最后一个 tool_result（12800ms）为起点，14000ms 吐首字（TTFT 1200ms），16000ms 结算 100 tokens（端到端 3200ms）
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m2","model":"claude-opus-5-5","usage":{"input_tokens":2000}}}}`), 13950)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"完成"}}}`), 14000)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_delta","usage":{"output_tokens":100}}}`), 16000)
	tr.ObserveAt([]byte(`{"type":"result","duration_ms":15000,"usage":{"input_tokens":3000,"output_tokens":200}}`), 16050)

	snap := tr.Snapshot(nil)
	if len(snap.Turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(snap.Turns))
	}
	turn := snap.Turns[0]
	// 两步 TTFT 800 + 1200 -> 均值 1000ms
	eqPtr(t, "turn avg ttft", turn.AvgTTFTMs(), 1000)
	eqPtr(t, "total avg ttft", snap.AvgTTFTMs, 1000)
	// 两步端到端加权平均：(100 + 100) / (1.8s + 3.2s) = 40.0 tok/s（含两步 TTFT，绝不含 10s 工具等待）
	if turn.TokensPerSecond() == nil || math.Abs(*turn.TokensPerSecond()-40.0) > 0.01 {
		t.Fatalf("turn tps = %v, want 40.0", turn.TokensPerSecond())
	}
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-40.0) > 0.01 {
		t.Fatalf("total tps = %v, want 40.0", snap.TokensPerSecond)
	}
}

func TestStreamTimingFiltersSubagentsCompactionAndShortDecode(t *testing.T) {
	tr := New()

	// 压缩期间应清空 reqStart，不把压缩耗时错算成 TTFT
	tr.MarkRequestStart(1000)
	tr.ObserveAt([]byte(`{"type":"system","subtype":"status","status":"compacting"}`), 2000)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1"}}}`), 9000)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}}`), 9100)
	// 低于 500ms 的极短解码（400ms）应被过滤，避免单包落盘算出异常高的 tok/s
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_delta","usage":{"output_tokens":30}}}`), 9500)
	// 子代理流式事件不应污染主对话计时
	tr.ObserveAt([]byte(`{"type":"stream_event","parent_tool_use_id":"tool-1","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"sub"}}}`), 9200)
	tr.ObserveAt([]byte(`{"type":"stream_event","parent_tool_use_id":"tool-1","event":{"type":"message_delta","usage":{"output_tokens":500}}}`), 10200)
	tr.ObserveAt([]byte(`{"type":"result","duration_ms":8500,"usage":{"input_tokens":100,"output_tokens":30}}`), 9500)

	snap := tr.Snapshot(nil)
	if snap.AvgTTFTMs != nil {
		t.Fatalf("压缩后不应有 TTFT，实际 %v", *snap.AvgTTFTMs)
	}
	if snap.TokensPerSecond != nil {
		t.Fatalf("极短解码与子代理流不应产出 tok/s，实际 %v", *snap.TokensPerSecond)
	}

	// /clear 重置应清除进行中的 liveTiming
	tr.MarkRequestStart(20000)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m2"}}}`), 20500)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"ok"}}}`), 21000)
	tr.ObserveAt([]byte(`{"type":"conversation_reset"}`), 21500)
	if got := tr.Snapshot(nil).AvgTTFTMs; got != nil {
		t.Fatalf("conversation_reset 后 live TTFT 应清零，实际 %v", *got)
	}
}

func TestExternalTimingCodexAndAgyAggregation(t *testing.T) {
	tr := New()
	tr.SetExternalTiming(true)

	// Codex 同一轮两步（含一次重复推送的去重检验）
	tr.Observe([]byte(`{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"t1","model":"gpt-5.4","last":{"input":100,"output":50},"total":{"input":100,"output":50},"timing":{"ttft_ms":600,"ttft_steps":1,"decode_ms":1000,"decode_tokens":50}}}}`))
	// 重复 total，必须去重不重复累加 timing
	tr.Observe([]byte(`{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"t1","model":"gpt-5.4","last":{"input":100,"output":50},"total":{"input":100,"output":50},"timing":{"ttft_ms":600,"ttft_steps":1,"decode_ms":1000,"decode_tokens":50}}}}`))
	tr.Observe([]byte(`{"type":"stream_event","event":{"type":"message_delta","codex_usage":{"turn_id":"t1","model":"gpt-5.4","last":{"input":120,"output":150},"total":{"input":220,"output":200},"timing":{"ttft_ms":1400,"ttft_steps":1,"decode_ms":1500,"decode_tokens":150}}}}`))

	snap := tr.Snapshot(nil)
	eqPtr(t, "codex avg ttft", snap.AvgTTFTMs, 1000)
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-80) > 0.01 {
		t.Fatalf("codex tps = %v, want 80", snap.TokensPerSecond)
	}

	// Agy 显式 message_delta.step_timing + result.timing 兜底
	agy := New()
	agy.SetExternalTiming(true)
	agy.Observe([]byte(`{"type":"stream_event","event":{"type":"message_delta","usage":{"input_tokens":500},"step_timing":{"ttft_ms":900,"ttft_steps":1,"decode_ms":1000,"decode_tokens":60}}}`))
	mid := agy.Snapshot(nil)
	eqPtr(t, "agy mid ttft", mid.AvgTTFTMs, 900)
	if mid.TokensPerSecond == nil || math.Abs(*mid.TokensPerSecond-60) > 0.01 {
		t.Fatalf("agy mid tps = %v, want 60", mid.TokensPerSecond)
	}
	// 抢占提前收尾的无用量空 result 不应清零已上报的 liveTiming，待下一轮实际 usage 到来时一并归档
	agy.Observe([]byte(`{"type":"result","subtype":"success","is_error":false,"duration_ms":1000}`))
	afterPreempt := agy.Snapshot(nil)
	eqPtr(t, "agy preempt kept ttft", afterPreempt.AvgTTFTMs, 900)
	agy.Observe([]byte(`{"type":"result","duration_ms":3000,"usage":{"input_tokens":500,"output_tokens":100},"timing":{"decode_ms":1000,"decode_tokens":40}}`))
	fin := agy.Snapshot(nil)
	if len(fin.Turns) != 1 {
		t.Fatalf("agy turns = %d, want 1", len(fin.Turns))
	}
	eqPtr(t, "agy turn ttft", fin.Turns[0].AvgTTFTMs(), 900)
	if fin.Turns[0].TokensPerSecond() == nil || math.Abs(*fin.Turns[0].TokensPerSecond()-50) > 0.01 {
		t.Fatalf("agy turn tps = %v, want 50", fin.Turns[0].TokensPerSecond())
	}
}

func TestEmptyToolUseStartWaitsForFirstTokenDelta(t *testing.T) {
	tr := New()
	tr.MarkRequestStart(1000)
	tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m-tool"}}}`), 1200)
	if tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tu1","name":"Bash"}}}`), 1500) {
		t.Fatal("空的 tool_use content_block_start 不应提前记录首字延迟")
	}
	if got := tr.Snapshot(nil).AvgTTFTMs; got != nil {
		t.Fatalf("空 tool_use 块头后不应有 TTFT，实际 %v", *got)
	}
	if !tr.ObserveAt([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{\"cmd\":\"ls\"}"}}}`), 1900) {
		t.Fatal("首个非空 input_json_delta 应触发首字延迟记录")
	}
	eqPtr(t, "tool input delta ttft", tr.Snapshot(nil).AvgTTFTMs, 900)
}

func TestSilentToolStepBusThresholdAndHistoryTimingThought(t *testing.T) {
	t.Run("静默直调工具步不丢失端到端耗时且不因并发刷起点误算", func(t *testing.T) {
		var timer StepTimer
		timer.MarkRequestStart(1000)
		// 并发工具结果刷新起点，不应产生虚假空等
		timer.MarkRequestStart(2000)
		// 静默直调工具（无文本/思考分片），15s 后锁尾
		timer.LockEnd(17000)
		got := timer.Settle(17200, 1500)
		if got.DecodeMs != 15000 || got.DecodeTokens != 1500 {
			t.Fatalf("静默工具步端到端计时 = %+v, want DecodeMs=15000 DecodeTokens=1500", got)
		}
		if tps, ok := got.TokensPerSecondValue(); !ok || math.Abs(tps-100) > 0.01 {
			t.Fatalf("静默工具步速率 = (%v, %v), want 100", tps, ok)
		}
	})

	t.Run("busStepTiming 严格遵守 500ms 下限", func(t *testing.T) {
		tr := New()
		tr.SetExternalTiming(true)
		tr.ObserveBusFrame(
			bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy}},
			bridgeproto.UsageUpdateBody{
				Model:  "gemini-4-neon",
				Timing: &bridgeproto.StepTiming{TTFTMs: 900, DurationMs: 300, OutputTokens: 400},
			},
			0,
		)
		snap := tr.Snapshot(nil)
		eqPtr(t, "short bus step keeps ttft", snap.AvgTTFTMs, 900)
		if snap.TokensPerSecond != nil {
			t.Fatalf("300ms 短步应被 500ms 下限过滤，实际 %v", *snap.TokensPerSecond)
		}
	})

	t.Run("历史回放恢复 ThoughtTokens、TTFT 与端到端 tok/s", func(t *testing.T) {
		tr := New()
		tr.BeginHistoryTurn("u1")
		tr.ObserveHistory([]byte(`{"type":"assistant","timing":{"ttft_ms":1200,"ttft_steps":1,"decode_ms":4000,"decode_tokens":400},"message":{"id":"m1","model":"gemini-4-neon","usage":{"input_tokens":5000,"cache_read_input_tokens":20000,"output_tokens":400,"thought_tokens":160}}}`))
		tr.FinishHistory()
		snap := tr.Snapshot(nil)
		if snap.TotalThoughtTokens != 160 || len(snap.Turns) != 1 || snap.Turns[0].ThoughtTokens != 160 {
			t.Fatalf("历史 ThoughtTokens 未恢复: total=%d turns=%+v", snap.TotalThoughtTokens, snap.Turns)
		}
		eqPtr(t, "history ttft", snap.AvgTTFTMs, 1200)
		if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-100) > 0.01 {
			t.Fatalf("history tps = %v, want 100", snap.TokensPerSecond)
		}

		// 切换到磁盘账本模式后，TotalThoughtTokens 严格等于各轮 + Background 之和，重复推送同快照幂等
		tr.SetLedgerMode(true)
		tr.SetLedger(LedgerSnapshot{
			Model: "gemini-4-neon",
			Turns: []Turn{{
				Number:        1,
				TurnID:        "step-0",
				Tokens:        Tokens{Input: 5000, CacheRead: 20000, Output: 400},
				ThoughtTokens: 160,
			}},
		})
		if got := tr.Snapshot(nil).TotalThoughtTokens; got != 160 {
			t.Fatalf("账本首读 TotalThoughtTokens = %d, want 160", got)
		}
		tr.SetLedger(LedgerSnapshot{
			Model: "gemini-4-neon",
			Turns: []Turn{{
				Number:        1,
				TurnID:        "step-0",
				Tokens:        Tokens{Input: 6000, CacheRead: 20000, Output: 500},
				ThoughtTokens: 220,
			}},
			Background: &BackgroundUsage{
				Tokens:        Tokens{Input: 1000, Output: 100},
				ThoughtTokens: 40,
			},
		})
		if got := tr.Snapshot(nil).TotalThoughtTokens; got != 260 {
			t.Fatalf("新增思考后 TotalThoughtTokens = %d, want 260", got)
		}
	})

	t.Run("静默工具锁尾清 reqStartMs 且压缩 ClearRequestStart 保留已锁步起点", func(t *testing.T) {
		var st StepTimer
		st.MarkRequestStart(1_000)
		// 静默直调首个工具步并提前结算
		st.LockEnd(16_000)
		settled := st.Settle(16_050, 1500)
		if settled.DecodeMs != 15_000 {
			t.Fatalf("首次静默步耗时 = %d, want 15000", settled.DecodeMs)
		}
		// 下一次 MarkRequestStart 前若又到并行工具调用，不得复用已消费的 reqStartMs=1000
		st.LockEnd(16_100)
		if dup := st.Settle(16_150, 0); dup.DecodeMs != 0 {
			t.Fatalf("并行工具调用误复用旧 reqStartMs: %+v", dup)
		}

		// contextCompaction 在 LockEnd 后立即调用 ClearRequestStart，不得抹掉已锁步骤的 stepStartMs
		var compactTimer StepTimer
		compactTimer.MarkRequestStart(2_000)
		compactTimer.RecordToken(3_500) // TTFT = 1500ms
		compactTimer.LockEnd(6_000)     // 端到端 4000ms
		compactTimer.ClearRequestStart()
		got := compactTimer.Settle(9_000, 400)
		if got.DecodeMs != 4_000 {
			t.Fatalf("ClearRequestStart 后流式步耗时 = %d, want 4000", got.DecodeMs)
		}

		var silentCompact StepTimer
		silentCompact.MarkRequestStart(2_000)
		silentCompact.LockEnd(5_000) // 静默步端到端 3000ms
		silentCompact.ClearRequestStart()
		gotSilent := silentCompact.Settle(9_000, 300)
		if gotSilent.DecodeMs != 3_000 {
			t.Fatalf("ClearRequestStart 后静默步耗时 = %d, want 3000", gotSilent.DecodeMs)
		}
	})
}
