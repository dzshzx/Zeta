// Package harness 提供真 Claude Code 契约测试共用的假 Messages API、隔离 HOME 与 stream-json 进程驱动。
package harness

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

var selfStart = procStartTime(os.Getpid())

// SearchPath 包含 ~/.local/bin 与现有 PATH，与原 Kotlin TestDeps.searchPath 一致。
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

// RequireLiveCLIEnv 设为 1 时强制运行依赖真实上游 CLI 的测试；缺命令时即使在 CI 下也不跳过。
const RequireLiveCLIEnv = "ZETA_REQUIRE_LIVE_CLI"

// Require 缺依赖时本机失败；在 CI 环境下且未设 ZETA_REQUIRE_LIVE_CLI=1 时跳过并打印一行。
func Require(t *testing.T, what string, present bool) {
	t.Helper()
	if present {
		return
	}
	if os.Getenv("CI") != "" && os.Getenv(RequireLiveCLIEnv) != "1" {
		t.Skipf("CI 上缺 %s", what)
	}
	t.Fatalf("缺 %s：本机测试要它，装上再跑（只在 CI 里跳过）", what)
}

// ClaudeVersionEnv 是 scripts/check.sh 跑 Go 测试前导出的环境变量，值是本机 claude --version 的输出（没装时为空）。
const ClaudeVersionEnv = "ZETA_CLAUDE_VERSION"

// RequireClaude 要求本机有可执行 claude 命令。顺带读一次 ClaudeVersionEnv：go test 的缓存认测试进程读过的环境变量，
// claude 本身在模块目录之外、缓存认不到，Claude Code 升级后这个值变了，契约测试才会重跑而不是取上次的结果。
func RequireClaude(t *testing.T) {
	t.Helper()
	_ = os.Getenv(ClaudeVersionEnv)
	Require(t, "claude 命令", OnPath("claude"))
}

// RequireLiveCLI 按 PATH 与 ~/.local/bin 查找真实上游 CLI，并读一次版本环境变量以在升级后失效 Go 测试缓存；
// 在 CI 环境下且未设 ZETA_REQUIRE_LIVE_CLI=1 时跳过，否则缺少命令即失败。
func RequireLiveCLI(t *testing.T, name, versionEnv string) string {
	t.Helper()
	if versionEnv != "" {
		_ = os.Getenv(versionEnv)
	}
	bin, err := harnessdef.FindCLI(name)
	Require(t, name+" CLI", err == nil)
	return bin
}

// RequireJq 要求本机有可执行 jq 命令。
func RequireJq(t *testing.T) {
	t.Helper()
	Require(t, "jq", OnPath("jq"))
}

// InitHome 建临时隔离 HOME（含 .claude、proj 与空 settings.json），不注册进程清理。
// 需要批量统一调用 CleanupDirProcesses 的测试用它，避免每个场景单独扫一次 /proc。
func InitHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if realDir, err := filepath.EvalSymlinks(dir); err == nil {
		dir = realDir
	}
	for _, sub := range []string{".claude", "proj"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	WriteFile(t, filepath.Join(dir, ".claude", "settings.json"), "{}", 0o644)
	return dir
}

// NewHome 建临时隔离 HOME（含 .claude、proj 与空 settings.json），收尾时杀掉仍占用该目录的进程。
func NewHome(t *testing.T) string {
	t.Helper()
	dir := InitHome(t)
	t.Cleanup(func() {
		CleanupDirProcesses(t, dir)
	})
	return dir
}

// LoadUnattendedRules 读取 helper/testdata/unattended-rules.json（从 helper/tests/contract/<pkg> 调用）。
func LoadUnattendedRules(t *testing.T) map[string]any {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "unattended-rules.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", path, err)
	}
	obj, parsed := ParseObj(string(raw))
	if !parsed {
		t.Fatalf("解析 %s 失败", path)
	}
	return obj
}

