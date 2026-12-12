package conv

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestAgentTreeDirectOpenAndCanonicalMerge(t *testing.T) {
	const (
		rootSID  = "10000000-0000-4000-8000-000000000001"
		coordID  = "10000000-0000-4000-8000-000000000002"
		l2ID     = "10000000-0000-4000-8000-000000000003"
		killedID = "10000000-0000-4000-8000-000000000004"
		failedID = "10000000-0000-4000-8000-000000000005"
		outsider = "99999999-0000-4000-8000-000000000099"
	)

	treeSnap := &sessionproto.AgentTreeSnapshot{
		SessionID: rootSID,
		Nodes: []sessionproto.AgentTreeNode{
			{ID: coordID, ParentID: rootSID, Depth: 1, TypeName: "DeepCoder", Role: "Coordinator", Label: "Coordinator", Status: sessionproto.AgentNodeWaiting, WaitReason: "subagent"},
			{ID: l2ID, ParentID: coordID, Depth: 2, TypeName: "DeepCoderWorkerL0", Role: "Layer 0 Worker", Label: "Layer 0 Worker", Model: "gemini-4-neon-high", Status: sessionproto.AgentNodeRunning},
			{ID: killedID, ParentID: coordID, Depth: 2, TypeName: "DeepCoderImprovementWorker", Role: "Killed Worker", Label: "Killed Worker", Status: sessionproto.AgentNodeKilled, Killed: true},
			{ID: failedID, ParentID: coordID, Depth: 2, TypeName: "DeepCoderImprovementWorker", Role: "Failed Worker", Label: "Failed Worker", Status: sessionproto.AgentNodeFailed, Failure: &sessionproto.AgentFailure{Kind: "error", Text: "boom"}},
		},
		TotalNodes:  4,
		ActiveCount: 1,
	}

	var fileSynced atomic.Bool
	deps := Deps{
		Store: SessionStore{
			Subagent: func(req SubagentRequest) (SubagentResult, error) {
				aid := req.AgentID
				if aid == "" && req.ToolUse == "call-l2" {
					aid = l2ID
				}
				if aid == "" {
					aid = req.ToolUse
				}
				meta := SubagentMeta{AgentID: aid}
				var evs []SubagentEvent
				if aid == l2ID && fileSynced.Load() {
					evs = []SubagentEvent{
						{
							Type: "assistant",
							Message: transcript.Message{
								ID: "m-disk-1",
								Content: transcript.Content{Blocks: []transcript.Block{
									{Type: "tool_use", ID: "raw-call-1", Name: "read_file", Input: json.RawMessage(`{"Path":"/tmp/foo.go"}`)},
								}},
							},
						},
						{
							Type: "user",
							Message: transcript.Message{
								Content: transcript.Content{Blocks: []transcript.Block{
									{Type: "tool_result", ToolUseID: "raw-call-1", Content: transcript.Content{Text: "ok"}},
								}},
							},
						},
					}
				}
				return SubagentResult{File: "/tmp/" + aid + ".jsonl", Meta: meta, Offset: 100, Line: 2, IdleMs: 5000, Events: evs}, nil
			},
		},
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				AgentTree: func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
					if session == rootSID {
						return treeSnap
					}
					return nil
				},
			},
		},
		Poll: PollConfig{AgentTree: 20 * time.Millisecond, AgentTreeWatch: 20 * time.Millisecond},
	}

	h, c, l := newAgentTreeTestConv(t, rootSID, deps)
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": rootSID, "harness": sessionproto.HarnessAgy, "options": map[string]any{"lean_steps": true}})

	// 1. 越权 UUID 直开应拒绝（且英文端出英文）
	if _, err := h.m.Request(1, "conv.subagent", mustJSON(t, map[string]any{"conv": "a", "tool_use_id": outsider, "watch": true})); err == nil {
		t.Fatal("越权 UUID 直开应返回错误")
	} else if en := locales.Said(err, "en"); strings.Contains(en, "成员不在") || en == "" {
		t.Fatalf("errSubagentNotInTree 未国际化: %q", en)
	}

	// 2. 直开 L2/L3 已终止与已报错节点，不得误判为 running 或 completed
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": killedID, "watch": true})
	waitFor(t, "killed 节点状态就绪", func() bool {
		_, last := h.subagentView(1, killedID)
		return last["loaded"] == true
	})
	_, killedLast := h.subagentView(1, killedID)
	if killedLast["state"] != sessionproto.SubagentStopped || killedLast["running"] != false {
		t.Fatalf("killed 节点状态 = %v, want stopped & !running", killedLast)
	}

	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": failedID, "watch": true})
	waitFor(t, "failed 节点状态就绪", func() bool {
		_, last := h.subagentView(1, failedID)
		return last["loaded"] == true
	})
	_, failedLast := h.subagentView(1, failedID)
	if failedLast["state"] != sessionproto.SubagentFailed || failedLast["running"] != false {
		t.Fatalf("failed 节点状态 = %v, want failed & !running", failedLast)
	}

	// 3. 早开 callID 后关联到规范 AgentID，与客户端 2 按 UUID 同开共享实时流及 <agentID>: 前缀去重
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "call-l2", "watch": true})
	h.call(2, "conv.subagent", map[string]any{"conv": "b", "tool_use_id": l2ID, "watch": true})
	waitFor(t, "规范键合并完成", func() bool {
		v, _ := c.Call(func() (any, error) {
			l1 := c.subagents.resolveLog("call-l2")
			l2 := c.subagents.resolveLog(l2ID)
			return l1 != nil && l1 == l2 && l1.key == l2ID && len(l1.watchers) == 2, nil
		})
		return v == true
	})

	// 注入带 <l2ID>:<rawCallID> 前缀的 agybridge 实时子代理事件
	h.feed(c, l,
		`{"type":"assistant","parent_tool_use_id":"`+l2ID+`","message":{"id":"agy-sub-1","content":[{"type":"tool_use","id":"`+l2ID+`:raw-call-1","name":"read_file","input":{"Path":"/tmp/foo.go"}}]}}`,
		`{"type":"user","parent_tool_use_id":"`+l2ID+`","message":{"content":[{"type":"tool_result","tool_use_id":"`+l2ID+`:raw-call-1","content":"ok"}]}}`,
	)
	items1, _ := h.subagentView(1, "call-l2")
	items2, _ := h.subagentView(2, l2ID)
	if len(items1) != 1 || len(items2) != 1 {
		t.Fatalf("双端共享实时流失败: c1=%d c2=%d", len(items1), len(items2))
	}

	// conv.tool_detail 按 callID 与 UUID 均应命中
	var convKey string
	_, _ = c.Call(func() (any, error) { convKey = c.ID; return nil, nil })
	for _, subKey := range []string{"call-l2", l2ID} {
		res, err := h.m.Request(1, "conv.tool_detail", mustJSON(t, map[string]any{
			"key": convKey, "subagent_id": subKey, "step_id": l2ID + ":raw-call-1",
		}))
		if err != nil {
			t.Fatalf("conv.tool_detail(%s) err = %v", subKey, err)
		}
		if res.(toolDetailReply).Text == "" {
			t.Fatalf("conv.tool_detail(%s) returned empty text", subKey)
		}
	}

	// 磁盘追上（不带前缀 raw-call-1）：实时事件应剥离 <l2ID>: 前缀后被去重清理，不重复计工具数
	fileSynced.Store(true)
	_, _ = c.Call(func() (any, error) {
		c.subagents.readNow(c.subagents.resolveLog(l2ID))
		return nil, nil
	})
	waitFor(t, "前缀去重清理 liveEvents", func() bool {
		v, _ := c.Call(func() (any, error) {
			return len(c.subagents.resolveLog(l2ID).t.liveEvents), nil
		})
		return v == 0
	})
	_, l2Last := h.subagentView(2, l2ID)
	if l2Last["tool_uses"] != 1.0 {
		t.Fatalf("去重后 tool_uses = %v, want 1", l2Last["tool_uses"])
	}
}

