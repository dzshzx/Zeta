package codexstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func mustCodexJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeRollout(t *testing.T, codexDir, day, sid string, lines []string) string {
	t.Helper()
	p := filepath.Join(codexDir, "sessions", "2026", "12", day, "rollout-2026-12-"+day+"T10-00-00-"+sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAgentTreeMultiLevelSendInputStatusAndReadContent(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)

	rootID := "019c0000-0000-7000-8000-000000000001"
	l1ID := "019c0000-0000-7000-8000-000000000002"
	l2RunID := "019c0000-0000-7000-8000-000000000003"
	l2DoneID := "019c0000-0000-7000-8000-000000000004"
	l2FailID := "019c0000-0000-7000-8000-000000000005"
	l2StopID := "019c0000-0000-7000-8000-000000000006"

	longSpawnPrompt := strings.Repeat("深入拆分 Codex 多层执行树并核对。", 40)
	longSendRoot := strings.Repeat("主会话通过 send_input 追加指令。", 40)
	longSendL1 := strings.Repeat("L1 通过 sendInput 给 L2 追加细节。", 40)
	longReport := strings.Repeat("L2 压缩归档节点的详细汇报内容。", 40)

	// Root：spawn_agent 派发 L1 + send_input 给 L1
	writeRollout(t, codexDir, "08", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:00Z","type":"session_meta","payload":{"id":"` + rootID + `","cwd":"/repo"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"call_l1","name":"spawn_agent","arguments":` + mustCodexJSON(t, map[string]any{"agent_type": "coordinator", "nickname": "Coord-1", "prompt": longSpawnPrompt}) + `}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T01:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_l1","output":"{\"agent_id\":\"` + l1ID + `\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T01:00:10Z","type":"response_item","payload":{"type":"function_call","call_id":"call_send_l1","name":"send_input","arguments":` + mustCodexJSON(t, map[string]any{"id": l1ID, "message": longSendRoot}) + `}}`,
		`{"ordinal":5,"timestamp":"2026-12-08T01:00:11Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_send_l1","output":"ok"}}`,
	})

	// L1：spawnAgent / spawn_agent 派生 4 个 L2，并用 sendInput 给 L2Done 发消息，当前正在等待子代理
	writeRollout(t, codexDir, "08", l1ID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:02Z","type":"session_meta","payload":{"id":"` + l1ID + `","cwd":"/repo","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + rootID + `","agent_nickname":"Coord-1","agent_role":"coordinator"}}}}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:02Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T01:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"call_l2_run","name":"spawnAgent","arguments":"{\"agent_type\":\"worker\",\"nickname\":\"L2-Run\",\"prompt\":\"run tests\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T01:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_l2_run","output":"{\"agent_id\":\"` + l2RunID + `\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-08T01:00:04Z","type":"response_item","payload":{"type":"function_call","call_id":"call_l2_done","name":"spawn_agent","arguments":"{\"agent_type\":\"reviewer\",\"nickname\":\"L2-Done\",\"prompt\":\"review code\"}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-08T01:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_l2_done","output":"{\"agent_id\":\"` + l2DoneID + `\"}"}}`,
		`{"ordinal":7,"timestamp":"2026-12-08T01:00:05Z","type":"response_item","payload":{"type":"function_call","call_id":"call_l2_fail","name":"spawn_agent","arguments":"{\"agent_type\":\"worker\",\"nickname\":\"L2-Fail\",\"prompt\":\"check quota\"}"}}`,
		`{"ordinal":8,"timestamp":"2026-12-08T01:00:06Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_l2_fail","output":"{\"agent_id\":\"` + l2FailID + `\"}"}}`,
		`{"ordinal":9,"timestamp":"2026-12-08T01:00:06Z","type":"response_item","payload":{"type":"function_call","call_id":"call_l2_stop","name":"spawn_agent","arguments":"{\"agent_type\":\"worker\",\"nickname\":\"L2-Stop\",\"prompt\":\"cancelled\"}"}}`,
		`{"ordinal":10,"timestamp":"2026-12-08T01:00:07Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_l2_stop","output":"{\"agent_id\":\"` + l2StopID + `\"}"}}`,
		`{"ordinal":11,"timestamp":"2026-12-08T01:00:12Z","type":"response_item","payload":{"type":"function_call","call_id":"call_send_l2","name":"sendInput","arguments":` + mustCodexJSON(t, map[string]any{"target": "L2-Done", "input": longSendL1}) + `}}`,
		`{"ordinal":12,"timestamp":"2026-12-08T01:00:13Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call_send_l2","output":"ok"}}`,
		`{"ordinal":13,"timestamp":"2026-12-08T01:00:14Z","type":"response_item","payload":{"type":"function_call","call_id":"call_wait","name":"wait_agent","arguments":"{}"}}`,
	})

	writeRollout(t, codexDir, "08", l2RunID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:04Z","type":"turn_context","payload":{"model":"gpt-5.3-codex"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:05Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"exec1","name":"exec_command","input":{"cmd":"go test ./helper/..."}}}`,
	})

	// L2-Done：压缩 .jsonl.zst，已完成且带超长回复
	l2DonePath := filepath.Join(codexDir, "sessions", "2026", "12", "08", "rollout-2026-12-08T10-00-04-"+l2DoneID+".jsonl.zst")
	writeZst(t, l2DonePath, strings.Join([]string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:05Z","type":"turn_context","payload":{"model":"gpt-5.2-codex"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:08Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":` + mustCodexJSON(t, longReport) + `}]}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T01:00:09Z","type":"event_msg","payload":{"type":"task_complete"}}`,
	}, "\n")+"\n")

	writeRollout(t, codexDir, "08", l2FailID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:06Z","type":"turn_context","payload":{"model":"gpt-5.3-codex"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:07Z","type":"event_msg","payload":{"type":"error","message":"429 rate limit exceeded"}}`,
	})

	writeRollout(t, codexDir, "08", l2StopID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:07Z","type":"turn_context","payload":{"model":"gpt-5.3-codex"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:08Z","type":"event_msg","payload":{"type":"turn_aborted"}}`,
	})

	r := NewAgentTreeReader()
	assertCodexMultiLevelSummary(t, r.ReadSummary(codexDir, rootID), rootID, l1ID, l2RunID, l2DoneID, l2FailID, l2StopID)
	assertCodexMultiLevelMessages(t, r, codexDir, rootID, l1ID, l2DoneID, longSpawnPrompt, longSendRoot, longSendL1, longReport)
	assertCodexNestedFindSubagent(t, r, codexDir, rootID, l2DoneID, l2FailID, l2DonePath)
}

