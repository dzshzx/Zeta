package task

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

const subagentMarker = "SUBAGENT-PROMPT"

var fullSubagentRecord = []string{
	"prompt:" + subagentMarker + " look around",
	"checking first",
	"tool:Bash",
	"result",
	"REPORT: all good",
}

type toolCall struct {
	name  string
	input map[string]any
}

type fixture struct {
	t      *testing.T
	home   string
	server *httptest.Server

	mu     sync.Mutex
	script []toolCall

	subagentWaits     atomic.Bool
	pauseBeforeReport atomic.Bool
	subagentGate      chan struct{}
	reportGate        chan struct{}
	subagentOnce      sync.Once
	reportOnce        sync.Once
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	f := &fixture{
		t:            t,
		home:         harness.NewHome(t),
		subagentGate: make(chan struct{}),
		reportGate:   make(chan struct{}),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	// 先关闸再关 server（t.Cleanup LIFO），避免挂起请求拖慢 Close
	t.Cleanup(f.server.Close)
	t.Cleanup(func() {
		f.openSubagentGate()
		f.openReportGate()
	})
	return f
}

func (f *fixture) openSubagentGate() { f.subagentOnce.Do(func() { close(f.subagentGate) }) }
func (f *fixture) openReportGate()   { f.reportOnce.Do(func() { close(f.reportGate) }) }

func (f *fixture) setScript(calls ...toolCall) {
	f.mu.Lock()
	f.script = calls
	f.mu.Unlock()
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
	messages := harness.Arr(body, "messages")
	tools := harness.Arr(body, "tools")
	results := countToolResults(messages)
	var firstText string
	if len(messages) > 0 {
		if m0, ok := messages[0].(map[string]any); ok {
			firstText = harness.TextOf(m0["content"])
		}
	}
	if len(tools) == 0 {
		return []map[string]any{harness.TextBlock("ok")}, "end_turn"
	}
	if strings.Contains(firstText, subagentMarker) {
		return f.subagentReply(results)
	}
	f.mu.Lock()
	var next *toolCall
	if results < len(f.script) {
		c := f.script[results]
		next = &c
	}
	f.mu.Unlock()
	if next != nil {
		return []map[string]any{harness.ToolUseBlock(fmt.Sprintf("toolu_%d", results), next.name, next.input)}, "tool_use"
	}
	return []map[string]any{harness.TextBlock("done")}, "end_turn"
}

func countToolResults(messages []any) int {
	total := 0
	for _, raw := range messages {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, item := range harness.Arr(m, "content") {
			if b, ok := item.(map[string]any); ok && harness.Str(b, "type") == "tool_result" {
				total++
			}
		}
	}
	return total
}

func waitGate(ch <-chan struct{}) {
	select {
	case <-ch:
	case <-time.After(60 * time.Second):
	}
}

func (f *fixture) subagentReply(results int) ([]map[string]any, string) {
	if f.subagentWaits.Load() {
		waitGate(f.subagentGate)
	}
	if f.pauseBeforeReport.Load() && results > 0 {
		waitGate(f.reportGate)
	}
	if results > 0 {
		return []map[string]any{harness.TextBlock("REPORT: all good")}, "end_turn"
	}
	return []map[string]any{
		harness.TextBlock("checking first"),
		harness.ToolUseBlock("toolu_s0", "Bash", map[string]any{
			"command":     "echo from-sub",
			"description": "sub step",
		}),
	}, "tool_use"
}

func (f *fixture) startClaude(asZeta bool) *harness.Claude {
	f.t.Helper()
	c := harness.StartClaude(f.t, harness.ClaudeOptions{
		Home:      f.home,
		BaseURL:   f.server.URL,
		Args:      []string{"--permission-prompt-tool", "stdio", "--permission-mode", "bypassPermissions"},
		FastClose: true,
	})
	if asZeta {
		c.Control(harness.InitializeWithPerTaskStop())
	} else {
		c.Control(map[string]any{"subtype": "initialize"})
	}
	return c
}

func turn(c *harness.Claude, prompt string) {
	c.User(prompt, "", nil)
	c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })
}

func taskOutput(c *harness.Claude, id string) map[string]any {
	return c.Control(map[string]any{"subtype": "get_task_output", "task_id": id})
}

