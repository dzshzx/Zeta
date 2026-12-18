package chatpage

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func (f *chatFixture) agentList(t *testing.T) {
	t.Helper()
	if !f.shows("查看所有子代理") {
		f.click(t, "显示摘要")
	}
	f.click(t, "查看所有子代理")
}

func TestAgentPanelOpensInPlaceAndKeepsSelectionWhileResizing(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(agentItems)
	f.push(`"process":true,"busy":true,"agent_tree":{"totalNodes":3,"activeCount":1,"roots":[
		{"id":"toolu_a1","role":"核对读配置的位置","status":"running","activity":"正在读 config.go","startedAt":` + ms(now.Add(-65*time.Second)) + `},
		{"id":"waiting","role":"核对调用","status":"waiting"},
		{"id":"old","role":"旧步骤","status":"stopped","endedAt":` + ms(now.Add(-2*time.Minute)) + `}
	]},"tasks":[{"id":"a1","kind":"agent","tool_use_id":"toolu_a1","description":"已在树中","state":"running"}]`)
	f.see(t, "2 个后台代理")
	f.agentList(t)
	f.see(t, "进行中 · 2", "1 个等待中", "核对读配置的位置", "1 分 05 秒", "已结束 · 1", "已停止 · 2 分钟前")
	f.notSee(t, "已在树中")
	f.click(t, "正在读 config.go")
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"tool_use_id":"toolu_a1"`) {
		t.Fatalf("打开侧栏详情：%v", got)
	}
	f.link().Push(uitest.ToolLooks(agentLog))
	f.tt.Frame()
	f.see(t, "消息", "返回", "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	f.notSee(t, "进行中 · 2")
	answer, ok := f.tt.Find("找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	input, ok2 := f.tt.Find("消息")
	if !ok || !ok2 || answer.X < input.X+input.W || answer.X+answer.W > uitest.WindowWidth {
		t.Fatalf("详情未在输入栏右侧：%v, %v", input, answer)
	}
	v := f.app.pane.ws.current().top().agent
	f.click(t, "隐藏工作区")
	f.notSee(t, "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	f.click(t, "打开工作区")
	f.see(t, "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	f.tt.Resize(800, 800)
	f.tt.Resize(1280, 800)
	f.see(t, "返回", "消息", "核对读配置的位置", "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	if f.app.pane.ws.current().top().agent != v {
		t.Fatal("自动收放应保留选中的代理")
	}
	if got := f.sent("conv.subagent"); len(got) != 4 || !strings.Contains(got[0], `"watch":false`) || !strings.Contains(got[1], `"watch":true`) || !strings.Contains(got[2], `"watch":false`) || !strings.Contains(got[3], `"watch":true`) {
		t.Fatalf("手动和自动收起时各退订一次、恢复时重新订阅：%v", got)
	}
	f.click(t, "返回")
	f.see(t, "进行中 · 2", "旧步骤")
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"watch":false`) {
		t.Fatalf("返回退订：%v", got)
	}
	f.click(t, "2 个后台代理")
	f.click(t, "核对读配置的位置")
	f.see(t, "返回", "消息")
	if f.app.pane.ws.current().kind != wsAgent || len(f.app.pane.ws.tabs) != 2 {
		t.Fatal("快捷行应独立打开，原名单标签保留")
	}
	f.click(t, "核对调用")
	f.see(t, "返回", "消息")
	if len(f.app.pane.ws.tabs) != 3 {
		t.Fatal("切换代理不应替换其他代理的独立标签")
	}
	f.click(t, "隐藏工作区")
	f.notSee(t, "返回")
	if got := f.sent("conv.subagent"); len(got) != 4 || !strings.Contains(got[1], `"watch":false`) || !strings.Contains(got[3], `"watch":false`) {
		t.Fatalf("隐藏工作区应退订：%v", got)
	}
}

