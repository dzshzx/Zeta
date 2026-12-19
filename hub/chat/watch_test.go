package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// 执行树看板和工作流页同时开着时各订各的：谁的内容变了只推进谁的序号，先关一个不影响另一个。
func TestTreeAndWorkflowWatchIndependently(t *testing.T) {
	link, client, conv, notified := opened(t)
	ctx := context.Background()
	watch := func(target Target, on bool) {
		t.Helper()
		if err := conv.Watch(ctx, target, on); err != nil {
			t.Fatal(err)
		}
	}
	coreWatches := func() string {
		var got []string
		for _, c := range link.took() {
			if c.method == "conv.agent_tree" {
				got = append(got, fmt.Sprint(strings.Contains(c.params, `"watch":true`)))
			}
		}
		return strings.Join(got, ",")
	}
	// push 推一份执行树：普通子代理 tree、w1 和 w2 各自的子代理此刻在做的事；返回执行树看板和工作流两个序号各推进了多少。
	push := func(tree, w1, w2 string) (agentTreeBoard, workflow uint64) {
		t.Helper()
		before, _, _ := conv.Versions()
		client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":5,"nodes":[
			{"id":"x","parentId":"s1","depth":1,"status":"running","activity":"` + tree + `"},
			{"id":"run1","parentId":"s1","depth":1,"typeName":"workflow","status":"waiting"},
			{"id":"run2","parentId":"s1","depth":1,"typeName":"workflow","status":"waiting"},
			{"id":"a1","parentId":"run1","depth":2,"status":"running","activity":"` + w1 + `"},
			{"id":"a2","parentId":"run2","depth":2,"status":"running","activity":"` + w2 + `"}],
			"alerts":[{"id":"k","kind":"stuck","nodeId":"a1","detail":"` + w1 + `"}]}`))
		after, _, _ := conv.Versions()
		if after.TaskOutput != before.TaskOutput || after.Subagent != before.Subagent || after.SwarmBoard != before.SwarmBoard {
			t.Errorf("执行树推送不应牵连其他序号：before=%+v after=%+v", before, after)
		}
		return after.AgentTreeBoard - before.AgentTreeBoard, after.Workflow - before.Workflow
	}
	expect := func(what string, agentTreeBoard, workflow, wantTree, wantWorkflow uint64) {
		t.Helper()
		if agentTreeBoard != wantTree || workflow != wantWorkflow {
			t.Errorf("%s：agentTreeBoard +%d workflow +%d，要 +%d +%d", what, agentTreeBoard, workflow, wantTree, wantWorkflow)
		}
	}

	watch(AgentTreeTarget(), true)
	watch(WorkflowTarget("run1"), true)
	if got := coreWatches(); got != "true,true" {
		t.Fatalf("每打开一页都要核心重推一份：%s", got)
	}
	w, f := push("读", "改", "查")
	expect("第一份", w, f, 1, 1)
	if b := conv.WorkflowBoard("run1"); !b.Loaded || len(b.agents) != 1 || b.agents[0].ID != "a1" {
		t.Errorf("工作流页：%+v", b)
	}
	w, f = push("读", "改完了", "查")
	expect("只有工作流变", w, f, 0, 1)
	w, f = push("写", "改完了", "查")
	expect("只有普通子代理变", w, f, 1, 0)
	before := *notified
	w, f = push("写", "改完了", "查完了")
	expect("没在看的工作流变", w, f, 0, 0)
	if *notified != before {
		t.Error("没有变化不该通知界面")
	}

	watch(AgentTreeTarget(), false)
	if got := coreWatches(); got != "" {
		t.Errorf("工作流页还开着，核心不能停推：%s", got)
	}
	w, f = push("停", "收尾", "查完了")
	expect("看板关了", w, f, 0, 1)
	if conv.AgentTreeBoard().Loaded {
		t.Error("关了的看板不留旧内容")
	}
	watch(WorkflowTarget("run2"), true)
	watch(WorkflowTarget("run1"), false)
	if got := coreWatches(); got != "true" {
		t.Errorf("换看另一次工作流：%s", got)
	}
	watch(WorkflowTarget("run2"), false)
	if got := coreWatches(); got != "false" {
		t.Errorf("都关了才停：%s", got)
	}
}

// 工作流页只随自己那次运行的摘要和任务刷新，别的任务、普通子代理的变化不拖着它。
func TestWorkflowPageFollowsItsOwnState(t *testing.T) {
	_, client, conv, _ := opened(t)
	for _, target := range []Target{AgentTreeTarget(), WorkflowTarget("w")} {
		if err := conv.Watch(context.Background(), target, true); err != nil {
			t.Fatal(err)
		}
	}
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":1,"nodes":[{"id":"x","depth":1,"status":"running"}]}`))
	state := func(fields string) (agentTreeBoard, workflow bool) {
		before, _, _ := conv.Versions()
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,` + fields + `}`))
		after, _, _ := conv.Versions()
		if after.TaskOutput != before.TaskOutput || after.Subagent != before.Subagent || after.SwarmBoard != before.SwarmBoard {
			t.Errorf("状态变化不应牵连其他序号：before=%+v after=%+v", before, after)
		}
		return after.AgentTreeBoard != before.AgentTreeBoard, after.Workflow != before.Workflow
	}
	const run = `{"id":"w","type":"local_workflow","state":"running","workflow":{"phases":[{"title":"改","total":1}]}}`
	for _, tc := range []struct {
		what, fields string
		workflow     bool
	}{
		{"任务里出现这次工作流", `"tasks":[` + run + `]`, true},
		{"别的任务", `"tasks":[` + run + `,{"id":"t","state":"running"}]`, false},
		{"普通子代理", `"agent_tree":{"totalNodes":1,"roots":[{"id":"x","status":"completed"}]}`, false},
		{"运行摘要", `"agent_tree":{"totalNodes":1,"roots":[{"id":"x","status":"completed"}],"workflows":[{"id":"w","status":"running"}]}`, true},
		{"别的工作流", `"agent_tree":{"totalNodes":1,"roots":[{"id":"x","status":"completed"}],"workflows":[{"id":"w","status":"running"},{"id":"v","status":"running"}]}`, false},
	} {
		if agentTreeBoard, workflow := state(tc.fields); agentTreeBoard || workflow != tc.workflow {
			t.Errorf("%s：agentTreeBoard %v workflow %v", tc.what, agentTreeBoard, workflow)
		}
	}
	if _, workflow := state(`"process":true`); !workflow {
		t.Error("进程来去会改变工作流的结局")
	}
}

func (l *fakeLink) watchBools(method string) []bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []bool
	for _, c := range l.calls {
		if c.method == method {
			out = append(out, strings.Contains(c.params, `"watch":true`))
		}
	}
	return out
}

func openedWithHook(t *testing.T) (*fakeLink, *Client, *Conversation) {
	t.Helper()
	link := &fakeLink{}
	client := NewClient(link, nil)
	link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
		if method == "conv.open" {
			name := params["conv"].(string)
			client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"s1","busy":false}`))
		}
		return nil, nil
	}
	conv, err := client.Open(context.Background(), Spec{Session: "s1", Cwd: "/h/p"})
	if err != nil {
		t.Fatal(err)
	}
	link.took()
	return link, client, conv
}

