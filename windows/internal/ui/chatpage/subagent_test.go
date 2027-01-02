package chatpage

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

const agentItems = `[{"kind":"user","id":"u1","text":"看看哪些地方直接读配置文件"},
{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"toolu_a1","name":"invoke_subagent","subagent":true,"status":"success",
 "input":{"description":"查找读配置的地方","subagent_type":"Explore","prompt":"找出所有直接读 config 文件的地方，列出文件和行号"},"result":"一共三处"}]},
{"kind":"answer","id":"a1","text":"一共三处。"}]`

const agentLog = `{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"at":0,"remove":0,"items":[
 {"kind":"work","id":"s1","steps":[{"kind":"tool","id":"g1","name":"Grep","status":"success","input":{"pattern":"config\\.Load"},"result":"config.go:12\nmain.go:30"},
  {"kind":"tool","id":"toolu_n1","name":"invoke_subagent","subagent":true,"status":"running","input":{"description":"细看 server.go","prompt":"读 server.go"}}]},
 {"kind":"answer","id":"s2","text":"找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。"}],
 "meta":{"agent_id":"ag1","agent_type":"Explore","description":"查找读配置的地方","model":"claude-haiku-4-5","finished":false,"stopped":false,"background":false},
 "prompt":"找出所有直接读 config 文件的地方，列出文件和行号","tool_uses":2,"running":true,"loaded":true,"missing":false,"file":"/home/box/.gemini/antigravity-cli/conversations/a.pb","skipped":0,"state":"running"}`

func TestSubagentPageFromTheChat(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(agentItems)
	f.click(t, "子代理：查找读配置的地方")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"toolu_a1","watch":true}` {
		t.Fatalf("看：%v", got)
	}
	f.see(t, "子代理", "正在读取")
	f.notSee(t, "交给它的指令")
	if f.shows("查找读配置的地方") {
		t.Fatal("还没读到记录时不应提前显示子代理名称")
	}
	// 记录还没读到：核心先用发起它的 Agent 调用的参数填上说明、类型、指令
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"items":[],
		"meta":{"agent_id":"","agent_type":"Explore","description":"查找读配置的地方","model":"","finished":false,"stopped":false,"background":null},
		"prompt":"找出所有直接读 config 文件的地方，列出文件和行号","tool_uses":0,"running":false,"loaded":false,"missing":false,"file":"","skipped":0,"state":"loading"}`)
	f.tt.Frame()
	f.see(t, "查找读配置的地方", "正在读取", "Explore", "找出所有直接读 config 文件的地方，列出文件和行号")
	f.notSee(t, "交给它的指令")
	f.link().Push(uitest.ToolLooks(agentLog))
	f.tt.Frame()
	f.see(t, "运行中", "claude-haiku-4-5", "Explore · 工具调用 2 次", "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。", "正在工作")
	f.notSee(t, "正在读取")

	if f.shows("子代理：细看 server.go") {
		t.Fatal("对话默认应收起多步工具组")
	}
	f.click(t, "正在处理第 2 步 · 子代理：细看 server.go")
	f.click(t, "子代理：细看 server.go")
	if got := f.sent("conv.subagent"); len(got) != 2 || got[1] != `{"conv":"w1","tool_use_id":"toolu_n1","watch":true}` {
		t.Fatalf("看里面那个：%v", got)
	}
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_n1","full":true,"items":[],
		"meta":{"agent_id":"","agent_type":"","description":"细看 server.go","model":"","finished":false,"stopped":false,"background":null},
		"prompt":"读 server.go","tool_uses":0,"running":false,"loaded":false,"missing":false,"file":"","skipped":0,"state":"loading"}`)
	f.tt.Frame()
	f.see(t, "细看 server.go", "读 server.go")
	f.click(t, "返回")
	if got := f.sent("conv.subagent"); len(got) != 2 || got[0] != `{"conv":"w1","tool_use_id":"toolu_n1","watch":false}` {
		t.Fatalf("离开里面那个：%v", got)
	}
	f.link().Push(uitest.ToolLooks(agentLog))
	f.tt.Frame()
	f.see(t, "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")

	// 做完了：增量只换状态
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","at":0,"remove":0,"items":[],"meta":null,
		"prompt":"找出所有直接读 config 文件的地方，列出文件和行号","tool_uses":3,"running":false,"loaded":true,"outcome":"completed","file":"x","skipped":4,"state":"completed"}`)
	f.tt.Frame()
	f.see(t, "已完成", "更早的 4 条记录未载入")
	f.notSee(t, "正在工作")
	f.click(t, "返回")
	if got := f.sent("conv.subagent"); len(got) != 1 || got[0] != `{"conv":"w1","tool_use_id":"toolu_a1","watch":false}` {
		t.Fatalf("离开：%v", got)
	}
	f.see(t, "一共三处。")
}

