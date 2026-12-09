package chatpage

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func init() {
	chatScenes["turn-long-images"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		imgData := base64.StdEncoding.EncodeToString(picture(240, 340, color.NRGBA{235, 241, 248, 255}, color.NRGBA{214, 226, 238, 255}))
		steps := make([]items.Step, 0, 7)
		for i := 1; i <= 6; i++ {
			steps = append(steps, items.Step{
				Kind:   items.Tool,
				ID:     fmt.Sprintf("img-%d", i),
				Name:   "read_file",
				Icon:   "file",
				Title:  fmt.Sprintf("读取图片 %d", i),
				Status: items.ToolSuccess,
				Images: []items.Image{{Kind: items.Inline, Key: fmt.Sprintf("img-%d", i), Data: imgData}},
			})
		}
		steps = append(steps, items.Step{
			Kind:      items.Tool,
			ID:        "cmd-7",
			Name:      "run_command",
			Icon:      "terminal",
			Title:     "Inspect formulas in salary template",
			Status:    items.ToolRunning,
			StartedAt: now.Add(-6 * time.Second).UnixMilli(),
		})
		raw, err := json.Marshal([]items.Item{
			{Kind: items.User, ID: "u1", Text: "核对工资模板公式"},
			{Kind: items.Work, ID: "w1", Steps: steps},
		})
		if err != nil {
			t.Fatal(err)
		}
		f.push(`"busy":true,"process":true`)
		f.pushItems(string(raw))
	}
	chatScenes["turn-subagent-queue"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		subStarted := now.Add(-24 * time.Second).UnixMilli()
		f.pushItems(`[{"kind":"answer","id":"a1","text":"移动端已核对清楚，还在等桌面端的调研结果。"}]`)
		f.push(fmt.Sprintf(`"process":true,"busy":true,"key":"k-tree","queued":[{"uuid":"q1","text":"用cbm+rg完整排查"}],`+
			`"tasks":[{"id":"sub-win","kind":"agent","type":"local_agent","description":"Windows Desktop Researcher","started_at":%d,"state":"running"}],`+
			`"agent_tree":{"totalNodes":2,"activeCount":1,"activeLabel":"Windows Desktop Researcher","activeAction":"Read hub.go","roots":[{"id":"sub-win","status":"running"}]}`, subStarted))
	}
	// 满载附着托盘场景：后台任务 + 待办清单 + 排队消息 + 系统运行状态同时存在，验证单托盘 + 单底座视觉收口。
	chatScenes["dock-full-load"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		f.pushItems(`[{"kind":"user","id":"u1","text":"继续收敛桌面端底部输入区"},{"kind":"answer","id":"a1","text":"已将后台任务、待办清单、排队消息与运行状态收口到单一无阴影附着托盘内。"}]`)
		f.push(`"process":true,"busy":true,"status":"正在压缩上下文",` +
			`"tasks":[{"id":"cmd1","kind":"command","description":"go test ./windows/...","state":"running"}],` +
			`"todos":[{"key":"todo-1","content":"收敛侧栏色阶","active_form":"正在收敛侧栏色阶","status":"completed"},` +
			`{"key":"todo-2","content":"重构底部 Dock","active_form":"正在重构底部 Dock","status":"in_progress"},` +
			`{"key":"todo-3","content":"实机验收","active_form":"正在实机验收","status":"pending"}],` +
			`"queued":[{"uuid":"q1","text":"完成后跑全量检查"}]`)
	}
}

