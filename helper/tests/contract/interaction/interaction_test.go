package interaction

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

var planPathPattern = regexp.MustCompile(`/[^"\\ ]*/\.claude/plans/[^"\\ ]*\.md`)

type fixture struct {
	t      *testing.T
	home   string
	server *httptest.Server

	mu           sync.Mutex
	mainQueue    [][]map[string]any
	subQueue     [][]map[string]any
	seenOrder    []string
	seen         map[string]string
	mainRequests int
	lastMain     string
	planPath     string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	f := &fixture{
		t:    t,
		home: harness.NewHome(t),
		seen: make(map[string]string),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixture) pushMain(replies ...[]map[string]any) {
	f.mu.Lock()
	f.mainQueue = append(f.mainQueue, replies...)
	f.mu.Unlock()
}

func (f *fixture) pushSub(replies ...[]map[string]any) {
	f.mu.Lock()
	f.subQueue = append(f.subQueue, replies...)
	f.mu.Unlock()
}

func (f *fixture) tool(id, name, inputJSON string) map[string]any {
	f.t.Helper()
	return harness.ToolUseBlock(id, name, harness.MustParseJSON(f.t, inputJSON))
}

func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	if !harness.IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	rawBytes, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	raw := string(rawBytes)
	body, ok := harness.ParseObj(raw)
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	messages := harness.Arr(body, "messages")
	if m := planPathPattern.FindString(raw); m != "" {
		f.mu.Lock()
		f.planPath = m
		f.mu.Unlock()
	}
	answer, planPath := f.chooseAnswer(body, messages)
	reply := replacePlanPlaceholder(answer, planPath)
	stop := "end_turn"
	for _, b := range reply {
		if harness.Str(b, "type") == "tool_use" {
			stop = "tool_use"
			break
		}
	}
	harness.WriteMessagesResponse(w, true, "msg_fake", "claude-fake", 10, reply, stop)
}

func (f *fixture) chooseAnswer(body map[string]any, messages []any) ([]map[string]any, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(harness.Arr(body, "tools")) == 0 {
		return []map[string]any{harness.TextBlock(`{"title":"t"}`)}, f.planPath
	}
	if len(messages) > 0 && strings.Contains(harness.MustJSON(messages[0]), "SUBTASK") {
		if len(f.subQueue) > 0 {
			ans := f.subQueue[0]
			f.subQueue = f.subQueue[1:]
			return ans, f.planPath
		}
		return []map[string]any{harness.TextBlock("sub done")}, f.planPath
	}
	f.mainRequests++
	f.lastMain = harness.MustJSON(messages)
	f.recordToolResultsLocked(messages)
	if len(f.mainQueue) > 0 {
		ans := f.mainQueue[0]
		f.mainQueue = f.mainQueue[1:]
		return ans, f.planPath
	}
	return []map[string]any{harness.TextBlock("done")}, f.planPath
}

func (f *fixture) recordToolResultsLocked(messages []any) {
	for _, raw := range messages {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, item := range harness.Arr(m, "content") {
			block, ok := item.(map[string]any)
			if !ok || harness.Str(block, "type") != "tool_result" {
				continue
			}
			id := harness.Str(block, "tool_use_id")
			if id == "" {
				continue
			}
			if _, exists := f.seen[id]; exists {
				continue
			}
			f.seenOrder = append(f.seenOrder, id)
			f.seen[id] = harness.TextOf(block["content"])
		}
	}
}

func replacePlanPlaceholder(blocks []map[string]any, planPath string) []map[string]any {
	out := make([]map[string]any, len(blocks))
	for i, b := range blocks {
		replaced := strings.ReplaceAll(harness.MustJSON(b), "@PLAN@", planPath)
		parsed, ok := harness.ParseObj(replaced)
		if ok {
			out[i] = parsed
		} else {
			out[i] = b
		}
	}
	return out
}