func TestActiveBackgroundCountDeduplicatedByAgentID(t *testing.T) {
	const (
		rootSID = "20000000-0000-4000-8000-000000000001"
		coordID = "20000000-0000-4000-8000-000000000002"
		l0ID    = "20000000-0000-4000-8000-000000000003"
		swarmW1 = "20000000-0000-4000-8000-000000000004"
	)

	treeSnap := &sessionproto.AgentTreeSnapshot{
		SessionID: rootSID,
		Nodes: []sessionproto.AgentTreeNode{
			{ID: coordID, ParentID: rootSID, Depth: 1, Status: sessionproto.AgentNodeWaiting, WaitReason: "subagent"},
			{ID: l0ID, ParentID: coordID, Depth: 2, Status: sessionproto.AgentNodeRunning},
			{ID: swarmW1, ParentID: rootSID, Depth: 1, Status: sessionproto.AgentNodeRunning, SwarmMember: true},
		},
		TotalNodes:  3,
		ActiveCount: 2,
	}
	swarmSnap := &sessionproto.SwarmSnapshot{
		SessionID:    rootSID,
		WorkingCount: 1,
		Members: []sessionproto.SwarmMemberDetail{
			{Name: "w1", Role: "worker", Status: "working", ConversationID: swarmW1},
		},
	}

	deps := Deps{
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				Swarm: func(string) *sessionproto.SwarmSnapshot { return swarmSnap },
				AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
					return treeSnap
				},
			},
		},
		Poll: PollConfig{Swarm: 20 * time.Millisecond, AgentTree: 20 * time.Millisecond},
	}
	h, c, l := newAgentTreeTestConv(t, rootSID, deps)
	h.feed(c, l,
		`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"bash-1","task_type":"local_bash","description":"build"},{"task_id":"`+coordID+`","task_type":"local_agent","description":"DeepCoder"},{"task_id":"`+swarmW1+`","task_type":"local_agent","description":"Swarm w1"}]}`,
		`{"type":"system","subtype":"task_started","task_id":"bash-1","task_type":"local_bash","description":"build"}`,
		`{"type":"system","subtype":"task_started","task_id":"`+coordID+`","task_type":"local_agent","description":"DeepCoder"}`,
		`{"type":"system","subtype":"task_started","task_id":"`+swarmW1+`","task_type":"local_agent","description":"Swarm w1"}`,
	)
	waitFor(t, "执行树与 swarm 同步并去重计数", func() bool {
		v, _ := c.Call(func() (any, error) {
			return c.agentTree.snap != nil && c.swarm.state != nil, nil
		})
		return v == true
	})

	// 预期去重结果：bash-1 (1 非代理) + {l0ID, swarmW1} (2 在跑代理) = 3
	v, _ := c.Call(func() (any, error) { return c.activeBackgroundCount(), nil })
	if v != 3 {
		t.Fatalf("activeBackgroundCount = %v, want 3", v)
	}
}

