package claudestore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func writeClaudeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeClaudeMeta(t *testing.T, subDir, agentID string, meta map[string]any) string {
	t.Helper()
	b, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(subDir, "agent-"+agentID+".meta.json")
	writeClaudeFile(t, p, string(b))
	return p
}

func TestAgentTreeMultiLevelMessagesStatusAndReadContent(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "11111111-2222-4333-8444-555555555555"
	proj := filepath.Join(projDir, "-demo")
	subDir := filepath.Join(proj, rootID, "subagents")

	l1ID := "a1000000000000001"
	l2RunID := "a2000000000000002"
	l2DoneID := "a2000000000000003"
	l2FailID := "a2000000000000004"
	l2StopID := "a2000000000000005"

	longPrompt := strings.Repeat("深入核对多层执行树实现细节。", 40)
	longReport := strings.Repeat("审查结论与验证证据汇总。", 45)
	longSend := strings.Repeat("补充检查并发安全与缓存失效。", 40)
	longPeer := strings.Repeat("来自同伴会话的同步说明。", 40)

	// 根会话记录：派发 L1 + SendMessage 给 L1
	rootLines := []string{
		`{"type":"user","uuid":"u-root","timestamp":"2026-12-08T01:00:00Z","message":{"content":"开始多代理任务"}}`,
		`{"type":"assistant","uuid":"a-root-1","timestamp":"2026-12-08T01:00:01Z","message":{"id":"m-root-1","model":"claude-opus-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"toolu_l1","name":"Agent","input":{"description":"Coord L1","subagent_type":"general-purpose","prompt":` + mustJSON(t, longPrompt) + `}}]}}`,
		`{"type":"user","uuid":"u-root-res","timestamp":"2026-12-08T01:00:02Z","toolUseResult":{"status":"async_launched"},"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_l1","content":"Async agent launched"}]}}`,
		`{"type":"assistant","uuid":"a-root-2","timestamp":"2026-12-08T01:00:20Z","message":{"id":"m-root-2","model":"claude-opus-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"toolu_send_l1","name":"SendMessage","input":{"to":"` + l1ID + `","summary":"追加核对","message":` + mustJSON(t, longSend) + `}}]}}`,
	}
	writeClaudeFile(t, filepath.Join(proj, rootID+".jsonl"), strings.Join(rootLines, "\n")+"\n")

	// L1：spawnDepth=1，派生 4 个 L2 子代理，自身等待它们完成，且收到一条 PeerMessage
	writeClaudeMeta(t, subDir, l1ID, map[string]any{
		"agentType":    "general-purpose",
		"description":  "Coord L1",
		"toolUseId":    "toolu_l1",
		"spawnDepth":   1,
		"requestShape": "background",
		"model":        "claude-opus-5-5",
	})
	l1Lines := []string{
		`{"type":"user","uuid":"u-l1","timestamp":"2026-12-08T01:00:02Z","message":{"content":` + mustJSON(t, longPrompt) + `}}`,
		`{"type":"attachment","uuid":"peer-u1","timestamp":"2026-12-08T01:00:05Z","attachment":{"type":"queued_command","origin":{"kind":"peer","name":"peer-helper","body":` + mustJSON(t, longPeer) + `},"prompt":"wrapped"}}`,
		`{"type":"assistant","uuid":"a-l1-1","timestamp":"2026-12-08T01:00:06Z","message":{"id":"m-l1-1","model":"claude-opus-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"toolu_l2_run","name":"Agent","input":{"description":"L2 Runner","subagent_type":"revise","prompt":"跑测试"}}]}}`,
		`{"type":"user","uuid":"u-l1-2","timestamp":"2026-12-08T01:00:07Z","toolUseResult":{"status":"async_launched"},"message":{"content":[{"type":"tool_result","tool_use_id":"toolu_l2_run","content":"Async agent launched"}]}}`,
		`{"type":"assistant","uuid":"a-l1-2","timestamp":"2026-12-08T01:00:08Z","message":{"id":"m-l1-2","model":"claude-opus-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"已派发 L2 子代理，等待汇报。"}]}}`,
	}
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+l1ID+".jsonl"), strings.Join(l1Lines, "\n")+"\n")

	writeClaudeMeta(t, subDir, l2RunID, map[string]any{
		"agentType":     "revise",
		"description":   "L2 Runner",
		"toolUseId":     "toolu_l2_run",
		"parentAgentId": l1ID,
		"spawnDepth":    2,
		"requestShape":  "background",
		"model":         "claude-haiku-5-5",
	})
	l2RunLines := []string{
		`{"type":"user","uuid":"u-r1","timestamp":"2026-12-08T01:00:08Z","message":{"content":"跑测试"}}`,
		`{"type":"assistant","uuid":"a-r1","timestamp":"2026-12-08T01:00:10Z","message":{"id":"m-r1","model":"claude-haiku-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"toolu_bash","name":"Bash","input":{"command":"go test -race ./..."}}]}}`,
	}
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+l2RunID+".jsonl"), strings.Join(l2RunLines, "\n")+"\n")

	writeClaudeMeta(t, subDir, l2DoneID, map[string]any{
		"agentType":     "research",
		"description":   "L2 Researcher",
		"toolUseId":     "toolu_l2_done",
		"parentAgentId": l1ID,
		"spawnDepth":    2,
		"finished":      true,
		"model":         "claude-sonnet-5-5",
	})
	l2DoneLines := []string{
		`{"type":"user","uuid":"u-d1","timestamp":"2026-12-08T01:00:09Z","message":{"content":"调研实现"}}`,
		`{"type":"assistant","uuid":"a-d1","timestamp":"2026-12-08T01:00:15Z","message":{"id":"m-d1","model":"claude-sonnet-5-5","stop_reason":"end_turn","content":[{"type":"text","text":` + mustJSON(t, longReport) + `}]}}`,
	}
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+l2DoneID+".jsonl"), strings.Join(l2DoneLines, "\n")+"\n")

	writeClaudeMeta(t, subDir, l2FailID, map[string]any{
		"agentType":     "research",
		"description":   "L2 QuotaFail",
		"parentAgentId": l1ID,
		"spawnDepth":    2,
		"finished":      true,
	})
	l2FailLines := []string{
		`{"type":"user","uuid":"u-f1","timestamp":"2026-12-08T01:00:10Z","message":{"content":"检查额度"}}`,
		`{"type":"assistant","uuid":"a-f1","timestamp":"2026-12-08T01:00:12Z","isApiErrorMessage":true,"message":{"id":"m-f1","model":"<synthetic>","content":[{"type":"text","text":"429 rate limit exceeded"}]}}`,
	}
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+l2FailID+".jsonl"), strings.Join(l2FailLines, "\n")+"\n")

	writeClaudeMeta(t, subDir, l2StopID, map[string]any{
		"agentType":     "research",
		"description":   "L2 Stopped",
		"parentAgentId": l1ID,
		"spawnDepth":    2,
		"stoppedByUser": true,
	})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+l2StopID+".jsonl"),
		`{"type":"user","uuid":"u-s1","timestamp":"2026-12-08T01:00:11Z","message":{"content":"被停掉的任务"}}`+"\n")

	r := NewAgentTreeReader()
	assertClaudeMultiLevelSummary(t, r.ReadSummary(projDir, rootID), rootID, l1ID, l2RunID, l2DoneID, l2FailID, l2StopID)
	assertClaudeMultiLevelMessages(t, r, projDir, rootID, l1ID, l2DoneID, longPrompt, longSend, longPeer, longReport)
}

