package widget

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestScrollOutputWrapAndPan(t *testing.T) {
	text := strings.Repeat("日志内容与执行步骤 ", 32)
	for _, wrap := range []bool{true, false} {
		tt := tester.New(t, func() {
			ScrollOutput(ScrollPage(), text, wrap, "wrap", "nowrap", s.Padding(6, 12))
		}, 200, 120)
		tt.Frame()
		before, ok := tt.Find(text)
		if !ok {
			t.Fatal("未绘制日志内容")
		}
		tt.Scroll(ui.Point{X: 100, Y: 60}, 80, 0)
		after, _ := tt.Find(text)
		if wrap && (after.X != before.X || after.H <= 120) {
			t.Errorf("折行后应竖向滚动：%v → %v", before, after)
		}
		if !wrap && (after.X >= before.X || after.H >= 120) {
			t.Errorf("不折行时应能横向滚动：%v → %v", before, after)
		}
	}
}
