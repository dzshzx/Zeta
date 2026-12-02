package agybridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
)

// 同一轮并行派出几个后台子代理（agy 1.5.20 的 ACP 完成时不带子代理 UUID）：ACP 报完成时 agy 不一定已把这次的回执写进父会话记录，
// 超过 2048 字节的 Prompt 在记录里被截断。每次调用都要认出自己的子代理，不拿上一个派发顶替，后台任务一个不少。
func TestParallelSubagentsEachResolveOwnChild(t *testing.T) {
	const (
		parentID = "7a54b0f5-6c06-4d20-b5ba-d9faabde6110"
		childA   = "a0a0a0a0-0000-4000-8000-00000000000a"
		childB   = "b0b0b0b0-0000-4000-8000-00000000000b"
		childC   = "c0c0c0c0-0000-4000-8000-00000000000c"
	)
	agyDir := agystore.Dir(t.TempDir())
	parentPath := agystore.TranscriptPath(agyDir, parentID)
	if err := os.MkdirAll(filepath.Dir(parentPath), 0o755); err != nil {
		t.Fatal(err)
	}
	longC := strings.Repeat("查", 700)
	recorded := func(s string) string { b, _ := json.Marshal(s); q, _ := json.Marshal(string(b)); return string(q) }
	planner := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","truncated_fields":["tool_calls"],"tool_calls":[` +
		`{"name":"invoke_subagent","args":{"Role":"\"A\"","TypeName":"\"self\"","Prompt":` + recorded("do a") + `}},` +
		`{"name":"invoke_subagent","args":{"Role":"\"B\"","TypeName":"\"self\"","Prompt":` + recorded("do b") + `}},` +
		`{"name":"invoke_subagent","args":{"Role":"\"C\"","TypeName":"\"self\"","Prompt":` + recorded(longC[:2048]+"\n<truncated 52 bytes>") + `}}]}`
	receipt := func(step int, child string) string {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\n  \"conversationId\":  \"%s\"\n}"}`, step, child)
	}
	writeParent := func(lines ...string) {
		all := append([]string{`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"分头查"}`, planner}, lines...)
		if err := os.WriteFile(parentPath, []byte(strings.Join(all, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir, b.sessionID = agyDir, parentID
	b.curStream = newTurnStream(1)
	b.asyncWatchRunning = true // 不起轮询协程，测试里直接调 resolveUnresolvedSubagents
	invoke := func(callID, role, prompt, status string) {
		in, _ := json.Marshal(map[string]string{"Role": role, "TypeName": "self", "Prompt": prompt})
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + callID + `","status":"` + status + `","kind":"other","title":"Run invoke_subagent","rawInput":` + string(in) + `}`))
	}
	for _, c := range [][2]string{{"call_a", "A"}, {"call_b", "B"}, {"call_c", "C"}} {
		prompt := map[string]string{"A": "do a", "B": "do b", "C": longC}[c[1]]
		invoke(c[0], c[1], prompt, "in_progress")
	}

	writeParent(receipt(2, childA))
	invoke("call_a", "A", "do a", "completed")
	invoke("call_b", "B", "do b", "completed") // B 的回执还没落盘
	writeParent(receipt(2, childA), receipt(3, childB), receipt(4, childC))
	invoke("call_c", "C", longC, "completed")
	b.resolveUnresolvedSubagents()
	_ = b.out.Flush()

	started := map[string]string{}
	var listed []any
	for _, ev := range decodeLines(t, &out) {
		switch ev["subtype"] {
		case "task_started":
			tool, _ := ev["tool_use_id"].(string)
			if prev, dup := started[tool]; dup {
				t.Fatalf("%s 登记了两次：%s、%v", tool, prev, ev["task_id"])
			}
			started[tool], _ = ev["task_id"].(string)
		case "background_tasks_changed":
			listed, _ = ev["tasks"].([]any)
		}
	}
	want := map[string]string{"call_a": childA, "call_b": childB, "call_c": childC}
	for tool, child := range want {
		if started[tool] != child {
			t.Errorf("%s 认成了 %q，应为 %s（全部：%v）", tool, started[tool], child, started)
		}
	}
	if len(listed) != 3 {
		t.Errorf("后台任务应有 3 个，实际 %d 个：%v", len(listed), listed)
	}
	if len(b.unresolvedSubagents) != 0 {
		t.Errorf("还有 %d 次调用没认出子代理", len(b.unresolvedSubagents))
	}
}
