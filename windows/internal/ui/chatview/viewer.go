package chatview

import (
	"slices"
	"strconv"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 全屏看大图：点聊天里的图时列表发出 OpenImages，调用方建一个 Viewer、挂到窗口最上层。遮罩铺满窗口，是毛玻璃（Viewer.frost），
// 不管外面是浅色深色都用深色配色；在遮罩上点一下（图和按钮以外、标题栏以下，按下松开之间没拖动）关上。打开时图从聊天里被点的那张
// 放大出来，关上时缩回去（viewermotion.go）。顶上是返回和「第几张 / 共几张」，多张时两边是上一张、下一张（也可以按左右键），
// 底下是页码圆点、保存和复制。Esc 关上，Ctrl+C 复制，Ctrl+S 另存为；图上右键是复制、另存为、用默认应用打开（存过的还有在文件夹中显示），
// 没放大时按住图拖出去是一个图片文件（viewerdrag.go），放大后拖动是平移。图要认得出类型才能复制、保存、打开、拖出去。
// 复制把图转成 PNG 放上剪贴板（Windows 上同时给 PNG 和位图两种格式，聊天软件、画图都能粘贴）；保存、打开交给列表的 Files。

// ViewerWebView 是看大图在遇到复杂 SVG（含滤镜、嵌图等）时可选挂载的沙盒网页视图。
type ViewerWebView interface {
	Native() ui.NativeWebView
	Destroy()
}

// Viewer 是一次看大图：看的是哪一组图、第几张。图从发出 OpenImages 的那个列表的缓存里取，不再取一遍。
type Viewer struct {
	from *Chat
	// images 是打开查看器时选中的一组图片。
	images []items.Image
	index  *ui.Signal[int]
	// task 是正在做或刚做完的复制、保存、打开，done 了之后它的 note 写在底栏下面。
	task *task
	// zoom 是这一张的缩放和平移（zoom.go），翻页时回到原大。
	zoom *ui.Signal[zoom]
	// tap 认遮罩上的一次点击：图所在的框里按在图外面的，和框外面的遮罩上的。
	tap tap
	// motion 是开合的动画（viewermotion.go）。at 是这一张上一帧在看大图里的位置（缩放、平移之后，窗口坐标，没有图时是空的）。
	motion motion
	at     ui.Rect
	// outs 是拖出去用的临时文件（按缓存键，viewerdrag.go），图成为当前这张、载入了时开始准备；offered 是最近一次拖出去给的数据。
	outs    map[string]*dragFile
	offered transfer.Data
	// 复杂 SVG 时可选挂载的沙盒 WebView（退场、翻页或销毁看大图时立即销毁）。
	webKey string
	web    ViewerWebView
}

type tap struct {
	armed  bool
	x0, y0 float32
}

const tapSlop = 4

func (t *tap) handle(ev ui.PointerEvent, onBackdrop bool) bool {
	switch ev.Kind {
	case ui.PointerPress:
		t.armed, t.x0, t.y0 = ev.Button == 0 && ev.Clicks == 1 && onBackdrop, ev.X, ev.Y
	case ui.PointerMove:
		if t.armed && max(abs(ev.X-t.x0), abs(ev.Y-t.y0)) > tapSlop {
			t.armed = false
		}
	case ui.PointerCancel:
		t.armed = false
	case ui.PointerRelease:
		hit := t.armed && ev.Button == 0
		t.armed = false
		return hit
	}
	return false
}

func abs(f float32) float32 { return max(f, -f) }

// NewViewer 从 list 的第 index 张看起；图是列表 from 里的（OpenImages 发出来的那组）。打开时从这张在聊天里的位置放大出来。
func NewViewer(from *Chat, list []items.Image, index int) *Viewer {
	v := &Viewer{
		from: from, images: slices.Clone(list),
		index: ui.NewSignal(min(max(index, 0), max(0, len(list)-1))),
		zoom:  ui.NewSignal(zoom{}), motion: motion{closing: ui.NewSignal(false)},
		outs: make(map[string]*dragFile),
	}
	if index >= 0 && index < len(list) {
		v.motion.chat = from.imageBounds(list[index].CacheKey())
	}
	return v
}

// Close 立即销毁看大图内可能持有的沙盒 WebView（如切换对话或关闭窗口时）。
func (v *Viewer) Close() {
	if v == nil {
		return
	}
	if !v.motion.done {
		v.motion.done = true
		v.from.hidden.Set("")
	}
	v.destroyWeb()
}

func (v *Viewer) destroyWeb() {
	if v.web != nil {
		v.web.Destroy()
		v.web = nil
	}
	v.webKey = ""
}

func (v *Viewer) close() {
	if v.motion.closing.Peek() {
		return
	}
	v.destroyWeb()
	v.motion.close(v.at, v.from.imageBounds(v.images[v.index.Peek()].CacheKey()))
	v.tap = tap{}
}

func (v *Viewer) step(d int) {
	if n := v.index.Peek() + d; n >= 0 && n < len(v.images) {
		v.destroyWeb()
		v.task, v.tap = nil, tap{}
		v.zoom.Set(zoom{})
		v.index.Set(n)
	}
}

// 看大图页上下留给两条栏的高度，左右留给翻页键的宽度；页码圆点最多画这么多，再多改显示计数。
const (
	viewerBottom  = 128
	viewerSide    = 76
	maxViewerDots = 12
)

// frost 是遮罩的材质：底下的界面透过来、模糊，叠深色配色的窗口底色压暗，图和按钮在它上面看得清；
// 浅色下压暗更多（0.72），避免白底透出过多让白色按钮难以辨认；半透明关着时是不透明的深色。
// 这里作为看大图毛玻璃遮罩的最小封装保留按深浅色计算的 Window.Alpha，使半透明关闭时回退到不透明深色窗口底色（k.Mask 为纯黑，无法满足该视觉契约）。
func (v *Viewer) frost(dark bool) widget.Frost {
	alpha := float32(0.5)
	if !dark {
		alpha = 0.72
	}
	return widget.Frost{Blur: 16, Tint: widget.For(true).Window.Alpha(alpha)}
}

// shot 是这一帧的这一张：在列表里的样子、缓存键、载入结果，和认出的类型（认不出、没载入时为空，这时不能复制、保存、打开、拖出去）。
type shot struct {
	im         items.Image
	key        string
	src        ui.ImageSource
	svg        *ui.SVG
	bmp        *ui.Bitmap
	complexSVG bool
	svgData    []byte
	done       bool
	err        error
	mime       string
}

// Open 报告本次查看器是否还需要显示，包括正在播放关闭动画的时候。
func (v *Viewer) Open() bool {
	return v != nil && len(v.images) != 0 && !v.motion.done
}

// View 挂载窗口最上层的查看器。翻页或取图完成时替换图片，缩放和平移只更新图片的位置。
func (v *Viewer) View() {
	if !v.Open() {
		return
	}
	v.mountMotion()
	dark := widget.Of().Dark
	ui.Overlay(func() {
		ui.DynamicOn(v.index.Get, func(index int) { v.showImage(v.images[index], dark) })
	})
}

func (v *Viewer) showImage(im items.Image, dark bool) {
	ui.DynamicOn(viewstate.Bind(func() bool { return v.from.waitsForTap(im) }), func(wait bool) {
		s := shot{im: im, key: v.from.scopedImageKey(im)}
		if wait {
			v.page(s, dark)
			return
		}
		e := v.from.ensureImage(im, v.from.Files)
		e.display(func() {
			s.src, s.svg, s.bmp, s.complexSVG, s.svgData, s.done, s.err = e.viewerState()
			s.mime = v.from.exportable(s.key)
			v.page(s, dark)
		})
	})
}

type photoLayout struct {
	room, fit, at ui.Rect
	pose          style.Transform
}

func (v *Viewer) page(s shot, dark bool) {
	size := ui.Current().Size()
	layout := ui.NewMemo(func() photoLayout {
		return place(s.src, photoRoom(size.Get()), v.zoom.Get())
	})
	ui.Watch(func() ui.Rect { return layout.Get().at }, func(r, _ ui.Rect) { v.at = r })
	inFlight := ui.NewMemo(func() bool { return v.flight(layout.Get().at).flying })
	ui.Watch(inFlight.Get, func(flying, _ bool) {
		hidden := ""
		if flying && v.motion.chat.W > 0 {
			hidden = s.im.CacheKey()
		}
		v.from.hidden.Set(hidden)
	})

	page := ui.Themed(widget.Theme(true)).Material(v.frost(dark)).Style(
		style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0),
		ui.LiveOpacity(v.motion.progress),
	).Modal().Role(ui.RoleDialog).Label(locales.ChatViewer()).IgnoreInput(v.motion.closing)
	page.Children(func() {
		ui.Box().Key("backdrop").Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(widget.TitleBarHeight), style.Bottom(0)).OnPointer(func(ev ui.PointerEvent) {
			if v.tap.handle(ev, true) {
				v.close()
			}
		})
		ui.DynamicOn(inFlight.Get, func(flying bool) {
			if !flying && !v.motion.closing.Peek() && s.complexSVG && v.webKey != s.key {
				v.destroyWeb()
				v.webKey = s.key
				if v.from.NewSVGWebView != nil && len(s.svgData) > 0 {
					if wv, err := v.from.NewSVGWebView(s.svgData); err == nil {
						v.web = wv
					}
				}
			}
			v.image(s, layout, flying)
		})
		v.top()
		if len(v.images) > 1 {
			pageButton(widget.IconChevronBack, locales.ChatPreviousImage(), v.index.Peek() > 0, true).OnClick(func() { v.step(-1) })
			pageButton(widget.IconForward, locales.ChatNextImage(), v.index.Peek() < len(v.images)-1, false).OnClick(func() { v.step(1) })
		}
		v.bottom(s)
	})
	ui.Show(inFlight.Get, func() { v.flyingImage(s, layout) })
	ui.Show(func() bool { return !v.motion.closing.Get() }, func() { v.keys(page, s, layout) })
}

