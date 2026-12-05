package chatpage

import (
	"image"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

const sampleSwarmStateJSON = `"swarm":{
	"title":"Sample Swarm",
	"workingCount":1,
	"alertCount":1,
	"members":[
		{"name":"coordinator","role":"coordinator","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_coord"},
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
		{"name":"coordinator","role":"coordinator","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_coord","steps":20,"posts":2,"unread":0},
		{"name":"gamma","role":"worker","model":"Gemini 4 Neon (High)","status":"killed","conversationId":"conv_gamma","steps":3,"posts":0,"unread":0},
		{"name":"alpha","role":"worker","model":"Gemini 4 Neon (High)","status":"working","conversationId":"conv_alpha","steps":8,"activity":"Running command: echo alpha-ok","posts":1,"unread":0}
	],
	"messages":[
		{"seq":1,"agent":"coordinator","text":"@alpha Run echo alpha-ok using run_command. Then report with @coordinator [done] alpha-ok.","time":"21:53","kind":"brief","mentions":["alpha"]},
		{"seq":2,"agent":"coordinator","text":"@beta Run echo beta-ok using run_command. Reference #1 and mention @coordinator.","time":"21:53","kind":"brief","mentions":["beta"],"seqRefs":[1]},
		{"seq":3,"agent":"alpha","text":"@coordinator [done] alpha-ok","time":"21:53","mentions":["coordinator"]},
		{"seq":4,"agent":"beta","text":"@coordinator [done] beta-ok (ref #1)","time":"21:53","mentions":["coordinator"],"seqRefs":[1]}
	]}`

func (f *chatFixture) pushSwarm(payload string) {
	f.link().Push(payload)
	f.tt.Frame()
}

// 只有 swarm（无普通后台任务）时：侧栏计数纳入 WorkingCount；任务条显示工作数与告警并一步直达看板；
// 后台任务面板顶部是可点击入口行，不再显示旧的静态成员列表，也不多画「暂无后台任务」空分组。
func TestSwarmEntryAndNoEmptyGroup(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)

	// 侧栏「后台任务」计数包含 Swarm.WorkingCount（1），且无重复计数。
	if count, tip := f.entry(t); count != "1" || tip != "1 个任务在运行" {
		t.Fatalf("侧栏入口：count=%q tip=%q", count, tip)
	}
	// 聊天页任务条显示工作中数与标题+告警，点一下直接进看板页。
	f.see(t, "协同工作板 · 1 工作中", "Sample Swarm · 1 条告警")
	f.click(t, "查看协同工作板")
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("直接进看板应订阅 conv.swarm：%v", got)
	}
	f.pushSwarm(sampleSwarmPushJSON)
	f.see(t, "Sample Swarm", "总览与成员 (4)", "消息板 (4)")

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
	f.pushSwarm(sampleSwarmPushJSON)
	f.see(t, "目标与任务进度", "成员名册")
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
	f.see(t, "后台任务 · 2 个在运行")
	f.click(t, "查看后台任务")
	f.see(t, "Sample Swarm", "监听构建日志", "查找读配置的地方")
	f.notSee(t, "暂无后台任务")

	f.click(t, "Sample Swarm")
	if got := f.sent("conv.swarm"); len(got) != 1 || got[0] != `{"conv":"w1","watch":true}` {
		t.Fatalf("任务列表页点 Swarm 入口：%v", got)
	}
}

