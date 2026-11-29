package transcript

import "testing"

func intPtr(n int) *int { return &n }

func TestFoldThinkingStream(t *testing.T) {
	r := New("s-")
	r.ApplyStream(StreamEvent{
		Type:    "message_start",
		Message: &Message{ID: "agy-turn-1"},
	}, 1000)
	r.ApplyStream(StreamEvent{
		Type:         "content_block_start",
		Index:        intPtr(0),
		ContentBlock: &Block{Type: "thinking", Fold: true},
	}, 1000)
	r.ApplyStream(StreamEvent{
		Type:  "content_block_delta",
		Index: intPtr(0),
		Delta: &struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		}{Type: "thinking_delta", Thinking: "Analyzing test failures..."},
	}, 2000)
	r.ApplyStream(StreamEvent{
		Type:  "content_block_stop",
		Index: intPtr(0),
	}, 4000)
	r.ApplyAssistant(Message{
		ID: "agy-turn-1",
		Content: Content{Blocks: []Block{
			{Type: "thinking", Thinking: "Analyzing test failures...", Fold: true},
		}},
	}, false)
	r.ApplyStream(StreamEvent{
		Type:         "content_block_start",
		Index:        intPtr(1),
		ContentBlock: &Block{Type: "text"},
	}, 4100)
	r.ApplyStream(StreamEvent{
		Type:  "content_block_delta",
		Index: intPtr(1),
		Delta: &struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		}{Type: "text_delta", Text: "正在修复测试。"},
	}, 4200)
	r.ApplyStream(StreamEvent{
		Type:  "content_block_stop",
		Index: intPtr(1),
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

func TestFoldThinkingHistoryAndDefaultUnfolded(t *testing.T) {
	r := New("h-")
	// 先有一个工具调用工作组，后续带 fold 的 thinking 应并入同一个工作组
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
	// 不带 fold 的 thinking（Claude Code）仍提升为 KindThought
	r.ApplyAssistant(Message{
		ID: "m-3",
		Content: Content{Blocks: []Block{
			{Type: "thinking", Thinking: "先看一下构建脚本"},
		}},
	}, true)

	if len(r.Items) != 4 {
		t.Fatalf("items count = %d, want 4: %+v", len(r.Items), r.Items)
	}
	if r.Items[0].Kind != KindWork || len(r.Items[0].Steps) != 2 || r.Items[0].Steps[1].Kind != StepThinking || r.Items[0].Steps[1].Text != "Target tests passed successfully." {
		t.Fatalf("item[0] = %+v, want KindWork merging folded StepThinking", r.Items[0])
	}
	if r.Items[1].Kind != KindAnswer || r.Items[1].Text != "测试全部通过，开始下一步。" {
		t.Fatalf("item[1] = %+v, want KindAnswer", r.Items[1])
	}
	if r.Items[2].Kind != KindWork || len(r.Items[2].Steps) != 1 || r.Items[2].Steps[0].Kind != StepTool {
		t.Fatalf("item[2] = %+v, want KindWork with tool step", r.Items[2])
	}
	if r.Items[3].Kind != KindThought || r.Items[3].Text != "先看一下构建脚本" {
		t.Fatalf("item[3] = %+v, want KindThought for non-folded thinking", r.Items[3])
	}
}
