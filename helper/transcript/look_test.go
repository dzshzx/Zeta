package transcript

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// Antigravity 给 MCP 工具起名是 mcp_<服务器>_<工具>（它的程序里是 "mcp_%s_%s"，工具说明是「This is a tool from the %s MCP
// server.」），服务器名照原样拼进去。它从 Claude Code 迁来的服务器叫 migrated-claude_<名字>，名字里本来就有下划线。
// 分得出服务器的名字由 helper/agystore 规范成 mcp__ 写法，还是这种写法到这里的都分不出。
func TestAgyMcpNameWithUnderscoreServer(t *testing.T) {
	runPresentCases(t, []presentCase{
		// 只凭名字分不出服务器名在哪结束：整段照原样，不拆成「migrated-claude · codebase-memory-mcp_search_graph」
		{"migrated-server", "mcp_migrated-claude_codebase-memory-mcp_search_graph", `{}`, "en", IconPuzzle,
			"migrated-claude_codebase-memory-mcp_search_graph", "", "", ""},
		{"tool-with-underscore", "mcp_github_create_issue", `{}`, "en", IconPuzzle, "github_create_issue", "", "", ""},
	})
}

// 服务器名以 phone_ 开头的 MCP 工具不是手机工具：Antigravity 的写法里它和手机工具同名，核心不按这种写法认手机工具。
func TestPhonePrefixedServerIsNotPhoneTool(t *testing.T) {
	for _, name := range []string{"mcp_phone_notes_search", "mcp_phone_tap", "mcp__phone_notes__search"} {
		if tool, ok := PhoneToolSuffix(name); ok {
			t.Errorf("PhoneToolSuffix(%q) = %q，不该当成手机工具", name, tool)
		}
		p := PresentTool(name, rawJSON(`{}`), "en")
		if p.PhoneTool != "" || p.Icon != IconPuzzle {
			t.Errorf("%s：phone_tool = %q，icon = %q，应是普通 MCP 工具", name, p.PhoneTool, p.Icon)
		}
	}
}

// Antigravity 经 call_mcp_tool 调的手机工具，名字规范成 mcp__phone__<工具> 后参数仍是 call_mcp_tool 那份，手机工具自己的参数
// 在 Arguments 里：图标照里面的参数挑，参数另记进 PhoneArgs。直接调的手机工具不带 PhoneArgs。
func TestPhoneArgsNestedInCallMcpTool(t *testing.T) {
	for _, wrapped := range []string{
		`{"ServerName":"zeta-phone-use","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`,
		`{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`,
	} {
		for _, name := range []string{"mcp__zeta-phone-use__open_app", "mcp__phone__open_app", "call_mcp_tool"} {
			p := PresentTool(name, rawJSON(wrapped), "zh-Hans")
			if p.PhoneTool != "open_app" || p.Icon != IconLink {
				t.Errorf("%s (%s)：phone_tool = %q，icon = %q", name, wrapped, p.PhoneTool, p.Icon)
			}
			if want := map[string]any{"uri": "tel:10086"}; !reflect.DeepEqual(p.PhoneArgs, want) {
				t.Errorf("%s (%s)：phone_args = %v，want %v", name, wrapped, p.PhoneArgs, want)
			}
		}
	}
	for _, name := range []string{"mcp__zeta-phone-use__open_app", "mcp__zeta_phone_use__open_app", "mcp__phone__open_app"} {
		if p := PresentTool(name, rawJSON(`{"uri":"tel:10086"}`), "en"); p.PhoneArgs != nil || p.Icon != IconLink || p.PhoneTool != "open_app" {
			t.Errorf("直接调的手机工具 %s：phone_tool=%q phone_args=%v icon=%q", name, p.PhoneTool, p.PhoneArgs, p.Icon)
		}
	}
}