// longChat 推来一段翻不完一屏的对话（20 轮），等跟到底部的动画走完。
func (f *chatFixture) longChat() {
	var rows []string
	for i := range 20 {
		rows = append(rows, fmt.Sprintf(`{"kind":"user","id":"u%d","text":"第 %d 个问题"},`+
			`{"kind":"answer","id":"a%d","text":"第 %d 个回答\n\n第二段\n\n第三段","streaming":false}`, i, i+1, i, i+1))
	}
	f.link().Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[` + strings.Join(rows, ",") + `]}`)
	f.push(`"session":"s0"`)
	f.tt.Advance(2 * time.Second)
}

// 往上翻看历史时输入栏上方出「回到底部」，点了回到最新一条、接着跟随新内容；在底部时没有它。
func TestBackToBottom(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.longChat()
	if f.shows("回到底部") {
		t.Fatal("在底部时就有「回到底部」")
	}
	list, ok := f.tt.Find("对话内容")
	if !ok {
		t.Fatal("没有聊天列表")
	}
	f.tt.Scroll(list.X+list.W/2, list.Y+list.H/2, 0, -3000)
	f.tt.Advance(time.Second)
	button, ok := f.tt.Find("回到底部")
	if !ok {
		t.Fatalf("往上翻了没有「回到底部」：%q", f.tt.Texts())
	}
	// 浮在列表底边、横着居中，在输入栏上面
	composer, _ := f.tt.Find("消息")
	if mid := button.X + button.W/2; mid < list.X+list.W/2-2 || mid > list.X+list.W/2+2 {
		t.Errorf("「回到底部」在 %v，列表在 %v：要横着居中", button, list)
	}
	if button.Y+button.H > composer.Y {
		t.Errorf("「回到底部」在 %v，输入框在 %v：要在输入栏上面", button, composer)
	}
	// 翻上去以后来了新内容：不跟着走，按钮还在
	f.link().Push(`{"type":"conv.items","conv":"w1","at":40,"remove":0,"items":[{"kind":"user","id":"u99","text":"新的问题"}]}`)
	f.tt.Advance(time.Second)
	if !f.shows("回到底部") {
		t.Fatal("来了新内容按钮没了")
	}
	f.click(t, "回到底部")
	f.tt.Advance(time.Second)
	if f.shows("回到底部") {
		t.Fatal("点了以后没回到底部")
	}
	if !f.app.pane.list.AtEnd() {
		t.Fatal("列表不在底部")
	}
	// 恢复跟随：再来新内容照样跟到底
	f.link().Push(`{"type":"conv.items","conv":"w1","at":41,"remove":0,"items":[{"kind":"answer","id":"a99","text":"新的回答\n\n一\n\n二\n\n三","streaming":false}]}`)
	f.tt.Advance(time.Second)
	if f.shows("回到底部") || !f.app.pane.list.AtEnd() {
		t.Fatal("回到底部以后不再跟随新内容")
	}
}

// 一轮里 15 秒没有新动静时等待行后面写「已等待 N 秒」，每秒走；核心推来新的最近活动时刻就重新算，等你回应时、答完了不写。
func TestIdleHint(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,"last_activity":1000`)
	f.see(t, "等待模型响应")
	f.tt.Advance(14 * time.Second)
	f.notSee(t, "已等待")
	f.tt.Advance(time.Second)
	f.see(t, "等待模型响应 · 已等待 15 秒")
	f.tt.Advance(5 * time.Second)
	f.see(t, "等待模型响应 · 已等待 20 秒")
	// 有了新输出：重新算
	f.push(`"last_activity":21000`)
	f.notSee(t, "已等待")
	// 核心的一句后面照样写
	f.push(`"status":"正在压缩上下文"`)
	f.tt.Advance(16 * time.Second)
	f.see(t, "正在压缩上下文 · 已等待 16 秒")
	// 等你回应时不写；答完以后从那时重新算
	f.push(`"status":"","prompts":[{"kind":"permission","request_id":"p1","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`)
	f.tt.Advance(30 * time.Second)
	f.notSee(t, "已等待")
	f.push(`"prompts":[]`)
	f.notSee(t, "已等待")
	f.tt.Advance(15 * time.Second)
	f.see(t, "等待模型响应 · 已等待 15 秒")
	// 答完了不写，下一轮从头算
	f.push(`"busy":false`)
	f.notSee(t, "已等待", "等待模型响应")
	f.push(`"busy":true`)
	f.tt.Advance(10 * time.Second)
	f.notSee(t, "已等待")
}

// 后台子代理要的确认写明是哪个子代理（核心按发起它的 Agent 调用填的说明）；没有说明时写「后台子代理」，主对话的不写。
func TestSubagentPermissionNamesTheAgent(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	perm := func(extra string) string {
		return `"busy":true,"prompts":[{"kind":"permission","request_id":"p1","tool_name":"Bash",` +
			`"input":{"command":"go test ./...","description":"跑测试"},"notice":""` + extra + `}]`
	}
	f.push(perm(`,"agent_id":"a1","agent_label":"检查测试覆盖"`))
	f.see(t, "允许这次操作？", "来自子代理：检查测试覆盖")
	f.push(perm(`,"agent_id":"a1"`))
	f.see(t, "来自子代理：后台子代理")
	f.push(perm(""))
	f.see(t, "允许这次操作？")
	f.notSee(t, "来自子代理")
}

