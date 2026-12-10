package chatpage

import (
	"encoding/json"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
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

func (f *chatFixture) pushAgentTree(payload string) {
	f.link().Push(payload)
	f.tt.Frame()
}

// 仅存在 /boost 执行树（含已被 AgentTree.Roots 覆盖的 DeepCoder 任务）时：
// 右侧详情轨自动展开并一步直达看板，侧栏不重复计数；结束后/历史会话收起右轨，手动展开可看到已结束态并直达复盘。
func TestAgentTreeOnlyDirectAndHistoryReview(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	// tasks 中含 DeepCoder（id=dc-1），已在 AgentTree.Roots 中，不应算额外任务也不应重复计数。
	f.push(`"process":true,` + sampleBoostStateJSON + `,"tasks":[
		{"id":"dc-1","type":"local_agent","kind":"agent","description":"多代理执行树可视化改造","agent_type":"DeepCoder","tool_use_id":"dc-1","started_at":` + ms(now.Add(-90*time.Second)) + `,"state":"running","running":true,"readable":false}
	]`)

	if count, tip := f.entry(t); count != "1" || tip != "1 个任务在运行" {
		t.Fatalf("侧栏入口应去重计数：count=%q tip=%q", count, tip)
	}
	f.see(t, "1 代理", "后台运行", "1 运行中", "初版实现", "1 分 30 秒", "最近动作：运行单元测试：go test ./windows/internal/ui/chatpage", "1 条告警", "查看多代理执行树")

	// 点击详情轨入口一步直达执行树看板，订阅 conv.agent_tree。
	f.click(t, "查看多代理执行树")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("直接进看板应订阅 conv.agent_tree：%v", got)
	}
	f.pushAgentTree(sampleBoostPushJSON)
	f.see(t, "多代理执行树可视化改造", "总览与阶段（4）", "汇报与交接（4）", "编码")

	// Esc 返回聊天页并退订 conv.agent_tree。
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":false}` {
		t.Fatalf("Esc 返回应退订 conv.agent_tree：%v", got)
	}
	f.see(t, "消息")

	// 历史会话（process=false、tasks=[]、activeCount=0）：无活跃项时详情轨默认收起，点顶栏胶囊展开后可见「已结束」并一步直达看板。
	f.push(sampleBoostHistoryStateJSON + `,"tasks":[]`)
	if count, _ := f.entry(t); count != "" {
		t.Fatalf("历史会话不应有活跃计数：count=%q", count)
	}
	f.see(t, "详情", "展开会话详情")
	f.notSee(t, "查看多代理执行树")
	f.click(t, "展开会话详情")
	f.see(t, "后台运行", "已结束", "多代理执行树可视化改造", "共 4 个节点 · 多代理执行树可视化改造", "查看多代理执行树")
	f.click(t, "查看多代理执行树")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("历史复盘入口应一步直达看板：%v", got)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.sent(coreapi.MethodConvAgentTree)

	// 从侧栏进入后台任务面板：有执行树入口卡片时不显示「暂无后台任务」。
	f.click(t, "后台任务")
	f.see(t, "深度编码", "多代理执行树可视化改造", "共 4 个节点 · 多代理执行树可视化改造")
	f.notSee(t, "暂无后台任务")
}

