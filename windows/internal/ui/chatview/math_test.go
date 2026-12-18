package chatview

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const mathAnswer = "勾股定理：直角三角形里 $a^2 + b^2 = c^2$，斜边是 \\(c = \\sqrt{a^2+b^2}\\)。\n\n" +
	"求和公式：\n\n$$\n\\sum_{i=1}^{n} i = \\frac{n(n+1)}{2}\n$$\n\n" +
	"旋转矩阵：\n\n\\[\nR(\\theta) = \\begin{pmatrix} \\cos\\theta & -\\sin\\theta \\\\ \\sin\\theta & \\cos\\theta \\end{pmatrix}\n\\]\n\n" +
	"写错的 $\\frac{a$ 照原样显示，金额 $4 和 $20 也不是公式。"

func mathItems(*testing.T) []items.Item {
	return []items.Item{
		{Kind: items.User, ID: "u", Text: "讲讲这几个公式"},
		{Kind: items.Answer, ID: "a", Text: mathAnswer},
	}
}

func TestMathRenders(t *testing.T) {
	ch := New()
	ch.SetItems(mathItems(t))
	tt := newTester(t, ch, 900, 1600, false)
	tt.Frame()
	all := strings.Join(tt.Texts(), "\n")
	// 行内公式是文字里的对象（U+FFFC），不再露出 TeX
	for _, want := range []string{"直角三角形里 \uFFFC，斜边是 \uFFFC。", "金额 $4 和 $20 也不是公式"} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in %q", want, all)
		}
	}
	// 块公式画成图，读屏读它的 TeX
	for _, label := range []string{`\sum_{i=1}^{n} i = \frac{n(n+1)}{2}`, `R(\theta) = \begin{pmatrix}`} {
		if !strings.Contains(all, label) {
			t.Errorf("no block math labelled %q in %q", label, all)
		}
	}
	// 排不出的照原文
	if !strings.Contains(all, `\frac{a`) {
		t.Errorf("the broken formula is not shown as TeX: %q", all)
	}
	if strings.Contains(all, "a^2 + b^2") {
		t.Errorf("inline math shown as TeX: %q", all)
	}
	// 块公式在正文那一栏里居中
	text, _ := tt.Find("求和公式：")
	sum, ok := tt.Find(`\sum_{i=1}^{n} i = \frac{n(n+1)}{2}`)
	if mid := text.X + text.W/2; !ok || sum.W <= 0 || abs(sum.X+sum.W/2-mid) > 1 {
		t.Errorf("block math at %+v, not centred in the text column %+v", sum, text)
	}
}

func TestWideMathScrolls(t *testing.T) {
	wide := strings.Repeat(`a_1 + `, 60) + "z"
	ch := New()
	ch.SetItems([]items.Item{{Kind: items.Answer, ID: "a", Text: "开头\n\n$$\n" + wide + "\n$$\n"}})
	tt := newTester(t, ch, 500, 600, false)
	tt.Frame()
	text, _ := tt.Find("开头")
	r, ok := tt.Find(wide)
	if !ok || r.W <= text.W || abs(r.X-text.X) > 1 {
		t.Fatalf("宽公式应从正文左缘开始并可横向滚动：公式 %+v，正文 %+v", r, text)
	}
	tt.Scroll(ui.Point{X: text.X + text.W/2, Y: r.Y + r.H/2}, 150, 0)
	after, _ := tt.Find(wide)
	body, _ := tt.Find("开头")
	if after.X >= r.X || body != text {
		t.Errorf("横向滚动后公式 %+v、正文 %+v，之前为 %+v、%+v", after, body, r, text)
	}
}

func TestCompactDocumentRendersMath(t *testing.T) {
	doc := NewDocument()
	doc.Compact = true
	const blockTex = `x^2 + y^2 = r^2`
	src := "# 标题\n\n行内 $a+b=c$。\n\n$$\n" + blockTex + "\n$$\n"
	tt := tester.New(t, func() {
		c := ui.Current()
		c.SetTheme(widget.Theme(c.Theme().Dark))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			doc.View(src)
		})
	}, 520, 480)
	tt.Frame()
	if doc.theme.FontSize != widget.SizeBodyS {
		t.Fatalf("Compact 字号 = %v，期望 %v", doc.theme.FontSize, widget.SizeBodyS)
	}
	for i, h := range doc.theme.Headings {
		if h.Size != 1 {
			t.Fatalf("Compact 标题 %d 字号倍率 = %v，期望 1", i, h.Size)
		}
	}
	all := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(all, "行内 \uFFFC。") || strings.Contains(all, "a+b=c") {
		t.Fatalf("Compact 文档行内公式未渲染：%q", all)
	}
	if _, ok := tt.AccessByRole(ui.RoleImage, blockTex); !ok {
		t.Fatalf("Compact 文档块公式未渲染：%q", all)
	}
}
