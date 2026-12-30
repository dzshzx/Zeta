package bridgekit

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

const (
	defaultRPCCloseGrace = 2 * time.Second
	defaultRPCKillWait   = 2 * time.Second
)

// RPCMessage 是双向通用的 JSON-RPC 消息；JSONRPC 字段按客户端配置选择填充或省略。
type RPCMessage struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError 是 JSON-RPC 错误载荷。
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// ClientConfig 控制双向 JSON-RPC stdio 客户端的行为。
type ClientConfig struct {
	// Name 用于退出与超时报错文案（如 "agy acp"、"codex app-server"），默认 "rpc"。
	Name string
	// JSONRPC2 为真时出站消息自动填充 "jsonrpc":"2.0"；为假时省略。
	JSONRPC2 bool
	// DefaultTimeout 按方法名返回默认调用超时；nil 或返回值 <=0 表示不设默认超时。
	DefaultTimeout func(method string) time.Duration
	// CloseGrace 与 KillWait 控制 Close 时 SIGTERM -> SIGKILL 的等待时限；<=0 使用默认值 2s。
	CloseGrace time.Duration
	KillWait   time.Duration
	// OnNotify 与 OnRequest 在读循环上按到达顺序同步回调，调用方只做非阻塞入队，不得在回调中同步 Call。
	OnNotify  func(method string, params json.RawMessage)
	OnRequest func(id json.RawMessage, method string, params json.RawMessage)
}

// StartConfig 描述启动子进程 JSON-RPC 服务端的参数。Bin 按 exec.Command 的规则查找，调用方要先解析好（见 harnessdef.LookCLI）；
// Home 非空时子进程的 HOME 换成它，PATH 末尾补上它的 .local/bin。
type StartConfig struct {
	Bin    string
	Args   []string
	Cwd    string
	Home   string
	Env    []string
	Stderr io.Writer
	Client ClientConfig
}

// Client 管理一对 stdio 流（可选绑定独立进程组子进程）上的双向 JSON-RPC 收发，
// 支持调用超时、迟到应答回收与进程组优雅强杀。
type Client struct {
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	writeM     sync.Mutex
	name       string
	jsonrpc2   bool
	timeoutOf  func(method string) time.Duration
	closeGrace time.Duration
	killWait   time.Duration

	seq          atomic.Int64
	pendM        sync.Mutex
	pending      map[string]pendingCall
	lateHandlers map[string]func(RPCMessage)

	onNotify  func(method string, params json.RawMessage)
	onRequest func(id json.RawMessage, method string, params json.RawMessage)
	done      chan struct{}
	closeOnce sync.Once
	closedCh  chan struct{}
}

