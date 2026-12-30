package transcript

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestFoldThinkingStream(t *testing.T) {
	r := New("s-")
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.MessageStartBody{MessageID: "agy-turn-1"}, 1000)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
		MessageID: "agy-turn-1", BlockIndex: 0, BlockKind: "thinking", Fold: true, Delta: "",
	}, 1000)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
		MessageID: "agy-turn-1", BlockIndex: 0, BlockKind: "thinking", Fold: true, Delta: "Analyzing test failures...",
	}, 2000)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentBlockStopBody{
		MessageID: "agy-turn-1", BlockIndex: 0, BlockKind: "thinking", Fold: true,
	}, 4000)
	r.ApplyAssistant(Message{
		ID: "agy-turn-1",
		Content: Content{Blocks: []Block{
			{Type: "thinking", Thinking: "Analyzing test failures...", Fold: true},
		}},
	}, false)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
		MessageID: "agy-turn-1", BlockIndex: 1, BlockKind: "text", Delta: "",
	}, 4100)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentDeltaBody{
		MessageID: "agy-turn-1", BlockIndex: 1, BlockKind: "text", Delta: "正在修复测试。",
	}, 4200)
	r.ApplyBusFrame(bridgeproto.Frame{}, bridgeproto.ContentBlockStopBody{
		MessageID: "agy-turn-1", BlockIndex: 1, BlockKind: "text",
	}, 4300)
	r.ApplyAssistant(Message{
		ID: "agy-turn-1",
		Content: Content{Blocks: []Block{
			{Type: "text", Text: "正在修复测试。"},
		}},
	}, false)

	if len(r.Items) != 2 {
		t.Fatalf("items count = %d, want 2: %+v", len(r.Items), r.Items)
	}
	work := r.Items[0]
	if work.Kind != KindWork || len(work.Steps) != 1 {
		t.Fatalf("first item = %+v, want KindWork with 1 step", work)
	}
	step := work.Steps[0]
	if step.Kind != StepThinking || step.Text != "Analyzing test failures..." || step.Running || step.Seconds != 3 {
		t.Fatalf("thinking step = %+v, want folded completed StepThinking (3s)", step)
	}
	ans := r.Items[1]
	if ans.Kind != KindAnswer || ans.Text != "正在修复测试。" || ans.Streaming {
		t.Fatalf("second item = %+v, want KindAnswer", ans)
	}
}

func TestThinkingAlwaysStaysInWork(t *testing.T) {
	r := New("h-")
	r.ApplyAssistant(Message{
		ID: "m-1",
		Content: Content{Blocks: []Block{
			{Type: "tool_use", ID: "call-1", Name: "read_file"},
		}},
	}, true)
	r.ApplyAssistant(Message{
		ID: "m-2",
		Content: Content{Blocks: []Block{
			{Type: "thinking", Thinking: "Target tests passed successfully.", Fold: true},
			{Type: "text", Text: "测试全部通过，开始下一步。"},
			{Type: "tool_use", ID: "call-2", Name: "edit_file"},
		}},
	}, true)
	// 无 fold 标记的推理块也要和前一步合在一起。
	r.ApplyAssistant(Message{
		ID: "m-3",
		Content: Content{Blocks: []Block{
			{Type: "thinking", Thinking: "先看一下构建脚本"},
		}},
	}, true)

	if len(r.Items) != 3 {
		t.Fatalf("items count = %d, want 3: %+v", len(r.Items), r.Items)
	}
	if r.Items[0].Kind != KindWork || len(r.Items[0].Steps) != 2 || r.Items[0].Steps[1].Kind != StepThinking || r.Items[0].Steps[1].Text != "Target tests passed successfully." {
		t.Fatalf("item[0] = %+v, want KindWork merging folded StepThinking", r.Items[0])
	}
	if r.Items[1].Kind != KindAnswer || r.Items[1].Text != "测试全部通过，开始下一步。" {
		t.Fatalf("item[1] = %+v, want KindAnswer", r.Items[1])
	}
	if r.Items[2].Kind != KindWork || len(r.Items[2].Steps) != 2 || r.Items[2].Steps[0].Kind != StepTool {
		t.Fatalf("item[2] = %+v, want KindWork with tool step", r.Items[2])
	}
	if r.Items[2].Steps[1].Kind != StepThinking || r.Items[2].Steps[1].Text != "先看一下构建脚本" {
		t.Fatalf("未标记的推理块没有折叠：%+v", r.Items[2])
	}
}