// flyingImage 在遮罩上方画运动中的图片，沿动画曲线更新裁切轮廓和透明度。
func (v *Viewer) flyingImage(s shot, layout *ui.Memo[photoLayout]) {
	src := s.src
	var fill style.Color
	if s.svg != nil {
		src, fill = s.svg.WithDark(false), widget.For(false).Card
	}
	f := ui.NewMemo(func() flight { return v.flight(layout.Get().at) })
	box := ui.Box().Key("flying").Style(style.Position(style.Absolute), style.Dynamic(func() style.Attr {
		r := f.Get().rect
		return style.Of(style.Left(r.X), style.Top(r.Y), style.Width(r.W), style.Height(r.H))
	}), ui.LiveOpacity(func() float32 { return f.Get().alpha })).IgnoreInput(true).AccessHidden(true)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		widget.DrawImage(p, r, widget.Rounded(f.Peek().radius), src, ui.Cover, 0.5, fill)
	})
	ui.Watch(func() float32 { return f.Get().radius }, func(_, _ float32) { box.Repaint() })
}

func (v *Viewer) keys(page ui.Element, s shot, layout *ui.Memo[photoLayout]) {
	page.OverlayShortcut(0, ui.KeyEscape, v.close)
	page.OverlayShortcut(0, ui.KeyLeft, func() { v.step(-1) })
	page.OverlayShortcut(0, ui.KeyRight, func() { v.step(1) })
	page.OverlayShortcut(ui.Cmd, ui.KeyC, func() { v.act(s, actCopy) })
	page.OverlayShortcut(ui.Cmd, ui.KeyS, func() { v.act(s, actSave) })
	change := func(factor float32) {
		if isNilImageSource(s.src) || v.web != nil {
			return
		}
		v.adjust(layout.Peek(), func(z *zoom) { z.by(factor, 0, 0, 0, 0) })
	}
	page.OverlayShortcut(ui.Cmd, ui.KeyEqual, func() { change(wheelStep) })
	page.OverlayShortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { change(wheelStep) })
	page.OverlayShortcut(ui.Cmd, ui.KeyMinus, func() { change(1 / wheelStep) })
	page.OverlayShortcut(ui.Cmd, ui.Key0, func() { v.zoom.Set(zoom{}) })
}

