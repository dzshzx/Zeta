package agystore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

// requireSQLite 要本机有 sqlite3：读会话摘要库的用例没有它就测不到库里的状态。
func requireSQLite(t *testing.T) {
	t.Helper()
	harness.Require(t, "sqlite3", sqlite3Path() != "")
}

func seedBoostDB(t *testing.T, agyDir string, rowsSQL string) {
	t.Helper()
	requireSQLite(t)
	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	schema := `CREATE TABLE IF NOT EXISTS conversation_summaries (
		conversation_id TEXT PRIMARY KEY,
		title TEXT,
		preview TEXT,
		step_count INTEGER,
		last_modified_time TEXT,
		workspace_uris TEXT,
		status TEXT,
		parent_conversation_id TEXT,
		not_fully_idle INTEGER,
		killed INTEGER NOT NULL DEFAULT 0,
		last_user_input_time TEXT
	);`
	cmd := exec.Command(sqlite3Path(), dbPath)
	cmd.Stdin = strings.NewReader(schema + "\n" + rowsSQL + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("seed boost sqlite db: %v: %s", err, string(out))
	}
	invalidateDBCache(agyDir)
}

func TestBoostNestedSubagentTreeAndGenericContent(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "f3929e14-b14c-4169-9fca-fab9dc9dbd57"
	coordID := "4bf93756-f139-48fa-b936-80fe253561cf"
	l0ID := "926eee31-9974-428c-8c78-6583a58525ef"

	// Level 2: L0 Coding Worker (无 USER_INPUT，任务由 SYSTEM [Message] 投递，GENERIC 用 content 字段)
	writeTestTranscript(t, agyDir, l0ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-29T06:50:40Z","content":"The following is a <SYSTEM_MESSAGE>...\n<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:40Z sender=`+coordID+` priority=MESSAGE_PRIORITY_HIGH content=<original_task>\n**Task**: 修复 calc.go 的加一缺陷\n</original_task>\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:45Z","model":"gemini-4-neon-high","input_tokens":1200,"output_tokens":80,"tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\"","toolSummary":"\"Run unit tests\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:48Z","content":"Command exited with code 0.\nok calc 0.01s"}`,
	)

	// Level 1: Pipeline Coordinator (DeepCoder)，步骤 0 为 SYSTEM_SDK 提醒，步骤 1 为任务，步骤 5 停在等待 L0
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-29T06:50:35Z","content":"<SYSTEM_MESSAGE>\nThis is a periodic system reminder.\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-29T06:50:36Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:36Z sender=`+rootID+` priority=MESSAGE_PRIORITY_HIGH content=**Task**: /boost 修复 calc.go\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:38Z","model":"gemini-4-neon-high","input_tokens":3000,"output_tokens":120,"tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"Layer 0 Coding Worker\"","Prompt":"\"修复 calc.go\""}}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:40Z","content":"Created the following subagent:\n{\n  \"conversationId\": \"`+l0ID+`\"\n}"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:41Z","model":"gemini-4-neon-high","content":"Waiting for Layer 0 worker."}`,
	)

	// Level 0: Root conversation
	rootPath := writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-29T06:50:30Z","content":"<USER_REQUEST>\n/boost 修复 calc.go\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\n/boost is a [Slash Command]\n</ADDITIONAL_METADATA>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:34Z","model":"gemini-4-neon-high","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoder\"","Role":"\"Zeta Boost Adapter\"","Prompt":"\"**Task**: /boost 修复 calc.go\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-29T06:50:35Z","content":"Created the following subagent:\n{\n  \"conversationId\": \"`+coordID+`\"\n}"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:36Z","model":"gemini-4-neon-high","content":"已派发深度编码代理。"}`,
	)

	// 1. ReadTimeline 正确读出 GENERIC.content 与会话命名空间的唯一 tool_use ID
	tl, err := ReadTimeline(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) < 4 {
		t.Fatalf("events len = %d, want >= 4", len(tl.Events))
	}
	rootUseID := tl.Events[1]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["id"].(string)
	if rootUseID != "agy-"+rootID+"-1-0" {
		t.Fatalf("root tool_use id = %q, want agy-%s-1-0", rootUseID, rootID)
	}
	rootResult := tl.Events[2]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(rootResult, coordID) {
		t.Fatalf("GENERIC content lost in ReadTimeline: %q", rootResult)
	}

	// 2. 运行中状态：L0 仍在跑，Coordinator 虽输出了“Waiting...”但不应被误判 finished
	seedBoostDB(t, agyDir,
		`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES ('`+rootID+`','Fix calc','',4,'2026-11-29T06:50:36Z','','CASCADE_RUN_STATUS_RUNNING','',1,'2026-11-29T06:50:30Z');`+
			`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES ('`+coordID+`','','',5,'2026-11-29T06:50:41Z','','CASCADE_RUN_STATUS_IDLE','`+rootID+`',1,'');`+
			`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES ('`+l0ID+`','','',3,'2026-11-29T06:50:48Z','','CASCADE_RUN_STATUS_RUNNING','`+coordID+`',1,'');`,
	)

	// 3. FindSubagent 可从根会话依次下钻 L1 Coordinator 与 L2 Worker
	coordSub, found := FindSubagent(agyDir, rootUseID, "", []string{rootID})
	if !found || coordSub.AgentID != coordID || coordSub.Meta["description"] != "Zeta Boost Adapter" || coordSub.Meta["agentType"] != "DeepCoder" {
		t.Fatalf("FindSubagent L1 = %+v, found=%v", coordSub, found)
	}
	if coordSub.Meta["finished"] == true {
		t.Fatalf("Coordinator 不应在 L0 运行中被标为 finished: %+v", coordSub.Meta)
	}

	coordRaw, err := os.ReadFile(coordSub.Path)
	if err != nil {
		t.Fatal(err)
	}
	coordEvents, _ := SubagentChunkEventsWithSeed(coordSub.Path, coordRaw, 0)
	// 第一条可见事件应为从 SYSTEM [Message] 提取的 prompt:true，SYSTEM_SDK 已被忽略
	if len(coordEvents) < 3 || coordEvents[0]["prompt"] != true {
		t.Fatalf("Coordinator events missing prompt: %+v", coordEvents)
	}
	l0CallID := coordEvents[1]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["id"].(string)
	if l0CallID != "agy-"+coordID+"-2-0" {
		t.Fatalf("L0 tool_use id = %q, want agy-%s-2-0", l0CallID, coordID)
	}

	// 从仅传入 rootID 的 sessions 中也能定位 L2 Worker！
	l0Sub, found := FindSubagent(agyDir, l0CallID, "", []string{rootID})
	if !found || l0Sub.AgentID != l0ID || l0Sub.Meta["description"] != "Layer 0 Coding Worker" || l0Sub.Meta["agentType"] != "DeepCoderWorkerL0" {
		t.Fatalf("FindSubagent L2 = %+v, found=%v", l0Sub, found)
	}

	l0Raw, err := os.ReadFile(l0Sub.Path)
	if err != nil {
		t.Fatal(err)
	}
	l0Events, _ := SubagentChunkEventsWithSeed(l0Sub.Path, l0Raw, 0)
	if len(l0Events) != 3 || l0Events[0]["prompt"] != true {
		t.Fatalf("L0 events = %+v", l0Events)
	}
	promptTxt := l0Events[0]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if promptTxt != "**Task**: 修复 calc.go 的加一缺陷" {
		t.Fatalf("L0 prompt = %q", promptTxt)
	}
	toolOut := l0Events[2]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(toolOut, "ok calc 0.01s") {
		t.Fatalf("L0 GENERIC content lost: %q", toolOut)
	}

	// 4. FindSubagentLabel 能为嵌套 L2 Worker 解析出 Role
	if lbl := FindSubagentLabel(agyDir, l0ID); lbl != "Layer 0 Coding Worker" {
		t.Fatalf("FindSubagentLabel(L0) = %q, want Layer 0 Coding Worker", lbl)
	}

	// 5. InspectSubagentProgress 汇报运行中阶段与累计工具数
	prog := InspectSubagentProgress(agyDir, "", coordID)
	if !prog.Known || !prog.Running || prog.ToolUses != 2 || !strings.Contains(prog.Progress, "Layer 0 Coding Worker") || !strings.Contains(prog.Progress, "Run unit tests") {
		t.Fatalf("InspectSubagentProgress running = %+v", prog)
	}

	// 6. HistoryUsage 经 GENERIC.content 正确汇总嵌套子代理 token
	toks := HistoryUsage(agyDir, rootPath).ByCall
	if got := toks[rootUseID]["gemini-4-neon-high"]; got[0] != 4200 || got[1] != 200 {
		t.Fatalf("HistoryUsage.ByCall = %+v, want input=4200 output=200", toks)
	}

	// 7. 全部完成后状态收口为 finished，InspectSubagentProgress.Running 变假
	seedBoostDB(t, agyDir,
		`UPDATE conversation_summaries SET status='CASCADE_RUN_STATUS_IDLE', not_fully_idle=0;`,
	)
	writeTestTranscript(t, agyDir, l0ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-29T06:50:40Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:40Z sender=`+coordID+` priority=MESSAGE_PRIORITY_HIGH content=task\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:55Z","model":"gemini-4-neon-high","content":"Done."}`,
	)
	progDone := InspectSubagentProgress(agyDir, "", coordID)
	if !progDone.Known || progDone.Running {
		t.Fatalf("InspectSubagentProgress done = %+v, want Running=false", progDone)
	}
	coordDone, ok := FindSubagent(agyDir, rootUseID, "", []string{rootID})
	if !ok || coordDone.Meta["finished"] != true {
		t.Fatalf("Coordinator done meta = %+v, want finished=true", coordDone.Meta)
	}
}

