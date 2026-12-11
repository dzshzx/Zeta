package ui

import (
	"bytes"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// countVisualSteps 按 step 推进 total，统计真实渲染画面发生变化的帧数。
func countVisualSteps(tt *ui.Tester, total, step time.Duration) int {
	prev := append([]byte(nil), tt.Image().Pix...)
	changes := 0
	for elapsed := time.Duration(0); elapsed < total; elapsed += step {
		tt.Advance(step)
		cur := tt.Image().Pix
		if !bytes.Equal(prev, cur) {
			changes++
			prev = append(prev[:0], cur...)
		}
	}
	return changes
}

// 回答中的记号复用 widget.SpinnerColored，一秒只按 StepTick（10 FPS）重画约 10 次，不按刷新率空转。
func TestAnsweringMarkRepaintsInSteps(t *testing.T) {
	widget.SetAnimationsPaused(false)
	widget.SetAnimationsSlow(false)
	t.Cleanup(func() {
		widget.SetAnimationsPaused(false)
		widget.SetAnimationsSlow(false)
	})

	tt := tester.New(func(c *ui.Context) {
		statusLabel(c, hub.Status{Activity: hub.Answering})
	}, 40, 40)
	tt.Frame()
	const wantFPS = int(time.Second / widget.StepTick)
	if got := countVisualSteps(tt, time.Second, 20*time.Millisecond); got < wantFPS-1 || got > wantFPS+1 {
		t.Fatalf("一秒重画了 %d 次，要约 %d 次", got, wantFPS)
	}
}

// 侧栏状态记号与转圈指示器共享同一个 100ms 墙上时钟节拍，合在一帧里重画、不重建视图树，且窗口不可见时完全停绘。
func TestCombinedIndicatorsShareSingleTickAndPause(t *testing.T) {
	widget.SetAnimationsPaused(false)
	widget.SetAnimationsSlow(false)
	t.Cleanup(func() {
		widget.SetAnimationsPaused(false)
		widget.SetAnimationsSlow(false)
	})

	builds := 0
	tt := tester.New(func(c *ui.Context) {
		builds++
		ui.Row(c).Gap(8).Children(func() {
			statusLabel(c, hub.Status{Activity: hub.Answering})
			widget.Spinner(c).Size(14, 14)
		})
	}, 80, 40)
	tt.Frame()
	baseBuilds := builds
	const wantFPS = int(time.Second / widget.StepTick)
	if got := countVisualSteps(tt, time.Second, 20*time.Millisecond); got < wantFPS-1 || got > wantFPS+1 {
		t.Fatalf("组合动画一秒触发了 %d 次视觉更新，未合并到同一 %d FPS 节拍", got, wantFPS)
	}
	if builds != baseBuilds {
		t.Fatalf("组合动画期间重建了 %d 次视图树，期望 0 次", builds-baseBuilds)
	}

	widget.SetAnimationsPaused(true)
	tt.Frame()
	if tt.FramePending() {
		t.Fatal("窗口不可见时仍挂着待画帧")
	}
	if got := countVisualSteps(tt, 2*time.Second, 100*time.Millisecond); got != 0 {
		t.Fatalf("窗口不可见时仍触发了 %d 次视觉更新，期望 0 次", got)
	}
}