// 覆盖：成员排序（工作中→等待且协调者在前→已终止）、已终止默认收起与展开、点击告警条进子代理、点击成员进子代理。
func TestSwarmOverviewInteractions(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "查看协同工作板")
	f.pushSwarm(sampleSwarmPushJSON)

	// 总览页内容：目标、任务线、告警条、成员名册。
	f.see(t,
		"1 工作中 · 2 等待 · 1 已终止 · 最新发帖 21:53",
		"Run Sample Swarm verification test",
		"Minimal echo verification",
		"beta 执行出错：step timed out",
		"Running command: echo alpha-ok",
		"8 步 · 1 帖 · 0 未读",
		"已终止成员 (1)",
	)
	// 已终止成员默认收起，看不到 gamma。
	f.notSee(t, "gamma")

	// 核对成员名册渲染顺序：alpha（工作中）在 coordinator（等待、协调者）之前，coordinator 在 beta（等待、普通成员）之前。
	alphaA, okA := f.tt.AccessByRole(ui.RoleButton, "alpha")
	coordA, okC := f.tt.AccessByRole(ui.RoleButton, "coordinator")
	betaA, okB := f.tt.AccessByRole(ui.RoleButton, "beta")
	if !okA || !okC || !okB || !(alphaA.Bounds.Y < coordA.Bounds.Y && coordA.Bounds.Y < betaA.Bounds.Y) {
		t.Fatalf("成员排序不对：alpha=%v coord=%v beta=%v", alphaA.Bounds, coordA.Bounds, betaA.Bounds)
	}

	// 展开已终止成员并可点击进入子代理页。
	f.click(t, "已终止成员 (1)")
	f.see(t, "gamma", "收起")
	f.click(t, "gamma")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_gamma","watch":true}` {
		t.Fatalf("点已终止成员进子代理：%v", got)
	}
	f.click(t, "返回")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"conv_gamma","watch":false}` {
		t.Fatalf("从子代理返回应停订子代理：%v", got)
	}
	// 再次点击收起已终止成员。
	f.click(t, "已终止成员 (1)")
	f.notSee(t, "gamma")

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

// 覆盖：两页切换、按成员筛选、频道芯片条件显示、加载更早消息、#序号点击触发 LocateSwarmSeq 拉取更早并定位高亮。
func TestSwarmMessagesFilterAndLocateSeq(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "查看协同工作板")

	// 推送带省略区间的消息板（omitted=2，仅载入 #3、#4，#4 引用了省略区间里的 #1）；无非 main 频道。
	f.pushSwarm(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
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

	// 切到消息板页签。
	f.click(t, "消息板 (4)")
	f.see(t, "加载更早消息（已省略 2 条）", "[done] alpha-ok", "[done] beta-ok", "跟随最新")
	// 没有非 main 频道时不画频道筛选芯片。
	f.notSee(t, "全部频道")

	// 按成员筛选：只看 alpha 时保留 alpha 发的帖，藏掉 beta 发的帖。
	f.click(t, "alpha")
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

	// 点击帖子 #4 里的 #1 引用：触发 LocateSwarmSeq -> conv.swarm_earlier，拉回并高亮 #1，取消跟随最新。
	f.click(t, "跳转到 #1")
	earlier := f.sent("conv.swarm_earlier")
	if len(earlier) != 1 || !strings.Contains(earlier[0], `"beforeSeq":3`) || !strings.Contains(earlier[0], `"fromSeq":1`) {
		t.Fatalf("点击 #1 应触发 conv.swarm_earlier(beforeSeq=3, fromSeq=1)：%v", earlier)
	}
	f.see(t, "First brief post", "交办")
	f.notSee(t, "加载更早消息（已省略 2 条）")
	v := f.app.pane.pages.stack[0].swarm
	if v.highlightSeq != 1 || v.followLatest {
		t.Fatalf("定位后状态：highlightSeq=%d followLatest=%v", v.highlightSeq, v.followLatest)
	}

	// 推送包含非 main 频道的更新：应出现频道筛选芯片并可按频道筛选。
	f.pushSwarm(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":5,"boardEpoch":1,"omitted":0,"total":5,"lastPostTime":"21:54",
		"channels":[{"name":"main"},{"name":"backend"}],
		"members":[
			{"name":"coordinator","role":"coordinator","status":"waiting"},
			{"name":"alpha","role":"worker","status":"waiting"}
		],
		"messages":[
			{"seq":4,"agent":"alpha","text":"Main post text","time":"21:53","channel":"main"},
			{"seq":5,"agent":"coordinator","text":"Backend channel post","time":"21:54","channel":"backend"}
		]}`)
	f.see(t, "全部频道", "#backend", "Main post text", "Backend channel post")
	f.click(t, "#backend")
	f.see(t, "Backend channel post")
	f.notSee(t, "Main post text")
}

