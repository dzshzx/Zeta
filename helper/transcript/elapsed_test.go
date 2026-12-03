package transcript

import (
	"encoding/json"
	"testing"
)

func TestToolStepTimestamps(t *testing.T) {
	// 1. 流式创建 → 终稿补参数 → 收到结果：保留流式开始时刻并记录结束时刻
	r := New("p-")
	idx := 0
	r.ApplyStream(StreamEvent{Type: "message_start", Message: &Message{ID: "m1"}}, 1000)
	r.ApplyStream(StreamEvent{
		Type:         "content_block_start",
		Index:        &idx,
		ContentBlock: &Block{Type: "tool_use", ID: "t1", Name: "Bash"},
	}, 10_000)
	r.ApplyAssistantAt(Message{
		ID: "m1",
		Content: Content{Blocks: []Block{
			{Type: "tool_use", ID: "t1", Name: "Bash", Input: json.RawMessage(`{"command":"sleep 5"}`)},
		}},
	}, false, 10_500)
	step := r.Items[0].Steps[0]
	if step.StartedAt != 10_000 {
		t.Fatalf("流式工具开始时刻应保留 10000，得到 %d", step.StartedAt)
	}
	if step.EndedAt != 0 {
		t.Fatalf("运行中工具结束时刻应为 0，得到 %d", step.EndedAt)
	}

	r.ApplyUser(Message{
		Content: Content{Blocks: []Block{{Type: "tool_result", ToolUseID: "t1", Content: Content{Text: "ok"}}}},
	}, false, UserOptions{At: 15_200})
	if step.EndedAt != 15_200 {
		t.Fatalf("完成后工具结束时刻应为 15200，得到 %d", step.EndedAt)
	}

	// 2. 非流式创建（历史/agy）并中断收口：记录开始与中断时刻
	r2 := New("h-")
	r2.ApplyAssistantAt(Message{
		ID: "m2",
		Content: Content{Blocks: []Block{
			{Type: "tool_use", ID: "t2", Name: "Bash", Input: json.RawMessage(`{"command":"long"}`)},
		}},
	}, true, 20_000)
	r2.FinishTurnAt(false, 28_000)
	step2 := r2.Items[0].Steps[0]
	if step2.StartedAt != 20_000 || step2.EndedAt != 28_000 {
		t.Fatalf("中断工具起止时刻应为 20000/28000，得到 %d/%d", step2.StartedAt, step2.EndedAt)
	}
}
