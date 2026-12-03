package ui

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 回答中的记号转着，但一秒只重画 markSteps 次左右：按显示器刷新率一直重画会让桌面版在有会话回答时一直占着 CPU。
func TestAnsweringMarkRepaintsInSteps(t *testing.T) {
	widget.SetAnimationsPaused(false)
	t.Cleanup(func() { widget.SetAnimationsPaused(false) })

	draws := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(markSize, markSize).Draw(func(p *ui.Painter, r ui.Rect) {
			draws++
			drawMark(p, r, hub.Answering, ui.Color{A: 255})
		})
	}, 100, 100)
	tt.Frame()
	start := draws
	tt.Advance(time.Second)
	if got := draws - start; got < markSteps-1 || got > markSteps+1 {
		t.Fatalf("一秒重画了 %d 次，要约 %d 次", got, markSteps)
	}
}

// 侧栏状态记号与转圈指示器共享同一个 100ms 墙上时钟节拍，合在一帧里重画、不重建视图树，且窗口不可见时完全停绘。
func TestCombinedIndicatorsShareSingleTickAndPause(t *testing.T) {
	widget.SetAnimationsPaused(false)
	t.Cleanup(func() { widget.SetAnimationsPaused(false) })

	builds, markDraws := 0, 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Row(c).Gap(8).Children(func() {
			ui.Box(c).Size(markSize, markSize).Draw(func(p *ui.Painter, r ui.Rect) {
				markDraws++
				drawMark(p, r, hub.Answering, ui.Color{A: 255})
			})
			widget.Spinner(c).Size(14, 14)
		})
	}, 120, 60)
	tt.Frame()
	baseBuilds, baseDraws := builds, markDraws
	tt.Advance(time.Second)
	if builds != baseBuilds {
		t.Fatalf("组合动画期间重建了 %d 次视图树，期望 0 次", builds-baseBuilds)
	}
	if got := markDraws - baseDraws; got < markSteps-1 || got > markSteps+1 {
		t.Fatalf("组合动画一秒触发了 %d 次绘制，未合并到同一 %d FPS 节拍", got, markSteps)
	}

	widget.SetAnimationsPaused(true)
	tt.Frame()
	pausedDraws := markDraws
	tt.Advance(2 * time.Second)
	if markDraws != pausedDraws {
		t.Fatalf("窗口不可见时仍触发了 %d 次重画，期望 0 次", markDraws-pausedDraws)
	}
}
