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

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/storage"
)

func TestTrackerListsEveryUnansweredPrompt(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  []string
	}{
		{"两个同时等", []string{
			`{"type":"system","subtype":"init","session_id":"s"}`,
			`{"type":"control_request","request_id":"main","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"m1"}}`,
			`{"type":"control_request","request_id":"sub","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"s1","agent_id":"a1"}}`,
		}, []string{"main", "sub"}},
		{"答了一个", []string{
			`{"type":"control_request","request_id":"main","request":{"subtype":"can_use_tool","tool_use_id":"m1"}}`,
			`{"type":"control_request","request_id":"sub","request":{"subtype":"can_use_tool","tool_use_id":"s1","agent_id":"a1"}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"m1","content":"ok"}]}}`,
		}, []string{"sub"}},
		{"撤回", []string{
			`{"type":"control_request","request_id":"main","request":{"subtype":"can_use_tool","tool_use_id":"m1"}}`,
			`{"type":"control_cancel_request","request_id":"main"}`,
		}, nil},
		{"一轮结束时子代理的还在等", []string{
			`{"type":"control_request","request_id":"main","request":{"subtype":"can_use_tool","tool_use_id":"m1"}}`,
			`{"type":"control_request","request_id":"sub","request":{"subtype":"can_use_tool","tool_use_id":"s1","agent_id":"a1"}}`,
			`{"type":"result","subtype":"success"}`,
		}, []string{"sub"}},
		{"elicitation 在那台服务器的调用出结果后去掉", []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__my_srv__ask"},{"type":"tool_use","id":"t2","name":"mcp__other__x"}]}}`,
			`{"type":"control_request","request_id":"el","request":{"subtype":"elicitation","mcp_server_name":"my.srv","mode":"form"}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"ok"}]}}`,
		}, []string{"el"}},
		{"elicitation 答过", []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__my_srv__ask"}]}}`,
			`{"type":"control_request","request_id":"el","request":{"subtype":"elicitation","mcp_server_name":"my.srv","mode":"form"}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`,
		}, nil},
		{"手机工具的 MCP 消息不算", []string{
			`{"type":"control_request","request_id":"mcp","request":{"subtype":"mcp_message","server_name":"phone"}}`,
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
	writeLines(t, filepath.Join(ended, "out.jsonl"), `{"type":"system","subtype":"init","session_id":"s"}`)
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

	path := filepath.Join(e.Root, "-w", sessionA+".jsonl")
	writeLines(t, path, `{"type":"user","cwd":"/w","message":{"content":"整理文档"}}`)
	if summary, ok, err := harness.Summarize(path); err != nil || !ok || summary.Preview != "整理文档" {
		t.Fatalf("首句预览 %q，ok=%v，err=%v", summary.Preview, ok, err)
	}
	snap.Meta = host.Meta{Harness: "claude", Session: sessionA}
	if got := e.HostItem(snap); got.File != path || got.Title != "" {
		t.Fatalf("无标题的会话不应以首句命名：file=%q title=%q", got.File, got.Title)
	}
}

func TestSettingCacheRereadsWhenSettingsChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := &harness.SettingCache[string]{Path: path, Parse: harness.ClaudeDefaultMode}
	if got := c.Get(); got != "" {
		t.Fatalf("没有设置文件：%q", got)
	}
	writeFile(t, path, `{"permissions":{"defaultMode":"plan"}}`)
	if got := c.Get(); got != "plan" {
		t.Fatalf("读到：%q", got)
	}
	writeFile(t, path, `{"permissions":{"defaultMode":"acceptEdits"}}`)
	age(t, path, time.Minute)
	if got := c.Get(); got != "acceptEdits" {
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
		`{"type":"system","subtype":"init","session_id":"s"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_agent","name":"Agent","input":{"prompt":"build it"}}]}}`,
		`{"type":"system","subtype":"task_started","task_id":"a1","tool_use_id":"toolu_agent","task_type":"local_agent"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_send","name":"SendMessage","input":{"to":"a1","message":"go on"}}]}}`,
		`{"type":"system","subtype":"task_started","task_id":"a1","tool_use_id":"toolu_send","task_type":"local_agent"}`,
		`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"a1","task_type":"local_agent"}]}`,
	} {
		tr.Observe([]byte(line))
	}
	snap := tr.Snapshot("k1", host.Meta{}, 0)
	var uses []any
	for _, raw := range snap.TaskEvents {
		var o map[string]any
		_ = json.Unmarshal(raw, &o)
		if o["subtype"] == "task_started" {
			uses = append(uses, o["tool_use_id"])
		}
	}
	if len(uses) != 1 || uses[0] != "toolu_agent" {
		t.Fatalf("重放的 task_started 是 %v，应只有 toolu_agent", uses)
	}
}
