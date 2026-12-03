package widget

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// StepTick 是桌面版循环指示动画的统一帧间隔（10 FPS）：各处动画按墙上时钟对齐到同一整格，
// 同一窗口里同时有多个进行中指示时合并在一次绘制里。
const StepTick = 100 * time.Millisecond

// animationsPaused 报告窗口当前是否不可见（藏在托盘或已最小化），由顶层视图与托盘切显隐时更新。
var animationsPaused atomic.Bool

// SetAnimationsPaused 设循环指示动画是否暂停排下一帧（窗口最小化或藏到托盘时为 true）。
func SetAnimationsPaused(paused bool) { animationsPaused.Store(paused) }

// AnimationsPaused 报告循环指示动画当前是否暂停排下一帧。
func AnimationsPaused() bool { return animationsPaused.Load() }

// Step 把一段周期 period 的循环动画分成 steps 步（同手机版 rememberIndicatorClock 的分步）：now 这一刻在第几步时的相位
// （0 到 1，取这一步的起点），和离下一步还有多久。按墙上时钟分步，所有以 StepTick 为步长的动画落在同一帧；
// 窗口不可见（AnimationsPaused）时 next 返回 0，调用方不排下一帧。
func Step(now time.Time, period time.Duration, steps int) (phase float32, next time.Duration) {
	per := period / time.Duration(steps)
	in := time.Duration(now.UnixNano() % int64(period))
	if in < 0 {
		in += period
	}
	step := in / per
	if animationsPaused.Load() {
		return float32(step) / float32(steps), 0
	}
	return float32(step) / float32(steps), per - in%per
}

// Spinner 画 12 辐条转圈指示器（外观与无障碍角色同 mygo 的 ui.Spinner），但按 StepTick（10 FPS）对齐墙上时钟
// 分步重画，与侧栏和聊天里的其余指示器合并在同一帧，且在窗口不可见时暂停重画。
func Spinner(c *ui.Context) ui.Element {
	t := c.Theme()
	size := t.FontSize * 1.25
	color := t.TextMuted
	return ui.Box(c).Size(size, size).Shrink(0).Role(ui.RoleProgress).Draw(func(p *ui.Painter, r ui.Rect) {
		const spokes = 12
		phase, next := Step(p.Now(), spokes*StepTick, spokes)
		if next > 0 {
			p.After(next)
		}
		lead := int(phase * spokes)
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		in, out, w := r.W*0.22, r.W*0.46, r.W*0.09
		for i := range spokes {
			ang := float64(i) * 2 * math.Pi / spokes
			sin, cos := float32(math.Sin(ang)), float32(math.Cos(ang))
			age := (lead - i + spokes) % spokes
			alpha := 1 - float32(age)/spokes*0.85
			path := new(ui.Path).MoveTo(cx+in*sin, cy-in*cos).LineTo(cx+out*sin, cy-out*cos)
			p.StrokePath(path, w, color.Alpha(alpha))
		}
	})
}