func TestSubagentPageFromATask(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,` + twoTasks)
	tester.Update(f.tt, f.app.pane.openTasks)
	f.click(t, "查找读配置的地方")
	f.see(t, "查找读配置的地方", "Explore", "6 秒", "所属对话", "找出所有直接读 config 文件的地方")
	f.notSee(t, "停止这个任务")
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"tool_use_id":"toolu_a1","watch":true`) {
		t.Fatalf("看：%v", got)
	}
	// 发起它的那一步不在载入的聊天里、记录也还没有：说明和指令取自它的 meta
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"items":[],"meta":null,"prompt":"",
		"tool_uses":0,"running":false,"loaded":true,"missing":true,"file":"","skipped":0,"state":"missing"}`)
	f.tt.Frame()
	f.see(t, "未找到该子代理的记录：可能尚未写入，或对话已被删除")
	f.click(t, "返回")
	f.see(t, "查找读配置的地方", "已结束 · 1", "4 分钟前")
}

// 聊天步骤用工具调用 ID，执行树用子会话 ID。从两个入口打开时，名字和耗时都要对得上树里的同一个根节点。
func TestSubagentHeaderUsesRootNameAndElapsedWithoutTask(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(agentItems)
	tree := `"process":true,"agent_tree":{"totalNodes":1,"roots":[{"id":"ag1","role":"核对配置","label":"Explore","startedAt":` + ms(now.Add(-65*time.Second))
	f.push(tree + `,"status":"running"}]}`)
	f.app.openSubagent(f.app.pane, "toolu_a1")
	log := strings.Replace(agentLog, `"model":"claude-haiku-4-5"`, `"model":"claude-haiku-4-5","effort":"high"`, 1)
	f.link().Push(uitest.ToolLooks(log))
	f.tt.Frame()
	f.see(t, "核对配置", "claude-haiku-4-5 · 高", "1 分 05 秒")
	f.notSee(t, "停止这个任务", "所属对话")
	name, ok := f.tt.Find("核对配置")
	model, found := f.tt.Find("claude-haiku-4-5 · 高")
	if !ok || !found || name.Y >= 3*widget.TitleBarHeight || model.Y >= 3*widget.TitleBarHeight || name.X+name.W > model.X {
		t.Fatalf("标题和模型应在顶栏并排显示：%v %v", name, model)
	}
	f.app.now = func() time.Time { return now.Add(time.Minute) }
	f.push(tree + `,"status":"completed","endedAt":` + ms(now.Add(-10*time.Second)) + `}]}`)
	f.link().Push(uitest.ToolLooks(strings.Replace(log, `"state":"running"`, `"state":"completed"`, 1)))
	f.tt.Frame()
	f.see(t, "已完成", "55 秒")
	f.notSee(t, "2 分 05 秒", "正在工作")
}

func TestSubagentPageStopsATask(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,"process":true,"agent_control":"task","tasks":[
{"id":"a1","type":"local_agent","kind":"agent","description":"查找读配置的地方","command":"找出所有直接读 config 文件的地方","agent_type":"Explore",
 "tool_use_id":"toolu_a1","started_at":` + ms(now.Add(-65*time.Second)) + `,"state":"running","running":true,"readable":false}]`)
	tester.Update(f.tt, f.app.pane.openTasks)
	f.click(t, "查找读配置的地方")
	f.see(t, "1 分 05 秒", "停止这个任务")
	f.click(t, "停止这个任务")
	f.see(t, "停止这个任务？")
	f.clickButton(t, "停止", 0)
	if got := f.sent("conv.stop_task"); len(got) != 1 || got[0] != `{"conv":"w1","task":"a1"}` {
		t.Fatalf("停止：%v", got)
	}
}