func TestAgentTreeHistoryStopsPollingAndWakesFromAway(t *testing.T) {
	synctest.Test(t, testAgentTreeHistoryStopsPollingAndWakesFromAway)
}

func testAgentTreeHistoryStopsPollingAndWakesFromAway(t *testing.T) {
	const rootSID = "30000000-0000-4000-8000-000000000001"
	const childID = "30000000-0000-4000-8000-000000000002"

	var reads atomic.Int32
	deps := Deps{
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				AgentTree: func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
					reads.Add(1)
					return &sessionproto.AgentTreeSnapshot{
						SessionID:  rootSID,
						Nodes:      []sessionproto.AgentTreeNode{{ID: childID, ParentID: rootSID, Depth: 1, Status: sessionproto.AgentNodeCompleted}},
						TotalNodes: 1,
					}
				},
			},
		},
		Poll: PollConfig{AgentTree: 20 * time.Millisecond, AgentTreeIdle: 20 * time.Millisecond},
	}

	h := newAgentTreeHarness(t, deps)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": rootSID, "harness": sessionproto.HarnessAgy})
	c := h.conv(1, "a")

	// 无进程历史会话：首读完成后自动停轮询
	waitFor(t, "首读完成且停止定时轮询", func() bool {
		v, _ := c.Call(func() (any, error) {
			return c.agentTree.loadedOnce && !c.agentTree.reading && c.agentTree.timer == nil, nil
		})
		return v == true
	})
	synctest.Wait()
	countAfterLoad := reads.Load()
	time.Sleep(80 * time.Millisecond)
	synctest.Wait()
	if got := reads.Load(); got != countAfterLoad {
		t.Fatalf("历史会话无进程不应继续轮询: before=%d after=%d", countAfterLoad, got)
	}

	// 外部占用（blocked）下切后台暂停、切前台立即唤醒刷新
	_, _ = c.Call(func() (any, error) {
		c.blocked = true
		c.agentTree.syncPoll()
		return nil, nil
	})
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": true}})
	waitFor(t, "切后台暂停轮询", func() bool {
		v, _ := c.Call(func() (any, error) { return c.agentTree.timer == nil && !c.agentTree.reading, nil })
		return v == true
	})
	beforeWake := reads.Load()
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": false}})
	synctest.Wait()
	if reads.Load() <= beforeWake {
		t.Fatal("切回前台没有立即刷新执行树")
	}
}

func TestAgentTreeMessageRPCAndDeterministicCap(t *testing.T) {
	const rootSID = "40000000-0000-4000-8000-000000000001"
	const nodeID = "40000000-0000-4000-8000-000000000002"

	deps := Deps{
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
					return &sessionproto.AgentTreeSnapshot{
						SessionID:  rootSID,
						Nodes:      []sessionproto.AgentTreeNode{{ID: nodeID, ParentID: rootSID, Depth: 1, Label: "Worker", Status: sessionproto.AgentNodeCompleted}},
						TotalNodes: 1,
					}
				},
				ReadAgentTreeMessage: func(sessions []string, nid, mid string) (sessionproto.AgentTreeMessageContent, error) {
					if !slices.Contains(sessions, rootSID) || nid != nodeID {
						return sessionproto.AgentTreeMessageContent{}, errors.New("denied")
					}
					if strings.Contains(mid, "..") {
						return sessionproto.AgentTreeMessageContent{}, errors.New("bad path")
					}
					return sessionproto.AgentTreeMessageContent{ID: mid, NodeID: nid, FromID: nodeID, ToID: rootSID, Content: "full report body"}, nil
				},
			},
		},
	}
	h := newAgentTreeHarness(t, deps)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": rootSID, "harness": sessionproto.HarnessAgy})
	c := h.conv(1, "a")
	var convKey string
	_, _ = c.Call(func() (any, error) { convKey = c.ID; return nil, nil })

	// 客户端 2 未持有该对话，按 key 免持调用 conv.agent_tree_message
	res, err := h.m.Request(2, "conv.agent_tree_message", mustJSON(t, map[string]any{
		"key": convKey, "node_id": nodeID, "message_id": "m-1",
	}))
	if err != nil {
		t.Fatalf("conv.agent_tree_message err = %v", err)
	}
	got := res.(sessionproto.AgentTreeMessageContent)
	if got.Content != "full report body" {
		t.Fatalf("content = %+v", got)
	}
	if _, err := h.m.Request(2, "conv.agent_tree_message", mustJSON(t, map[string]any{
		"key": convKey, "node_id": "99999999-0000-4000-8000-000000000099", "message_id": "m-1",
	})); err == nil {
		t.Fatal("越权节点应被拒绝")
	}

	// 确定性裁剪：超限时优先保留每节点首条 delegate、最新 report 与 error/notice
	var msgs []sessionproto.AgentTreeMessage
	msgs = append(msgs, sessionproto.AgentTreeMessage{ID: "first-del", Kind: "delegate", ToID: nodeID, Timestamp: 1})
	for i := 2; i <= 10; i++ {
		msgs = append(msgs, sessionproto.AgentTreeMessage{ID: "mid", Kind: "message", Timestamp: int64(i)})
	}
	msgs = append(msgs, sessionproto.AgentTreeMessage{ID: "latest-rep", Kind: "report", FromID: nodeID, Timestamp: 11})
	msgs = append(msgs, sessionproto.AgentTreeMessage{ID: "err-1", Kind: "error", Timestamp: 12})
	capped := capAgentTreeMessages(msgs, 4)
	if len(capped) != 4 || capped[0].ID != "first-del" || capped[2].ID != "latest-rep" || capped[3].ID != "err-1" {
		t.Fatalf("capped = %+v", capped)
	}
}

