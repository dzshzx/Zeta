package chat

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

const doneRoot = `{"id":"r1","role":"旧审查","status":"completed"}`

// 本轮开始时记下已有根节点；本轮里新出现的根节点（哪怕已跑完）算「本轮派出过」，本轮结束即退场。
func TestBackgroundDispatchedThisTurnByRootBaseline(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true,"agent_tree":{"totalNodes":1,"roots":[` + doneRoot + `]}}`))
	if bg := conv.Background(); bg.Active || !bg.HasEntries || bg.Total != 1 {
		t.Fatalf("空闲且只有上一轮的已完成节点：应不活跃但有入口，got %+v", bg)
	}

	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"busy":true}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("本轮还没派出：不应活跃，got %+v", bg)
	}

	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"agent_tree":{"totalNodes":2,"roots":[` + doneRoot + `,{"id":"r2","role":"新审查","status":"completed"}]}}`))
	bg := conv.Background()
	if !bg.Active || bg.Running != 0 || bg.Lane != 1 || bg.Total != 2 || bg.Tone != BackgroundToneRunning {
		t.Fatalf("本轮派出过且本轮未结束：应活跃，got %+v", bg)
	}

	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done"}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("本轮结束后应退场，got %+v", bg)
	}
}

// 中途接入（整份状态一来就在忙）说不出本轮之前有哪些根节点：已跑完的根节点不算本轮派出，只看是否还有东西在跑。
func TestBackgroundMidTurnJoinUnknownBaseline(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","busy":true,"process":true,"agent_tree":{"totalNodes":1,"roots":[` + doneRoot + `]}}`))
	if bg := conv.Background(); bg.Active {
		t.Fatalf("中途接入、无运行节点：不应活跃，got %+v", bg)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"agent_tree":{"totalNodes":2,"activeCount":1,"roots":[` + doneRoot + `,{"id":"r2","status":"running","activity":"跑测试","activeCount":1}]}}`))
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
	running := State{Process: true, Busy: true, AgentTree: tree, Tasks: cmds}.BackgroundStatus(true, 0)
	if running.Total != 5 || running.Running != 2 || !running.Active || running.AgentsOnly {
		t.Fatalf("运行时：总数 5、在跑 2、含命令不算纯代理，got %+v", running)
	}
	if running.Activity != "Android Chat Auditor · 检索界面入口" {
		t.Fatalf("泳道那句应取运行中根节点自己的进度，got %q", running.Activity)
	}

	idleTree := *tree
	idleTree.ActiveCount = 0
	idleTree.Roots = []coreapi.AgentTreeRootSummary{{ID: "a", Status: "completed"}, {ID: "b", Status: "completed"}, {ID: "c", Status: "completed"}}
	idle := State{Process: true, AgentTree: &idleTree, Tasks: cmds}.BackgroundStatus(false, 0)
	if idle.Total != running.Total || idle.Active || !idle.HasEntries {
		t.Fatalf("空闲时总数不变、不活跃、仍有入口，got %+v", idle)
	}

	onlyTasks := State{Tasks: cmds}.BackgroundStatus(false, 0)
	if onlyTasks.Total != 2 || !onlyTasks.HasEntries {
		t.Fatalf("只有后台任务时 N 不能是 0，got %+v", onlyTasks)
	}
}

// 告警（失败节点）只影响颜色，不让历史执行树一直显示：空闲时有失败也不活跃、不着警告色。
func TestBackgroundFailureOnlyAffectsTone(t *testing.T) {
	failedTree := &coreapi.AgentTreeState{TotalNodes: 2, AlertCount: 1, Roots: []coreapi.AgentTreeRootSummary{
		{ID: "a", Status: sessionproto.AgentNodeFailed},
		{ID: "b", Status: sessionproto.AgentNodeCompleted},
	}}
	idle := State{Process: true, AgentTree: failedTree}.BackgroundStatus(false, 0)
	if idle.Active || idle.Tone != BackgroundToneNeutral {
		t.Fatalf("有失败且空闲：不活跃、中性色，got %+v", idle)
	}
	runningTree := *failedTree
	runningTree.ActiveCount = 1
	runningTree.Roots = append(runningTree.Roots, coreapi.AgentTreeRootSummary{ID: "c", Status: sessionproto.AgentNodeRunning, ActiveCount: 1})
	busy := State{Process: true, Busy: true, AgentTree: &runningTree}.BackgroundStatus(true, 0)
	if !busy.Active || busy.Tone != BackgroundToneWarning {
		t.Fatalf("在跑且有失败：活跃、警告色，got %+v", busy)
	}
}
