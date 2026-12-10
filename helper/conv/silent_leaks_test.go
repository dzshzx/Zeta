package conv

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

type silentRecorder struct {
	mu   sync.Mutex
	msgs map[int][]map[string]any
}

func newSilentRecorder() *silentRecorder {
	return &silentRecorder{msgs: map[int][]map[string]any{}}
}

func (r *silentRecorder) send(client int, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	var m map[string]any
	if json.Unmarshal(b, &m) == nil {
		r.mu.Lock()
		r.msgs[client] = append(r.msgs[client], m)
		r.mu.Unlock()
	}
}

func (r *silentRecorder) take(client int) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.msgs[client]
	r.msgs[client] = nil
	return out
}

func countType(msgs []map[string]any, typ string) int {
	n := 0
	for _, m := range msgs {
		if m["type"] == typ {
			n++
		}
	}
	return n
}

// TestSilentHoldSkipsFullItemsAndResyncsOnWake 验证：
// 以 Silent=true 发起 Hold 时不下发全量 conv.items，退出静默后补齐全部条目。
func TestSilentHoldSkipsFullItemsAndResyncsOnWake(t *testing.T) {
	rec := newSilentRecorder()
	c := New("c-hold-silent", Spec{Cwd: "/w", Session: "s-hold"}, Deps{PublishDelay: 5 * time.Millisecond}, rec.send)
	defer c.close()

	_, _ = c.Call(func() (any, error) {
		c.r.ApplyAssistantAt(transcript.Message{
			ID:      "a1",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "hello"}}},
		}, false, c.deps.now())
		return nil, nil
	})

	if err := c.Hold(1, "w1", Options{Away: true, Silent: true}); err != nil {
		t.Fatal(err)
	}
	initial := rec.take(1)
	if n := countType(initial, "conv.items"); n != 0 {
		t.Fatalf("Silent=true Hold 不应推送 conv.items，实际收到 %d 条: %v", n, initial)
	}

	opts := Options{Away: false, Silent: false}
	if _, err := c.Call(func() (any, error) {
		return handlers["conv.options"](c, 1, request{Options: &opts})
	}); err != nil {
		t.Fatal(err)
	}
	woke := rec.take(1)
	if n := countType(woke, "conv.items"); n == 0 {
		t.Fatalf("退出 Silent 后应补发 conv.items，实际收到: %v", woke)
	}
}

// TestSilentSkipsTurnStarted 验证：
// 回合开始时 conv.turn(started) 跳过 Silent 客户端，仅发给非静默客户端。
func TestSilentSkipsTurnStarted(t *testing.T) {
	rec := newSilentRecorder()
	c := New("c-turn-start", Spec{Cwd: "/w", Session: "s-ts"}, Deps{PublishDelay: 5 * time.Millisecond}, rec.send)
	defer c.close()

	if err := c.Hold(1, "fg", Options{Away: false, Silent: false}); err != nil {
		t.Fatal(err)
	}
	if err := c.Hold(2, "silent", Options{Away: true, Silent: true}); err != nil {
		t.Fatal(err)
	}
	rec.take(1)
	rec.take(2)

	_, _ = c.Call(func() (any, error) {
		c.setBusy()
		return nil, nil
	})

	fgMsgs := rec.take(1)
	silentMsgs := rec.take(2)
	if countType(fgMsgs, "conv.turn") == 0 {
		t.Fatalf("前台客户端应收到 conv.turn(started)，实际: %v", fgMsgs)
	}
	for _, m := range silentMsgs {
		if m["type"] == "conv.turn" && m["phase"] == "started" {
			t.Fatalf("Silent 客户端不应收到 conv.turn(started): %v", m)
		}
	}
}

