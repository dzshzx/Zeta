package code

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

type toolCall struct {
	name  string
	input map[string]any
}

type toolResult struct {
	content string
	isError bool
}

type fixture struct {
	t      *testing.T
	home   string
	server *httptest.Server

	mu            sync.Mutex
	script        []toolCall
	results       []toolResult
	titleRequests []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	f := &fixture{
		t:    t,
		home: harness.NewHome(t),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixture) setScript(calls ...toolCall) {
	f.mu.Lock()
	f.script = calls
	f.mu.Unlock()
}

func (f *fixture) getResults() []toolResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]toolResult, len(f.results))
	copy(out, f.results)
	return out
}

func (f *fixture) getTitleRequests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.titleRequests))
	copy(out, f.titleRequests)
	return out
}

func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	if !harness.IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body, ok := harness.ParseObj(string(raw))
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	blocks, stop := f.replyTo(body)
	stream, _ := harness.Bool(body, "stream")
	harness.WriteMessagesResponse(w, stream, "msg_fake", "claude-fake", 10, blocks, stop)
}

func (f *fixture) replyTo(body map[string]any) ([]map[string]any, string) {
	system := harness.TextOf(body["system"])
	messages := harness.Arr(body, "messages")
	tools := harness.Arr(body, "tools")
	if strings.Contains(system, "naming a coding session") {
		f.mu.Lock()
		f.titleRequests = append(f.titleRequests, harness.MustJSON(messages))
		f.mu.Unlock()
		return []map[string]any{harness.TextBlock(`{"title":"假标题 一号"}`)}, "end_turn"
	}
	if len(tools) == 0 {
		return []map[string]any{harness.TextBlock("ok")}, "end_turn"
	}
	seen := extractToolResults(messages)
	f.mu.Lock()
	f.results = seen
	var next *toolCall
	if len(seen) < len(f.script) {
		c := f.script[len(seen)]
		next = &c
	}
	f.mu.Unlock()
	if next == nil {
		return []map[string]any{harness.TextBlock("done")}, "end_turn"
	}
	return []map[string]any{harness.ToolUseBlock(fmt.Sprintf("toolu_%d", len(seen)), next.name, next.input)}, "tool_use"
}

func extractToolResults(messages []any) []toolResult {
	var out []toolResult
	for _, raw := range messages {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, item := range harness.Arr(m, "content") {
			b, ok := item.(map[string]any)
			if !ok || harness.Str(b, "type") != "tool_result" {
				continue
			}
			isErr, _ := harness.Bool(b, "is_error")
			out = append(out, toolResult{content: harness.TextOf(b["content"]), isError: isErr})
		}
	}
	return out
}

func bashCall(command string) toolCall {
	return toolCall{
		name:  "Bash",
		input: map[string]any{"command": command, "description": "test"},
	}
}

func (f *fixture) startClaude(mode, settings string) *harness.Claude {
	f.t.Helper()
	c := harness.StartClaude(f.t, harness.ClaudeOptions{
		Home:     f.home,
		BaseURL:  f.server.URL,
		Settings: settings,
		Args:     []string{"--permission-prompt-tool", "stdio", "--permission-mode", mode},
	})
	c.Send(map[string]any{
		"type":       "control_request",
		"request_id": "init",
		"request":    map[string]any{"subtype": "initialize"},
	})
	return c
}

func turnDenyingAll(c *harness.Claude, prompt string) []string {
	var asks []string
	c.User(prompt, "", nil)
	c.Until(60*time.Second, func(o map[string]any) bool {
		if harness.Str(o, "type") == "control_request" && harness.Str(harness.Obj(o, "request"), "subtype") == "can_use_tool" {
			asks = append(asks, harness.Str(harness.Obj(o, "request"), "tool_name"))
			c.Respond(harness.Str(o, "request_id"), map[string]any{
				"behavior": "deny",
				"message":  "USER-DENIED",
			})
		}
		return harness.Str(o, "type") == "result"
	})
	return asks
}

