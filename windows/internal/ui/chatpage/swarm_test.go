package chatpage

import (
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/egoist/mygo/ui"
)

const sampleSwarmStateJSON = `"swarm":{
	"title":"Sample Swarm",
	"workingCount":1,
	"alertCount":1,
	"members":[
		{"name":"coordinator","role":"coordinator","kind":"coordinator","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_coord"},
		{"name":"alpha","role":"worker","model":"Gemini 4 Neon (High)","status":"working","conversationId":"conv_alpha"},
		{"name":"beta","role":"worker","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_beta"},
		{"name":"gamma","role":"worker","model":"Gemini 4 Neon (High)","status":"killed","conversationId":"conv_gamma"}
	]
}`

const sampleSwarmPushJSON = `{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
	"head":4,"boardEpoch":1,"workingCount":1,"alertCount":1,"omitted":0,"total":4,"lastPostTime":"21:53",
	"plan":{
		"goal":{"title":"Run Sample Swarm verification test","line":"Dispatch alpha and beta commands, confirm board posts, and clean up."},
		"tasks":{"alpha":"Run echo alpha-ok and report to coordinator","beta":"Run echo beta-ok, reference #1, and report"},
		"threads":[{"id":"t1","title":"Minimal echo verification","tasks":["alpha","beta"]}]
	},
	"alerts":[{"id":"a-beta","kind":"error","member":"beta","conversationId":"conv_beta","detail":"step timed out"}],
	"members":[
		{"name":"beta","role":"worker","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_beta","steps":6,"posts":1,"unread":1,"failure":{"kind":"error","text":"step timed out"}},
		{"name":"coordinator","role":"coordinator","kind":"coordinator","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_coord","steps":20,"posts":2,"unread":0},
		{"name":"gamma","role":"worker","model":"Gemini 4 Neon (High)","status":"killed","conversationId":"conv_gamma","steps":3,"posts":0,"unread":0},
		{"name":"alpha","role":"worker","model":"Gemini 4 Neon (High)","status":"working","conversationId":"conv_alpha","steps":8,"activity":"Running command: echo alpha-ok","posts":1,"unread":0}
	],
	"messages":[
		{"seq":1,"agent":"coordinator","text":"@alpha Run echo alpha-ok using run_command. Then report with @coordinator [done] alpha-ok.","time":"21:53","kind":"brief","mentions":["alpha"]},
		{"seq":2,"agent":"coordinator","text":"@beta Run echo beta-ok using run_command. Reference #1 and mention @coordinator.","time":"21:53","kind":"brief","mentions":["beta"],"seqRefs":[1]},
		{"seq":3,"agent":"alpha","text":"@coordinator [done] alpha-ok","time":"21:53","mentions":["coordinator"]},
		{"seq":4,"agent":"beta","text":"@coordinator [done] beta-ok (ref #1)","time":"21:53","mentions":["coordinator"],"seqRefs":[1]}
	]}`

// 只有 swarm（无普通后台任务）时：侧栏计数纳入 WorkingCount；右侧栏的队伍卡一步直达看板；
// 后台任务面板顶部是可点击入口行，不再显示旧的静态成员列表，也不多画「暂无后台任务」空分组。
func TestSwarmEntryAndNoEmptyGroup(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)

	// 侧栏「后台任务」计数包含 Swarm.WorkingCount（1），且无重复计数。
	if count, tip := f.entry(t); count != "1" || tip != "1 个任务在运行" {
		t.Fatalf("侧栏入口：count=%q tip=%q", count, tip)
	}
	// 顶栏胶囊写协同，右侧栏的队伍卡点一下直接进看板页。
	f.see(t, "协同 1", "Sample Swarm", "alpha", "打开消息板与分工")
	f.notSee(t, "后台运行", "gamma")
	f.click(t, "打开消息板与分工")
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("直接进看板应订阅 conv.swarm：%v", got)
	}
	f.pushEvent(sampleSwarmPushJSON)
	f.see(t, "Sample Swarm", "Minimal echo verification", "#4 · 21:53")

	// Esc 返回聊天页并取消订阅。
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":false}` {
		t.Fatalf("Esc 返回应取消订阅 conv.swarm：%v", got)
	}
	f.see(t, "消息")

	// 从侧栏进入后台任务面板：只有 swarm 时只显示入口卡片，不画「暂无后台任务」，不画旧静态成员行。
	f.click(t, "后台任务")
	f.see(t, "协同工作板", "Sample Swarm", "1 工作中 · 2 等待 · 1 已终止", "1 条告警")
	f.notSee(t, "暂无后台任务", "Gemini 4 Neon (High)")

	// 点击入口卡片压栈进看板。
	f.click(t, "Sample Swarm")
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("后台任务页点入口应订阅 conv.swarm：%v", got)
	}
	f.pushEvent(sampleSwarmPushJSON)
	f.see(t, "Minimal echo verification")
}

