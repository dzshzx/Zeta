package agybridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

// agy 1.5.20 的 ACP 在 invoke_subagent 完成时只带参数，不带子代理 UUID 和结果文字（实测输出见提交说明）；
// 子代理 UUID 和「Created the following subagent」回执只在父会话 transcript.jsonl 里。
func TestBareInvokeSubagentStartsAsyncTaskFromTranscript(t *testing.T) {
	const (
		parentID = "7a54b0f5-6c06-4d20-b5ba-d9faabde610f"
		childID  = "e87143fc-f458-4396-8d47-b910b4babc5c"
	)
	tmp := t.TempDir()
	agyDir := agystore.Dir(tmp)
	parentPath := agystore.TranscriptPath(agyDir, parentID)
	childPath := agystore.TranscriptPath(agyDir, childID)
	for _, p := range []string{parentPath, childPath} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	parentLines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"go"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"Prompt":"\"answer 1+1\"","Role":"\"probe\"","TypeName":"\"research\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"` + childID + `\"}"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(parentPath, []byte(parentLines), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childPath, []byte(`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] content=answer 1+1\n</SYSTEM_MESSAGE>"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := startInProcBridgeWithOpts(t, parentID, RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	args := map[string]any{"Prompt": "answer 1+1", "Role": "probe", "TypeName": "research"}

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "go"}})
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": parentID,
			"update": map[string]any{
				"sessionUpdate": "tool_call", "toolCallId": "call_1", "name": "invoke_subagent",
				"status": "in_progress", "kind": "other", "title": "Run invoke_subagent", "rawInput": args,
			},
		},
	})
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": parentID,
			"update": map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": "call_1", "name": "invoke_subagent",
				"status": "completed", "kind": "other", "title": "Run invoke_subagent", "rawInput": args,
			},
		},
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var sawStarted, sawTaskListed, sawReceipt, finishedEarly bool
	h.waitOut("result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		switch {
		case strings.Contains(line, `"subtype":"task_started"`):
			sawStarted = strings.Contains(line, `"task_id":"`+childID+`"`) && strings.Contains(line, `"tool_use_id":"call_1"`) &&
				strings.Contains(line, `"description":"probe"`)
		case strings.Contains(line, `"subtype":"background_tasks_changed"`):
			sawTaskListed = sawTaskListed || strings.Contains(line, `"task_id":"`+childID+`"`)
		case strings.Contains(line, `"tool_use_id":"call_1"`) && strings.Contains(line, `"tool_result"`):
			sawReceipt = strings.Contains(line, "Created the following subagent") && strings.Contains(line, `"agentId":"`+childID+`"`)
		case strings.Contains(line, `"subtype":"task_notification"`):
			finishedEarly = true
		}
		return ev["type"] == "result"
	})

	if !sawStarted || !sawTaskListed || !sawReceipt {
		t.Fatalf("后台子代理没登记出来：started=%v listed=%v receipt=%v", sawStarted, sawTaskListed, sawReceipt)
	}
	if finishedEarly {
		t.Fatal("子代理还在跑（transcript 里没有完成），不该在本轮结束前发 task_notification")
	}
}
