package widget

import (
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
)

// Shape 是 COUI 的平滑圆角（ColorOS 的 addSmoothRoundRect，COUI 2 的 coui-squircle）：每个角是一段
// 超椭圆 |x|^n + |y|^n = r^n（n 是 Weight），和两条直边在半径 r 处相切。n 为 2 是普通圆角，越大角越方、
// 过渡越平滑。Radii 依次是左上、右上、右下、左下，每个各自不超过短边的一半。
type Shape struct {
	Radii  [4]float32
	Weight float32
}

// Rounded 是四个角一样的平滑圆角。
func Rounded(radius, weight float32) Shape {
	return Shape{Radii: [4]float32{radius, radius, radius, radius}, Weight: weight}
}

// InnerRadius 返回在容器四周内缩 inset 后，与外圆角保持同心的内圆角半径（最小为 0）。
func (s Shape) InnerRadius(inset float32) float32 {
	return max(0, s.Radii[0]-inset)
}

// Radius* 是常用普通圆角的标准档位。
const (
	RadiusXS   float32 = 4
	RadiusSM   float32 = 6
	RadiusMD   float32 = 8
	RadiusLG   float32 = 12
	RadiusPill float32 = 999
)

// 各组件的形状：圆角照 ChatGPT 客户端，平滑权重沿用 COUI 的 2.5。
var (
	ShapeCard     = Rounded(12, 2.5) // 设置里的卡片
	ShapeDialog   = Rounded(20, 2.5) // 对话框
	ShapePopup    = Rounded(12, 2.5) // 弹出菜单
	ShapeComposer = Rounded(28, 2.5) // 输入栏、排队条
	ShapeRow      = Rounded(10, 2.5) // 侧栏的会话行、聊天里的步骤卡
	ShapeBlock    = Rounded(16, 2.5) // 代码块、命令块
	ShapeBubble   = Rounded(18, 2.5) // 用户消息的气泡，四角一样（同 ChatGPT，没有小尾巴）
)

// shapeKey 是缓存路径用的键：形状和尺寸。
type shapeKey struct {
	s    Shape
	w, h float32
}

// shapes 按形状和尺寸缓存算好的顶点序列（原点在左上角），画的时候直接平移到元素位置，避免对整块轮廓做帧内平移动作，
// 以免大卡片在触发瓦片缓存时因小数位移产生瓦片接缝。
var shapes = struct {
	sync.Mutex
	m map[shapeKey][][2]float32
}{m: map[shapeKey][][2]float32{}}

// cornerSteps 是一个角分几段折线：半径 45 时每段不到 5 DIP，画出来看不出折角。
const cornerSteps = 16

// points 返回这个形状在 w×h 的框里的闭合轮廓顶点（原点在框的左上角）。
func (s Shape) points(w, h float32) [][2]float32 {
	if w <= 0 || h <= 0 {
		return nil
	}
	key := shapeKey{s, w, h}
	shapes.Lock()
	defer shapes.Unlock()
	if pts, ok := shapes.m[key]; ok {
		return pts
	}
	if len(shapes.m) > 512 { // 窗口拖来拖去时尺寸很多，满了就从头记
		clear(shapes.m)
	}
	pts := s.buildPoints(w, h)
	shapes.m[key] = pts
	return pts
}

// shapePaths 复用绘制期间临时平移出的 ui.Path（mygo 的 ClipPath/FillPath/StrokePath 均同步展平，不持有引用）。
var shapePaths = sync.Pool{New: func() any { return new(ui.Path) }}

// fillPathAt 把 w×h 轮廓平移到 (x, y) 后写入已重置的 p。
func (s Shape) fillPathAt(p *ui.Path, x, y, w, h float32) *ui.Path {
	p.Reset()
	pts := s.points(w, h)
	if len(pts) == 0 {
		return p
	}
	p.MoveTo(x+pts[0][0], y+pts[0][1])
	for _, pt := range pts[1:] {
		p.LineTo(x+pt[0], y+pt[1])
	}
	p.Close()
	return p
}

