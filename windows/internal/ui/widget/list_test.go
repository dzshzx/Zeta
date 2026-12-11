package widget

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

// 可点击的列表行点在副标题上照常触发点击、鼠标显示手形光标；不可点击的行保留副标题可选中复制。
func TestListRowSummaryClickAndSelectable(t *testing.T) {
	clicked := 0
	tt := tester.New(func(c *ui.Context) {
		Group(c, "", "", func(l *List) {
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
	tt.Move(cx, cy)
	if got := tt.Cursor(); got != ui.CursorPointer {
		t.Errorf("悬停在可点击行副标题上光标 = %v，应为 %v", got, ui.CursorPointer)
	}
	tt.ClickAt(cx, cy)
	if clicked != 1 {
		t.Errorf("点可点击行副标题后触发 %d 次，应为 1", clicked)
	}

	plainRect, ok := tt.Find("连接已断开")
	if !ok {
		t.Fatalf("没找到不可点击行的副标题：%q", tt.Texts())
	}
	tt.Move(plainRect.X+plainRect.W/2, plainRect.Y+plainRect.H/2)
	if got := tt.Cursor(); got != ui.CursorText {
		t.Errorf("悬停在不可点击行副标题上光标 = %v，应为 %v", got, ui.CursorText)
	}
}

// SummaryMaxLines 为 0 时副标题不限行，设正数时按指定行数截断。
func TestListRowSummaryMaxLines(t *testing.T) {
	longText := "第一行说明\n第二行说明\n第三行说明\n第四行说明\n第五行说明"
	tt := tester.New(func(c *ui.Context) {
		Group(c, "", "", func(l *List) {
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

// 长分组标题与 headerEnd 并排时，标题自动收缩省略，不把右侧按钮挤出可视范围。
func TestSectionHeadingDoesNotSqueezeHeaderEnd(t *testing.T) {
	longTitle := strings.Repeat("很长的分组标题", 20)
	tt := tester.New(func(c *ui.Context) {
		GroupWith(c, longTitle, "", func() {
			SmallButton(c, "刷新")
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
