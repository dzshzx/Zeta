package chat

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

func TestAgentTreeWatchPushAndReconnect(t *testing.T) {
	link, client, conv, notified := opened(t)
	ctx := context.Background()

	*notified = 0
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","full":true,"sessionId":"s1","nodes":[]}`))
	if b := conv.AgentTreeBoard(); b.Watched || b.Loaded || b.Rev != 0 || *notified != 0 {
		t.Fatalf("未订阅时不应接收推送：%+v notified=%d", b, *notified)
	}

	revsBefore, _, _ := conv.Versions()

	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true,"agent_tree":{
		"totalNodes":2,"activeCount":1,"alertCount":0,
		"roots":[{"id":"dc-1","typeName":"DeepCoder","role":"编码协调","label":"DeepCoder","status":"waiting"}]
	}}`))
	revsState, _, _ := conv.Versions()
	if revsState.AgentTree <= revsBefore.AgentTree || revsState.StateUrgent <= revsBefore.StateUrgent {
		t.Fatalf("agent_tree 摘要应推进 AgentTree 与 StateUrgent 版本号：before=%+v after=%+v", revsBefore, revsState)
	}
	fallback := conv.AgentTreeBoard()
	if fallback.Mode != AgentTreeModeBoost || fallback.BoostKind != BoostKindCoding || len(fallback.Nodes) != 1 {
		t.Fatalf("未订阅兜底看板不对：%+v", fallback)
	}

	if err := conv.Watch(ctx, AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 1 || got[0].method != coreapi.MethodConvAgentTree || got[0].params != `{"conv":"w1","watch":true}` {
		t.Fatalf("订阅请求不对：%+v", got)
	}

	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","full":true,"sessionId":"s1","totalNodes":6,"activeCount":1,"totalMessages":3,
		"nodes":[
			{"id":"dc-1","parentId":"s1","depth":1,"typeName":"DeepCoder","role":"实现执行树","label":"DeepCoder","status":"waiting","model":"claude-opus-4-6","spawnStepIndex":3,"startedAt":1000,"updatedAt":5000},
			{"id":"l0-1","parentId":"dc-1","depth":2,"typeName":"DeepCoderWorkerL0","role":"初稿实现","label":"L0-1","status":"completed","spawnStepIndex":1,"startedAt":1500,"updatedAt":3000},
			{"id":"imp-1","parentId":"dc-1","depth":2,"typeName":"DeepCoderImprovementWorker","role":"质量精修","label":"Improve-1","status":"completed","spawnStepIndex":4,"startedAt":3100,"updatedAt":4200},
			{"id":"l0-2","parentId":"dc-1","depth":2,"typeName":"DeepCoderWorkerL0","role":"二次返修","label":"L0-2","status":"running","spawnStepIndex":8,"startedAt":4300,"updatedAt":5000},
			{"id":"sw-1","parentId":"s1","depth":1,"typeName":"worker","role":"Swarm Worker (w1)","label":"w1","status":"running","swarmMember":true,"spawnStepIndex":2}
		],
		"messages":[
			{"id":"m1","nodeId":"dc-1","fromId":"l0-1","toId":"dc-1","kind":"report","preview":"初稿完成","time":"10:01:00"},
			{"id":"m2","nodeId":"sw-1","fromId":"s1","toId":"sw-1","kind":"delegate","preview":"swarm 任务","time":"10:01:10"},
			{"id":"m3","nodeId":"s1","fromId":"system","toId":"s1","kind":"notice","preview":"[Notice] stopped","time":"10:02:00"}
		]
	}`))
	revsWatched, _, _ := conv.Versions()
	if revsWatched.AgentTreeBoard <= revsState.AgentTreeBoard {
		t.Fatalf("conv.agent_tree 推送应递增 Revs.AgentTreeBoard：before=%d after=%d", revsState.AgentTreeBoard, revsWatched.AgentTreeBoard)
	}

	b := conv.AgentTreeBoard()
	if !b.Watched || !b.Loaded || b.Rev != 1 || b.Mode != AgentTreeModeBoost || b.BoostKind != BoostKindCoding {
		t.Fatalf("投影头信息不对：%+v", b)
	}
	if len(b.Nodes) != 4 || b.TotalNodes != 4 || b.ActiveCount != 1 {
		t.Fatalf("纯 swarm 成员应被看板过滤：nodes=%d total=%d active=%d", len(b.Nodes), b.TotalNodes, b.ActiveCount)
	}
	if len(b.Pipelines) != 1 || len(b.Pipelines[0].Rounds) != 2 {
		t.Fatalf("应投影为 1 条流水线、2 轮重入：%+v", b.Pipelines)
	}
	if len(b.Pipelines[0].Rounds[0].Stages) != 2 || len(b.Pipelines[0].Rounds[1].Stages) != 1 {
		t.Fatalf("各轮阶段数不对：r1=%d r2=%d", len(b.Pipelines[0].Rounds[0].Stages), len(b.Pipelines[0].Rounds[1].Stages))
	}
	if len(b.Messages) != 2 || b.Messages[0].ID != "m1" || b.Messages[1].ID != "m3" {
		t.Fatalf("纯 swarm 消息应被过滤，notice 应保留：%+v", b.Messages)
	}

	sub, ok := conv.Subagent("l0-2")
	if ok || sub.Meta == nil || sub.Meta.AgentID != "l0-2" || sub.Meta.Description != "二次返修" || sub.Meta.AgentType != "DeepCoderWorkerL0" {
		t.Fatalf("Subagent 兜底元数据不对：ok=%v meta=%+v", ok, sub.Meta)
	}

	client.Disconnected()
	if err := client.Reconnected(ctx); err != nil {
		t.Fatal(err)
	}
	foundRewatch := false
	for _, call := range link.took() {
		if call.method == coreapi.MethodConvAgentTree && call.params == `{"conv":"w1","watch":true}` {
			foundRewatch = true
		}
	}
	if !foundRewatch {
		t.Fatal("重连后未自动重新订阅 conv.agent_tree")
	}
}

func TestProjectAgentTreeDefaultMode(t *testing.T) {
	b := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "a1", ParentID: "s1", Depth: 1, TypeName: "research", Role: "代码调研", Status: sessionproto.AgentNodeCompleted},
			{ID: "a2", ParentID: "a1", Depth: 2, TypeName: "self", Role: "子检查", Status: sessionproto.AgentNodeFailed, Failure: &coreapi.AgentFailure{Kind: "error", Text: "timeout"}},
		},
		Alerts: []coreapi.AgentTreeAlert{
			{ID: "al1", Kind: "error", NodeID: "a2", Label: "子检查", Detail: "timeout"},
		},
	}, 1)
	if b.Mode != AgentTreeModeTree || b.BoostKind != "" || len(b.Pipelines) != 0 {
		t.Fatalf("非 /boost 树应落入默认 tree 模式：%+v", b)
	}
	if b.AlertCount != 1 || b.Nodes[1].AlertSeverity != SwarmAlertSeverityError {
		t.Fatalf("告警严重度映射不对：%+v", b.Nodes[1])
	}
	if sub := b.Subtitle("zh-Hans"); sub == "" {
		t.Fatal("Subtitle 不应为空")
	}
}

