// Package agybridge 把 Antigravity CLI 的 ACP 协议（agy acp --process-per-session，JSON-RPC 2.0）
// 桥接成 Zeta 托管层（helper/host 的 host-run 与 helper/conv）使用的 stream-json 与 control_request/control_response 协议，
// 并提供无端口 Unix 套接字的手机工具 MCP 转发（mcp-sock）。桥接在 host-run 进程里运行（RunWithOptions，由 helper/main.go 的 runHostDaemon 接入）。
package agybridge

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/locales"
)

// rpcMsg 是双向通用的 JSON-RPC 2.0 消息。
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

// acpClient 负责起一个 agy acp --process-per-session 子进程并做 JSON-RPC 2.0 收发。
type acpClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	writeM sync.Mutex

	seq          atomic.Int64
	pendM        sync.Mutex
	pending      map[string]chan rpcMsg
	lateHandlers map[string]func(rpcMsg)

	onNotify  func(method string, params json.RawMessage)
	onRequest func(id json.RawMessage, method string, params json.RawMessage)
	done      chan struct{}
	closeOnce sync.Once
	closedCh  chan struct{}
}

func buildACPArgs(extraDirs []string, agent string, sandbox bool) []string {
	args := []string{"acp", "--process-per-session"}
	for _, d := range extraDirs {
		if d != "" {
			args = append(args, "--add-dir", d)
		}
	}
	if agent != "" {
		args = append(args, "--agent", agent)
	}
	if sandbox {
		args = append(args, "--sandbox")
	}
	return args
}

