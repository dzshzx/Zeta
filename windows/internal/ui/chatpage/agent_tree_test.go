package chatpage

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/ui"
)

const sampleBoostStateJSON = `"key":"k-boost","agent_tree":{
	"totalNodes":4,
	"activeCount":1,
	"alertCount":1,
	"activeLabel":"初版实现",
	"activeAction":"运行单元测试：go test ./windows/internal/ui/chatpage",
	"roots":[
		{"id":"dc-1","typeName":"DeepCoder","role":"多代理执行树可视化改造","label":"DeepCoder","status":"waiting"}
	]
}`

const sampleBoostHistoryStateJSON = `"key":"k-boost-hist","process":false,"agent_tree":{
	"totalNodes":4,
	"activeCount":0,
	"alertCount":0,
	"roots":[
		{"id":"dc-1","typeName":"DeepCoder","role":"多代理执行树可视化改造","label":"DeepCoder","status":"completed"}
	]
}`

const sampleBoostPushJSON = `{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":4,"activeCount":1,"alertCount":1,"totalMessages":4,
	"alerts":[
		{"id":"al-imp1","kind":"error","nodeId":"imp-1","label":"第 1 轮复核改进","detail":"go test 检测到空指针解引用，已触发第 2 轮修复"}
	],
	"nodes":[
		{"id":"dc-1","parentId":"s1","depth":1,"typeName":"DeepCoder","role":"多代理执行树可视化改造","label":"DeepCoder","model":"gemini-2.5-pro","status":"waiting","steps":14,"summary":"已汇总第 1 轮审查结论，正在协调第 2 轮修复与回归验证","spawnStepIndex":1,"startedAt":1700000000000,"updatedAt":1700000245000},
		{"id":"l0-1","parentId":"dc-1","depth":2,"typeName":"DeepCoderWorkerL0","role":"搭建执行树看板与入口归并","label":"L0-1","model":"gemini-2.5-pro","status":"completed","steps":18,"summary":"完成 agent_tree.go 双页签骨架与聊天条单条归并逻辑","spawnStepIndex":2,"startedAt":1700000010000,"updatedAt":1700000125000},
		{"id":"imp-1","parentId":"dc-1","depth":2,"typeName":"DeepCoderImprovementWorker","role":"边界审查与并发测试","label":"Imp-1","model":"claude-sonnet-4-5","status":"failed","steps":9,"failure":{"kind":"error","text":"go test 检测到空指针解引用，已触发第 2 轮修复"},"spawnStepIndex":5,"startedAt":1700000130000,"updatedAt":1700000182000},
		{"id":"l0-2","parentId":"dc-1","depth":2,"typeName":"DeepCoderWorkerL0","role":"修复空指针并补齐预览截图","label":"L0-2","model":"gemini-2.5-pro","status":"running","steps":6,"activity":"运行单元测试：go test ./windows/internal/ui/chatpage","spawnStepIndex":8,"startedAt":1700000190000,"updatedAt":1700000245000}
	],
	"messages":[
		{"id":"m1","nodeId":"l0-1","fromId":"dc-1","fromLabel":"DeepCoder","toId":"l0-1","toLabel":"L0-1","kind":"delegate","title":"第 1 轮实现委派","preview":"请按阶段 3 规格落地 Windows 桌面端执行树看板、双页签与聊天条入口归并，并复用现有 Swarm 卡片样式。","truncated":false,"time":"14:52:10"},
		{"id":"m2","nodeId":"dc-1","fromId":"l0-1","fromLabel":"L0-1","toId":"dc-1","toLabel":"DeepCoder","kind":"report","title":"第 1 轮实现汇报","preview":"已完成 agent_tree.go、taskpages.go、alltasks.go 与 subagent.go 改造，本地文案校验和生成已通过……","truncated":true,"time":"14:54:05"},
		{"id":"m3","nodeId":"dc-1","fromId":"imp-1","fromLabel":"Imp-1","toId":"dc-1","toLabel":"DeepCoder","kind":"report","title":"复核发现与修复建议","preview":"发现 1 处边界问题：历史会话缺少 conv.state.key 时点击展开全文应给出明确错误提示，避免静默失败……","truncated":true,"time":"14:55:18"},
		{"id":"m4","nodeId":"dc-1","fromId":"system","fromLabel":"系统","toId":"dc-1","toLabel":"DeepCoder","kind":"error","preview":"Imp-1 在执行边界测试时退出：go test 检测到空指针解引用，请派发新一轮修复。","truncated":false,"time":"14:55:22"}
	]}`

