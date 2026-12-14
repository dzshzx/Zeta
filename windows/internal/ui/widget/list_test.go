package widget

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestListRowSummaryClickAndSelectable(t *testing.T) {
	clicked := 0
	tt := tester.New(t, func() {
		Group("", "", func(l *List) {
			l.Row(Row{
				Title:   "Code Reviewer",
				Summary: "子代理 · research · 已运行 7 分 07 秒",
				Arrow:   true,
				OnClick: func() { clicked++ },
			})
			l.Row(Row{
				Title:   "错误信息",
				Summary: "连接已断开",
			})
		})
	}, 600, 300)

	clickRect, ok := tt.Find("子代理 · research · 已运行 7 分 07 秒")
	if !ok {
		t.Fatalf("没找到可点击行的副标题：%q", tt.Texts())
	}
	cx, cy := clickRect.X+clickRect.W/2, clickRect.Y+clickRect.H/2
	tt.MoveTo(ui.Point{X: cx, Y: cy})
	if got := tt.Cursor(); got != s.CursorPointer {
		t.Errorf("悬停在可点击行副标题上光标 = %v，应为 %v", got, s.CursorPointer)
	}
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	if clicked != 1 {
		t.Errorf("点可点击行副标题后触发 %d 次，应为 1", clicked)
	}

	plainRect, ok := tt.Find("连接已断开")
	if !ok {
		t.Fatalf("没找到不可点击行的副标题：%q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: plainRect.X + plainRect.W/2, Y: plainRect.Y + plainRect.H/2})
	if got := tt.Cursor(); got != s.CursorText {
		t.Errorf("悬停在不可点击行副标题上光标 = %v，应为 %v", got, s.CursorText)
	}
}

func TestListRowSummaryMaxLines(t *testing.T) {
	longText := "第一行说明\n第二行说明\n第三行说明\n第四行说明\n第五行说明"
	tt := tester.New(t, func() {
		Group("", "", func(l *List) {
			l.Row(Row{Title: "完整项", Summary: longText})
			l.Row(Row{Title: "限行项", Summary: "限行A\n限行B\n限行C\n限行D\n限行E", SummaryMaxLines: 2})
		})
	}, 400, 400)
	tt.Frame()
	fullRect, ok := tt.Find(longText)
	if !ok {
		t.Fatalf("未找到不限行副标题：%q", tt.Texts())
	}
	limitedRect, ok := tt.Find("限行A\n限行B\n限行C\n限行D\n限行E")
	if !ok {
		t.Fatalf("未找到限行副标题：%q", tt.Texts())
	}
	if fullRect.H <= limitedRect.H {
		t.Errorf("不限行副标题高度 %.1f 应大于限 2 行高度 %.1f", fullRect.H, limitedRect.H)
	}
}

func TestSectionHeadingDoesNotSqueezeHeaderEnd(t *testing.T) {
	longTitle := strings.Repeat("很长的分组标题", 20)
	tt := tester.New(t, func() {
		GroupWith(longTitle, "", func() {
			SmallButton("刷新")
		}, func(l *List) {
			l.Row(Row{Title: "条目"})
		})
	}, 360, 200)
	tt.Frame()
	btnRect, ok := tt.Find("刷新")
	if !ok {
		t.Fatalf("未找到右侧按钮「刷新」：%q", tt.Texts())
	}
	if btnRect.W < 24 || btnRect.X+btnRect.W > 360 {
		t.Errorf("右侧按钮「刷新」位置或宽度异常：rect=%+v", btnRect)
	}
}