// 标题的种类码和参数经过 JSON 以后，按别的语言出的字和直接按那种语言算的一样（中枢按界面语言重填就靠它）。
func TestTitleCodeRendersInOtherLanguage(t *testing.T) {
	cases := []struct{ name, input string }{
		{"Read", `{"file_path":"/a/b.go"}`},
		{"swarm", `{"title":"review"}`},
		{"read_board", `{"since":3,"channel":"notes"}`},
		{"post_message", `{"channel":"ops","text":"hi"}`},
		{"list_resources", `{"ServerName":"docs"}`},
		{"update_steps", `{"steps":[{"title":"a"},{"title":"b"}]}`},
		{"TodoWrite", `{"todos":[{},{},{}]}`},
		{"mcp__phone__shell", `{"command":"id"}`},
		{"Bash", `{}`},
	}
	for _, tc := range cases {
		src := PresentTool(tc.name, rawJSON(tc.input), "")
		if src.TitleCode == "" {
			t.Fatalf("%s：没有种类码", tc.name)
		}
		b, err := json.Marshal(src.Look)
		if err != nil {
			t.Fatal(err)
		}
		var back Look
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		for _, lang := range []string{"en", "zh-Hans"} {
			got := locales.Msg{Key: back.TitleCode, Args: back.TitleArgs}.In(lang)
			if want := PresentTool(tc.name, rawJSON(tc.input), lang).Title; got != want {
				t.Errorf("%s（%s）：按种类码出字 %q，直接算 %q", tc.name, lang, got, want)
			}
		}
	}
	// 标题是原文的没有种类码
	for _, name := range []string{"mcp__github__create_issue", "CustomTool"} {
		if p := PresentTool(name, rawJSON(`{}`), ""); p.TitleCode != "" || p.Title == "" {
			t.Errorf("%s：title = %q，title_code = %q", name, p.Title, p.TitleCode)
		}
	}
	if p := PresentTool("Bash", rawJSON(`{"description":"跑测试"}`), ""); p.Title != "跑测试" || p.TitleCode != "" {
		t.Errorf("Bash 的说明是原文：title = %q，title_code = %q", p.Title, p.TitleCode)
	}
}

// 归约器给工具步骤填上样子（源语言），名字或参数后到时跟着重算；推送的 JSON 里有标题，没有详情。
func TestReducerFillsStepLook(t *testing.T) {
	r := New("p")
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "tool"},
	}}}, false)
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "run_command", Input: json.RawMessage(`{"CommandLine":"ls -la"}`)},
		{Type: "tool_use", ID: "t2", Name: "Write", Input: json.RawMessage(`{"file_path":"/w/a.txt","content":"整个文件的内容"}`)},
	}}}, false)
	steps := r.Items[0].Steps
	if len(steps) != 2 {
		t.Fatalf("steps = %+v", steps)
	}
	if got := steps[0].Look; got.Title != "ls -la" || got.Icon != IconTerminal || got.TitleCode != "" {
		t.Errorf("run_command 的样子 = %+v", got)
	}
	write := steps[1].Look
	if write.Title != "写入 a.txt" || write.TitleCode != "chatToolWrite" || write.Icon != IconEdit {
		t.Errorf("Write 的样子 = %+v", write)
	}
	b, err := json.Marshal(steps[1])
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	if obj["title"] != "写入 a.txt" || obj["icon"] != "edit" || obj["title_code"] != "chatToolWrite" {
		t.Errorf("JSON = %s", b)
	}
	if _, ok := obj["detail"]; ok || strings.Count(string(b), "整个文件的内容") != 2 {
		t.Errorf("详情不该随步骤下发，文件内容只在 input 和改文件的对比（patch）里各出现一次：%s", b)
	}

	r.ApplyShellAt("<bash-input>git status</bash-input>", 0)
	shell := r.Items[len(r.Items)-1].Steps[0]
	if shell.Title != "! git status" || shell.Icon != IconTerminal {
		t.Errorf("! 命令的样子 = %+v", shell.Look)
	}
}