func (v *Viewer) adjust(p photoLayout, change func(*zoom)) {
	z := v.zoom.Peek()
	// 窗口尺寸变化后，从显示中的位置继续拖动。
	z.x, z.y = p.pose.X, p.pose.Y
	change(&z)
	z.clamp(p.fit.W, p.fit.H, p.room.W, p.room.H)
	v.zoom.Set(z)
}

func (v *Viewer) busy() bool {
	return v.task != nil && !v.task.done
}

func (v *Viewer) canSave(s shot) bool { return s.mime != "" && v.from.Files != nil && !v.busy() }
func (v *Viewer) canCopy(s shot) bool {
	return s.mime != "" && (s.bmp != nil || s.svg != nil) && !v.busy()
}
func (v *Viewer) canOpen(s shot) bool { return s.mime != "" && v.from.Files != nil && !v.busy() }

func (v *Viewer) act(s shot, act imageAction) {
	switch act {
	case actCopy:
		if !v.canCopy(s) {
			return
		}
	case actSave:
		if !v.canSave(s) {
			return
		}
	case actOpen:
		if !v.canOpen(s) {
			return
		}
	}
	v.task = v.from.start(s.im, s.key, s.mime, act)
	v.task.inViewer = true
	viewstate.Refresh()
}

func place(src ui.ImageSource, room ui.Rect, z zoom) photoLayout {
	p := photoLayout{room: room}
	iw, ih := imageSourceSize(src)
	if iw <= 0 || ih <= 0 || room.W <= 0 || room.H <= 0 {
		return p
	}
	maxScale := float32(2)
	if _, isSVG := src.(*ui.SVG); isSVG {
		maxScale = 4
	}
	scale := min(room.W/iw, room.H/ih, maxScale)
	p.fit.W, p.fit.H = iw*scale, ih*scale
	z.clamp(p.fit.W, p.fit.H, room.W, room.H)
	p.pose = style.Transform{X: z.x, Y: z.y, Scale: z.factor()}
	p.at.W, p.at.H = p.fit.W*z.factor(), p.fit.H*z.factor()
	p.at.X, p.at.Y = room.X+room.W/2+z.x-p.at.W/2, room.Y+room.H/2+z.y-p.at.H/2
	return p
}

