package widget

import (
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMenuButtonPopupGap(t *testing.T) {
	tt := tester.New(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(40)).Children(func() {
			MenuButton(func(tr ui.Element) {
				tr.Label("打开菜单").Style(s.Width(80), s.Height(32))
			}, func(m *Menu) {
				m.Item("第一项")
				m.Item("第二项")
			})
		})
	}, 400, 300)
	tt.Frame()

	trigger, ok := tt.Find("打开菜单")
	if !ok {
		t.Fatal("未找到菜单触发器")
	}
	if err := tt.Click("打开菜单"); err != nil {
		t.Fatalf("点击菜单触发器失败：%v", err)
	}
	tt.Frame()
	first, ok := tt.Find("第一项")
	if !ok {
		t.Fatalf("菜单未展开：%q", tt.Texts())
	}
	// 菜单面板内有 4 DIP 上留白，因此首项顶边到触发器底边距离应 >= 6 + 4 = 10 DIP（之前 Margin(6,0) 抵消后仅 6 DIP）。
	gap := first.Y - (trigger.Y + trigger.H)
	if gap < 9 {
		t.Errorf("菜单首项距触发器过近：gap=%.1f（trigger=%v first=%v）", gap, trigger, first)
	}
}

func TestMenuEntryOnAccessibility(t *testing.T) {
	tt := tester.New(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(40)).Children(func() {
			MenuButton(func(tr ui.Element) {
				tr.Label("更多").Style(s.Width(40), s.Height(32))
			}, func(m *Menu) {
				m.Add(Entry{Label: "已配置项", On: true})
				m.Add(Entry{Label: "普通项"})
			})
		})
	}, 400, 300)
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("点击菜单失败：%v", err)
	}
	tt.Frame()
	var checkedOn, checkedOff, sawOn, sawOff bool
	for _, a := range tt.AccessAll() {
		if a.Role != ui.RoleMenuItem {
			continue
		}
		switch a.Name {
		case "已配置项":
			sawOn, checkedOn = true, a.Checked
		case "普通项":
			sawOff, checkedOff = true, a.Checked
		}
	}
	if !sawOn || !checkedOn {
		t.Fatalf("已配置项未暴露 Checked=true：saw=%v checked=%v", sawOn, checkedOn)
	}
	if !sawOff || checkedOff {
		t.Fatalf("普通项不应暴露 Checked=true：saw=%v checked=%v", sawOff, checkedOff)
	}
}

func TestGroupClickableAndPlainRowAlign(t *testing.T) {
	tt := tester.New(t, func() {
		Group("", "", func(l *List) {
			l.Row(Row{Title: "可点击项", OnClick: func() {}})
			l.Row(Row{Title: "只读项"})
		})
	}, 400, 200)
	tt.Frame()

	btn, ok := tt.Find("可点击项")
	if !ok {
		t.Fatal("未找到可点击行按钮")
	}
	// 卡片外边距为 16 DIP，可点击行应左右各向内缩进 4 DIP（左缘 20 DIP、右缘 400 - 16 - 4 = 380 DIP）。
	if math.Abs(float64(btn.X-20)) > 1 {
		t.Errorf("可点击行左缘 = %.1f，应为 20（卡片 Margin 16 + 行 Margin 4）", btn.X)
	}
	if right := btn.X + btn.W; math.Abs(float64(right-380)) > 1 {
		t.Errorf("可点击行右缘 = %.1f，应为 380（卡片右缘 384 扣去行右 Margin 4），否则会右溢并被 Card.Clip 裁切", right)
	}
	// 内容左缘（btn.X + 12 = 32）应与只读项文字左缘一致。
	plain, ok := tt.Find("只读项")
	if !ok {
		t.Fatal("未找到只读项")
	}
	if math.Abs(float64((btn.X+12)-plain.X)) > 1 {
		t.Errorf("可点击行文字左缘 %.1f 与只读项左缘 %.1f 未对齐", btn.X+12, plain.X)
	}
}