func awaitOutput(t *testing.T, c *harness.Claude, id, text string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		resp := taskOutput(c, id)
		if strings.Contains(harness.Str(harness.Obj(resp, "response"), "output"), text) {
			return resp
		}
		if time.Now().After(deadline) {
			t.Fatalf("输出里一直没有 %s：%v", text, resp)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func systemSince(events []map[string]any, from int) []string {
	var out []string
	for _, e := range events[from:] {
		if harness.Str(e, "type") == "system" {
			if sub := harness.Str(e, "subtype"); sub != "" {
				out = append(out, sub)
			}
		}
	}
	return out
}

func sessionIDOf(t *testing.T, c *harness.Claude) string {
	t.Helper()
	for _, e := range c.Events() {
		if harness.Str(e, "type") == "result" {
			return harness.Str(e, "session_id")
		}
	}
	t.Fatal("没找到 result 里的 session_id")
	return ""
}

func (f *fixture) projectDir() (string, bool) {
	entries, err := os.ReadDir(filepath.Join(f.home, ".claude", "projects"))
	if err != nil || len(entries) != 1 {
		return "", false
	}
	return filepath.Join(f.home, ".claude", "projects", entries[0].Name()), true
}

func (f *fixture) subagentMeta(session, id string) (map[string]any, bool) {
	proj, ok := f.projectDir()
	if !ok {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(proj, session, "subagents", "agent-"+id+".meta.json"))
	if err != nil {
		return nil, false
	}
	return harness.ParseObj(string(data))
}

func (f *fixture) subagentRecord(session, id string) []string {
	proj, ok := f.projectDir()
	if !ok {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(proj, session, "subagents", "agent-"+id+".jsonl"))
	if err != nil {
		return nil
	}
	var events []map[string]any
	for _, line := range strings.Split(string(data), "\n") {
		if o, ok := harness.ParseObj(line); ok {
			events = append(events, o)
		}
	}
	var out []string
	for _, e := range events {
		if harness.Str(e, "type") == "user" {
			if p := promptOf(e); p != "" {
				out = append(out, "prompt:"+p)
			}
			break
		}
	}
	for _, e := range events {
		out = append(out, recordSteps(e)...)
	}
	return out
}

func promptOf(event map[string]any) string {
	content := harness.Obj(event, "message")["content"]
	switch v := content.(type) {
	case string:
		return v
	case []any:
		for _, raw := range v {
			if m, ok := raw.(map[string]any); ok {
				if s := harness.Str(m, "text"); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func recordSteps(event map[string]any) []string {
	isAssistant := harness.Str(event, "type") == "assistant"
	var steps []string
	for _, raw := range harness.Arr(harness.Obj(event, "message"), "content") {
		b, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch harness.Str(b, "type") {
		case "text":
			if isAssistant {
				if s := harness.Str(b, "text"); s != "" {
					steps = append(steps, s)
				}
			}
		case "tool_use":
			steps = append(steps, "tool:"+harness.Str(b, "name"))
		case "tool_result":
			steps = append(steps, "result")
		}
	}
	return steps
}

func bashCall(command, desc string, bg bool) toolCall {
	input := map[string]any{"command": command, "description": desc}
	if bg {
		input["run_in_background"] = true
	}
	return toolCall{name: "Bash", input: input}
}

func agentInput(bg bool) map[string]any {
	return map[string]any{
		"description":       "look around",
		"prompt":            subagentMarker + " look around",
		"subagent_type":     "general-purpose",
		"run_in_background": bg,
	}
}

func (f *fixture) foregroundPath() string {
	return filepath.Join(f.home, "foreground.log")
}

func isTailRunning(target string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if isZombie(pid) {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil || len(data) == 0 {
			continue
		}
		argv := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
		if len(argv) < 2 {
			continue
		}
		if (argv[0] == "tail" || strings.HasSuffix(argv[0], "/tail")) && slices.Contains(argv[1:], target) {
			return true
		}
	}
	return false
}

func isZombie(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}
	s := string(data)
	idx := strings.LastIndex(s, ") ")
	return idx < 0 || strings.HasPrefix(s[idx+2:], "Z")
}

func (f *fixture) awaitForeground(failure string, running bool) {
	f.t.Helper()
	target := f.foregroundPath()
	if !harness.WaitUntil(30*time.Second, func() bool { return isTailRunning(target) == running }) {
		f.t.Fatal(failure)
	}
}

func (f *fixture) backgroundWorkScript() []toolCall {
	harness.WriteFile(f.t, f.foregroundPath(), "", 0o644)
	return []toolCall{
		bashCall("sleep 300", "bg sleeper", true),
		{name: "Agent", input: agentInput(true)},
		bashCall("tail -f "+f.foregroundPath(), "foreground tail", false),
	}
}

func (f *fixture) interruptWithBackgroundWork(c *harness.Claude) []map[string]any {
	f.t.Helper()
	c.User("go", "", nil)
	c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "assistant" && strings.Contains(harness.MustJSON(o), "toolu_2")
	})
	f.awaitForeground("前台命令没有起来", true)
	before := len(c.Events())
	ans := c.Control(map[string]any{"subtype": "interrupt"})
	if got := harness.Str(ans, "subtype"); got != "success" {
		f.t.Fatalf("interrupt 应成功：%v", ans)
	}
	c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })
	f.awaitForeground("停止这一轮后前台命令还在跑", false)
	c.Settle(2 * time.Second)
	return c.Events()[before:]
}

func singleTaskFromChanged(t *testing.T, events []map[string]any) map[string]any {
	t.Helper()
	changed := harness.SystemEvents(events, "background_tasks_changed")
	if len(changed) == 0 {
		t.Fatal("缺少 background_tasks_changed")
	}
	tasks := harness.Arr(changed[0], "tasks")
	if len(tasks) != 1 {
		t.Fatalf("tasks 数量=%d，应为 1", len(tasks))
	}
	m, _ := tasks[0].(map[string]any)
	return m
}

func TestBackgroundCommandOutputAndStop(t *testing.T) {
	f := newFixture(t)
	f.setScript(bashCall("echo hello-bg; sleep 0.3; echo second-line; sleep 300", "ticker in background", true))
	c := f.startClaude(false)
	defer c.Close()

	turn(c, "go")
	events := c.Events()
	listed := singleTaskFromChanged(t, events)
	if harness.Str(listed, "task_type") != "local_bash" || harness.Str(listed, "description") != "ticker in background" {
		t.Fatalf("listed=%v", listed)
	}
	id := harness.Str(listed, "task_id")
	order := systemSince(events, 0)
	if slices.Index(order, "background_tasks_changed") >= slices.Index(order, "task_started") {
		t.Fatalf("事件顺序不对：%v", order)
	}
	started := harness.SystemEvents(events, "task_started")
	if len(started) != 1 {
		t.Fatalf("task_started 数量=%d", len(started))
	}
	if bg, _ := harness.Bool(started[0], "is_backgrounded"); harness.Str(started[0], "task_id") != id ||
		harness.Str(started[0], "tool_use_id") != "toolu_0" || !bg {
		t.Fatalf("task_started=%v", started[0])
	}

	outResp := awaitOutput(t, c, id, "second-line")
	body := harness.Obj(outResp, "response")
	totalBytes, _ := harness.Int64(body, "total_bytes")
	truncated, okTrunc := harness.Bool(body, "truncated")
	if harness.Str(outResp, "subtype") != "success" ||
		harness.Str(body, "output") != "hello-bg\nsecond-line\n" ||
		totalBytes != 21 || !okTrunc || truncated {
		t.Fatalf("get_task_output 不对：%v", outResp)
	}

	before := len(c.Events())
	stopped := c.Control(map[string]any{"subtype": "stop_task", "task_id": id})
	if harness.Str(stopped, "subtype") != "success" {
		t.Fatalf("stop_task 应成功：%v", stopped)
	}
	allNow := c.Events()
	if got := systemSince(allNow, before); !slices.Equal(got, []string{"task_updated", "task_notification", "background_tasks_changed"}) {
		t.Fatalf("stop 后事件顺序不对：%v", got)
	}
	since := allNow[before:]
	if got := harness.Str(harness.Obj(harness.SystemEvents(since, "task_updated")[0], "patch"), "status"); got != "killed" {
		t.Fatalf("patch.status=%q", got)
	}
	if got := harness.Str(harness.SystemEvents(since, "task_notification")[0], "status"); got != "stopped" {
		t.Fatalf("notification status=%q", got)
	}
	if got := len(harness.Arr(harness.SystemEvents(since, "background_tasks_changed")[0], "tasks")); got != 0 {
		t.Fatalf("清单应为空：%d", got)
	}
	if matched, _ := c.Poll(3*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "init"
	}); matched != nil {
		t.Fatalf("停后台命令不应另起一轮：%v", matched)
	}
	if out := harness.Str(harness.Obj(taskOutput(c, id), "response"), "output"); !strings.HasSuffix(out, "[killed]\n") {
		t.Fatalf("停后输出末尾应标 [killed]：%q", out)
	}
	unknown := c.Control(map[string]any{"subtype": "stop_task", "task_id": "bnotexist1"})
	if harness.Str(unknown, "subtype") != "success" {
		t.Fatalf("未知任务也应答 success：%v", unknown)
	}
}

