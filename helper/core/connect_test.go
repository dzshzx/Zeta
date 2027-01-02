package core

import (
	"bytes"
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

func fakeCore(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "zeta-helper")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho '核心起不来' >&2\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestConnectReportsACoreThatExits(t *testing.T) {
	p := testPaths(t)
	if err := p.makeDir(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Log, []byte("上一次的\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := ConnectBefore(p, fakeCore(t), time.Now().Add(StartWait))
	if err == nil || !strings.Contains(err.Error(), "core exited") || !strings.Contains(err.Error(), p.Log) {
		t.Fatalf("err = %v", err)
	}
	if log, _ := os.ReadFile(p.Log); string(log) != "上一次的\n核心起不来\n" {
		t.Fatalf("日志：%q", log)
	}
}

func TestConnectTruncatesAnOversizedLog(t *testing.T) {
	p := testPaths(t)
	if err := p.makeDir(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Log, bytes.Repeat([]byte("x"), maxLog+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ConnectBefore(p, fakeCore(t), time.Now().Add(StartWait)); err == nil {
		t.Fatal("起不来的核心没报错")
	}
	if log, _ := os.ReadFile(p.Log); string(log) != "核心起不来\n" {
		t.Fatalf("日志该只剩这一次的，是 %d 字节：%.40q", len(log), log)
	}
}

func TestConnectRejectsAPeerThatDoesNotGreet(t *testing.T) {
	for name, c := range map[string]struct{ says, err string }{
		"什么也不说就断开":         {"", "core said nothing"},
		"第一行不是 core_hello": {`{"type":"zeta_reply","id":1}` + "\n", "core did not greet"},
		"第一行不是 JSON":       {"hello\n", "core did not greet"},
	} {
		t.Run(name, func(t *testing.T) {
			p := testPaths(t)
			if err := p.makeDir(); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("unix", p.Socket)
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			// closed：对方（Connect）关掉了连接
			closed := make(chan struct{})
			go func() {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				if c.says == "" {
					_ = conn.(*net.UnixConn).CloseWrite()
				} else {
					_, _ = io.WriteString(conn, c.says)
				}
				_, _ = io.Copy(io.Discard, conn)
				close(closed)
			}()
			_, _, err = ConnectBefore(p, "/nonexistent/zeta-helper", time.Now().Add(StartWait))
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Fatalf("err = %v，应含 %q", err, c.err)
			}
			select {
			case <-closed:
			case <-time.After(5 * time.Second): // 只防卡死：Connect 一关连接就到
				t.Fatal("Connect 出错后没关连接")
			}
		})
	}
}

func TestGreetingSharesStartupDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn, peer := net.Pipe()
		defer peer.Close()
		deadline := time.Now().Add(StartWait)
		time.Sleep(StartWait * 3 / 4)
		if _, _, err := greeted(conn, deadline); err == nil || !time.Now().Equal(deadline) {
			t.Fatalf("启动和问候没有共用期限，耗时超出 %s，错误 %v", time.Since(deadline), err)
		}
	})
}

func TestHandshakePreservesTrailingFrameBytes(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	trailing := `{"type":"zeta_reply","id":"next","ok":true,"result":{"n":42}}` + "\n"
	go func() {
		// 读掉请求行后将握手应答与紧随其后的下一帧合并在同一 Write 中发出。
		buf := make([]byte, 1024)
		_, _ = server.Read(buf)
		_, _ = server.Write([]byte(`{"type":"zeta_reply","id":"handshake","ok":true}` + "\n" + trailing))
	}()

	if err := client.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := Handshake(client, Protocol); err != nil {
		t.Fatalf("Handshake 失败：%v", err)
	}
	got := make([]byte, len(trailing))
	n, err := client.Read(got)
	if err != nil {
		t.Fatalf("读取后续帧失败：%v", err)
	}
	if string(got[:n]) != trailing {
		t.Fatalf("Handshake 预读丢失后续字节：got %q want %q", string(got[:n]), trailing)
	}
}

func TestDialAndHandshakeBeforeHonorsShortDeadline(t *testing.T) {
	p := testPaths(t)
	if err := os.MkdirAll(filepath.Dir(p.Socket), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", p.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = fmt.Fprintf(c, `{"type":"core_hello","protocol":%d}`+"\n", Protocol)
		time.Sleep(time.Second)
	}()

	start := time.Now()
	_, _, err = DialAndHandshakeBefore(p, start.Add(100*time.Millisecond))
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("预期短超时失败")
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("DialAndHandshakeBefore 未按短超时返回：耗时 %v", elapsed)
	}
}

type handshakeTestConn struct {
	net.Conn
	data []byte
	pos  int
	hang bool
	done chan struct{}
}

func (c *handshakeTestConn) Read(p []byte) (int, error) {
	if c.pos < len(c.data) {
		n := copy(p, c.data[c.pos:])
		c.pos += n
		return n, nil
	}
	if c.hang {
		<-c.done
	}
	return 0, io.EOF
}

func (c *handshakeTestConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *handshakeTestConn) Close() error                { return nil }

func TestHandshakeRejectsOversizedLineImmediately(t *testing.T) {
	const maxHandshakeLine = 1 << 20
	done := make(chan struct{})
	defer close(done)

	// 恰好返回 1 MiB 非 \n 字节后挂起：若 Handshake 未在达到上限时立刻返回，测试将卡住或触发额外读取。
	conn := &handshakeTestConn{
		data: bytes.Repeat([]byte("a"), maxHandshakeLine),
		hang: true,
		done: done,
	}
	err := Handshake(conn, Protocol)
	if err == nil || err.Error() != "core handshake line too long" {
		t.Fatalf("Handshake err = %v, want %q", err, "core handshake line too long")
	}
	if conn.pos != maxHandshakeLine {
		t.Fatalf("Handshake 读取字节数 = %d, want %d", conn.pos, maxHandshakeLine)
	}

	// 边界对照：1 MiB - 1 字节的无关行正常以 \n 结束时，后续合法握手应答仍可通过。
	okStream := append(bytes.Repeat([]byte("a"), maxHandshakeLine-1), '\n')
	okStream = append(okStream, []byte(`{"type":"zeta_reply","id":"handshake","ok":true}`+"\n")...)
	okConn := &handshakeTestConn{data: okStream}
	if err := Handshake(okConn, Protocol); err != nil {
		t.Fatalf("小于上限的行后握手应成功，实际: %v", err)
	}
}
