package viewstate_test

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/ui"
)

func TestModelUpdateKeepsFocusedInputAndOnlyRefreshesItsWindow(t *testing.T) {
	status := "等待回复"
	builds := 0
	view := func() {
		builds++
		ui.Column().Children(func() {
			ui.Text(viewstate.Bind(func() string { return status }))
			ui.TextInput(ui.NewSignal("")).Label("草稿")
		})
	}
	first := tester.New(t, view, 320, 200)
	second := tester.New(t, view, 320, 200)
	if err := first.Focus("草稿"); err != nil {
		t.Fatal(err)
	}
	first.Type("保留输入")
	tester.Update(first, func() { status = "已收到回复" })
	input, found := first.AccessByRole(ui.RoleTextField, "草稿")
	if builds != 2 || !first.HasText(status) || !first.Focused("草稿") || !found || input.Value != "保留输入" {
		t.Fatalf("回复到达后界面和输入状态：挂载 %d 次，文字 %q", builds, first.Texts())
	}
	second.Frame()
	if !second.HasText("等待回复") {
		t.Fatalf("另一个窗口收到了更新：%q", second.Texts())
	}
}

func TestBindingKeepsItsWindowWhenAnotherSignalChanges(t *testing.T) {
	text := ui.NewSignal("第一段")
	tt := tester.New(t, func() {
		ui.DynamicOn(viewstate.Bind(text.Get), func(part string) { ui.Text(part) })
	}, 320, 200)
	text.Set("第二段")
	tt.Frame()
	if !tt.HasText("第二段") {
		t.Fatalf("文字未随信号更新：%q", tt.Texts())
	}
}