// TestSilentStopsSwarmAgentTreeSubagentAndOccupantPolling 验证：
// 全员 Silent 时停止 swarm（含 workingCount>0 与 watcher）、agent_tree、subagent 与 occupant 轮询，
// 且 occupant 不在 isSilentCriticalField 中。
func TestSilentStopsSwarmAgentTreeSubagentAndOccupantPolling(t *testing.T) {
	if isSilentCriticalField("occupant", false) {
		t.Fatal("occupant 不应属于 isSilentCriticalField")
	}

	var swarmReads, treeReads, subagentReads, occupantReads atomic.Int32
	rec := newSilentRecorder()
	deps := Deps{
		PublishDelay: 5 * time.Millisecond,
		Poll: PollConfig{
			Swarm:          10 * time.Millisecond,
			SwarmWatch:     10 * time.Millisecond,
			AgentTree:      10 * time.Millisecond,
			AgentTreeWatch: 10 * time.Millisecond,
		},
		Harnesses: map[string]*Harness{
			harnessdef.Default.Name(): {
				Swarm: func(string) *sessionproto.SwarmSnapshot {
					swarmReads.Add(1)
					return &sessionproto.SwarmSnapshot{
						Title:   "t",
						Members: []sessionproto.SwarmMemberDetail{{Name: "w1", Status: "working"}},
					}
				},
				AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
					treeReads.Add(1)
					return &sessionproto.AgentTreeSnapshot{
						Nodes: []sessionproto.AgentTreeNode{{ID: "n1", Status: sessionproto.AgentNodeRunning}},
					}
				},
			},
		},
		Store: SessionStore{
			Subagent: func(SubagentRequest) (SubagentResult, error) {
				subagentReads.Add(1)
				return SubagentResult{Meta: SubagentMeta{AgentID: "a1"}}, nil
			},
		},
		Coord: SessionCoord{
			Occupant: func(string) sessionproto.Occupancy {
				occupantReads.Add(1)
				return sessionproto.Occupancy{App: "cli"}
			},
		},
	}

	c := New("c-watchers", Spec{Cwd: "/w", Session: "s-watchers"}, deps, rec.send)
	defer c.close()

	if err := c.Hold(1, "w1", Options{Away: true, Silent: true}); err != nil {
		t.Fatal(err)
	}
	_, _ = c.Call(func() (any, error) {
		c.swarm.state = &sessionproto.SwarmState{Title: "t", WorkingCount: 1}
		c.swarm.watchers[1] = &swarmWatcher{}
		c.agentTree.watchers[1] = &agentTreeWatcher{}
		if _, ok := c.swarm.pollInterval(); ok {
			t.Errorf("全员 Silent 时 swarm.pollInterval 应返回 false（含 watcher 与 workingCount>0）")
		}
		if _, ok := c.agentTree.pollInterval(); ok {
			t.Errorf("全员 Silent 时 agentTree.pollInterval 应返回 false（含 watcher）")
		}
		return nil, nil
	})

	// 触发一次 swarm / agentTree / subagent publish，确认 Silent 客户端不收到推送
	rec.take(1)
	_, _ = c.Call(func() (any, error) {
		c.swarm.publishWatch(&sessionproto.SwarmSnapshot{Title: "t"})
		c.agentTree.publishWatch(&sessionproto.AgentTreeSnapshot{
			Nodes: []sessionproto.AgentTreeNode{{ID: "n1", Status: sessionproto.AgentNodeRunning}},
		})
		l := c.subagents.log("tu-1")
		l.watchers[1] = &subagentWatcher{toolUseID: "tu-1"}
		c.subagents.publish(l)
		return nil, nil
	})
	got := rec.take(1)
	if len(got) != 0 {
		t.Fatalf("Silent 客户端不应收到 swarm/agent_tree/subagent 推送，实际收到: %v", got)
	}
}

// TestSilentHoldWakeToAwayStillSendsFullItems 验证亮屏退后台路径：
// Silent=true 发起 Hold 后切为 Away=true, Silent=false 时，仍应补齐全量 conv.items，且之后恢复常规增量。
func TestSilentHoldWakeToAwayStillSendsFullItems(t *testing.T) {
	rec := newSilentRecorder()
	c := New("c-hold-away-wake", Spec{Cwd: "/w", Session: "s-hold-away"}, Deps{PublishDelay: 5 * time.Millisecond}, rec.send)
	defer c.close()

	_, _ = c.Call(func() (any, error) {
		c.r.ApplyAssistantAt(transcript.Message{
			ID:      "a1",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第一段"}}},
		}, false, c.deps.now())
		return nil, nil
	})

	if err := c.Hold(1, "w1", Options{Away: true, Silent: true}); err != nil {
		t.Fatal(err)
	}
	initial := rec.take(1)
	if countType(initial, "conv.state") != 1 || countType(initial, "conv.items") != 0 {
		t.Fatalf("Silent Hold 应仅下发 conv.state，实际收到: %v", initial)
	}

	_, _ = c.Call(func() (any, error) {
		c.r.ApplyAssistantAt(transcript.Message{
			ID:      "a2",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "第二段"}}},
		}, false, c.deps.now())
		return nil, nil
	})
	if got := rec.take(1); countType(got, "conv.items") != 0 {
		t.Fatalf("Silent 期间不应推送 conv.items，实际收到: %v", got)
	}

	// 退出静默但仍保持 Away=true（如亮屏超级岛）
	opts := Options{Away: true, Silent: false}
	if _, err := c.Call(func() (any, error) {
		return handlers["conv.options"](c, 1, request{Options: &opts})
	}); err != nil {
		t.Fatal(err)
	}
	woke := rec.take(1)
	var fullItems int
	for _, m := range woke {
		if m["type"] == "conv.items" && m["full"] == true {
			fullItems++
		}
	}
	if fullItems != 1 {
		t.Fatalf("从 Silent 切到 Away=true 时应补发 1 次 full conv.items，实际收到: %v", woke)
	}
}

