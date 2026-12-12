package main

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
)

// startCoreBuilt 拉起一个构建序号为 n 的核心子进程（测试程序扮的 zeta-helper core），返回它的进程号。
func startCoreBuilt(t *testing.T, p core.Paths, n string) int {
	t.Helper()
	t.Setenv(testBuildEnv, n)
	exe, err := coreExecutable()
	if err != nil {
		t.Fatal(err)
	}
	conn, info, err := core.Connect(p, exe)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if info.Build != mustInt(t, n) {
		t.Fatalf("核心报的构建序号：%+v", info)
	}
	return corePid(p)
}

func mustInt(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	for _, r := range s {
		n = n*10 + int64(r-'0')
	}
	return n
}

// useBuild 让测试进程里的 serve 扮构建序号为 n 的版本，它拉起的核心也是 n。
func useBuild(t *testing.T, n string) {
	t.Helper()
	saved := build
	build = n
	t.Setenv(testBuildEnv, n)
	t.Cleanup(func() { build = saved })
}

// 新版本的 serve 连上旧核心：让它交班，拉起自己这个版本的；旧版本的 serve 再连上来照用新核心，不交班。
func TestNewerServeTakesOverTheCore(t *testing.T) {
	e, p := coreEnv(t, "zeta")
	old := startCoreBuilt(t, p, "5")

	useBuild(t, "9")
	c := startServe(t, e, testIdle)
	c.send(`{"id":1,"method":"sessions.watch"}`)
	if r := c.next("zeta_reply"); r["ok"] != true {
		t.Fatalf("交班后的应答：%v", r)
	}
	fresh := corePid(p)
	if fresh == 0 || fresh == old {
		t.Fatalf("核心没换：旧 %d，现在 %d", old, fresh)
	}
	waitFor(t, func() bool { return syscall.Kill(old, 0) != nil }) // 旧核心退出了（关连接以后还要收尾一下）

	useBuild(t, "5")
	older := startServe(t, e, testIdle)
	older.send(`{"id":1,"method":"sessions.watch"}`)
	if r := older.next("zeta_reply"); r["ok"] != true {
		t.Fatalf("旧 serve 的应答：%v", r)
	}
	if corePid(p) != fresh {
		t.Fatal("旧 serve 让新核心交班了")
	}
}

// core-takeover：在跑的核心（版本一样也算）交班，本进程拉起新的；没有核心在跑时直接拉起一个。
func TestCoreTakeoverReplacesTheCore(t *testing.T) {
	e, p := coreEnv(t, "zeta")
	useBuild(t, "7")
	got := mustCall(t, e, "core-takeover")[0]
	if got["replaced"] != false || corePid(p) == 0 {
		t.Fatalf("没有核心时该直接拉起一个：%v", got)
	}
	old := corePid(p)

	got = mustCall(t, e, "core-takeover")[0]
	fresh := corePid(p)
	if got["replaced"] != true || fresh == 0 || fresh == old {
		t.Fatalf("同版本的核心也该交班换新：%v，旧 %d，现在 %d", got, old, fresh)
	}
	waitFor(t, func() bool { return syscall.Kill(old, 0) != nil })
}

func TestHandoverWaitsForCleanupAfterEOF(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := core.Paths{Lock: t.TempDir() + "/lock", Socket: t.TempDir() + "/s"}
		lock, err := os.Create(p.Lock)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		client, old := net.Pipe()
		done := make(chan error, 1)
		deadline := time.Now().Add(handoverWait)
		go func() { done <- handOver(client, p, deadline) }()
		if _, err := bufio.NewReader(old).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		_ = old.Close()
		time.Sleep(4 * time.Second)
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("旧核心仍持锁就开始接班：%v", err)
		default:
		}
		_ = lock.Close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestUninstalledHelperLeavesRunningCoreAlone(t *testing.T) {
	e, p := coreEnv(t, "zeta")
	if e.Name != "zeta" {
		t.Fatal(e.Name)
	}
	pid := startCoreBuilt(t, p, "5")
	t.Setenv(testBuildEnv, "9")
	outside, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"serve", "core", "core-takeover"} {
		cmd := exec.Command(outside, command)
		cmd.Stdin = strings.NewReader("{\"id\":1,\"method\":\"sessions.watch\"}\n")
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "拒绝启动") {
			t.Fatalf("%s 未拒绝启动：%s %v", command, out, err)
		}
		if pid == 0 || corePid(p) != pid || !listening(p) {
			t.Fatalf("%s 影响了原核心", command)
		}
	}
}

func TestInstallDirResolvesHomeButRejectsExternalProgram(t *testing.T) {
	e, p := coreEnv(t, "zeta")
	pid := startCoreBuilt(t, p, "5")
	alias := t.TempDir() + "/home"
	if err := os.Symlink(e.Home, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", alias)
	installed, err := coreExecutable()
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(installed, "core").CombinedOutput(); err != nil {
		t.Fatalf("家目录别名：%v %s", err, out)
	}
	outside, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link := installed + "-external"
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(link, "core-takeover").CombinedOutput(); err == nil || !strings.Contains(string(out), "拒绝启动") {
		t.Fatalf("错误放行目录外的程序：%v %s", err, out)
	}
	if pid == 0 || corePid(p) != pid || !listening(p) {
		t.Fatal("原核心受到影响")
	}
}
