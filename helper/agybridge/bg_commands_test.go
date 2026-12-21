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
	"github.com/dzshzx/Zeta/helper/host"
)

func TestBackgroundRunCommandLifecycleAndManageTaskKill(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	ts := b.newTurnStream()
	b.curStream = ts

	b.onToolUpdate(json.RawMessage(`{"toolCallId":"cmd-bg-1","name":"run_command","status":"in_progress","kind":"execute","rawInput":{"CommandLine":"go test ./...","toolSummary":"Run full tests"}}`))
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"cmd-bg-1","name":"run_command","status":"completed","kind":"execute","rawOutput":{"output":"Tool is running as a background task with task id: 11111111-2222-3333-4444-555555555555/task-9\nTask logs are available at: file:///tmp/task-9.log"}}`))

	lines := decodeLines(t, &out)
	out.Reset()
	var sawChanged, sawStarted bool
	for _, ev := range lines {
		p := busEvPayload(ev)
		switch busEvKind(ev) {
		case bridgeproto.KindBackgroundTasksChanged:
			list, _ := p["tasks"].([]any)
			if len(list) == 1 {
				item, _ := list[0].(map[string]any)
				if item["task_id"] == "11111111-2222-3333-4444-555555555555/task-9" &&
					item["task_type"] == "local_bash" &&
					item["description"] == "Run full tests" {
					sawChanged = true
				}
			}
		case bridgeproto.KindTaskStarted:
			if p["task_id"] == "11111111-2222-3333-4444-555555555555/task-9" &&
				p["tool_use_id"] == "cmd-bg-1" &&
				p["task_type"] == "local_bash" &&
				p["is_backgrounded"] == true &&
				p["description"] == "Run full tests" {
				sawStarted = true
			}
		}
	}
	if !sawChanged || !sawStarted {
		t.Fatalf("expected local_bash background_tasks_changed & task_started, got changed=%v started=%v lines=%v", sawChanged, sawStarted, lines)
	}

	b.onToolUpdate(json.RawMessage(`{"toolCallId":"kill-1","name":"manage_task","status":"completed","rawInput":{"Action":"kill","TaskId":"11111111-2222-3333-4444-555555555555/task-9"},"rawOutput":{"output":"Killed"}}`))
	lines = decodeLines(t, &out)
	var sawNotif, sawEmpty bool
	for _, ev := range lines {
		p := busEvPayload(ev)
		switch busEvKind(ev) {
		case bridgeproto.KindTaskCompleted:
			if p["task_id"] == "11111111-2222-3333-4444-555555555555/task-9" && p["status"] == "stopped" {
				sawNotif = true
			}
		case bridgeproto.KindBackgroundTasksChanged:
			list, _ := p["tasks"].([]any)
			if len(list) == 0 {
				sawEmpty = true
			}
		}
	}
	if !sawNotif || !sawEmpty {
		t.Fatalf("expected stopped task_notification & empty background_tasks_changed, got notif=%v empty=%v lines=%v", sawNotif, sawEmpty, lines)
	}
}

func TestInspectParentBgCommandsFromTranscript(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "11111111-2222-3333-4444-555555555555"
	tp := agystore.TranscriptPath(agyDir, parentID)
	if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"step_index":10,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] sender=` + parentID + `/task-1 content=Task id \"` + parentID + `/task-1\" finished with result:\nCommand exited with code 0.\nok"}`,
		`{"step_index":11,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] sender=` + parentID + `/task-2 content=Task id \"` + parentID + `/task-2\" finished with result:\nCommand exited with code 1.\nboom"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(tp, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got := agystore.ParentBgCommandEnds(agyDir, parentID, []string{
		parentID + "/task-1",
		parentID + "/task-2",
		parentID + "/task-3",
	})
	if st := got[parentID+"/task-1"]; st != "completed" {
		t.Fatalf("task-1 outcome = %q, want completed", st)
	}
	if st := got[parentID+"/task-2"]; st != "failed" {
		t.Fatalf("task-2 outcome = %q, want failed", st)
	}
	if st := got[parentID+"/task-3"]; st != "" {
		t.Fatalf("task-3 should still be running, got %q", st)
	}
}

func TestBackgroundRunWorkflowLifecycleAndCompletion(t *testing.T) {
	agyDir := t.TempDir()
	parentID := "11111111-2222-3333-4444-555555555556"
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = agyDir
	b.SetSessionID(parentID)
	ts := b.newTurnStream()
	b.curStream = ts

	// 1) run_workflow 转后台后登记为可读后台任务并取 Description 作为标题
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"wf-bg-1","name":"run_workflow","status":"in_progress","kind":"other","rawInput":{"ScriptPath":"/w/audit.py","Description":"Parallel module audit"}}`))
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"wf-bg-1","name":"run_workflow","status":"completed","kind":"other","rawOutput":{"output":"Tool is running as a background task with task id: ` + parentID + `/task-7\nTask logs are available at: file:///tmp/task-7.log"}}`))

	lines := decodeLines(t, &out)
	out.Reset()
	var sawStarted bool
	for _, ev := range lines {
		p := busEvPayload(ev)
		if busEvKind(ev) == bridgeproto.KindTaskStarted &&
			p["task_id"] == parentID+"/task-7" &&
			p["tool_use_id"] == "wf-bg-1" &&
			p["task_type"] == "local_bash" &&
			p["is_backgrounded"] == true &&
			p["description"] == "Parallel module audit" {
			sawStarted = true
		}
	}
	if !sawStarted {
		t.Fatalf("run_workflow 转后台未发出 task_started：lines=%v", lines)
	}

	// 2) manage_task(status) 对 run_workflow 的 Status: DONE（不含退出码）应正确收尾
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"st-1","name":"manage_task","status":"completed","rawInput":{"Action":"status","TaskId":"` + parentID + `/task-7"},"rawOutput":{"output":"Task: ` + parentID + `/task-7\nStatus: DONE\nLogs: ok"}}`))
	lines = decodeLines(t, &out)
	var sawDone bool
	for _, ev := range lines {
		p := busEvPayload(ev)
		if busEvKind(ev) == bridgeproto.KindTaskCompleted && p["task_id"] == parentID+"/task-7" && p["status"] == "completed" {
			sawDone = true
		}
	}
	if !sawDone {
		t.Fatalf("run_workflow manage_task(status=DONE) 未发 completed 通知：lines=%v", lines)
	}

	// 3) ParentBgCommandEnds 对无退出码的 run_workflow SYSTEM_MESSAGE 完成与报错通知均能识别
	tp := agystore.TranscriptPath(agyDir, parentID)
	if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_workflow","args":{"Description":"\"wf ok\""}},{"name":"run_workflow","args":{"Description":"\"wf err\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Tool is running as a background task with task id: ` + parentID + `/task-8"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Tool is running as a background task with task id: ` + parentID + `/task-9"}`,
		`{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] sender=` + parentID + `/task-8 content=Task id \"` + parentID + `/task-8\" finished with result:\nLogs:\nall good\nOutput:\ndone"}`,
		`{"step_index":5,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] sender=` + parentID + `/task-9 content=Task id \"` + parentID + `/task-9\" finished with result:\nWorkflow failed: boom"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(tp, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got := agystore.ParentBgCommandEnds(agyDir, parentID, []string{parentID + "/task-8", parentID + "/task-9"})
	if got[parentID+"/task-8"] != "completed" || got[parentID+"/task-9"] != "failed" {
		t.Fatalf("run_workflow 终态识别错误：%v", got)
	}
}

func TestBgCommandParsingAndTranscriptEdgeCases(t *testing.T) {
	t.Run("exit_status_strict_code_and_stdout", func(t *testing.T) {
		if st := agystore.BgCommandExitStatus("Command exited with code 01.\n"); st != "failed" {
			t.Fatalf("code 01 = %q, want failed", st)
		}
		if st := agystore.BgCommandExitStatus("Command exited with code 1.\nCommand output:\nCommand exited with code 0.\n"); st != "failed" {
			t.Fatalf("code 1 with stdout code 0 = %q, want failed", st)
		}
		if st := agystore.BgCommandExitStatus("Duration: 5s\nCommand exited with code 0.\nCommand output:\nCommand exited with code 2.\n"); st != "completed" {
			t.Fatalf("code 0 with stdout code 2 = %q, want completed", st)
		}
	})

	t.Run("parse_bg_id_header_vs_stdout", func(t *testing.T) {
		receipt := "Created At: 2026-12-09T10:00:00Z\nTool is running as a background task with task id: 11111111-2222-3333-4444-555555555555/task-7\n"
		if got := agystore.ParseBgCommandID(receipt); got != "11111111-2222-3333-4444-555555555555/task-7" {
			t.Fatalf("receipt id = %q", got)
		}
		fakeStdout := "Created At: 2026-12-09T10:00:00Z\nCommand exited with code 0.\n\nCommand output:\nTool is running as a background task with task id: fake/task-99\n"
		if got := agystore.ParseBgCommandID(fakeStdout); got != "" {
			t.Fatalf("stdout false positive = %q, want empty", got)
		}
	})

	t.Run("multi_notice_anchor_stop_all_and_reuse", func(t *testing.T) {
		agyDir := t.TempDir()
		parentID := "11111111-2222-3333-4444-555555555555"
		tp := agystore.TranscriptPath(agyDir, parentID)
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			t.Fatal(err)
		}
		t1 := parentID + "/task-1"
		t2 := parentID + "/task-2"
		t3 := parentID + "/task-3"
		t4 := parentID + "/task-4"
		lines := []string{
			`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-09T10:00:00Z\nTool is running as a background task with task id: ` + t1 + `"}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-09T10:00:01Z\nTool is running as a background task with task id: ` + t2 + `"}`,
			`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-09T10:00:02Z\nTool is running as a background task with task id: ` + t3 + `"}`,
			`{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] timestamp=2026-12-09T10:00:03Z sender=sub-1 content=Quoted: Task id \"` + t4 + `\" finished with result:\nCommand exited with code 1."}`,
			// 单条 SYSTEM_MESSAGE 里包含两条系统完成通知，应分别按各自退出码判定
			`{"step_index":5,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] timestamp=2026-12-09T10:00:04Z sender=` + t1 + ` content=Task id \"` + t1 + `\" finished with result:\nCommand exited with code 1.\n[Message] timestamp=2026-12-09T10:00:05Z sender=` + t2 + ` content=Task id \"` + t2 + `\" finished with result:\nCommand exited with code 0."}`,
			`{"step_index":6,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Notice] All your subagents and background tasks have been stopped"}`,
			`{"step_index":7,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-09T10:00:10Z\nTool is running as a background task with task id: ` + t1 + `"}`,
		}
		if err := os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := agystore.ParentBgCommandEnds(agyDir, parentID, []string{t1, t2, t3, t4})
		if got[t1] != "" {
			t.Fatalf("reused t1 should be running again, got %q", got[t1])
		}
		if got[t2] != "completed" {
			t.Fatalf("t2 = %q, want completed", got[t2])
		}
		if got[t3] != "stopped" {
			t.Fatalf("t3 = %q, want stopped", got[t3])
		}
		if got[t4] != "" {
			t.Fatalf("quoted t4 should not end, got %q", got[t4])
		}
	})
}