func assertCodexMultiLevelSummary(t *testing.T, sum *sessionproto.AgentTreeSnapshot, rootID, l1ID, l2RunID, l2DoneID, l2FailID, l2StopID string) {
	t.Helper()
	if sum == nil || len(sum.Nodes) != 5 || len(sum.Messages) != 0 {
		t.Fatalf("ReadSummary = %+v", sum)
	}
	if sum.ActiveCount != 1 || sum.ActiveLabel != "L2-Run" || sum.ActiveAction != "go test ./helper/..." {
		t.Fatalf("Active = (%d, %q, %q)", sum.ActiveCount, sum.ActiveLabel, sum.ActiveAction)
	}
	if sum.AlertCount != 1 || len(sum.Alerts) != 1 || sum.Alerts[0].Kind != "quota" || sum.Alerts[0].NodeID != l2FailID {
		t.Fatalf("Alerts = %+v", sum.Alerts)
	}

	nL1, _ := sum.NodeByID(l1ID)
	nRun, _ := sum.NodeByID(l2RunID)
	nDone, _ := sum.NodeByID(l2DoneID)
	nFail, _ := sum.NodeByID(l2FailID)
	nStop, _ := sum.NodeByID(l2StopID)

	if nL1.ParentID != rootID || nL1.Depth != 1 || nL1.Status != sessionproto.AgentNodeWaiting || nL1.WaitReason != "subagent" {
		t.Fatalf("L1 = %+v", nL1)
	}
	if nRun.ParentID != l1ID || nRun.Depth != 2 || nRun.Status != sessionproto.AgentNodeRunning || nRun.ToolUses != 1 || nRun.ActivityKind != "tool" {
		t.Fatalf("L2-Run = %+v", nRun)
	}
	if nDone.ParentID != l1ID || nDone.Depth != 2 || nDone.Status != sessionproto.AgentNodeCompleted || nDone.Steps != 1 {
		t.Fatalf("L2-Done = %+v", nDone)
	}
	if nFail.Status != sessionproto.AgentNodeFailed || nFail.Failure == nil || nFail.Failure.Kind != "quota" {
		t.Fatalf("L2-Fail = %+v", nFail)
	}
	if nStop.Status != sessionproto.AgentNodeStopped {
		t.Fatalf("L2-Stop = %+v", nStop)
	}
}

func assertCodexMultiLevelMessages(
	t *testing.T,
	r *AgentTreeReader,
	codexDir, rootID, l1ID, l2DoneID string,
	longSpawnPrompt, longSendRoot, longSendL1, longReport string,
) {
	t.Helper()
	full := r.Read(codexDir, rootID)
	if full == nil {
		t.Fatal("Read returned nil")
	}
	byID := map[string]sessionproto.AgentTreeMessage{}
	for _, m := range full.Messages {
		byID[m.ID] = m
	}
	if m, ok := byID["spawn-call_l1"]; !ok || m.Kind != "delegate" || !m.Truncated || m.NodeID != rootID || m.ToID != l1ID {
		t.Fatalf("spawn msg = %+v, ok=%v", m, ok)
	}
	if m, ok := byID["send-call_send_l1"]; !ok || m.Kind != "delegate" || !m.Truncated || m.NodeID != rootID || m.ToID != l1ID {
		t.Fatalf("send_input root->L1 = %+v, ok=%v", m, ok)
	}
	if m, ok := byID["send-call_send_l2"]; !ok || m.Kind != "delegate" || !m.Truncated || m.NodeID != l1ID || m.ToID != l2DoneID {
		t.Fatalf("sendInput L1->L2 = %+v, ok=%v", m, ok)
	}
	if m, ok := byID["report-"+l2DoneID]; !ok || m.Kind != "report" || !m.Truncated || m.NodeID != l2DoneID || m.ToID != l1ID {
		t.Fatalf("report L2-Done = %+v, ok=%v", m, ok)
	}

	for _, tc := range []struct {
		nodeID string
		msgID  string
		want   string
	}{
		{rootID, "spawn-call_l1", longSpawnPrompt},
		{rootID, "send-call_send_l1", longSendRoot},
		{l1ID, "send-call_send_l2", longSendL1},
		{l2DoneID, "report-" + l2DoneID, longReport},
	} {
		got, err := r.ReadMessageContent(codexDir, []string{rootID}, tc.nodeID, tc.msgID)
		if err != nil || got.Content != tc.want {
			t.Fatalf("ReadMessageContent(%s, %s) err=%v contentLen=%d wantLen=%d", tc.nodeID, tc.msgID, err, len(got.Content), len(tc.want))
		}
	}
	if _, err := r.ReadMessageContent(codexDir, []string{rootID}, "019c9999-0000-7000-8000-000000000099", "report-x"); err == nil {
		t.Fatal("越权节点应被拒绝")
	} else if en := locales.Said(err, "en"); strings.Contains(en, "目标节点") || en == "" {
		t.Fatalf("英文报错未走 locales: %q", en)
	}
	if _, err := r.ReadMessageContent(codexDir, []string{rootID}, rootID, "../bad"); err == nil {
		t.Fatal("路径穿越应被拒绝")
	}
}

func assertCodexNestedFindSubagent(t *testing.T, r *AgentTreeReader, codexDir, rootID, l2DoneID, l2FailID, l2DonePath string) {
	t.Helper()
	fByCall, ok := r.FindSubagent(codexDir, "call_l2_done", "", []string{rootID})
	if !ok || fByCall.Path != l2DonePath || fByCall.Meta.AgentID != l2DoneID || fByCall.Meta.AgentType != "reviewer" || !fByCall.Meta.Finished {
		t.Fatalf("FindSubagent(callID) = (%+v, %v)", fByCall, ok)
	}
	fByUUID, ok := r.FindSubagent(codexDir, l2DoneID, "", []string{rootID})
	if !ok || fByUUID.Path != l2DonePath || fByUUID.Meta.AgentID != l2DoneID || fByUUID.Meta.Description != "L2-Done" {
		t.Fatalf("FindSubagent(UUID) = (%+v, %v)", fByUUID, ok)
	}
	fFail, ok := r.FindSubagent(codexDir, l2FailID, l2FailID, []string{rootID})
	if !ok || !fFail.Meta.Failed || fFail.Meta.Finished {
		t.Fatalf("FindSubagent(failed) = (%+v, %v)", fFail, ok)
	}
}

