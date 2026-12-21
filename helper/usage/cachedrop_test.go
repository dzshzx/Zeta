package usage

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestCacheDropAllReasonsAndPriority(t *testing.T) {
	basePrev := Turn{
		TurnID:    "t1",
		Model:     "gemini-4-neon",
		Effort:    "high",
		EndedAtMs: 1_000_000,
		Tokens:    Tokens{Input: 2_000, CacheRead: 98_000, Output: 500},
	}

	cases := []struct {
		name     string
		prev     Turn
		cur      Turn
		want     CacheDropReason
		wantGap  int64
		wantFrom string
		wantTo   string
	}{
		{
			name: "model_switch 优先于压缩与空闲",
			prev: basePrev,
			cur: Turn{
				TurnID:          "t2",
				Model:           "gemini-4-helium",
				Effort:          "low",
				StartedAtMs:     1_000_000 + 600_000,
				CompactedBefore: true,
				IsError:         true,
				Tokens:          Tokens{Input: 90_000, CacheRead: 0, Output: 400},
			},
			want:     CacheDropModelSwitch,
			wantFrom: "gemini-4-neon",
			wantTo:   "gemini-4-helium",
		},
		{
			name: "compact_reset 优先于思考强度与异常",
			prev: basePrev,
			cur: Turn{
				TurnID:          "t2",
				Model:           "gemini-4-neon",
				Effort:          "xhigh",
				StartedAtMs:     1_000_000 + 30_000,
				CompactedBefore: true,
				PrevError:       true,
				Tokens:          Tokens{Input: 40_000, CacheRead: 0, Output: 300},
			},
			want: CacheDropCompactReset,
		},
		{
			name: "effort_switch 优先于异常与空闲",
			prev: basePrev,
			cur: Turn{
				TurnID:      "t2",
				Model:       "gemini-4-neon",
				Effort:      "xhigh",
				StartedAtMs: 1_000_000 + 400_000,
				IsError:     true,
				Tokens:      Tokens{Input: 80_000, CacheRead: 0, Output: 300},
			},
			want:     CacheDropEffortSwitch,
			wantFrom: "high",
			wantTo:   "xhigh",
		},
		{
			name: "error_retry 优先于空闲",
			prev: basePrev,
			cur: Turn{
				TurnID:      "t2",
				Model:       "gemini-4-neon",
				Effort:      "high",
				StartedAtMs: 1_000_000 + 400_000,
				PrevError:   true,
				Tokens:      Tokens{Input: 80_000, CacheRead: 0, Output: 300},
			},
			want: CacheDropErrorRetry,
		},
		{
			name: "idle_ttl 按 Pro 3.5m 阈值判定",
			prev: basePrev,
			cur: Turn{
				TurnID:      "t2",
				Model:       "gemini-4-neon",
				Effort:      "high",
				StartedAtMs: 1_000_000 + 240_000,
				Tokens:      Tokens{Input: 85_000, CacheRead: 0, Output: 300},
			},
			want:    CacheDropIdleTTL,
			wantGap: 240,
		},
		{
			name: "idle_ttl 按 Flash 2m 阈值判定",
			prev: Turn{
				TurnID:    "t1",
				Model:     "gemini-4-helium",
				EndedAtMs: 1_000_000,
				Tokens:    Tokens{Input: 2_000, CacheRead: 60_000, Output: 300},
			},
			cur: Turn{
				TurnID:      "t2",
				Model:       "gemini-4-helium",
				StartedAtMs: 1_000_000 + 135_000,
				Tokens:      Tokens{Input: 60_000, CacheRead: 0, Output: 300},
			},
			want:    CacheDropIdleTTL,
			wantGap: 135,
		},
		{
			name: "prefix_break 在保活期内保留部分缓存命中",
			prev: basePrev,
			cur: Turn{
				TurnID:      "t2",
				Model:       "gemini-4-neon",
				Effort:      "high",
				StartedAtMs: 1_000_000 + 60_000,
				Tokens:      Tokens{Input: 80_000, CacheRead: 20_000, Output: 300},
			},
			want: CacheDropPrefixBreak,
		},
		{
			name: "cache_evict 在保活期内缓存归零",
			prev: basePrev,
			cur: Turn{
				TurnID:      "t2",
				Model:       "gemini-4-neon",
				Effort:      "high",
				StartedAtMs: 1_000_000 + 60_000,
				Tokens:      Tokens{Input: 95_000, CacheRead: 0, Output: 300},
			},
			want: CacheDropEvicted,
		},
		{
			name: "Codex 模型 4m 未超 5m 保活期应判 cache_evict",
			prev: Turn{
				TurnID:    "t1",
				Model:     "gpt-5.3-codex",
				EndedAtMs: 1_000_000,
				Tokens:    Tokens{Input: 3_000, CacheRead: 80_000, Output: 300},
			},
			cur: Turn{
				TurnID:      "t2",
				Model:       "gpt-5.3-codex",
				StartedAtMs: 1_000_000 + 240_000,
				Tokens:      Tokens{Input: 80_000, CacheRead: 0, Output: 300},
			},
			want: CacheDropEvicted,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := Usage{Turns: []Turn{tc.prev, tc.cur}}
			u.fill()
			if u.Turns[0].CacheDrop != nil {
				t.Fatalf("首轮不应出现 CacheDrop: %+v", u.Turns[0].CacheDrop)
			}
			got := u.Turns[1].CacheDrop
			if got == nil {
				t.Fatalf("期望归因 %q，实际为 nil", tc.want)
			}
			if got.Reason != tc.want {
				t.Fatalf("Reason = %q, want %q (%+v)", got.Reason, tc.want, got)
			}
			if tc.wantGap != 0 && got.GapSec != tc.wantGap {
				t.Fatalf("GapSec = %d, want %d", got.GapSec, tc.wantGap)
			}
			if tc.wantFrom != "" && got.FromModel != tc.wantFrom && got.FromValue != tc.wantFrom {
				t.Fatalf("From = (%q/%q), want %q", got.FromModel, got.FromValue, tc.wantFrom)
			}
			if tc.wantTo != "" && got.ToModel != tc.wantTo && got.ToValue != tc.wantTo {
				t.Fatalf("To = (%q/%q), want %q", got.ToModel, got.ToValue, tc.wantTo)
			}
		})
	}
}