// /swarm + /boost + 普通后台命令共存时：侧栏与顶栏胶囊合并去重计数，右侧详情轨并列运行项与入口；
// 全部结束后详情轨自动收起，展开后显示「已结束」并可进后台任务汇总页。
func TestAgentTreeCoexistStripAndTasksHub(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleBoostStateJSON + `,` + sampleSwarmStateJSON + `,"tasks":[
		{"id":"b1","type":"local_bash","kind":"command","description":"监听构建日志","command":"tail -f build.log","tool_use_id":"toolu_b1","started_at":` + ms(now.Add(-125*time.Second)) + `,"state":"running","running":true,"readable":true},
		{"id":"dc-1","type":"local_agent","kind":"agent","description":"多代理执行树可视化改造","agent_type":"DeepCoder","tool_use_id":"dc-1","started_at":` + ms(now.Add(-90*time.Second)) + `,"state":"running","running":true,"readable":false}
	]`)

	// 去重活跃数：b1(1) + treeActive(1) + swarm alpha(1) = 3（waiting 的 dc-1 不重复计数）。
	if count, tip := f.entry(t); count != "3" || tip != "3 个任务在运行" {
		t.Fatalf("共存侧栏计数应为 3：count=%q tip=%q", count, tip)
	}
	f.see(t, "3 任务", "后台运行", "3 运行中", "初版实现", "alpha", "Sample Swarm", "监听构建日志", "查看多代理执行树", "查看后台任务")

	// 点右侧详情轨「查看后台任务」进入后台任务汇总页，顶部并列深度编码与协同工作板入口卡，下方不再重复列出已被覆盖的 dc-1。
	f.click(t, "查看后台任务")
	f.see(t, "深度编码", "协同工作板", "Sample Swarm", "监听构建日志")
	f.notSee(t, "暂无后台任务", "子代理 · DeepCoder")

	// 点击执行树入口卡进入看板。
	f.click(t, "共 4 个节点 · 初版实现 · 运行单元测试：go test ./windows/internal/ui/chatpage")
	if got := f.sent(coreapi.MethodConvAgentTree); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("任务汇总页点执行树入口应订阅 conv.agent_tree：%v", got)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.sent(coreapi.MethodConvAgentTree)
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()

	// 全部结束时：无活跃项自动收起右轨，手动展开后见「已结束」态与双入口，点击进入后台任务汇总页。
	f.push(`"process":false,"tasks":[],"agent_tree":{"totalNodes":4,"activeCount":0,"roots":[{"id":"dc-1","typeName":"DeepCoder","role":"多代理执行树可视化改造","status":"completed"}]},"swarm":{"title":"Sample Swarm","workingCount":0,"members":[{"name":"alpha","role":"worker","status":"killed","conversationId":"conv_alpha"}]}`)
	f.see(t, "详情", "展开会话详情")
	f.click(t, "展开会话详情")
	f.see(t, "后台运行", "已结束", "多代理执行树可视化改造", "Sample Swarm", "查看多代理执行树", "查看后台任务")
	f.click(t, "查看后台任务")
	f.see(t, "深度编码", "协同工作板")
}

// 打开执行树看板后从侧栏切换会话：leavePane 自动关闭子页异步作用域并退订 conv.agent_tree。
func TestAgentTreeSwitchConversationUnwatches(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleBoostStateJSON)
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

	// 从侧栏切到另一个会话：Sync 调用 leavePane -> closePages，自动关闭作用域并退订 conv.agent_tree。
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

