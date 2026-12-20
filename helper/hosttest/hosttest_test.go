// Package hosttest 端到端验证编译后的真实 zeta-helper（host-run 与 session-start）与 helper/host 客户端的协作。
package hosttest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

var (
	helperOnce     sync.Once
	helperBin      string
	helperBuildErr error
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeagy.EnvReexec) == "1" {
		os.Exit(fakeagy.RunCLI(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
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

func newTestManager(t *testing.T, home, name string) *host.Manager {
	t.Helper()
	bin := ensureHelperBin(t)
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	agyWrapper := fmt.Sprintf("#!/bin/sh\nexec env %s=1 %q \"$@\"\n", fakeagy.EnvReexec, selfExe)
	if err := os.WriteFile(filepath.Join(binDir, "agy"), []byte(agyWrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	t.Setenv("ZETA_IDLE_STEP", "1")
	for _, k := range []string{"ZETA_HOST", "ZETA_HELPER_BIN", fakeagy.EnvReexec} {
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

func mustEncodeAgyFrame(t *testing.T, body bridgeproto.Body) []byte {
	t.Helper()
	b, err := bridgeproto.EncodeFrame(bridgeproto.Header{
		Harness: bridgeproto.HarnessAgy,
	}, body)
	if err != nil {
		t.Fatalf("EncodeFrame: %v", err)
	}
	return b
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

func waitBusFrame(t *testing.T, ch <-chan host.Event, desc string, pred func(bridgeproto.Frame, bridgeproto.Body) bool) (host.Line, bridgeproto.Frame, bridgeproto.Body) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("等待 %s 时事件通道提前关闭", desc)
			}
			switch e := ev.(type) {
			case host.Line:
				f, body, err := bridgeproto.DecodeLenient(e.Data)
				if err != nil {
					t.Fatalf("解码总线帧失败 (%s): %v", string(e.Data), err)
				}
				if pred(f, body) {
					return e, f, body
				}
			case host.Exit:
				t.Fatalf("等待 %s 时收到意外退出: %#v", desc, e)
			}
		case <-deadline:
			t.Fatalf("等待 %s 超时", desc)
		}
	}
}

func waitExitEvent(t *testing.T, ch <-chan host.Event) host.Exit {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("等待 Exit 时事件通道提前关闭")
			}
			if ex, ok := ev.(host.Exit); ok {
				return ex
			}
		case <-deadline:
			t.Fatal("等待 Exit 超时")
		}
	}
}

func TestPackageIsolationAndSharedAttach(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	prod := newTestManager(t, home, "zeta")
	dev := newTestManager(t, home, "zeta-dev")

	l1, err := prod.Start(host.StartOptions{
		Key:     "shared-k",
		Cwd:     cwd,
		Title:   "主会话",
		Harness: bridgeproto.HarnessAgy,
	})
	if err != nil {
		t.Fatalf("prod.Start: %v", err)
	}
	if _, ok := nextEvent(t, l1.Events()).(host.Attached); !ok {
		t.Fatal("l1 首事件应为 Attached")
	}

	if err := l1.Send(mustEncodeAgyFrame(t, bridgeproto.ControlRequestBody{
		RequestID: "init-shared",
		Action:    bridgeproto.ControlInitialize,
	})); err != nil {
		t.Fatalf("Send init: %v", err)
	}
	initLine, _, initBody := waitBusFrame(t, l1.Events(), "initialize response", func(_ bridgeproto.Frame, b bridgeproto.Body) bool {
		resp, ok := b.(bridgeproto.ControlResponseBody)
		return ok && resp.RequestID == "init-shared"
	})
	if resp := initBody.(bridgeproto.ControlResponseBody); !resp.OK {
		t.Fatalf("initialize 失败: %+v", resp)
	}

	if got := dev.List(); len(got) != 0 {
		t.Fatalf("zeta-dev 不应看到 zeta 的进程: %+v", got)
	}

	l2, err := prod.Attach("shared-k", initLine.N+1)
	if err != nil {
		t.Fatalf("prod.Attach: %v", err)
	}
	if _, ok := nextEvent(t, l2.Events()).(host.Attached); !ok {
		t.Fatal("l2 首事件应为 Attached")
	}

	if err := l1.Send(mustEncodeAgyFrame(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-shared-1",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "hi"}},
	})); err != nil {
		t.Fatalf("Send prompt: %v", err)
	}
	isTurnResult := func(_ bridgeproto.Frame, b bridgeproto.Body) bool {
		_, ok := b.(bridgeproto.TurnResultBody)
		return ok
	}
	ev1, _, _ := waitBusFrame(t, l1.Events(), "l1 turn_result", isTurnResult)
	ev2, _, _ := waitBusFrame(t, l2.Events(), "l2 turn_result", isTurnResult)
	if ev1.N != ev2.N || string(ev1.Data) != string(ev2.Data) {
		t.Fatalf("共享附着未收到相同帧: ev1=(#%d %s) ev2=(#%d %s)", ev1.N, ev1.Data, ev2.N, ev2.Data)
	}

	l1.Leave()
	if err := prod.Stop("shared-k", true); err != nil {
		t.Fatalf("prod.Stop: %v", err)
	}
	ex := waitExitEvent(t, l2.Events())
	if ex.Code != 0 {
		t.Fatalf("意外的退出事件: %#v", ex)
	}
}

