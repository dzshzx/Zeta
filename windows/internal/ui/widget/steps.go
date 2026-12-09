package widget

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

// StepTick 是桌面版循环指示动画的统一帧间隔（10 FPS）：各处动画按墙上时钟对齐到同一整格，
// 同一窗口里同时有多个进行中指示时合并在一次绘制里。
// SlowStepTick 是窗口可见但失焦时的低频节拍（2.5 FPS）：分屏查看时仍能看出进度在动，被遮挡时大幅降低重绘频率。
const (
	StepTick     = 100 * time.Millisecond
	SlowStepTick = 400 * time.Millisecond
)

// animationsPaused 报告窗口当前是否不可见（藏在托盘、已最小化或锁屏），由顶层应用更新。
// animationsSlow 报告窗口当前是否可见但未聚焦，由顶层应用更新。
var (
	animationsPaused atomic.Bool
	animationsSlow   atomic.Bool
)

// SetAnimationsPaused 设循环指示动画是否暂停排下一帧（窗口最小化、藏到托盘或锁屏时为 true）。
// 本开关是桌面单主窗共享的进程级状态，测试里改动后须通过 t.Cleanup 复原，勿在并发测试中修改。
func SetAnimationsPaused(paused bool) { animationsPaused.Store(paused) }

// SetAnimationsSlow 设循环指示动画是否切到失焦低频节拍（SlowStepTick）。
// 本开关是桌面单主窗共享的进程级状态，测试里改动后须通过 t.Cleanup 复原，勿在并发测试中修改。
func SetAnimationsSlow(slow bool) { animationsSlow.Store(slow) }

// Step 把一段周期 period 的循环动画分成 steps 步（同手机版 rememberIndicatorClock 的分步）：now 这一刻在第几步时的相位
// （0 到 1，取这一步的起点），和离下一步还有多久。按墙上时钟分步，所有以同一节拍为步长的动画落在同一帧。
func Step(now time.Time, period time.Duration, steps int) (phase float32, next time.Duration) {
	per := period / time.Duration(steps)
	in := time.Duration(now.UnixNano() % int64(period))
	if in < 0 {
		in += period
	}
	step := in / per
	return float32(step) / float32(steps), per - in%per
}

// PaintStep 返回绘制层循环动画在当前时刻的相位（一圈 steps 步、按 StepTick 或失焦时的 SlowStepTick 对齐），并在窗口可见时预约下一帧重画。
func PaintStep(p *ui.Painter, steps int) float32 {
	tick := StepTick
	if animationsSlow.Load() {
		tick = SlowStepTick
	}
	phase, next := Step(p.Now(), time.Duration(steps)*tick, steps)
	if !animationsPaused.Load() {
		p.After(next)
	}
	return phase
}

// Spinner* 是转圈指示器的四档标准尺寸。
const (
	SpinnerXS float32 = 14
	SpinnerSM float32 = 16
	SpinnerMD float32 = 18
	SpinnerLG float32 = 24
)

const spinnerSpokeCount = 12

// spinnerSpokes 是 Spinner 12 条辐条的预计算单位方向表（sin, cos），避免每次重绘重复算三角函数。
var spinnerSpokes = func() (dirs [spinnerSpokeCount][2]float32) {
	for i := range dirs {
		ang := float64(i) * 2 * math.Pi / spinnerSpokeCount
		dirs[i] = [2]float32{float32(math.Sin(ang)), float32(math.Cos(ang))}
	}
	return dirs
}()

// Spinner 画 12 辐条转圈指示器（外观与无障碍不定进度契约同 mygo 的 ui.Spinner，颜色固定取 Theme.TextMuted、
// 不响应链式 .TextColor），按 StepTick（10 FPS）对齐墙上时钟分步重画，与侧栏和聊天里的其余指示器合并在同一帧，
// 且在窗口不可见时暂停重画。
func Spinner(c *ui.Context) ui.Element {
	return SpinnerColored(c, c.Theme().TextMuted)
}

// SpinnerColored 画指定颜色的 12 辐条转圈指示器，与 Spinner 共用同一墙上时钟节拍与窗口暂停开关。
func SpinnerColored(c *ui.Context, color ui.Color) ui.Element {
	size := c.Theme().FontSize * 1.25
	return ui.Box(c).Size(size, size).Shrink(0).Role(ui.RoleProgress).Range(0, 1, -1).Draw(func(p *ui.Painter, r ui.Rect) {
		const spokes = spinnerSpokeCount
		lead := int(math.Round(float64(PaintStep(p, spokes)*spokes))) % spokes
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		in, out, w := r.W*0.22, r.W*0.46, r.W*0.09
		var seg [2][2]float32
		for i, d := range spinnerSpokes {
			age := (lead - i + spokes) % spokes
			alpha := 1 - float32(age)/spokes*0.85
			seg[0] = [2]float32{cx + in*d[0], cy - in*d[1]}
			seg[1] = [2]float32{cx + out*d[0], cy - out*d[1]}
			p.StrokePolyline(seg[:], w, color.Alpha(alpha))
		}
	})
}