func (f *fixture) lastSeen() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.seenOrder) == 0 {
		return ""
	}
	return f.seen[f.seenOrder[len(f.seenOrder)-1]]
}

func (f *fixture) seenByID(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seen[id]
}

func (f *fixture) getMainRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mainRequests
}

func (f *fixture) getLastMain() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastMain
}

func (f *fixture) getPlanPath() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.planPath
}

func (f *fixture) startClaude(env map[string]string, extra ...string) *harness.Claude {
	f.t.Helper()
	args := append([]string{"--permission-prompt-tool", "stdio", "--allow-dangerously-skip-permissions"}, extra...)
	return harness.StartClaude(f.t, harness.ClaudeOptions{
		Home:    f.home,
		BaseURL: f.server.URL,
		Args:    args,
		Env:     env,
	})
}

func turn(c *harness.Claude, answer func(map[string]any) map[string]any) []map[string]any {
	return c.Until(60*time.Second, func(o map[string]any) bool {
		if harness.Str(o, "type") == "control_request" && answer != nil {
			if reply := answer(o); reply != nil {
				c.Respond(harness.Str(o, "request_id"), reply)
			}
		}
		return harness.Str(o, "type") == "result"
	})
}

func readNonEmptyLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func TestToolPrompts(t *testing.T) {
	f := newFixture(t)
	f.pushMain(
		[]map[string]any{f.tool("t1", "Bash", `{"command":"touch a.txt"}`)},
		[]map[string]any{harness.TextBlock("ok")},
		[]map[string]any{f.tool("t2", "Bash", `{"command":"touch a.txt"}`)},
		[]map[string]any{harness.TextBlock("ok")},
		[]map[string]any{f.tool("t3", "Bash", `{"command":"curl -s https://example.invalid/a"}`)},
		[]map[string]any{f.tool("t4", "Bash", `{"command":"curl -s https://example.invalid/b"}`)},
		[]map[string]any{harness.TextBlock("换个做法")},
	)
	c := f.startClaude(nil)
	defer c.Close()

	c.User("go", "", nil)
	var asked *harness.Asked
	turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil {
			asked = a
			return harness.AllowAlways(a)
		}
		return nil
	})
	if asked == nil || len(asked.Suggestions) == 0 {
		t.Fatal("要有不再问的建议")
	}
	local := filepath.Join(f.home, "proj", ".claude", "settings.local.json")
	if !harness.WaitUntil(60*time.Second, func() bool {
		b, err := os.ReadFile(local)
		return err == nil && strings.Contains(string(b), "Bash(touch a.txt)")
	}) {
		t.Fatal("规则应写进项目的 settings.local.json")
	}

	c.User("again", "", nil)
	again := 0
	turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil {
			again++
			return harness.Allow(a)
		}
		return nil
	})
	if again != 0 {
		t.Fatalf("规则生效后不应再问：again=%d", again)
	}

	before := f.getMainRequests()
	c.User("stop", "", nil)
	stopped := turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil {
			return harness.Deny("")
		}
		return nil
	})
	if got := harness.Str(stopped[len(stopped)-1], "terminal_reason"); got != "aborted_tools" {
		t.Fatalf("terminal_reason=%q，应为 aborted_tools", got)
	}
	if got := f.getMainRequests(); got != before+1 {
		t.Fatalf("不写理由应不再请求模型：got=%d want=%d", got, before+1)
	}

	c.User("feedback", "", nil)
	turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil {
			return harness.Deny("用 ls")
		}
		return nil
	})
	if got := f.lastSeen(); got != harness.RejectWithFeedback+"用 ls" {
		t.Fatalf("feedback 应交回模型：got=%q", got)
	}
}

