// Package unattended 固定后台运行时按规则隐藏定时任务工具、按发送方切换权限模式与默认值落盘的 Claude Code 行为（2.1.328 实测）。
package unattended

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

	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

const noSuchTool = "No such tool available"

var scheduleToolNames = []string{
	"create_scheduled_task",
	"list_scheduled_tasks",
	"update_scheduled_task",
	"delete_scheduled_task",
	"run_scheduled_task",
	"report_scheduled_run",
}

type toolResult struct {
	name    string
	content string
	isError bool
}

type promptSnapshot struct {
	tools  []string
	system string
}

type awaitingCall struct {
	id   string
	name string
}

type fixture struct {
	t      *testing.T
	home   string
	server *httptest.Server

	mu       sync.Mutex
	script   []string
	awaiting *awaitingCall
	results  []toolResult
	prompts  []promptSnapshot
	seq      int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	home := harness.NewHome(t)
	// 用户自己的规则：允许 run_scheduled_task（后台运行的拒绝要压过它），拒绝 WebSearch（撤规则时不能连带撤掉）
	harness.WriteFile(
		t,
		filepath.Join(home, ".claude", "settings.json"),
		`{"permissions":{"allow":["mcp__phone__run_scheduled_task"],"deny":["WebSearch"]}}`,
		0o644,
	)
	f := &fixture{
		t:    t,
		home: home,
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func loadUnattendedRules(t *testing.T) map[string]any {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "unattended-rules.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", path, err)
	}
	obj, ok := harness.ParseObj(string(raw))
	if !ok {
		t.Fatalf("解析 %s 失败", path)
	}
	return obj
}

func stringSlice(v any) []string {
	arr, _ := v.([]any)
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (f *fixture) enqueue(tools ...string) {
	f.mu.Lock()
	f.script = append(f.script, tools...)
	f.mu.Unlock()
}

func (f *fixture) resultsCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.results)
}

func (f *fixture) resultsFrom(start int) []toolResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]toolResult, len(f.results)-start)
	copy(out, f.results[start:])
	return out
}

func (f *fixture) promptsCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.prompts)
}

func (f *fixture) promptAt(i int) promptSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prompts[i]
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
	block, stop := f.replyTo(body)
	stream, _ := harness.Bool(body, "stream")
	harness.WriteMessagesResponse(w, stream, "msg_fake", "claude-fake", 10, []map[string]any{block}, stop)
}

func (f *fixture) replyTo(body map[string]any) (map[string]any, string) {
	system := harness.TextOf(body["system"])
	tools := harness.Arr(body, "tools")
	if strings.Contains(system, "naming a coding session") || len(tools) == 0 {
		return harness.TextBlock(`{"title":"t"}`), "end_turn"
	}
	toolNames := make([]string, 0, len(tools))
	for _, item := range tools {
		if m, ok := item.(map[string]any); ok {
			toolNames = append(toolNames, harness.Str(m, "name"))
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, promptSnapshot{tools: toolNames, system: system})
	return f.nextLocked(harness.Arr(body, "messages"))
}

func (f *fixture) nextLocked(messages []any) (map[string]any, string) {
	if f.awaiting != nil {
		if res := findToolResult(messages, f.awaiting.id); res != nil {
			isErr, _ := harness.Bool(res, "is_error")
			f.results = append(f.results, toolResult{
				name:    f.awaiting.name,
				content: harness.TextOf(res["content"]),
				isError: isErr,
			})
			f.awaiting = nil
		}
	}
	if f.awaiting == nil && len(f.script) > 0 {
		name := f.script[0]
		f.script = f.script[1:]
		f.seq++
		id := fmt.Sprintf("toolu_rules_%d", f.seq)
		f.awaiting = &awaitingCall{id: id, name: name}
		return harness.ToolUseBlock(id, "mcp__phone__"+name, map[string]any{}), "tool_use"
	}
	return harness.TextBlock("done"), "end_turn"
}

func findToolResult(messages []any, toolUseID string) map[string]any {
	for _, m := range messages {
		msgObj, _ := m.(map[string]any)
		for _, item := range harness.Arr(msgObj, "content") {
			block, _ := item.(map[string]any)
			if harness.Str(block, "type") == "tool_result" && harness.Str(block, "tool_use_id") == toolUseID {
				return block
			}
		}
	}
	return nil
}

type driver struct {
	t         *testing.T
	f         *fixture
	claude    *harness.Claude
	seq       int
	asks      []string
	calls     []string
	toolLists int
	modes     []string
	models    []string
	responses map[string]map[string]any
}

func (f *fixture) startDriver(mode string, allowBypass bool) *driver {
	f.t.Helper()
	args := []string{
		"--permission-prompt-tool", "stdio",
		"--mcp-config", `{"mcpServers":{"phone":{"type":"sdk","name":"phone"}}}`,
	}
	if mode != "" {
		args = append(args, "--permission-mode", mode)
	}
	if allowBypass {
		args = append(args, "--allow-dangerously-skip-permissions")
	}
	c := harness.StartClaude(f.t, harness.ClaudeOptions{
		Home:    f.home,
		BaseURL: f.server.URL,
		Args:    args,
	})
	return &driver{
		t:         f.t,
		f:         f,
		claude:    c,
		responses: make(map[string]map[string]any),
	}
}

func (d *driver) close() { d.claude.Close() }

func (d *driver) request(req map[string]any) string {
	d.t.Helper()
	d.seq++
	id := fmt.Sprintf("zeta-%d", d.seq)
	d.claude.Send(map[string]any{
		"type":       "control_request",
		"request_id": id,
		"request":    req,
	})
	return id
}

func (d *driver) applyRules(rules any) string {
	return d.request(map[string]any{
		"subtype":  "apply_flag_settings",
		"settings": map[string]any{"permissions": rules},
	})
}

func (d *driver) setMode(mode string) string {
	return d.request(map[string]any{
		"subtype": "set_permission_mode",
		"mode":    mode,
	})
}

func (d *driver) user(text string) {
	d.claude.Send(map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": []map[string]any{harness.TextBlock(text)},
		},
	})
}