func (f *fixture) transcriptTitles() []string {
	seen := make(map[string]bool)
	var titles []string
	root := filepath.Join(f.home, ".claude", "projects")
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		for _, line := range strings.Split(string(data), "\n") {
			o, ok := harness.ParseObj(line)
			if !ok {
				continue
			}
			typ := harness.Str(o, "type")
			if typ != "ai-title" && typ != "custom-title" {
				continue
			}
			val := harness.Str(o, "aiTitle")
			if val == "" {
				val = harness.Str(o, "customTitle")
			}
			entry := typ + ":" + val
			if !seen[entry] {
				seen[entry] = true
				titles = append(titles, entry)
			}
		}
		return nil
	})
	return titles
}

func sessionEndHook(logPath string) string {
	return fmt.Sprintf(`{"hooks":{"SessionEnd":[{"hooks":[{"type":"command","command":"cat >> %s; echo >> %s"}]}]}}`, logPath, logPath)
}

func sessionEndReasons(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		o, ok := harness.ParseObj(line)
		if !ok {
			t.Fatalf("hook 日志不是 JSON：%q", line)
		}
		out = append(out, harness.Str(o, "reason"))
	}
	return out
}

func hasToolUse(o map[string]any) bool {
	if harness.Str(o, "type") != "assistant" {
		return false
	}
	msg := harness.Obj(o, "message")
	return strings.Contains(harness.MustJSON(msg["content"]), `"tool_use"`)
}

func indexStarted(events []map[string]any, uuid string) int {
	for i, e := range events {
		if harness.Str(e, "type") == "command_lifecycle" &&
			harness.Str(e, "command_uuid") == uuid &&
			harness.Str(e, "state") == "started" {
			return i
		}
	}
	return -1
}

func TestBypassModeStillHonoursDenyAndAsk(t *testing.T) {
	f := newFixture(t)
	f.setScript(bashCall("touch denied.txt"), bashCall("mkdir asked"), bashCall("touch -c free.txt"))
	c := f.startClaude("bypassPermissions", `{"permissions":{"deny":["Bash(touch denied.txt)"],"ask":["Bash(mkdir:*)"]}}`)

	asks := turnDenyingAll(c, "run the tools")
	if !slices.Equal(asks, []string{"Bash"}) {
		t.Fatalf("asks=%v，应为 [Bash]", asks)
	}
	res := f.getResults()
	if len(res) < 3 {
		t.Fatalf("results=%v", res)
	}
	if !res[0].isError || !strings.Contains(res[0].content, "denied") {
		t.Fatalf("results[0]=%+v", res[0])
	}
	if res[1] != (toolResult{content: "USER-DENIED", isError: true}) {
		t.Fatalf("results[1]=%+v", res[1])
	}
	if res[2].isError {
		t.Fatalf("results[2]=%+v", res[2])
	}
	if _, err := os.Stat(filepath.Join(f.home, "proj", "denied.txt")); err == nil {
		t.Fatal("denied.txt 不应存在")
	}
	if got := f.getTitleRequests(); len(got) != 0 {
		t.Fatalf("-p 模式不应自动起标题：%v", got)
	}
	titleResp := c.Control(map[string]any{
		"subtype":     "generate_session_title",
		"description": "帮我给设置页加一个工具权限页面\n\ndone",
		"persist":     true,
	})
	if got := harness.Str(harness.Obj(titleResp, "response"), "title"); got != "假标题 一号" {
		t.Fatalf("title=%q", got)
	}
	if got := len(f.getTitleRequests()); got != 1 {
		t.Fatalf("titleRequests 数量=%d，应为 1", got)
	}
	c.Close()

	if got := f.transcriptTitles(); !slices.Equal(got, []string{"ai-title:假标题 一号"}) {
		t.Fatalf("transcriptTitles=%v", got)
	}
}

