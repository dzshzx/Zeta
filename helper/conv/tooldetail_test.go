package conv

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
)

func TestToolDetailEmptyFailedCommandShowsLocalizedExitCode(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	c := h.conv(1, "a")
	key := h.state(1, "key")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "run"})
	l := h.link(0)

	exit1, exit0, exit2 := 1, 0, 2
	h.feed(c, l,
		initLineFor(bridgeproto.HarnessCodex, "s1"),
		busOut(bridgeproto.HarnessCodex, bridgeproto.AssistantMessageBody{
			MessageID: "m1",
			Blocks: []bridgeproto.ContentBlock{
				{Type: "tool_use", ToolID: "c-empty", ToolName: "Bash", Input: json.RawMessage(`{"command":"rg nope"}`)},
				{Type: "tool_use", ToolID: "c-zero", ToolName: "Bash", Input: json.RawMessage(`{"command":"zero"}`)},
				{Type: "tool_use", ToolID: "c-text", ToolName: "Bash", Input: json.RawMessage(`{"command":"fail"}`)},
			},
		}),
		busOut(bridgeproto.HarnessCodex, bridgeproto.ToolResultBody{ToolCallID: "c-empty", Status: bridgeproto.ToolFailed, IsError: true, ExitCode: &exit1, Text: ""}),
		busOut(bridgeproto.HarnessCodex, bridgeproto.ToolResultBody{ToolCallID: "c-zero", Status: bridgeproto.ToolFailed, IsError: true, ExitCode: &exit0, Text: ""}),
		busOut(bridgeproto.HarnessCodex, bridgeproto.ToolResultBody{ToolCallID: "c-text", Status: bridgeproto.ToolFailed, IsError: true, ExitCode: &exit2, Text: "boom"}),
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
