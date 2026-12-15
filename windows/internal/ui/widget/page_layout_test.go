package widget

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPageColumnReservesTrailingMetric(t *testing.T) {
	var column, title, value ui.Element
	elapsed := ui.NewSignal("11:11")
	tt := tester.New(t, func() {
		column = PageColumn().Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				title = CompactTitle(strings.Repeat("处理本轮任务", 20), WeightItemTitle)
				value = NumericMeta(elapsed.Get, Of().Secondary)
			})
		})
	}, 360, 150)
	for _, width := range []float32{360, 1120} {
		tt.Resize(width, 150)
		box, name, number := column.Bounds(), title.Bounds(), value.Bounds()
		want := min(width, PageWidth)
		if box.W != want || box.X != (width-want)/2 {
			t.Errorf("窗口宽 %.0f，内容列没有按预期居中限宽：%v", width, box)
		}
		if name.W <= 0 || name.X+name.W+8 > number.X+0.5 || number.W < 20 || number.X+number.W > box.X+box.W+0.5 {
			t.Errorf("长标题挤占行尾数字：标题 %v，数字 %v，内容列 %v", name, number, box)
		}
	}
	elapsed.Set("22:22")
	tt.Frame()
	if !tt.HasText("22:22") {
		t.Fatal("计时文字没有跟随信号更新")
	}
}