// 点 #序号 定位时拉取更早帖子出错：提示写成「定位失败」，不占用「加载更早消息失败」那条；切筛选后提示消失。
func TestSwarmLocateSeqFailureShowsLocateError(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "查看协同工作板")
	f.pushSwarm(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":4,"boardEpoch":1,"omitted":2,"total":4,"lastPostTime":"21:53",
		"members":[{"name":"alpha","role":"worker","status":"working"},{"name":"beta","role":"worker","status":"waiting"}],
		"messages":[
			{"seq":3,"agent":"alpha","text":"@coordinator [done] alpha-ok","time":"21:53","mentions":["coordinator"]},
			{"seq":4,"agent":"beta","text":"@coordinator [done] beta-ok (ref #1)","time":"21:53","mentions":["coordinator"],"seqRefs":[1]}
		]}`)
	f.click(t, "消息板 (4)")

	// 应答不是对象，中枢解码出错，LocateSwarmSeq 返回错误。
	f.answers["conv.swarm_earlier"] = `"not an object"`
	f.click(t, "跳转到 #1")
	f.see(t, "定位 #1 失败：")
	f.notSee(t, "加载更早消息失败")
	v := f.app.pane.pages.stack[0].swarm
	if v.earlierError != "" || v.pendingScrollSeq != 0 {
		t.Fatalf("定位失败不应写加载更早的错误或留下待滚动目标：earlierError=%q pendingScrollSeq=%d", v.earlierError, v.pendingScrollSeq)
	}

	f.click(t, "alpha")
	f.notSee(t, "定位 #1 失败：")
}

// 待滚动的目标序号不在当前列表里时会一直挂着；用户切筛选或重新开启跟随最新后应清掉，免得之后的推送把列表拽过去。
func TestSwarmPendingScrollClearedByFilterAndFollow(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "查看协同工作板")
	f.pushSwarm(sampleSwarmPushJSON)
	f.click(t, "消息板 (4)")
	v := f.app.pane.pages.stack[0].swarm

	v.pendingScrollSeq = 99
	f.tt.Frame()
	if v.pendingScrollSeq != 99 {
		t.Fatalf("目标不在列表里时应保留待滚动序号，实际 %d", v.pendingScrollSeq)
	}
	f.click(t, "alpha")
	if v.pendingScrollSeq != 0 {
		t.Fatalf("切成员筛选后应清掉待滚动序号，实际 %d", v.pendingScrollSeq)
	}

	v.setFollowLatest(false)
	v.pendingScrollSeq = 99
	f.tt.Frame()
	f.clickRole(t, ui.RoleSwitch, "跟随最新")
	if !v.followLatest || v.pendingScrollSeq != 0 {
		t.Fatalf("重新开启跟随最新后应清掉待滚动序号：followLatest=%v pendingScrollSeq=%d", v.followLatest, v.pendingScrollSeq)
	}
}

// 覆盖：多机远端不支持提示、读盘失败提示（保留上一份数据不清空）。
func TestSwarmRemoteUnsupportedAndReadError(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"swarm":{"title":"Cloud Swarm","remoteUnsupported":true,"backend":"cloud-vm","members":[]}`)
	f.click(t, "查看协同工作板")
	f.pushSwarm(`{"type":"conv.swarm","conv":"w1","full":true,"title":"Cloud Swarm","backend":"cloud-vm","remoteUnsupported":true,"members":[],"messages":[]}`)
	f.see(t, "Cloud Swarm", "这个协同工作板的成员在远端环境 cloud-vm 上，Zeta 暂时只能查看本机的协同工作板")

	// 读盘失败（stale=true）：显示错误提示同时保留成员数据。
	f.pushSwarm(`{"type":"conv.swarm","conv":"w1","full":true,"title":"Sample Swarm","backend":"local",
		"readError":"invalid json","stale":true,"members":[{"name":"alpha","role":"worker","status":"waiting","steps":4,"posts":1}],"messages":[]}`)
	f.see(t, "读取最新落盘失败，当前显示上次快照：invalid json", "alpha")
}

