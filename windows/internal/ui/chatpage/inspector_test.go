package chatpage

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

const todoList = `"todos":[
 {"key":"todo-0","content":"读登录页的代码","active_form":"正在读登录页的代码","status":"completed"},
 {"key":"todo-1","content":"修表单校验","active_form":"正在修表单校验","status":"in_progress"},
 {"key":"todo-2","content":"跑测试","active_form":"正在跑测试","status":"pending"}]`

const todoItems = `[{"kind":"user","id":"u1","text":"把登录页修好"},
{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"TodoWrite","status":"success","input":{"todos":[
 {"content":"读登录页的代码","status":"completed","activeForm":"正在读登录页的代码"},
 {"content":"修表单校验","status":"in_progress","activeForm":"正在修表单校验"},
 {"content":"跑测试","status":"pending","activeForm":"正在跑测试"}]}}]}]`

const summaryWindowWidth = 1440

// 默认 1280 的测试窗扣除左栏后只够弹出摘要。要检查常驻摘要里的交互时，给它留足空间。
func newWideChatFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	f.tt.Resize(summaryWindowWidth, 860)
	return f
}

func TestInspectorTodosFollowState(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.pushItems(todoItems)
	f.see(t, "隐藏摘要", "文件", "变更")
	f.notSee(t, "任务进度", "正在修表单校验")

	f.push(`"busy":true,` + todoList)
	f.see(t, "待办 2/3", "隐藏摘要", "任务进度", "2/3", "读登录页的代码", "正在修表单校验", "跑测试")

	f.click(t, "隐藏摘要")
	f.see(t, "待办 2/3", "显示摘要")
	f.notSee(t, "任务进度", "读登录页的代码", "正在修表单校验", "跑测试")
	f.push(`"todos":[{"key":"todo-0","content":"读登录页的代码","active_form":"读登录页的代码","status":"completed"},
		{"key":"todo-1","content":"修表单校验","active_form":"修表单校验","status":"completed"},
		{"key":"todo-2","content":"跑测试","active_form":"跑测试","status":"pending"}]`)
	f.see(t, "待办 2/3", "显示摘要")
	f.notSee(t, "任务进度", "跑测试")

	f.click(t, "显示摘要")
	f.see(t, "任务进度", "2/3", "读登录页的代码", "修表单校验", "跑测试")

	f.push(`"todos":[{"key":"1","content":"读登录页的代码","active_form":"读登录页的代码","status":"completed"},
		{"key":"2","content":"修表单校验","active_form":"修表单校验","status":"completed"}]`)
	f.see(t, "待办 2/2", "任务进度", "2/2")
	f.push(`"busy":false`)
	f.see(t, "待办 2/2", "任务进度")

	f.push(`"busy":true,"todos":[]`)
	f.see(t, "隐藏摘要", "文件")
	f.notSee(t, "任务进度", "待办 2/2")
}