func TestSubagentPageHidesStopWithoutAgentControl(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,"process":true,"agent_control":"","tasks":[
{"id":"a1","type":"local_agent","kind":"agent","description":"只读排查子代理","command":"排查子代理","agent_type":"Explore",
 "tool_use_id":"toolu_a1","started_at":` + ms(now.Add(-65*time.Second)) + `,"state":"running","running":true,"readable":false}]`)
	f.notSee(t, "全部停止")
	tester.Update(f.tt, f.app.pane.openTasks)
	f.click(t, "只读排查子代理")
	f.see(t, "1 分 05 秒")
	f.notSee(t, "停止这个任务")
}

func TestSubagentPageSplicesPushes(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(agentItems)
	f.app.openSubagent(f.app.pane, "toolu_a1")
	f.link().Push(uitest.ToolLooks(agentLog))
	f.tt.Frame()
	v := f.app.pane.ws.current().top().agent
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","at":2,"remove":0,"items":[{"kind":"answer","id":"s3","text":"再看 server.go。"}],
		"meta":null,"prompt":"","tool_uses":2,"running":true,"loaded":true,"file":"x","skipped":0,"state":"running"}`)
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","at":3,"remove":0,"items":[{"kind":"answer","id":"s4","text":"看完了。"}],
		"meta":null,"prompt":"","tool_uses":2,"running":true,"loaded":true,"file":"x","skipped":0,"state":"running"}`)
	f.tt.Frame()
	f.see(t, "再看 server.go。", "看完了。")
	s, _ := f.app.pane.src.Conv.Subagent("toolu_a1")
	if !reflect.DeepEqual(v.list.Items(), s.Items) || len(s.Items) != 4 || v.rev != s.Rev {
		t.Fatalf("列表 %+v（第 %d 版），协议层 %+v（第 %d 版）", v.list.Items(), v.rev, s.Items, s.Rev)
	}
}

func TestSubagentPromptExpands(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Resize(1280, 720)
	long := strings.Repeat("一行很长的指令。", 120)
	f.pushItems(agentItems)
	f.app.openSubagent(f.app.pane, "toolu_a1")
	f.link().Push(uitest.ToolLooks(strings.Replace(longAgentLog(5), "找出所有直接读 config 文件的地方，列出文件和行号", long, 1)))
	f.tt.Frame()
	scrollToTop(f)
	f.click(t, "展开指令")
	text, ok := f.tt.Find(long)
	if !ok {
		t.Fatal("展开后没有指令正文")
	}
	var viewport ui.Rect
	for _, area := range f.itemsByRole(ui.RoleList) {
		if area.Bounds.Contains(ui.Point{X: text.X + 1, Y: text.Y + 1}) {
			viewport = area.Bounds
		}
	}
	if viewport.Empty() || viewport.X+viewport.W-text.X-text.W < widget.ScrollbarGutter-0.5 {
		t.Fatalf("指令正文 %v 没给滚动条留白，滚动区 %v", text, viewport)
	}
	for _, area := range f.itemsByRole(ui.RoleScroll) {
		if area.Bounds.Contains(ui.Point{X: text.X + 1, Y: text.Y + 1}) {
			t.Fatalf("展开指令后多出内层滚动区 %v", area.Bounds)
		}
	}
	f.tt.Scroll(viewport.Center(), 0, text.Y+text.H-viewport.Y-viewport.H+80)
	if last, ok := f.tt.Find(long); !ok || last.Y >= text.Y || last.Y+last.H > viewport.Y+viewport.H+1 {
		t.Fatalf("无法滚到指令末尾：正文 %v，滚动区 %v", last, viewport)
	}
	f.click(t, "收起")
	f.see(t, "展开指令")
}

func TestSubagentPromptBeforeFirstStep(t *testing.T) {
	f := newChatFixture(t)
	long := strings.Repeat("依次检查各模块的配置读取方式。", 50)
	log := func(n int) string {
		return strings.Replace(longAgentLog(n), "找出所有直接读 config 文件的地方，列出文件和行号", long, 1)
	}
	f.openSubagentWith(t, log(0))
	f.click(t, "展开指令")
	body, ok := f.tt.Find(long)
	if !ok || body.Empty() {
		t.Fatal("首条记录到达前未展开指令")
	}
	f.tt.Scroll(ui.Point{X: body.X + 10, Y: body.Y + 10}, 0, body.H)
	f.click(t, "收起")
	if status, ok := f.tt.Find("正在工作"); !ok || status.W < status.H {
		t.Fatalf("等待状态没有正常排版 %v", status)
	}
	f.link().Push(uitest.ToolLooks(log(1)))
	f.tt.Frame()
	f.see(t, "展开指令", "第 1 个包看完了：读配置都经 config.Load。")
}

func TestSubagentRewatchErrorKeepsTranscript(t *testing.T) {
	f := newChatFixture(t)
	f.openSubagentWith(t, agentLog)
	f.click(t, "隐藏工作区")
	f.devices.FailMethod("conv.subagent", errors.New("订阅超时"))
	f.click(t, "打开工作区")
	f.tt.Frame()
	f.see(t, "找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。", "无法读取进度：订阅超时")
	f.notSee(t, "正在读取")
	f.devices.FailMethod("conv.subagent", nil)
	f.link().Push(uitest.ToolLooks(longAgentLog(1)))
	f.tt.Frame()
	f.see(t, "第 1 个包看完了：读配置都经 config.Load。", "运行中")
	f.notSee(t, "无法读取进度：订阅超时", "读取失败")
}

func TestFirstSubagentStepKeepsPromptReading(t *testing.T) {
	f := newChatFixture(t)
	long := strings.Repeat("逐一核对每个包，标明对应的文件。", 60)
	log := func(n int) string {
		return strings.Replace(longAgentLog(n), "找出所有直接读 config 文件的地方，列出文件和行号", long, 1)
	}
	f.openSubagentWith(t, log(0))
	f.click(t, "展开指令")
	r, ok := f.tt.Find(long)
	if !ok || r.Y < 0 {
		t.Fatalf("展开后没有停在指令开头 %v", r)
	}
	start := ui.Point{X: r.X + 8, Y: r.Y + 100}
	f.tt.Scroll(start, 0, 240)
	f.tt.Frame()
	before, _ := f.tt.Find(long)
	if before.Y >= r.Y {
		t.Fatal("没有滚到指令中段")
	}
	end := ui.Point{X: start.X + 86, Y: start.Y}
	f.tt.Press(start, 0)
	f.tt.MoveTo(end)
	f.tt.Release(end)
	f.tt.Key(ui.Cmd, ui.KeyC)
	selected := f.tt.Clipboard()
	if selected == "" {
		t.Fatal("没能选中指令")
	}
	f.tt.SetClipboard("")
	f.link().Push(uitest.ToolLooks(log(5)))
	f.tt.Frame()
	f.tt.Frame()
	after, ok := f.tt.Find(long)
	if !ok || absDiff(before.Y, after.Y) > 1 {
		t.Errorf("首条记录到达时指令位置跳动 %v → %v", before, after)
	}
	f.tt.Key(ui.Cmd, ui.KeyC)
	if got := f.tt.Clipboard(); got != selected {
		t.Errorf("首条记录到达时选区从 %q 变成了 %q", selected, got)
	}
	f.tt.Scroll(start, 0, before.H+2000)
	f.tt.Frame()
	f.see(t, "第 5 个包看完了：读配置都经 config.Load。")
}

func TestSubagentStatusPreservesPromptSelection(t *testing.T) {
	f := newChatFixture(t)
	log := longAgentLog(0)
	f.openSubagentWith(t, log)
	r, ok := f.tt.Find("找出所有直接读 config 文件的地方，列出文件和行号")
	if !ok || r.Empty() {
		t.Fatal("没有可选的指令正文")
	}
	start := ui.Point{X: r.X + 1, Y: r.Y + 10}
	end := ui.Point{X: start.X + 48, Y: start.Y}
	f.tt.Press(start, 0)
	f.tt.MoveTo(end)
	f.tt.Release(end)
	f.tt.Key(ui.Cmd, ui.KeyC)
	selected := f.tt.Clipboard()
	if !strings.HasPrefix(selected, "找出") {
		t.Fatalf("没有选中指令开头 %q", selected)
	}
	f.tt.SetClipboard("")
	done := strings.NewReplacer(`"state":"running"`, `"state":"completed"`, `"running":true`, `"running":false`).Replace(log)
	f.link().Push(uitest.ToolLooks(done))
	f.tt.Frame()
	f.see(t, "已完成", "暂无步骤")
	f.tt.Key(ui.Cmd, ui.KeyC)
	if got := f.tt.Clipboard(); got != selected {
		t.Fatalf("状态变化后指令选区从 %q 变成了 %q", selected, got)
	}
}

func TestSubagentStateText(t *testing.T) {
	for _, c := range []struct {
		state, want, empty string
		tone               widget.StatusTone
	}{
		{"", "正在读取", "", widget.StatusDisabled},
		{"loading", "正在读取", "", widget.StatusDisabled},
		{"read_failed", "读取失败", "读不了", widget.StatusError},
		{"missing", "暂无记录", "未找到该子代理的记录：可能尚未写入，或对话已被删除", widget.StatusDisabled},
		{"running", "运行中", "暂无步骤", widget.StatusRunning},
		{"waiting", "等待中", "暂无步骤", widget.StatusNeutral},
		{"completed", "已完成", "暂无步骤", widget.StatusNeutral},
		{"failed", "失败", "暂无步骤", widget.StatusError},
		{"stopped", "已停止", "暂无步骤", widget.StatusDisabled},
		{"killed", "已终止", "暂无步骤", widget.StatusDisabled},
		{"unfinished", "未完成", "暂无步骤", widget.StatusDisabled},
		{"paused", "未完成", "暂无步骤", widget.StatusDisabled}, // 认不出的值（核心以后加的）
	} {
		// 别的字段故意和 state 对不上：只看 state
		s := chat.Subagent{State: c.state, Failure: "读不了", Running: c.state != "running", Loaded: c.state == "loading", Outcome: "completed"}
		if got, tone := subagentState(s); got != c.want || tone != c.tone {
			t.Errorf("subagentState(%q) = %q %d，应为 %q %d", c.state, got, tone, c.want, c.tone)
		}
		if got := noStepsText(s); got != c.empty {
			t.Errorf("noStepsText(%q) = %q，应为 %q", c.state, got, c.empty)
		}
	}
}

func TestSubagentStateSwarmMember(t *testing.T) {
	for _, c := range []struct {
		state, swarm, want string
		tone               widget.StatusTone
	}{
		{"running", "working", "工作中", widget.StatusRunning},
		{"waiting", "waiting", "等待", widget.StatusDisabled},
		{"stopped", "killed", "已终止", widget.StatusDisabled},
		{"failed", "working", "工作中", widget.StatusError},
		{"failed", "killed", "已终止", widget.StatusError},
	} {
		if got, tone := subagentState(chat.Subagent{State: c.state, SwarmStatus: c.swarm}); got != c.want || tone != c.tone {
			t.Errorf("subagentState(%q, %q) = %q %d，应为 %q %d", c.state, c.swarm, got, tone, c.want, c.tone)
		}
	}
}

func TestSubagentErrorText(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(agentItems)
	f.push(`"tasks":[{"id":"a1","type":"local_agent","kind":"agent","description":"查找读配置的地方","tool_use_id":"toolu_a1","state":"failed","running":false,"error":"任务报错","summary":"失败摘要"}]`)
	f.app.openSubagent(f.app.pane, "toolu_a1")
	tester.Refresh(f.tt)
	f.see(t, "出错", "任务报错")

	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"items":[],"state":"failed","error":"权限被拒绝"}`)
	f.tt.Frame()
	f.see(t, "出错", "权限被拒绝")
}