func TestAgentTreeStatCacheIncrementalAndRace(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)
	rootID := "019c1111-0000-7000-8000-000000000001"
	childID := "019c1111-0000-7000-8000-000000000002"

	writeRollout(t, codexDir, "08", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T02:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"nickname\":\"W1\",\"prompt\":\"do work\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T02:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + childID + `\"}"}}`,
	})
	childPath := writeRollout(t, codexDir, "08", childID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T02:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T02:00:02Z","type":"event_msg","payload":{"type":"task_started"}}`,
	})

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(codexDir, rootID)
	if s1 == nil || s1.ActiveCount != 1 || r.rebuilds != 1 {
		t.Fatalf("s1 = %+v rebuilds=%d", s1, r.rebuilds)
	}
	_ = r.ReadSummary(codexDir, rootID)
	if r.rebuilds != 1 {
		t.Fatalf("expected cache hit, rebuilds=%d", r.rebuilds)
	}

	f, err := os.OpenFile(childPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"ordinal":3,"timestamp":"2026-12-08T02:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"已完成全部任务"}]}}` + "\n" +
		`{"ordinal":4,"timestamp":"2026-12-08T02:00:06Z","type":"event_msg","payload":{"type":"task_complete"}}` + "\n")
	_ = f.Close()
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(childPath, future, future)

	s2 := r.ReadSummary(codexDir, rootID)
	if s2 == nil || s2.ActiveCount != 0 || s2.Nodes[0].Status != sessionproto.AgentNodeCompleted || s2.Nodes[0].Summary != "已完成全部任务" {
		t.Fatalf("s2 = %+v", s2)
	}

	var wg sync.WaitGroup
	for range 6 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 15 {
				_ = r.Read(codexDir, rootID)
			}
		}()
		go func() {
			defer wg.Done()
			for range 15 {
				_, _ = r.FindSubagent(codexDir, "c1", "", []string{rootID})
			}
		}()
	}
	wg.Wait()
}

func TestAgentTreeEOFNoNewlineNoDoubleCount(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)
	rootID := "019c2222-0000-7000-8000-000000000001"
	childID := "019c2222-0000-7000-8000-000000000002"

	writeRollout(t, codexDir, "08", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T03:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"nickname\":\"W1\",\"prompt\":\"work\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T03:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + childID + `\"}"}}`,
	})
	childPath := filepath.Join(codexDir, "sessions", "2026", "12", "08", "rollout-2026-12-08T10-00-01-"+childID+".jsonl")
	l1 := `{"ordinal":1,"timestamp":"2026-12-08T03:00:02Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"e1","name":"exec_command","input":{"cmd":"ls"}}}`
	if err := os.WriteFile(childPath, []byte(l1), 0o644); err != nil {
		t.Fatal(err)
	}

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(codexDir, rootID)
	if s1 == nil || len(s1.Nodes) != 1 || s1.Nodes[0].ToolUses != 1 {
		t.Fatalf("s1 = %+v, want toolUses=1", s1)
	}

	l2 := `{"ordinal":2,"timestamp":"2026-12-08T03:00:03Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"e2","name":"exec_command","input":{"cmd":"pwd"}}}`
	if err := os.WriteFile(childPath, []byte(l1+"\n"+l2+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(childPath, future, future)

	s2 := r.ReadSummary(codexDir, rootID)
	if s2 == nil || s2.Nodes[0].ToolUses != 2 {
		t.Fatalf("s2 toolUses=%d, want 2", s2.Nodes[0].ToolUses)
	}
}

func TestAgentTreeParentAbortAndNextTurnConvergeToStopped(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)
	rootID := "019c3333-0000-7000-8000-000000000001"
	runID := "019c3333-0000-7000-8000-000000000002"
	doneID := "019c3333-0000-7000-8000-000000000003"

	rootLines := []string{
		`{"ordinal":1,"timestamp":"2026-12-08T04:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"start"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T04:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"nickname\":\"Stuck\",\"prompt\":\"work\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T04:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + runID + `\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T04:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"spawn_agent","arguments":"{\"nickname\":\"Done\",\"prompt\":\"work\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-08T04:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c2","output":"{\"agent_id\":\"` + doneID + `\"}"}}`,
	}
	rootPath := writeRollout(t, codexDir, "08", rootID, rootLines)
	writeRollout(t, codexDir, "08", runID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T04:00:05Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"e1","name":"exec_command","input":{"cmd":"sleep 99"}}}`})
	writeRollout(t, codexDir, "08", doneID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T04:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T04:00:06Z","type":"event_msg","payload":{"type":"task_complete"}}`,
	})

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(codexDir, rootID)
	if s1 == nil || s1.ActiveCount != 1 {
		t.Fatalf("初始应有 1 个 running: %+v", s1)
	}

	// 父会话出现 turn_aborted -> 未完成子代理收敛为 stopped，已完成子代理保持 completed
	f, err := os.OpenFile(rootPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"ordinal":6,"timestamp":"2026-12-08T04:01:00Z","type":"event_msg","payload":{"type":"turn_aborted"}}` + "\n")
	_ = f.Close()
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(rootPath, future, future)

	s2 := r.ReadSummary(codexDir, rootID)
	if s2 == nil || s2.ActiveCount != 0 {
		t.Fatalf("turn_aborted 后应收敛: %+v", s2)
	}
	nRun, _ := s2.NodeByID(runID)
	nDone, _ := s2.NodeByID(doneID)
	if nRun.Status != sessionproto.AgentNodeStopped || nDone.Status != sessionproto.AgentNodeCompleted {
		t.Fatalf("after abort: run=%+v done=%+v", nRun, nDone)
	}

	f2, err := os.OpenFile(rootPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f2.WriteString(`{"ordinal":7,"timestamp":"2026-12-08T04:02:00Z","type":"event_msg","payload":{"type":"user_message","message":"next turn"}}` + "\n")
	_ = f2.Close()
	future2 := time.Now().Add(4 * time.Second)
	_ = os.Chtimes(rootPath, future2, future2)

	s3 := r.ReadSummary(codexDir, rootID)
	nRun3, _ := s3.NodeByID(runID)
	if s3.ActiveCount != 0 || nRun3.Status != sessionproto.AgentNodeStopped {
		t.Fatalf("after next user turn: active=%d run=%+v", s3.ActiveCount, nRun3)
	}
}

func TestAgentTreeMissingIDsDirStatCacheAndBatchLookup(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)
	rootID := "019c4444-0000-7000-8000-000000000001"
	miss1 := "019c4444-0000-7000-8000-000000000002"
	miss2 := "019c4444-0000-7000-8000-000000000003"
	unrelated := "019c4444-0000-7000-8000-000000000099"

	writeRollout(t, codexDir, "08", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T05:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"nickname\":\"M1\",\"prompt\":\"p1\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T05:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + miss1 + `\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T05:00:02Z","type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"spawn_agent","arguments":"{\"nickname\":\"M2\",\"prompt\":\"p2\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T05:00:03Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c2","output":"{\"agent_id\":\"` + miss2 + `\"}"}}`,
	})

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(codexDir, rootID)
	if s1 == nil || len(s1.Nodes) != 2 || r.rebuilds != 1 {
		t.Fatalf("s1 = %+v rebuilds=%d", s1, r.rebuilds)
	}
	_ = r.ReadSummary(codexDir, rootID)
	if r.rebuilds != 1 {
		t.Fatalf("expected dir-stat cache hit, rebuilds=%d", r.rebuilds)
	}

	// 同目录写入无关会话：目录变化触发一次批量探测，仍未命中 missingIDs 时继续复用快照并刷新目录 stat
	dayDir := filepath.Join(codexDir, "sessions", "2026", "12", "08")
	writeRollout(t, codexDir, "08", unrelated, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T05:00:04Z","type":"session_meta","payload":{"id":"` + unrelated + `"}}`,
	})
	future1 := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(dayDir, future1, future1)
	s2 := r.ReadSummary(codexDir, rootID)
	if s2 != s1 || r.rebuilds != 1 {
		t.Fatalf("unrelated file should not rebuild tree: same=%v rebuilds=%d", s2 == s1, r.rebuilds)
	}

	writeRollout(t, codexDir, "08", miss1, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T05:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"m1 done"}]}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T05:00:06Z","type":"event_msg","payload":{"type":"task_complete"}}`,
	})
	future2 := time.Now().Add(4 * time.Second)
	_ = os.Chtimes(dayDir, future2, future2)
	s3 := r.ReadSummary(codexDir, rootID)
	n1, _ := s3.NodeByID(miss1)
	if r.rebuilds != 2 || n1.Status != sessionproto.AgentNodeCompleted || n1.Summary != "m1 done" {
		t.Fatalf("after missing child created: rebuilds=%d n1=%+v", r.rebuilds, n1)
	}

	r2 := NewAgentTreeReader()
	full := r2.Read(codexDir, rootID)
	if full == nil || len(full.Messages) == 0 || r2.rebuilds != 1 {
		t.Fatalf("full = %+v rebuilds=%d", full, r2.rebuilds)
	}
	sum := r2.ReadSummary(codexDir, rootID)
	if sum == nil || len(sum.Nodes) != len(full.Nodes) || len(sum.Messages) != 0 || sum.TotalMessages != 0 || r2.rebuilds != 1 {
		t.Fatalf("ReadSummary should reuse full cache without rebuild: sum=%+v rebuilds=%d", sum, r2.rebuilds)
	}
}

