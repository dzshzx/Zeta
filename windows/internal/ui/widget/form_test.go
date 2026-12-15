package widget

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestInputRowBindsLabelAndFocus(t *testing.T) {
	var name, locked string
	tt := tester.New(t, func() {
		Group("", "", func(l *List) {
			l.InputRow("name", &name, "名称", "输入名称", "仅本机可见").AutoFocus()
			l.InputRow("addr", &locked, "地址", "输入地址", "").Disabled(true)
		})
	}, 360, 260)
	tt.Frame()
	tt.Type("demo")
	if name != "demo" || !tt.Focused("名称") || !tt.HasText("仅本机可见") {
		t.Fatalf("输入后名称 %q，焦点 %v，内容 %q", name, tt.Focused("名称"), tt.Texts())
	}
	if field, ok := tt.AccessByRole(ui.RoleTextField, "地址"); !ok || !field.Disabled {
		t.Fatalf("地址输入框不存在或未禁用，找到 %v，禁用 %v", ok, field.Disabled)
	}
}

func TestPasswordFieldKeepsToggleAndLabel(t *testing.T) {
	var value string
	var show bool
	tt := tester.New(t, func() {
		PasswordField("key", &value, &show, "密钥", "输入密钥", "留空不改", false).AutoFocus()
	}, 360, 160)
	tt.Frame()
	tt.Type("demo")
	if _, ok := tt.AccessByRole(ui.RoleTextField, "密钥"); !ok || value != "demo" || !tt.HasText("留空不改") {
		t.Fatalf("密码输入框的读屏名、焦点或说明缺失，找到 %v，内容 %q", ok, tt.Texts())
	}
	if err := tt.Click(locales.AccountsRelayShowKey()); err != nil || !show || !tt.HasText(locales.AccountsRelayHideKey()) {
		t.Fatalf("切换可见状态后，显示 %v，错误 %v", show, err)
	}
}

func TestSelectRowsKeepValueAndMenuAction(t *testing.T) {
	labels := []string{"浅色", "深色"}
	picked := -1
	tt := tester.New(t, func() {
		Group("", "", func(l *List) {
			l.SelectRow("theme", Row{Icon: IconTheme, Title: "主题", Summary: "窗口外观"}, labels, 0, false, func(i int) { picked = i })
			l.SelectRowWithValue("remote", Row{Title: "远程主题"}, "未读取", labels, -1, true, func(int) { t.Error("禁用的菜单触发了选择") })
		})
	}, 360, 280)
	tt.Frame()
	for _, text := range []string{"窗口外观", "浅色", "未读取"} {
		if !tt.HasText(text) {
			t.Fatalf("下拉行缺少 %q，实际内容 %q", text, tt.Texts())
		}
	}
	if remote, ok := tt.AccessByRole(ui.RoleMenuButton, "远程主题"); !ok || !remote.Disabled {
		t.Fatalf("下拉按钮不存在或未禁用，找到 %v，禁用 %v", ok, remote.Disabled)
	}
	button, ok := tt.AccessByRole(ui.RoleMenuButton, "主题")
	if !ok {
		t.Fatal("下拉按钮缺少行标题作为读屏名")
	}
	tt.ClickAt(button.Bounds.Center())
	if err := tt.Click("深色"); err != nil || picked != 1 {
		t.Fatalf("选择深色后索引 %d，错误 %v", picked, err)
	}
}

func TestConfirmCancelsAndAccepts(t *testing.T) {
	open, confirmed := true, 0
	tt := tester.New(t, func() {
		Confirm(&open, "删除记录", "", Action{Label: "删除", Style: Destructive, Run: func() { confirmed++ }})
	}, 520, 320)
	tt.Frame()
	if err := tt.Click(locales.CommonCancel()); err != nil || open || confirmed != 0 {
		t.Fatalf("取消后对话框打开 %v，确认 %d 次，错误 %v", open, confirmed, err)
	}
	tester.Update(tt, func() { open = true })
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if open || confirmed != 1 {
		t.Fatalf("按 Enter 后对话框打开 %v，确认 %d 次", open, confirmed)
	}
}
