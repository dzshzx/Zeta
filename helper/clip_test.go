package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/transcript"
)

// 会话记录里改文件的工具参数过长时截断，块上标 clipped，归约成的步骤也带着；没截断的不标。客户端看它，不认截断的尾巴。
func TestClippedToolInputIsMarked(t *testing.T) {
	long := strings.Repeat("长", maxText+10)
	blocks := assistantBlocks([]any{
		obj{"type": "tool_use", "id": "t1", "name": "Write", "input": obj{"file_path": "/a", "content": long}},
		obj{"type": "tool_use", "id": "t2", "name": "Edit", "input": obj{"file_path": "/b", "old_string": "x", "new_string": "y"}},
	})
	cut, whole := blocks[0], blocks[1]
	if !cut.Clipped || whole.Clipped {
		t.Fatalf("clipped：%v %v", cut.Clipped, whole.Clipped)
	}
	var cutInput map[string]any
	if err := json.Unmarshal(cut.Input, &cutInput); err != nil {
		t.Fatal(err)
	}
	if content := cutInput["content"].(string); !strings.HasSuffix(content, truncMark) {
		t.Fatalf("截断的参数没有尾巴：%q", content[len(content)-20:])
	}
	m := transcript.Message{ID: "m1", Content: transcript.Content{Blocks: blocks}}
	r := transcript.New("")
	r.ApplyAssistant(m, true)
	var steps []*transcript.Step
	for _, it := range r.Items {
		steps = append(steps, it.Steps...)
	}
	if len(steps) != 2 || !steps[0].Clipped || steps[1].Clipped {
		t.Fatalf("步骤：%+v", steps)
	}
}
