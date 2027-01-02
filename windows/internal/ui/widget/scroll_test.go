package widget

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestScrollStripKeepsControlsAboveTrack(t *testing.T) {
	var strip, button ui.Element
	clicked := false
	tt := tester.New(t, func() {
		ui.Current().SetTheme(Theme(false))
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			strip = ScrollStrip().Children(func() {
				button = ui.ButtonBase().Style(s.Width(180), s.Height(32), s.NoShrink(true)).OnClick(func() { clicked = true })
			})
		})
	}, 120, 100)
	tt.Frame()
	b := button.Bounds()
	if gap := strip.Bounds().H - b.H; gap < ScrollbarTrack {
		t.Fatalf("滑轨占用按钮下缘，留白 %.1f", gap)
	}
	tt.ClickAt(ui.Point{X: 40, Y: b.Y + b.H - 1})
	if !clicked {
		t.Fatal("按钮下缘被滑轨拦截")
	}
	tt.Resize(240, 100)
	tt.Frame()
	if strip.Bounds().H != b.H {
		t.Fatalf("内容放得下时仍有滑轨留白 %v", strip.Bounds())
	}
}
