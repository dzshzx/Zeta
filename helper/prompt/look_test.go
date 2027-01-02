package prompt

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func encodeBusPrompt(t *testing.T, body bridgeproto.Body) []byte {
	t.Helper()
	raw, err := bridgeproto.EncodeFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-look"}, body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPermissionLook(t *testing.T) {
	p := Parse(encodeBusPrompt(t, bridgeproto.PermissionRequestBody{
		RequestID: "w",
		ToolName:  "write_file",
		Input:     json.RawMessage(`{"file_path":"/w/a.txt","content":"整个文件的内容"}`),
	}))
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

	phone := Parse(encodeBusPrompt(t, bridgeproto.PermissionRequestBody{
		RequestID: "p",
		ToolName:  "mcp__phone__shell",
		Input:     json.RawMessage(`{"command":"id"}`),
	}))
	if phone.PhoneTool != "shell" || phone.Icon != "terminal" || phone.TitleIn("en") != "Phone · Shell" {
		t.Errorf("手机工具的样子 = %+v", phone.Look)
	}

	bash := Parse(encodeBusPrompt(t, bridgeproto.PermissionRequestBody{
		RequestID: "b",
		ToolName:  "run_command",
		Input:     json.RawMessage(`{"command":"ls","description":"列出文件"}`),
	}))
	if bash.Title != "列出文件" || bash.TitleCode != "" || bash.TitleIn("en") != "列出文件" {
		t.Errorf("标题是原文时各语言一样：%+v", bash.Look)
	}

	form := Parse(encodeBusPrompt(t, bridgeproto.ElicitationRequestBody{
		RequestID:  "e",
		ServerName: "eli",
		Message:    "m",
	}))
	if form.Title != "" || form.Icon != "" {
		t.Errorf("MCP 表单不是工具调用，不带样子：%+v", form.Look)
	}
}
