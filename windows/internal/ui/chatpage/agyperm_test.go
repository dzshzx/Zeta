package chatpage

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// agyChat 是一个 Antigravity 新对话，进程用着自动判断，allowAll 是 conv.state 的 allow_all（JSON）。
func agyChat(t *testing.T, allowAll string) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	f.showTurn(t, false)
	f.push(`"harness":"agy","reported_model":"gemini-4-neon","mode":{"user":"","process":"auto"},"allow_all":` + allowAll)
	f.link().Took()
	return f
}

// menuItems 是开着的菜单里角色是 role 的项。
func (f *chatFixture) menuItems(role ui.Role) []ui.AccessInfo {
	return slices.DeleteFunc(f.tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != role })
}

func (f *chatFixture) allowAllItem(t *testing.T) ui.AccessInfo {
	t.Helper()
	items := f.menuItems(ui.RoleMenuItemCheckBox)
	if len(items) != 1 || items[0].Name != "本对话全部放行" {
		t.Fatalf("勾选项：%+v", items)
	}
	return items[0]
}

// Antigravity 对话的权限菜单：「模式」四项单选，分隔线下「工具放行」一项可勾选的「本对话全部放行」；点它只发 conv.set_allow_all。
func TestAgyModeMenuAllowAll(t *testing.T) {
	f := agyChat(t, `{"on":false,"locked":false}`)
	f.click(t, "自动判断")
	f.see(t, "模式", "工具放行", "仅对此对话生效，不修改设置")
	f.notSee(t, "完全放行")
	var modes []string
	for _, a := range f.menuItems(ui.RoleMenuItemRadio) {
		modes = append(modes, a.Name)
	}
	if !slices.Equal(modes, []string{"逐项确认", "自动接受编辑", "计划模式", "自动判断"}) {
		t.Fatalf("模式：%q", modes)
	}
	if it := f.allowAllItem(t); it.Checked || it.Disabled {
		t.Fatalf("关着时：%+v", it)
	}
	f.click(t, "本对话全部放行")
	if got := f.sent("conv.set_allow_all"); !slices.Equal(got, []string{`{"allow_all":true,"conv":"w1"}`}) {
		t.Fatalf("打开：%v", got)
	}

	// 核心报开着：打勾；再点是关掉
	f.push(`"allow_all":{"on":true,"locked":false}`)
	f.click(t, "自动判断")
	if it := f.allowAllItem(t); !it.Checked || it.Disabled {
		t.Fatalf("开着时：%+v", it)
	}
	f.click(t, "本对话全部放行")
	if got := f.sent("conv.set_allow_all"); !slices.Equal(got, []string{`{"allow_all":false,"conv":"w1"}`}) {
		t.Fatalf("关掉：%v", got)
	}

	// 选模式照旧只发 conv.mode
	f.click(t, "自动判断")
	f.click(t, "计划模式")
	if got := f.sent("conv.mode"); !slices.Equal(got, []string{`{"conv":"w1","value":"plan"}`}) {
		t.Fatalf("模式：%v", got)
	}
}

// 设置里默认工具放行已是全部放行：打勾、灰着，副文字说明，点了不发请求。
func TestAgyModeMenuAllowAllLocked(t *testing.T) {
	f := agyChat(t, `{"on":true,"locked":true}`)
	f.click(t, "自动判断")
	f.see(t, "设置中已全部放行")
	f.notSee(t, "仅对此对话生效，不修改设置")
	if it := f.allowAllItem(t); !it.Checked || !it.Disabled {
		t.Fatalf("锁定时：%+v", it)
	}
	f.click(t, "本对话全部放行")
	if got := f.sent("conv.set_allow_all"); len(got) != 0 {
		t.Fatalf("锁定时发了：%v", got)
	}
}

// Claude Code 对话的菜单不变：六项，没有分组标题和勾选项。
func TestClaudeModeMenuUnchanged(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.replay("turn")
	f.click(t, "逐项确认")
	if n := len(f.menuItems(ui.RoleMenuItemRadio)); n != 6 {
		t.Fatalf("模式 %d 项", n)
	}
	if items := f.menuItems(ui.RoleMenuItemCheckBox); len(items) != 0 {
		t.Fatalf("勾选项：%+v", items)
	}
	f.see(t, "完全放行")
	f.notSee(t, "工具放行")
}

// 按钮样子：开着本对话全部放行时不论风险等级都是完全放行的红色感叹号；关着或没有时按风险等级（跨工具通用）。
func TestModeIconAllowAll(t *testing.T) {
	k := widget.For(false)
	cases := []struct {
		risk     string
		allowAll *chat.AllowAll
		icon     *ui.SVG
		tint     ui.Color
	}{
		{"auto", &chat.AllowAll{On: true}, widget.IconShieldBypass, k.Error},
		{"plan", &chat.AllowAll{On: true, Locked: true}, widget.IconShieldBypass, k.Error},
		{"safe", &chat.AllowAll{On: true}, widget.IconShieldBypass, k.Error},
		{"auto", &chat.AllowAll{}, widget.IconShieldAuto, k.Blue},
		{"plan", nil, widget.IconShieldPlan, k.Cyan},
		{"edits", nil, widget.IconShieldEdits, k.Purple},
		{"danger", nil, widget.IconShieldBypass, k.Error},
		{"safe", nil, widget.IconShieldDefault, ui.Color{}},
	}
	for _, tc := range cases {
		icon, tint := modeIcon(k, tc.risk, tc.allowAll)
		if icon != tc.icon || tint != tc.tint {
			t.Errorf("%s %+v：%v %v", tc.risk, tc.allowAll, icon, tint)
		}
	}
}

// 还没选过模式时按钮上的字由中枢按工具给：Claude Code 是「默认权限」，Antigravity 是「默认模式」。
func TestUnsetModeLabelByHarness(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.see(t, "默认权限")
	f.push(`"harness":"agy","mode":{"user":"","process":""},"allow_all":{"on":false,"locked":false}`)
	f.see(t, "默认模式")
	f.notSee(t, "默认权限")
}
