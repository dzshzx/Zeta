package agystore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testdata/subagent_ends 是从 agy 1.5.20 真实会话记录里取的样本，角色名、会话号、路径与正文已替换，
// 字段、转义以及报错通知与终止结果的原文写法照原样保留：
//   - parent_kill.jsonl：父会话派发四个后台子代理；c1 首轮就报 404，c4 报 429 后父会话再发消息让它接着跑；
//     manage_subagents 先成功 kill c2，再 kill c5 没成功（结果里没有 Successfully killed）。
//   - parent_kill_all.jsonl：派发 c3、c6 后 kill_all，结果只列角色名、不列会话号。
//   - child_*.jsonl：各子代理自己的记录，都没有终态回复（报错、被终止的子代理不会写）。
const (
	endsParentA = "aaaaaaaa-0000-4000-8000-000000000001"
	endsParentB = "aaaaaaaa-0000-4000-8000-000000000002"
	endsC1      = "c1c1c1c1-0000-4000-8000-000000000001"
	endsC2      = "c2c2c2c2-0000-4000-8000-000000000002"
	endsC3      = "c3c3c3c3-0000-4000-8000-000000000003"
	endsC4      = "c4c4c4c4-0000-4000-8000-000000000004"
	endsC5      = "c5c5c5c5-0000-4000-8000-000000000005"
	endsC6      = "c6c6c6c6-0000-4000-8000-000000000006"
)