func TestCacheDropGuardsAndInterveningSignals(t *testing.T) {
	t.Run("小上下文、小波动与在途轮不触发归因", func(t *testing.T) {
		u := Usage{
			Turns: []Turn{
				{TurnID: "small1", Tokens: Tokens{Input: 1_000, CacheRead: 10_000}},
				{TurnID: "small2", Tokens: Tokens{Input: 15_000, CacheRead: 0}},
				{TurnID: "big1", Model: "gpt-5.3-codex", Tokens: Tokens{Input: 2_000, CacheRead: 98_000}},
				{TurnID: "steady", Model: "gpt-5.3-codex", Tokens: Tokens{Input: 12_000, CacheRead: 88_000}},
				{TurnID: "inflight", Model: "gpt-5.3-codex", InFlight: true, Tokens: Tokens{Input: 90_000, CacheRead: 0}},
			},
		}
		u.fill()
		for i, turn := range u.Turns {
			if turn.CacheDrop != nil {
				t.Fatalf("turn[%d] (%s) 不应触发 CacheDrop: %+v", i, turn.TurnID, turn.CacheDrop)
			}
		}
	})

	t.Run("跳过中间短轮次仍保留压缩标记", func(t *testing.T) {
		u := Usage{
			Turns: []Turn{
				{TurnID: "t1", Model: "gemini-4-neon", Tokens: Tokens{Input: 2_000, CacheRead: 98_000}},
				{TurnID: "tiny", Model: "gemini-4-neon", CompactedBefore: true, Tokens: Tokens{Input: 5_000}},
				{TurnID: "t3", Model: "gemini-4-neon", Tokens: Tokens{Input: 60_000, CacheRead: 0}},
			},
		}
		u.fill()
		if u.Turns[2].CacheDrop == nil || u.Turns[2].CacheDrop.Reason != CacheDropCompactReset {
			t.Fatalf("t3 CacheDrop = %+v, want compact_reset", u.Turns[2].CacheDrop)
		}
	})

	t.Run("无 StartedAtMs 时按 EndedAtMs 减 DurationMs 算空闲间隔", func(t *testing.T) {
		dur := int64(30_000)
		u := Usage{
			Turns: []Turn{
				{TurnID: "t1", Model: "gemini-4-neon", EndedAtMs: 1_000_000, Tokens: Tokens{Input: 2_000, CacheRead: 98_000}},
				// 结束相距 230s，减去本轮耗时 30s → 真实空闲 200s < 210s，不应误报 idle_ttl
				{TurnID: "t2", Model: "gemini-4-neon", EndedAtMs: 1_230_000, DurationMs: &dur, Tokens: Tokens{Input: 90_000}},
			},
		}
		u.fill()
		if u.Turns[1].CacheDrop == nil || u.Turns[1].CacheDrop.Reason != CacheDropEvicted {
			t.Fatalf("t2 CacheDrop = %+v, want cache_evict", u.Turns[1].CacheDrop)
		}
	})
}

