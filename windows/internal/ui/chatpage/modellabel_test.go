package chatpage

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
)

// 没选模型的对话：在用的就是「默认」指向的才写「默认（…）」，照会话记录接着别的模型的只写模型名。
func TestModelLabelOnlyCallsDefaultTargetDefault(t *testing.T) {
	models := []chat.ModelOption{
		{Value: chat.DefaultModel, DisplayName: "Default (recommended)", ResolvedModel: "claude-opus-5-5"},
		{Value: "claude-opus-5-5", DisplayName: "Opus 5.5"},
		{Value: "claude-fable-5-2", DisplayName: "Fable 5.2"},
	}
	onDefault := modelLabel(chat.State{ReportedModel: "claude-opus-5-5"}, models)
	if !strings.Contains(onDefault, "Opus 5.5") || onDefault == "Opus 5.5" {
		t.Fatalf("用的是默认指向的模型，按钮应写成「默认（Opus 5.5）」，实际 %q", onDefault)
	}
	if got := modelLabel(chat.State{ReportedModel: "claude-fable-5-2"}, models); got != "Fable 5.2" {
		t.Fatalf("接着别的模型的对话按钮应只写 Fable 5.2，实际 %q", got)
	}
}
