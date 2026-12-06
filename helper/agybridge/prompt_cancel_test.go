package agybridge

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/conv"
)

// 协调者自己醒来输出（轮外的流）时用户发了新消息：新消息照样抢占，当时挂着的确认撤回并带上因新消息撤回的缘由。
func TestOutOfTurnPromptCancelledByNewMessage(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "woke-up"}},
		},
	})
	h.sendACP(permRequestMsg(6001, testQueueSID, "tc-woke", "run_command"))
	h.waitOut("确认弹出", func(ev map[string]any) bool { return ev["type"] == "control_request" })

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-new", "message": map[string]any{"content": "先停一下"}})
	h.waitOut("撤回确认", func(ev map[string]any) bool {
		return ev["type"] == "control_cancel_request" && ev["reason"] == conv.CancelReasonNewMessage
	})
	reply := h.waitACP("确认答复为取消", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "6001" })
	if !strings.Contains(string(reply.Result), `"cancelled"`) {
		t.Fatalf("确认答复：%s", string(reply.Result))
	}
	h.waitACP("新消息的 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
}