func (d *driver) response(id string) map[string]any {
	d.t.Helper()
	if r, ok := d.responses[id]; ok {
		return r
	}
	d.until(func(map[string]any) bool {
		_, ok := d.responses[id]
		return ok
	})
	return d.responses[id]
}

func (d *driver) result() {
	d.t.Helper()
	d.until(func(o map[string]any) bool {
		return harness.Str(o, "type") == "result"
	})
}

func (d *driver) effective() map[string]any {
	resp := d.response(d.request(map[string]any{"subtype": "get_settings"}))
	return harness.Obj(harness.Obj(resp, "response"), "effective")
}

func (d *driver) turn(prompt string, tools ...string) []toolResult {
	d.t.Helper()
	before := d.f.resultsCount()
	d.f.enqueue(tools...)
	d.user(prompt)
	d.result()
	return d.f.resultsFrom(before)
}

func (d *driver) until(done func(map[string]any) bool) {
	d.t.Helper()
	d.claude.Until(60*time.Second, func(o map[string]any) bool {
		d.observe(o)
		d.answer(o)
		return done(o)
	})
}

func (d *driver) observe(o map[string]any) {
	switch harness.Str(o, "type") {
	case "control_response":
		if r := harness.Obj(o, "response"); r != nil {
			if id := harness.Str(r, "request_id"); id != "" {
				d.responses[id] = r
			}
		}
	case "system":
		if harness.Str(o, "subtype") == "init" {
			d.modes = append(d.modes, harness.Str(o, "permissionMode"))
			d.models = append(d.models, harness.Str(o, "model"))
		}
	}
}

func (d *driver) answer(o map[string]any) {
	if harness.Str(o, "type") != "control_request" {
		return
	}
	id := harness.Str(o, "request_id")
	req := harness.Obj(o, "request")
	switch harness.Str(req, "subtype") {
	case "mcp_message":
		d.claude.Respond(id, d.handleMCP(harness.Obj(req, "message")))
	case "can_use_tool":
		name := strings.TrimPrefix(harness.Str(req, "tool_name"), "mcp__phone__")
		d.asks = append(d.asks, name)
		input := req["input"]
		if input == nil {
			input = map[string]any{}
		}
		d.claude.Respond(id, map[string]any{
			"behavior":     "allow",
			"updatedInput": input,
		})
	}
}