func runBlockedWatchRace(
	t *testing.T,
	link *fakeLink,
	method string,
	blockWatch bool,
	hookErr error,
	extra func(method string, params map[string]any) (json.RawMessage, bool),
	first, second func() error,
	readyDesc string,
	ready func() bool,
	onBlocked func(),
) {
	t.Helper()
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	link.hook = func(_ context.Context, m string, params map[string]any) (json.RawMessage, error) {
		if extra != nil {
			if msg, ok := extra(m, params); ok {
				return msg, nil
			}
		}
		if m == method && params["watch"] == blockWatch {
			entered <- struct{}{}
			<-release
			return nil, hookErr
		}
		return nil, nil
	}

	err1 := make(chan error, 1)
	go func() { err1 <- first() }()
	<-entered

	err2 := make(chan error, 1)
	go func() { err2 <- second() }()
	waitCond(t, readyDesc, ready)
	if onBlocked != nil {
		onBlocked()
	}

	close(release)
	if err := <-err1; !errors.Is(err, hookErr) {
		t.Fatalf("期望首个调用返回 %v，实际 %v", hookErr, err)
	}
	if err := <-err2; err != nil {
		t.Fatalf("期望第二个调用成功，实际 %v", err)
	}
}

func runPreemptedFlush(
	t *testing.T,
	conv *Conversation,
	queued Target,
	onlyIfWatched bool,
	prepare func(s *watchStream),
	preempt func() error,
) {
	t.Helper()
	key := queued.streamKey()
	conv.mu.Lock()
	s := conv.acquireWatchStreamLocked(key)
	prepare(s)
	conv.mu.Unlock()

	if err := preempt(); err != nil {
		t.Fatal(err)
	}
	if err := conv.flushWatchStream(context.Background(), queued, key, s, onlyIfWatched); err != nil {
		t.Fatal(err)
	}
	conv.releaseWatchStream(key, s)
}

