package chatview

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// 看大图的开合：打开时图从聊天里被点的那张的位置和大小放大到看大图里的位置，遮罩和按钮同时淡入；关上时缩回当前这张在聊天里的位置，
// 遮罩淡出。聊天里那张的位置是它上一帧画在窗口里的框（Chat.placed，mygo 的 Element.Bounds）；看不见、没画出来时改成从中间缩放
// 加淡入淡出。飞着的图在遮罩上面单独画（按 Cover 铺满飞到的框，所以从聊天里裁成方块的缩略图连续地变成整张图），
// 聊天里那张这时不画。进度由遮罩那一层的 AnimateTo 走（桌面要求少动画时它直接到头）。

// motionAnimation 是开、合的走法：240 毫秒，缓出，不回弹。
var motionAnimation = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}

// motionShrink：拿不到聊天里的位置时，图从看大图里的大小的这么多倍放大出来（关上时缩到这么多倍），同时淡入淡出。
const motionShrink = 0.9

// motion 是开合的状态。
type motion struct {
	// entered：打开这一段已经开始（第一帧停在起点，之后往看大图里走）。
	entered bool
	closing bool
	// chat 是聊天里那张的位置（打开时的起点，NewViewer 给；关上时的终点，close 给），W 为 0 是没有。
	chat ui.Rect
	// big 是关上时的起点：开始关时图在看大图里的位置。打开时的终点每帧按看大图里的位置算。
	big ui.Rect
	// done：关上的这一段放完了，下一帧 View 返回 false。
	done bool
}

// close 开始关上：从看大图里的 at 缩回聊天里的 chat（当前这张在聊天里的位置，没有时 W 为 0）。
func (m *motion) close(at, chat ui.Rect) { m.closing, m.big, m.chat = true, at, chat }

// flight 是这一帧开合动画的样子：图飞到哪（窗口坐标）、它的不透明度和圆角，遮罩和按钮的不透明度；flying 为假时图不在飞，照常画。
// fromChat：飞的一头是聊天里那张（这时聊天里的这张不画）。
type flight struct {
	rect          ui.Rect
	alpha, radius float32
	reveal        float32
	flying        bool
	fromChat      bool
}

// animate 走一帧开合动画：进度挂在遮罩那一层 page 上。key 是这一张的缓存键，at 是它在看大图里的位置（没有图时是空的）。
func (v *Viewer) animate(c *ui.Context, page ui.Element, key string, at ui.Rect) flight {
	m := &v.motion
	target := float32(1)
	switch {
	case m.closing:
		target = 0
	case !m.entered:
		target, m.entered = 0, true
		c.Invalidate()
	}
	p := page.AnimateTo("open", target, motionAnimation)
	if !m.closing && p == 1 {
		return flight{reveal: 1}
	}
	big := at
	if m.closing {
		big = m.big
		if p == 0 && page.Settled("open") {
			// 放完了：这一帧还画在终点，下一帧关上（聊天里那张下一帧才重新画出来）
			m.done = true
			c.Invalidate()
		}
	}
	f := flyAt(p, m.chat, big)
	if f.flying && f.fromChat && !m.done {
		v.from.hidden = key
	}
	return f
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

// shrunk 是 r 以中心缩到 motionShrink 倍。
func shrunk(r ui.Rect) ui.Rect {
	w, h := r.W*motionShrink, r.H*motionShrink
	return ui.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}
}

func lerp(a, b, t float32) float32 { return a + (b-a)*t }
