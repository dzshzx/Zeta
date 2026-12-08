package uitest

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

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

// PreviewDir 是预览图写到的目录（环境变量 ZETA_PREVIEW_DIR）；在 -short 且未设目录时跳过当前测试。
// 设了目录或在全量检查下不跳过：各包的预览测试会把每个场景搭一遍，全量检查靠这一遍拦住搭不起来的场景。
func PreviewDir(t testing.TB) string {
	t.Helper()
	dir := os.Getenv("ZETA_PREVIEW_DIR")
	if dir == "" && testing.Short() {
		t.Skip("preview tests run only in full gate or with ZETA_PREVIEW_DIR")
	}
	return dir
}

// SettlePreview 在未生成预览图（dir == ""）时临时开启 ReduceMotion 再推进 d，跳过 60 FPS 逐帧动画光栅化、
// 仍触发终点计时器（如悬停气泡或滚动终点），随后恢复偏好设置；设了 ZETA_PREVIEW_DIR 时照常调用 Advance(d) 跑完整动画。
func SettlePreview(tt *ui.Tester, dir string, d time.Duration) {
	if dir == "" {
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		tt.Advance(d)
		tt.SetPreferences(ui.Preferences{})
		return
	}
	tt.Advance(d)
}

// PreviewLooks 是场景要搭的几种样子：dir 不空时是 looks 的全部（没给时是 Looks），空时只搭第一种。
func PreviewLooks(dir string, looks ...Look) []Look {
	if len(looks) == 0 {
		looks = Looks
	}
	if dir == "" {
		return looks[:1]
	}
	return looks
}

// SavePreview 在 dir 不空时把 img 画出的图编成 PNG 写到 dir 下的 name；dir 为空时不调 img。
func SavePreview(t testing.TB, dir, name string, img func() image.Image) {
	t.Helper()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, img()); err != nil {
		t.Fatalf("preview %s: %v", name, err)
	}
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