func TestAgentTreeOnlyDirectAndHistoryReview(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleBoostStateJSON + `,"tasks":[
		{"id":"dc-1","type":"local_agent","kind":"agent","description":"多代理执行树可视化改造","agent_type":"DeepCoder","tool_use_id":"dc-1","started_at":` + ms(now.Add(-90*time.Second)) + `,"state":"running","running":true,"readable":false}
	]`)

	if got := f.app.pane.state.ActiveBackgroundCount(); got != 1 {
		t.Fatalf("去重活跃数应为 1，实际 %d", got)
	}
	if count, tip := f.entry(t); count != "1" || tip != "1 个运行后台任务" {
		t.Fatalf("侧栏入口应为 1 个进行中对话：count=%q tip=%q", count, tip)
	}
	f.agentList(t)
	f.see(t, "子代理", "进行中 · 1", "1 个等待中", "多代理执行树可视化改造", "等待中 · 1 分 30 秒", "运行单元测试：go test ./windows/internal/ui/chatpage", "查看多代理执行树")

	f.click(t, "查看多代理执行树")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("直接进看板应订阅 conv.agent_tree：%v", got)
	}
	f.pushEvent(sampleBoostPushJSON)
	f.see(t, "多代理执行树可视化改造", "总览与阶段（4）", "汇报与交接（4）", "编码")

	// Esc 返回聊天页并退订 conv.agent_tree。
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":false}` {
		t.Fatalf("Esc 返回应退订 conv.agent_tree：%v", got)
	}
	f.see(t, "消息")

	f.push(sampleBoostHistoryStateJSON + `,"tasks":[]`)
	if count, _ := f.entry(t); count != "" {
		t.Fatalf("历史会话不应有活跃计数：count=%q", count)
	}

	f.see(t, "子代理", "已结束 · 1", "暂无活跃的子代理", "多代理执行树可视化改造", "查看多代理执行树")
	f.click(t, "查看多代理执行树")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("历史复盘入口应一步直达看板：%v", got)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.sent(coreapi.MethodConvAgentTree)

	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.see(t, "深度编码", "多代理执行树可视化改造", "共 4 个节点 · 多代理执行树可视化改造")
	f.notSee(t, "暂无后台任务")
}

func TestAgentTreeCoexistStripAndTasksHub(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleBoostStateJSON + `,` + sampleSwarmStateJSON + `,"tasks":[
		{"id":"b1","type":"local_bash","kind":"command","description":"监听构建日志","command":"tail -f build.log","tool_use_id":"toolu_b1","started_at":` + ms(now.Add(-125*time.Second)) + `,"state":"running","running":true,"readable":true},
		{"id":"dc-1","type":"local_agent","kind":"agent","description":"多代理执行树可视化改造","agent_type":"DeepCoder","tool_use_id":"dc-1","started_at":` + ms(now.Add(-90*time.Second)) + `,"state":"running","running":true,"readable":false}
	]`)

	// 去重活跃数：b1(1) + treeActive(1) + swarm alpha(1) = 3（waiting 的 dc-1 不重复计数）。
	if got := f.app.pane.state.ActiveBackgroundCount(); got != 3 {
		t.Fatalf("共存去重活跃数应为 3，实际 %d", got)
	}
	if count, tip := f.entry(t); count != "1" || tip != "1 个运行后台任务" {
		t.Fatalf("共存侧栏入口应为 1 个进行中对话：count=%q tip=%q", count, tip)
	}
	if !f.shows("查看所有子代理") {
		f.click(t, "显示摘要")
	}
	f.see(t, "子代理", "1 个等待中", "alpha", "Sample Swarm", "监听构建日志")
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.see(t, "深度编码", "协同工作板", "Sample Swarm", "监听构建日志")
	f.notSee(t, "暂无后台任务", "子代理 · DeepCoder")

	f.click(t, "共 4 个节点 · 初版实现 · 运行单元测试：go test ./windows/internal/ui/chatpage")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("任务汇总页点执行树入口应订阅 conv.agent_tree：%v", got)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.sent(coreapi.MethodConvAgentTree)

	f.push(`"process":false,"tasks":[],"agent_tree":{"totalNodes":4,"activeCount":0,"roots":[{"id":"dc-1","typeName":"DeepCoder","role":"多代理执行树可视化改造","status":"completed"}]},"swarm":{"title":"Sample Swarm","workingCount":0,"members":[{"name":"alpha","role":"worker","status":"killed","conversationId":"conv_alpha"}]}`)
	f.agentList(t)
	f.see(t, "子代理", "已结束 · 1", "多代理执行树可视化改造", "查看多代理执行树")
	f.notSee(t, "Sample Swarm")
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.see(t, "深度编码", "协同工作板", "Sample Swarm")
}

