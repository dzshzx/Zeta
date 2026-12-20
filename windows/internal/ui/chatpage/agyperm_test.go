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
	f.showTurn(t)
	f.push(`"harness":"agy","reported_model":"gemini-4-neon","mode":{"user":"","process":"auto"},"allow_all":` + allowAll)
	f.link().Took()
	return f
}

func (f *chatFixture) allowAllItem(t *testing.T) ui.AccessInfo {
	t.Helper()
	items := f.itemsByRole(ui.RoleMenuItemCheckBox)
	if len(items) != 1 || items[0].Name != "本对话全部放行" {
		t.Fatalf("勾选项：%+v", items)
	}
	return items[0]
}

// Antigravity 对话的权限菜单：「模式」四项单选，分隔线下「工具放行」一项可勾选的「本对话全部放行」；点它只发 conv.set_allow_all。
func TestAgyModeMenuAllowAll(t *testing.T) {
	f := agyChat(t, `{"on":false,"locked":false}`)
	f.click(t, "权限模式：自动判断")
	f.see(t, "模式", "工具放行", "仅对此对话生效，不修改设置")
	f.notSee(t, "完全放行")
	var modes []string
	for _, a := range f.itemsByRole(ui.RoleMenuItemRadio) {
		modes = append(modes, a.Name)
	}
	if !slices.Equal(modes, []string{"逐项确认", "自动接受编辑", "计划模式", "自动判断"}) {
		t.Fatalf("模式：%q", modes)
	}
	if it := f.allowAllItem(t); it.Checked || it.Disabled {
		t.Fatalf("关着时：%+v", it)
	}
	f.clickMenuItem(t, "本对话全部放行")
	if got := f.sent("conv.set_allow_all"); !slices.Equal(got, []string{`{"allow_all":true,"conv":"w1"}`}) {
		t.Fatalf("打开：%v", got)
	}

	f.push(`"allow_all":{"on":true,"locked":false}`)
	f.see(t, "本对话全部放行")
	f.click(t, "权限模式：自动判断 · 本对话全部放行")
	if it := f.allowAllItem(t); !it.Checked || it.Disabled {
		t.Fatalf("开着时：%+v", it)
	}
	f.clickMenuItem(t, "本对话全部放行")
	if got := f.sent("conv.set_allow_all"); !slices.Equal(got, []string{`{"allow_all":false,"conv":"w1"}`}) {
		t.Fatalf("关掉：%v", got)
	}

	f.push(`"allow_all":{"on":false,"locked":false}`)
	f.click(t, "权限模式：自动判断")
	f.click(t, "计划模式")
	if got := f.sent("conv.mode"); !slices.Equal(got, []string{`{"conv":"w1","value":"plan"}`}) {
		t.Fatalf("模式：%v", got)
	}
}

func TestAgyModeMenuAllowAllLocked(t *testing.T) {
	f := agyChat(t, `{"on":true,"locked":true}`)
	f.see(t, "设置中已全部放行")
	f.click(t, "权限模式：自动判断 · 设置中已全部放行")
	f.see(t, "工具放行")
	f.notSee(t, "仅对此对话生效，不修改设置")
	if it := f.allowAllItem(t); !it.Checked || !it.Disabled {
		t.Fatalf("锁定时：%+v", it)
	}
	f.click(t, "本对话全部放行")
	if got := f.sent("conv.set_allow_all"); len(got) != 0 {
		t.Fatalf("锁定时发了：%v", got)
	}
}

// AGY 动态 configOptions[category="mode"] 与无损 Mode.Native 映射。
func TestAgyDynamicConfigOptionsAndNativeMode(t *testing.T) {
	f := agyChat(t, `{"on":false,"locked":false}`)
	f.push(`"mode":{"user":"auto","process":"auto","shown":"auto","native":"reviewOnly"},"config_options":[{"id":"mode","category":"mode","name":"Mode","current_value":"reviewOnly","options":[{"value":"auto","name":"Auto"},{"value":"reviewOnly","name":"Review Only","description":"Read-only review mode","group":"Custom"}]}]`)
	f.click(t, "权限模式：自动判断 (reviewOnly)")
	f.see(t, "Custom", "Review Only")
	f.clickMenuItem(t, "Review Only")
	if got := f.sent("conv.mode"); !slices.Equal(got, []string{`{"conv":"w1","value":"reviewOnly"}`}) {
		t.Fatalf("选择动态模式：%v", got)
	}
}

func TestModeIconAllowAll(t *testing.T) {
	cases := []struct {
		risk     string
		allowAll *chat.AllowAll
		icon     *ui.SVG
	}{
		{"auto", &chat.AllowAll{On: true}, widget.IconShieldBypass},
		{"plan", &chat.AllowAll{On: true, Locked: true}, widget.IconShieldBypass},
		{"safe", &chat.AllowAll{On: true}, widget.IconShieldBypass},
		{"auto", &chat.AllowAll{}, widget.IconShieldAuto},
		{"plan", nil, widget.IconShieldPlan},
		{"edits", nil, widget.IconShieldEdits},
		{"danger", nil, widget.IconShieldBypass},
		{"safe", nil, widget.IconShieldDefault},
	}
	for _, tc := range cases {
		if icon := modeIcon(tc.risk, tc.allowAll); icon != tc.icon {
			t.Errorf("%s %+v：%v", tc.risk, tc.allowAll, icon)
		}
	}
}

// 还没选过模式时按钮上的字由中枢按工具给：Antigravity 是「默认模式」，Codex 是「照设置」。
func TestUnsetModeLabelByHarness(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"agy","mode":{"user":"","process":""},"allow_all":{"on":false,"locked":false}`)
	f.see(t, "默认模式")
	f.push(`"harness":"codex","mode":{"user":"","process":""},"allow_all":null`)
	f.notSee(t, "默认模式")
}
