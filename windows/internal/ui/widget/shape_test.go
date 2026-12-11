package widget_test

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// TestSurfaceNoTileSeamOnFractionalOffset 核对宽或高超过瓦片上限的大圆角卡片放在小数像素起点时，
// 内部填充颜色完全均匀，不因瓦片拼缝出现 1 像素竖向暗缝。
func TestSurfaceNoTileSeamOnFractionalOffset(t *testing.T) {
	tt := tester.NewWith(func(c *ui.Context) {
		c.SetTheme(widget.Theme(true))
		k := widget.Of(c)
		// 高度 4200 超过 mygo 单张掩码上限（4095），强制切瓦片绘制；左边距 395.5 对齐 1280 宽预览里的大卡片起点。
		ui.Column(c).Fill().Background(k.Window).Children(func() {
			widget.CardSurface(k).Paint(ui.Box(c)).Margin(20, 0, 0, 395.5).Width(770).Height(4200)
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

// TestSurfaceBlurPosition 核对带 Blur 的 Surface 在非原点位置绘制时，毛玻璃取样和圆角裁切都落在元素自身位置而非左上角。
func TestSurfaceBlurPosition(t *testing.T) {
	widget.SetTranslucent(true)
	t.Cleanup(func() { widget.SetTranslucent(true) })
	tt := tester.NewWith(func(c *ui.Context) {
		c.SetTheme(widget.Theme(true))
		k := widget.Of(c)
		ui.Box(c).Fill().Background(k.Window).Children(func() {
			// 在右侧放一块红色色块，并在其上方叠一块带毛玻璃的面板
			ui.Box(c).Absolute().Left(200).Top(160).Width(120).Height(120).Background(ui.RGB(240, 40, 40))
			widget.Surface{Shape: widget.ShapeCard, Fill: k.Card.Alpha(0.5), Blur: 16}.
				Paint(ui.Box(c)).Absolute().Left(180).Top(140).Width(160).Height(160)
		})
	}, 400, 400, ui.TesterOptions{Dark: true})
	tt.Frame()
	img := tt.Image()
	inside := img.RGBAAt(260, 220)
	outside := img.RGBAAt(40, 40)
	if inside.R <= inside.B+20 {
		t.Fatalf("毛玻璃面板中心 (260,220) 颜色 %v 未透出下方红色色块", inside)
	}
	if outside.R > 30 || outside.G > 30 || outside.B > 30 {
		t.Fatalf("毛玻璃面板外的背景 (40,40) 颜色 %v 异常", outside)
	}
}

// TestShapeInnerAndSegment 核对 Shape.Inner 与 Surface.Segment 保持四角独立与同心递减。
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

	base := widget.Surface{Shape: widget.ShapeCard, Fill: ui.RGB(255, 255, 255), Edge: ui.RGB(200, 200, 200)}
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
