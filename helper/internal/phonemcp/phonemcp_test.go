package phonemcp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func echoServer(t *testing.T, name string) net.Listener {
	t.Helper()
	l, err := net.Listen("unix", "@"+name)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		sc := bufio.NewScanner(conn)
		if sc.Scan() {
			fmt.Fprintf(conn, "header:%s\n", sc.Text())
		}
		for sc.Scan() {
			fmt.Fprintf(conn, "re:%s\n", sc.Text())
		}
		fmt.Fprintln(conn, "bye")
	}()
	return l
}

func testBridge(woke *[]string) Bridge {
	b := RealBridge
	b.Wake = func(_ context.Context, pkg string) error {
		*woke = append(*woke, pkg)
		return nil
	}
	b.Wait = 30 * time.Second
	b.Step = 20 * time.Millisecond
	return b
}

func TestPhoneMCPRelays(t *testing.T) {
	pkg := fmt.Sprintf("com.example.t%d", os.Getpid())
	l := echoServer(t, pkg+".phone")
	defer l.Close()
	var woke []string
	var out, errOut bytes.Buffer
	code := Run(testBridge(&woke), []string{pkg, "desk-1"}, io.NopCloser(strings.NewReader("{\"id\":1}\n{\"id\":2}\n")), &out, &errOut)
	if code != 0 {
		t.Fatalf("退出码 %d：%s", code, errOut.String())
	}
	if got, want := out.String(), "header:ZETA-BRIDGE desk-1\nre:{\"id\":1}\nre:{\"id\":2}\nbye\n"; got != want {
		t.Fatalf("输出 %q，要 %q", got, want)
	}
	if len(woke) != 1 || woke[0] != pkg {
		t.Fatalf("叫起 %v", woke)
	}
}

func TestPhoneMCPWaitsForWake(t *testing.T) {
	pkg := fmt.Sprintf("com.example.w%d", os.Getpid())
	var woke []string
	b := testBridge(&woke)
	attempts := 0
	b.Dial = func(ctx context.Context, name string) (net.Conn, error) {
		attempts++
		if attempts == 1 {
			if len(woke) != 1 {
				t.Fatal("还没叫起就开始连接")
			}
			l := echoServer(t, name)
			t.Cleanup(func() { _ = l.Close() })
			return nil, net.ErrClosed
		}
		return RealBridge.Dial(ctx, name)
	}
	var out, errOut bytes.Buffer
	if code := Run(b, []string{pkg}, io.NopCloser(strings.NewReader("x\n")), &out, &errOut); code != 0 {
		t.Fatalf("退出码 %d：%s", code, errOut.String())
	}
	if attempts != 2 || out.String() != "header:ZETA-BRIDGE default\nre:x\nbye\n" {
		t.Fatalf("输出 %q", out.String())
	}
}

func TestPhoneMCPGivesUp(t *testing.T) { synctest.Test(t, testPhoneMCPGivesUp) }
func testPhoneMCPGivesUp(t *testing.T) {
	var woke []string
	b := testBridge(&woke)
	b.Wait = 101 * time.Millisecond
	b.Wake = func(ctx context.Context, _ string) error { <-ctx.Done(); return ctx.Err() }
	first := true
	b.Dial = func(ctx context.Context, _ string) (net.Conn, error) {
		if ctx.Err() != nil {
			t.Fatal("总期限已到仍发起拨号")
		}
		if first {
			first = false
			deadline, _ := ctx.Deadline()
			if time.Until(deadline) != b.Wait/2 {
				t.Fatalf("连接剩余时间 %v", time.Until(deadline))
			}
		}
		return nil, net.ErrClosed
	}
	start := time.Now()
	var out, errOut bytes.Buffer
	pkg := fmt.Sprintf("com.example.none%d", os.Getpid())
	if code := Run(b, []string{pkg}, io.NopCloser(strings.NewReader("")), &out, &errOut); code != 1 {
		t.Fatalf("退出码 %d", code)
	}
	if first {
		t.Fatal("广播占满了总时限，未尝试连接")
	}
	if time.Since(start) != b.Wait {
		t.Fatalf("重试耗时 %s", time.Since(start))
	}
	if !strings.Contains(errOut.String(), "连不上") || out.Len() != 0 {
		t.Fatalf("标准错误 %q，标准输出 %q", errOut.String(), out.String())
	}
}

func TestPhoneMCPRejectsBadPackage(t *testing.T) {
	for _, args := range [][]string{nil, {"zeta"}, {"com.x;rm"}, {"a.b", "c d"}, {"a.b", "c", "d"}} {
		var woke []string
		var out, errOut bytes.Buffer
		if code := Run(testBridge(&woke), args, io.NopCloser(strings.NewReader("")), &out, &errOut); code != 1 || len(woke) != 0 {
			t.Fatalf("%v：退出码 %d，叫起 %v", args, code, woke)
		}
	}
}

func TestPhoneMCPJoinsInputOnDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, phone := net.Pipe()
		go func() { _, _ = bufio.NewReader(phone).ReadString('\n'); _ = phone.Close() }()
		input, w := io.Pipe()
		defer w.Close()
		var woke []string
		b := testBridge(&woke)
		b.Dial = func(context.Context, string) (net.Conn, error) { return client, nil }
		if code := Run(b, []string{"com.example.app"}, input, io.Discard, io.Discard); code != 0 {
			t.Fatal(code)
		}
		if _, err := w.Write([]byte("x")); err != io.ErrClosedPipe {
			t.Fatalf("对端已断开，输入仍没有关闭：%v", err)
		}
	})
}

func TestWakeZetaRunsAndroidCmdDirectly(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "args.txt")
	fakeCmd := filepath.Join(dir, "cmd")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + logPath + "\n"
	if err := os.WriteFile(fakeCmd, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := wakeCmdPath
	wakeCmdPath = fakeCmd
	t.Cleanup(func() { wakeCmdPath = old })

	if err := wakeZeta(context.Background(), "com.dzshzx.zeta.dev"); err != nil {
		t.Fatalf("wakeZeta 失败：%v", err)
	}
	got, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "activity\nbroadcast\n-n\ncom.dzshzx.zeta.dev/" + phoneReceiver + "\n"
	if string(got) != want {
		t.Fatalf("参数 %q，要 %q", string(got), want)
	}
}

func TestWakeZetaDoesNotFallbackToNsenter(t *testing.T) {
	dir := t.TempDir()
	nsenterMarker := filepath.Join(dir, "nsenter-called")
	fakeNsenter := filepath.Join(dir, "nsenter")
	script := "#!/bin/sh\ntouch " + nsenterMarker + "\nexit 0\n"
	if err := os.WriteFile(fakeNsenter, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := wakeCmdPath
	wakeCmdPath = filepath.Join(dir, "missing-cmd")
	t.Cleanup(func() { wakeCmdPath = old })

	if err := wakeZeta(context.Background(), "com.dzshzx.zeta.dev"); err == nil {
		t.Fatal("缺少 /system/bin/cmd 时应直接报错，不得回退 nsenter")
	}
	if _, err := os.Stat(nsenterMarker); !os.IsNotExist(err) {
		t.Fatal("不应调用 nsenter 兜底")
	}
}
