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

func TestTitleCodeRendersInOtherLanguage(t *testing.T) {
	cases := []struct{ name, input string }{
		{"read_file", `{"file_path":"/a/b.go"}`},
		{"swarm", `{"title":"review"}`},
		{"read_board", `{"since":3,"channel":"notes"}`},
		{"post_message", `{"channel":"ops","text":"hi"}`},
		{"list_resources", `{"ServerName":"docs"}`},
		{"update_steps", `{"steps":[{"title":"a"},{"title":"b"}]}`},
		{"write_file", `{"file_path":"/a/b.go","content":"x"}`},
		{"mcp__phone__shell", `{"command":"id"}`},
		{"mcp__zeta-phone-use__run_gui_task", `{"task":"打开微信"}`},
		{"mcp__zeta-phone-use__run_gui_task", `{}`},
		{"run_command", `{}`},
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
	for _, name := range []string{"mcp__github__create_issue", "CustomTool"} {
		if p := PresentTool(name, rawJSON(`{}`), ""); p.TitleCode != "" || p.Title == "" {
			t.Errorf("%s：title = %q，title_code = %q", name, p.Title, p.TitleCode)
		}
	}
	if p := PresentTool("run_command", rawJSON(`{"description":"跑测试"}`), ""); p.Title != "跑测试" || p.TitleCode != "" {
		t.Errorf("run_command 的说明是原文：title = %q，title_code = %q", p.Title, p.TitleCode)
	}
}

func TestReducerFillsStepLook(t *testing.T) {
	r := New("p")
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "tool"},
	}}}, false)
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "run_command", Input: json.RawMessage(`{"CommandLine":"ls -la"}`)},
		{Type: "tool_use", ID: "t2", Name: "write_file", Input: json.RawMessage(`{"file_path":"/w/a.txt","content":"整个文件的内容"}`)},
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
	if step.Title != "! echo hi" || step.Status != ToolFailed || step.ResultCode != "stepShellExit" || step.ExitCode == nil || *step.ExitCode != 2 || step.Outcome != "" {
		t.Fatalf("合并命令步骤不对：%+v", step)
	}
	r.ApplyShellAt("<bash-stdout>stale</bash-stdout>", 2000)
	if step.Status != ToolFailed || step.ResultCode != "stepShellExit" || step.ExitCode == nil || *step.ExitCode != 2 {
		t.Fatalf("后续孤立输出误改了已完成步骤：%+v", step)
	}

	okMsg := "<bash-input>pwd</bash-input>\n\n<bash-stdout>/tmp\n</bash-stdout><bash-stderr></bash-stderr>"
	if !r.ApplyShellAt(okMsg, 3000) {
		t.Fatal("ApplyShellAt 未识别空行分隔的合并 ! 命令")
	}
	step2 := r.Items[1].Steps[0]
	if step2.Title != "! pwd" || step2.Status != ToolSuccess || step2.Result != "/tmp" || step2.ExitCode != nil || step2.Outcome != "/tmp" {
		t.Fatalf("成功命令步骤不对：%+v", step2)
	}

	emptyFailMsg := "<bash-input>false</bash-input>\n<bash-stdout></bash-stdout><bash-exit-code>5</bash-exit-code>"
	if !r.ApplyShellAt(emptyFailMsg, 4000) {
		t.Fatal("ApplyShellAt 未识别无输出失败的合并 ! 命令")
	}
	step3 := r.Items[2].Steps[0]
	if step3.Status != ToolFailed || step3.ResultCode != "stepShellNoOutputExit" || step3.ExitCode == nil || *step3.ExitCode != 5 || step3.Outcome != "" {
		t.Fatalf("无输出失败命令步骤不对：%+v", step3)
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
		"mcp__zeta-phone-use__run_gui_task",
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
			{"ServerName": "zeta-phone-use", "ToolName": "run_gui_task", "Arguments": map[string]any{"task": "打开设置"}},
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

func TestLeanStepStripsResultAndDefersLargeDiffWithoutMutatingOriginal(t *testing.T) {
	t.Run("non-diff finished tool result is stripped and moved to detail", func(t *testing.T) {
		orig := &Step{
			Kind:   StepTool,
			ID:     "b1",
			Name:   "Bash",
			Status: ToolSuccess,
			Result: "big stdout output\nline2",
		}
		lean := LeanStepWith(orig, false, true)
		if lean == orig {
			t.Fatal("expected shallow copy")
		}
		if lean.Result != "" || !lean.ResultInDetail || !lean.HasDetail {
			t.Fatalf("lean step = %+v, want empty Result with ResultInDetail & HasDetail", lean)
		}
		if orig.Result != "big stdout output\nline2" || orig.ResultInDetail || orig.HasDetail {
			t.Fatalf("orig mutated: %+v", orig)
		}
	})

	t.Run("result_code and running result are preserved", func(t *testing.T) {
		withCode := &Step{Kind: StepTool, ID: "b2", Name: "Bash", Status: ToolFailed, Result: "exit 2", ResultCode: "stepShellExit"}
		if got := LeanStepWith(withCode, false, true); got != withCode || got.Result != "exit 2" {
			t.Fatalf("ResultCode step should stay unchanged, got %+v", got)
		}
		running := &Step{Kind: StepTool, ID: "b3", Name: "Bash", Status: ToolRunning, Result: "running line"}
		if got := LeanStepWith(running, false, true); got != running || got.Result != "running line" {
			t.Fatalf("ToolRunning step should keep Result, got %+v", got)
		}
	})

	t.Run("small diff stays inline while large diff is deferred with counts", func(t *testing.T) {
		smallDiff := &Diff{
			Path:     "/w/small.go",
			Numbered: true,
			Hunks: []Hunk{{Lines: []DiffLine{
				{Kind: DiffRemoved, Text: "old", Old: 1},
				{Kind: DiffAdded, Text: "new", New: 1},
			}}},
		}
		smallStep := &Step{
			Kind:   StepTool,
			ID:     "e1",
			Name:   "Edit",
			Status: ToolSuccess,
			Result: "edited",
			Diff:   smallDiff,
		}
		leanSmall := LeanStepWith(smallStep, false, true)
		if leanSmall.Result != "" || leanSmall.ResultInDetail {
			t.Fatalf("diff step should clear Result without ResultInDetail: %+v", leanSmall)
		}
		if leanSmall.Diff != smallDiff || leanSmall.Diff.Deferred || len(leanSmall.Diff.Hunks) != 1 {
			t.Fatalf("small diff should stay inline: %+v", leanSmall.Diff)
		}

		largeLines := make([]DiffLine, LeanDiffMaxInlineLines+2)
		for i := range largeLines {
			if i%3 == 0 {
				largeLines[i] = DiffLine{Kind: DiffRemoved, Text: "old", Old: i + 1}
			} else {
				largeLines[i] = DiffLine{Kind: DiffAdded, Text: "new", New: i + 1}
			}
		}
		largeDiff := &Diff{
			Path:       "/w/large.go",
			Created:    false,
			Overwrite:  true,
			Numbered:   true,
			Truncated:  true,
			ReplaceAll: true,
			Hunks:      []Hunk{{Lines: largeLines}},
		}
		largeStep := &Step{
			Kind:   StepTool,
			ID:     "e2",
			Name:   "Edit",
			Status: ToolSuccess,
			Result: "ok",
			Diff:   largeDiff,
		}
		leanLarge := LeanStepWith(largeStep, false, true)
		if leanLarge.Diff == largeDiff || !leanLarge.Diff.Deferred || !leanLarge.HasDetail {
			t.Fatalf("large diff should be deferred with HasDetail=true: %+v", leanLarge)
		}
		if len(leanLarge.Diff.Hunks) != 0 || leanLarge.Diff.LineCount != len(largeLines) || leanLarge.Diff.Added != 17 || leanLarge.Diff.Removed != 9 {
			t.Fatalf("unexpected deferred counts: %+v", leanLarge.Diff)
		}
		if leanLarge.Diff.Path != "/w/large.go" || !leanLarge.Diff.Overwrite || !leanLarge.Diff.Numbered || !leanLarge.Diff.Truncated || !leanLarge.Diff.ReplaceAll {
			t.Fatalf("deferred diff flags lost: %+v", leanLarge.Diff)
		}
		if len(largeDiff.Hunks) != 1 || largeDiff.Deferred {
			t.Fatal("original Diff must not be mutated")
		}
	})

	t.Run("diff exceeding inline byte budget is also deferred", func(t *testing.T) {
		byteHeavy := &Diff{
			Path:  "/w/wide.txt",
			Hunks: []Hunk{{Lines: []DiffLine{{Kind: DiffAdded, Text: strings.Repeat("x", LeanDiffMaxInlineBytes+1), New: 1}}}},
		}
		it := &Item{
			Kind: KindWork,
			Steps: []*Step{{
				Kind:   StepTool,
				ID:     "w-wide",
				Name:   "Write",
				Status: ToolSuccess,
				Diff:   byteHeavy,
			}},
		}
		leanIt := LeanItem(it, false, true)
		if leanIt == it || !leanIt.Steps[0].Diff.Deferred || leanIt.Steps[0].Diff.LineCount != 1 || leanIt.Steps[0].Diff.Added != 1 {
			t.Fatalf("byte-heavy diff should be deferred via LeanItem: %+v", leanIt.Steps[0].Diff)
		}
	})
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

func TestLeanStepDetailVerDeterminismAndChanges(t *testing.T) {
	nonDetail := &Step{Kind: StepTool, Name: "Read", Status: ToolSuccess, Input: json.RawMessage(`{"file_path":"a.go"}`)}
	if got := LeanStepWith(nonDetail, true, true); got.DetailVer != "" {
		t.Fatalf("non-detail step got unexpected DetailVer %q", got.DetailVer)
	}

	// Finding 7: background MCP tool stays status=success & result_in_detail=true while Result changes.
	mcpInitial := &Step{
		Kind:   StepTool,
		Name:   "mcp__srv__run",
		Status: ToolSuccess,
		Result: "queued job 123",
		Look: Look{
			HasDetail:      true,
			ResultInDetail: true,
		},
	}
	mcpFinal := *mcpInitial
	mcpFinal.Result = "final background report: OK"

	lean1 := LeanStepWith(mcpInitial, true, true)
	lean1Again := LeanStepWith(mcpInitial, true, true)
	lean2 := LeanStepWith(&mcpFinal, true, true)
	if len(lean1.DetailVer) != 8 {
		t.Fatalf("expected 8-char hex DetailVer, got %q", lean1.DetailVer)
	}
	if lean1.DetailVer != lean1Again.DetailVer {
		t.Fatalf("DetailVer not deterministic: %q != %q", lean1.DetailVer, lean1Again.DetailVer)
	}
	if lean1.DetailVer == lean2.DetailVer {
		t.Fatalf("DetailVer stayed identical (%q) after background MCP Result update", lean1.DetailVer)
	}

	// Finding 8: deferred diff transitions from ToolRunning preview to ToolSuccess final numbered diff.
	diffRunning := &Step{
		Kind:   StepTool,
		Name:   "Edit",
		Status: ToolRunning,
		Diff:   &Diff{Path: "a.go", Deferred: true, Added: 1, Removed: 1},
	}
	diffDone := &Step{
		Kind:   StepTool,
		Name:   "Edit",
		Status: ToolSuccess,
		Diff:   &Diff{Path: "a.go", Deferred: true, Numbered: true, Added: 2, Removed: 1},
	}
	d1 := LeanStepWith(diffRunning, true, true)
	d2 := LeanStepWith(diffDone, true, true)
	if d1.DetailVer == "" || d2.DetailVer == "" || d1.DetailVer == d2.DetailVer {
		t.Fatalf("deferred diff DetailVer did not advance: running=%q done=%q", d1.DetailVer, d2.DetailVer)
	}
}

func TestLeanItemMatchesLeanStepWithDetailVer(t *testing.T) {
	hasDetailOnly := &Step{
		Kind:   StepTool,
		ID:     "t-detail",
		Name:   "Bash",
		Status: ToolSuccess,
		Look:   Look{HasDetail: true},
	}
	alreadyDeferred := &Step{
		Kind:   StepTool,
		ID:     "t-diff",
		Name:   "Edit",
		Status: ToolSuccess,
		Diff:   &Diff{Path: "main.go", Deferred: true, Added: 5, Removed: 2, LineCount: 7},
	}
	for _, tc := range []struct {
		name string
		step *Step
	}{
		{"has_detail_no_input_no_result", hasDetailOnly},
		{"already_deferred_diff_no_input_no_result", alreadyDeferred},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := &Item{Kind: KindWork, ID: "w1", Steps: []*Step{tc.step}}
			leanStep := LeanStepWith(tc.step, false, true)
			leanItem := LeanItem(it, false, true)
			if leanStep.DetailVer == "" {
				t.Fatalf("LeanStepWith returned empty DetailVer for %+v", tc.step)
			}
			if leanItem == it {
				t.Fatalf("LeanItem returned original item without computing DetailVer")
			}
			if got := leanItem.Steps[0].DetailVer; got != leanStep.DetailVer {
				t.Fatalf("LeanItem DetailVer = %q, want %q (from LeanStepWith)", got, leanStep.DetailVer)
			}
			if tc.step.DetailVer != "" {
				t.Fatalf("original step was mutated with DetailVer=%q", tc.step.DetailVer)
			}
		})
	}
}