func TestBackgroundSubagentReportsAndStartsATurn(t *testing.T) {
	f := newFixture(t)
	f.subagentWaits.Store(true)
	f.setScript(toolCall{name: "Agent", input: agentInput(true)})
	c := f.startClaude(false)
	defer c.Close()

	turn(c, "go")
	started := harness.SystemEvents(c.Events(), "task_started")[0]
	id := harness.Str(started, "task_id")
	if harness.Str(started, "task_type") != "local_agent" ||
		harness.Str(started, "subagent_type") != "general-purpose" ||
		harness.Str(started, "prompt") != subagentMarker+" look around" {
		t.Fatalf("started=%v", started)
	}
	if got := harness.Str(taskOutput(c, id), "subtype"); got != "error" {
		t.Fatalf("子代理 get_task_output 应答 error：%q", got)
	}
	f.openSubagentGate()

	c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "task_notification"
	})
	c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "init"
	})
	c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })

	events := c.Events()
	progress := harness.SystemEvents(events, "task_progress")
	if len(progress) == 0 || harness.Str(progress[0], "last_tool_name") != "Bash" {
		t.Fatalf("task_progress=%v", progress)
	}
	done := harness.SystemEvents(events, "task_notification")
	if len(done) != 1 || harness.Str(done[0], "status") != "completed" || harness.Str(done[0], "summary") != "REPORT: all good" {
		t.Fatalf("task_notification=%v", done)
	}
}