func TestTaskStateText(t *testing.T) {
	for _, c := range []struct {
		state    tasks.State
		stopping bool
		want     string
		tone     widget.StatusTone
	}{
		{tasks.StateRunning, false, "运行中", widget.StatusRunning},
		{tasks.StateRunning, true, "正在停止", widget.StatusRunning},
		{tasks.StateCompleted, false, "已完成", widget.StatusNeutral},
		{tasks.StateFailed, false, "失败", widget.StatusError},
		{tasks.StateStopped, false, "已停止", widget.StatusDisabled},
		{tasks.StateEnded, false, "已结束", widget.StatusDisabled},
	} {
		if got, tone := taskState(c.state, c.stopping); got != c.want || tone != c.tone {
			t.Errorf("taskState(%s, %v) = %q %d，应为 %q %d", c.state, c.stopping, got, tone, c.want, c.tone)
		}
	}
}

func longAgentLog(n int) string {
	var list []string
	for i := range n {
		id := strconv.Itoa(i)
		list = append(list, `{"kind":"work","id":"w`+id+`","steps":[`+
			`{"kind":"tool","id":"r`+id+`","name":"read_file","status":"success","input":{"file_path":"/src/pkg`+id+`/config.go"},"result":"package pkg"},`+
			`{"kind":"tool","id":"g`+id+`","name":"Grep","status":"success","input":{"pattern":"config\\.Load"},"result":"pkg`+id+`/main.go:30"}]}`,
			`{"kind":"answer","id":"a`+id+`","text":"第 `+strconv.Itoa(i+1)+` 个包看完了：读配置都经 config.Load。"}`)
	}
	return `{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"at":0,"remove":0,"items":[` + strings.Join(list, ",") + `],
 "meta":{"agent_id":"ag1","agent_type":"Explore","description":"查找读配置的地方","model":"claude-haiku-4-5","finished":false,"stopped":false,"background":false},
 "prompt":"找出所有直接读 config 文件的地方，列出文件和行号","tool_uses":` + strconv.Itoa(2*n) + `,"running":true,"loaded":true,"missing":false,"file":"x","skipped":0,"state":"running"}`
}