func TestStateActiveBackgroundCountDeduplicated(t *testing.T) {
	s := State{
		Process: true,
		Tasks: []tasks.Task{
			{ID: "sh-1", Kind: tasks.KindCommand, State: tasks.StateRunning},
			{ID: "dc-1", Kind: tasks.KindAgent, State: tasks.StateRunning},
			{ID: "sw-1", Kind: tasks.KindAgent, State: tasks.StateRunning},
		},
		Swarm: &coreapi.SwarmState{
			WorkingCount: 1,
			Members: []coreapi.SwarmMember{
				{Name: "coordinator", Role: "coordinator", Status: "working", ConversationID: "s1"},
				{Name: "w1", Role: "worker", Status: "working", ConversationID: "sw-1"},
			},
		},
		AgentTree: &coreapi.AgentTreeState{
			TotalNodes:  2,
			ActiveCount: 1,
			Roots: []coreapi.AgentTreeRootSummary{
				{ID: "dc-1", TypeName: "DeepCoder", Status: sessionproto.AgentNodeWaiting},
				{ID: "sw-1", TypeName: "worker", Status: sessionproto.AgentNodeRunning, Swarm: true},
			},
		},
	}
	if got := s.ActiveBackgroundCount(); got != 3 {
		t.Fatalf("ActiveBackgroundCount = %d, want 3", got)
	}

	s.Process = false
	s.Tasks = nil
	if got := s.ActiveBackgroundCount(); got != 0 {
		t.Fatalf("无存活进程时 ActiveBackgroundCount = %d, want 0", got)
	}

	treeOnly := State{
		Process: true,
		AgentTree: &coreapi.AgentTreeState{
			TotalNodes:  2,
			ActiveCount: 2,
		},
		Swarm: &coreapi.SwarmState{WorkingCount: 0},
	}
	if got := treeOnly.ActiveBackgroundCount(); got != 2 {
		t.Fatalf("仅执行树活跃时 ActiveBackgroundCount = %d, want 2", got)
	}
}

func TestStateExtraTasks(t *testing.T) {
	plain := State{
		Tasks: []tasks.Task{
			{ID: "sh-1", Kind: tasks.KindCommand},
			{ID: "ag-1", Kind: tasks.KindAgent},
		},
	}
	if got := plain.ExtraTasks(); len(got) != 2 || &got[0] != &plain.Tasks[0] {
		t.Fatalf("无覆盖时 ExtraTasks 应直接返回原切片：got=%+v", got)
	}

	mixed := State{
		Tasks: []tasks.Task{
			{ID: "sh-1", Kind: tasks.KindCommand},
			{ID: "dc-1", Kind: tasks.KindAgent},
			{ID: "t-sw", ToolUseID: "sw-1", Kind: tasks.KindAgent},
			{ID: "sh-2", Kind: tasks.KindCommand},
		},
		AgentTree: &coreapi.AgentTreeState{
			Roots: []coreapi.AgentTreeRootSummary{{ID: "dc-1"}, {ID: ""}},
		},
		Swarm: &coreapi.SwarmState{
			Members: []coreapi.SwarmMember{{Name: "w1", ConversationID: "sw-1"}, {Name: "empty"}},
		},
	}
	extra := mixed.ExtraTasks()
	if len(extra) != 2 || extra[0].ID != "sh-1" || extra[1].ID != "sh-2" {
		t.Fatalf("ExtraTasks 过滤结果不对：%+v", extra)
	}

	unmatched := State{
		Tasks:     []tasks.Task{{ID: "sh-1", Kind: tasks.KindCommand}},
		AgentTree: &coreapi.AgentTreeState{Roots: []coreapi.AgentTreeRootSummary{{ID: "other"}}},
	}
	if got := unmatched.ExtraTasks(); len(got) != 1 || &got[0] != &unmatched.Tasks[0] {
		t.Fatalf("无命中覆盖时 ExtraTasks 应返回原切片：%+v", got)
	}

	toolUseDedup := State{
		Process: true,
		Tasks: []tasks.Task{
			{ID: "task-coord", ToolUseID: "dc-1", Kind: tasks.KindAgent, State: tasks.StateRunning},
			{ID: "task-sw", ToolUseID: "sw-1", Kind: tasks.KindAgent, State: tasks.StateRunning},
			{ID: "sh-run", Kind: tasks.KindCommand, State: tasks.StateRunning},
		},
		AgentTree: &coreapi.AgentTreeState{
			ActiveCount: 2,
			Roots: []coreapi.AgentTreeRootSummary{
				{ID: "dc-1", Status: sessionproto.AgentNodeWaiting},
			},
		},
		Swarm: &coreapi.SwarmState{
			WorkingCount: 1,
			Members: []coreapi.SwarmMember{
				{Name: "w1", ConversationID: "sw-1", Status: "working"},
			},
		},
	}
	if got := toolUseDedup.ActiveBackgroundCount(); got != 4 {
		t.Fatalf("ToolUseID 去重 ActiveBackgroundCount = %d, want 4", got)
	}
}

func TestAgentTreeFilterChoicesNodeProjectionAndFallback(t *testing.T) {
	board := AgentTreeBoard{
		Loaded:    true,
		Mode:      AgentTreeModeBoost,
		BoostKind: BoostKindCoding,
		Nodes: []AgentTreeBoardNode{
			{
				AgentTreeNode: coreapi.AgentTreeNode{
					ID: "dc-1", TypeName: "DeepCoder", Role: "DeepCoder", Status: sessionproto.AgentNodeWaiting,
					Model: "claude-opus-4-6", Steps: 3, Summary: "汇总结论",
				},
				StageKind:  BoostStageCoordinator,
				DurationMs: 12_000,
			},
			{
				AgentTreeNode: coreapi.AgentTreeNode{
					ID: "l0-1", TypeName: "DeepCoderWorkerL0", Role: "Worker", Status: sessionproto.AgentNodeCompleted,
					ToolUses: 4, Summary: "初版完成",
				},
				StageKind: BoostStageL0,
			},
			{
				AgentTreeNode: coreapi.AgentTreeNode{
					ID: "l0-2", TypeName: "DeepCoderWorkerL0", Role: "Worker", Status: sessionproto.AgentNodeRunning,
					Activity: "运行单测", Summary: "旧摘要", Failure: &sessionproto.AgentFailure{Kind: "error", Text: "旧报错"},
				},
				State:     AgentStateRunning,
				StageKind: BoostStageL0,
			},
			{AgentTreeNode: coreapi.AgentTreeNode{ID: "  ", Role: "Ignored"}},
		},
	}

	choices := board.FilterChoices("zh-Hans")
	if len(choices) != 3 || choices[0].Label != "协调调度" || choices[1].Label != "初版实现 #1" || choices[2].Label != "初版实现 #2" {
		t.Fatalf("中文消歧芯片不对：%+v", choices)
	}
	enChoices := board.FilterChoices("en")
	if len(enChoices) != 3 || enChoices[0].Label != "Coordinator" || enChoices[1].Label != "Initial pass #1" || enChoices[2].Label != "Initial pass #2" {
		t.Fatalf("英文消歧芯片不对：%+v", enChoices)
	}

	if got := board.Nodes[2].DetailTextIn("zh-Hans"); got != "运行单测" {
		t.Fatalf("运行中 DetailTextIn = %q, want 运行单测", got)
	}
	if got := board.Nodes[1].MetaLine("", "zh-Hans"); got != "4 次工具调用" {
		t.Fatalf("toolUses 兜底 MetaLine = %q, want 4 次工具调用", got)
	}
	if got := board.Nodes[0].MetaLine("Opus", "en"); got != "Opus · 3 steps · 12 s" {
		t.Fatalf("英文 MetaLine = %q", got)
	}

	st := &coreapi.AgentTreeState{
		TotalNodes:  3,
		ActiveCount: 2,
		AlertCount:  1,
		Roots: []coreapi.AgentTreeRootSummary{
			{ID: "dc-1", TypeName: "DeepCoder", Role: "编码协调", Status: sessionproto.AgentNodeRunning},
			{ID: "sw-1", TypeName: "worker", Role: "SwarmWorker", Status: sessionproto.AgentNodeRunning},
		},
	}
	sw := &coreapi.SwarmState{Members: []coreapi.SwarmMember{{Name: "alpha", ConversationID: "sw-1"}}}
	fb := AgentTreeBoardFromState(st, sw, false)
	if len(fb.Nodes) != 1 || fb.Nodes[0].ID != "dc-1" || fb.ActiveCount != 0 || fb.Loaded {
		t.Fatalf("兜底看板不对：%+v", fb)
	}
	if got := fb.Subtitle("zh-Hans"); got != "正在读取执行树…" {
		t.Fatalf("未加载兜底 Subtitle = %q, want 正在读取执行树…", got)
	}
}

