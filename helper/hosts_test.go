package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/storage"
)

func busFrameJSON(t *testing.T, body bridgeproto.Body) string {
	t.Helper()
	b, err := bridgeproto.EncodeFrame(bridgeproto.Header{
		Harness:   bridgeproto.HarnessAgy,
		Direction: bridgeproto.DirOut,
	}, body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTrackerListsEveryUnansweredPrompt(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  []string
	}{
		{"两个同时等", []string{
			busFrameJSON(t, bridgeproto.SessionInitBody{SessionID: "s"}),
			busFrameJSON(t, bridgeproto.PermissionRequestBody{RequestID: "main", ToolName: "run_command", ToolCallID: "m1"}),
			busFrameJSON(t, bridgeproto.PermissionRequestBody{RequestID: "sub", ToolName: "run_command", ToolCallID: "s1", AgentID: "a1"}),
		}, []string{"main", "sub"}},
		{"答了一个", []string{
			busFrameJSON(t, bridgeproto.PermissionRequestBody{RequestID: "main", ToolName: "run_command", ToolCallID: "m1"}),
			busFrameJSON(t, bridgeproto.PermissionRequestBody{RequestID: "sub", ToolName: "run_command", ToolCallID: "s1", AgentID: "a1"}),
			busFrameJSON(t, bridgeproto.ToolResultBody{ToolCallID: "m1", Status: bridgeproto.ToolCompleted, Text: "ok"}),
		}, []string{"sub"}},
		{"撤回", []string{
			busFrameJSON(t, bridgeproto.PermissionRequestBody{RequestID: "main", ToolName: "run_command", ToolCallID: "m1"}),
			busFrameJSON(t, bridgeproto.PromptCancelBody{RequestID: "main"}),
		}, nil},
		{"一轮结束时子代理的还在等", []string{
			busFrameJSON(t, bridgeproto.PermissionRequestBody{RequestID: "main", ToolName: "run_command", ToolCallID: "m1"}),
			busFrameJSON(t, bridgeproto.PermissionRequestBody{RequestID: "sub", ToolName: "run_command", ToolCallID: "s1", AgentID: "a1"}),
			busFrameJSON(t, bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted}),
		}, []string{"sub"}},
		{"elicitation 在那台服务器的调用出结果后去掉", []string{
			busFrameJSON(t, bridgeproto.ToolCallBody{ToolCallID: "t1", Name: "mcp__my_srv__ask"}),
			busFrameJSON(t, bridgeproto.ToolCallBody{ToolCallID: "t2", Name: "mcp__other__x"}),
			busFrameJSON(t, bridgeproto.ElicitationRequestBody{RequestID: "el", ServerName: "my.srv", Mode: "form"}),
			busFrameJSON(t, bridgeproto.ToolResultBody{ToolCallID: "t2", Status: bridgeproto.ToolCompleted, Text: "ok"}),
		}, []string{"el"}},
		{"elicitation 答过", []string{
			busFrameJSON(t, bridgeproto.ToolCallBody{ToolCallID: "t1", Name: "mcp__my_srv__ask"}),
			busFrameJSON(t, bridgeproto.ElicitationRequestBody{RequestID: "el", ServerName: "my.srv", Mode: "form"}),
			busFrameJSON(t, bridgeproto.ToolResultBody{ToolCallID: "t1", Status: bridgeproto.ToolCompleted, Text: "ok"}),
		}, nil},
	}
	for _, c := range cases {
		tr := host.NewTracker("")
		for _, line := range c.lines {
			tr.Observe([]byte(line))
		}
		snap := tr.Snapshot("k", host.Meta{}, 0)
		var got []string
		for _, p := range snap.Pending {
			var o map[string]any
			_ = json.Unmarshal(p, &o)
			got = append(got, asString(o["request_id"]))
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: pending = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStorageLeavesTheStartLockAlone(t *testing.T) {
	e := testEnv(t)
	lock := filepath.Join(e.Hosts, ".lock")
	writeFile(t, lock, "")
	age(t, lock, 48*time.Hour)
	ended := filepath.Join(e.Hosts, "k-old")
	writeLines(t, filepath.Join(ended, "out.jsonl"), busFrameJSON(t, bridgeproto.SessionInitBody{SessionID: "s"}))
	for _, p := range []string{ended, filepath.Join(ended, "out.jsonl")} {
		age(t, p, 48*time.Hour)
	}
	p := storage.PlanZetaHosts(newStorageCtx(e, nil))
	var names []string
	for _, item := range p.Items {
		names = append(names, item.Name)
	}
	if strings.Join(names, ",") != "k-old" {
		t.Fatalf("planned %v", names)
	}
}

func TestHostItemMapsSnapshotFields(t *testing.T) {
	e := testEnv(t)
	snap := host.Snapshot{
		Key:  "k1",
		Mode: "acceptEdits",
		Meta: host.Meta{
			Harness:  "agy",
			Session:  "s",
			UserMode: "plan",
			AllowAll: true,
		},
	}
	item := e.HostItem(snap)
	if item.UserMode != "plan" || item.Mode != "acceptEdits" || !item.AllowAll || item.Harness != "agy" {
		t.Fatalf("hostItem 映射异常：%+v", item)
	}

	path := writeSession(t, e, sessionA, "整理文档")
	if summary, ok, err := harness.Summarize(path); err != nil || !ok || summary.Preview != "整理文档" {
		t.Fatalf("首句预览 %q，ok=%v，err=%v", summary.Preview, ok, err)
	}
	snap.Meta = host.Meta{Harness: "codex", Session: sessionA}
	if got := e.HostItem(snap); got.File != path || got.Title != "" {
		t.Fatalf("无标题的会话不应以首句命名：file=%q title=%q", got.File, got.Title)
	}
}

func TestSettingCacheRereadsWhenSettingsChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	parseMode := func(data []byte) string {
		var s struct {
			AgentMode string `json:"agentMode"`
		}
		_ = json.Unmarshal(data, &s)
		return s.AgentMode
	}
	c := &harness.SettingCache[string]{Path: path, Parse: parseMode}
	if got := c.Get(); got != "" {
		t.Fatalf("没有设置文件：%q", got)
	}
	writeFile(t, path, `{"agentMode":"plan"}`)
	if got := c.Get(); got != "plan" {
		t.Fatalf("读到：%q", got)
	}
	writeFile(t, path, `{"agentMode":"accept-edits"}`)
	age(t, path, time.Minute)
	if got := c.Get(); got != "accept-edits" {
		t.Fatalf("改了以后：%q", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := c.Get(); got != "" {
		t.Fatalf("删了以后：%q", got)
	}
}

func TestHostsLeavesADirBeingStarted(t *testing.T) {
	e := testEnv(t)
	dir := filepath.Join(e.Hosts, "k-starting")
	writeFile(t, filepath.Join(dir, "out.jsonl"), "")
	lock, err := os.OpenFile(filepath.Join(e.Hosts, ".lock"), os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	e.HostedProcesses()
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("start 还持着锁时目录被删了：%v", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	e.HostedProcesses()
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("锁放开以后无 host.sock 的目录还在：%v", err)
	}
}

func TestTrackerReplaysTheFirstTaskStarted(t *testing.T) {
	tr := host.NewTracker("")
	for _, line := range []string{
		busFrameJSON(t, bridgeproto.SessionInitBody{SessionID: "s"}),
		busFrameJSON(t, bridgeproto.ToolCallBody{ToolCallID: "toolu_agent", Name: "invoke_subagent", RawInput: json.RawMessage(`{"Prompt":"build it"}`)}),
		busFrameJSON(t, bridgeproto.TaskStartedBody{TaskID: "a1", ToolUseID: "toolu_agent", TaskType: bridgeproto.TaskTypeLocalAgent}),
		busFrameJSON(t, bridgeproto.ToolCallBody{ToolCallID: "toolu_send", Name: "send_message", RawInput: json.RawMessage(`{"Recipient":"a1","Message":"go on"}`)}),
		busFrameJSON(t, bridgeproto.TaskStartedBody{TaskID: "a1", ToolUseID: "toolu_send", TaskType: bridgeproto.TaskTypeLocalAgent}),
		busFrameJSON(t, bridgeproto.BackgroundTasksChangedBody{Tasks: []bridgeproto.BackgroundTaskSummary{{TaskID: "a1", TaskType: bridgeproto.TaskTypeLocalAgent}}}),
	} {
		tr.Observe([]byte(line))
	}
	snap := tr.Snapshot("k1", host.Meta{}, 0)
	var uses []string
	for _, ev := range snap.TaskEvents {
		_, body, err := bridgeproto.DecodeLenient(ev.Raw)
		if err != nil {
			t.Fatalf("DecodeLenient: %v", err)
		}
		if ts, ok := body.(bridgeproto.TaskStartedBody); ok {
			uses = append(uses, ts.ToolUseID)
		}
	}
	if len(uses) != 1 || uses[0] != "toolu_agent" {
		t.Fatalf("重放的 task_started 是 %v，应只有 toolu_agent", uses)
	}
}
