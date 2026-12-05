// Package fakeclaude 核对设备测试用的假 Claude（tools/fake-claude/fake-claude.sh）与真 Claude Code（2.1.328 实测）的协议一致性。
package fakeclaude

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

const (
	helloStep   = `{"text":"Hello from the fake API.","chunk":6,"delay":50}`
	openAppStep = `{"phone":"open_app","input":{"app":"com.android.traceur"}`
)

var allowedExtraPaths = map[string]bool{
	"fake_claude":                   true,
	"response.response.fake_claude": true,
}

// requiredCorePaths 是对话核心（helper/conv）消费的关键事件字段路径，确保假 Claude 没有漏掉核心依赖的字段。
var requiredCorePaths = map[string][]string{
	"system:init":                                 {"session_id", "model", "permissionMode"},
	"lifecycle:started":                           {"command_uuid", "state"},
	"lifecycle:queued":                            {"command_uuid", "state"},
	"lifecycle:completed":                         {"command_uuid", "state"},
	"stream_event:message_start":                  {"event.type", "event.message.usage.input_tokens"},
	"stream_event:content_block_start:text":       {"event.type", "event.index", "event.content_block.type"},
	"stream_event:content_block_delta:text_delta": {"event.type", "event.index", "event.delta.type", "event.delta.text"},
	"stream_event:content_block_delta:thinking_delta": {
		"event.type", "event.index", "event.delta.type", "event.delta.thinking",
	},
	"stream_event:content_block_start:tool_use": {
		"event.type", "event.index", "event.content_block.type", "event.content_block.id", "event.content_block.name",
	},
	"assistant:text":                         {"message.content[].type", "message.content[].text"},
	"assistant:tool_use":                     {"message.content[].type", "message.content[].id", "message.content[].name", "message.content[].input"},
	"user:tool_result":                       {"message.content[].type", "message.content[].tool_use_id", "message.content[].content"},
	"result:success:false:completed":         {"subtype", "is_error", "terminal_reason", "session_id"},
	"control_request:can_use_tool":           {"request_id", "request.subtype", "request.tool_name", "request.input"},
	"control_request:mcp_message:tools/call": {"request_id", "request.subtype", "request.message.method", "request.message.params.name"},
	"control_response:success:initialize":    {"response.subtype", "response.request_id"},
}

type scenarioCase struct {
	mode           string
	scenario       []string
	permissionMode string
}

func allCases() []scenarioCase {
	return []scenarioCase{
		{mode: "text", scenario: []string{`{"steps":[` + helloStep + `]}`, `{"steps":[` + helloStep + `]}`}},
		{mode: "tool", scenario: []string{`{"steps":[{"text":"Opening it."},` + openAppStep + `,"ask":true},` + helloStep + `]}`}},
		{mode: "deny", scenario: []string{`{"steps":[{"text":"Opening it."},` + openAppStep + `,"ask":true},` + helloStep + `]}`}},
		{mode: "denystop", scenario: []string{`{"steps":[{"text":"Opening it."},` + openAppStep + `,"ask":true},` + helloStep + `]}`}},
		{mode: "toolerr", scenario: []string{`{"steps":[{"text":"Opening it."},` + openAppStep + `},` + helloStep + `]}`}, permissionMode: "bypassPermissions"},
		{mode: "toolint", scenario: []string{`{"steps":[{"text":"Opening it."},` + openAppStep + `},` + helloStep + `]}`}, permissionMode: "bypassPermissions"},
		{mode: "bash", scenario: []string{`{"steps":[{"tool":"Bash","input":{"command":"echo hi; echo err >&2","description":"Say hi"},"result":"hi\nerr"},` + helloStep + `]}`}, permissionMode: "bypassPermissions"},
		{mode: "think", scenario: []string{`{"steps":[{"thinking":"Let me think. Done thinking.","chunk":14},` + helloStep + `]}`}},
		{mode: "error", scenario: []string{`{"steps":[{"error":"API Error: 400 fake bad request","status":400}]}`}},
		{mode: "slow", scenario: []string{`{"steps":[{"text":"Hello from the fake API.","chunk":6,"delay":3000}]}`}},
		{mode: "queue", scenario: []string{`{"steps":[{"text":"Hello from the fake API.","chunk":6,"delay":3000}]}`, `{"steps":[` + helloStep + `]}`}},
		{mode: "endslow", scenario: []string{`{"steps":[{"text":"Hello from the fake API.","chunk":6,"delay":3000}]}`}},
		{mode: "endtool", scenario: []string{`{"steps":[{"text":"Opening it."},` + openAppStep + `},` + helloStep + `]}`}, permissionMode: "bypassPermissions"},
	}
}

