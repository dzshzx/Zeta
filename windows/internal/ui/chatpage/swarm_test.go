package chatpage

import (
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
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

func TestSwarmEntryAndNoEmptyGroup(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)

	// 侧栏「进行中」计入当前对话（Swarm.WorkingCount=1）。
	if count, tip := f.entry(t); count != "1" || tip != "1 个运行后台任务" {
		t.Fatalf("侧栏入口：count=%q tip=%q", count, tip)
	}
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

	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.see(t, "协同工作板", "Sample Swarm", "1 工作中 · 2 等待 · 1 已终止", "1 条告警")
	f.notSee(t, "暂无后台任务", "Gemini 4 Neon (High)")

	f.click(t, "Sample Swarm")
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("后台任务页点入口应订阅 conv.swarm：%v", got)
	}
	f.pushEvent(sampleSwarmPushJSON)
	f.see(t, "Minimal echo verification")
}

func TestSwarmWithOrdinaryTasks(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering", Tasks: 1}})
	f.push(twoTasks + `,` + sampleSwarmStateJSON)

	// 侧栏：s1 正在回答 + 当前对话跑后台任务/协同成员 = 2 个进行中对话。
	if count, tip := f.entry(t); count != "2" || tip != "1 个正在回答 · 1 个运行后台任务" {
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

func TestSwarmOverviewInteractions(t *testing.T) {
	f := newWideChatFixture(t)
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

	f.click(t, "beta 执行出错：step timed out")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_beta","watch":true}` {
		t.Fatalf("点告警条进子代理：%v", got)
	}
	f.click(t, "返回")
	f.sent("conv.subagent")

	f.clickRole(t, ui.RoleButton, "alpha")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_alpha","watch":true}` {
		t.Fatalf("点成员进子代理：%v", got)
	}
}

