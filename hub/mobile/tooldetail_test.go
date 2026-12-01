package mobile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/i18n"
)

// 核心推来的工具步骤带着源语言的标题和种类码，发给界面的那份按界面语言重填；标题是原文的照原样。
func TestSaidFillsToolTitleInUILanguage(t *testing.T) {
	raw := `[{"kind":"work","id":"w1","steps":[
		{"kind":"tool","id":"t1","name":"Write","input":{"file_path":"/w/a.txt","content":"x"},"status":"running",
		 "icon":"edit","title":"写入 a.txt","title_code":"chatToolWrite","title_args":{"name":"a.txt"}},
		{"kind":"tool","id":"t2","name":"swarm","input":{"title":"review"},"status":"running",
		 "icon":"agent","title":"协同代理 · review","title_code":"chatToolTitleWith",
		 "title_args":{"title":{"code":"chatToolSwarm"},"detail":"review"}},
		{"kind":"tool","id":"t3","name":"Bash","input":{"command":"ls","description":"列出文件"},"status":"running",
		 "icon":"terminal","title":"列出文件"},
		{"kind":"tool","id":"t4","name":"call_mcp_tool","status":"running",
		 "input":{"ServerName":"phone","ToolName":"tap","Arguments":{"node":3}},
		 "icon":"tap","title":"手机 · tap","title_code":"chatToolPhone","title_args":{"tool":"tap"},
		 "phone_tool":"tap","phone_args":{"node":3}}]}]`
	list, err := items.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := said(list, "en")
	steps := out[0].Steps
	for i, want := range []string{"Write a.txt", "Swarm · review", "列出文件", "Phone · tap"} {
		if steps[i].Title != want {
			t.Errorf("第 %d 步标题 = %q，want %q", i, steps[i].Title, want)
		}
	}
	if steps[3].PhoneTool != "tap" || steps[3].PhoneArgs["node"] != float64(3) || steps[3].Icon != "tap" {
		t.Errorf("手机工具 = %+v", steps[3])
	}
	if list[0].Steps[0].Title != "写入 a.txt" {
		t.Errorf("said 不该改原来的列表：%q", list[0].Steps[0].Title)
	}
	b, err := json.Marshal(out[0].Steps[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"detail"`) {
		t.Errorf("发给界面的步骤不带详情：%s", b)
	}
}

// 工具确认的标题和通知那一句一样按界面语言重填。
func TestPromptsSaidFillsToolTitle(t *testing.T) {
	p := prompt.Parse([]byte(`{"type":"control_request","request_id":"r","request":{"subtype":"can_use_tool","tool_name":"Read",
		"input":{"file_path":"/w/a.go"}}}`))
	out := promptsSaid([]prompt.Prompt{*p}, "en")
	if out[0].Title != "Read a.go" || out[0].Notice != "Claude wants to use Read" || out[0].Icon != "file" {
		t.Errorf("确认 = %+v", out[0])
	}
	if p.Title != "读取 a.go" {
		t.Errorf("promptsSaid 不该改原来的请求：%q", p.Title)
	}
}

// 详情按需取：交回步骤里的名字和参数，按界面语言算出展开后的文字，界面不认工具名。
func TestToolDetail(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	call := func(params string) string {
		t.Helper()
		got, err := routes["tool.detail"].blocking(nil, json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		return got.(TextReply).Text
	}
	if got := call(`{"name":"Write","input":{"file_path":"/w/a.txt","content":"整个文件"}}`); got != "/w/a.txt\n\n整个文件" {
		t.Errorf("Write 的详情 = %q", got)
	}
	if got := call(`{"name":"call_mcp_tool","input":{"ServerName":"phone","ToolName":"shell","Arguments":{"command":"id"}}}`); got != "id" {
		t.Errorf("手机命令行的详情 = %q", got)
	}
	if got := call(`{"name":"mcp__github__create_issue","input":{"title":"bug"}}`); !strings.Contains(got, `"title": "bug"`) {
		t.Errorf("MCP 工具的详情是整份参数：%q", got)
	}
	if got := call(`{"name":"Read"}`); got != "" {
		t.Errorf("没有参数时详情为空：%q", got)
	}
}
