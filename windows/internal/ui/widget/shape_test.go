package widget_test

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// TestSurfaceNoTileSeamOnFractionalOffset 核对宽或高超过瓦片上限的大圆角卡片放在小数像素起点时，
// 内部填充颜色完全均匀，不因瓦片拼缝出现 1 像素竖向暗缝。
func TestSurfaceNoTileSeamOnFractionalOffset(t *testing.T) {
	tt := ui.NewTesterWith(func(c *ui.Context) {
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
	tt := ui.NewTesterWith(func(c *ui.Context) {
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

var (
	radiusCallRe = regexp.MustCompile(`\.?Radius\(([^)]*)\)`)
	sizeCallRe   = regexp.MustCompile(`\.Size\(\s*([0-9]+(?:\.[0-9]+)?)\s*,\s*([0-9]+(?:\.[0-9]+)?)\s*\)`)
	heightCallRe = regexp.MustCompile(`\.Height\(\s*([0-9]+(?:\.[0-9]+)?)\s*\)`)
)

// TestNoFixedRadiusInUI 守门：除 widget/shape.go 内部实现、胶囊（RadiusPill）与正圆/半高胶囊外，
// 禁止在 windows/internal/ui 中直接写固定曲率 .Radius(...)（含跨行链式调用），须经 widget.Surface 或 widget.PaintImage 绘制连续圆角。
func TestNoFixedRadiusInUI(t *testing.T) {
	uiRoot := filepath.Clean("..")
	var violations []string
	err := filepath.WalkDir(uiRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(uiRoot, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "widget/shape.go" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			code := stripLineComment(line)
			trimmed := strings.TrimSpace(code)
			// 匹配同行 `.Radius(...)` 或跨行链式调用行首 `Radius(...)`
			for _, m := range radiusCallRe.FindAllStringSubmatchIndex(code, -1) {
				matchText := code[m[0]:m[1]]
				if !strings.HasPrefix(matchText, ".") {
					if m[0] != strings.Index(code, trimmed) || i == 0 || !strings.HasSuffix(strings.TrimSpace(stripLineComment(lines[i-1])), ".") {
						continue
					}
				}
				arg := strings.TrimSpace(code[m[2]:m[3]])
				stmt := chainedStatement(lines, i)
				if isAllowedCircleOrPillRadius(stmt, arg) {
					continue
				}
				violations = append(violations, rel+":"+strconv.Itoa(i+1)+": 禁止非正圆/非胶囊固定圆角 .Radius("+arg+")")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 %s 失败：%v", uiRoot, err)
	}
	if len(violations) > 0 {
		t.Fatalf("发现 %d 处未走连续曲率封装的 .Radius(...) 调用：\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func chainedStatement(lines []string, idx int) string {
	start := idx
	for start > 0 && strings.HasSuffix(strings.TrimSpace(stripLineComment(lines[start-1])), ".") {
		start--
	}
	end := idx
	for end+1 < len(lines) && strings.HasSuffix(strings.TrimSpace(stripLineComment(lines[end])), ".") {
		end++
	}
	var b strings.Builder
	for i := start; i <= end; i++ {
		b.WriteString(stripLineComment(lines[i]))
	}
	return b.String()
}

func stripLineComment(line string) string {
	if idx := strings.Index(line, "//"); idx >= 0 {
		return line[:idx]
	}
	return line
}

func isAllowedCircleOrPillRadius(line, arg string) bool {
	if arg == "RadiusPill" || arg == "widget.RadiusPill" {
		return true
	}
	if strings.HasSuffix(strings.ReplaceAll(arg, " ", ""), "/2") {
		return true
	}
	r, err := strconv.ParseFloat(arg, 64)
	if err != nil || r <= 0 {
		return false
	}
	for _, sm := range sizeCallRe.FindAllStringSubmatch(line, -1) {
		w, errW := strconv.ParseFloat(sm[1], 64)
		h, errH := strconv.ParseFloat(sm[2], 64)
		if errW == nil && errH == nil && math.Abs(min(w, h)-2*r) < 1e-4 {
			return true
		}
	}
	for _, hm := range heightCallRe.FindAllStringSubmatch(line, -1) {
		h, errH := strconv.ParseFloat(hm[1], 64)
		if errH == nil && math.Abs(h-2*r) < 1e-4 {
			return true
		}
	}
	return false
}