func (d *driver) handleMCP(m map[string]any) map[string]any {
	mid, hasID := m["id"]
	if !hasID || mid == nil {
		return map[string]any{"mcp_response": map[string]any{}}
	}
	var result map[string]any
	switch harness.Str(m, "method") {
	case "initialize":
		result = map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "phone", "version": "1"},
		}
	case "tools/list":
		d.toolLists++
		result = map[string]any{"tools": scheduleToolDefs()}
	case "tools/call":
		name := harness.Str(harness.Obj(m, "params"), "name")
		d.calls = append(d.calls, name)
		result = map[string]any{"content": []map[string]any{harness.TextBlock("called " + name)}}
	default:
		result = map[string]any{}
	}
	return map[string]any{
		"mcp_response": map[string]any{
			"jsonrpc": "2.0",
			"id":      mid,
			"result":  result,
		},
	}
}

func scheduleToolDefs() []map[string]any {
	defs := make([]map[string]any, 0, len(scheduleToolNames))
	for _, name := range scheduleToolNames {
		defs = append(defs, map[string]any{
			"name":        name,
			"description": "Schedule tool " + name,
			"inputSchema": map[string]any{"type": "object"},
		})
	}
	return defs
}

func assertNoSuchTool(t *testing.T, r toolResult) {
	t.Helper()
	if !r.isError || !strings.Contains(r.content, noSuchTool) {
		t.Fatalf("期望 %q 出错且含 %q，实际 %+v", r.name, noSuchTool, r)
	}
}

func assertPromptEqual(t *testing.T, a, b promptSnapshot) {
	t.Helper()
	if !slices.Equal(a.tools, b.tools) || a.system != b.system {
		t.Fatalf("工具清单或系统提示词发生变化：\nA tools=%v\nB tools=%v\nsystem equal=%v", a.tools, b.tools, a.system == b.system)
	}
}

func assertEffectiveSettings(t *testing.T, eff map[string]any, wantEffort string, wantDeny, wantAllow []string) {
	t.Helper()
	if got := harness.Str(eff, "effortLevel"); got != wantEffort {
		t.Fatalf("effortLevel = %q, want %q", got, wantEffort)
	}
	if got := stringSlice(harness.Obj(eff, "permissions")["deny"]); !slices.Equal(got, wantDeny) {
		t.Fatalf("deny = %v, want %v", got, wantDeny)
	}
	if got := stringSlice(harness.Obj(eff, "permissions")["allow"]); !slices.Equal(got, wantAllow) {
		t.Fatalf("allow = %v, want %v", got, wantAllow)
	}
}

func assertAllSucceeded(t *testing.T, results []toolResult) {
	t.Helper()
	for _, r := range results {
		if r.isError {
			t.Fatalf("工具不应出错：%+v", r)
		}
	}
}

func assertStringSlice(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
}

