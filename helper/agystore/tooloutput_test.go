package agystore

import (
	"encoding/json"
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

	if got, out := FindSubagentByCall(agyDir, sid, "New Worker", "self", "new", nil); got != newChild || !strings.Contains(out, newChild) {
		t.Fatalf("窗口里的子代理：%q %q", got, out)
	}
	// 窗口前那次不在候选里，参数对不上窗口里的派发时找不到，不拿最近一次顶替
	if got, _ := FindSubagentByCall(agyDir, sid, "Old Worker", "self", "old", nil); got != "" {
		t.Fatalf("窗口前派发的子代理不该读到，也不该顶替成别的：%q", got)
	}
}

// 同一轮并行派出几个子代理：记录里超过 2048 字节的 Prompt 被 agy 截断，按前缀认；
// 已认给别的调用的子代理跳过；这次的结果还没写进记录时找不到，不拿上一个派发顶替。
func TestFindSubagentByCallParallelTruncatedClaimed(t *testing.T) {
	agyDir := t.TempDir()
	const (
		sid    = "12345678-1234-4234-8234-123456789abe"
		childA = "c0c0c0c0-0000-4000-8000-00000000000a"
		childB = "c0c0c0c0-0000-4000-8000-00000000000b"
	)
	longB := strings.Repeat("查", 700) // 2100 字节
	headB := longB[:2048]
	enc := func(s string) string { b, _ := json.Marshal(s); q, _ := json.Marshal(string(b)); return string(q) }
	receipt := func(step int, child string) string {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\n  \"conversationId\":  \"%s\"\n}"}`, step, child)
	}
	planner := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","truncated_fields":["tool_calls"],"tool_calls":[` +
		`{"name":"invoke_subagent","args":{"Role":"\"A\"","TypeName":"\"self\"","Prompt":` + enc("short a") + `}},` +
		`{"name":"invoke_subagent","args":{"Role":"\"B\"","TypeName":"\"self\"","Prompt":` + enc(headB+"\n<truncated 52 bytes>") + `}},` +
		`{"name":"invoke_subagent","args":{"Role":"\"C\"","TypeName":"\"self\"","Prompt":` + enc("short c") + `}}]}`
	user := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"分头查"}`

	// 只写到 A 的结果：B 刚报完成，结果还没落盘
	writeTestTranscript(t, agyDir, sid, user, planner, receipt(2, childA))
	if got, _ := FindSubagentByCall(agyDir, sid, "B", "self", longB, map[string]bool{childA: true}); got != "" {
		t.Fatalf("B 的结果没落盘时不该认成别的子代理：%q", got)
	}
	writeTestTranscript(t, agyDir, sid, user, planner, receipt(2, childA), receipt(3, childB))
	if got, _ := FindSubagentByCall(agyDir, sid, "B", "self", longB, map[string]bool{childA: true}); got != childB {
		t.Fatalf("截断的 Prompt 按前缀认：%q", got)
	}
	if got, _ := FindSubagentByCall(agyDir, sid, "A", "self", "short a", map[string]bool{childA: true}); got != "" {
		t.Fatalf("已认领的子代理不该再认给别的调用：%q", got)
	}
	if got, _ := FindSubagentByCall(agyDir, sid, "B", "self", longB[:2000]+"别的", nil); got != "" {
		t.Fatalf("前缀对不上的不该认：%q", got)
	}
}
