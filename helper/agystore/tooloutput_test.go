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

// FindSubagentByCall 在 invoke_subagent 刚完成时调用，同样只看尾部窗口：窗口前派发的子代理找不到，
// 窗口前发起、窗口里才出结果的调用不配给窗口里的 invoke_subagent。
func TestFindSubagentByCallReadsOnlyTheTail(t *testing.T) {
	agyDir := t.TempDir()
	const (
		sid      = "12345678-1234-4234-8234-123456789abd"
		oldChild = "c0c0c0c0-0000-4000-8000-000000000001"
		newChild = "c0c0c0c0-0000-4000-8000-000000000002"
	)
	receipt := func(step int, callID, child string) string {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"%s","content":"Created the following subagent:\n{\n  \"conversationId\":  \"%s\"\n}"}`, step, callID, child)
	}
	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>分头做</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"c-old","name":"invoke_subagent","args":{"Role":"\"Old Worker\"","TypeName":"\"self\"","Prompt":"\"old\""}},{"id":"c-late","name":"run_command","args":{"CommandLine":"\"sleep 1\""}}]}`,
		receipt(2, "c-old", oldChild),
	}
	pad := strings.Repeat("x", 1000)
	step := 3
	for size := 0; size <= toolOutputTailBytes; step++ {
		line := fmt.Sprintf(`{"step_index":%d,"source":"SYSTEM","type":"EPHEMERAL_MESSAGE","status":"DONE","content":"%s"}`, step, pad)
		lines = append(lines, line)
		size += len(line) + 1
	}
	lines = append(lines,
		fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"c-new","name":"invoke_subagent","args":{"Role":"\"New Worker\"","TypeName":"\"self\"","Prompt":"\"new\""}}]}`, step),
		fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"c-late","content":"done"}`, step+1),
		receipt(step+2, "c-new", newChild),
	)
	writeTestTranscript(t, agyDir, sid, lines...)

	if got, out := FindSubagentByCall(agyDir, sid, "New Worker", "self", "new"); got != newChild || !strings.Contains(out, newChild) {
		t.Fatalf("窗口里的子代理：%q %q", got, out)
	}
	// 参数对不上时退回窗口里最近一次派发，窗口前那次不在候选里
	if got, _ := FindSubagentByCall(agyDir, sid, "Old Worker", "self", "old"); got != newChild {
		t.Fatalf("窗口前派发的子代理不该读到：%q", got)
	}
}
