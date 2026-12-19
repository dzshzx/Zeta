package chat

import (
	"context"
	"fmt"
	"strings"
	"testing"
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
	// push 推一份执行树：普通子代理 tree、w1 和 w2 各自的子代理此刻在做的事；返回两个序号各推进了多少。
	push := func(tree, w1, w2 string) (watched, workflow uint64) {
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
		return after.Watched - before.Watched, after.Workflow - before.Workflow
	}
	expect := func(what string, watched, workflow, wantWatched, wantWorkflow uint64) {
		t.Helper()
		if watched != wantWatched || workflow != wantWorkflow {
			t.Errorf("%s：watched +%d workflow +%d，要 +%d +%d", what, watched, workflow, wantWatched, wantWorkflow)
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
	state := func(fields string) (watched, workflow bool) {
		before, _, _ := conv.Versions()
		client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,` + fields + `}`))
		after, _, _ := conv.Versions()
		return after.Watched != before.Watched, after.Workflow != before.Workflow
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
		if watched, workflow := state(tc.fields); watched || workflow != tc.workflow {
			t.Errorf("%s：watched %v workflow %v", tc.what, watched, workflow)
		}
	}
	if _, workflow := state(`"process":true`); !workflow {
		t.Error("进程来去会改变工作流的结局")
	}
}