func TestApplyShellAtCombinedMessage(t *testing.T) {
	r := New("")
	combined := "<bash-input>echo hi</bash-input>\n<bash-stdout>hi\n</bash-stdout><bash-stderr>warn</bash-stderr><bash-exit-code>2</bash-exit-code>"
	if !r.ApplyShellAt(combined, 1000) {
		t.Fatal("ApplyShellAt 未识别合并形态的 ! 命令")
	}
	if len(r.Items) != 1 || len(r.Items[0].Steps) != 1 {
		t.Fatalf("items = %+v", r.Items)
	}
	step := r.Items[0].Steps[0]
	if step.Title != "! echo hi" || step.Status != ToolFailed || step.ResultCode != "stepShellExit" {
		t.Fatalf("合并命令步骤不对：%+v", step)
	}
	// 已完成步骤不应再被后续孤立的 stdout 覆盖
	r.ApplyShellAt("<bash-stdout>stale</bash-stdout>", 2000)
	if step.Status != ToolFailed || step.ResultCode != "stepShellExit" {
		t.Fatalf("后续孤立输出误改了已完成步骤：%+v", step)
	}

	okMsg := "<bash-input>pwd</bash-input>\n\n<bash-stdout>/tmp\n</bash-stdout><bash-stderr></bash-stderr>"
	if !r.ApplyShellAt(okMsg, 3000) {
		t.Fatal("ApplyShellAt 未识别空行分隔的合并 ! 命令")
	}
	step2 := r.Items[1].Steps[0]
	if step2.Title != "! pwd" || step2.Status != ToolSuccess || step2.Result != "/tmp" {
		t.Fatalf("成功命令步骤不对：%+v", step2)
	}

	if cmd, rest, ok := SplitShellInput(okMsg); !ok || cmd != "pwd" || !strings.HasPrefix(rest, "<bash-stdout>") {
		t.Fatalf("SplitShellInput = (%q, %q, %v)", cmd, rest, ok)
	}
}

func TestLookHasDetailMatchesPresentTool(t *testing.T) {
	check := func(name string, in map[string]any) {
		t.Helper()
		look := PresentLookMap(name, in, "")
		full := PresentToolMap(name, in, "")
		want := strings.TrimSpace(full.Detail) != ""
		if look.HasDetail != want || full.HasDetail != want {
			t.Errorf("%s (%#v): PresentLook.HasDetail=%v, PresentTool.HasDetail=%v, want=%v (detail=%q)",
				name, in, look.HasDetail, full.HasDetail, want, full.Detail)
		}
	}

	sampleInputs := []map[string]any{
		nil,
		{},
		{"file_path": "/a/b.go", "Path": "/a/b.go", "path": "/a/b.go"},
		{"file_path": "/a/b.txt", "content": "hello", "Path": "/a/b.txt", "Content": "hello", "CodeContent": "hello"},
		{"file_path": "/a/b.go", "old_string": "a", "new_string": "b", "Target": "a", "Replacement": "b", "TargetContent": "a", "ReplacementContent": "b"},
		{"command": "echo ok", "CommandLine": "echo ok"},
		{"command": "   ", "CommandLine": "   "},
		{"pattern": "foo", "Query": "foo"},
		{"query": "golang"},
		{"query": "   ", "allowed_domains": "example.com"},
		{"url": "https://example.com", "Url": "https://example.com", "prompt": "read"},
		{"url": "   ", "prompt": "   "},
		{"prompt": "do it", "Prompt": "do it"},
		{"prompt": "   ", "Prompt": "   "},
		{"plan": "   "},
		{"steps": []any{map[string]any{"title": "step 1", "status": "in_progress"}}},
		{"steps": []any{}},
		{"channel": "ops", "text": "hello"},
		{"channel": "", "text": "   "},
		{"channel": "   "},
	}

	for _, h := range harnessdef.All {
		for _, tool := range h.Tools() {
			for _, in := range sampleInputs {
				check(tool.Name, in)
			}
		}
	}
	for _, name := range []string{
		"mcp__zeta-phone-use__shell",
		"mcp__zeta-phone-use__tap",
		"mcp__zeta_phone_use__shell",
		"mcp__phone__shell",
		"mcp__phone__tap",
		"mcp__phone__open_app",
		"call_mcp_tool",
		"mcp__github__create_issue",
		"CustomTool",
	} {
		for _, in := range []map[string]any{
			nil,
			{},
			{"command": "id"},
			{"command": "   "},
			{"node": 3, "uri": "tel:10086"},
			{"ServerName": "zeta-phone-use", "ToolName": "shell", "Arguments": map[string]any{"command": "id"}},
			{"ServerName": "zeta-phone-use", "ToolName": "shell", "Arguments": map[string]any{"command": "   "}},
			{"ServerName": "zeta-phone-use", "ToolName": "tap", "Arguments": map[string]any{"node": 1}},
			{"ServerName": "phone", "ToolName": "shell", "Arguments": map[string]any{"command": "id"}},
			{"ServerName": "phone", "ToolName": "shell", "Arguments": map[string]any{"command": "   "}},
			{"ServerName": "phone", "ToolName": "tap", "Arguments": map[string]any{"node": 1}},
			{"ServerName": "github", "ToolName": "create_issue", "Arguments": map[string]any{"title": "t"}},
		} {
			check(name, in)
		}
	}
}

