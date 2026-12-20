package codexitem

import (
	"bufio"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// samples 是 codex-cli 0.177.3 真实会话里的步骤，每行是同一步的两种写法：app-server 通知（live）与会话记录（rollout）。
func samples(t *testing.T) (live, rollout []Item) {
	t.Helper()
	f, err := os.Open("testdata/codex-0.177.3-items.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var pair struct{ Live, Rollout json.RawMessage }
		if err := json.Unmarshal(sc.Bytes(), &pair); err != nil {
			t.Fatal(err)
		}
		l, ok1 := Parse(pair.Live)
		r, ok2 := Parse(pair.Rollout)
		if !ok1 || !ok2 {
			t.Fatalf("解析失败：%s", sc.Text())
		}
		if head := ParseHead(pair.Rollout); head.ID != r.ID || head.Type != r.Type || len(head.Steps()) != len(r.Steps()) {
			t.Errorf("ParseHead 与 Parse 的步数不一致：%+v / %+v", head, r)
		}
		live, rollout = append(live, l), append(rollout, r)
	}
	if len(live) == 0 {
		t.Fatal("样本是空的")
	}
	return live, rollout
}

func TestLiveAndRolloutGiveSameSteps(t *testing.T) {
	live, rollout := samples(t)
	for i := range live {
		if live[i].Type != rollout[i].Type || live[i].Text != rollout[i].Text {
			t.Errorf("%s %s：两种写法不一致：%+v / %+v", live[i].Type, live[i].ID, live[i], rollout[i])
		}
		a, b := live[i].Steps(), rollout[i].Steps()
		if live[i].Tool == "take_photo" {
			a[0].Images = nil // 记录里的大结果被 Codex 截断过，图不在了，文字还在
		}
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s %s：步骤不一致：\n实时 %+v\n记录 %+v", live[i].Type, live[i].ID, a, b)
		}
	}
}

func TestRealSteps(t *testing.T) {
	live, _ := samples(t)
	byTool := map[string][]Step{}
	for _, it := range live {
		for _, s := range it.Steps() {
			byTool[s.Tool] = append(byTool[s.Tool], s)
			if cmd, _ := s.Input["command"].(string); strings.Contains(cmd, "zsh -lc") {
				t.Errorf("命令还带着外壳：%q", cmd)
			}
		}
	}
	find := func(tool, key, want string) Step {
		t.Helper()
		for _, s := range byTool[tool] {
			if v, _ := s.Input[key].(string); strings.Contains(v, want) {
				return s
			}
		}
		t.Fatalf("没有 %s（%s 含 %q）：%+v", tool, key, want, byTool[tool])
		return Step{}
	}

	find("exec_command", "command", `cd src && printf "it's \"quoted\" \$HOME\n" | tee /tmp/q.txt`)
	find("exec_command", "command", "python3 - <<'PY'\nprint('one')\n")
	if s := find("exec_command", "command", "exit 3"); !s.IsErr || s.Result == "" || s.ExitCode == nil || *s.ExitCode != 3 {
		t.Errorf("退出码非 0 的命令 = %+v", s)
	} else if got := s.ToolUseResultMap(); got["exitCode"] != 3 || string(s.ToolUseResultJSON()) != `{"exitCode":3}` {
		t.Errorf("退出码非 0 的 tool_use_result = %#v / %s", got, s.ToolUseResultJSON())
	}
	if s := find("exec_command", "search_query", "fmt"); s.Input["command"] != `rg "fmt"` {
		t.Errorf("搜索命令 = %+v", s)
	}
	find("exec_command", "read_path", "/repo/notes.txt")

	if s := find("file_add", "path", "/repo/src/util.go"); !strings.Contains(s.Input["content"].(string), "func greeting") || s.Extra["type"] != "create" {
		t.Errorf("新建 = %+v", s)
	}
	if s := find("file_change", "path", "/repo/src/main.go"); s.Extra["structuredPatch"] == nil {
		t.Errorf("修改 = %+v", s)
	}
	find("file_delete", "content", "to be deleted")
	if s := find("file_move", "from", "/repo/before.txt"); s.Input["path"] != "/repo/after.txt" || strings.Contains(string(s.ToolUseResultJSON()), "Moved to") {
		t.Errorf("改名 = %+v", s)
	}

	if s := find("view_image", "path", "/repo/shot.jpg"); len(s.Images) != 1 || s.Images[0].Path != "/repo/shot.jpg" {
		t.Errorf("看图 = %+v", s)
	}
	if s := byTool["mcp__probe__take_photo"][0]; s.Result != "photo taken\nsecond line" || len(s.Images) != 1 || s.Images[0].MediaType != "image/jpeg" {
		t.Errorf("MCP 返回的文字与图片 = %+v", s)
	}
	if s := byTool["mcp__probe__always_fail"][0]; s.Result != "boom: camera offline" || !s.IsErr {
		t.Errorf("MCP 报错 = %+v", s)
	}
	if s := find("web_search", "query", "Go 1.27 release notes"); !strings.HasPrefix(s.Result, "Go 1.27 is released") || strings.Contains(s.Result, "{") {
		t.Errorf("联网搜索 = %+v", s)
	}
	find("web_search", "query", "loopvar")
}