func TestManageTaskStatusInferSubagentIsolationAndClear(t *testing.T) {
	if st, done := agystore.ParseManageTaskStatus("Status: RUNNING\nOutput:\nStatus: DONE\n", false); done || st != "" {
		t.Fatalf("RUNNING header with stdout DONE = (%q, %v), want empty/false", st, done)
	}
	if st, done := agystore.ParseManageTaskStatus("Status: RUNNING\nLog output:\nStatus: DONE\n", true); done || st != "" {
		t.Fatalf("RUNNING header with log output DONE = (%q, %v), want empty/false", st, done)
	}
	if st, done := agystore.ParseManageTaskStatus("Status: DONE\nCommand exited with code 2.\n", false); !done || st != "failed" {
		t.Fatalf("DONE with code 2 = (%q, %v), want failed/true", st, done)
	}
	if st, done := agystore.ParseManageTaskStatus("Status: DONE\nLog: file:///tmp/task.log", false); done || st != "" {
		t.Fatalf("缺退出码不应判成功: %q", st)
	}
	if st, done := agystore.ParseManageTaskStatus("Status: DONE\nLog: file:///tmp/task.log", true); !done || st != "completed" {
		t.Fatalf("workflow DONE 应判成功: (%q, %v)", st, done)
	}
	if got := inferFromInputKeysFor(map[string]any{"Action": "kill", "TaskId": "s/task-1"}, "other", "", ""); got != "manage_task" {
		t.Fatalf("infer manage_task = %q", got)
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	bashID := "11111111-2222-3333-4444-555555555555/task-1"
	agentID := "22222222-2222-4222-8222-222222222222"
	b.activeTasks = map[string]*bgTask{
		bashID: {id: bashID, taskType: "local_bash", async: true},
	}
	if got := b.findActiveTaskIDForSubagent("33333333-3333-4333-8333-333333333333"); got != "" {
		t.Fatalf("subagent bound to local_bash: %q", got)
	}

	b.activeTasks[agentID] = &bgTask{id: agentID, taskType: "local_agent", async: true}
	b.stopAllSubagentTasks()
	if b.activeTasks[agentID] != nil || b.activeTasks[bashID] == nil {
		t.Fatalf("stopAllSubagentTasks should only stop local_agent, active=%v", b.activeTasks)
	}

	b.stopAllActiveTasks()
	if len(b.activeTasks) != 0 {
		t.Fatalf("stopAllActiveTasks (/clear) should stop local_bash too, active=%v", b.activeTasks)
	}
}

func TestReconcileLocalBashWithoutAgyDirAndLogTail(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	bashID := "11111111-2222-3333-4444-555555555555/task-5"
	b.activeTasks = map[string]*bgTask{
		bashID: {id: bashID, taskType: "local_bash", async: true},
	}
	b.reconcileActiveTasksAfterTurn("error", errors.New("boom"))
	if b.activeTasks[bashID] != nil {
		t.Fatalf("local_bash should finish when agyDir is empty and turn failed")
	}

	agyDir := t.TempDir()
	if _, ok := agystore.BgCommandLogPath(agyDir, "11111111-2222-3333-4444-555555555555/../secret"); ok {
		t.Fatal("path traversal task id should be rejected")
	}
	logPath, ok := agystore.BgCommandLogPath(agyDir, bashID)
	if !ok {
		t.Fatal("valid task id rejected")
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("前导日志中文测试输出"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, total, truncated, err := agystore.ReadBgCommandLogTail(agyDir, bashID, 10)
	if err != nil || !truncated || total != len("前导日志中文测试输出") || !strings.HasSuffix("前导日志中文测试输出", text) || text == "" {
		t.Fatalf("ReadBgCommandLogTail = (%q, %d, %v, %v)", text, total, truncated, err)
	}

	out.Reset()
	b.agyDir = agyDir
	b.controlGetTaskOutput("req-log", bashID)
	pendingID := "11111111-2222-3333-4444-555555555555/task-6"
	b.activeTasks = map[string]*bgTask{pendingID: {id: pendingID, taskType: "local_bash", async: true}}
	b.controlGetTaskOutput("req-pending", pendingID)
	b.controlGetTaskOutput("req-missing", "11111111-2222-3333-4444-555555555555/task-99")
	resps := decodeLines(t, &out)
	if len(resps) != 3 {
		t.Fatalf("control responses = %d, want 3: %v", len(resps), resps)
	}
	r0 := busEvPayload(resps[0])
	r0Body, _ := r0["result"].(map[string]any)
	if r0["ok"] != true || r0Body["output"] != "前导日志中文测试输出" {
		t.Fatalf("req-log = %v", resps[0])
	}
	r1 := busEvPayload(resps[1])
	r1Body, _ := r1["result"].(map[string]any)
	if r1["ok"] != true || r1Body["output"] != "" {
		t.Fatalf("req-pending = %v", resps[1])
	}
	r2 := busEvPayload(resps[2])
	if ok, _ := r2["ok"].(bool); ok {
		t.Fatalf("req-missing = %v, want error", resps[2])
	}
}

func TestFinishedBackgroundTaskMayReuseID(t *testing.T) {
	for _, disk := range []bool{false, true} {
		var out, acp bytes.Buffer
		b := newTestBridge(&out, &acp)
		b.agyDir = t.TempDir()
		b.curStream = b.newTurnStream()
		sid := b.SessionID()
		id := sid + "/task-1"
		receipt := "Tool is running as a background task with task id: " + id
		send := func(call string) {
			b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + call + `","name":"run_command","status":"completed","rawOutput":{"output":"` + receipt + `"}}`))
		}
		send("first")
		b.finishActiveTask(id, "completed", "")
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"second","name":"run_command","status":"in_progress","rawInput":{"CommandLine":"sleep 2"}}`))
		if disk {
			path := agystore.TranscriptPath(b.agyDir, sid)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			body := `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","tool_calls":[{"id":"second","name":"run_command","args":{"CommandLine":"sleep 2"}}]}
{"step_index":4,"source":"MODEL","type":"GENERIC","tool_call_id":"second","content":"` + receipt + `"}
`
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			b.discoverBackgroundCommands()
		} else {
			send("second")
		}
		if b.activeTasks[id] == nil || b.curStream.tools["second"].backgroundID != id {
			t.Errorf("未登记明确复用已结束任务编号的第二次调用，磁盘回执 %v", disk)
		}
	}
}

func TestRepeatedBackgroundCommandDoesNotClaimPreviousReceipt(t *testing.T) {
	for _, finished := range []bool{false, true} {
		var out, acp bytes.Buffer
		b := newTestBridge(&out, &acp)
		b.agyDir = t.TempDir()
		b.curStream = b.newTurnStream()
		sid := b.SessionID()
		first, second := sid+"/task-1", sid+"/task-2"
		path := agystore.TranscriptPath(b.agyDir, sid)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		log := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"sleep 2\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: ` + first + `"}
`
		if err := os.WriteFile(path, []byte(log), 0600); err != nil {
			t.Fatal(err)
		}
		start := func(call string) {
			b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + call + `","name":"run_command","status":"in_progress","rawInput":{"CommandLine":"sleep 2"}}`))
		}
		finish := func(call, task string) {
			b.onToolUpdate(json.RawMessage(`{"toolCallId":"` + call + `","name":"run_command","status":"completed","rawOutput":{"output":"Tool is running as a background task with task id: ` + task + `"}}`))
		}
		start("cmd1")
		finish("cmd1", first)
		if finished {
			b.finishActiveTask(first, "completed", "")
		}
		start("cmd2")
		b.discoverBackgroundCommands()
		if tr := b.curStream.tools["cmd2"]; tr.backgroundID != "" || (finished && b.activeTasks[first] != nil) {
			t.Fatal("旧回执被同参数的新命令认领")
		}
		finish("cmd2", second)
		if b.activeTasks[second] == nil || b.curStream.tools["cmd2"].backgroundID != second {
			t.Fatal("新命令的实时回执丢失")
		}
	}
}