func loadExternalInputs(t *testing.T) (string, map[string]any) {
	t.Helper()
	fakeScript, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "tools", "fake-claude", "fake-claude.sh"))
	if err != nil {
		t.Fatal(err)
	}
	// 在测试进程内主动读取外部脚本，确保 Go 测试缓存能追踪 fake-claude.sh 的改动。
	if _, err := os.ReadFile(fakeScript); err != nil {
		t.Fatalf("读取 %s 失败：%v", fakeScript, err)
	}
	rulesPath := filepath.Join("..", "..", "..", "testdata", "unattended-rules.json")
	rulesRaw, err := os.ReadFile(rulesPath)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", rulesPath, err)
	}
	rules, ok := harness.ParseObj(string(rulesRaw))
	if !ok {
		t.Fatalf("解析 %s 失败", rulesPath)
	}
	return fakeScript, rules
}

type runResult struct {
	events   []map[string]any
	requests map[string]string
	exit     *int
	err      error
}

func (r *runResult) firstTurn() int {
	for i, e := range r.events {
		if harness.Str(e, "type") == "command_lifecycle" {
			return i
		}
	}
	return len(r.events)
}

func (r *runResult) shapes(list []map[string]any) []string {
	var out []string
	for _, e := range list {
		s := eventShape(e, r.requests)
		if !strings.HasSuffix(s, ":get_usage") {
			out = append(out, s)
		}
	}
	return out
}

func (r *runResult) turnShapes() []string {
	raw := r.shapes(r.events[r.firstTurn():])
	var out []string
	for _, s := range raw {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

func (r *runResult) startShapes() []string {
	out := r.shapes(r.events[:r.firstTurn()])
	sort.Strings(out)
	return out
}

func (r *runResult) collectPaths(into map[string]map[string]bool) {
	for _, e := range r.events {
		s := eventShape(e, r.requests)
		if strings.HasSuffix(s, ":get_usage") {
			continue
		}
		if into[s] == nil {
			into[s] = make(map[string]bool)
		}
		collectJSONPaths(e, "", into[s])
	}
}

func collectJSONPaths(v any, prefix string, into map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			name := k
			if prefix == "modelUsage" || strings.HasSuffix(prefix, ".modelUsage") {
				name = "*"
			}
			path := name
			if prefix != "" {
				path = prefix + "." + name
			}
			into[path] = true
			collectJSONPaths(val, path, into)
		}
	case []any:
		for _, item := range x {
			collectJSONPaths(item, prefix+"[]", into)
		}
	}
}

func eventShape(o map[string]any, requests map[string]string) string {
	switch typ := harness.Str(o, "type"); typ {
	case "stream_event":
		return streamShape(harness.Obj(o, "event"))
	case "system":
		return systemShape(o)
	case "assistant":
		return assistantShape(o)
	case "user":
		return userShape(o)
	case "result":
		isErr, _ := harness.Bool(o, "is_error")
		return fmt.Sprintf("result:%s:%v:%s", harness.Str(o, "subtype"), isErr, harness.Str(o, "terminal_reason"))
	case "command_lifecycle":
		return "lifecycle:" + harness.Str(o, "state")
	case "control_request":
		return controlRequestShape(harness.Obj(o, "request"))
	case "control_response":
		r := harness.Obj(o, "response")
		reqType := requests[harness.Str(r, "request_id")]
		if reqType == "" {
			reqType = "?"
		}
		return "control_response:" + harness.Str(r, "subtype") + ":" + reqType
	default:
		return typ
	}
}

func systemShape(o map[string]any) string {
	sub := harness.Str(o, "subtype")
	if sub != "status" {
		return "system:" + sub
	}
	status, ok := harness.StrOK(o, "status")
	if !ok {
		status = "null"
	}
	return "system:status:" + status
}