func TestTruncatedGenericContentRecovery(t *testing.T) {
	agyDir := t.TempDir()
	sid := "11111111-2222-3333-4444-555555555555"
	tp := writeTestTranscript(t, agyDir, sid,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n读文件\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-neon-high","tool_calls":[{"id":"c1","name":"read_file","args":{"Path":"\"a.go\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"short...","truncated_fields":["content"]}`,
	)
	fullPath := filepath.Join(filepath.Dir(tp), "transcript_full.jsonl")
	if err := os.WriteFile(fullPath, []byte(`{"step_index":2,"content":"FULL_CONTENT_RECOVERED"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(tp)
	if err != nil {
		t.Fatal(err)
	}
	got := tl.Events[2]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["content"].(string)
	if got != "FULL_CONTENT_RECOVERED" {
		t.Fatalf("recovered content = %q, want FULL_CONTENT_RECOVERED", got)
	}
}

func TestBoostCoordinatorRunningWithoutSQLiteDB(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "a1111111-2222-3333-4444-555555555555"
	coordID := "b1111111-2222-3333-4444-555555555555"
	l0ID := "c1111111-2222-3333-4444-555555555555"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n/boost test\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoder\"","Role":"\"Coordinator\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\n  \"conversationId\": \"`+coordID+`\"\n}"}`,
	)
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:36Z sender=`+rootID+` priority=MESSAGE_PRIORITY_HIGH content=task\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"L0\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\n  \"conversationId\": \"`+l0ID+`\"\n}"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:41Z","content":"Waiting for L0."}`,
	)
	writeTestTranscript(t, agyDir, l0ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:40Z sender=`+coordID+` priority=MESSAGE_PRIORITY_HIGH content=work\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test\""}}]}`,
	)

	rootUse := "agy-" + rootID + "-1-0"
	sub, ok := FindSubagent(agyDir, rootUse, "", []string{rootID})
	if !ok {
		t.Fatal("FindSubagent failed")
	}
	if sub.Meta["finished"] == true {
		t.Fatalf("无 SQLite DB 时 L0 仍在运行，Coordinator 不应标为 finished: %+v", sub.Meta)
	}

	// L0 完成后，Coordinator 收到 L0 汇报但尚未回复：仍应视为运行中
	writeTestTranscript(t, agyDir, l0ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:40Z sender=`+coordID+` priority=MESSAGE_PRIORITY_HIGH content=work\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:50Z","content":"L0 done."}`,
	)
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:36Z sender=`+rootID+` priority=MESSAGE_PRIORITY_HIGH content=task\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"L0\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\n  \"conversationId\": \"`+l0ID+`\"\n}"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:41Z","content":"Waiting for L0."}`,
		`{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:51Z sender=`+l0ID+` priority=MESSAGE_PRIORITY_HIGH content=L0 report\n</SYSTEM_MESSAGE>"}`,
	)
	sub, ok = FindSubagent(agyDir, rootUse, "", []string{rootID})
	if !ok || sub.Meta["finished"] == true {
		t.Fatalf("Coordinator 收到 L0 汇报尚未回复时不应标为 finished: ok=%v meta=%+v", ok, sub.Meta)
	}

	// Coordinator 给出最终答复后收口为 finished
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:36Z sender=`+rootID+` priority=MESSAGE_PRIORITY_HIGH content=task\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"L0\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\n  \"conversationId\": \"`+l0ID+`\"\n}"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:41Z","content":"Waiting for L0."}`,
		`{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-11-29T06:50:51Z sender=`+l0ID+` priority=MESSAGE_PRIORITY_HIGH content=L0 report\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T06:50:55Z","content":"All done."}`,
	)
	sub, ok = FindSubagent(agyDir, rootUse, "", []string{rootID})
	if !ok || sub.Meta["finished"] != true {
		t.Fatalf("Coordinator 最终完成后应标为 finished: ok=%v meta=%+v", ok, sub.Meta)
	}
}

