package agystore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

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

	if got, _, ok := FindToolOutputAfter(agyDir, sid, "read_board", "c-board", nil, 0, nil); ok || got != "" {
		t.Fatalf("窗口前的结果不该读到：%q (ok=%v)", got, ok)
	}
	if got, _, ok := FindToolOutputAfter(agyDir, sid, "post_message", "c-new", []byte(`{"text":"new"}`), 0, nil); !ok || got != "POSTED NEW" {
		t.Fatalf("窗口里这一步的输出：%q (ok=%v)", got, ok)
	}
}

func TestFindToolOutputAfterFiltersMinStepClaimedAndInputMismatch(t *testing.T) {
	agyDir := t.TempDir()
	const sid = "12345678-1234-4234-8234-123456789abf"
	if got := MaxTranscriptStepIndex(agyDir, sid); got != -1 {
		t.Fatalf("无记录时 MaxTranscriptStepIndex = %d, want -1", got)
	}
	writeTestTranscript(t, agyDir, sid,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>/swarm</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm","args":{"action":"\"title\"","title":"\"p\""}},{"name":"swarm_wait","args":{}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"title\":\"p\"}"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"head\":1}"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm_wait","args":{}}]}`,
		`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"head\":2}"}`,
	)
	if got := MaxTranscriptStepIndex(agyDir, sid); got != 5 {
		t.Fatalf("MaxTranscriptStepIndex = %d, want 5", got)
	}
	// 末行超过 64 KiB 小窗口时应回退到 4 MiB 窗口正确取到最大 step_index
	big := strings.Repeat("x", stepIndexProbeTailBytes+1024)
	writeTestTranscript(t, agyDir, sid,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"hi"}`,
		`{"step_index":9,"source":"MODEL","type":"GENERIC","status":"DONE","content":"`+big+`"}`,
	)
	if got := MaxTranscriptStepIndex(agyDir, sid); got != 9 {
		t.Fatalf("末行超小窗口时 MaxTranscriptStepIndex = %d, want 9", got)
	}
	writeTestTranscript(t, agyDir, sid,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>/swarm</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm","args":{"action":"\"title\"","title":"\"p\""}},{"name":"swarm_wait","args":{}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"title\":\"p\"}"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"head\":1}"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm_wait","args":{}}]}`,
		`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"head\":2}"}`,
	)
	if out, _, ok := FindToolOutputAfter(agyDir, sid, "swarm", "c-status", []byte(`{"action":"status"}`), 0, nil); ok || out != "" {
		t.Fatalf("入参不匹配不应错退旧输出：ok=%v out=%q", ok, out)
	}
	claimed := map[int]bool{5: true}
	out, idx, ok := FindToolOutputAfter(agyDir, sid, "swarm_wait", "c-w1", nil, 0, claimed)
	if !ok || idx != 3 || out != `{"head":1}` {
		t.Fatalf("claimed 过滤后应命中小步骤 3：ok=%v idx=%d out=%q", ok, idx, out)
	}
	claimed[3] = true
	if out, _, ok := FindToolOutputAfter(agyDir, sid, "swarm_wait", "c-w2", nil, 0, claimed); ok || out != "" {
		t.Fatalf("全部已认领后不应再返回旧输出：ok=%v out=%q", ok, out)
	}
	// minStep 过滤：minStep=6 时跳过 0..5；minStep=5 时允许 5
	if out, _, ok := FindToolOutputAfter(agyDir, sid, "swarm_wait", "c-w3", nil, 6, nil); ok || out != "" {
		t.Fatalf("minStep=6 应跳过步骤 5：ok=%v out=%q", ok, out)
	}
	if out, idx, ok := FindToolOutputAfter(agyDir, sid, "swarm_wait", "c-w4", nil, 5, nil); !ok || idx != 5 || out != `{"head":2}` {
		t.Fatalf("minStep=5 闭区间应命中步骤 5：ok=%v idx=%d out=%q", ok, idx, out)
	}
}

