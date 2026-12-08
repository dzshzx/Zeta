package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

const (
	testBoostRootID  = "f3929e14-b14c-4169-9fca-fab9dc9dbd57"
	testBoostCoordID = "4bf93756-f139-48fa-b936-80fe253561cf"
	testBoostL0ID    = "926eee31-9974-428c-8c78-6583a58525ef"
)

type boostStreamResult struct {
	sawBoostHint    bool
	sawPermAgent    bool
	sawPermLabel    bool
	sawSubToolUse   bool
	sawProgress     bool
	sawTaskComplete bool
	lastTasksCount  int
}

func seedBoostBridgeTranscripts(t *testing.T, home string) (coordPath, l0Path string) {
	t.Helper()
	agyDir := agystore.Dir(home)
	coordPath = agystore.TranscriptPath(agyDir, testBoostCoordID)
	l0Path = agystore.TranscriptPath(agyDir, testBoostL0ID)
	for _, p := range []string{coordPath, l0Path} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	coordLines := strings.Join([]string{
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:36Z sender=` + testBoostRootID + ` priority=MESSAGE_PRIORITY_HIGH content=boost task\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-neon-high","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"Layer 0 Coding Worker\"","Prompt":"\"fix bug\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"` + testBoostL0ID + `\"}"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(coordPath, []byte(coordLines), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l0Path, []byte(`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] content=fix bug\n</SYSTEM_MESSAGE>"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return coordPath, l0Path
}

func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func (r *boostStreamResult) observe(t *testing.T, line string, ev map[string]any) {
	t.Helper()
	switch ev["type"] {
	case "assistant":
		r.observeAssistant(t, line, ev)
	case "system":
		r.observeSystem(ev)
	}
}

func (r *boostStreamResult) observeAssistant(t *testing.T, line string, ev map[string]any) {
	t.Helper()
	if !strings.Contains(line, testBoostL0ID+":call_cmd_1") {
		return
	}
	if ev["parent_tool_use_id"] != testBoostL0ID {
		t.Fatalf("子代理前缀工具调用未带独立 parent_tool_use_id=%s: %s", testBoostL0ID, line)
	}
	r.sawSubToolUse = true
}

func (r *boostStreamResult) observeSystem(ev map[string]any) {
	switch ev["subtype"] {
	case "task_progress":
		desc, _ := ev["description"].(string)
		if ev["task_id"] == testBoostCoordID && strings.Contains(desc, "Layer 0 Coding Worker") {
			r.sawProgress = true
		}
	case "task_notification":
		if ev["task_id"] == testBoostCoordID && ev["status"] == "completed" {
			r.sawTaskComplete = true
		}
	case "background_tasks_changed":
		tasks, _ := ev["tasks"].([]any)
		r.lastTasksCount = len(tasks)
	}
}

func TestBoostCommandHintAndSubagentRoutingLifecycle(t *testing.T) {
	tmp := t.TempDir()
	coordPath, l0Path := seedBoostBridgeTranscripts(t, tmp)
	h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})
	newReq := h.waitACP("session/new", func(m bridgekit.RPCMessage) bool { return m.Method == "session/new" })
	h.sendACP(acpUpdateMsg(testBoostRootID, map[string]any{
		"sessionUpdate":     "available_commands_update",
		"availableCommands": []any{map[string]any{"name": "boost", "description": "Invoke the Boost multi-agent orchestrator for complex tasks."}},
	}))
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": newReq.ID,
		"result": map[string]any{
			"sessionId": testBoostRootID,
			"configOptions": []any{
				map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": []any{map[string]any{"value": "gemini-4-neon", "name": "Gemini 4 Neon"}}},
			},
		},
	})

	res := boostStreamResult{lastTasksCount: -1}
	initEv := h.waitControlReply("init-1")
	initLine, _ := json.Marshal(initEv)
	res.sawBoostHint = strings.Contains(string(initLine), `"name":"boost"`) && strings.Contains(string(initLine), `"argumentHint":"\u003ctask\u003e"`)

	h.sendStdin(map[string]any{
		"type":    "user",
		"uuid":    "u-boost",
		"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "/boost fix bug"}}},
	})
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendACP(acpUpdateMsg(testBoostRootID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "call_boost_1", "name": "invoke_subagent",
		"status": "in_progress", "kind": "other",
		"rawInput": map[string]any{"Role": "Zeta Boost Adapter", "TypeName": "DeepCoder", "Prompt": "fix bug"},
	}))
	h.sendACP(acpUpdateMsg(testBoostRootID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "call_boost_1", "name": "invoke_subagent",
		"status": "completed", "kind": "other",
		"rawInput": map[string]any{"Role": "Zeta Boost Adapter", "TypeName": "DeepCoder", "Prompt": "fix bug"},
		"content":  []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "Created the following subagent:\n{\"conversationId\":\"" + testBoostCoordID + "\"}"}}},
	}))
	h.sendACP(acpUpdateMsg(testBoostRootID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": testBoostL0ID + ":call_cmd_1", "name": "run_command",
		"status": "pending", "kind": "execute",
		"rawInput": map[string]any{"CommandLine": "go test ./...", "toolSummary": "Run unit tests"},
	}))
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": 77, "method": "session/request_permission",
		"params": map[string]any{
			"sessionId": testBoostRootID,
			"toolCall": map[string]any{
				"toolCallId": testBoostL0ID + ":call_cmd_1", "name": "run_command",
				"kind": "execute", "title": "go test ./...",
				"rawInput": map[string]any{"CommandLine": "go test ./...", "toolSummary": "Run unit tests"},
			},
			"options": []any{map[string]any{"optionId": "opt-allow", "name": "Allow", "kind": "allow_once"}},
		},
	})

	permEv := h.waitOut("subagent permission", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		res.observe(t, string(b), ev)
		return ev["type"] == "control_request"
	})
	req, _ := permEv["request"].(map[string]any)
	res.sawPermAgent = req["agent_id"] == testBoostL0ID
	res.sawPermLabel = req["agent_label"] == "Layer 0 Coding Worker"
	h.sendStdin(allowResponseLine(permEv["request_id"].(string)))

	permReply := h.waitACP("perm reply", func(m bridgekit.RPCMessage) bool { return bridgekit.IDKey(m.ID) == "77" })
	if !strings.Contains(string(permReply.Result), `"opt-allow"`) {
		t.Fatalf("expected opt-allow, got %s", permReply.Result)
	}

	h.sendACP(acpUpdateMsg(testBoostRootID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": testBoostL0ID + ":call_cmd_1", "name": "run_command",
		"status": "completed", "kind": "execute", "rawOutput": map[string]any{"output": "ok"},
	}))
	appendLine(t, coordPath, `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:51:00Z","model":"gemini-4-neon-high","content":"Pipeline finished."}`)
	appendLine(t, l0Path, `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:55Z","model":"gemini-4-neon-high","content":"Worker done."}`)
	h.sendACP(acpUpdateMsg(testBoostRootID, map[string]any{
		"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "Boost done."},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "end_turn"}})

	h.waitOut("result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		res.observe(t, string(b), ev)
		return ev["type"] == "result"
	})
	if !res.sawBoostHint || !res.sawPermAgent || !res.sawPermLabel || !res.sawSubToolUse || !res.sawProgress || !res.sawTaskComplete || res.lastTasksCount != 0 {
		t.Fatalf("boost lifecycle assertions failed: %+v", res)
	}
}

func TestReconcileActiveTasksOnCancel(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.activeTasks = map[string]*bgTask{
		testBoostCoordID: {
			id:       testBoostCoordID,
			taskType: "local_agent",
			async:    true,
		},
	}
	b.reconcileActiveTasksAfterTurn("cancelled", nil)

	lines := decodeLines(t, &out)
	if len(lines) != 2 {
		t.Fatalf("got %d events, want 2: %v", len(lines), lines)
	}
	if lines[0]["subtype"] != "task_notification" || lines[0]["status"] != "stopped" {
		t.Fatalf("first event = %v, want task_notification/stopped", lines[0])
	}
	if tasks, _ := lines[1]["tasks"].([]any); lines[1]["subtype"] != "background_tasks_changed" || len(tasks) != 0 {
		t.Fatalf("second event = %v, want empty background_tasks_changed", lines[1])
	}
}

func TestAsyncSubagentOutlivesTurnAndRoutesAfterEndTurn(t *testing.T) {
	tmp := t.TempDir()
	agyDir := agystore.Dir(tmp)
	otherTaskID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = agyDir
	b.SetSessionID(testBoostRootID)
	b.activeTasks = map[string]*bgTask{
		testBoostCoordID: {id: testBoostCoordID, taskType: "local_agent", async: true},
		otherTaskID:      {id: otherTaskID, taskType: "local_agent", async: true},
	}

	// 1. 刚派发的异步子代理尚未写入文件时，end_turn 不得提前结束跟踪
	b.reconcileActiveTasksAfterTurn("end_turn", nil)
	if len(b.activeTasks) != 2 {
		t.Fatalf("刚派发尚未落盘的异步子代理不应在 end_turn 时被收口: active=%d", len(b.activeTasks))
	}

	// 2. 父子关系写入文件后，即使 curStream == nil（end_turn 之后后台运行），仍能把 L0 工具事件路由到所属任务并产出 tool_result
	seedBoostBridgeTranscripts(t, tmp)
	b.curStream = nil
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + testBoostL0ID + `:call_bg_1","name":"run_command","status":"pending","kind":"execute","rawInput":{"CommandLine":"go test ./...","toolSummary":"Background test"}}`))
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + testBoostL0ID + `:call_bg_1","name":"run_command","status":"completed","kind":"execute","rawOutput":{"output":"ok"}}`))

	lines := decodeLines(t, &out)
	var sawProgress, sawResult bool
	for _, ev := range lines {
		if ev["type"] == "system" && ev["subtype"] == "task_progress" && ev["task_id"] == testBoostCoordID {
			if desc, _ := ev["description"].(string); strings.Contains(desc, "Layer 0 Coding Worker") && strings.Contains(desc, "Background test") {
				sawProgress = true
			}
		}
		if ev["type"] == "user" && ev["parent_tool_use_id"] == testBoostL0ID {
			sawResult = true
		}
	}
	if !sawProgress || !sawResult {
		t.Fatalf("curStream==nil 时后台子代理事件处理异常: sawProgress=%v sawResult=%v lines=%v", sawProgress, sawResult, lines)
	}

	// 3. 轮询结束需连续两次非运行确认，避免 L0→L1 切换瞬间误判结束
	b.applyPolledProgress(testBoostCoordID, agystore.SubagentProgress{Known: true, Running: false, Summary: "done"})
	if b.activeTasks[testBoostCoordID] == nil {
		t.Fatal("单次空闲轮询不应立即收口异步任务")
	}
	b.applyPolledProgress(testBoostCoordID, agystore.SubagentProgress{Known: true, Running: false, Summary: "done"})
	if b.activeTasks[testBoostCoordID] != nil {
		t.Fatal("连续两次空闲轮询后应自动收口异步任务")
	}
}