func startACP(agyBin, home, cwd string, extraDirs []string, agent string, sandbox bool, stderr io.Writer, onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) (*acpClient, error) {
	if agyBin == "" {
		agyBin = "agy"
	}
	cmd := exec.Command(agyBin, buildACPArgs(extraDirs, agent, sandbox)...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	env := append(os.Environ(), "BROWSER=true")
	if home != "" {
		env = bridgekit.ReplaceEnvHome(env, home)
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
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
	return newACPClient(cmd, stdin, stdout, onNotify, onReq), nil
}

// newACPClient 用给定的读写流创建 ACP 客户端并启动读循环。
// onNotify 与 onRequest 在读循环上按到达顺序同步回调，调用方只做入队等非阻塞动作，不得在回调里直接调用 call。
func newACPClient(cmd *exec.Cmd, stdin io.WriteCloser, stdout io.Reader, onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) *acpClient {
	c := &acpClient{
		cmd:          cmd,
		stdin:        stdin,
		pending:      map[string]chan rpcMsg{},
		lateHandlers: map[string]func(rpcMsg){},
		onNotify:     onNotify,
		onRequest:    onReq,
		done:         make(chan struct{}),
		closedCh:     make(chan struct{}),
	}
	go c.readLoop(stdout)
	return c
}

func (c *acpClient) readLoop(r io.Reader) {
	defer func() {
		if c.cmd != nil {
			_ = c.cmd.Wait()
		}
		c.failAllPending()
		close(c.done)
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

func (c *acpClient) dispatchLine(line []byte) {
	var m rpcMsg
	if json.Unmarshal(line, &m) != nil {
		return
	}
	switch {
	case m.Method != "" && len(m.ID) > 0 && string(m.ID) != "null":
		if c.onRequest != nil {
			c.onRequest(m.ID, m.Method, m.Params)
		}
	case m.Method != "":
		if c.onNotify != nil {
			c.onNotify(m.Method, m.Params)
		}
	case len(m.ID) > 0:
		key := idKey(m.ID)
		c.pendM.Lock()
		ch := c.pending[key]
		delete(c.pending, key)
		var onLate func(rpcMsg)
		if ch == nil {
			onLate = c.lateHandlers[key]
			delete(c.lateHandlers, key)
		}
		c.pendM.Unlock()
		if ch != nil {
			ch <- m
		} else if onLate != nil {
			go onLate(m)
		}
	}
}

func (c *acpClient) failAllPending() {
	c.pendM.Lock()
	all := c.pending
	c.pending = map[string]chan rpcMsg{}
	c.lateHandlers = map[string]func(rpcMsg){}
	c.pendM.Unlock()
	for _, ch := range all {
		ch <- rpcMsg{Error: &rpcError{Code: -32000, Message: "agy acp exited"}}
	}
}

func (c *acpClient) notify(method string, params any) error {
	select {
	case <-c.done:
		return errors.New("agy acp exited")
	default:
	}
	pBytes, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.sendRaw(rpcMsg{JSONRPC: "2.0", Method: method, Params: pBytes})
}

// 管理类 ACP RPC 的默认超时，防止 agy acp 挂死永久阻塞配置队列或清理流程；
// session/prompt 是一整轮对话执行，不设超时。测试里可改短。
var (
	rpcTimeoutInitialize   = 30 * time.Second
	rpcTimeoutSessionOpen  = 30 * time.Second
	rpcTimeoutSetConfig    = 15 * time.Second
	rpcTimeoutSessionClose = 5 * time.Second
	acpCloseGrace          = 2 * time.Second
	acpKillWait            = 2 * time.Second
)

func defaultRPCTimeout(method string) time.Duration {
	switch method {
	case "initialize":
		return rpcTimeoutInitialize
	case "session/new", "session/resume", "session/fork":
		return rpcTimeoutSessionOpen
	case "session/set_config_option":
		return rpcTimeoutSetConfig
	case "session/close":
		return rpcTimeoutSessionClose
	default:
		return 0
	}
}

func (c *acpClient) call(method string, params any) (json.RawMessage, error) {
	return c.callWithLateHandler(method, params, defaultRPCTimeout(method), nil)
}

func (c *acpClient) callWithLateHandler(method string, params any, timeout time.Duration, onLate func(rpcMsg)) (json.RawMessage, error) {
	id := c.seq.Add(1)
	rawID := json.RawMessage(strconv.FormatInt(id, 10))
	key := strconv.FormatInt(id, 10)
	ch := make(chan rpcMsg, 1)
	c.pendM.Lock()
	select {
	case <-c.done:
		c.pendM.Unlock()
		return nil, errors.New("agy acp exited")
	default:
	}
	c.pending[key] = ch
	c.pendM.Unlock()

	pBytes, err := json.Marshal(params)
	if err != nil {
		c.pendM.Lock()
		delete(c.pending, key)
		c.pendM.Unlock()
		return nil, err
	}
	if err := c.sendRaw(rpcMsg{JSONRPC: "2.0", ID: rawID, Method: method, Params: pBytes}); err != nil {
		c.pendM.Lock()
		delete(c.pending, key)
		c.pendM.Unlock()
		return nil, err
	}
	var timeoutCh <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, errors.New(resp.Error.Message)
		}
		return resp.Result, nil
	case <-timeoutCh:
		c.pendM.Lock()
		_, stillPending := c.pending[key]
		delete(c.pending, key)
		if stillPending && onLate != nil {
			if c.lateHandlers == nil {
				c.lateHandlers = map[string]func(rpcMsg){}
			}
			c.lateHandlers[key] = onLate
		}
		c.pendM.Unlock()
		if !stillPending && onLate != nil {
			go onLate(<-ch)
		}
		return nil, fmt.Errorf("agy acp %s timed out after %s", method, timeout)
	}
}

// ClientVersion 是 CLI 入口（Run）与 ProbeModels 握手时报给 agy 的默认客户端版本；
// 进程内调用优先使用 RunOptions.ClientVersion。
var ClientVersion = "dev"

// minAgyVersion：agy acp 在 1.5.1 之前按客户端名字限制模型，只对 Zed 等编辑器开放第三方模型；
// 从这个版本起，报 Zeta 的名字也能用全部模型。
var (
	minAgyVersion      = [3]int{1, 5, 1}
	minAgyVersionLabel = "1.5.1"
	semverTriplet      = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)`)
)

// initialize 用 Zeta 的名字握手，并要求 agy 报的版本（agentInfo.version）不低于 minAgyVersion。
func (c *acpClient) initialize(clientVersion string, caps map[string]any) (json.RawMessage, error) {
	raw, err := c.call("initialize", map[string]any{
		"protocolVersion":    1,
		"clientInfo":         map[string]any{"name": "Zeta", "version": cmp.Or(clientVersion, "dev")},
		"clientCapabilities": caps,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		AgentInfo struct {
			Version string `json:"version"`
		} `json:"agentInfo"`
	}
	_ = json.Unmarshal(raw, &res)
	version := strings.TrimSpace(res.AgentInfo.Version)
	if version == "" {
		return nil, locales.Err("errAgyVersionUnknown", "min", minAgyVersionLabel)
	}
	if !agyVersionAtLeast(version, minAgyVersion) {
		return nil, locales.Err("errAgyTooOld", "version", version, "min", minAgyVersionLabel)
	}
	return raw, nil
}

// agyVersionAtLeast：version 里第一个 x.y.z 不低于 min；读不出 x.y.z 时为假。
func agyVersionAtLeast(version string, min [3]int) bool {
	m := semverTriplet.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	for i := range 3 {
		n, _ := strconv.Atoi(m[i+1])
		if n != min[i] {
			return n > min[i]
		}
	}
	return true
}

func (c *acpClient) reply(id json.RawMessage, result any) error {
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return c.sendRaw(rpcMsg{JSONRPC: "2.0", ID: id, Result: b})
}

func (c *acpClient) replyError(id json.RawMessage, code int, message string) error {
	return c.sendRaw(rpcMsg{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}})
}

func (c *acpClient) sendRaw(msg rpcMsg) error {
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

func (c *acpClient) close() {
	c.closeOnce.Do(func() {
		defer close(c.closedCh)
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		if c.cmd == nil || c.cmd.Process == nil {
			return
		}
		select {
		case <-c.done:
			return
		default:
		}
		pid := c.cmd.Process.Pid
		if pid > 0 {
			_ = syscall.Kill(-pid, syscall.SIGTERM)
		}
		_ = c.cmd.Process.Signal(syscall.SIGTERM)
		timer := time.NewTimer(acpCloseGrace)
		defer timer.Stop()
		select {
		case <-c.done:
			return
		case <-timer.C:
		}
		if pid > 0 {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
		_ = c.cmd.Process.Kill()
		killTimer := time.NewTimer(acpKillWait)
		defer killTimer.Stop()
		select {
		case <-c.done:
		case <-killTimer.C:
		}
	})
	if c.closedCh != nil {
		<-c.closedCh
	}
}

func idKey(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return "s:" + s
	}
	return string(bytes.TrimSpace(raw))
}