func TestBoostRunningWhenDBReportsIdle(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "d1111111-2222-3333-4444-555555555555"
	coordID := "d2222222-2222-3333-4444-555555555555"
	l0ID := "d3333333-2222-3333-4444-555555555555"
	l1ID := "d4444444-2222-3333-4444-555555555555"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n/boost fix\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoder\"","Role":"\"Coordinator\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"`+coordID+`\"}"}`,
	)
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] sender=`+rootID+` content=task\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"L0 Worker\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"`+l0ID+`\"}"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"Waiting for L0."}`,
		`{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] sender=`+l0ID+` content=L0 report\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderImprovementWorker\"","Role":"\"Improvement Coding Worker\""}}]}`,
		`{"step_index":6,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"`+l1ID+`\"}"}`,
		`{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"Waiting for L1."}`,
	)
	writeTestTranscript(t, agyDir, l0ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] sender=`+coordID+` content=work\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"L0 finished."}`,
	)
	writeTestTranscript(t, agyDir, l1ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] sender=`+coordID+` content=review\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\"","toolSummary":"\"Verify fix\""}}]}`,
	)

	// 还原 agy 1.5.20 真实行为：L1 正在执行工具，但 SQLite 行全部是 IDLE 且 not_fully_idle=0
	seedBoostDB(t, agyDir,
		`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES ('`+coordID+`','','',8,'2026-11-29T07:31:36Z','','CASCADE_RUN_STATUS_IDLE','`+rootID+`',0,'');`+
			`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES ('`+l0ID+`','','',2,'2026-11-29T07:31:07Z','','CASCADE_RUN_STATUS_IDLE','`+coordID+`',0,'');`+
			`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES ('`+l1ID+`','','',2,'2026-11-29T07:35:00Z','','CASCADE_RUN_STATUS_IDLE','`+coordID+`',0,'');`,
	)

	prog := InspectSubagentProgress(agyDir, "", coordID)
	if !prog.Known || !prog.Running {
		t.Fatalf("SQLite 报 IDLE 但 L1 transcript 未终结时应仍为 Running: %+v", prog)
	}
	if !strings.Contains(prog.Progress, "Improvement Coding Worker") || !strings.Contains(prog.Progress, "Verify fix") {
		t.Fatalf("Progress 应优先汇报活跃 L1 节点: %+v", prog)
	}
	sub, ok := FindSubagent(agyDir, "agy-"+rootID+"-1-0", "", []string{rootID})
	if !ok || sub.Meta["finished"] == true {
		t.Fatalf("L1 运行中时 Coordinator 不应标为 finished: ok=%v meta=%+v", ok, sub.Meta)
	}
}

