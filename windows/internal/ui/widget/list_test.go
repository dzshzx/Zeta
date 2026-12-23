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
	tt.MoveTo(plainRect.Center())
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

func TestListRowDividerIndentFollowsPrevIcon(t *testing.T) {
	tt := tester.New(t, func() {
		Group("", "", func(l *List) {
			l.Row(Row{Title: "无图标首行"})
			l.Row(Row{Icon: IconFolder, Title: "带图标次行"})
			l.Row(Row{Icon: IconFolder, Title: "带图标三行"})
		})
	}, 420, 260)
	tt.Frame()
	r1, ok1 := tt.Find("无图标首行")
	r2, ok2 := tt.Find("带图标次行")
	r3, ok3 := tt.Find("带图标三行")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("未找到测试行：%q", tt.Texts())
	}
	img := tt.Image()
	hasLineAtX := func(x, yTop, yBot int) bool {
		// 浅色卡片底为纯白 (255,255,255)，分隔线会使像素明显变暗。
		for y := yTop; y <= yBot; y++ {
			c := img.RGBAAt(x, y)
			if int(c.R)+int(c.G)+int(c.B) < 250*3 {
				return true
			}
		}
		return false
	}
	// 无图标首行左边缘（r1.X）处：第 1、2 行之间应画出通栏分隔线，第 2、3 行之间因两行均有图标应缩进跳过此处。
	probeX := int(r1.X + 4)
	if !hasLineAtX(probeX, int(r1.Y+r1.H)+2, int(r2.Y)-2) {
		t.Errorf("无图标行与带图标行之间的分隔线未对齐左侧文字起始位 x=%d", probeX)
	}
	if hasLineAtX(probeX, int(r2.Y+r2.H)+2, int(r3.Y)-2) {
		t.Errorf("连续两行均带图标时分隔线应在图标右侧缩进，不应出现在 x=%d", probeX)
	}
}

func TestCountBarWithRunningPaintsRunningBlueSegment(t *testing.T) {
	tt := tester.New(t, func() {
		ui.Box().Style(s.Width(200), s.Padding(10)).Children(func() {
			CountBarWithRunning(3, 1, 2, 10, 6)
		})
	}, 240, 40)
	tt.Frame()
	img := tt.Image()
	// 进度条宽度 180，起点 x=10；running 段位于 30%..50%（x=64..100），期望出现蓝色像素（B 显著高于 R）。
	blueFound := false
	for x := 70; x < 95; x++ {
		for y := 10; y < 18; y++ {
			c := img.RGBAAt(x, y)
			if int(c.B) > int(c.R)+60 {
				blueFound = true
				break
			}
		}
	}
	if !blueFound {
		t.Errorf("CountBarWithRunning 的进行中区段未渲染主题蓝")
	}
}
