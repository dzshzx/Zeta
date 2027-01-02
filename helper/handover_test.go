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

func startCoreBuilt(t *testing.T, p core.Paths, n string) int {
	t.Helper()
	t.Setenv(testBuildEnv, n)
	exe, err := coreExecutable()
	if err != nil {
		t.Fatal(err)
	}
	conn, info, err := core.ConnectBefore(p, exe, time.Now().Add(core.StartWait))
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
	waitFor(t, func() bool { return syscall.Kill(old, 0) != nil })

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

func TestHandoverTimeoutReportsHandoverContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := core.Paths{Lock: t.TempDir() + "/lock", Socket: t.TempDir() + "/s"}
		client, old := net.Pipe()
		defer old.Close()
		done := make(chan error, 1)
		deadline := time.Now().Add(handoverWait)
		go func() { done <- handOver(client, p, deadline) }()
		if _, err := bufio.NewReader(old).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		time.Sleep(handoverWait + time.Second)
		synctest.Wait()
		err := <-done
		if err == nil || !strings.Contains(err.Error(), "等待旧核心交班失败") {
			t.Fatalf("超时错误应标明交班等待阶段：%v", err)
		}
	})
}

func TestHandoverPeerResetStillWaitsForLock(t *testing.T) {
	dir := t.TempDir()
	p := core.Paths{Lock: dir + "/lock", Socket: dir + "/s"}
	lock, err := os.Create(p.Lock)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p.Socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	client, err := net.Dial("unix", p.Socket)
	if err != nil {
		t.Fatal(err)
	}
	serverConn := <-accepted
	// 旧核心已开始退出：摘除套接字并先关连接，使并发 serve 写 core.handover 时收到 EPIPE/ECONNRESET。
	_ = os.Remove(p.Socket)
	_ = ln.Close()
	_ = serverConn.Close()

	done := make(chan error, 1)
	deadline := time.Now().Add(handoverWait)
	go func() { done <- handOver(client, p, deadline) }()
	time.Sleep(80 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("旧核心仍持锁不应提前返回：%v", err)
	default:
	}
	_ = lock.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("并发交班遇对端提前断连应等放锁后成功：%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("旧核心放锁后 handOver 未及时返回")
	}
}

func TestConnectBeforeWaitsForHandoverLockBeyondStartWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		p := core.Paths{Lock: dir + "/lock", Socket: dir + "/s"}
		lock, err := os.Create(p.Lock)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			conn, _, err := core.ConnectBefore(p, "/nonexistent-core-exe", time.Now().Add(handoverWait+core.StartWait))
			if conn != nil {
				_ = conn.Close()
			}
			done <- err
		}()
		time.Sleep(core.StartWait + time.Second)
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("旧核心仍在交班持锁时不应在 StartWait 内提前失败：%v", err)
		default:
		}
		// 放锁后才进入拉起新核心阶段（此处用不存在的路径确认此前一直在等锁而非提前拉起）。
		_ = lock.Close()
		if err := <-done; err == nil || !strings.Contains(err.Error(), "start core") {
			t.Fatalf("放锁后应进入启动新核心阶段，实际：%v", err)
		}
	})

	// 非 synctest 场景验证：持锁期间接班核心听上后，ConnectBefore 直接连上而不拉起新进程。
	dir := t.TempDir()
	p := core.Paths{Lock: dir + "/lock", Socket: dir + "/s"}
	lock, err := os.Create(p.Lock)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		conn, _, err := core.ConnectBefore(p, "/nonexistent-core-exe", time.Now().Add(handoverWait+core.StartWait))
		if conn != nil {
			_ = conn.Close()
		}
		done <- err
	}()
	time.Sleep(80 * time.Millisecond)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p.Socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte(`{"type":"core_hello","build":9,"protocol":1}` + "\n"))
			_ = c.Close()
		}
	}()
	_ = lock.Close()
	err = <-done
	_ = ln.Close()
	<-acceptDone
	if err != nil {
		t.Fatalf("新核心监听后 ConnectBefore 应直接接上：%v", err)
	}
}

func TestConnectBeforeFailsFastOnNonRetryableDialError(t *testing.T) {
	dir := t.TempDir()
	// 让 Socket 指向非目录子路径（ENOTDIR），即使目录锁被持有也应立即报错，不得空等 handoverWait。
	blocker := dir + "/not-a-dir"
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := core.Paths{Lock: dir + "/lock", Socket: blocker + "/core.sock"}
	lock, err := os.Create(p.Lock)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, _, err = core.ConnectBefore(p, "/nonexistent-core-exe", time.Now().Add(handoverWait+core.StartWait))
	if err == nil {
		t.Fatal("非瞬态拨号错误应失败")
	}
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("非瞬态拨号错误不应阻塞等待交班锁，实际耗时 %v，err=%v", elapsed, err)
	}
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
	for _, command := range []string{"serve", "core"} {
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
	if out, err := exec.Command(link, "core").CombinedOutput(); err == nil || !strings.Contains(string(out), "拒绝启动") {
		t.Fatalf("错误放行目录外的程序：%v %s", err, out)
	}
	if pid == 0 || corePid(p) != pid || !listening(p) {
		t.Fatal("原核心受到影响")
	}
}
