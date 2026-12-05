// Package codexbridge 把 OpenAI Codex CLI 的 app-server 协议（codex app-server --listen stdio://，JSON-RPC over JSONL）
// 桥接成 Zeta 托管层（zeta_host.sh 与 helper/conv）使用的 stream-json 与 control_request/control_response 协议，
// 并经 mcp-sock 转发手机工具 MCP 请求。
package codexbridge

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

// ClientVersion 是握手时报给 codex app-server 的客户端版本，由 helper/main.go 在启动时设置。
var ClientVersion = "dev"

// rpcMsg 是双向通用的 JSON-RPC 消息。
// codex app-server 线格式省略 "jsonrpc":"2.0" 字段，这里兼容有无 jsonrpc 键的收发。
type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// rpcClient 管理一个 codex app-server 子进程并在 stdio 上做 JSON-RPC 收发。
type rpcClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	writeM sync.Mutex

	seq     atomic.Int64
	pendM   sync.Mutex
	pending map[string]chan rpcMsg

	onNotify  func(method string, params json.RawMessage)
	onRequest func(id json.RawMessage, method string, params json.RawMessage)
	done      chan struct{}
}

// buildAppServerArgs 构造 codex app-server 启动参数；启用手机 MCP 时通过 -c 透传 stdio MCP 服务器配置，不改用户 config.toml。
func buildAppServerArgs(mcpSockPath, helperBin string) []string {
	args := []string{"app-server", "--listen", "stdio://"}
	if mcpSockPath != "" && helperBin != "" {
		args = append(args,
			"-c", fmt.Sprintf("mcp_servers.phone.command=%s", strconv.Quote(helperBin)),
			"-c", fmt.Sprintf("mcp_servers.phone.args=[%s,%s]", strconv.Quote("mcp-sock"), strconv.Quote(mcpSockPath)),
		)
	}
	return args
}

func startAppServer(codexBin, home, cwd, mcpSockPath, helperBin string, stderr io.Writer, onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) (*rpcClient, error) {
	if codexBin == "" {
		codexBin = "codex"
	}
	cmd := exec.Command(codexBin, buildAppServerArgs(mcpSockPath, helperBin)...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	env := os.Environ()
	if home != "" {
		env = replaceEnvHome(env, home)
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return newRPCClient(cmd, stdin, stdout, onNotify, onReq), nil
}

// newRPCClient 用给定读写流创建客户端并启动读循环。
// onNotify 与 onRequest 在读循环上同步回调，调用方只做入队等非阻塞动作，不得在回调里直接调用 call。
func newRPCClient(cmd *exec.Cmd, stdin io.WriteCloser, stdout io.Reader, onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) *rpcClient {
	c := &rpcClient{
		cmd:       cmd,
		stdin:     stdin,
		pending:   map[string]chan rpcMsg{},
		onNotify:  onNotify,
		onRequest: onReq,
		done:      make(chan struct{}),
	}
	go c.readLoop(stdout)
	return c
}

func (c *rpcClient) readLoop(r io.Reader) {
	defer func() {
		if c.cmd != nil {
			_ = c.cmd.Wait()
		}
		c.failAllPending()
	}()
	br := bufio.NewReaderSize(r, 128*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			c.dispatchLine(trimmed)
		}
		if err != nil {
			return
		}
	}
}

func (c *rpcClient) dispatchLine(line []byte) {
	var m rpcMsg
	if json.Unmarshal(line, &m) != nil {
		return
	}
	hasID := len(bytes.TrimSpace(m.ID)) > 0 && string(bytes.TrimSpace(m.ID)) != "null"
	switch {
	case m.Method != "" && hasID:
		if c.onRequest != nil {
			c.onRequest(m.ID, m.Method, m.Params)
		}
	case m.Method != "":
		if c.onNotify != nil {
			c.onNotify(m.Method, m.Params)
		}
	case hasID:
		key := idKey(m.ID)
		c.pendM.Lock()
		ch := c.pending[key]
		delete(c.pending, key)
		c.pendM.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

func (c *rpcClient) failAllPending() {
	c.pendM.Lock()
	select {
	case <-c.done:
	default:
		close(c.done)
	}
	all := c.pending
	c.pending = map[string]chan rpcMsg{}
	c.pendM.Unlock()
	for _, ch := range all {
		ch <- rpcMsg{Error: &rpcError{Code: -32000, Message: "codex app-server exited"}}
	}
}

func (c *rpcClient) initialize() (json.RawMessage, error) {
	raw, err := c.call("initialize", map[string]any{
		"clientInfo": map[string]any{
			"name":    "Zeta",
			"version": ClientVersion,
		},
		"capabilities": map[string]any{
			"experimentalApi": true,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := c.notify("initialized", nil); err != nil {
		return nil, err
	}
	return raw, nil
}

func (c *rpcClient) notify(method string, params any) error {
	select {
	case <-c.done:
		return errors.New("codex app-server exited")
	default:
	}
	var pBytes json.RawMessage
	if params != nil {
		var err error
		pBytes, err = json.Marshal(params)
		if err != nil {
			return err
		}
	}
	return c.sendRaw(rpcMsg{Method: method, Params: pBytes})
}

func (c *rpcClient) call(method string, params any) (json.RawMessage, error) {
	id := c.seq.Add(1)
	rawID := json.RawMessage(strconv.FormatInt(id, 10))
	key := strconv.FormatInt(id, 10)
	ch := make(chan rpcMsg, 1)
	c.pendM.Lock()
	select {
	case <-c.done:
		c.pendM.Unlock()
		return nil, errors.New("codex app-server exited")
	default:
	}
	c.pending[key] = ch
	c.pendM.Unlock()

	var pBytes json.RawMessage
	if params != nil {
		var err error
		pBytes, err = json.Marshal(params)
		if err != nil {
			c.pendM.Lock()
			delete(c.pending, key)
			c.pendM.Unlock()
			return nil, err
		}
	}
	if err := c.sendRaw(rpcMsg{ID: rawID, Method: method, Params: pBytes}); err != nil {
		c.pendM.Lock()
		delete(c.pending, key)
		c.pendM.Unlock()
		return nil, err
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, errors.New(resp.Error.Message)
		}
		return resp.Result, nil
	case <-c.done:
		return nil, errors.New("codex app-server exited")
	}
}

func (c *rpcClient) reply(id json.RawMessage, result any) error {
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return c.sendRaw(rpcMsg{ID: id, Result: b})
}

func (c *rpcClient) replyError(id json.RawMessage, code int, message string) error {
	return c.sendRaw(rpcMsg{ID: id, Error: &rpcError{Code: code, Message: message}})
}

func (c *rpcClient) sendRaw(msg rpcMsg) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.writeM.Lock()
	defer c.writeM.Unlock()
	_, err = c.stdin.Write(b)
	return err
}

func (c *rpcClient) close() {
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Signal(syscall.SIGTERM)
	}
}

func idKey(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return "s:" + s
	}
	return string(bytes.TrimSpace(raw))
}

func replaceEnvHome(env []string, home string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "HOME=") {
			out = append(out, kv)
		}
	}
	return append(out, "HOME="+home)
}
