package chat

import (
	"context"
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
			TotalNodes:  3,
			ActiveCount: 2, // l0-1 (running under waiting dc-1) + sw-1 (running)
			Roots: []coreapi.AgentTreeRootSummary{
				{ID: "dc-1", TypeName: "DeepCoder", Status: sessionproto.AgentNodeWaiting},
				{ID: "sw-1", TypeName: "worker", Status: sessionproto.AgentNodeRunning, Swarm: true},
			},
		},
	}
	// sh-1(1) + treeActive(2: l0-1, sw-1); waiting dc-1 和重复的 sw-1 不重复计数 -> 3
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
	if got := board.Nodes[1].MetaLine("", "zh-Hans"); got != "4 次工具" {
		t.Fatalf("toolUses 兜底 MetaLine = %q, want 4 次工具", got)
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
	// 标签与动作相同时去重；含告警时切 warning 并附告警数。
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
	if entry == nil || !entry.Running || entry.ActiveDetail != "初版实现" || entry.StripTone != "warning" {
		t.Fatalf("运行中入口摘要不对：%+v", entry)
	}
	if entry.StripHeadline != "深度编码 · 2 项运行中" || entry.StripDetail != "初版实现 · 1 条告警" {
		t.Fatalf("运行中聊天条投影不对：%+v", entry)
	}
	if entry.EntrySummary != "共 4 个节点 · 初版实现" || entry.EntryEndText != "1 条告警" || entry.EntryEndTone != "warning" {
		t.Fatalf("运行中入口卡投影不对：%+v", entry)
	}

	// 死进程压制运行态，回退静默复盘。
	dead := running
	dead.Process = false
	deadEntry := dead.AgentTreeEntry("zh-Hans")
	if deadEntry == nil || deadEntry.Running || deadEntry.ActiveCount != 0 || deadEntry.StripTone != "neutral" {
		t.Fatalf("死进程入口摘要应压制运行态：%+v", deadEntry)
	}
	if deadEntry.StripHeadline != "深度编码 · 共 4 个节点" || deadEntry.EntrySummary != "共 4 个节点 · 编码协调" {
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