func TestStoppedSubagentStartsATurn(t *testing.T) {
	f := newFixture(t)
	f.subagentWaits.Store(true)
	f.setScript(toolCall{name: "Agent", input: agentInput(true)})
	c := f.startClaude(false)
	defer c.Close()

	turn(c, "go")
	id := harness.Str(harness.SystemEvents(c.Events(), "task_started")[0], "task_id")
	before := len(c.Events())
	inits := len(harness.SystemEvents(c.Events(), "init"))
	c.Control(map[string]any{"subtype": "stop_task", "task_id": id})

	if !slices.Contains(systemSince(c.Events(), before), "background_tasks_changed") {
		c.Until(60*time.Second, func(o map[string]any) bool {
			return harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "background_tasks_changed"
		})
	}
	var filtered []string
	for _, s := range systemSince(c.Events(), before) {
		if s != "init" {
			filtered = append(filtered, s)
		}
	}
	if !slices.Equal(filtered, []string{"task_updated", "task_notification", "background_tasks_changed"}) {
		t.Fatalf("事件顺序不对：%v", filtered)
	}
	if got := harness.Str(harness.SystemEvents(c.Events(), "task_notification")[0], "status"); got != "stopped" {
		t.Fatalf("notification status=%q", got)
	}
	if len(harness.SystemEvents(c.Events(), "init")) == inits {
		c.Until(60*time.Second, func(o map[string]any) bool {
			return harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "init"
		})
	}
	session := sessionIDOf(t, c)
	var meta map[string]any
	if !harness.WaitUntil(60*time.Second, func() bool {
		m, ok := f.subagentMeta(session, id)
		if !ok {
			return false
		}
		meta = m
		stopped, _ := harness.Bool(m, "stoppedByUser")
		return stopped
	}) {
		t.Fatal("meta 一直没记上 stoppedByUser")
	}
	if _, exists := meta["finished"]; exists && meta["finished"] != nil {
		t.Fatalf("被停的子代理不应有 finished：%v", meta)
	}
}