func TestAgentPanelShowsMoreAndCollapses(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	push := func(n int, active bool) {
		var roots []string
		state := "completed"
		if active {
			state = "running"
		}
		for i := n; i > 0; i-- {
			roots = append(roots, fmt.Sprintf(`{"id":"r%d","role":"代理行 %d","status":"%s"}`, i, i, state))
		}
		f.push(fmt.Sprintf(`"process":true,"agent_tree":{"totalNodes":%d,"roots":[%s]}`, n, strings.Join(roots, ",")))
	}
	push(6, true)
	f.agentList(t)
	f.see(t, "进行中 · 6", "代理行 4", "显示更多")
	f.notSee(t, "代理行 5")
	f.click(t, "显示更多")
	f.see(t, "代理行 6")
	f.click(t, "收起")
	f.notSee(t, "代理行 5")
	f.tt.Resize(1280, 1600)
	push(21, false)
	f.see(t, "进行中 · 0", "已结束 · 21", "代理行 10")
	f.notSee(t, "代理行 11")
	f.click(t, "显示更多")
	f.see(t, "代理行 20")
	f.see(t, "代理行 21")
	f.click(t, "收起")
	f.notSee(t, "代理行 11")
}

func TestAgentDockOpensNarrowPage(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Resize(840, 800)
	f.push(`"process":true,"tasks":[{"id":"a1","type":"local_agent","kind":"agent","description":"运行预检","tool_use_id":"task-start","state":"running"}]`)
	f.notSee(t, "运行预检", "进行中 · 1")
	f.click(t, "1 个后台代理")
	f.click(t, "运行预检")
	f.see(t, "返回", "正在读取")
	f.tt.Key(ui.Cmd, ui.KeyW)
	f.tt.Frame()
	f.see(t, "消息", "运行预检")
}

func TestWorkspacePlanUpdatesInPlace(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsPlan) })
	f.see(t, "暂无计划")
	f.push(todoList)
	f.see(t, "2/3", "正在修表单校验", "跑测试")
	f.push(`"todos":[]`)
	f.see(t, "暂无计划")
	f.notSee(t, "正在修表单校验")
}

func TestWorkspaceStopAllConfirmsOnlyAgents(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.answers["conv.subagent_control"] = `{}`
	const fields = `"process":true,"agent_control":"task","tasks":[{"id":"a1","kind":"agent","state":"running","description":"执行一"},{"id":"a2","kind":"agent","state":"running","description":"执行二"},{"id":"sh","kind":"command","state":"running","description":"后台命令"}]`
	f.push(fields)
	f.click(t, "全部停止")
	f.see(t, "停止当前对话的子代理？")
	f.click(t, "取消")
	if got := f.sent("conv.subagent_control"); len(got) != 0 {
		t.Fatalf("取消后不应停止：%v", got)
	}
	f.click(t, "全部停止")
	f.push(strings.Replace(fields, `"tasks":[`, `"tasks":[{"id":"a3","kind":"agent","state":"running","description":"新到"},`, 1))
	f.clickButton(t, "停止", 0)
	got := f.sent("conv.subagent_control")
	for _, id := range []string{"a1", "a2"} {
		if len(got) != 2 || !strings.Contains(strings.Join(got, " "), `"subagent_id":"`+id+`"`) {
			t.Fatalf("只停止确认时列出的子代理：%v", got)
		}
	}
}

func TestAgentMentionOpensInteractiveThread(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.answers["conv.subagent_control"] = `{"can_send":true,"can_stop":true,"model":"gpt-6"}`
	f.push(`"process":true,"agent_control":"thread","agent_tree":{"roots":[{"id":"child","role":"审查","status":"running","startedAt":100}]}`)
	f.click(t, "消息")
	f.tt.Type("@审")
	f.tt.Frame()
	f.see(t, "审查")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	f.see(t, "给子代理发消息")
	f.tt.Type("再看下重试")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	events := strings.Join(f.sent("conv.subagent_control"), " ")
	if !strings.Contains(events, `"operation":"send"`) || !strings.Contains(events, `"text":"再看下重试"`) || !strings.Contains(events, `"subagent_id":"child"`) || f.app.pane.draft != "" {
		t.Fatalf("指定子代理输入错投：%s 草稿=%q", events, f.app.pane.draft)
	}
}

