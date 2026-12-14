package widget

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StepTick 是桌面版循环指示动画的统一帧间隔（10 FPS）：各处动画按墙上时钟对齐到同一整格，
// 同一窗口里同时有多个进行中指示时合并在一次绘制里。
// SlowStepTick 是窗口可见但失焦时的低频节拍（2.5 FPS）：分屏查看时仍能看出进度在动，被遮挡时大幅降低重绘频率。
const (
	StepTick     = 100 * time.Millisecond
	SlowStepTick = 400 * time.Millisecond
)

// 桌面版只有一个主窗口，托盘、锁屏和焦点事件在主线程修改动画设置。
type animationSettings struct {
	paused, slow bool
}

var animations = ui.NewSignal(animationSettings{})

// 主窗口最后一次绘制循环动画时的时间与节拍。暂停期间已经预约的重绘仍可能到期，
// 此时所有周期都按这一帧取相位，切换焦点也保持原先的画面。
var lastAnimationFrame = struct {
	at   time.Time
	tick time.Duration
}{at: time.Unix(0, 0), tick: StepTick}

// SetAnimationsPaused 暂停或恢复循环指示动画的排帧。
func SetAnimationsPaused(paused bool) {
	a := animations.Peek()
	if a.paused == paused {
		return
	}
	a.paused = paused
	animations.Set(a)
}

// SetAnimationsSlow 让失焦但仍可见的窗口按 SlowStepTick 更新指示器。
func SetAnimationsSlow(slow bool) {
	a := animations.Peek()
	if a.slow == slow {
		return
	}
	a.slow = slow
	animations.Set(a)
}

// AnimateSteps 在窗口恢复可见或切换节拍时唤醒使用 PaintStep 的元素。
func AnimateSteps(e ui.Element) ui.Element {
	ui.Watch(animations.Get, func(settings, _ animationSettings) {
		if !settings.paused {
			e.Repaint()
		}
	})
	return e
}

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
	settings := animations.Peek()
	if !settings.paused {
		lastAnimationFrame.at = p.Now()
		lastAnimationFrame.tick = StepTick
		if settings.slow {
			lastAnimationFrame.tick = SlowStepTick
		}
	}
	phase, next := Step(lastAnimationFrame.at, time.Duration(steps)*lastAnimationFrame.tick, steps)
	if !settings.paused {
		p.RepaintAfter(next)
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
func Spinner() ui.Element {
	return SpinnerColored(ui.Current().Theme().TextMuted)
}

// SpinnerColored 画指定颜色的 12 辐条转圈指示器，与 Spinner 共用同一墙上时钟节拍与窗口暂停开关。
func SpinnerColored(color s.Color) ui.Element {
	c := ui.Current()
	size := c.Theme().FontSize * 1.25
	el := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Role(ui.RoleProgress).Range(0, 1, -1)
	return AnimateSteps(el).Draw(func(p *ui.Painter, r ui.Rect) {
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