// TestSilentSubagentSwarmAgentTreePauseAndWake 验证 subagent/swarm/agent_tree 静默暂停与唤醒补齐：
// 1. 仅存在 Silent 订阅者时，三者均停定时器、跳过推送且不前进订阅游标；
// 2. 非静默持有者不看看板、仅静默持有者看看板时，不走高频 watch 轮询；
// 3. 客户端退出静默后，立即补齐错过的子代理/swarm/执行树快照并恢复轮询。
func TestSilentSubagentSwarmAgentTreePauseAndWake(t *testing.T) {
	const (
		sid    = "aa111111-1111-1111-1111-111111111111"
		nodeID = "aa222222-2222-2222-2222-222222222222"
	)
	var (
		mu          sync.Mutex
		swarmStep   = 1
		treeStep    = 1
		subagentSeq = 1
	)
	var swarmReads, treeReads, subagentReads atomic.Int32
	swarmReadCh := make(chan struct{}, 32)
	treeReadCh := make(chan struct{}, 32)
	subReadCh := make(chan struct{}, 32)

	rec := newSilentRecorder()
	deps := Deps{
		PublishDelay: 5 * time.Millisecond,
		Poll: PollConfig{
			Swarm:          time.Hour,
			SwarmIdle:      time.Hour,
			SwarmWatch:     15 * time.Millisecond,
			AgentTree:      time.Hour,
			AgentTreeIdle:  time.Hour,
			AgentTreeWatch: 15 * time.Millisecond,
		},
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				Swarm: func(string) *sessionproto.SwarmSnapshot {
					swarmReads.Add(1)
					select {
					case swarmReadCh <- struct{}{}:
					default:
					}
					mu.Lock()
					st := swarmStep
					mu.Unlock()
					return &sessionproto.SwarmSnapshot{
						SessionID:    sid,
						SwarmID:      sid,
						Title:        "Swarm",
						Backend:      "local",
						Head:         st,
						BoardEpoch:   1,
						WorkingCount: 1,
						Members:      []sessionproto.SwarmMemberDetail{{Name: "alpha", Role: "worker", Status: "working", ConversationID: nodeID}},
						Messages:     buildSwarmMessages(1, st),
					}
				},
				AgentTree: func(string, bool) *sessionproto.AgentTreeSnapshot {
					treeReads.Add(1)
					select {
					case treeReadCh <- struct{}{}:
					default:
					}
					mu.Lock()
					st := treeStep
					mu.Unlock()
					return &sessionproto.AgentTreeSnapshot{
						SessionID: sid,
						Nodes: []sessionproto.AgentTreeNode{
							{ID: nodeID, ParentID: sid, Depth: 1, Label: "Worker", Status: sessionproto.AgentNodeRunning, Steps: st},
						},
						TotalNodes:  1,
						ActiveCount: 1,
					}
				},
			},
		},
		Store: SessionStore{
			Subagent: func(req SubagentRequest) (SubagentResult, error) {
				subagentReads.Add(1)
				select {
				case subReadCh <- struct{}{}:
				default:
				}
				mu.Lock()
				sq := subagentSeq
				mu.Unlock()
				if req.Offset == 0 && sq == 1 {
					return SubagentResult{
						File:   "/tmp/sub.jsonl",
						Meta:   SubagentMeta{AgentID: "a1"},
						Offset: 10,
						Line:   1,
						Events: []SubagentEvent{promptEvent},
					}, nil
				}
				if sq >= 2 && req.Offset < 20 {
					return SubagentResult{
						File:   "/tmp/sub.jsonl",
						Meta:   SubagentMeta{AgentID: "a1"},
						Offset: 20,
						Line:   2,
						Events: []SubagentEvent{reportEvent},
					}, nil
				}
				return SubagentResult{File: "/tmp/sub.jsonl", Meta: SubagentMeta{AgentID: "a1"}, Offset: req.Offset, Line: req.Line}, nil
			},
		},
	}

	c := New("c-obs-wake", Spec{Cwd: "/w", Session: sid, Harness: sessionproto.HarnessAgy}, deps, rec.send)
	defer c.close()

	_, _ = c.Call(func() (any, error) {
		c.subagents.pace = subagentPace{poll: 15 * time.Millisecond, slow: 15 * time.Millisecond, settle: 15 * time.Millisecond, slowAfter: 4}
		p := newProcess()
		p.link = newFakeLink("k1")
		c.proc = p
		c.busy = true
		return nil, nil
	})
	if err := c.Hold(1, "w1", Options{Away: false, Silent: false}); err != nil {
		t.Fatal(err)
	}
	if err := c.Hold(2, "fg", Options{Away: false, Silent: false}); err != nil {
		t.Fatal(err)
	}

	// 客户端 1 订阅三类观察器，完成首读
	_, _ = c.Call(func() (any, error) {
		_ = c.swarm.watch(1, true)
		_ = c.agentTree.watch(1, true)
		_ = c.subagents.watch(1, "tu-1", true)
		return nil, nil
	})
	waitFor(t, "首读全部完成", func() bool {
		m := rec.take(1)
		_ = m
		v, _ := c.Call(func() (any, error) {
			l := c.subagents.resolveLog("tu-1")
			return c.swarm.snap != nil && c.agentTree.hasApplied && l != nil && l.t.loaded, nil
		})
		return v == true
	})

	// 客户端 1 切为 Silent=true，客户端 2 仍在前台但未订阅任何看板：
	// 三类观察器不得继续走 watch 轮询，subagent 定时器也必须停掉。
	_, _ = c.Call(func() (any, error) {
		return handlers["conv.options"](c, 1, request{Options: &Options{Away: true, Silent: true}})
	})
	c.bg.Wait()
	v, _ := c.Call(func() (any, error) {
		l := c.subagents.resolveLog("tu-1")
		swInterval, swOk := c.swarm.pollInterval()
		atInterval, atOk := c.agentTree.pollInterval()
		return l.timer == nil &&
			(!swOk || swInterval == time.Hour) &&
			(!atOk || atInterval == time.Hour), nil
	})
	if v != true {
		t.Fatal("仅静默客户端订阅时，subagent 应停定时器且 swarm/agentTree 不得走高频 watch 间隔")
	}

	// 在客户端 1 静默期间推进快照：客户端 1 不应收到任何推送，也不得推进其 watcher 基线
	rec.take(1)
	mu.Lock()
	swarmStep = 2
	treeStep = 2
	subagentSeq = 2
	mu.Unlock()
	_, _ = c.Call(func() (any, error) {
		c.swarm.refreshOnly()
		c.agentTree.applySnapshot(&sessionproto.AgentTreeSnapshot{
			SessionID: sid,
			Nodes: []sessionproto.AgentTreeNode{
				{ID: nodeID, ParentID: sid, Depth: 1, Label: "Worker", Status: sessionproto.AgentNodeRunning, Steps: 2},
			},
			TotalNodes:  1,
			ActiveCount: 1,
		})
		l := c.subagents.resolveLog("tu-1")
		c.subagents.follow(l)
		c.subagents.readNow(l)
		c.subagents.publish(l)
		return nil, nil
	})
	if got := rec.take(1); len(got) != 0 {
		t.Fatalf("静默客户端不应收到任何推送，实际收到: %v", got)
	}

	// 客户端 2 离线，仅留 Silent 客户端 1：pollInterval 均返回 false 且 readAsync 不读盘
	_, _ = c.Call(func() (any, error) {
		delete(c.holders, 2)
		delete(c.options, 2)
		delete(c.cursors, 2)
		c.swarm.syncPoll()
		c.agentTree.syncPoll()
		c.subagents.syncSilent()
		return nil, nil
	})
	swBefore := swarmReads.Load()
	atBefore := treeReads.Load()
	saBefore := subagentReads.Load()
	_, _ = c.Call(func() (any, error) {
		c.swarm.readAsync()
		c.agentTree.readAsync(true)
		c.subagents.readNow(c.subagents.resolveLog("tu-1"))
		return nil, nil
	})
	c.bg.Wait()
	if swarmReads.Load() != swBefore || treeReads.Load() != atBefore || subagentReads.Load() != saBefore {
		t.Fatalf("全员 Silent 时触发 readAsync/readNow 不应读盘: swarm=%d->%d tree=%d->%d sub=%d->%d",
			swBefore, swarmReads.Load(), atBefore, treeReads.Load(), saBefore, subagentReads.Load())
	}

	// 客户端 1 退出静默：应立即补齐错过的 swarm/agent_tree/subagent 推送并恢复读盘
	_, _ = c.Call(func() (any, error) {
		return handlers["conv.options"](c, 1, request{Options: &Options{Away: false, Silent: false}})
	})
	waitFor(t, "退出静默后补齐三类观察器推送", func() bool {
		msgs := rec.take(1)
		if len(msgs) > 0 {
			for _, m := range msgs {
				rec.send(99, m)
			}
		}
		rec.mu.Lock()
		all := rec.msgs[99]
		rec.mu.Unlock()
		return countType(all, "conv.swarm") > 0 &&
			countType(all, "conv.agent_tree") > 0 &&
			countType(all, "conv.subagent") > 0 &&
			swarmReads.Load() > swBefore &&
			treeReads.Load() > atBefore &&
			subagentReads.Load() > saBefore
	})
}