func TestAgentTreeDirectOpenClaudeNonUUIDNode(t *testing.T) {
	const rootSID = "50000000-0000-4000-8000-000000000001"
	const l1ID = "a1000000000000001"
	const l2ID = "a2000000000000002"

	var gotReq SubagentRequest
	deps := Deps{
		Store: SessionStore{
			Subagent: func(req SubagentRequest) (SubagentResult, error) {
				gotReq = req
				return SubagentResult{
					Meta: SubagentMeta{AgentID: l2ID, AgentType: "revise", Description: "Nested L2", Finished: true},
					File: "/tmp/agent-" + l2ID + ".jsonl",
				}, nil
			},
		},
		Harnesses: map[string]*Harness{
			sessionproto.HarnessClaude: {
				AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
					return &sessionproto.AgentTreeSnapshot{
						SessionID: rootSID,
						Nodes: []sessionproto.AgentTreeNode{
							{ID: l1ID, ParentID: rootSID, Depth: 1, Label: "L1", Status: sessionproto.AgentNodeCompleted},
							{ID: l2ID, ParentID: l1ID, Depth: 2, Label: "Nested L2", Status: sessionproto.AgentNodeCompleted},
						},
						TotalNodes: 2,
					}
				},
			},
		},
	}

	h := newAgentTreeHarness(t, deps)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": rootSID, "harness": sessionproto.HarnessClaude})
	c := h.conv(1, "a")
	waitFor(t, "首读完成", func() bool {
		v, _ := c.Call(func() (any, error) { return c.agentTree.loadedOnce, nil })
		return v == true
	})

	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": l2ID, "watch": true})
	waitFor(t, "非 UUID Claude 嵌套节点直开并传递规范 AgentID", func() bool {
		v, _ := c.Call(func() (any, error) {
			l := c.subagents.resolveLog(l2ID)
			return l != nil && l.agentID == l2ID && l.treeNode != nil && l.t.loaded, nil
		})
		return v == true
	})
	if gotReq.AgentID != l2ID {
		t.Fatalf("SubagentRequest.AgentID = %q, want %q", gotReq.AgentID, l2ID)
	}
}

func TestSubagentTranscriptPrefixedToolCountAndPromoteCleanup(t *testing.T) {
	// 1. <agentID>: 前缀工具调用只计 1 次，且同时去重带前缀/不带前缀的实时事件
	tr := subagentTranscript{agentID: "agent-1"}
	tr.applyRead(SubagentResult{
		File:   "/tmp/a.jsonl",
		Offset: 50,
		Line:   1,
		Meta:   SubagentMeta{AgentID: "agent-1"},
		Events: []SubagentEvent{
			{
				Type: "assistant",
				Message: transcript.Message{
					ID: "m1",
					Content: transcript.Content{Blocks: []transcript.Block{
						{Type: "tool_use", ID: "agent-1:call-1", Name: "read_file", Input: json.RawMessage(`{}`)},
					}},
				},
			},
		},
	})
	if got := tr.toolUses(); got != 1 {
		t.Fatalf("prefixed toolUses = %d, want 1", got)
	}
	if tr.observeLive(SubagentEvent{
		Type: "assistant",
		Message: transcript.Message{
			ID: "m-live",
			Content: transcript.Content{Blocks: []transcript.Block{
				{Type: "tool_use", ID: "call-1", Name: "read_file", Input: json.RawMessage(`{}`)},
			}},
		},
	}) {
		t.Fatal("stripped call-1 should be deduplicated by fileToolUses")
	}
	if got := tr.toolUses(); got != 1 {
		t.Fatalf("toolUses after live dedup = %d, want 1", got)
	}

	// 2. promoteToCanonical 合并时清空旧 watchers、停旧 timer 并迁移更新的 transcript
	obs := newSubagentObserver(subagentHost{})
	existing := obs.log("agent-1")
	existing.agentID = "agent-1"
	early := obs.log("call-early")
	early.callID = "call-early"
	early.watchers[1] = &subagentWatcher{toolUseID: "call-early"}
	early.timer = time.AfterFunc(time.Hour, func() {})
	early.t.loaded = true
	early.t.offset = 120
	early.t.file = "/tmp/a.jsonl"
	early.failure = "disk err"

	merged := obs.promoteToCanonical(early, "agent-1")
	if merged != existing {
		t.Fatalf("merged = %p, want existing %p", merged, existing)
	}
	if len(early.watchers) != 0 || early.timer != nil {
		t.Fatalf("old log not cleaned: watchers=%d timer=%v", len(early.watchers), early.timer)
	}
	if existing.watchers[1] == nil || !existing.t.loaded || existing.t.offset != 120 || existing.failure != "disk err" {
		t.Fatalf("existing did not receive migrated state: watchers=%d loaded=%v offset=%d failure=%q",
			len(existing.watchers), existing.t.loaded, existing.t.offset, existing.failure)
	}

	// 3. AgentTreeSnapshot.State() 即使没有 Depth==1 节点也编出空数组 [] 而非 null
	st := (&sessionproto.AgentTreeSnapshot{
		SessionID:  "root",
		Nodes:      []sessionproto.AgentTreeNode{{ID: "c2", ParentID: "c1", Depth: 2, Status: sessionproto.AgentNodeRunning}},
		TotalNodes: 1,
	}).State()
	b, err := json.Marshal(st)
	if err != nil || !strings.Contains(string(b), `"roots":[]`) {
		t.Fatalf("State JSON = %s (err=%v), want roots:[]", b, err)
	}
}

