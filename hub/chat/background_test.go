package chat

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

// 上一轮派出、已跑完的根节点（开始于 100 秒）。
const doneRoot = `{"id":"r1","role":"旧审查","status":"completed","startedAt":100000}`

// 本轮派出：根节点开始时刻不早于核心报的本轮开始时刻（哪怕已跑完）即算，本轮结束即退场。
func TestBackgroundDispatchedThisTurnByTurnStart(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true,"agent_tree":{"totalNodes":1,"roots":[` + doneRoot + `]}}`))
	if bg := conv.Background(); bg.Active || !bg.HasEntries || bg.Total != 1 {
		t.Fatalf("空闲且只有上一轮的已完成节点：应不活跃但有入口，got %+v", bg)
	}

	// 中枢先知道本轮开始、核心状态还没到：不拿手上旧的开始时刻去比
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("核心还没报本轮开始时刻：不应活跃，got %+v", bg)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"busy":true,"turn_started_at":200500}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("本轮还没派出：不应活跃，got %+v", bg)
	}

	// Antigravity 的开始时刻只精确到秒：与本轮开始同一秒的根节点也算本轮
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"agent_tree":{"totalNodes":2,"roots":[` + doneRoot + `,{"id":"r2","role":"新审查","status":"completed","startedAt":200000}]}}`))
	bg := conv.Background()
	if !bg.Active || bg.Running != 0 || bg.Rest != 1 || bg.Total != 2 || bg.Tone != BackgroundToneRunning {
		t.Fatalf("本轮派出过且本轮未结束：应活跃，got %+v", bg)
	}

	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done"}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("本轮结束后应退场，got %+v", bg)
	}
	// 下一轮开始、核心状态还没到：上一轮的开始时刻已清掉，上一轮派出的 r2 不算本轮
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("下一轮刚开始不应把上一轮派出的算进来，got %+v", bg)
	}
}

// 核心不知道本轮何时开始（接回进程，turn_started_at 为 0）：已跑完的根节点不算本轮派出，只看是否还有东西在跑。
func TestBackgroundUnknownTurnStart(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","busy":true,"process":true,"agent_tree":{"totalNodes":1,"roots":[` + doneRoot + `]}}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("不知道本轮开始、无运行节点：不应活跃，got %+v", bg)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"agent_tree":{"totalNodes":2,"activeCount":1,"roots":[` + doneRoot + `,{"id":"r2","status":"running","activity":"跑测试","activeCount":1,"startedAt":300000}]}}`))
	if bg := conv.Background(); !bg.Active || bg.Running != 1 || bg.Activity != "跑测试" {
		t.Fatalf("有运行节点即活跃，got %+v", bg)
	}
}

// 菜单项与抽屉标题的 N 是总数（执行树节点 + 工作板成员 + 普通后台任务），运行与否不变；泳道数字是正在跑的个数。
func TestBackgroundTotalIsSumAndStable(t *testing.T) {
	tree := &coreapi.AgentTreeState{TotalNodes: 3, ActiveCount: 2, Roots: []coreapi.AgentTreeRootSummary{
		{ID: "a", Status: sessionproto.AgentNodeRunning, ActiveCount: 1, Activity: "检索界面入口", Role: "Android Chat Auditor"},
		{ID: "b", Status: sessionproto.AgentNodeRunning, ActiveCount: 1},
		{ID: "c", Status: sessionproto.AgentNodeCompleted},
	}}
	cmds := []tasks.Task{
		{ID: "t1", Kind: tasks.KindCommand, State: tasks.StateCompleted, Description: "npm run build"},
		{ID: "t2", Kind: tasks.KindCommand, State: tasks.StateCompleted, Description: "go test ./..."},
	}
	running := State{Process: true, Busy: true, AgentTree: tree, Tasks: cmds}.BackgroundStatus(true)
	if running.Total != 5 || running.Running != 2 || !running.Active || !running.AgentsOnly {
		t.Fatalf("运行时：总数 5、在跑 2、在跑的都是代理（命令已跑完），got %+v", running)
	}
	if running.Activity != "Android Chat Auditor · 检索界面入口" {
		t.Fatalf("泳道那句应取运行中根节点自己的进度，got %q", running.Activity)
	}

	idleTree := *tree
	idleTree.ActiveCount = 0
	idleTree.Roots = []coreapi.AgentTreeRootSummary{{ID: "a", Status: "completed"}, {ID: "b", Status: "completed"}, {ID: "c", Status: "completed"}}
	idle := State{Process: true, AgentTree: &idleTree, Tasks: cmds}.BackgroundStatus(false)
	if idle.Total != running.Total || idle.Active || !idle.HasEntries {
		t.Fatalf("空闲时总数不变、不活跃、仍有入口，got %+v", idle)
	}

	onlyTasks := State{Tasks: cmds}.BackgroundStatus(false)
	if onlyTasks.Total != 2 || !onlyTasks.HasEntries || onlyTasks.AgentsOnly {
		t.Fatalf("只有后台命令：N 不能是 0，不算纯代理，got %+v", onlyTasks)
	}
}

