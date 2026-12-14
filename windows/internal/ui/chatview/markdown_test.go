package chatview

import (
	"math"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestStyleMarkdownThinkingSizes(t *testing.T) {
	tt := tester.New(func(c *ui.Context) {
		var answer, thinking markdown.Theme
		styleMarkdown(c, &answer, &thinking)
		if got := float64(thinking.CodeSize * thinking.FontSize); math.Abs(got-widget.SizeBodyS) > 1e-3 {
			t.Errorf("thinking 代码块字号 = %v DIP，期望 %v", got, widget.SizeBodyS)
		}
		if got := float64(thinking.InlineCodeSize * thinking.FontSize); got < widget.SizeBodyXS-1e-3 {
			t.Errorf("thinking 行内代码字号 = %v DIP，低于最小字号 %v", got, widget.SizeBodyXS)
		}
		if answer.Mark.A == 0 || thinking.Mark.A == 0 {
			t.Errorf("Markdown 查找高亮色 Mark 不应为零值")
		}
		for i, h := range thinking.Headings {
			if h.Weight != widget.WeightMarkdownHeading {
				t.Errorf("thinking Headings[%d].Weight = %d，期望 %d", i, h.Weight, widget.WeightMarkdownHeading)
			}
		}
	}, 200, 100)
	tt.Frame()
}
