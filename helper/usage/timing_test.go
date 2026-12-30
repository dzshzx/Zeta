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

func TestExternalTimingCodexAndAgyAggregationOnBusV2(t *testing.T) {
	tr := New()

	// Codex 同一轮两步（含一次重复推送的去重检验与子代理隔离）
	step1 := bridgeproto.UsageUpdateBody{
		Model:      "gpt-5.4",
		LastUsage:  &bridgeproto.TokenUsage{InputTokens: 100, OutputTokens: 50},
		TotalUsage: &bridgeproto.TokenUsage{InputTokens: 100, OutputTokens: 50},
		Timing:     &bridgeproto.StepTiming{TTFTMs: 600, DurationMs: 1000, OutputTokens: 50},
	}
	codexHdr := bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "t1"}}
	tr.ObserveBusFrame(codexHdr, step1, 0)
	// 重复 total，必须去重不重复累加 timing
	tr.ObserveBusFrame(codexHdr, step1, 0)
	// 子代理帧不得污染主对话计时
	tr.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "t1", ParentAgentID: "sub-1"}},
		bridgeproto.UsageUpdateBody{
			Model:  "gpt-5.4",
			Timing: &bridgeproto.StepTiming{TTFTMs: 5000, DurationMs: 2000, OutputTokens: 999},
		},
		0,
	)
	tr.ObserveBusFrame(codexHdr, bridgeproto.UsageUpdateBody{
		Model:      "gpt-5.4",
		LastUsage:  &bridgeproto.TokenUsage{InputTokens: 120, OutputTokens: 150},
		TotalUsage: &bridgeproto.TokenUsage{InputTokens: 220, OutputTokens: 200},
		Timing:     &bridgeproto.StepTiming{TTFTMs: 1400, DurationMs: 1500, OutputTokens: 150},
	}, 0)

	snap := tr.Snapshot(nil)
	eqPtr(t, "codex avg ttft", snap.AvgTTFTMs, 1000)
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-80) > 0.01 {
		t.Fatalf("codex tps = %v, want 80", snap.TokensPerSecond)
	}

	// Agy 显式 UsageUpdateBody.Timing + TurnResultBody.Timing 兜底
	agy := New()
	agyHdr := bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy}}
	agy.ObserveBusFrame(agyHdr, bridgeproto.UsageUpdateBody{
		ContextUsed: 500,
		Timing:      &bridgeproto.StepTiming{TTFTMs: 900, DurationMs: 1000, OutputTokens: 60},
	}, 0)
	mid := agy.Snapshot(nil)
	eqPtr(t, "agy mid ttft", mid.AvgTTFTMs, 900)
	if mid.TokensPerSecond == nil || math.Abs(*mid.TokensPerSecond-60) > 0.01 {
		t.Fatalf("agy mid tps = %v, want 60", mid.TokensPerSecond)
	}
	// 抢占提前收尾的无用量空 TurnResultBody 不应清零已上报的 liveTiming，待下一轮实际 usage 到来时一并归档
	agy.ObserveBusFrame(agyHdr, bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, DurationMs: 1000}, 0)
	afterPreempt := agy.Snapshot(nil)
	eqPtr(t, "agy preempt kept ttft", afterPreempt.AvgTTFTMs, 900)
	agy.ObserveBusFrame(agyHdr, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		DurationMs: 3000,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 500, OutputTokens: 100},
		Timing:     &bridgeproto.StepTiming{DurationMs: 1000, OutputTokens: 40},
	}, 0)
	fin := agy.Snapshot(nil)
	if len(fin.Turns) != 1 {
		t.Fatalf("agy turns = %d, want 1", len(fin.Turns))
	}
	eqPtr(t, "agy turn ttft", fin.Turns[0].AvgTTFTMs(), 900)
	if fin.Turns[0].TokensPerSecond() == nil || math.Abs(*fin.Turns[0].TokensPerSecond()-50) > 0.01 {
		t.Fatalf("agy turn tps = %v, want 50", fin.Turns[0].TokensPerSecond())
	}

	// ConversationResetBody 应清零未结算的 liveTiming
	agy.ObserveBusFrame(agyHdr, bridgeproto.UsageUpdateBody{
		Timing: &bridgeproto.StepTiming{TTFTMs: 2500, DurationMs: 1000, OutputTokens: 50},
	}, 0)
	agy.ObserveBusFrame(agyHdr, bridgeproto.ConversationResetBody{}, 0)
	eqPtr(t, "reset keeps settled turn ttft only", agy.Snapshot(nil).AvgTTFTMs, 900)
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
		tr.RecordHistoryStep(HistoryStep{
			MessageID: "m1",
			Model:     "gemini-4-neon",
			Timing:    StepTiming{TTFTMs: 1200, TTFTSteps: 1, DecodeMs: 4000, DecodeTokens: 400},
			Usage:     &APITokens{Input: 5000, CacheRead: 20000, Output: 400, Thought: 160},
		})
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