func (s Shape) buildPoints(w, h float32) [][2]float32 {
	pts := make([][2]float32, 0, 4*(cornerSteps+1)+1)
	lineTo := func(x, y float32) {
		pts = append(pts, [2]float32{x, y})
	}
	limit := min(w, h) / 2
	var r [4]float32
	for i, v := range s.Radii {
		r[i] = max(0, min(v, limit))
	}
	n := float64(max(s.Weight, 2))
	// 一个角：从第一个切点走到第二个切点。center 是角的圆心，(ux, uy) 指向第一条边外侧，(vx, vy) 指向第二条边外侧。
	corner := func(cx, cy, rad, ux, uy, vx, vy float32) {
		if rad <= 0 {
			lineTo(cx+rad*(ux+vx), cy+rad*(uy+vy))
			return
		}
		for i := 1; i <= cornerSteps; i++ {
			t := float64(i) / cornerSteps * math.Pi / 2
			a := float32(math.Pow(math.Sin(t), 2/n)) // 往第二条边走
			b := float32(math.Pow(math.Cos(t), 2/n)) // 离第一条边
			lineTo(cx+rad*(a*vx+b*ux), cy+rad*(a*vy+b*uy))
		}
	}
	// 顺时针，从上边开始（同 SquirclePath.kt 的 appendSquircleRect）
	lineTo(r[0], 0)
	lineTo(w-r[1], 0)
	corner(w-r[1], r[1], r[1], 0, -1, 1, 0)
	lineTo(w, h-r[2])
	corner(w-r[2], h-r[2], r[2], 1, 0, 0, 1)
	lineTo(r[3], h)
	corner(r[3], h-r[3], r[3], 0, 1, -1, 0)
	lineTo(0, r[0])
	corner(r[0], r[0], r[0], -1, 0, 0, -1)
	return pts
}

// Surface 是一块平滑圆角的面：底色、可选的细边和毛玻璃。它是 mygo 的 Material，用 Paint 挂到元素上。
type Surface struct {
	Shape Shape
	// Fill 是底色；有毛玻璃时是叠在模糊的背景上的那层（半透明）。
	Fill ui.Color
	// Edge 不是零值时沿轮廓描一圈细边（Width 宽，默认 1）。
	Edge  ui.Color
	Width float32
	// Blur 不是 0 时是毛玻璃（Frost）：元素下面的内容透过来、按这么多 DIP 模糊，再叠上 Fill。
	Blur float32
}

// PaintMaterial 画这块面：铺底色（有 Blur 时是按轮廓裁的毛玻璃），再描边。
func (s Surface) PaintMaterial(p *ui.Painter, box ui.Rect, _ [4]float32) {
	path := shapePaths.Get().(*ui.Path)
	defer shapePaths.Put(path)
	s.Shape.fillPathAt(path, box.X, box.Y, box.W, box.H)
	switch {
	case s.Blur > 0:
		p.ClipPath(path, func() { Frost{Blur: s.Blur, Tint: s.Fill}.PaintMaterial(p, box, [4]float32{}) })
	case s.Fill.A > 0:
		p.FillPath(path, s.Fill)
	}
	if s.Edge.A > 0 {
		width := s.Width
		if width == 0 {
			width = 1
		}
		p.StrokePath(path, width, s.Edge)
	}
}

// Paint 给元素 e 挂上这块面，并把元素的圆角设成同样的大小：mygo 按它裁里面的内容（Clip 时）、画阴影和焦点框。
// 普通圆角落在平滑圆角里面，所以裁出来的内容不会超出面。返回 e，好接着调。
func (s Surface) Paint(e ui.Element) ui.Element {
	r := s.Shape.Radii
	return e.Material(s).Radius(r[0], r[1], r[2], r[3])
}

// CardSurface 返回标准卡片的表面样式（ShapeCard、Card 底色、Divider 细边）。
func CardSurface(k *Colors) Surface {
	return Surface{Shape: ShapeCard, Fill: k.Card, Edge: k.Divider}
}

// Shadow 是 COUI 浮起元素的阴影（COUIMaterialEffect）：往下偏 3.2、模糊 16，黑色约 12% 的不透明度。
func Shadow(e ui.Element, k *Colors) ui.Element { return e.Shadow(0, 3.2, 16, 0, k.Shadow) }

// BlurBar 是聊天页顶栏毛玻璃的模糊程度（DIP）。
const BlurBar = 20