func TestAgentTreeObserverApplySnapshotFastPathAndPushCache(t *testing.T) {
	var onSnapCount, sendCount int
	obs := newAgentTreeObserver(agentTreeHost{
		holderName: func(client int) (string, bool) { return "c", true },
		send:       func(client int, msg any) { sendCount++ },
		onSnapshot: func(*sessionproto.AgentTreeSnapshot) { onSnapCount++ },
	})

	// 首次 nil 必须走完整逻辑；第二次 nil 无新增未启动 watcher 时直接早退
	obs.applySnapshot(nil)
	obs.applySnapshot(nil)
	if onSnapCount != 1 {
		t.Fatalf("nil fast-path onSnapCount = %d, want 1", onSnapCount)
	}

	snap := sessionproto.NewAgentTreeSnapshot(
		"root",
		[]sessionproto.AgentTreeNode{{ID: "n1", ParentID: "root", Depth: 1, Status: sessionproto.AgentNodeRunning}},
		[]sessionproto.AgentTreeMessage{{ID: "m1", NodeID: "root", Preview: "hi"}},
		nil,
		1,
	)
	obs.watchers = map[int]*agentTreeWatcher{1: {}}
	if !obs.applySnapshot(snap) {
		t.Fatal("first non-nil snap should report stateChanged")
	}
	if onSnapCount != 2 || sendCount != 1 || len(obs.lastPushJSON) == 0 {
		t.Fatalf("after first snap: onSnap=%d send=%d cacheLen=%d", onSnapCount, sendCount, len(obs.lastPushJSON))
	}

	// 同指针快照且全部 watcher 已 started：完全跳过
	if obs.applySnapshot(snap) {
		t.Fatal("duplicate snap should not report stateChanged")
	}
	if onSnapCount != 2 || sendCount != 1 {
		t.Fatalf("duplicate snap should skip work: onSnap=%d send=%d", onSnapCount, sendCount)
	}

	// 新订阅者加入后复用已缓存的 lastPushJSON 推送一次，且不重触发 onSnapshot
	if !bytes.HasPrefix(obs.lastPushJSON, []byte(agentTreePushPrefix)) {
		t.Fatalf("lastPushJSON did not hit zero-reencode prefix: %s", obs.lastPushJSON)
	}
	spliced := agentTreePushForConv(obs.lastPushJSON, "conv-b")
	var decoded sessionproto.AgentTreePush
	if err := json.Unmarshal(spliced, &decoded); err != nil {
		t.Fatalf("spliced push invalid JSON: %v (%s)", err, spliced)
	}
	if decoded.Type != "conv.agent_tree" || decoded.Conv != "conv-b" || decoded.TotalNodes != 1 {
		t.Fatalf("decoded spliced push = %+v", decoded)
	}
	cachedPtr := &obs.lastPushJSON[0]
	obs.watchers[2] = &agentTreeWatcher{}
	obs.applySnapshot(snap)
	if onSnapCount != 2 || sendCount != 2 || &obs.lastPushJSON[0] != cachedPtr {
		t.Fatalf("new watcher should reuse cached push: onSnap=%d send=%d reused=%v", onSnapCount, sendCount, &obs.lastPushJSON[0] == cachedPtr)
	}
}

