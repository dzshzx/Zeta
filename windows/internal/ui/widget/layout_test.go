package widget

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 弹出菜单与触发按钮之间保留 6 DIP 间距，不再因上下 Margin 抵消而零间距粘连。
func TestMenuButtonPopupGap(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Padding(40).Children(func() {
			MenuButton(c, func(tr ui.Element) {
				tr.Label("打开菜单").Size(80, 32)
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

// Menu.Add 传入 Entry{On: true} 时同步无障碍 Checked 状态，供读屏与端到端测试感知已配置态。
func TestMenuEntryOnAccessibility(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Padding(40).Children(func() {
			MenuButton(c, func(tr ui.Element) {
				tr.Label("更多").Size(40, 32)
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

// 卡片内可点击行与不可点击行的文字左缘精确对齐，可点击行相对外框缩进 4 DIP 不盖细边。
func TestGroupClickableAndPlainRowAlign(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		Group(c, "", "", func(l *List) {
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

// SearchField 清除键提示气泡浮在搜索框上边框之上，不压边框；PasswordInput 切换键与输入框等高。
func TestSearchFieldTooltipAndPasswordHeight(t *testing.T) {
	query := "abc"
	secret := "123456"
	show := false
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(80, 20, 20, 20).Gap(16).Children(func() {
			SearchField(c, &query, "搜索")
			PasswordInput(c, "pw", &secret, &show, "密钥", "输入密钥", false)
		})
	}, 400, 300)
	tt.Frame()

	clearBtn, ok := tt.Find("清除")
	if !ok {
		t.Fatalf("未找到清除按钮：%q", tt.Texts())
	}
	tt.Move(clearBtn.X+clearBtn.W/2, clearBtn.Y+clearBtn.H/2)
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

// Tooltip 额外间距辅助确保气泡底边严格高于容器顶边。
func TestTooltipExtraGap(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Padding(80).Children(func() {
			b := ui.ButtonBase(c).Label("操作").Size(80, 32)
			Tooltip(c, b, "额外留白提示", 8)
		})
	}, 400, 300)
	tt.Frame()

	btn, ok := tt.Find("操作")
	if !ok {
		t.Fatal("未找到操作按钮")
	}
	tt.Move(btn.X+btn.W/2, btn.Y+btn.H/2)
	tt.Advance(time.Second)
	tip, ok := tt.Find("额外留白提示")
	if !ok {
		t.Fatalf("未显示提示气泡：%q", tt.Texts())
	}
	if tip.Y+tip.H > btn.Y-8-4 {
		t.Errorf("提示气泡 %v 未让出额外间距（btn=%v）", tip, btn)
	}
}
