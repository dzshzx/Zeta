package agystore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func writeSubagentReg(t *testing.T, agyDir, parentID, childID, typeName, role, state string, stepIdx int) string {
	t.Helper()
	dir := subagentsDirPath(agyDir, parentID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{
		"conversationId": childID,
		"subagentDescriptor": map[string]any{
			"typeName": typeName,
			"role":     role,
		},
		"state":          state,
		"spawnStepIndex": stepIdx,
		"workspaceUris":  []string{"file:///tmp/ws"},
	}
	b, _ := json.Marshal(payload)
	path := filepath.Join(dir, childID+".json")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeAgentMessage(t *testing.T, agyDir, ownerID, filename string, payload map[string]any) string {
	t.Helper()
	dir := messagesDirPath(agyDir, ownerID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(payload)
	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentTreeBoostMessagesAndWhitelist(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "10000000-0000-4000-8000-000000000001"
	coordID := "10000000-0000-4000-8000-000000000002"
	l0ID := "10000000-0000-4000-8000-000000000003"
	impID := "10000000-0000-4000-8000-000000000004"

	writeSubagentReg(t, agyDir, rootID, coordID, "DeepCoder", "Zeta Boost Coordinator", "SUBAGENT_STATE_ALIVE", 2)
	writeSubagentReg(t, agyDir, coordID, l0ID, "DeepCoderWorkerL0", "Layer 0 Coding Worker", "SUBAGENT_STATE_ALIVE", 3)
	writeSubagentReg(t, agyDir, coordID, impID, "DeepCoderImprovementWorker", "Improvement Coding Worker", "SUBAGENT_STATE_ALIVE", 8)

	writeTestTranscript(t, agyDir, l0ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T01:00:05Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-08T01:00:05Z sender=`+coordID+` content=do L0\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T01:02:00Z","model":"gemini-4-neon-high","content":"L0 完成并提交。"}`,
	)
	writeTestTranscript(t, agyDir, impID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T01:03:00Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-08T01:03:00Z sender=`+coordID+` content=review L0\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T01:03:20Z","model":"gemini-4-neon-medium","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\"","toolSummary":"\"Run race tests\""}}]}`,
	)
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T01:00:01Z","content":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-08T01:00:01Z sender=`+rootID+` content=/boost\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T01:03:05Z","model":"gemini-4-neon-high","content":"等待 ImprovementWorker 回报。"}`,
	)

	// 树内合法消息（含跨目录重复 ID 应去重）+ 应过滤噪音（*/task-*、仅 stepPayload 空正文、[swarm] 广播、undelivered/）
	longReport := strings.Repeat("详细审查结论", 120)
	writeAgentMessage(t, agyDir, coordID, "msg-delegate-1.json", map[string]any{
		"id": "msg-delegate-1", "sender": rootID, "recipient": coordID,
		"timestamp": "2026-12-08T01:00:01Z", "content": "**Task**: /boost 落地执行树",
		"renderDetails": map[string]any{"messageTitle": "Message from Parent Agent"},
	})
	writeAgentMessage(t, agyDir, coordID, "msg-report-l0.json", map[string]any{
		"id": "msg-report-l0", "sender": l0ID, "recipient": coordID,
		"timestamp": "2026-12-08T01:02:01Z", "content": longReport,
		"renderDetails": map[string]any{"messageTitle": "Message from Layer 0 Coding Worker (DeepCoderWorkerL0)"},
	})
	writeAgentMessage(t, agyDir, l0ID, "msg-report-l0.json", map[string]any{
		"id": "msg-report-l0", "sender": l0ID, "recipient": coordID,
		"timestamp": "2026-12-08T01:02:01Z", "content": longReport,
	})
	// 噪音：task-*、仅 stepPayload 空正文、[swarm] 广播、undelivered 子目录
	writeAgentMessage(t, agyDir, rootID, "msg-task.json", map[string]any{
		"id": "msg-task", "sender": rootID + "/task-42", "recipient": rootID,
		"timestamp": "2026-12-08T01:01:00Z", "content": "Task id finished",
	})
	writeAgentMessage(t, agyDir, rootID, "msg-step-payload.json", map[string]any{
		"id": "msg-step-payload", "sender": "user", "recipient": rootID,
		"timestamp": "2026-12-08T01:01:10Z", "content": "", "stepPayload": "raw",
	})
	writeAgentMessage(t, agyDir, coordID, "msg-swarm.json", map[string]any{
		"id": "msg-swarm", "sender": "system", "recipient": coordID,
		"timestamp": "2026-12-08T01:01:20Z", "content": "[swarm] new board message #12",
	})
	undelivDir := filepath.Join(messagesDirPath(agyDir, coordID), "undelivered")
	if err := os.MkdirAll(undelivDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(undelivDir, "msg-undeliv.json"), []byte(`{"id":"msg-undeliv","sender":"`+l0ID+`","recipient":"`+coordID+`","content":"ignored"}`), 0o644)
	writeAgentMessage(t, agyDir, coordID, "read.json", map[string]any{"msg-delegate-1": true})

	r := NewAgentTreeReader(nil, func() time.Time { return time.Date(2026, 12, 8, 1, 5, 0, 0, time.UTC) })

	sum := r.ReadSummary(agyDir, rootID)
	if sum == nil || len(sum.Nodes) != 3 || len(sum.Messages) != 0 {
		t.Fatalf("ReadSummary = %+v", sum)
	}
	if sum.ActiveCount != 1 || sum.ActiveLabel != "Improvement Coding Worker" || sum.ActiveAction != "Run race tests" {
		t.Fatalf("ReadSummary active = (%d, %q, %q)", sum.ActiveCount, sum.ActiveLabel, sum.ActiveAction)
	}
	coordNode, _ := sum.NodeByID(coordID)
	l0Node, _ := sum.NodeByID(l0ID)
	impNode, _ := sum.NodeByID(impID)
	if coordNode.Status != sessionproto.AgentNodeWaiting || coordNode.WaitReason != "subagent" {
		t.Fatalf("coord status = %q wait=%q, want waiting/subagent", coordNode.Status, coordNode.WaitReason)
	}
	if l0Node.Status != sessionproto.AgentNodeCompleted || impNode.Status != sessionproto.AgentNodeRunning {
		t.Fatalf("l0=%q imp=%q", l0Node.Status, impNode.Status)
	}

	full := r.Read(agyDir, rootID)
	if full == nil || len(full.Messages) != 2 {
		t.Fatalf("full messages len = %d, want 2: %+v", len(full.Messages), full.Messages)
	}
	if full.Messages[0].ID != "msg-delegate-1" || full.Messages[0].Kind != "delegate" || !full.Messages[0].Read {
		t.Fatalf("msg[0] = %+v", full.Messages[0])
	}
	if full.Messages[1].ID != "msg-report-l0" || full.Messages[1].Kind != "report" || !full.Messages[1].Truncated || full.Messages[1].Read {
		t.Fatalf("msg[1] = %+v", full.Messages[1])
	}

	// 原地覆写 read.json（不改目录 mtime）须检出已读位变化
	readPath := filepath.Join(messagesDirPath(agyDir, coordID), "read.json")
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(readPath, []byte(`{"msg-delegate-1":true,"msg-report-l0":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(readPath, future, future)
	full2 := r.Read(agyDir, rootID)
	if !full2.Messages[1].Read {
		t.Fatalf("read.json 原地覆写未被检出: %+v", full2.Messages[1])
	}

	gotFull, err := r.ReadMessageContent(agyDir, []string{rootID}, coordID, "msg-report-l0")
	if err != nil || gotFull.Content != longReport {
		t.Fatalf("ReadMessageContent err=%v len=%d", err, len(gotFull.Content))
	}
	if _, err := r.ReadMessageContent(agyDir, []string{rootID}, "99999999-0000-4000-8000-000000000099", "msg-report-l0"); err == nil {
		t.Fatal("越权节点应被拒绝")
	} else if en := locales.Said(err, "en"); strings.Contains(en, "目标节点") || en == "" {
		t.Fatalf("英文报错未走 locales: %q", en)
	}
	if _, err := r.ReadMessageContent(agyDir, []string{rootID}, coordID, "../subagents/x"); err == nil {
		t.Fatal("路径穿越应被拒绝")
	}
}

func TestAgentTreeCascadeKillAndMultiRoundReentry(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "20000000-0000-4000-8000-000000000001"
	coordID := "20000000-0000-4000-8000-000000000002"
	l0Round1 := "20000000-0000-4000-8000-000000000003"
	l0Round2 := "20000000-0000-4000-8000-000000000004"

	coordRegPath := writeSubagentReg(t, agyDir, rootID, coordID, "DeepCoder", "Reentry Coord", "SUBAGENT_STATE_ALIVE", 1)
	writeSubagentReg(t, agyDir, coordID, l0Round1, "DeepCoderWorkerL0", "Round 1 Worker", "SUBAGENT_STATE_ALIVE", 2)
	writeSubagentReg(t, agyDir, coordID, l0Round2, "DeepCoderWorkerL0", "Round 2 Worker", "SUBAGENT_STATE_ALIVE", 12)

	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T02:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=round1\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":10,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T02:05:00Z","content":"Round 1 done"}`,
		`{"step_index":11,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T02:10:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=round2\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":13,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T02:10:10Z","content":"Waiting round 2"}`,
	)
	writeTestTranscript(t, agyDir, l0Round1,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T02:00:05Z","content":"<SYSTEM_MESSAGE>\n[Message] content=r1\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T02:04:00Z","content":"Round 1 finished"}`,
	)
	writeTestTranscript(t, agyDir, l0Round2,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T02:10:05Z","content":"<SYSTEM_MESSAGE>\n[Message] content=r2\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T02:10:15Z","tool_calls":[{"name":"read_file","args":{"Path":"\"a.go\""}}]}`,
	)

	r := NewAgentTreeReader(nil, func() time.Time { return time.Date(2026, 12, 8, 2, 11, 0, 0, time.UTC) })
	snap := r.ReadSummary(agyDir, rootID)
	if snap == nil || snap.ActiveCount != 1 {
		t.Fatalf("multi-round active = %+v", snap)
	}

	// 原地覆写 L1 subagents/<coordID>.json 为 KILLED，L2 文件仍保持 ALIVE（模拟异步落盘窗口）
	writeSubagentReg(t, agyDir, rootID, coordID, "DeepCoder", "Reentry Coord", "SUBAGENT_STATE_KILLED", 1)
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(coordRegPath, future, future)

	snapKilled := r.ReadSummary(agyDir, rootID)
	if snapKilled.ActiveCount != 0 {
		t.Fatalf("L1 killed 后不应再有活跃节点: %+v", snapKilled)
	}
	cNode, _ := snapKilled.NodeByID(coordID)
	r1Node, _ := snapKilled.NodeByID(l0Round1)
	r2Node, _ := snapKilled.NodeByID(l0Round2)
	if cNode.Status != sessionproto.AgentNodeKilled || !cNode.Killed {
		t.Fatalf("coord = %+v, want killed", cNode)
	}
	if r1Node.Status != sessionproto.AgentNodeCompleted || !r1Node.Killed {
		t.Fatalf("已完成 L2 随协调者级联清理应保留 completed + Killed=true: %+v", r1Node)
	}
	if r2Node.Status != sessionproto.AgentNodeKilled || !r2Node.Killed {
		t.Fatalf("运行中 L2 在异步落盘窗口应级联推导为 killed: %+v", r2Node)
	}
}

func TestAgentTreeNoticeStopAndMessageErrors(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "30000000-0000-4000-8000-000000000001"
	errChildMeta := "30000000-0000-4000-8000-000000000002"
	errChildRegex := "30000000-0000-4000-8000-000000000003"
	stoppedChild := "30000000-0000-4000-8000-000000000004"

	writeSubagentReg(t, agyDir, rootID, errChildMeta, "research", "Err Meta Worker", "SUBAGENT_STATE_ALIVE", 1)
	writeSubagentReg(t, agyDir, rootID, errChildRegex, "research", "Err Regex Worker", "SUBAGENT_STATE_ALIVE", 2)
	writeSubagentReg(t, agyDir, rootID, stoppedChild, "research", "Stopped Worker", "SUBAGENT_STATE_ALIVE", 3)

	for _, id := range []string{errChildMeta, errChildRegex, stoppedChild} {
		writeTestTranscript(t, agyDir, id,
			`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T03:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=work\n</SYSTEM_MESSAGE>"}`,
		)
	}

	// 1. sourceMetadata.conversationId 报错（429 -> quota）
	writeAgentMessage(t, agyDir, rootID, "err-meta.json", map[string]any{
		"id": "err-meta", "sender": "system", "recipient": rootID,
		"timestamp": "2026-12-08T03:01:00Z",
		"content":   "The subagent Err Meta Worker encountered an error: RESOURCE_EXHAUSTED 429",
		"sourceMetadata": map[string]any{
			"conversationId":     errChildMeta,
			"rootConversationId": rootID,
		},
	})
	// 2. 缺 sourceMetadata，正则回退提取 UUID
	writeAgentMessage(t, agyDir, rootID, "err-regex.json", map[string]any{
		"id": "err-regex", "sender": "system", "recipient": rootID,
		"timestamp": "2026-12-08T03:01:05Z",
		"content":   `The subagent Err Regex Worker (research) with id "` + errChildRegex + `" encountered an error and has stopped: INTERNAL 500`,
	})
	// 3. [Notice] 全量停止通知（不带 sourceMetadata，subagents/*.json 仍为 ALIVE）
	writeAgentMessage(t, agyDir, rootID, "notice-stop.json", map[string]any{
		"id": "notice-stop", "sender": "system", "recipient": rootID,
		"timestamp": "2026-12-08T03:02:00Z",
		"content":   "[Notice] All your subagents and background tasks have been stopped due to user force cancellation.",
	})

	r := NewAgentTreeReader(nil, func() time.Time { return time.Date(2026, 12, 8, 3, 3, 0, 0, time.UTC) })
	snap := r.ReadSummary(agyDir, rootID)
	if snap == nil || snap.ActiveCount != 0 {
		t.Fatalf("snap = %+v", snap)
	}
	n1, _ := snap.NodeByID(errChildMeta)
	n2, _ := snap.NodeByID(errChildRegex)
	n3, _ := snap.NodeByID(stoppedChild)
	if n1.Status != sessionproto.AgentNodeFailed || n1.Failure == nil || n1.Failure.Kind != "quota" {
		t.Fatalf("n1 = %+v, want failed/quota", n1)
	}
	if n2.Status != sessionproto.AgentNodeFailed || n2.Failure == nil || n2.Failure.Kind != "error" {
		t.Fatalf("n2 = %+v, want failed/error", n2)
	}
	if n3.Status != sessionproto.AgentNodeStopped || n3.Killed {
		t.Fatalf("n3 = %+v, want stopped & !killed", n3)
	}
}

