package widget

import (
	"strings"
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

func TestScrollOutputWrapAndPan(t *testing.T) {
	text := strings.Repeat("日志内容与执行步骤 ", 32)
	for _, wrap := range []bool{true, false} {
		tt := tester.New(t, func() {
			ScrollOutput(ScrollPage(), text, wrap, "wrap", "nowrap", s.Padding(6, 12))
		}, 200, 120)
		tt.Frame()
		before, ok := tt.Find(text)
		if !ok {
			t.Fatal("未绘制日志内容")
		}
		tt.Scroll(ui.Point{X: 100, Y: 60}, 80, 0)
		after, ok := tt.Find(text)
		if !ok {
			t.Fatal("滚动后找不到正文")
		}
		if wrap && (after.X != before.X || after.H <= 120) {
			t.Errorf("折行后应竖向滚动：%v → %v", before, after)
		}
		if wrap {
			tt.Scroll(ui.Point{X: 100, Y: 60}, 0, before.H)
			last, ok := tt.Find(text)
			if !ok || last.Y >= before.Y || last.Y+last.H > 120.5 || last.Y+last.H <= 0 {
				t.Errorf("竖向滚动没有露出正文末尾：%v → %v", before, last)
			}
		}
		if !wrap && (after.X >= before.X || after.H >= 120) {
			t.Errorf("不折行时应能横向滚动：%v → %v", before, after)
		}
	}
}