func assertClaudeMultiLevelSummary(t *testing.T, sum *sessionproto.AgentTreeSnapshot, rootID, l1ID, l2RunID, l2DoneID, l2FailID, l2StopID string) {
	t.Helper()
	if sum == nil || len(sum.Nodes) != 5 || len(sum.Messages) != 0 {
		t.Fatalf("ReadSummary = %+v", sum)
	}
	if sum.ActiveCount != 1 || sum.ActiveLabel != "L2 Runner" || sum.ActiveAction != "go test -race ./..." {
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
		t.Fatalf("L1 node = %+v", nL1)
	}
	if nRun.ParentID != l1ID || nRun.Depth != 2 || nRun.Status != sessionproto.AgentNodeRunning || nRun.ToolUses != 1 || nRun.ActivityKind != "tool" {
		t.Fatalf("L2 running node = %+v", nRun)
	}
	if nDone.ParentID != l1ID || nDone.Depth != 2 || nDone.Status != sessionproto.AgentNodeCompleted || nDone.Steps != 1 || nDone.Summary == "" {
		t.Fatalf("L2 completed node = %+v", nDone)
	}
	if nFail.Status != sessionproto.AgentNodeFailed || nFail.Failure == nil || nFail.Failure.Kind != "quota" {
		t.Fatalf("L2 failed node = %+v", nFail)
	}
	if nStop.Status != sessionproto.AgentNodeStopped {
		t.Fatalf("L2 stopped node = %+v", nStop)
	}
}

func assertClaudeMultiLevelMessages(
	t *testing.T,
	r *AgentTreeReader,
	projDir, rootID, l1ID, l2DoneID string,
	longPrompt, longSend, longPeer, longReport string,
) {
	t.Helper()
	full := r.Read(projDir, rootID)
	if full == nil || len(full.Messages) < 4 {
		t.Fatalf("full.Messages = %+v", full)
	}
	byID := map[string]sessionproto.AgentTreeMessage{}
	for _, m := range full.Messages {
		byID[m.ID] = m
	}
	if m, ok := byID["delegate-toolu_l1"]; !ok || m.Kind != "delegate" || !m.Truncated || m.NodeID != rootID || m.ToID != l1ID {
		t.Fatalf("delegate msg = %+v, ok=%v", m, ok)
	}
	if m, ok := byID["send-toolu_send_l1"]; !ok || m.Kind != "delegate" || !m.Truncated || m.NodeID != rootID || m.ToID != l1ID {
		t.Fatalf("send msg = %+v, ok=%v", m, ok)
	}
	if m, ok := byID["peer-peer-u1"]; !ok || m.Kind != "message" || !m.Truncated || m.NodeID != l1ID || m.FromLabel != "peer-helper" {
		t.Fatalf("peer msg = %+v, ok=%v", m, ok)
	}
	if m, ok := byID["report-"+l2DoneID]; !ok || m.Kind != "report" || !m.Truncated || m.NodeID != l2DoneID || m.ToID != l1ID {
		t.Fatalf("report msg = %+v, ok=%v", m, ok)
	}

	for _, tc := range []struct {
		nodeID string
		msgID  string
		want   string
	}{
		{rootID, "delegate-toolu_l1", longPrompt},
		{rootID, "send-toolu_send_l1", longSend},
		{l1ID, "peer-peer-u1", longPeer},
		{l2DoneID, "report-" + l2DoneID, longReport},
	} {
		got, err := r.ReadMessageContent(projDir, []string{rootID}, tc.nodeID, tc.msgID)
		if err != nil || got.Content != tc.want {
			t.Fatalf("ReadMessageContent(%s, %s) err=%v contentLen=%d wantLen=%d", tc.nodeID, tc.msgID, err, len(got.Content), len(tc.want))
		}
	}
	if _, err := r.ReadMessageContent(projDir, []string{rootID}, "unknown-agent", "report-x"); err == nil {
		t.Fatal("越权节点应被拒绝")
	} else if en := locales.Said(err, "en"); strings.Contains(en, "目标节点") || en == "" {
		t.Fatalf("英文报错未走 locales: %q", en)
	}
	if _, err := r.ReadMessageContent(projDir, []string{rootID}, l1ID, "../secret"); err == nil {
		t.Fatal("路径穿越应被拒绝")
	}
}

func TestAgentTreeStatCacheAndConcurrentAccess(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "22222222-2222-4333-8444-555555555555"
	subDir := filepath.Join(projDir, "-demo", rootID, "subagents")
	aid := "a9000000000000001"

	metaPath := writeClaudeMeta(t, subDir, aid, map[string]any{
		"agentType":   "revise",
		"description": "Worker",
		"spawnDepth":  1,
	})
	jsonlPath := filepath.Join(subDir, "agent-"+aid+".jsonl")
	writeClaudeFile(t, jsonlPath,
		`{"type":"user","uuid":"u1","timestamp":"2026-12-08T02:00:00Z","message":{"content":"run"}}`+"\n")

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(projDir, rootID)
	if s1 == nil || s1.ActiveCount != 1 || r.rebuilds != 1 {
		t.Fatalf("s1 = %+v rebuilds=%d", s1, r.rebuilds)
	}
	_ = r.ReadSummary(projDir, rootID)
	if r.rebuilds != 1 {
		t.Fatalf("expected cache hit, rebuilds=%d", r.rebuilds)
	}

	future := time.Now().Add(2 * time.Second)
	writeClaudeMeta(t, subDir, aid, map[string]any{
		"agentType":   "revise",
		"description": "Worker",
		"spawnDepth":  1,
		"finished":    true,
	})
	_ = os.Chtimes(metaPath, future, future)

	f, err := os.OpenFile(jsonlPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"assistant","uuid":"a1","timestamp":"2026-12-08T02:00:05Z","message":{"id":"m1","model":"claude-opus-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"全部通过"}]}}` + "\n")
	_ = f.Close()
	_ = os.Chtimes(jsonlPath, future, future)

	s2 := r.ReadSummary(projDir, rootID)
	if s2 == nil || s2.ActiveCount != 0 || s2.Nodes[0].Status != sessionproto.AgentNodeCompleted || s2.Nodes[0].Summary != "全部通过" {
		t.Fatalf("s2 = %+v", s2)
	}

	var wg sync.WaitGroup
	for range 6 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 15 {
				_ = r.Read(projDir, rootID)
			}
		}()
		go func() {
			defer wg.Done()
			for range 15 {
				_ = r.ReadSummary(projDir, rootID)
			}
		}()
	}
	wg.Wait()
}

func TestFindSubagentNestedAndCanonicalID(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "33333333-2222-4333-8444-555555555555"
	subDir := filepath.Join(projDir, "-demo", rootID, "subagents")

	l1ID := "a1111111111111111"
	l2ID := "a2222222222222222"

	writeClaudeMeta(t, subDir, l1ID, map[string]any{
		"agentType":   "general-purpose",
		"description": "Parent Agent",
		"toolUseId":   "toolu_parent",
		"spawnDepth":  1,
		"finished":    true,
	})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+l1ID+".jsonl"), `{"type":"user","message":{"content":"p"}}`+"\n")

	writeClaudeMeta(t, subDir, l2ID, map[string]any{
		"agentType":     "revise",
		"description":   "Nested Child",
		"toolUseId":     "toolu_nested",
		"parentAgentId": l1ID,
		"spawnDepth":    2,
		"finished":      true,
	})
	l2Path := filepath.Join(subDir, "agent-"+l2ID+".jsonl")
	writeClaudeFile(t, l2Path, `{"type":"user","message":{"content":"c"}}`+"\n")

	r := NewAgentTreeReader()
	f1, ok, err := r.FindSubagent(projDir, "toolu_nested", "", []string{rootID})
	if err != nil || !ok || f1.Path != l2Path || f1.Meta.AgentID != l2ID {
		t.Fatalf("FindSubagent(toolUse) = (%+v, %v, %v)", f1, ok, err)
	}
	f2, ok, err := r.FindSubagent(projDir, l2ID, l2ID, []string{rootID})
	if err != nil || !ok || f2.Path != l2Path || f2.Meta.AgentID != l2ID || f2.Meta.Description != "Nested Child" {
		t.Fatalf("FindSubagent(canonical both) = (%+v, %v, %v)", f2, ok, err)
	}
	f3, ok, err := r.FindSubagent(projDir, l2ID, "", []string{rootID})
	if err != nil || !ok || f3.Path != l2Path || f3.Meta.AgentID != l2ID {
		t.Fatalf("FindSubagent(canonical toolUse) = (%+v, %v, %v)", f3, ok, err)
	}
	if _, ok, err := r.FindSubagent(projDir, "toolu_other", l2ID, []string{rootID}); err != nil || ok {
		t.Fatalf("mismatched toolUse+hint should not match: ok=%v err=%v", ok, err)
	}
}

