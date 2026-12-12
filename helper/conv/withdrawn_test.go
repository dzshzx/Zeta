package conv

import (
	"reflect"
	"testing"
)

// 停止紧跟着消息一起被 Claude Code 读到时（新进程还在启动，两行都在 stdin 里等着），它只报这条 cancelled，不开始这一轮，
// 也不出 result（helper/tests/contract/fakeclaude 的 early 固定）：对话要回到空闲，消息放回输入框。
func TestInterruptBeforeTheTurnStarts(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	first := l.lines("user")[0]["uuid"].(string)
	h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
	h.feed(c, l, lifecycle(first, "queued"), lifecycle(first, "cancelled"))
	if h.state(1, "busy") != false {
		t.Fatal("这一轮没开始就撤回了，对话还在忙")
	}
	if recalled, _ := h.state(1, "recalled").(map[string]any); recalled["text"] != "一" {
		t.Fatalf("没放回输入框：%v", recalled)
	}
	if got := h.texts(1); len(got) != 0 {
		t.Fatalf("撤回的消息还留在列表里：%v", got)
	}
	if ts := h.client(1).turns; ts[len(ts)-1]["outcome"] != "stopped" {
		t.Fatalf("一轮的起止：%v", ts)
	}

	// 停止的记号也收掉了：接着发的一轮照常结束，进程退出时不再放回一遍
	h.call(1, "conv.take_recalled", map[string]any{"conv": "a"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.settle(c)
	second := l.lines("user")[1]["uuid"].(string)
	h.feed(c, l, lifecycle(second, "started"), initLine("s1"), resultFor(second), lifecycle(second, "completed"))
	if ts := h.client(1).turns; ts[len(ts)-1]["outcome"] != "done" {
		t.Fatalf("接着的一轮：%v", ts)
	}
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:二"}) {
		t.Fatalf("条目：%v", got)
	}
}

// 后面还排着一条时两条都撤回，按发送的先后放回输入框，撤完才算结束。
func TestInterruptBeforeTheTurnStartsWithdrawsQueued(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	users := l.lines("user")
	h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
	h.feed(c, l, lifecycle(users[0]["uuid"].(string), "cancelled"))
	if h.state(1, "busy") != true {
		t.Fatal("第二条还没撤回就算结束了")
	}
	h.feed(c, l, lifecycle(users[1]["uuid"].(string), "cancelled"))
	if recalled, _ := h.state(1, "recalled").(map[string]any); recalled["text"] != "一\n二" || h.state(1, "busy") != false {
		t.Fatalf("撤回的 %v，busy %v", recalled, h.state(1, "busy"))
	}
	if ts := h.client(1).turns; ts[len(ts)-1]["outcome"] != "stopped" {
		t.Fatalf("一轮的起止：%v", ts)
	}
}

// 后面还有一条等这一轮做完才发的（没交出去）：停止时三条按发送的先后一并放回，不另起一轮；Claude Code 先撤哪条都一样。
func TestInterruptBeforeTheTurnStartsRecallsHeld(t *testing.T) {
	for _, order := range [][2]int{{0, 1}, {1, 0}} {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三", "busy_mode": "after_turn"})
		c, l := h.conv(1, "a"), h.link(0)
		h.settle(c)
		users := l.lines("user")
		if len(users) != 2 {
			t.Fatalf("第三条要扣着，交出去了 %d 条", len(users))
		}
		h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
		for _, i := range order {
			h.feed(c, l, lifecycle(users[i]["uuid"].(string), "cancelled"))
		}
		recalled, _ := h.state(1, "recalled").(map[string]any)
		if recalled["text"] != "一\n二\n三" || h.state(1, "busy") != false || len(l.lines("user")) != 2 {
			t.Fatalf("先撤 %v：撤回的 %v，busy %v，交出去 %d 条", order, recalled, h.state(1, "busy"), len(l.lines("user")))
		}
	}
}

// 已经开始的一轮被打断后，收尾的 cancelled 在 result 之后到：消息留在列表里，不放回输入框。
func TestCancelledAfterTheTurnStartedKeepsTheMessage(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	first := l.lines("user")[0]["uuid"].(string)
	h.feed(c, l, lifecycle(first, "started"), initLine("s1"))
	h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
	h.feed(c, l, resultFor(first), lifecycle(first, "cancelled"))
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:一", "notice:已停止"}) || h.state(1, "recalled") != nil {
		t.Fatalf("条目 %v，撤回的 %v", got, h.state(1, "recalled"))
	}
}