func TestManageTaskCompletionOrder(t *testing.T) {
	for _, tc := range []struct{ name, receipt, code, want string }{
		{"natural", "Skipped killing", "0", "completed"},
		{"failed", "Task \"ID\" is not running (status: DONE); nothing to kill.", "7", "failed"},
		{"empty", "", "7", "failed"},
		{"cancelled", "Task \"ID\" cancelled.", "", "stopped"},
	} {
		for _, diskFirst := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				var out, acp bytes.Buffer
				b := newTestBridge(&out, &acp)
				b.agyDir = t.TempDir()
				b.curStream = b.newTurnStream()
				sid := b.SessionID()
				id := sid + "/task-2"
				path := agystore.TranscriptPath(b.agyDir, sid)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				lines := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"sleep 2\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: ` + id + `"}
`
				writeLog := func() {
					t.Helper()
					if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				writeLog()
				b.onToolUpdate(json.RawMessage(`{"toolCallId":"cmd","name":"run_command","status":"in_progress","rawInput":{"CommandLine":"sleep 2"}}`))
				b.pollAsyncTasks()
				if b.activeTasks[id] == nil {
					t.Fatal("未从记录发现后台任务")
				}
				receipt := strings.ReplaceAll(tc.receipt, "ID", id)
				if tc.code != "" {
					lines += `{"step_index":3,"source":"SYSTEM","type":"SYSTEM_MESSAGE","content":"[Message] sender=` + id + ` content=Task id \"` + id + `\" finished with result:\nCommand exited with code ` + tc.code + `."}` + "\n"
				} else {
					lines += `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","tool_calls":[{"name":"manage_task","args":{"Action":"kill","TaskId":"` + id + `"}}]}
{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: now\nTask \"` + id + `\" cancelled."}
`
				}
				if diskFirst {
					writeLog()
					b.pollAsyncTasks()
				}
				tr := &trackedTool{name: "manage_task", rawInput: json.RawMessage(`{"Action":"kill","TaskId":"` + id + `"}`)}
				b.applyManageTaskUpdate(tr, receipt)
				if !diskFirst && tc.code != "" && b.activeTasks[id] == nil {
					t.Fatal("跳过停止不应提前发通知")
				}
				writeLog()
				b.pollAsyncTasks()
				b.applyManageTaskUpdate(tr, receipt)
				b.pollAsyncTasks()
				n := 0
				for _, e := range decodeLines(t, &out) {
					if busEvKind(e) == bridgeproto.KindTaskCompleted {
						n++
						if busEvPayload(e)["status"] != tc.want {
							t.Fatalf("终态 %v，期望 %s", e, tc.want)
						}
					}
				}
				if n != 1 {
					t.Fatalf("收到 %d 次通知", n)
				}
			})
		}
	}
}

func TestBackgroundCommandDiscoveredOnTurnEndAndAfterCurStreamCleared(t *testing.T) {
	t.Run("sync_discover_before_turn_result_keeps_tracker_active", func(t *testing.T) {
		const sid = "11111111-2222-4333-8444-555555555551"
		h := startInProcBridge(t, sid)
		agyDir := t.TempDir()
		h.b.RunOnLoop(func() {
			h.b.agyDir = agyDir
			h.b.asyncPollInterval = time.Hour // 阻止定时轮询抢跑，专测回合收尾前同步发现
		})

		h.sendStdin(busUserText("u-bg", "run long task"))
		req := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
		h.waitOut("init", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindSessionInit })

		h.sendACP(acpUpdateMsg(sid, map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "cmd-fast-turn",
			"name":          "run_command",
			"status":        "in_progress",
			"kind":          "execute",
			"rawInput":      map[string]any{"CommandLine": "sleep 300", "WaitMsBeforeAsync": 500, "toolSummary": "Long background job"},
		}))
		h.waitOut("tool_call", func(ev map[string]any) bool {
			return busEvKind(ev) == bridgeproto.KindToolCall && busEvPayload(ev)["tool_call_id"] == "cmd-fast-turn"
		})

		taskID := sid + "/task-42"
		tp := agystore.TranscriptPath(agyDir, sid)
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			t.Fatal(err)
		}
		transcriptBody := strings.Join([]string{
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"sleep 300\"","WaitMsBeforeAsync":"500","toolSummary":"\"Long background job\""}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Created At: 2026-12-20T20:00:00+08:00\nTool is running as a background task with task id: ` + taskID + `\nTask Description: sleep 300"}`,
		}, "\n") + "\n"
		if err := os.WriteFile(tp, []byte(transcriptBody), 0o644); err != nil {
			t.Fatal(err)
		}

		// 在轮询 tick 触发前直接结束主轮：必须在 turn_result 之前发出 background_tasks_changed
		h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"stopReason": "end_turn"}})
		var sawTasksBeforeResult, sawResult bool
		tracker := host.NewTracker(sid)
		h.waitOut("turn_result", func(ev map[string]any) bool {
			raw, _ := json.Marshal(ev)
			tracker.Observe(raw)
			switch busEvKind(ev) {
			case bridgeproto.KindBackgroundTasksChanged:
				if list, _ := busEvPayload(ev)["tasks"].([]any); len(list) == 1 && !sawResult {
					sawTasksBeforeResult = true
				}
			case bridgeproto.KindTurnResult:
				sawResult = true
				return true
			}
			return false
		})
		if !sawTasksBeforeResult {
			t.Fatal("回合结束前未同步发现后台命令并在 turn_result 之前上报 background_tasks_changed")
		}
		if !tracker.Active() {
			t.Fatal("有后台命令运行且主轮结束后，host.Tracker.Active() 应保持为 true")
		}
	})

	t.Run("unresolved_command_survives_curStream_clear", func(t *testing.T) {
		var out, acp bytes.Buffer
		b := newTestBridge(&out, &acp)
		b.agyDir = t.TempDir()
		sid := b.SessionID()
		ts := b.newTurnStream()
		b.curStream = ts

		b.onToolUpdate(json.RawMessage(`{"toolCallId":"cmd-late","name":"run_command","status":"in_progress","kind":"execute","rawInput":{"CommandLine":"sleep 600"}}`))
		b.deferPendingCommandsLocked(ts)
		b.curStream = nil

		// 磁盘尚未写入时先轮询一次，不应丢失 pending 记录
		b.discoverBackgroundCommands()
		if len(b.unresolvedCommands) != 1 {
			t.Fatalf("磁盘滞后时 unresolvedCommands = %d, want 1", len(b.unresolvedCommands))
		}

		taskID := sid + "/task-99"
		tp := agystore.TranscriptPath(b.agyDir, sid)
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			t.Fatal(err)
		}
		log := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"sleep 600\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: ` + taskID + `"}