func TestAgentTreeEOFNoNewlineNoDoubleCount(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "44444444-2222-4333-8444-555555555555"
	subDir := filepath.Join(projDir, "-demo", rootID, "subagents")
	aid := "a4000000000000001"

	writeClaudeMeta(t, subDir, aid, map[string]any{"agentType": "revise", "description": "EOF Worker"})
	jsonlPath := filepath.Join(subDir, "agent-"+aid+".jsonl")

	l1 := `{"type":"assistant","uuid":"a1","timestamp":"2026-12-08T03:00:01Z","message":{"id":"m1","model":"claude-opus-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"ls"}}]}}`
	l2 := `{"type":"attachment","uuid":"p1","timestamp":"2026-12-08T03:00:02Z","attachment":{"type":"queued_command","origin":{"kind":"peer","name":"peer-a","body":"msg1"}}}`
	writeClaudeFile(t, jsonlPath, l1+"\n"+l2)

	r := NewAgentTreeReader()
	s1 := r.Read(projDir, rootID)
	if s1 == nil || len(s1.Nodes) != 1 || s1.Nodes[0].ToolUses != 1 || len(s1.Messages) != 1 {
		t.Fatalf("s1 = %+v", s1)
	}

	// 追加换行符和第二条工具调用 + 第二条 peer 消息
	l3 := `{"type":"assistant","uuid":"a2","timestamp":"2026-12-08T03:00:03Z","message":{"id":"m2","model":"claude-opus-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu2","name":"Bash","input":{"command":"pwd"}}]}}`
	l4 := `{"type":"attachment","uuid":"p2","timestamp":"2026-12-08T03:00:04Z","attachment":{"type":"queued_command","origin":{"kind":"peer","name":"peer-a","body":"msg2"}}}`
	writeClaudeFile(t, jsonlPath, l1+"\n"+l2+"\n"+l3+"\n"+l4+"\n")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(jsonlPath, future, future)

	s2 := r.Read(projDir, rootID)
	if s2 == nil || s2.Nodes[0].ToolUses != 2 || len(s2.Messages) != 2 {
		t.Fatalf("s2 toolUses=%d msgs=%d, want 2/2", s2.Nodes[0].ToolUses, len(s2.Messages))
	}
}

func TestAgentTreeRootFileCreatedLaterAndStatusConvergence(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "55555555-2222-4333-8444-555555555555"
	proj := filepath.Join(projDir, "-demo")
	subDir := filepath.Join(proj, rootID, "subagents")

	doneID := "a5000000000000001"
	errID := "a5000000000000002"
	stopID := "a5000000000000003"

	// 初始时根 .jsonl 尚未创建，三个子代理均缺少 finished 且停留在 tool_use
	writeClaudeMeta(t, subDir, doneID, map[string]any{"agentType": "revise", "description": "SyncDone", "toolUseId": "tu_done"})
	writeClaudeMeta(t, subDir, errID, map[string]any{"agentType": "revise", "description": "SyncErr", "toolUseId": "tu_err"})
	writeClaudeMeta(t, subDir, stopID, map[string]any{"agentType": "revise", "description": "Interrupted", "toolUseId": "tu_stop"})
	for _, id := range []string{doneID, errID, stopID} {
		writeClaudeFile(t, filepath.Join(subDir, "agent-"+id+".jsonl"),
			`{"type":"assistant","uuid":"a1","timestamp":"2026-12-08T04:00:05Z","message":{"id":"m1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"sleep 1"}}]}}`+"\n")
	}

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(projDir, rootID)
	if s1 == nil || s1.ActiveCount != 3 {
		t.Fatalf("初始应为 3 个 running: %+v", s1)
	}

	rootLines := []string{
		`{"type":"user","uuid":"u0","timestamp":"2026-12-08T04:00:00Z","message":{"content":"start"}}`,
		`{"type":"user","uuid":"u1","timestamp":"2026-12-08T04:00:10Z","message":{"content":[{"type":"tool_result","tool_use_id":"tu_done","content":"done result"},{"type":"tool_result","tool_use_id":"tu_err","is_error":true,"content":"subagent crashed"},{"type":"tool_result","tool_use_id":"tu_stop","content":"Async agent launched"}]}}`,
		`{"type":"user","uuid":"u2","timestamp":"2026-12-08T04:01:00Z","message":{"content":"[Request interrupted by user]"}}`,
	}
	writeClaudeFile(t, filepath.Join(proj, rootID+".jsonl"), strings.Join(rootLines, "\n")+"\n")

	s2 := r.ReadSummary(projDir, rootID)
	if s2 == nil || s2.ActiveCount != 0 {
		t.Fatalf("新建根 .jsonl 后应感知并全部收敛，ActiveCount=%d nodes=%+v", s2.ActiveCount, s2.Nodes)
	}
	nDone, _ := s2.NodeByID(doneID)
	nErr, _ := s2.NodeByID(errID)
	nStop, _ := s2.NodeByID(stopID)
	if nDone.Status != sessionproto.AgentNodeCompleted {
		t.Fatalf("nDone = %+v, want completed", nDone)
	}
	if nErr.Status != sessionproto.AgentNodeFailed {
		t.Fatalf("nErr = %+v, want failed", nErr)
	}
	if nStop.Status != sessionproto.AgentNodeStopped {
		t.Fatalf("nStop = %+v, want stopped", nStop)
	}
}