func TestFindSubagentLabelAndPendingChildWithoutDB(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "e1111111-2222-3333-4444-555555555555"
	coordID := "e2222222-2222-3333-4444-555555555555"
	l0ID := "e3333333-2222-3333-4444-555555555555"
	otherCoordID := "e4444444-2222-3333-4444-555555555555"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\n/boost\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoder\"","Role":"\"Coordinator\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"`+coordID+`\"}"}`,
	)
	// l0ID 的 transcript 尚未落盘，且无 SQLite DB、无 .zeta_meta.json
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] sender=`+rootID+` content=task\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"DeepCoderWorkerL0\"","Role":"\"Layer 0 Coding Worker\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"`+l0ID+`\"}"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"Waiting for L0."}`,
	)

	if lbl := FindSubagentLabel(agyDir, l0ID, rootID, coordID); lbl != "Layer 0 Coding Worker" {
		t.Fatalf("无 DB 且无 .zeta_meta.json 时 FindSubagentLabel = %q, want Layer 0 Coding Worker", lbl)
	}
	if anc := FindAncestorTask(agyDir, l0ID, []string{otherCoordID, coordID}); anc != coordID {
		t.Fatalf("FindAncestorTask = %q, want %q", anc, coordID)
	}
	prog := InspectSubagentProgress(agyDir, "", coordID)
	if !prog.Known || !prog.Running || prog.Progress != "Layer 0 Coding Worker" {
		t.Fatalf("新派发子代理尚未落盘时应视为运行中: %+v", prog)
	}
}