// CountToolResults 统计 messages 中所有 tool_result 内容块的数量。
func CountToolResults(messages []any) int {
	total := 0
	for _, raw := range messages {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, item := range Arr(m, "content") {
			if b, ok := item.(map[string]any); ok && Str(b, "type") == "tool_result" {
				total++
			}
		}
	}
	return total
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

// CleanupDirProcesses 结束所有当前目录或环境变量指向 dirs 的晚起子进程，等其完全退出。
func CleanupDirProcesses(t *testing.T, dirs ...string) {
	t.Helper()
	roots := collectRoots(dirs)
	inside := func(p string) bool {
		for _, r := range roots {
			if p == r || strings.HasPrefix(p, r+"/") {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		left := processesUsing(inside)
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v 还有进程用着：%v", dirs, left)
		}
		for _, pid := range left {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func collectRoots(dirs []string) []string {
	seen := make(map[string]bool, len(dirs)*2)
	var roots []string
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			roots = append(roots, p)
		}
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			add(abs)
		}
		if realDir, err := filepath.EvalSymlinks(d); err == nil {
			add(realDir)
		}
	}
	return roots
}

func processesUsing(inside func(string) bool) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		st := procStartTime(pid)
		if st == 0 || st <= selfStart {
			continue
		}
		if procMatchesDir(pid, inside) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func procMatchesDir(pid int, inside func(string) bool) bool {
	base := "/proc/" + strconv.Itoa(pid)
	if cwd, err := os.Readlink(base + "/cwd"); err == nil && inside(strings.TrimSuffix(cwd, " (deleted)")) {
		return true
	}
	if exe, err := os.Readlink(base + "/exe"); err == nil && inside(strings.TrimSuffix(exe, " (deleted)")) {
		return true
	}
	data, err := os.ReadFile(base + "/environ")
	if err != nil {
		return false
	}
	for _, kv := range strings.Split(string(data), "\x00") {
		if _, val, ok := strings.Cut(kv, "="); ok && inside(val) {
			return true
		}
	}
	return false
}

func procStartTime(pid int) int64 {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(data)
	idx := strings.LastIndex(s, ") ")
	if idx < 0 {
		return 0
	}
	fields := strings.Split(s[idx+2:], " ")
	if len(fields) <= 19 || fields[0] == "Z" {
		return 0
	}
	v, _ := strconv.ParseInt(fields[19], 10, 64)
	return v
}

// IsMessagesRequest 判断是否是发往 /v1/messages（排除 count_tokens）的 POST 请求。
func IsMessagesRequest(r *http.Request) bool {
	return r.Method == http.MethodPost &&
		strings.HasPrefix(r.URL.Path, "/v1/messages") &&
		!strings.Contains(r.URL.Path, "count_tokens")
}

// ReadMessagesRequest 校验并读取 /v1/messages JSON 请求体；失败时写回对应状态码并返回 false。
func ReadMessagesRequest(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	if !IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return nil, false
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return nil, false
	}
	body, ok := ParseObj(string(raw))
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return nil, false
	}
	return body, true
}

// MCPResponse 按 JSON-RPC 2.0 规则构造 mcp_message 的 control_response 载荷。
// 若消息无 id（通知）返回空 mcp_response；否则处理 initialize 或交给 handler 产生 result。
func MCPResponse(msg map[string]any, handler func(method string) map[string]any) map[string]any {
	mid, hasID := msg["id"]
	if !hasID || mid == nil {
		return map[string]any{"mcp_response": map[string]any{}}
	}
	var result map[string]any
	if method := Str(msg, "method"); method == "initialize" {
		result = map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "phone", "version": "1"},
		}
	} else {
		result = handler(method)
	}
	return map[string]any{
		"mcp_response": map[string]any{
			"jsonrpc": "2.0",
			"id":      mid,
			"result":  result,
		},
	}
}

// ControlResponse 构造成功回复 control_request 的消息信封。
func ControlResponse(requestID string, response map[string]any) map[string]any {
	return map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": requestID,
			"response":   response,
		},
	}
}