func streamShape(e map[string]any) string {
	typ := harness.Str(e, "type")
	switch typ {
	case "content_block_delta":
		return "stream_event:" + typ + ":" + harness.Str(harness.Obj(e, "delta"), "type")
	case "content_block_start":
		return "stream_event:" + typ + ":" + harness.Str(harness.Obj(e, "content_block"), "type")
	default:
		return "stream_event:" + typ
	}
}

func assistantShape(o map[string]any) string {
	content := harness.Arr(harness.Obj(o, "message"), "content")
	types := make([]string, 0, len(content))
	for _, item := range content {
		m, _ := item.(map[string]any)
		types = append(types, harness.Str(m, "type"))
	}
	s := "assistant:" + strings.Join(types, ",")
	if aborted, _ := harness.Bool(o, "aborted"); aborted {
		s += ":aborted"
	}
	if apiErr, _ := harness.Bool(o, "is_api_error_message"); apiErr {
		s += ":api_error"
	}
	return s
}

func userShape(o map[string]any) string {
	msg := harness.Obj(o, "message")
	content := harness.Arr(msg, "content")
	if content == nil {
		return "user:string"
	}
	parts := make([]string, 0, len(content))
	for _, item := range content {
		b, _ := item.(map[string]any)
		tag := harness.Str(b, "type")
		if isErr, _ := harness.Bool(b, "is_error"); isErr {
			tag += "!"
		}
		parts = append(parts, tag)
	}
	return "user:" + strings.Join(parts, ",")
}

func controlRequestShape(r map[string]any) string {
	sub := harness.Str(r, "subtype")
	if sub == "mcp_message" {
		return "control_request:mcp_message:" + harness.Str(harness.Obj(r, "message"), "method")
	}
	return "control_request:" + sub
}

type procLine struct {
	text string
	eof  bool
}

type driver struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	lines    chan procLine
	waitDone chan struct{}
	exitCode int

	mode     string
	rules    map[string]any
	events   []map[string]any
	requests map[string]string
	seq      int

	sendMu sync.Mutex
	stopCh chan struct{}
	closed bool
}

func recordCase(t *testing.T, tc scenarioCase, fakeScript string, rules map[string]any, useFake bool) runResult {
	home := harness.NewHome(t)
	api := &fakeAPI{mode: tc.mode}
	srv := httptest.NewServer(http.HandlerFunc(api.serve))
	defer srv.Close()

	scenarioPath := filepath.Join(home, "scenario.jsonl")
	harness.WriteFile(t, scenarioPath, strings.Join(tc.scenario, "\n")+"\n", 0o644)

	bin := "claude"
	if useFake {
		bin = fakeScript
	}
	args := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--permission-prompt-tool", "stdio",
		"--append-system-prompt", "test",
		"--mcp-config", `{"mcpServers":{"phone":{"type":"sdk","name":"phone"}}}`,
	}
	if tc.permissionMode != "" {
		args = append(args, "--permission-mode", tc.permissionMode)
	}

	d, err := startDriver(bin, args, home, srv.URL, scenarioPath, tc.mode, rules)
	if err != nil {
		return runResult{err: err}
	}
	defer d.close()
	return d.play()
}

func startDriver(bin string, args []string, home, baseURL, scenarioPath, mode string, rules map[string]any) (*driver, error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = filepath.Join(home, "proj")
	cmd.Stderr = io.Discard
	cmd.Env = []string{
		"HOME=" + home,
		"PATH=" + harness.SearchPath(),
		"LANG=C.UTF-8",
		"ANTHROPIC_API_KEY=fake-key-1",
		"ANTHROPIC_BASE_URL=" + baseURL,
		"NO_PROXY=127.0.0.1,localhost",
		"DISABLE_TELEMETRY=1",
		"DISABLE_ERROR_REPORTING=1",
		"DISABLE_AUTOUPDATER=1",
		"CLAUDE_CODE_ENABLE_TODO_TOOLS=1",
		"FAKE_CLAUDE_SCENARIO=" + scenarioPath,
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	d := &driver{
		cmd:      cmd,
		stdin:    stdin,
		lines:    make(chan procLine, 1024),
		waitDone: make(chan struct{}),
		mode:     mode,
		rules:    rules,
		requests: make(map[string]string),
		stopCh:   make(chan struct{}),
	}
	go d.readStdout(stdout)
	go d.waitProc()
	return d, nil
}

func (d *driver) readStdout(stdout io.Reader) {
	r := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			d.lines <- procLine{text: strings.TrimRight(line, "\r\n")}
		}
		if err != nil {
			d.lines <- procLine{eof: true}
			return
		}
	}
}

