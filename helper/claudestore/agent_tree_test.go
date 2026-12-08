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

	// L2 running（正在执行 Bash 工具）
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

	// L2 completed（带超长汇报文本）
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

	// L2 failed（API 429 配额错误）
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

	// L2 stopped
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
	// 文件未变化时命中缓存，不重建
	_ = r.ReadSummary(projDir, rootID)
	if r.rebuilds != 1 {
		t.Fatalf("expected cache hit, rebuilds=%d", r.rebuilds)
	}

	// 原地覆写 meta.json 为 finished:true 并追加 jsonl 回复，缓存应立即失效并增量读出最终摘要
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

	// 1. 按嵌套节点的 toolUseId 查找
	f1, ok, err := FindSubagent(projDir, "toolu_nested", "", []string{rootID})
	if err != nil || !ok || f1.Path != l2Path || f1.Meta.AgentID != l2ID {
		t.Fatalf("FindSubagent(toolUse) = (%+v, %v, %v)", f1, ok, err)
	}
	// 2. 按规范 agentID 作为 toolUse+hint 直开（执行树看板点击路径）
	f2, ok, err := FindSubagent(projDir, l2ID, l2ID, []string{rootID})
	if err != nil || !ok || f2.Path != l2Path || f2.Meta.AgentID != l2ID || f2.Meta.Description != "Nested Child" {
		t.Fatalf("FindSubagent(canonical both) = (%+v, %v, %v)", f2, ok, err)
	}
	// 3. 仅按规范 agentID 作为 toolUse 查找
	f3, ok, err := FindSubagent(projDir, l2ID, "", []string{rootID})
	if err != nil || !ok || f3.Path != l2Path || f3.Meta.AgentID != l2ID {
		t.Fatalf("FindSubagent(canonical toolUse) = (%+v, %v, %v)", f3, ok, err)
	}
	// 4. toolUse 与 hint 指向不同调用时不误配
	if _, ok, err := FindSubagent(projDir, "toolu_other", l2ID, []string{rootID}); err != nil || ok {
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
	// 末尾无换行符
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

	// 随后新建根 .jsonl：给 doneID 同步结果、给 errID 报错结果、并在 04:01:00Z 写入中断事件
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

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