// 验证执行树权威状态能够解除 s.ended 与旧 l.t.meta 的双重死锁：
// 1. s.ended 先记录 failed 后，syncAgentTree 推来 running / completed 能自愈并清空 error；
// 2. 初次读盘固化旧 l.t.meta.Failed=true（已 settled）后，syncAgentTree 推来新状态或新步骤能打破死锁并触发增量补读。
func TestAgentTreeHealsStaleEndedAndMetaDeadlock(t *testing.T) {
	t.Run("自愈过时ended状态并清空error", func(t *testing.T) {
		const (
			rootSID = "60000000-0000-4000-8000-000000000001"
			nodeID  = "60000000-0000-4000-8000-000000000002"
		)
		var treeReady atomic.Bool
		var nodeStatus atomic.Value
		nodeStatus.Store(sessionproto.AgentNodeRunning)

		deps := Deps{
			Store: SessionStore{
				Subagent: func(req SubagentRequest) (SubagentResult, error) {
					return SubagentResult{
						File:   "/tmp/" + nodeID + ".jsonl",
						Meta:   SubagentMeta{AgentID: nodeID},
						Offset: 50,
						Line:   1,
						IdleMs: subagentSettleMs,
						Events: []SubagentEvent{promptEvent},
					}, nil
				},
			},
			Harnesses: map[string]*Harness{
				sessionproto.HarnessAgy: {
					AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
						if !treeReady.Load() {
							return nil
						}
						st := nodeStatus.Load().(string)
						return &sessionproto.AgentTreeSnapshot{
							SessionID: rootSID,
							Nodes: []sessionproto.AgentTreeNode{
								{ID: nodeID, ParentID: rootSID, Depth: 1, Label: "Worker", Status: st, Steps: 1},
							},
							TotalNodes: 1,
						}
					},
				},
			},
			Poll: PollConfig{AgentTree: time.Hour, AgentTreeWatch: time.Hour},
		}

		h, c, l := newAgentTreeTestConv(t, rootSID, deps)
		// 先通过输出流误发 task_notification(failed)，把 s.ended 和 s.endErr 锁在 failed
		h.feed(c, l,
			`{"type":"system","subtype":"task_started","task_id":"`+nodeID+`","tool_use_id":"call-1","task_type":"local_agent"}`,
			`{"type":"system","subtype":"task_notification","task_id":"`+nodeID+`","status":"failed","summary":"瞬时报错"}`,
		)
		h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "call-1", "watch": true})
		waitFor(t, "初始呈 failed 且带 error", func() bool {
			_, last := h.subagentView(1, "call-1")
			return last["loaded"] == true && last["state"] == sessionproto.SubagentFailed && last["error"] == "瞬时报错"
		})

		// 执行树推来 AgentNodeRunning：自动从 failed 自愈为 running 并清空 error
		treeReady.Store(true)
		_, _ = c.Call(func() (any, error) {
			c.agentTree.refreshAsync()
			return nil, nil
		})
		waitFor(t, "执行树 running 自愈并清空 error", func() bool {
			_, last := h.subagentView(1, "call-1")
			_, hasErr := last["error"]
			return last["state"] == sessionproto.SubagentRunning && last["running"] == true && !hasErr
		})

		// 执行树推来 AgentNodeCompleted：转为 completed 且仍无 error
		nodeStatus.Store(sessionproto.AgentNodeCompleted)
		_, _ = c.Call(func() (any, error) {
			c.agentTree.refreshAsync()
			return nil, nil
		})
		waitFor(t, "执行树 completed 状态同步", func() bool {
			_, last := h.subagentView(1, "call-1")
			_, hasErr := last["error"]
			return last["state"] == sessionproto.SubagentCompleted && last["running"] == false && !hasErr
		})
	})

	for _, tc := range []struct {
		name       string
		nextStatus string
		wantState  string
		wantRun    bool
	}{
		{"旧meta失败后执行树转为completed并增步", sessionproto.AgentNodeCompleted, sessionproto.SubagentCompleted, false},
		{"旧meta失败后执行树转为running并增步", sessionproto.AgentNodeRunning, sessionproto.SubagentRunning, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const (
				rootSID = "61000000-0000-4000-8000-000000000001"
				nodeID  = "61000000-0000-4000-8000-000000000002"
			)
			var phase atomic.Int32
			var reads atomic.Int32

			deps := Deps{
				Store: SessionStore{
					Subagent: func(req SubagentRequest) (SubagentResult, error) {
						reads.Add(1)
						if phase.Load() == 0 {
							return SubagentResult{
								File:   "/tmp/" + nodeID + ".jsonl",
								Meta:   SubagentMeta{AgentID: nodeID, Failed: true},
								Offset: 50,
								Line:   1,
								IdleMs: subagentSettleMs,
								Events: subagentEventsBefore(req.Offset, 50, promptEvent),
							}, nil
						}
						return SubagentResult{
							File:   "/tmp/" + nodeID + ".jsonl",
							Meta:   SubagentMeta{AgentID: nodeID, Finished: tc.nextStatus == sessionproto.AgentNodeCompleted},
							Offset: 120,
							Line:   2,
							IdleMs: subagentSettleMs,
							Events: subagentEventsBefore(req.Offset, 120, reportEvent),
						}, nil
					},
				},
				Harnesses: map[string]*Harness{
					sessionproto.HarnessAgy: {
						AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
							if phase.Load() == 0 {
								return &sessionproto.AgentTreeSnapshot{
									SessionID: rootSID,
									Nodes: []sessionproto.AgentTreeNode{
										{
											ID: nodeID, ParentID: rootSID, Depth: 1, Label: "Worker",
											Status: sessionproto.AgentNodeFailed, Steps: 1,
											Failure: &sessionproto.AgentFailure{Kind: "error", Text: "旧盘失败"},
										},
									},
									TotalNodes: 1,
								}
							}
							return &sessionproto.AgentTreeSnapshot{
								SessionID: rootSID,
								Nodes: []sessionproto.AgentTreeNode{
									{ID: nodeID, ParentID: rootSID, Depth: 1, Label: "Worker", Status: tc.nextStatus, Steps: 2},
								},
								TotalNodes: 1,
							}
						},
					},
				},
				Poll: PollConfig{AgentTree: time.Hour, AgentTreeWatch: time.Hour},
			}

			h, c, _ := newAgentTreeTestConv(t, rootSID, deps)
			waitFor(t, "执行树首读完成", func() bool {
				v, _ := c.Call(func() (any, error) { return c.agentTree.loadedOnce, nil })
				return v == true
			})

			h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": nodeID, "watch": true})
			waitFor(t, "初次读盘固化旧meta.Failed且已settled", func() bool {
				v, _ := c.Call(func() (any, error) {
					l := c.subagents.resolveLog(nodeID)
					return l != nil && !l.reading && l.t.loaded && subagentSettled(l), nil
				})
				if v != true {
					return false
				}
				_, last := h.subagentView(1, nodeID)
				return last["state"] == sessionproto.SubagentFailed && last["error"] == "旧盘失败"
			})

			// 切换执行树状态并更新磁盘记录：应打破 settled 死锁，触发增量重读补齐 reportEvent 并纠偏状态
			readsBefore := reads.Load()
			phase.Store(1)
			_, _ = c.Call(func() (any, error) {
				c.agentTree.refreshAsync()
				return nil, nil
			})
			waitFor(t, "打破死锁后重读补齐条目并纠偏状态", func() bool {
				items, last := h.subagentView(1, nodeID)
				_, hasErr := last["error"]
				return reads.Load() > readsBefore &&
					len(items) == 1 &&
					last["state"] == tc.wantState &&
					last["running"] == tc.wantRun &&
					!hasErr
			})
		})
	}
}