func TestInspectorRailToggleAndGeometry(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Frame()

	f.notSee(t, "详情", "显示摘要", "隐藏摘要", "任务进度")
	composerClosed, ok := f.tt.Find("消息")
	if !ok {
		t.Fatalf("找不到输入栏：%q", f.tt.Texts())
	}
	closedMid := composerClosed.X + composerClosed.W/2

	f.push(`"busy":true,` + todoList)
	f.see(t, "隐藏摘要", "任务进度")
	composerOpen, ok := f.tt.Find("消息")
	if !ok {
		t.Fatalf("展开后找不到输入栏：%q", f.tt.Texts())
	}
	railCard, ok := f.tt.Find("任务进度")
	if !ok {
		t.Fatalf("找不到任务进度卡：%q", f.tt.Texts())
	}
	railLeft := float32(summaryWindowWidth) - inspectorRailWidth
	if railCard.X < railLeft || railCard.X+railCard.W > summaryWindowWidth {
		t.Errorf("详情轨卡片 %v 未落在右边缘 [%.1f, %d] 内", railCard, railLeft, summaryWindowWidth)
	}
	if composerOpen.X+composerOpen.W > railLeft {
		t.Errorf("展开详情轨后输入栏 %v 越过右轨边界 %.1f", composerOpen, railLeft)
	}
	openMid := composerOpen.X + composerOpen.W/2
	if math.Abs(float64((closedMid-openMid)-(inspectorRailWidth+8)/2)) > 4 {
		t.Errorf("展开 300 DIP 右轨后输入栏中心应左移约 154 DIP：closedMid=%.1f openMid=%.1f", closedMid, openMid)
	}

	// 会话操作、摘要和工作区依次排列在第二行，和系统菜单栏分开。
	toggleBtn, ok := f.tt.Find("隐藏摘要")
	if !ok {
		t.Fatalf("找不到顶栏开关胶囊：%q", f.tt.Texts())
	}
	moreBtn, ok := f.tt.Find("对话操作")
	if !ok {
		t.Fatalf("找不到对话操作按钮：%q", f.tt.Texts())
	}
	if math.Abs(float64((toggleBtn.Y+toggleBtn.H/2)-(moreBtn.Y+moreBtn.H/2))) > 1 {
		t.Errorf("开关胶囊 %v 与对话操作 %v 垂直中线未对齐", toggleBtn, moreBtn)
	}
	if moreBtn.X+moreBtn.W > toggleBtn.X {
		t.Errorf("开关胶囊 %v 与对话操作 %v 发生重叠", toggleBtn, moreBtn)
	}
	if ws, ok := f.tt.Find(locales.WsShow()); !ok || toggleBtn.X+toggleBtn.W > ws.X || ws.X+ws.W > summaryWindowWidth {
		t.Errorf("顶栏按钮 %v 与工作区按钮重叠或越界", moreBtn)
	}

	// 悬停开关胶囊 1 秒后出现悬停提示，且提示框不压出顶栏或右侧。
	countText := func(want string) int {
		n := 0
		for _, s := range f.tt.Texts() {
			if s == want {
				n++
			}
		}
		return n
	}
	// 先移开指针再重新悬停开关胶囊，1 秒后出现悬停提示。
	f.tt.MoveTo(ui.Point{X: 1, Y: 1})
	f.tt.Frame()
	if before := countText("隐藏摘要"); before != 1 {
		t.Fatalf("悬停前收起按钮文本数 = %d，期望 1：%q", before, f.tt.Texts())
	}
	f.tt.MoveTo(toggleBtn.Center())
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if after := countText("隐藏摘要"); after < 2 {
		t.Fatalf("悬停开关胶囊后未出现提示文本：%q", f.tt.Texts())
	}

	// 校验任务卡内三行状态图标中心水平对齐（误差 <= 1 DIP）。
	doneMark, ok1 := f.tt.Find("已完成")
	var progMark ui.Rect
	ok2 := false
	for _, info := range f.tt.AccessAll() {
		if info.Name == "进行中" && info.Bounds.X >= f.shell.width {
			progMark, ok2 = info.Bounds, true
			break
		}
	}
	pendMark, ok3 := f.tt.Find("待处理")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("缺少待办状态图标：done=%v prog=%v pend=%v texts=%q", ok1, ok2, ok3, f.tt.Texts())
	}
	doneCx := doneMark.X + doneMark.W/2
	progCx := progMark.X + progMark.W/2
	pendCx := pendMark.X + pendMark.W/2
	if math.Abs(float64(doneCx-progCx)) > 1 || math.Abs(float64(doneCx-pendCx)) > 1 {
		t.Errorf("任务进度卡状态图标中心未对齐：done=%.1f prog=%.1f pend=%.1f", doneCx, progCx, pendCx)
	}

	f.click(t, "隐藏摘要")
	f.notSee(t, "任务进度")
	composerReclosed, _ := f.tt.Find("消息")
	if math.Abs(float64((composerReclosed.X+composerReclosed.W/2)-closedMid)) > 2 {
		t.Errorf("收起详情轨后输入栏未恢复原中心 %.1f：%v", closedMid, composerReclosed)
	}
	f.click(t, "显示摘要")
	f.see(t, "隐藏摘要", "任务进度")
}