// TextBlock 构造一个文本内容块。
func TextBlock(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

// ToolUseBlock 构造一个工具调用内容块。
func ToolUseBlock(id, name string, input any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

// BuildMessage 构造一条 Messages API 响应对象。
func BuildMessage(msgID, model string, inputTokens int64, blocks []map[string]any, stopReason any) map[string]any {
	if msgID == "" {
		msgID = "msg_fake"
	}
	if model == "" {
		model = "claude-fake"
	}
	content := blocks
	if content == nil {
		content = []map[string]any{}
	}
	return map[string]any{
		"id":            msgID,
		"type":          "message",
		"role":          "assistant",
		"model":         model,
		"content":       content,
		"stop_reason":   stopReason,
		"stop_sequence": nil,
		"usage": map[string]any{
			"input_tokens":                inputTokens,
			"output_tokens":               5,
			"cache_read_input_tokens":     0,
			"cache_creation_input_tokens": 0,
		},
	}
}

// BuildSSE 构造流式 Messages API 的 SSE 文本。
func BuildSSE(msgID, model string, inputTokens int64, blocks []map[string]any, stopReason string) string {
	var sb strings.Builder
	writeEvent := func(data map[string]any) {
		sb.WriteString("event: ")
		sb.WriteString(Str(data, "type"))
		sb.WriteString("\ndata: ")
		sb.WriteString(MustJSON(data))
		sb.WriteString("\n\n")
	}
	writeEvent(map[string]any{
		"type":    "message_start",
		"message": BuildMessage(msgID, model, inputTokens, []map[string]any{}, nil),
	})
	for i, block := range blocks {
		isTool := Str(block, "type") == "tool_use"
		var startBlock map[string]any
		var delta map[string]any
		if isTool {
			startBlock = maps.Clone(block)
			startBlock["input"] = map[string]any{}
			delta = map[string]any{
				"type":         "input_json_delta",
				"partial_json": MustJSON(block["input"]),
			}
		} else {
			startBlock = TextBlock("")
			delta = map[string]any{
				"type": "text_delta",
				"text": block["text"],
			}
		}
		writeEvent(map[string]any{"type": "content_block_start", "index": i, "content_block": startBlock})
		writeEvent(map[string]any{"type": "content_block_delta", "index": i, "delta": delta})
		writeEvent(map[string]any{"type": "content_block_stop", "index": i})
	}
	writeEvent(map[string]any{
		"type":  "message_delta",
		"delta": map[string]any{"stop_reason": stopReason},
		"usage": map[string]any{"output_tokens": 5},
	})
	writeEvent(map[string]any{"type": "message_stop"})
	return sb.String()
}

// WriteMessagesResponse 按是否流式写出 Messages API 响应。
func WriteMessagesResponse(w http.ResponseWriter, stream bool, msgID, model string, inputTokens int64, blocks []map[string]any, stopReason string) {
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, BuildSSE(msgID, model, inputTokens, blocks, stopReason))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, MustJSON(BuildMessage(msgID, model, inputTokens, blocks, stopReason)))
}

// ClaudeOptions 是启动 claude（或假 claude）进程的参数。
type ClaudeOptions struct {
	Bin       string
	Home      string
	BaseURL   string
	Settings  string
	Args      []string
	Env       map[string]string
	FastClose bool
}

// lineQueue 是无界行队列，避免 stdout 读协程在测试未消费时阻塞。
type lineQueue struct {
	mu     sync.Mutex
	items  []string
	closed bool
	ready  chan struct{}
}

func newLineQueue() *lineQueue {
	return &lineQueue{ready: make(chan struct{}, 1)}
}

func (q *lineQueue) push(line string) {
	q.mu.Lock()
	q.items = append(q.items, line)
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *lineQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *lineQueue) pop(timeout time.Duration) (string, bool) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		q.mu.Lock()
		if len(q.items) > 0 {
			s := q.items[0]
			q.items = q.items[1:]
			q.mu.Unlock()
			return s, true
		}
		if q.closed {
			q.mu.Unlock()
			return "", false
		}
		q.mu.Unlock()
		select {
		case <-q.ready:
		case <-deadline.C:
			return "", false
		}
	}
}

// Claude 封装一个隔离的 stream-json claude 进程。
type Claude struct {
	t         *testing.T
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	queue     *lineQueue
	fastClose bool

	waitDone chan struct{}
	exitCode int

	sendMu sync.Mutex
	mu     sync.Mutex
	seq    int
	events []map[string]any
	closed bool
}

func resolveClaudeBin(t *testing.T, bin string) string {
	t.Helper()
	if bin != "" {
		return bin
	}
	found, ok := LookPath("claude")
	if !ok {
		t.Fatal("SearchPath 中找不到 claude 命令")
	}
	return found
}

