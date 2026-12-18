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

	rev := func() uint64 {
		r, _, _ := conv.Versions()
		return r.Watched
	}

	// 未订阅任何扩展时，conv.state 的 tasks/swarm/agent_tree 变化不推进 Watched。
	base := rev()
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"t1","state":"running"}]}`))
	if got := rev(); got != base {
		t.Fatalf("未订阅时 conv.state 不应递增 Watched：before=%d after=%d", base, got)
	}

	// 仅订阅 OutputTarget 时，conv.state.tasks 不推进 Watched；conv.task_output 推进 Watched。
	if err := conv.Watch(ctx, OutputTarget("t1"), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"t1","state":"completed"}]}`))
	if got := rev(); got != base {
		t.Fatalf("仅订阅 OutputTarget 时 conv.state.tasks 不应递增 Watched：before=%d after=%d", base, got)
	}
	client.Handle(line(`{"type":"conv.task_output","conv":"w1","task":"t1","text":"hi\n"}`))
	afterOut := rev()
	if afterOut <= base {
		t.Fatalf("conv.task_output 应递增 Watched：before=%d after=%d", base, afterOut)
	}
	if err := conv.Watch(ctx, OutputTarget("t1"), false); err != nil {
		t.Fatal(err)
	}

	// 订阅 SubagentTarget 时，conv.subagent 与 conv.state.tasks 均推进 Watched。
	if err := conv.Watch(ctx, SubagentTarget("tu1"), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"tu1","full":true,"items":[]}`))
	afterSub := rev()
	if afterSub <= afterOut {
		t.Fatalf("conv.subagent 应递增 Watched：before=%d after=%d", afterOut, afterSub)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"tasks":[{"id":"tu1","type":"local_agent","state":"failed","error":"boom"}]}`))
	afterSubState := rev()
	if afterSubState <= afterSub {
		t.Fatalf("订阅 SubagentTarget 时 conv.state.tasks 应递增 Watched：before=%d after=%d", afterSub, afterSubState)
	}
	if err := conv.Watch(ctx, SubagentTarget("tu1"), false); err != nil {
		t.Fatal(err)
	}

	// 订阅 SwarmTarget 时，首份 conv.swarm 到达前 conv.state.swarm 推进 Watched；Loaded 后由 conv.swarm 驱动。
	if err := conv.Watch(ctx, SwarmTarget(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"swarm":{"id":"sw1","workingCount":1}}`))
	afterSwarmFallback := rev()
	if afterSwarmFallback <= afterSubState {
		t.Fatalf("SwarmBoard 未 Loaded 时 conv.state.swarm 应递增 Watched：before=%d after=%d", afterSubState, afterSwarmFallback)
	}
	client.Handle(line(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw1","head":1,"total":1}`))
	afterSwarmPush := rev()
	if afterSwarmPush <= afterSwarmFallback {
		t.Fatalf("conv.swarm 应递增 Watched：before=%d after=%d", afterSwarmFallback, afterSwarmPush)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"swarm":{"id":"sw1","workingCount":2}}`))
	if got := rev(); got != afterSwarmPush {
		t.Fatalf("SwarmBoard 已 Loaded 后 conv.state.swarm 不应重复递增 Watched：before=%d after=%d", afterSwarmPush, got)
	}
	if err := conv.Watch(ctx, SwarmTarget(), false); err != nil {
		t.Fatal(err)
	}

	// 订阅 AgentTreeTarget（执行树与工作流共用）时，conv.state.tasks 与 process 变更应推进 Watched。
	if err := conv.Watch(ctx, AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true,"tasks":[{"id":"wf1","type":"workflow","state":"running"}]}`))
	afterWfTask := rev()
	if afterWfTask <= afterSwarmPush {
		t.Fatalf("订阅 AgentTreeTarget 时 conv.state.tasks 应递增 Watched：before=%d after=%d", afterSwarmPush, afterWfTask)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":false}`))
	afterProcess := rev()
	if afterProcess <= afterWfTask {
		t.Fatalf("订阅 AgentTreeTarget 时 process 变化应递增 Watched：before=%d after=%d", afterWfTask, afterProcess)
	}
}