func TestTodoPositionAndRingFraction(t *testing.T) {
	todo := func(status string) sessionproto.Todo {
		return sessionproto.Todo{Content: status, ActiveForm: "正在 " + status, Status: status}
	}
	for _, c := range []struct {
		list     []sessionproto.Todo
		position string
		ring     float32
	}{
		{[]sessionproto.Todo{todo("completed"), todo("in_progress"), todo("pending")}, "2/3", float32(2) / 3},
		{[]sessionproto.Todo{todo("completed"), todo("pending")}, "1/2", 0.5},
		{[]sessionproto.Todo{todo("completed"), todo("completed")}, "2/2", 1},
	} {
		if p, r := todoPosition(c.list), todoRingFraction(c.list); p != c.position || r != c.ring {
			t.Errorf("%+v：%q %v", c.list, p, r)
		}
	}
	if todosDone(nil) != 0 || todoAt(nil, sessionproto.TodoPending) != -1 || todoRingFraction(nil) != 0 {
		t.Error("空清单")
	}
}

// 窄窗下自动隐藏右侧详情轨（同时考虑侧栏占用宽度确保聊天主区保留 >= 420 DIP），顶栏按钮同步退出激活态；findBar 宽度扣除展开的右轨避免左溢。
func TestInspectorNarrowWindowAndFindBarNoLeftOverflow(t *testing.T) {
	f := newWideChatFixture(t)
	f.showTurn(t)
	f.push(`"busy":true,` + todoList)
	f.click(t, "停靠摘要")
	f.tt.Key(ui.Cmd, ui.KeyF)
	f.tt.Frame()

	f.see(t, "任务进度", "隐藏摘要")
	btn, ok := f.tt.AccessByRole(ui.RoleButton, "隐藏摘要")
	if !ok || !btn.Expanded || btn.Disabled {
		t.Fatalf("宽窗下顶栏开关状态异常：ok=%v info=%+v", ok, btn)
	}

	// 侧栏展开（260 DIP）并将窗口缩窄到 800：聊天页仅余 539 DIP < 720 DIP，自动隐藏右轨且 findBar 不向左溢出到侧栏区域。
	f.tt.Resize(800, 860)
	f.notSee(t, "任务进度", "隐藏摘要")
	btn, ok = f.tt.AccessByRole(ui.RoleButton, "显示摘要")
	if !ok || btn.Expanded || btn.Disabled {
		t.Fatalf("窄窗下顶栏开关应保留可打开的浮层入口：ok=%v info=%+v", ok, btn)
	}
	findInput, ok := f.tt.AccessByRole(ui.RoleTextField, "在对话中查找")
	if !ok || findInput.Bounds.X < f.shell.width+1 {
		t.Fatalf("窄窗带侧栏时 findBar 向左溢出：ok=%v bounds=%+v side=%v", ok, findInput.Bounds, f.shell.width)
	}

	// 收起侧栏并将窗口设为恰好 720 DIP：聊天主区保留 420 DIP 与 300 DIP 右轨并存，findBar 宽度扣除右轨且不左溢。
	f.shell.hidden = true
	tester.Refresh(f.tt)
	f.tt.Resize(720, 860)
	f.see(t, "任务进度", "隐藏摘要")
	railCard, ok := f.tt.Find("任务进度")
	if !ok || railCard.X < inspectorMainMinWidth {
		t.Fatalf("720 DIP 下未给聊天主区保留至少 %.0f DIP：ok=%v rail=%+v", inspectorMainMinWidth, ok, railCard)
	}
	findInput, ok = f.tt.AccessByRole(ui.RoleTextField, "在对话中查找")
	closeBtn, okClose := f.tt.AccessByRole(ui.RoleButton, "关闭查找")
	if !ok || !okClose || findInput.Bounds.X < 20 || closeBtn.Bounds.X+closeBtn.Bounds.W > 720-inspectorRailWidth {
		t.Fatalf("展开右轨时 findBar 越界：input=%+v close=%+v", findInput.Bounds, closeBtn.Bounds)
	}

	// 再缩窄 1 DIP（719 < 720）：右轨自动隐藏。
	f.tt.Resize(719, 860)
	f.notSee(t, "任务进度", "隐藏摘要")
	if btn, ok := f.tt.AccessByRole(ui.RoleButton, "显示摘要"); !ok || btn.Expanded || btn.Disabled {
		t.Fatalf("719 DIP 下仍然可以打开摘要浮层：ok=%v info=%+v", ok, btn)
	}

	// 恢复宽窗后自动恢复右轨。
	f.tt.Resize(1280, 860)
	f.see(t, "任务进度", "隐藏摘要")
}

