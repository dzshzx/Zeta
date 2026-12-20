package agybridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

const (
	stopTaskA = "c1c1c1c1-0000-4000-8000-000000000001"
	stopTaskB = "c2c2c2c2-0000-4000-8000-000000000002"
	stopTaskC = "c3c3c3c3-0000-4000-8000-000000000003"
)

func newStopTestBridge(out *bytes.Buffer) *bridge {
	var acpOut bytes.Buffer
	b := newTestBridge(out, &acpOut)
	b.activeTasks = map[string]*bgTask{
		stopTaskA: {id: stopTaskA, taskType: "local_agent", async: true},
		stopTaskB: {id: stopTaskB, taskType: "local_agent", async: true},
		stopTaskC: {id: stopTaskC, taskType: "local_agent", async: true},
	}
	b.curStream = b.newTurnStream()
	return b
}

func taskNotifications(t *testing.T, out *bytes.Buffer) map[string]map[string]any {
	t.Helper()
	got := map[string]map[string]any{}
	for _, ev := range decodeLines(t, out) {
		if busEvKind(ev) == bridgeproto.KindTaskCompleted {
			p := busEvPayload(ev)
			id, _ := p["task_id"].(string)
			got[id] = p
		}
	}
	return got
}

func TestPolledStoppedSubagentFinishesAtOnce(t *testing.T) {
	var out bytes.Buffer
	b := newStopTestBridge(&out)
	// killed 立即结束，failed 先留一次确认窗口再结束，避免刚报错就被 send_message 唤醒或写入新步骤时误判
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentFailed, Error: "NOT_FOUND (code 404): Requested entity was not found."})
	b.applyPolledProgress(stopTaskB, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentKilled})
	if b.activeTasks[stopTaskA] == nil {
		t.Fatalf("首次报错轮询后应仍在确认窗口内保持活跃：%v", b.activeTasks)
	}
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentFailed, Error: "NOT_FOUND (code 404): Requested entity was not found."})
	got := taskNotifications(t, &out)
	if ev := got[stopTaskA]; ev == nil || ev["status"] != "failed" || ev["summary"] != "NOT_FOUND (code 404): Requested entity was not found." {
		t.Errorf("errored task notification = %v", ev)
	}
	if ev := got[stopTaskB]; ev == nil || ev["status"] != "stopped" {
		t.Errorf("killed task notification = %v", ev)
	}
	if b.activeTasks[stopTaskC] == nil || len(b.activeTasks) != 1 {
		t.Errorf("active tasks = %v, want only %s", b.activeTasks, stopTaskC)
	}
}

func manageSubagentsUpdates(b *bridge, callID, input, status string) {
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + callID + `","status":"pending","kind":"other","title":"Manage subagents","rawInput":` + input + `}`))
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + callID + `","status":"` + status + `","kind":"other","rawInput":` + input + `}`))
}

func TestManageSubagentsKillFinishesTasks(t *testing.T) {
	var out bytes.Buffer
	b := newStopTestBridge(&out)

	manageSubagentsUpdates(b, "call_kill_0", `{"Action":"kill","ConversationIds":["`+stopTaskA+`"]}`, "failed")
	if len(b.activeTasks) != 3 {
		t.Fatalf("failed kill finished tasks: %v", b.activeTasks)
	}
	// list 不动任务；记录里那样 JSON 编码过的参数也认
	manageSubagentsUpdates(b, "call_list", `{"Action":"\"list\""}`, "completed")
	manageSubagentsUpdates(b, "call_kill_1", `{"Action":"\"kill\"","ConversationIds":"[\"`+stopTaskA+`\"]"}`, "completed")
	if b.activeTasks[stopTaskA] != nil || len(b.activeTasks) != 2 {
		t.Fatalf("after kill: active = %v", b.activeTasks)
	}
	manageSubagentsUpdates(b, "call_kill_all", `{"Action":"kill_all"}`, "completed")
	if len(b.activeTasks) != 0 {
		t.Fatalf("after kill_all: active = %v", b.activeTasks)
	}
	got := taskNotifications(t, &out)
	for _, id := range []string{stopTaskA, stopTaskB, stopTaskC} {
		if ev := got[id]; ev == nil || ev["status"] != "stopped" {
			t.Errorf("%s notification = %v, want stopped", id, ev)
		}
	}
}