func TestMonitorIsALocalBashTaskWithOutput(t *testing.T) {
	f := newFixture(t)
	command := "for i in 1 2 3; do echo evt-$i; sleep 0.3; done; sleep 300"
	f.setScript(
		toolCall{name: "ToolSearch", input: map[string]any{"query": "select:Monitor", "max_results": 1}},
		toolCall{name: "Monitor", input: map[string]any{"description": "watch events", "timeout_ms": 60000, "command": command}},
	)
	c := f.startClaude(false)
	defer c.Close()

	turn(c, "go")
	events := c.Events()
	listed := singleTaskFromChanged(t, events)
	if harness.Str(listed, "task_type") != "local_bash" {
		t.Fatalf("Monitor task_type=%q", harness.Str(listed, "task_type"))
	}
	id := harness.Str(listed, "task_id")
	if got := harness.Str(harness.Obj(awaitOutput(t, c, id, "evt-3"), "response"), "output"); got != "evt-1\nevt-2\nevt-3\n" {
		t.Fatalf("Monitor output=%q", got)
	}
	started := harness.SystemEvents(events, "task_started")[0]
	if harness.Str(started, "task_id") != id || harness.Str(started, "tool_use_id") != "toolu_1" {
		t.Fatalf("Monitor task_started=%v", started)
	}
}

func TestForegroundSubagentIsRecordedAndOnlyPartlyStreamed(t *testing.T) {
	f := newFixture(t)
	f.setScript(toolCall{name: "Agent", input: agentInput(false)})
	c := f.startClaude(false)
	defer c.Close()

	turn(c, "go")
	events := c.Events()
	started := harness.SystemEvents(events, "task_started")[0]
	if bg, ok := harness.Bool(started, "is_backgrounded"); !ok || bg {
		t.Fatalf("前台子代理 is_backgrounded=%v", started["is_backgrounded"])
	}
	id := harness.Str(started, "task_id")

	var agentResult map[string]any
	for _, e := range events {
		if harness.Str(e, "type") == "user" && e["parent_tool_use_id"] == nil && harness.Obj(e, "tool_use_result") != nil {
			agentResult = e
			break
		}
	}
	if agentResult == nil || harness.Str(harness.Obj(agentResult, "tool_use_result"), "agentId") != id {
		t.Fatalf("Agent tool_use_result agentId 不对：%v", agentResult)
	}

	var toolUseIDs []string
	for _, e := range events {
		if harness.Str(e, "parent_tool_use_id") != "toolu_0" {
			continue
		}
		if harness.Str(e, "agent_id") != id {
			t.Fatalf("内部事件 agent_id=%q，应为 %q", harness.Str(e, "agent_id"), id)
		}
		if harness.Str(e, "type") != "assistant" {
			continue
		}
		for _, raw := range harness.Arr(harness.Obj(e, "message"), "content") {
			b, _ := raw.(map[string]any)
			switch harness.Str(b, "type") {
			case "tool_use":
				toolUseIDs = append(toolUseIDs, harness.Str(b, "id"))
			case "text":
				t.Fatalf("前台子代理流里不应送 text 块：%v", b)
			}
		}
	}
	if !slices.Equal(toolUseIDs, []string{"toolu_s0"}) {
		t.Fatalf("内部 tool_use=%v", toolUseIDs)
	}

	session := sessionIDOf(t, c)
	meta, ok := f.subagentMeta(session, id)
	if !ok {
		t.Fatal("读不到 meta.json")
	}
	finished, _ := harness.Bool(meta, "finished")
	if harness.Str(meta, "toolUseId") != "toolu_0" || harness.Str(meta, "requestShape") != "foreground" || !finished {
		t.Fatalf("meta=%v", meta)
	}
	if got := f.subagentRecord(session, id); !slices.Equal(got, fullSubagentRecord) {
		t.Fatalf("record=%v，应为 %v", got, fullSubagentRecord)
	}
}

