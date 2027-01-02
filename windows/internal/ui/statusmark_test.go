package ui

import (
	"bytes"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func countVisualSteps(tt *ui.Tester, total, step time.Duration) int {
	prev := append([]byte(nil), tt.Image().Pix...)
	changes := 0
	for elapsed := time.Duration(0); elapsed < total; elapsed += step {
		// Advance 在所给时长后还画一帧，测试时钟再走 16 毫秒。
		tt.Advance(step - 16*time.Millisecond)
		cur := tt.Image().Pix
		if !bytes.Equal(prev, cur) {
			changes++
			prev = append(prev[:0], cur...)
		}
	}
	return changes
}

func TestAnsweringMarkRepaintsInSteps(t *testing.T) {
	widget.SetAnimationsPaused(false)
	widget.SetAnimationsSlow(false)
	t.Cleanup(func() {
		widget.SetAnimationsPaused(false)
		widget.SetAnimationsSlow(false)
	})

	tt := tester.New(t, func() {
		statusMark(hub.Status{Activity: hub.Answering}, widget.SpinnerSM)
	}, 40, 40)
	tt.Frame()
	const wantFPS = int(time.Second / widget.StepTick)
	if got := countVisualSteps(tt, time.Second, 20*time.Millisecond); got < wantFPS-1 || got > wantFPS+1 {
		t.Fatalf("一秒重画了 %d 次，要约 %d 次", got, wantFPS)
	}
}

func TestCombinedIndicatorsShareSingleTickAndPause(t *testing.T) {
	widget.SetAnimationsPaused(false)
	widget.SetAnimationsSlow(false)
	t.Cleanup(func() {
		widget.SetAnimationsPaused(false)
		widget.SetAnimationsSlow(false)
	})

	tt := tester.New(t, func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			statusMark(hub.Status{Activity: hub.Answering}, widget.SpinnerSM)
			widget.Spinner().Style(s.Width(14), s.Height(14))
		})
	}, 80, 40)
	tt.Frame()
	baseMade := tt.Stats().Made
	const wantFPS = int(time.Second / widget.StepTick)
	if got := countVisualSteps(tt, time.Second, 20*time.Millisecond); got < wantFPS-1 || got > wantFPS+1 {
		t.Fatalf("组合动画一秒触发了 %d 次视觉更新，未合并到同一 %d FPS 节拍", got, wantFPS)
	}
	if made := tt.Stats().Made - baseMade; made != 0 {
		t.Fatalf("组合动画期间新建了 %d 个节点，期望 0 个", made)
	}

	widget.SetAnimationsPaused(true)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("窗口不可见时仍挂着待画帧")
	}
	if got := countVisualSteps(tt, 2*time.Second, 100*time.Millisecond); got != 0 {
		t.Fatalf("窗口不可见时仍触发了 %d 次视觉更新，期望 0 次", got)
	}
}