// TestSilentTaskOutputStopsPollingSkipsSilentAndResumesOnWake 验证：
// 后台任务输出在无非静默订阅者时停定时器且不发 get_task_output；
// 有非静默订阅者同看时跳过 Silent 客户端推送；退出静默后补发最新输出并恢复轮询。
func TestSilentTaskOutputStopsPollingSkipsSilentAndResumesOnWake(t *testing.T) {
	old := taskOutputPoll
	taskOutputPoll = time.Hour
	t.Cleanup(func() { taskOutputPoll = old })

	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "跑任务"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s1", "cwd": "/w"})
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"b1","task_type":"local_bash","description":"构建"}`)
	h.feed(c, l, `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b1","task_type":"local_bash","description":"构建"}]}`)

	// 客户端 1、2 同看 b1，先各自拿到首份输出
	h.call(1, "conv.task_output", map[string]any{"conv": "a", "task": "b1", "watch": true})
	_, id1 := waitRequest(t, l, "get_task_output", 1)
	h.respond(c, l, id1, `{"output":"第1行\n","total_bytes":8,"truncated":false}`, "")
	h.call(2, "conv.task_output", map[string]any{"conv": "b", "task": "b1", "watch": true})
	_, id2 := waitRequest(t, l, "get_task_output", 2)
	h.respond(c, l, id2, `{"output":"第1行\n","total_bytes":8,"truncated":false}`, "")

	// 客户端 1 切 Silent，客户端 2 仍在前台：下一轮输出只推客户端 2，跳过客户端 1
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": true, "silent": true}})
	if !tickTaskOutput(c, "b1") {
		t.Fatal("仍有非静默订阅者时应继续排定时器")
	}
	_, id3 := waitRequest(t, l, "get_task_output", 3)
	h.respond(c, l, id3, `{"output":"第2行\n","total_bytes":8,"truncated":false}`, "")
	if got1 := h.taskOutputs(1, "b1"); len(got1) != 1 {
		t.Fatalf("Silent 客户端 1 不应收到第 2 行推送，实际: %v", got1)
	}
	if got2 := h.taskOutputs(2, "b1"); len(got2) != 2 || got2[1] != "第2行\n" {
		t.Fatalf("前台客户端 2 应收到第 2 行推送，实际: %v", got2)
	}

	// 客户端 2 退订后仅剩 Silent 客户端 1：定时器必须停止且不再发送 get_task_output
	h.call(2, "conv.task_output", map[string]any{"conv": "b", "task": "b1", "watch": false})
	if tickTaskOutput(c, "b1") {
		t.Fatal("无非静默订阅者时 taskOutput timer 应已停止")
	}
	_, _ = c.Call(func() (any, error) {
		w := c.taskOutputs["b1"]
		c.readTaskOutput("b1", w)
		c.scheduleTaskOutput("b1", w)
		return nil, nil
	})
	if n := len(l.lines("control_request/get_task_output")); n != 3 {
		t.Fatalf("无非静默订阅者时不应再发 get_task_output，实际 %d 次", n)
	}

	// 客户端 1 退出静默：立即收到错过的第 2 行并恢复发出第 4 次 get_task_output
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": false, "silent": false}})
	if got1 := h.taskOutputs(1, "b1"); len(got1) != 2 || got1[1] != "第2行\n" {
		t.Fatalf("退出静默后客户端 1 应补收最新输出，实际: %v", got1)
	}
	_, id4 := waitRequest(t, l, "get_task_output", 4)
	h.respond(c, l, id4, `{"output":"第3行\n","total_bytes":8,"truncated":false}`, "")
	if got1 := h.taskOutputs(1, "b1"); len(got1) != 3 || got1[2] != "第3行\n" {
		t.Fatalf("恢复轮询后客户端 1 应收到新输出，实际: %v", got1)
	}
}