func photoRoom(size ui.Size) ui.Rect {
	return ui.Rect{X: viewerSide, Y: widget.TitleBarHeight, W: size.Width - 2*viewerSide, H: size.Height - widget.TitleBarHeight - viewerBottom}
}

// image 是中间的图：放在栏和翻页键之间，可以缩放、拖动（zoom.go）；还在取时转圈，取不到时说一声；没点过的网络图先是「加载图片」。
// layout 跟随窗口尺寸和手势。开合时另外在遮罩上方画移动的图。
func (v *Viewer) image(s shot, layout *ui.Memo[photoLayout], flying bool) {
	k := widget.Of()
	box := ui.Column().Key("image/"+s.key).Style(style.Position(style.Absolute), style.Left(viewerSide), style.Right(viewerSide), style.Top(widget.TitleBarHeight), style.Bottom(viewerBottom), style.Align(style.Center), style.Justify(style.Center))
	if v.from.waitsForTap(s.im) {
		box.Children(func() { v.from.remotePrompt(s.im) })
		return
	}
	if s.complexSVG && v.web != nil && !flying && !v.motion.closing.Peek() {
		box.Style(style.Padding(12)).Children(func() {
			widget.Surface{Shape: widget.ShapeCard, Fill: widget.For(false).Card}.Paint(ui.Box()).Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip)).Children(func() {
				ui.WebView(v.web.Native()).Style(style.Width(style.Fill), style.Height(style.Fill))
			})
		})
		return
	}
	hasVisual := !isNilImageSource(s.src)
	box.Style(style.Overflow(style.Clip), style.Cursor(func() style.CursorShape {
		z := v.zoom.Get()
		if z.dragging {
			return style.CursorGrabbing
		}
		if hasVisual && z.zoomed() {
			return style.CursorGrab
		}
		return style.CursorDefault
	})).OnPointer(func(ev ui.PointerEvent) {
		p := layout.Peek()
		if hasVisual {
			v.adjust(p, func(z *zoom) { z.pointer(ev, p.room.W, p.room.H) })
		}
		if v.tap.handle(ev, !p.at.Contains(ev.Window)) {
			v.close()
		}
	})
	if hasVisual {
		box.OnScroll(func(ev ui.ScrollEvent) bool {
			p := layout.Peek()
			var took bool
			v.adjust(p, func(z *zoom) { took = z.scroll(ev, p.room.W/2, p.room.H/2) })
			return took
		}).OnPinch(func(ev ui.Pinch) {
			p := layout.Peek()
			if ev.Scale > 0 {
				v.adjust(p, func(z *zoom) { z.by(ev.Scale, ev.X, ev.Y, p.room.W/2, p.room.H/2) })
			}
		})
	}
	box.Children(func() {
		switch {
		case hasVisual && flying:
		case hasVisual:
			shown := s.src
			if s.svg != nil {
				shown = s.svg.WithDark(false)
			}
			ui.DynamicOn(func() bool { return v.zoom.Get().zoomed() }, func(zoomed bool) {
				fit := ui.NewMemo(func() ui.Rect { return layout.Get().fit })
				pic := ui.Image(func() ui.ImageSource { return shown }).Fit(ui.Contain).Style(
					style.Width(func() float32 { return fit.Get().W }), style.Height(func() float32 { return fit.Get().H }),
					ui.LivePose(func() style.Transform { return layout.Get().pose }),
				).Label(locales.ChatImage()).Description(func() string { return zoomText(v.zoom.Get().factor()) })
				if s.svg != nil {
					pic.Style(style.Background(widget.For(false).Card))
				}
				if v.from.hasImageMenuFor(s.im, s.key) {
					pic.ContextMenu(func(m *ui.Menu) {
						v.from.imageMenu(m, s.key, s.mime != "", s.bmp != nil || s.svg != nil, v.busy(), true, func(act imageAction) { v.act(s, act) })
					})
				}
				if !zoomed {
					v.dragOut(pic, s)
				}
			})
			if s.complexSVG {
				v.complexSVGBanner(s)
			}
		case s.done && s.complexSVG:
			ui.Column().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Icon(iconImage).Style(style.Width(40), style.Height(40), style.TextColor(k.Secondary))
				ui.Text(locales.PreviewComplexSVGNote()).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary), style.TextAlign(style.Center), style.MaxWidth(420))
				ui.Show(viewstate.Bind(func() bool { return v.canOpen(s) }), func() {
					widget.PrimaryButton(locales.PreviewOpenDefault()).OnClick(func() { v.act(s, actOpen) })
				})
			})
		case s.done:
			ui.Column().Style(style.Gap(10), style.Align(style.Center)).Tooltip(imageError(s.err)).Children(func() {
				ui.Icon(iconImage).Style(style.Width(40), style.Height(40), style.TextColor(k.Secondary))
				ui.Text(locales.ChatImageUnavailable()).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary))
			})
		default:
			widget.Spinner().Style(style.Width(widget.SpinnerLG), style.Height(widget.SpinnerLG)).Label(locales.ChatImageLoading())
		}
	})
}