func TestAgentTreeLegacyFallbackWithoutSubagentsDir(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "40000000-0000-4000-8000-000000000001"
	childID := "40000000-0000-4000-8000-000000000002"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-08T04:00:00Z","content":"<USER_REQUEST>go</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T04:00:02Z","tool_calls":[{"name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Legacy Researcher\"","Prompt":"\"check\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T04:00:03Z","content":"Created the following subagent:\n{\"conversationId\":\"`+childID+`\"}"}`,
	)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T04:00:04Z","content":"<SYSTEM_MESSAGE>\n[Message] content=check\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T04:00:10Z","model":"gemini-4-flash","content":"done"}`,
	)

	r := NewAgentTreeReader(nil, nil)
	snap := r.ReadSummary(agyDir, rootID)
	if snap == nil || len(snap.Nodes) != 1 {
		t.Fatalf("legacy fallback snap = %+v", snap)
	}
	n := snap.Nodes[0]
	if n.ID != childID || n.Label != "Legacy Researcher" || n.TypeName != "research" || n.Status != sessionproto.AgentNodeCompleted || n.Model != "gemini-4-flash" {
		t.Fatalf("legacy node = %+v", n)
	}
}

func TestAgentTreeDBLocalRowIsolation(t *testing.T) {
	requireSQLite(t)
	agyDir := t.TempDir()
	rootID := "50000000-0000-4000-8000-000000000001"
	childID := "50000000-0000-4000-8000-000000000002"
	otherID := "50000000-0000-4000-8000-000000000099"

	writeSubagentReg(t, agyDir, rootID, childID, "research", "DB Test Worker", "SUBAGENT_STATE_ALIVE", 1)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T05:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=run\n</SYSTEM_MESSAGE>"}`,
	)
	seedBoostDB(t, agyDir,
		`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES ('`+childID+`','','',1,'2026-12-08T05:00:00Z','','CASCADE_RUN_STATUS_IDLE','`+rootID+`',0,0,'');`+
			`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES ('`+otherID+`','other','',1,'2026-12-08T05:00:00Z','','CASCADE_RUN_STATUS_IDLE','',0,0,'');`,
	)

	r := NewAgentTreeReader(nil, func() time.Time { return time.Date(2026, 12, 8, 5, 1, 0, 0, time.UTC) })
	snap1 := r.ReadSummary(agyDir, rootID)
	if snap1 == nil || snap1.ActiveCount != 1 || r.stats().rebuilds != 1 {
		t.Fatalf("snap1=%+v rebuilds=%d", snap1, r.stats().rebuilds)
	}

	seedBoostDB(t, agyDir, `UPDATE conversation_summaries SET step_count=99, title='changed' WHERE conversation_id='`+otherID+`';`)
	_ = r.ReadSummary(agyDir, rootID)
	if r.stats().rebuilds != 1 {
		t.Fatalf("无关会话写 DB 触发了重建: rebuilds=%d, want 1", r.stats().rebuilds)
	}

	seedBoostDB(t, agyDir, `UPDATE conversation_summaries SET killed=1 WHERE conversation_id='`+childID+`';`)
	snap2 := r.ReadSummary(agyDir, rootID)
	if r.stats().rebuilds != 2 {
		t.Fatalf("树内节点 killed=1 未触发重建: rebuilds=%d, want 2", r.stats().rebuilds)
	}
	n, _ := snap2.NodeByID(childID)
	if n.Status != sessionproto.AgentNodeKilled || !n.Killed {
		t.Fatalf("child after DB killed=1 = %+v, want killed", n)
	}
}