func TestSessionStartReleasesHostedProcess(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	mgr := newTestManager(t, home, "zeta")

	l, err := mgr.Start(host.StartOptions{
		Key:     "rel-k",
		Cwd:     cwd,
		Harness: bridgeproto.HarnessAgy,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, ok := nextEvent(t, l.Events()).(host.Attached); !ok {
		t.Fatal("首事件应为 Attached")
	}
	if err := l.Send(mustEncodeAgyFrame(t, bridgeproto.ControlRequestBody{
		RequestID: "init-rel",
		Action:    bridgeproto.ControlInitialize,
	})); err != nil {
		t.Fatalf("Send init: %v", err)
	}
	_, initFrame, initBody := waitBusFrame(t, l.Events(), "initialize response", func(_ bridgeproto.Frame, b bridgeproto.Body) bool {
		resp, ok := b.(bridgeproto.ControlResponseBody)
		return ok && resp.RequestID == "init-rel"
	})
	resp := initBody.(bridgeproto.ControlResponseBody)
	if !resp.OK {
		t.Fatalf("initialize 失败: %+v", resp)
	}
	var initRes bridgeproto.InitializeResult
	if err := bridgeproto.DecodeControlResult(resp, &initRes); err != nil {
		t.Fatalf("DecodeControlResult: %v", err)
	}
	sid := initRes.SessionID
	if sid == "" {
		sid = initFrame.SessionID
	}
	if sid == "" {
		t.Fatalf("未拿到 session_id: initRes=%+v frame=%+v", initRes, initFrame)
	}

	// 完成一轮对话确保托管进程已处于空闲态且 meta.json 写入会话号。
	if err := l.Send(mustEncodeAgyFrame(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-rel-1",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "hello"}},
	})); err != nil {
		t.Fatalf("Send prompt: %v", err)
	}
	waitBusFrame(t, l.Events(), "turn_result", func(_ bridgeproto.Frame, b bridgeproto.Body) bool {
		_, ok := b.(bridgeproto.TurnResultBody)
		return ok
	})

	// 模拟终端 agy --conversation 触发 SessionStart hook
	hookInput, _ := json.Marshal(map[string]string{"conversationId": sid, "source": "resume"})
	cmd := exec.Command(mgr.HelperBin, "session-start")
	cmd.Env = append(os.Environ(), "HOME="+home, "ZETA_NAME=zeta")
	cmd.Stdin = bytes.NewReader(hookInput)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("session-start 失败: %v\n%s", err, out)
	}

	ex := waitExitEvent(t, l.Events())
	if ex.Reason != host.ReasonReleased {
		t.Fatalf("应收到 ReasonReleased，实际: %#v", ex)
	}
}

func TestExplicitHarnessRequiredAndDevFakeAgy(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	dev := newTestManager(t, home, "zeta-dev")

	// 缺失或非法 harness 必须 fail-closed 拒绝启动。
	if _, err := dev.Start(host.StartOptions{Key: "no-harness", Cwd: cwd}); !errors.Is(err, bridgeproto.ErrMissingHarness) {
		t.Fatalf("缺失 harness 应报 ErrMissingHarness，实际: %v", err)
	}
	if _, err := dev.Start(host.StartOptions{Key: "bad-harness", Cwd: cwd, Harness: "claude"}); !errors.Is(err, bridgeproto.ErrInvalidHarness) {
		t.Fatalf("非法 harness=claude 应报 ErrInvalidHarness，实际: %v", err)
	}

	// zeta-dev 显式指定 agy 时经 fakeagy 正常初始化并优雅退出。
	l, err := dev.Start(host.StartOptions{
		Key:     "dev-agy-k",
		Cwd:     cwd,
		Harness: bridgeproto.HarnessAgy,
	})
	if err != nil {
		t.Fatalf("Start dev agy: %v", err)
	}
	att, ok := nextEvent(t, l.Events()).(host.Attached)
	if !ok || att.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("Attached 异常: %#v", att)
	}
	if err := l.Send(mustEncodeAgyFrame(t, bridgeproto.ControlRequestBody{
		RequestID: "init-dev",
		Action:    bridgeproto.ControlInitialize,
	})); err != nil {
		t.Fatalf("Send init: %v", err)
	}
	_, _, body := waitBusFrame(t, l.Events(), "initialize response", func(_ bridgeproto.Frame, b bridgeproto.Body) bool {
		resp, ok := b.(bridgeproto.ControlResponseBody)
		return ok && resp.RequestID == "init-dev"
	})
	resp := body.(bridgeproto.ControlResponseBody)
	if !resp.OK {
		t.Fatalf("initialize 失败: %+v", resp)
	}
	var initRes bridgeproto.InitializeResult
	if err := bridgeproto.DecodeControlResult(resp, &initRes); err != nil || initRes.SessionID == "" {
		t.Fatalf("InitializeResult 异常: %+v err=%v", initRes, err)
	}
	if err := dev.Stop("dev-agy-k", true); err != nil {
		t.Fatalf("dev.Stop: %v", err)
	}
	ex := waitExitEvent(t, l.Events())
	if ex.Code != 0 {
		t.Fatalf("意外的退出事件: %#v", ex)
	}
}
