package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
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
		switch ev["subtype"] {
		case "background_tasks_changed":
			list, _ := ev["tasks"].([]any)
			if len(list) == 1 {
				item, _ := list[0].(map[string]any)
				if item["task_id"] == "11111111-2222-3333-4444-555555555555/task-9" &&
					item["task_type"] == "local_bash" &&
					item["description"] == "Run full tests" {
					sawChanged = true
				}
			}
		case "task_started":
			if ev["task_id"] == "11111111-2222-3333-4444-555555555555/task-9" &&
				ev["tool_use_id"] == "cmd-bg-1" &&
				ev["task_type"] == "local_bash" &&
				ev["is_backgrounded"] == true &&
				ev["description"] == "Run full tests" {
				sawStarted = true
			}
		}
	}
	if !sawChanged || !sawStarted {
		t.Fatalf("expected local_bash background_tasks_changed & task_started, got changed=%v started=%v lines=%v", sawChanged, sawStarted, lines)
	}

	// manage_task(kill) 结束后应发出 task_notification(stopped) 并清空后台清单
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"kill-1","name":"manage_task","status":"completed","rawInput":{"Action":"kill","TaskId":"11111111-2222-3333-4444-555555555555/task-9"},"rawOutput":{"output":"Killed"}}`))
	lines = decodeLines(t, &out)
	var sawNotif, sawEmpty bool
	for _, ev := range lines {
		switch ev["subtype"] {
		case "task_notification":
			if ev["task_id"] == "11111111-2222-3333-4444-555555555555/task-9" && ev["status"] == "stopped" {
				sawNotif = true
			}
		case "background_tasks_changed":
			list, _ := ev["tasks"].([]any)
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

	got := inspectParentBgCommands(agyDir, parentID, []string{
		parentID + "/task-1",
		parentID + "/task-2",
		parentID + "/task-3",
	})
	if o := got[parentID+"/task-1"]; !o.done || o.status != "completed" {
		t.Fatalf("task-1 outcome = %+v, want completed", o)
	}
	if o := got[parentID+"/task-2"]; !o.done || o.status != "failed" {
		t.Fatalf("task-2 outcome = %+v, want failed", o)
	}
	if o := got[parentID+"/task-3"]; o.done {
		t.Fatalf("task-3 should still be running, got %+v", o)
	}
}