// 同时有普通后台任务和 swarm 时：任务条计数合并两者并进任务列表页，列表页顶部有可点击的 Swarm 入口，下面列普通任务。
func TestSwarmWithOrdinaryTasks(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering", Tasks: 1}})
	f.push(twoTasks + `,` + sampleSwarmStateJSON)

	// 侧栏：1 个后台对话 + 1 个普通运行任务 + 1 个 swarm 工作中成员 = 3。
	if count, tip := f.entry(t); count != "3" || tip != "1 个对话 · 2 个任务在运行" {
		t.Fatalf("侧栏计数：count=%q tip=%q", count, tip)
	}
	f.see(t, "后台 2", "后台运行", "1 运行中", "alpha", "监听构建日志", "查看后台任务")
	f.click(t, "查看后台任务")
	f.see(t, "Sample Swarm", "监听构建日志", "查找读配置的地方")
	f.notSee(t, "暂无后台任务")

	f.click(t, "Sample Swarm")
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("任务列表页点 Swarm 入口：%v", got)
	}
}

// 覆盖：协调者与目标、计划里的分组与任务、正在做的、已结束的默认收起与展开、点击告警条进子代理、点击成员进子代理。
func TestSwarmOverviewInteractions(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")
	f.pushEvent(sampleSwarmPushJSON)

	f.see(t,
		"1 工作中 · 1 等待 · 1 出错 · 1 已终止 · 最新消息 21:53",
		"Dispatch alpha and beta commands, confirm board posts, and clean up.",
		"Minimal echo verification",
		"beta 执行出错：step timed out",
		"出错",
		"Running command: echo alpha-ok",
		"Run echo alpha-ok and report to coordinator",
		"已结束 · 1",
	)
	// 已结束的成员默认收起，展开后可点击进入子代理页。
	if n := f.rows("gamma"); n != 1 {
		t.Fatalf("收起时只有消息板筛选里有 gamma，实际 %d 处", n)
	}
	f.click(t, "已结束 · 1")
	f.clickButton(t, "gamma", 0)
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_gamma","watch":true}` {
		t.Fatalf("点已结束的成员进子代理：%v", got)
	}
	f.click(t, "返回")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_gamma","watch":false}` {
		t.Fatalf("从子代理返回应停订子代理：%v", got)
	}
	f.click(t, "已结束 · 1")
	if n := f.rows("gamma"); n != 1 {
		t.Fatalf("再点一次收起，实际 %d 处", n)
	}

	// 点击告警条直接打开 beta 的子代理详情页。
	f.click(t, "beta 执行出错：step timed out")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_beta","watch":true}` {
		t.Fatalf("点告警条进子代理：%v", got)
	}
	f.click(t, "返回")
	f.sent("conv.subagent")

	// 点击活跃成员 alpha 打开子代理详情页。
	f.clickRole(t, ui.RoleButton, "alpha")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_alpha","watch":true}` {
		t.Fatalf("点成员进子代理：%v", got)
	}
}