func TestSearchFieldTooltipAndPasswordHeight(t *testing.T) {
	query := "abc"
	secret := "123456"
	show := false
	tt := tester.New(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(80, 20, 20, 20), s.Gap(16)).Children(func() {
			SearchField(&query, "搜索", func() {})
			PasswordInput("pw", &secret, &show, "密钥", "输入密钥", false)
		})
	}, 400, 300)
	tt.Frame()

	clearBtn, ok := tt.Find("清除")
	if !ok {
		t.Fatalf("未找到清除按钮：%q", tt.Texts())
	}
	tt.MoveTo(clearBtn.Center())
	tt.Advance(time.Second)
	// 清除键居中在 34px 搜索框内，顶距搜索框外沿 5 DIP；气泡应明确高于搜索框顶边（clearBtn.Y - 5）。
	boxTop := clearBtn.Y - 5
	tip, ok := tt.AccessByRole(ui.RoleTooltip, "")
	if !ok {
		t.Fatalf("未找到清除键提示气泡：%q", tt.Texts())
	}
	if tip.Bounds.Y+tip.Bounds.H > boxTop-4 {
		t.Errorf("清除键提示气泡 %v 未清晰浮于搜索框顶边 %.1f 之上（clear=%v）", tip.Bounds, boxTop, clearBtn)
	}

	in, ok := tt.Find("密钥")
	if !ok {
		t.Fatal("未找到密码输入框")
	}
	toggle, ok := tt.Find("显示")
	if !ok {
		t.Fatalf("未找到密码切换按钮：%q", tt.Texts())
	}
	if math.Abs(float64(in.H-toggle.H)) > 1 {
		t.Errorf("密码输入框高度 %.1f 与切换按钮高度 %.1f 不一致", in.H, toggle.H)
	}
}

func TestTooltipExtraGap(t *testing.T) {
	tt := tester.New(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(80)).Children(func() {
			b := ui.ButtonBase().Label("操作").Style(s.Width(80), s.Height(32))
			Tooltip(b, "额外留白提示", 8)
		})
	}, 400, 300)
	tt.Frame()

	btn, ok := tt.Find("操作")
	if !ok {
		t.Fatal("未找到操作按钮")
	}
	tt.MoveTo(btn.Center())
	tt.Advance(time.Second)
	tip, ok := tt.Find("额外留白提示")
	if !ok {
		t.Fatalf("未显示提示气泡：%q", tt.Texts())
	}
	if tip.Y+tip.H > btn.Y-8-4 {
		t.Errorf("提示气泡 %v 未让出额外间距（btn=%v）", tip, btn)
	}
}

// 有固定高度的单行控件按自己的高度常量排，文字在里面竖直居中，高度不随字体行高变：
// 测试字体 Noto Sans CJK 的行高比 Windows 的微软雅黑 UI 大，按「上下内边距 + 行高」排的控件在这里会被撑高，
// 与同一行别的控件不齐（密码框曾比旁边的按钮高 2）。
func TestFixedHeightControlsIgnoreLineHeight(t *testing.T) {
	sel := 0
	value, secret, show := "值", "123456", false
	var copiedAt time.Time
	tt := tester.New(t, func() {
		ui.Column().Style(s.Padding(20), s.Gap(10), s.Align(s.Start)).Children(func() {
			SmallButton("小按钮")
			SmallButton("高小按钮", ButtonHeight(ControlLG))
			DialogButton("大按钮", Plain)
			CopyButton(&copiedAt, "复制", "文字", true)
			Segmented("seg", "分段", &sel, "甲", "乙")
			Dropdown(ui.ButtonBase(), "下拉值")
			Input(&value).Label("单行")
			PasswordInput("pw", &secret, &show, "密钥", "", false)
		})
	}, 600, 600)
	tt.Frame()
	for _, want := range []struct {
		name string
		h    float32
	}{
		{"小按钮", ControlSM}, {"高小按钮", ControlLG}, {"大按钮", ControlMD}, {"复制", ControlSM},
		{"甲", ControlSM - 4}, {"下拉值", 30}, {"单行", ControlLG}, {"密钥", ControlLG}, {locales.AccountsRelayShowKey(), ControlLG},
	} {
		got, ok := tt.AccessNamed(want.name)
		if !ok {
			t.Fatalf("找不到 %s：%q", want.name, tt.Texts())
		}
		if math.Abs(float64(got.Bounds.H-want.h)) > 0.5 {
			t.Errorf("%s 高 %.1f，应为 %.1f", want.name, got.Bounds.H, want.h)
		}
	}
}

// 编辑框在挂载后继续跟随业务字段。外部回填不会触发用户输入的 OnChange 或抢走键盘焦点。
func TestFormFieldTracksModelAndSubmits(t *testing.T) {
	var draft, submitted string
	changes := 0
	tt := tester.New(t, func() {
		Input(&draft).OnChange(func() { changes++ }).OnSubmit(func() { submitted = draft }).
			Label("地址").AutoFocus()
	}, 280, 90)
	tt.Type("host")
	tt.Key(0, ui.KeyEnter)
	if draft != "host" || submitted != "host" || changes == 0 {
		t.Fatalf("输入或提交未写回字段，draft=%q, submitted=%q, changes=%d", draft, submitted, changes)
	}
	before := changes
	tester.Update(tt, func() { draft = "new host" })
	field, ok := tt.AccessByRole(ui.RoleTextField, "地址")
	if !ok || field.Value != draft || changes != before || !tt.Focused("地址") {
		t.Fatalf("回填后输入框值=%q，用户编辑次数=%d，焦点=%v", field.Value, changes, tt.Focused("地址"))
	}
}

