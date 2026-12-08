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
	// 异步补图/补子代理 ID 重发 tool_result 时不覆盖原始完成时刻
	r.ApplyUser(Message{
		Content: Content{Blocks: []Block{{Type: "tool_result", ToolUseID: "t1", Content: Content{Text: "ok"}}}},
	}, false, UserOptions{At: 25_000})
	if step.EndedAt != 15_200 {
		t.Fatalf("重发工具结果不应覆盖结束时刻，期望 15200，得到 %d", step.EndedAt)
	}

	// 2. 非流式创建（历史/agy）并中断结束：记录开始与中断时刻；晚到结果可更新结束时刻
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
	r2.ApplyUser(Message{
		Content: Content{Blocks: []Block{{Type: "tool_result", ToolUseID: "t2", Content: Content{Text: "late"}}}},
	}, false, UserOptions{At: 31_000})
	if step2.EndedAt != 31_000 {
		t.Fatalf("晚到结果覆盖中断后应更新结束时刻为 31000，得到 %d", step2.EndedAt)
	}

	// 3. ! 命令（ApplyShellAt）记录起止时刻
	r3 := New("s-")
	if !r3.ApplyShellAt("<bash-input>sleep 2</bash-input>", 40_000) {
		t.Fatal("ApplyShellAt 未识别 bash-input")
	}
	if !r3.ApplyShellAt("<bash-stdout>done</bash-stdout><bash-exit-code>0</bash-exit-code>", 42_500) {
		t.Fatal("ApplyShellAt 未识别 bash-stdout")
	}
	step3 := r3.Items[0].Steps[0]
	if step3.StartedAt != 40_000 || step3.EndedAt != 42_500 {
		t.Fatalf("! 命令起止时刻应为 40000/42500，得到 %d/%d", step3.StartedAt, step3.EndedAt)
	}
}