// StartClient 在独立进程组（Setpgid）中启动子进程并创建对应的 JSON-RPC 客户端。
func StartClient(cfg StartConfig) (*Client, error) {
	cmd := exec.Command(cfg.Bin, cfg.Args...)
	if cfg.Cwd != "" {
		cmd.Dir = cfg.Cwd
	}
	env := append(os.Environ(), cfg.Env...)
	if cfg.Home != "" {
		env = ReplaceEnvHome(env, cfg.Home)
		env = harnessdef.EnvWithLocalBin(env, cfg.Home)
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
	cmd.Stderr = cfg.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return newClient(cmd, stdin, stdout, cfg.Client), nil
}

// NewClient 基于内存管道或自定义读写流创建 JSON-RPC 客户端，供进程内测试与自定义传输使用。
// stdout 为 nil 时不启动读循环且 Done 立即处于已关闭状态（仅用于只写桩）。
func NewClient(stdin io.WriteCloser, stdout io.Reader, cfg ClientConfig) *Client {
	return newClient(nil, stdin, stdout, cfg)
}

func newClient(cmd *exec.Cmd, stdin io.WriteCloser, stdout io.Reader, cfg ClientConfig) *Client {
	grace := cfg.CloseGrace
	if grace <= 0 {
		grace = defaultRPCCloseGrace
	}
	killWait := cfg.KillWait
	if killWait <= 0 {
		killWait = defaultRPCKillWait
	}
	c := &Client{
		cmd:          cmd,
		stdin:        stdin,
		name:         cmp.Or(cfg.Name, "rpc"),
		jsonrpc2:     cfg.JSONRPC2,
		timeoutOf:    cfg.DefaultTimeout,
		closeGrace:   grace,
		killWait:     killWait,
		pending:      map[string]pendingCall{},
		lateHandlers: map[string]func(RPCMessage){},
		onNotify:     cfg.OnNotify,
		onRequest:    cfg.OnRequest,
		done:         make(chan struct{}),
		closedCh:     make(chan struct{}),
	}
	if stdout == nil {
		close(c.done)
		return c
	}
	go c.readLoop(stdout)
	return c
}

// Done 在读循环结束且子进程（若有）已回收后关闭。
func (c *Client) Done() <-chan struct{} {
	if c == nil {
		return nil
	}
	return c.done
}

func (c *Client) exitedMessage() string {
	return c.name + " exited"
}

func (c *Client) jsonrpcField() string {
	if c.jsonrpc2 {
		return "2.0"
	}
	return ""
}

func (c *Client) defaultTimeout(method string) time.Duration {
	if c.timeoutOf == nil {
		return 0
	}
	return c.timeoutOf(method)
}

func (c *Client) readLoop(r io.Reader) {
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

func (c *Client) dispatchLine(line []byte) {
	var m RPCMessage
	if json.Unmarshal(line, &m) != nil {
		return
	}
	trimmedID := bytes.TrimSpace(m.ID)
	hasID := len(trimmedID) > 0 && string(trimmedID) != "null"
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
		key := IDKey(m.ID)
		c.pendM.Lock()
		p, ok := c.pending[key]
		delete(c.pending, key)
		var onLate func(RPCMessage)
		if !ok {
			onLate = c.lateHandlers[key]
			delete(c.lateHandlers, key)
		}
		c.pendM.Unlock()
		if ok {
			p.deliver(m)
		} else if onLate != nil {
			go onLate(m)
		}
	}
}

func (c *Client) failAllPending() {
	c.pendM.Lock()
	select {
	case <-c.done:
	default:
		close(c.done)
	}
	all := c.pending
	c.pending = map[string]pendingCall{}
	c.lateHandlers = map[string]func(RPCMessage){}
	c.pendM.Unlock()
	msg := c.exitedMessage()
	for _, p := range all {
		// 仍在读循环协程上：进程退出排在它此前的全部输出之后，按序应答的回调也照此顺序触发。
		p.deliver(RPCMessage{Error: &RPCError{Code: -32000, Message: msg}})
	}
}

type pendingCall struct {
	ch      chan RPCMessage
	onReply func(json.RawMessage, error)
}

func (p pendingCall) deliver(m RPCMessage) {
	if p.onReply != nil {
		p.onReply(replyOf(m))
	}
	p.ch <- m
}

func replyOf(m RPCMessage) (json.RawMessage, error) {
	if m.Error != nil {
		return nil, errors.New(m.Error.Message)
	}
	return m.Result, nil
}

// Notify 发送无 id 的单向 JSON-RPC 通知。
func (c *Client) Notify(method string, params any) error {
	select {
	case <-c.done:
		return errors.New(c.exitedMessage())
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
	return c.sendRaw(RPCMessage{JSONRPC: c.jsonrpcField(), Method: method, Params: pBytes})
}

// Call 按客户端 DefaultTimeout 发起 JSON-RPC 请求并等待应答。
func (c *Client) Call(method string, params any) (json.RawMessage, error) {
	return c.CallWithTimeout(method, params, c.defaultTimeout(method), nil)
}

// CallOrdered 与 Call 相同，但应答到达时先在读循环协程上同步调用 onReply，再唤醒调用协程。
// 读循环也是 OnNotify 的回调协程，所以 onReply 与通知严格按子进程输出顺序触发；
// 调用协程醒来的早晚不影响次序。onReply 恰好调用一次，且在 CallOrdered 返回前完成：
// 没收到应答就失败（进程已退出、发送失败、超时）时由调用协程补调。onReply 与 OnNotify 一样只做非阻塞入队。
func (c *Client) CallOrdered(method string, params any, onReply func(json.RawMessage, error)) (json.RawMessage, error) {
	return c.call(method, params, c.defaultTimeout(method), nil, onReply)
}

// CallWithTimeout 以显式超时与可选迟到应答处理器发起 JSON-RPC 请求。
// 若超时后对端仍发回该请求 ID 的应答，客户端会在独立 goroutine 中回调 onLate，避免阻塞读循环并方便清理孤立远端资源。
func (c *Client) CallWithTimeout(method string, params any, timeout time.Duration, onLate func(RPCMessage)) (json.RawMessage, error) {
	return c.call(method, params, timeout, onLate, nil)
}

// CallContext 以受 ctx 控制的生命周期发起 JSON-RPC 请求。
// 若 ctx 在发送前已取消，则直接返回 ctx.Err()，不发送请求也不调用 onCancel。
// 若等待应答期间 ctx 取消或超时（timeout > 0），仅当请求仍在 pending 表中时调用一次 onCancel(requestID)；
// 若应答已先到达则直接返回应答且不调用 onCancel。
func (c *Client) CallContext(ctx context.Context, method string, params any, timeout time.Duration, onCancel func(requestID int64)) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id := c.seq.Add(1)
	rawID := json.RawMessage(strconv.FormatInt(id, 10))
	key := strconv.FormatInt(id, 10)
	ch := make(chan RPCMessage, 1)

	var pBytes json.RawMessage
	if params != nil {
		var err error
		if pBytes, err = json.Marshal(params); err != nil {
			return nil, err
		}
	}

	c.pendM.Lock()
	select {
	case <-c.done:
		c.pendM.Unlock()
		return nil, errors.New(c.exitedMessage())
	default:
	}
	if err := ctx.Err(); err != nil {
		c.pendM.Unlock()
		return nil, err
	}
	c.pending[key] = pendingCall{ch: ch}
	c.pendM.Unlock()

	if err := c.sendRawContext(ctx, RPCMessage{JSONRPC: c.jsonrpcField(), ID: rawID, Method: method, Params: pBytes}); err != nil {
		c.pendM.Lock()
		_, stillPending := c.pending[key]
		delete(c.pending, key)
		c.pendM.Unlock()
		if !stillPending {
			return replyOf(<-ch)
		}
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
		return replyOf(resp)
	case <-ctx.Done():
		return c.cancelPendingCall(key, id, ch, onCancel, ctx.Err())
	case <-timeoutCh:
		return c.cancelPendingCall(key, id, ch, onCancel, fmt.Errorf("%s %s timed out after %s", c.name, method, timeout))
	}
}

func (c *Client) cancelPendingCall(key string, id int64, ch chan RPCMessage, onCancel func(requestID int64), cancelErr error) (json.RawMessage, error) {
	c.pendM.Lock()
	_, stillPending := c.pending[key]
	delete(c.pending, key)
	c.pendM.Unlock()
	if !stillPending {
		return replyOf(<-ch)
	}
	if onCancel != nil {
		onCancel(id)
	}
	return nil, cancelErr
}

func (c *Client) call(method string, params any, timeout time.Duration, onLate func(RPCMessage), onReply func(json.RawMessage, error)) (json.RawMessage, error) {
	fail := func(err error) (json.RawMessage, error) {
		if onReply != nil {
			onReply(nil, err)
		}
		return nil, err
	}
	id := c.seq.Add(1)
	rawID := json.RawMessage(strconv.FormatInt(id, 10))
	key := strconv.FormatInt(id, 10)
	ch := make(chan RPCMessage, 1)

	var pBytes json.RawMessage
	if params != nil {
		var err error
		if pBytes, err = json.Marshal(params); err != nil {
			return fail(err)
		}
	}

	c.pendM.Lock()
	select {
	case <-c.done:
		c.pendM.Unlock()
		return fail(errors.New(c.exitedMessage()))
	default:
	}
	c.pending[key] = pendingCall{ch: ch, onReply: onReply}
	c.pendM.Unlock()

	if err := c.sendRaw(RPCMessage{JSONRPC: c.jsonrpcField(), ID: rawID, Method: method, Params: pBytes}); err != nil {
		c.pendM.Lock()
		_, stillPending := c.pending[key]
		delete(c.pending, key)
		c.pendM.Unlock()
		if !stillPending {
			// 读循环已取走这一项（进程刚好退出），由它负责回调，这里按它交付的结果返回，保持回调与返回值一致。
			return replyOf(<-ch)
		}
		return fail(err)
	}
	var timeoutCh <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}
	select {
	case resp := <-ch:
		return replyOf(resp)
	case <-timeoutCh:
		return c.afterTimeout(key, ch, method, timeout, onLate, onReply)
	}
}

