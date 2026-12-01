package agystore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FindToolOutput 在桥的事件队列上调用，只看 transcript.jsonl 尾部的窗口：窗口前的同名调用不再当候选；
// 窗口前发起、窗口里才出结果的调用，不按先后配给窗口里别的调用。
func TestFindToolOutputReadsOnlyTheTail(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "12345678-1234-4234-8234-123456789abc"
	path := TranscriptPath(agyDir, sid)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>/swarm</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"c-board","name":"read_board","args":{"since":"0"}},{"id":"c-old","name":"post_message","args":{"text":"\"old\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"c-board","content":"OLD BOARD"}`,
	}
	pad := strings.Repeat("x", 1000)
	step := 3
	for size := 0; size <= toolOutputTailBytes; step++ {
		line := fmt.Sprintf(`{"step_index":%d,"source":"SYSTEM","type":"EPHEMERAL_MESSAGE","status":"DONE","content":"%s"}`, step, pad)
		lines = append(lines, line)
		size += len(line) + 1
	}
	lines = append(lines,
		fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"c-new","name":"post_message","args":{"text":"\"new\""}}]}`, step),
		fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"c-old","content":"LATE OLD"}`, step+1),
		fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"c-new","content":"POSTED NEW"}`, step+2),
	)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := FindToolOutput(agyDir, sid, "read_board", "c-board", nil); got != "" {
		t.Fatalf("窗口前的结果不该读到：%q", got)
	}
	if got := FindToolOutput(agyDir, sid, "post_message", "c-new", []byte(`{"text":"new"}`)); got != "POSTED NEW" {
		t.Fatalf("窗口里这一步的输出：%q", got)
	}
}