func TestAskBeatsAllowAndCustomTitlesStay(t *testing.T) {
	f := newFixture(t)
	f.setScript(bashCall("touch made.txt"))
	c := f.startClaude("default", `{"permissions":{"allow":["Bash(touch:*)"],"ask":["Bash"]}}`)

	asks := turnDenyingAll(c, "run the tools")
	if !slices.Equal(asks, []string{"Bash"}) {
		t.Fatalf("asks=%v", asks)
	}
	res := f.getResults()
	if len(res) == 0 || res[0] != (toolResult{content: "USER-DENIED", isError: true}) {
		t.Fatalf("results=%v", res)
	}
	c.Control(map[string]any{
		"subtype": "rename_session",
		"title":   "我起的名字",
		"source":  "host",
	})
	titleResp := c.Control(map[string]any{
		"subtype":     "generate_session_title",
		"description": "帮我给设置页加一个工具权限页面",
		"persist":     true,
	})
	if got := harness.Str(harness.Obj(titleResp, "response"), "title"); got != "我起的名字" {
		t.Fatalf("已有自定义标题应原样返回：%q", got)
	}
	shortResp := c.Control(map[string]any{
		"subtype":     "generate_session_title",
		"description": "你好",
		"persist":     false,
	})
	if _, ok := harness.StrOK(harness.Obj(shortResp, "response"), "title"); ok {
		t.Fatalf("内容太短不应起标题：%v", shortResp)
	}
	c.Close()

	if got := f.getTitleRequests(); len(got) != 0 {
		t.Fatalf("不应请求小模型起标题：%v", got)
	}
	if got := f.transcriptTitles(); !slices.Equal(got, []string{"custom-title:我起的名字"}) {
		t.Fatalf("transcriptTitles=%v", got)
	}
}

func TestEndSessionExitsLikeExitCommand(t *testing.T) {
	f := newFixture(t)
	logPath := filepath.Join(f.home, "session-end.log")
	c := f.startClaude("bypassPermissions", sessionEndHook(logPath))
	defer c.Close()

	turnDenyingAll(c, "say hi")
	resp := c.Control(map[string]any{"subtype": "end_session"})
	if got := harness.Str(resp, "subtype"); got != "success" {
		t.Fatalf("end_session 应答=%v", resp)
	}
	code, exited := c.ExitCode(60 * time.Second)
	if !exited || code != 0 {
		t.Fatalf("exitCode=%d exited=%t，应为 0", code, exited)
	}
	if got := sessionEndReasons(t, logPath); !slices.Equal(got, []string{"other"}) {
		t.Fatalf("SessionEnd reasons=%v", got)
	}
}

func TestEndSessionStopsTheRunningTurn(t *testing.T) {
	f := newFixture(t)
	f.setScript(bashCall("timeout 300 tail -f /dev/null"))
	logPath := filepath.Join(f.home, "session-end.log")
	c := f.startClaude("bypassPermissions", sessionEndHook(logPath))
	defer c.Close()

	c.User("run the tools", "44444444-2222-4333-8444-555555555555", nil)
	c.Until(60*time.Second, hasToolUse)
	c.Send(map[string]any{
		"type":       "control_request",
		"request_id": "end",
		"request":    map[string]any{"subtype": "end_session"},
	})
	events := c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })
	result := events[len(events)-1]
	if got := harness.Str(result, "subtype"); got != "error_during_execution" {
		t.Fatalf("result subtype=%q，应为 error_during_execution", got)
	}
	code, exited := c.ExitCode(60 * time.Second)
	if !exited || code != 1 {
		t.Fatalf("exitCode=%d exited=%t，应为 1", code, exited)
	}
	if got := sessionEndReasons(t, logPath); !slices.Equal(got, []string{"other"}) {
		t.Fatalf("SessionEnd reasons=%v", got)
	}
}

func TestFollowUpJoinsTheRunningTurn(t *testing.T) {
	f := newFixture(t)
	f.setScript(bashCall("sleep 2"))
	first := "11111111-2222-4333-8444-555555555555"
	second := "33333333-2222-4333-8444-555555555555"
	c := f.startClaude("bypassPermissions", "{}")
	defer c.Close()

	c.User("run the tools", first, nil)
	events := c.Until(60*time.Second, hasToolUse)
	c.User("then say done", second, nil)
	events = append(events, c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })...)
	events = append(events, c.Settle(3*time.Second)...)

	if indexStarted(events, first) < 0 {
		t.Fatal("第一条应有 started")
	}
	resIdx := slices.IndexFunc(events, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })
	secIdx := indexStarted(events, second)
	if secIdx < 0 || secIdx >= resIdx {
		t.Fatalf("插话应在 result 之前有 started：secIdx=%d resIdx=%d", secIdx, resIdx)
	}
	resultCount := 0
	for _, e := range events {
		if harness.Str(e, "type") == "result" {
			resultCount++
		}
	}
	if resultCount != 1 {
		t.Fatalf("两条消息应只出一个 result，实际 %d", resultCount)
	}
}

