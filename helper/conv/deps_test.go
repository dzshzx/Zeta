package conv

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func walkTestInputTree(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir+string(filepath.Separator), func(_ string, _ fs.DirEntry, err error) error {
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

var _ Link = (*host.Link)(nil)

func TestConvDoesNotImportEngineStores(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	forbidden := []string{
		"github.com/dzshzx/Zeta/helper/agystore",
		"github.com/dzshzx/Zeta/helper/codexstore",
	}
	checked := 0
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || filepath.Ext(name) != ".go" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("解析 %s 失败：%v", name, err)
		}
		checked++
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			for _, bad := range forbidden {
				if path == bad || strings.HasPrefix(path, bad+"/") {
					t.Errorf("%s 禁止导入具体引擎存储包 %s", name, path)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("未扫描到任何 Go 文件")
	}
}

func TestArchitectureDependencyBoundaries(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	walkTestInputTree(t, filepath.Join(repoRoot, "helper"))
	walkTestInputTree(t, filepath.Join(repoRoot, "client"))
	protected := []string{
		"./helper/conv",
		"./helper/host",
		"./helper/coreapi",
		"./helper/sessionproto",
		"./helper/harnessdef",
	}
	forbidden := []string{
		"github.com/dzshzx/Zeta/helper/agybridge",
		"github.com/dzshzx/Zeta/helper/codexbridge",
		"github.com/dzshzx/Zeta/helper/agystore",
		"github.com/dzshzx/Zeta/helper/codexstore",
		"github.com/dzshzx/Zeta/helper/internal/migratev2",
	}
	args := append([]string{"list", "-f", "{{.ImportPath}}\t{{join .Deps \" \"}}"}, protected...)
	cmd := exec.Command("go", args...)
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list deps failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		pkg, depsRaw, _ := strings.Cut(line, "\t")
		for _, dep := range strings.Fields(depsRaw) {
			for _, bad := range forbidden {
				if dep == bad || strings.HasPrefix(dep, bad+"/") {
					t.Errorf("architecture boundary violated: %s transitively depends on forbidden package %s", pkg, dep)
				}
			}
		}
	}

	// Ensure zero *claude* packages remain under ./helper/... and ./client/...
	cmd2 := exec.Command("go", "list", "./helper/...", "./client/...")
	cmd2.Dir = repoRoot
	out2, err := cmd2.CombinedOutput()
	if err != nil {
		t.Fatalf("go list packages failed: %v\n%s", err, out2)
	}
	for _, pkg := range strings.Fields(string(out2)) {
		if strings.Contains(strings.ToLower(pkg), "claude") {
			t.Errorf("forbidden claude package still present: %s", pkg)
		}
	}
}

func TestDirectHostEventImmediateExitAndClosedChannelSafety(t *testing.T) {
	t.Run("immediate_held_elsewhere", func(t *testing.T) {
		h := newHarness(t)
		h.m.deps.Host.Start = func(o host.StartOptions) (Link, error) {
			l := &fakeLink{
				key:    o.Key,
				events: make(chan host.Event, 1),
				done:   make(chan struct{}),
			}
			l.events <- host.Exit{Code: 0, Reason: host.ReasonHeldElsewhere}
			close(l.events)
			return l, nil
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "未送达"})
		c := h.conv(1, "a")
		waitFor(t, "immediate Exit 置为 blocked 且消息回退", func() bool {
			h.settle(c)
			rec, _ := h.state(1, "recalled").(map[string]any)
			return h.state(1, "blocked") == true && h.state(1, "process") == false && rec != nil && rec["text"] == "未送达"
		})
	})

	t.Run("closed_events_channel_without_exit_does_not_spin", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "你好"})
		c, l := h.conv(1, "a"), h.link(0)
		close(l.events)
		done := make(chan struct{})
		go func() {
			_, _ = c.Call(func() (any, error) { return c.proc != nil && c.proc.events == nil, nil })
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("events 通道关闭后 loop 未及时响应")
		}
	})
}

func TestSwarmObserverStandalone(t *testing.T) {
	const sid = "12345678-1234-1234-1234-1234567890ab"
	const memberID = "87654321-4321-4321-4321-ba0987654321"
	snap := &sessionproto.SwarmSnapshot{
		SessionID:    sid,
		Title:        "Standalone",
		WorkingCount: 1,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "alpha", Role: "worker", Status: "working", ConversationID: memberID},
		},
	}
	var changed int
	obs := newSwarmObserver(swarmHost{
		do:      func(f func()) { f() },
		bgAdd:   func(int) {},
		bgDone:  func() {},
		session: func() string { return sid },
		reader: func() func(string) *sessionproto.SwarmSnapshot {
			return func(string) *sessionproto.SwarmSnapshot { return snap }
		},
		context:   func() (bool, bool, bool, int) { return true, false, false, 1 },
		onChanged: func() { changed++ },
	})
	defer obs.stopPoll()

	obs.refresh()
	if changed != 1 || obs.workingCount() != 1 {
		t.Fatalf("refresh 后状态不对：changed=%d working=%d", changed, obs.workingCount())
	}
	if _, m, ok := obs.lookupMember(memberID); !ok || m.Name != "alpha" {
		t.Fatalf("lookupMember 失败：ok=%v m=%+v", ok, m)
	}
	if _, _, ok := obs.lookupMember("not-a-session-id"); ok {
		t.Fatal("非法会话号不应命中 lookupMember")
	}
}