// 实时 task_notification 到达时，滞后的执行树 running 快照不得覆盖刚收到的终态与失败摘要；
// 只有后续执行树确实推进了新步骤（或落盘新终态）才清除旧 ended 并自愈。
func TestLaggingTreeSnapshotPreservesFreshTaskNotification(t *testing.T) {
	const (
		rootSID = "62000000-0000-4000-8000-000000000001"
		nodeID  = "62000000-0000-4000-8000-000000000002"
	)
	var steps atomic.Int32
	steps.Store(5)
	var status atomic.Value
	status.Store(sessionproto.AgentNodeRunning)

	deps := Deps{
		Store: SessionStore{
			Subagent: func(req SubagentRequest) (SubagentResult, error) {
				return SubagentResult{
					File:   "/tmp/" + nodeID + ".jsonl",
					Meta:   SubagentMeta{AgentID: nodeID},
					Offset: 40,
					Line:   1,
					IdleMs: subagentSettleMs,
					Events: []SubagentEvent{promptEvent},
				}, nil
			},
		},
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
					return &sessionproto.AgentTreeSnapshot{
						SessionID: rootSID,
						Nodes: []sessionproto.AgentTreeNode{
							{
								ID: nodeID, ParentID: rootSID, Depth: 1, Label: "Worker",
								Status: status.Load().(string), Steps: int(steps.Load()),
							},
						},
						TotalNodes: 1,
					}
				},
			},
		},
		Poll: PollConfig{AgentTree: time.Hour, AgentTreeWatch: time.Hour},
	}

	h, c, l := newAgentTreeTestConv(t, rootSID, deps)
	h.feed(c, l,
		`{"type":"system","subtype":"task_started","task_id":"`+nodeID+`","tool_use_id":"call-lag","task_type":"local_agent"}`,
	)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "call-lag", "watch": true})
	_, _ = c.Call(func() (any, error) {
		c.agentTree.refreshAsync()
		return nil, nil
	})
	waitFor(t, "初始呈 running", func() bool {
		_, last := h.subagentView(1, "call-lag")
		return last["loaded"] == true && last["state"] == sessionproto.SubagentRunning
	})

	// 实时流到达 failed 终态，但执行树仍滞留在旧的 running（Steps=5）：应立即切换 failed 并保留失败摘要
	h.feed(c, l,
		`{"type":"system","subtype":"task_notification","task_id":"`+nodeID+`","status":"failed","summary":"上游 429 额度用完"}`,
	)
	waitFor(t, "滞后快照下保留实时 failed 与摘要", func() bool {
		_, last := h.subagentView(1, "call-lag")
		return last["state"] == sessionproto.SubagentFailed && last["running"] == false && last["error"] == "上游 429 额度用完"
	})

	// 再刷一次同样步数的滞后 running 快照，仍不得抹除刚到的 failed 与摘要
	_, _ = c.Call(func() (any, error) {
		c.agentTree.refreshAsync()
		return nil, nil
	})
	h.settle(c)
	_, afterLag := h.subagentView(1, "call-lag")
	if afterLag["state"] != sessionproto.SubagentFailed || afterLag["error"] != "上游 429 额度用完" {
		t.Fatalf("同停滞步数的旧 running 快照不应覆盖刚到的终态：got=%v", afterLag)
	}

	// 子代理真正继续推进新步骤（Steps=6）后，自动清除旧 ended 并自愈为 running
	steps.Store(6)
	_, _ = c.Call(func() (any, error) {
		c.agentTree.refreshAsync()
		return nil, nil
	})
	waitFor(t, "增步后自愈为 running 并清空旧 error", func() bool {
		_, last := h.subagentView(1, "call-lag")
		_, hasErr := last["error"]
		return last["state"] == sessionproto.SubagentRunning && last["running"] == true && !hasErr
	})
}