func waitCond(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("等待超时：%s", what)
		}
		runtime.Gosched()
	}
}

func streamSeqOf(c *Conversation, t Target) uint64 {
	key := t.streamKey()
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.watchStreams[key]; s != nil {
		return s.seq
	}
	return 0
}

func isWatched(c *Conversation, t Target) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.watched[t]
	return ok
}

func streamCount(c *Conversation) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.watchStreams)
}

func TestWatchConcurrentTrueThenFalse(t *testing.T) {
	ctx := context.Background()
	target := SubagentTarget("tu-1")

	t.Run("阻塞中的true之后退订必收尾为false", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		runBlockedWatchRace(t, link, "conv.subagent", true, nil, nil,
			func() error { return conv.Watch(ctx, target, true) },
			func() error { return conv.Watch(ctx, target, false) },
			"退订已登记 seq",
			func() bool { return !isWatched(conv, target) && streamSeqOf(conv, target) == 2 },
			func() {
				if got := link.watchBools("conv.subagent"); !reflect.DeepEqual(got, []bool{true}) {
					t.Fatalf("流锁未串行化 RPC：%v", got)
				}
			},
		)
		if got := link.watchBools("conv.subagent"); !reflect.DeepEqual(got, []bool{true, false}) {
			t.Fatalf("应按 true→false 到达核心，实际 %v", got)
		}
		if isWatched(conv, target) || streamCount(conv) != 0 {
			t.Fatalf("退订后应清空本地状态与流表：watched=%v streams=%d", isWatched(conv, target), streamCount(conv))
		}
	})

	t.Run("true失败时等待中的false仍正常下发", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		boom := errors.New("watch boom")
		runBlockedWatchRace(t, link, "conv.subagent", true, boom, nil,
			func() error { return conv.Watch(ctx, target, true) },
			func() error { return conv.Watch(ctx, target, false) },
			"退订已登记 seq",
			func() bool { return !isWatched(conv, target) && streamSeqOf(conv, target) == 2 },
			nil,
		)
		if got := link.watchBools("conv.subagent"); !reflect.DeepEqual(got, []bool{true, false}) {
			t.Fatalf("核心最终状态必须为 false，实际 %v", got)
		}
		if isWatched(conv, target) || streamCount(conv) != 0 {
			t.Fatalf("退订后应清空本地状态与流表：watched=%v streams=%d", isWatched(conv, target), streamCount(conv))
		}
	})

	t.Run("先入队true被抢占后不再补发迟到true", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		// 模拟后发起的退订抢先拿到流锁并发完 false。
		runPreemptedFlush(t, conv, target, false, func(s *watchStream) {
			conv.watched[target] = nil
			s.seq++
			s.wantPushSeq = s.seq
		}, func() error { return conv.Watch(ctx, target, false) })

		if got := link.watchBools("conv.subagent"); !reflect.DeepEqual(got, []bool{false}) {
			t.Fatalf("迟到的 true 不应再下发，实际 %v", got)
		}
		if isWatched(conv, target) || streamCount(conv) != 0 {
			t.Fatalf("流表未清理：watched=%v streams=%d", isWatched(conv, target), streamCount(conv))
		}
	})
}