func TestAgentTreeEntryAndProcessFlipRevs(t *testing.T) {
	running := State{
		Process: true,
		AgentTree: &coreapi.AgentTreeState{
			TotalNodes:   4,
			ActiveCount:  2,
			AlertCount:   1,
			ActiveLabel:  "初版实现",
			ActiveAction: "初版实现",
			Roots:        []coreapi.AgentTreeRootSummary{{ID: "dc-1", TypeName: "DeepCoder", Role: "编码协调", Status: sessionproto.AgentNodeRunning}},
		},
	}
	entry := running.AgentTreeEntry("zh-Hans")
	if entry == nil || !entry.Running || entry.ActiveDetail != "初版实现" {
		t.Fatalf("运行中入口摘要不对：%+v", entry)
	}
	if entry.CardSubtitle != "共 4 个节点 · 2 运行中" {
		t.Fatalf("运行中卡片副标题不对：%q", entry.CardSubtitle)
	}
	if entry.EntrySummary != "共 4 个节点 · 初版实现" || entry.EntryEndText != "1 条告警" || entry.EntryEndTone != "warning" {
		t.Fatalf("运行中入口卡投影不对：%+v", entry)
	}

	dead := running
	dead.Process = false
	deadEntry := dead.AgentTreeEntry("zh-Hans")
	if deadEntry == nil || deadEntry.Running {
		t.Fatalf("死进程入口摘要应压制运行态：%+v", deadEntry)
	}
	if deadEntry.CardSubtitle != "共 4 个节点" {
		t.Fatalf("死进程卡片副标题不应带运行数：%q", deadEntry.CardSubtitle)
	}
	if deadEntry.EntrySummary != "共 4 个节点 · 编码协调" {
		t.Fatalf("死进程复盘投影不对：%+v", deadEntry)
	}

	elsewhere := dead
	elsewhere.Blocked = true
	if e := elsewhere.AgentTreeEntry("zh-Hans"); e == nil || !e.Running || e.ActiveDetail != "初版实现" {
		t.Fatalf("在终端里跑着也算运行中：%+v", e)
	}

	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true,"agent_tree":{"totalNodes":1,"activeCount":1,"roots":[{"id":"dc-1","typeName":"DeepCoder","status":"running"}]}}`))
	r1, _, _ := conv.Versions()
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":false}`))
	r2, _, _ := conv.Versions()
	if r2.AgentTree <= r1.AgentTree {
		t.Fatalf("process 变化应推进 Revs.AgentTree：before=%d after=%d", r1.AgentTree, r2.AgentTree)
	}
	if b := conv.AgentTreeBoard(); b.Nodes[0].State != AgentStateEnded {
		t.Fatalf("进程没了，占位看板的根 %q", b.Nodes[0].State)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"blocked":true}`))
	if r3, _, _ := conv.Versions(); r3.AgentTree <= r2.AgentTree {
		t.Fatalf("被别处占用也要推进 Revs.AgentTree：before=%d after=%d", r2.AgentTree, r3.AgentTree)
	}
	if b := conv.AgentTreeBoard(); b.Nodes[0].State != AgentStateRunning {
		t.Fatalf("在终端里接着跑，占位看板的根 %q", b.Nodes[0].State)
	}
}

func nodeIDs(nodes []AgentTreeBoardNode) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.ID
	}
	return out
}

func TestProjectAgentTreeOrderingNewestFirstAndDFS(t *testing.T) {
	byStep := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "old-1", ParentID: "s1", Depth: 1, Role: "旧1", Status: sessionproto.AgentNodeCompleted, SpawnStepIndex: 21, StartedAt: 1000},
			{ID: "old-2", ParentID: "s1", Depth: 1, Role: "旧2", Status: sessionproto.AgentNodeCompleted, SpawnStepIndex: 21, StartedAt: 1500},
			{ID: "mid-1", ParentID: "s1", Depth: 1, Role: "中1", Status: sessionproto.AgentNodeCompleted, SpawnStepIndex: 511, StartedAt: 5000},
			{ID: "new-1", ParentID: "s1", Depth: 1, Role: "新1", Status: sessionproto.AgentNodeCompleted, SpawnStepIndex: 820, StartedAt: 9000},
			{ID: "new-2", ParentID: "s1", Depth: 1, Role: "新2", Status: sessionproto.AgentNodeRunning, SpawnStepIndex: 820, StartedAt: 0},
		},
	}, 1)
	wantStep := []string{"new-2", "new-1", "mid-1", "old-2", "old-1"}
	if got := nodeIDs(byStep.Nodes); !slices.Equal(got, wantStep) {
		t.Fatalf("SpawnStepIndex 排序不对：got=%v want=%v", got, wantStep)
	}

	byStart := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "orphan", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeStopped, UpdatedAt: 500},
			{ID: "old", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeCompleted, StartedAt: 1000},
			{ID: "mid", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeCompleted, StartedAt: 2000},
			{ID: "fresh", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeRunning, StartedAt: 0},
		},
	}, 1)
	wantStart := []string{"fresh", "mid", "old", "orphan"}
	if got := nodeIDs(byStart.Nodes); !slices.Equal(got, wantStart) {
		t.Fatalf("StartedAt 排序不对：got=%v want=%v", got, wantStart)
	}

	noMeta := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "n1", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeRunning},
			{ID: "n2", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeCompleted},
			{ID: "n3", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeCompleted},
		},
	}, 1)
	if got := nodeIDs(noMeta.Nodes); !slices.Equal(got, []string{"n3", "n2", "n1"}) {
		t.Fatalf("无时间戳输入逆序不对：got=%v", got)
	}

	nested := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "p1", ParentID: "s1", Depth: 1, SpawnStepIndex: 10, StartedAt: 1000},
			{ID: "p2", ParentID: "s1", Depth: 1, SpawnStepIndex: 20, StartedAt: 2000},
			{ID: "p1-c1", ParentID: "p1", Depth: 2, SpawnStepIndex: 2, StartedAt: 1100},
			{ID: "p1-c2", ParentID: "p1", Depth: 2, SpawnStepIndex: 5, StartedAt: 1200},
			{ID: "p2-c1", ParentID: "p2", Depth: 2, SpawnStepIndex: 1, StartedAt: 2100},
			{ID: "p1-c1-g1", ParentID: "p1-c1", Depth: 3, SpawnStepIndex: 1, StartedAt: 1150},
		},
	}, 1)
	wantNested := []string{"p2", "p2-c1", "p1", "p1-c2", "p1-c1", "p1-c1-g1"}
	if got := nodeIDs(nested.Nodes); !slices.Equal(got, wantNested) {
		t.Fatalf("多层先序 DFS 排序不对：got=%v want=%v", got, wantNested)
	}

	cyclic := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "r1", ParentID: "s1", Depth: 1},
			{ID: "cy1", ParentID: "cy2", Depth: 2},
			{ID: "cy2", ParentID: "cy1", Depth: 2},
			{ID: "", ParentID: "s1", Depth: 1},
		},
	}, 1)
	if len(cyclic.Nodes) != 4 {
		t.Fatalf("环引用与空 ID 不应丢节点：got=%v", nodeIDs(cyclic.Nodes))
	}
}

func TestAgentTreeRootsMatchBoardOrder(t *testing.T) {
	const done, running = sessionproto.AgentNodeCompleted, sessionproto.AgentNodeRunning
	for _, tc := range []struct {
		name  string
		nodes []sessionproto.AgentTreeNode
		want  []string
	}{
		{"同一步批量派出的按开始时刻", []sessionproto.AgentTreeNode{
			{ID: "a", SpawnStepIndex: 20, StartedAt: 3000, Status: done},
			{ID: "b", SpawnStepIndex: 20, StartedAt: 1000, Status: done},
			{ID: "c", SpawnStepIndex: 20, StartedAt: 2000, Status: done},
			{ID: "d", SpawnStepIndex: 5, StartedAt: 9000, Status: done},
		}, []string{"a", "c", "b", "d"}},
		{"刚派出还没落盘的在最上", []sessionproto.AgentTreeNode{
			{ID: "fresh", Status: running},
			{ID: "old", StartedAt: 1000, Status: done},
			{ID: "new", StartedAt: 2000, Status: running},
		}, []string{"fresh", "new", "old"}},
		{"swarm 成员没有派发步号不影响其余节点", []sessionproto.AgentTreeNode{
			{ID: "late-step", SpawnStepIndex: 30, StartedAt: 1000, Status: done},
			{ID: "member", SwarmMember: true, StartedAt: 1500, Status: running},
			{ID: "early-step", SpawnStepIndex: 10, StartedAt: 2000, Status: done},
		}, []string{"late-step", "early-step"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := range tc.nodes {
				tc.nodes[i].ParentID, tc.nodes[i].Depth = "s1", 1
			}
			st := sessionproto.NewAgentTreeSnapshot("s1", tc.nodes, nil, nil, 0).State()
			sheet := nodeIDs(AgentTreeBoardFromState(st, nil, true).Nodes)
			board := nodeIDs(projectAgentTree(coreapi.AgentTreePush{SessionID: "s1", Nodes: tc.nodes}, 1).Nodes)
			if !slices.Equal(sheet, tc.want) || !slices.Equal(board, tc.want) {
				t.Fatalf("抽屉=%v 看板=%v，想要 %v", sheet, board, tc.want)
			}
		})
	}
}

func TestAgentTreeRootsFallbackAndFilterChoicesOrder(t *testing.T) {
	st := &coreapi.AgentTreeState{
		TotalNodes: 2,
		Roots: []coreapi.AgentTreeRootSummary{
			{ID: "old-r", TypeName: "research", Role: "旧调研", Status: sessionproto.AgentNodeCompleted},
			{ID: "new-r", TypeName: "research", Role: "新审查", Status: sessionproto.AgentNodeCompleted},
		},
	}
	fb := AgentTreeBoardFromState(st, nil, false)
	if got := nodeIDs(fb.Nodes); !slices.Equal(got, []string{"new-r", "old-r"}) {
		t.Fatalf("兜底看板应按新节点在前：got=%v", got)
	}
	entry := AgentTreeEntry(st, nil, false, "zh-Hans")
	if entry == nil || entry.PrimaryRootTitle != "新审查" || entry.IdleDetail != "新审查 · 旧调研" {
		t.Fatalf("入口摘要应优先展示最新根节点：%+v", entry)
	}
	mode, boostKind := AgentTreeModeFromState(&coreapi.AgentTreeState{
		Roots: []coreapi.AgentTreeRootSummary{
			{ID: "inv-1", TypeName: "DeepInvestigator"},
			{ID: "cod-2", TypeName: "DeepCoder"},
		},
	})
	if mode != AgentTreeModeBoost || boostKind != BoostKindCoding {
		t.Fatalf("多 /boost 根应取最新类型：mode=%q kind=%q", mode, boostKind)
	}

	tree2 := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "w1", ParentID: "s1", Depth: 1, Role: "Worker", SpawnStepIndex: 10, StartedAt: 1000},
			{ID: "w2", ParentID: "s1", Depth: 1, Role: "Worker", SpawnStepIndex: 50, StartedAt: 5000},
		},
	}, 1)
	c2 := tree2.FilterChoices("zh-Hans")
	if len(c2) != 2 || c2[0].ID != "w2" || c2[0].Label != "Worker #2" || c2[1].ID != "w1" || c2[1].Label != "Worker #1" {
		t.Fatalf("普通树重名芯片编号不对：%+v", c2)
	}
	tree3 := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "w1", ParentID: "s1", Depth: 1, Role: "Worker", SpawnStepIndex: 10, StartedAt: 1000},
			{ID: "w2", ParentID: "s1", Depth: 1, Role: "Worker", SpawnStepIndex: 50, StartedAt: 5000},
			{ID: "w3", ParentID: "s1", Depth: 1, Role: "Worker", SpawnStepIndex: 90, StartedAt: 9000},
		},
	}, 2)
	c3 := tree3.FilterChoices("zh-Hans")
	if len(c3) != 3 || c3[0].Label != "Worker #3" || c3[1].Label != "Worker #2" || c3[2].Label != "Worker #1" {
		t.Fatalf("新增重名节点后既有编号不应漂移：%+v", c3)
	}

	multiBoost := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "dc-old", ParentID: "s1", Depth: 1, TypeName: "DeepCoder", Role: "旧编码", SpawnStepIndex: 10, StartedAt: 1000},
			{ID: "l0-old", ParentID: "dc-old", Depth: 2, TypeName: "DeepCoderWorkerL0", Role: "初版", SpawnStepIndex: 12, StartedAt: 1500},
			{ID: "dc-new", ParentID: "s1", Depth: 1, TypeName: "DeepCoder", Role: "新编码", SpawnStepIndex: 100, StartedAt: 5000},
			{ID: "l0-new", ParentID: "dc-new", Depth: 2, TypeName: "DeepCoderWorkerL0", Role: "初版", SpawnStepIndex: 2, StartedAt: 5500},
		},
	}, 1)
	if len(multiBoost.Pipelines) != 2 || multiBoost.Pipelines[0].Coordinator.ID != "dc-new" || multiBoost.Title != "新编码" {
		t.Fatalf("多 /boost 流水线应新协调者在前：%+v", multiBoost.Pipelines)
	}
	mbChoices := multiBoost.FilterChoices("zh-Hans")
	wantLabels := []string{"协调调度 #2", "初版实现 #2", "协调调度 #1", "初版实现 #1"}
	gotLabels := make([]string, len(mbChoices))
	for i, ch := range mbChoices {
		gotLabels[i] = ch.Label
	}
	if !slices.Equal(gotLabels, wantLabels) {
		t.Fatalf("多流水线芯片编号不对：got=%v want=%v", gotLabels, wantLabels)
	}

	heteroBoost := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "inv-c", ParentID: "s1", Depth: 1, TypeName: "DeepInvestigator", Role: "深度调查", SpawnStepIndex: 10, StartedAt: 1000},
			{ID: "inv-l0", ParentID: "inv-c", Depth: 2, TypeName: "DeepInvestigatorWorkerL0", Role: "调查初版", SpawnStepIndex: 2, StartedAt: 1500},
			{ID: "cod-c", ParentID: "s1", Depth: 1, TypeName: "DeepCoder", Role: "深度编码", SpawnStepIndex: 80, StartedAt: 5000},
			{ID: "cod-l0", ParentID: "cod-c", Depth: 2, TypeName: "DeepCoderWorkerL0", Role: "编码初版", SpawnStepIndex: 2, StartedAt: 5500},
		},
	}, 1)
	hbChoices := heteroBoost.FilterChoices("zh-Hans")
	wantHetero := []string{"协调调度 #2", "初版实现", "协调调度 #1", "首轮调查"}
	gotHetero := make([]string, len(hbChoices))
	for i, ch := range hbChoices {
		gotHetero[i] = ch.Label
	}
	if !slices.Equal(gotHetero, wantHetero) {
		t.Fatalf("异构多流水线芯片标签不对：got=%v want=%v", gotHetero, wantHetero)
	}

	freshRound2 := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "dc-1", ParentID: "s1", Depth: 1, TypeName: "DeepCoder", Status: sessionproto.AgentNodeWaiting, StartedAt: 1000},
			{ID: "l0-1", ParentID: "dc-1", Depth: 2, TypeName: "DeepCoderWorkerL0", Status: sessionproto.AgentNodeCompleted, StartedAt: 1100},
			{ID: "imp-1", ParentID: "dc-1", Depth: 2, TypeName: "DeepCoderImprovementWorker", Status: sessionproto.AgentNodeCompleted, StartedAt: 2000},
			{ID: "l0-2", ParentID: "dc-1", Depth: 2, TypeName: "DeepCoderWorkerL0", Status: sessionproto.AgentNodeRunning, StartedAt: 0},
		},
	}, 1)
	if len(freshRound2.Pipelines) != 1 || len(freshRound2.Pipelines[0].Rounds) != 2 {
		t.Fatalf("未落盘的第 2 轮 worker 应切入第 2 轮：%+v", freshRound2.Pipelines)
	}
	if freshRound2.Pipelines[0].Rounds[1].Stages[0].ID != "l0-2" {
		t.Fatalf("第 2 轮阶段不对：%+v", freshRound2.Pipelines[0].Rounds)
	}
}

func TestProjectAgentTreeMixedBoostAndGenericSubagents(t *testing.T) {
	board := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "dc-1", ParentID: "s1", Depth: 1, TypeName: "DeepInvestigator", Role: "旧调查", Status: sessionproto.AgentNodeKilled, Killed: true, SpawnStepIndex: 10, StartedAt: 1000},
			{ID: "l0-1", ParentID: "dc-1", Depth: 2, TypeName: "DeepInvestigatorWorkerL0", Role: "首轮", Status: sessionproto.AgentNodeCompleted, Killed: true, SpawnStepIndex: 2, StartedAt: 1100},
			{ID: "grand-1", ParentID: "l0-1", Depth: 3, TypeName: "explore", Role: "孙子检索", Status: sessionproto.AgentNodeCompleted, SpawnStepIndex: 3, StartedAt: 1200},
			{ID: "gen-1", ParentID: "s1", Depth: 1, TypeName: "worker", Role: "后续修复", Status: sessionproto.AgentNodeRunning, SpawnStepIndex: 50, StartedAt: 5000},
		},
	}, 1)
	if board.Mode != AgentTreeModeTree || board.Title != "" {
		t.Fatalf("最新根为普通子代理时模式应回退 tree：mode=%q title=%q", board.Mode, board.Title)
	}
	if !board.UnpipelinedFirst() {
		t.Fatal("新发起的普通子代理应排在旧 /boost 流水线之前")
	}
	extra, _ := board.PartitionUnpipelined()
	if len(extra) != 1 || extra[0].ID != "gen-1" {
		t.Fatalf("未归入流水线的普通子代理丢失：%+v", extra)
	}
	if len(board.Pipelines) != 1 || len(board.Pipelines[0].Rounds) != 1 || len(board.Pipelines[0].Rounds[0].Stages) != 2 {
		t.Fatalf("孙子节点应随所属阶段展开：%+v", board.Pipelines)
	}
	stages := board.Pipelines[0].Rounds[0].Stages
	if stages[0].ID != "l0-1" || stages[1].ID != "grand-1" {
		t.Fatalf("阶段与孙子节点顺序不对：%+v", stages)
	}
	if stages[0].State.Interrupted() {
		t.Fatal("父节点被 kill 前已正常完成的子节点不应标为 Terminated")
	}
	choices := board.FilterChoices("zh-Hans")
	if len(choices) != 4 || choices[0].ID != "gen-1" {
		t.Fatalf("筛选芯片应把新普通子代理排在前面且包含全部节点：%+v", choices)
	}

	mode, kind := AgentTreeModeFromState(&coreapi.AgentTreeState{
		Roots: []coreapi.AgentTreeRootSummary{
			{ID: "dc-1", TypeName: "DeepInvestigator"},
			{ID: "gen-1", TypeName: "worker"},
		},
	})
	if mode != AgentTreeModeTree || kind != "" {
		t.Fatalf("最新根为普通子代理时慢变模式应回退 tree：mode=%q kind=%q", mode, kind)
	}

	nonTopo := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "leaf", ParentID: "mid", Depth: 3, SwarmMember: false, Role: "普通孙子"},
			{ID: "mid", ParentID: "root", Depth: 2, SwarmMember: true, Role: "中间成员"},
			{ID: "root", ParentID: "s1", Depth: 1, SwarmMember: true, Role: "顶层成员"},
		},
	}, 1)
	if len(nonTopo.Nodes) != 3 {
		t.Fatalf("非拓扑序下含非 swarm 后代的祖先链应全部保留：got=%d", len(nonTopo.Nodes))
	}
	pureSwarm := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "sw-1", ParentID: "s1", Depth: 1, SwarmMember: true, Role: "worker-1"},
		},
		Messages: []coreapi.AgentTreeMessage{
			{ID: "m1", NodeID: "sw-1", Kind: "report", Preview: "不应泄露"},
		},
	}, 1)
	if len(pureSwarm.Nodes) != 0 || len(pureSwarm.Messages) != 0 {
		t.Fatalf("纯 swarm 节点滤空后不应放行其消息：nodes=%d msgs=%d", len(pureSwarm.Nodes), len(pureSwarm.Messages))
	}
}

func TestCountWorkingSwarmExcludesRoleObservers(t *testing.T) {
	st := State{
		Process: true,
		Swarm: &coreapi.SwarmState{
			WorkingCount: 2,
			Members: []coreapi.SwarmMember{
				{Name: "coordinator", Role: "coordinator", Status: "working"},
				{Name: "narrator-1", Role: "worker", Status: "working"},
				{Name: "monitor", Role: "monitor", Status: "working"},
				{Name: "monitor-api", Role: "worker", Status: "working", ConversationID: "c-mon-api"},
				{Name: "alpha", Role: "worker", Status: "working", ConversationID: "c-alpha"},
			},
		},
	}
	if got := st.ActiveBackgroundCount(); got != 2 {
		t.Fatalf("观察者角色应排除，但 monitor-api 常规 worker 应计入：got=%d want=2", got)
	}
}

func TestAgentTreeStateNonSwarmCoexistAndSwarmDescendants(t *testing.T) {
	snapCoexist := sessionproto.NewAgentTreeSnapshot("s1",
		[]sessionproto.AgentTreeNode{
			{ID: "boost-1", ParentID: "s1", Depth: 1, TypeName: "DeepCoder", Role: "编码", Status: sessionproto.AgentNodeCompleted},
			{ID: "sw-1", ParentID: "s1", Depth: 1, SwarmMember: true, Role: "alpha", Label: "alpha", Status: sessionproto.AgentNodeRunning, Activity: "编辑文件"},
		},
		nil,
		[]sessionproto.AgentTreeAlert{
			{ID: "a-sw", Kind: "error", NodeID: "sw-1", Label: "alpha"},
		},
		0,
	)
	st := snapCoexist.State()
	if st == nil || st.TotalNodes != 1 || st.ActiveCount != 0 || st.AlertCount != 0 || st.ActiveAction != "" {
		t.Fatalf("纯 swarm 成员不应混入 AgentTreeState 汇总：%+v", st)
	}
	chatState := State{
		Process:   true,
		AgentTree: st,
		Swarm: &coreapi.SwarmState{
			WorkingCount: 1,
			Members:      []coreapi.SwarmMember{{Name: "alpha", Role: "worker", Status: "working", ConversationID: "sw-1"}},
		},
	}
	if got := chatState.ActiveBackgroundCount(); got != 1 {
		t.Fatalf("共存场景活跃计数应精确为 1：got=%d", got)
	}

	snapDesc := sessionproto.NewAgentTreeSnapshot("s1",
		[]sessionproto.AgentTreeNode{
			{ID: "sw-1", ParentID: "s1", Depth: 1, SwarmMember: true, Role: "alpha", Status: sessionproto.AgentNodeRunning},
			{ID: "child-1", ParentID: "sw-1", Depth: 2, SwarmMember: false, Role: "子调研", Status: sessionproto.AgentNodeRunning, Activity: "搜索代码"},
		},
		nil, nil, 0,
	)
	stDesc := snapDesc.State()
	if stDesc == nil || stDesc.TotalNodes != 2 || stDesc.ActiveCount != 2 || len(stDesc.Roots) != 1 || !stDesc.Roots[0].HasNonSwarmChild {
		t.Fatalf("含非 swarm 后代的 swarm 根应标记 HasNonSwarmChild 并计入汇总：%+v", stDesc)
	}
	swarmOnly := &coreapi.SwarmState{Members: []coreapi.SwarmMember{{Name: "alpha", Role: "worker", Status: "working", ConversationID: "sw-1"}}}
	if !HasNonSwarmAgentTree(stDesc, swarmOnly) {
		t.Fatal("含非 swarm 后代的 swarm 根应保持执行树入口可见")
	}

	node := AgentTreeBoardNode{
		AgentTreeNode: coreapi.AgentTreeNode{ID: "n1", Role: "初版实现", Label: "L0-A", Status: sessionproto.AgentNodeFailed},
		AlertSeverity: SwarmAlertSeverityWarning,
	}
	primary, tag, secondary := node.TitleParts("初版实现")
	if primary != "L0-A" || tag != "初版实现" || secondary != "" {
		t.Fatalf("TitleParts 消重结果不对：primary=%q tag=%q secondary=%q", primary, tag, secondary)
	}
	if tone := node.Tone(); tone != "warning" {
		t.Fatalf("额度耗尽失败节点语义色应为 warning：tone=%q", tone)
	}
	stuckNode := AgentTreeBoardNode{
		AgentTreeNode: coreapi.AgentTreeNode{ID: "n-stuck", Role: "长任务", Status: sessionproto.AgentNodeRunning},
		State:         AgentStateRunning,
		AlertSeverity: SwarmAlertSeverityStuck,
	}
	if stuckNode.Tone() != "warning" || stuckNode.DisplayStatusText("zh-Hans") != "无进展" {
		t.Fatalf("stuck 节点应映射 warning 色与「无进展」文案：tone=%q text=%q", stuckNode.Tone(), stuckNode.DisplayStatusText("zh-Hans"))
	}
	if AgentTreeMessageTone("delegate") != "running" || AgentTreeMessageTone("report") != "success" {
		t.Fatalf("AgentTreeMessageTone 结果不对")
	}

	nested := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "dc-1", ParentID: "s1", Depth: 1, TypeName: "DeepCoder", Role: "外层编码", StartedAt: 1000},
			{ID: "dc-2", ParentID: "dc-1", Depth: 2, TypeName: "DeepCoder", Role: "内层编码", StartedAt: 2000},
			{ID: "l0-2", ParentID: "dc-2", Depth: 3, TypeName: "DeepCoderWorkerL0", Role: "初版", StartedAt: 2100},
		},
	}, 1)
	if len(nested.Pipelines) != 2 || len(nested.Pipelines[0].Rounds) != 0 || len(nested.Pipelines[1].Rounds) != 1 {
		t.Fatalf("嵌套协调者不应混入父流水线轮次：%+v", nested.Pipelines)
	}
}

func TestBackgroundOrderNewestFirst(t *testing.T) {
	swarm := &coreapi.SwarmState{Members: []coreapi.SwarmMember{{Name: "m", ConversationID: "member-conv"}}}
	tree := &coreapi.AgentTreeState{TotalNodes: 2, Roots: []coreapi.AgentTreeRootSummary{
		{ID: "plain-old", StartedAt: 1000},
		{ID: "member-conv", StartedAt: 5000},
		{ID: "swarm-with-child", Swarm: true, HasNonSwarmChild: true, StartedAt: 4000},
	}}
	order := func(taskAt int64) []string {
		return State{AgentTree: tree, Swarm: swarm, Tasks: []tasks.Task{{ID: "t", Kind: tasks.KindCommand, StartedAt: taskAt}}}.
			BackgroundStatus(false).Order
	}
	if got, want := order(500), []string{BackgroundEntrySwarm, BackgroundEntryTree, BackgroundEntryTasks}; !slices.Equal(got, want) {
		t.Fatalf("order=%v，想要 %v", got, want)
	}
	if got, want := order(9000), []string{BackgroundEntryTasks, BackgroundEntrySwarm, BackgroundEntryTree}; !slices.Equal(got, want) {
		t.Fatalf("order=%v，想要 %v", got, want)
	}
	unknown := &coreapi.AgentTreeState{TotalNodes: 2, Roots: []coreapi.AgentTreeRootSummary{{ID: "a"}, {ID: "member-conv"}}}
	got := State{AgentTree: unknown, Swarm: swarm, Tasks: []tasks.Task{{ID: "t", Kind: tasks.KindCommand}}}.BackgroundStatus(false).Order
	if want := []string{BackgroundEntryTree, BackgroundEntrySwarm, BackgroundEntryTasks}; !slices.Equal(got, want) {
		t.Fatalf("order=%v，想要 %v", got, want)
	}
}

// projectAgentTree 是会话有进程在跑时的看板。
func projectAgentTree(push coreapi.AgentTreePush, rev int) AgentTreeBoard {
	source, _ := splitAgentTreePush(push)
	source.live = true
	return source.board(rev)
}

func TestAgentTreeRootOngoing(t *testing.T) {
	for _, tc := range []struct {
		r     coreapi.AgentTreeRootSummary
		alive bool
		want  bool
	}{
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeRunning}, true, true},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeWaiting}, true, true},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeRunning}, false, false},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeRunning, Killed: true}, true, false},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeFailed}, true, false},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeCompleted}, true, false},
	} {
		if got := AgentTreeRootOngoing(tc.r, tc.alive); got != tc.want {
			t.Errorf("%+v alive=%v：got %v", tc.r, tc.alive, got)
		}
	}
}

func TestHasSwarmBoardIgnoresBlankReadError(t *testing.T) {
	if HasSwarmBoard(&coreapi.SwarmState{ReadError: "  \n"}) {
		t.Fatal("读盘错误只有空白时不算有工作板")
	}
	if !HasSwarmBoard(&coreapi.SwarmState{ReadError: "读不到 swarm.json"}) || HasSwarmBoard(nil) {
		t.Fatal("有读盘错误算有工作板，nil 不算")
	}
}

func TestAgentTreeBranchesStayTogether(t *testing.T) {
	const done, running, waiting = sessionproto.AgentNodeCompleted, sessionproto.AgentNodeRunning, sessionproto.AgentNodeWaiting
	b := projectAgentTree(coreapi.AgentTreePush{Nodes: []coreapi.AgentTreeNode{
		{ID: "closed", Status: done},
		{ID: "stopped", ParentID: "closed", Status: running, Killed: true},
		{ID: "parent", Status: done},
		{ID: "child", ParentID: "parent", Status: done},
		{ID: "grandchild", ParentID: "child", Status: waiting},
		{ID: "sibling", ParentID: "parent", Status: done},
		{ID: "active", Status: running, StartedAt: 1000, UpdatedAt: 3000},
		{ID: "active-child", ParentID: "active", Status: done, StartedAt: 1000, UpdatedAt: 3000},
	}}, 1)
	if len(b.Nodes) != 8 || b.ActiveCount != 1 {
		t.Fatalf("分组不应影响节点和运行计数：%+v", b)
	}
	for _, n := range b.Nodes {
		if n.ID == "active" && n.MetaLine("Codex", "en") != "Codex" {
			t.Error("正在运行的节点有实时计时，元信息不重复显示快照时长")
		}
		if n.ID == "active-child" && n.MetaLine("Codex", "en") != "Codex · 2 s" {
			t.Error("进行中子树的已完成节点仍须保留实际用时")
		}
		if want := n.ID != "closed" && n.ID != "stopped"; n.BranchActive != want {
			t.Errorf("%s 的 BranchActive = %v，期望 %v", n.ID, n.BranchActive, want)
		}
	}
	single := projectAgentTree(coreapi.AgentTreePush{Nodes: []coreapi.AgentTreeNode{{ID: "one", Status: waiting}}}, 1)
	if !single.Nodes[0].BranchActive {
		t.Error("单个等待中的节点也属于进行中")
	}
}

func TestAgentTreeKilledProjection(t *testing.T) {
	board := projectAgentTree(coreapi.AgentTreePush{
		SessionID: "s1",
		Nodes: []coreapi.AgentTreeNode{
			{ID: "run-killed", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeRunning, Killed: true, Activity: "旧动作", Summary: "终止前摘要"},
			{ID: "wait-killed", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeWaiting, Killed: true},
			{ID: "stop-killed", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeStopped, Killed: true},
			{ID: "done-killed", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeCompleted, Killed: true},
			{ID: "fail-killed", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeFailed, Killed: true},
			{ID: "quota-killed", ParentID: "s1", Depth: 1, Status: sessionproto.AgentNodeRunning, Killed: true, Failure: &sessionproto.AgentFailure{Kind: "quota"}},
		},
	}, 1)
	byID := map[string]AgentTreeBoardNode{}
	for _, n := range board.Nodes {
		byID[n.ID] = n
	}

	for _, tc := range []struct {
		id       string
		wantText string
		wantTone string
		wantTerm bool
	}{
		{"run-killed", "已终止", "disabled", true},
		{"wait-killed", "已终止", "disabled", true},
		{"stop-killed", "已终止", "disabled", true},
		{"done-killed", "已完成", "neutral", false},
		{"fail-killed", "出错", "error", false},
		{"quota-killed", "额度用完", "warning", true},
	} {
		n := byID[tc.id]
		if got := n.DisplayStatusText("zh-Hans"); got != tc.wantText {
			t.Errorf("%s DisplayStatusText=%q，期望 %q", tc.id, got, tc.wantText)
		}
		if tone := n.Tone(); tone != tc.wantTone {
			t.Errorf("%s Tone=%q，期望 %q", tc.id, tone, tc.wantTone)
		}
		if n.State.Interrupted() != tc.wantTerm {
			t.Errorf("%s 展示态 %q，中断应为 %v", tc.id, n.State, tc.wantTerm)
		}
	}
	if got := byID["run-killed"].DetailTextIn("zh-Hans"); got != "终止前摘要" {
		t.Errorf("run-killed 已终止后 DetailTextIn 应优先摘要而非运行动作：got=%q", got)
	}
	if got := board.Subtitle("zh-Hans"); got != "1 出错 · 1 已完成 · 4 已停止" {
		t.Errorf("Subtitle 应按 Killed 归并统计：got=%q", got)
	}

	for _, tc := range []struct {
		r        coreapi.AgentTreeRootSummary
		alive    bool
		wantText string
		wantTone string
		wantTerm bool
	}{
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeRunning, Killed: true}, true, "已终止", "disabled", true},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeCompleted, Killed: true}, true, "已完成", "neutral", false},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeFailed, Killed: true}, true, "出错", "error", false},
		{coreapi.AgentTreeRootSummary{Status: sessionproto.AgentNodeRunning}, false, "已结束", "neutral", false},
	} {
		n := AgentTreeRootNode(tc.r, tc.alive)
		if got := n.DisplayStatusText("zh-Hans"); got != tc.wantText {
			t.Errorf("root %+v 状态词 %q，期望 %q", tc.r, got, tc.wantText)
		}
		if tone := n.Tone(); tone != tc.wantTone {
			t.Errorf("root %+v alive=%v Tone=%q，期望 %q", tc.r, tc.alive, tone, tc.wantTone)
		}
		if n.State.Interrupted() != tc.wantTerm {
			t.Errorf("root %+v 展示态 %q，中断应为 %v", tc.r, n.State, tc.wantTerm)
		}
	}
}

// 每个状态码在有进程、没进程时各归成哪个展示态，两端看到的字、色码和分组都由它定。
func TestAgentNodeDisplayState(t *testing.T) {
	for _, tc := range []struct {
		status      string
		live        bool
		state       AgentNodeState
		text, tone  string
		active, end string // 列在进行中、已结束分组里的状态词
	}{
		{"running", true, AgentStateRunning, "运行中", "running", "", ""},
		{" Running ", true, AgentStateRunning, "运行中", "running", "", ""},
		{"waiting", true, AgentStateWaiting, "等待中", "neutral", "等待中", ""},
		{"running", false, AgentStateEnded, "已结束", "neutral", "", ""},
		{"waiting", false, AgentStateEnded, "已结束", "neutral", "", ""},
		{"completed", true, AgentStateCompleted, "已完成", "neutral", "已完成", ""},
		{"failed", false, AgentStateFailed, "出错", "error", "出错", "出错"},
		{"stopped", false, AgentStateStopped, "已停止", "disabled", "已停止", "已停止"},
		{"killed", true, AgentStateKilled, "已终止", "disabled", "已终止", "已终止"},
		{"paused", true, AgentStateUnknown, "paused", "neutral", "paused", ""},
		{"paused", false, AgentStateUnknown, "paused", "neutral", "paused", ""},
		{"", true, AgentStateUnknown, "", "neutral", "", ""},
	} {
		n := AgentTreeRootNode(coreapi.AgentTreeRootSummary{ID: "n", Status: tc.status}, tc.live)
		got := [...]string{string(n.State), n.DisplayStatusText("zh-Hans"), n.Tone(), n.GroupStatusText(true, "zh-Hans"), n.GroupStatusText(false, "zh-Hans")}
		if want := [...]string{string(tc.state), tc.text, tc.tone, tc.active, tc.end}; got != want {
			t.Errorf("%q live=%v：%q，要 %q", tc.status, tc.live, got, want)
		}
		if ongoing := tc.state == AgentStateRunning || tc.state == AgentStateWaiting; n.State.Ongoing() != ongoing || n.BranchActive != ongoing {
			t.Errorf("%q live=%v：进行中 %v，整枝 %v", tc.status, tc.live, n.State.Ongoing(), n.BranchActive)
		}
	}
}

// 看着看板时进程没了：核心不会再推，停在运行的节点要随之归入已结束，进程回来再恢复。
func TestLoadedBoardFollowsProcess(t *testing.T) {
	_, client, conv, _ := opened(t)
	if err := conv.Watch(context.Background(), AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true}`))
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":2,"nodes":[
		{"id":"p","parentId":"s1","depth":1,"status":"completed"},{"id":"c","parentId":"p","depth":2,"status":"running","startedAt":1000,"updatedAt":3000}]}`))
	check := func(what string, rev, active int, state AgentNodeState) {
		t.Helper()
		b := conv.AgentTreeBoard()
		if b.Rev != rev || b.ActiveCount != active || b.Nodes[1].State != state {
			t.Fatalf("%s：第 %d 版，在跑 %d，子节点 %q", what, b.Rev, b.ActiveCount, b.Nodes[1].State)
		}
		for _, n := range b.Nodes {
			if n.BranchActive != (active > 0) {
				t.Errorf("%s：%s 的分组 %v", what, n.ID, n.BranchActive)
			}
		}
	}
	check("在跑", 1, 1, AgentStateRunning)
	before, _, _ := conv.Versions()
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":false}`))
	check("进程没了", 2, 0, AgentStateEnded)
	if after, _, _ := conv.Versions(); after.AgentTreeBoard == before.AgentTreeBoard {
		t.Error("分组变了要让界面重取")
	}
	if got := conv.AgentTreeBoard().Nodes[1].MetaLine("", "zh-Hans"); got != "2 秒" {
		t.Errorf("不再计时，写明用时：%q", got)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"blocked":true}`))
	check("在终端里接着跑", 3, 1, AgentStateRunning)
}

func TestDelegatedAgentTreeStaysLiveWithoutParentProcess(t *testing.T) {
	_, client, conv, _ := opened(t)
	if err := conv.Watch(context.Background(), AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":false,"agent_tree":{"totalNodes":1,"activeCount":1,"roots":[{"id":"delegation:del-1","typeName":"codex","role":"Codex","label":"审查代码","harness":"codex","delegated":true,"status":"running","activeCount":1,"activity":"Read calc.go"}]}}`))
	if got := conv.State().ActiveBackgroundCount(); got != 1 {
		t.Fatalf("父进程未附着但跨工具委派子会话仍在跑时 ActiveBackgroundCount = %d, want 1", got)
	}
	bg := conv.Background()
	if bg.Running != 1 || !strings.Contains(bg.Activity, "Codex") {
		t.Fatalf("BackgroundStatus 应保留委派运行态: %+v", bg)
	}
	entry := conv.State().AgentTreeEntry("zh-Hans")
	if entry == nil || !entry.Running {
		t.Fatalf("AgentTreeEntry 应保持 Running=true: %+v", entry)
	}
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":1,"nodes":[{"id":"delegation:del-1","parentId":"s1","depth":1,"typeName":"codex","role":"Codex","label":"审查代码","harness":"codex","delegated":true,"status":"running","startedAt":1000}]}`))
	b := conv.AgentTreeBoard()
	if b.ActiveCount != 1 || len(b.Nodes) != 1 || b.Nodes[0].State != AgentStateRunning || !b.Nodes[0].BranchActive {
		t.Fatalf("委派节点在父进程未附着时仍应为 AgentStateRunning: %+v", b)
	}
	sub, _ := conv.Subagent("delegation:del-1")
	if sub.Meta == nil || sub.Meta.Description != "审查代码" || sub.Harness != "codex" {
		t.Fatalf("委派节点子代理回填标题应优先用任务标题 Label 而非工具名 Role，实际 Meta=%+v Harness=%q", sub.Meta, sub.Harness)
	}

	withDelegatedPrompt := State{DelegatedPrompts: []prompt.Prompt{{RequestID: "del:1:r1:p1"}}}
	if !withDelegatedPrompt.HasRunningWork() || !withDelegatedPrompt.EndNeedsConfirm() {
		t.Fatal("存在待审批的跨工具委派请求时 HasRunningWork 与 EndNeedsConfirm 应为 true")
	}

	// 验证带本地化种类码的失败节点与告警在中英文下分别按界面语言渲染，且子代理查看页同步回填 ErrorMsg
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":1,"nodes":[{"id":"delegation:del-1","parentId":"s1","depth":1,"typeName":"codex","role":"Codex","label":"审查代码","harness":"codex","delegated":true,"status":"failed","failure":{"kind":"error","text":"已拒绝工具请求（Bash）","msg":{"code":"delegatedToolDenied","args":{"tool":"Bash"}}},"startedAt":1000,"updatedAt":2000}],"alerts":[{"id":"sys-delegation:del-1-error","kind":"error","nodeId":"delegation:del-1","label":"审查代码","detail":"已拒绝工具请求（Bash）","detailMsg":{"code":"delegatedToolDenied","args":{"tool":"Bash"}}}]}`))
	failedBoard := conv.AgentTreeBoard()
	if got := failedBoard.Nodes[0].DetailTextIn("zh-Hans"); got != "已拒绝工具请求（Bash）" {
		t.Fatalf("DetailTextIn(zh-Hans) = %q", got)
	}
	if got := failedBoard.Nodes[0].DetailTextIn("en"); got != "Denied tool request (Bash)" {
		t.Fatalf("DetailTextIn(en) = %q", got)
	}
	if got := failedBoard.AlertText(failedBoard.Alerts[0].AgentTreeAlert, "en"); !strings.Contains(got, "Denied tool request (Bash)") {
		t.Fatalf("AlertText(en) 应包含英文拒绝原因，实际=%q", got)
	}
	if err := conv.Watch(context.Background(), SubagentTarget("delegation:del-1"), true); err != nil {
		t.Fatal(err)
	}
	failedSub, _ := conv.Subagent("delegation:del-1")
	if failedSub.ErrorIn("zh-Hans") != "已拒绝工具请求（Bash）" || failedSub.ErrorIn("en") != "Denied tool request (Bash)" {
		t.Fatalf("Subagent.ErrorIn 多语言渲染异常: zh=%q en=%q", failedSub.ErrorIn("zh-Hans"), failedSub.ErrorIn("en"))
	}
}