func TestPollFinishesTaskOnParentErrorNotice(t *testing.T) {
	agyDir := t.TempDir()
	parent := "aaaaaaaa-0000-4000-8000-000000000001"
	for id, name := range map[string]string{parent: "parent_kill.jsonl", stopTaskA: "child_c1.jsonl"} {
		data, err := os.ReadFile(filepath.Join("..", "agystore", "testdata", "subagent_ends", name))
		if err != nil {
			t.Fatal(err)
		}
		p := agystore.TranscriptPath(agyDir, id)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	b := newStopTestBridge(&out)
	b.agyDir = agyDir
	b.SetSessionID(parent)
	delete(b.activeTasks, stopTaskB)
	delete(b.activeTasks, stopTaskC)
	b.pollAsyncTasks()
	if ev := taskNotifications(t, &out)[stopTaskA]; ev != nil {
		t.Fatalf("首次轮询不应跳过确认窗口结束任务：%v", ev)
	}
	b.pollAsyncTasks()
	if ev := taskNotifications(t, &out)[stopTaskA]; ev == nil || ev["status"] != "failed" {
		t.Fatalf("notification = %v, want failed; active = %v", ev, b.activeTasks)
	}
}

// 结果文字带来了、里面没有终止成功那一句的（ACP 没把它报成 failed）不动任务；管后台任务的 manage_task 也有 Action，不当成终止子代理。
func TestManageSubagentsKillNeedsSuccessAndRightTool(t *testing.T) {
	var out bytes.Buffer
	b := newStopTestBridge(&out)
	update := func(callID, name, input, output string) {
		head := `{"toolCallId":"` + callID + `","kind":"other"`
		if name != "" {
			head += `,"name":"` + name + `"`
		}
		b.onToolUpdate(json.RawMessage(head + `,"status":"pending","rawInput":` + input + `}`))
		b.onToolUpdate(json.RawMessage(head + `,"status":"completed","rawInput":` + input + `,"rawOutput":` + output + `}`))
	}
	update("call_denied", "", `{"Action":"kill_all"}`, `"permission denied"`)
	update("call_task_named", "manage_task", `{"Action":"kill_all"}`, `"Successfully killed"`)
	update("call_task_unnamed", "", `{"Action":"kill","TaskId":"bg-1","ConversationIds":["`+stopTaskA+`"]}`, `null`)
	if len(b.activeTasks) != 3 {
		t.Fatalf("没成的终止或别的工具结束了任务：%v", b.activeTasks)
	}
	update("call_ok", "", `{"Action":"kill","ConversationIds":["`+stopTaskA+`"]}`,
		`"Successfully killed 1 subagent(s) and their descendants.\nKilled roles: Package A Implementer"`)
	if b.activeTasks[stopTaskA] != nil || len(b.activeTasks) != 2 {
		t.Fatalf("成了的终止应结束那一个任务：%v", b.activeTasks)
	}
}

func TestSubagentFailConfirmationWindowRecovery(t *testing.T) {
	var out bytes.Buffer
	b := newStopTestBridge(&out)
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentFailed, Error: "rate limit"})
	if b.activeTasks[stopTaskA] == nil || len(taskNotifications(t, &out)) != 0 {
		t.Fatalf("首次报错应保留在窗口内：%v", b.activeTasks)
	}
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Running: true, Progress: "retrying"})
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentFailed, Error: "rate limit"})
	if b.activeTasks[stopTaskA] == nil {
		t.Fatalf("恢复后再报错应重新开始计数：%v", b.activeTasks)
	}
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentFailed, Error: "rate limit"})
	if ev := taskNotifications(t, &out)[stopTaskA]; ev == nil || ev["status"] != "failed" {
		t.Fatalf("连续两次报错后应结束：%v", ev)
	}
}