func seedSubagentEnds(t *testing.T) string {
	t.Helper()
	agyDir := t.TempDir()
	files := map[string]string{
		endsParentA: "parent_kill.jsonl",
		endsParentB: "parent_kill_all.jsonl",
		endsC1:      "child_c1.jsonl",
		endsC2:      "child_c2.jsonl",
		endsC3:      "child_c3.jsonl",
		endsC4:      "child_c4.jsonl",
		endsC5:      "child_c5.jsonl",
		endsC6:      "child_c6.jsonl",
	}
	for id, name := range files {
		data, err := os.ReadFile(filepath.Join("testdata", "subagent_ends", name))
		if err != nil {
			t.Fatal(err)
		}
		p := TranscriptPath(agyDir, id)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return agyDir
}

func TestSubagentStoppedByParentRecords(t *testing.T) {
	agyDir := seedSubagentEnds(t)
	cases := []struct {
		parent, id    string
		running       bool
		stopped, errS string
	}{
		{endsParentA, endsC1, false, SubagentFailed, "NOT_FOUND (code 404): Requested entity was not found."},
		{endsParentA, endsC2, false, SubagentKilled, ""},
		{endsParentA, endsC4, true, "", ""},
		{endsParentA, endsC5, true, "", ""},
		{endsParentB, endsC3, false, SubagentKilled, ""},
		{endsParentB, endsC6, false, SubagentKilled, ""},
	}
	tree := NewAgentTreeReader(nil, nil)
	for _, c := range cases {
		got := tree.InspectProgress(agyDir, c.parent, c.id)
		if !got.Known || got.Running != c.running || got.Stopped != c.stopped || got.Error != c.errS {
			t.Errorf("%s: got %+v, want running=%v stopped=%q error=%q", c.id, got, c.running, c.stopped, c.errS)
		}
	}
	if got := tree.InspectProgress(agyDir, "", endsC1); !got.Running {
		t.Errorf("no parent: got %+v, want running", got)
	}
}

func TestSubagentEndsReadsAppendedLines(t *testing.T) {
	agyDir := seedSubagentEnds(t)
	tree := NewAgentTreeReader(nil, nil)
	if got := tree.InspectProgress(agyDir, endsParentA, endsC5); !got.Running {
		t.Fatalf("before error: got %+v, want running", got)
	}
	f, err := os.OpenFile(TranscriptPath(agyDir, endsParentA), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"step_index":18,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-01T07:30:01Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-01T07:30:00Z sender=system priority=MESSAGE_PRIORITY_HIGH content=The subagent Package E Implementer (self) with id \"` + endsC5 + `\" encountered an error and has either stopped or failed to start execution: NOT_FOUND (code 404): Requested entity was not found.\n</SYSTEM_MESSAGE>"}` + "\n"
	half := len(line) / 2
	if _, err := f.WriteString(line[:half]); err != nil {
		t.Fatal(err)
	}
	if got := tree.InspectProgress(agyDir, endsParentA, endsC5); !got.Running {
		t.Fatalf("half line: got %+v, want running", got)
	}
	if _, err := f.WriteString(line[half:]); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got := tree.InspectProgress(agyDir, endsParentA, endsC5); got.Running || got.Stopped != SubagentFailed {
		t.Fatalf("after error: got %+v, want failed", got)
	}
}

func TestSubagentKilledInSummaryDB(t *testing.T) {
	requireSQLite(t)
	agyDir := seedSubagentEnds(t)
	seedBoostDB(t, agyDir,
		`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES ('`+endsC5+`','','',2,'2026-12-01T06:28:20Z','','CASCADE_RUN_STATUS_IDLE','',0,1,'');`)
	if got := NewAgentTreeReader(nil, nil).InspectProgress(agyDir, "", endsC5); got.Running || got.Stopped != SubagentKilled {
		t.Fatalf("got %+v, want killed", got)
	}
}

func TestFindSubagentFinishedAfterParentError(t *testing.T) {
	agyDir := seedSubagentEnds(t)
	tree := NewAgentTreeReader(nil, nil)
	f, ok := tree.FindSubagent(agyDir, "", endsC1, []string{endsParentA})
	if !ok || !f.Meta.Failed || f.Meta.Finished || f.Meta.Stopped {
		t.Fatalf("errored child: ok=%v meta=%+v, want Failed=true Finished=false", ok, f.Meta)
	}
	f, ok = tree.FindSubagent(agyDir, "", endsC2, []string{endsParentA})
	if !ok || !f.Meta.Stopped || f.Meta.Finished || f.Meta.Failed {
		t.Fatalf("killed child: ok=%v meta=%+v, want Stopped=true Finished=false", ok, f.Meta)
	}
	f, ok = tree.FindSubagent(agyDir, "", endsC4, []string{endsParentA})
	if !ok || f.Meta.Finished || f.Meta.Failed || f.Meta.Stopped {
		t.Fatalf("resumed child: ok=%v meta=%+v, want running", ok, f.Meta)
	}
}

func TestSubagentEndsHandedOutSnapshotStaysPut(t *testing.T) {
	agyDir := seedSubagentEnds(t)
	before := parentSubagentEnds(agyDir, endsParentA)
	if _, ok := before.errors[endsC5]; ok || before.killed[endsC5] {
		t.Fatalf("c5 还没停：%+v", before)
	}
	f, err := os.OpenFile(TranscriptPath(agyDir, endsParentA), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := `{"step_index":18,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-01T07:30:01Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-01T07:30:00Z sender=system priority=MESSAGE_PRIORITY_HIGH content=The subagent Package E Implementer (self) with id \"` + endsC5 + `\" encountered an error and has either stopped or failed to start execution: NOT_FOUND (code 404): Requested entity was not found.\n</SYSTEM_MESSAGE>"}` + "\n" +
		`{"step_index":19,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T07:31:00Z","content":"","tool_calls":[{"name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"` + endsC5 + `\"]"}}]}` + "\n" +
		`{"step_index":20,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-01T07:31:05Z","content":"Created At: 2026-12-01T07:31:05Z\nCompleted At: 2026-12-01T07:31:05Z\nSuccessfully killed 1 subagent(s) and their descendants.\nKilled roles: Package E Implementer"}` + "\n"
	if _, err := f.WriteString(lines); err != nil {
		t.Fatal(err)
	}
	f.Close()
	after := parentSubagentEnds(agyDir, endsParentA)
	if _, ok := after.errors[endsC5]; !ok || !after.killed[endsC5] {
		t.Fatalf("再问一次应读到 c5 的报错和终止：%+v", after)
	}
	if _, ok := before.errors[endsC5]; ok || before.killed[endsC5] {
		t.Fatalf("交出去的那份被原地改了：%+v", before)
	}
}