func (f *chatFixture) openSubagentWith(t *testing.T, log string) {
	t.Helper()
	f.newChat(t)
	f.pushItems(agentItems)
	f.click(t, "子代理：查找读配置的地方")
	f.link().Push(uitest.ToolLooks(log))
	f.tt.Frame()
	f.tt.Advance(2 * time.Second)
	f.tt.Frame()
}

func TestSubagentTranscriptFollowsTailAndKeepsHeader(t *testing.T) {
	f := newChatFixture(t)
	f.openSubagentWith(t, agentLog)
	answer, _ := f.tt.Find("找到 config.go 和 main.go 两处，server.go 交给另一个子代理细看。")
	busy, ok := f.tt.Find("正在工作")
	if !ok || busy.Y-answer.Y > 120 || busy.Y > 600 {
		t.Fatalf("步骤少：回答在 %v，正在工作在 %v（窗口高 860）", answer, busy)
	}

	f = newChatFixture(t)
	f.openSubagentWith(t, longAgentLog(20))
	busy, ok = f.tt.Find("正在工作")
	if !ok || busy.Y+busy.H > 860 {
		t.Fatalf("步骤多：跟到底部时正在工作在 %v", busy)
	}
	title, ok := f.tt.Find("查找读配置的地方")
	if !ok || title.Y+title.H > 3*widget.TitleBarHeight {
		t.Fatalf("跟到底部时标题位置异常：%v（%v）", title, ok)
	}
	f.notSee(t, "找出所有直接读 config 文件的地方")
	scrollToTop(f)
	if r, ok := f.tt.Find("查找读配置的地方"); !ok || r != title {
		t.Fatalf("翻到顶上时标题移动了：%v → %v（%v）", title, r, ok)
	}
	f.see(t, "找出所有直接读 config 文件的地方")
	f.notSee(t, "正在工作")
}