func TestCommandStepExitCode(t *testing.T) {
	live, rollout := samples(t)
	exit3Count := 0
	for i := range live {
		if live[i].Type != "commandExecution" || live[i].ExitCode == nil || *live[i].ExitCode != 3 {
			continue
		}
		exit3Count++
		ls, rs := live[i].Steps()[0], rollout[i].Steps()[0]
		if ls.ExitCode == nil || *ls.ExitCode != 3 || rs.ExitCode == nil || *rs.ExitCode != 3 {
			t.Fatalf("样本 %s 未一致透传退出码：live=%+v rollout=%+v", live[i].ID, ls.ExitCode, rs.ExitCode)
		}
	}
	if exit3Count == 0 {
		t.Fatal("样本中未找到 exit 3 命令")
	}

	emptyFail, ok := Parse(json.RawMessage(`{"type":"commandExecution","id":"c-empty","command":"/bin/bash -lc 'exit 7'","status":"failed","exitCode":7,"aggregatedOutput":""}`))
	if !ok {
		t.Fatal("Parse failed")
	}
	s := emptyFail.Steps()[0]
	if !s.IsErr || s.Result != "" || s.ExitCode == nil || *s.ExitCode != 7 {
		t.Fatalf("空输出失败命令不应伪造结果文本：%+v", s)
	}
	if got := s.ToolUseResultMap(); got["exitCode"] != 7 || string(s.ToolUseResultJSON()) != `{"exitCode":7}` {
		t.Fatalf("空输出失败命令 tool_use_result 不对：%#v / %s", got, s.ToolUseResultJSON())
	}

	zeroExit, _ := Parse(json.RawMessage(`{"type":"commandExecution","id":"c-ok","command":"true","status":"completed","exitCode":0,"aggregatedOutput":""}`))
	if okStep := zeroExit.Steps()[0]; okStep.IsErr || okStep.ExitCode != nil || okStep.ToolUseResultMap() != nil {
		t.Fatalf("退出码 0 不应设置 ExitCode：%#v", okStep)
	}

	code := 2
	merged := Step{Extra: map[string]any{"type": "update"}, ExitCode: &code}
	got := merged.ToolUseResultMap()
	if got["type"] != "update" || got["exitCode"] != 2 {
		t.Fatalf("ToolUseResultMap 未合并 Extra 与 ExitCode：%#v", got)
	}
	if _, leaked := merged.Extra["exitCode"]; leaked {
		t.Fatalf("ToolUseResultMap 不应原地修改 Extra：%#v", merged.Extra)
	}
}

func TestUnknownFieldShapeKeepsStep(t *testing.T) {
	it, ok := Parse(json.RawMessage(`{"type":"commandExecution","id":"c","command":"/bin/bash -lc 'echo hi'","exitCode":{"code":1},"commandActions":"none","aggregatedOutput":"hi\n"}`))
	if steps := it.Steps(); !ok || len(steps) != 1 || steps[0].Input["command"] != "echo hi" || steps[0].Result != "hi\n" {
		t.Fatalf("步骤 = %+v", it)
	}
	it, _ = Parse(json.RawMessage(`{"type":"fileChange","id":"f","changes":[{"path":"a.go","kind":"update","diff":"@@ -1 +1 @@\n-a\n+b\n"}]}`))
	if steps := it.Steps(); len(steps) != 1 || steps[0].Tool != "file_change" || steps[0].Extra == nil {
		t.Fatalf("kind 是字符串的旧写法 = %+v", steps)
	}
}