// 覆盖：手动点击「加载更早消息」、上滚取消跟随最新并出现「回到最新」、点「回到最新」恢复跟随。
func TestSwarmLoadEarlierAndFollowLatest(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "查看协同工作板")

	var msgs []string
	for seq := 6; seq <= 30; seq++ {
		msgs = append(msgs, `{"seq":`+strconv.Itoa(seq)+`,"agent":"alpha","text":"Message line `+strconv.Itoa(seq)+` with some extra body content to ensure scrolling.","time":"21:53"}`)
	}
	f.pushSwarm(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":30,"boardEpoch":1,"omitted":5,"total":30,"lastPostTime":"21:53",
		"members":[{"name":"alpha","role":"worker","status":"working"}],
		"messages":[` + strings.Join(msgs, ",") + `]}`)
	f.click(t, "消息板 (30)")
	f.tt.Advance(2 * time.Second)
	f.tt.Frame()

	v := f.app.pane.pages.stack[0].swarm
	if !v.followLatest {
		t.Fatalf("初始应开启跟随最新")
	}
	f.see(t, "Message line 30")

	// 手动上滚离开底部：应自动取消跟随最新并出现「回到最新」，同时滚到顶可以看到「加载更早消息」。
	for range 30 {
		f.tt.Scroll(800, 400, 0, -400)
	}
	f.tt.Frame()
	if v.followLatest {
		t.Fatalf("手动上滚后应自动取消跟随最新")
	}
	f.see(t, "回到最新", "加载更早消息（已省略 5 条）")

	// 点击「加载更早消息」触发 conv.swarm_earlier。
	f.answers["conv.swarm_earlier"] = `{"messages":[{"seq":1,"agent":"coordinator","text":"Oldest message 1","time":"21:40"}],"omitted":0,"total":30,"boardEpoch":1}`
	f.click(t, "加载更早消息（已省略 5 条）")
	if got := f.sent("conv.swarm_earlier"); len(got) != 1 || !strings.Contains(got[0], `"beforeSeq":6`) {
		t.Fatalf("点加载更早：%v", got)
	}
	f.see(t, "Oldest message 1")

	// 点击「回到最新」恢复跟随并滚回底部。
	f.click(t, "回到最新")
	f.tt.Advance(2 * time.Second)
	f.tt.Frame()
	if !v.followLatest {
		t.Fatalf("点回到最新后应重新开启跟随最新")
	}
	f.see(t, "Message line 30")
}

func TestTokenizeSwarmText(t *testing.T) {
	tokens := tokenizeSwarmText("Hello @alpha and @#backend and @all, see #12 and user@example.com and #99.", []int{12})
	var kinds []swarmTokenKind
	var texts []string
	for _, tok := range tokens {
		kinds = append(kinds, tok.kind)
		texts = append(texts, tok.text)
	}
	wantTexts := []string{"Hello ", "@alpha", " and ", "@#backend", " and ", "@all", ", see ", "#12", " and user@example.com and #99."}
	if len(texts) != len(wantTexts) {
		t.Fatalf("tokens=%q, want=%q", texts, wantTexts)
	}
	for i := range wantTexts {
		if texts[i] != wantTexts[i] {
			t.Fatalf("token[%d]=%q, want=%q", i, texts[i], wantTexts[i])
		}
	}
	if kinds[1] != swarmTokMention || kinds[3] != swarmTokMention || kinds[5] != swarmTokMention || kinds[7] != swarmTokSeqRef {
		t.Fatalf("kinds=%v", kinds)
	}
}

// 连续点击不同 #序号 定位，或中途切换筛选/开启跟随最新时，晚到的旧定位回调应被序号保护忽略。
func TestLocateSwarmSeqIgnoresStaleCallback(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,` + sampleSwarmStateJSON)
	f.click(t, "查看协同工作板")
	f.pushSwarm(`{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":20,"boardEpoch":1,"omitted":0,"total":20,"lastPostTime":"21:53",
		"members":[{"name":"alpha","role":"worker","status":"working"}],
		"messages":[
			{"seq":5,"agent":"alpha","text":"Message 5","time":"21:50"},
			{"seq":10,"agent":"alpha","text":"Message 10","time":"21:51"},
			{"seq":20,"agent":"alpha","text":"See #5 and #10","time":"21:53","seqRefs":[5,10]}
		]}`)
	f.click(t, "消息板 (20)")
	v := f.app.pane.pages.stack[0].swarm

	// 发起一次定位后，在回调回到主线程前又发起新定位：先发起的旧回调应因序号过期被忽略。
	f.app.locateSwarmSeq(f.app.pane, v, 5)
	if v.highlightSeq != 5 {
		t.Fatalf("定位 #5 后 highlightSeq = %d，期望 5", v.highlightSeq)
	}
	req5 := v.locateReq
	f.app.locateSwarmSeq(f.app.pane, v, 10)
	if v.locateReq <= req5 || v.highlightSeq != 10 {
		t.Fatalf("定位 #10 后 locateReq=%d (旧 %d) highlightSeq=%d", v.locateReq, req5, v.highlightSeq)
	}

	// 切换筛选或开启跟随最新都会递增 locateReq，使在途定位回调失效。
	before := v.locateReq
	v.setFilter("alpha", "")
	if v.locateReq == before {
		t.Fatal("setFilter 未递增 locateReq")
	}
	before = v.locateReq
	v.setFollowLatest(true)
	if v.locateReq == before {
		t.Fatal("setFollowLatest(true) 未递增 locateReq")
	}
}