func TestAgentTreeActivityMsgEnglishAndFailureSeverityMerge(t *testing.T) {
	prepMsg := locales.M("subagentPreparingOutput")
	st := &coreapi.AgentTreeState{
		TotalNodes:      1,
		ActiveCount:     1,
		ActiveLabel:     "Worker",
		ActiveAction:    prepMsg.String(),
		ActiveActionMsg: &prepMsg,
		Roots: []coreapi.AgentTreeRootSummary{
			{
				ID:          "w1",
				Role:        "Worker",
				Status:      sessionproto.AgentNodeRunning,
				ActiveCount: 1,
				Activity:    prepMsg.String(),
				ActivityMsg: &prepMsg,
			},
		},
	}
	entry := AgentTreeEntry(st, nil, true, "en")
	if entry == nil || !strings.Contains(entry.ActiveDetail, "Preparing output") || strings.Contains(entry.ActiveDetail, "整理结果中") {
		t.Fatalf("AgentTreeEntry(en) should render Preparing output, got %+v", entry)
	}
	bg := State{Process: true, AgentTree: st}.BackgroundStatusIn(true, "en")
	if !strings.Contains(bg.Activity, "Preparing output") || strings.Contains(bg.Activity, "整理结果中") {
		t.Fatalf("BackgroundStatusIn(en) should render Preparing output, got %+v", bg)
	}
	nodes, _ := projectAgentTreeNodes(
		[]coreapi.AgentTreeNode{{ID: "n1", Status: sessionproto.AgentNodeFailed, Failure: &sessionproto.AgentFailure{Kind: "error", Text: "boom"}}},
		map[string]string{"n1": SwarmAlertSeverityStuck},
		true,
	)
	if len(nodes) != 1 || nodes[0].AlertSeverity != SwarmAlertSeverityError {
		t.Fatalf("node with stuck alert and error failure should merge to error severity, got %+v", nodes)
	}
}