func TestPlanApprovalAndQuestions(t *testing.T) {
	f := newFixture(t)
	f.pushMain(
		[]map[string]any{f.tool("w1", "Write", `{"file_path":"@PLAN@","content":"# 计划\n1. 做事"}`)},
		[]map[string]any{f.tool("p1", "ExitPlanMode", `{}`)},
		[]map[string]any{harness.TextBlock("planned")},
	)
	c := f.startClaude(nil, "--permission-mode", "plan")
	defer c.Close()

	c.User("plan", "", nil)
	var asked *harness.Asked
	events := turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil && a.IsPlan {
			asked = a
			return harness.ApprovePlan(a, "acceptEdits")
		}
		return nil
	})
	if f.getPlanPath() == "" {
		t.Fatal("计划模式的系统提醒里应有计划文件")
	}
	if asked == nil || harness.Str(asked.Input, "plan") != "# 计划\n1. 做事" {
		t.Fatalf("计划内容不对：%v", asked)
	}
	switched := false
	for _, e := range events {
		if harness.Str(e, "subtype") == "status" && harness.Str(e, "permissionMode") == "acceptEdits" {
			switched = true
			break
		}
	}
	if !switched {
		t.Fatal("批准时选的模式应成为之后的模式")
	}

	f.pushMain(
		[]map[string]any{f.tool("q1", "AskUserQuestion",
			`{"questions":[{"question":"用哪个？","header":"库","multiSelect":false,"options":[{"label":"A","description":"a","preview":"PREVIEW-A"},{"label":"B","description":"b"}]}]}`)},
		[]map[string]any{harness.TextBlock("answered")},
	)
	c.User("ask", "", nil)
	turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil && a.AsksQuestions {
			return harness.AnswerQuestion(a, "用哪个？", "A", "要新版")
		}
		return nil
	})
	answer := f.lastSeen()
	if !strings.Contains(answer, `"用哪个？"="A"`) || !strings.Contains(answer, "PREVIEW-A") || !strings.Contains(answer, "要新版") {
		t.Fatalf("AskUserQuestion 应答不对：%s", answer)
	}
}

func TestAPromptAnsweredTwiceKeepsTheFirstAnswer(t *testing.T) {
	f := newFixture(t)
	f.pushMain(
		[]map[string]any{f.tool("d1", "Bash", `{"command":"echo once >> twice.txt"}`)},
		[]map[string]any{harness.TextBlock("ok")},
		[]map[string]any{f.tool("d2", "Bash", `{"command":"echo denied >> twice.txt"}`)},
		[]map[string]any{harness.TextBlock("ok")},
	)
	c := f.startClaude(nil)
	defer c.Close()

	c.User("first", "", nil)
	events := turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil {
			c.Respond(a.RequestID, harness.Allow(a))
			return harness.Deny("第二份")
		}
		return nil
	})
	if got := harness.Str(events[len(events)-1], "subtype"); got != "success" {
		t.Fatalf("第一轮应成功：%s", got)
	}
	var asked *harness.Asked
	hasD1Result := false
	for _, e := range events {
		if asked == nil {
			asked = harness.AskedOf(e)
		}
		if harness.Str(e, "type") == "user" && strings.Contains(harness.MustJSON(e), `"tool_use_id":"d1"`) {
			hasD1Result = true
		}
	}
	if asked == nil || asked.ToolUseID != "d1" {
		t.Fatalf("asked=%v", asked)
	}
	if !hasD1Result {
		t.Fatal("没见到 d1 的结果")
	}
	if first := f.seenByID("d1"); strings.Contains(first, "第二份") {
		t.Fatalf("工具没照第一份跑：%s", first)
	}
	twicePath := filepath.Join(f.home, "proj", "twice.txt")
	if got := readNonEmptyLines(t, twicePath); !slices.Equal(got, []string{"once"}) {
		t.Fatalf("twice.txt=%v", got)
	}

	c.User("second", "", nil)
	second := turn(c, func(o map[string]any) map[string]any {
		if a := harness.AskedOf(o); a != nil {
			c.Respond(a.RequestID, harness.Deny("先拒"))
			return harness.Allow(a)
		}
		return nil
	})
	if got := harness.Str(second[len(second)-1], "subtype"); got != "success" {
		t.Fatalf("第二轮应成功：%s", got)
	}
	if got := f.seenByID("d2"); got != harness.RejectWithFeedback+"先拒" {
		t.Fatalf("d2=%q", got)
	}
	if got := readNonEmptyLines(t, twicePath); !slices.Equal(got, []string{"once"}) {
		t.Fatalf("拒绝了的没跑：twice.txt=%v", got)
	}
	for _, e := range append(events, second...) {
		if harness.Str(e, "type") == "control_response" {
			t.Fatalf("多出来的应答不应有回话：%v", e)
		}
	}
	usageResp := c.Control(map[string]any{"subtype": "get_context_usage"})
	if got := harness.Str(usageResp, "subtype"); got != "success" {
		t.Fatalf("进程应继续正常应答：%v", usageResp)
	}
}

