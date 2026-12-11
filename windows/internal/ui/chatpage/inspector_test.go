package chatpage

import (
	"encoding/json"
	"fmt"
	"math"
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

// todoList 是核心归并好的清单（conv.state 的 todos）：三项里做完一项、正在做一项。
const todoList = `"todos":[
 {"key":"todo-0","content":"读登录页的代码","active_form":"正在读登录页的代码","status":"completed"},
 {"key":"todo-1","content":"修表单校验","active_form":"正在修表单校验","status":"in_progress"},
 {"key":"todo-2","content":"跑测试","active_form":"正在跑测试","status":"pending"}]`

// todoItems 是清单那一轮的条目。
const todoItems = `[{"kind":"user","id":"u1","text":"把登录页修好"},
{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"t1","name":"TodoWrite","status":"success","input":{"todos":[
 {"content":"读登录页的代码","status":"completed","activeForm":"正在读登录页的代码"},
 {"content":"修表单校验","status":"in_progress","activeForm":"正在修表单校验"},
 {"content":"跑测试","status":"pending","activeForm":"正在跑测试"}]}}]}]`

// 右侧详情轨任务进度卡照 conv.state 的 todos 画，不看条目里的清单工具调用；并支持顶栏胶囊手动收起与重新展开。
func TestInspectorTodosFollowState(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(todoItems)
	// 条目里有 TodoWrite，但核心没给 conv.state.todos 且无后台项：顶栏详情开关与右侧轨一并隐藏。
	f.notSee(t, "详情", "展开会话详情", "收起会话详情", "任务进度", "正在修表单校验")

	// 核心推来 todos：详情轨自动展开，顶栏胶囊显示待办进度，卡片展示完整清单。
	f.push(`"busy":true,` + todoList)
	f.see(t, "待办 2/3", "收起会话详情", "任务进度", "2/3", "读登录页的代码", "正在修表单校验", "跑测试")

	// 用户手动收起详情轨后，即使后续 todos 再更新也尊重用户选择不再自动弹出。
	f.click(t, "收起会话详情")
	f.see(t, "待办 2/3", "展开会话详情")
	f.notSee(t, "任务进度", "读登录页的代码", "正在修表单校验", "跑测试")
	f.push(`"todos":[{"key":"todo-0","content":"读登录页的代码","active_form":"读登录页的代码","status":"completed"},
		{"key":"todo-1","content":"修表单校验","active_form":"修表单校验","status":"completed"},
		{"key":"todo-2","content":"跑测试","active_form":"跑测试","status":"pending"}]`)
	f.see(t, "待办 2/3", "展开会话详情")
	f.notSee(t, "任务进度", "跑测试")

	// 手动重新展开：能看到更新后的清单。
	f.click(t, "展开会话详情")
	f.see(t, "任务进度", "2/3", "读登录页的代码", "修表单校验", "跑测试")

	// 全部做完：轮次结束时右侧轨仍展示任务进度；空清单且无后台项时移除任务进度卡并隐藏顶栏详情开关。
	f.push(`"todos":[{"key":"1","content":"读登录页的代码","active_form":"读登录页的代码","status":"completed"},
		{"key":"2","content":"修表单校验","active_form":"修表单校验","status":"completed"}]`)
	f.see(t, "待办 2/2", "任务进度", "2/2")
	f.push(`"busy":false`)
	f.see(t, "待办 2/2", "任务进度")

	f.push(`"busy":true,"todos":[]`)
	f.notSee(t, "详情", "展开会话详情", "收起会话详情", "任务进度", "待办 2/2")
}

// 右侧详情轨展开/收起、顶栏开关胶囊对齐与悬停提示、任务卡图标中心垂直对齐、与主聊天区不重叠。
func TestInspectorRailToggleAndGeometry(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Frame()

	// 默认无待办无后台项：顶栏详情开关与右侧轨一并隐藏。
	f.notSee(t, "详情", "展开会话详情", "收起会话详情", "任务进度")
	composerClosed, ok := f.tt.Find("消息")
	if !ok {
		t.Fatalf("找不到输入栏：%q", f.tt.Texts())
	}
	closedMid := composerClosed.X + composerClosed.W/2

	// 推入待办清单后右侧轨自动展开：占右边缘 300 DIP，输入栏向左让出空间且不重叠。
	f.push(`"busy":true,` + todoList)
	f.see(t, "收起会话详情", "任务进度")
	composerOpen, ok := f.tt.Find("消息")
	if !ok {
		t.Fatalf("展开后找不到输入栏：%q", f.tt.Texts())
	}
	railCard, ok := f.tt.Find("任务进度")
	if !ok {
		t.Fatalf("找不到任务进度卡：%q", f.tt.Texts())
	}
	railLeft := float32(uitest.WindowWidth) - inspectorRailWidth
	if railCard.X < railLeft || railCard.X+railCard.W > uitest.WindowWidth {
		t.Errorf("详情轨卡片 %v 未落在右边缘 [%.1f, %d] 内", railCard, railLeft, uitest.WindowWidth)
	}
	if composerOpen.X+composerOpen.W > railLeft {
		t.Errorf("展开详情轨后输入栏 %v 越过右轨边界 %.1f", composerOpen, railLeft)
	}
	openMid := composerOpen.X + composerOpen.W/2
	if math.Abs(float64((closedMid-openMid)-inspectorRailWidth/2)) > 4 {
		t.Errorf("展开 300 DIP 右轨后输入栏中心应左移约 150 DIP：closedMid=%.1f openMid=%.1f", closedMid, openMid)
	}

	// 顶栏开关胶囊与「…」按钮垂直居中、互不重叠，且位于系统标题栏按钮左侧。
	toggleBtn, ok := f.tt.Find("收起会话详情")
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
	if toggleBtn.X+toggleBtn.W > moreBtn.X {
		t.Errorf("开关胶囊 %v 与对话操作 %v 发生重叠", toggleBtn, moreBtn)
	}
	if moreBtn.X+moreBtn.W > uitest.WindowWidth-uitest.WindowTitleBar.Right {
		t.Errorf("顶栏按钮 %v 侵入系统标题栏按钮区域", moreBtn)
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
	f.tt.Move(1, 1)
	f.tt.Frame()
	if before := countText("收起会话详情"); before != 1 {
		t.Fatalf("悬停前收起按钮文本数 = %d，期望 1：%q", before, f.tt.Texts())
	}
	f.tt.Move(toggleBtn.X+toggleBtn.W/2, toggleBtn.Y+toggleBtn.H/2)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if after := countText("收起会话详情"); after < 2 {
		t.Fatalf("悬停开关胶囊后未出现提示文本：%q", f.tt.Texts())
	}

	// 校验任务卡内三行状态图标中心水平对齐（误差 <= 1 DIP）。
	doneMark, ok1 := f.tt.Find("已完成")
	progMark, ok2 := f.tt.Find("进行中")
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

	// 再次点击收起，详情轨消失、输入栏恢复居中；手动重新展开后仍能看到任务进度。
	f.click(t, "收起会话详情")
	f.notSee(t, "任务进度")
	composerReclosed, _ := f.tt.Find("消息")
	if math.Abs(float64((composerReclosed.X+composerReclosed.W/2)-closedMid)) > 2 {
		t.Errorf("收起详情轨后输入栏未恢复原中心 %.1f：%v", closedMid, composerReclosed)
	}
	f.click(t, "展开会话详情")
	f.see(t, "收起会话详情", "任务进度")
}

// 清单进度计算：「第几项/共几项」和环形比例与边界处理。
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
	f := newChatFixture(t)
	f.showTurn(t)
	f.push(`"busy":true,` + todoList)
	f.tt.Key(ui.Cmd, ui.KeyF)
	f.tt.Frame()

	// 宽窗下正常展开右轨，顶栏按钮呈激活态。
	f.see(t, "任务进度", "收起会话详情")
	btn, ok := f.tt.AccessByRole(ui.RoleButton, "收起会话详情")
	if !ok || !btn.Expanded || btn.Disabled {
		t.Fatalf("宽窗下顶栏开关状态异常：ok=%v info=%+v", ok, btn)
	}

	// 侧栏展开（280 DIP）并将窗口缩窄到 800：聊天页仅余 519 DIP < 720 DIP，自动隐藏右轨且 findBar 不向左溢出到侧栏区域。
	f.tt.SetSize(800, 860)
	f.notSee(t, "任务进度", "收起会话详情")
	btn, ok = f.tt.AccessByRole(ui.RoleButton, "展开会话详情")
	if !ok || btn.Expanded || !btn.Disabled {
		t.Fatalf("窄窗下顶栏开关应退出激活态并禁用：ok=%v info=%+v", ok, btn)
	}
	findInput, ok := f.tt.AccessByRole(ui.RoleTextField, "在对话中查找")
	if !ok || findInput.Bounds.X < f.shell.width+1 {
		t.Fatalf("窄窗带侧栏时 findBar 向左溢出：ok=%v bounds=%+v side=%v", ok, findInput.Bounds, f.shell.width)
	}

	// 收起侧栏并将窗口设为恰好 720 DIP：聊天主区保留 420 DIP 与 300 DIP 右轨并存，findBar 宽度扣除右轨且不左溢。
	f.shell.hidden = true
	f.tt.SetSize(720, 860)
	f.see(t, "任务进度", "收起会话详情")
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
	f.tt.SetSize(719, 860)
	f.notSee(t, "任务进度", "收起会话详情")
	if btn, ok := f.tt.AccessByRole(ui.RoleButton, "展开会话详情"); !ok || btn.Expanded || !btn.Disabled {
		t.Fatalf("719 DIP 下顶栏开关应退出激活态并禁用：ok=%v info=%+v", ok, btn)
	}

	// 恢复宽窗后自动恢复右轨。
	f.tt.SetSize(1280, 860)
	f.see(t, "任务进度", "收起会话详情")
}

// 已结束普通后台任务不自动弹出右侧轨，但手动展开详情轨后仍保留后台运行卡片与跳转入口。
func TestInspectorRetainsEndedExtraTasksWithoutAutoOpen(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(fmt.Sprintf(`"process":false,"busy":false,"tasks":[{"id":"cmd1","kind":"command","description":"go test ./...","state":"completed","started_at":%d,"ended_at":%d}]`,
		at(14), at(14)+5000))

	// 默认不自动弹出右轨。
	f.see(t, "详情", "展开会话详情")
	f.notSee(t, "后台运行", "查看后台任务")

	// 手动展开后保留后台运行卡片与「查看后台任务」入口，并能跳入列表查看已结束记录。
	f.click(t, "展开会话详情")
	f.see(t, "后台运行", "已结束", "1 个任务已结束", "查看后台任务")
	f.click(t, "查看后台任务")
	f.see(t, "后台任务", "go test ./...", "已完成")
}

// 正在打开（Opening）或载入历史记录（loadingHistory）期间，顶栏详情开关与右侧轨保持一致隐藏。
func TestInspectorToggleHiddenWhileOpeningOrLoadingHistory(t *testing.T) {
	f := newChatFixture(t)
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
	f.notSee(t, "任务进度", "待办 2/3", "详情", "展开会话详情", "收起会话详情")

	// loading_history 结束但条目尚未到齐（historyDue && earlier > 0）时，开关与右轨仍保持隐藏。
	f.push(`"loading_history":false,"earlier":120`)
	f.see(t, locales.ChatLoadingHistory(), "对话操作")
	f.notSee(t, "任务进度", "待办 2/3", "详情", "展开会话详情", "收起会话详情")

	// 条目抵达后恢复显示。
	f.pushItems(`[{"kind":"user","id":"u1","text":"把登录页修好"}]`)
	f.see(t, "待办 2/3", "收起会话详情", "任务进度")

	// 处于 Opening（如断线重开阶段 Conv 仍保留）时，顶栏详情开关与右轨同样同步隐藏。
	src := *f.app.pane.src
	src.Opening = true
	f.app.pane.src = &src
	openingTester := tester.NewWith(func(c *ui.Context) {
		c.SetTheme(widget.Theme(false))
		f.app.View(c)
	}, uitest.WindowWidth, 860, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	uitest.See(t, openingTester, locales.ChatOpening(), "对话操作")
	uitest.NotSee(t, openingTester, "任务进度", "待办 2/3", "详情", "展开会话详情", "收起会话详情")
}

// 进程已死或协同成员仅为协调者/观察者时，右侧轨协同卡片不渲染假转圈。
func TestInspectorSwarmDeadProcessOrNonWorkerNoSpinner(t *testing.T) {
	railSpinnerCount := func(tt *ui.Tester) int {
		railLeft := float32(uitest.WindowWidth) - inspectorRailWidth
		n := 0
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleProgress && a.Now < a.Min && a.Bounds.X >= railLeft {
				n++
			}
		}
		return n
	}

	t.Run("dead_process_no_spinner", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"process":false,"busy":false,"swarm":{"title":"核心重构","workingCount":0,"members":[{"name":"worker-1","role":"worker","status":"working","conversationId":"ag1"}]}`)
		f.click(t, "展开会话详情")
		f.see(t, "后台运行", "已结束", "核心重构", "查看协同工作板")
		if got := railSpinnerCount(f.tt); got != 0 {
			t.Fatalf("进程已死时详情轨不应渲染转圈：count=%d", got)
		}
	})

	t.Run("non_worker_only_no_spinner", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"process":true,"busy":false,"swarm":{"title":"协同观察","workingCount":0,"members":[{"name":"lead","role":"coordinator","status":"working"},{"name":"narrator-1","role":"worker","status":"working"},{"name":"monitor","role":"worker","status":"working"}]}`)
		f.click(t, "展开会话详情")
		f.see(t, "后台运行", "协同观察", "查看协同工作板")
		if got := railSpinnerCount(f.tt); got != 0 {
			t.Fatalf("协调者/观察者成员不应渲染转圈：count=%d", got)
		}
	})

	t.Run("alive_worker_shows_spinner", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"process":true,"busy":false,"swarm":{"title":"协同执行","workingCount":1,"members":[{"name":"worker-1","role":"worker","status":"working","conversationId":"ag1"}]}`)
		f.see(t, "后台运行", "1 运行中", "worker-1", "查看协同工作板")
		if got := railSpinnerCount(f.tt); got != 1 {
			t.Fatalf("进程存活且存在 working worker 时应渲染 1 个转圈：count=%d", got)
		}
	})
}

// 右侧详情轨在 agent_tree 与 todos 共存时展示汇总头「1 代理 · 3/4」及各状态区块，手动收起后隐藏详情区并保留顶栏摘要。
func TestInspectorAgentTreeAndTodosCoexistToggle(t *testing.T) {
	f := newChatFixture(t)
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
		"1 代理 · 3/4", "收起会话详情",
		"任务进度", "后台运行",
		"Go Hub & SSH Transport Adversary", "主会话逐条复跑核验发现", "查看多代理执行树",
		"正在等待子代理 · Go Hub & SSH Transport Adversary · send_message", "18 分", "查看",
	)
	f.notSee(t, "上下文与工作区")

	f.click(t, "收起会话详情")
	f.see(t, "1 代理 · 3/4", "展开会话详情", "正在等待子代理 · Go Hub & SSH Transport Adversary · send_message")
	f.notSee(t, "任务进度", "查看多代理执行树")
}

// 顶栏副标题（新对话按钮态与已有消息文本态）右键均可复制当前工作目录路径。
func TestChatHeaderSubtitleRightClickCopiesCwd(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"cwd":"/home/box/Zeta"`)

	subText := "box · Claude Code · /home/box/Zeta"
	r, ok := f.tt.Find(subText)
	if !ok {
		t.Fatalf("找不到新对话顶栏副标题 %q：%q", subText, f.tt.Texts())
	}
	f.tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	if err := f.tt.ChooseMenuItem(locales.ChatCopyFilePath()); err != nil {
		t.Fatalf("新对话副标题选择右键菜单项失败（菜单=%q）：%v", f.tt.Menu(), err)
	}
	if got := f.tt.Clipboard(); got != "/home/box/Zeta" {
		t.Fatalf("新对话副标题右键复制路径 = %q，期望 /home/box/Zeta", got)
	}

	// 有了消息后副标题退回普通文本，右键同样可复制工作目录路径。
	f.tt.SetClipboard("")
	f.pushItems(`[{"kind":"user","id":"u1","text":"你好"}]`)
	r, ok = f.tt.Find(subText)
	if !ok {
		t.Fatalf("找不到已有消息顶栏副标题 %q：%q", subText, f.tt.Texts())
	}
	f.tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	if err := f.tt.ChooseMenuItem(locales.ChatCopyFilePath()); err != nil {
		t.Fatalf("已有消息副标题选择右键菜单项失败（菜单=%q）：%v", f.tt.Menu(), err)
	}
	if got := f.tt.Clipboard(); got != "/home/box/Zeta" {
		t.Fatalf("已有消息副标题右键复制路径 = %q，期望 /home/box/Zeta", got)
	}
}

