package uitest

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// 预览图（设了 ZETA_PREVIEW_DIR 时各包的 TestPreviews 画的 PNG，给人看样子）共用的几样。

// Look 是预览图的一种样子：语言和深浅色。
type Look struct {
	Lang string
	Dark bool
}

// Looks 是每个场景画的几种样子：浅色、深色，和浅色的英文（看译文挤不挤、截不截断）。
var Looks = []Look{{"zh-Hans", false}, {"zh-Hans", true}, {"en", false}}

// Suffix 是这种样子的文件名后缀：light、dark、light-en。
func (l Look) Suffix() string {
	s := "light"
	if l.Dark {
		s = "dark"
	}
	if l.Lang != "zh-Hans" {
		s += "-" + l.Lang
	}
	return s
}

// Speak 把取字函数和 tt 换成这种样子的语言。场景按源语言的文字点控件（摆场景前 i18n.SetLocaleFunc(nil)），画之前再换；
// 测试结束时换回源语言。
func (l Look) Speak(t *testing.T, tt *ui.Tester) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return l.Lang })
	tt.SetLocale(l.Lang)
}

// PreviewWidth 是测试窗口的宽。
const PreviewWidth = 1280

// captionButtonWidth 是 Windows 11 一个系统按钮的宽（mygo 的 internal/windows/titlebar.go 同样是 46）。
const captionButtonWidth = 46

// WindowTitleBar 是真窗口里 Context.TitleBar 的数值：最小化、最大化、关闭三个按钮，和标题栏一样高。
var WindowTitleBar = ui.TitleBar{Height: widget.TitleBarHeight, Right: 3 * captionButtonWidth, Bottom: widget.TitleBarHeight}

// WithCaptionButtons 在预览图的右上角按 Windows 11 的样子画出最小化、最大化、关闭三个按钮的示意（正式程序里是系统画的）：
// 46 宽、标题栏那么高，10 见方的字形，浅色是 89% 的黑，深色是白，底是透明的。
func WithCaptionButtons(src *image.RGBA, dark bool) *image.RGBA {
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
	scale := float32(img.Bounds().Dx()) / float32(PreviewWidth)
	ink := color.NRGBA{0, 0, 0, 0xE4}
	if dark {
		ink = color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
	}
	px := func(v float32) int { return int(v*scale + 0.5) }
	dot := func(x, y float32) {
		x0, y0 := px(x), px(y)
		for dx := range max(px(1), 1) {
			for dy := range max(px(1), 1) {
				p := image.Pt(x0+dx, y0+dy)
				draw.Draw(img, image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}, image.NewUniform(ink), image.Point{}, draw.Over)
			}
		}
	}
	const glyph = 10
	right := float32(PreviewWidth)
	cy := float32(widget.TitleBarHeight) / 2
	for i := range 3 {
		cx := right - float32(3-i)*captionButtonWidth + captionButtonWidth/2
		x0, y0 := cx-glyph/2, cy-glyph/2
		step := 1 / scale
		switch i {
		case 0: // 最小化：一横
			for x := x0; x <= x0+glyph; x += step {
				dot(x, cy)
			}
		case 1: // 最大化：方框
			for t := float32(0); t <= glyph; t += step {
				dot(x0+t, y0)
				dot(x0+t, y0+glyph)
				dot(x0, y0+t)
				dot(x0+glyph, y0+t)
			}
		case 2: // 关闭：叉
			for t := float32(0); t <= glyph; t += step {
				dot(x0+t, y0+t)
				dot(x0+t, y0+glyph-t)
			}
		}
	}
	return img
}
