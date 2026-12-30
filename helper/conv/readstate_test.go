package conv

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestConvReadStateIntegration(t *testing.T) {
	const sid = "11111111-1111-4111-8111-111111111111"
	const sid2 = "22222222-2222-4222-8222-222222222222"

	h := newHarness(t)
	var nowMs atomic.Int64
	nowMs.Store(2000)
	h.m.deps.Now = func() time.Time { return time.UnixMilli(nowMs.Load()) }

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
	nowMs.Store(3000)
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

func TestConvReadStateStoppedDoesNotAdvanceTurnEnd(t *testing.T) {
	const sid = "33333333-3333-4333-8333-333333333333"
	h := newHarness(t)
	var nowMs atomic.Int64
	nowMs.Store(1000)
	h.m.deps.Now = func() time.Time { return time.UnixMilli(nowMs.Load()) }

	stored := map[string]sessionproto.ReadStateEntry{}
	var recordCalls int
	h.m.deps.ReadState = ReadStateHooks{
		Get: func(session string) sessionproto.ReadStateEntry {
			return stored[session]
		},
		RecordTurnFinish: func(session string, now int64, outcome, preview string) (sessionproto.ReadStateEntry, bool) {
			recordCalls++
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

	// 1) T1 在 now=1000 完成。
	h.call(1, "conv.open", map[string]any{"conv": "s", "session": sid, "cwd": "/w"})
	c := h.conv(1, "s")
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "s", "text": "t1"})
	h.settle(c)
	l := h.link(0)
	u1 := l.lines("user")[0]["uuid"].(string)
	h.feed(c, l, lifecycle(u1, "started"), initLine(sid), resultFor(u1), lifecycle(u1, "completed"))
	if got := h.state(1, "turn_end"); got != float64(1000) {
		t.Fatalf("T1 done 后 conv.state turn_end=%v，期望 1000", got)
	}

	// 2) 时钟拨快至 now=5000 后 stopped：conv.state.turn_end 必须保持 1000，conv.turn.turn_end 必须为 0。
	nowMs.Store(5000)
	h.call(1, "conv.send", map[string]any{"conv": "s", "text": "stop-me"})
	h.settle(c)
	u2 := l.lines("user")[1]["uuid"].(string)
	h.call(1, "conv.interrupt", map[string]any{"conv": "s"})
	h.feed(c, l, lifecycle(u2, "queued"), lifecycle(u2, "cancelled"))
	if recordCalls != 1 {
		t.Fatalf("stopped 回合不应调用 RecordTurnFinish，实得 %d", recordCalls)
	}
	if got := h.state(1, "turn_end"); got != float64(1000) {
		t.Fatalf("stopped(now=5000) 不得污染 conv.state turn_end，实得 %v，期望 1000", got)
	}
	turns := h.client(1).turns
	lastTurn := turns[len(turns)-1]
	if lastTurn["outcome"] != sessionproto.TurnOutcomeStopped {
		t.Fatalf("期望最后一条 conv.turn outcome=stopped，实得 %+v", lastTurn)
	}
	if got, _ := lastTurn["turn_end"].(float64); got != 0 {
		t.Fatalf("stopped 的 conv.turn.turn_end 必须为 0，实得 %v (%+v)", lastTurn["turn_end"], lastTurn)
	}

	// 3) NTP 回拨至 now=3000 后完成 T2：turn_end 正常落到 3000（此前从未超过 1000）。
	nowMs.Store(3000)
	h.call(1, "conv.send", map[string]any{"conv": "s", "text": "t2"})
	h.settle(c)
	u3 := l.lines("user")[2]["uuid"].(string)
	h.feed(c, l, lifecycle(u3, "started"), resultFor(u3), lifecycle(u3, "completed"))
	if recordCalls != 2 {
		t.Fatalf("T2 done 应调用 RecordTurnFinish，实得 %d", recordCalls)
	}
	if got := h.state(1, "turn_end"); got != float64(3000) {
		t.Fatalf("T2 done 后 conv.state turn_end=%v，期望 3000", got)
	}
	turns = h.client(1).turns
	if got, _ := turns[len(turns)-1]["turn_end"].(float64); got != 3000 {
		t.Fatalf("T2 done 后 conv.turn turn_end=%v，期望 3000", got)
	}
}

func TestConvReadStateTurnEndDeferredAfterItems(t *testing.T) {
	const sid = "44444444-4444-4444-8444-444444444444"
	h := newHarness(t)
	var nowMs atomic.Int64
	nowMs.Store(1000)
	h.m.deps.Now = func() time.Time { return time.UnixMilli(nowMs.Load()) }

	stored := map[string]sessionproto.ReadStateEntry{}
	h.m.deps.ReadState = ReadStateHooks{
		Get: func(session string) sessionproto.ReadStateEntry { return stored[session] },
		RecordTurnFinish: func(session string, now int64, outcome, preview string) (sessionproto.ReadStateEntry, bool) {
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

	h.call(1, "conv.open", map[string]any{"conv": "c", "session": sid, "cwd": "/w"})
	c := h.conv(1, "c")
	h.settle(c)
	h.call(1, "conv.send", map[string]any{"conv": "c", "text": "hi"})
	h.settle(c)
	l := h.link(0)
	u := l.lines("user")[0]["uuid"].(string)

	// 1) 回合完成伴随新回复正文时，conv.items 必须严格早于携带新 turn_end=1000 的 conv.state 下发。
	startIdx := len(h.client(1).msgs)
	lines := append([]string{lifecycle(u, "started"), initLine(sid)}, answerLines("m1", "final answer text")...)
	lines = append(lines, resultFor(u), lifecycle(u, "completed"))
	h.feed(c, l, lines...)

	msgs := h.client(1).msgs[startIdx:]
	itemsIdx, turnEndStateIdx := -1, -1
	for i, m := range msgs {
		typ, _ := m["type"].(string)
		te, _ := m["turn_end"].(float64)
		if typ == "conv.items" && itemsIdx < 0 {
			itemsIdx = i
		}
		if typ == "conv.state" && te == 1000 && turnEndStateIdx < 0 {
			turnEndStateIdx = i
		}
	}
	if itemsIdx < 0 || turnEndStateIdx < 0 || itemsIdx >= turnEndStateIdx {
		t.Fatalf("live turn 必须先发 conv.items 再发 turn_end=1000 的 conv.state: itemsIdx=%d turnEndStateIdx=%d", itemsIdx, turnEndStateIdx)
	}

	// 2) 新客户端打开已有回复与水位的会话时，全量 conv.items 同样必须早于携带 turn_end=1000 的 conv.state。
	h.call(2, "conv.open", map[string]any{"conv": "c2", "session": sid, "cwd": "/w"})
	h.settle(c)
	msgs2 := h.client(2).msgs
	itemsIdx2, turnEndStateIdx2 := -1, -1
	for i, m := range msgs2 {
		typ, _ := m["type"].(string)
		te, _ := m["turn_end"].(float64)
		if typ == "conv.items" && itemsIdx2 < 0 {
			itemsIdx2 = i
		}
		if typ == "conv.state" && te == 1000 && turnEndStateIdx2 < 0 {
			turnEndStateIdx2 = i
		}
	}
	if itemsIdx2 < 0 || turnEndStateIdx2 < 0 || itemsIdx2 >= turnEndStateIdx2 {
		t.Fatalf("initial open 必须先发 conv.items 再发 turn_end=1000 的 conv.state: itemsIdx=%d turnEndStateIdx=%d", itemsIdx2, turnEndStateIdx2)
	}
}

func mustBusLine(hdr bridgeproto.Header, body bridgeproto.Body) string {
	b, err := bridgeproto.EncodeFrame(hdr, body)
	if err != nil {
		panic(err)
	}
	return string(b)
}