// 覆盖：/boost 看板双页签、告警条点击进子代理、协调者与多轮阶段点击进子代理、节点筛选、展开/收起全文调 conv.agent_tree_message、读盘失败保留快照。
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
	f.click(t, "查看多代理执行树")
	f.pushAgentTree(sampleBoostPushJSON)

	// Tab 1「总览与阶段」：告警横幅、协调调度、第 1 轮、第 2 轮、阶段标签、模型与步数。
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

	// 点击告警横幅打开 imp-1 子代理详情页。
	f.click(t, "第 1 轮复核改进 执行出错：go test 检测到空指针解引用，已触发第 2 轮修复")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"imp-1","watch":true}` {
		t.Fatalf("点击告警应打开 imp-1 子代理：%v", got)
	}
	f.click(t, "返回")
	f.sent("conv.subagent")

	// 点击第 2 轮运行中阶段打开 l0-2 子代理详情页。
	f.click(t, "修复空指针并补齐预览截图")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"l0-2","watch":true}` {
		t.Fatalf("点击阶段应打开 l0-2 子代理：%v", got)
	}
	f.click(t, "返回")
	f.sent("conv.subagent")

	// 切换到 Tab 2「汇报与交接」：同阶段重名节点已按序号消歧（初版实现 #1 / 初版实现 #2）。
	f.click(t, "汇报与交接（4）")
	f.see(t, "全部", "协调调度", "初版实现 #1", "复核改进", "初版实现 #2", "跟随最新", "委派", "汇报", "报错", "第 1 轮实现委派", "展开全文")

	// 节点筛选：选中复核改进后只看到与 Imp-1 相关的消息，看不到 L0-1 的第 1 轮实现委派。
	f.click(t, "复核改进")
	f.see(t, "复核发现与修复建议")
	f.notSee(t, "第 1 轮实现委派")
	f.click(t, "全部")
	f.see(t, "第 1 轮实现委派", "第 1 轮实现汇报")

	// 点击 m2 的「展开全文」：通过 bulkCall 调 conv.agent_tree_message 并直接展示全文。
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

	// 切回总览并推送读盘失败（stale=true）：显示错误提示并保留已有数据。
	f.click(t, "总览与阶段（4）")
	f.pushAgentTree(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":1,"readError":"disk busy","stale":true,
		"nodes":[{"id":"dc-1","parentId":"s1","depth":1,"typeName":"DeepCoder","role":"多代理执行树可视化改造","label":"DeepCoder","status":"waiting"}],
		"messages":[]}`)
	f.see(t, "读取最新数据失败，当前显示上次快照：disk busy", "多代理执行树可视化改造")
}

// 非 /boost 的普通多层子代理树：新节点排在旧节点上方、子节点紧跟真实父节点按 Depth 缩进渲染，任意节点可点击直达子代理详情页。
func TestAgentTreeGenericTreeMode(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-tree","agent_tree":{"totalNodes":3,"activeCount":1,"roots":[{"id":"r1","typeName":"research","role":"调研协议层","label":"Research-1","status":"waiting"},{"id":"r3","typeName":"worker","role":"最新修复任务","label":"Worker-3","status":"running"}]}`)
	f.click(t, "查看多代理执行树")
	f.pushAgentTree(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":3,"activeCount":1,"totalMessages":0,
		"nodes":[
			{"id":"r1","parentId":"s1","depth":1,"typeName":"research","role":"调研协议层","label":"Research-1","model":"claude-sonnet-4-5","status":"waiting","steps":5,"spawnStepIndex":10,"startedAt":1000},
			{"id":"r3","parentId":"s1","depth":1,"typeName":"worker","role":"最新修复任务","label":"Worker-3","model":"claude-sonnet-4-5","status":"running","steps":2,"spawnStepIndex":50,"startedAt":5000},
			{"id":"r2","parentId":"r1","depth":2,"typeName":"Explore","role":"检索 hub 调用点","label":"Explore-2","model":"claude-haiku-4-5","status":"running","steps":3,"activity":"Grep AgentTreeBoard","spawnStepIndex":2,"startedAt":1200}
		],"messages":[]}`)

	f.see(t, "多代理执行树", "执行节点", "最新修复任务", "调研协议层", "检索 hub 调用点", "Grep AgentTreeBoard")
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

// 用过 /boost 后再发起普通子代理（及 /boost 阶段下派生孙子节点）：所有节点均在总览页可见且新普通子代理排在旧 /boost 上方。
func TestAgentTreeMixedBoostAndSubsequentSubagents(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-mix","agent_tree":{"totalNodes":4,"activeCount":1,"roots":[{"id":"dc-1","typeName":"DeepInvestigator","role":"旧调查","label":"DeepInvestigator","status":"completed"},{"id":"gen-1","typeName":"worker","role":"后续修复任务","label":"Worker-New","status":"running"}]}`)
	f.click(t, "查看多代理执行树")
	f.pushAgentTree(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":4,"activeCount":1,"totalMessages":0,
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

// TestAgentTreePreviews 在设了 ZETA_PREVIEW_DIR 时生成 4 张浅色中文真实整窗预览截图。
func TestAgentTreePreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	look := uitest.Look{Lang: "zh-Hans", Dark: false}

	save := func(t *testing.T, f *chatFixture, filename string) {
		t.Helper()
		look.Speak(t, f.tt)
		f.tt.SetTitleBar(uitest.WindowTitleBar)
		f.tt.SetDark(look.Dark)
		uitest.SettlePreview(f.tt, dir, 2*time.Second)
		f.tt.Frame()
		uitest.SavePreview(t, dir, filename, func() image.Image {
			return uitest.WithCaptionButtons(f.tt.Image(), look.Dark)
		})
	}

	coexistState := `"process":true,` + sampleBoostStateJSON + `,` + sampleSwarmStateJSON + `,"tasks":[
		{"id":"b1","type":"local_bash","kind":"command","description":"监听构建日志","command":"tail -f build.log","tool_use_id":"toolu_b1","started_at":` + ms(now.Add(-125*time.Second)) + `,"state":"running","running":true,"readable":true},
		{"id":"a1","type":"local_agent","kind":"agent","description":"检索历史任务入口","command":"列出所有任务条相关文件","agent_type":"Explore","tool_use_id":"toolu_a1","started_at":` + ms(now.Add(-300*time.Second)) + `,"ended_at":` + ms(now.Add(-282*time.Second)) + `,"state":"completed","tool_uses":6,"running":false,"readable":false}
	]`

	previewChatItems := `[
		{"kind":"user","id":"u1","text":"请用 /boost 完成多代理执行树看板的 Windows 桌面端实现，并与现有 /swarm 协同工作板共用状态条入口。"},
		{"kind":"answer","id":"a1","text":"已启动深度编码流水线与协同工作板验证任务，目前正在执行第 2 轮单元测试与截图验收。可以点击下方状态条进入后台任务汇总页或执行树看板查看实时进度。"}
	]`

	// 1. 聊天页：/swarm + /boost + 后台命令共存时在右侧详情轨并列展示
	t.Run("coexist", func(t *testing.T) {
		i18n.SetLocaleFunc(nil)
		f := newChatFixture(t)
		f.newChat(t)
		f.pushItems(previewChatItems)
		f.push(coexistState)
		f.see(t, "3 任务", "后台运行", "3 运行中", "监听构建日志", "查看多代理执行树", "查看后台任务")
		save(t, f, "win-agent-tree-coexist-light.png")
	})

	// 2. 后台任务汇总页：顶部并列「深度编码」与「协同工作板」入口卡 + 下面普通后台命令
	t.Run("tasks-hub", func(t *testing.T) {
		i18n.SetLocaleFunc(nil)
		f := newChatFixture(t)
		f.newChat(t)
		f.push(coexistState)
		f.click(t, "查看后台任务")
		f.see(t, "深度编码", "协同工作板", "监听构建日志")
		save(t, f, "win-agent-tree-tasks-hub-light.png")
	})

	// 3. /boost 看板 Tab 1「总览与阶段」
	t.Run("overview", func(t *testing.T) {
		i18n.SetLocaleFunc(nil)
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"process":true,` + sampleBoostStateJSON)
		f.click(t, "查看多代理执行树")
		f.pushAgentTree(sampleBoostPushJSON)
		f.see(t, "协调调度", "第 1 轮", "第 2 轮")
		save(t, f, "win-agent-tree-overview-light.png")
	})

	// 4. /boost 看板 Tab 2「汇报与交接」：含委派、截断汇报、已展开全文汇报、报错通知
	t.Run("messages", func(t *testing.T) {
		i18n.SetLocaleFunc(nil)
		f := newChatFixture(t)
		f.devices.Handle(coreapi.MethodConvAgentTreeMessage, func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
			return json.Marshal(coreapi.AgentTreeMessageContent{
				ID:        c.Str("message_id"),
				NodeID:    c.Str("node_id"),
				FromID:    "imp-1",
				FromLabel: "Imp-1",
				ToID:      "dc-1",
				ToLabel:   "DeepCoder",
				Content:   "复核结论与修复建议：\n1. 历史会话缺少 conv.state.key 时，点击「展开全文」应展示清晰错误提示而非静默无响应。\n2. 聊天条在多来源共存且全部结束时，须保留单条静默复盘入口指向后台任务汇总页。\n3. 已在 agent_tree_test.go 补充 4 组交互单测与浅色整窗预览截图。",
				Time:      "14:55:18",
			})
		})
		f.newChat(t)
		f.push(`"process":true,` + sampleBoostStateJSON)
		f.click(t, "查看多代理执行树")
		f.pushAgentTree(sampleBoostPushJSON)
		f.click(t, "汇报与交接（4）")
		// 展开第 2 条截断消息（m3），使截图中同时呈现未展开截断汇报（m2）和已展开全文汇报（m3）
		f.clickButton(t, "展开全文", 1)
		f.see(t, "复核结论与修复建议：", "收起全文", "展开全文")
		save(t, f, "win-agent-tree-messages-light.png")
	})
}