// 布局只挂载一次，复制按钮仍须在点击、再次点击和超时时逐次切换反馈。
func TestCopyFeedbackUsesWindowClock(t *testing.T) {
	var copiedAt time.Time
	tt := tester.New(t, func() { CopyButton(&copiedAt, "复制内容", "要复制的文本", true) }, 220, 80)
	if err := tt.Click("复制内容"); err != nil {
		t.Fatal(err)
	}
	shown := locales.CommonCopied()
	if got := tt.Clipboard(); got != "要复制的文本" || !tt.HasText(shown) {
		t.Fatalf("点击后剪贴板=%q，按钮文字=%q", got, tt.Texts())
	}
	tt.Advance(time.Second)
	if err := tt.Click(shown); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText(shown) {
		t.Fatalf("第二次复制后反馈提前消失，按钮文字=%q", tt.Texts())
	}
	tt.Advance(copiedFeedback)
	if !tt.HasText("复制内容") || tt.HasText(shown) {
		t.Fatalf("复制反馈到期后按钮文字=%q", tt.Texts())
	}
}

// 分段和开关由原生控件处理键盘与点击，用户回调读取刚选中的值。程序回填只改变控件状态。
func TestChoiceControlsTrackModel(t *testing.T) {
	selected, chosen := 0, -1
	toggle, toggles := false, 0
	tt := tester.New(t, func() {
		ui.Column().Children(func() {
			Segmented("mode", "模式", &selected, "甲", "乙").OnChange(func() { chosen = selected })
			Card(func(l *List) {
				l.SwitchRow("enable", "启用", "", &toggle, false).OnChange(func() { toggles++ })
			})
		})
	}, 320, 160)
	if err := tt.Click("甲"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	if selected != 1 || chosen != 1 {
		t.Fatalf("键盘选择后索引=%d，回调读到=%d", selected, chosen)
	}
	if err := tt.Click("启用"); err != nil {
		t.Fatal(err)
	}
	if !toggle || toggles != 1 {
		t.Fatalf("点击开关后值=%v，回调运行 %d 次", toggle, toggles)
	}
	tester.Update(tt, func() { selected, toggle = 0, false })
	first, foundRadio := tt.AccessByRole(ui.RoleRadio, "甲")
	sw, foundSwitch := tt.AccessByRole(ui.RoleSwitch, "启用")
	if !foundRadio || !first.Checked || !foundSwitch || sw.Checked || chosen != 1 || toggles != 1 {
		t.Fatalf("回填后单选=%v，开关=%v，用户选中的索引=%d，开关回调次数=%d", first.Checked, sw.Checked, chosen, toggles)
	}
}

// 同一档圆钮换成菜单触发器、开关或复制操作后，点击区仍应等大。
func TestFlatButtonVariantsKeepTarget(t *testing.T) {
	var copied time.Time
	tt := tester.New(t, func() {
		ui.Row().Children(func() {
			FlatButton(IconClose, "关闭", FlatSM)
			FlatButtonOf(ui.ButtonBase(), IconMore, "更多", FlatPanel.WithIcon(14))
			FlatToggleButton(IconWrapText, "折行", FlatToolbar, true)
			FlatCopyButton(&copied, "复制内容", func() string { return "正文" }, FlatMD, true)
			SendButton("发送", false)
			StopButton("停止")
		})
	}, 340, 80)
	tt.Frame()
	check := func(label string, want float32, disabled bool) {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || b.Disabled != disabled || b.Bounds.W != want || b.Bounds.H != want {
			t.Errorf("%s 找到 %t，禁用 %t，点击区 %v，期望边长 %v", label, ok, b.Disabled, b.Bounds, want)
		}
	}
	check("关闭", 24, false)
	check("更多", 26, false)
	check("折行", 28, false)
	check("复制内容", 32, false)
	check("发送", 28, true)
	check("停止", 28, false)
	if err := tt.Click("复制内容"); err != nil {
		t.Fatal(err)
	}
	check(locales.CommonCopied(), 32, false)
	tt.Advance(copiedFeedback)
	check("复制内容", 32, false)
}