// TestSilentOccupantStopsPollingAndResumesOnWake 验证：
// 全员 Silent 时停止 Occupant 轮询，退出静默后恢复轮询并能感知外部退出解锁。
func TestSilentOccupantStopsPollingAndResumesOnWake(t *testing.T) {
	rounds := make(chan chan time.Time, 16)
	old := occupantAfter
	occupantAfter = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		rounds <- ch
		return ch
	}
	t.Cleanup(func() { occupantAfter = old })
	nextRound := func() chan time.Time {
		t.Helper()
		select {
		case ch := <-rounds:
			return ch
		case <-time.After(3 * time.Second):
			t.Fatal("等不到 occupant 下一轮")
			return nil
		}
	}

	h := newHarness(t)
	var held atomic.Bool
	held.Store(true)
	var calls atomic.Int32
	waiting := "waiting"
	h.m.deps.Coord.Occupant = func(string) sessionproto.Occupancy {
		calls.Add(1)
		if held.Load() {
			return sessionproto.Occupancy{Status: &waiting, HandsOver: true}
		}
		return sessionproto.Occupancy{HandsOver: true}
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	waitFor(t, "打开时进入 blocked", func() bool {
		return h.state(1, "blocked") == true
	})

	// 放行一轮确认正在轮询
	r1 := nextRound()
	beforeSilent := calls.Load()
	r1 <- time.Time{}
	r2 := nextRound()
	if calls.Load() != beforeSilent+1 {
		t.Fatalf("前台时应正常轮询 occupant: before=%d after=%d", beforeSilent, calls.Load())
	}

	// 切为 Silent=true 并放行排着的那一轮：应停轮询且不再调用 Coord.Occupant
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": true, "silent": true}})
	callsAtSilent := calls.Load()
	r2 <- time.Time{}
	waitFor(t, "全员 Silent 后停止 occupant 轮询", func() bool {
		v, _ := c.Call(func() (any, error) { return !c.watchingOccupant, nil })
		return v == true
	})
	if calls.Load() != callsAtSilent {
		t.Fatalf("全员 Silent 后不应再调 Coord.Occupant: before=%d after=%d", callsAtSilent, calls.Load())
	}

	// 外部终端在静默期间退出；退出静默后应恢复探测并自动解开 blocked
	held.Store(false)
	h.call(1, "conv.options", map[string]any{"conv": "a", "options": map[string]any{"away": false, "silent": false}})
	waitFor(t, "退出静默后恢复 occupant 检查并解锁", func() bool {
		return h.state(1, "blocked") == false && calls.Load() > callsAtSilent
	})
}