func (c *Client) afterTimeout(key string, ch chan RPCMessage, method string, timeout time.Duration, onLate func(RPCMessage), onReply func(json.RawMessage, error)) (json.RawMessage, error) {
	c.pendM.Lock()
	_, stillPending := c.pending[key]
	delete(c.pending, key)
	if stillPending && onLate != nil {
		if c.lateHandlers == nil {
			c.lateHandlers = map[string]func(RPCMessage){}
		}
		c.lateHandlers[key] = onLate
	}
	c.pendM.Unlock()
	if !stillPending {
		if onReply != nil {
			// 读循环已回调 onReply，等它交付后按到达的应答返回，保持回调与返回值一致。
			return replyOf(<-ch)
		}
		if onLate != nil {
			go onLate(<-ch)
		}
	}
	err := fmt.Errorf("%s %s timed out after %s", c.name, method, timeout)
	if onReply != nil {
		onReply(nil, err)
	}
	return nil, err
}

// Reply 向对端发来的 JSON-RPC 请求回复成功结果。
func (c *Client) Reply(id json.RawMessage, result any) error {
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return c.sendRaw(RPCMessage{JSONRPC: c.jsonrpcField(), ID: id, Result: b})
}

// ReplyError 向对端发来的 JSON-RPC 请求回复错误。
func (c *Client) ReplyError(id json.RawMessage, code int, message string) error {
	return c.sendRaw(RPCMessage{JSONRPC: c.jsonrpcField(), ID: id, Error: &RPCError{Code: code, Message: message}})
}

func (c *Client) sendRaw(msg RPCMessage) error {
	return c.sendRawContext(context.Background(), msg)
}

func (c *Client) sendRawContext(ctx context.Context, msg RPCMessage) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	c.writeM.Lock()
	defer c.writeM.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err = c.stdin.Write(b)
	return err
}

// Close 幂等关闭写端并优雅终止子进程组（SIGTERM -> CloseGrace -> SIGKILL -> KillWait），
// 并发调用均阻塞到清理完毕后返回。
func (c *Client) Close() {
	if c == nil {
		return
	}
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
		timer := time.NewTimer(c.closeGrace)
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
		killTimer := time.NewTimer(c.killWait)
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

// IDKey 把 JSON-RPC id 规范化为可哈希的 map 键，区分字符串与数字 ID。
func IDKey(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return "s:" + s
	}
	return string(bytes.TrimSpace(raw))
}