// TestSwarmBoardPreviews 在设了 ZETA_PREVIEW_DIR 时渲染新看板（总览与成员、消息板）的浅色与深色 PNG 预览图。
func TestSwarmBoardPreviews(t *testing.T) {
	dir := uitest.PreviewDir()
	looks := uitest.PreviewLooks(dir, uitest.Look{Lang: "zh-Hans", Dark: false}, uitest.Look{Lang: "zh-Hans", Dark: true})
	pushPreview := `{"type":"conv.swarm","conv":"w1","full":true,"id":"sw-1","title":"Sample Swarm","backend":"local",
		"head":16,"boardEpoch":1,"workingCount":1,"alertCount":1,"omitted":12,"total":16,"lastPostTime":"21:53",
		"plan":{
			"goal":{"title":"Run Sample Swarm verification test","line":"Dispatch alpha and beta commands, confirm board posts, and clean up."},
			"tasks":{"alpha":"Run echo alpha-ok and report to coordinator","beta":"Run echo beta-ok, reference #1, and report"},
			"threads":[{"id":"t1","title":"Minimal echo verification","tasks":["alpha","beta"]}]
		},
		"alerts":[{"id":"a-beta","kind":"error","member":"beta","conversationId":"conv_beta","detail":"已停留 68 秒"}],
		"members":[
			{"name":"alpha","role":"worker","model":"Gemini 4 Neon (High)","status":"working","conversationId":"conv_alpha","steps":8,"activity":"正在运行命令：echo alpha-ok","posts":1,"unread":0},
			{"name":"coordinator","role":"coordinator","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_coord","steps":20,"posts":2,"unread":0},
			{"name":"beta","role":"worker","model":"Gemini 4 Neon (High)","status":"waiting","conversationId":"conv_beta","steps":6,"posts":1,"unread":1,"failure":{"kind":"error","text":"failed"}},
			{"name":"gamma","role":"worker","model":"Gemini 4 Neon (High)","status":"killed","conversationId":"conv_gamma","steps":3,"posts":0,"unread":0}
		],
		"messages":[
			{"seq":13,"agent":"coordinator","text":"@alpha Run echo alpha-ok using run_command. Then use post_message on the main channel to report with @coordinator [done] alpha-ok, and end your turn.","time":"21:53","kind":"brief","mentions":["alpha"]},
			{"seq":14,"agent":"coordinator","text":"@beta Run echo beta-ok using run_command. Report output, reference #13, and mention @coordinator.","time":"21:53","kind":"brief","mentions":["beta"],"seqRefs":[13]},
			{"seq":15,"agent":"alpha","text":"@coordinator [done] alpha-ok","time":"21:53","mentions":["coordinator"]},
			{"seq":16,"agent":"beta","text":"@coordinator [done] beta-ok (ref #13)","time":"21:53","mentions":["coordinator"],"seqRefs":[13]}
		]}`

	for _, scene := range []struct {
		name     string
		messages bool
	}{
		{"swarm-overview", false},
		{"swarm-messages", true},
	} {
		for _, look := range looks {
			i18n.SetLocaleFunc(nil)
			f := newChatFixture(t)
			f.newChat(t)
			f.push(`"process":true,` + sampleSwarmStateJSON)
			f.click(t, "查看协同工作板")
			f.pushSwarm(pushPreview)
			if scene.messages {
				f.click(t, "消息板 (16)")
			}
			look.Speak(t, f.tt)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(look.Dark)
			f.tt.Advance(2 * time.Second)
			f.tt.Frame()
			uitest.SavePreview(t, dir, scene.name+"-"+look.Suffix()+".png", func() image.Image { return uitest.WithCaptionButtons(f.tt.Image(), look.Dark) })
		}
	}
}