func TestAgentTreeBoardAndSubagentWorktreeProjection(t *testing.T) {
	wtPreserved := &sessionproto.AgentTreeWorktree{
		Path:         "/tmp/worktrees/del-fix",
		Branch:       "task/del-fix",
		BaseCommit:   "abc123",
		Dirty:        true,
		ChangedFiles: 3,
		AheadCommits: 2,
		Status:       sessionproto.WorktreeStatusPreserved,
	}
	if got := FormatWorktreeLabel(wtPreserved, "zh-Hans"); got != "task/del-fix · 3 个改动文件 · 领先 2 个提交 · 已保留" {
		t.Fatalf("zh worktree label = %q", got)
	}
	if got := FormatWorktreeLabel(wtPreserved, "en"); got != "task/del-fix · 3 changed files · 2 commits ahead · Preserved" {
		t.Fatalf("en worktree label = %q", got)
	}
	wtDirtyOnly := &sessionproto.AgentTreeWorktree{Path: `/home/u/wt/demo-dir/`, Dirty: true, Status: sessionproto.WorktreeStatusActive}
	if got := FormatWorktreeLabel(wtDirtyOnly, "zh-Hans"); got != "demo-dir · 有未提交改动" {
		t.Fatalf("dirty path fallback label = %q", got)
	}
	wtCleaned := &sessionproto.AgentTreeWorktree{Branch: "task/done", Dirty: true, ChangedFiles: 4, Status: sessionproto.WorktreeStatusCleaned}
	if got := FormatWorktreeLabel(wtCleaned, "zh-Hans"); got != "task/done · worktree 已清理" {
		t.Fatalf("cleaned label = %q", got)
	}

	_, client, conv, _ := opened(t)
	if err := conv.Watch(context.Background(), AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":1,"nodes":[{"id":"delegation:del-wt","parentId":"s1","depth":1,"typeName":"codex","role":"Codex","label":"修改测试","harness":"codex","delegated":true,"round":2,"access_mode":"write","worktree":{"path":"/tmp/worktrees/del-fix","branch":"task/del-fix","base_commit":"abc123","dirty":true,"changed_files":3,"ahead_commits":2,"status":"preserved"},"status":"completed","startedAt":1000,"updatedAt":2000}]}`))
	b := conv.AgentTreeBoard()
	if len(b.Nodes) != 1 {
		t.Fatalf("expected 1 node, got %+v", b.Nodes)
	}
	n := b.Nodes[0]
	if n.AccessMode != sessionproto.DelegatedAccessWrite || n.Worktree == nil || n.Worktree.Branch != "task/del-fix" || n.Round != 2 {
		t.Fatalf("AgentTreeBoardNode 未正确保留 worktree 字段: %+v", n)
	}
	if n.WorktreeLabel != "task/del-fix · 3 个改动文件 · 领先 2 个提交 · 已保留" {
		t.Fatalf("WorktreeLabel = %q", n.WorktreeLabel)
	}
	if n.WorktreeLabelIn("en") != "task/del-fix · 3 changed files · 2 commits ahead · Preserved" {
		t.Fatalf("WorktreeLabelIn(en) = %q", n.WorktreeLabelIn("en"))
	}

	sub, _ := conv.Subagent("delegation:del-wt")
	if sub.AccessMode != sessionproto.DelegatedAccessWrite || sub.Worktree == nil || sub.Worktree.Branch != "task/del-fix" {
		t.Fatalf("Subagent 未透出 worktree: %+v", sub)
	}
	if sub.Worktree == n.Worktree {
		t.Fatal("Subagent.Worktree 应为独立拷贝而非共享指针")
	}
	if got := sub.In("en").WorktreeLabel; got != "task/del-fix · 3 changed files · 2 commits ahead · Preserved" {
		t.Fatalf("Subagent.In(en).WorktreeLabel = %q", got)
	}
}