func (d *driver) waitProc() {
	err := d.cmd.Wait()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	d.exitCode = code
	close(d.waitDone)
}

func (d *driver) close() {
	d.sendMu.Lock()
	if d.closed {
		d.sendMu.Unlock()
		return
	}
	d.closed = true
	close(d.stopCh)
	_ = d.stdin.Close()
	d.sendMu.Unlock()

	select {
	case <-d.waitDone:
	case <-time.After(10 * time.Second):
		if d.cmd.Process != nil {
			_ = d.cmd.Process.Kill()
		}
		<-d.waitDone
	}
}

func (d *driver) send(o map[string]any) {
	d.sendMu.Lock()
	defer d.sendMu.Unlock()
	if d.closed {
		return
	}
	_, _ = io.WriteString(d.stdin, harness.MustJSON(o)+"\n")
}

func (d *driver) control(req map[string]any) string {
	d.seq++
	id := fmt.Sprintf("zeta-%d", d.seq)
	d.requests[id] = harness.Str(req, "subtype")
	d.send(map[string]any{
		"type":       "control_request",
		"request_id": id,
		"request":    req,
	})
	return id
}

func (d *driver) user(uuid, text string) {
	d.send(map[string]any{
		"type": "user",
		"uuid": uuid,
		"message": map[string]any{
			"role":    "user",
			"content": []map[string]any{harness.TextBlock(text)},
		},
	})
}

func (d *driver) answer(id string, resp map[string]any) {
	d.send(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": id,
			"response":   resp,
		},
	})
}

func (d *driver) handle(o map[string]any) {
	if harness.Str(o, "type") != "control_request" {
		return
	}
	id := harness.Str(o, "request_id")
	req := harness.Obj(o, "request")
	switch harness.Str(req, "subtype") {
	case "mcp_message":
		d.handleMCP(id, harness.Obj(req, "message"))
	case "can_use_tool":
		d.handleCanUseTool(id, req)
	}
}

func (d *driver) handleCanUseTool(id string, req map[string]any) {
	switch d.mode {
	case "deny":
		d.answer(id, map[string]any{"behavior": "deny", "message": "用户拒绝了这次操作"})
	case "denystop":
		d.answer(id, map[string]any{"behavior": "deny", "message": "User rejected tool use", "interrupt": true})
	default:
		d.answer(id, map[string]any{"behavior": "allow", "updatedInput": req["input"]})
	}
}

func (d *driver) handleMCP(id string, m map[string]any) {
	mid, hasID := m["id"]
	if !hasID || mid == nil {
		d.answer(id, map[string]any{"mcp_response": map[string]any{}})
		return
	}
	reply := func(result map[string]any) {
		d.answer(id, map[string]any{
			"mcp_response": map[string]any{
				"jsonrpc": "2.0",
				"id":      mid,
				"result":  result,
			},
		})
	}
	switch harness.Str(m, "method") {
	case "initialize":
		reply(map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "phone", "version": "1"},
		})
	case "tools/list":
		reply(map[string]any{
			"tools": []map[string]any{{
				"name":        "open_app",
				"description": "Open an app",
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"app": map[string]any{"type": "string"}},
				},
			}},
		})
	case "tools/call":
		d.handleToolsCall(reply)
	default:
		reply(map[string]any{})
	}
}

func (d *driver) handleToolsCall(reply func(map[string]any)) {
	okRes := map[string]any{
		"content": []map[string]any{harness.TextBlock("Opened Traceur on the background screen.")},
	}
	switch d.mode {
	case "toolint", "endtool":
		go func() {
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			select {
			case <-timer.C:
				reply(okRes)
			case <-d.stopCh:
			}
		}()
	case "toolerr":
		reply(map[string]any{
			"content": []map[string]any{harness.TextBlock("No such app")},
			"isError": true,
		})
	default:
		time.Sleep(300 * time.Millisecond)
		reply(okRes)
	}
}

func (d *driver) read(timeout time.Duration, done func(map[string]any) bool) map[string]any {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			return nil
		case item := <-d.lines:
			if item.eof {
				return nil
			}
			o, ok := harness.ParseObj(item.text)
			if !ok {
				continue
			}
			d.events = append(d.events, o)
			d.handle(o)
			if done(o) {
				return o
			}
		}
	}
}