func TestSharedCacheConcurrentSwarmAndAgentTree(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "60000000-0000-4000-8000-000000000001"
	workerID := "60000000-0000-4000-8000-000000000002"

	writeSubagentReg(t, agyDir, rootID, workerID, "worker", "Swarm Worker (a)", "SUBAGENT_STATE_ALIVE", 1)
	writeTestTranscript(t, agyDir, workerID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T06:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=hi\n</SYSTEM_MESSAGE>"}`,
	)
	swDir := swarmDirPath(agyDir, rootID)
	if err := os.MkdirAll(swDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(swDir, "swarm.json"), []byte(`{"version":1,"backend":"local","swarm_id":"s1"}`), 0o644)
	_ = os.WriteFile(filepath.Join(swDir, "members.json"), []byte(`{"title":"T","members":{"a":{"conversation_id":"`+workerID+`","role":"worker"}}}`), 0o644)

	cache := NewSharedCache()
	sr := NewSwarmReaderWithCache(cache, nil)
	tr := NewAgentTreeReader(cache, nil)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 20 {
				_ = sr.Read(agyDir, rootID)
			}
		}()
		go func() {
			defer wg.Done()
			for range 20 {
				_ = tr.Read(agyDir, rootID)
			}
		}()
	}
	wg.Wait()
}

