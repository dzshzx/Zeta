// Package harness 提供 Antigravity（AGY 首优）及多引擎契约测试共用的隔离 HOME、
// 外部 CLI 探测与纯 Go fakeagy ACP 驱动器。
package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/proctest"
	"github.com/dzshzx/Zeta/helper/internal/testfs"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

// SearchPath 包含 ~/.local/bin 与现有 PATH。
func SearchPath() string {
	home, _ := os.UserHomeDir()
	path := os.Getenv("PATH")
	if home == "" {
		return path
	}
	localBin := filepath.Join(home, ".local", "bin")
	if path == "" {
		return localBin
	}
	return localBin + ":" + path
}

// LookPath 在 SearchPath 中查找可执行命令并返回其绝对路径。
func LookPath(command string) (string, bool) {
	for _, dir := range strings.Split(SearchPath(), ":") {
		if dir == "" {
			continue
		}
		full := filepath.Join(dir, command)
		info, err := os.Stat(full)
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			if abs, err := filepath.Abs(full); err == nil {
				return abs, true
			}
			return full, true
		}
	}
	return "", false
}

// OnPath 检查命令是否在 SearchPath 中可执行。
func OnPath(command string) bool {
	_, ok := LookPath(command)
	return ok
}

// RequireLiveCLIEnv 设为 1 时启用依赖真实上游 CLI 的测试；缺命令时即使在 CI 下也不跳过。
const RequireLiveCLIEnv = "ZETA_REQUIRE_LIVE_CLI"

// LiveCLIEnabled 仅在显式设置 ZETA_REQUIRE_LIVE_CLI=1 时返回 true，作为真实上游 CLI 测试的唯一开关。
func LiveCLIEnabled() bool {
	return os.Getenv(RequireLiveCLIEnv) == "1"
}

// Require 缺依赖时本机失败；在 CI 环境下且未设 ZETA_REQUIRE_LIVE_CLI=1 时跳过并打印一行。
func Require(t *testing.T, what string, present bool) {
	t.Helper()
	if present {
		return
	}
	if skipMissingDepInCI() {
		t.Skipf("CI 上缺 %s", what)
	}
	t.Fatalf("缺 %s：本机测试要它，装上再跑（只在 CI 里跳过）", what)
}

func skipMissingDepInCI() bool {
	return os.Getenv("CI") != "" && !LiveCLIEnabled()
}

// RequireLiveCLI 仅在 ZETA_REQUIRE_LIVE_CLI=1 时按 PATH 与 ~/.local/bin 查找真实上游 CLI，
// 并读一次版本环境变量以在升级后失效 Go 测试缓存；未开启时一律跳过，开启后缺少命令即失败。
func RequireLiveCLI(t *testing.T, name, versionEnv string) string {
	t.Helper()
	if !LiveCLIEnabled() {
		t.Skipf("跳过真实 %s CLI 测试（仅在 %s=1 时运行）", name, RequireLiveCLIEnv)
	}
	if versionEnv != "" {
		_ = os.Getenv(versionEnv)
	}
	bin, err := harnessdef.FindCLI(name)
	Require(t, name+" CLI", err == nil)
	return bin
}

// InitHome 建临时隔离 HOME（含 .gemini/antigravity-cli、.gemini/config、proj 与空 settings.json），不注册进程清理。
func InitHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if realDir, err := filepath.EvalSymlinks(dir); err == nil {
		dir = realDir
	}
	for _, sub := range []string{
		filepath.Join(".gemini", "antigravity-cli"),
		filepath.Join(".gemini", "config"),
		"proj",
	} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	WriteFile(t, filepath.Join(dir, ".gemini", "antigravity-cli", "settings.json"), "{}", 0o600)
	testfs.PinProjectRoot(t, filepath.Join(dir, "proj"))
	return dir
}

// NewHome 建临时隔离 HOME，并在收尾时清理仍占用该目录的子进程。
func NewHome(t *testing.T) string {
	t.Helper()
	dir := InitHome(t)
	t.Cleanup(func() {
		proctest.KillUsing(t, dir)
	})
	return dir
}