// 用量弹出框的上下文一节：进度条随程度变色（同输入栏的圆环），说明按程度写，带自动压缩点占窗口的比例、压缩次数和「模型 · 思考强度」。
func TestUsageContextSection(t *testing.T) {
	for _, c := range []struct {
		name, usage string
		see         []string
		notSee      []string
		button      string
	}{
		{"实测", `"context_tokens":42000,"context_window":200000,"model":"claude-opus-5-5","applied_effort":"high","auto_compact":true,` +
			`"compact_at":167000,"compactions":2,"fraction":0.21,"compact_fraction":0.835,"level":"normal"`,
			[]string{"42K / 200K · 21.0%", "Opus 5.5 · 思考 高", "自动压缩 167K（83%） · 已压缩 2 次"},
			[]string{"实测", "估算", "接近上限"}, "上下文 21%"},
		{"估算", `"context_tokens":42000,"context_window":200000,"context_estimated":true,"fraction":0.21,"level":"normal"`,
			[]string{"估算值"}, []string{"自动压缩", "已压缩", "思考 "}, "上下文 21%"},
		{"快满了", `"context_tokens":190000,"context_window":200000,"auto_compact":true,"compact_at":167000,"fraction":0.95,"compact_fraction":0.835,"level":"critical"`,
			[]string{"接近上限，即将自动压缩", "自动压缩 167K（83%）"}, nil, "上下文 95%"},
		{"关了自动压缩", `"context_tokens":120000,"context_window":200000,"auto_compact":false,"fraction":0.6,"level":"warning"`,
			[]string{"自动压缩已关"}, []string{"自动压缩 167K"}, "上下文 60%"},
		{"关了自动压缩又快满了", `"context_tokens":190000,"context_window":200000,"auto_compact":false,"fraction":0.95,"level":"critical"`,
			[]string{"接近上限，请手动压缩"}, nil, "上下文 95%"},
		{"还没发", ``, []string{"首轮后显示"}, []string{"实测"}, "上下文"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newChatFixture(t)
			f.newChat(t)
			sep := ""
			if c.usage != "" {
				sep = ","
			}
			f.push(`"usage":{` + c.usage + sep + `"total":{}}`)
			f.click(t, c.button)
			f.see(t, c.see...)
			f.notSee(t, c.notSee...)
		})
	}
}

// 弹出框里上下文的进度条和输入栏的圆环按同一个规则变色：快满了红、该注意了黄、平时是主色。看条子左端填上的那一段的颜色。
func TestUsageBarFollowsLevel(t *testing.T) {
	k := widget.For(false)
	for level, want := range map[usage.Level]ui.Color{usage.LevelNormal: k.Primary, usage.LevelWarning: k.Warning, usage.LevelCritical: k.Error} {
		t.Run(string(level), func(t *testing.T) {
			f := newChatFixture(t)
			f.newChat(t)
			f.push(`"usage":{"context_tokens":150000,"context_window":200000,"fraction":0.75,"level":"` + string(level) + `","total":{}}`)
			f.click(t, "上下文 75%")
			r, ok := f.tt.Find("上下文用量")
			if !ok {
				t.Fatalf("没有进度条：%q", f.tt.Texts())
			}
			// 测试器的像素比是 1，Find 给的 DIP 和画面的像素一一对应；离开圆角取左边一点、竖着的中间
			got := f.tt.Image().RGBAAt(int(r.X+r.W/4), int(r.Y+r.H/2))
			if got.R != want.R || got.G != want.G || got.B != want.B {
				t.Errorf("条子是 %v，要 %v", got, want)
			}
		})
	}
}

// 底部运行状态条展示具体占用原因与秒表，排队条呼应等待对象；
// 屏内工作组可见或上方 taskStrip 覆盖同一来源时抑制重复播报，并将秒表透出到 taskStrip 行尾。
func TestTurnActivityStatusBarAndQueueNote(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	started := now.Add(-6 * time.Second).UnixMilli()
	f.push(`"busy":true,"queued":[{"uuid":"q1","text":"查一下全部Agent"}]`)
	f.pushItems(fmt.Sprintf(`[{"kind":"work","id":"w1","steps":[`+
		`{"kind":"tool","id":"t1","name":"read_file","icon":"file","title":"读取 AGENTS.md","status":"success"},`+
		`{"kind":"tool","id":"t2","name":"run_command","icon":"terminal","title":"跑单测","status":"running","started_at":%d}`+
		`]}]`, started))
	// 工作组就在视口内：消息流本身显示运行步骤与秒表，排队条保留 QueueNote，底部不重复播报「正在执行第 2 步」与「定位」。
	f.see(t, "正在处理第 2 步 · 跑单测", "6 秒", "· 等待当前命令完成后发送")
	f.notSee(t, "正在执行第 2 步 · 跑单测", "定位")

	// 工具完成、主代理说完话后挂着等子代理：上方 taskStrip 已展示执行树，底部抑制重复状态条并把秒表透出到 taskStrip 行尾。
	subStarted := now.Add(-18 * time.Second).UnixMilli()
	f.pushItems(`[{"kind":"answer","id":"a1","text":"正在等子代理回报。"}]`)
	f.push(fmt.Sprintf(`"process":true,"busy":true,"key":"k-tree","queued":[{"uuid":"q1","text":"查一下全部Agent"}],`+
		`"tasks":[{"id":"sub-win","kind":"agent","type":"local_agent","description":"Windows Desktop Researcher","started_at":%d,"state":"running"}],`+
		`"agent_tree":{"totalNodes":2,"activeCount":1,"activeLabel":"Windows Desktop Researcher","activeAction":"Read hub.go","roots":[{"id":"sub-win","status":"running"}]}`, subStarted))
	f.see(t, "多代理执行树 · 1 项运行中", "Windows Desktop Researcher · Read hub.go", "18 秒", "· 等待后台子代理完成后发送")
	f.notSee(t, "正在等待子代理 · Windows Desktop Researcher · Read hub.go")
	f.link().Took()
	f.click(t, "查看执行树")
	got := f.sent(coreapi.MethodConvAgentTree)
	if len(got) == 0 || !strings.Contains(got[0], `"watch":true`) {
		t.Fatalf("点击执行树条应打开执行树并订阅 conv.agent_tree：%v", got)
	}
}