func TestAgentTreeNegativeCacheReusesUntilSubagentCreated(t *testing.T) {
	projDir := t.TempDir()
	proj := filepath.Join(projDir, "-tmp-demo")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	rootID := "root-neg-cache"

	r := NewAgentTreeReader()
	if got := r.ReadSummary(projDir, rootID); got != nil {
		t.Fatalf("无 subagents 时应返回 nil, got %+v", got)
	}
	if r.rebuilds != 1 {
		t.Fatalf("首次读取 rebuilds = %d, want 1", r.rebuilds)
	}
	if got := r.ReadSummary(projDir, rootID); got != nil {
		t.Fatalf("再次读取无 subagents 时应返回 nil, got %+v", got)
	}
	if r.rebuilds != 1 {
		t.Fatalf("目录未变时负缓存应命中，rebuilds = %d, want 1", r.rebuilds)
	}

	subDir := filepath.Join(proj, rootID, "subagents")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeClaudeMeta(t, subDir, "a1", map[string]any{"agentType": "research", "description": "Explore"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-a1.jsonl"),
		`{"type":"assistant","uuid":"m1","timestamp":"2026-12-08T05:00:00Z","message":{"id":"m1","stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}}`+"\n")

	snap := r.ReadSummary(projDir, rootID)
	if snap == nil || snap.TotalNodes != 1 {
		t.Fatalf("新建 subagents 后应失效负缓存并读出节点, got %+v", snap)
	}
	// 全量读取后立即 ReadSummary 应直接复用全量缓存且不触发重建
	full := r.Read(projDir, rootID)
	rebuildsAfterFull := r.rebuilds
	sum := r.ReadSummary(projDir, rootID)
	if full == nil || sum == nil || len(sum.Messages) != 0 || sum.TotalMessages != 0 || r.rebuilds != rebuildsAfterFull {
		t.Fatalf("ReadSummary should reuse full cache: sum=%+v rebuilds=%d want=%d", sum, r.rebuilds, rebuildsAfterFull)
	}
}

func TestAgentTreeNewSubagentWithoutJSONLUsesParentSpawnTimestamp(t *testing.T) {
	projDir := t.TempDir()
	proj := filepath.Join(projDir, "demo")
	rootID := "sess-spawn-ts"
	subDir := filepath.Join(proj, rootID, "subagents")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeClaudeFile(t, filepath.Join(proj, rootID+".jsonl"), strings.Join([]string{
		`{"type":"assistant","uuid":"u1","timestamp":"2026-12-08T05:00:00Z","message":{"id":"m1","content":[{"type":"tool_use","id":"tu-old","name":"Agent","input":{"description":"旧子代理","prompt":"first"}}]}}`,
		`{"type":"assistant","uuid":"u2","timestamp":"2026-12-08T05:05:00Z","message":{"id":"m2","content":[{"type":"tool_use","id":"tu-new","name":"Agent","input":{"description":"新子代理","prompt":"second"}}]}}`,
	}, "\n")+"\n")

	writeClaudeMeta(t, subDir, "z-old", map[string]any{
		"agentType":   "Explore",
		"description": "旧子代理",
		"toolUseId":   "tu-old",
		"finished":    true,
	})
	writeClaudeFile(t, filepath.Join(subDir, "agent-z-old.jsonl"),
		`{"type":"assistant","uuid":"o1","timestamp":"2026-12-08T05:00:02Z","message":{"id":"om1","stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}}`+"\n")

	// 故意让新子代理 ID 字典序更小且尚未落盘 .jsonl，验证会回退取父会话的 spawn 时间戳。
	writeClaudeMeta(t, subDir, "a-new", map[string]any{
		"agentType":   "Explore",
		"description": "新子代理",
		"toolUseId":   "tu-new",
	})

	r := NewAgentTreeReader()
	snap := r.Read(projDir, rootID)
	if snap == nil || len(snap.Nodes) != 2 {
		t.Fatalf("应读出 2 个子代理节点：%+v", snap)
	}
	if snap.Nodes[0].ID != "z-old" || snap.Nodes[1].ID != "a-new" {
		t.Fatalf("核心拓扑应按启动时间升序（旧在前新在后）：%v -> %v", snap.Nodes[0].ID, snap.Nodes[1].ID)
	}
	if snap.Nodes[1].StartedAt <= snap.Nodes[0].StartedAt {
		t.Fatalf("未落盘 .jsonl 的新子代理应继承父调用时间戳：old=%d new=%d", snap.Nodes[0].StartedAt, snap.Nodes[1].StartedAt)
	}
}

func TestAgentTreeTransientErrorSettleAndClearBranches(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "66666666-2222-4333-8444-555555555555"
	subDir := filepath.Join(projDir, "-demo", rootID, "subagents")

	rateLimitID := "a6000000000000001"
	serverErrID := "a6000000000000002"
	textRetryID := "a6000000000000007"
	invalidReqID := "a6000000000000003"
	thinkingClearedID := "a6000000000000004"
	interruptedID := "a6000000000000005"
	peerWokenID := "a6000000000000006"

	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	tsStr := base.Format(time.RFC3339)

	writeClaudeMeta(t, subDir, rateLimitID, map[string]any{"agentType": "revise", "description": "RateLimit", "finished": true})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+rateLimitID+".jsonl"),
		`{"type":"user","uuid":"u1","timestamp":"`+tsStr+`","message":{"content":"go"}}`+"\n"+
			`{"type":"assistant","uuid":"a1","timestamp":"`+tsStr+`","isApiErrorMessage":true,"error":"rate_limit","message":{"id":"m1","model":"<synthetic>","content":[{"type":"text","text":"rate limit"}]}}`+"\n")

	writeClaudeMeta(t, subDir, serverErrID, map[string]any{"agentType": "revise", "description": "ServerErr"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+serverErrID+".jsonl"),
		`{"type":"assistant","uuid":"a2","timestamp":"`+tsStr+`","isApiErrorMessage":true,"error":"server_error","message":{"id":"m2","model":"<synthetic>","content":[{"type":"text","text":"internal server error"}]}}`+"\n")

	writeClaudeMeta(t, subDir, textRetryID, map[string]any{"agentType": "revise", "description": "TextRetry"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+textRetryID+".jsonl"),
		`{"type":"assistant","uuid":"a2b","timestamp":"`+tsStr+`","isApiErrorMessage":true,"message":{"id":"m2b","model":"<synthetic>","content":[{"type":"text","text":"503 service unavailable, please try again"}]}}`+"\n")

	writeClaudeMeta(t, subDir, invalidReqID, map[string]any{"agentType": "revise", "description": "InvalidReq", "finished": true})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+invalidReqID+".jsonl"),
		`{"type":"assistant","uuid":"a3","timestamp":"`+tsStr+`","isApiErrorMessage":true,"error":"verification_required","message":{"id":"m3","model":"<synthetic>","content":[{"type":"text","text":"verification required"}]}}`+"\n")

	writeClaudeMeta(t, subDir, thinkingClearedID, map[string]any{"agentType": "revise", "description": "ThinkingRecovered"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+thinkingClearedID+".jsonl"),
		`{"type":"assistant","uuid":"a4","timestamp":"`+tsStr+`","isApiErrorMessage":true,"error":"invalid_request","message":{"id":"m4","model":"<synthetic>","content":[{"type":"text","text":"transient fail"}]}}`+"\n"+
			`{"type":"assistant","uuid":"a5","timestamp":"`+tsStr+`","message":{"id":"m5","model":"claude-opus-5-5","content":[{"type":"thinking","thinking":"继续分析实现"}]}}`+"\n")

	writeClaudeMeta(t, subDir, interruptedID, map[string]any{"agentType": "revise", "description": "ErrThenInterrupted"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+interruptedID+".jsonl"),
		`{"type":"assistant","uuid":"a6","timestamp":"`+tsStr+`","isApiErrorMessage":true,"error":"invalid_request","message":{"id":"m6","model":"<synthetic>","content":[{"type":"text","text":"bad request"}]}}`+"\n"+
			`{"type":"user","uuid":"u2","timestamp":"`+tsStr+`","message":{"content":"[Request interrupted by user]"}}`+"\n")

	writeClaudeMeta(t, subDir, peerWokenID, map[string]any{"agentType": "revise", "description": "ErrThenPeer"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+peerWokenID+".jsonl"),
		`{"type":"assistant","uuid":"a7","timestamp":"`+tsStr+`","isApiErrorMessage":true,"error":"invalid_request","message":{"id":"m7","model":"<synthetic>","content":[{"type":"text","text":"bad request"}]}}`+"\n"+
			`{"type":"attachment","uuid":"p1","timestamp":"`+tsStr+`","attachment":{"type":"queued_command","origin":{"kind":"peer","name":"coord","body":"换方案继续"}}}`+"\n")

	now := base.Add(30 * time.Second)
	r := newAgentTreeReaderWithClock(func() time.Time { return now })

	s1 := r.ReadSummary(projDir, rootID)
	if s1 == nil {
		t.Fatal("ReadSummary returned nil")
	}
	assertNodeStatus := func(snap *sessionproto.AgentTreeSnapshot, id, want string) {
		t.Helper()
		n, ok := snap.NodeByID(id)
		if !ok || n.Status != want {
			t.Fatalf("node %s = %+v (ok=%v), want status %q", id, n, ok, want)
		}
	}
	// 静置期内 rate_limit / server_error / 空 error 瞬时文本保持 running，非瞬时立即 failed；
	// thinking / interrupt / peer 唤醒清除旧 lastError。
	assertNodeStatus(s1, rateLimitID, sessionproto.AgentNodeRunning)
	assertNodeStatus(s1, serverErrID, sessionproto.AgentNodeRunning)
	assertNodeStatus(s1, textRetryID, sessionproto.AgentNodeRunning)
	assertNodeStatus(s1, invalidReqID, sessionproto.AgentNodeFailed)
	assertNodeStatus(s1, thinkingClearedID, sessionproto.AgentNodeRunning)
	assertNodeStatus(s1, interruptedID, sessionproto.AgentNodeStopped)
	assertNodeStatus(s1, peerWokenID, sessionproto.AgentNodeRunning)

	now = base.Add(59 * time.Second)
	_ = r.ReadSummary(projDir, rootID)
	if r.rebuilds != 1 {
		t.Fatalf("静置期内应命中快照缓存，rebuilds=%d", r.rebuilds)
	}

	now = base.Add(61 * time.Second)
	s2 := r.ReadSummary(projDir, rootID)
	if r.rebuilds != 2 {
		t.Fatalf("超过静置阈值后快照缓存应失效重建，rebuilds=%d", r.rebuilds)
	}
	assertNodeStatus(s2, rateLimitID, sessionproto.AgentNodeFailed)
	assertNodeStatus(s2, serverErrID, sessionproto.AgentNodeFailed)
	assertNodeStatus(s2, textRetryID, sessionproto.AgentNodeFailed)

	// 真实时钟的 AgentTreeReader 对历史已过静置期的记录也应同步 failed / stopped 终态
	fRealFail, ok, err := NewAgentTreeReader().FindSubagent(projDir, invalidReqID, invalidReqID, []string{rootID})
	if err != nil || !ok || !fRealFail.Meta.Failed || fRealFail.Meta.Finished {
		t.Fatalf("NewAgentTreeReader().FindSubagent 应同步 failed 终态：(%+v, %v, %v)", fRealFail, ok, err)
	}

	fFail, ok, err := r.FindSubagent(projDir, rateLimitID, rateLimitID, []string{rootID})
	if err != nil || !ok || !fFail.Meta.Failed || fFail.Meta.Finished {
		t.Fatalf("FindSubagent 应同步 failed 终态并覆盖旧 finished：(%+v, %v, %v)", fFail, ok, err)
	}
	fStop, ok, err := r.FindSubagent(projDir, interruptedID, interruptedID, []string{rootID})
	if err != nil || !ok || !fStop.Meta.Stopped || fStop.Meta.Finished {
		t.Fatalf("FindSubagent 应同步 stopped 终态：(%+v, %v, %v)", fStop, ok, err)
	}
}

