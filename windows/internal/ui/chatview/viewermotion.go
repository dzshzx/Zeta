package chatview

import (
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/ui"
)

// 开关查看器时，图片在聊天缩略图和大图之间移动，遮罩和按钮同时淡入淡出。
// 聊天里的图已滚出窗口时，从窗口中央缩放。
var motionAnimation = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}

const motionShrink = 0.9

type motion struct {
	progress *ui.Animated
	closing  *ui.Signal[bool]
	// chat 是聊天里那张的位置（打开时的起点，NewViewer 给；关上时的终点，close 给），W 为 0 是没有。
	chat ui.Rect
	// big 是关上时的起点：开始关时图在看大图里的位置。打开时的终点每帧按看大图里的位置算。
	big ui.Rect
	// done：关上的这一段放完了，下一帧 View 返回 false。
	done bool
}

func (m *motion) close(at, chat ui.Rect) {
	m.big, m.chat = at, chat
	m.closing.Set(true)
	if m.progress != nil {
		m.progress.Set(0)
	}
}

// flight 是这一帧开合动画的样子：图飞到哪（窗口坐标）、它的不透明度和圆角，遮罩和按钮的不透明度；flying 为假时图不在飞，照常画。
// fromChat：飞的一头是聊天里那张（这时聊天里的这张不画）。
type flight struct {
	rect          ui.Rect
	alpha, radius float32
	reveal        float32
	flying        bool
	fromChat      bool
}

// mountMotion 让框架沿窗口的帧时钟更新动画，到达关闭终点时通知窗口移走查看器。
func (v *Viewer) mountMotion() {
	m := &v.motion
	m.progress = ui.NewAnimated(0, motionAnimation)
	progress := m.progress
	ui.OnFrame(func(ui.Frame) bool {
		if !m.closing.Peek() {
			progress.Set(1)
		}
		return false
	})
	ui.Watch(func() bool {
		return m.closing.Get() && progress.Settled() && progress.Get() == 0
	}, func(ended, _ bool) {
		if ended {
			v.Close()
			viewstate.Refresh()
		}
	})
	ui.OnCleanup(func() {
		if m.progress == progress {
			m.progress = nil
			if !m.done {
				v.from.hidden.Set("")
				v.destroyWeb()
			}
		}
	})
}

func (v *Viewer) flight(at ui.Rect) flight {
	p := v.motion.progress.Get()
	if v.motion.closing.Get() {
		at = v.motion.big
	} else if p == 1 {
		return flight{reveal: 1}
	}
	return flyAt(p, v.motion.chat, at)
}

// flyAt 是进度 p（0 在聊天里，1 在看大图里）时的样子：图从 chat 走到 big，圆角从聊天里的变到 0，遮罩不透明度是 p。
// 没有聊天里的位置时一头是 big 以中心缩到 motionShrink 倍，图跟着遮罩淡入淡出；没有图（big 是空的）时不飞。
func flyAt(p float32, chat, big ui.Rect) flight {
	f := flight{reveal: p, alpha: 1, radius: lerp(thumbRadius, 0, p), fromChat: chat.W > 0}
	if big.W == 0 {
		return f
	}
	if !f.fromChat {
		chat, f.alpha, f.radius = shrunk(big), p, 0
	}
	f.rect = ui.Rect{X: lerp(chat.X, big.X, p), Y: lerp(chat.Y, big.Y, p), W: lerp(chat.W, big.W, p), H: lerp(chat.H, big.H, p)}
	f.flying = true
	return f
}

func shrunk(r ui.Rect) ui.Rect {
	w, h := r.W*motionShrink, r.H*motionShrink
	return ui.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}
}

func lerp(a, b, t float32) float32 { return a + (b-a)*t }