func (v *Viewer) complexSVGBanner(s shot) {
	k := widget.Of()
	widget.Surface{Shape: widget.ShapeControl, Fill: k.Card, Edge: k.Divider}.Paint(ui.Row()).
		Style(style.Position(style.Absolute), style.Top(8), style.Padding(6, 12), style.Gap(10), style.Align(style.Center)).Children(func() {
		ui.Text(locales.PreviewComplexSVGNote()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
		ui.Show(viewstate.Bind(func() bool { return v.canOpen(s) }), func() {
			widget.SmallButton(locales.PreviewOpenDefault()).OnClick(func() { v.act(s, actOpen) })
		})
	})
}

func (v *Viewer) top() {
	k := widget.Of()
	ui.Row().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Top(0), style.Height(widget.TitleBarHeight), style.Justify(style.Center), style.Align(style.Center)).
		DragWindow().Children(func() {
		if len(v.images) > 1 {
			ui.Text(strconv.Itoa(v.index.Peek()+1)+" / "+strconv.Itoa(len(v.images))).Style(style.FontSize(widget.SizeHeadlineS), style.FontWeight(style.Weight(widget.WeightMetric)), style.TextColor(k.Text))
		}
	})
	widget.IconButton(widget.IconBack, locales.WidgetBack()).Style(style.Position(style.Absolute), style.Left(16), style.Top((widget.TitleBarHeight-32)/2)).
		OnClick(v.close)
}