func TestAgentTreeSyncErrDoesNotSuppressLaterActivityOrCompletion(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "77777777-2222-4333-8444-555555555555"
	proj := filepath.Join(projDir, "-demo")
	subDir := filepath.Join(proj, rootID, "subagents")

	wokenDoneID := "a7000000000000001"
	wokenRunID := "a7000000000000002"
	metaDoneID := "a7000000000000003"
	realFailID := "a7000000000000004"

	rootLines := []string{
		`{"type":"user","uuid":"u0","timestamp":"2026-12-08T06:00:00Z","message":{"content":"start"}}`,
		`{"type":"user","uuid":"u1","timestamp":"2026-12-08T06:00:10Z","message":{"content":[{"type":"tool_result","tool_use_id":"tu_wd","is_error":true,"content":"initial sync error"},{"type":"tool_result","tool_use_id":"tu_wr","is_error":true,"content":"initial sync error"},{"type":"tool_result","tool_use_id":"tu_md","is_error":true,"content":"initial sync error"},{"type":"tool_result","tool_use_id":"tu_rf","is_error":true,"content":"fatal error"}]}}`,
	}
	writeClaudeFile(t, filepath.Join(proj, rootID+".jsonl"), strings.Join(rootLines, "\n")+"\n")

	writeClaudeMeta(t, subDir, wokenDoneID, map[string]any{"agentType": "revise", "description": "WokenDone", "toolUseId": "tu_wd"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+wokenDoneID+".jsonl"), strings.Join([]string{
		`{"type":"assistant","uuid":"a1","timestamp":"2026-12-08T06:00:05Z","message":{"id":"m1","stop_reason":"end_turn","content":[{"type":"text","text":"old"}]}}`,
		`{"type":"attachment","uuid":"p1","timestamp":"2026-12-08T06:00:20Z","attachment":{"type":"queued_command","origin":{"kind":"peer","name":"main","body":"continue"}}}`,
		`{"type":"assistant","uuid":"a2","timestamp":"2026-12-08T06:00:25Z","message":{"id":"m2","stop_reason":"end_turn","content":[{"type":"text","text":"new done"}]}}`,
	}, "\n")+"\n")

	writeClaudeMeta(t, subDir, wokenRunID, map[string]any{"agentType": "revise", "description": "WokenRun", "toolUseId": "tu_wr"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+wokenRunID+".jsonl"), strings.Join([]string{
		`{"type":"attachment","uuid":"p2","timestamp":"2026-12-08T06:00:20Z","attachment":{"type":"queued_command","origin":{"kind":"peer","name":"main","body":"retry"}}}`,
		`{"type":"assistant","uuid":"a3","timestamp":"2026-12-08T06:00:25Z","message":{"id":"m3","stop_reason":"tool_use","content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"go test"}}]}}`,
	}, "\n")+"\n")

	writeClaudeMeta(t, subDir, metaDoneID, map[string]any{"agentType": "revise", "description": "MetaDone", "toolUseId": "tu_md", "finished": true})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+metaDoneID+".jsonl"),
		`{"type":"user","uuid":"u2","timestamp":"2026-12-08T06:00:05Z","message":{"content":"work"}}`+"\n")

	// 4. 真实同步失败且无后续活动
	writeClaudeMeta(t, subDir, realFailID, map[string]any{"agentType": "revise", "description": "RealFail", "toolUseId": "tu_rf"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+realFailID+".jsonl"),
		`{"type":"user","uuid":"u3","timestamp":"2026-12-08T06:00:05Z","message":{"content":"work"}}`+"\n")

	r := NewAgentTreeReader()
	snap := r.ReadSummary(projDir, rootID)
	if snap == nil {
		t.Fatal("ReadSummary returned nil")
	}
	check := func(id, want string) {
		t.Helper()
		n, ok := snap.NodeByID(id)
		if !ok || n.Status != want {
			t.Fatalf("node %s = %+v (ok=%v), want %q", id, n, ok, want)
		}
	}
	check(wokenDoneID, sessionproto.AgentNodeCompleted)
	check(wokenRunID, sessionproto.AgentNodeRunning)
	check(metaDoneID, sessionproto.AgentNodeCompleted)
	check(realFailID, sessionproto.AgentNodeFailed)
}