func buildClaudeCmd(t *testing.T, opts ClaudeOptions) *exec.Cmd {
	t.Helper()
	args := append([]string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
	}, opts.Args...)
	cmd := exec.Command(resolveClaudeBin(t, opts.Bin), args...)
	cmd.Dir = filepath.Join(opts.Home, "proj")
	cmd.Stderr = io.Discard
	vars := map[string]string{
		"HOME":                    opts.Home,
		"PATH":                    SearchPath(),
		"LANG":                    "C.UTF-8",
		"ANTHROPIC_API_KEY":       "fake-key-1",
		"ANTHROPIC_BASE_URL":      opts.BaseURL,
		"NO_PROXY":                "127.0.0.1,localhost",
		"DISABLE_TELEMETRY":       "1",
		"DISABLE_ERROR_REPORTING": "1",
		"DISABLE_AUTOUPDATER":     "1",
	}
	maps.Copy(vars, opts.Env)
	cmd.Env = make([]string, 0, len(vars))
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd
}

func (c *Claude) pumpStdout(stdout io.Reader, readDone chan<- struct{}) {
	defer close(readDone)
	defer c.queue.close()
	r := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			c.queue.push(strings.TrimRight(line, "\r\n"))
		}
		if err != nil {
			return
		}
	}
}

func (c *Claude) waitExit(readDone <-chan struct{}) {
	<-readDone
	err := c.cmd.Wait()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	c.exitCode = code
	close(c.waitDone)
}

// StartClaude 在隔离 HOME 下启动一个 stream-json claude 进程。
func StartClaude(t *testing.T, opts ClaudeOptions) *Claude {
	t.Helper()
	if opts.Settings != "" {
		WriteFile(t, filepath.Join(opts.Home, ".claude", "settings.json"), opts.Settings, 0o644)
	}
	cmd := buildClaudeCmd(t, opts)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &Claude{
		t:         t,
		cmd:       cmd,
		stdin:     stdin,
		queue:     newLineQueue(),
		fastClose: opts.FastClose,
		waitDone:  make(chan struct{}),
	}
	readDone := make(chan struct{})
	go c.pumpStdout(stdout, readDone)
	go c.waitExit(readDone)
	t.Cleanup(c.Close)
	return c
}

// Send 发送一个 JSON 对象到 claude 标准输入。
func (c *Claude) Send(obj map[string]any) {
	c.t.Helper()
	c.SendRaw(MustJSON(obj))
}

// TrySend 尝试发送一个 JSON 对象到 claude 标准输入；进程已关闭或写入失败时静默忽略（供异步回复使用）。
func (c *Claude) TrySend(obj map[string]any) {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return
	}
	_, _ = io.WriteString(c.stdin, MustJSON(obj)+"\n")
}

// SendRaw 发送一行原始 JSON 文本到 claude 标准输入。
func (c *Claude) SendRaw(raw string) {
	c.t.Helper()
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	if _, err := io.WriteString(c.stdin, raw+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

// User 发送一条用户消息。
func (c *Claude) User(text, uuid string, shouldQuery *bool) {
	c.t.Helper()
	msg := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": text,
		},
	}
	if uuid != "" {
		msg["uuid"] = uuid
	}
	if shouldQuery != nil && !*shouldQuery {
		msg["shouldQuery"] = false
	}
	c.Send(msg)
}

// Respond 回复一个 control_request。
func (c *Claude) Respond(requestID string, response map[string]any) {
	c.t.Helper()
	c.Send(ControlResponse(requestID, response))
}

// Control 发送一个控制请求，返回 control_response 里外层 response 对象（含 subtype、request_id、response）。
func (c *Claude) Control(req map[string]any) map[string]any {
	c.t.Helper()
	c.mu.Lock()
	c.seq++
	id := fmt.Sprintf("c%d", c.seq)
	c.mu.Unlock()
	c.Send(map[string]any{
		"type":       "control_request",
		"request_id": id,
		"request":    req,
	})
	var answer map[string]any
	c.Until(90*time.Second, func(o map[string]any) bool {
		if Str(o, "type") == "control_response" && Str(Obj(o, "response"), "request_id") == id {
			answer = Obj(o, "response")
			return true
		}
		return false
	})
	return answer
}