func TestSwarmMessagesFilterAndLocateSeq(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")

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
	f.notSee(t, "全部频道")

	// 按成员筛选：只看 alpha 时保留 alpha 发的帖，藏掉 beta 发的帖。左边名单里也有一个 alpha 按钮，筛选的在右边。
	f.filterSwarm(t, "alpha")
	f.see(t, "[done] alpha-ok")
	f.notSee(t, "[done] beta-ok")
	f.click(t, "全部")
	f.see(t, "[done] alpha-ok", "[done] beta-ok")

	// 配置 conv.swarm_earlier 应答：拉回 #1 与 #2。
	f.answers["conv.swarm_earlier"] = `{"messages":[
		{"seq":1,"agent":"coordinator","text":"@alpha First brief post","time":"21:50","kind":"brief","mentions":["alpha"]},
		{"seq":2,"agent":"coordinator","text":"@beta Second brief post","time":"21:51","kind":"brief","mentions":["beta"]}
	],"omitted":0,"total":4,"boardEpoch":1}`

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

func TestSwarmLocateSeqFailureShowsLocateError(t *testing.T) {
	f := newWideChatFixture(t)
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

func TestSwarmPendingScrollClearedByFilter(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")
	f.pushEvent(sampleSwarmPushJSON)
	v := f.app.pane.pages.stack[0].swarm

	v.pendingScrollSeq = 99
	tester.Refresh(f.tt)
	if v.pendingScrollSeq != 99 {
		t.Fatalf("目标不在列表里时应保留待滚动序号，实际 %d", v.pendingScrollSeq)
	}
	f.filterSwarm(t, "alpha")
	if v.pendingScrollSeq != 0 {
		t.Fatalf("切成员筛选后应清掉待滚动序号，实际 %d", v.pendingScrollSeq)
	}
}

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

func TestSwarmRemoteUnsupportedAndReadError(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"swarm":{"title":"Cloud Swarm","remoteUnsupported":true,"backend":"cloud-vm","members":[]}`)
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsTasks) })
	f.click(t, "Cloud Swarm")
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"title":"Cloud Swarm","backend":"cloud-vm","remoteUnsupported":true,"members":[],"messages":[]}`)
	f.see(t, "Cloud Swarm", "这个协同工作板的成员在远端环境 cloud-vm 上，Zeta 暂时只能查看本机的协同工作板")

	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"title":"Sample Swarm","backend":"local",
		"readError":"invalid json","stale":true,"members":[{"name":"alpha","role":"worker","status":"waiting","steps":4,"posts":1}],"messages":[]}`)
	f.see(t, "读取最新数据失败，当前显示上次快照：invalid json", "alpha")
}

func TestSwarmLoadEarlier(t *testing.T) {
	f := newWideChatFixture(t)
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
		f.tt.Scroll(ui.Point{X: 1000, Y: 400}, 0, 400)
	}
	f.tt.Frame()
	f.answers["conv.swarm_earlier"] = `{"messages":[{"seq":1,"agent":"coordinator","text":"Oldest message 1","time":"21:40"}],"omitted":0,"total":30,"boardEpoch":1}`
	f.click(t, "加载更早消息（已省略 5 条）")
	if got := f.sent("conv.swarm_earlier"); len(got) != 1 || !strings.Contains(got[0], `"beforeSeq":6`) {
		t.Fatalf("点加载更早：%v", got)
	}
	f.tt.Scroll(ui.Point{X: 1000, Y: 400}, 0, 400)
	f.tt.Frame()
	f.see(t, "Oldest message 1")
}

// 连续点击不同 #序号 定位，或中途切换筛选时，晚到的旧定位回调应被序号保护忽略。
func TestLocateSwarmSeqIgnoresStaleCallback(t *testing.T) {
	f := newWideChatFixture(t)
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
	pin5 := v.locate.Pin()
	f.app.locateSwarmSeq(f.app.pane, v, 10)
	f.tt.Frame()
	if pin5() || v.highlightSeq != 10 {
		t.Fatalf("定位 #10 后旧请求仍有效或高亮未更新：pin5=%v highlightSeq=%d", pin5(), v.highlightSeq)
	}

	// 让结果先进入窗口队列，再切换筛选。处理结果时不能跳回刚才请求的 #5。
	f.app.locateSwarmSeq(f.app.pane, v, 5)
	before := v.locate.Pin()
	v.setFilter("alpha", "")
	f.tt.Frame()
	if before() || v.highlightSeq != 10 {
		t.Fatalf("切换筛选后旧定位仍生效：active=%v highlightSeq=%d", before(), v.highlightSeq)
	}
}

func TestSwarmFilterSwitchAfterScrollResetsToTop(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "打开消息板与分工")

	msgText := func(seq int) string {
		return "Swarm filter scroll message #" + strconv.Itoa(seq) + " body text to overflow the viewport."
	}
	var msgs []string
	for seq := 1; seq <= 40; seq++ {
		agent := "beta"
		if seq%2 == 1 {
			agent = "alpha"
		}
		channel := "main"
		if (seq/2)%2 == 1 {
			channel = "backend"
		}
		msgs = append(msgs, `{"seq":`+strconv.Itoa(seq)+`,"agent":"`+agent+`","channel":"`+channel+`","text":"`+msgText(seq)+`","time":"21:53"}`)
	}
	f.pushEvent(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":40,"boardEpoch":1,"omitted":0,"total":40,"lastPostTime":"21:53",
		"channels":[{"name":"main"},{"name":"backend"}],
		"members":[
			{"name":"alpha","role":"worker","status":"working"},
			{"name":"beta","role":"worker","status":"waiting"}
		],
		"messages":[` + strings.Join(msgs, ",") + `]}`)

	list, ok := f.tt.AccessByRole(ui.RoleList, locales.SwarmMessagesListLabel())
	if !ok || list.Bounds.Empty() {
		t.Fatalf("找不到共享消息板列表视口：ok=%v bounds=%v", ok, list.Bounds)
	}
	vp := list.Bounds

	msgInViewport := func(step, text string) bool {
		t.Helper()
		a, ok := f.tt.AccessNamed(text)
		if !ok {
			t.Errorf("%s：未找到消息 %q（视口 %v）", step, text, vp)
			return false
		}
		if a.Bounds.Empty() || a.UnclippedBounds.Empty() || a.UnclippedBounds.Intersect(vp) != a.UnclippedBounds {
			t.Errorf("%s：消息 %q 未完整落在视口 %v 内（Bounds=%v, UnclippedBounds=%v）", step, text, vp, a.Bounds, a.UnclippedBounds)
			return false
		}
		return true
	}
	scrollPast := func(step string, hidden ...string) {
		t.Helper()
		for range 8 {
			f.tt.Scroll(vp.Center(), 0, 400)
		}
		f.tt.Frame()
		for _, text := range hidden {
			if a, ok := f.tt.AccessNamed(text); ok && !a.UnclippedBounds.Intersect(vp).Empty() {
				t.Fatalf("%s：滚动后消息 %q 仍在视口 %v 内（Bounds=%v, UnclippedBounds=%v）", step, text, vp, a.Bounds, a.UnclippedBounds)
			}
		}
	}

	if !msgInViewport("初始", msgText(40)) {
		t.Fatal("初始最新消息 #40 不在视口内")
	}

	scrollPast("切 alpha 前", msgText(40), msgText(39))
	f.filterSwarm(t, "alpha")
	f.tt.Frame()
	msgInViewport("切 alpha 后", msgText(39))

	scrollPast("切全部前", msgText(39))
	f.click(t, locales.SwarmFilterAll())
	f.tt.Frame()
	msgInViewport("切全部后", msgText(40))

	scrollPast("切 #backend 前", msgText(40), msgText(39))
	f.click(t, "#backend")
	f.tt.Frame()
	msgInViewport("切 #backend 后", msgText(39))
}
