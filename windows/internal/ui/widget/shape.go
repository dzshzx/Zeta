package widget

import (
	"math"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shape 描述四角独立的 G2 连续圆角矩形（延伸系数 1.528665，每角三段三次贝塞尔曲线，
// 与 mygo macOS 端同源）。
// Radii 依次是左上、右上、右下、左下，每角半径各自不超过短边的一半。
type Shape struct {
	Radii [4]float32
}

// Rounded 返回四个角半径相同的连续圆角形状。
func Rounded(radius float32) Shape {
	return Shape{Radii: [4]float32{radius, radius, radius, radius}}
}

// Inner 返回在容器四周内缩 inset 后，各非零角均保持同心的连续圆角形状。
func (s Shape) Inner(inset float32) Shape {
	var r [4]float32
	for i, v := range s.Radii {
		if v > 0 {
			r[i] = max(0, v-inset)
		}
	}
	return Shape{Radii: r}
}

// 语义圆角档位（DIP），按容器层级与同心嵌套法则取值。
const (
	RadiusMicro    float32 = 4   // 小标签、复选框、搜索清除键、紧凑动作
	RadiusCompact  float32 = 6   // 下拉框、分段滑块、轻量文字按钮、提示气泡、卡片内缩 6 DIP 行
	RadiusControl  float32 = 8   // 输入框、工具栏按钮、菜单项、导航行、提示条、内嵌块
	RadiusRow      float32 = 10  // 侧栏会话行、步骤卡
	RadiusCard     float32 = 12  // 分组卡片、弹出菜单、文件标签、图片缩略图
	RadiusBlock    float32 = 16  // 代码块、命令块、提示预览块
	RadiusBubble   float32 = 21  // 用户消息气泡
	RadiusDialog   float32 = 20  // 居中对话框
	RadiusComposer float32 = 22  // 输入栏、排队条与贴输入栏的确认卡片
	RadiusPill     float32 = 999 // 胶囊按钮、徽章、筛选胶囊
)

// 各层级的标准连续圆角形状。
var (
	ShapeMicro    = Rounded(RadiusMicro)
	ShapeCompact  = Rounded(RadiusCompact)
	ShapeControl  = Rounded(RadiusControl)
	ShapeRow      = Rounded(RadiusRow)
	ShapeCard     = Rounded(RadiusCard)
	ShapePopup    = Rounded(RadiusCard)
	ShapeBlock    = Rounded(RadiusBlock)
	ShapeBubble   = Rounded(RadiusBubble)
	ShapeDialog   = Rounded(RadiusDialog)
	ShapeComposer = Rounded(RadiusComposer)
)

const (
	continuousExtent float32 = 1.528665
	circleKappa      float32 = 0.55228475
	bezierEdgeA      float32 = 0.627999
	bezierEdgeB      float32 = 0.562582
	bezierJoinX      float32 = 0.045792
	bezierJoinY      float32 = 0.418666
	bezierMidX       float32 = 0.096162
	bezierMidY       float32 = 0.260358
)

type cornerMetrics struct {
	tile     float32
	circular bool
}

func cornerTile(radius, minHalf float32) cornerMetrics {
	r := max(0, min(radius, minHalf))
	if r <= 0 {
		return cornerMetrics{tile: 0, circular: true}
	}
	if r < 0.5 || (minHalf-r) <= 1 {
		return cornerMetrics{tile: r, circular: true}
	}
	return cornerMetrics{tile: min(continuousExtent*r, minHalf), circular: false}
}

// shapePaths 复用绘制期间的临时 ui.Path（mygo 的 ClipPath/FillPath/StrokePath 均同步展平，不持有引用）。
var shapePaths = sync.Pool{New: func() any { return new(ui.Path) }}

// fillPathAt 在 (x, y, w, h) 上直接构造闭合的 G2 连续圆角路径（不经帧内整块平移，避免大卡片瓦片接缝）。
func (s Shape) fillPathAt(p *ui.Path, x, y, w, h float32) *ui.Path {
	p.Reset()
	if w <= 0 || h <= 0 {
		return p
	}
	minHalf := min(w, h) * 0.5
	tl := cornerTile(s.Radii[0], minHalf)
	tr := cornerTile(s.Radii[1], minHalf)
	br := cornerTile(s.Radii[2], minHalf)
	bl := cornerTile(s.Radii[3], minHalf)

	p.MoveTo(x+tl.tile, y)
	p.LineTo(x+w-tr.tile, y)
	addContinuousCorner(p, x+w, y, tr, -1, 0, 0, 1)
	p.LineTo(x+w, y+h-br.tile)
	addContinuousCorner(p, x+w, y+h, br, 0, -1, -1, 0)
	p.LineTo(x+bl.tile, y+h)
	addContinuousCorner(p, x, y+h, bl, 1, 0, 0, -1)
	p.LineTo(x, y+tl.tile)
	addContinuousCorner(p, x, y, tl, 0, 1, 1, 0)
	p.Close()
	return p
}

func (s Shape) strokePathAt(p *ui.Path, x, y, w, h, inset float32, openTop, openBottom bool) *ui.Path {
	if !openTop && !openBottom {
		return s.Inner(inset).fillPathAt(p, x+inset, y+inset, w-2*inset, h-2*inset)
	}
	p.Reset()
	p.Cap(ui.ButtCap)
	ix, iw := x+inset, w-2*inset
	if iw <= 0 || h <= 0 {
		return p
	}
	if openTop && openBottom {
		p.MoveTo(ix, y)
		p.LineTo(ix, y+h)
		p.MoveTo(ix+iw, y)
		p.LineTo(ix+iw, y+h)
		return p
	}
	if h <= inset {
		return p
	}
	inner := s.Inner(inset)
	minHalf := min(iw*0.5, h-inset)
	if openBottom {
		iy := y + inset
		tl := cornerTile(inner.Radii[0], minHalf)
		tr := cornerTile(inner.Radii[1], minHalf)
		p.MoveTo(ix, y+h)
		p.LineTo(ix, iy+tl.tile)
		addContinuousCorner(p, ix, iy, tl, 0, 1, 1, 0)
		p.LineTo(ix+iw-tr.tile, iy)
		addContinuousCorner(p, ix+iw, iy, tr, -1, 0, 0, 1)
		p.LineTo(ix+iw, y+h)
		return p
	}
	ih := h - inset
	br := cornerTile(inner.Radii[2], minHalf)
	bl := cornerTile(inner.Radii[3], minHalf)
	p.MoveTo(ix+iw, y)
	p.LineTo(ix+iw, y+ih-br.tile)
	addContinuousCorner(p, ix+iw, y+ih, br, 0, -1, -1, 0)
	p.LineTo(ix+bl.tile, y+ih)
	addContinuousCorner(p, ix, y+ih, bl, 1, 0, 0, -1)
	p.LineTo(ix, y)
	return p
}

func addContinuousCorner(p *ui.Path, vx, vy float32, m cornerMetrics, inX, inY, outX, outY float32) {
	t := m.tile
	if t <= 0 {
		return
	}
	if m.circular {
		h := t * (1 - circleKappa)
		p.CubeTo(
			vx+h*inX, vy+h*inY,
			vx+h*outX, vy+h*outY,
			vx+t*outX, vy+t*outY,
		)
		return
	}
	p.CubeTo(
		vx+t*bezierEdgeA*inX, vy+t*bezierEdgeA*inY,
		vx+t*bezierEdgeB*inX, vy+t*bezierEdgeB*inY,
		vx+t*(bezierJoinY*inX+bezierJoinX*outX), vy+t*(bezierJoinY*inY+bezierJoinX*outY),
	)
	p.CubeTo(
		vx+t*(bezierMidY*inX+bezierMidX*outX), vy+t*(bezierMidY*inY+bezierMidX*outY),
		vx+t*(bezierMidX*inX+bezierMidY*outX), vy+t*(bezierMidX*inY+bezierMidY*outY),
		vx+t*(bezierJoinX*inX+bezierJoinY*outX), vy+t*(bezierJoinX*inY+bezierJoinY*outY),
	)
	p.CubeTo(
		vx+t*bezierEdgeB*outX, vy+t*bezierEdgeB*outY,
		vx+t*bezierEdgeA*outX, vy+t*bezierEdgeA*outY,
		vx+t*outX, vy+t*outY,
	)
}

// Surface 是一块连续圆角的面：底色/渐变与可选细边。它是 mygo 的 Material，经 Paint 挂到元素上。
type Surface struct {
	Shape Shape
	// Fill 是底色。
	Fill style.Color
	// Gradient 非零时替代 Fill 沿连续圆角轮廓填充线性渐变。
	Gradient ui.LinearGradient
	// Edge 不是零值时沿轮廓描一圈细边（Width 宽，默认 1）。
	Edge  style.Color
	Width float32
	// OpenTop/OpenBottom 仅用于分段卡片的首、中、尾段，跳过与相邻段衔接那一侧的描边。
	OpenTop    bool
	OpenBottom bool
}

// BorderlessSurface 是不含描边与毛玻璃的连续圆角面，在编译期保证内嵌块等场景不会叠加外框。
type BorderlessSurface struct {
	Shape    Shape
	Fill     style.Color
	Gradient ui.LinearGradient
}

func (b BorderlessSurface) hasFill() bool {
	return hasGradient(b.Gradient) || b.Fill.A > 0
}

// Paint 给元素 e 挂上无描边连续圆角面，并同步圆角半径供裁切、阴影和焦点框使用。
func (b BorderlessSurface) Paint(e ui.Element) ui.Element {
	r := b.Shape.Radii
	e.Style(style.Radius(r[0], r[1], r[2], r[3]))
	if b.hasFill() {
		e = e.Material(b)
	}
	return e
}

// PaintMaterial 绘制无描边连续圆角面的底色或渐变。
func (b BorderlessSurface) PaintMaterial(p *ui.Painter, box ui.Rect, _ [4]float32) {
	paintShapeFill(p, box, b.Shape, b.Fill, b.Gradient, false, false)
}

// Segment 返回适用于纵向分段卡片某一段的 Surface：仅首段保留顶角与顶边、仅末段保留底角与底边。
func (s Surface) Segment(first, last bool) Surface {
	if first && last {
		return s
	}
	r := s.Shape.Radii
	if !first {
		r[0], r[1] = 0, 0
	}
	if !last {
		r[2], r[3] = 0, 0
	}
	s.Shape = Shape{Radii: r}
	s.OpenTop = !first
	s.OpenBottom = !last
	return s
}

func hasGradient(g ui.LinearGradient) bool {
	return g.From.A > 0 || g.To.A > 0 || len(g.Stops) > 0
}

func (s Surface) hasFill() bool {
	return hasGradient(s.Gradient) || s.Fill.A > 0
}

type surfaceEdge struct {
	shape      Shape
	edge       style.Color
	width      float32
	openTop    bool
	openBottom bool
}

func snapSegmentBox(box ui.Rect, scale float32, openTop, openBottom bool) ui.Rect {
	if !openTop && !openBottom {
		return box
	}
	if scale <= 0 {
		scale = 1
	}
	top, bot := box.Y, box.Y+box.H
	if openTop {
		top = float32(math.Round(float64(top*scale))) / scale
	}
	if openBottom {
		bot = float32(math.Round(float64(bot*scale))) / scale
	}
	box.Y, box.H = top, max(0, bot-top)
	return box
}

func (e surfaceEdge) paint(p *ui.Painter, box ui.Rect) {
	if e.edge.A == 0 {
		return
	}
	box = snapSegmentBox(box, p.Scale(), e.openTop, e.openBottom)
	width := e.width
	if width == 0 {
		width = 1
	}
	path := shapePaths.Get().(*ui.Path)
	defer shapePaths.Put(path)
	e.shape.strokePathAt(path, box.X, box.Y, box.W, box.H, width*0.5, e.openTop, e.openBottom)
	p.StrokePath(path, width, e.edge)
}

// PaintMaterial 单独绘制这块面（背景与描边）。经 Surface.Paint 挂载时背景走 Material、描边走 DrawOver 以免被满宽子元素遮挡。
func (s Surface) PaintMaterial(p *ui.Painter, box ui.Rect, _ [4]float32) {
	s.paintFill(p, box)
	surfaceEdge{s.Shape, s.Edge, s.Width, s.OpenTop, s.OpenBottom}.paint(p, box)
}

func (s Surface) paintFill(p *ui.Painter, box ui.Rect) {
	paintShapeFill(p, box, s.Shape, s.Fill, s.Gradient, s.OpenTop, s.OpenBottom)
}

func paintShapeFill(p *ui.Painter, box ui.Rect, shape Shape, fill style.Color, grad ui.LinearGradient, openTop, openBottom bool) {
	if !hasGradient(grad) && fill.A == 0 {
		return
	}
	box = snapSegmentBox(box, p.Scale(), openTop, openBottom)
	path := shapePaths.Get().(*ui.Path)
	defer shapePaths.Put(path)
	fy, fh := box.Y, box.H
	// 分段卡片衔接边向整像素取齐，避免小数 Y 坐标在抗锯齿路径光栅化时于相邻段之间产生 1px 透底暗缝。
	if openTop {
		top := float32(math.Floor(float64(fy)))
		fh += fy - top
		fy = top
	}
	if openBottom {
		bottom := float32(math.Ceil(float64(fy + fh)))
		fh = bottom - fy
	}
	shape.fillPathAt(path, box.X, fy, box.W, fh)
	switch {
	case hasGradient(grad):
		p.FillPathGradient(path, grad)
	case fill.A > 0:
		p.FillPath(path, fill)
	}
}

// Paint 给元素 e 挂上连续圆角的面与描边，并同步元素的圆角半径供裁切、阴影和焦点框使用。
func (s Surface) Paint(e ui.Element) ui.Element {
	r := s.Shape.Radii
	e.Style(style.Radius(r[0], r[1], r[2], r[3]))
	if s.hasFill() {
		fillOnly := s
		fillOnly.Edge = style.Color{}
		e = e.Material(fillOnly)
	}
	if s.Edge.A > 0 {
		edge := surfaceEdge{s.Shape, s.Edge, s.Width, s.OpenTop, s.OpenBottom}
		e = e.DrawOver(func(p *ui.Painter, box ui.Rect) {
			edge.paint(p, box)
		})
	}
	return e
}

// PaintFocused 给输入区域绘制随键盘焦点变化的边框。
func (s Surface) PaintFocused(e ui.Element, focused func() bool, edge style.Color) ui.Element {
	normal := s.Edge
	border := surfaceEdge{s.Shape, normal, s.Width, s.OpenTop, s.OpenBottom}
	s.Edge = style.Color{}
	s.Paint(e)
	ui.Watch(focused, func(on, _ bool) {
		border.edge = normal
		if on {
			border.edge = edge
		}
		e.Repaint()
	})
	return e.DrawOver(func(p *ui.Painter, box ui.Rect) { border.paint(p, box) })
}

var (
	pointerCursor = style.Of(style.Cursor(style.CursorPointer), style.Disabled(style.Cursor(style.CursorDefault)))
	textCursor    = style.Of(style.Cursor(style.CursorText), style.Disabled(style.Cursor(style.CursorDefault)))
)

// PointerCursor 返回可点击元素使用的手型光标，并在禁用态（含祖先容器被禁用）自动退回默认箭头。
func PointerCursor() style.Attr { return pointerCursor }

// TextCursor 返回输入区域使用的文本光标，并在禁用态自动退回默认箭头。
func TextCursor() style.Attr { return textCursor }

// PaintInteractive 按元素的悬停和按下状态绘制底色；禁用时保留默认底色和光标。
func (s Surface) PaintInteractive(e ui.Element) ui.Element {
	return s.paintInteractive(e, Of().Hover)
}

// OptionRow 让列表里由键盘选中的一行始终可见，悬停其他行时保留选择。
func OptionRow(e ui.Element, selected func() bool) ui.Element {
	e.Role(ui.RoleOption).AccessSelected(selected)
	return Surface{Shape: ShapeRow}.PaintToggle(e, selected)
}

// PaintToggle 只在选中状态变化时换底色，保持按钮和锚定在它上面的弹层。
func (row Surface) PaintToggle(e ui.Element, selected func() bool) ui.Element {
	k := Of()
	row.PaintInteractive(e)
	ui.Watch(selected, func(on, _ bool) {
		fill := row
		if on {
			fill.Fill = k.Chip
		}
		e.Material(buttonSurface{fill, k.Hover, k.Press})
	})
	return e
}

// PaintSidebarInteractive 的悬停底色取侧栏配色。
func (s Surface) PaintSidebarInteractive(e ui.Element) ui.Element {
	return s.paintInteractive(e, Of().SidebarHover)
}

func (s Surface) paintInteractive(e ui.Element, hover style.Color) ui.Element {
	e.Style(PointerCursor())
	return s.Paint(e).Material(buttonSurface{s, hover, Of().Press})
}

type buttonSurface struct {
	surface      Surface
	hover, press style.Color
}

func (b buttonSurface) PaintMaterial(p *ui.Painter, box ui.Rect, _ [4]float32) {
	s := b.surface
	if !p.Disabled() {
		switch {
		case p.Pressed():
			s.Fill = b.press
		case p.Hovered():
			s.Fill = b.hover
		}
	}
	s.paintFill(p, box)
}

// PaintImage 在元素 e 上按连续圆角轮廓裁切绘制图片 src（支持位图 *ui.Bitmap 与矢量图 *ui.SVG；
// Cover 模式按 posY 纵向对齐，Contain 模式完整显示）。fallbackFill 非透明时在图片下方或图片为空时铺底色。
func PaintImage(e ui.Element, shape Shape, src ui.ImageSource, fit ui.Fit, posY float32, fallbackFill style.Color) ui.Element {
	r := shape.Radii
	e.Style(style.Radius(r[0], r[1], r[2], r[3]))
	return e.Draw(func(p *ui.Painter, box ui.Rect) {
		DrawImage(p, box, shape, src, fit, posY, fallbackFill)
	})
}

// DrawImage 在画布的 box 内按 shape 裁切图片，供动画在每次绘制时指定位置和圆角。
func DrawImage(p *ui.Painter, box ui.Rect, shape Shape, src ui.ImageSource, fit ui.Fit, posY float32, fallbackFill style.Color) {
	switch s := src.(type) {
	case *ui.Bitmap:
		if s == nil {
			src = nil
		}
	case *ui.SVG:
		if s == nil {
			src = nil
		}
	}
	if box.W <= 0 || box.H <= 0 || src == nil && fallbackFill.A == 0 {
		return
	}
	path := shapePaths.Get().(*ui.Path)
	defer shapePaths.Put(path)
	shape.fillPathAt(path, box.X, box.Y, box.W, box.H)
	if fallbackFill.A > 0 {
		p.FillPath(path, fallbackFill)
	}
	if src == nil {
		return
	}
	p.ClipPath(path, func() {
		switch s := src.(type) {
		case *ui.Bitmap:
			if fit == ui.Cover {
				iw, ih := s.Size()
				if iw <= 0 || ih <= 0 {
					return
				}
				bw, bh := float32(iw), float32(ih)
				scale := max(box.W/bw, box.H/bh)
				srcW, srcH := box.W/scale, box.H/scale
				region := ui.Rect{
					X: (bw - srcW) * 0.5,
					Y: (bh - srcH) * posY,
					W: srcW,
					H: srcH,
				}
				p.ImageRegion(s, region, box, ui.ImageOptions{})
				return
			}
			p.Image(s, box, fit)
		case *ui.SVG:
			if fit == ui.Cover {
				bw, bh := s.Size()
				if bw <= 0 || bh <= 0 {
					return
				}
				scale := max(box.W/bw, box.H/bh)
				dstW, dstH := bw*scale, bh*scale
				dst := ui.Rect{
					X: box.X + (box.W-dstW)*0.5,
					Y: box.Y + (box.H-dstH)*posY,
					W: dstW,
					H: dstH,
				}
				p.Image(s, dst, ui.FillBox)
				return
			}
			p.Image(s, box, fit)
		default:
			p.Image(src, box, fit)
		}
	})
}

// CardSurface 返回标准卡片的表面样式（ShapeCard、Card 底色、Divider 细边）。
func CardSurface(k *Colors) Surface {
	return Surface{Shape: ShapeCard, Fill: k.Card, Edge: k.Divider}
}

// NestedBlockSurface 返回卡片内无描边内嵌块表面（使用 nestedBlock 底色），编译期保证不会叠加 Edge。
func NestedBlockSurface(k *Colors, shape Shape) BorderlessSurface {
	return BorderlessSurface{Shape: shape, Fill: k.nestedBlock}
}

// TableHeaderAttrs 返回表格吸顶表头的统一样式：nestedBlock 底色与 1 DIP 底部分隔线。
func TableHeaderAttrs(k *Colors) style.Attr {
	return style.Of(style.Background(k.nestedBlock), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider))
}