// 详情轨「后台运行」里执行树与协同工作板按各自最近开始的根节点排，新的在上。
func TestInspectorNewerOfTreeAndSwarmOnTop(t *testing.T) {
	for _, tc := range []struct {
		name       string
		swarmStart int
		swarmFirst bool
	}{
		{"swarm_newer", 5000, true},
		{"tree_newer", 500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			f.newChat(t)
			f.push(fmt.Sprintf(`"process":true,"busy":false,`+
				`"swarm":{"title":"协同重构","workingCount":0,"members":[{"name":"worker-1","role":"worker","status":"stopped","conversationId":"ag1"}]},`+
				`"agent_tree":{"totalNodes":1,"roots":[`+
				`{"id":"plain","typeName":"research","role":"旧调研","status":"completed","startedAt":1000},`+
				`{"id":"ag1","swarm":true,"status":"stopped","startedAt":%d}]}`, tc.swarmStart))
			f.click(t, "展开会话详情")
			f.see(t, "旧调研", "协同重构")
			tree, _ := f.tt.Access("旧调研")
			swarm, _ := f.tt.Access("协同重构")
			if got := swarm.Bounds.Y < tree.Bounds.Y; got != tc.swarmFirst {
				t.Fatalf("工作板在上=%v，想要 %v（工作板 y=%v，执行树 y=%v）", got, tc.swarmFirst, swarm.Bounds.Y, tree.Bounds.Y)
			}
		})
	}
}
