package widget

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// StepMark 是一步工作做到哪了，StatusMark 按它画图标。
type StepMark int

const (
	MarkPending StepMark = iota // 没开始：空心圈
	MarkRunning                 // 正在做：蓝色的一段弧绕着转
	MarkDone                    // 做完：深灰底的对勾
	MarkFailed                  // 失败：红底的叉
	MarkStopped                 // 没做完就停了：浅灰底的横线
)

// DoneInk 是「做完」的深灰：状态图标和进度条里做完的那一段用它，不用绿色。
func DoneInk(k *Colors) s.Color { return k.Primary.Mix(k.OnPrimary, 0.2) }

// StatusMark 画直径 size 的状态图标。
func StatusMark(mark StepMark, size float32) ui.Element {
	k := Of()
	el := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true))
	if mark == MarkRunning {
		AnimateSteps(el)
	}
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, unit := r.X+r.W/2, r.Y+r.H/2, r.W/16
		at := func(x, y float32) (float32, float32) { return cx + x*unit, cy + y*unit }
		disc := func(color s.Color) { p.FillPath(new(ui.Path).Circle(cx, cy, 7*unit), color) }
		stroke := func(path *ui.Path) { p.StrokePath(path, 1.6*unit, k.OnPrimary) }
		switch mark {
		case MarkDone:
			disc(DoneInk(k))
			tick := new(ui.Path).MoveTo(at(-3.1, 0.2))
			tick.LineTo(at(-0.9, 2.4))
			tick.LineTo(at(3.1, -2.1))
			stroke(tick)
		case MarkFailed:
			disc(k.Error)
			cross := new(ui.Path).MoveTo(at(-2.2, -2.2))
			cross.LineTo(at(2.2, 2.2))
			cross.MoveTo(at(2.2, -2.2))
			cross.LineTo(at(-2.2, 2.2))
			stroke(cross)
		case MarkStopped:
			disc(k.EndedText)
			bar := new(ui.Path).MoveTo(at(-2.8, 0))
			bar.LineTo(at(2.8, 0))
			stroke(bar)
		case MarkRunning:
			running := StatusColor(k, StatusRunning)
			p.StrokePath(new(ui.Path).Circle(cx, cy, 6*unit), 2*unit, running.Alpha(0.25))
			const steps = 12
			from := 2*math.Pi*float64(PaintStep(p, steps)) - math.Pi/2
			arc := new(ui.Path)
			for i := range 9 {
				sin, cos := math.Sincos(from + math.Pi/2*float64(i)/8)
				x, y := at(6*float32(cos), 6*float32(sin))
				if i == 0 {
					arc.MoveTo(x, y)
				} else {
					arc.LineTo(x, y)
				}
			}
			p.StrokePath(arc, 2*unit, running)
		default:
			p.StrokePath(new(ui.Path).Circle(cx, cy, 6.2*unit), 1.4*unit, k.Tertiary.Alpha(0.7))
		}
	})
}

// CountBar 画一条计数进度条：total 个里结束了 ended 个，其中 failed 个失败画成红色。
func CountBar(ended, failed, total int, height float32) ui.Element {
	return CountBarWithRunning(ended, failed, 0, total, height)
}

// CountBarWithRunning 在 CountBar 基础上把 running 个进行中条目紧接在已结束段后画成进行中蓝色。
func CountBarWithRunning(ended, failed, running, total int, height float32) ui.Element {
	k := Of()
	bound := max(total, 0)
	ended = max(0, min(ended, bound))
	failed = max(0, min(failed, ended))
	running = max(0, min(running, bound-ended))
	return ui.Box().Style(s.Width(s.Fill), s.Height(height)).Role(ui.RoleProgress).Range(0, float64(max(bound, 1)), float64(ended)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, r.H/2, func() {
				p.Fill(r, k.Track.Alpha(0.7), 0)
				if bound <= 0 {
					return
				}
				one := r.W / float32(bound)
				done := one * float32(ended-failed)
				fail := one * float32(failed)
				run := one * float32(running)
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: done, H: r.H}, DoneInk(k), 0)
				p.Fill(ui.Rect{X: r.X + done, Y: r.Y, W: fail, H: r.H}, k.Error, 0)
				if run > 0 {
					p.Fill(ui.Rect{X: r.X + done + fail, Y: r.Y, W: run, H: r.H}, StatusColor(k, StatusRunning), 0)
				}
			})
		})
}
