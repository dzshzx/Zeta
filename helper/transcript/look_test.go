package transcript

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

// Antigravity 给 MCP 工具起名是 mcp_<服务器>_<工具>（它的程序里是 "mcp_%s_%s"，工具说明是「This is a tool from the %s MCP
// server.」），服务器名照原样拼进去。它从 Claude Code 迁来的服务器叫 migrated-claude_<名字>，名字里本来就有下划线。
func TestAgyMcpNameWithUnderscoreServer(t *testing.T) {
	runPresentCases(t, []presentCase{
		// 只凭名字分不出服务器名在哪结束：整段照原样，不拆成「migrated-claude · codebase-memory-mcp_search_graph」
		{"migrated-server", "mcp_migrated-claude_codebase-memory-mcp_search_graph", `{}`, "en", IconPuzzle,
			"migrated-claude_codebase-memory-mcp_search_graph", "", "", ""},
		{"tool-with-underscore", "mcp_github_create_issue", `{}`, "en", IconPuzzle, "github_create_issue", "", "", ""},
		// 恰好一个下划线时只有一种分法
		{"one-underscore", "mcp_windows-mcp_Click", `{}`, "en", IconPuzzle, "windows-mcp · Click", "", "", ""},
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
	wrapped := `{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`
	for _, name := range []string{"mcp__phone__open_app", "call_mcp_tool"} {
		p := PresentTool(name, rawJSON(wrapped), "zh-Hans")
		if p.PhoneTool != "open_app" || p.Icon != IconLink {
			t.Errorf("%s：phone_tool = %q，icon = %q", name, p.PhoneTool, p.Icon)
		}
		if want := map[string]any{"uri": "tel:10086"}; !reflect.DeepEqual(p.PhoneArgs, want) {
			t.Errorf("%s：phone_args = %v，want %v", name, p.PhoneArgs, want)
		}
	}
	if p := PresentTool("mcp__phone__open_app", rawJSON(`{"uri":"tel:10086"}`), "en"); p.PhoneArgs != nil || p.Icon != IconLink {
		t.Errorf("直接调的手机工具：phone_args = %v，icon = %q", p.PhoneArgs, p.Icon)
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
	if _, ok := obj["detail"]; ok || strings.Count(string(b), "整个文件的内容") != 1 {
		t.Errorf("详情不该随步骤下发，文件内容只在 input 里出现一次：%s", b)
	}

	r.ApplyShell("<bash-input>git status</bash-input>")
	shell := r.Items[len(r.Items)-1].Steps[0]
	if shell.Title != "! git status" || shell.Icon != IconTerminal {
		t.Errorf("! 命令的样子 = %+v", shell.Look)
	}
}
