package chatview

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// 核心推来的工具步骤带着自己算好的样子（icon、title、title_code、title_args、phone_tool、phone_args）。桌面版现在仍照
// 工具名和参数自己算（lookOf），这些字段在不在、写的是哪种语言，读出来的标题、图标、详情都一样。
func TestLookIgnoresPushedToolLook(t *testing.T) {
	cases := []struct{ name, input string }{
		{"Bash", `{"command":"ls -la","description":""}`},
		{"Write", `{"file_path":"/w/a.txt","content":"整个文件"}`},
		{"swarm", `{"title":"review"}`},
		{"mcp__phone__tap", `{"match":"确定"}`},
		{"call_mcp_tool", `{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`},
		{"mcp__github__create_issue", `{"title":"bug"}`},
	}
	for _, c := range cases {
		bare := `{"kind":"tool","id":"1","status":"running","name":"` + c.name + `","input":` + c.input + `}`
		look := transcript.PresentTool(c.name, json.RawMessage(c.input), "en").Look
		look.Title = "别的语言的标题"
		extra, err := json.Marshal(look)
		if err != nil {
			t.Fatal(err)
		}
		pushed := bare[:len(bare)-1] + "," + string(extra[1:])
		want, got := lookOf(step(t, bare)), lookOf(step(t, pushed))
		if got != want {
			t.Errorf("%s：带着推来的样子读成 %+v，不带时 %+v", c.name, got, want)
		}
	}

	list, err := items.Decode([]byte(`[{"kind":"work","id":"w","steps":[{"kind":"tool","id":"1","name":"Read",
		"input":{"file_path":"/w/a.go"},"status":"success","icon":"file","title":"读取 a.go","title_code":"chatToolRead",
		"title_args":{"name":"a.go"},"phone_tool":"","phone_args":null,"some_future_field":{"x":1}}]}]`))
	if err != nil || len(list) != 1 || len(list[0].Steps) != 1 {
		t.Fatalf("解码带新字段的条目：%v %+v", err, list)
	}
	if got := lookOf(list[0].Steps[0]).title; got != "读取 a.go" {
		t.Errorf("标题 = %q", got)
	}
}