func TestInspectorRetainsEndedExtraTasksWithoutAutoOpen(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(fmt.Sprintf(`"process":false,"busy":false,"tasks":[{"id":"cmd1","kind":"command","description":"go test ./...","state":"completed","started_at":%d,"ended_at":%d}]`,
		at(14), at(14)+5000))

	f.see(t, "显示摘要")
	f.notSee(t, "后台运行", "1 个任务已结束")

	f.click(t, "显示摘要")
	f.see(t, "后台运行", "1 个任务已结束")
	if slices.Contains(f.tt.Texts(), "已结束") {
		t.Fatalf("折叠态不应显示独立「已结束」标签：%q", f.tt.Texts())
	}
	f.notSee(t, "查看后台任务")
	f.click(t, "后台运行")
	f.see(t, "后台任务", "go test ./...", "已完成")
}

func TestInspectorEndedBackgroundCardShowsFailedCount(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(fmt.Sprintf(`"process":false,"busy":false,"tasks":[
		{"id":"cmd1","kind":"command","description":"go test ./...","state":"completed","started_at":%d,"ended_at":%d},
		{"id":"cmd2","kind":"command","description":"npm run lint","state":"failed","started_at":%d,"ended_at":%d}
	]`, at(14), at(14)+5000, at(14), at(14)+2000))
	f.click(t, "显示摘要")
	f.see(t, "后台运行", "2 个任务已结束", "1 个失败")
	f.notSee(t, "查看后台任务")
}

func TestInspectorToggleHiddenWhileOpeningOrLoadingHistory(t *testing.T) {
	f := newWideChatFixture(t)
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","loading_history":true,` + todoList + `}`)
				l.Push(`{"type":"conv.items","conv":"w1","full":true,"items":[]}`)
			}
			return nil, nil
		})
	}
	f.click(t, "修登录页")
	f.see(t, locales.ChatLoadingHistory(), "对话操作")
	f.notSee(t, "任务进度", "待办 2/3", "详情", "显示摘要", "隐藏摘要")

	f.push(`"loading_history":false,"earlier":120`)
	f.see(t, locales.ChatLoadingHistory(), "对话操作")
	f.notSee(t, "任务进度", "待办 2/3", "详情", "显示摘要", "隐藏摘要")

	f.pushItems(`[{"kind":"user","id":"u1","text":"把登录页修好"}]`)
	f.see(t, "待办 2/3", "隐藏摘要", "任务进度")

	// 处于 Opening（如断线重开阶段 Conv 仍保留）时，顶栏详情开关与右轨同样同步隐藏。
	src := *f.app.pane.src
	src.Opening = true
	f.app.pane.src = &src
	openingTester := tester.NewWith(t, func() {
		c := ui.Current()
		c.SetTheme(widget.Theme(false))
		f.app.View()
	}, summaryWindowWidth, 860, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	uitest.See(t, openingTester, locales.ChatOpening(), "对话操作")
	uitest.NotSee(t, openingTester, "任务进度", "待办 2/3", "详情", "显示摘要", "隐藏摘要")
}

