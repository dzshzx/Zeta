package uitest

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// WindowWidth 是测试窗口的宽。
const WindowWidth = 1280

// captionButtonWidth 是 Windows 11 一个系统按钮的宽（mygo 的 internal/windows/titlebar.go 同样是 46）。
const captionButtonWidth = 46

// WindowTitleBar 是真窗口里 Context.TitleBar 的数值：最小化、最大化、关闭三个按钮，和标题栏一样高。
var WindowTitleBar = ui.TitleBar{Height: widget.DesktopBarHeight, Right: 3 * captionButtonWidth, Bottom: widget.DesktopBarHeight}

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
			tt.ClickAt(a.Bounds.Center())
			return
		}
		n--
	}
	t.Fatalf("no button %q", name)
}

// ClickMenuItem 点开着的菜单里名叫 name 的那一项（界面上别处也有同样的字时用）。
func ClickMenuItem(t testing.TB, tt *ui.Tester, name string) {
	t.Helper()
	if err := ChooseMenuItem(tt, name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

// ClickRole 点角色是 role、名字是 name 的那个控件。
func ClickRole(t testing.TB, tt *ui.Tester, role ui.AccessRole, name string) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Role == role && a.Name == name {
			tt.ClickAt(a.Bounds.Center())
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
			tt.ClickAt(a.Bounds.Center())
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

// ImageBounds 按无障碍节点顺序返回聊天中各张图片的位置。
func ImageBounds(tt *ui.Tester) []ui.Rect {
	var out []ui.Rect
	label := locales.ChatImage()
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleImage && a.Name == label {
			out = append(out, a.Bounds)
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
	if err := ChooseMenuItem(tt, item); err != nil {
		t.Fatalf("菜单 %q：%v；有 %q", item, err, MenuItems(tt))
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
			tt.ClickAt(a.Bounds.Center())
			return
		}
		n--
	}
	t.Fatalf("no %q", name)
}

// Option 取列表中真正接收选择的选项。mygo 会把外层行与内层选项都报告为 ListItem。
func Option(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleListItem && a.Name == name && a.Selectable {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

// CheckDialogButtons 校验按钮角色和未裁剪的完整边界。无障碍树中的 Bounds 可能只剩按钮露出的部分。
func CheckDialogButtons(t testing.TB, tt *ui.Tester, labels ...string) {
	t.Helper()
	panel, ok := tt.AccessByRole(ui.RoleDialog, "")
	if !ok {
		t.Fatal("dialog not found")
	}
	for _, label := range labels {
		_, button := tt.AccessByRole(ui.RoleButton, label)
		r, found := tt.Find(label)
		if !button || !found || r.Empty() || r.Intersect(panel.Bounds) != r {
			t.Fatalf("button %q %v is not fully inside dialog %v", label, r, panel.Bounds)
		}
	}
}
