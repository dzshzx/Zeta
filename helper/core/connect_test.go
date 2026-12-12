package core

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// fakeCore 是起不来的核心：往标准错误写一句就以退出码 3 退出。
func fakeCore(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "zeta-helper")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho '核心起不来' >&2\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// 拉起的核心没听上就退出了（退出码不是 0）：Connect 报出来并指向日志，核心的标准错误追加在日志里。
func TestConnectReportsACoreThatExits(t *testing.T) {
	p := testPaths(t)
	if err := p.makeDir(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Log, []byte("上一次的\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Connect(p, fakeCore(t))
	if err == nil || !strings.Contains(err.Error(), "core exited") || !strings.Contains(err.Error(), p.Log) {
		t.Fatalf("err = %v", err)
	}
	if log, _ := os.ReadFile(p.Log); string(log) != "上一次的\n核心起不来\n" {
		t.Fatalf("日志：%q", log)
	}
}

// 日志超过 maxLog 时，下次拉起核心前清空，只留这一次的。
func TestConnectTruncatesAnOversizedLog(t *testing.T) {
	p := testPaths(t)
	if err := p.makeDir(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Log, bytes.Repeat([]byte("x"), maxLog+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Connect(p, fakeCore(t)); err == nil {
		t.Fatal("起不来的核心没报错")
	}
	if log, _ := os.ReadFile(p.Log); string(log) != "核心起不来\n" {
		t.Fatalf("日志该只剩这一次的，是 %d 字节：%.40q", len(log), log)
	}
}

// 套接字上听着的不是核心（不先发 core_hello）：Connect 报错，并关掉这条连接。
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
			_, _, err = Connect(p, "/nonexistent/zeta-helper")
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
		deadline := time.Now().Add(startWait)
		time.Sleep(startWait * 3 / 4)
		if _, _, err := greeted(conn, deadline); err == nil || !time.Now().Equal(deadline) {
			t.Fatalf("启动和问候没有共用期限，耗时超出 %s，错误 %v", time.Since(deadline), err)
		}
	})
}
