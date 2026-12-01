package widget

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 可点击的列表行点在副标题上照常触发点击、鼠标显示手形光标；不可点击的行保留副标题可选中复制。
func TestListRowSummaryClickAndSelectable(t *testing.T) {
	clicked := 0
	tt := ui.NewTester(func(c *ui.Context) {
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
