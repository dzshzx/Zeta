package conv

import "testing"

// Antigravity 的桥因用户发了新消息撤回确认时，确认收起并留一句提示；Claude Code 自己撤回的（不带 reason）、
// 撤回的确认本就不在的，都不留提示。
func TestPromptCancelledByNewMessageNotice(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	notices := func() int {
		h.mu.Lock()
		defer h.mu.Unlock()
		n := 0
		for _, it := range h.client(1).items {
			if m := it.(map[string]any); m["kind"] == "notice" && m["code"] == "noticePromptCancelledByMessage" {
				n++
			}
		}
		return n
	}
	ask := func(id string) string {
		return `{"type":"control_request","request_id":"` + id + `","request":{"subtype":"can_use_tool","tool_name":"run_command","input":{"CommandLine":"ls"}}}`
	}
	h.feed(c, l, initLine("s1"), ask("p1"), `{"type":"control_cancel_request","request_id":"p1"}`)
	if n := notices(); n != 0 {
		t.Fatalf("不带 reason 的撤回：%d 条提示", n)
	}
	h.feed(c, l, ask("p2"), `{"type":"control_cancel_request","request_id":"p2","reason":"`+CancelReasonNewMessage+`"}`)
	if n := notices(); n != 1 {
		t.Fatalf("因新消息撤回：%d 条提示", n)
	}
	h.feed(c, l, `{"type":"control_cancel_request","request_id":"p2","reason":"`+CancelReasonNewMessage+`"}`)
	if n := notices(); n != 1 {
		t.Fatalf("撤回已不在的确认：%d 条提示", n)
	}
}