func TestAgentTreeSwitchConversationUnwatches(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleBoostStateJSON)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("进看板应订阅 conv.agent_tree：%v", got)
	}
	oldPane := f.app.pane
	treeView := oldPane.pages.stack[0].agentTree
	if !treeView.scope.Alive() {
		t.Fatal("打开执行树看板时其异步作用域应处于活跃状态")
	}
	// 保持旧对话在 hub 中存活（模拟后台追踪或保活会话），验证 leavePane 会主动退订而不是依赖 conv.close。
	f.hub.MarkKeepAlive(oldPane.convID, nil)

	f.click(t, "修登录页")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":false}` {
		t.Fatalf("切换会话时 leavePane 应自动退订 conv.agent_tree：%v", got)
	}
	if treeView.scope.Alive() {
		t.Fatal("切换会话后旧执行树看板的异步作用域应已关闭")
	}
	if len(oldPane.pages.stack) != 0 {
		t.Fatalf("切换会话后旧窗格页栈应已清空，实际 %d 层", len(oldPane.pages.stack))
	}
}

func TestAgentTreeBoostOverviewAndMessages(t *testing.T) {
	f := newChatFixture(t)
	var fetched []string
	f.devices.Handle(coreapi.MethodConvAgentTreeMessage, func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		fetched = append(fetched, c.JSON())
		id := c.Str("message_id")
		if id == "m2" {
			return json.Marshal(coreapi.AgentTreeMessageContent{
				ID:        "m2",
				NodeID:    "dc-1",
				FromID:    "l0-1",
				FromLabel: "L0-1",
				ToID:      "dc-1",
				ToLabel:   "DeepCoder",
				Content:   "【完整汇报】已完成 agent_tree.go、taskpages.go、alltasks.go 与 subagent.go 改造，全部本地单元测试通过。",
				Time:      "14:54:05",
			})
		}
		return json.Marshal(coreapi.AgentTreeMessageContent{
			ID:      id,
			NodeID:  c.Str("node_id"),
			Content: "其他消息全文",
		})
	})

	f.newChat(t)
	f.push(`"process":true,` + sampleBoostStateJSON)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	f.pushEvent(sampleBoostPushJSON)

	f.see(t,
		"多代理执行树可视化改造",
		"1 运行中 · 1 出错 · 1 已完成",
		"第 1 轮复核改进 执行出错：go test 检测到空指针解引用，已触发第 2 轮修复",
		"协调调度",
		"第 1 轮",
		"第 2 轮",
		"初版实现",
		"复核改进",
		"搭建执行树看板与入口归并",
		"修复空指针并补齐预览截图",
	)

	f.click(t, "第 1 轮复核改进 执行出错：go test 检测到空指针解引用，已触发第 2 轮修复")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"imp-1","watch":true}` {
		t.Fatalf("点击告警应打开 imp-1 子代理：%v", got)
	}
	f.click(t, "返回")
	f.sent("conv.subagent")

	f.click(t, "修复空指针并补齐预览截图")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"l0-2","watch":true}` {
		t.Fatalf("点击阶段应打开 l0-2 子代理：%v", got)
	}
	f.click(t, "返回")
	f.sent("conv.subagent")

	f.click(t, "汇报与交接（4）")
	f.see(t, "全部", "协调调度", "初版实现 #1", "复核改进", "初版实现 #2", "跟随最新", "委派", "汇报", "报错", "第 1 轮实现委派", "展开全文")

	f.click(t, "复核改进")
	f.see(t, "复核发现与修复建议")
	f.notSee(t, "第 1 轮实现委派")
	f.click(t, "全部")
	f.see(t, "第 1 轮实现委派", "第 1 轮实现汇报")

	f.clickButton(t, "展开全文", 0)
	if len(fetched) != 1 || !strings.Contains(fetched[0], `"node_id":"dc-1"`) || !strings.Contains(fetched[0], `"message_id":"m2"`) {
		t.Fatalf("展开全文应调用 conv.agent_tree_message：%v", fetched)
	}
	f.see(t, "【完整汇报】已完成 agent_tree.go、taskpages.go、alltasks.go 与 subagent.go 改造，全部本地单元测试通过。", "收起全文")

	// 点击「收起全文」恢复预览，再展开直接复用缓存不再发请求。
	f.click(t, "收起全文")
	f.notSee(t, "【完整汇报】")
	f.clickButton(t, "展开全文", 0)
	f.see(t, "【完整汇报】已完成 agent_tree.go、taskpages.go、alltasks.go 与 subagent.go 改造，全部本地单元测试通过。")
	if len(fetched) != 1 {
		t.Fatalf("重复展开应复用已加载缓存，不应重发请求：%v", fetched)
	}

	f.click(t, "总览与阶段（4）")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":1,"readError":"disk busy","stale":true,
		"nodes":[{"id":"dc-1","parentId":"s1","depth":1,"typeName":"DeepCoder","role":"多代理执行树可视化改造","label":"DeepCoder","status":"waiting"}],
		"messages":[]}`)
	f.see(t, "读取最新数据失败，当前显示上次快照：disk busy", "多代理执行树可视化改造")
}

func TestAgentTreeGenericTreeMode(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-tree","agent_tree":{"totalNodes":3,"activeCount":1,"roots":[{"id":"r1","typeName":"research","role":"调研协议层","label":"Research-1","status":"waiting"},{"id":"r3","typeName":"worker","role":"最新修复任务","label":"Worker-3","status":"running"}]}`)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":3,"activeCount":1,"totalMessages":0,
		"nodes":[
			{"id":"r1","parentId":"s1","depth":1,"typeName":"research","role":"调研协议层","label":"Research-1","model":"claude-sonnet-4-5","status":"waiting","steps":5,"spawnStepIndex":10,"startedAt":1000},
			{"id":"r3","parentId":"s1","depth":1,"typeName":"worker","role":"最新修复任务","label":"Worker-3","model":"claude-sonnet-4-5","status":"running","steps":2,"spawnStepIndex":50,"startedAt":5000},
			{"id":"r2","parentId":"r1","depth":2,"typeName":"Explore","role":"检索 hub 调用点","label":"Explore-2","model":"claude-haiku-4-5","status":"running","steps":3,"activity":"Grep AgentTreeBoard","spawnStepIndex":2,"startedAt":1200}
		],"messages":[]}`)

	f.see(t, "多代理执行树", "进行中 · 3", "1 个等待中", "最新修复任务", "调研协议层", "检索 hub 调用点", "Grep AgentTreeBoard")
	newest, ok0 := f.tt.Find("Worker-3")
	top, ok1 := f.tt.Find("Research-1")
	sub, ok2 := f.tt.Find("Explore-2")
	act, ok3 := f.tt.Find("Grep AgentTreeBoard")
	topBtn, ok4 := f.tt.AccessByRole(ui.RoleButton, "调研协议层")
	if !ok0 || !ok1 || !ok2 || !ok3 || !ok4 || newest.Y >= top.Y || sub.Y <= top.Y || act.X <= topBtn.Bounds.X+20 || sub.X <= top.X {
		t.Fatalf("应新节点在上、子节点紧跟父节点缩进：newest=%v topBtn=%v top=%v sub=%v act=%v", newest, topBtn.Bounds, top, sub, act)
	}
	f.click(t, "检索 hub 调用点")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"r2","watch":true}` {
		t.Fatalf("点击深层树节点应直达子代理：%v", got)
	}
}