func TestSendMessageRevivesCompletedAndFailedSubagent(t *testing.T) {
	const (
		coordID = "aaaaaaaa-0000-4000-8000-000000000099"
		childID = "99999999-8888-7777-6666-555555555599"
	)
	tmp := t.TempDir()
	agyDir := agystore.Dir(tmp)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	h := startInProcBridgeWithOpts(t, coordID, RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	h.b.SetNowFunc(func() time.Time { return now })
	h.b.RunOnLoop(func() { h.b.asyncPollInterval = time.Hour })

	childTranscript := agystore.TranscriptPath(agyDir, childID)
	if err := os.MkdirAll(filepath.Dir(childTranscript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childTranscript, []byte(
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T11:59:50Z","content":"go"}`+"\n"+
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T11:59:55Z","content":"DONE_1"}`+"\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}

	h.sendStdin(busUserText("u-1", "run"))
	p1 := h.waitACP("p1", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.sendACP(acpUpdateMsg(coordID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "sub-invoke-1", "name": "invoke_subagent",
		"kind": "other", "status": "in_progress",
		"rawInput": map[string]any{"TypeName": "research", "Role": "Worker One", "Prompt": "go"},
	}))
	h.sendACP(acpUpdateMsg(coordID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "sub-invoke-1", "name": "invoke_subagent",
		"status":  "completed",
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "Created the following subagent:\n{\"conversationId\":\"" + childID + "\"}"}}},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.waitOut("p1 result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })

	var activeAfterTurn1 int
	h.b.RunOnLoop(func() { activeAfterTurn1 = len(h.b.activeTasks) })
	if activeAfterTurn1 != 0 {
		t.Fatalf("第 1 轮结束且子代理已答完时 activeTasks 应清空，实际 %d", activeAfterTurn1)
	}

	now = now.Add(5 * time.Second)
	h.sendStdin(busUserText("u-2", "wake"))
	p2 := h.waitACP("p2", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1.ID)
	})
	h.sendACP(acpUpdateMsg(coordID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "call-send-1", "name": "send_message",
		"kind": "other", "status": "in_progress",
		"rawInput": map[string]any{"Recipient": childID, "Message": "continue"},
	}))
	h.sendACP(acpUpdateMsg(coordID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "call-send-1", "name": "send_message",
		"status":   "completed",
		"rawInput": map[string]any{"Recipient": childID, "Message": "continue"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var sawRevivedChanged, sawRevivedStarted bool
	h.waitOut("p2 result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		p := busEvPayload(ev)
		if busEvKind(ev) == bridgeproto.KindBackgroundTasksChanged && strings.Contains(line, childID) {
			sawRevivedChanged = true
		}
		if busEvKind(ev) == bridgeproto.KindTaskStarted && p["task_id"] == childID && p["tool_use_id"] == "sub-invoke-1" {
			sawRevivedStarted = true
		}
		return busEvKind(ev) == bridgeproto.KindTurnResult
	})
	if !sawRevivedChanged || !sawRevivedStarted {
		t.Fatalf("send_message 唤醒后应补发 background_tasks_changed 与沿用原 tool_use_id 的 task_started: changed=%v started=%v", sawRevivedChanged, sawRevivedStarted)
	}
	var activeAfterWake bool
	h.b.RunOnLoop(func() { activeAfterWake = h.b.activeTasks[childID] != nil })
	if !activeAfterWake {
		t.Fatalf("send_message 唤醒后在宽限窗口内应保持活跃跟踪")
	}

	oldErrAt := now.Add(-2 * time.Second)
	h.b.RunOnLoop(func() {
		h.b.applyPolledProgress(childID, agystore.SubagentProgress{
			Known: true, Stopped: agystore.SubagentFailed, Error: "old 429", ErrorAt: oldErrAt,
		})
	})
	h.b.RunOnLoop(func() { activeAfterWake = h.b.activeTasks[childID] != nil })
	if !activeAfterWake {
		t.Fatalf("宽限窗口内不应因旧报错立刻标 failed")
	}

	now = now.Add(subagentReviveGrace + time.Second)
	h.b.RunOnLoop(func() {
		h.b.applyPolledProgress(childID, agystore.SubagentProgress{
			Known: true, Stopped: agystore.SubagentFailed, Error: "old 429", ErrorAt: oldErrAt,
		})
		h.b.applyPolledProgress(childID, agystore.SubagentProgress{
			Known: true, Stopped: agystore.SubagentFailed, Error: "old 429", ErrorAt: oldErrAt,
		})
	})
	h.waitOut("revive grace expired failed", func(ev map[string]any) bool {
		p := busEvPayload(ev)
		return busEvKind(ev) == bridgeproto.KindTaskCompleted && p["task_id"] == childID && p["status"] == "failed"
	})
}

func TestReviveGraceProtectsSubagentStopped(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	b.SetNowFunc(func() time.Time { return now })
	b.activeTasks = map[string]*bgTask{
		stopTaskA: {id: stopTaskA, taskType: "local_agent", async: true, revivedAt: now},
		stopTaskB: {id: stopTaskB, taskType: "local_agent", async: true, revivedAt: now},
	}

	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentStopped, Summary: "stopped earlier"})
	b.applyPolledProgress(stopTaskB, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentKilled})
	if b.activeTasks[stopTaskA] == nil {
		t.Fatalf("宽限期内 SubagentStopped 不应被秒杀")
	}
	if b.activeTasks[stopTaskB] != nil {
		t.Fatalf("SubagentKilled 应跳过宽限立即结束")
	}

	now = now.Add(subagentReviveGrace + time.Second)
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentStopped, Summary: "still stopped"})
	if b.activeTasks[stopTaskA] != nil {
		t.Fatalf("宽限期过期后 SubagentStopped 应收口: %+v", b.activeTasks[stopTaskA])
	}
	got := taskNotifications(t, &out)
	if ev := got[stopTaskA]; ev == nil || ev["status"] != "stopped" {
		t.Fatalf("stopTaskA notification = %v, want stopped", ev)
	}
	if ev := got[stopTaskB]; ev == nil || ev["status"] != "stopped" {
		t.Fatalf("stopTaskB notification = %v, want stopped", ev)
	}
}

