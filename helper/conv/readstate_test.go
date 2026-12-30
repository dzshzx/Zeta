package conv

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestConvReadStateIntegration(t *testing.T) {
	const sid = "11111111-1111-4111-8111-111111111111"
	const sid2 = "22222222-2222-4222-8222-222222222222"

	h := newHarness(t)
	nowMs := int64(2000)
	h.m.deps.Now = func() time.Time { return time.UnixMilli(nowMs) }

	var calls int
	stored := map[string]sessionproto.ReadStateEntry{
		sid: {TurnEnd: 8888, TurnOutcome: sessionproto.TurnOutcomeDone, TurnPreview: "history"},
	}
	h.m.deps.ReadState = ReadStateHooks{
		Get: func(session string) sessionproto.ReadStateEntry {
			return stored[session]
		},
		RecordTurnFinish: func(session string, now int64, outcome, preview string) (sessionproto.ReadStateEntry, bool) {
			calls++
			prev := stored[session]
			next := sessionproto.ReadStateEntry{
				TurnEnd:     max(now, prev.TurnEnd+1, prev.SeenAt+1),
				TurnOutcome: outcome,
				TurnPreview: preview,
				SeenAt:      prev.SeenAt,
			}
			stored[session] = next
			return next, true
		},
	}

	// 1) 打开已有未读会话时，conv.state 立即带出权威 turn_end。
	h.call(1, "conv.open", map[string]any{"conv": "hist", "session": sid, "cwd": "/w"})
	cHist := h.conv(1, "hist")
	h.settle(cHist)
	if got := h.state(1, "turn_end"); got != float64(8888) {
		t.Fatalf("打开历史未读会话 turn_end=%v，期望 8888", got)
	}

	// 2) 回合完成（done）调用 RecordTurnFinish，即便时钟落后也回填单调递增的 8889 到 conv.state 与 conv.turn。
	h.call(1, "conv.send", map[string]any{"conv": "hist", "text": "继续"})
	h.settle(cHist)
	l := h.link(0)
	u := l.lines("user")[0]["uuid"].(string)
	h.feed(cHist, l, lifecycle(u, "started"), initLine(sid), resultFor(u), lifecycle(u, "completed"))
	if calls != 1 {
		t.Fatalf("RecordTurnFinish 调用次数=%d，期望 1", calls)
	}
	if got := h.state(1, "turn_end"); got != float64(8889) {
		t.Fatalf("done 后 conv.state turn_end=%v，期望 8889", got)
	}
	turns := h.client(1).turns
	if got := turns[len(turns)-1]["turn_end"]; got != float64(8889) {
		t.Fatalf("done 后 conv.turn turn_end=%v，期望 8889", got)
	}

	// 3) stopped 回合不调用 RecordTurnFinish，且时钟落后时不回退 c.turnEnd（保持单调不变量，避免因果水位倒挂卡住未读）。
	nowMs = 3000
	h.call(1, "conv.send", map[string]any{"conv": "hist", "text": "停"})
	h.settle(cHist)
	u2 := l.lines("user")[1]["uuid"].(string)
	h.call(1, "conv.interrupt", map[string]any{"conv": "hist"})
	h.feed(cHist, l, lifecycle(u2, "queued"), lifecycle(u2, "cancelled"))
	if calls != 1 {
		t.Fatalf("stopped 回合不应调用 RecordTurnFinish，实得 %d", calls)
	}
	if got := h.state(1, "turn_end"); got != float64(8889) {
		t.Fatalf("stopped 后 conv.state turn_end=%v，期望保持单调 8889", got)
	}

	// 4) /clear（conversation_reset）重置 turn_end = 0，同时清空 turnOutcome / turnPreview。
	h.feed(cHist, l, mustBusLine(bridgeproto.Header{
		BusProtocol: bridgeproto.ProtocolVersion,
		Harness:     bridgeproto.HarnessAgy,
		Direction:   bridgeproto.DirOut,
		SessionID:   sid2,
	}, bridgeproto.ConversationResetBody{NewSessionID: sid2}))
	if got := h.state(1, "turn_end"); got != float64(0) {
		t.Fatalf("reset 后 conv.state turn_end=%v，期望 0", got)
	}

	// 5) 新会话首次水合 session ID 时，若 c.turnEnd == 0 应从 ReadStateHooks.Get 回填。
	h.call(2, "conv.open", map[string]any{"conv": "fresh", "cwd": "/w"})
	cFresh := h.conv(2, "fresh")
	_, _ = cFresh.Call(func() (any, error) {
		cFresh.setSession(sid)
		return nil, nil
	})
	h.settle(cFresh)
	if got := h.state(2, "turn_end"); got != float64(8889) {
		t.Fatalf("setSession 水合后 conv.state turn_end=%v，期望 8889", got)
	}
}

func mustBusLine(hdr bridgeproto.Header, body bridgeproto.Body) string {
	b, err := bridgeproto.EncodeFrame(hdr, body)
	if err != nil {
		panic(err)
	}
	return string(b)
}
