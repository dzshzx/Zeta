package agyacct

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
)

// fakeAgyEnv 设为 1 时本测试程序打印一行 ready，等标准输入关上后再过 300 毫秒退出：fakeAgy 拿它冒充 agy 会话进程
// （进程名取文件名，/proc 里的命令行和环境变量都是真的）。晚一点退出同真 agy 收到结束请求后过一会儿才退，
// 换号不等它就会撞上它还活着。
const fakeAgyEnv = "ZETA_AGYACCT_TEST_FAKE_AGY"

func TestMain(m *testing.M) {
	if os.Getenv(fakeAgyEnv) == "1" {
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		time.Sleep(300 * time.Millisecond)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeAgyProc struct {
	pid   int
	stdin io.Closer
}

// fakeAgy 以 home 为 HOME 起一个名叫 agy 的进程，带着 args 和 env；等它报 ready 才返回（那时 /proc 里的命令行和
// 环境变量已经是它自己的）。关上 stdin 它过一会儿退出；测试结束时按 PID 结束它。
func fakeAgy(t *testing.T, home string, args []string, env ...string) fakeAgyProc {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), fakeAgyEnv + "=1"}, env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	buf := make([]byte, len("ready\n"))
	if _, err := io.ReadFull(stdout, buf); err != nil || string(buf) != "ready\n" {
		t.Fatalf("假 agy 没报 ready：%q %v", buf, err)
	}
	return fakeAgyProc{pid: cmd.Process.Pid, stdin: stdin}
}

// twoAgyAccounts 摆好两个号：agy（令牌 alpha）存着，agy-b（令牌 beta）在用。
func twoAgyAccounts(t *testing.T) (string, *Host) {
	t.Helper()
	home, h := loggedInAsAgy(t)
	ctx := context.Background()
	if _, err := h.PrepareLogin(ctx); err != nil {
		t.Fatal(err)
	}
	writeFakeToken(t, home, "opaque-oauth-token-beta")
	if name, err := h.finishLogin(""); err != nil || name != "agy-b" {
		t.Fatalf("finishLogin = %q, %v", name, err)
	}
	return home, h
}

func wantToken(t *testing.T, home, want string) {
	t.Helper()
	if tok, err := os.ReadFile(oauthTokenPath(home)); err != nil || string(tok) != want {
		t.Fatalf("在用的令牌 %q (%v)，want %q", tok, err, want)
	}
}

func busyError(t *testing.T, err error) *accounts.BusyError {
	t.Helper()
	var busy *accounts.BusyError
	if !errors.As(err, &busy) {
		t.Fatalf("应因有 agy 在跑被拒：%v", err)
	}
	return busy
}

// 同一个家目录下有别处开的 agy 会话（终端里的 agy，不带 Zeta 的记号）：不等，直接拒绝，令牌不动；列表里报出它。
// 别的家目录下的 agy、agy 的短命令（usage）不算。
func TestSwitchRefusedWhileAgyRunsElsewhere(t *testing.T) {
	home, h := twoAgyAccounts(t)
	h.Wait = time.Hour
	fakeAgy(t, t.TempDir(), nil)
	fakeAgy(t, home, []string{"usage", "--json"})
	if procs := h.procs(); len(procs) != 0 {
		t.Fatalf("别的家目录、短命令不该算：%+v", procs)
	}
	other := fakeAgy(t, home, nil)

	err := h.Switch(context.Background(), "agy")
	busy := busyError(t, err)
	if busy.Own || busy.Blocker.Key != "errAgyBlockedElsewhere" || busy.Blocker.Args["others"] != 1 {
		t.Fatalf("挡着的：%+v", busy)
	}
	wantToken(t, home, "opaque-oauth-token-beta")
	st, err := h.List(context.Background())
	if err != nil || len(st.Procs) != 1 || st.Procs[0].PID != other.pid || st.Procs[0].Owner != "" || st.Blocker == "" {
		t.Fatalf("列表里的进程：%+v blocker %q (%v)", st.Procs, st.Blocker, err)
	}
}

// 另一个 Zeta 包（ZETA_HOST 记号不是本包的）开着的 agy 会话：不等，直接拒绝，报是哪个 Zeta。
func TestSwitchRefusedWhileOtherZetaRunsAgy(t *testing.T) {
	home, h := twoAgyAccounts(t)
	h.Wait = time.Hour
	fakeAgy(t, home, []string{"acp", "--process-per-session"}, "ZETA_HOST=zeta-other/k1")

	busy := busyError(t, h.Switch(context.Background(), "agy"))
	if busy.Own || busy.Blocker.Key != "errSwitchBlockedZeta" || busy.Blocker.Args["count"] != 1 {
		t.Fatalf("挡着的：%+v", busy)
	}
	wantToken(t, home, "opaque-oauth-token-beta")
}

// 只剩本包自己的对话进程：叫停（EndIdle）以后等它退出再换，换的时候它已经不在了。
func TestSwitchWaitsForOwnAgyToExit(t *testing.T) {
	home, h := twoAgyAccounts(t)
	h.Wait = time.Minute
	mine := fakeAgy(t, home, []string{"acp", "--process-per-session"}, "ZETA_HOST=zeta-test/k1")
	start, ok := procStart(mine.pid)
	if !ok {
		t.Fatal("假 agy 不在")
	}
	ended := 0
	// 同 Zeta 收掉闲着的对话：叫它退出，它自己过一会儿才退
	h.EndIdle = func() {
		ended++
		_ = mine.stdin.Close()
	}
	if err := h.Switch(context.Background(), "agy"); err != nil {
		t.Fatalf("本包的进程退出后换号：%v", err)
	}
	if ended != 1 {
		t.Fatalf("叫停了 %d 次", ended)
	}
	if procAlive(procID{mine.pid, start}) {
		t.Fatal("本包的进程还没退出就换了号")
	}
	wantToken(t, home, "opaque-oauth-token-alpha")
}

// 本包的进程到时限还没退出：拒绝，Own 为真（只剩自己的），令牌不动。
func TestSwitchGivesUpWhenOwnAgyStays(t *testing.T) {
	home, h := twoAgyAccounts(t)
	h.Wait = 100 * time.Millisecond
	mine := fakeAgy(t, home, nil, "ZETA_HOST=zeta-test/k1")

	busy := busyError(t, h.Switch(context.Background(), "agy"))
	if !busy.Own {
		t.Fatalf("只剩本包的进程时 Own 应为真：%+v", busy)
	}
	st, _ := h.List(context.Background())
	if !slices.ContainsFunc(st.Procs, func(p accounts.Proc) bool { return p.PID == mine.pid && p.Owner == "zeta-test" }) {
		t.Fatalf("列表里的进程：%+v", st.Procs)
	}
	wantToken(t, home, "opaque-oauth-token-beta")
}

// 等本包的进程退出时调用方取消了：马上返回取消，令牌不动。
func TestSwitchWaitStopsOnCancel(t *testing.T) {
	home, h := twoAgyAccounts(t)
	h.Wait = time.Hour
	fakeAgy(t, home, nil, "ZETA_HOST=zeta-test/k1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.EndIdle = cancel

	if err := h.Switch(ctx, "agy"); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后：%v", err)
	}
	wantToken(t, home, "opaque-oauth-token-beta")
}