func TestFindAfterUsesResultIDWithoutPlannerID(t *testing.T) {
	dir := t.TempDir()
	const sid = "12345678-1234-4234-8234-123456789abf"
	writeTestTranscript(t, dir, sid,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","tool_calls":[{"name":"run_command","args":{"CommandLine":"test"}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","tool_call_id":"one","content":"first"}`,
	)
	tail := ReadToolOutputTail(dir, sid)
	if _, _, ok := tail.FindAfter("run_command", "two", json.RawMessage(`{"CommandLine":"test"}`), 0, nil); ok {
		t.Error("按参数取走了明确属于另一调用的结果")
	}
	if out, _, ok := tail.FindAfter("", "one", nil, 0, nil); !ok || out != "first" {
		t.Errorf("未按结果里的编号匹配 %q", out)
	}
}

func TestFindAfterCannotClaimAnotherExplicitCall(t *testing.T) {
	dir := t.TempDir()
	const sid = "12345678-1234-4234-8234-123456789abf"
	writeTestTranscript(t, dir, sid,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","tool_calls":[{"id":"one","name":"run_command","args":{"CommandLine":"test"}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","tool_call_id":"one","content":"first"}`,
	)
	tail := ReadToolOutputTail(dir, sid)
	args := json.RawMessage(`{"CommandLine":"test"}`)
	if _, _, ok := tail.FindAfter("run_command", "two", args, 0, nil); ok {
		t.Fatal("明确属于另一次调用的命令回执不应按参数匹配")
	}
	if out, _, ok := tail.FindAfter("run_command", "one", args, 0, nil); !ok || out != "first" {
		t.Errorf("未按标识命中 %q", out)
	}
}

func TestFindSubagentsByCallsReadsOnlyTheTail(t *testing.T) {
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

	if got, out := findByCall(agyDir, sid, "New Worker", "self", "new", nil); got != newChild || !strings.Contains(out, newChild) {
		t.Fatalf("窗口里的子代理：%q %q", got, out)
	}
	if got, _ := findByCall(agyDir, sid, "Old Worker", "self", "old", nil); got != "" {
		t.Fatalf("窗口前派发的子代理不该读到，也不该顶替成别的：%q", got)
	}
}

func findByCall(agyDir, sid, role, typeName, prompt string, claimed map[string]bool) (string, string) {
	m := FindSubagentsByCalls(agyDir, sid, []SubagentCallArgs{{Role: role, TypeName: typeName, Prompt: prompt}}, claimed)[0]
	return m.ChildID, m.Output
}

// agyTruncatedArg 照 agy 1.5.21 记录里的写法造一个超长的参数：值先 JSON 编码，编码串只留前 2048 字节（退到字符边界），
// 后接「\n<truncated N bytes>」，再作为记录这一行里的字符串编码一次。
func agyTruncatedArg(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	full := strings.TrimSuffix(buf.String(), "\n")
	cut := 2048
	for !utf8.RuneStart(full[cut]) {
		cut--
	}
	q, _ := json.Marshal(full[:cut] + fmt.Sprintf("\n<truncated %d bytes>", len(full)-cut))
	return string(q)
}

