package chat

import (
	"context"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

func TestAgentTreeWatchPushAndReconnect(t *testing.T) {
	link, client, conv, notified := opened(t)
	ctx := context.Background()

	// 未订阅时的 conv.agent_tree 推送应被忽略。
	*notified = 0
	client.Handle(line(`{"type":"conv.agent_tree","conv":"w1","full":true,"sessionId":"s1","nodes":[]}`))
	if b := conv.AgentTreeBoard(); b.Watched || b.Loaded || b.Rev != 0 || *notified != 0 {
		t.Fatalf("未订阅时不应接收推送：%+v notified=%d", b, *notified)
	}

	revsBefore, _, _ := conv.Versions()

	// 收到 conv.state.agent_tree 慢变摘要时更新 Revs.AgentTree 并提供初始兜底。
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

	// 开始订阅。
	if err := conv.Watch(ctx, AgentTreeTarget(), true); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 1 || got[0].method != coreapi.MethodConvAgentTree || got[0].params != `{"conv":"w1","watch":true}` {
		t.Fatalf("订阅请求不对：%+v", got)
	}

	// 推入完整树：含 DeepCoder + 2 轮重入 + 1 个纯 swarm worker + 1 条 swarm 消息 + 1 条 boost 汇报 + 1 条 notice。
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
	if revsWatched.Watched <= revsState.Watched {
		t.Fatalf("conv.agent_tree 推送应递增 Revs.Watched：before=%d after=%d", revsState.Watched, revsWatched.Watched)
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

	// Subagent(l0-2) 在未收到 conv.subagent 推送前应从 AgentTreeBoard 兜底元数据。
	sub, ok := conv.Subagent("l0-2")
	if ok || sub.Meta == nil || sub.Meta.AgentID != "l0-2" || sub.Meta.Description != "二次返修" || sub.Meta.AgentType != "DeepCoderWorkerL0" {
		t.Fatalf("Subagent 兜底元数据不对：ok=%v meta=%+v", ok, sub.Meta)
	}

	// 断线重连后应自动重新订阅 conv.agent_tree。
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
	b := ProjectAgentTree(coreapi.AgentTreePush{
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
			ActiveCount: 1, // 仅计非 swarm 子树 l0-1 (running under waiting dc-1)，纯 swarm 成员 sw-1 不混入
			Roots: []coreapi.AgentTreeRootSummary{
				{ID: "dc-1", TypeName: "DeepCoder", Status: sessionproto.AgentNodeWaiting},
				{ID: "sw-1", TypeName: "worker", Status: sessionproto.AgentNodeRunning, Swarm: true},
			},
		},
	}
	// sh-1(1) + treeActive(1: l0-1) + 去重后的 sw-1(1)；waiting dc-1 不重复计数 -> 3
	if got := s.ActiveBackgroundCount(); got != 3 {
		t.Fatalf("ActiveBackgroundCount = %d, want 3", got)
	}

	// 进程不存在时不计入磁盘上的 swarm / agent_tree 活跃数，仅计存活 tasks。
	s.Process = false
	s.Tasks = nil
	if got := s.ActiveBackgroundCount(); got != 0 {
		t.Fatalf("无存活进程时 ActiveBackgroundCount = %d, want 0", got)
	}

	// 快速路径：仅有存活进程与执行树、无普通任务和工作中协同成员时直接返回 treeActive。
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

func TestStateCoveredTaskIDsAndExtraTasks(t *testing.T) {
	// 两者均空时 CoveredTaskIDs 返回 nil，ExtraTasks 直接返回原切片。
	plain := State{
		Tasks: []tasks.Task{
			{ID: "sh-1", Kind: tasks.KindCommand},
			{ID: "ag-1", Kind: tasks.KindAgent},
		},
	}
	if got := plain.CoveredTaskIDs(); got != nil {
		t.Fatalf("无执行树和协同成员时 CoveredTaskIDs 应为 nil：%v", got)
	}
	if got := plain.ExtraTasks(); len(got) != 2 || &got[0] != &plain.Tasks[0] {
		t.Fatalf("无覆盖时 ExtraTasks 应直接返回原切片：got=%+v", got)
	}

	// 覆盖集合同时包含 AgentTree.Roots 与 Swarm.Members，按 ID 或 ToolUseID 过滤并保持顺序。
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
	covered := mixed.CoveredTaskIDs()
	if len(covered) != 2 || !covered["dc-1"] || !covered["sw-1"] {
		t.Fatalf("CoveredTaskIDs 不对：%v", covered)
	}
	extra := mixed.ExtraTasks()
	if len(extra) != 2 || extra[0].ID != "sh-1" || extra[1].ID != "sh-2" {
		t.Fatalf("ExtraTasks 过滤结果不对：%+v", extra)
	}

	// 存在覆盖 ID 但无任何任务命中时，也直接返回原切片。
	unmatched := State{
		Tasks:     []tasks.Task{{ID: "sh-1", Kind: tasks.KindCommand}},
		AgentTree: &coreapi.AgentTreeState{Roots: []coreapi.AgentTreeRootSummary{{ID: "other"}}},
	}
	if got := unmatched.ExtraTasks(); len(got) != 1 || &got[0] != &unmatched.Tasks[0] {
		t.Fatalf("无命中覆盖时 ExtraTasks 应返回原切片：%+v", got)
	}

	// 运行中代理任务仅靠 ToolUseID 命中执行树根或协同成员时，ActiveBackgroundCount 与 ExtraTasks 口径一致不重复叠加。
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
	// 2 个执行树活跃节点 + 1 个 swarm working + 1 个 shell = 4（task-coord 命中 waiting 根不叠加，task-sw 与 sw-1 按规范 ID 去重）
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

	// 运行中节点优先展示 Activity，不让旧 Failure/Summary 抢位；元信息全空且有工具调用时回退 toolUses。
	if got := board.Nodes[2].DetailText(); got != "运行单测" {
		t.Fatalf("运行中 DetailText = %q, want 运行单测", got)
	}
	if got := board.Nodes[1].MetaLine("", "zh-Hans"); got != "4 次工具调用" {
		t.Fatalf("toolUses 兜底 MetaLine = %q, want 4 次工具调用", got)
	}
	if got := board.Nodes[0].MetaLine("Opus", "en"); got != "Opus · 3 steps · 12 s" {
		t.Fatalf("英文 MetaLine = %q", got)
	}

	// 兜底看板：过滤 swarm 成员、死进程归零 ActiveCount，且未加载态始终返回加载中文案。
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
	// 标签与动作相同时去重；含告警时入口卡尾附告警数。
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

	// 死进程压制运行态，回退静默复盘。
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

	// 进程存活态翻转且存在 agent_tree 时，必须推进 Revs.AgentTree。
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":true,"agent_tree":{"totalNodes":1,"activeCount":1,"roots":[{"id":"dc-1","typeName":"DeepCoder","status":"running"}]}}`))
	r1, _, _ := conv.Versions()
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"process":false}`))
	r2, _, _ := conv.Versions()
	if r2.AgentTree <= r1.AgentTree {
		t.Fatalf("process 变化应推进 Revs.AgentTree：before=%d after=%d", r1.AgentTree, r2.AgentTree)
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
	// 1. 同层按 SpawnStepIndex 降序，同步按 StartedAt 降序，刚派发尚未落盘（StartedAt=0 且 running）置最前。
	byStep := ProjectAgentTree(coreapi.AgentTreePush{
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

	// 2. 无 SpawnStepIndex（Claude / Codex 风格）：按 StartedAt 降序，新建无时间 running 置顶、缺失记录非 running 置底。
	byStart := ProjectAgentTree(coreapi.AgentTreePush{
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

	// 3. 无时间也无步号：仅按输入逆序（后出现的新节点在前），不因运行状态跳行。
	noMeta := ProjectAgentTree(coreapi.AgentTreePush{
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

	// 4. 多层 BFS 输入重组为先序 DFS：子节点紧跟真实父节点，且每层兄弟新在前旧在后。
	nested := ProjectAgentTree(coreapi.AgentTreePush{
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

	// 5. 异常环引用与空 ID 不丢节点也不死循环。
	cyclic := ProjectAgentTree(coreapi.AgentTreePush{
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

// 「后台与多代理」抽屉（取 conv.state.agent_tree 的根节点）与执行树看板（取完整节点）对同一份快照给出同一顺序。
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
			var sheet []string
			for _, r := range NonSwarmAgentTreeRoots(st, nil) {
				sheet = append(sheet, r.ID)
			}
			board := nodeIDs(ProjectAgentTree(coreapi.AgentTreePush{SessionID: "s1", Nodes: tc.nodes}, 1).Nodes)
			if !slices.Equal(sheet, tc.want) || !slices.Equal(board, tc.want) {
				t.Fatalf("抽屉=%v 看板=%v，想要 %v", sheet, board, tc.want)
			}
		})
	}
}

func TestAgentTreeRootsFallbackAndFilterChoicesOrder(t *testing.T) {
	// 1. 多根节点慢变摘要：兜底列表与静默入口优先最新根节点，模式识别取最新 /boost 类型。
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

	// 2. 普通树模式重名节点：芯片随列表新在前，但 #1/#2 编号按产生先后固定不漂移。
	tree2 := ProjectAgentTree(coreapi.AgentTreePush{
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
	tree3 := ProjectAgentTree(coreapi.AgentTreePush{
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

	// 3. 多轮 /boost 与多流水线 /boost：单流水线芯片按轮次顺序且 #1/#2 对应先后；多流水线新协调者在前。
	multiBoost := ProjectAgentTree(coreapi.AgentTreePush{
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

	// 4. 异构多 /boost（先调查后编码）：FilterChoices 按各节点自身类型出阶段名，不与新流水线冲突编号。
	heteroBoost := ProjectAgentTree(coreapi.AgentTreePush{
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

	// 5. 多轮 /boost 中第 2 轮刚派发尚未落盘（StartedAt=0, running）或缺失步号时，仍应正确切入第 2 轮。
	freshRound2 := ProjectAgentTree(coreapi.AgentTreePush{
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
	// 1. 先用过 /boost，再发起普通子代理，且 /boost 阶段下还有第 3 层孙子节点：
	//    - 普通子代理不在 Pipelines 中但经 UnpipelinedNodes 保留，且因更新而排在前面（UnpipelinedFirst=true）；
	//    - 顶栏模式回退为 tree，不黏滞在旧 /boost；
	//    - /boost 阶段下的孙子节点展开跟在对应阶段之后；
	//    - 父节点被 kill 前已正常完成的子节点不标为 Terminated。
	board := ProjectAgentTree(coreapi.AgentTreePush{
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
	extra := board.UnpipelinedNodes()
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
	if stages[0].Terminated {
		t.Fatal("父节点被 kill 前已正常完成的子节点不应标为 Terminated")
	}
	choices := board.FilterChoices("zh-Hans")
	if len(choices) != 4 || choices[0].ID != "gen-1" {
		t.Fatalf("筛选芯片应把新普通子代理排在前面且包含全部节点：%+v", choices)
	}

	// 2. AgentTreeModeFromState 在最新非 swarm 根不是 /boost 时回退 tree。
	mode, kind := AgentTreeModeFromState(&coreapi.AgentTreeState{
		Roots: []coreapi.AgentTreeRootSummary{
			{ID: "dc-1", TypeName: "DeepInvestigator"},
			{ID: "gen-1", TypeName: "worker"},
		},
	})
	if mode != AgentTreeModeTree || kind != "" {
		t.Fatalf("最新根为普通子代理时慢变模式应回退 tree：mode=%q kind=%q", mode, kind)
	}

	// 3. 非拓扑序的 swarm 祖先保留与全纯 swarm 滤空时不放行 swarm 消息。
	nonTopo := ProjectAgentTree(coreapi.AgentTreePush{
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
	pureSwarm := ProjectAgentTree(coreapi.AgentTreePush{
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
	// 1. /boost 已结束 + /swarm 运行中且有告警：慢变状态只计非 swarm 子树，不混入纯 swarm 活跃数与告警。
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
	// 合并 State.ActiveBackgroundCount：treeActive=0，由 countWorkingSwarm 计入 1 个在跑 swarm 成员。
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

	// 2. /swarm 成员派生非 swarm 子代理：RootSummary 标出 HasNonSwarmChild=true，保留执行树入口。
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

	// 3. 节点标题消重与语义色投影。
	node := AgentTreeBoardNode{
		AgentTreeNode: coreapi.AgentTreeNode{ID: "n1", Role: "初版实现", Label: "L0-A", Status: sessionproto.AgentNodeFailed},
		AlertSeverity: SwarmAlertSeverityWarning,
	}
	primary, tag, secondary := node.TitleParts("初版实现")
	if primary != "L0-A" || tag != "初版实现" || secondary != "" {
		t.Fatalf("TitleParts 消重结果不对：primary=%q tag=%q secondary=%q", primary, tag, secondary)
	}
	if tone, hollow := node.Tone(); tone != "warning" || hollow {
		t.Fatalf("额度耗尽失败节点语义色应为 warning/solid：tone=%q hollow=%v", tone, hollow)
	}
	if AgentTreeMessageTone("delegate") != "running" || AgentTreeMessageTone("report") != "success" {
		t.Fatalf("AgentTreeMessageTone 结果不对")
	}

	// 4. 嵌套 BoostCoordinator 不在父流水线中重复展开。
	nested := ProjectAgentTree(coreapi.AgentTreePush{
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
		// 带非 swarm 后代的 swarm 根节点归执行树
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
	// 时刻都不知道时保持执行树、工作板、后台任务的先后
	unknown := &coreapi.AgentTreeState{TotalNodes: 2, Roots: []coreapi.AgentTreeRootSummary{{ID: "a"}, {ID: "member-conv"}}}
	got := State{AgentTree: unknown, Swarm: swarm, Tasks: []tasks.Task{{ID: "t", Kind: tasks.KindCommand}}}.BackgroundStatus(false).Order
	if want := []string{BackgroundEntryTree, BackgroundEntrySwarm, BackgroundEntryTasks}; !slices.Equal(got, want) {
		t.Fatalf("order=%v，想要 %v", got, want)
	}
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

// 工作流的后台任务和执行树里那个节点是同一个 id：只数它派出的、在跑的子代理，任务本身不另数，也不再单列一行。
func TestWorkflowTaskCountedByItsAgents(t *testing.T) {
	s := State{
		Process: true,
		Tasks:   []tasks.Task{{ID: "w1", Kind: tasks.KindAgent, State: tasks.StateRunning, ToolUseID: "toolu_wf"}},
		AgentTree: &coreapi.AgentTreeState{
			Roots:      []coreapi.AgentTreeRootSummary{{ID: "w1", TypeName: sessionproto.AgentTypeWorkflow, Status: sessionproto.AgentNodeWaiting}},
			TotalNodes: 4, ActiveCount: 3,
		},
	}
	if got := s.ActiveBackgroundCount(); got != 3 {
		t.Errorf("在跑的后台数 %d，要 3", got)
	}
	if got := s.ExtraTasks(); len(got) != 0 {
		t.Errorf("执行树里有的不再单列：%+v", got)
	}
}
