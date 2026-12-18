package chatview

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/i18n"
)

func pushedStep(t *testing.T, name, input string) items.Step {
	t.Helper()
	look, err := json.Marshal(transcript.PresentTool(name, json.RawMessage(input), "").Look)
	if err != nil {
		t.Fatal(err)
	}
	return step(t, `{"kind":"tool","id":"1","status":"running","name":"`+name+`","input":`+input+`,`+string(look[1:]))
}

func TestLookFollowsPushedLook(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	cases := []struct{ name, input string }{
		{"Bash", `{"command":"ls -la","description":""}`},
		{"Bash", `{"command":"ls","description":"列出文件"}`},
		{"Read", `{"file_path":"/w/dir/a.go"}`},
		{"Write", `{"file_path":"/w/a.txt","content":"整个文件"}`},
		{"swarm", `{"title":"review"}`},
		{"mcp__zeta-phone-use__tap", `{"match":"确定"}`},
		{"mcp__zeta_phone_use__screen", `{}`},
		{"call_mcp_tool", `{"ServerName":"zeta-phone-use","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`},
		{"mcp__phone__tap", `{"match":"确定"}`},
		{"call_mcp_tool", `{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`},
		{"mcp__github__create_issue", `{"title":"bug"}`},
		{"SomethingNew", `{}`},
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, c := range cases {
			want := transcript.PresentTool(c.name, json.RawMessage(c.input), lang)
			got := lookOf(pushedStep(t, c.name, c.input), lang)
			if got.title != want.Title || got.icon != toolIcons[want.Icon] {
				t.Errorf("%s %s：标题 %q，应为 %q；图标对不上类别 %q", lang, c.name, got.title, want.Title, want.Icon)
			}
		}
	}
	// 即使全局语言固定为中文，显式传入英文仍应按传入的语言出字
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	if got, want := lookOf(pushedStep(t, "Read", `{"file_path":"/w/dir/a.go"}`), "en").title, transcript.PresentTool("Read", json.RawMessage(`{"file_path":"/w/dir/a.go"}`), "en").Title; got != want {
		t.Errorf("lookOf 未跟随传入语言：%q，应为 %q", got, want)
	}
	if got, want := ToolDetail("Grep", json.RawMessage(`{"pattern":"x","path":"/w"}`), "en"), transcript.PresentTool("Grep", json.RawMessage(`{"pattern":"x","path":"/w"}`), "en").Detail; got != want {
		t.Errorf("ToolDetail 未跟随传入语言：%q，应为 %q", got, want)
	}
	if got := ToolDetail("mcp__demo__query", json.RawMessage(`{"id":9007199254740993}`), "en"); !strings.Contains(got, "9007199254740993") || strings.Contains(got, "9007199254740992") {
		t.Errorf("ToolDetail 丢失大整数精度：%q", got)
	}
}

func TestLookIgnoresToolName(t *testing.T) {
	list, err := items.Decode([]byte(`[{"kind":"work","id":"w","steps":[{"kind":"tool","id":"1","name":"Read",
		"input":{"file_path":"/w/a.go"},"status":"success","icon":"terminal","title":"核心给的标题",
		"phone_tool":"","phone_args":null,"some_future_field":{"x":1}},
		{"kind":"tool","id":"2","name":"Bash","icon":"hologram","title":"新图标"}]}]`))
	if err != nil || len(list) != 1 || len(list[0].Steps) != 2 {
		t.Fatalf("解码带新字段的条目：%v %+v", err, list)
	}
	if got := lookOf(list[0].Steps[0], "zh-Hans"); got.title != "核心给的标题" || got.icon != iconTerminal {
		t.Errorf("样子 = %+v", got)
	}
	if got := lookOf(list[0].Steps[1], "zh-Hans"); got.icon != iconWrench {
		t.Errorf("认不出的图标类别：%+v", got)
	}
}

func TestStepBody(t *testing.T) {
	bare := step(t, `{"kind":"tool","id":"1","name":"Bash","icon":"terminal","title":"执行命令"}`)
	if _, ok := stepText(bare, "en"); ok {
		t.Error("没有参数和结果的一步不该能展开")
	}
	grep := pushedStep(t, "Grep", `{"pattern":"x","path":"/w"}`)
	if _, ok := stepText(grep, "en"); !ok {
		t.Error("有参数的一步应能展开")
	}
	want := transcript.PresentTool("Grep", grep.Input, "en").Detail
	if got := stepBody(grep, "en"); got != want || got == "" {
		t.Errorf("Grep 展开后 %q，应为 %q", got, want)
	}
	big := step(t, `{"kind":"tool","id":"2","name":"mcp__demo__get","input":{"id":9007199254740993}}`)
	if got := stepBody(big, "en"); !strings.Contains(got, "9007199254740993") {
		t.Errorf("stepBody 应保留大整数精度，实际 %q", got)
	}
}