func TestSubagentFullTranscriptRecoveryAndL1Prompt(t *testing.T) {
	agyDir := t.TempDir()
	l1ID := "f1111111-2222-3333-4444-555555555555"

	tp := writeTestTranscript(t, agyDir, l1ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] sender=parent content=<original_task>\ntruncated...","truncated_fields":["content"]}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-neon-high","tool_calls":[{"name":"send_message","args":{"Recipient":"\"parent\"","Message":"\"truncated without closing quote..."}}],"truncated_fields":["tool_calls"]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"short...","truncated_fields":["content"]}`,
	)
	fullPath := filepath.Join(filepath.Dir(tp), "transcript_full.jsonl")
	fullLines := strings.Join([]string{
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] sender=parent content=<original_task>\nFix Zeta\n</original_task>\n\n<prior_attempt>\nPrior summary\n</prior_attempt>\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","model":"gemini-4-neon-high","tool_calls":[{"name":"send_message","args":{"Recipient":"\"parent\"","Message":"\"Full recovered report\\nLine 2\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Full tool output recovered"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(fullPath, []byte(fullLines), 0o644); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(tp)
	if err != nil {
		t.Fatal(err)
	}
	events, _ := SubagentChunkEventsWithSeed(tp, raw, 0)
	if len(events) != 3 {
		t.Fatalf("events len = %d, want 3: %+v", len(events), events)
	}
	promptTxt := events[0]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(promptTxt, "Fix Zeta") || !strings.Contains(promptTxt, "<prior_attempt>") || !strings.Contains(promptTxt, "Prior summary") {
		t.Fatalf("L1 prompt 应从 transcript_full 恢复并保留 prior_attempt: %q", promptTxt)
	}
	toolIn := events[1]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["input"].(map[string]any)
	if toolIn["Message"] != "Full recovered report\nLine 2" {
		t.Fatalf("send_message.Message 未从 transcript_full 还原: %#v", toolIn["Message"])
	}
	toolOut := events[2]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)["content"].(string)
	if toolOut != "Full tool output recovered" {
		t.Fatalf("GENERIC.content 未从 transcript_full 还原: %q", toolOut)
	}
}