func TestUnwrap(t *testing.T) {
	for in, want := range map[string]string{
		`/usr/bin/zsh -lc 'cat a b'`:        `cat a b`,
		`/usr/bin/zsh -lc "sh -c 'exit 3'"`: `sh -c 'exit 3'`,
		`/bin/bash -lc "a`:                  `/bin/bash -lc "a`,
		`/usr/bin/zsh -lc "a \\"'$HOME'"b"`: `a \$HOMEb`,
		`git status`:                        `git status`,
		`python3 -c 'print(1)'`:             `python3 -c 'print(1)'`,
		``:                                  ``,
	} {
		if got := Unwrap(in); got != want {
			t.Errorf("Unwrap(%s) = %s，应为 %s", in, got, want)
		}
	}
}

// 样本里没有的步骤，按协议定义写。
func TestOtherSteps(t *testing.T) {
	one := func(raw string) Step {
		t.Helper()
		it, _ := Parse(json.RawMessage(raw))
		steps := it.Steps()
		if len(steps) != 1 {
			t.Fatalf("%s 得到 %d 步", raw, len(steps))
		}
		return steps[0]
	}
	for rawTool, want := range map[string]string{
		"spawnAgent": "spawn_agent", "sendInput": "send_input", "resumeAgent": "resume_agent", "wait": "wait_agent", "closeAgent": "close_agent",
		"sendMessage": "send_message", "followupTask": "followup_task", "interruptAgent": "interrupt_agent", "listAgents": "list_agents",
	} {
		s := one(`{"type":"collabAgentToolCall","id":"c","tool":"` + rawTool + `","prompt":"do work","receiverThreadIds":["thr-1"],"agentsStates":{"thr-1":{"status":"completed","message":"done"}}}`)
		if s.Tool != want || s.Input["target"] != "thr-1" || s.Input["message"] != "do work" || s.Result != "thr-1 completed\ndone" {
			t.Errorf("%s = %+v", rawTool, s)
		}
	}
	if s := one(`{"type":"webSearch","id":"w","query":"","action":null,"results":null}`); !s.Pending {
		t.Errorf("刚开始的搜索还没有搜索词：%+v", s)
	}
	if s := one(`{"type":"webSearch","id":"w","query":"a ...","action":{"type":"search","query":null,"queries":["a","b"]}}`); s.Input["query"] != "a | b" || s.Pending {
		t.Errorf("多个搜索词 = %+v", s)
	}
	if s := one(`{"type":"WebSearch","id":"w","query":"https://e.com","action":{"type":"open_page","url":"https://e.com"}}`); s.Tool != "_fetch" || s.Input["url"] != "https://e.com" {
		t.Errorf("打开网页 = %+v", s)
	}
	if s := one(`{"type":"dynamicToolCall","id":"d","namespace":"phone","tool":"screen","arguments":{"a":true},"success":false,"contentItems":[{"type":"inputText","text":"no"},{"type":"inputImage","imageUrl":"data:image/png;base64,AAAA"}]}`); s.Tool != "mcp__phone__screen" ||
		s.Input["a"] != true || s.Result != "no" || !s.IsErr || len(s.Images) != 1 || s.Images[0].Data != "AAAA" {
		t.Errorf("动态工具 = %+v", s)
	}
	if s := one(`{"type":"mcpToolCall","id":"m","server":"s","tool":"t","status":"failed","error":{"message":"timed out"}}`); s.Result != "timed out" || !s.IsErr {
		t.Errorf("MCP 调用失败 = %+v", s)
	}
	for _, raw := range []string{
		`{"type":"imageGeneration","id":"i","status":"completed","revisedPrompt":"a cat","result":"AAAA","savedPath":"/nonexistent/cat.png"}`,
		`{"type":"ImageGeneration","id":"i","status":"completed","revised_prompt":"a cat","result":"AAAA","saved_path":"/nonexistent/cat.png"}`,
	} {
		if s := one(raw); s.Tool != "image_generation" || s.Result != "" || s.Input["savedPath"] != "/nonexistent/cat.png" || len(s.Images) != 1 || s.Images[0].Data != "AAAA" {
			t.Errorf("生成图片 = %+v", s)
		}
	}
	if s := one(`{"type":"webSearch","id":"w","query":"","action":{"type":"findInPage","url":"https://e.com","pattern":"猫"}}`); s.Pending || s.Input["url"] != "https://e.com" {
		t.Errorf("页内查找 = %+v", s)
	}
	if s := one(`{"type":"subAgentActivity","id":"a","kind":"started","agentThreadId":"x","model":"gpt-6-luna"}`); s.Input["task_name"] != "gpt-6-luna" {
		t.Errorf("没有路径的子代理 = %+v", s)
	}
	if s := one(`{"type":"collabAgentToolCall","id":"c","tool":"spawnAgent","prompt":"gAAAA` + strings.Repeat("x", 90) + `"}`); s.Input["message"] != nil {
		t.Errorf("密文不该显示：%+v", s.Input)
	}
	if s := one(`{"type":"sleep","id":"s","durationMs":1500}`); s.Result != "1.5s" {
		t.Errorf("等待 = %+v", s)
	}
	if it, _ := Parse(json.RawMessage(`{"type":"fileChange","id":"f","status":"declined","changes":[{"path":"a","kind":{"type":"update"},"diff":"@@ -1 +1 @@\n-a\n+b\n"}]}`)); it.Steps()[0].Extra != nil || !it.Steps()[0].IsErr || !strings.Contains(it.Steps()[0].Result, "+b") {
		t.Errorf("没同意的改动不该画成改过了：%+v", it.Steps())
	}
}