// 告警（失败节点）只影响颜色，不让历史执行树一直显示：空闲时有失败也不活跃、不着警告色。
func TestBackgroundFailureOnlyAffectsTone(t *testing.T) {
	failedTree := &coreapi.AgentTreeState{TotalNodes: 2, AlertCount: 1, Roots: []coreapi.AgentTreeRootSummary{
		{ID: "a", Status: sessionproto.AgentNodeFailed},
		{ID: "b", Status: sessionproto.AgentNodeCompleted},
	}}
	idle := State{Process: true, AgentTree: failedTree}.BackgroundStatus(false)
	if idle.Active || idle.Tone != BackgroundToneNeutral {
		t.Fatalf("有失败且空闲：不活跃、中性色，got %+v", idle)
	}
	runningTree := *failedTree
	runningTree.ActiveCount = 1
	runningTree.Roots = append(runningTree.Roots, coreapi.AgentTreeRootSummary{ID: "c", Status: sessionproto.AgentNodeRunning, ActiveCount: 1})
	busy := State{Process: true, Busy: true, AgentTree: &runningTree}.BackgroundStatus(true)
	if !busy.Active || busy.Tone != BackgroundToneWarning {
		t.Fatalf("在跑且有失败：活跃、警告色，got %+v", busy)
	}
}

// Kind 只看在跑的：跑完的后台命令、这一轮派出过已结束的子代理都不改变它。
func TestBackgroundKindOnlyCountsRunning(t *testing.T) {
	cmd := tasks.Task{ID: "t1", Kind: tasks.KindCommand, State: tasks.StateCompleted}
	agent := tasks.Task{ID: "t2", Kind: tasks.KindAgent, State: tasks.StateRunning}
	workflow := workflowTask(tasks.StateRunning, coreapi.WorkflowPhase{Title: "审查", Total: 2, Running: 2})
	ended := &coreapi.AgentTreeState{TotalNodes: 1, Roots: []coreapi.AgentTreeRootSummary{{ID: "a", Status: sessionproto.AgentNodeCompleted, StartedAt: 5000}}}
	running := cmd
	running.State = tasks.StateRunning
	for _, tc := range []struct {
		want string
		s    State
	}{
		{BackgroundKindAgents, State{Process: true, Tasks: []tasks.Task{cmd, agent}}},
		{BackgroundKindMixed, State{Process: true, Tasks: []tasks.Task{running, agent}}},
		{BackgroundKindWorkflow, State{Process: true, Busy: true, TurnStartedAt: 5000, Tasks: []tasks.Task{workflow}, AgentTree: ended}},
	} {
		if bg := tc.s.BackgroundStatus(tc.s.Busy); bg.Kind != tc.want {
			t.Errorf("%+v，要 %s", bg, tc.want)
		}
	}
	bg := State{Process: true, Tasks: []tasks.Task{workflow, cmd, agent}}.BackgroundStatus(false)
	if len(bg.Extra) != 2 || bg.Extra[0] != "t1" || bg.Extra[1] != "t2" {
		t.Errorf("单独列出的任务：%v", bg.Extra)
	}
}
