// Package hosttest 端到端验证编译后的真实 zeta-helper（host-run 与 session-start）与 helper/host 客户端的协作。
package hosttest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
)

var helperBin string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "zeta-hosttest-bin-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	helperBin = filepath.Join(tmp, "zeta-helper")
	cmd := exec.Command("go", "build", "-o", helperBin, "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build zeta-helper failed: %v\n%s\n", err, out)
		_ = os.RemoveAll(tmp)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(tmp)
	os.Exit(code)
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
		HelperBin:      helperBin,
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
	_ = nextEvent(t, l1.Events()) // Attached
	_ = nextEvent(t, l1.Events()) // init
	_ = nextEvent(t, l1.Events()) // result

	// 另一个包（zeta-dev）看不到 zeta 的托管进程
	if got := dev.List(); len(got) != 0 {
		t.Fatalf("zeta-dev 不应看到 zeta 的进程: %+v", got)
	}

	// 同包第二个客户端同时附着，双方都能收到后续消息
	l2, err := prod.Attach("shared-k", 3)
	if err != nil {
		t.Fatalf("prod.Attach: %v", err)
	}
	_ = nextEvent(t, l2.Events()) // Attached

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
	_ = nextEvent(t, l.Events()) // Attached
	_ = nextEvent(t, l.Events()) // init
	_ = nextEvent(t, l.Events()) // result

	// 模拟终端 claude --resume 触发 SessionStart hook
	hookInput, _ := json.Marshal(map[string]string{"session_id": sid, "source": "resume"})
	cmd := exec.Command(helperBin, "session-start")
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

	// 无 scenario.jsonl 时，zeta-dev 新对话自动补 --model claude-haiku-5-5
	l1, err := dev.Start(host.StartOptions{Key: "haiku-k", Cwd: cwd, Args: []string{"-p"}})
	if err != nil {
		t.Fatalf("Start haiku: %v", err)
	}
	_ = nextEvent(t, l1.Events()) // Attached
	initLine, _ := nextEvent(t, l1.Events()).(host.Line)
	if !strings.Contains(string(initLine.Data), "--model claude-haiku-5-5") {
		t.Fatalf("zeta-dev 未补默认 Haiku 模型: %s", initLine.Data)
	}
	l1.Leave()
	_ = dev.Stop("haiku-k", true)

	// 放好 scenario.jsonl 和 fake-claude.sh 后，zeta-dev 改跑 fake-claude.sh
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
	_ = nextEvent(t, l2.Events()) // Attached
	fakeLine, _ := nextEvent(t, l2.Events()).(host.Line)
	if !strings.Contains(string(fakeLine.Data), `"fake_ok"`) {
		t.Fatalf("未切到 fake-claude.sh: %s", fakeLine.Data)
	}
	_ = dev.Stop("fake-k", true)
	_ = nextEvent(t, l2.Events()) // Exit
}