func TestManageSubagentsParallelKillPairing(t *testing.T) {
	const (
		parentNoID  = "aaaaaaaa-0000-4000-8000-000000000011"
		parentHasID = "aaaaaaaa-0000-4000-8000-000000000012"
		parentMix   = "aaaaaaaa-0000-4000-8000-000000000013"
		subA        = "a1a1a1a1-0000-4000-8000-000000000001"
		subB        = "b2b2b2b2-0000-4000-8000-000000000002"
	)

	t.Run("无id同一步骤先失败后成功按顺序消费不串位", func(t *testing.T) {
		agyDir := t.TempDir()
		writeTestTranscript(t, agyDir, parentNoID,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"清理"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"update_steps","args":{"steps":"[]"}},{"name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"`+subA+`\"]"}},{"name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"`+subB+`\"]"}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-07T19:29:16+08:00\nCompleted At: 2026-12-07T19:29:16+08:00\nOK"}`,
			`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"ERROR","error":"not an active subagent","content":"Created At: 2026-12-07T19:29:16+08:00\nCompleted At: 2026-12-07T19:29:16+08:00\nEncountered error in step execution: not an active subagent"}`,
			`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-07T19:29:16+08:00\nCompleted At: 2026-12-07T19:29:16+08:00\nSuccessfully killed 1 subagent(s) and their descendants.\nKilled roles: Probe Worker"}`,
		)
		ends := parentSubagentEnds(agyDir, parentNoID)
		if ends.killed[subA] {
			t.Fatalf("失败的第一次 kill 不应误标 A 为 killed: %+v", ends.killed)
		}
		if !ends.killed[subB] {
			t.Fatalf("成功的第二次 kill 应标 B 为 killed: %+v", ends.killed)
		}
	})

	t.Run("带id同一步骤乱序返回按调用ID精确配对", func(t *testing.T) {
		agyDir := t.TempDir()
		writeTestTranscript(t, agyDir, parentHasID,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"清理"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"id":"call-a","name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"`+subA+`\"]"}},{"id":"call-b","name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"`+subB+`\"]"}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-b","content":"Created At: 2026-12-07T19:29:16+08:00\nSuccessfully killed 1 subagent(s) and their descendants."}`,
			`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"ERROR","tool_call_id":"call-a","error":"not active","content":"Encountered error: not active"}`,
		)
		ends := parentSubagentEnds(agyDir, parentHasID)
		if ends.killed[subA] {
			t.Fatalf("call-a 失败不应标 A 为 killed: %+v", ends.killed)
		}
		if !ends.killed[subB] {
			t.Fatalf("call-b 成功应按 ID 精确标 B 为 killed: %+v", ends.killed)
		}
	})

	t.Run("同一步骤混排invoke_subagent与manage_subagents仍收集children", func(t *testing.T) {
		agyDir := t.TempDir()
		writeTestTranscript(t, agyDir, parentMix,
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"混合"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"Prompt":"\"p\""}},{"name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"`+subA+`\"]"}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"`+subB+`\"}"}`,
			`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"ERROR","content":"failed"}`,
			`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"manage_subagents","args":{"Action":"\"kill_all\""}}]}`,
			`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Successfully killed 1 subagent(s) and their descendants."}`,
		)
		ends := parentSubagentEnds(agyDir, parentMix)
		if ends.killed[subA] {
			t.Fatalf("失败的 kill 不应标 A 为 killed: %+v", ends.killed)
		}
		if !ends.killed[subB] {
			t.Fatalf("同一步骤 invoke_subagent 产出的 B 应在 kill_all 后被标为 killed: %+v", ends.killed)
		}
	})
}