// 覆盖首帧无闪烁及 6 种忙碌场景的状态条去重与防漏报行为。
func TestChatStatusDeduplicationScenarios(t *testing.T) {
	// 1. TurnPrompt 且下方已弹出 promptCard：抑制重复「等待确认」状态条。
	t.Run("prompt_dedup", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"busy":true,"status":"正在等你确认","prompts":[{"kind":"permission","request_id":"p1","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`)
		f.see(t, "允许这次操作？")
		f.notSee(t, "正在等你确认")
	})

	// 2. TurnTargetWork 首帧未布局无闪烁（默认跟底视为可见 -> 抑制），滚动离开工作组后浮现定位条并保留回到底部按钮。
	t.Run("work_visible_and_offscreen", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		var rows []string
		for i := range 18 {
			rows = append(rows, fmt.Sprintf(`{"kind":"user","id":"u%d","text":"问题 %d"},{"kind":"answer","id":"a%d","text":"回答 %d\n\n第二段\n\n第三段"}`, i, i, i, i))
		}
		started := now.Add(-9 * time.Second).UnixMilli()
		rows = append(rows, fmt.Sprintf(`{"kind":"work","id":"w-tail","steps":[`+
			`{"kind":"tool","id":"t1","name":"Read","icon":"file","title":"读取 main.go","status":"success"},`+
			`{"kind":"tool","id":"t2","name":"Bash","icon":"terminal","title":"运行集成测试","status":"running","started_at":%d}]}`, started))
		f.push(`"busy":true`)
		f.pushItems(`[` + strings.Join(rows, ",") + `]`)
		// 首帧与跟底后都不重复显示底部运行状态条
		f.notSee(t, "正在执行第 2 步 · 运行集成测试", "定位")
		f.tt.Advance(time.Second)
		f.tt.Frame()
		f.notSee(t, "正在执行第 2 步 · 运行集成测试", "定位")

		// 往上翻滚出末尾工作组：底部应出现运行状态条（带「定位」与 9 秒）且同时保留「回到底部」浮动按钮。
		list, ok := f.tt.Find("对话内容")
		if !ok {
			t.Fatal("找不到对话内容列表")
		}
		f.tt.Scroll(list.X+list.W/2, list.Y+list.H/2, 0, -3000)
		f.tt.Advance(time.Second)
		f.tt.Frame()
		f.see(t, "正在执行第 2 步 · 运行集成测试", "定位", "回到底部")
	})

	// 3. TurnTargetSwarm 且 Swarm.Members 渲染了 taskStrip：抑制重复状态条并透出秒表。
	t.Run("swarm_dedup_with_elapsed", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		started := now.Add(-12 * time.Second).UnixMilli()
		f.pushItems(`[{"kind":"answer","id":"a1","text":"协同中。"}]`)
		f.push(fmt.Sprintf(`"process":true,"busy":true,"tasks":[{"id":"ag1","kind":"agent","started_at":%d,"state":"running"}],`+
			`"swarm":{"title":"核心重构","workingCount":1,"members":[{"name":"worker-1","status":"working"}]}`, started))
		f.see(t, "12 秒")
		f.notSee(t, "正在等待协同成员")
	})

	// 4. TurnTargetSwarm 但 Swarm.Members 为空（taskStrip 未渲染）：不能漏报，应展示状态条。
	t.Run("swarm_empty_members_no_drop", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.pushItems(`[{"kind":"answer","id":"a1","text":"协同中。"}]`)
		f.push(`"process":false,"busy":true,"swarm":{"title":"核心重构","workingCount":1,"members":[]}`)
		f.see(t, "正在等待协同成员 · 核心重构")
	})

	// 5. TurnTargetTasks 且 taskStrip 已渲染：抑制重复状态条并透出实时秒表到 taskStrip 行尾。
	t.Run("tasks_dedup_with_elapsed", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		started := now.Add(-11 * time.Second).UnixMilli()
		f.pushItems(`[{"kind":"answer","id":"a1","text":"等待命令。"}]`)
		f.push(fmt.Sprintf(`"process":true,"busy":true,"tasks":[{"id":"cmd1","kind":"command","description":"go build","started_at":%d,"state":"running"}]`, started))
		f.see(t, "后台任务 · 1 个在运行", "go build", "11 秒")
		f.notSee(t, "正在等待后台命令")
	})

	// 6. TurnSystem（如压缩上下文）：无重复承载物，照常显示。
	t.Run("system_status_shown", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"busy":true,"status":"正在压缩上下文"`)
		f.see(t, "正在压缩上下文")
	})
}

// 满载附着托盘（后台任务 + 待办清单 + 排队消息 + 运行状态）与底座紧凑衔接、无底角悬空缝隙、总高度受控。
func TestComposerDockTrayFullLoadGeometry(t *testing.T) {
	f := newChatFixture(t)
	chatScenes["dock-full-load"](t, f)
	f.tt.Frame()

	taskRow, ok := f.tt.Find("查看后台任务")
	if !ok {
		t.Fatalf("找不到后台任务行：%q", f.tt.Texts())
	}
	todoRow, ok := f.tt.Find("展开任务清单")
	if !ok {
		t.Fatalf("找不到待办清单行：%q", f.tt.Texts())
	}
	statusRow, ok := f.tt.Find("正在压缩上下文")
	if !ok {
		t.Fatalf("找不到运行状态行：%q", f.tt.Texts())
	}
	composerInput, ok := f.tt.Find("消息")
	if !ok {
		t.Fatalf("找不到输入栏：%q", f.tt.Texts())
	}
	// 各段收在单一托盘内，段间仅 1px Divider，不再出现独立 6px 外边距与 28px 圆角叠加空隙。
	if gap := todoRow.Y - (taskRow.Y + taskRow.H); gap < 0 || gap > 2 {
		t.Errorf("托盘内后台任务行与待办清单行间距 %.1f 异常（期望 1px Divider）", gap)
	}
	// 满载托盘顶部到输入栏顶部总高度远低于重构前的叠罗汉（185 DIP）。
	trayTotal := composerInput.Y - taskRow.Y
	if trayTotal > 195 {
		t.Errorf("满载托盘高度 %.1f 偏高，未实现紧凑收口", trayTotal)
	}
	// 托盘底段（运行状态行）紧贴底座顶边，无大间隙断层。
	if gap := composerInput.Y - (statusRow.Y + statusRow.H); gap > 30 {
		t.Errorf("托盘末行到底座输入区间距 %.1f 过大，疑似未贴合底座", gap)
	}
	// 校验托盘水平居中于主底座（左右对称内缩，绝不偏右悬空）。
	composerMid := composerInput.X + composerInput.W/2
	trayMid := taskRow.X + taskRow.W/2
	if diff := trayMid - composerMid; diff < -2 || diff > 2 {
		t.Errorf("托盘中点 %.1f 未与主底座中点 %.1f 对齐（taskRow=%v composerInput=%v）", trayMid, composerMid, taskRow, composerInput)
	}
	// 校验托盘左右边框与底座顶角衔接处像素连续（无窗口底色悬空缝隙）。
	img := f.tt.Image()
	bg := widget.For(false).Window
	trayLeftX := int(taskRow.X) + 2
	trayRightX := int(taskRow.X+taskRow.W) - 2
	seamStartY := int(statusRow.Y + statusRow.H)
	seamEndY := int(composerInput.Y)
	for _, x := range []int{trayLeftX, trayRightX} {
		for y := seamStartY; y < seamEndY; y++ {
			p := img.RGBAAt(x, y)
			if p.R == bg.R && p.G == bg.G && p.B == bg.B {
				t.Fatalf("托盘与底座衔接处 (%d,%d) 出现窗口底色透缝 %v（期望托盘/底座连续衔接）", x, y, p)
			}
		}
	}
}