// CardSegment 给单段或多段连成的卡片元素挂上统一的外边距、连续圆角、细边与裁切，消除相邻段之间的双横线。
func CardSegment(e ui.Element, k *Colors, fill style.Color, first, last bool) ui.Element {
	return Surface{Shape: ShapeCard, Fill: fill, Edge: k.Divider}.Segment(first, last).Paint(e).Style(style.Margin(0, 16), style.Overflow(style.Clip))
}

// InlineBadge 给 RichText 内的行内代码或编号引用挂上统一的圆角底块与左右排版留白（命中 mygo 行内胶囊分支，避免退化为紧贴文字的直角色块）。
func InlineBadge(fill style.Color) style.Attr {
	return style.Of(style.Background(fill), style.Radius(RadiusMicro), style.Padding(0, 4))
}

// Shadow 是浮起元素与弹出菜单的统一阴影：往下偏 4、模糊 16。
func Shadow(e ui.Element, k *Colors) ui.Element {
	return e.Style(style.Shadow(style.BoxShadow{Y: 4, Blur: 16, Color: k.Shadow}))
}

// DialogShadow 是居中模态对话框的深层阴影。
func DialogShadow(e ui.Element, k *Colors) ui.Element {
	return e.Style(style.Shadow(style.BoxShadow{Y: 12, Blur: 48, Color: k.Shadow}))
}

// ControlShadow 是开关、分段控件等小型滑块的轻阴影。
func ControlShadow(e ui.Element, k *Colors) ui.Element {
	return e.Style(controlShadow(k))
}

func controlShadow(k *Colors) style.Attr {
	return style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: k.ControlShadow})
}

// TooltipShadow 是悬停提示气泡的阴影。
func TooltipShadow(e ui.Element, k *Colors) ui.Element {
	return e.Style(style.Shadow(style.BoxShadow{Y: 2, Blur: 8, Color: k.TooltipShadow}))
}

// FloatingShadow 是悬浮操作按钮的轻阴影。
func FloatingShadow(e ui.Element, k *Colors) ui.Element {
	return e.Style(style.Shadow(style.BoxShadow{Y: 2, Blur: 12, Color: k.PanelShadow}))
}