// 同一轮并行派出几个子代理：记录里超过 2048 字节的 Prompt 被 agy 截断，按截断前那一段比前缀；
// 已认给别的调用的子代理跳过；这次的结果还没写进记录时找不到，不拿上一个派发顶替；一次认几个时各认各的。
func TestFindSubagentsByCallsParallelTruncatedClaimed(t *testing.T) {
	agyDir := t.TempDir()
	const (
		sid    = "12345678-1234-4234-8234-123456789abe"
		childA = "c0c0c0c0-0000-4000-8000-00000000000a"
		childB = "c0c0c0c0-0000-4000-8000-00000000000b"
		childC = "c0c0c0c0-0000-4000-8000-00000000000c"
	)
	// B 编码后第 2048 字节落在「\n」的转义中间，C 落在汉字中间
	longB := strings.Repeat("乙", 682) + "\n第二段 <b> & \"引号\"" + strings.Repeat("x", 100)
	longC := strings.Repeat("查", 700)
	enc := func(s string) string { b, _ := json.Marshal(s); q, _ := json.Marshal(string(b)); return string(q) }
	receipt := func(step int, child string) string {
		return fmt.Sprintf(`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\n  \"conversationId\":  \"%s\"\n}"}`, step, child)
	}
	planner := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","truncated_fields":["tool_calls"],"tool_calls":[` +
		`{"name":"invoke_subagent","args":{"Role":"\"A\"","TypeName":"\"self\"","Prompt":` + enc("short a") + `}},` +
		`{"name":"invoke_subagent","args":{"Role":"\"B\"","TypeName":"\"self\"","Prompt":` + agyTruncatedArg(longB) + `}},` +
		`{"name":"invoke_subagent","args":{"Role":"\"C\"","TypeName":"\"self\"","Prompt":` + agyTruncatedArg(longC) + `}}]}`
	user := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"分头查"}`

	// 只写到 A 的结果：B 刚报完成，结果还没写入文件
	writeTestTranscript(t, agyDir, sid, user, planner, receipt(2, childA))
	if got, _ := findByCall(agyDir, sid, "B", "self", longB, map[string]bool{childA: true}); got != "" {
		t.Fatalf("B 的结果没落盘时不该认成别的子代理：%q", got)
	}
	writeTestTranscript(t, agyDir, sid, user, planner, receipt(2, childA), receipt(3, childB), receipt(4, childC))
	if got, _ := findByCall(agyDir, sid, "B", "self", longB, map[string]bool{childA: true}); got != childB {
		t.Fatalf("截断的 Prompt 按前缀认：%q", got)
	}
	if got, _ := findByCall(agyDir, sid, "A", "self", "short a", map[string]bool{childA: true}); got != "" {
		t.Fatalf("已认领的子代理不该再认给别的调用：%q", got)
	}
	if got, _ := findByCall(agyDir, sid, "B", "self", longB[:2000]+"别的", nil); got != "" {
		t.Fatalf("前缀对不上的不该认：%q", got)
	}
	same := []SubagentCallArgs{{Role: "C", Prompt: longC}, {Role: "C", Prompt: longC}}
	got := FindSubagentsByCalls(agyDir, sid, same, nil)
	if got[0].ChildID != childC || got[1].ChildID != "" {
		t.Fatalf("一次认几个时各认各的：%+v", got)
	}
}

func TestAgy161InvalidStatusCheckpointAndToolLabels(t *testing.T) {
	msg := genericToolResultMessage("c1", "INVALID", "Error invalid tool call", nil)
	if len(msg.Content.Blocks) != 1 || !msg.Content.Blocks[0].IsError {
		t.Fatalf("INVALID 状态应标为工具报错：%+v", msg.Content.Blocks)
	}

	if !rawToolMatchesName(rawTool{Name: "zeta-peers:list_conversations"}, "mcp__zeta-peers__list_conversations", "", "") {
		t.Error("rawToolMatchesName 应识别 zeta-peers: 前缀")
	}

	if got := describeSwarmToolCall(swarmTranscriptCall{Name: "grep_search", Args: map[string]json.RawMessage{"Query": json.RawMessage(`"\"foo\""`)}}); got != "Search foo" {
		t.Errorf("grep_search 摘要 = %q, want Search foo", got)
	}
	if got := describeSwarmToolCall(swarmTranscriptCall{Name: "find_by_name", Args: map[string]json.RawMessage{"Pattern": json.RawMessage(`"\"*.go\""`)}}); got != "Find *.go" {
		t.Errorf("find_by_name 摘要 = %q, want Find *.go", got)
	}

	var tr turnEndedTracker
	tr.feed(swarmTranscriptStep{Type: "CHECKPOINT", Source: "SYSTEM", Status: "DONE"})
	tr.feed(swarmTranscriptStep{Type: "PLANNER_RESPONSE", Source: "MODEL", Status: "DONE"})
	if !tr.decided || !tr.idle {
		t.Fatalf("CHECKPOINT 不应阻断已结束轮次的 idle 判定：decided=%v idle=%v", tr.decided, tr.idle)
	}
}