func TestAgentTreeMixedBoostAndSubsequentSubagents(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-mix","agent_tree":{"totalNodes":4,"activeCount":1,"roots":[{"id":"dc-1","typeName":"DeepInvestigator","role":"旧调查","label":"DeepInvestigator","status":"completed"},{"id":"gen-1","typeName":"worker","role":"后续修复任务","label":"Worker-New","status":"running"}]}`)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":4,"activeCount":1,"totalMessages":0,
		"nodes":[
			{"id":"dc-1","parentId":"s1","depth":1,"typeName":"DeepInvestigator","role":"旧调查","label":"DeepInvestigator","status":"completed","steps":18,"spawnStepIndex":10,"startedAt":1000},
			{"id":"l0-1","parentId":"dc-1","depth":2,"typeName":"DeepInvestigatorWorkerL0","role":"首轮排查","label":"L0","status":"completed","steps":50,"spawnStepIndex":2,"startedAt":1100},
			{"id":"grand-1","parentId":"l0-1","depth":3,"typeName":"explore","role":"深层孙子检索","label":"Explore","status":"completed","steps":5,"spawnStepIndex":3,"startedAt":1200},
			{"id":"gen-1","parentId":"s1","depth":1,"typeName":"worker","role":"后续修复任务","label":"Worker-New","status":"running","steps":3,"spawnStepIndex":60,"startedAt":5000}
		],"messages":[]}`)

	f.see(t, "多代理执行树", "总览与阶段（4）", "后续修复任务", "协调调度", "旧调查", "首轮调查", "深层孙子检索")
	newer, ok1 := f.tt.Find("后续修复任务")
	coord, ok2 := f.tt.Find("旧调查")
	if !ok1 || !ok2 || newer.Y >= coord.Y {
		t.Fatalf("后续普通子代理应排在旧 /boost 流水线上方：newer=%v coord=%v", newer, coord)
	}
	f.click(t, "后续修复任务")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"gen-1","watch":true}` {
		t.Fatalf("点击后续普通子代理应直达子代理详情：%v", got)
	}
}