func TestConcurrentPromptsAndReinitialize(t *testing.T) {
	f := newFixture(t)
	f.pushSub([]map[string]any{f.tool("s1", "Bash", `{"command":"touch s1"}`)})
	f.pushMain(
		[]map[string]any{f.tool("a1", "Agent", `{"description":"sub","prompt":"SUBTASK go","subagent_type":"general-purpose","run_in_background":true}`)},
		[]map[string]any{f.tool("m1", "Bash", `{"command":"touch m1"}`)},
	)
	c := f.startClaude(nil)
	defer c.Close()

	c.User("go", "", nil)
	var asked []*harness.Asked
	c.Until(60*time.Second, func(o map[string]any) bool {
		if a := harness.AskedOf(o); a != nil {
			asked = append(asked, a)
		}
		return len(asked) == 2
	})
	subCount := 0
	wantIDs := make(map[string]bool)
	for _, a := range asked {
		wantIDs[a.RequestID] = true
		if a.AgentID != "" {
			subCount++
		}
	}
	if subCount != 1 {
		t.Fatalf("应有一个是子代理的确认，实际 %d", subCount)
	}
	again := c.Control(map[string]any{"subtype": "initialize"})
	listed := make(map[string]bool)
	for _, raw := range harness.Arr(again, "pending_permission_requests") {
		if m, ok := raw.(map[string]any); ok {
			if a := harness.AskedOf(m); a != nil {
				listed[a.RequestID] = true
			}
		}
	}
	if len(listed) != len(wantIDs) {
		t.Fatalf("pending_permission_requests=%v，应为 %v", listed, wantIDs)
	}
	for id := range wantIDs {
		if !listed[id] {
			t.Fatalf("缺少 pending request %s：%v", id, listed)
		}
	}
	for _, a := range asked {
		c.Respond(a.RequestID, harness.Deny("不用了"))
	}
}