func TestSendNowDeliversWithoutWaitingForTheTool(t *testing.T) {
	f := newFixture(t)
	f.setScript(bashCall("timeout 40 tail -f /dev/null"))
	first := "11111111-2222-4333-8444-666666666666"
	second := "33333333-2222-4333-8444-666666666666"
	c := f.startClaude("bypassPermissions", "{}")
	defer c.Close()

	c.User("run the tools", first, nil)
	events := c.Until(60*time.Second, hasToolUse)
	inits := harness.SystemEvents(events, "init")
	if len(inits) == 0 {
		t.Fatal("缺少 system init")
	}
	caps := harness.MustJSON(inits[0]["capabilities"])
	if !strings.Contains(caps, `"interrupt_send_now_v1"`) {
		t.Fatalf("init 应声明 interrupt_send_now_v1：%s", caps)
	}
	movesAside := strings.Contains(caps, `"background_tasks_moves_bash_v1"`)

	c.User("then say done", second, nil)
	events = append(events, c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "command_lifecycle" &&
			harness.Str(o, "command_uuid") == second &&
			harness.Str(o, "state") == "queued"
	})...)

	asked := time.Now()
	c.Send(map[string]any{
		"type":       "control_request",
		"request_id": "send-now",
		"request": map[string]any{
			"subtype":      "interrupt",
			"send_now":     true,
			"message_uuid": second,
		},
	})
	events = append(events, c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })...)
	waited := time.Since(asked)
	if waited >= 25*time.Second {
		t.Fatalf("没等那条 40 秒的命令跑完（等了 %v）", waited)
	}
	verifySendNowOutcome(t, c, events, second, movesAside)
}

func verifySendNowOutcome(t *testing.T, c *harness.Claude, events []map[string]any, second string, movesAside bool) {
	t.Helper()
	var answer map[string]any
	for _, e := range events {
		if harness.Str(e, "type") == "control_response" && harness.Str(harness.Obj(e, "response"), "request_id") == "send-now" {
			answer = harness.Obj(harness.Obj(e, "response"), "response")
			break
		}
	}
	result := events[len(events)-1]
	if movesAside {
		if got := harness.Str(answer, "send_now"); got != "delivering" {
			t.Fatalf("send_now=%q，应为 delivering", got)
		}
		if got := harness.Str(result, "subtype"); got != "success" {
			t.Fatalf("这一轮没被打断：subtype=%q", got)
		}
		secIdx := indexStarted(events, second)
		if secIdx < 0 || secIdx >= len(events)-1 {
			t.Fatalf("插话应并进这一轮：secIdx=%d len=%d", secIdx, len(events))
		}
		moved := false
		for _, e := range harness.SystemEvents(events, "background_tasks_changed") {
			if len(harness.Arr(e, "tasks")) > 0 {
				moved = true
				break
			}
		}
		if !moved {
			t.Fatal("命令应挪到了后台")
		}
		return
	}
	if got := harness.Str(answer, "send_now"); got != "stopped" {
		t.Fatalf("send_now=%q，应为 stopped", got)
	}
	if got := harness.MustJSON(answer["still_queued"]); got != fmt.Sprintf(`["%s"]`, second) {
		t.Fatalf("排队的消息应在：%s", got)
	}
	if indexStarted(events, second) != -1 {
		t.Fatal("stopped 时第二条不应已 started")
	}
	events = append(events, c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })...)
	if indexStarted(events, second) < 0 {
		t.Fatal("插话应接着另起一轮")
	}
}
