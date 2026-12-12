// Package fakeclaude 核对设备测试用的假 Claude（tools/fake-claude/fake-claude.sh）与真 Claude Code（2.1.328 实测）的协议一致性。
package fakeclaude

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/proctest"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

func TestMain(m *testing.M) {
	harness.MaybeRunStdioMCP()
	os.Exit(m.Run())
}

const (
	phoneServerName = "zeta-phone-use"
	helloStep       = `{"text":"Hello from the fake API.","chunk":6,"delay":50}`
	openAppStep     = `{"phone":"open_app","input":{"app":"com.android.traceur"}`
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
	"assistant:text":                      {"message.content[].type", "message.content[].text"},
	"assistant:tool_use":                  {"message.content[].type", "message.content[].id", "message.content[].name", "message.content[].input"},
	"user:tool_result":                    {"message.content[].type", "message.content[].tool_use_id", "message.content[].content"},
	"result:success:false:completed":      {"subtype", "is_error", "terminal_reason", "session_id"},
	"control_request:can_use_tool":        {"request_id", "request.subtype", "request.tool_name", "request.input"},
	"control_response:success:initialize": {"response.subtype", "response.request_id"},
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
		{mode: "early", scenario: []string{`{"steps":[` + helloStep + `]}`}},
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
	return fakeScript, harness.LoadUnattendedRules(t)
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
	orderToolError(raw)
	var out []string
	for _, s := range raw {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

// Claude Code 2.1.346 实测，快速失败的工具可以在消息末尾两帧之前或之后返回。
// 只统一紧邻已结束工具块的这两种顺序，保留结果种类、数量和消息边界。
func orderToolError(shapes []string) {
	for i := 4; i < len(shapes); i++ {
		if shapes[i-4] == "assistant:tool_use" && shapes[i-3] == "stream_event:content_block_stop" &&
			shapes[i-2] == "user:tool_result!" && shapes[i-1] == "stream_event:message_delta" && shapes[i] == "stream_event:message_stop" {
			shapes[i-2], shapes[i-1], shapes[i] = shapes[i-1], shapes[i], shapes[i-2]
		}
	}
}

func TestOrderToolError(t *testing.T) {
	prefix := []string{"assistant:tool_use", "stream_event:content_block_stop"}
	early := append(slices.Clone(prefix), "user:tool_result!", "stream_event:message_delta", "stream_event:message_stop")
	late := append(slices.Clone(prefix), "stream_event:message_delta", "stream_event:message_stop", "user:tool_result!")
	orderToolError(early)
	if !slices.Equal(early, late) {
		t.Fatal("工具快速失败不应改变契约判定")
	}
	invalid := []string{"assistant:tool_use", "user:tool_result!", "stream_event:content_block_stop", "stream_event:message_delta", "stream_event:message_stop"}
	orderToolError(invalid)
	if slices.Equal(invalid, late) {
		t.Fatal("不能接受工具块结束前的结果")
	}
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
	return "control_request:" + harness.Str(r, "subtype")
}

type driver struct {
	claude *harness.Claude

	mode     string
	rules    map[string]any
	events   []map[string]any
	requests map[string]string
	seq      int

	listOnce    sync.Once
	toolsListed chan struct{}
	callOnce    sync.Once
	toolsCalled chan struct{}

	stopOnce sync.Once
	stopCh   chan struct{}
}

func recordCase(t *testing.T, tc scenarioCase, fakeScript string, rules map[string]any, useFake bool) (runResult, string) {
	home := harness.InitHome(t)
	api := &fakeAPI{mode: tc.mode}
	srv := httptest.NewServer(http.HandlerFunc(api.serve))
	defer srv.Close()

	scenarioPath := filepath.Join(home, "scenario.jsonl")
	harness.WriteFile(t, scenarioPath, strings.Join(tc.scenario, "\n")+"\n", 0o644)

	d := &driver{
		mode:        tc.mode,
		rules:       rules,
		requests:    make(map[string]string),
		toolsListed: make(chan struct{}),
		toolsCalled: make(chan struct{}),
		stopCh:      make(chan struct{}),
	}
	mcpBin := harness.StartStdioMCP(t, phoneServerName, d.handleStdioMCP)
	harness.InstallClaudeUserMCP(t, home, phoneServerName, mcpBin)

	args := []string{
		"--include-partial-messages",
		"--permission-prompt-tool", "stdio",
		"--append-system-prompt", "test",
	}
	if tc.permissionMode != "" {
		args = append(args, "--permission-mode", tc.permissionMode)
	}
	opts := harness.ClaudeOptions{
		Home:    home,
		BaseURL: srv.URL,
		Args:    args,
		Env: map[string]string{
			"CLAUDE_CODE_ENABLE_TODO_TOOLS": "1",
			"FAKE_CLAUDE_SCENARIO":          scenarioPath,
			"FAKE_CLAUDE_PHONE_BIN":         mcpBin,
		},
	}
	if useFake {
		opts.Bin = fakeScript
	}
	d.claude = harness.StartClaude(t, opts)
	defer d.close()
	return d.play(), home
}

func (d *driver) close() {
	d.stopOnce.Do(func() { close(d.stopCh) })
	d.claude.Close()
}

func (d *driver) send(o map[string]any) {
	d.claude.TrySend(o)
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

func userLine(uuid, text string) map[string]any {
	return map[string]any{
		"type": "user",
		"uuid": uuid,
		"message": map[string]any{
			"role":    "user",
			"content": []map[string]any{harness.TextBlock(text)},
		},
	}
}

func (d *driver) user(uuid, text string) {
	d.send(userLine(uuid, text))
}

func (d *driver) answer(id string, resp map[string]any) {
	d.send(harness.ControlResponse(id, resp))
}

func (d *driver) handle(o map[string]any) {
	if asked := harness.AskedOf(o); asked != nil {
		d.handleCanUseTool(asked)
	}
}

func (d *driver) handleCanUseTool(asked *harness.Asked) {
	switch d.mode {
	case "deny":
		d.answer(asked.RequestID, map[string]any{"behavior": "deny", "message": "用户拒绝了这次操作"})
	case "denystop":
		d.answer(asked.RequestID, harness.Deny(""))
	default:
		d.answer(asked.RequestID, harness.Allow(asked))
	}
}

func (d *driver) handleStdioMCP(ctx context.Context, method string, _ map[string]any) map[string]any {
	switch method {
	case "tools/list":
		d.listOnce.Do(func() { close(d.toolsListed) })
		return map[string]any{
			"tools": []map[string]any{{
				"name":        "open_app",
				"description": "Open an app",
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"app": map[string]any{"type": "string"}},
				},
			}},
		}
	case "tools/call":
		d.callOnce.Do(func() { close(d.toolsCalled) })
		okRes := map[string]any{
			"content": []map[string]any{harness.TextBlock("Opened Traceur on the background screen.")},
		}
		switch d.mode {
		case "toolint", "endtool":
			timer := time.NewTimer(3 * time.Second)
			defer timer.Stop()
			select {
			case <-timer.C:
				return okRes
			case <-ctx.Done():
				return nil
			case <-d.stopCh:
				return nil
			}
		case "toolerr":
			return map[string]any{
				"content": []map[string]any{harness.TextBlock("No such app")},
				"isError": true,
			}
		default:
			timer := time.NewTimer(300 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
				return okRes
			case <-ctx.Done():
				return nil
			case <-d.stopCh:
				return nil
			}
		}
	default:
		return map[string]any{}
	}
}

func (d *driver) read(timeout time.Duration, done func(map[string]any) bool) map[string]any {
	matched, _ := d.claude.Poll(timeout, func(o map[string]any) bool {
		d.events = append(d.events, o)
		d.handle(o)
		return done(o)
	})
	return matched
}

func (d *driver) until(timeout time.Duration, done func(map[string]any) bool) error {
	if d.read(timeout, done) == nil {
		return fmt.Errorf("%s 内没等到要等的输出", timeout)
	}
	return nil
}

// drainUntilEOF 持续读取输出直到进程关闭标准输出或超时，用于等待进程退出并收齐尾部事件。
func (d *driver) drainUntilEOF(timeout time.Duration) {
	d.read(timeout, func(map[string]any) bool { return false })
}

func (d *driver) waitExit() int {
	d.drainUntilEOF(15 * time.Second)
	if code, ok := d.claude.ExitCode(5 * time.Second); ok {
		return code
	}
	return -1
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

func isMessageStop(o map[string]any) bool {
	return harness.Str(o, "type") == "stream_event" && harness.Str(harness.Obj(o, "event"), "type") == "message_stop"
}

func isLifecycle(uuid, state string) func(map[string]any) bool {
	return func(o map[string]any) bool {
		return harness.Str(o, "type") == "command_lifecycle" &&
			harness.Str(o, "command_uuid") == uuid &&
			harness.Str(o, "state") == state
	}
}

func isTurnLifecycleDone(uuid string) func(map[string]any) bool {
	return func(o map[string]any) bool {
		if harness.Str(o, "type") != "command_lifecycle" || harness.Str(o, "command_uuid") != uuid {
			return false
		}
		st := harness.Str(o, "state")
		return st == "completed" || st == "cancelled"
	}
}

func (d *driver) hasEvent(pred func(map[string]any) bool) bool {
	return slices.ContainsFunc(d.events, pred)
}

func (d *driver) waitTurnEnd(uuid string) error {
	if err := d.until(60*time.Second, isResult); err != nil {
		return err
	}
	if d.hasEvent(isTurnLifecycleDone(uuid)) {
		return nil
	}
	return d.until(15*time.Second, isTurnLifecycleDone(uuid))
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
	select {
	case <-d.toolsListed:
	case <-time.After(30 * time.Second):
		return runResult{err: fmt.Errorf("30s 内没等到 stdio MCP tools/list")}
	}
	const firstUUID = "11111111-2222-4333-8444-555555555555"
	if d.mode == "early" {
		return d.playEarlyInterrupt(firstUUID)
	}
	d.user(firstUUID, "hi")

	if err := d.runModeAction(); err != nil {
		return runResult{err: err}
	}
	if strings.HasPrefix(d.mode, "end") {
		if err := d.until(60*time.Second, isResult); err != nil {
			return runResult{err: err}
		}
		code := d.waitExit()
		return runResult{events: d.events, requests: d.requests, exit: &code}
	}
	turnUUID := firstUUID
	if d.mode == "queue" {
		turnUUID = "33333333-2222-4333-8444-555555555555"
	}
	if err := d.waitTurnEnd(turnUUID); err != nil {
		return runResult{err: err}
	}
	if d.mode == "text" {
		return d.playTextControls()
	}
	return runResult{events: d.events, requests: d.requests}
}

// playEarlyInterrupt 把消息和停止一次写进去：Claude Code 读到停止时这一轮还没开始，只报撤回，没有 started 也没有 result。
func (d *driver) playEarlyInterrupt(uuid string) runResult {
	const id = "zeta-early"
	d.requests[id] = "interrupt"
	d.claude.SendRaw(harness.MustJSON(userLine(uuid, "hi")) + "\n" + harness.MustJSON(map[string]any{
		"type":       "control_request",
		"request_id": id,
		"request":    map[string]any{"subtype": "interrupt", "cancel_queued": true, "reason": "interrupt"},
	}))
	if err := d.until(15*time.Second, isResponse(id)); err != nil {
		return runResult{err: err}
	}
	// 撤回后不再有这一轮的输出
	d.read(time.Second, func(map[string]any) bool { return false })
	if d.hasEvent(isLifecycle(uuid, "started")) || d.hasEvent(isResult) || !d.hasEvent(isLifecycle(uuid, "cancelled")) {
		return runResult{err: fmt.Errorf("消息和停止一起到时应只报撤回：%v", d.events)}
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
	type action struct {
		wait        func(map[string]any) bool
		waitToolMCP bool
		subtype     string
	}
	actions := map[string]action{
		"slow":    {wait: isFirstDelta, subtype: "interrupt"},
		"toolint": {wait: isMessageStop, waitToolMCP: true, subtype: "interrupt"},
		"endslow": {wait: isFirstDelta, subtype: "end_session"},
		"endtool": {wait: isMessageStop, waitToolMCP: true, subtype: "end_session"},
	}
	if act, ok := actions[d.mode]; ok {
		if err := d.until(30*time.Second, act.wait); err != nil {
			return err
		}
		if act.waitToolMCP {
			select {
			case <-d.toolsCalled:
			case <-time.After(15 * time.Second):
				return fmt.Errorf("15s 内没等到 stdio MCP tools/call")
			}
		}
		d.control(map[string]any{"subtype": act.subtype})
		return nil
	}
	if d.mode == "queue" {
		return d.runQueueAction()
	}
	return nil
}

func (d *driver) runQueueAction() error {
	if err := d.until(30*time.Second, isFirstDelta); err != nil {
		return err
	}
	const (
		queuedB = "33333333-2222-4333-8444-555555555555"
		queuedC = "44444444-2222-4333-8444-555555555555"
	)
	d.user(queuedB, "B")
	d.user(queuedC, "C")
	if err := d.until(15*time.Second, func(map[string]any) bool {
		return d.hasEvent(isLifecycle(queuedB, "queued")) && d.hasEvent(isLifecycle(queuedC, "queued"))
	}); err != nil {
		return err
	}
	cancelID := d.control(map[string]any{
		"subtype":      "cancel_async_message",
		"message_uuid": queuedC,
	})
	if err := d.until(5*time.Second, isResponse(cancelID)); err != nil {
		return err
	}
	d.control(map[string]any{"subtype": "interrupt"})
	return d.waitTurnEnd("11111111-2222-4333-8444-555555555555")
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
	const secondUUID = "21111111-2222-4333-8444-555555555555"
	d.user(secondUUID, "again")
	if err := d.waitTurnEnd(secondUUID); err != nil {
		return runResult{err: err}
	}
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
	homes := make([]string, len(cases)*2)

	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	run := func(slot *runResult, homeSlot *string, tc scenarioCase, useFake bool) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			*slot, *homeSlot = recordCase(t, tc, fakeScript, rules, useFake)
		}()
	}
	for i, tc := range cases {
		run(&results[i].real, &homes[i*2], tc, false)
		run(&results[i].faked, &homes[i*2+1], tc, true)
	}
	wg.Wait()
	t.Cleanup(func() { proctest.KillUsing(t, homes...) })
	if t.Failed() {
		return
	}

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
