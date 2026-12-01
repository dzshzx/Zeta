package prompt

import (
	"encoding/json"
	"strings"
	"testing"
)

// 工具确认带着要批准的那次调用的样子，同工具步骤的算法；标题是源语言，TitleIn 按别的语言出字；详情不随请求下发。
func TestPermissionLook(t *testing.T) {
	line := `{"type":"control_request","request_id":"w","request":{"subtype":"can_use_tool","tool_name":"Write",
		"input":{"file_path":"/w/a.txt","content":"整个文件的内容"}}}`
	p := Parse([]byte(line))
	if p.Icon != "edit" || p.Title != "写入 a.txt" || p.TitleCode != "chatToolWrite" || p.PhoneTool != "" {
		t.Fatalf("样子 = %+v", p.Look)
	}
	if got := p.TitleIn("en"); got != "Write a.txt" {
		t.Errorf("TitleIn(en) = %q", got)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"detail"`) || strings.Count(string(b), "整个文件的内容") != 1 {
		t.Errorf("详情不该随请求下发：%s", b)
	}

	phone := Parse([]byte(`{"type":"control_request","request_id":"p","request":{"subtype":"can_use_tool","tool_name":"mcp__phone__shell",
		"input":{"command":"id"}}}`))
	if phone.PhoneTool != "shell" || phone.Icon != "terminal" || phone.TitleIn("en") != "Phone · Shell" {
		t.Errorf("手机工具的样子 = %+v", phone.Look)
	}

	bash := Parse([]byte(`{"type":"control_request","request_id":"b","request":{"subtype":"can_use_tool","tool_name":"Bash",
		"input":{"command":"ls","description":"列出文件"}}}`))
	if bash.Title != "列出文件" || bash.TitleCode != "" || bash.TitleIn("en") != "列出文件" {
		t.Errorf("标题是原文时各语言一样：%+v", bash.Look)
	}

	form := Parse([]byte(`{"type":"control_request","request_id":"e","request":{"subtype":"elicitation","mcp_server_name":"eli","message":"m"}}`))
	if form.Title != "" || form.Icon != "" {
		t.Errorf("MCP 表单不是工具调用，不带样子：%+v", form.Look)
	}
}
