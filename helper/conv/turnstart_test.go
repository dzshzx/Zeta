package conv

import "testing"

// turn_started_at：在忙时是本轮开始的主机时刻（发出消息、或 Claude Code 自己起一轮的 init），闲下来是 0；
// 中枢拿它和执行树根节点的开始时刻比，数本轮派出的子代理。
func TestTurnStartedAt(t *testing.T) {
	h := newHarness(t)
	clock := &fakeClock{}
	h.m.deps.Now = clock.Now
	clock.set(10_500)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	if got := h.state(1, "turn_started_at"); got != float64(0) {
		t.Fatalf("还没开始：%v", got)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	if got := h.state(1, "turn_started_at"); got != float64(10_500) {
		t.Fatalf("发出消息即开始一轮：%v", got)
	}
	clock.set(12_000)
	h.feed(c, l, answerLines("m1", "回答")...)
	if got := h.state(1, "turn_started_at"); got != float64(10_500) {
		t.Fatalf("回答途中不变：%v", got)
	}
	// 整轮结束后再发的排队消息：上一轮一结束就接着开始下一轮，忙碌不落下，本轮开始时刻要换成新的
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二", "busy_mode": "after_turn"})
	clock.set(20_000)
	h.feed(c, l, resultOK)
	if got, busy := h.state(1, "turn_started_at"), h.state(1, "busy"); got != float64(20_000) || busy != true {
		t.Fatalf("排队消息接着开始的一轮：%v busy=%v", got, busy)
	}
	clock.set(25_000)
	h.feed(c, l, resultOK)
	if got := h.state(1, "turn_started_at"); got != float64(0) {
		t.Fatalf("答完闲下来：%v", got)
	}
	// 闲着时来 init：Claude Code 自己起的一轮（后台子代理交回结果后接着处理）
	clock.set(40_000)
	h.feed(c, l, initLine("s1"))
	if got := h.state(1, "turn_started_at"); got != float64(40_000) {
		t.Fatalf("自己起的一轮：%v", got)
	}
}