func TestWatchConcurrentFalseThenTrue(t *testing.T) {
	ctx := context.Background()
	target := OutputTarget("task-1")

	t.Run("阻塞中的false之后重订必收尾为true", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		if err := conv.Watch(ctx, target, true); err != nil {
			t.Fatal(err)
		}
		link.took()

		runBlockedWatchRace(t, link, "conv.task_output", false, nil, nil,
			func() error { return conv.Watch(ctx, target, false) },
			func() error { return conv.Watch(ctx, target, true) },
			"重订已登记 seq",
			func() bool { return isWatched(conv, target) && streamSeqOf(conv, target) == 3 },
			nil,
		)
		if got := link.watchBools("conv.task_output"); !reflect.DeepEqual(got, []bool{false, true}) {
			t.Fatalf("应按 false→true 到达核心，实际 %v", got)
		}
		if !isWatched(conv, target) {
			t.Fatal("本地应保持订阅")
		}
	})

	t.Run("先入队false被抢占后不再补发迟到false", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		if err := conv.Watch(ctx, target, true); err != nil {
			t.Fatal(err)
		}
		link.took()

		// 模拟后发起的重订抢先拿到流锁并发完 true。
		runPreemptedFlush(t, conv, target, false, func(s *watchStream) {
			delete(conv.watched, target)
			s.seq++
		}, func() error { return conv.Watch(ctx, target, true) })

		if got := link.watchBools("conv.task_output"); !reflect.DeepEqual(got, []bool{true}) {
			t.Fatalf("迟到的 false 不应再下发，实际 %v", got)
		}
		if !isWatched(conv, target) {
			t.Fatal("本地应保持订阅")
		}
	})
}

func TestWatchSharedAgentTreeConcurrentCloseAndReopen(t *testing.T) {
	ctx := context.Background()
	run1 := WorkflowTarget("run1")
	run2 := WorkflowTarget("run2")

	t.Run("关最后一页与重开另一页并发不丢订阅", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		if err := conv.Watch(ctx, run1, true); err != nil {
			t.Fatal(err)
		}
		link.took()

		runBlockedWatchRace(t, link, "conv.agent_tree", false, nil, nil,
			func() error { return conv.Watch(ctx, run1, false) },
			func() error { return conv.Watch(ctx, run2, true) },
			"run2 已登记订阅",
			func() bool { return isWatched(conv, run2) && streamSeqOf(conv, run2) == 3 },
			nil,
		)
		if got := link.watchBools("conv.agent_tree"); !reflect.DeepEqual(got, []bool{false, true}) {
			t.Fatalf("共享流应按 false→true 收尾为订阅，实际 %v", got)
		}
		if isWatched(conv, run1) || !isWatched(conv, run2) {
			t.Fatalf("本地状态不对：run1=%v run2=%v", isWatched(conv, run1), isWatched(conv, run2))
		}
	})

	t.Run("关最后一页被抢占后不再错停新开的另一页", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		if err := conv.Watch(ctx, run1, true); err != nil {
			t.Fatal(err)
		}
		link.took()

		// 模拟 run2 抢先拿到共享流锁并发完 true。
		runPreemptedFlush(t, conv, run1, false, func(s *watchStream) {
			delete(conv.watched, run1)
			s.seq++
		}, func() error { return conv.Watch(ctx, run2, true) })

		if got := link.watchBools("conv.agent_tree"); !reflect.DeepEqual(got, []bool{true}) {
			t.Fatalf("共享流不应被迟到的 false 错停，实际 %v", got)
		}
		if !isWatched(conv, run2) {
			t.Fatal("run2 应保持订阅")
		}
	})
}