func TestReconcileActiveTasksAfterTurnErrorPreservesAsync(t *testing.T) {
	const (
		parentID     = "aaaaaaaa-0000-4000-8000-000000000071"
		runningID    = "c1c1c1c1-0000-4000-8000-000000000071"
		unwrittenID  = "c2c2c2c2-0000-4000-8000-000000000072"
		revivedID    = "c3c3c3c3-0000-4000-8000-000000000073"
		completedID  = "c4c4c4c4-0000-4000-8000-000000000074"
		syncFailedID = "c5c5c5c5-0000-4000-8000-000000000075"
	)
	agyDir := agystore.Dir(t.TempDir())
	now := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)

	writeSubagent := func(id, role string, lines ...string) {
		subDir := filepath.Join(agyDir, "brain", parentID, ".system_generated", "subagents")
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subDir, id+".json"), []byte(`{"conversationId":"`+id+`","subagentDescriptor":{"typeName":"self","role":"`+role+`"},"state":"SUBAGENT_STATE_ALIVE","spawnStepIndex":1}`), 0o644); err != nil {
			t.Fatal(err)
		}
		p := agystore.TranscriptPath(agyDir, id)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSubagent(runningID, "Running", `{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T12:59:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=work\n</SYSTEM_MESSAGE>"}`)
	writeSubagent(revivedID, "Revived", `{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T12:58:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=old\n</SYSTEM_MESSAGE>"}`)
	writeSubagent(completedID, "Completed",
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T12:58:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=do\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T12:59:30Z","content":"all done"}`,
	)
	msgDir := filepath.Join(agyDir, "brain", parentID, ".system_generated", "messages")
	if err := os.MkdirAll(msgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(msgDir, "notice.json"), []byte(`{"id":"notice","sender":"system","recipient":"`+parentID+`","timestamp":"2026-12-08T12:58:30Z","content":"[Notice] All your subagents and background tasks have been stopped."}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(agystore.TranscriptPath(agyDir, runningID), []byte(`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T12:59:50Z","content":"<SYSTEM_MESSAGE>\n[Message] content=work\n</SYSTEM_MESSAGE>"}`+"\n"), 0o644)

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = agyDir
	b.SetSessionID(parentID)
	b.SetNowFunc(func() time.Time { return now })
	b.activeTasks = map[string]*bgTask{
		runningID:    {id: runningID, taskType: "local_agent", async: true},
		unwrittenID:  {id: unwrittenID, taskType: "local_agent", async: true},
		revivedID:    {id: revivedID, taskType: "local_agent", async: true, revivedAt: now.Add(-2 * time.Second)},
		completedID:  {id: completedID, taskType: "local_agent", async: true},
		syncFailedID: {id: syncFailedID, taskType: "local_agent", async: false},
	}

	b.reconcileActiveTasksAfterTurn("", errors.New("parent turn failed"))

	if b.activeTasks[runningID] == nil || b.activeTasks[unwrittenID] == nil || b.activeTasks[revivedID] == nil {
		t.Fatalf("父 turnErr 时仍在运行/未落盘/宽限期异步任务不应被误杀: active=%+v", b.activeTasks)
	}
	if b.activeTasks[completedID] != nil || b.activeTasks[syncFailedID] != nil {
		t.Fatalf("已完成与同步未知任务应已收口: active=%+v", b.activeTasks)
	}
	got := taskNotifications(t, &out)
	if ev := got[completedID]; ev == nil || ev["status"] != "completed" || ev["summary"] != "all done" {
		t.Fatalf("completedID 应按自身终态 completed 收口: %v", ev)
	}
	if ev := got[syncFailedID]; ev == nil || ev["status"] != "failed" {
		t.Fatalf("同步任务在 turnErr 时应按 failed 收口: %v", ev)
	}

	var out2, acpOut2 bytes.Buffer
	b2 := newTestBridge(&out2, &acpOut2)
	b2.activeTasks = map[string]*bgTask{
		runningID: {id: runningID, taskType: "local_agent", async: true},
	}
	b2.reconcileActiveTasksAfterTurn("", errors.New("parent turn failed"))
	if len(b2.activeTasks) != 0 {
		t.Fatalf("无执行树且 turnErr!=nil 时应全部收口: %+v", b2.activeTasks)
	}
	if ev := taskNotifications(t, &out2)[runningID]; ev == nil || ev["status"] != "failed" {
		t.Fatalf("无执行树时 turnErr 应标 failed: %v", ev)
	}
}

func TestSettleSubagentCallFailedWithConversationIDNotAsync(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.curStream = b.newTurnStream()

	b.onToolUpdate(json.RawMessage(`{"toolCallId":"call_fail_sub","name":"invoke_subagent","kind":"other","status":"in_progress","rawInput":{"Role":"Probe","TypeName":"self","Prompt":"p"}}`))
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"call_fail_sub","name":"invoke_subagent","kind":"other","status":"failed","content":[{"type":"content","content":{"type":"text","text":"failed to launch {\"conversationId\":\"` + stopTaskA + `\"}"}}]}`))

	if b.activeTasks[stopTaskA] != nil {
		t.Fatalf("失败的 invoke_subagent 即使输出含 conversationId 也不得挂进异步跟踪: %+v", b.activeTasks[stopTaskA])
	}
	if ev := taskNotifications(t, &out)[stopTaskA]; ev == nil || ev["status"] != "failed" {
		t.Fatalf("失败的 invoke_subagent 应直接以 failed 收口: %v", ev)
	}
}

func TestPollAsyncTaskSurvivesRetryableAPIErrorsUntilDone(t *testing.T) {
	const (
		parentID = "aaaaaaaa-0000-4000-8000-000000000079"
		childID  = "c9c9c9c9-0000-4000-8000-000000000079"
	)
	agyDir := agystore.Dir(t.TempDir())
	base := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	now := base

	writeChild := func(lines ...string) {
		p := agystore.TranscriptPath(agyDir, childID)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, now, now)
	}
	writeChild(
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T14:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=run\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T14:00:05Z","error":"API error (attempt 1): transport error (Unavailable, HTTP 503): service unavailable"}`,
	)

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = agyDir
	b.SetSessionID(parentID)
	b.SetNowFunc(func() time.Time { return now })
	b.activeTasks = map[string]*bgTask{
		childID: {id: childID, taskType: "local_agent", async: true},
	}

	b.pollAsyncTasks()
	if b.activeTasks[childID] == nil || len(taskNotifications(t, &out)) != 0 {
		t.Fatalf("attempt 1 退避重试不应终止后台任务")
	}

	now = base.Add(90 * time.Second)
	writeChild(
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T14:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=run\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T14:00:05Z","error":"API error (attempt 1): transport error (Unavailable, HTTP 503): service unavailable"}`,
		`{"step_index":2,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T14:01:25Z","error":"API error (attempt 2): transport error (Unavailable, HTTP 503): service unavailable"}`,
		`{"step_index":3,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T14:01:28Z","content":"reminder"}`,
	)
	b.pollAsyncTasks()
	b.pollAsyncTasks()
	if b.activeTasks[childID] == nil || len(taskNotifications(t, &out)) != 0 {
		t.Fatalf("attempt 2 + SYSTEM_SDK 超过 60s 仍不应误杀后台任务")
	}

	now = base.Add(150 * time.Second)
	writeChild(
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T14:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=run\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T14:00:05Z","error":"API error (attempt 1): transport error (Unavailable, HTTP 503): service unavailable"}`,
		`{"step_index":2,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T14:01:25Z","error":"API error (attempt 2): transport error (Unavailable, HTTP 503): service unavailable"}`,
		`{"step_index":3,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T14:01:28Z","content":"reminder"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T14:02:20Z","content":"Retry succeeded."}`,
	)
	b.pollAsyncTasks()
	b.pollAsyncTasks()
	if ev := taskNotifications(t, &out)[childID]; ev == nil || ev["status"] != "completed" || ev["summary"] != "Retry succeeded." {
		t.Fatalf("重试恢复后应以 completed 收口: %v", ev)
	}
}

func TestSubagentToolResultIncludesImages(t *testing.T) {
	var out, acp bytes.Buffer
	b := newTestBridge(&out, &acp)
	const child = "11111111-1111-4111-8111-111111111111"
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + child + `:call","kind":"read","status":"completed","name":"read_file","rawInput":{"Path":"file.png"},"content":[{"type":"content","content":{"type":"text","text":"done"}},{"type":"content","content":{"type":"image","mimeType":"image/png","data":"iVBORw0KGgo="}}]}`))
	events := decodeLines(t, &out)
	if len(events) != 2 || events[1]["parent_agent_id"] != child || busEvKind(events[1]) != bridgeproto.KindToolResult {
		t.Fatalf("子代理结果归属错误：%v", events)
	}
	body, _ := json.Marshal(events[1]["payload"])
	if !bytes.Contains(body, []byte("iVBORw0KGgo=")) || !bytes.Contains(body, []byte("done")) {
		t.Fatalf("缺少图片或文字：%s", body)
	}
}