func TestBackgroundSubagentRecordIsReadWhileItRuns(t *testing.T) {
	f := newFixture(t)
	f.subagentWaits.Store(true)
	f.pauseBeforeReport.Store(true)
	f.setScript(toolCall{name: "Agent", input: agentInput(true)})
	c := f.startClaude(false)
	defer c.Close()

	turn(c, "go")
	id := harness.Str(harness.SystemEvents(c.Events(), "task_started")[0], "task_id")
	session := sessionIDOf(t, c)
	f.openSubagentGate()

	c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "user" &&
			harness.Str(o, "parent_tool_use_id") == "toolu_0" &&
			strings.Contains(harness.MustJSON(o), "tool_result")
	})
	firstStep := fullSubagentRecord[:len(fullSubagentRecord)-1]
	if !harness.WaitUntil(20*time.Second, func() bool {
		return slices.Equal(f.subagentRecord(session, id), firstStep)
	}) {
		t.Fatalf("第一步记录不对：%v", f.subagentRecord(session, id))
	}
	running, ok := f.subagentMeta(session, id)
	if !ok {
		t.Fatal("读不到运行中的 meta")
	}
	if running["finished"] != nil || running["stoppedByUser"] != nil || harness.Str(running, "requestShape") != "background" {
		t.Fatalf("运行中 meta=%v", running)
	}

	f.openReportGate()
	c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "task_notification"
	})
	if !harness.WaitUntil(20*time.Second, func() bool {
		m, ok := f.subagentMeta(session, id)
		finished, _ := harness.Bool(m, "finished")
		return ok && finished && slices.Equal(f.subagentRecord(session, id), fullSubagentRecord)
	}) {
		t.Fatalf("收尾后记录不对：%v", f.subagentRecord(session, id))
	}
}

func TestInterruptKillsBackgroundSubagentsWhenUndeclared(t *testing.T) {
	f := newFixture(t)
	f.subagentWaits.Store(true)
	f.setScript(f.backgroundWorkScript()...)
	c := f.startClaude(false)
	defer c.Close()

	since := f.interruptWithBackgroundWork(c)
	var agentID string
	for _, e := range harness.SystemEvents(c.Events(), "task_started") {
		if harness.Str(e, "task_type") == "local_agent" {
			agentID = harness.Str(e, "task_id")
			break
		}
	}
	updated := harness.SystemEvents(since, "task_updated")
	if len(updated) != 1 || harness.Str(updated[0], "task_id") != agentID ||
		harness.Str(harness.Obj(updated[0], "patch"), "status") != "killed" {
		t.Fatalf("task_updated=%v", updated)
	}
	notifs := harness.SystemEvents(since, "task_notification")
	if len(notifs) != 1 || harness.Str(notifs[0], "status") != "stopped" {
		t.Fatalf("task_notification=%v", notifs)
	}
	changed := harness.SystemEvents(since, "background_tasks_changed")
	left := harness.Arr(changed[len(changed)-1], "tasks")
	var leftTypes []string
	for _, raw := range left {
		if m, ok := raw.(map[string]any); ok {
			leftTypes = append(leftTypes, harness.Str(m, "task_type"))
		}
	}
	if !slices.Equal(leftTypes, []string{"local_bash"}) {
		t.Fatalf("清单里应只剩后台命令：%v", leftTypes)
	}
}

func TestInterruptSparesBackgroundSubagentsWhenDeclared(t *testing.T) {
	f := newFixture(t)
	f.subagentWaits.Store(true)
	f.setScript(f.backgroundWorkScript()...)
	c := f.startClaude(true)
	defer c.Close()

	since := f.interruptWithBackgroundWork(c)
	hasResult := false
	for _, e := range since {
		if harness.Str(e, "type") == "result" {
			hasResult = true
			break
		}
	}
	if !hasResult {
		t.Fatal("这一轮应停了")
	}
	if got := harness.SystemEvents(since, "task_updated"); len(got) != 0 {
		t.Fatalf("后台任务不应被更新：%v", got)
	}
	if got := harness.SystemEvents(since, "task_notification"); len(got) != 0 {
		t.Fatalf("后台任务不应有通知：%v", got)
	}

	var agentID string
	for _, e := range harness.SystemEvents(c.Events(), "task_started") {
		if harness.Str(e, "task_type") == "local_agent" {
			agentID = harness.Str(e, "task_id")
			break
		}
	}
	before := len(c.Events())
	c.Control(map[string]any{"subtype": "stop_task", "task_id": agentID})
	if len(harness.SystemEvents(c.Events()[before:], "task_notification")) == 0 {
		c.Until(60*time.Second, func(o map[string]any) bool {
			return harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "task_notification"
		})
	}
	notifs := harness.SystemEvents(c.Events()[before:], "task_notification")
	if len(notifs) != 1 || harness.Str(notifs[0], "status") != "stopped" {
		t.Fatalf("逐个停子代理应报 stopped：%v", notifs)
	}
}