func TestRewatchAndSwarmRewatchDoNotResurrectUnsubscribed(t *testing.T) {
	ctx := context.Background()
	swarm := SwarmTarget()

	t.Run("rewatch在等锁期间已退订则跳过发送", func(t *testing.T) {
		link, client, conv := openedWithHook(t)
		if err := conv.Watch(ctx, swarm, true); err != nil {
			t.Fatal(err)
		}
		client.Disconnected()
		link.took()
		if err := client.Reconnected(ctx); err != nil {
			t.Fatal(err)
		}
		link.took()

		// 模拟重开后 sentKnown 被清空、rewatch 刚取出流但尚未加流锁时被并发退订抢先。
		runPreemptedFlush(t, conv, swarm, true, func(_ *watchStream) {
			conv.resetWatchStreamsLocked()
		}, func() error { return conv.Watch(ctx, swarm, false) })

		if got := link.watchBools("conv.swarm"); !reflect.DeepEqual(got, []bool{false}) {
			t.Fatalf("rewatch 不应复活已退订的协同工作板，实际 %v", got)
		}
		if conv.SwarmBoard().Watched || streamCount(conv) != 0 {
			t.Fatalf("本地应保持退订且流表已清理：watched=%v streams=%d", conv.SwarmBoard().Watched, streamCount(conv))
		}
	})

	t.Run("rewatch在途期间并发退订会补发false收尾", func(t *testing.T) {
		link, client, conv := openedWithHook(t)
		if err := conv.Watch(ctx, swarm, true); err != nil {
			t.Fatal(err)
		}
		client.Disconnected()
		link.took()

		runBlockedWatchRace(t, link, "conv.swarm", true, nil, func(method string, params map[string]any) (json.RawMessage, bool) {
			if method == "conv.open" {
				name := params["conv"].(string)
				client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"s1","busy":false}`))
				return nil, true
			}
			return nil, false
		},
			func() error { return client.Reconnected(ctx) },
			func() error { return conv.Watch(ctx, swarm, false) },
			"退订已登记",
			func() bool { return !isWatched(conv, swarm) && streamSeqOf(conv, swarm) == 2 },
			nil,
		)
		if got := link.watchBools("conv.swarm"); !reflect.DeepEqual(got, []bool{true, false}) {
			t.Fatalf("rewatch 后退订应收尾为 false，实际 %v", got)
		}
		if conv.SwarmBoard().Watched || streamCount(conv) != 0 {
			t.Fatalf("本地应保持退订且流表已清理：watched=%v streams=%d", conv.SwarmBoard().Watched, streamCount(conv))
		}
	})

	t.Run("rewatchSwarmIfWatched与退订竞态不会复活协同工作板", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		if err := conv.Watch(ctx, swarm, true); err != nil {
			t.Fatal(err)
		}
		link.took()

		runBlockedWatchRace(t, link, "conv.swarm", true, nil, func(method string, _ map[string]any) (json.RawMessage, bool) {
			if method == coreapi.MethodConvSwarmEarlier {
				return json.RawMessage(`{"stale":true,"messages":[]}`), true
			}
			return nil, false
		},
			func() error {
				_, err := conv.LoadSwarmEarlier(ctx, 5, 0, 0)
				return err
			},
			func() error { return conv.Watch(ctx, swarm, false) },
			"退订已登记",
			func() bool { return !isWatched(conv, swarm) && streamSeqOf(conv, swarm) == 3 },
			nil,
		)
		if got := link.watchBools("conv.swarm"); !reflect.DeepEqual(got, []bool{true, false}) {
			t.Fatalf("stale 重订与退订并发应以 false 收尾，实际 %v", got)
		}
		if conv.SwarmBoard().Watched || streamCount(conv) != 0 {
			t.Fatalf("本地应保持退订且流表已清理：watched=%v streams=%d", conv.SwarmBoard().Watched, streamCount(conv))
		}
	})

	t.Run("rewatchSwarmIfWatched在等锁期间已退订则跳过发送", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		if err := conv.Watch(ctx, swarm, true); err != nil {
			t.Fatal(err)
		}
		link.took()

		runPreemptedFlush(t, conv, swarm, true, func(s *watchStream) {
			s.seq++
			s.wantPushSeq = s.seq
		}, func() error { return conv.Watch(ctx, swarm, false) })

		if got := link.watchBools("conv.swarm"); !reflect.DeepEqual(got, []bool{false}) {
			t.Fatalf("stale 重订不应复活已退订的协同工作板，实际 %v", got)
		}
		if conv.SwarmBoard().Watched || streamCount(conv) != 0 {
			t.Fatalf("本地应保持退订且流表已清理：watched=%v streams=%d", conv.SwarmBoard().Watched, streamCount(conv))
		}
	})

	t.Run("订阅中遇到stale仍会重发watch_true", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		if err := conv.Watch(ctx, swarm, true); err != nil {
			t.Fatal(err)
		}
		link.took()
		link.setHook(func(_ context.Context, method string, _ map[string]any) (json.RawMessage, error) {
			if method == coreapi.MethodConvSwarmEarlier {
				return json.RawMessage(`{"stale":true,"messages":[]}`), nil
			}
			return nil, nil
		})
		if _, err := conv.LoadSwarmEarlier(ctx, 5, 0, 0); err != nil {
			t.Fatal(err)
		}
		if got := link.watchBools("conv.swarm"); !reflect.DeepEqual(got, []bool{true}) {
			t.Fatalf("订阅中 stale 应触发重订，实际 %v", got)
		}
	})
}

func TestWatchConcurrentWithClose(t *testing.T) {
	ctx := context.Background()
	target := SubagentTarget("tu-close")
	other := SubagentTarget("tu-other")

	link, _, conv := openedWithHook(t)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	link.setHook(func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
		if method == "conv.subagent" && params["watch"] == true {
			entered <- struct{}{}
			<-release
		}
		return nil, nil
	})

	watchErr := make(chan error, 1)
	go func() {
		watchErr <- conv.Watch(ctx, target, true)
	}()
	<-entered

	// Close 期间旧流 refs > 0，不应被提前从流表清掉；无在途引用的条目应立即清空。
	conv.mu.Lock()
	idleKey := OutputTarget("idle").streamKey()
	conv.watchStreams[idleKey] = &watchStream{}
	conv.mu.Unlock()

	if err := conv.Close(ctx); err != nil {
		t.Fatalf("Close 失败：%v", err)
	}
	if got := streamCount(conv); got != 1 {
		t.Fatalf("Close 后应仅保留仍在途的旧流等待退出回收，实际 streams=%d", got)
	}

	// Close 后再调 Watch 必须返回 errNotConnected，且不向 watched/watchStreams 写入孤立项。
	if err := conv.Watch(ctx, other, true); !errors.Is(err, errNotConnected) {
		t.Fatalf("Close 后 Watch(other) 期望 errNotConnected，实际 %v", err)
	}
	if err := conv.Watch(ctx, target, false); !errors.Is(err, errNotConnected) {
		t.Fatalf("Close 后 Watch(target, false) 期望 errNotConnected，实际 %v", err)
	}
	if isWatched(conv, other) || streamCount(conv) != 1 {
		t.Fatalf("Close 后 Watch 不应写入孤立项：otherWatched=%v streams=%d", isWatched(conv, other), streamCount(conv))
	}

	// 放行在途旧流，退出时 releaseWatchStream 应回收旧流并使流表为空。
	close(release)
	if err := <-watchErr; err != nil {
		t.Fatalf("在途 Watch 返回意外错误：%v", err)
	}
	if got := streamCount(conv); got != 0 {
		t.Fatalf("在途旧流退出后流表应为空，实际 streams=%d", got)
	}

	// 校验 releaseWatchStream 身份检查：若流表项已被替换为新流，旧流释放不得误删新流。
	replacement := &watchStream{refs: 1}
	stale := &watchStream{refs: 1}
	conv.mu.Lock()
	conv.watchStreams[target.streamKey()] = replacement
	conv.mu.Unlock()
	conv.releaseWatchStream(target.streamKey(), stale)
	conv.mu.Lock()
	gotStream := conv.watchStreams[target.streamKey()]
	conv.mu.Unlock()
	if gotStream != replacement {
		t.Fatalf("旧流释放误删了替换后的新流：got=%p want=%p", gotStream, replacement)
	}
}

func TestFailedResubscribeStillSendsFallbackUnwatch(t *testing.T) {
	link, _, conv := openedWithHook(t)
	ctx := context.Background()
	target := SubagentTarget("sub-1")

	if err := conv.Watch(ctx, target, true); err != nil {
		t.Fatal(err)
	}
	if err := conv.Watch(ctx, target, false); err != nil {
		t.Fatal(err)
	}
	link.took()

	rpcErr := errors.New("watch rpc timed out")
	link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
		if method == "conv.subagent" && params["watch"] == true {
			return nil, rpcErr
		}
		return nil, nil
	}
	if err := conv.Watch(ctx, target, true); !errors.Is(err, rpcErr) {
		t.Fatalf("重订失败应返回 %v，实际 %v", rpcErr, err)
	}
	if err := conv.Watch(ctx, target, false); err != nil {
		t.Fatalf("重订失败后退订不应报错：%v", err)
	}
	if got := link.watchBools("conv.subagent"); !slices.Equal(got, []bool{true, false}) {
		t.Fatalf("重订超时/失败后再次退订必须补发一次 watch=false 兜底，实际调用序列=%v", got)
	}
}