func TestMcpElicitation(t *testing.T) {
	f := newFixture(t)
	harness.RequireJq(t)
	scriptPath := filepath.Join(f.home, "eli.sh")
	script := `#!/bin/bash
while IFS= read -r line; do
  method=$(jq -r '.method // empty' <<<"$line"); id=$(jq -c '.id // empty' <<<"$line")
  case $method in
    initialize) echo '{"jsonrpc":"2.0","id":'"$id"',"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"eli","version":"1"}}}' ;;
    tools/list) echo '{"jsonrpc":"2.0","id":'"$id"',"result":{"tools":[{"name":"ask","description":"ask","inputSchema":{"type":"object","properties":{}}}]}}' ;;
    tools/call) call=$id; echo '{"jsonrpc":"2.0","id":"e1","method":"elicitation/create","params":{"message":"填一下","requestedSchema":{"type":"object","required":["name"],"properties":{"name":{"type":"string","title":"名字"},"count":{"type":"integer","minimum":1}}}}}' ;;
    "") if [ "$id" = '"e1"' ]; then r=$(jq -c '.result' <<<"$line"); echo '{"jsonrpc":"2.0","id":'"$call"',"result":{"content":[{"type":"text","text":'"$(jq -Rs . <<<"ELICIT $r")"'}]}}'; fi ;;
    *) [ -n "$id" ] && echo '{"jsonrpc":"2.0","id":'"$id"',"result":{}}' ;;
  esac
done
`
	harness.WriteFile(t, scriptPath, script, 0o755)
	f.pushMain(
		[]map[string]any{f.tool("t1", "mcp__eli__ask", `{}`)},
		[]map[string]any{harness.TextBlock("done")},
	)
	config := fmt.Sprintf(`{"mcpServers":{"eli":{"type":"stdio","command":"%s","args":[]}}}`, scriptPath)
	c := f.startClaude(nil, "--mcp-config", config, "--permission-mode", "bypassPermissions")
	defer c.Close()

	c.User("go", "", nil)
	var form map[string]any
	type formPayload struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	turn(c, func(o map[string]any) map[string]any {
		if req := harness.ElicitationOf(o); req != nil {
			form = req
			return harness.ElicitationReply("accept", formPayload{Name: "svc", Count: 2})
		}
		if a := harness.AskedOf(o); a != nil {
			return harness.Allow(a)
		}
		return nil
	})
	props := harness.Obj(harness.Obj(form, "requested_schema"), "properties")
	if len(props) != 2 || props["name"] == nil || props["count"] == nil {
		t.Fatalf("properties 不对：%v", props)
	}
	if got := harness.Str(harness.Obj(props, "count"), "type"); got != "integer" {
		t.Fatalf("count.type=%q，应为 integer", got)
	}
	result := f.lastSeen()
	if !strings.Contains(result, `"content":{"name":"svc","count":2}`) || !strings.Contains(result, `"action":"accept"`) {
		t.Fatalf("elicitation 结果不对：%s", result)
	}
}

func TestShellCommand(t *testing.T) {
	f := newFixture(t)
	c := f.startClaude(nil)
	defer c.Close()

	c.Control(map[string]any{"subtype": "initialize"})
	c.SendRaw(`{"type":"bash_command","uuid":"33333333-3333-4333-8333-333333333333","command":"echo ZETA-SHELL-OUT; exit 3"}`)
	events := c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "command_lifecycle" && harness.Str(o, "state") == "completed"
	})
	replayEvents := c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "user" &&
			strings.HasPrefix(harness.Str(harness.Obj(o, "message"), "content"), "<bash-stdout>")
	})
	var replays []string
	for _, e := range replayEvents {
		if harness.Str(e, "type") == "user" {
			replays = append(replays, harness.Str(harness.Obj(e, "message"), "content"))
		}
	}
	hasStarted := false
	for _, e := range events {
		if harness.Str(e, "state") == "started" {
			hasStarted = true
			break
		}
	}
	if !hasStarted {
		t.Fatal("应收到 started")
	}
	want := "<bash-stdout>ZETA-SHELL-OUT</bash-stdout><bash-stderr></bash-stderr><bash-exit-code>3</bash-exit-code>"
	if len(replays) == 0 || replays[len(replays)-1] != want {
		t.Fatalf("replay=%v，应为 %q", replays, want)
	}
	if f.getMainRequests() != 0 {
		t.Fatalf("不应请求模型：%d", f.getMainRequests())
	}
	c.User("接着", "", nil)
	turn(c, nil)
	if strings.Contains(f.getLastMain(), "ZETA-SHELL-OUT") {
		t.Fatalf("命令输出不应进下一轮上下文：%s", f.getLastMain())
	}
}