func TestInspectorShowsOnlyLiveSwarm(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		live        bool
	}{
		{"进程没了", `"process":false,"swarm":{"title":"核心重构","members":[{"name":"worker-1","role":"worker","status":"working"}]}`, false},
		{"只有协调者和旁观的", `"process":true,"swarm":{"title":"核心重构","members":[{"name":"lead","role":"coordinator","status":"working"},{"name":"monitor","role":"worker","status":"working"}]}`, false},
		{"都结束了", `"process":true,"swarm":{"title":"核心重构","members":[{"name":"worker-1","role":"worker","status":"killed"}]}`, false},
		{"都在等", `"process":true,"swarm":{"title":"核心重构","members":[{"name":"worker-1","role":"worker","status":"waiting"}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWideChatFixture(t)
			f.newChat(t)
			f.push(tc.state)
			if tc.live {
				f.see(t, "核心重构", "worker-1", "打开消息板与分工", "隐藏摘要")
			} else {
				f.notSee(t, "核心重构", "打开消息板与分工", "显示摘要", "隐藏摘要")
			}
		})
	}
}

func TestInspectorAgentTreeAndTodosCoexistToggle(t *testing.T) {
	f := newWideChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", Title: "排查 SSH 隧道超时", Cwd: "/home/box/Zeta", Updated: at(12)},
	}})
	f.newChat(t)
	started18m := ms(now.Add(-18 * time.Minute))
	itemsJSON := `[` +
		`{"kind":"user","id":"u1","text":"请排查 Go Hub 与 SSH Transport 的并发重连竞争问题，并把复现与修复拆成多代理协同推进。"},` +
		`{"kind":"work","id":"w1","steps":[` +
		`{"kind":"thinking","id":"th1","text":"先检索 hub/ 与 client/sshlink/ 中会话恢复和断线重连的关键路径。","seconds":4},` +
		`{"kind":"tool","id":"s1","name":"Grep","icon":"search","title":"检索 Reconnect 与 KeepAlive 调用点","status":"success"},` +
		`{"kind":"tool","id":"s2","name":"Read","icon":"file","title":"读取 hub/chat/conv.go","status":"success"}` +
		`]},` +
		`{"kind":"answer","id":"a1","text":"已完成初步定位并拆分任务：\n\n- **对抗验证子代理** 正在构造并发重连与半开连接压力用例\n- **主会话** 同步整理待办清单，逐条复跑核验发现的问题","streaming":false},` +
		`{"kind":"user","id":"u2","text":"先按清单推进第 3 项，盯住子代理进展。"},` +
		`{"kind":"work","id":"w2","steps":[` +
		`{"kind":"tool","id":"s3","name":"TodoWrite","icon":"todo","title":"更新任务进度（3/4）","status":"success"},` +
		`{"kind":"tool","id":"s4","name":"Agent","icon":"agent","title":"派遣 Go Hub & SSH Transport Adversary","status":"success"}` +
		`]},` +
		`{"kind":"answer","id":"a2","text":"已将第 3 项切为进行中，当前由对抗验证子代理执行端到端消息回放与传输校验。","streaming":false}` +
		`]`
	f.pushItems(itemsJSON)
	stateJSON := fmt.Sprintf(
		`"session":"s-redesign","cwd":"/home/box/Zeta","title":"重构 Hub 重连状态机与布局","reported_model":"claude-opus-4-6",`+
			`"process":true,"busy":true,"key":"k-redesign",`+
			`"usage":{"context_tokens":68400,"context_window":200000,"model":"claude-opus-4-6","fraction":0.342,"level":"normal","total":{"input":18200,"output":4300},"turns":[{"tokens":{"input":9000,"output":2100},"cost_usd":0.18,"duration_ms":12000},{"tokens":{"input":9200,"output":2200},"cost_usd":0.24,"duration_ms":15000}]},`+
			`"todos":[`+
			`{"key":"t1","content":"梳理桌面端状态栏与堆叠组件现状","active_form":"梳理桌面端状态栏与堆叠组件现状","status":"completed"},`+
			`{"key":"t2","content":"收口底部输入区并移除非输入态堆叠","active_form":"收口底部输入区并移除非输入态堆叠","status":"completed"},`+
			`{"key":"t3","content":"主会话逐条复跑核验发现","active_form":"主会话逐条复跑核验发现","status":"in_progress"},`+
			`{"key":"t4","content":"完成三栏布局回归测试","active_form":"完成三栏布局回归测试","status":"pending"}`+
			`],`+
			`"tasks":[`+
			`{"id":"ag-hub-adv","type":"local_agent","kind":"agent","description":"Go Hub & SSH Transport Adversary","agent_type":"DeepCoder","tool_use_id":"ag-hub-adv","started_at":%s,"state":"running","running":true,"readable":false}`+
			`],`+
			`"agent_tree":{"totalNodes":3,"activeCount":1,"activeLabel":"Go Hub & SSH Transport Adversary","activeAction":"send_message","roots":[{"id":"ag-hub-adv","typeName":"DeepCoder","role":"Go Hub & SSH Transport Adversary","label":"Go Hub & SSH Transport Adversary","status":"running"}]}`,
		started18m,
	)
	f.push(stateJSON)

	f.see(t,
		"代理 1 · 3/4", "隐藏摘要",
		"任务进度", "子代理",
		"1 个工作中", "主会话逐条复跑核验发现", "查看所有子代理",
		"正在等待子代理 · Go Hub & SSH Transport Adversary · send_message", "18 分", "查看",
	)
	f.notSee(t, "上下文与工作区")

	f.click(t, "隐藏摘要")
	f.see(t, "代理 1 · 3/4", "显示摘要", "正在等待子代理 · Go Hub & SSH Transport Adversary · send_message")
	f.notSee(t, "任务进度", "查看所有子代理")
}

func TestWorkingDirectoryRightClickCopiesCwd(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"cwd":"/home/box/Zeta"`)

	subText := "box · Antigravity · /home/box/Zeta"
	r, ok := f.tt.Find(subText)
	if !ok {
		t.Fatalf("找不到新对话的工作目录 %q：%q", subText, f.tt.Texts())
	}
	f.tt.RightClickAt(r.Center())
	if err := uitest.ChooseMenuItem(f.tt, locales.ChatCopyFilePath()); err != nil {
		t.Fatalf("新对话工作目录选择右键菜单项失败（菜单=%q）：%v", uitest.MenuItems(f.tt), err)
	}
	if got := f.tt.Clipboard(); got != "/home/box/Zeta" {
		t.Fatalf("新对话工作目录右键复制路径 = %q，期望 /home/box/Zeta", got)
	}

	// 有了消息后目录移到顶栏，右键同样可复制工作目录路径。
	f.tt.SetClipboard("")
	f.pushItems(`[{"kind":"user","id":"u1","text":"你好"}]`)
	r, ok = f.tt.Find(subText)
	if !ok {
		t.Fatalf("找不到已有消息顶栏副标题 %q：%q", subText, f.tt.Texts())
	}
	f.tt.RightClickAt(r.Center())
	if err := uitest.ChooseMenuItem(f.tt, locales.ChatCopyFilePath()); err != nil {
		t.Fatalf("已有消息副标题选择右键菜单项失败（菜单=%q）：%v", uitest.MenuItems(f.tt), err)
	}
	if got := f.tt.Clipboard(); got != "/home/box/Zeta" {
		t.Fatalf("已有消息副标题右键复制路径 = %q，期望 /home/box/Zeta", got)
	}
}