func TestUnattendedRulesBlockOnlyThisLayer(t *testing.T) {
	f := newFixture(t)
	rules := loadUnattendedRules(t)
	denied := stringSlice(rules["deny"])
	allowed := stringSlice(rules["allow"])

	d := f.startDriver("default", true)
	defer d.close()

	// 新起的进程：initialize、规则、第一条消息一口气发出去，不等应答
	f.enqueue("report_scheduled_run", "run_scheduled_task", "create_scheduled_task")
	initID := d.request(map[string]any{"subtype": "initialize"})
	appliedID := d.applyRules(rules)
	d.user("run 1")
	if got := harness.Str(d.response(initID), "subtype"); got != "success" {
		t.Fatalf("initialize subtype = %q, want success", got)
	}
	if got := harness.Str(d.response(appliedID), "subtype"); got != "success" {
		t.Fatalf("applyRules subtype = %q, want success", got)
	}
	d.result()

	first := f.resultsFrom(0)
	if len(first) != 3 || first[0].isError {
		t.Fatalf("第一轮结果异常：%+v", first)
	}
	assertNoSuchTool(t, first[1])
	assertNoSuchTool(t, first[2])
	assertStringSlice(t, "asks", d.asks, nil)
	assertStringSlice(t, "calls", d.calls, []string{"report_scheduled_run"})

	// 单独改 effortLevel 不动这一层
	d.response(d.request(map[string]any{
		"subtype":  "apply_flag_settings",
		"settings": map[string]any{"effortLevel": "low"},
	}))
	assertEffectiveSettings(t, d.effective(), "low", append([]string{"WebSearch"}, denied...), append([]string{"mcp__phone__run_scheduled_task"}, allowed...))
	still := d.turn("run 2", "list_scheduled_tasks")
	if len(still) != 1 {
		t.Fatalf("run 2 结果数 = %d, want 1", len(still))
	}
	assertNoSuchTool(t, still[0])

	// 撤掉这一层：settings.json 规则和 effortLevel 照旧，被拒工具恢复正常
	d.response(d.applyRules(nil))
	assertEffectiveSettings(t, d.effective(), "low", []string{"WebSearch"}, []string{"mcp__phone__run_scheduled_task"})
	lifted := d.turn("by hand", "create_scheduled_task", "run_scheduled_task", "report_scheduled_run")
	assertAllSucceeded(t, lifted)
	assertStringSlice(t, "asks", d.asks, []string{"create_scheduled_task", "report_scheduled_run"})
	assertStringSlice(t, "calls", d.calls, []string{"report_scheduled_run", "create_scheduled_task", "run_scheduled_task", "report_scheduled_run"})

	// 已开着的进程再加上规则、紧接着发消息，本轮生效
	d.applyRules(rules)
	again := d.turn("run 3", "delete_scheduled_task", "report_scheduled_run")
	if len(again) != 2 || again[1].isError {
		t.Fatalf("run 3 结果异常：%+v", again)
	}
	assertNoSuchTool(t, again[0])
	assertStringSlice(t, "asks", d.asks, []string{"create_scheduled_task", "report_scheduled_run"})
	if d.toolLists != 1 {
		t.Fatalf("toolLists = %d, want 1", d.toolLists)
	}
}

func TestRevokingWithoutRulesChangesNothing(t *testing.T) {
	f := newFixture(t)
	d := f.startDriver("default", false)
	defer d.close()

	d.response(d.request(map[string]any{"subtype": "initialize"}))
	// 不带 --allow-dangerously-skip-permissions 时运行中切不进完全放行
	if got := harness.Str(d.response(d.setMode("bypassPermissions")), "error_code"); got != "bypass_not_launched" {
		t.Fatalf("error_code = %q, want bypass_not_launched", got)
	}
	d.response(d.request(map[string]any{
		"subtype":  "apply_flag_settings",
		"settings": map[string]any{"effortLevel": "low"},
	}))
	d.turn("plain", "create_scheduled_task")
	seen := f.promptsCount()

	// 未加过规则时直接撤规则并紧接着发消息
	revokedID := d.applyRules(nil)
	f.enqueue("create_scheduled_task", "run_scheduled_task")
	d.user("by hand")
	if got := harness.Str(d.response(revokedID), "subtype"); got != "success" {
		t.Fatalf("revoked subtype = %q, want success", got)
	}
	d.result()

	lifted := f.resultsFrom(1)
	assertPromptEqual(t, f.promptAt(0), f.promptAt(seen))
	after := d.effective()
	if got := harness.Str(after, "effortLevel"); got != "low" {
		t.Fatalf("effortLevel = %q, want low", got)
	}
	if got := stringSlice(harness.Obj(after, "permissions")["deny"]); !slices.Equal(got, []string{"WebSearch"}) {
		t.Fatalf("deny = %v, want [WebSearch]", got)
	}
	if got := stringSlice(harness.Obj(after, "permissions")["allow"]); !slices.Equal(got, []string{"mcp__phone__run_scheduled_task"}) {
		t.Fatalf("allow = %v, want [mcp__phone__run_scheduled_task]", got)
	}
	for _, r := range lifted {
		if r.isError {
			t.Fatalf("工具不应出错：%+v", r)
		}
	}
	if !slices.Equal(d.asks, []string{"create_scheduled_task", "create_scheduled_task"}) {
		t.Fatalf("asks = %v", d.asks)
	}
	if !slices.Equal(d.calls, []string{"create_scheduled_task", "create_scheduled_task", "run_scheduled_task"}) {
		t.Fatalf("calls = %v", d.calls)
	}
}