func TestCacheDropEndToEndBusAndHistoryPrepend(t *testing.T) {
	// 1. 历史回放中遇到 usage_compact_boundary（agy CHECKPOINT），并接到实时首轮
	hist := New()
	hist.BeginHistoryTurn("h1")
	hist.ObserveHistory([]byte(`{"type":"assistant","effort":"high","timestamp_ms":1000000,"message":{"id":"m1","model":"gemini-4-neon","usage":{"input_tokens":2000,"cache_read_input_tokens":80000,"output_tokens":300}}}`))
	hist.ObserveHistory([]byte(`{"type":"system","subtype":"usage_compact_boundary"}`))
	hist.FinishHistory()

	live := New()
	live.SetLiveTurnID("l1")
	live.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy, TimestampMs: 1_030_000}},
		bridgeproto.UsageUpdateBody{Model: "gemini-4-neon", Effort: "high", ContextUsed: 40_000},
		1_030_000,
	)
	live.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessAgy, TimestampMs: 1_040_000}},
		bridgeproto.TurnResultBody{
			Outcome:    bridgeproto.OutcomeCompleted,
			DurationMs: 10_000,
			Effort:     "high",
			Usage:      &bridgeproto.TokenUsage{InputTokens: 40_000, OutputTokens: 500},
		},
		1_040_000,
	)
	live.PrependHistory(hist)
	snap := live.Snapshot(nil)
	if len(snap.Turns) != 2 {
		t.Fatalf("len(Turns) = %d, want 2", len(snap.Turns))
	}
	if snap.Turns[1].CacheDrop == nil || snap.Turns[1].CacheDrop.Reason != CacheDropCompactReset {
		t.Fatalf("历史压缩衔接实时首轮归因失败: %+v", snap.Turns[1].CacheDrop)
	}

	// 2. Codex 实时切思考强度触发 effort_switch
	codex := New()
	codex.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "c1", TimestampMs: 2_000_000}},
		bridgeproto.UsageUpdateBody{
			Model:     "gpt-5.3-codex",
			Effort:    "medium",
			LastUsage: &bridgeproto.TokenUsage{InputTokens: 3_000, CacheReadTokens: 70_000, OutputTokens: 200},
		},
		2_000_000,
	)
	codex.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "c1", TimestampMs: 2_005_000}},
		bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, DurationMs: 5_000, Effort: "medium"},
		2_005_000,
	)
	codex.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "c2", TimestampMs: 2_030_000}},
		bridgeproto.UsageUpdateBody{
			Model:     "gpt-5.3-codex",
			Effort:    "high",
			LastUsage: &bridgeproto.TokenUsage{InputTokens: 72_000, CacheReadTokens: 0, OutputTokens: 300},
		},
		2_030_000,
	)
	codex.ObserveBusFrame(
		bridgeproto.Frame{Header: bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "c2", TimestampMs: 2_035_000}},
		bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, DurationMs: 5_000, Effort: "high"},
		2_035_000,
	)
	csnap := codex.Snapshot(nil)
	if len(csnap.Turns) != 2 || csnap.Turns[1].CacheDrop == nil || csnap.Turns[1].CacheDrop.Reason != CacheDropEffortSwitch {
		t.Fatalf("Codex 切思考强度归因失败: %+v", csnap.Turns)
	}
	if csnap.Turns[1].CacheDrop.FromValue != "medium" || csnap.Turns[1].CacheDrop.ToValue != "high" {
		t.Fatalf("Codex effort 值不符: %+v", csnap.Turns[1].CacheDrop)
	}

	// 3. Antigravity 同基础模型带思考强度后缀切档归类为 effort_switch，而非 model_switch
	agyEffort := New()
	agyEffort.BeginHistoryTurn("u1")
	agyEffort.ObserveHistory([]byte(`{"type":"assistant","timestamp_ms":3000000,"message":{"id":"m1","model":"gemini-4-neon-high","usage":{"input_tokens":2000,"cache_read_input_tokens":80000,"output_tokens":200}}}`))
	agyEffort.BeginHistoryTurn("u2")
	agyEffort.ObserveHistory([]byte(`{"type":"assistant","timestamp_ms":3020000,"message":{"id":"m2","model":"gemini-4-neon-xhigh","usage":{"input_tokens":82000,"cache_read_input_tokens":0,"output_tokens":200}}}`))
	agyEffort.FinishHistory()
	esnap := agyEffort.Snapshot(nil)
	if len(esnap.Turns) != 2 || esnap.Turns[1].CacheDrop == nil || esnap.Turns[1].CacheDrop.Reason != CacheDropEffortSwitch {
		t.Fatalf("同基础模型切档应归类为 effort_switch，实际 %+v", esnap.Turns)
	}
	if esnap.Turns[1].CacheDrop.FromValue != "high" || esnap.Turns[1].CacheDrop.ToValue != "xhigh" {
		t.Fatalf("effort 变体值不符: %+v", esnap.Turns[1].CacheDrop)
	}

	// 4. Codex AddCodexChild 不得覆写主轮次模型/时间，ObserveCodex TotalThoughtTokens 回退不得双算思考 token
	codexChild := New()
	codexChild.ObserveCodex(CodexUsage{
		TurnID:             "t1",
		Model:              "gpt-5.3-codex",
		Effort:             "high",
		AtMs:               4_000_000,
		Total:              &Tokens{Input: 2_000, CacheRead: 80_000, Output: 200},
		Last:               &Tokens{Input: 2_000, CacheRead: 80_000, Output: 200},
		TotalThoughtTokens: ptr(int64(300)),
		ThoughtTokens:      300,
	})
	codexChild.AddCodexChild(CodexUsage{
		TurnID: "t1",
		Model:  "gpt-5.4-mini",
		AtMs:   1_000_000, // 模拟 UTC 零点定价桶早于主轮次
	}, Tokens{Input: 1_000, Output: 100})
	// 随后收到较小 TotalThoughtTokens（同时带非零 ThoughtTokens），不得回退再累加
	codexChild.ObserveCodex(CodexUsage{
		TurnID:             "t1",
		Model:              "gpt-5.3-codex",
		Effort:             "high",
		AtMs:               4_005_000,
		Total:              &Tokens{Input: 3_000, CacheRead: 80_000, Output: 300},
		Last:               &Tokens{Input: 1_000, Output: 100},
		TotalThoughtTokens: ptr(int64(250)),
		ThoughtTokens:      120,
	})
	codexChild.FinishLiveTurn()
	codexChild.ObserveCodex(CodexUsage{
		TurnID: "t2",
		Model:  "gpt-5.3-codex",
		Effort: "high",
		AtMs:   4_400_000, // 空闲 > 5min 触发 idle_ttl（而非被子代理模型误导成 model_switch）
		Total:  &Tokens{Input: 85_000, CacheRead: 80_000, Output: 500},
		Last:   &Tokens{Input: 82_000, CacheRead: 0, Output: 200},
	})
	codexChild.FinishLiveTurn()
	ccSnap := codexChild.Snapshot(nil)
	if len(ccSnap.Turns) != 2 {
		t.Fatalf("len(Turns) = %d, want 2", len(ccSnap.Turns))
	}
	if ccSnap.Turns[0].Model != "gpt-5.3-codex" || ccSnap.Turns[0].StartedAtMs != 4_000_000 {
		t.Fatalf("AddCodexChild 污染了主轮次元数据: %+v", ccSnap.Turns[0])
	}
	if ccSnap.TotalThoughtTokens != 300 {
		t.Fatalf("TotalThoughtTokens 回退时误双算: got %d, want 300", ccSnap.TotalThoughtTokens)
	}
	if ccSnap.Turns[1].CacheDrop == nil || ccSnap.Turns[1].CacheDrop.Reason != CacheDropIdleTTL {
		t.Fatalf("第 2 轮应归因为 idle_ttl 而非 model_switch: %+v", ccSnap.Turns[1].CacheDrop)
	}

	// 5. 历史末步耗时应计入 EndedAtMs，避免长耗时步骤被算进下一轮空闲间隔
	histDur := New()
	histDur.BeginHistoryTurn("u1")
	histDur.ObserveHistory([]byte(`{"type":"assistant","timestamp_ms":5000000,"timing":{"decode_ms":120000,"decode_tokens":1000},"message":{"id":"m1","model":"gemini-3-flash","usage":{"input_tokens":2000,"cache_read_input_tokens":80000,"output_tokens":1000}}}`))
	histDur.BeginHistoryTurn("u2")
	histDur.ObserveHistory([]byte(`{"type":"assistant","timestamp_ms":5150000,"message":{"id":"m2","model":"gemini-3-flash","usage":{"input_tokens":82000,"cache_read_input_tokens":0,"output_tokens":200}}}`))
	histDur.FinishHistory()
	hdSnap := histDur.Snapshot(nil)
	if len(hdSnap.Turns) != 2 || hdSnap.Turns[1].CacheDrop == nil || hdSnap.Turns[1].CacheDrop.Reason != CacheDropEvicted {
		t.Fatalf("扣除 120s 步耗时后空闲仅 30s，不应误判为 idle_ttl，实际 %+v", hdSnap.Turns)
	}
}