func pageButton(icon *ui.SVG, label string, enabled, left bool) ui.Element {
	c := ui.Current()
	b := widget.IconButton(icon, label).Style(style.Position(style.Absolute), style.Top(func() float32 { return (widget.TitleBarHeight + c.Size().Get().Height - viewerBottom - 32) / 2 }))
	if left {
		b.Style(style.Left(18))
	} else {
		b.Style(style.Right(18))
	}
	return b.Disabled(!enabled)
}

func (v *Viewer) bottom(s shot) {
	k := widget.Of()
	ui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(viewerBottom), style.Align(style.Center), style.Justify(style.End), style.Padding(0, 0, 18, 0), style.Gap(6)).PassThrough(true).Children(func() {
		if len(v.images) > 1 {
			if len(v.images) <= maxViewerDots {
				ui.Row().Style(style.Gap(6)).Children(func() {
					for i := range v.images {
						dot := k.Quaternary
						if i == v.index.Peek() {
							dot = k.Text
						}
						ui.Box().Key(i).Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot))
					}
				})
			} else {
				ui.Text(strconv.Itoa(v.index.Peek()+1)+" / "+strconv.Itoa(len(v.images))).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
			}
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			barAction(widget.IconDownload, locales.CommonSave()).Disabled(viewstate.Bind(func() bool { return !v.canSave(s) })).OnClick(func() { v.act(s, actSave) })
			barAction(widget.IconCopy, locales.CommonCopy()).Disabled(viewstate.Bind(func() bool { return !v.canCopy(s) })).OnClick(func() { v.act(s, actCopy) })
		})
		v.note()
	})
}

func (v *Viewer) note() {
	k := widget.Of()
	type status struct{ note, saved string }
	ui.DynamicOn(viewstate.Bind(func() (result status) {
		if t := v.task; t != nil {
			result.note, result.saved = t.note, t.saved
		}
		return
	}), func(result status) {
		note, saved := result.note, result.saved
		ui.Row().Style(style.Gap(10), style.Height(16), style.Align(style.Center)).Children(func() {
			ui.Text(note).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(560), style.Shrink(1))
			if files := v.from.Files; saved != "" && files != nil {
				ui.Link(locales.ChatShowInFolder(), "").Style(style.FontSize(widget.SizeBodyXS)).OnClick(func() { files.Reveal(saved) })
			}
		})
	})
}

func barAction(icon *ui.SVG, label string) ui.Element {
	k := widget.Of()
	b := widget.Surface{Shape: widget.ShapeCard}.PaintInteractive(
		ui.ButtonBase().Key(label).Label(label).Style(style.MinWidth(88), style.Padding(8, 12)),
	)
	b.Children(func() {
		ui.Column().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.Width(24), style.Height(24), style.TextColor(k.Text))
			ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text))
		})
	})
	return b
}

func zoomText(z float32) string {
	if z == 1 {
		return locales.ChatZoomActual()
	}
	return locales.ChatZoomPercent(int(z*100 + 0.5))
}