func TestAgentTreeWillRetryMidAssistantToolsAndPostCompleteEvents(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)
	rootID := "019c5555-0000-7000-8000-000000000001"
	retryDoneID := "019c5555-0000-7000-8000-000000000002"
	midToolRunID := "019c5555-0000-7000-8000-000000000003"
	closedMidID := "019c5555-0000-7000-8000-000000000004"
	turnFailedID := "019c5555-0000-7000-8000-000000000005"

	writeRollout(t, codexDir, "08", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T06:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"nickname\":\"RetryDone\",\"prompt\":\"p1\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T06:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + retryDoneID + `\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T06:00:02Z","type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"spawn_agent","arguments":"{\"nickname\":\"MidTool\",\"prompt\":\"p2\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T06:00:03Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c2","output":"{\"agent_id\":\"` + midToolRunID + `\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-08T06:00:04Z","type":"response_item","payload":{"type":"function_call","call_id":"c3","name":"spawn_agent","arguments":"{\"nickname\":\"ClosedMid\",\"prompt\":\"p3\"}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-08T06:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c3","output":"{\"agent_id\":\"` + closedMidID + `\"}"}}`,
		`{"ordinal":7,"timestamp":"2026-12-08T06:00:06Z","type":"response_item","payload":{"type":"function_call","call_id":"c4","name":"spawn_agent","arguments":"{\"nickname\":\"TurnFailed\",\"prompt\":\"p4\"}"}}`,
		`{"ordinal":8,"timestamp":"2026-12-08T06:00:07Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c4","output":"{\"agent_id\":\"` + turnFailedID + `\"}"}}`,
		`{"ordinal":9,"timestamp":"2026-12-08T06:00:20Z","type":"response_item","payload":{"type":"function_call","call_id":"c_close","name":"close_agent","arguments":"{\"target\":\"` + closedMidID + `\"}"}}`,
	})

	// 1. will_retry:true 不判失败，task_complete 后追加 thread_settings_applied 仍保持 completed
	writeRollout(t, codexDir, "08", retryDoneID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T06:00:01Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T06:00:02Z","type":"event_msg","payload":{"type":"error","will_retry":true,"message":"429 retrying"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T06:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"重试后完成"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T06:00:06Z","type":"event_msg","payload":{"type":"task_complete"}}`,
		`{"ordinal":5,"timestamp":"2026-12-08T06:00:07Z","type":"event_msg","payload":{"type":"thread_settings_applied"}}`,
	})

	writeRollout(t, codexDir, "08", midToolRunID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T06:00:03Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"先查资料"}]}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T06:00:04Z","type":"response_item","payload":{"type":"web_search_call","call_id":"ws1","query":"zeta"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T06:00:05Z","type":"response_item","payload":{"type":"function_call","call_id":"fc1","name":"exec_command","arguments":"{\"cmd\":\"ls\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T06:00:06Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"正在等待命令结果"}]}}`,
	})

	writeRollout(t, codexDir, "08", closedMidID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T06:00:05Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T06:00:08Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"中间进展说明"}]}}`,
	})

	writeRollout(t, codexDir, "08", turnFailedID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T06:00:07Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T06:00:09Z","type":"event_msg","payload":{"type":"turn_failed","reason":"upstream crashed"}}`,
	})

	r := NewAgentTreeReader()
	snap := r.ReadSummary(codexDir, rootID)
	if snap == nil {
		t.Fatal("ReadSummary returned nil")
	}
	assertStatus := func(id, want string) {
		t.Helper()
		n, ok := snap.NodeByID(id)
		if !ok || n.Status != want {
			t.Fatalf("node %s = %+v (ok=%v), want %q", id, n, ok, want)
		}
	}
	assertStatus(retryDoneID, sessionproto.AgentNodeCompleted)
	assertStatus(midToolRunID, sessionproto.AgentNodeRunning)
	assertStatus(closedMidID, sessionproto.AgentNodeStopped)
	assertStatus(turnFailedID, sessionproto.AgentNodeFailed)

	inspectChild := func(id, path string) conv.SubagentMeta {
		meta := r.readRolloutScan(codexDir, path, fsutil.StatFile(path)).subagentMeta(id)
		if meta.Finished && isActiveCodexHolder(id) {
			meta.Finished = false
		}
		return meta
	}
	retryMeta := inspectChild(retryDoneID, r.resolveRolloutPath(codexDir, retryDoneID))
	if !retryMeta.Finished || retryMeta.Failed || retryMeta.Stopped {
		t.Fatalf("inspectChild(retryDone) = %+v, want Finished=true", retryMeta)
	}
	midMeta := inspectChild(midToolRunID, r.resolveRolloutPath(codexDir, midToolRunID))
	if midMeta.Finished || midMeta.Failed || midMeta.Stopped {
		t.Fatalf("inspectChild(midTool) = %+v, want unfinished", midMeta)
	}
	failMeta := inspectChild(turnFailedID, r.resolveRolloutPath(codexDir, turnFailedID))
	if !failMeta.Failed || failMeta.Finished {
		t.Fatalf("inspectChild(turnFailed) = %+v, want Failed=true", failMeta)
	}
	retryOnlyID := "019c5555-0000-7000-8000-000000000006"
	retryOnlyPath := writeRollout(t, codexDir, "08", retryOnlyID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T06:00:01Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T06:00:02Z","type":"event_msg","payload":{"type":"error","will_retry":true,"message":"retrying"}}`,
	})
	retryOnlyMeta := inspectChild(retryOnlyID, retryOnlyPath)
	if retryOnlyMeta.Failed || retryOnlyMeta.Finished {
		t.Fatalf("inspectChild(will_retry) = %+v, want neither failed nor finished", retryOnlyMeta)
	}
}