func TestModeFollowsTheSender(t *testing.T) {
	f := newFixture(t)
	rules := loadUnattendedRules(t)
	d := f.startDriver("acceptEdits", true)
	defer d.close()

	d.response(d.request(map[string]any{"subtype": "initialize"}))
	mine := f.promptsCount()
	d.turn("mine", "create_scheduled_task")

	lentID := d.setMode("bypassPermissions")
	d.applyRules(rules)
	d.turn("run", "report_scheduled_run")

	backID := d.setMode("acceptEdits")
	d.applyRules(nil)
	byHand := f.promptsCount()
	d.turn("by hand", "create_scheduled_task")

	if got := harness.Str(d.response(lentID), "subtype"); got != "success" {
		t.Fatalf("lent subtype = %q, want success", got)
	}
	if got := harness.Str(d.response(backID), "subtype"); got != "success" {
		t.Fatalf("back subtype = %q, want success", got)
	}
	if !slices.Equal(d.modes, []string{"acceptEdits", "bypassPermissions", "acceptEdits"}) {
		t.Fatalf("modes = %v", d.modes)
	}
	if !slices.Equal(d.asks, []string{"create_scheduled_task", "create_scheduled_task"}) {
		t.Fatalf("asks = %v", d.asks)
	}
	if !slices.Equal(d.calls, []string{"create_scheduled_task", "report_scheduled_run", "create_scheduled_task"}) {
		t.Fatalf("calls = %v", d.calls)
	}
	assertPromptEqual(t, f.promptAt(mine), f.promptAt(byHand))
}

func TestLaunchWithoutModeReportsTheSettingsDefault(t *testing.T) {
	f := newFixture(t)
	harness.WriteFile(
		t,
		filepath.Join(f.home, ".claude", "settings.json"),
		`{"permissions":{"defaultMode":"acceptEdits","allow":["mcp__phone__run_scheduled_task"],"deny":["WebSearch"]}}`,
		0o644,
	)
	d := f.startDriver("", true)
	defer d.close()

	initResp := d.response(d.request(map[string]any{"subtype": "initialize"}))
	if got := harness.Str(harness.Obj(initResp, "response"), "current_permission_mode"); got != "acceptEdits" {
		t.Fatalf("current_permission_mode = %q, want acceptEdits", got)
	}
	d.turn("mine")
	if !slices.Equal(d.modes, []string{"acceptEdits"}) {
		t.Fatalf("modes = %v, want [acceptEdits]", d.modes)
	}
}

func TestDefaultsLiveWhereZetaReadsThem(t *testing.T) {
	f := newFixture(t)
	harness.WriteFile(
		t,
		filepath.Join(f.home, ".claude", "settings.json"),
		`{"model":"claude-opus-5-5","permissions":{"allow":["mcp__phone__run_scheduled_task"],"deny":["WebSearch"]}}`,
		0o644,
	)
	d := f.startDriver("", true)
	d.response(d.request(map[string]any{"subtype": "initialize"}))
	d.turn("mine")
	if !slices.Equal(d.models, []string{"claude-opus-5-5"}) {
		t.Fatalf("models = %v, want [claude-opus-5-5]", d.models)
	}
	saved := d.response(d.request(map[string]any{
		"subtype":  "update_settings",
		"source":   "userSettings",
		"settings": map[string]any{"effortLevel": "high"},
	}))
	if got := harness.Str(saved, "subtype"); got != "success" {
		t.Fatalf("update_settings subtype = %q, want success", got)
	}
	d.close()

	store := claudecfg.New(f.home)
	defaults, err := store.Defaults()
	if err != nil {
		t.Fatal(err)
	}
	wantEfforts := []claudecfg.ModelEffort{{Model: "claude-opus-5-5", Level: "high"}}
	if defaults.Model != "claude-opus-5-5" || defaults.PermissionMode != "" || defaults.Effort != "" || !slices.Equal(defaults.Efforts, wantEfforts) {
		t.Fatalf("Defaults = %+v, want model=claude-opus-5-5 efforts=%+v", defaults, wantEfforts)
	}
	rules, err := store.Permissions()
	if err != nil {
		t.Fatal(err)
	}
	wantRules := claudecfg.Rules{
		{Behavior: claudecfg.Deny, Text: "WebSearch"},
		{Behavior: claudecfg.Allow, Text: "mcp__phone__run_scheduled_task"},
	}
	if !slices.Equal(rules, wantRules) {
		t.Fatalf("Permissions = %+v, want %+v", rules, wantRules)
	}
}
