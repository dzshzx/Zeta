package conv

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

func TestToolDetailEmptyFailedCommandShowsLocalizedExitCode(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	c := h.conv(1, "a")
	key := h.state(1, "key")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "run"})
	l := h.link(0)

	h.feed(c, l,
		initLine("s1"),
		`{"type":"assistant","message":{"id":"m1","content":[`+
			`{"type":"tool_use","id":"c-empty","name":"Bash","input":{"command":"rg nope"}},`+
			`{"type":"tool_use","id":"c-zero","name":"Bash","input":{"command":"zero"}},`+
			`{"type":"tool_use","id":"c-text","name":"Bash","input":{"command":"fail"}}`+
			`]}}`,
		`{"type":"user","tool_use_result":{"exitCode":1},"message":{"content":[{"type":"tool_result","tool_use_id":"c-empty","is_error":true,"content":""}]}}`,
		`{"type":"user","tool_use_result":{"exitCode":0},"message":{"content":[{"type":"tool_result","tool_use_id":"c-zero","is_error":true,"content":""}]}}`,
		`{"type":"user","tool_use_result":{"exitCode":2},"message":{"content":[{"type":"tool_result","tool_use_id":"c-text","is_error":true,"content":"boom"}]}}`,
	)

	wantZH := locales.In("zh-CN").StepShellNoOutputExit("1")
	gotZH := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "c-empty", "lang": "zh-CN"}).(toolDetailReply)
	if !strings.Contains(gotZH.Head, "rg nope") || !strings.HasSuffix(gotZH.Text, wantZH) {
		t.Fatalf("空输出失败命令中文详情缺少退出码：head=%q text=%q wantSuffix=%q", gotZH.Head, gotZH.Text, wantZH)
	}

	wantEN := locales.In("en").StepShellNoOutputExit("1")
	gotEN := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "c-empty", "lang": "en"}).(toolDetailReply)
	if !strings.Contains(gotEN.Head, "rg nope") || !strings.HasSuffix(gotEN.Text, wantEN) {
		t.Fatalf("空输出失败命令英文详情缺少退出码：head=%q text=%q wantSuffix=%q", gotEN.Head, gotEN.Text, wantEN)
	}

	gotZero := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "c-zero", "lang": "zh-CN"}).(toolDetailReply)
	if gotZero.Head != "" {
		t.Fatalf("退出码为 0 的空输出失败命令不应拼入无输出退出码：%q", gotZero.Text)
	}

	gotText := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "c-text", "lang": "zh-CN"}).(toolDetailReply)
	if !strings.HasSuffix(gotText.Text, "boom") {
		t.Fatalf("有输出的失败命令应保留原始输出：%q", gotText.Text)
	}
}