func appendRolloutLines(t *testing.T, path string, mtime time.Time, lines []string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, werr := f.WriteString(strings.Join(lines, "\n") + "\n")
	cerr := f.Close()
	if werr != nil {
		t.Fatal(werr)
	}
	if cerr != nil {
		t.Fatal(cerr)
	}
	if !mtime.IsZero() {
		_ = os.Chtimes(path, mtime, mtime)
	}
}

func TestAgentTreeMissingRolloutParentTerminalAndReopen(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)
	rootID := "019c6666-0000-7000-8000-000000000001"
	doneWaitID := "019c6666-0000-7000-8000-000000000002"
	doneNotifID := "019c6666-0000-7000-8000-000000000003"
	errWaitID := "019c6666-0000-7000-8000-000000000004"
	stopNotifID := "019c6666-0000-7000-8000-000000000005"
	notFoundID := "019c6666-0000-7000-8000-000000000006"
	stillRunID := "019c6666-0000-7000-8000-000000000007"

	// 1. 刚派生且缺失子代理 rollout（sc == nil）：wait_agent 超时或返回 running 不算终态，全部保持 AgentNodeRunning
	rootPath := writeRollout(t, codexDir, "09", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-09T01:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"run workers"}}`,
		`{"ordinal":2,"timestamp":"2026-12-09T01:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"sp1","name":"spawn_agent","arguments":"{\"nickname\":\"WaitDone\",\"prompt\":\"p1\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-09T01:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"sp1","output":"{\"agent_id\":\"` + doneWaitID + `\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-09T01:00:02Z","type":"response_item","payload":{"type":"function_call","call_id":"sp2","name":"spawn_agent","arguments":"{\"nickname\":\"NotifDone\",\"prompt\":\"p2\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-09T01:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"sp2","output":"{\"agent_id\":\"` + doneNotifID + `\"}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-09T01:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"sp3","name":"spawn_agent","arguments":"{\"nickname\":\"WaitErr\",\"prompt\":\"p3\"}"}}`,
		`{"ordinal":7,"timestamp":"2026-12-09T01:00:03Z","type":"response_item","payload":{"type":"function_call_output","call_id":"sp3","output":"{\"agent_id\":\"` + errWaitID + `\"}"}}`,
		`{"ordinal":8,"timestamp":"2026-12-09T01:00:04Z","type":"response_item","payload":{"type":"function_call","call_id":"sp4","name":"spawn_agent","arguments":"{\"nickname\":\"NotifStop\",\"prompt\":\"p4\"}"}}`,
		`{"ordinal":9,"timestamp":"2026-12-09T01:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"sp4","output":"{\"agent_id\":\"` + stopNotifID + `\"}"}}`,
		`{"ordinal":10,"timestamp":"2026-12-09T01:00:05Z","type":"response_item","payload":{"type":"function_call","call_id":"sp5","name":"spawn_agent","arguments":"{\"nickname\":\"WaitMissing\",\"prompt\":\"p5\"}"}}`,
		`{"ordinal":11,"timestamp":"2026-12-09T01:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"sp5","output":"{\"agent_id\":\"` + notFoundID + `\"}"}}`,
		`{"ordinal":12,"timestamp":"2026-12-09T01:00:06Z","type":"response_item","payload":{"type":"function_call","call_id":"sp6","name":"spawn_agent","arguments":"{\"nickname\":\"StillRun\",\"prompt\":\"p6\"}"}}`,
		`{"ordinal":13,"timestamp":"2026-12-09T01:00:06Z","type":"response_item","payload":{"type":"function_call_output","call_id":"sp6","output":"{\"agent_id\":\"` + stillRunID + `\"}"}}`,
		`{"ordinal":14,"timestamp":"2026-12-09T01:00:07Z","type":"response_item","payload":{"type":"function_call","call_id":"w_init","name":"wait_agent","arguments":"{\"timeout_ms\":1000}"}}`,
		`{"ordinal":15,"timestamp":"2026-12-09T01:00:08Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w_init","output":` + mustCodexJSON(t, mustCodexJSON(t, map[string]any{
			"status":    map[string]any{stillRunID: "running", doneWaitID: "pending_init"},
			"timed_out": true,
		})) + `}}`,
	})

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(codexDir, rootID)
	if s1 == nil || len(s1.Nodes) != 6 || s1.ActiveCount != 6 {
		t.Fatalf("s1 = %+v, want 6 active running nodes", s1)
	}
	for _, n := range s1.Nodes {
		if n.Status != sessionproto.AgentNodeRunning {
			t.Fatalf("initial node %s = %+v, want running", n.ID, n)
		}
	}

	// 2. 父会话收到 wait_agent 终态与 <subagent_notification> 用户注入终态，无 close_agent 也应收敛
	waitOut := mustCodexJSON(t, map[string]any{
		"status": map[string]any{
			doneWaitID: map[string]any{"completed": "wait_agent 完成摘要"},
			errWaitID:  map[string]any{"errored": "429 rate limit exceeded"},
			notFoundID: "not_found",
			stillRunID: "running",
		},
		"timed_out": false,
	})
	notifDone := `<subagent_notification>` + "\n" + mustCodexJSON(t, map[string]any{
		"agent_path": doneNotifID,
		"status":     map[string]any{"completed": "notification 完成摘要"},
	}) + "\n</subagent_notification>"
	notifStop := `<subagent_notification>` + "\n" + mustCodexJSON(t, map[string]any{
		"agent_id": stopNotifID,
		"status":   "shutdown",
	}) + "\n</subagent_notification>"

	baseMtime := time.Now().Add(2 * time.Second)
	appendRolloutLines(t, rootPath, baseMtime, []string{
		`{"ordinal":16,"timestamp":"2026-12-09T01:00:10Z","type":"response_item","payload":{"type":"function_call","call_id":"w_done","name":"wait_agent","arguments":"{}"}}`,
		`{"ordinal":17,"timestamp":"2026-12-09T01:00:12Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w_done","output":` + mustCodexJSON(t, waitOut) + `}}`,
		`{"ordinal":18,"timestamp":"2026-12-09T01:00:13Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":` + mustCodexJSON(t, notifDone) + `}]}}`,
		`{"ordinal":19,"timestamp":"2026-12-09T01:00:14Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":` + mustCodexJSON(t, notifStop) + `}]}}`,
	})

	s2 := r.ReadSummary(codexDir, rootID)
	if s2 == nil || s2.ActiveCount != 1 {
		t.Fatalf("s2 ActiveCount = %d, want 1 (stillRunID only): %+v", s2.ActiveCount, s2)
	}
	assertNode := func(snap *sessionproto.AgentTreeSnapshot, id, wantStatus, wantSummary string) sessionproto.AgentTreeNode {
		t.Helper()
		n, ok := snap.NodeByID(id)
		if !ok || n.Status != wantStatus {
			t.Fatalf("node %s = %+v (ok=%v), want status %q", id, n, ok, wantStatus)
		}
		if wantSummary != "" && n.Summary != wantSummary {
			t.Fatalf("node %s summary = %q, want %q", id, n.Summary, wantSummary)
		}
		return n
	}
	assertNode(s2, doneWaitID, sessionproto.AgentNodeCompleted, "wait_agent 完成摘要")
	assertNode(s2, doneNotifID, sessionproto.AgentNodeCompleted, "notification 完成摘要")
	nErr := assertNode(s2, errWaitID, sessionproto.AgentNodeFailed, "")
	if nErr.Failure == nil || nErr.Failure.Kind != "quota" || nErr.Failure.Text != "429 rate limit exceeded" {
		t.Fatalf("errWait failure = %+v", nErr.Failure)
	}
	if s2.AlertCount != 1 || len(s2.Alerts) != 1 || s2.Alerts[0].NodeID != errWaitID {
		t.Fatalf("s2 alerts = %+v", s2.Alerts)
	}
	assertNode(s2, stopNotifID, sessionproto.AgentNodeStopped, "")
	assertNode(s2, notFoundID, sessionproto.AgentNodeStopped, "")
	assertNode(s2, stillRunID, sessionproto.AgentNodeRunning, "")

	notifStill := `<subagent_notification>` + "\n" + mustCodexJSON(t, map[string]any{
		"agent_path": stillRunID,
		"status":     map[string]any{"completed": "全部收尾"},
	}) + "\n</subagent_notification>"
	appendRolloutLines(t, rootPath, baseMtime.Add(2*time.Second), []string{
		`{"ordinal":20,"timestamp":"2026-12-09T01:00:15Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":` + mustCodexJSON(t, notifStill) + `}]}}`,
	})
	s3 := r.ReadSummary(codexDir, rootID)
	if s3 == nil || s3.ActiveCount != 0 {
		t.Fatalf("s3 ActiveCount = %d, want 0: %+v", s3.ActiveCount, s3)
	}
	assertNode(s3, stillRunID, sessionproto.AgentNodeCompleted, "全部收尾")

	appendRolloutLines(t, rootPath, baseMtime.Add(4*time.Second), []string{
		`{"ordinal":21,"timestamp":"2026-12-09T01:00:15Z","type":"response_item","payload":{"type":"function_call","call_id":"si_same_sec","name":"send_input","arguments":` + mustCodexJSON(t, map[string]any{"id": stillRunID, "message": "继续补充"}) + `}}`,
		`{"ordinal":22,"timestamp":"2026-12-09T01:00:20Z","type":"response_item","payload":{"type":"function_call","call_id":"si_later","name":"sendInput","arguments":` + mustCodexJSON(t, map[string]any{"target": "WaitDone", "input": "再查一遍"}) + `}}`,
	})
	s4 := r.ReadSummary(codexDir, rootID)
	if s4 == nil || s4.ActiveCount != 2 {
		t.Fatalf("after send_input s4 ActiveCount = %d, want 2: %+v", s4.ActiveCount, s4)
	}
	nWaitReopen := assertNode(s4, doneWaitID, sessionproto.AgentNodeRunning, "")
	nStillReopen := assertNode(s4, stillRunID, sessionproto.AgentNodeRunning, "")
	if nWaitReopen.Summary != "" || nStillReopen.Summary != "" {
		t.Fatalf("reopened running nodes should clear summary: wait=%q still=%q", nWaitReopen.Summary, nStillReopen.Summary)
	}

	appendRolloutLines(t, rootPath, baseMtime.Add(6*time.Second), []string{
		`{"ordinal":23,"timestamp":"2026-12-09T01:00:25Z","type":"response_item","payload":{"type":"function_call","call_id":"w_re","name":"wait_agent","arguments":"{}"}}`,
		`{"ordinal":24,"timestamp":"2026-12-09T01:00:26Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w_re","output":` + mustCodexJSON(t, mustCodexJSON(t, map[string]any{
			"status": map[string]any{
				doneWaitID: map[string]any{"completed": "二次完成"},
				stillRunID: map[string]any{"completed": "二次收尾"},
			},
		})) + `}}`,
	})
	s5 := r.ReadSummary(codexDir, rootID)
	if s5 == nil || s5.ActiveCount != 0 {
		t.Fatalf("s5 ActiveCount = %d, want 0: %+v", s5.ActiveCount, s5)
	}
	assertNode(s5, doneWaitID, sessionproto.AgentNodeCompleted, "二次完成")
	assertNode(s5, stillRunID, sessionproto.AgentNodeCompleted, "二次收尾")
}

func TestAgentTreePartialChildRolloutAndEmptyErrorParentTerminal(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)
	rootID := "019c7777-0000-7000-8000-000000000001"
	partialDoneID := "019c7777-0000-7000-8000-000000000002"
	resumedID := "019c7777-0000-7000-8000-000000000003"
	emptyErrID := "019c7777-0000-7000-8000-000000000004"

	writeRollout(t, codexDir, "09", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-09T02:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"nickname\":\"PartialDone\",\"prompt\":\"p1\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-09T02:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + partialDoneID + `\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-09T02:00:02Z","type":"response_item","payload":{"type":"function_call","call_id":"c2","name":"spawn_agent","arguments":"{\"nickname\":\"ResumedChild\",\"prompt\":\"p2\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-09T02:00:03Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c2","output":"{\"agent_id\":\"` + resumedID + `\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-09T02:00:04Z","type":"response_item","payload":{"type":"function_call","call_id":"c3","name":"spawn_agent","arguments":"{\"nickname\":\"EmptyErr\",\"prompt\":\"p3\"}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-09T02:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c3","output":"{\"agent_id\":\"` + emptyErrID + `\"}"}}`,
		`{"ordinal":7,"timestamp":"2026-12-09T02:00:10Z","type":"response_item","payload":{"type":"function_call","call_id":"w1","name":"wait_agent","arguments":"{}"}}`,
		`{"ordinal":8,"timestamp":"2026-12-09T02:00:12Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w1","output":` + mustCodexJSON(t, mustCodexJSON(t, map[string]any{
			"status": map[string]any{
				partialDoneID: map[string]any{"completed": "父侧兜底摘要"},
				resumedID:     "shutdown",
				emptyErrID:    map[string]any{"errored": ""},
			},
		})) + `}}`,
	})

	writeRollout(t, codexDir, "09", partialDoneID, []string{
		`{"ordinal":1,"timestamp":"2026-12-09T02:00:02Z","type":"event_msg","payload":{"type":"task_started"}}`,
	})
	writeRollout(t, codexDir, "09", resumedID, []string{
		`{"ordinal":1,"timestamp":"2026-12-09T02:00:03Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":2,"timestamp":"2026-12-09T02:00:15Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"t1","name":"exec_command","input":{"cmd":"pwd"}}}`,
	})

	r := NewAgentTreeReader()
	snap := r.ReadSummary(codexDir, rootID)
	if snap == nil || snap.ActiveCount != 1 {
		t.Fatalf("snap = %+v, want ActiveCount=1", snap)
	}
	nPartial, _ := snap.NodeByID(partialDoneID)
	if nPartial.Status != sessionproto.AgentNodeCompleted || nPartial.Summary != "父侧兜底摘要" {
		t.Fatalf("partialDone = %+v", nPartial)
	}
	nResumed, _ := snap.NodeByID(resumedID)
	if nResumed.Status != sessionproto.AgentNodeRunning {
		t.Fatalf("resumed = %+v, want running", nResumed)
	}
	nEmptyErr, _ := snap.NodeByID(emptyErrID)
	if nEmptyErr.Status != sessionproto.AgentNodeFailed || nEmptyErr.Failure == nil || nEmptyErr.Failure.Kind != "error" {
		t.Fatalf("emptyErr = %+v, want failed with classified failure", nEmptyErr)
	}
}