// 覆盖：按成员筛选、频道芯片条件显示、加载更早消息、#序号点击触发 LocateSwarmSeq 拉取更早并定位高亮。
func TestSwarmMessagesFilterAndLocateSeq(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")

	// 推送带省略区间的消息板（omitted=2，仅载入 #3、#4，#4 引用了省略区间里的 #1）；无非 main 频道。
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":4,"boardEpoch":1,"workingCount":1,"omitted":2,"total":4,"lastPostTime":"21:53",
		"channels":[{"name":"main"}],
		"members":[
			{"name":"coordinator","role":"coordinator","status":"waiting","conversationId":"conv_coord"},
			{"name":"alpha","role":"worker","status":"working","conversationId":"conv_alpha"},
			{"name":"beta","role":"worker","status":"waiting","conversationId":"conv_beta"}
		],
		"messages":[
			{"seq":3,"agent":"alpha","text":"@coordinator [done] alpha-ok","time":"21:53","mentions":["coordinator"]},
			{"seq":4,"agent":"beta","text":"@coordinator [done] beta-ok (ref #1)","time":"21:53","mentions":["coordinator"],"seqRefs":[1]}
		]}`)

	f.see(t, "加载更早消息（已省略 2 条）", "[done] alpha-ok", "[done] beta-ok")
	// 没有非 main 频道时不画频道筛选芯片。
	f.notSee(t, "全部频道")

	// 按成员筛选：只看 alpha 时保留 alpha 发的帖，藏掉 beta 发的帖。左边名单里也有一个 alpha 按钮，筛选的在右边。
	f.filterSwarm(t, "alpha")
	f.see(t, "[done] alpha-ok")
	f.notSee(t, "[done] beta-ok")
	// 切回全部。
	f.click(t, "全部")
	f.see(t, "[done] alpha-ok", "[done] beta-ok")

	// 配置 conv.swarm_earlier 应答：拉回 #1 与 #2。
	f.answers["conv.swarm_earlier"] = `{"messages":[
		{"seq":1,"agent":"coordinator","text":"@alpha First brief post","time":"21:50","kind":"brief","mentions":["alpha"]},
		{"seq":2,"agent":"coordinator","text":"@beta Second brief post","time":"21:51","kind":"brief","mentions":["beta"]}
	],"omitted":0,"total":4,"boardEpoch":1}`

	// 点击帖子 #4 里的 #1 引用：触发 LocateSwarmSeq -> conv.swarm_earlier，拉回并高亮 #1。
	f.click(t, "跳转到 #1")
	earlier := f.sent("conv.swarm_earlier")
	if len(earlier) != 1 || !strings.Contains(earlier[0], `"beforeSeq":3`) || !strings.Contains(earlier[0], `"fromSeq":1`) {
		t.Fatalf("点击 #1 应触发 conv.swarm_earlier(beforeSeq=3, fromSeq=1)：%v", earlier)
	}
	f.see(t, "First brief post", "交办")
	f.notSee(t, "加载更早消息（已省略 2 条）")
	v := f.app.pane.pages.stack[0].swarm
	if v.highlightSeq != 1 {
		t.Fatalf("定位后要高亮 #1，实际 %d", v.highlightSeq)
	}

	// 推送包含非 main 频道与行内代码的更新：应出现频道筛选芯片并可按频道筛选，行内代码去掉反引号正常显示。
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":5,"boardEpoch":1,"omitted":0,"total":5,"lastPostTime":"21:54:09",
		"channels":[{"name":"main"},{"name":"backend"}],
		"members":[
			{"name":"coordinator","role":"coordinator","status":"waiting"},
			{"name":"alpha","role":"worker","status":"waiting"}
		],
		"messages":[
			{"seq":4,"agent":"alpha","text":"Main post text","time":"21:53:12","channel":"main"},
			{"seq":5,"agent":"coordinator","text":"Run ` + "`go test`" + ` on backend","time":"21:54:09","channel":"backend"}
		]}`)
	f.see(t, "全部频道", "#backend", "Main post text", "go test", "#5 · 21:54")
	f.click(t, "#backend")
	f.see(t, "go test")
	f.notSee(t, "Main post text")
}

// 点 #序号 定位时拉取更早帖子出错：提示写成「定位失败」，不占用「加载更早消息失败」那条；切筛选后提示消失。
func TestSwarmLocateSeqFailureShowsLocateError(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":4,"boardEpoch":1,"omitted":2,"total":4,"lastPostTime":"21:53",
		"members":[{"name":"alpha","role":"worker","status":"working"},{"name":"beta","role":"worker","status":"waiting"}],
		"messages":[
			{"seq":3,"agent":"alpha","text":"@coordinator [done] alpha-ok","time":"21:53","mentions":["coordinator"]},
			{"seq":4,"agent":"beta","text":"@coordinator [done] beta-ok (ref #1)","time":"21:53","mentions":["coordinator"],"seqRefs":[1]}
		]}`)

	// 应答不是对象，中枢解码出错，LocateSwarmSeq 返回错误。
	f.answers["conv.swarm_earlier"] = `"not an object"`
	f.click(t, "跳转到 #1")
	f.see(t, "定位 #1 失败：")
	f.notSee(t, "加载更早消息失败")
	v := f.app.pane.pages.stack[0].swarm
	if v.earlierError != "" || v.pendingScrollSeq != 0 {
		t.Fatalf("定位失败不应写加载更早的错误或留下待滚动目标：earlierError=%q pendingScrollSeq=%d", v.earlierError, v.pendingScrollSeq)
	}

	f.filterSwarm(t, "alpha")
	f.notSee(t, "定位 #1 失败：")
}

// 待滚动的目标序号不在当前列表里时会一直挂着；用户切筛选后应清掉，免得之后的推送把列表拽过去。
func TestSwarmPendingScrollClearedByFilter(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")
	f.pushEvent(sampleSwarmPushJSON)
	v := f.app.pane.pages.stack[0].swarm

	v.pendingScrollSeq = 99
	f.tt.Frame()
	if v.pendingScrollSeq != 99 {
		t.Fatalf("目标不在列表里时应保留待滚动序号，实际 %d", v.pendingScrollSeq)
	}
	f.filterSwarm(t, "alpha")
	if v.pendingScrollSeq != 0 {
		t.Fatalf("切成员筛选后应清掉待滚动序号，实际 %d", v.pendingScrollSeq)
	}
}

// filterSwarm 点消息板上筛选成员 name 的按钮：和左边名单里的同名行比，它在最右边。
func (f *chatFixture) filterSwarm(t *testing.T, name string) {
	t.Helper()
	at := -1
	list := f.buttons(name)
	for i, b := range list {
		if at < 0 || b.Bounds.X > list[at].Bounds.X {
			at = i
		}
	}
	f.clickButton(t, name, at)
}

// 覆盖：多机远端不支持提示、读盘失败提示（保留上一份数据不清空）。
func TestSwarmRemoteUnsupportedAndReadError(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"swarm":{"title":"Cloud Swarm","remoteUnsupported":true,"backend":"cloud-vm","members":[]}`)
	f.click(t, "后台任务")
	f.click(t, "Cloud Swarm")
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"title":"Cloud Swarm","backend":"cloud-vm","remoteUnsupported":true,"members":[],"messages":[]}`)
	f.see(t, "Cloud Swarm", "这个协同工作板的成员在远端环境 cloud-vm 上，Zeta 暂时只能查看本机的协同工作板")

	// 读盘失败（stale=true）：显示错误提示同时保留成员数据。
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"title":"Sample Swarm","backend":"local",
		"readError":"invalid json","stale":true,"members":[{"name":"alpha","role":"worker","status":"waiting","steps":4,"posts":1}],"messages":[]}`)
	f.see(t, "读取最新数据失败，当前显示上次快照：invalid json", "alpha")
}

