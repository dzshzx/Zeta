package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const stdioMCPSockEnv = "ZETA_TEST_MCP_SOCK"

// MaybeRunStdioMCP 在合约测试的 TestMain 入口调用：当本测试二进制被当作 stdio MCP 服务器启动时，
// 将标准输入输出桥接到测试进程监听的 Unix 套接字并退出。
func MaybeRunStdioMCP() {
	sock := os.Getenv(stdioMCPSockEnv)
	if sock == "" {
		return
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		os.Exit(1)
	}
	defer conn.Close()
	uc, _ := conn.(*net.UnixConn)
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(conn, os.Stdin)
		if uc != nil {
			_ = uc.CloseWrite()
		}
		close(done)
	}()
	_, _ = io.Copy(os.Stdout, conn)
	<-done
	os.Exit(0)
}

// InstallAgyUserMCP 在隔离 HOME 的 ~/.gemini/config/mcp_config.json 中安装指定名称的用户级 stdio MCP 服务器。
func InstallAgyUserMCP(t *testing.T, home, serverName, binPath string) {
	t.Helper()
	cfg := map[string]any{
		"mcpServers": map[string]any{
			serverName: map[string]any{
				"command": binPath,
				"args":    []string{},
			},
		},
	}
	WriteFile(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), MustJSON(cfg), 0o600)
}

// StartStdioMCP 在测试进程内启动一个本地 stdio MCP 服务器并返回可执行入口路径。
// 外部 CLI（真 Antigravity CLI 或 fakeagy）拉起该入口后会经短 Unix 套接字连回本测试进程，
// 由 handler 响应 tools/list 与 tools/call；收到 notifications/cancelled 或连接断开时会取消 callCtx。
func StartStdioMCP(t *testing.T, serverName string, handler func(ctx context.Context, method string, params map[string]any) map[string]any) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("", "zmcp-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	sock := filepath.Join(dir, "m.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}

	binPath := filepath.Join(dir, serverName)
	script := fmt.Sprintf("#!/bin/sh\nexec env %s=%q %q\n", stdioMCPSockEnv, sock, exe)
	WriteFile(t, binPath, script, 0o755)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var connMu sync.Mutex
	conns := map[net.Conn]struct{}{}

	t.Cleanup(func() {
		cancel()
		_ = ln.Close()
		connMu.Lock()
		for c := range conns {
			_ = c.Close()
		}
		connMu.Unlock()
		wg.Wait()
	})

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			connMu.Lock()
			conns[c] = struct{}{}
			connMu.Unlock()
			wg.Add(1)
			go func(conn net.Conn) {
				defer wg.Done()
				defer func() {
					_ = conn.Close()
					connMu.Lock()
					delete(conns, conn)
					connMu.Unlock()
				}()
				serveStdioMCPConn(ctx, conn, serverName, handler)
			}(c)
		}
	}()

	return binPath
}

type mcpConnSession struct {
	ctx        context.Context
	conn       net.Conn
	serverName string
	handler    func(ctx context.Context, method string, params map[string]any) map[string]any
	writeMu    sync.Mutex
	mu         sync.Mutex
	inFlight   map[string]context.CancelFunc
	callWG     sync.WaitGroup
}

func (s *mcpConnSession) writeObj(obj map[string]any) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, _ = io.WriteString(s.conn, MustJSON(obj)+"\n")
}

func (s *mcpConnSession) cancelRequest(params map[string]any) {
	if params == nil {
		return
	}
	key := canonicalMCPID(params["requestId"])
	s.mu.Lock()
	fn, ok := s.inFlight[key]
	s.mu.Unlock()
	if ok {
		fn()
	}
}

func (s *mcpConnSession) dispatchTool(id any, method string, params map[string]any) {
	key := canonicalMCPID(id)
	callCtx, cancelCall := context.WithCancel(s.ctx)
	s.mu.Lock()
	s.inFlight[key] = cancelCall
	s.mu.Unlock()
	s.callWG.Add(1)
	go func() {
		defer s.callWG.Done()
		defer func() {
			cancelCall()
			s.mu.Lock()
			delete(s.inFlight, key)
			s.mu.Unlock()
		}()
		res := s.handler(callCtx, method, params)
		if callCtx.Err() != nil || res == nil {
			return
		}
		s.writeObj(map[string]any{"jsonrpc": "2.0", "id": id, "result": res})
	}()
}

func (s *mcpConnSession) handleLine(trimmed string) {
	var msg map[string]any
	if json.Unmarshal([]byte(trimmed), &msg) != nil {
		return
	}
	method := Str(msg, "method")
	if method == "notifications/cancelled" {
		s.cancelRequest(Obj(msg, "params"))
		return
	}
	mid, hasID := msg["id"]
	if !hasID || mid == nil {
		return
	}
	switch method {
	case "initialize":
		proto := Str(Obj(msg, "params"), "protocolVersion")
		if proto == "" {
			proto = "2025-11-25"
		}
		s.writeObj(map[string]any{
			"jsonrpc": "2.0",
			"id":      mid,
			"result": map[string]any{
				"protocolVersion": proto,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": s.serverName, "version": "1"},
			},
		})
	case "ping":
		s.writeObj(map[string]any{"jsonrpc": "2.0", "id": mid, "result": map[string]any{}})
	case "tools/list", "tools/call":
		s.dispatchTool(mid, method, Obj(msg, "params"))
	default:
		s.writeObj(map[string]any{
			"jsonrpc": "2.0",
			"id":      mid,
			"error":   map[string]any{"code": -32601, "message": "Method not found"},
		})
	}
}

func serveStdioMCPConn(parentCtx context.Context, conn net.Conn, serverName string, handler func(ctx context.Context, method string, params map[string]any) map[string]any) {
	connCtx, cancelConn := context.WithCancel(parentCtx)
	defer cancelConn()

	sess := &mcpConnSession{
		ctx:        connCtx,
		conn:       conn,
		serverName: serverName,
		handler:    handler,
		inFlight:   map[string]context.CancelFunc{},
	}
	br := bufio.NewReaderSize(conn, 64*1024)
	for {
		line, err := br.ReadString('\n')
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			sess.handleLine(trimmed)
		}
		if err != nil {
			break
		}
	}
	cancelConn()
	sess.callWG.Wait()
}

func canonicalMCPID(v any) string {
	if v == nil {
		return ""
	}
	return MustJSON(v)
}
