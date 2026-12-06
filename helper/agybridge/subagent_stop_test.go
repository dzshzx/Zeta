package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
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
	b.curStream = b.newTurnStream(1)
	return b
}

func taskNotifications(t *testing.T, out *bytes.Buffer) map[string]map[string]any {
	t.Helper()
	got := map[string]map[string]any{}
	for _, ev := range decodeLines(t, out) {
		if ev["subtype"] == "task_notification" {
			id, _ := ev["task_id"].(string)
			got[id] = ev
		}
	}
	return got
}

func TestPolledStoppedSubagentFinishesAtOnce(t *testing.T) {
	var out bytes.Buffer
	b := newStopTestBridge(&out)
	b.applyPolledProgress(stopTaskA, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentFailed, Error: "NOT_FOUND (code 404): Requested entity was not found."})
	b.applyPolledProgress(stopTaskB, agystore.SubagentProgress{Known: true, Stopped: agystore.SubagentKilled})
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

	// 失败的 kill 不动任务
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

// 轮询从父会话记录里读到报错通知后结束任务；样本见 agystore/testdata/subagent_ends。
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
