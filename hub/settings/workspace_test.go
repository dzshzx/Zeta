package settings

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
)

func TestWorkspaceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := Workspace{Width: .42, SummaryWidth: 316, Open: true, Full: true, Docked: true, Active: "doc:/repo/文 档.md", Tabs: []WorkspaceTab{
		{Kind: "files", ID: "files"},
		{Kind: "doc", ID: "doc:~/notes.md", Path: "~/notes.md", Opener: "files"},
		{Kind: "doc", ID: "doc:/repo/文 档.md", Path: "/repo/文 档.md", Opener: "files"},
		{Kind: "agents", ID: "agents", AgentID: "task_2"},
		{Kind: "agent", ID: "agent:agent-a", AgentID: "agent-a", Opener: "agents"},
		{Kind: "review", ID: "review", Scope: "commit", Base: "origin/feature/one", Commit: "98765abc"},
		{Kind: "web", ID: "doc:/repo/index.html", Path: "/repo/index.html"},
	}}
	w.Tabs = append(w.Tabs, WorkspaceTab{Kind: "doc", ID: "doc:/repo/temporary", Path: "/repo/temporary", Preview: true})
	if err := s.SetWorkspace("remote", "codex", "one", w); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "zeta.json")); strings.Contains(string(got), "temporary") {
		t.Error("预览进入了设置")
	}
	w.Tabs = w.Tabs[:len(w.Tabs)-1]
	s, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.Workspace("remote", "codex", "one")
	if !ok || !reflect.DeepEqual(got, w) {
		t.Fatalf("右栏重新打开后布局不一致：%+v", got)
	}
	got.Tabs[0].ID = "changed"
	if again, _ := s.Workspace("remote", "codex", "one"); !reflect.DeepEqual(again, w) {
		t.Fatal("读出的标签和已保存的布局共用内存")
	}
}

func TestWorkspaceIsolationAndCleanup(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	keys := []workspaceKey{
		{"remote", "codex", "a"},
		{"remote", "agy", "a"},
		{"remote", "codex", "b"},
		{"another", "codex", "a"},
		{"local", "agy", "a"},
	}
	for i, k := range keys {
		if err := s.SetWorkspace(k.Backend, k.Harness, k.Session, Workspace{Width: float32(i+1) / 10, Collapsed: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteWorkspaces([]hostlink.Session{{Backend: "remote", Harness: "codex", ID: "a"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHosts([]sshlink.Host{{ID: "remote", Target: "remote"}}); err != nil {
		t.Fatal(err)
	}
	for i, k := range keys {
		got, ok := s.Workspace(k.Backend, k.Harness, k.Session)
		if ok != (i != 0 && i != 3 && i != 4) || (ok && (!got.Collapsed || got.Width != float32(i+1)/10)) {
			t.Errorf("设备、工具、会话隔离失败：%+v -> %+v, %t", k, got, ok)
		}
	}
}

func TestWorkspaceRejectsInvalidRecords(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []workspaceKey{{"", "codex", "1"}, {"a", "codex", ""}, {"a", "unknown", "1"}, {"a\n", "codex", "1"}} {
		if err := s.SetWorkspace(k.Backend, k.Harness, k.Session, Workspace{Docked: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := s.store.Strings(keyWorkspaces); ok {
		t.Fatal("空会话或无效键不应写入")
	}
	lines := []string{
		"bad",
		`{"backend":"a","harness":"codex","session":"1","tabs":false}`,
		`{"backend":"a","harness":"codex","session":"1","width":500,"active":"missing","tabs":[
            {"kind":"terminal","id":"terminal","title":"title"},
            {"kind":"doc","path":"https://example.invalid"},
            {"kind":"doc","path":"/repo/../not-clean"},
            {"kind":"doc","path":"/file","id":"doc:/mismatch"},
            {"kind":"agent","agentID":"../outside"},
            {"kind":"doc","path":"/not-saved","preview":true},
            {"kind":"plan","opener":"plan","path":"/unused"},
            {"kind":"plan","opener":"review"},
            {"kind":"review","opener":"missing","scope":"commit","base":"--invalid","commit":"bad ref"},
            {"kind":"agents","agentID":"invalid id"}
        ]}`,
	}
	if err := s.store.SetStrings(keyWorkspaces, lines); err != nil {
		t.Fatal(err)
	}
	want := Workspace{Active: "plan", Tabs: []WorkspaceTab{{Kind: "plan", ID: "plan"}, {Kind: "review", ID: "review"}, {Kind: "agents", ID: "agents"}}}
	if got, ok := s.Workspace("a", "codex", "1"); !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("无效内容被恢复：%+v", got)
	}
	want.Width = float32(math.NaN())
	if err := s.SetWorkspace("a", "codex", "1", want); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Workspace("a", "codex", "1"); !ok || got.Width != 0 {
		t.Fatalf("非法宽度：%+v", got)
	}
	if got, _ := s.store.Strings(keyWorkspaces); len(got) != 1 || strings.Contains(got[0], "unused") {
		t.Fatal("旧记录没有被替换")
	}
}

func TestWorkspaceEvictsBySaveOrderAndKeepsSelectedTab(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	save := func(id string, w Workspace) {
		if err := s.SetWorkspace("a", "codex", id, w); err != nil {
			t.Fatal(err)
		}
	}
	for i := range maxWorkspaces {
		save(fmt.Sprint(i), Workspace{Docked: true})
	}
	save("0", Workspace{Collapsed: true})
	var w Workspace
	for i := range maxWorkspaceTabs + 1 {
		path := fmt.Sprintf("/file-%d", i)
		w.Tabs = append(w.Tabs, WorkspaceTab{Kind: "doc", Path: path})
		w.Active = "doc:" + path
	}
	save("latest", w)
	if _, ok := s.Workspace("a", "codex", "1"); ok {
		t.Error("最久未保存的会话仍存在")
	}
	if got, ok := s.Workspace("a", "codex", "0"); !ok || !got.Collapsed {
		t.Error("刚更新的会话被淘汰")
	}
	if got, ok := s.Workspace("a", "codex", "latest"); !ok || len(got.Tabs) != maxWorkspaceTabs || got.Active != w.Active || got.Tabs[len(got.Tabs)-1].ID != w.Active {
		t.Errorf("超过上限时未保留选中的标签：%+v", got)
	}
}

func TestWorkspaceConcurrentSaves(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			id := fmt.Sprintf("s-%d", i)
			if err := s.SetWorkspace("a", "codex", id, Workspace{Open: true}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i := range 10 {
		id := fmt.Sprintf("s-%d", i)
		if got, ok := s.Workspace("a", "codex", id); !ok || !got.Open {
			t.Errorf("并发保存丢失 %s", id)
		}
	}
}
