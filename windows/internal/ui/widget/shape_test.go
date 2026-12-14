package widget_test

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSurfaceNoTileSeamOnFractionalOffset(t *testing.T) {
	tt := tester.NewWith(t, func() {
		c := ui.Current()
		c.SetTheme(widget.Theme(true))
		k := widget.Of()
		// 高度 4200 超过 mygo 单张掩码上限（4095），强制切瓦片绘制；左边距 395.5 对齐 1280 宽预览里的大卡片起点。
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Window)).Children(func() {
			widget.CardSurface(k).Paint(ui.Box()).Style(s.Margin(20, 0, 0, 395.5), s.Width(770), s.Height(4200))
		})
	}, 1280, 600, ui.TesterOptions{Dark: true})
	tt.Frame()
	img := tt.Image()
	want := img.RGBAAt(500, 200)
	for y := 80; y < 520; y++ {
		for x := 410; x < 1150; x++ {
			if got := img.RGBAAt(x, y); got != want {
				t.Fatalf("大圆角卡片内部 (%d,%d) 颜色为 %v，预期与 (%d,%d) 的 %v 一致（出现瓦片暗缝）", x, y, got, 500, y, want)
			}
		}
	}
}

func TestSurfaceBlurPosition(t *testing.T) {
	widget.SetTranslucent(true)
	t.Cleanup(func() { widget.SetTranslucent(true) })
	tt := tester.NewWith(t, func() {
		c := ui.Current()
		c.SetTheme(widget.Theme(true))
		k := widget.Of()
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Window)).Children(func() {
			// 在右侧放一块红色色块，并在其上方叠一块带毛玻璃的面板
			ui.Box().Style(s.Position(s.Absolute), s.Left(200), s.Top(160), s.Width(120), s.Height(120), s.Background(s.RGB(240, 40, 40)))
			widget.Surface{Shape: widget.ShapeCard, Fill: k.Card.Alpha(0.5), Blur: 16}.
				Paint(ui.Box()).Style(s.Position(s.Absolute), s.Left(180), s.Top(140), s.Width(160), s.Height(160))
		})
	}, 400, 400, ui.TesterOptions{Dark: true})
	tt.Frame()
	img := tt.Image()
	inside := img.RGBAAt(260, 220)
	outside := img.RGBAAt(40, 40)
	if inside.R <= inside.B+20 {
		t.Fatalf("毛玻璃面板中心 (260,220) 颜色 %v 未透出下方红色色块", inside)
	}
	bg := widget.For(true).Window
	if outside.R != bg.R || outside.G != bg.G || outside.B != bg.B {
		t.Fatalf("毛玻璃面板外的背景 (40,40) 颜色 %v 异常", outside)
	}
	tester.Update(tt, func() { widget.SetTranslucent(false) })
	if pixel, want := tt.Image().RGBAAt(260, 220), widget.For(true).Card; pixel.R != want.R || pixel.G != want.G || pixel.B != want.B {
		t.Fatalf("关闭半透明后，面板中心仍透出背景，得到 %v，期望 %v", pixel, want)
	}
}

func TestShapeInnerAndSegment(t *testing.T) {
	outer := widget.Shape{Radii: [4]float32{12, 12, 0, 0}}
	inner := outer.Inner(4)
	want := [4]float32{8, 8, 0, 0}
	if inner.Radii != want {
		t.Fatalf("Inner(4) = %v，预期 %v", inner.Radii, want)
	}
	if got := widget.ShapeMicro.Inner(10).Radii; got != ([4]float32{}) {
		t.Fatalf("Inner 过度内缩时未夹零：%v", got)
	}

	base := widget.Surface{Shape: widget.ShapeCard, Fill: s.RGB(255, 255, 255), Edge: s.RGB(200, 200, 200)}
	if got := base.Segment(true, true); got.OpenTop || got.OpenBottom || got.Shape != widget.ShapeCard {
		t.Fatalf("单段 Segment(true, true) 异常：%+v", got)
	}
	if got := base.Segment(true, false); got.OpenTop || !got.OpenBottom || got.Shape.Radii != ([4]float32{12, 12, 0, 0}) {
		t.Fatalf("首段 Segment(true, false) 异常：%+v", got)
	}
	if got := base.Segment(false, false); !got.OpenTop || !got.OpenBottom || got.Shape.Radii != ([4]float32{}) {
		t.Fatalf("中段 Segment(false, false) 异常：%+v", got)
	}
	if got := base.Segment(false, true); !got.OpenTop || got.OpenBottom || got.Shape.Radii != ([4]float32{0, 0, 12, 12}) {
		t.Fatalf("末段 Segment(false, true) 异常：%+v", got)
	}
}
