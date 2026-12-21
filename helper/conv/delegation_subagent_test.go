package conv

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// TestDelegationSubagentWatchLifecycleAndIsolation 验证跨工具委派节点在 conv.subagent 查看页的完整兼容与隔离边界：
// 1. 子进程刚启动尚未取得会话号（且父会话未附着进程）时打开查看页，立即可见任务指令、标题与 running 状态，不误报 missing；
// 2. 子进程上报会话号并落盘后，自动透传 DelegatedHarness/DelegatedSession/Cwd 增量拉取步骤，且 conv.tool_detail 可展开内部工具步骤；
// 3. 第 1 轮完成并经 followup_delegation 进入第 2 轮后，查看页自动唤醒续读新一轮对话；
// 4. 启动前即失败且无子会话号的任务显示 failed 与失败原因，不误报 missing、不留轮询定时器；
// 5. 跨父会话或不存在的 delegation:<id> 严格拒绝（errSubagentNotInTree），且 Codex 父会话查询委派节点控制能力不向桥接转发。
func TestDelegationSubagentWatchLifecycleAndIsolation(t *testing.T) {
	dir := t.TempDir()
	childCwd := filepath.Join(dir, "subrepo")

	var (
		mu         sync.Mutex
		linksByKey = map[string]*fakeLink{}
		subReqs    []SubagentRequest
		childEvs   []SubagentEvent
		failStart  bool
	)

	var sentMu sync.Mutex
	var sentMsgs []subagentMsg

	m := NewManager(Deps{
		Poll: PollConfig{
			AgentTree:      15 * time.Millisecond,
			AgentTreeWatch: 15 * time.Millisecond,
			AgentTreeIdle:  15 * time.Millisecond,
		},
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				mu.Lock()
				shouldFail := failStart
				mu.Unlock()
				if shouldFail {
					return nil, errors.New("cli binary missing")
				}
				l := newFakeLink(opts.Key)
				mu.Lock()
				linksByKey[opts.Key] = l
				mu.Unlock()
				return l, nil
			},
		},
		Store: SessionStore{
			Home:        dir,
			PeerLedger:  LoadPeerLedger(filepath.Join(dir, "peer.json")),
			Delegations: LoadDelegationStore(filepath.Join(dir, "delegations.json")),
			Subagent: func(req SubagentRequest) (SubagentResult, error) {
				mu.Lock()
				subReqs = append(subReqs, req)
				evs := append([]SubagentEvent(nil), childEvs...)
				mu.Unlock()
				start := int(req.Offset)
				if start > len(evs) {
					start = 0
				}
				return SubagentResult{
					File:   filepath.Join(dir, req.DelegatedSession+".jsonl"),
					Meta:   SubagentMeta{AgentID: req.ToolUse},
					Offset: int64(len(evs)),
					Line:   int64(len(evs)),
					IdleMs: subagentSettleMs,
					Events: evs[start:],
				}, nil
			},
		},
	}, func(client int, msg any) {
		if client != 1 {
			return
		}
		rawBytes, err := json.Marshal(msg)
		if err != nil {
			return
		}
		var base struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(rawBytes, &base) != nil || base.Type != "conv.subagent" {
			return
		}
		var sm subagentMsg
		if json.Unmarshal(rawBytes, &sm) == nil {
			sentMu.Lock()
			sentMsgs = append(sentMsgs, sm)
			sentMu.Unlock()
		}
	})
	defer m.Release()

	const parentSid = "019c8e12-aaaa-7000-8000-000000000001"
	const otherParentSid = "019c8e12-aaaa-7000-8000-000000000002"
	const childSid = "019c8e12-bbbb-7000-8000-000000000009"

	// 打开父对话（不启动父进程，模拟重开或后台异步运行场景）
	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"p","session":"`+parentSid+`","cwd":"`+dir+`","harness":"codex"}`)); err != nil {
		t.Fatal(err)
	}
	parentConv := m.bySession[parentSid]
	_, _ = parentConv.Call(func() (any, error) {
		parentConv.subagents.pace = subagentPace{
			poll: 15 * time.Millisecond, slow: 30 * time.Millisecond, settle: 15 * time.Millisecond, slowAfter: 4,
		}
		return nil, nil
	})

	// 1. 派发任务（此时子进程尚未输出 session_id）
	task, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: parentSid,
		ParentHarness: sessionproto.HarnessCodex,
		ParentCwd:     dir,
		TargetHarness: sessionproto.HarnessAgy,
		Task:          "审查 calc.go 除零风险",
		Title:         "审查 calc.go",
		Cwd:           childCwd,
		Model:         "gemini-2.5-pro",
	})
	if err != nil {
		t.Fatal(err)
	}
	nodeID := "delegation:" + task.TaskID

	if _, err := m.Request(1, "conv.subagent", []byte(`{"conv":"p","tool_use_id":"`+nodeID+`","watch":true}`)); err != nil {
		t.Fatalf("conv.subagent watch failed: %v", err)
	}

	latestSubagent := func(targetID string) (subagentMsg, bool) {
		sentMu.Lock()
		defer sentMu.Unlock()
		var (
			found bool
			last  subagentMsg
			items []json.RawMessage
		)
		for _, m := range sentMsgs {
			if m.ToolUseID != targetID {
				continue
			}
			found = true
			last = m
			if m.Full {
				items = append([]json.RawMessage(nil), m.Items...)
				continue
			}
			end := min(m.At+m.Remove, len(items))
			next := make([]json.RawMessage, 0, len(items)-(end-m.At)+len(m.Items))
			next = append(next, items[:min(m.At, len(items))]...)
			next = append(next, m.Items...)
			next = append(next, items[end:]...)
			items = next
		}
		last.Items = items
		return last, found
	}

	waitSubagent := func(targetID string, pred func(subagentMsg) bool) subagentMsg {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if sm, ok := latestSubagent(targetID); ok && pred(sm) {
				return sm
			}
			time.Sleep(10 * time.Millisecond)
		}
		sm, _ := latestSubagent(targetID)
		t.Fatalf("timeout waiting for conv.subagent(%s), last=%+v", targetID, sm)
		return subagentMsg{}
	}

	initial := waitSubagent(nodeID, func(sm subagentMsg) bool {
		return sm.State == sessionproto.SubagentRunning && sm.Meta != nil
	})
	if initial.Missing || !initial.Running || initial.Prompt != "审查 calc.go 除零风险" || initial.Meta.Description != "审查 calc.go" {
		t.Fatalf("子会话号未就绪前应显示任务概要与 running: %+v meta=%+v", initial, initial.Meta)
	}

	// 2. 注入子会话记录事件并让子进程上报会话号
	mu.Lock()
	childEvs = []SubagentEvent{
		{
			Type:   "user",
			Prompt: true,
			Message: transcript.Message{
				Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "审查 calc.go 除零风险"}}},
			},
		},
		{
			Type:   "assistant",
			Effort: "high",
			Message: transcript.Message{
				ID:    "m1",
				Model: "gemini-2.5-pro",
				Content: transcript.Content{Blocks: []transcript.Block{
					{Type: "tool_use", ID: "toolu_bash_1", Name: "run_command", Input: json.RawMessage(`{"CommandLine":"go test ./calc"}`)},
				}},
			},
		},
		{
			Type: "user",
			Message: transcript.Message{
				Content: transcript.Content{Blocks: []transcript.Block{
					{Type: "tool_result", ToolUseID: "toolu_bash_1", Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "panic: integer divide by zero"}}}},
				}},
			},
		},
		{
			Type:   "assistant",
			Effort: "high",
			Message: transcript.Message{
				ID:    "m2",
				Model: "claude-sonnet-4-6",
				Content: transcript.Content{Blocks: []transcript.Block{
					{Type: "text", Text: "calc.go:5 缺少除零检查"},
				}},
			},
		},
	}
	childLink := linksByKey[task.ChildHostKey]
	mu.Unlock()

	emitChildTurnResult(childLink, childSid, "calc.go:5 缺少除零检查", false)

	doneR1 := waitSubagent(nodeID, func(sm subagentMsg) bool {
		return sm.State == sessionproto.SubagentCompleted && sm.ToolUses == 1 && len(sm.Items) >= 2
	})
	if doneR1.Meta == nil || doneR1.Meta.AgentID != nodeID || doneR1.Meta.Effort != "high" {
		t.Fatalf("第 1 轮完成后 Meta 异常: %+v", doneR1.Meta)
	}

	mu.Lock()
	var matchedReq *SubagentRequest
	for i := range subReqs {
		if subReqs[i].DelegatedSession == childSid {
			cp := subReqs[i]
			matchedReq = &cp
			break
		}
	}
	mu.Unlock()
	if matchedReq == nil || matchedReq.DelegatedHarness != sessionproto.HarnessAgy || matchedReq.Cwd != childCwd {
		t.Fatalf("SubagentRequest 应携带委派工具、子会话号与子工作目录: %+v", matchedReq)
	}

	// 验证 conv.tool_detail 可展开该委派节点的工具调用步骤
	var parentKey string
	_, _ = parentConv.Call(func() (any, error) {
		parentKey = parentConv.ID
		return nil, nil
	})
	detailAny, err := m.Request(1, "conv.tool_detail", []byte(`{"key":"`+parentKey+`","subagent_id":"`+nodeID+`","step_id":"toolu_bash_1","lang":"zh-CN"}`))
	if err != nil {
		t.Fatalf("conv.tool_detail on delegated subagent failed: %v", err)
	}
	detail := detailAny.(toolDetailReply)
	if detail.Head != "go test ./calc" || !strings.Contains(detail.Text, "divide by zero") {
		t.Fatalf("conv.tool_detail 内容不完整: %+v", detail)
	}

	// 3. 发起第 2 轮 followup_delegation，查看页应自动恢复续读
	mu.Lock()
	childEvs = append(childEvs,
		SubagentEvent{
			Type: "user",
			Message: transcript.Message{
				Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "追问 MinInt / -1"}}},
			},
		},
		SubagentEvent{
			Type: "assistant",
			Message: transcript.Message{
				ID:      "m3",
				Model:   "claude-sonnet-4-6",
				Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "64 位整数溢出回绕"}}},
			},
		},
	)
	mu.Unlock()

	if _, _, err := m.FollowupDelegation(DelegationFollowupRequest{
		ParentSession: parentSid,
		TaskID:        task.TaskID,
		Message:       "追问 MinInt / -1",
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	updatedTask, _ := m.delegationsStore().Get(task.TaskID)
	r2Link := linksByKey[updatedTask.ChildHostKey]
	mu.Unlock()
	emitChildTurnResult(r2Link, childSid, "64 位整数溢出回绕", false)

	waitSubagent(nodeID, func(sm subagentMsg) bool {
		rawAll, _ := json.Marshal(sm.Items)
		return sm.State == sessionproto.SubagentCompleted && strings.Contains(string(rawAll), "64 位整数溢出回绕")
	})

	// 4. 启动即失败（无 ChildSession）的任务应显示 failed + 错误原因，不误报 missing
	mu.Lock()
	failStart = true
	mu.Unlock()
	failedTask, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: parentSid,
		ParentHarness: sessionproto.HarnessCodex,
		ParentCwd:     dir,
		TargetHarness: sessionproto.HarnessAgy,
		Task:          "启动失败测试",
		Title:         "失败委派",
	})
	if err == nil {
		t.Fatal("expected DelegateTask startup error")
	}
	failedNodeID := "delegation:" + failedTask.TaskID
	if _, err := m.Request(1, "conv.subagent", []byte(`{"conv":"p","tool_use_id":"`+failedNodeID+`","watch":true}`)); err != nil {
		t.Fatalf("watch startup-failed delegation failed: %v", err)
	}
	failedMsg := waitSubagent(failedNodeID, func(sm subagentMsg) bool {
		return sm.Loaded && sm.State == sessionproto.SubagentFailed
	})
	if failedMsg.Missing || failedMsg.Error == "" || failedMsg.Prompt != "启动失败测试" {
		t.Fatalf("启动即失败的委派节点应保留 Error 与 Prompt 且 Missing=false: %+v", failedMsg)
	}

	// 5. 越权与不存在的委派节点必须拒绝
	mu.Lock()
	failStart = false
	mu.Unlock()
	otherTask, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: otherParentSid,
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     dir,
		TargetHarness: sessionproto.HarnessCodex,
		Task:          "别的会话的任务",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Request(1, "conv.subagent", []byte(`{"conv":"p","tool_use_id":"delegation:`+otherTask.TaskID+`","watch":true}`)); err == nil {
		t.Fatal("跨父会话订阅别人的委派节点必须被拒绝")
	}
	if _, err := m.Request(1, "conv.subagent", []byte(`{"conv":"p","tool_use_id":"delegation:del-nonexistent","watch":true}`)); err == nil {
		t.Fatal("订阅不存在的 delegation 节点必须被拒绝")
	}

	// Codex 父会话挂载子线程控制能力时，query 委派节点应直接返回空控制能力而不向桥接发请求
	parentLink := newFakeLink("parent-codex-host")
	_, _ = parentConv.Call(func() (any, error) {
		parentConv.proc = &process{link: parentLink, subagentControl: true}
		return nil, nil
	})
	ctrlRes, err := m.Request(1, "conv.subagent_control", []byte(`{"conv":"p","subagent_id":"`+nodeID+`","operation":"query"}`))
	if err != nil {
		t.Fatalf("query delegated node controls failed: %v", err)
	}
	if got := ctrlRes.(sessionproto.SubagentControls); got.CanStop || got.CanSend {
		t.Fatalf("delegated node should not expose native thread controls: %+v", got)
	}
	if _, err := m.Request(1, "conv.subagent_control", []byte(`{"conv":"p","subagent_id":"`+nodeID+`","operation":"stop"}`)); err == nil {
		t.Fatal("stop via native subagent_control on delegated node should fail")
	}
}

// TestSubagentSyncAgentTreeRereadsOnCompletedRoundAdvanceAndInFlightRead 验证两条追问竞态防线：
//  1. 委派追问轮次在父执行树异步刷新前就已完成（Status 同为 completed、Steps 未变、仅 Round 递增）时，
//     syncAgentTreeLog 仍触发补读并推送新轮内容；
//  2. 上一次读盘仍在途（l.reading=true）时收到新的补读信号，旧读盘带 settled 返回后必须立即再补读一次。
func TestSubagentSyncAgentTreeRereadsOnCompletedRoundAdvanceAndInFlightRead(t *testing.T) {
	const nodeID = "delegation:del-fast-round"
	var (
		mu      sync.Mutex
		evs     []SubagentEvent
		blockCh chan struct{}
		inRead  = make(chan struct{}, 4)
		doneCh  = make(chan subagentMsg, 16)
	)
	evs = []SubagentEvent{{
		Type: "assistant",
		Message: transcript.Message{
			ID:      "r1",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第 1 轮结论"}}},
		},
	}}

	actCh := make(chan func(), 64)
	stopAct := make(chan struct{})
	go func() {
		for {
			select {
			case fn := <-actCh:
				fn()
			case <-stopAct:
				return
			}
		}
	}()
	defer close(stopAct)
	doSync := func(fn func()) {
		done := make(chan struct{})
		actCh <- func() {
			defer close(done)
			fn()
		}
		<-done
	}

	curSnap := &sessionproto.AgentTreeSnapshot{
		Nodes: []sessionproto.AgentTreeNode{
			{ID: nodeID, Delegated: true, Status: sessionproto.AgentNodeCompleted, Round: 1},
		},
	}

	obs := newSubagentObserver(subagentHost{
		do: func(fn func()) { actCh <- fn },
		lookupAgentTree: func(id string) (sessionproto.AgentTreeNode, bool) {
			return curSnap.NodeByID(id)
		},
		reader: func() func(SubagentRequest) (SubagentResult, error) {
			return func(req SubagentRequest) (SubagentResult, error) {
				mu.Lock()
				ch := blockCh
				blockCh = nil
				mu.Unlock()
				if ch != nil {
					inRead <- struct{}{}
					<-ch
				}
				mu.Lock()
				cur := append([]SubagentEvent(nil), evs...)
				mu.Unlock()
				start := min(int(req.Offset), len(cur))
				return SubagentResult{
					File:   "/tmp/del-fast-round.jsonl",
					Meta:   SubagentMeta{AgentID: nodeID},
					Offset: int64(len(cur)),
					Line:   int64(len(cur)),
					IdleMs: subagentSettleMs,
					Events: cur[start:],
				}, nil
			}
		},
		lookupDelegated: func(id string) (delegatedSubagentTarget, bool) {
			if id != nodeID {
				return delegatedSubagentTarget{}, false
			}
			return delegatedSubagentTarget{
				harness: sessionproto.HarnessAgy,
				session: "child-fast-sid",
				cwd:     "/tmp/sub",
				meta:    SubagentMeta{AgentID: nodeID},
			}, true
		},
		holderName: func(int) (string, bool) { return "p", true },
		send: func(_ int, msg any) {
			if sm, ok := msg.(*subagentMsg); ok && sm != nil {
				doneCh <- *sm
			}
		},
	})

	waitText := func(want string) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case sm := <-doneCh:
				rawItems, _ := json.Marshal(sm.Items)
				if strings.Contains(string(rawItems), want) {
					return
				}
			case <-deadline:
				t.Fatalf("timeout waiting for subagent item containing %q", want)
			}
		}
	}

	// 第 1 轮完成并建立订阅
	doSync(func() {
		if err := obs.watch(1, nodeID, true); err != nil {
			t.Errorf("watch failed: %v", err)
		}
	})
	waitText("第 1 轮结论")

	// 场景 1：跳变 (Round=1, completed) -> (Round=2, completed)，未经过 running 快照，仍应补读第 2 轮
	mu.Lock()
	evs = append(evs, SubagentEvent{
		Type: "assistant",
		Message: transcript.Message{
			ID:      "r2",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第 2 轮极速完成"}}},
		},
	})
	mu.Unlock()
	doSync(func() {
		curSnap = &sessionproto.AgentTreeSnapshot{
			Nodes: []sessionproto.AgentTreeNode{
				{ID: nodeID, Delegated: true, Status: sessionproto.AgentNodeCompleted, Round: 2},
			},
		}
		obs.syncAgentTree(curSnap)
	})
	waitText("第 2 轮极速完成")

	// 场景 2：第 3 轮读盘在途（阻塞）时第 4 轮已写入并触发 syncAgentTree，旧读盘返回 settled 后必须立即补读第 4 轮
	gate := make(chan struct{})
	mu.Lock()
	blockCh = gate
	evs = append(evs, SubagentEvent{
		Type: "assistant",
		Message: transcript.Message{
			ID:      "r3",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第 3 轮在途"}}},
		},
	})
	mu.Unlock()
	doSync(func() {
		curSnap = &sessionproto.AgentTreeSnapshot{
			Nodes: []sessionproto.AgentTreeNode{
				{ID: nodeID, Delegated: true, Status: sessionproto.AgentNodeCompleted, Round: 3},
			},
		}
		obs.syncAgentTree(curSnap)
	})
	<-inRead // 确认第 3 轮读盘已在途（l.reading == true）
	mu.Lock()
	evs = append(evs, SubagentEvent{
		Type: "assistant",
		Message: transcript.Message{
			ID:      "r4",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第 4 轮并发补读"}}},
		},
	})
	mu.Unlock()
	doSync(func() {
		curSnap = &sessionproto.AgentTreeSnapshot{
			Nodes: []sessionproto.AgentTreeNode{
				{ID: nodeID, Delegated: true, Status: sessionproto.AgentNodeCompleted, Round: 4},
			},
		}
		obs.syncAgentTree(curSnap)
	})
	close(gate)
	waitText("第 4 轮并发补读")
}