func appendClaudeFile(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgentTreeAsyncSubagentMissingJSONLConvergesOnTaskNotification(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "88888888-2222-4333-8444-555555555555"
	proj := filepath.Join(projDir, "-demo")
	subDir := filepath.Join(proj, rootID, "subagents")

	doneID := "a8000000000000001"
	failID := "a8000000000000002"
	killID := "a8000000000000003"

	rootPath := filepath.Join(proj, rootID+".jsonl")
	rootLines := []string{
		`{"type":"user","uuid":"u0","timestamp":"2026-12-09T01:00:00Z","message":{"content":"start async workers"}}`,
		`{"type":"assistant","uuid":"a0","timestamp":"2026-12-09T01:00:01Z","message":{"id":"m0","model":"claude-opus-5-5","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu_done","name":"Agent","input":{"description":"Async Done","subagent_type":"research","run_in_background":true,"prompt":"check 1"}},{"type":"tool_use","id":"tu_fail","name":"Agent","input":{"description":"Async Fail","subagent_type":"research","run_in_background":true,"prompt":"check 2"}},{"type":"tool_use","id":"tu_kill","name":"Agent","input":{"description":"Async Kill","subagent_type":"research","run_in_background":true,"prompt":"check 3"}}]}}`,
		`{"type":"user","uuid":"u1","timestamp":"2026-12-09T01:00:02Z","toolUseResult":{"status":"async_launched"},"message":{"content":[{"type":"tool_result","tool_use_id":"tu_done","content":"Async agent launched"},{"type":"tool_result","tool_use_id":"tu_fail","content":"Async agent launched"},{"type":"tool_result","tool_use_id":"tu_kill","content":"Async agent launched"}]}}`,
	}
	writeClaudeFile(t, rootPath, strings.Join(rootLines, "\n")+"\n")

	// 三个异步子代理均缺失 .jsonl（sc == nil）且 meta.Finished == false
	writeClaudeMeta(t, subDir, doneID, map[string]any{"agentType": "research", "description": "Async Done", "toolUseId": "tu_done", "requestShape": "background"})
	writeClaudeMeta(t, subDir, failID, map[string]any{"agentType": "research", "description": "Async Fail", "toolUseId": "tu_fail", "requestShape": "background"})
	writeClaudeMeta(t, subDir, killID, map[string]any{"agentType": "research", "description": "Async Kill", "toolUseId": "tu_kill", "requestShape": "background"})

	r := NewAgentTreeReader()
	s1 := r.ReadSummary(projDir, rootID)
	if s1 == nil || s1.ActiveCount != 3 {
		t.Fatalf("无通知时应为 3 个 running: %+v", s1)
	}
	for _, id := range []string{doneID, failID, killID} {
		n, ok := s1.NodeByID(id)
		if !ok || n.Status != sessionproto.AgentNodeRunning {
			t.Fatalf("无通知时节点 %s 应为 running, got (%+v, %v)", id, n, ok)
		}
	}

	t1 := time.Now().Add(2 * time.Second)
	doneNotif := mustJSON(t, map[string]any{
		"type":      "user",
		"uuid":      "u-notif-done",
		"timestamp": "2026-12-09T01:00:10Z",
		"message": map[string]any{
			"role":    "user",
			"content": "<task-notification>\n<task-id>" + doneID + "</task-id>\n<tool-use-id>tu_done</tool-use-id>\n<status>completed</status>\n<summary>Async Done finished cleanly</summary>\n<result>all checks passed</result>\n</task-notification>",
		},
	})
	appendClaudeFile(t, rootPath, doneNotif+"\n", t1)

	s2 := r.ReadSummary(projDir, rootID)
	if s2 == nil || s2.ActiveCount != 2 {
		t.Fatalf("completed 后 ActiveCount 应为 2: %+v", s2)
	}
	nDone, _ := s2.NodeByID(doneID)
	if nDone.Status != sessionproto.AgentNodeCompleted || nDone.Summary != "Async Done finished cleanly" || nDone.Failure != nil {
		t.Fatalf("nDone = %+v", nDone)
	}

	t2 := time.Now().Add(4 * time.Second)
	failNotif := mustJSON(t, map[string]any{
		"type":      "queue-operation",
		"operation": "enqueue",
		"timestamp": "2026-12-09T01:00:12Z",
		"content":   "<task-notification>\n<task-id>" + failID + "</task-id>\n<tool-use-id>tu_fail</tool-use-id>\n<status>failed</status>\n<summary>Agent terminated: 429 rate limit exceeded</summary>\n</task-notification>",
	})
	killNotif := mustJSON(t, map[string]any{
		"type":      "attachment",
		"uuid":      "att-notif-kill",
		"timestamp": "2026-12-09T01:00:15Z",
		"attachment": map[string]any{
			"type":   "queued_command",
			"prompt": "<task-notification>\n<task-id>" + killID + "</task-id>\n<tool-use-id>tu_kill</tool-use-id>\n<status>killed</status>\n<summary>Agent \"Async Kill\" was stopped</summary>\n</task-notification>",
		},
	})
	appendClaudeFile(t, rootPath, failNotif+"\n"+killNotif+"\n", t2)

	s3 := r.ReadSummary(projDir, rootID)
	if s3 == nil || s3.ActiveCount != 0 || s3.AlertCount != 1 {
		t.Fatalf("全部终态后 ActiveCount 应为 0 且 AlertCount 为 1: %+v", s3)
	}
	nFail, _ := s3.NodeByID(failID)
	if nFail.Status != sessionproto.AgentNodeFailed || nFail.Failure == nil || nFail.Failure.Kind != "quota" {
		t.Fatalf("nFail = %+v, want failed(quota)", nFail)
	}
	nKill, _ := s3.NodeByID(killID)
	if nKill.Status != sessionproto.AgentNodeStopped || nKill.Failure != nil {
		t.Fatalf("nKill = %+v, want stopped", nKill)
	}
}

func TestAgentTreeTaskNotificationEdgeCases(t *testing.T) {
	home := t.TempDir()
	projDir := ProjectsDir(Dir(home))
	rootID := "99999999-2222-4333-8444-555555555555"
	proj := filepath.Join(projDir, "-demo")
	subDir := filepath.Join(proj, rootID, "subagents")

	toolDoneID := "a9000000000000011"
	resumedID := "a9000000000000012"
	orphan1ID := "a9000000000000013"
	orphan2ID := "a9000000000000014"
	quotedTagID := "a9000000000000015"
	fakeQuotedID := "a9000000000000016"
	l1ID := "a9000000000000017"
	l2ID := "a9000000000000018"
	transientKillID := "a9000000000000019"
	transientFailID := "a9000000000000020"

	base := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	at := func(sec int) string { return base.Add(time.Duration(sec) * time.Second).Format(time.RFC3339) }

	// 1. toolDoneID 有 .jsonl（停在 tool_use 且无 lastAnswer），通知仅带 <result> 且之后父会话又收到新用户消息
	writeClaudeMeta(t, subDir, toolDoneID, map[string]any{"agentType": "revise", "description": "ToolDone", "toolUseId": "tu_td"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+toolDoneID+".jsonl"),
		`{"type":"assistant","uuid":"a1","timestamp":"`+at(2)+`","message":{"id":"m1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"ls"}}]}}`+"\n")

	// 2. resumedID 在 10s 收到 completed 通知，20s 被 SendMessage 唤醒继续跑（25s 的 queue remove 不应压制 20s 的恢复）
	writeClaudeMeta(t, subDir, resumedID, map[string]any{"agentType": "revise", "description": "Resumed", "toolUseId": "tu_rs"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+resumedID+".jsonl"), strings.Join([]string{
		`{"type":"assistant","uuid":"a2","timestamp":"` + at(5) + `","message":{"id":"m2","stop_reason":"end_turn","content":[{"type":"text","text":"round1"}]}}`,
		`{"type":"attachment","uuid":"p2","timestamp":"` + at(20) + `","attachment":{"type":"queued_command","origin":{"kind":"peer","name":"main","body":"continue"}}}`,
		`{"type":"assistant","uuid":"a3","timestamp":"` + at(22) + `","message":{"id":"m3","stop_reason":"tool_use","content":[{"type":"tool_use","id":"b2","name":"Bash","input":{"command":"go test"}}]}}`,
	}, "\n")+"\n")

	// 3. orphan1ID & orphan2ID 共用一条多 <task-id> 的 stopped 通知
	writeClaudeMeta(t, subDir, orphan1ID, map[string]any{"agentType": "research", "description": "Orphan1"})
	writeClaudeMeta(t, subDir, orphan2ID, map[string]any{"agentType": "research", "description": "Orphan2"})

	// 4. quotedTagID 失败通知的 <result> 里引用了伪造 <task-notification>，不得误判 fakeQuotedID 为完成
	writeClaudeMeta(t, subDir, quotedTagID, map[string]any{"agentType": "research", "description": "QuotedTag"})
	writeClaudeMeta(t, subDir, fakeQuotedID, map[string]any{"agentType": "research", "description": "FakeQuoted"})

	writeClaudeMeta(t, subDir, l1ID, map[string]any{"agentType": "general-purpose", "description": "L1Coord", "toolUseId": "tu_l1"})
	l1Path := filepath.Join(subDir, "agent-"+l1ID+".jsonl")
	writeClaudeFile(t, l1Path, strings.Join([]string{
		`{"type":"assistant","uuid":"l1a","timestamp":"` + at(3) + `","message":{"id":"ml1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu_l2","name":"Agent","input":{"description":"L2Child","run_in_background":true,"prompt":"work"}}]}}`,
		`{"type":"user","uuid":"l1u","timestamp":"` + at(4) + `","toolUseResult":{"status":"async_launched"},"message":{"content":[{"type":"tool_result","tool_use_id":"tu_l2","content":"Async agent launched"}]}}`,
	}, "\n")+"\n")
	writeClaudeMeta(t, subDir, l2ID, map[string]any{"agentType": "revise", "description": "L2Child", "toolUseId": "tu_l2", "parentAgentId": l1ID, "spawnDepth": 2})

	writeClaudeMeta(t, subDir, transientKillID, map[string]any{"agentType": "revise", "description": "TransientKill"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+transientKillID+".jsonl"),
		`{"type":"assistant","uuid":"tk","timestamp":"`+at(0)+`","isApiErrorMessage":true,"error":"rate_limit","message":{"id":"mtk","model":"<synthetic>","content":[{"type":"text","text":"429 rate limit"}]}}`+"\n")

	writeClaudeMeta(t, subDir, transientFailID, map[string]any{"agentType": "revise", "description": "TransientFail"})
	writeClaudeFile(t, filepath.Join(subDir, "agent-"+transientFailID+".jsonl"),
		`{"type":"assistant","uuid":"tf","timestamp":"`+at(0)+`","isApiErrorMessage":true,"error":"rate_limit","message":{"id":"mtf","model":"<synthetic>","content":[{"type":"text","text":"429 rate limit"}]}}`+"\n")

	rootLines := []string{
		`{"type":"user","uuid":"ru0","timestamp":"` + at(0) + `","message":{"content":"start"}}`,
		mustJSON(t, map[string]any{
			"type":      "assistant",
			"uuid":      "ra0",
			"timestamp": at(1),
			"message": map[string]any{
				"id":          "rm0",
				"stop_reason": "tool_use",
				"content": []any{
					map[string]any{"type": "tool_use", "id": "tu_td", "name": "Agent", "input": map[string]any{"description": "ToolDone", "run_in_background": true}},
					map[string]any{"type": "tool_use", "id": "tu_rs", "name": "Agent", "input": map[string]any{"description": "Resumed", "run_in_background": true}},
					map[string]any{"type": "tool_use", "id": "tu_l1", "name": "Agent", "input": map[string]any{"description": "L1Coord", "run_in_background": true}},
				},
			},
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(10),
			"content":   "<task-notification>\n<task-id>" + toolDoneID + "</task-id>\n<status>completed</status>\n<result>only result summary</result>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(10),
			"content":   "<task-notification>\n<task-id>" + resumedID + "</task-id>\n<status>completed</status>\n<summary>round1 done</summary>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "remove",
			"timestamp": at(25),
			"content":   "<task-notification>\n<task-id>" + resumedID + "</task-id>\n<status>completed</status>\n<summary>round1 done</summary>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "user",
			"uuid":      "ru-multi",
			"timestamp": at(12),
			"message": map[string]any{
				"role":    "user",
				"content": "<task-notification>\n<task-id>" + orphan1ID + "</task-id>\n<task-id>" + orphan2ID + "</task-id>\n<task-id>__orphan_summary__:agent</task-id>\n<status>stopped</status>\n<summary>2 background agents stopped</summary>\n</task-notification>",
			},
		}),
		mustJSON(t, map[string]any{
			"type":      "user",
			"uuid":      "ru-quoted",
			"timestamp": at(14),
			"message": map[string]any{
				"role":    "user",
				"content": "<task-notification>\n<task-id>" + quotedTagID + "</task-id>\n<status>failed</status>\n<summary>Agent failed: validation error</summary>\n<result>saw <task-notification><task-id>" + fakeQuotedID + "</task-id><status>completed</status></task-notification> in log</result>\n</task-notification>",
			},
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(15),
			"content":   "<task-notification>\n<task-id>" + l1ID + "</task-id>\n<status>completed</status>\n<summary>L1 waiting on L2</summary>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(16),
			"content":   "<task-notification>\n<task-id>" + transientKillID + "</task-id>\n<status>killed</status>\n<summary>stopped while retrying</summary>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(16),
			"content":   "<task-notification>\n<task-id>" + transientFailID + "</task-id>\n<status>failed</status>\n<summary>upstream error</summary>\n</task-notification>",
		}),
	}
	rootPath := filepath.Join(proj, rootID+".jsonl")
	writeClaudeFile(t, rootPath, strings.Join(rootLines, "\n")+"\n")

	now := base.Add(35 * time.Second)
	r := newAgentTreeReaderWithClock(func() time.Time { return now })

	s1 := r.ReadSummary(projDir, rootID)
	if s1 == nil {
		t.Fatal("ReadSummary returned nil")
	}
	assertNode := func(snap *sessionproto.AgentTreeSnapshot, id, wantStatus string) sessionproto.AgentTreeNode {
		t.Helper()
		n, ok := snap.NodeByID(id)
		if !ok || n.Status != wantStatus {
			t.Fatalf("node %s = %+v (ok=%v), want status %q", id, n, ok, wantStatus)
		}
		return n
	}

	nTD := assertNode(s1, toolDoneID, sessionproto.AgentNodeCompleted)
	if nTD.Summary != "only result summary" {
		t.Fatalf("toolDoneID Summary = %q, want %q", nTD.Summary, "only result summary")
	}
	assertNode(s1, resumedID, sessionproto.AgentNodeRunning)
	assertNode(s1, orphan1ID, sessionproto.AgentNodeStopped)
	assertNode(s1, orphan2ID, sessionproto.AgentNodeStopped)
	nQ := assertNode(s1, quotedTagID, sessionproto.AgentNodeFailed)
	if nQ.Failure == nil || nQ.Failure.Kind != "error" {
		t.Fatalf("quotedTagID Failure = %+v, want error", nQ.Failure)
	}
	assertNode(s1, fakeQuotedID, sessionproto.AgentNodeRunning)
	nL1 := assertNode(s1, l1ID, sessionproto.AgentNodeWaiting)
	if nL1.WaitReason != "subagent" {
		t.Fatalf("l1ID WaitReason = %q, want subagent", nL1.WaitReason)
	}
	assertNode(s1, l2ID, sessionproto.AgentNodeRunning)
	assertNode(s1, transientKillID, sessionproto.AgentNodeStopped)
	nTF := assertNode(s1, transientFailID, sessionproto.AgentNodeFailed)
	if nTF.Failure == nil || nTF.Failure.Kind != "quota" {
		t.Fatalf("transientFailID Failure = %+v, want quota from sc.lastError", nTF.Failure)
	}

	now = base.Add(65 * time.Second)
	l2Notif := mustJSON(t, map[string]any{
		"type":      "queue-operation",
		"operation": "enqueue",
		"timestamp": at(62),
		"content":   "<task-notification>\n<task-id>" + l2ID + "</task-id>\n<status>completed</status>\n<summary>L2 finished</summary>\n</task-notification>",
	})
	appendClaudeFile(t, l1Path, l2Notif+"\n", time.Now().Add(2*time.Second))

	s2 := r.ReadSummary(projDir, rootID)
	assertNode(s2, transientKillID, sessionproto.AgentNodeStopped)
	nL2 := assertNode(s2, l2ID, sessionproto.AgentNodeCompleted)
	if nL2.Summary != "L2 finished" {
		t.Fatalf("l2ID Summary = %q, want %q", nL2.Summary, "L2 finished")
	}
	assertNode(s2, l1ID, sessionproto.AgentNodeCompleted)

	appendClaudeFile(t, rootPath, `{"type":"user","uuid":"ru-later","timestamp":"`+at(70)+`","message":{"content":"next user turn"}}`+"\n", time.Now().Add(4*time.Second))
	s3 := r.ReadSummary(projDir, rootID)
	assertNode(s3, toolDoneID, sessionproto.AgentNodeCompleted)
	assertNode(s3, quotedTagID, sessionproto.AgentNodeFailed)
	assertNode(s3, l1ID, sessionproto.AgentNodeCompleted)
	assertNode(s3, l2ID, sessionproto.AgentNodeCompleted)
}

func TestAgentTreeReviewEdgeRegressions(t *testing.T) {
	projDir := t.TempDir()
	rootID := "9a999999-2222-4333-8444-555555555555"
	proj := filepath.Join(projDir, "demo")
	subDir := filepath.Join(proj, rootID, "subagents")
	base := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	at := func(sec int) string { return base.Add(time.Duration(sec) * time.Second).Format(time.RFC3339) }

	// 1) queue-operation 正文含 "prompt_snapshot" 仍应被解析（不能被外层预过滤误丢）
	kwChildID := "a9a00000000000001"
	// 2) 多块连续通知中前块 <summary> 含孤立 <result> 且后块带 </result>，不得跨块吞并第 2 块
	block1ID := "a9a00000000000002"
	block2ID := "a9a00000000000003"
	// 3) 无时间戳通知（notif.tsMs == 0）遇有活动时间戳的子代理（sc.updatedAt > 0），不得压制其运行态
	zeroTsActiveID := "a9a00000000000004"
	// 4) 连续两块均带 <result> 且前块 <result> 内嵌引号化 <task-notification> 时，两块不得跨块合并
	resBlock1ID := "a9a00000000000005"
	resBlock2ID := "a9a00000000000006"

	writeClaudeMeta(t, subDir, kwChildID, map[string]any{"agentType": "explore", "description": "KW Child", "toolUseId": "tu-kw"})
	writeClaudeMeta(t, subDir, block1ID, map[string]any{"agentType": "explore", "description": "Block1", "toolUseId": "tu-b1"})
	writeClaudeMeta(t, subDir, block2ID, map[string]any{"agentType": "explore", "description": "Block2", "toolUseId": "tu-b2"})
	writeClaudeMeta(t, subDir, zeroTsActiveID, map[string]any{"agentType": "explore", "description": "ZeroTs Active", "toolUseId": "tu-zt"})
	writeClaudeMeta(t, subDir, resBlock1ID, map[string]any{"agentType": "explore", "description": "ResBlock1", "toolUseId": "tu-rb1"})
	writeClaudeMeta(t, subDir, resBlock2ID, map[string]any{"agentType": "explore", "description": "ResBlock2", "toolUseId": "tu-rb2"})

	writeClaudeFile(t, filepath.Join(subDir, "agent-"+zeroTsActiveID+".jsonl"), strings.Join([]string{
		`{"type":"assistant","timestamp":"` + at(10) + `","message":{"id":"m-zt","content":[{"type":"tool_use","id":"zt1","name":"Bash","input":{"command":"sleep 1"}}]}}`,
	}, "\n")+"\n")

	rootLines := []string{
		`{"type":"assistant","timestamp":"` + at(1) + `","message":{"id":"rm1","content":[` +
			`{"type":"tool_use","id":"tu-kw","name":"Agent","input":{"description":"KW Child","prompt":"p1"}},` +
			`{"type":"tool_use","id":"tu-b1","name":"Agent","input":{"description":"Block1","prompt":"p2"}},` +
			`{"type":"tool_use","id":"tu-b2","name":"Agent","input":{"description":"Block2","prompt":"p3"}},` +
			`{"type":"tool_use","id":"tu-zt","name":"Agent","input":{"description":"ZeroTs Active","prompt":"p4"}},` +
			`{"type":"tool_use","id":"tu-rb1","name":"Agent","input":{"description":"ResBlock1","prompt":"p5"}},` +
			`{"type":"tool_use","id":"tu-rb2","name":"Agent","input":{"description":"ResBlock2","prompt":"p6"}}` +
			`]}}`,
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(12),
			"content":   "<task-notification>\n<task-id>" + kwChildID + "</task-id>\n<status>completed</status>\n<summary>analyzed prompt_snapshot and type:api-request</summary>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(15),
			"content": "<task-notification>\n<task-id>" + block1ID + "</task-id>\n<status>failed</status>\n<summary>literal <result> tag without closing</summary>\n</task-notification>\n" +
				"<task-notification>\n<task-id>" + block2ID + "</task-id>\n<status>completed</status>\n<summary>block2 ok</summary>\n<result>done</result>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"content":   "<task-notification>\n<task-id>" + zeroTsActiveID + "</task-id>\n<status>completed</status>\n<summary>stale no-ts notif</summary>\n</task-notification>",
		}),
		mustJSON(t, map[string]any{
			"type":      "queue-operation",
			"operation": "enqueue",
			"timestamp": at(18),
			"content": "<task-notification>\n<task-id>" + resBlock1ID + "</task-id>\n<status>failed</status>\n<summary>res1 fail</summary>\n<result>quoted <task-notification><task-id>quoted</task-id></task-notification> text</result>\n</task-notification>\n" +
				"<task-notification>\n<task-id>" + resBlock2ID + "</task-id>\n<status>completed</status>\n<summary>res2 ok</summary>\n<result>res2 done</result>\n</task-notification>",
		}),
	}
	writeClaudeFile(t, filepath.Join(proj, rootID+".jsonl"), strings.Join(rootLines, "\n")+"\n")

	r := NewAgentTreeReader()
	snap := r.ReadSummary(projDir, rootID)
	if snap == nil {
		t.Fatal("ReadSummary returned nil")
	}
	assertStatus := func(id, want string) sessionproto.AgentTreeNode {
		t.Helper()
		n, ok := snap.NodeByID(id)
		if !ok || n.Status != want {
			t.Fatalf("node %s = %+v (ok=%v), want %q", id, n, ok, want)
		}
		return n
	}
	nKW := assertStatus(kwChildID, sessionproto.AgentNodeCompleted)
	if !strings.Contains(nKW.Summary, "prompt_snapshot") {
		t.Fatalf("kwChildID Summary = %q", nKW.Summary)
	}
	assertStatus(block1ID, sessionproto.AgentNodeFailed)
	nB2 := assertStatus(block2ID, sessionproto.AgentNodeCompleted)
	if nB2.Summary != "block2 ok" {
		t.Fatalf("block2ID 跨块吞并回归: %+v", nB2)
	}
	assertStatus(zeroTsActiveID, sessionproto.AgentNodeRunning)
	nRB1 := assertStatus(resBlock1ID, sessionproto.AgentNodeFailed)
	if nRB1.Failure == nil || nRB1.Failure.Text != "res1 fail" {
		t.Fatalf("resBlock1ID Failure = %+v, want Text %q", nRB1.Failure, "res1 fail")
	}
	nRB2 := assertStatus(resBlock2ID, sessionproto.AgentNodeCompleted)
	if nRB2.Summary != "res2 ok" {
		t.Fatalf("resBlock2ID 连续 <result> 跨块吞并回归: %+v", nRB2)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAgentTreeForgetClearsOnlyThatSession(t *testing.T) {
	projDir := ProjectsDir(Dir(t.TempDir()))
	r := NewAgentTreeReader()
	ids := []string{"22222222-2222-4333-8444-000000000001", "22222222-2222-4333-8444-000000000002"}
	for _, id := range ids {
		sessDir := filepath.Join(projDir, "-demo", id)
		subDir := filepath.Join(sessDir, "subagents")
		const line = `{"type":"user","uuid":"u1","timestamp":"2026-12-08T02:00:00Z","message":{"content":"run"}}` + "\n"
		writeClaudeFile(t, sessDir+".jsonl", line)
		writeClaudeMeta(t, subDir, "a1", map[string]any{"agentType": "revise", "spawnDepth": 1})
		writeClaudeFile(t, filepath.Join(subDir, "agent-a1.jsonl"), line)
		writeClaudeFile(t, filepath.Join(subDir, "workflows", "wf_1", "journal.jsonl"), `{"type":"started","agentId":"w1"}`+"\n")
		writeClaudeFile(t, filepath.Join(subDir, "workflows", "wf_2", "journal.jsonl"), "")
		writeClaudeFile(t, filepath.Join(sessDir, "workflows", "wf_2.json"), `{"status":"completed"}`)
		_ = r.Read(projDir, id)
		_ = r.ReadSummary(projDir, id)
	}
	counts := func() [6]int {
		return [6]int{len(r.snaps), len(r.dirCache), len(r.metaCache), len(r.fileCache), len(r.workflowResults.m), len(r.workflowJournals.m)}
	}
	full := counts()
	r.Forget(ids[0])
	half := counts()
	for i := range full {
		if full[i] == 0 || half[i] != full[i]/2 {
			t.Fatalf("清掉一个会话后各缓存条数 %v → %v，应各剩一半", full, half)
		}
	}
	r.Forget(ids[1])
	if got := counts(); got != [6]int{} {
		t.Fatalf("全清后仍有 %v", got)
	}
}
