package conv

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestBoostSubagentToolsStayOutOfMainItems(t *testing.T) {
	const (
		rootID = "f3929e14-b14c-4169-9fca-fab9dc9dbd57"
		l0ID   = "926eee31-9974-428c-8c78-6583a58525ef"
	)
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/boost fix calc"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine(rootID),
		busOut("agy", bridgeproto.ToolCallBody{ToolCallID: "call_boost_1", Name: "invoke_subagent", RawInput: json.RawMessage(`{"Role":"Zeta Boost Adapter","TypeName":"DeepCoder","Prompt":"**Task**: /boost fix calc"}`)}),
		busOutHdr(bridgeproto.Header{Harness: "agy", ParentAgentID: l0ID}, bridgeproto.ToolCallBody{ToolCallID: l0ID + ":call_cmd_1", Name: "run_command", RawInput: json.RawMessage(`{"CommandLine":"go test ./...","toolSummary":"Run unit tests"}`)}),
		busOutHdr(bridgeproto.Header{Harness: "agy", ParentAgentID: l0ID}, bridgeproto.ToolResultBody{ToolCallID: l0ID + ":call_cmd_1", Status: bridgeproto.ToolCompleted, Text: "ok calc 0.01s"}),
	)
	h.feed(c, l, answerLines("agy-msg-2", "Boost task completed successfully.")...)
	h.feed(c, l, resultOK)

	h.mu.Lock()
	b, _ := json.Marshal(h.client(1).items)
	h.mu.Unlock()
	items := string(b)
	if !strings.Contains(items, "invoke_subagent") || !strings.Contains(items, "Boost task completed successfully.") {
		t.Fatalf("主对话里应有发起子代理的那一步和答复：%s", items)
	}
	for _, leaked := range []string{"run_command", "Run unit tests", "ok calc", l0ID} {
		if strings.Contains(items, leaked) {
			t.Fatalf("子代理的工具调用进了主对话（%q）：%s", leaked, items)
		}
	}
}