func TestSubagentEndsRewriteAndAtomicReplace(t *testing.T) {
	const (
		parentID = "aaaaaaaa-0000-4000-8000-000000000099"
		subA     = "a1a1a1a1-0000-4000-8000-000000000091"
		subB     = "b2b2b2b2-0000-4000-8000-000000000092"
	)
	agyDir := t.TempDir()
	path := TranscriptPath(agyDir, parentID)

	errLine := func(step int, id, pad string) string {
		return `{"step_index":` + string(rune('0'+step)) + `,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T05:00:00Z","content":"` + pad + `<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-08T05:00:00Z sender=system priority=MESSAGE_PRIORITY_HIGH content=The subagent Worker (self) with id \"` + id + `\" encountered an error and has either stopped or failed to start execution: boom\n</SYSTEM_MESSAGE>"}`
	}

	writeTestTranscript(t, agyDir, parentID, errLine(0, subA, ""))
	first := parentSubagentEnds(agyDir, parentID)
	if _, ok := first.errors[subA]; !ok {
		t.Fatalf("首次扫描应读到 subA 报错: %+v", first)
	}

	// 原地重写（同 inode、新文件长度大于原文件，但头部锚点变化）：回退全量重扫，清掉旧 subA 并读出新 subB
	rewritten := errLine(0, subB, "REWRITTEN_PREFIX_PADDING_0123456789_0123456789_0123456789 ") + "\n"
	if err := os.WriteFile(path, []byte(rewritten), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, future, future)

	second := parentSubagentEnds(agyDir, parentID)
	if _, ok := second.errors[subA]; ok {
		t.Fatalf("原地重写后不应残留已移除的 subA: %+v", second)
	}
	if _, ok := second.errors[subB]; !ok {
		t.Fatalf("原地重写后应读到新的 subB 报错: %+v", second)
	}

	// 原子替换（新 inode、新文件长度不短于原文件）：换为 kill subA，清掉 subB 报错并读到 subA killed
	tmpPath := path + ".tmp"
	replaced := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"ATOMIC_REPLACE_PADDING_0123456789_0123456789","tool_calls":[{"id":"k1","name":"manage_subagents","args":{"Action":"\"kill\"","ConversationIds":"[\"` + subA + `\"]"}}]}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"k1","content":"Successfully killed 1 subagent(s) and their descendants."}` + "\n"
	if err := os.WriteFile(tmpPath, []byte(replaced), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		t.Fatal(err)
	}

	third := parentSubagentEnds(agyDir, parentID)
	if _, ok := third.errors[subB]; ok {
		t.Fatalf("原子替换后不应残留旧 subB 报错: %+v", third)
	}
	if !third.killed[subA] {
		t.Fatalf("原子替换后应读到 subA killed: %+v", third)
	}
}

func TestSubagentEndsSQLiteSpaceTimestampRecovery(t *testing.T) {
	const (
		parentID = "aaaaaaaa-0000-4000-8000-000000000088"
		childID  = "c8c8c8c8-0000-4000-8000-000000000088"
	)
	agyDir := t.TempDir()
	// 模拟 timestamp 为非时间占位时回退用带空格的 st.CreatedAt 解析，以及 resolveSubagentStop 兼容 SQLite 空格分隔时间格式
	writeTestTranscript(t, agyDir, parentID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08 10:00:00.500000+00:00","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=invalid sender=system priority=MESSAGE_PRIORITY_HIGH content=The subagent Worker (self) with id \"`+childID+`\" encountered an error and has either stopped or failed to start execution: rate limit\n</SYSTEM_MESSAGE>"}`,
	)
	ends := parentSubagentEnds(agyDir, parentID)
	e, ok := ends.errors[childID]
	if !ok || e.at.IsZero() {
		t.Fatalf("applyErrors 应能回退解析带空格的 created_at 时间戳: %+v", ends.errors)
	}
	stop := resolveSubagentStop(nil, ends, childID, "2026-12-08 10:05:00.123456+00:00")
	if stop.stopped != "" {
		t.Fatalf("SQLite 空格分隔时间戳晚于报错时应识别为已恢复，实际 %+v", stop)
	}
	stopBefore := resolveSubagentStop(nil, ends, childID, "2026-12-08 09:59:00+00:00")
	if stopBefore.stopped != SubagentFailed {
		t.Fatalf("早于报错的时间戳应保留 SubagentFailed，实际 %+v", stopBefore)
	}
}

func TestBgCommandExitStatusEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want string
	}{
		{"正常零退出码", "Command exited with code 0.\n", "completed"},
		{"前导零非零退出码", "Command exited with code 01.\n", "failed"},
		{"超长溢出非零带句号", "Command exited with code 99999999999999999999999.\n", "failed"},
		{"超长溢出非零无句号", "Command exited with code 99999999999999999999999\n", "failed"},
		{"小写前缀不匹配", "command exited with code 1.\n", ""},
		{"负退出码不匹配", "Command exited with code -1.\n", ""},
		{"负向超长溢出不匹配", "Command exited with code -99999999999999999999999.\n", ""},
		{"双句号不匹配", "Command exited with code 1..\n", ""},
		{"非数字不匹配", "Command exited with code abc.\n", ""},
		{"输出区同名行不算", "Command output:\nCommand exited with code 1.\n", ""},
		{"日志区同名行不算", "Log output:\nCommand exited with code 1.\n", ""},
	}
	for _, c := range cases {
		if got := BgCommandExitStatus(c.out); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestDecodeToolArgsDigitLeadingAndTrailingTokens(t *testing.T) {
	args := DecodeToolArgs(map[string]any{
		"uuidZero":   "0d7c230e-0283-44cb-966b-f59b29d08afe/task-354",
		"uuidOne":    "11111111-2222-3333-4444-555555555555/task-1",
		"boolPrefix": "true/foo",
		"dateSlash":  "2026/12/21",
		"numAlpha":   "123abc",
		"quotedUUID": `"0d7c230e-0283-44cb-966b-f59b29d08afe/task-354"`,
		"numOnly":    "300",
		"boolOnly":   "true",
		"jsonArray":  `["a","b"]`,
		"jsonTrail":  `{"a":1} extra`,
	})
	for k, want := range map[string]string{
		"uuidZero":   "0d7c230e-0283-44cb-966b-f59b29d08afe/task-354",
		"uuidOne":    "11111111-2222-3333-4444-555555555555/task-1",
		"boolPrefix": "true/foo",
		"dateSlash":  "2026/12/21",
		"numAlpha":   "123abc",
		"quotedUUID": "0d7c230e-0283-44cb-966b-f59b29d08afe/task-354",
		"jsonTrail":  `{"a":1} extra`,
	} {
		got, ok := args[k].(string)
		if !ok || got != want {
			t.Errorf("%s = %#v (%T), want string %q", k, args[k], args[k], want)
		}
	}
	if n, ok := args["numOnly"].(json.Number); !ok || n != "300" {
		t.Errorf("numOnly = %#v (%T), want json.Number(300)", args["numOnly"], args["numOnly"])
	}
	if b, ok := args["boolOnly"].(bool); !ok || !b {
		t.Errorf("boolOnly = %#v (%T), want true", args["boolOnly"], args["boolOnly"])
	}
	if arr, ok := args["jsonArray"].([]any); !ok || len(arr) != 2 {
		t.Errorf("jsonArray = %#v (%T), want len 2 slice", args["jsonArray"], args["jsonArray"])
	}
}

func TestScheduleTimerConditionAndManageTaskEnds(t *testing.T) {
	const parentID = "0d7c230e-0283-44cb-966b-f59b29d08afe"
	tCmd := parentID + "/task-302"
	tCmd2 := parentID + "/task-361"
	tCondSpecific := parentID + "/task-354"
	tCondNotice := parentID + "/task-438"
	tCondAny := parentID + "/task-450"
	tCondNever := parentID + "/task-526"
	tCron := parentID + "/task-530"
	tListStale := parentID + "/task-531"
	tListParallel := parentID + "/task-532"
	tCmdStillRunning := parentID + "/task-533"
	tWfStillRunning := parentID + "/task-534"

	agyDir := t.TempDir()
	tp := TranscriptPath(agyDir, parentID)
	writeTestTranscript(t, agyDir, parentID,
		// 发起 4 个一次性定时器（指定 sender、600s 通知 sender、any、never）+ 1 个 cron + 1 个供 list 收尾的 timer + 1 个普通命令 + 1 个 workflow
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[`+
			`{"name":"schedule","args":{"DurationSeconds":"300","Prompt":"\"wait 302\"","TimerCondition":"\"`+tCmd+`\""}},`+
			`{"name":"schedule","args":{"DurationSeconds":"300","Prompt":"\"wait 361\"","TimerCondition":"\"`+tCmd2+`\""}},`+
			`{"name":"schedule","args":{"DurationSeconds":"300","Prompt":"\"wait any\"","TimerCondition":"\"any\""}},`+
			`{"name":"schedule","args":{"DurationSeconds":"480","Prompt":"\"watchdog\"","TimerCondition":"\"never\""}},`+
			`{"name":"schedule","args":{"CronExpression":"\"*/5 * * * *\"","Prompt":"\"cron\""}},`+
			`{"name":"schedule","args":{"DurationSeconds":"600","Prompt":"\"stale timer\"","TimerCondition":"\"never\""}},`+
			`{"name":"run_command","args":{"CommandLine":"\"sleep 60\""}},`+
			`{"name":"run_workflow","args":{"Description":"\"audit\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tCondSpecific+`\nTask Description: Timer: 5m"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tCondNotice+`\nTask Description: Timer: 5m"}`,
		`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tCondAny+`\nTask Description: Timer: 5m"}`,
		`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tCondNever+`\nTask Description: Timer: 8m"}`,
		`{"step_index":6,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tCron+`\nTask Description: Cron: */5 * * * *"}`,
		`{"step_index":7,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tListStale+`\nTask Description: Timer: 10m"}`,
		`{"step_index":8,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tCmdStillRunning+`"}`,
		`{"step_index":9,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: `+tWfStillRunning+`"}`,
	)
	// 先扫一次，验证增量 append 时 timerConds 跨 cloneForAppend 不丢
	before := ParentBgCommandEnds(agyDir, parentID, []string{tCondSpecific, tCondNotice, tCondAny, tCondNever, tCron, tListStale, tCmdStillRunning, tWfStillRunning})
	if len(before) != 0 {
		t.Fatalf("启动时不应有已结束任务：%v", before)
	}

	f, err := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	appendLines := []string{
		// content 正文里带 sender=tCondNever 与 foo_sender=tCondNever 不得误触发 tCondNever 结束
		`{"step_index":10,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-21T04:43:31Z sender=` + tCmd + ` foo_sender=` + tCondNever + ` priority=MESSAGE_PRIORITY_HIGH content=log: sender=` + tCondNever + ` Task id \"` + tCmd + `\" finished with result:\nCommand exited with code 0.\n</SYSTEM_MESSAGE>"}`,
		// task-361 600s 仍在运行提醒（不含 finished with result:）-> 提前取消 tCondNotice
		`{"step_index":11,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-21T04:54:07Z sender=` + tCmd2 + ` priority=MESSAGE_PRIORITY_HIGH content=Background command is still running after 600s: sync\n</SYSTEM_MESSAGE>"}`,
		// manage_task(status) 对 cron 返回 DONE（收尾）、对普通命令无退出码 DONE（继续等退出通知）
		`{"step_index":12,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"manage_task","args":{"Action":"\"status\"","TaskId":"\"` + tCron + `\""}},{"name":"manage_task","args":{"Action":"\"status\"","TaskId":"\"` + tCmdStillRunning + `\""}}]}`,
		`{"step_index":13,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: now\nTask: ` + tCron + `\nStatus: DONE\nLog: file:///tmp/cron.log"}`,
		`{"step_index":14,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: now\nTask: ` + tCmdStillRunning + `\nStatus: DONE\nLog: file:///tmp/cmd.log"}`,
		// manage_task(list) 与新起定时器同轮并行：list 仅包含 tCondNever，应收尾旧的 tListStale，但不得误收同轮新起的 tListParallel、普通命令 tCmdStillRunning 与 workflow tWfStillRunning
		`{"step_index":15,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"schedule","args":{"DurationSeconds":"300","Prompt":"\"parallel\"","TimerCondition":"\"never\""}},{"name":"manage_task","args":{"Action":"\"list\""}}]}`,
		`{"step_index":16,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Tool is running as a background task with task id: ` + tListParallel + `\nTask Description: Timer: 5m"}`,
		`{"step_index":17,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: now\nYou have 1 background task(s) currently running:\n[{\"taskId\":\"` + tCondNever + `\",\"toolName\":\"schedule\"}]"}`,
	}
	for _, l := range appendLines {
		if _, err := f.WriteString(l + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	got := ParentBgCommandEnds(agyDir, parentID, []string{
		tCondSpecific, tCondNotice, tCondAny, tCondNever, tCron, tListStale, tListParallel, tCmdStillRunning, tWfStillRunning,
	})
	want := map[string]string{
		tCondSpecific:    "stopped",
		tCondNotice:      "stopped",
		tCondAny:         "stopped",
		tCondNever:       "",
		tCron:            "completed",
		tListStale:       "completed",
		tListParallel:    "",
		tCmdStillRunning: "",
		tWfStillRunning:  "",
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s = %q, want %q (all=%v)", id, got[id], w, got)
		}
	}
}

func TestScheduleHelpersEdgeCases(t *testing.T) {
	t.Run("IsOneShotSchedule_validates_positive_duration", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			args map[string]any
			want bool
		}{
			{"json_number_pos", map[string]any{"DurationSeconds": json.Number("300")}, true},
			{"float_pos", map[string]any{"DurationSeconds": 45.0}, true},
			{"string_pos", map[string]any{"DurationSeconds": "60"}, true},
			{"zero", map[string]any{"DurationSeconds": json.Number("0")}, false},
			{"negative", map[string]any{"DurationSeconds": -5}, false},
			{"empty_string", map[string]any{"DurationSeconds": ""}, false},
			{"bool_false", map[string]any{"DurationSeconds": false}, false},
			{"with_cron", map[string]any{"DurationSeconds": 60, "CronExpression": "*/5 * * * *"}, false},
		} {
			if got := IsOneShotSchedule(tc.args); got != tc.want {
				t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
			}
		}
	})

	t.Run("ParseManageTaskListRunning_fail_closed", func(t *testing.T) {
		if running, ok := ParseManageTaskListRunning("Created At: now\nNo background tasks are currently running."); !ok || len(running) != 0 {
			t.Fatalf("empty list = (%v, %v), want empty/true", running, ok)
		}
		for _, bad := range []string{
			"You have 1 background task(s) currently running:\n[{\"task_id\":\"s/task-1\"}]",
			"You have 1 background task(s) currently running:\n[]",
			"You have 2 background task(s) currently running:\n[{\"taskId\":\"s/task-1\"}]",
			"You have 1 background task(s) currently running:\n[{\"taskId\":\"\"}]",
			"You have -1 background task(s) currently running:\n[]",
		} {
			if running, ok := ParseManageTaskListRunning(bad); ok {
				t.Errorf("malformed list %q should fail-closed, got (%v, true)", bad, running)
			}
		}
	})
}