// TestSilentSkipsLiveUsageAndSyncRichItems 验证静默期间跳过无效磁盘读取：
// 全员 Away/Silent 时 refreshLiveUsage 不读盘且在唤醒后补读；
// 全员 Silent 时常规 flush 跳过 syncRichItems，turnFinished 照常提取预览，退出静默后补全富文本状态。
func TestSilentSkipsLiveUsageAndSyncRichItems(t *testing.T) {
	var liveReads, metaUpdates, fileStats, sessionChecks atomic.Int32
	rec := newSilentRecorder()
	deps := Deps{
		PublishDelay: 5 * time.Millisecond,
		Poll:         PollConfig{LiveUsage: time.Hour},
		Host: HostRuntime{
			UpdateMeta: func(string, host.MetaPatch) error {
				metaUpdates.Add(1)
				return nil
			},
		},
		Store: SessionStore{
			FileVersion: func(string) string {
				fileStats.Add(1)
				return "v1"
			},
			SessionFile: func(string) string {
				sessionChecks.Add(1)
				return "/tmp/linked.jsonl"
			},
		},
		Harnesses: map[string]*Harness{
			sessionproto.HarnessAgy: {
				LiveUsage: func(string) *usage.ExternalUsage {
					liveReads.Add(1)
					return &usage.ExternalUsage{
						MainTotal:       usage.Tokens{Input: 100, Output: 10},
						MainLatestModel: "gemini-4-neon-high",
					}
				},
			},
		},
	}

	c := New("c-io", Spec{Cwd: "/w", Session: "s-io", Harness: sessionproto.HarnessAgy}, deps, rec.send)
	defer c.close()

	if err := c.Hold(1, "w1", Options{Away: true, Silent: true}); err != nil {
		t.Fatal(err)
	}

	// 全员 Silent 下触发 refreshLiveUsage 与常规 flush：三类磁盘/元信息 I/O 均应跳过
	_, _ = c.Call(func() (any, error) {
		p := newProcess()
		p.link = newFakeLink("k-io")
		c.proc = p
		c.modes.user = "plan"
		c.busy = true
		c.refreshLiveUsage()
		c.r.ApplyAssistantAt(transcript.Message{
			ID: "a1",
			Content: transcript.Content{Blocks: []transcript.Block{{
				Type: "text",
				Text: "看图 ![img](/tmp/pic.png) 和会话 [s](conversation://11111111-1111-1111-1111-111111111111)",
			}}},
		}, false, c.deps.now())
		c.r.FinishTurnAt(false, c.deps.now())
		return nil, nil
	})
	c.bg.Wait()
	if liveReads.Load() != 0 || metaUpdates.Load() != 0 || fileStats.Load() != 0 || sessionChecks.Load() != 0 {
		t.Fatalf("全员 Silent 时不应触发磁盘与元信息 I/O: live=%d meta=%d file=%d sess=%d",
			liveReads.Load(), metaUpdates.Load(), fileStats.Load(), sessionChecks.Load())
	}

	// 退出静默：应补跑被跳过的 refreshLiveUsage 与 syncRichItems
	_, _ = c.Call(func() (any, error) {
		return handlers["conv.options"](c, 1, request{Options: &Options{Away: false, Silent: false}})
	})
	c.bg.Wait()
	if liveReads.Load() == 0 || metaUpdates.Load() == 0 || fileStats.Load() == 0 || sessionChecks.Load() == 0 {
		t.Fatalf("退出静默后应补全 liveUsage 与 richItems I/O: live=%d meta=%d file=%d sess=%d",
			liveReads.Load(), metaUpdates.Load(), fileStats.Load(), sessionChecks.Load())
	}

	// 重新切回 Silent，验证 turnFinished 仍照常调用 syncRichItems 生成预览
	_, _ = c.Call(func() (any, error) {
		return handlers["conv.options"](c, 1, request{Options: &Options{Away: true, Silent: true}})
	})
	rec.take(1)
	metaBefore := metaUpdates.Load()
	_, _ = c.Call(func() (any, error) {
		c.modes.user = "default"
		c.busy = true
		c.r.ApplyAssistantAt(transcript.Message{
			ID:      "a2",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "最终回答"}}},
		}, false, c.deps.now())
		c.r.FinishTurnAt(false, c.deps.now())
		c.endTurn(outcomeDone)
		return nil, nil
	})
	if metaUpdates.Load() <= metaBefore {
		t.Fatalf("turnFinished 仍应执行 syncRichItems: before=%d after=%d", metaBefore, metaUpdates.Load())
	}
	var turnAnswer string
	for _, m := range rec.take(1) {
		if m["type"] == "conv.turn" && m["phase"] == "finished" {
			turnAnswer, _ = m["answer"].(string)
		}
	}
	if turnAnswer != "最终回答" {
		t.Fatalf("turnFinished 应正常附带最终回答: %q", turnAnswer)
	}
}