func TestLeanStepPreservesOnlyCompactDirectPhoneInput(t *testing.T) {
	writeStep := &Step{
		Kind:  StepTool,
		ID:    "w1",
		Name:  "Write",
		Input: rawJSON(`{"file_path":"/a/b.txt","content":"very long file content"}`),
		Look:  PresentLook("Write", rawJSON(`{"file_path":"/a/b.txt","content":"very long file content"}`), ""),
	}
	leanWrite := LeanStepWith(writeStep, false, true)
	if leanWrite == writeStep || leanWrite.Input != nil {
		t.Fatalf("Write step should be shallow-copied with nil Input, got %+v", leanWrite)
	}
	if len(writeStep.Input) == 0 {
		t.Fatal("original writeStep.Input must remain intact")
	}

	// call_mcp_tool 手机调用已有 PhoneArgs，外层 Input 应置空，保留 PhoneArgs。
	callMcpRaw := rawJSON(`{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`)
	callMcpStep := &Step{
		Kind:  StepTool,
		ID:    "p1",
		Name:  "mcp__phone__open_app",
		Input: callMcpRaw,
		Look:  PresentLook("mcp__phone__open_app", callMcpRaw, ""),
	}
	leanCallMcp := LeanStepWith(callMcpStep, false, true)
	if leanCallMcp.Input != nil || leanCallMcp.Look.PhoneArgs["uri"] != "tel:10086" {
		t.Fatalf("call_mcp_tool phone step = %+v", leanCallMcp)
	}

	// 直连手机工具应保留紧凑 Input（<= 4KB）以便客户端拼标题。
	directRaw := rawJSON(`{"uri":"tel:10086","match":"呼叫"}`)
	directStep := &Step{
		Kind:  StepTool,
		ID:    "p2",
		Name:  "mcp__phone__open_app",
		Input: directRaw,
		Look:  PresentLook("mcp__phone__open_app", directRaw, ""),
	}
	leanDirect := LeanStepWith(directStep, false, true)
	if string(leanDirect.Input) != string(directRaw) {
		t.Fatalf("direct phone step input = %s, want %s", leanDirect.Input, directRaw)
	}

	// 超大直连手机工具字段被截断且总体积 <= 4096 字节，同时原步骤不被修改。
	longText := strings.Repeat("字", 2000)
	hugeRaw, _ := json.Marshal(map[string]any{"text": longText, "node": 5})
	hugeStep := &Step{
		Kind:  StepTool,
		ID:    "p3",
		Name:  "mcp__phone__type",
		Input: hugeRaw,
		Look:  PresentLook("mcp__phone__type", hugeRaw, ""),
	}
	leanHuge := LeanStepWith(hugeStep, false, true)
	if len(leanHuge.Input) == 0 || len(leanHuge.Input) > MaxCompactPhoneInputBytes {
		t.Fatalf("leanHuge.Input len = %d, want (0, %d]", len(leanHuge.Input), MaxCompactPhoneInputBytes)
	}
	if len(hugeStep.Input) <= MaxCompactPhoneInputBytes {
		t.Fatal("hugeStep.Input must remain unmodified")
	}
}

func TestStepRevIncrementsOnStepMutation(t *testing.T) {
	r := New("")
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "Bash"},
		{Type: "tool_use", ID: "t2", Name: "Read", Input: rawJSON(`{"file_path":"/a.go"}`)},
	}}}, false)
	s1 := r.Items[0].Steps[0]
	s2 := r.Items[0].Steps[1]
	r1Before, r2Before := s1.Rev(), s2.Rev()

	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "Bash", Input: rawJSON(`{"command":"ls"}`)},
	}}}, false)
	if s1.Rev() <= r1Before {
		t.Fatalf("t1 rev should advance on late input: before=%d after=%d", r1Before, s1.Rev())
	}
	if s2.Rev() != r2Before {
		t.Fatalf("t2 rev should not change when t1 updated: before=%d after=%d", r2Before, s2.Rev())
	}
}