// 「加载更早消息」在最底下，点了从更早的接着往下排。
func TestSwarmLoadEarlier(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")

	var msgs []string
	for seq := 6; seq <= 30; seq++ {
		msgs = append(msgs, `{"seq":`+strconv.Itoa(seq)+`,"agent":"alpha","text":"Message line `+strconv.Itoa(seq)+` with some extra body content to ensure scrolling.","time":"21:53"}`)
	}
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":30,"boardEpoch":1,"omitted":5,"total":30,"lastPostTime":"21:53",
		"members":[{"name":"alpha","role":"worker","status":"working"}],
		"messages":[` + strings.Join(msgs, ",") + `]}`)
	f.see(t, "Message line 30 with some extra body content to ensure scrolling.")
	f.notSee(t, "加载更早消息（已省略 5 条）")

	for range 30 {
		f.tt.Scroll(1000, 400, 0, 400)
	}
	f.tt.Frame()
	f.answers["conv.swarm_earlier"] = `{"messages":[{"seq":1,"agent":"coordinator","text":"Oldest message 1","time":"21:40"}],"omitted":0,"total":30,"boardEpoch":1}`
	f.click(t, "加载更早消息（已省略 5 条）")
	if got := f.sent("conv.swarm_earlier"); len(got) != 1 || !strings.Contains(got[0], `"beforeSeq":6`) {
		t.Fatalf("点加载更早：%v", got)
	}
	f.tt.Scroll(1000, 400, 0, 400)
	f.tt.Frame()
	f.see(t, "Oldest message 1")
}

// 连续点击不同 #序号 定位，或中途切换筛选时，晚到的旧定位回调应被序号保护忽略。
func TestLocateSwarmSeqIgnoresStaleCallback(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":20,"boardEpoch":1,"omitted":0,"total":20,"lastPostTime":"21:53",
		"members":[{"name":"alpha","role":"worker","status":"working"}],
		"messages":[
			{"seq":5,"agent":"alpha","text":"Message 5","time":"21:50"},
			{"seq":10,"agent":"alpha","text":"Message 10","time":"21:51"},
			{"seq":20,"agent":"alpha","text":"See #5 and #10","time":"21:53","seqRefs":[5,10]}
		]}`)
	v := f.app.pane.pages.stack[0].swarm

	// 发起一次定位后，在回调回到主线程前又发起新定位：先发起的旧槽占用应被取消并失效。
	f.app.locateSwarmSeq(f.app.pane, v, 5)
	if v.highlightSeq != 5 {
		t.Fatalf("定位 #5 后 highlightSeq = %d，期望 5", v.highlightSeq)
	}
	pin5 := v.locate.Pin()
	f.app.locateSwarmSeq(f.app.pane, v, 10)
	if pin5() || v.highlightSeq != 10 {
		t.Fatalf("定位 #10 后旧槽未失效或高亮未更新: pin5=%v highlightSeq=%d", pin5(), v.highlightSeq)
	}

	// 切换筛选会取消在途定位槽，使旧回调失效。
	before := v.locate.Pin()
	v.setFilter("alpha", "")
	if before() {
		t.Fatal("setFilter 未取消在途定位槽")
	}
}
