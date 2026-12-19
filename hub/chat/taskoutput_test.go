package chat

import (
	"context"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/tasks"
)

func TestTaskOutputWatchAndPushes(t *testing.T) {
	link, client, conv, notified := opened(t)
	ctx := context.Background()
	*notified = 0
	client.Handle(line(`{"type":"conv.task_output","conv":"w1","task":"t1","text":"早到的"}`))
	if _, ok := conv.TaskOutput("t1"); ok || *notified != 0 {
		t.Fatal("没看着的输出也收下了")
	}
	if err := conv.Watch(ctx, OutputTarget("t1"), true); err != nil {
		t.Fatal(err)
	}
	if _, ok := conv.TaskOutput("t1"); ok {
		t.Fatal("还没推来就有输出")
	}
	client.Handle(line(`{"type":"conv.task_output","conv":"w1","task":"t1","text":"ok\n","total_bytes":9000,"truncated":true}`))
	if out, ok := conv.TaskOutput("t1"); !ok || out != (tasks.Output{Text: "ok\n", TotalBytes: 9000, Truncated: true}) || *notified != 1 {
		t.Fatalf("推来的输出 %+v %v，通知 %d 次", out, ok, *notified)
	}
	client.Handle(line(`{"type":"conv.task_output","conv":"w1","task":"t1","text":"ok\nmore\n","total_bytes":9005,"truncated":true}`))
	if out, _ := conv.TaskOutput("t1"); out.Text != "ok\nmore\n" {
		t.Fatalf("变了的输出 %+v", out)
	}

	client.Disconnected()
	if err := client.Reconnected(ctx); err != nil {
		t.Fatal(err)
	}
	if err := conv.Watch(ctx, OutputTarget("t1"), false); err != nil {
		t.Fatal(err)
	}
	var got []call
	for _, c := range link.took() {
		if c.method != "conv.open" {
			got = append(got, c)
		}
	}
	want := []call{
		{"conv.task_output", `{"conv":"w1","task":"t1","watch":true}`},
		{"conv.task_output", `{"conv":"w1","task":"t1","watch":true}`},
		{"conv.task_output", `{"conv":"w1","task":"t1","watch":false}`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("请求：\n%v\n要的是\n%v", got, want)
	}
	if _, ok := conv.TaskOutput("t1"); ok {
		t.Fatal("不看了还留着输出")
	}
}

func TestRewatchSendsEachTargetOnce(t *testing.T) {
	link, client, conv, _ := opened(t)
	ctx := context.Background()
	for _, target := range []Target{OutputTarget("t1"), SubagentTarget("toolu_1"), OutputTarget("t1"), OutputTarget("t2")} {
		if err := conv.Watch(ctx, target, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := conv.Watch(ctx, OutputTarget("t2"), false); err != nil {
		t.Fatal(err)
	}
	link.took()
	client.Disconnected()
	if err := client.Reconnected(ctx); err != nil {
		t.Fatal(err)
	}
	want := []call{
		{"conv.open", ""},
		{"conv.subagent", `{"conv":"w1","tool_use_id":"toolu_1","watch":true}`},
		{"conv.task_output", `{"conv":"w1","task":"t1","watch":true}`},
	}
	got := link.took()
	if len(got) > 0 && got[0].method == "conv.open" {
		got[0].params = ""
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("重连后：\n%v\n要的是\n%v", got, want)
	}
}

func TestWatchedRevUpdatesByTargetAndState(t *testing.T) {
	_, client, conv, _ := opened(t)
	ctx := context.Background()

	type watchRevs struct {
		taskOutput, subagent, swarmBoard, agentTreeBoard, workflow uint64
	}
	revs := func() watchRevs {
		r, _, _ := conv.Versions()
		return watchRevs{r.TaskOutput, r.Subagent, r.SwarmBoard, r.AgentTreeBoard, r.Workflow}
	}
	diff := func(before, after watchRevs) watchRevs {
		return watchRevs{
			taskOutput:     after.taskOutput - before.taskOutput,
			subagent:       after.subagent - before.subagent,
			swarmBoard:     after.swarmBoard - before.swarmBoard,
			agentTreeBoard: after.agentTreeBoard - before.agentTreeBoard,
			workflow:       after.workflow - before.workflow,
		}
	}
	step := func(what string, want watchRevs, fn func()) {
		t.Helper()
		before := revs()
		fn()
		if got := diff(before, revs()); got != want {
			t.Fatalf("%s：delta=%+v，要=%+v", what, got, want)
		}
	}

	// 未订阅任何扩展时，conv.state 的 tasks/swarm/agent_tree 变化不推进任何订阅序号。
	step("未订阅 conv.state.tasks", watchRevs{}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"t1","state":"running"}]}`))
	})

	// 仅订阅 OutputTarget 时，conv.state.tasks 不推进；conv.task_output 只推进 TaskOutput。
	if err := conv.Watch(ctx, OutputTarget("t1"), true); err != nil {
		t.Fatal(err)
	}
	step("仅订阅 OutputTarget conv.state.tasks", watchRevs{}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"t1","state":"completed"}]}`))
	})
	step("conv.task_output", watchRevs{taskOutput: 1}, func() {
		client.Handle(line(`{"type":"conv.task_output","conv":"w1","task":"t1","text":"hi\n"}`))
	})
	if err := conv.Watch(ctx, OutputTarget("t1"), false); err != nil {
		t.Fatal(err)
	}

	// 订阅 SubagentTarget 时，conv.subagent 与 conv.state.tasks 均只推进 Subagent。
	if err := conv.Watch(ctx, SubagentTarget("tu1"), true); err != nil {
		t.Fatal(err)
	}
	step("conv.subagent", watchRevs{subagent: 1}, func() {
		client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"tu1","full":true,"items":[]}`))
	})
	step("订阅 SubagentTarget conv.state.tasks", watchRevs{subagent: 1}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"tu1","type":"local_agent","state":"failed","error":"boom"}]}`))
	})
	if err := conv.Watch(ctx, SubagentTarget("tu1"), false); err != nil {
		t.Fatal(err)
	}

	// 订阅 SwarmTarget 时，首份 conv.swarm 到达前 conv.state.swarm 只推进 SwarmBoard；Loaded 后由 conv.swarm 驱动。
	if err := conv.Watch(ctx, SwarmTarget(), true); err != nil {
		t.Fatal(err)
	}
	step("SwarmBoard 未 Loaded 时 conv.state.swarm", watchRevs{swarmBoard: 1}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"swarm":{"id":"sw1","workingCount":1}}`))
	})
	step("conv.swarm", watchRevs{swarmBoard: 1}, func() {
		client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw1","head":1,"total":1}`))
	})
	step("SwarmBoard 已 Loaded 后 conv.state.swarm", watchRevs{}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"swarm":{"id":"sw1","workingCount":2}}`))
	})
	if err := conv.Watch(ctx, SwarmTarget(), false); err != nil {
		t.Fatal(err)
	}

	// 订阅 AgentTreeTarget 时，首份 conv.agent_tree 到达前看板按 conv.state 垫着，process 变更只推进 AgentTreeBoard。
	if err := conv.Watch(ctx, AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	step("执行树看板不读任务", watchRevs{}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"wf1","type":"local_workflow","state":"running"}]}`))
	})
	step("订阅 AgentTreeTarget 时 process 变化", watchRevs{agentTreeBoard: 1}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true}`))
	})

	// 同时订阅全部 5 类目标时，各自推送和状态变化只推进受影响的序号，互不牵连。
	for _, target := range []Target{OutputTarget("t1"), SubagentTarget("tu1"), SwarmTarget(), WorkflowTarget("wf1")} {
		if err := conv.Watch(ctx, target, true); err != nil {
			t.Fatal(err)
		}
	}
	// 先推一份基线执行树，让执行树看板和工作流页都完成首次加载。
	step("全订阅下首份 conv.agent_tree 基线", watchRevs{agentTreeBoard: 1, workflow: 1}, func() {
		client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","nodes":[
			{"id":"n1","depth":1,"status":"running","activity":"init"},
			{"id":"wf1","depth":1,"typeName":"workflow","status":"running"},
			{"id":"a1","parentId":"wf1","depth":2,"status":"running","activity":"init"}]}`))
	})
	step("全订阅下 conv.task_output", watchRevs{taskOutput: 1}, func() {
		client.Handle(line(`{"type":"conv.task_output","conv":"w1","task":"t1","text":"only-out\n"}`))
	})
	step("全订阅下 conv.subagent", watchRevs{subagent: 1}, func() {
		client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"tu1","full":true,"items":[]}`))
	})
	step("全订阅下 conv.swarm", watchRevs{swarmBoard: 1}, func() {
		client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw1","head":2,"total":2}`))
	})
	step("全订阅下 conv.agent_tree 仅变更普通节点", watchRevs{agentTreeBoard: 1}, func() {
		client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","nodes":[
			{"id":"n1","depth":1,"status":"running","activity":"step2"},
			{"id":"wf1","depth":1,"typeName":"workflow","status":"running"},
			{"id":"a1","parentId":"wf1","depth":2,"status":"running","activity":"init"}]}`))
	})
	step("全订阅下 conv.agent_tree 仅变更工作流子代理", watchRevs{workflow: 1}, func() {
		client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","nodes":[
			{"id":"n1","depth":1,"status":"running","activity":"step2"},
			{"id":"wf1","depth":1,"typeName":"workflow","status":"running"},
			{"id":"a1","parentId":"wf1","depth":2,"status":"running","activity":"done"}]}`))
	})
	step("全订阅下 conv.state.tasks 仅变更无关任务", watchRevs{subagent: 1}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"wf1","type":"local_workflow","state":"running"},{"id":"other","state":"running"}]}`))
	})
	step("全订阅下 conv.state.swarm（看板已 Loaded）", watchRevs{subagent: 1}, func() {
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"swarm":{"id":"sw1","workingCount":3}}`))
	})
}