func scrollToTop(f *chatFixture) {
	for range 40 {
		f.tt.Scroll(ui.Point{X: 1050, Y: 400}, 0, -400)
	}
	f.tt.Frame()
}

func TestSubagentFooterSuppressionAndReadFailedRetry(t *testing.T) {
	f := newChatFixture(t)
	// 末尾是流式回答时，不画底部运行圈；结束后或非流式间隙才画（且不带可见「正在工作」文字）。
	streamingLog := `{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"at":0,"remove":0,"items":[` +
		`{"kind":"answer","id":"s1","text":"正在组织输出","streaming":true}` +
		`],"meta":{"agent_type":"Explore","description":"查找读配置的地方"},"tool_uses":0,"running":true,"loaded":true,"state":"running"}`
	f.openSubagentWith(t, streamingLog)
	if _, ok := f.tt.Find("正在工作"); ok {
		t.Fatalf("末尾已是流式回答时不应重复显示底部转圈：%q", f.tt.Texts())
	}

	// 末尾是运行中工具步时也不重复画底部转圈。
	toolRunningLog := `{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"at":0,"remove":0,"items":[` +
		`{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"Grep","status":"running","input":{"pattern":"foo"}}]}` +
		`],"meta":{"agent_type":"Explore","description":"查找读配置的地方"},"tool_uses":1,"running":true,"loaded":true,"state":"running"}`
	f.link().Push(uitest.ToolLooks(toolRunningLog))
	f.tt.Frame()
	if _, ok := f.tt.Find("正在工作"); ok {
		t.Fatalf("末尾已有运行中工具步时不应重复显示底部转圈：%q", f.tt.Texts())
	}

	// 空隙期（末尾条目已定稿）渲染蓝色转圈（仅读屏 Label，无可见「正在工作」文字）。
	f.link().Push(uitest.ToolLooks(agentLog))
	f.tt.Frame()
	if _, ok := f.tt.Find("正在工作"); !ok {
		t.Fatalf("运行间隙应渲染带读屏 Label 的底部转圈")
	}
	if _, ok := f.tt.AccessByRole(ui.RoleText, "正在工作"); ok {
		t.Fatalf("子代理页底部不应重复渲染可见文字「正在工作」：%q", f.tt.Texts())
	}

	// 读取失败时显示详情和重试按钮，点重试重新发 conv.subagent 订阅。
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"items":[],"failure":"权限不足","state":"read_failed"}`)
	f.tt.Frame()
	f.see(t, "读取失败", "权限不足", "重试")
	f.sent("conv.subagent")
	f.click(t, "重试")
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"watch":true`) {
		t.Fatalf("点重试应重新订阅 conv.subagent：%v", got)
	}
}