func TestAgentTreeEntryRowFallsBackToConversationName(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"title":"修登录页","process":true,"agent_tree":{"totalNodes":2,"roots":[{"id":"a","status":"completed"},{"id":"b","status":"completed"}]},"tasks":[]`)
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.see(t, "多代理执行树", "共 2 个节点")
	n := 0
	for _, s := range f.tt.Texts() {
		if s == "多代理执行树" {
			n++
		}
	}
	if n != 1 || !slices.Contains(f.tt.Texts(), "修登录页") {
		t.Fatalf("组标题只出现一次、行标题是对话名：%q", f.tt.Texts())
	}
}

func TestAgentTreeMessageListKeepsScrollPosition(t *testing.T) {
	board := chat.AgentTreeBoard{Loaded: true}
	appendMessage := func() {
		m := chat.AgentTreeBoardMessage{}
		m.ID = strconv.Itoa(len(board.Messages) + 1)
		m.Preview = "消息 " + m.ID
		board.Messages = append(board.Messages, m)
		board.Rev++
	}
	for range 40 {
		appendMessage()
	}
	page := new(Page)
	v := newAgentTreeView(nil)
	tt := tester.New(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { page.agentTreeMessagesStream(nil, v, func() chat.AgentTreeBoard { return board }) })
	}, 450, 320)
	list := v.msgList
	if !list.AtEnd() {
		t.Fatal("新打开的汇报流应显示最新消息")
	}
	tt.Scroll(ui.Point{X: 220, Y: 160}, 0, -300)
	first, _ := list.Visible()
	if v.followLatest || list.AtEnd() {
		t.Fatal("用户向上翻阅后仍跟随最新消息")
	}
	tester.Update(tt, appendMessage)
	after, _ := list.Visible()
	if v.msgList != list || after != first {
		t.Fatalf("新消息改变了正在阅读的位置：%d → %d", first, after)
	}
	if err := tt.Click(locales.BoardBackToLatest()); err != nil {
		t.Fatal(err)
	}
	tester.Update(tt, appendMessage)
	if !list.AtEnd() || !v.followLatest {
		t.Fatal("回到最新消息后应跟随新增消息")
	}
	tester.Update(tt, func() {
		appendMessage()
		board.Messages = board.Messages[1:]
	})
	if !list.AtEnd() || !v.followLatest {
		t.Fatal("消息总数不变时仍应跟随最新消息")
	}
}

func TestAgentTreeGroupedDeduplicatesStatusAndShowsEndedAge(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-dedup","agent_tree":{"roots":[{"id":"r-run","typeName":"worker","role":"主跑者","status":"running"}]}`)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	ended2m := ms(now.Add(-2 * time.Minute))
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":5,"activeCount":1,"totalMessages":0,
		"nodes":[
			{"id":"r-run","parentId":"s1","depth":1,"typeName":"worker","role":"活跃运行中","status":"running","startedAt":` + ms(now.Add(-15*time.Second)) + `},
			{"id":"r-wait","parentId":"s1","depth":1,"typeName":"worker","role":"活跃等待","status":"waiting","startedAt":` + ms(now.Add(-25*time.Second)) + `},
			{"id":"r-child-done","parentId":"r-run","depth":2,"typeName":"worker","role":"活跃子树已完成子节点","status":"completed"},
			{"id":"e-done","parentId":"s1","depth":1,"typeName":"worker","role":"已结束完成节点","status":"completed","updatedAt":` + ended2m + `},
			{"id":"e-done-killed","parentId":"s1","depth":1,"typeName":"worker","role":"先完成再级联终止","status":"completed","killed":true,"updatedAt":` + ended2m + `},
			{"id":"e-killed","parentId":"s1","depth":1,"typeName":"worker","role":"已结束被终止","status":"running","killed":true}
		],"messages":[]}`)
	f.see(t, "1 运行中 · 3 已完成 · 1 已停止", "活跃运行中", "15 秒", "活跃等待", "等待中 · 25 秒", "活跃子树已完成子节点", "已完成", "已结束完成节点", "先完成再级联终止", "2 分钟前", "已结束被终止", "已终止")
	if slices.Contains(f.tt.Texts(), "运行中") {
		t.Fatalf("活跃组内无告警的运行中节点不应渲染「运行中」：%q", f.tt.Texts())
	}
	// 「已完成」只能出现在活跃子树已完成子节点上，不能出现在已结束组节点上（只有 1 次）。
	completedCount := 0
	killedCount := 0
	for _, s := range f.tt.Texts() {
		if s == "已完成" {
			completedCount++
		}
		if s == "已终止" {
			killedCount++
		}
	}
	if completedCount != 1 {
		t.Fatalf("仅活跃子树下的已完成子节点保留「已完成」，实际出现 %d 次：%q", completedCount, f.tt.Texts())
	}
	if killedCount != 1 {
		t.Fatalf("仅非完成被终止节点渲染「已终止」，实际出现 %d 次：%q", killedCount, f.tt.Texts())
	}

	panel := buildAgentPanel(chat.State{
		Process: true,
		AgentTree: &coreapi.AgentTreeState{
			Roots: []coreapi.AgentTreeRootSummary{
				{ID: "r-run-k", Role: "被杀运行根", Status: sessionproto.AgentNodeRunning, Killed: true, StartedAt: 2000},
				{ID: "r-done-k", Role: "先完成根", Status: sessionproto.AgentNodeCompleted, Killed: true, StartedAt: 1000},
			},
		},
	})
	if len(panel.active) != 0 || len(panel.done) != 2 {
		t.Fatalf("killed 根节点均应归入已结束组：%+v", panel)
	}
	if panel.done[0].id != "r-run-k" || panel.done[0].displayStatus != "已终止" || panel.done[0].tone != widget.StatusDisabled {
		t.Fatalf("被杀运行根应按中枢投影展示已终止禁用态：%+v", panel.done[0])
	}
	if panel.done[1].id != "r-done-k" || panel.done[1].displayStatus != "" || panel.done[1].tone != widget.StatusNeutral {
		t.Fatalf("已完成再被级联标记的根不应误标已终止：%+v", panel.done[1])
	}
}

func TestAgentTreeBoostInlineApprovalsAndRoundTokens(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-boost","agent_tree":{"totalNodes":3,"activeCount":1,"roots":[{"id":"dc-1","typeName":"DeepCoder","role":"深度编码改造","label":"DeepCoder","status":"waiting"}]},"prompts":[{"kind":"permission","request_id":"req-boost-1","tool_name":"run_command","agent_id":"l0-1","agent_label":"首轮实现","title":"执行测试命令","notice":"请求执行 go test ./..."}]`)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":3,"activeCount":1,"totalMessages":0,
		"nodes":[
			{"id":"dc-1","parentId":"s1","depth":1,"typeName":"DeepCoder","role":"深度编码改造","label":"DeepCoder","status":"waiting","tokens":12000,"spawnStepIndex":1,"startedAt":1000},
			{"id":"l0-1","parentId":"dc-1","depth":2,"typeName":"DeepCoderWorkerL0","role":"首轮实现","label":"L0","status":"running","tokens":38000,"spawnStepIndex":2,"startedAt":1100},
			{"id":"imp-1","parentId":"dc-1","depth":2,"typeName":"DeepCoderImprovementWorker","role":"二轮优化","label":"Improve","status":"completed","tokens":22000,"spawnStepIndex":5,"startedAt":1200}
		],"messages":[]}`)

	// 轮次与协调者组头展示累计 Token（12K + 38K + 22K = 72K；第 1 轮 = 38K + 22K = 60K）
	f.see(t, "协调调度 · 72K Token", "第 1 轮 · 60K Token", "待处理审批 · 1", "请求执行 go test ./...")
	// 在右侧 /boost 看板内联点击「允许」直接发送 conv.answer（取 X 最靠右即右侧工作区内的按钮）
	var allowBtn ui.Rect
	for _, info := range f.tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == "允许" && info.Bounds.X > allowBtn.X {
			allowBtn = info.Bounds
		}
	}
	if allowBtn.W == 0 {
		t.Fatalf("未找到 /boost 看板内联允许按钮：%q", f.tt.Texts())
	}
	f.tt.ClickAt(ui.Point{X: allowBtn.X + allowBtn.W/2, Y: allowBtn.Y + allowBtn.H/2})
	f.tt.Frame()
	got := f.sent("conv.answer")
	if len(got) != 1 || !strings.Contains(got[0], `"request_id":"req-boost-1"`) || !strings.Contains(got[0], `"kind":"allow"`) {
		t.Fatalf("/boost 看板内联审批未发送允许应答：%v", got)
	}
}

func TestAgentTreeNodeAndInlineApprovalRenderWorktreeAndDelegatedMode(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-wt","agent_tree":{"totalNodes":2,"activeCount":1,"roots":[{"id":"del-1","typeName":"codex","role":"Codex","label":"可写修复","harness":"codex","delegated":true,"status":"running"}]},"delegated_prompts":[{` +
		`"kind":"permission","request_id":"del-app-1","tool_name":"run_command","title":"修改文件并跑测","notice":"等待写入确认",` +
		`"delegated_task_id":"task-1","delegated_session":"sess-del-1","delegated_title":"可写修复",` +
		`"delegated_access_mode":"write","delegated_worktree_branch":"task/del-fix","delegated_worktree_path":"/tmp/worktrees/del-fix"` +
		`}]`)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":2,"activeCount":1,"totalMessages":0,
		"nodes":[
			{"id":"del-1","parentId":"s1","depth":1,"typeName":"codex","role":"Codex","label":"可写修复","harness":"codex","sessionId":"sess-del-1","delegated":true,"round":1,"access_mode":"write","worktree":{"path":"/tmp/worktrees/del-fix","branch":"task/del-fix","base_commit":"abc123","dirty":true,"changed_files":3,"ahead_commits":2,"status":"preserved"},"status":"running","spawnStepIndex":2,"startedAt":1000},
			{"id":"del-2","parentId":"s1","depth":1,"typeName":"codex","role":"Codex","label":"已完成清理","harness":"codex","delegated":true,"access_mode":"write","worktree":{"path":"/tmp/worktrees/del-done","branch":"task/del-done","status":"cleaned"},"status":"completed","spawnStepIndex":1,"startedAt":900,"updatedAt":1200}
		],"messages":[]}`)

	f.see(t,
		"待处理审批 · 1",
		"可写委派",
		"task/del-fix · /tmp/worktrees/del-fix",
		"task/del-fix · 3 个改动文件 · 领先 2 个提交 · 已保留",
		"task/del-done · worktree 已清理",
	)
}
