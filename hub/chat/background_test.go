package chat

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

const doneRoot = `{"id":"r1","role":"旧审查","status":"completed","startedAt":100000}`

func TestDispatchedThisTurnKeepsMillisecondPrecision(t *testing.T) {
	s := State{Busy: true, TurnStartedAt: 200500}
	for _, tc := range []struct {
		started int64
		want    int
	}{{199999, 0}, {200000, 1}, {200499, 0}, {200500, 1}, {200501, 1}} {
		if got := s.dispatchedThisTurn([]coreapi.AgentTreeRootSummary{{StartedAt: tc.started}}); got != tc.want {
			t.Errorf("started %d: got %d, want %d", tc.started, got, tc.want)
		}
	}
}

func TestBackgroundDispatchedThisTurnByTurnStart(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true,"agent_tree":{"totalNodes":1,"roots":[` + doneRoot + `]}}`))
	if bg := conv.Background(); bg.Active || !bg.HasEntries || bg.Total != 1 {
		t.Fatalf("空闲且只有上一轮的已完成节点：应不活跃但有入口，got %+v", bg)
	}

	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("核心还没报本轮开始时刻：不应活跃，got %+v", bg)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"busy":true,"turn_started_at":200500}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("本轮还没派出：不应活跃，got %+v", bg)
	}

	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"agent_tree":{"totalNodes":2,"roots":[` + doneRoot + `,{"id":"r2","role":"新审查","status":"completed","startedAt":200000}]}}`))
	bg := conv.Background()
	if !bg.Active || bg.Running != 0 || bg.Rest != 1 || bg.Total != 2 || bg.Tone != BackgroundToneRunning {
		t.Fatalf("本轮派出过且本轮未结束：应活跃，got %+v", bg)
	}

	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done"}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("本轮结束后应退场，got %+v", bg)
	}
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("下一轮刚开始不应把上一轮派出的算进来，got %+v", bg)
	}
}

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

func TestAgentDockCountMatchesActiveRows(t *testing.T) {
	s := State{Process: true, AgentTree: &coreapi.AgentTreeState{
		ActiveCount: 3, TotalNodes: 5,
		Roots: []coreapi.AgentTreeRootSummary{
			{ID: "a", Status: sessionproto.AgentNodeRunning, ActiveCount: 3},
			{ID: "b", Status: sessionproto.AgentNodeWaiting},
			{ID: "c", Status: sessionproto.AgentNodeCompleted},
		},
	}}
	if bg := s.BackgroundStatus(false); bg.Rest != 2 || bg.Running != 3 || bg.Total != 5 {
		t.Fatalf("运行及等待的根节点各占一行，子节点只计入运行数和总数：%+v", bg)
	}
	s.Tasks = []tasks.Task{{ID: "a", Kind: tasks.KindAgent, State: tasks.StateRunning}, {ID: "d", Kind: tasks.KindAgent, State: tasks.StateRunning}}
	if bg := s.BackgroundStatus(false); bg.Rest != 3 {
		t.Fatalf("未归入执行树的代理额外占一行：%+v", bg)
	}
}

func TestBackgroundStatusIgnoresKilledRoots(t *testing.T) {
	s := State{
		Process: true,
		AgentTree: &coreapi.AgentTreeState{
			TotalNodes: 2,
			Roots: []coreapi.AgentTreeRootSummary{
				{ID: "w", Role: "被杀等待根", Status: sessionproto.AgentNodeWaiting, Killed: true, Activity: "等待中"},
				{ID: "r", Role: "被杀运行根", Status: sessionproto.AgentNodeRunning, Killed: true, Activity: "旧动作"},
			},
		},
	}
	bg := s.BackgroundStatus(false)
	if bg.Active || bg.Running != 0 || bg.Rest != 0 || bg.Activity != "" {
		t.Fatalf("已终止根节点不应计入等待或当前动作：%+v", bg)
	}
}