func TestAgySubagentShowsFullModelAndEffortWithoutDuplicate(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"agy","process":true,` +
		`"models":[{"value":"gemini-4-neon","displayName":"Gemini 4 Neon"},{"value":"gemini-4-hydrogen-tiered-high","displayName":"Gemini 4 Hydrogen Tiered (High)"}],` +
		`"agent_tree":{"totalNodes":2,"activeCount":1,"roots":[` +
		`{"id":"ag-tiered","typeName":"worker","role":"分档子代理","model":"gemini-4-hydrogen-tiered-high","effort":"high","status":"running"},` +
		`{"id":"ag-plain","typeName":"worker","role":"基础子代理","model":"gemini-4-neon","effort":"high","status":"completed"}]}`)

	// 执行树看板节点行展示完整模型名；模型名已带 -high 时不重复拼思考强度，不含思考强度时补拼。
	f.agentList(t)
	tipCtx := f.app.agentTooltipContext(f.app.pane)
	if tip := f.app.agentTooltipWith(f.app.pane, agentPanelRow{id: "ag-tiered", role: "worker", model: "gemini-4-hydrogen-tiered-high", effort: "high"}, tipCtx); tip != "worker\ngemini-4-hydrogen-tiered-high" {
		t.Fatalf("子代理面板悬浮提示应保留完整模型名且不重复拼强度，got %q", tip)
	}
	if tip := f.app.agentTooltipWith(f.app.pane, agentPanelRow{id: "ag-plain", role: "worker", model: "gemini-4-neon", effort: "high"}, tipCtx); tip != "worker\ngemini-4-neon · 高" {
		t.Fatalf("子代理面板悬浮提示应在模型名不含强度时补拼强度，got %q", tip)
	}
	f.click(t, "查看多代理执行树")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":2,"activeCount":1,"nodes":[` +
		`{"id":"ag-tiered","parentId":"s1","depth":1,"typeName":"worker","role":"分档子代理","model":"gemini-4-hydrogen-tiered-high","effort":"high","status":"running","steps":3,"spawnStepIndex":2,"startedAt":1700000002000},` +
		`{"id":"ag-plain","parentId":"s1","depth":1,"typeName":"worker","role":"基础子代理","model":"gemini-4-neon","effort":"high","status":"completed","steps":2,"spawnStepIndex":1,"startedAt":1700000000000,"updatedAt":1700000004000}]}`)
	f.see(t, "gemini-4-hydrogen-tiered-high · 3 步", "gemini-4-neon · 高 · 2 步 · 4 秒")
	f.notSee(t, "gemini-4-hydrogen-tiered-high · 高")

	// 子代理详情页顶栏同样显示完整模型名且不重复拼思考强度。
	f.app.openSubagent(f.app.pane, "ag-tiered")
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"ag-tiered","full":true,"items":[],"meta":{"agent_id":"ag-tiered","agent_type":"worker","description":"分档子代理","model":"gemini-4-hydrogen-tiered-high","effort":"high"},"running":true,"loaded":true,"state":"running"}`)
	f.tt.Frame()
	f.see(t, "gemini-4-hydrogen-tiered-high")
	f.notSee(t, "gemini-4-hydrogen-tiered-high · 高")

	f.app.openSubagent(f.app.pane, "ag-plain")
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"ag-plain","full":true,"items":[],"meta":{"agent_id":"ag-plain","agent_type":"worker","description":"基础子代理","model":"gemini-4-neon","effort":"high"},"running":false,"loaded":true,"state":"completed"}`)
	f.tt.Frame()
	f.see(t, "gemini-4-neon · 高")
}

func TestSubagentHeaderShowsDelegatedAccessModeAndWorktree(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"process":true,"key":"k-sub-wt","agent_tree":{"totalNodes":1,"activeCount":1,"roots":[{"id":"del-wt","typeName":"codex","role":"Codex","label":"可写委派任务","harness":"codex","delegated":true,"status":"running"}]}`)
	f.agentList(t)
	f.click(t, "查看多代理执行树")
	f.pushEvent(`{"type":"conv.agent_tree","conv":"w1","sessionId":"s1","totalNodes":1,"activeCount":1,"nodes":[` +
		`{"id":"del-wt","parentId":"s1","depth":1,"typeName":"codex","role":"Codex","label":"可写委派任务","harness":"codex","delegated":true,"access_mode":"write","worktree":{"path":"/tmp/worktrees/del-fix","branch":"task/del-fix","dirty":true,"changed_files":3,"ahead_commits":2,"status":"preserved"},"status":"running","spawnStepIndex":1,"startedAt":1000}` +
		`],"messages":[]}`)
	f.click(t, "可写委派任务")
	f.see(t, "可写委派", "task/del-fix · 3 个改动文件 · 领先 2 个提交 · 已保留 · /tmp/worktrees/del-fix")
}
