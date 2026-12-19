// Package hosttest 端到端验证编译后的真实 zeta-helper（host-run 与 session-start）与 helper/host 客户端的协作。
package hosttest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
)

var (
	helperOnce     sync.Once
	helperBin      string
	helperBuildErr error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if helperBin != "" {
		_ = os.RemoveAll(filepath.Dir(helperBin))
	}
	os.Exit(code)
}

// ensureHelperBin 在测试函数内按需编译真实 zeta-helper，并在首次编译前遍历 helper/ 目录与仓根 go.mod/go.sum，
// 使 go test 缓存能感知子进程编译读取的本仓源码变更；-short 模式下直接跳过。
func ensureHelperBin(t testing.TB) string {
	t.Helper()
	if testing.Short() {
		t.Skip("编译真实 zeta-helper 的端到端测试仅在全量检查执行")
	}
	helperOnce.Do(func() {
		// 登记子进程 go build 会读取的构建环境变量，避免仅切环境参数时误命中旧缓存。
		for _, k := range []string{"GOFLAGS", "GOWORK", "GOENV", "CGO_ENABLED", "GOTOOLCHAIN", "GOEXPERIMENT"} {
			_ = os.Getenv(k)
		}
		// check_main_deps 禁止 helper/ 依赖 client/testinput，直接打开仓根 go.mod/go.sum 并遍历 helper/ 构建输入目录登记缓存。
		for _, meta := range []string{filepath.Join("..", "..", "go.mod"), filepath.Join("..", "..", "go.sum")} {
			f, err := os.Open(meta)
			if err != nil {
				helperBuildErr = err
				return
			}
			_ = f.Close()
		}
		// 前提：helper/ 非测试构建不显式导入或 //go:embed testdata、隐藏目录、tests 与 hosttest。
		if err := filepath.WalkDir(".."+string(filepath.Separator), func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return err
			}
			rel, relErr := filepath.Rel("..", path)
			if relErr != nil {
				return relErr
			}
			if rel == "." {
				return nil
			}
			name := d.Name()
			if name == "testdata" || strings.HasPrefix(name, ".") || rel == "tests" || rel == "hosttest" {
				return filepath.SkipDir
			}
			return nil
		}); err != nil {
			helperBuildErr = err
			return
		}
		tmp, err := os.MkdirTemp("", "zeta-hosttest-bin-*")
		if err != nil {
			helperBuildErr = err
			return
		}
		bin := filepath.Join(tmp, "zeta-helper")
		cmd := exec.Command("go", "build", "-o", bin, "..")
		if out, err := cmd.CombinedOutput(); err != nil {
			_ = os.RemoveAll(tmp)
			helperBuildErr = fmt.Errorf("build zeta-helper failed: %w\n%s", err, out)
			return
		}
		helperBin = bin
	})
	if helperBuildErr != nil {
		t.Fatal(helperBuildErr)
	}
	if helperBin == "" {
		t.Fatal("zeta-helper 未构建")
	}
	return helperBin
}

const fakeCLI = `#!/bin/bash
SID="${ZETA_TEST_SID:-11111111-1111-1111-1111-111111111111}"
mkdir -p "$HOME/.claude/sessions"
printf '{"sessionId":"%s","pid":%s}\n' "$SID" "$$" > "$HOME/.claude/sessions/$$.json"
trap 'rm -f "$HOME/.claude/sessions/$$.json"' EXIT
printf '{"type":"system","subtype":"init","session_id":"%s","args":"%s"}\n' "$SID" "$*"
printf '{"type":"result","session_id":"%s"}\n' "$SID"
while IFS= read -r line; do
  case $line in
    *'"subtype":"end_session"'*)
      echo "fake cli exit" >&2
      exit 0
      ;;
    *)
      printf '{"type":"echo","got":%s}\n' "$line"
      ;;
  esac
done
`

func newTestManager(t *testing.T, home, name string) *host.Manager {
	t.Helper()
	bin := ensureHelperBin(t)
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(fakeCLI), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	t.Setenv("ZETA_IDLE_STEP", "1")
	for _, k := range []string{"ZETA_HOST", "ZETA_HELPER_BIN", "ANTHROPIC_BASE_URL"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	mgr := &host.Manager{
		Home:           home,
		Name:           name,
		HelperBin:      bin,
		SkipLoginShell: true,
	}
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			_ = mgr.Stop(s.Key, true)
		}
	})
	return mgr
}

func nextEvent(t *testing.T, ch <-chan host.Event) host.Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("事件通道提前关闭")
		}
		return ev
	case <-time.After(15 * time.Second):
		t.Fatal("等待事件超时")
		return nil
	}
}