`
		if err := os.WriteFile(tp, []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}
		b.discoverBackgroundCommands()
		if b.activeTasks[taskID] == nil {
			t.Fatalf("curStream 清空后延迟落盘的后台命令未被发现：active=%v", b.activeTasks)
		}
		if len(b.unresolvedCommands) != 0 {
			t.Fatalf("发现后应移出 unresolvedCommands：got %d", len(b.unresolvedCommands))
		}
	})
}

func TestScheduleBackgroundTaskAndClaimSwarmOutputs(t *testing.T) {
	t.Run("schedule_timer_and_cron_lifecycle", func(t *testing.T) {
		agyDir := t.TempDir()
		var out, acp bytes.Buffer
		b := newTestBridge(&out, &acp)
		b.agyDir = agyDir
		sid := b.SessionID()
		b.curStream = b.newTurnStream()

		timerID := sid + "/task-10"
		cronID := sid + "/task-11"
		tp := agystore.TranscriptPath(agyDir, sid)
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"schedule","args":{"DurationSeconds":"45","Prompt":"\"check logs\""}},{"name":"schedule","args":{"CronExpression":"\"*/3 * * * *\"","Prompt":"\"monitor tick\""}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Created At: 2026-12-20T20:00:00+08:00\nTool is running as a background task with task id: ` + timerID + `\nTask Description: Timer: 45s, Prompt: check logs"}`,
			`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Created At: 2026-12-20T20:00:01+08:00\nTool is running as a background task with task id: ` + cronID + `\nTask Description: Cron: */3 * * * *, Prompt: monitor tick"}`,
		}
		if err := os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		b.onToolUpdate(json.RawMessage(`{"toolCallId":"sched-timer","name":"schedule","status":"in_progress","rawInput":{"DurationSeconds":45,"Prompt":"check logs"}}`))
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"sched-cron","name":"schedule","status":"in_progress","rawInput":{"CronExpression":"*/3 * * * *","Prompt":"monitor tick"}}`))
		b.discoverBackgroundCommands()
		if b.activeTasks[timerID] == nil || b.activeTasks[cronID] == nil {
			t.Fatalf("schedule 未登记为后台任务：active=%v", b.activeTasks)
		}

		// 一次性 timer 触发后应结束；周期 cron 触发一次不应结束
		lines = append(lines,
			`{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] timestamp=2026-12-20T12:00:45Z sender=`+timerID+` priority=MESSAGE_PRIORITY_HIGH content=check logs"}`,
			`{"step_index":5,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"[Message] timestamp=2026-12-20T12:03:00Z sender=`+cronID+` priority=MESSAGE_PRIORITY_HIGH content=monitor tick"}`,
		)
		if err := os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		b.pollAsyncTasks()
		if b.activeTasks[timerID] != nil {
			t.Fatal("一次性 schedule 触发后应从 activeTasks 结束")
		}
		if b.activeTasks[cronID] == nil {
			t.Fatal("周期性 schedule 触发一次后仍应保持运行")
		}

		// 周期性 cron 收到普通 completed（不含退出码或取消）不应被误标完成
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"sched-cron","name":"schedule","status":"completed","rawOutput":{"output":"Scheduled"}}`))
		if b.activeTasks[cronID] == nil {
			t.Fatal("周期性 schedule 收到普通 completed 时仍应保持运行")
		}

		// 取消 cron 后应结束
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"kill-cron","name":"manage_task","status":"completed","rawInput":{"Action":"kill","TaskId":"` + cronID + `"},"rawOutput":{"output":"Task \"` + cronID + `\" cancelled."}}`))
		if b.activeTasks[cronID] != nil {
			t.Fatal("manage_task(kill) 后 cron 应从 activeTasks 结束")
		}

		// cancelled 工具调用即使输出含回执文本也不应登记后台任务
		cancelledID := sid + "/task-12"
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"cmd-cancel","name":"run_command","status":"cancelled","rawOutput":{"output":"Tool is running as a background task with task id: ` + cancelledID + `"}}`))
		if b.activeTasks[cancelledID] != nil {
			t.Fatal("cancelled 调用不应登记为运行中后台任务")
		}
	})

	t.Run("oneshot_timer_acp_completed_and_digit_leading_uuid_manage_task", func(t *testing.T) {
		const sid = "0d7c230e-0283-44cb-966b-f59b29d08afe"
		agyDir := t.TempDir()
		var out, acp bytes.Buffer
		b := newTestBridge(&out, &acp)
		b.agyDir = agyDir
		b.SetSessionID(sid)
		b.curStream = b.newTurnStream()

		timerACP := sid + "/task-354"
		timerStatus := sid + "/task-438"
		timerKill := sid + "/task-549"
		tp := agystore.TranscriptPath(agyDir, sid)
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			t.Fatal(err)
		}
		lines := []string{
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[` +
				`{"name":"schedule","args":{"DurationSeconds":"300","Prompt":"\"wait 302\"","TimerCondition":"\"` + sid + `/task-302\""}},` +
				`{"name":"schedule","args":{"DurationSeconds":"300","Prompt":"\"wait 361\"","TimerCondition":"\"` + sid + `/task-361\""}},` +
				`{"name":"schedule","args":{"DurationSeconds":"480","Prompt":"\"watchdog\"","TimerCondition":"\"never\""}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: ` + timerACP + `\nTask Description: Timer: 5m"}`,
			`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: ` + timerStatus + `\nTask Description: Timer: 5m"}`,
			`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: ` + timerKill + `\nTask Description: Timer: 8m"}`,
		}
		if err := os.WriteFile(tp, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		b.onToolUpdate(json.RawMessage(`{"toolCallId":"s-acp","name":"schedule","status":"in_progress","rawInput":{"DurationSeconds":300,"Prompt":"wait 302","TimerCondition":"` + sid + `/task-302"}}`))
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"s-st","name":"schedule","status":"in_progress","rawInput":{"DurationSeconds":300,"Prompt":"wait 361","TimerCondition":"` + sid + `/task-361"}}`))
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"s-kill","name":"schedule","status":"in_progress","rawInput":{"DurationSeconds":480,"Prompt":"watchdog","TimerCondition":"never"}}`))
		b.discoverBackgroundCommands()
		if b.activeTasks[timerACP] == nil || b.activeTasks[timerStatus] == nil || b.activeTasks[timerKill] == nil {
			t.Fatalf("三个一次性定时器应全部登记：active=%v", b.activeTasks)
		}

		// 1) TimerCondition 提前取消时 ACP 推空输出 completed，应立刻收尾
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"s-acp","name":"schedule","status":"completed"}`))
		if b.activeTasks[timerACP] != nil {
			t.Fatal("一次性 schedule 收到空输出 completed 后应立刻从 activeTasks 结束")
		}

		// 2) 数字开头 UUID（0d7c...）调用 manage_task(status=DONE) 应立刻收尾，不被 DecodeToolArgs 截成 json.Number(0)
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"mt-st","name":"manage_task","status":"completed","rawInput":{"Action":"status","TaskId":"` + timerStatus + `"},"rawOutput":{"output":"Created At: now\nTask: ` + timerStatus + `\nStatus: DONE\nLog: file:///tmp/t.log"}}`))
		if b.activeTasks[timerStatus] != nil {
			t.Fatal("数字开头 UUID 的 manage_task(status=DONE) 应立刻结束定时器")
		}

		// 3) 数字开头 UUID 调用 manage_task(kill) 应立刻以 stopped 收尾，后续 schedule completed 不重复发通知
		out.Reset()
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"mt-kill","name":"manage_task","status":"completed","rawInput":{"Action":"kill","TaskId":"` + timerKill + `"},"rawOutput":{"output":"Created At: now\nTask \"` + timerKill + `\" cancelled."}}`))
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"s-kill","name":"schedule","status":"completed"}`))
		if b.activeTasks[timerKill] != nil {
			t.Fatal("数字开头 UUID 的 manage_task(kill) 应立刻结束定时器")
		}
		var killNotifs int
		for _, ev := range decodeLines(t, &out) {
			if busEvKind(ev) == bridgeproto.KindTaskCompleted && busEvPayload(ev)["task_id"] == timerKill {
				killNotifs++
				if busEvPayload(ev)["status"] != "stopped" {
					t.Fatalf("kill 后终态 = %v, want stopped", busEvPayload(ev)["status"])
				}
			}
		}
		if killNotifs != 1 {
			t.Fatalf("kill + schedule completed 应只发 1 次 stopped 通知，实际 %d", killNotifs)
		}
	})

	t.Run("claim_swarm_outputs_registers_background_task", func(t *testing.T) {
		agyDir := t.TempDir()
		var out, acp bytes.Buffer
		b := newTestBridge(&out, &acp)
		b.agyDir = agyDir
		sid := b.SessionID()
		b.curStream = b.newTurnStream()

		// ACP 先发送 completed 且无输出，记录随后才落盘
		b.onToolUpdate(json.RawMessage(`{"toolCallId":"wf-empty","name":"run_workflow","status":"completed","rawInput":{"ScriptPath":"/w/run.py","Description":"Delayed backfill"}}`))
		if len(b.swarmOutputs.awaiting) != 1 {
			t.Fatalf("expected run_workflow to await transcript backfill, got %d", len(b.swarmOutputs.awaiting))
		}

		taskID := sid + "/task-55"
		tp := agystore.TranscriptPath(agyDir, sid)
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			t.Fatal(err)
		}
		body := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"wf-empty","name":"run_workflow","args":{"ScriptPath":"\"/w/run.py\"","Description":"\"Delayed backfill\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"wf-empty","content":"Tool is running as a background task with task id: ` + taskID + `"}
`
		if err := os.WriteFile(tp, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		b.claimSwarmOutputs(true)
		if b.activeTasks[taskID] == nil {
			t.Fatalf("claimSwarmOutputs 补全回执后未登记后台任务：active=%v", b.activeTasks)
		}
	})
}
