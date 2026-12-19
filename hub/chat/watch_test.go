package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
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

type watchHookLink struct {
	mu    sync.Mutex
	calls []call
	hook  func(ctx context.Context, method string, params map[string]any) (json.RawMessage, error)
}

func (l *watchHookLink) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	b, _ := json.Marshal(params)
	l.mu.Lock()
	l.calls = append(l.calls, call{method, string(b)})
	hook := l.hook
	l.mu.Unlock()
	if hook != nil {
		return hook(ctx, method, params)
	}
	return nil, nil
}

func (l *watchHookLink) watchBools(method string) []bool {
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

func (l *watchHookLink) clear() {
	l.mu.Lock()
	l.calls = nil
	l.mu.Unlock()
}

func openedWithHook(t *testing.T) (*watchHookLink, *Client, *Conversation) {
	t.Helper()
	link := &watchHookLink{}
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
	link.clear()
	return link, client, conv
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
		enteredTrue := make(chan struct{}, 1)
		releaseTrue := make(chan struct{})
		link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
			if method == "conv.subagent" && params["watch"] == true {
				enteredTrue <- struct{}{}
				<-releaseTrue
			}
			return nil, nil
		}

		err1 := make(chan error, 1)
		go func() { err1 <- conv.Watch(ctx, target, true) }()
		<-enteredTrue

		err2 := make(chan error, 1)
		go func() { err2 <- conv.Watch(ctx, target, false) }()
		waitCond(t, "退订已登记 seq", func() bool { return !isWatched(conv, target) && streamSeqOf(conv, target) == 2 })

		if got := link.watchBools("conv.subagent"); !reflect.DeepEqual(got, []bool{true}) {
			t.Fatalf("流锁未串行化 RPC：%v", got)
		}
		close(releaseTrue)
		if err := <-err1; err != nil {
			t.Fatal(err)
		}
		if err := <-err2; err != nil {
			t.Fatal(err)
		}
		if got := link.watchBools("conv.subagent"); !reflect.DeepEqual(got, []bool{true, false}) {
			t.Fatalf("应按 true→false 到达核心，实际 %v", got)
		}
		if isWatched(conv, target) || streamCount(conv) != 0 {
			t.Fatalf("退订后应清空本地状态与流表：watched=%v streams=%d", isWatched(conv, target), streamCount(conv))
		}
	})

	t.Run("true失败时等待中的false仍正常下发", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		enteredTrue := make(chan struct{}, 1)
		releaseTrue := make(chan struct{})
		boom := errors.New("watch boom")
		link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
			if method == "conv.subagent" && params["watch"] == true {
				enteredTrue <- struct{}{}
				<-releaseTrue
				return nil, boom
			}
			return nil, nil
		}

		err1 := make(chan error, 1)
		go func() { err1 <- conv.Watch(ctx, target, true) }()
		<-enteredTrue

		err2 := make(chan error, 1)
		go func() { err2 <- conv.Watch(ctx, target, false) }()
		waitCond(t, "退订已登记 seq", func() bool { return !isWatched(conv, target) && streamSeqOf(conv, target) == 2 })

		close(releaseTrue)
		if err := <-err1; !errors.Is(err, boom) {
			t.Fatalf("期望返回 boom，实际 %v", err)
		}
		if err := <-err2; err != nil {
			t.Fatalf("退订应成功，实际 %v", err)
		}
		if got := link.watchBools("conv.subagent"); !reflect.DeepEqual(got, []bool{true, false}) {
			t.Fatalf("核心最终状态必须为 false，实际 %v", got)
		}
		if isWatched(conv, target) || streamCount(conv) != 0 {
			t.Fatalf("退订后应清空本地状态与流表：watched=%v streams=%d", isWatched(conv, target), streamCount(conv))
		}
	})

	t.Run("先入队true被抢占后不再补发迟到true", func(t *testing.T) {
		link, _, conv := openedWithHook(t)
		key := target.streamKey()
		conv.mu.Lock()
		conv.watched[target] = nil
		s := conv.acquireWatchStreamLocked(key)
		s.seq++
		s.wantPushSeq = s.seq
		conv.mu.Unlock()

		// 模拟后发起的退订抢先拿到流锁并发完 false。
		if err := conv.Watch(ctx, target, false); err != nil {
			t.Fatal(err)
		}
		if err := conv.flushWatchStream(ctx, target, key, s, false); err != nil {
			t.Fatal(err)
		}
		conv.releaseWatchStream(key, s)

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
		link.clear()

		enteredFalse := make(chan struct{}, 1)
		releaseFalse := make(chan struct{})
		link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
			if method == "conv.task_output" && params["watch"] == false {
				enteredFalse <- struct{}{}
				<-releaseFalse
			}
			return nil, nil
		}

		err1 := make(chan error, 1)
		go func() { err1 <- conv.Watch(ctx, target, false) }()
		<-enteredFalse

		err2 := make(chan error, 1)
		go func() { err2 <- conv.Watch(ctx, target, true) }()
		waitCond(t, "重订已登记 seq", func() bool { return isWatched(conv, target) && streamSeqOf(conv, target) == 3 })

		close(releaseFalse)
		if err := <-err1; err != nil {
			t.Fatal(err)
		}
		if err := <-err2; err != nil {
			t.Fatal(err)
		}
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
		link.clear()

		key := target.streamKey()
		conv.mu.Lock()
		delete(conv.watched, target)
		s := conv.acquireWatchStreamLocked(key)
		s.seq++
		conv.mu.Unlock()

		// 模拟后发起的重订抢先拿到流锁并发完 true。
		if err := conv.Watch(ctx, target, true); err != nil {
			t.Fatal(err)
		}
		if err := conv.flushWatchStream(ctx, target, key, s, false); err != nil {
			t.Fatal(err)
		}
		conv.releaseWatchStream(key, s)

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
		link.clear()

		enteredFalse := make(chan struct{}, 1)
		releaseFalse := make(chan struct{})
		link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
			if method == "conv.agent_tree" && params["watch"] == false {
				enteredFalse <- struct{}{}
				<-releaseFalse
			}
			return nil, nil
		}

		err1 := make(chan error, 1)
		go func() { err1 <- conv.Watch(ctx, run1, false) }()
		<-enteredFalse

		err2 := make(chan error, 1)
		go func() { err2 <- conv.Watch(ctx, run2, true) }()
		waitCond(t, "run2 已登记订阅", func() bool { return isWatched(conv, run2) && streamSeqOf(conv, run2) == 3 })

		close(releaseFalse)
		if err := <-err1; err != nil {
			t.Fatal(err)
		}
		if err := <-err2; err != nil {
			t.Fatal(err)
		}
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
		link.clear()

		key := run1.streamKey()
		conv.mu.Lock()
		delete(conv.watched, run1)
		s := conv.acquireWatchStreamLocked(key)
		s.seq++
		conv.mu.Unlock()

		// 模拟 run2 抢先拿到共享流锁并发完 true。
		if err := conv.Watch(ctx, run2, true); err != nil {
			t.Fatal(err)
		}
		if err := conv.flushWatchStream(ctx, run1, key, s, false); err != nil {
			t.Fatal(err)
		}
		conv.releaseWatchStream(key, s)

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
		link.clear()
		if err := client.Reconnected(ctx); err != nil {
			t.Fatal(err)
		}
		link.clear()

		// 模拟重开后 sentKnown 被清空、rewatch 刚取出流但尚未加流锁时被并发退订抢先。
		key := swarm.streamKey()
		conv.mu.Lock()
		conv.resetWatchStreamsLocked()
		s := conv.acquireWatchStreamLocked(key)
		conv.mu.Unlock()

		if err := conv.Watch(ctx, swarm, false); err != nil {
			t.Fatal(err)
		}
		if err := conv.flushWatchStream(ctx, swarm, key, s, true); err != nil {
			t.Fatal(err)
		}
		conv.releaseWatchStream(key, s)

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
		link.clear()

		enteredTrue := make(chan struct{}, 1)
		releaseTrue := make(chan struct{})
		link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
			if method == "conv.open" {
				name := params["conv"].(string)
				client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"s1","busy":false}`))
			}
			if method == "conv.swarm" && params["watch"] == true {
				enteredTrue <- struct{}{}
				<-releaseTrue
			}
			return nil, nil
		}

		err1 := make(chan error, 1)
		go func() { err1 <- client.Reconnected(ctx) }()
		<-enteredTrue

		err2 := make(chan error, 1)
		go func() { err2 <- conv.Watch(ctx, swarm, false) }()
		waitCond(t, "退订已登记", func() bool { return !isWatched(conv, swarm) && streamSeqOf(conv, swarm) == 2 })

		close(releaseTrue)
		if err := <-err1; err != nil {
			t.Fatal(err)
		}
		if err := <-err2; err != nil {
			t.Fatal(err)
		}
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
		link.clear()

		enteredTrue := make(chan struct{}, 1)
		releaseTrue := make(chan struct{})
		link.hook = func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
			if method == coreapi.MethodConvSwarmEarlier {
				return json.RawMessage(`{"stale":true,"messages":[]}`), nil
			}
			if method == "conv.swarm" && params["watch"] == true {
				enteredTrue <- struct{}{}
				<-releaseTrue
			}
			return nil, nil
		}

		err1 := make(chan error, 1)
		go func() {
			_, err := conv.LoadSwarmEarlier(ctx, 5, 0, 0)
			err1 <- err
		}()
		<-enteredTrue

		err2 := make(chan error, 1)
		go func() { err2 <- conv.Watch(ctx, swarm, false) }()
		waitCond(t, "退订已登记", func() bool { return !isWatched(conv, swarm) && streamSeqOf(conv, swarm) == 3 })

		close(releaseTrue)
		if err := <-err1; err != nil {
			t.Fatal(err)
		}
		if err := <-err2; err != nil {
			t.Fatal(err)
		}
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
		link.clear()

		key := swarm.streamKey()
		conv.mu.Lock()
		s := conv.acquireWatchStreamLocked(key)
		s.seq++
		s.wantPushSeq = s.seq
		conv.mu.Unlock()

		if err := conv.Watch(ctx, swarm, false); err != nil {
			t.Fatal(err)
		}
		if err := conv.flushWatchStream(ctx, swarm, key, s, true); err != nil {
			t.Fatal(err)
		}
		conv.releaseWatchStream(key, s)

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
		link.clear()
		link.hook = func(_ context.Context, method string, _ map[string]any) (json.RawMessage, error) {
			if method == coreapi.MethodConvSwarmEarlier {
				return json.RawMessage(`{"stale":true,"messages":[]}`), nil
			}
			return nil, nil
		}
		if _, err := conv.LoadSwarmEarlier(ctx, 5, 0, 0); err != nil {
			t.Fatal(err)
		}
		if got := link.watchBools("conv.swarm"); !reflect.DeepEqual(got, []bool{true}) {
			t.Fatalf("订阅中 stale 应触发重订，实际 %v", got)
		}
	})
}