// WriteFile 写文件并自动创建父目录。
func WriteFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// WaitUntil 限时轮询等待 cond 成立。
func WaitUntil(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

// ParseObj 解析 JSON 对象字符串。
func ParseObj(line string) (map[string]any, bool) {
	var m map[string]any
	if json.Unmarshal([]byte(line), &m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

// MustJSON 将任意值编码为紧凑 JSON 字符串。
func MustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// Str 读取对象中的字符串字段。
func Str(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

// Obj 读取对象中的子对象字段。
func Obj(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

// Arr 读取对象中的数组字段。
func Arr(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	v, _ := m[key].([]any)
	return v
}

// ACPMessage 是 fakeagy 服务端向测试客户端发出的单条 JSON-RPC 消息（响应、通知或反向请求）。
type ACPMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *ACPError       `json:"error,omitempty"`
}

// ACPError 是 JSON-RPC 错误载荷。
type ACPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// FakeAgyDriver 在进程内直接驱动纯 Go fakeagy ACP 服务端，用于 AGY 首优契约测试。
type FakeAgyDriver struct {
	t      *testing.T
	Home   string
	Cwd    string
	Server *fakeagy.Server

	cancel  context.CancelFunc
	writeMu sync.Mutex
	inW     *io.PipeWriter
	nextID  atomic.Int64

	pendMu  sync.Mutex
	pending map[string]chan ACPMessage

	Notifications chan ACPMessage
	Requests      chan ACPMessage
	done          chan error
}

// StartFakeAgy 在隔离 HOME 内启动一个纯 Go fakeagy ACP 服务并返回测试驱动器。
func StartFakeAgy(t *testing.T, cfg fakeagy.Config) *FakeAgyDriver {
	t.Helper()
	if cfg.Home == "" {
		cfg.Home = InitHome(t)
	}
	if cfg.Cwd == "" {
		cfg.Cwd = filepath.Join(cfg.Home, "proj")
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())

	srv := fakeagy.NewServer(cfg, inR, outW)
	d := &FakeAgyDriver{
		t:             t,
		Home:          cfg.Home,
		Cwd:           cfg.Cwd,
		Server:        srv,
		cancel:        cancel,
		inW:           inW,
		pending:       map[string]chan ACPMessage{},
		Notifications: make(chan ACPMessage, 512),
		Requests:      make(chan ACPMessage, 64),
		done:          make(chan error, 1),
	}

	go func() {
		err := srv.Serve(ctx)
		_ = outW.Close()
		d.done <- err
	}()
	go d.readLoop(outR)

	t.Cleanup(func() {
		cancel()
		_ = inW.Close()
		_ = inR.Close()
		_ = outR.Close()
		select {
		case <-d.done:
		case <-time.After(3 * time.Second):
		}
	})
	return d
}

func (d *FakeAgyDriver) readLoop(r io.Reader) {
	br := bufio.NewReaderSize(r, 256*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var msg ACPMessage
			if json.Unmarshal(trimmed, &msg) == nil {
				switch {
				case msg.Method != "" && len(bytes.TrimSpace(msg.ID)) > 0:
					d.Requests <- msg
				case msg.Method != "":
					d.Notifications <- msg
				case len(bytes.TrimSpace(msg.ID)) > 0:
					key := string(bytes.TrimSpace(msg.ID))
					d.pendMu.Lock()
					ch := d.pending[key]
					delete(d.pending, key)
					d.pendMu.Unlock()
					if ch != nil {
						ch <- msg
					}
				}
			}
		}
		if err != nil {
			close(d.Notifications)
			close(d.Requests)
			return
		}
	}
}

func (d *FakeAgyDriver) sendRaw(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err = d.inW.Write(append(b, '\n'))
	return err
}

// CallAsync 发起一个 JSON-RPC 请求并返回等待应答的通道。
func (d *FakeAgyDriver) CallAsync(method string, params any) <-chan ACPMessage {
	d.t.Helper()
	id := d.nextID.Add(1)
	key := fmt.Sprintf("%d", id)
	ch := make(chan ACPMessage, 1)
	d.pendMu.Lock()
	d.pending[key] = ch
	d.pendMu.Unlock()
	if err := d.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		d.t.Fatalf("send %s: %v", method, err)
	}
	return ch
}

// Call 发起同步 JSON-RPC 请求并校验无错误返回。
func (d *FakeAgyDriver) Call(method string, params any) map[string]any {
	d.t.Helper()
	ch := d.CallAsync(method, params)
	select {
	case msg := <-ch:
		if msg.Error != nil {
			d.t.Fatalf("%s error (%d): %s", method, msg.Error.Code, msg.Error.Message)
		}
		var out map[string]any
		if len(bytes.TrimSpace(msg.Result)) > 0 {
			if err := json.Unmarshal(msg.Result, &out); err != nil {
				d.t.Fatalf("%s unmarshal result %s: %v", method, msg.Result, err)
			}
		}
		return out
	case <-time.After(5 * time.Second):
		d.t.Fatalf("timeout waiting for %s response", method)
		return nil
	}
}

// Notify 发送不带 id 的 JSON-RPC 通知（如 session/cancel）。
func (d *FakeAgyDriver) Notify(method string, params any) {
	d.t.Helper()
	if err := d.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	}); err != nil {
		d.t.Fatalf("notify %s: %v", method, err)
	}
}

