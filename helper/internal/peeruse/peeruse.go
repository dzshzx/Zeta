// Package peeruse 实现独立跨对话互通 MCP 服务器（zeta-peers / zeta-helper peers-mcp）：
// 通过 stdio JSON-RPC 服务 Antigravity、Claude Code、Codex 客户端；
// 本地无阻塞应答 initialize / tools/list / ping，对未实现方法返回 -32601，
// 仅在 tools/call 时按需短连 zeta-helper core 走 peer.call 路由。
package peeruse

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/peerhub"
	"github.com/dzshzx/Zeta/helper/internal/phoneuse"
)

const (
	defaultProtocolVersion    = "2024-11-05"
	defaultHandoverRetryDelay = 150 * time.Millisecond
	defaultCallTimeout        = 30 * time.Second
	maxJSONRPCLineBytes       = 16 << 20
)

// Options 是启动 zeta-peers 时的运行选项，便于单元测试注入环境变量与重试时长。
type Options struct {
	Version            string
	Argv0              string
	Executable         string
	Getenv             func(string) string
	HandoverRetryDelay time.Duration
	CallTimeout        time.Duration
}

// Run 以 stdio JSON-RPC 运行 zeta-peers，直到 stdin 结束，返回进程退出码。
func Run(opts Options, stdin io.Reader, stdout, stderr io.Writer) int {
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	if opts.Argv0 == "" && len(os.Args) > 0 {
		opts.Argv0 = os.Args[0]
	}
	if opts.Executable == "" {
		opts.Executable, _ = os.Executable()
	}
	if opts.Version == "" {
		opts.Version = "0.1"
	}
	if opts.HandoverRetryDelay <= 0 {
		opts.HandoverRetryDelay = defaultHandoverRetryDelay
	}
	if opts.CallTimeout <= 0 {
		opts.CallTimeout = defaultCallTimeout
	}
	paths, err := phoneuse.ResolveCorePaths(opts.Getenv, opts.Argv0, opts.Executable)
	if err != nil {
		if stderr != nil {
			fmt.Fprintln(stderr, "zeta-peers:", err)
		}
		return 1
	}
	s := &server{
		opts:    opts,
		paths:   paths,
		hostEnv: strings.TrimSpace(opts.Getenv("ZETA_HOST")),
		stdout:  stdout,
	}
	return s.serve(stdin)
}

type server struct {
	opts    Options
	paths   core.Paths
	hostEnv string

	writeMu sync.Mutex
	stdout  io.Writer
	wg      sync.WaitGroup
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (s *server) serve(stdin io.Reader) int {
	br := bufio.NewReaderSize(stdin, 64*1024)
	for {
		line, err := readLine(br)
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			s.handleLine(trimmed)
		}
		if err != nil {
			break
		}
	}
	s.wg.Wait()
	return 0
}

func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		frag, isPrefix, err := br.ReadLine()
		if len(buf)+len(frag) > maxJSONRPCLineBytes {
			return nil, errors.New("json-rpc line too large")
		}
		buf = append(buf, frag...)
		if !isPrefix || err != nil {
			return buf, err
		}
	}
}

func (s *server) handleLine(raw []byte) {
	var env rpcEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return
	}
	// 无 id 的是通知，直接忽略。
	if len(bytes.TrimSpace(env.ID)) == 0 {
		return
	}
	switch env.Method {
	case "initialize":
		s.replyInitialize(env.ID, env.Params)
	case "ping":
		s.writeJSON(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{}})
	case "tools/list":
		tools := peerhub.ToolDefinitions()
		if s.hostEnv == "" {
			tools = []json.RawMessage{}
		}
		s.writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      env.ID,
			"result":  map[string]any{"tools": tools},
		})
	case "tools/call":
		rawCopy := bytes.Clone(raw)
		idCopy := bytes.Clone(env.ID)
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.forwardToolCall(idCopy, rawCopy)
		}()
	default:
		// 统一对 server/discover、resources/list、resources/templates/list 等未实现方法返回 -32601。
		s.writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      env.ID,
			"error":   map[string]any{"code": -32601, "message": "Method not found"},
		})
	}
}

func (s *server) replyInitialize(id, params json.RawMessage) {
	proto := defaultProtocolVersion
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(params, &p) == nil && strings.TrimSpace(p.ProtocolVersion) != "" {
		proto = strings.TrimSpace(p.ProtocolVersion)
	}
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"protocolVersion": proto,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{
				"name":    peerhub.ServerName,
				"version": s.opts.Version,
			},
			"instructions": peerhub.Instructions,
		},
	})
}

func (s *server) forwardToolCall(id, rawMsg []byte) {
	resp, err := s.callCore(rawMsg)
	if err != nil {
		s.writeJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"result": map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			},
		})
		return
	}
	s.writeRaw(resp)
}

func (s *server) callCore(rawMsg []byte) ([]byte, error) {
	conn, br, err := s.dialCoreWithRetry()
	if err != nil {
		return nil, fmt.Errorf("未连接到 Zeta 核心（%v）", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(s.opts.CallTimeout))

	reqBytes, err := json.Marshal(map[string]any{
		"id":      1,
		"method":  "peer.call",
		"host":    s.hostEnv,
		"message": json.RawMessage(rawMsg),
	})
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(reqBytes, '\n')); err != nil {
		return nil, fmt.Errorf("发送 peer.call 失败: %w", err)
	}
	for {
		line, err := readLine(br)
		if err != nil {
			return nil, fmt.Errorf("等待 Zeta 核心应答失败: %w", err)
		}
		var reply struct {
			ID     *int `json:"id"`
			Result *struct {
				Response json.RawMessage `json:"response"`
			} `json:"result"`
			Error string `json:"error"`
		}
		if json.Unmarshal(line, &reply) != nil || reply.ID == nil || *reply.ID != 1 {
			continue
		}
		if reply.Error != "" {
			return nil, errors.New(reply.Error)
		}
		if reply.Result == nil || len(bytes.TrimSpace(reply.Result.Response)) == 0 {
			return nil, errors.New("核心返回空应答")
		}
		return reply.Result.Response, nil
	}
}

func (s *server) dialCoreWithRetry() (net.Conn, *bufio.Reader, error) {
	conn, br, err := s.dialCoreOnce()
	if err == nil {
		return conn, br, nil
	}
	// 仅在建连与 core_hello 握手阶段遇短暂交班重试一次；已发出调用后绝不重发。
	time.Sleep(s.opts.HandoverRetryDelay)
	return s.dialCoreOnce()
}

func (s *server) dialCoreOnce() (net.Conn, *bufio.Reader, error) {
	conn, err := net.DialTimeout("unix", s.paths.Socket, 2*time.Second)
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	br := bufio.NewReaderSize(conn, 64*1024)
	hello, err := readLine(br)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	var h struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(hello, &h) != nil || h.Type != "core_hello" {
		_ = conn.Close()
		return nil, nil, errors.New("core_hello 握手失败")
	}
	_ = conn.SetReadDeadline(time.Time{})
	return conn, br, nil
}

func (s *server) writeJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.writeRaw(b)
}

func (s *server) writeRaw(b []byte) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.stdout == nil {
		return
	}
	_, _ = s.stdout.Write(append(bytes.TrimSpace(b), '\n'))
}