func TestAgentTreePureNotificationDoesNotBumpUpdatedAtAndCaseCloseTargets(t *testing.T) {
	codexDir := t.TempDir()
	rootID := "019a0000-0000-7000-8000-000000000101"
	l1ID := "019a0000-0000-7000-8000-000000000102"
	l2ID := "019a0000-0000-7000-8000-000000000103"
	caseClosedUpper := "019A0000-0000-7000-8000-000000000104"
	caseClosedLower := "019a0000-0000-7000-8000-000000000104"

	// root 在 t=10 对 L1 收到 wait_agent completed，并在 t=10 对 caseClosedUpper（全大写入参）调用 close_agent
	writeRollout(t, codexDir, "10", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-10T03:00:00Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":2,"timestamp":"2026-12-10T03:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"c-l1","name":"spawn_agent","arguments":"{\"nickname\":\"L1\",\"prompt\":\"p1\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-10T03:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c-l1","output":"{\"agent_id\":\"` + l1ID + `\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-10T03:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"c-cu","name":"spawn_agent","arguments":"{\"nickname\":\"CaseClose\",\"prompt\":\"p2\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-10T03:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c-cu","output":"{\"agent_id\":\"` + caseClosedLower + `\"}"}}`,
		`{"ordinal":6,"timestamp":"2026-12-10T03:00:10Z","type":"response_item","payload":{"type":"function_call","call_id":"w-l1","name":"wait_agent","arguments":"{}"}}`,
		`{"ordinal":7,"timestamp":"2026-12-10T03:00:10Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w-l1","output":` + mustCodexJSON(t, mustCodexJSON(t, map[string]any{
			"status": map[string]any{l1ID: map[string]any{"completed": "L1 done"}},
		})) + `}}`,
		`{"ordinal":8,"timestamp":"2026-12-10T03:00:10Z","type":"response_item","payload":{"type":"function_call","call_id":"cl-cu","name":"close_agent","arguments":"{\"id\":\"` + caseClosedUpper + `\"}"}}`,
	})

	// L1 自身停在 t=05（无 task_complete），但在 t=20 收到一条纯 L2 <subagent_notification>（不应推高 L1 的 updatedAt 破坏 root 的 t=10 终态信号）
	writeRollout(t, codexDir, "10", l1ID, []string{
		`{"ordinal":1,"timestamp":"2026-12-10T03:00:02Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":2,"timestamp":"2026-12-10T03:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"c-l2","name":"spawn_agent","arguments":"{\"nickname\":\"L2\",\"prompt\":\"p2\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-10T03:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c-l2","output":"{\"agent_id\":\"` + l2ID + `\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-10T03:00:05Z","type":"response_item","payload":{"type":"function_call","call_id":"w-l2","name":"wait_agent","arguments":"{}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-10T03:00:05Z","type":"response_item","payload":{"type":"function_call_output","call_id":"w-l2","output":` + mustCodexJSON(t, mustCodexJSON(t, map[string]any{
			"status": map[string]any{l2ID: "completed"},
		})) + `}}`,
		`{"ordinal":6,"timestamp":"2026-12-10T03:00:20Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":` + mustCodexJSON(t, "<subagent_notification>"+mustCodexJSON(t, map[string]any{
			"agent_id": l2ID, "status": "completed",
		})+"</subagent_notification>") + `}]}}`,
	})

	r := NewAgentTreeReader()
	snap := r.ReadSummary(codexDir, rootID)
	if snap == nil || snap.ActiveCount != 0 {
		t.Fatalf("L1 纯子代理通知与大写 close_agent 场景应无活跃节点: snap=%+v", snap)
	}
	nL1, _ := snap.NodeByID(l1ID)
	if nL1.Status != sessionproto.AgentNodeCompleted || nL1.Summary != "L1 done" {
		t.Fatalf("L1 纯子代理通知不应推高 updatedAt 使父侧终态失效: %+v", nL1)
	}
	nCase, _ := snap.NodeByID(caseClosedLower)
	if nCase.Status != sessionproto.AgentNodeStopped {
		t.Fatalf("大写 close_agent target 应命中停止状态: %+v", nCase)
	}
}

func TestFindSubagentReusesIncrementalRolloutScan(t *testing.T) {
	codexDir := Dir(t.TempDir())
	rootID := "019c7777-0000-7000-8000-000000000001"
	childID := "019c7777-0000-7000-8000-000000000002"

	writeRollout(t, codexDir, "08", rootID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T07:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"agent_type\":\"explorer\",\"nickname\":\"Scout\",\"prompt\":\"inspect\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T07:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + childID + `\"}"}}`,
	})
	childPath := writeRollout(t, codexDir, "08", childID, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T07:00:01Z","type":"session_meta","payload":{"id":"` + childID + `","source":{"subagent":{"thread_spawn":{"agent_nickname":"Scout","agent_role":"explorer"}}}}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T07:00:02Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"medium"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T07:00:03Z","type":"event_msg","payload":{"type":"task_started"}}`,
	})

	r := NewAgentTreeReader()
	f1, ok := r.FindSubagent(codexDir, "c1", "", []string{rootID})
	if !ok || f1.Meta.AgentID != childID || f1.Meta.Model != "gpt-5.4" || f1.Meta.Effort != "medium" || f1.Meta.Finished {
		t.Fatalf("first FindSubagent = (%+v, %v)", f1, ok)
	}
	readsAfterFirst, linesAfterFirst := r.scanReads, r.scanLines
	if readsAfterFirst != 2 || linesAfterFirst != 5 {
		t.Fatalf("initial scan reads=%d lines=%d, want 2 reads / 5 lines (root 2 + child 3)", readsAfterFirst, linesAfterFirst)
	}

	// 未变化再次轮询 FindSubagent 应完全命中缓存，不再重读磁盘
	f2, ok := r.FindSubagent(codexDir, "c1", "", []string{rootID})
	if !ok || f2.Meta != f1.Meta {
		t.Fatalf("cached FindSubagent = (%+v, %v), want %+v", f2, ok, f1)
	}
	if r.scanReads != readsAfterFirst || r.scanLines != linesAfterFirst {
		t.Fatalf("cached poll should not rescan: reads=%d (want %d), lines=%d (want %d)", r.scanReads, readsAfterFirst, r.scanLines, linesAfterFirst)
	}

	// 追加 2 行（切换 effort 并完成）后，只应增量读取新增的 2 行
	appendRolloutLines(t, childPath, time.Now().Add(2*time.Second), []string{
		`{"ordinal":4,"timestamp":"2026-12-08T07:00:05Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":5,"timestamp":"2026-12-08T07:00:06Z","type":"event_msg","payload":{"type":"task_complete"}}`,
	})
	f3, ok := r.FindSubagent(codexDir, "c1", "", []string{rootID})
	if !ok || f3.Meta.Effort != "high" || !f3.Meta.Finished || f3.Meta.Failed || f3.Meta.Stopped {
		t.Fatalf("appended FindSubagent = (%+v, %v), want Effort=high Finished=true", f3, ok)
	}
	if r.scanReads != readsAfterFirst+1 || r.scanLines != linesAfterFirst+2 {
		t.Fatalf("append should read incrementally: reads=%d (want %d), lines=%d (want %d)", r.scanReads, readsAfterFirst+1, r.scanLines, linesAfterFirst+2)
	}

	// 替换文件（更换 inode 且长度更大）时，应安全回退从头重扫
	tmpPath := childPath + ".replace"
	replacedLines := []string{
		`{"ordinal":1,"timestamp":"2026-12-08T07:01:01Z","type":"turn_context","payload":{"model":"gpt-5.4-mini","effort":"low"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T07:01:02Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T07:01:03Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"replaced content padding padding padding padding padding padding padding padding padding padding padding padding"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T07:01:04Z","type":"event_msg","payload":{"type":"turn_failed","reason":"replaced failure padding padding padding padding padding padding padding padding"}}`,
	}
	if err := os.WriteFile(tmpPath, []byte(strings.Join(replacedLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpPath, childPath); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(4 * time.Second)
	_ = os.Chtimes(childPath, future, future)

	f4, ok := r.FindSubagent(codexDir, "c1", "", []string{rootID})
	if !ok || f4.Meta.Model != "gpt-5.4-mini" || f4.Meta.Effort != "low" || !f4.Meta.Failed || f4.Meta.Finished || f4.Meta.Stopped {
		t.Fatalf("replaced FindSubagent = (%+v, %v), want Model=gpt-5.4-mini Effort=low Failed=true", f4, ok)
	}
}