func (d *driver) until(timeout time.Duration, done func(map[string]any) bool) error {
	if d.read(timeout, done) == nil {
		return fmt.Errorf("%s 内没等到要等的输出", timeout)
	}
	return nil
}

func (d *driver) settle(timeout time.Duration) {
	d.read(timeout, func(map[string]any) bool { return false })
}

func (d *driver) waitExit() int {
	d.settle(15 * time.Second)
	select {
	case <-d.waitDone:
		return d.exitCode
	case <-time.After(5 * time.Second):
		return -1
	}
}

func isResponse(id string) func(map[string]any) bool {
	return func(o map[string]any) bool {
		return harness.Str(o, "type") == "control_response" && harness.Str(harness.Obj(o, "response"), "request_id") == id
	}
}

func isResult(o map[string]any) bool {
	return harness.Str(o, "type") == "result"
}

func isFirstDelta(o map[string]any) bool {
	return harness.Str(o, "type") == "stream_event" && harness.Str(harness.Obj(o, "event"), "type") == "content_block_delta"
}

func isToolsCall(o map[string]any) bool {
	return harness.Str(harness.Obj(harness.Obj(o, "request"), "message"), "method") == "tools/call"
}

func (d *driver) play() runResult {
	initID := d.control(map[string]any{"subtype": "initialize"})
	ctxID := d.control(map[string]any{"subtype": "get_context_usage"})
	setID := d.control(map[string]any{"subtype": "get_settings"})
	d.control(map[string]any{"subtype": "get_usage", "skip_behaviors": true})

	startup := []string{initID, ctxID, setID}
	if err := d.until(60*time.Second, func(map[string]any) bool {
		return d.allResponded(startup)
	}); err != nil {
		return runResult{err: err}
	}
	d.settle(1500 * time.Millisecond)
	d.user("11111111-2222-4333-8444-555555555555", "hi")

	if err := d.runModeAction(); err != nil {
		return runResult{err: err}
	}
	if err := d.until(60*time.Second, isResult); err != nil {
		return runResult{err: err}
	}
	if strings.HasPrefix(d.mode, "end") {
		code := d.waitExit()
		return runResult{events: d.events, requests: d.requests, exit: &code}
	}
	d.settle(1500 * time.Millisecond)
	if d.mode == "text" {
		return d.playTextControls()
	}
	return runResult{events: d.events, requests: d.requests}
}

func (d *driver) allResponded(ids []string) bool {
	for _, id := range ids {
		if !slices.ContainsFunc(d.events, isResponse(id)) {
			return false
		}
	}
	return true
}

func (d *driver) runModeAction() error {
	switch d.mode {
	case "slow":
		if err := d.until(30*time.Second, isFirstDelta); err != nil {
			return err
		}
		d.settle(500 * time.Millisecond)
		d.control(map[string]any{"subtype": "interrupt"})
	case "toolint":
		if err := d.until(30*time.Second, isToolsCall); err != nil {
			return err
		}
		d.settle(1000 * time.Millisecond)
		d.control(map[string]any{"subtype": "interrupt"})
	case "endslow":
		if err := d.until(30*time.Second, isFirstDelta); err != nil {
			return err
		}
		d.settle(500 * time.Millisecond)
		d.control(map[string]any{"subtype": "end_session"})
	case "endtool":
		if err := d.until(30*time.Second, isToolsCall); err != nil {
			return err
		}
		d.settle(1000 * time.Millisecond)
		d.control(map[string]any{"subtype": "end_session"})
	case "queue":
		return d.runQueueAction()
	}
	return nil
}

func (d *driver) runQueueAction() error {
	if err := d.until(30*time.Second, isFirstDelta); err != nil {
		return err
	}
	d.user("33333333-2222-4333-8444-555555555555", "B")
	d.user("44444444-2222-4333-8444-555555555555", "C")
	d.settle(500 * time.Millisecond)
	cancelID := d.control(map[string]any{
		"subtype":      "cancel_async_message",
		"message_uuid": "44444444-2222-4333-8444-555555555555",
	})
	if err := d.until(5*time.Second, isResponse(cancelID)); err != nil {
		return err
	}
	d.control(map[string]any{"subtype": "interrupt"})
	return d.until(60*time.Second, isResult)
}