// Reply 发送对服务端反向请求（permission / elicitation）的 JSON-RPC 应答。
func (d *FakeAgyDriver) Reply(id json.RawMessage, result any) {
	d.t.Helper()
	if err := d.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	}); err != nil {
		d.t.Fatalf("reply %s: %v", string(id), err)
	}
}

// Initialize 执行 ACP initialize 握手并返回结果对象。
func (d *FakeAgyDriver) Initialize() map[string]any {
	d.t.Helper()
	return d.Call("initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]any{"name": "zeta-contract-test", "version": "test"},
	})
}

// NewSession 创建新的 ACP 会话并返回 sessionId 与完整响应。
func (d *FakeAgyDriver) NewSession(cwd string) (string, map[string]any) {
	d.t.Helper()
	if cwd == "" {
		cwd = d.Cwd
	}
	res := d.Call("session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	})
	sid := Str(res, "sessionId")
	if sid == "" {
		d.t.Fatalf("session/new missing sessionId: %+v", res)
	}
	return sid, res
}

// PromptAsync 向指定会话发起一轮对话。
func (d *FakeAgyDriver) PromptAsync(sessionID, text string) <-chan ACPMessage {
	d.t.Helper()
	return d.CallAsync("session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]any{{"type": "text", "text": text}},
	})
}

// DrainNotifications 读取截至 promptCh 完成前（及短缓冲内）收到的全部 session/update 通知，
// 同时将所有反向请求交给 onRequest 回调处理。
func (d *FakeAgyDriver) RunTurn(sessionID, text string, onRequest func(ACPMessage)) (ACPMessage, []map[string]any) {
	d.t.Helper()
	resCh := d.PromptAsync(sessionID, text)
	var updates []map[string]any
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()

	for {
		select {
		case req, ok := <-d.Requests:
			if !ok {
				d.t.Fatal("requests channel closed mid-turn")
			}
			if onRequest == nil {
				d.t.Fatalf("unexpected server request %s: %s", req.Method, string(req.Params))
			}
			onRequest(req)
		case note, ok := <-d.Notifications:
			if !ok {
				d.t.Fatal("notifications channel closed mid-turn")
			}
			if note.Method == "session/update" {
				if m, ok := ParseObj(string(note.Params)); ok {
					updates = append(updates, m)
				}
			}
		case res := <-resCh:
			// 把已经在管道里排队的通知读完。
			for {
				select {
				case note, ok := <-d.Notifications:
					if !ok {
						return res, updates
					}
					if note.Method == "session/update" {
						if m, ok := ParseObj(string(note.Params)); ok {
							updates = append(updates, m)
						}
					}
				default:
					return res, updates
				}
			}
		case <-timer.C:
			d.t.Fatalf("timeout waiting for turn %q", text)
			return ACPMessage{}, updates
		}
	}
}