// Until 读取事件直到 done 返回 true，返回这期间收到的全部事件；超时失败。
func (c *Claude) Until(timeout time.Duration, done func(map[string]any) bool) []map[string]any {
	c.t.Helper()
	matched, got := c.Poll(timeout, done)
	if matched == nil {
		c.t.Fatal("claude 没有按时回应")
	}
	return got
}

// Poll 读取事件直到 done 返回 true 或超时；返回命中的那一条（超时为 nil）及这期间收到的全部事件。
func (c *Claude) Poll(timeout time.Duration, done func(map[string]any) bool) (map[string]any, []map[string]any) {
	deadline := time.Now().Add(timeout)
	var got []map[string]any
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return nil, got
		}
		line, ok := c.queue.pop(left)
		if !ok {
			return nil, got
		}
		o, parsed := ParseObj(line)
		if !parsed {
			continue
		}
		c.mu.Lock()
		c.events = append(c.events, o)
		c.mu.Unlock()
		got = append(got, o)
		if done(o) {
			return o, got
		}
	}
}

// Settle 继续收取一段时间内到达的事件。
func (c *Claude) Settle(d time.Duration) []map[string]any {
	_, got := c.Poll(d, func(map[string]any) bool { return false })
	return got
}

// Events 返回该进程启动以来收到的全部事件副本。
func (c *Claude) Events() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]map[string]any, len(c.events))
	copy(out, c.events)
	return out
}

// ExitCode 在输入管道保持打开的前提下等待进程自行退出。
func (c *Claude) ExitCode(timeout time.Duration) (int, bool) {
	select {
	case <-c.waitDone:
		return c.exitCode, true
	case <-time.After(timeout):
		return 0, false
	}
}

// Close 关闭输入管道并等待退出，超时强杀。
func (c *Claude) Close() {
	c.sendMu.Lock()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		c.sendMu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	_ = c.stdin.Close()
	c.sendMu.Unlock()
	if c.fastClose && c.cmd.Process != nil {
		_ = c.cmd.Process.Signal(syscall.SIGTERM)
	}
	select {
	case <-c.waitDone:
	case <-time.After(15 * time.Second):
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-c.waitDone
	}
}

// SystemEvents 过滤出指定 subtype 的 system 事件。
func SystemEvents(events []map[string]any, subtype string) []map[string]any {
	var out []map[string]any
	for _, e := range events {
		if Str(e, "type") == "system" && Str(e, "subtype") == subtype {
			out = append(out, e)
		}
	}
	return out
}

// Str 返回字段的字符串值（不存在或非字符串时返回空串）。
func Str(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

// StrOK 返回字段的字符串值及是否存在且为字符串。
func StrOK(m map[string]any, key string) (string, bool) {
	if m == nil {
		return "", false
	}
	v, ok := m[key].(string)
	return v, ok
}

// Obj 返回子对象（不存在或非对象时返回 nil）。
func Obj(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

// Arr 返回子数组（不存在或非数组时返回 nil）。
func Arr(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	v, _ := m[key].([]any)
	return v
}

// Int64 返回数值字段的 int64 值。
func Int64(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v), true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	case int64:
		return v, true
	case int:
		return int64(v), true
	default:
		return 0, false
	}
}

// Bool 返回布尔字段值。
func Bool(m map[string]any, key string) (bool, bool) {
	if m == nil {
		return false, false
	}
	v, ok := m[key].(bool)
	return v, ok
}

// TextOf 把字符串或内容块数组展平成文本（与原 Kotlin textOf 一致）。
func TextOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			if m, ok := item.(map[string]any); ok {
				parts[i] = Str(m, "text")
			}
		}
		return strings.Join(parts, " ")
	default:
		return ""
	}
}

// ParseObj 解析 JSON 对象文本。
func ParseObj(s string) (map[string]any, bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// MustJSON 序列化为紧凑 JSON 字符串（不转义 HTML 字符 <、>、&）。
func MustJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// MustParseJSON 解析 JSON 文本，失败则终止测试。
func MustParseJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("解析 JSON 失败：%v\n%s", err, s)
	}
	return v
}

// RandomUUID 生成标准 v4 UUID 字符串。
func RandomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
