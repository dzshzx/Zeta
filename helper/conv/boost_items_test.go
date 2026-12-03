package conv

import (
	"encoding/json"
	"strings"
	"testing"
)

// /boost 时子代理（带 parent_tool_use_id）的工具调用和结果不进主对话的条目：主对话里只有它自己发起子代理的那一步和答复。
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
		`{"type":"assistant","message":{"id":"agy-msg-1","content":[{"type":"tool_use","id":"call_boost_1","name":"invoke_subagent","input":{"Role":"Zeta Boost Adapter","TypeName":"DeepCoder","Prompt":"**Task**: /boost fix calc"}}]}}`,
		`{"type":"assistant","parent_tool_use_id":"`+l0ID+`","message":{"id":"agy-sub-`+l0ID+`-1","content":[{"type":"tool_use","id":"`+l0ID+`:call_cmd_1","name":"run_command","input":{"CommandLine":"go test ./...","toolSummary":"Run unit tests"}}]}}`,
		`{"type":"user","parent_tool_use_id":"`+l0ID+`","message":{"content":[{"type":"tool_result","tool_use_id":"`+l0ID+`:call_cmd_1","is_error":false,"content":"ok calc 0.01s"}]}}`,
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
