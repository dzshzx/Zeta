package uitest

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Click 点界面上写着 text 的那处。
func Click(t testing.TB, tt *ui.Tester, text string) {
	t.Helper()
	if err := tt.Click(text); err != nil {
		t.Fatalf("click %q: %v; texts %q", text, err, tt.Texts())
	}
}

// See 核对界面上有 texts 里的每一段字。
func See(t testing.TB, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !tt.HasText(text) {
			t.Errorf("no %q in %q", text, tt.Texts())
		}
	}
}

// NotSee 核对界面上没有 texts 里的任何一段字。
func NotSee(t testing.TB, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if tt.HasText(text) {
			t.Errorf("%q still shown in %q", text, tt.Texts())
		}
	}
}

// Shows：有一处文字正好是 text。
func Shows(tt *ui.Tester, text string) bool {
	_, ok := tt.Find(text)
	return ok
}

// ShowsPrefix：有一段字以 text 开头。
func ShowsPrefix(tt *ui.Tester, text string) bool {
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, text) {
			return true
		}
	}
	return false
}

// ClickButton 点第 n 个（从 0 数）名叫 name 的按钮：同一页上有几个同名的按钮时用。
func ClickButton(t testing.TB, tt *ui.Tester, name string, n int) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Role != ui.RoleButton || a.Name != name {
			continue
		}
		if n == 0 {
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			return
		}
		n--
	}
	t.Fatalf("no button %q", name)
}

// ClickMenuItem 点开着的菜单里名叫 name 的那一项（界面上别处也有同样的字时用）。
func ClickMenuItem(t testing.TB, tt *ui.Tester, name string) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Name == name && (a.Role == ui.RoleMenuItem || a.Role == ui.RoleMenuItemRadio || a.Role == ui.RoleMenuItemCheckBox) {
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			tt.Frame()
			return
		}
	}
	t.Fatalf("菜单里没有 %q", name)
}

// ClickRole 点角色是 role、名字是 name 的那个控件。
func ClickRole(t testing.TB, tt *ui.Tester, role ui.Role, name string) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Role == role && a.Name == name {
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			tt.Frame()
			return
		}
	}
	t.Fatalf("没有名叫 %q 的 %v", name, role)
}

// Press 点无障碍名字是 name 的那个控件（开关、下拉这类，不算同名的一段字）。
func Press(t testing.TB, tt *ui.Tester, name string) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Name == name && a.Role != ui.RoleText {
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			tt.Frame()
			return
		}
	}
	t.Fatalf("没有 %q；%q", name, tt.Texts())
}

// Buttons 是名叫 name 的各个按钮。
func Buttons(tt *ui.Tester, name string) []ui.AccessInfo {
	var out []ui.AccessInfo
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name {
			out = append(out, a)
		}
	}
	return out
}

// Menu 右键写着 row 的那处，在弹出的菜单里选 item。
func Menu(t testing.TB, tt *ui.Tester, row, item string) {
	t.Helper()
	if err := tt.RightClick(row); err != nil {
		t.Fatalf("右键 %q：%v", row, err)
	}
	if err := tt.ChooseMenuItem(item); err != nil {
		t.Fatalf("菜单 %q：%v；有 %q", item, err, tt.Menu())
	}
	tt.Frame()
}

// ClickNamed 点第 n 个（从 0 数）无障碍名字是 name 的控件，不论角色。
func ClickNamed(t testing.TB, tt *ui.Tester, name string, n int) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Name != name {
			continue
		}
		if n == 0 {
			tt.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			return
		}
		n--
	}
	t.Fatalf("no %q", name)
}