func TestWorkspaceAgentFromNewTab(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"agent_tree":{"roots":[{"id":"child","role":"验证回放","status":"running"}]}`)
	f.tt.Key(ui.Cmd, ui.KeyT)
	f.tt.Frame()
	f.clickMenuItem(t, "子代理")
	f.see(t, "进行中 · 1")
	f.push(`"agent_tree":{"roots":[]}`)
	f.see(t, "暂无活跃的子代理", "进行中 · 0")
	f.push(`"process":true,"agent_tree":{"roots":[{"id":"child","role":"验证回放","status":"running"}]}`)
	f.click(t, "验证回放")
	f.see(t, "返回", "正在读取")
	f.click(t, "返回")
	f.see(t, "进行中 · 1")
}

func TestWorkspaceReadOnlyAgentStopsWithoutSending(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.answers["conv.subagent_control"] = `{"can_send":false,"can_stop":true}`
	f.push(`"process":true,"agent_control":"thread","agent_tree":{"roots":[{"id":"a1","role":"状态只读","status":"running"}]}`)
	f.agentList(t)
	f.click(t, "状态只读")
	f.tt.Frame()
	f.notSee(t, "给子代理发消息")
	f.click(t, "停止这个任务")
	f.clickButton(t, "停止", 0)
	got := f.sent("conv.subagent_control")
	if len(got) != 2 || !strings.Contains(got[1], `"operation":"stop"`) || !strings.Contains(got[1], `"subagent_id":"a1"`) {
		t.Fatalf("停止只读代理：%v", got)
	}
}

func TestAgentDockCurrentTurnAndOlderWork(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"busy":true,"turn_started_at":3500,"agent_tree":{"roots":[
		{"id":"work-prior","role":"上轮核查","status":"running","startedAt":1000},
		{"id":"work-now","role":"本轮实现","status":"running","startedAt":3800},
		{"id":"done","role":"本轮检查","status":"completed","startedAt":3000,"endedAt":3550}
	]}`)
	f.click(t, "2 个后台代理")
	f.see(t, "本轮实现", "本轮检查")
	f.notSee(t, "上轮核查", "全部停止")
	f.click(t, "查看所有子代理")
	f.see(t, "上轮核查")
}

func TestAgentPanelOmitsGenericRunningAndEndedStatuses(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	// 进行中无 activity 不回退为「运行中」；已结束的 completed（无 endedAt）与非终态退出不输出「已完成」「已结束」。
	f.push(`"process":false,"busy":false,"agent_tree":{"roots":[` +
		`{"id":"done-notime","role":"完成无时间","status":"completed"},` +
		`{"id":"nonterm","role":"异常断线","status":"running"},` +
		`{"id":"stopped","role":"人工停下","status":"stopped"}` +
		`]}`)
	f.agentList(t)
	f.see(t, "完成无时间", "异常断线", "人工停下", "已停止")
	for _, dup := range []string{"已完成", "已结束", "运行中"} {
		if slices.Contains(f.tt.Texts(), dup) {
			t.Fatalf("已结束组不应渲染泛化状态 %q：%q", dup, f.tt.Texts())
		}
	}

	f.push(`"process":true,"busy":true,"agent_tree":{"roots":[` +
		`{"id":"live-empty","role":"空白运行","status":"running"}` +
		`]}`)
	f.see(t, "空白运行")
	if slices.Contains(f.tt.Texts(), "运行中") {
		t.Fatalf("进行中缺省 preview 不应回退成「运行中」：%q", f.tt.Texts())
	}
}