func TestIncrementalScanEOFNoNewlineNoDoubleCount(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "70000000-0000-4000-8000-000000000001"
	child1 := "70000000-0000-4000-8000-000000000002"
	child2 := "70000000-0000-4000-8000-000000000003"

	p := TranscriptPath(agyDir, rootID)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	line1 := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T07:00:00Z","tool_calls":[{"id":"c1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"First\""}}]}`
	line2 := `{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T07:00:01Z","content":"Created the following subagent:\n{\"conversationId\":\"` + child1 + `\"}"}`
	// 第一阶段：line2 末尾不带换行符
	if err := os.WriteFile(p, []byte(line1+"\n"+line2), 0o644); err != nil {
		t.Fatal(err)
	}

	cache := NewSharedCache()
	s1 := cache.ReadIncrementalScan(agyDir, rootID)
	if s1 == nil || s1.toolUses != 1 || len(s1.invokedCalls) != 1 || s1.invokedCalls[0].childID != child1 {
		t.Fatalf("s1 = %+v, want toolUses=1 invokedCalls=[%s]", s1, child1)
	}

	// 第二阶段：补上换行符并追加第二轮 invoke_subagent
	line3 := `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T07:00:02Z","tool_calls":[{"id":"c2","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Second\""}}]}`
	line4 := `{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T07:00:03Z","content":"Created the following subagent:\n{\"conversationId\":\"` + child2 + `\"}"}`
	if err := os.WriteFile(p, []byte(line1+"\n"+line2+"\n"+line3+"\n"+line4+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)

	s2 := cache.ReadIncrementalScan(agyDir, rootID)
	if s2 == nil || s2.toolUses != 2 || len(s2.invokedCalls) != 2 {
		t.Fatalf("s2 = %+v, want toolUses=2 invokedCalls=2", s2)
	}
	if s2.invokedCalls[0].childID != child1 || s2.invokedCalls[1].childID != child2 {
		t.Fatalf("invokedCalls = %+v", s2.invokedCalls)
	}
}

func TestAgentTreeStopAllNotSelfAppliedMixedSubagentsAndLargeProbe(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "80000000-0000-4000-8000-000000000001"
	coordID := "80000000-0000-4000-8000-000000000002"
	l2ID := "80000000-0000-4000-8000-000000000003"
	legacyChild := "80000000-0000-4000-8000-000000000004"

	writeSubagentReg(t, agyDir, rootID, coordID, "DeepCoder", "Coord", "SUBAGENT_STATE_ALIVE", 1)
	writeSubagentReg(t, agyDir, coordID, l2ID, "DeepCoderWorkerL0", "L2 Worker", "SUBAGENT_STATE_ALIVE", 2)
	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-08T08:00:00Z","content":"go"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:01Z","tool_calls":[{"id":"tc1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Transcript Only\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T08:00:02Z","content":"Created the following subagent:\n{\"conversationId\":\"`+legacyChild+`\"}"}`,
	)
	// coordID 仍在运行，且收到一条前置 10KB stepPayload 的全停通知（应只停它的子代理 l2ID，不反作用于 coordID 自身）
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T08:00:03Z","content":"<SYSTEM_MESSAGE>\n[Message] content=start\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:05Z","tool_calls":[{"name":"read_file","args":{"Path":"\"x.go\""}}]}`,
	)
	writeTestTranscript(t, agyDir, l2ID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T08:00:04Z","content":"<SYSTEM_MESSAGE>\n[Message] content=work\n</SYSTEM_MESSAGE>"}`,
	)
	writeTestTranscript(t, agyDir, legacyChild,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T08:00:04Z","content":"<SYSTEM_MESSAGE>\n[Message] content=legacy\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:06Z","content":"legacy done"}`,
	)

	// 构造前置字段超过 4KB（~12KB）的全停通知，验证 64KB 探测窗能命中
	bigMsgPath := filepath.Join(messagesDirPath(agyDir, coordID), "stop-all-big.json")
	if err := os.MkdirAll(filepath.Dir(bigMsgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	rawBig := `{"stepPayload":"` + strings.Repeat("A", 12000) + `","id":"stop-all-big","sender":"system","recipient":"` + coordID + `","timestamp":"2026-12-08T08:01:00Z","content":"` + stopAllSubagentsNotice + `"}`
	if err := os.WriteFile(bigMsgPath, []byte(rawBig), 0o644); err != nil {
		t.Fatal(err)
	}

	r := NewAgentTreeReader(nil, func() time.Time { return time.Date(2026, 12, 8, 8, 2, 0, 0, time.UTC) })
	snap := r.ReadSummary(agyDir, rootID)
	if snap == nil {
		t.Fatal("ReadSummary returned nil")
	}
	if _, ok := snap.NodeByID(legacyChild); !ok {
		t.Fatalf("混合 subagents/ 目录时漏掉了 transcript 中的子代理 %s: %+v", legacyChild, snap.Nodes)
	}
	coordNode, _ := snap.NodeByID(coordID)
	l2Node, _ := snap.NodeByID(l2ID)
	if coordNode.Status == sessionproto.AgentNodeStopped {
		t.Fatalf("coordID 不应因自身收到的全停通知反作用于自身: %+v", coordNode)
	}
	if l2Node.Status != sessionproto.AgentNodeStopped {
		t.Fatalf("l2ID 应被父节点 coordID 的大文件全停通知收敛为 stopped: %+v", l2Node)
	}
}

func TestSharedCacheSwarmRosterCacheAndInvalidation(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "60000000-0000-4000-8000-000000000001"
	w1 := "60000000-0000-4000-8000-000000000002"
	w2 := "60000000-0000-4000-8000-000000000003"

	p := swarmMembersPath(agyDir, rootID)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"members":{"w1":{"conversation_id":"`+w1+`","role":"worker"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	c := NewSharedCache()
	r1, ok := c.ReadSwarmRoster(agyDir, rootID)
	if !ok || r1.Members["w1"] == nil || r1.Members["w1"].ConversationID != w1 {
		t.Fatalf("r1 = (%+v, %v)", r1, ok)
	}
	r2, ok := c.ReadSwarmRoster(agyDir, rootID)
	if !ok || r2.Members["w1"] != r1.Members["w1"] {
		t.Fatalf("expected cached roster hit without re-unmarshal")
	}

	if err := os.WriteFile(p, []byte(`{"members":{"w1":{"conversation_id":"`+w1+`","role":"worker"},"w2":{"conversation_id":"`+w2+`","role":"reviewer"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)
	r3, ok := c.ReadSwarmRoster(agyDir, rootID)
	if !ok || len(r3.Members) != 2 || r3.Members["w2"] == nil {
		t.Fatalf("after update r3 = (%+v, %v)", r3, ok)
	}

	NewAgentTreeReader(c, nil).Forget(agyDir, rootID)
	if len(c.smallFiles) != 0 || len(c.rosters) != 0 {
		t.Fatalf("删会话后仍留着队伍文件：%d %d", len(c.smallFiles), len(c.rosters))
	}
}

func TestReadIncrementalScanDetectsInPlaceRewrite(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "61000000-0000-4000-8000-000000000001"
	childA := "61000000-0000-4000-8000-000000000002"
	childB := "61000000-0000-4000-8000-000000000003"
	trPath := TranscriptPath(agyDir, rootID)
	if err := os.MkdirAll(filepath.Dir(trPath), 0o755); err != nil {
		t.Fatal(err)
	}

	makeLines := func(child string, extraTool bool) string {
		l1 := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:00Z","tool_calls":[{"id":"c1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Scout\""}}]}`
		l2 := `{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T08:00:01Z","content":"Created the following subagent:\n{\"conversationId\":\"` + child + `\"}"}`
		if extraTool {
			l3 := `{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:02Z","tool_calls":[{"id":"c2","name":"read_file","args":{}}]}`
			return l1 + "\n" + l2 + "\n" + l3 + "\n"
		}
		return l1 + "\n" + l2 + "\n"
	}

	if err := os.WriteFile(trPath, []byte(makeLines(childA, false)), 0o644); err != nil {
		t.Fatal(err)
	}
	c := NewSharedCache()
	s1 := c.ReadIncrementalScan(agyDir, rootID)
	if s1 == nil || s1.toolUses != 1 || len(s1.invokedCalls) != 1 || s1.invokedCalls[0].childID != childA {
		t.Fatalf("s1 = %+v", s1)
	}

	// 原地重写同 inode 且长度更大（修改首尾内容），必须触发锚点失配并从头重扫
	f, err := os.OpenFile(trPath, os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(makeLines(childB, true)); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(trPath, future, future)

	s2 := c.ReadIncrementalScan(agyDir, rootID)
	if s2 == nil || s2.toolUses != 2 || len(s2.invokedCalls) != 1 || s2.invokedCalls[0].childID != childB {
		t.Fatalf("in-place rewrite should trigger full rescan, got s2 = %+v", s2)
	}
}

func TestReadSummaryReusesValidFullCache(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "62000000-0000-4000-8000-000000000001"
	childID := "62000000-0000-4000-8000-000000000002"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:00Z","tool_calls":[{"id":"c1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Scout\"","Prompt":"\"long prompt payload\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T08:00:01Z","content":"Created the following subagent:\n{\"conversationId\":\"`+childID+`\"}"}`,
	)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:02Z","content":"done"}`,
	)
	msgPath := filepath.Join(messagesDirPath(agyDir, rootID), "m1.json")
	if err := os.MkdirAll(filepath.Dir(msgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(msgPath, []byte(`{"id":"m1","sender":"`+childID+`","recipient":"`+rootID+`","timestamp":"2026-12-08T08:00:03Z","content":"hello from child"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := NewAgentTreeReader(nil, func() time.Time { return time.Date(2026, 12, 8, 8, 1, 0, 0, time.UTC) })
	full := r.Read(agyDir, rootID)
	if full == nil || len(full.Nodes) != 1 || len(full.Messages) != 1 || r.metrics.rebuilds != 1 {
		t.Fatalf("full = %+v rebuilds=%d", full, r.metrics.rebuilds)
	}
	if full.Nodes[0].TypeName != "research" || full.Nodes[0].Role != "Scout" {
		t.Fatalf("lazy rawCallArgs decode mismatch: %+v", full.Nodes[0])
	}
	sum := r.ReadSummary(agyDir, rootID)
	if sum == nil || len(sum.Nodes) != 1 || len(sum.Messages) != 0 || sum.TotalMessages != 0 || r.metrics.rebuilds != 1 {
		t.Fatalf("ReadSummary should reuse full cache without rebuild: sum=%+v rebuilds=%d", sum, r.metrics.rebuilds)
	}
	if f := sessionproto.ClassifyAgentFailure("exhausted your capacity"); f == nil || f.Kind != "quota" {
		t.Fatalf("expected quota classification for capacity error, got %+v", f)
	}
	if f := sessionproto.ClassifyAgentFailure("server overloaded"); f == nil || f.Kind != "quota" {
		t.Fatalf("expected quota classification for overloaded error, got %+v", f)
	}
}

func TestAgentTreeNodeStartedAtFallbackWithoutFirstStepTimestamp(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "63000000-0000-4000-8000-000000000001"
	childID := "63000000-0000-4000-8000-000000000002"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:00Z","tool_calls":[{"id":"c1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Scout\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T08:00:01Z","content":"Created the following subagent:\n{\"conversationId\":\"`+childID+`\"}"}`,
	)
	// 子代理记录缺少 created_at 时，应回退取文件 mtime/UpdatedAt，不留 StartedAt == 0。
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"done"}`,
	)
	snap := NewAgentTreeReader(nil, nil).ReadSummary(agyDir, rootID)
	if snap == nil || len(snap.Nodes) != 1 {
		t.Fatalf("snap = %+v", snap)
	}
	if snap.Nodes[0].StartedAt == 0 || snap.Nodes[0].StartedAt != snap.Nodes[0].UpdatedAt {
		t.Fatalf("缺失 firstStepAt 时应回退 UpdatedAt：started=%d updated=%d", snap.Nodes[0].StartedAt, snap.Nodes[0].UpdatedAt)
	}
}

func TestAgentTreeRetryableAPIErrorAndStepErrorSeparation(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "64000000-0000-4000-8000-000000000001"
	retryChild := "64000000-0000-4000-8000-000000000002"
	genericErrChild := "64000000-0000-4000-8000-000000000003"
	plannerErrChild := "64000000-0000-4000-8000-000000000004"

	writeSubagentReg(t, agyDir, rootID, retryChild, "DeepCoder", "Retry Worker", "SUBAGENT_STATE_ALIVE", 1)
	writeSubagentReg(t, agyDir, rootID, genericErrChild, "research", "Generic Err Worker", "SUBAGENT_STATE_ALIVE", 2)
	writeSubagentReg(t, agyDir, rootID, plannerErrChild, "research", "Planner Err Worker", "SUBAGENT_STATE_ALIVE", 3)

	base := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	clock := base
	setTranscript := func(id string, lines ...string) {
		p := writeTestTranscript(t, agyDir, id, lines...)
		if err := os.Chtimes(p, clock, clock); err != nil {
			t.Fatal(err)
		}
	}

	// 1. retryChild: 真实可自动退避重试的 API error (attempt 1)
	setTranscript(retryChild,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T09:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=work\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T09:00:10Z","error":"API error (attempt 1): transport error (Unavailable, HTTP 503): upstream reset"}`,
	)
	// 2. genericErrChild: GENERIC status="ERROR" 且 error 为空、content 含 429
	setTranscript(genericErrChild,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T09:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=fetch\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T09:00:05Z","tool_calls":[{"id":"g1","name":"run_command","args":{}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"ERROR","created_at":"2026-12-08T09:00:10Z","error":"","content":"Created At: 2026-12-08T09:00:10Z\nEncountered error: HTTP 429 quota exceeded"}`,
	)
	// 3. plannerErrChild: 无 tool_calls 的 PLANNER_RESPONSE status="ERROR"
	setTranscript(plannerErrChild,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T09:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=plan\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"ERROR","created_at":"2026-12-08T09:00:10Z","error":"transient planner failure"}`,
	)

	r := NewAgentTreeReader(nil, func() time.Time { return clock })

	// t0 + 10s（静置窗内）：三个节点都保持 running，plannerErrChild 不误判为 completed，retryChild 不触发告警
	clock = base.Add(10 * time.Second)
	s10 := r.ReadSummary(agyDir, rootID)
	for _, id := range []string{retryChild, genericErrChild, plannerErrChild} {
		n, ok := s10.NodeByID(id)
		if !ok || n.Status != sessionproto.AgentNodeRunning || n.Failure != nil {
			t.Fatalf("t+10s 节点 %s 状态异常: %+v", id, n)
		}
	}
	if s10.AlertCount != 0 {
		t.Fatalf("t+10s 不应产生告警: %+v", s10.Alerts)
	}

	// 追加 attempt 2 并推进至 t0 + 90s（超过 60s 静置窗）：
	// - retryChild 仍为 running 且无告警（可重试报错不触发静置告警也不判失败）
	// - genericErrChild 与 plannerErrChild 仅挂 Failure 用于告警，不触发不可逆 AgentNodeFailed
	setTranscript(retryChild,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T09:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=work\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T09:00:10Z","error":"API error (attempt 1): transport error (Unavailable, HTTP 503): upstream reset"}`,
		`{"step_index":2,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T09:01:00Z","error":"  API error (attempt 2): transport error (Unavailable, HTTP 503): still retrying  "}`,
		`{"step_index":3,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T09:01:10Z","content":"periodic reminder"}`,
	)
	clock = base.Add(90 * time.Second)
	s90 := r.ReadSummary(agyDir, rootID)
	rn, _ := s90.NodeByID(retryChild)
	if rn.Status != sessionproto.AgentNodeRunning || rn.Failure != nil {
		t.Fatalf("attempt 2 + SYSTEM_SDK 后 retryChild 应保持 running 且无告警: %+v", rn)
	}
	gn, _ := s90.NodeByID(genericErrChild)
	if gn.Status != sessionproto.AgentNodeRunning || gn.Failure == nil || gn.Failure.Kind != "quota" {
		t.Fatalf("GENERIC status=ERROR 超时后应保留 running 并从 content 回退归类 quota 告警: %+v", gn)
	}
	pn, _ := s90.NodeByID(plannerErrChild)
	if pn.Status != sessionproto.AgentNodeRunning || pn.Failure == nil || pn.Failure.Kind != "error" {
		t.Fatalf("PLANNER_RESPONSE status=ERROR 超时后应保留 running 并带步骤告警: %+v", pn)
	}
	if prog := r.InspectProgress(agyDir, rootID, genericErrChild); !prog.Running || prog.Stopped != "" {
		t.Fatalf("普通步骤 ERROR 超时不应杀死后台任务: %+v", prog)
	}

	clock = base.Add(150 * time.Second)
	setTranscript(retryChild,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T09:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=work\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T09:00:10Z","error":"API error (attempt 1): transport error (Unavailable, HTTP 503): upstream reset"}`,
		`{"step_index":2,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T09:01:00Z","error":"API error (attempt 2): transport error (Unavailable, HTTP 503): still retrying"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T09:02:00Z","content":"Recovered and completed."}`,
	)
	sDone := r.ReadSummary(agyDir, rootID)
	rnDone, _ := sDone.NodeByID(retryChild)
	if rnDone.Status != sessionproto.AgentNodeCompleted || rnDone.Failure != nil || rnDone.Summary != "Recovered and completed." {
		t.Fatalf("retryChild 恢复完工状态异常: %+v", rnDone)
	}
}

func TestAgentTreeSystemSDKDoesNotMaskLastStepOrTimestamp(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "65000000-0000-4000-8000-000000000001"
	childID := "65000000-0000-4000-8000-000000000002"

	writeSubagentReg(t, agyDir, rootID, childID, "research", "SDK Test Worker", "SUBAGENT_STATE_ALIVE", 1)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T10:00:00Z","content":"<SYSTEM_MESSAGE>\n[Message] content=go\n</SYSTEM_MESSAGE>"}`,
		`{"step_index":1,"source":"MODEL","type":"ERROR_MESSAGE","status":"ERROR","created_at":"2026-12-08T10:00:10Z","error":"fatal model crash"}`,
		`{"step_index":2,"source":"SYSTEM_SDK","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T10:05:00Z","content":"periodic sdk reminder"}`,
	)
	// 父会话在 10:01:00Z 收到报错通知（早于 SYSTEM_SDK 的 10:05:00Z，晚于真实末步 10:00:10Z）
	writeAgentMessage(t, agyDir, rootID, "err-child.json", map[string]any{
		"id": "err-child", "sender": "system", "recipient": rootID,
		"timestamp": "2026-12-08T10:01:00Z",
		"content":   `The subagent SDK Test Worker with id "` + childID + `" encountered an error: fatal model crash`,
	})

	cache := NewSharedCache()
	tr, _ := cache.ReadTranscriptSummary(agyDir, childID)
	if tr == nil || tr.Steps != 3 || tr.LastStepAt != "2026-12-08T10:00:10Z" || tr.Last.Type != "ERROR_MESSAGE" {
		t.Fatalf("SYSTEM_SDK 不应覆盖 LastStepAt 或末步类型，且应计入步数: %+v", tr)
	}

	r := NewAgentTreeReader(cache, func() time.Time { return time.Date(2026, 12, 8, 10, 6, 0, 0, time.UTC) })
	snap := r.ReadSummary(agyDir, rootID)
	n, _ := snap.NodeByID(childID)
	if n.Status != sessionproto.AgentNodeFailed || n.Failure == nil || n.Failure.Text != "fatal model crash" {
		t.Fatalf("SYSTEM_SDK 不应掩盖报错导致误恢复: %+v", n)
	}
	prog, ok := r.ProgressFromSnapshot(agyDir, rootID, childID, snap)
	wantErrAt := time.Date(2026, 12, 8, 10, 1, 0, 0, time.UTC)
	if !ok || prog.Stopped != SubagentFailed || !prog.ErrorAt.Equal(wantErrAt) {
		t.Fatalf("ProgressFromSnapshot 应同步 messages/*.json 报错时间 %v，实际 %+v", wantErrAt, prog)
	}
}

func TestAgentTreeHistoricalNoticeDoesNotStopFreshUndiskedChild(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "66000000-0000-4000-8000-000000000001"
	oldChild := "66000000-0000-4000-8000-000000000002"
	newChild := "66000000-0000-4000-8000-000000000003"

	now := time.Now().UTC()
	noticeAt := now.Add(-5 * time.Minute)
	oldStepAt := now.Add(-6 * time.Minute)

	writeSubagentReg(t, agyDir, rootID, oldChild, "research", "Old Worker", "SUBAGENT_STATE_ALIVE", 1)
	writeTestTranscript(t, agyDir, oldChild,
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+oldStepAt.Format(time.RFC3339)+`","content":"<SYSTEM_MESSAGE>\n[Message] content=old\n</SYSTEM_MESSAGE>"}`,
	)
	writeAgentMessage(t, agyDir, rootID, "notice-old.json", map[string]any{
		"id": "notice-old", "sender": "system", "recipient": rootID,
		"timestamp": noticeAt.Format(time.RFC3339),
		"content":   "[Notice] All your subagents and background tasks have been stopped due to user force cancellation.",
	})

	// 新派发的子代理刚写入 subagents/<newChild>.json（mtime 晚于历史全停通知），transcript 与 DB 行尚未落盘
	regPath := writeSubagentReg(t, agyDir, rootID, newChild, "DeepCoder", "Fresh Worker", "SUBAGENT_STATE_ALIVE", 5)
	regTime := now.Add(-10 * time.Second)
	if err := os.Chtimes(regPath, regTime, regTime); err != nil {
		t.Fatal(err)
	}

	r := NewAgentTreeReader(nil, func() time.Time { return now })
	snap := r.ReadSummary(agyDir, rootID)
	oldNode, _ := snap.NodeByID(oldChild)
	newNode, _ := snap.NodeByID(newChild)
	if oldNode.Status != sessionproto.AgentNodeStopped {
		t.Fatalf("历史节点应保持 stopped: %+v", oldNode)
	}
	if newNode.Status != sessionproto.AgentNodeRunning {
		t.Fatalf("全停通知后新派发未落盘节点不应被误杀为 stopped: %+v", newNode)
	}

	prog, ok := r.ProgressFromSnapshot(agyDir, rootID, oldChild, snap)
	if !ok || prog.Stopped != SubagentStopped {
		t.Fatalf("全停节点应产出 SubagentStopped，实际 %+v", prog)
	}
	found, fOK := r.FindSubagent(agyDir, "", oldChild, []string{rootID})
	if !fOK || !found.Meta.Stopped || found.Meta.Failed || found.Meta.Finished {
		t.Fatalf("FindSubagent 对 SubagentStopped 应置 Meta.Stopped=true: ok=%v meta=%+v", fOK, found.Meta)
	}
}

func TestAgentTreeRecycledBrainAndDBConvergesOnParentReply(t *testing.T) {
	now := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)
	fixedNow := func() time.Time { return now }

	t.Run("缺失brain与DB行但父会话messages已有回报时收敛为completed并带摘要", func(t *testing.T) {
		agyDir := t.TempDir()
		rootID := "70000000-0000-4000-8000-000000000001"
		childID := "70000000-0000-4000-8000-000000000002"
		writeSubagentReg(t, agyDir, rootID, childID, "research", "Ghost Worker", "SUBAGENT_STATE_ALIVE", 1)

		t0 := now.Add(-5 * time.Minute)
		t1 := now.Add(-2 * time.Minute)
		longReply := strings.Repeat("已完成核查并产出结论。", 30)
		wantSummary := fsutil.TruncateRunes(strings.TrimSpace(longReply), sessionproto.AgentNodeSummaryMaxRunes)

		writeAgentMessage(t, agyDir, rootID, "msg-delegate.json", map[string]any{
			"id": "msg-delegate", "sender": rootID, "recipient": childID,
			"timestamp": t0.Format(time.RFC3339), "content": "**Task**: 核查并汇报",
		})
		writeAgentMessage(t, agyDir, rootID, "msg-reply-old.json", map[string]any{
			"id": "msg-reply-old", "sender": childID, "recipient": rootID,
			"timestamp": t0.Add(30 * time.Second).Format(time.RFC3339), "content": "阶段汇报",
		})
		writeAgentMessage(t, agyDir, rootID, "msg-reply-final.json", map[string]any{
			"id": "msg-reply-final", "sender": childID, "recipient": rootID,
			"timestamp": t1.Format(time.RFC3339), "content": longReply,
		})

		sumReader := NewAgentTreeReader(nil, fixedNow)
		sum := sumReader.ReadSummary(agyDir, rootID)
		if sum == nil || sum.ActiveCount != 0 || len(sum.Messages) != 0 {
			t.Fatalf("ReadSummary 应收敛活跃数为 0 且不带消息体: %+v", sum)
		}
		sn, ok := sum.NodeByID(childID)
		if !ok || sn.Status != sessionproto.AgentNodeCompleted || sn.Summary != wantSummary || sn.UpdatedAt != t1.UnixMilli() || sn.StartedAt != t1.UnixMilli() {
			t.Fatalf("ReadSummary 节点状态/摘要/时间异常: ok=%v node=%+v", ok, sn)
		}

		fullReader := NewAgentTreeReader(nil, fixedNow)
		full := fullReader.Read(agyDir, rootID)
		if full == nil || full.ActiveCount != 0 || len(full.Messages) != 3 {
			t.Fatalf("Read 应收敛活跃数为 0 并保留消息流: %+v", full)
		}
		fn, ok := full.NodeByID(childID)
		if !ok || fn.Status != sessionproto.AgentNodeCompleted || fn.Summary != wantSummary || fn.UpdatedAt != t1.UnixMilli() {
			t.Fatalf("Read 节点状态/摘要/时间异常: ok=%v node=%+v", ok, fn)
		}
		proj := full.Summary()
		pn, _ := proj.NodeByID(childID)
		if proj.ActiveCount != 0 || len(proj.Messages) != 0 || pn.Status != sessionproto.AgentNodeCompleted || pn.Summary != wantSummary {
			t.Fatalf("Summary() 投影异常: proj=%+v node=%+v", proj, pn)
		}

		progReader := NewAgentTreeReader(nil, fixedNow)
		prog := progReader.InspectProgress(agyDir, rootID, childID)
		if !prog.Known || prog.Running || prog.Stopped != "" || prog.Summary != wantSummary {
			t.Fatalf("InspectProgress 应判定已完工并带摘要: %+v", prog)
		}
	})

	t.Run("缺失brain与DB行且尚未回报时保持running", func(t *testing.T) {
		agyDir := t.TempDir()
		rootID := "71000000-0000-4000-8000-000000000001"
		childID := "71000000-0000-4000-8000-000000000002"
		writeSubagentReg(t, agyDir, rootID, childID, "research", "Pending Worker", "SUBAGENT_STATE_ALIVE", 1)
		writeAgentMessage(t, agyDir, rootID, "msg-delegate.json", map[string]any{
			"id": "msg-delegate", "sender": rootID, "recipient": childID,
			"timestamp": now.Add(-time.Minute).Format(time.RFC3339), "content": "**Task**: 等待结果",
		})

		r := NewAgentTreeReader(nil, fixedNow)
		sum := r.ReadSummary(agyDir, rootID)
		full := r.Read(agyDir, rootID)
		prog := r.InspectProgress(agyDir, rootID, childID)

		sn, _ := sum.NodeByID(childID)
		fn, _ := full.NodeByID(childID)
		if sum.ActiveCount != 1 || sn.Status != sessionproto.AgentNodeRunning || sn.Summary != "" {
			t.Fatalf("ReadSummary 尚未回报应保持 running: sum=%+v node=%+v", sum, sn)
		}
		if full.ActiveCount != 1 || fn.Status != sessionproto.AgentNodeRunning || fn.Summary != "" {
			t.Fatalf("Read 尚未回报应保持 running: full=%+v node=%+v", full, fn)
		}
		if !prog.Known || !prog.Running || prog.Summary != "" {
			t.Fatalf("InspectProgress 尚未回报应保持 running: %+v", prog)
		}
	})

	t.Run("回报后父会话又发更新消息时回到running并可再次收敛", func(t *testing.T) {
		agyDir := t.TempDir()
		rootID := "72000000-0000-4000-8000-000000000001"
		childID := "72000000-0000-4000-8000-000000000002"
		writeSubagentReg(t, agyDir, rootID, childID, "DeepCoder", "Reentry Ghost", "SUBAGENT_STATE_ALIVE", 1)

		t1 := now.Add(-4 * time.Minute)
		t2 := now.Add(-3 * time.Minute)
		t3 := now.Add(-2 * time.Minute)
		t4 := now.Add(-1 * time.Minute)

		writeAgentMessage(t, agyDir, rootID, "msg-1-reply.json", map[string]any{
			"id": "msg-1-reply", "sender": childID, "recipient": rootID,
			"timestamp": t1.Format(time.RFC3339), "content": "第一轮完成",
		})

		r := NewAgentTreeReader(nil, fixedNow)
		if sum := r.ReadSummary(agyDir, rootID); sum.ActiveCount != 0 {
			t.Fatalf("第一轮回报后应收敛 completed: %+v", sum)
		}

		writeAgentMessage(t, agyDir, rootID, "msg-2-followup.json", map[string]any{
			"id": "msg-2-followup", "sender": rootID, "recipient": childID,
			"timestamp": t2.Format(time.RFC3339), "content": "请继续补充测试",
		})
		bumpDirMtime := func(owner string, ts time.Time) {
			_ = os.Chtimes(messagesDirPath(agyDir, owner), ts, ts)
		}
		bumpDirMtime(rootID, time.Now().Add(2*time.Second))

		sum := r.ReadSummary(agyDir, rootID)
		full := r.Read(agyDir, rootID)
		prog := r.InspectProgress(agyDir, rootID, childID)
		sn, _ := sum.NodeByID(childID)
		fn, _ := full.NodeByID(childID)
		if sum.ActiveCount != 1 || sn.Status != sessionproto.AgentNodeRunning || sn.Summary != "" {
			t.Fatalf("ReadSummary 在父会话追问后应回到 running: sum=%+v node=%+v", sum, sn)
		}
		if full.ActiveCount != 1 || fn.Status != sessionproto.AgentNodeRunning || fn.Summary != "" {
			t.Fatalf("Read 在父会话追问后应回到 running: full=%+v node=%+v", full, fn)
		}
		if !prog.Known || !prog.Running || prog.Summary != "" {
			t.Fatalf("InspectProgress 在父会话追问后应回到 running: %+v", prog)
		}

		writeAgentMessage(t, agyDir, rootID, "msg-3-reply.json", map[string]any{
			"id": "msg-3-reply", "sender": childID, "recipient": rootID,
			"timestamp": t3.Format(time.RFC3339), "content": "第二轮补充完成",
		})
		bumpDirMtime(rootID, time.Now().Add(4*time.Second))

		sum2 := r.ReadSummary(agyDir, rootID)
		sn2, _ := sum2.NodeByID(childID)
		if sum2.ActiveCount != 0 || sn2.Status != sessionproto.AgentNodeCompleted || sn2.Summary != "第二轮补充完成" || sn2.UpdatedAt != t3.UnixMilli() {
			t.Fatalf("第二轮回报后应重新收敛 completed: sum=%+v node=%+v", sum2, sn2)
		}

		writeAgentMessage(t, agyDir, childID, "msg-4-followup.json", map[string]any{
			"id": "msg-4-followup", "sender": rootID, "recipient": childID,
			"timestamp": t4.Format(time.RFC3339), "content": "再查边界条件",
		})
		sum3 := r.ReadSummary(agyDir, rootID)
		full3 := r.Read(agyDir, rootID)
		prog3 := r.InspectProgress(agyDir, rootID, childID)
		sn3, _ := sum3.NodeByID(childID)
		fn3, _ := full3.NodeByID(childID)
		if sum3.ActiveCount != 1 || sn3.Status != sessionproto.AgentNodeRunning || fn3.Status != sessionproto.AgentNodeRunning || !prog3.Running {
			t.Fatalf("子目录收到更新消息后应回到 running: sum=%+v fullNode=%+v prog=%+v", sum3, fn3, prog3)
		}
	})
}

func TestAgentTreeDelegateToGrandchildDoesNotMarkMissingParentCompleted(t *testing.T) {
	requireSQLite(t)
	agyDir := t.TempDir()
	rootID := "73000000-0000-4000-8000-000000000001"
	coordID := "73000000-0000-4000-8000-000000000002"
	l0ID := "73000000-0000-4000-8000-000000000003"
	unknownID := "73000000-0000-4000-8000-000000000099"

	now := time.Date(2026, 12, 10, 13, 10, 0, 0, time.UTC)
	writeSubagentReg(t, agyDir, rootID, coordID, "DeepCoder", "Missing Coord", "SUBAGENT_STATE_ALIVE", 1)
	seedBoostDB(t, agyDir,
		`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES ('`+l0ID+`','','',2,'2026-12-10T13:09:00Z','','CASCADE_RUN_STATUS_IDLE','`+coordID+`',0,0,'');`,
	)
	// coordID 派发给 l0ID 的消息落在 l0ID/messages/（sender == coordID, recipient == l0ID），不是 coordID 给 rootID 的回报
	writeAgentMessage(t, agyDir, l0ID, "msg-delegate-l0.json", map[string]any{
		"id": "msg-delegate-l0", "sender": coordID, "recipient": l0ID,
		"timestamp": now.Add(-time.Minute).Format(time.RFC3339), "content": "**Task**: 子任务",
	})

	r := NewAgentTreeReader(nil, func() time.Time { return now })
	sum := r.ReadSummary(agyDir, rootID)
	coordNode, ok := sum.NodeByID(coordID)
	if !ok || coordNode.Status != sessionproto.AgentNodeRunning || sum.ActiveCount != 1 {
		t.Fatalf("派发给下级子代理的消息不应误判缺失的协调者已完工: sum=%+v coord=%+v", sum, coordNode)
	}
	if prog := r.InspectProgress(agyDir, rootID, unknownID); prog.Known {
		t.Fatalf("不存在的未知节点 InspectProgress 不应返回 Known=true: %+v", prog)
	}

	standaloneChild := "73000000-0000-4000-8000-000000000088"
	writeAgentMessage(t, agyDir, rootID, "msg-standalone-reply.json", map[string]any{
		"id": "msg-standalone-reply", "sender": standaloneChild, "recipient": rootID,
		"timestamp": now.Format(time.RFC3339), "content": "独立回退路径回报摘要",
	})
	if prog := NewAgentTreeReader(nil, func() time.Time { return now }).InspectProgress(agyDir, rootID, standaloneChild); !prog.Known || prog.Running || prog.Summary != "独立回退路径回报摘要" {
		t.Fatalf("standalone InspectProgress 回报收敛异常: %+v", prog)
	}
}

func TestAgentTreeSystemMessagesAndZeroStepDBFallback(t *testing.T) {
	requireSQLite(t)
	now := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	fixedNow := func() time.Time { return now }

	t.Run("系统报错与全停通知不污染promptAt也不误判未知节点Known", func(t *testing.T) {
		agyDir := t.TempDir()
		rootID := "74000000-0000-4000-8000-000000000001"
		doneChild := "74000000-0000-4000-8000-000000000002"
		stoppedChild := "74000000-0000-4000-8000-000000000003"
		unknownID := "74000000-0000-4000-8000-000000000099"
		pinReg := func(id, role string, stepIdx int) {
			p := writeSubagentReg(t, agyDir, rootID, id, "explore", role, "SUBAGENT_STATE_ALIVE", stepIdx)
			preStop := now.Add(-11 * time.Minute)
			if err := os.Chtimes(p, preStop, preStop); err != nil {
				t.Fatal(err)
			}
		}
		pinReg(doneChild, "Done Worker", 1)
		pinReg(stoppedChild, "Stopped Worker", 2)

		t0 := now.Add(-10 * time.Minute)
		t1 := now.Add(-5 * time.Minute)
		t2 := now.Add(-2 * time.Minute)
		// doneChild 在 t1 回报，随后 t2 收到一条无归属报错的系统全停通知（recipient=doneChild，或未指明）
		writeAgentMessage(t, agyDir, rootID, "msg-done-reply.json", map[string]any{
			"id": "msg-done-reply", "sender": doneChild, "recipient": rootID,
			"timestamp": t1.Format(time.RFC3339), "content": "子代理已完成并返回结果",
		})
		writeAgentMessage(t, agyDir, doneChild, "msg-sys-stop.json", map[string]any{
			"id": "msg-sys-stop", "sender": "system", "recipient": doneChild,
			"timestamp": t2.Format(time.RFC3339), "content": stopAllSubagentsNotice,
		})
		// stoppedChild 仍处于运行中（刚派发），root 收到 t0 全停通知，stoppedChild 目录下系统消息在 t2 不应伪造为全停后恢复
		writeAgentMessage(t, agyDir, rootID, "msg-root-stopall.json", map[string]any{
			"id": "msg-root-stopall", "sender": "system", "recipient": rootID,
			"timestamp": t0.Format(time.RFC3339), "content": stopAllSubagentsNotice,
		})
		writeAgentMessage(t, agyDir, stoppedChild, "msg-child-stopall.json", map[string]any{
			"id": "msg-child-stopall", "sender": "system", "recipient": stoppedChild,
			"timestamp": t2.Format(time.RFC3339), "content": stopAllSubagentsNotice,
		})
		writeAgentMessage(t, agyDir, unknownID, "msg-unk-sys.json", map[string]any{
			"id": "msg-unk-sys", "sender": "system", "recipient": unknownID,
			"timestamp": t2.Format(time.RFC3339), "content": stopAllSubagentsNotice,
		})

		r := NewAgentTreeReader(nil, fixedNow)
		snap := r.ReadSummary(agyDir, rootID)
		if snap == nil || snap.ActiveCount != 0 {
			t.Fatalf("系统通知不应把已完成/全停节点变回 running: snap=%+v", snap)
		}
		nDone, _ := snap.NodeByID(doneChild)
		if nDone.Status != sessionproto.AgentNodeCompleted || nDone.Summary != "子代理已完成并返回结果" {
			t.Fatalf("doneChild 应维持 completed: %+v", nDone)
		}
		nStopped, _ := snap.NodeByID(stoppedChild)
		if nStopped.Status != sessionproto.AgentNodeStopped {
			t.Fatalf("stoppedChild 不应被系统消息误判为全停后恢复: %+v", nStopped)
		}
		if prog := r.InspectProgress(agyDir, rootID, unknownID); prog.Known {
			t.Fatalf("仅含系统消息的未知节点 InspectProgress 不应返回 Known=true: %+v", prog)
		}
	})

	t.Run("缺失transcript但DB仅余StepCount为0的空闲行时回退采信messages回报", func(t *testing.T) {
		agyDir := t.TempDir()
		rootID := "75000000-0000-4000-8000-000000000001"
		childID := "75000000-0000-4000-8000-000000000002"
		writeSubagentReg(t, agyDir, rootID, childID, "explore", "ZeroStep DB Child", "SUBAGENT_STATE_ALIVE", 1)
		seedBoostDB(t, agyDir,
			`INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, killed, last_user_input_time) VALUES ('`+childID+`','','',0,'','','CASCADE_RUN_STATUS_IDLE','`+rootID+`',0,0,'');`,
		)
		writeAgentMessage(t, agyDir, rootID, "msg-reply.json", map[string]any{
			"id": "msg-reply", "sender": childID, "recipient": rootID,
			"timestamp": now.Add(-time.Minute).Format(time.RFC3339), "content": "零步空闲行回报结果",
		})
		r := NewAgentTreeReader(nil, fixedNow)
		snap := r.ReadSummary(agyDir, rootID)
		n, ok := snap.NodeByID(childID)
		if !ok || n.Status != sessionproto.AgentNodeCompleted || n.Summary != "零步空闲行回报结果" || snap.ActiveCount != 0 {
			t.Fatalf("StepCount=0 空闲行回退 messages 回报失败: snap=%+v node=%+v", snap, n)
		}
	})
}

func TestAgentTreePropagatesModelAndEffort(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "76000000-0000-4000-8000-000000000001"
	childID := "76000000-0000-4000-8000-000000000002"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:00Z","tool_calls":[{"id":"c1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Scout\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T08:00:01Z","content":"Created the following subagent:\n{\"conversationId\":\"`+childID+`\"}"}`,
	)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:02Z","model":"gemini-4-neon","effort":"xhigh","content":"done"}`,
	)

	r := NewAgentTreeReader(nil, nil)
	snap := r.ReadSummary(agyDir, rootID)
	if snap == nil || len(snap.Nodes) != 1 {
		t.Fatalf("snap = %+v", snap)
	}
	if n := snap.Nodes[0]; n.Model != "gemini-4-neon" || n.Effort != "xhigh" {
		t.Fatalf("节点模型与思考强度未透传：model=%q effort=%q", n.Model, n.Effort)
	}
	st := snap.State()
	if st == nil || len(st.Roots) != 1 || st.Roots[0].Model != "gemini-4-neon" || st.Roots[0].Effort != "xhigh" {
		t.Fatalf("根节点摘要未透传模型与思考强度：%+v", st)
	}
	found, ok := r.FindSubagent(agyDir, childID, childID, []string{rootID})
	if !ok || found.Meta.Model != "gemini-4-neon" || found.Meta.Effort != "xhigh" {
		t.Fatalf("FindSubagent Meta 未透传模型与思考强度：ok=%v meta=%+v", ok, found.Meta)
	}

	// 末尾内部 worker 步骤的 effort 不得串到前一步真实模型上。
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:02Z","model":"gemini-4-neon","effort":"xhigh","content":"plan"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:03Z","model":"gemini-flash-worker-agy","effort":"low","content":"done"}`,
	)
	r2 := NewAgentTreeReader(nil, nil)
	snap2 := r2.ReadSummary(agyDir, rootID)
	if snap2 == nil || len(snap2.Nodes) != 1 || snap2.Nodes[0].Model != "gemini-4-neon" || snap2.Nodes[0].Effort != "xhigh" {
		t.Fatalf("内部 worker 步骤的 effort 不应覆盖真实模型思考强度：%+v", snap2)
	}
}

func TestAgentTreeSnapshotPopulatesNodeTokens(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "77000000-0000-4000-8000-000000000001"
	childID := "77000000-0000-4000-8000-000000000002"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:00Z","tool_calls":[{"id":"c1","name":"invoke_subagent","args":{"TypeName":"\"research\"","Role":"\"Token Worker\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T08:00:01Z","content":"Created the following subagent:\n{\"conversationId\":\"`+childID+`\"}"}`,
	)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:02Z","model":"gemini-4-neon","input_tokens":1700,"output_tokens":300,"cache_read_tokens":500,"content":"step 1"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T08:00:03Z","model":"gemini-4-neon","input_tokens":800,"output_tokens":200,"content":"done"}`,
	)

	r := NewAgentTreeReader(nil, nil)
	snap := r.ReadSummary(agyDir, rootID)
	if snap == nil || len(snap.Nodes) != 1 {
		t.Fatalf("snap = %+v", snap)
	}
	if got := snap.Nodes[0].Tokens; got != 3500 {
		t.Fatalf("node.Tokens = %d, want 3500", got)
	}
}