func TestShellOutputIntoContext(t *testing.T) {
	f := newFixture(t)
	c := f.startClaude(nil)
	defer c.Close()

	c.Control(map[string]any{"subtype": "initialize"})
	notes := []string{
		"44444444-4444-4444-8444-444444444444",
		"55555555-5555-4555-8555-555555555555",
	}
	texts := []string{
		"<bash-input>echo ZETA-SHELL-OUT</bash-input>",
		"<bash-stdout>ZETA-SHELL-OUT</bash-stdout><bash-stderr></bash-stderr>",
	}
	noQuery := false
	for i := range notes {
		c.User(texts[i], notes[i], &noQuery)
	}
	var results, inits []map[string]any
	c.Until(60*time.Second, func(o map[string]any) bool {
		if harness.Str(o, "type") == "result" {
			results = append(results, o)
		}
		if harness.Str(o, "type") == "system" && harness.Str(o, "subtype") == "init" {
			inits = append(inits, o)
		}
		return len(results) == 2
	})
	var initUUIDs []string
	for _, initEv := range inits {
		arr := harness.Arr(initEv, "user_message_uuids")
		if len(arr) != 1 {
			t.Fatalf("init user_message_uuids=%v", arr)
		}
		s, _ := arr[0].(string)
		initUUIDs = append(initUUIDs, s)
	}
	if !slices.Equal(initUUIDs, notes) {
		t.Fatalf("init uuids=%v，应为 %v", initUUIDs, notes)
	}
	for i, res := range results {
		if n, ok := harness.Int64(res, "num_turns"); !ok || n != 0 {
			t.Fatalf("不应算一轮：num_turns=%v", res["num_turns"])
		}
		arr := harness.Arr(res, "user_message_uuids")
		if len(arr) != 1 || arr[0] != notes[i] {
			t.Fatalf("result user_message_uuids=%v，应为 [%s]", arr, notes[i])
		}
	}
	if f.getMainRequests() != 0 {
		t.Fatalf("不应请求模型：%d", f.getMainRequests())
	}
	c.User("我刚才执行了什么", "", nil)
	turn(c, nil)
	last := f.getLastMain()
	if !strings.Contains(last, "echo ZETA-SHELL-OUT") || !strings.Contains(last, "<bash-stdout>ZETA-SHELL-OUT") {
		t.Fatalf("下一轮应看到命令和输出：%s", last)
	}
}

func TestCodeRewind(t *testing.T) {
	f := newFixture(t)
	filePath := filepath.Join(f.home, "proj", "r.txt")
	harness.WriteFile(t, filePath, "v0\n", 0o644)
	f.pushMain(
		[]map[string]any{f.tool("t1", "Read", fmt.Sprintf(`{"file_path":%q}`, filePath))},
		[]map[string]any{f.tool("t2", "Edit", fmt.Sprintf(`{"file_path":%q,"old_string":"v0","new_string":"v1"}`, filePath))},
		[]map[string]any{harness.TextBlock("edited")},
	)
	first := "11111111-1111-4111-8111-111111111111"
	var session string
	c1 := f.startClaude(harness.CodeRewindEnv(), "--permission-mode", "acceptEdits")
	c1.User("edit", first, nil)
	for _, e := range turn(c1, nil) {
		if s := harness.Str(e, "session_id"); s != "" {
			session = s
			break
		}
	}
	c1.Close()
	if data, err := os.ReadFile(filePath); err != nil || string(data) != "v1\n" {
		t.Fatalf("编辑后内容不对：%q %v", data, err)
	}

	c2 := f.startClaude(harness.CodeRewindEnv(), "--resume", session)
	if got := harness.RewindFilesChanged(c2.Control(harness.RewindFiles(first, true))); !slices.Equal(got, []string{filePath}) {
		t.Fatalf("dry_run filesChanged=%v，应为 [%s]", got, filePath)
	}
	if !harness.RewindFilesDone(c2.Control(harness.RewindFiles(first, false))) {
		t.Fatal("真还原应成功")
	}
	c2.Close()
	if data, err := os.ReadFile(filePath); err != nil || string(data) != "v0\n" {
		t.Fatalf("还原后内容不对：%q %v", data, err)
	}

	c3 := f.startClaude(nil, "--resume", session)
	defer c3.Close()
	if got := harness.RewindFilesChanged(c3.Control(harness.RewindFiles(first, true))); got != nil {
		t.Fatalf("没设环境变量的进程不应留快照：%v", got)
	}
}