// 验证首轮 completed 缓存不会推翻后续实时 task_notification(failed)，且同步骤旧 completed 快照不会清除新失败。
func TestAgentTreeCompletedCacheDoesNotOverrideNewerLiveFailure(t *testing.T) {
	const (
		rootSID = "64000000-0000-4000-8000-000000000001"
		nodeID  = "64000000-0000-4000-8000-000000000002"
	)
	var steps atomic.Int32
	steps.Store(3)

	deps := Deps{
		Store: SessionStore{
			Subagent: func(req SubagentRequest) (SubagentResult, error) {
				return SubagentResult{
					File:   "/tmp/" + nodeID + ".jsonl",
					Meta:   SubagentMeta{AgentID: nodeID, Finished: true},
					Offset: 50,
					Line:   1,
					IdleMs: subagentSettleMs,
					Events: []SubagentEvent{promptEvent},
				}, nil
			},
		},
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
					return &sessionproto.AgentTreeSnapshot{
						SessionID: rootSID,
						Nodes: []sessionproto.AgentTreeNode{
							{ID: nodeID, ParentID: rootSID, Depth: 1, Label: "Worker", Status: sessionproto.AgentNodeCompleted, Steps: int(steps.Load())},
						},
						TotalNodes: 1,
					}
				},
			},
		},
		Poll: PollConfig{AgentTree: time.Hour, AgentTreeWatch: time.Hour},
	}

	h, c, l := newAgentTreeTestConv(t, rootSID, deps)
	h.feed(c, l,
		`{"type":"system","subtype":"task_started","task_id":"`+nodeID+`","tool_use_id":"call-t2","task_type":"local_agent"}`,
		`{"type":"system","subtype":"task_notification","task_id":"`+nodeID+`","status":"completed"}`,
	)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "call-t2", "watch": true})
	_, _ = c.Call(func() (any, error) {
		c.agentTree.refreshAsync()
		return nil, nil
	})
	waitFor(t, "首轮同步为 completed", func() bool {
		_, last := h.subagentView(1, "call-t2")
		return last["loaded"] == true && last["state"] == sessionproto.SubagentCompleted
	})

	// 第二轮立即收到实时 failed 通知：不得被缓存中的首轮 completed 覆盖
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"`+nodeID+`","status":"failed","summary":"额度不足"}`)
	waitFor(t, "实时 failed 优先于旧 completed 缓存", func() bool {
		_, last := h.subagentView(1, "call-t2")
		return last["state"] == sessionproto.SubagentFailed && last["error"] == "额度不足"
	})

	// 磁盘再次轮询到首轮同步骤 completed 快照时，仍应保留本轮 failed 与 error
	_, _ = c.Call(func() (any, error) {
		c.agentTree.refreshAsync()
		return nil, nil
	})
	_, afterLag := h.subagentView(1, "call-t2")
	if afterLag["state"] != sessionproto.SubagentFailed || afterLag["error"] != "额度不足" {
		t.Fatalf("同步骤旧 completed 快照不应抹掉新一轮实时失败：got=%v", afterLag)
	}

	// 步数推进到新回合后，执行树 completed 可正常自愈
	steps.Store(4)
	_, _ = c.Call(func() (any, error) {
		c.agentTree.refreshAsync()
		return nil, nil
	})
	waitFor(t, "推进新步骤后 completed 自愈", func() bool {
		_, last := h.subagentView(1, "call-t2")
		_, hasErr := last["error"]
		return last["state"] == sessionproto.SubagentCompleted && !hasErr
	})
}

func newAgentTreeHarness(t *testing.T, deps Deps) *harness {
	t.Helper()
	h := newHarness(t)
	if deps.Store.Subagent != nil {
		h.m.deps.Store.Subagent = deps.Store.Subagent
	}
	if deps.Harnesses != nil {
		h.m.deps.Harnesses = deps.Harnesses
	}
	if deps.Poll != (PollConfig{}) {
		h.m.deps.Poll = deps.Poll
	}
	return h
}

func subagentEventsBefore(offset, end int64, ev SubagentEvent) []SubagentEvent {
	if offset < end {
		return []SubagentEvent{ev}
	}
	return nil
}

func newAgentTreeTestConv(t *testing.T, sid string, deps Deps) (*harness, *Conversation, *fakeLink) {
	t.Helper()
	h := newAgentTreeHarness(t, deps)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "session": sid, "harness": sessionproto.HarnessAgy})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine(sid))
	fastPace(c)
	return h, c, l
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