func (d *driver) playTextControls() runResult {
	reqs := []map[string]any{
		{"subtype": "generate_session_title", "description": "User said hi and the assistant greeted back.", "persist": true},
		{"subtype": "set_model", "model": "sonnet"},
		{"subtype": "set_permission_mode", "mode": "acceptEdits"},
		{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": "high"}},
		{"subtype": "apply_flag_settings", "settings": map[string]any{"permissions": d.rules}},
		{"subtype": "apply_flag_settings", "settings": map[string]any{"permissions": nil}},
		{"subtype": "get_settings"},
		{"subtype": "cancel_async_message", "message_uuid": "00000000-0000-4000-8000-000000000000"},
		{"subtype": "interrupt"},
		{"subtype": "stop_task", "task_id": "bnotexist1"},
		{"subtype": "get_task_output", "task_id": "bnotexist1"},
		{"subtype": "bogus_thing"},
	}
	for _, req := range reqs {
		id := d.control(req)
		if err := d.until(20*time.Second, isResponse(id)); err != nil {
			return runResult{err: err}
		}
	}
	d.settle(300 * time.Millisecond)
	d.user("21111111-2222-4333-8444-555555555555", "again")
	if err := d.until(60*time.Second, isResult); err != nil {
		return runResult{err: err}
	}
	d.settle(1500 * time.Millisecond)
	d.control(map[string]any{"subtype": "end_session"})
	code := d.waitExit()
	return runResult{events: d.events, requests: d.requests, exit: &code}
}

func equalExit(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func formatExit(e *int) string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%d", *e)
}

func assertPaths(t *testing.T, realPaths, fakePaths map[string]map[string]bool) {
	t.Helper()
	var invented []string
	for shape, paths := range fakePaths {
		for p := range paths {
			if !realPaths[shape][p] && !allowedExtraPaths[p] {
				invented = append(invented, shape+" "+p)
			}
		}
	}
	sort.Strings(invented)
	if len(invented) > 0 {
		t.Fatalf("假 Claude 用了真 Claude Code 里没有的字段：%v", invented)
	}

	var missing []string
	for shape, paths := range requiredCorePaths {
		for _, p := range paths {
			if !fakePaths[shape][p] {
				missing = append(missing, shape+" "+p)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("假 Claude 缺少核心消费的关键字段：%v", missing)
	}
}

func TestFakeMatchesRealClaudeCode(t *testing.T) {
	harness.RequireClaude(t)
	harness.RequireJq(t)
	fakeScript, rules := loadExternalInputs(t)

	cases := allCases()
	type pair struct {
		real  runResult
		faked runResult
	}
	results := make([]pair, len(cases))

	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, tc := range cases {
		wg.Add(2)
		go func(idx int, c scenarioCase) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx].real = recordCase(t, c, fakeScript, rules, false)
		}(i, tc)
		go func(idx int, c scenarioCase) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx].faked = recordCase(t, c, fakeScript, rules, true)
		}(i, tc)
	}
	wg.Wait()

	realPaths := make(map[string]map[string]bool)
	fakePaths := make(map[string]map[string]bool)
	for i, tc := range cases {
		r, f := results[i].real, results[i].faked
		if r.err != nil {
			t.Fatalf("%s（真 claude）运行失败：%v", tc.mode, r.err)
		}
		if f.err != nil {
			t.Fatalf("%s（假 claude）运行失败：%v", tc.mode, f.err)
		}
		if !slices.Equal(r.turnShapes(), f.turnShapes()) {
			t.Fatalf("%s：一轮里的事件不一致\nreal: %v\nfake: %v", tc.mode, r.turnShapes(), f.turnShapes())
		}
		if !slices.Equal(r.startShapes(), f.startShapes()) {
			t.Fatalf("%s：启动时的事件不一致\nreal: %v\nfake: %v", tc.mode, r.startShapes(), f.startShapes())
		}
		if !equalExit(r.exit, f.exit) {
			t.Fatalf("%s：退出码不一致 real=%s fake=%s", tc.mode, formatExit(r.exit), formatExit(f.exit))
		}
		r.collectPaths(realPaths)
		f.collectPaths(fakePaths)
	}
	assertPaths(t, realPaths, fakePaths)
}