func TestPackageIsolationAndSharedAttach(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	prod := newTestManager(t, home, "zeta")
	dev := newTestManager(t, home, "zeta-dev")

	l1, err := prod.Start(host.StartOptions{Key: "shared-k", Cwd: cwd, Title: "主会话"})
	if err != nil {
		t.Fatalf("prod.Start: %v", err)
	}
	_ = nextEvent(t, l1.Events())
	_ = nextEvent(t, l1.Events())
	_ = nextEvent(t, l1.Events())

	if got := dev.List(); len(got) != 0 {
		t.Fatalf("zeta-dev 不应看到 zeta 的进程: %+v", got)
	}

	l2, err := prod.Attach("shared-k", 3)
	if err != nil {
		t.Fatalf("prod.Attach: %v", err)
	}
	_ = nextEvent(t, l2.Events())

	l1.Send([]byte(`{"msg":"hi"}`))
	ev1, _ := nextEvent(t, l1.Events()).(host.Line)
	ev2, _ := nextEvent(t, l2.Events()).(host.Line)
	if !strings.Contains(string(ev1.Data), `"hi"`) || !strings.Contains(string(ev2.Data), `"hi"`) {
		t.Fatalf("共享附着未收到相同消息: ev1=%s ev2=%s", ev1.Data, ev2.Data)
	}

	l1.Leave()
	if err := prod.Stop("shared-k", true); err != nil {
		t.Fatalf("prod.Stop: %v", err)
	}
	ex, ok := nextEvent(t, l2.Events()).(host.Exit)
	if !ok || ex.Code != 0 {
		t.Fatalf("意外的退出事件: %#v", ex)
	}
}

func TestSessionStartReleasesHostedProcess(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	sid := "22222222-2222-2222-2222-222222222222"
	mgr := newTestManager(t, home, "zeta")

	l, err := mgr.Start(host.StartOptions{
		Key: "rel-k",
		Cwd: cwd,
		Env: map[string]string{"ZETA_TEST_SID": sid},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = nextEvent(t, l.Events())
	_ = nextEvent(t, l.Events())
	_ = nextEvent(t, l.Events())

	// 模拟终端 claude --resume 触发 SessionStart hook
	hookInput, _ := json.Marshal(map[string]string{"session_id": sid, "source": "resume"})
	cmd := exec.Command(mgr.HelperBin, "session-start")
	cmd.Env = append(os.Environ(), "HOME="+home, "ZETA_NAME=zeta")
	cmd.Stdin = bytes.NewReader(hookInput)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("session-start 失败: %v\n%s", err, out)
	}

	ex, ok := nextEvent(t, l.Events()).(host.Exit)
	if !ok || ex.Reason != host.ReasonReleased {
		t.Fatalf("应收到 ReasonReleased，实际: %#v", ex)
	}
}

func TestDevFakeClaudeAndHaikuDefaultModel(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	dev := newTestManager(t, home, "zeta-dev")

	l1, err := dev.Start(host.StartOptions{Key: "haiku-k", Cwd: cwd, Args: []string{"-p"}})
	if err != nil {
		t.Fatalf("Start haiku: %v", err)
	}
	_ = nextEvent(t, l1.Events())
	initLine, _ := nextEvent(t, l1.Events()).(host.Line)
	if !strings.Contains(string(initLine.Data), "--model claude-haiku-5-5") {
		t.Fatalf("zeta-dev 未补默认 Haiku 模型: %s", initLine.Data)
	}
	l1.Leave()
	_ = dev.Stop("haiku-k", true)

	fakeDir := filepath.Join(home, ".config", "zeta-dev", "fake-claude")
	if err := os.MkdirAll(fakeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "scenario.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeScript := "#!/bin/bash\necho '{\"type\":\"fake_ok\"}'\nwhile IFS= read -r line; do case $line in *end_session*) exit 0 ;; esac; done\n"
	if err := os.WriteFile(filepath.Join(fakeDir, "fake-claude.sh"), []byte(fakeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	l2, err := dev.Start(host.StartOptions{Key: "fake-k", Cwd: cwd})
	if err != nil {
		t.Fatalf("Start fake: %v", err)
	}
	_ = nextEvent(t, l2.Events())
	fakeLine, _ := nextEvent(t, l2.Events()).(host.Line)
	if !strings.Contains(string(fakeLine.Data), `"fake_ok"`) {
		t.Fatalf("未切到 fake-claude.sh: %s", fakeLine.Data)
	}
	_ = dev.Stop("fake-k", true)
	_ = nextEvent(t, l2.Events())
}