func TestCountImagesMatchesParseOutput(t *testing.T) {
	for _, raw := range []string{
		`[{"type":"input_text","text":"x"},{"type":"input_image","image_url":"data:image/png;base64,QQ=="},{"type":"input_image","image_url":"https://a/b.png"},{"type":"input_image","image_url":"data:image/jpeg;base64,QUI="}]`,
		`"文字"`, `[]`, `null`,
	} {
		if _, images := ParseOutput(json.RawMessage(raw)); CountImages(json.RawMessage(raw)) != len(images) {
			t.Errorf("%s：数出 %d 张，解出 %d 张", raw, CountImages(json.RawMessage(raw)), len(images))
		}
	}
}

func TestParseOutputLeftovers(t *testing.T) {
	if text, images := ParseOutput(json.RawMessage(`[]`)); text != "" || images != nil {
		t.Errorf("空的内容块 = %q %v", text, images)
	}
	cut := `{"content":[{"type":"text","text":"开头…900 chars truncated…AAAABASE64","mimeType":"image/png"}]}`
	if got, ok := cutResultText(cut); !ok || got != "开头…900 chars truncated…" {
		t.Errorf("截断的结果 = %q %v", got, ok)
	}
}

func TestParseToolCallPreservesBigIntegers(t *testing.T) {
	const big = "9007199254740993"
	raw := json.RawMessage(`{"type":"mcpToolCall","id":"m1","server":"demo","tool":"lookup","arguments":{"id":` + big + `,"nested":{"n":18446744073709551615}}}`)
	it, ok := Parse(raw)
	if !ok {
		t.Fatal("Parse failed")
	}
	steps := it.Steps()
	if len(steps) != 1 {
		t.Fatalf("steps = %+v", steps)
	}
	b, err := json.Marshal(steps[0].Input)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, big) || !strings.Contains(s, "18446744073709551615") || strings.Contains(s, "9007199254740992") {
		t.Fatalf("Codex mcpToolCall 参数丢失大整数精度：%s", s)
	}
}

func TestPlanInputNormalizesStatusAndEmptyPlan(t *testing.T) {
	got := PlanInput([]PlanStep{
		{Step: "a", Status: "inProgress"},
		{Step: "b", Status: "in-progress"},
		{Step: "c", Status: "DONE"},
		{Step: "d", Status: "canceled"},
		{Step: "e", Status: ""},
	})
	want := map[string]any{
		"steps": []any{
			map[string]any{"title": "a", "status": "in_progress"},
			map[string]any{"title": "b", "status": "in_progress"},
			map[string]any{"title": "c", "status": "completed"},
			map[string]any{"title": "d", "status": "cancelled"},
			map[string]any{"title": "e", "status": "pending"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("PlanInput 归一化不一致：\ngot:  %#v\nwant: %#v", got, want)
	}

	empty := PlanInput([]PlanStep{})
	steps, ok := empty["steps"].([]any)
	if !ok || steps == nil || len(steps) != 0 {
		t.Fatalf("空计划应保留非 nil 空 steps 切片：%#v", empty)
	}
}
