package chatview

import (
	"slices"
	"strconv"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 全屏看大图：点聊天里的图时列表发出 OpenImages，调用方建一个 Viewer、每帧画在窗口最上层。遮罩铺满窗口，是毛玻璃（Viewer.frost），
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
	// images 是这一组图，关上后为空。
	images []items.Image
	index  int
	// task 是正在做或刚做完的复制、保存、打开，done 了之后它的 note 写在底栏下面。
	task *task
	// zoom 是这一张的缩放和平移（zoom.go），翻页时回到原大。
	zoom zoom
	// tap 认遮罩上的一次点击：图所在的框里按在图外面的，和框外面的遮罩上的。
	tap tap
	// motion 是开合的动画（viewermotion.go）。at 是这一张上一帧在看大图里的位置（缩放、平移之后，窗口坐标，没有图时是空的）。
	motion motion
	at     ui.Rect
	// outs 是拖出去用的临时文件（按缓存键，viewerdrag.go），图成为当前这张、载入了时开始准备；offered 是最近一次拖出去给的数据。
	outs    map[string]*dragFile
	offered transfer.Data
	// 复杂 SVG 时可选挂载的沙盒 WebView（退场、翻页或销毁看大图时立即销毁）。
	webKey    string
	web       ViewerWebView
	webFailed bool
}

type tap struct {
	armed  bool
	x0, y0 float32
}

const tapSlop = 4

func (t *tap) handle(ev ui.InputEvent, onBackdrop bool) bool {
	switch ev.Kind {
	case ui.InputPointerDown:
		t.armed, t.x0, t.y0 = ev.Button == 0 && ev.Clicks == 1 && onBackdrop, ev.X, ev.Y
	case ui.InputPointerMove:
		if t.armed && max(abs(ev.X-t.x0), abs(ev.Y-t.y0)) > tapSlop {
			t.armed = false
		}
	case ui.InputPointerUp:
		hit := t.armed && ev.Button == 0
		t.armed = false
		return hit
	}
	return false
}

func abs(f float32) float32 { return max(f, -f) }

func pointer(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerDown, ui.InputPointerUp:
		return ev.Button == 0
	case ui.InputPointerMove:
		return true
	}
	return false
}

// NewViewer 从 list 的第 index 张看起；图是列表 from 里的（OpenImages 发出来的那组）。打开时从这张在聊天里的位置放大出来。
func NewViewer(from *Chat, list []items.Image, index int) *Viewer {
	v := &Viewer{from: from, images: slices.Clone(list), index: index, outs: map[string]*dragFile{}}
	if index >= 0 && index < len(list) {
		v.motion.chat = from.placed[list[index].CacheKey()]
	}
	return v
}

// Close 立即销毁看大图内可能持有的沙盒 WebView（如切换对话或关闭窗口时）。
func (v *Viewer) Close() {
	if v == nil {
		return
	}
	v.destroyWeb()
}

func (v *Viewer) destroyWeb() {
	if v.web != nil {
		v.web.Destroy()
		v.web = nil
	}
	v.webKey = ""
	v.webFailed = false
}

func (v *Viewer) close() {
	if v.motion.closing {
		return
	}
	v.destroyWeb()
	v.motion.close(v.at, v.from.placed[v.images[v.index].CacheKey()])
	v.zoom.dragging, v.tap = false, tap{}
}

func (v *Viewer) step(d int) {
	if n := v.index + d; n >= 0 && n < len(v.images) {
		v.destroyWeb()
		v.index, v.task, v.zoom, v.tap = n, nil, zoom{}, tap{}
	}
}

// source 是一张图在来源列表缓存里的载入结果（位图或原生 SVG）。
func (v *Viewer) source(c *ui.Context, im items.Image) (ui.ImageSource, *ui.SVG, *ui.Bitmap, bool, []byte, bool, error) {
	return v.from.viewerImage(c, im)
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

// View 把看大图画在窗口最上层；返回还开着没有（关上了调用方丢掉它）。
func (v *Viewer) View(c *ui.Context) bool {
	if len(v.images) == 0 || v.motion.done {
		v.destroyWeb()
		return false
	}
	v.index = min(max(v.index, 0), len(v.images)-1)
	if s := v.task; s != nil {
		s.apply(c, v.from)
	}
	s := shot{im: v.images[v.index]}
	s.key = s.im.CacheKey()
	s.src, s.svg, s.bmp, s.complexSVG, s.svgData, s.done, s.err = v.source(c, s.im)
	if !s.done && v.from.Files != nil {
		// 还在取的这张取到时顺手写成交出去用的本地文件，拖出去、复制、保存、打开不用再取（Chat.keepLoaded）
		v.from.keepImage(s.im)
	}
	s.mime = v.from.exportableImage(s.im)
	fit, at := v.place(c, s.src)
	v.at = at
	dark := widget.Of(c).Dark
	ui.Overlay(c, func() {
		// 毛玻璃代替深色主题的底色铺满这一层（Themed 默认铺不透明的主题底色）；开合时连同按钮一起淡入淡出
		page := ui.Themed(c, widget.Theme(true)).Material(v.frost(dark)).Absolute().Left(0).Top(0).Right(0).Bottom(0)
		f := v.animate(c, page, s.key, at)
		if !f.flying && !v.motion.closing && s.complexSVG && v.webKey != s.key {
			v.destroyWeb()
			v.webKey = s.key
			if v.from.NewSVGWebView != nil && len(s.svgData) > 0 {
				if wv, err := v.from.NewSVGWebView(s.svgData); err == nil && wv != nil {
					v.web = wv
				} else {
					v.webFailed = true
				}
			} else {
				v.webFailed = true
			}
		}
		page = page.Modal().Role(ui.RoleDialog).Label(locales.ChatViewer()).Opacity(f.reveal).IgnoreInput(v.motion.closing)
		page.Children(func() {
			// 标题栏以下的遮罩，在最底层：点了关上。图所在的框、按钮、两条栏画在它上面，各自接各自的点击
			ui.Box(c.Key("backdrop")).Absolute().Left(0).Right(0).Top(widget.TitleBarHeight).Bottom(0).HandleInput(v.backdropInput)
			v.image(c, s, fit, f.flying)
			v.top(c)
			if len(v.images) > 1 {
				pageButton(c, widget.IconChevronBack, locales.ChatPreviousImage(), v.index > 0, true).OnClick(func() { v.step(-1) })
				pageButton(c, widget.IconForward, locales.ChatNextImage(), v.index < len(v.images)-1, false).OnClick(func() { v.step(1) })
			}
			v.bottom(c, s)
		})
		if f.flying {
			// 飞着的图在遮罩上面，不随遮罩淡入淡出
			flySrc := s.src
			var flyFill ui.Color
			if s.svg != nil {
				flySrc = s.svg.WithDark(false)
				flyFill = widget.For(false).Card
			}
			widget.PaintImage(
				ui.Box(c.Key("flying")).Absolute().Left(f.rect.X).Top(f.rect.Y).Size(f.rect.W, f.rect.H),
				widget.Rounded(f.radius),
				flySrc,
				ui.Cover,
				0.5,
				flyFill,
			).Opacity(f.alpha).IgnoreInput(true).AccessHidden(true)
		}
		if !v.motion.closing {
			v.keys(c, page, s, fit)
		}
	})
	return true
}

func (v *Viewer) keys(c *ui.Context, page ui.Element, s shot, fit ui.Rect) {
	room := v.room(c)
	hasVisual := !isNilImageSource(s.src) && v.web == nil
	switch {
	case page.OverlayShortcut(0, ui.KeyEscape):
		v.close()
		c.Invalidate()
	case page.OverlayShortcut(0, ui.KeyLeft):
		v.step(-1)
	case page.OverlayShortcut(0, ui.KeyRight):
		v.step(1)
	case page.OverlayShortcut(ui.Cmd, ui.KeyC):
		v.act(c, s, actCopy)
	case page.OverlayShortcut(ui.Cmd, ui.KeyS):
		v.act(c, s, actSave)
	case page.OverlayShortcut(ui.Cmd, ui.KeyEqual), page.OverlayShortcut(ui.Cmd|ui.Shift, ui.KeyEqual):
		if hasVisual {
			v.zoom.by(wheelStep, 0, 0, 0, 0)
			v.zoom.clamp(fit.W, fit.H, room.W, room.H)
		}
	case page.OverlayShortcut(ui.Cmd, ui.KeyMinus):
		if hasVisual {
			v.zoom.by(1/wheelStep, 0, 0, 0, 0)
			v.zoom.clamp(fit.W, fit.H, room.W, room.H)
		}
	case page.OverlayShortcut(ui.Cmd, ui.Key0):
		v.zoom.reset()
	}
}

func (v *Viewer) busy() bool {
	if t := v.task; t != nil {
		done, _, _ := t.state()
		return !done
	}
	return false
}

func (v *Viewer) canSave(s shot) bool { return s.mime != "" && v.from.Files != nil && !v.busy() }
func (v *Viewer) canCopy(s shot) bool {
	return s.mime != "" && (s.bmp != nil || s.svg != nil) && !v.busy()
}
func (v *Viewer) canOpen(s shot) bool { return s.mime != "" && v.from.Files != nil && !v.busy() }

func (v *Viewer) act(c *ui.Context, s shot, act imageAction) {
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
	v.task = v.from.start(c, s.im, s.key, s.mime, act)
}

func (v *Viewer) backdropInput(ev ui.InputEvent) bool {
	if v.tap.handle(ev, true) {
		v.close()
	}
	return pointer(ev)
}

func (v *Viewer) place(c *ui.Context, src ui.ImageSource) (fit, at ui.Rect) {
	iw, ih := imageSourceSize(src)
	if iw <= 0 || ih <= 0 {
		return ui.Rect{}, ui.Rect{}
	}
	room := v.room(c)
	if room.W <= 0 || room.H <= 0 {
		return ui.Rect{}, ui.Rect{}
	}
	maxScale := float32(2)
	if _, isSVG := src.(*ui.SVG); isSVG {
		maxScale = 4
	}
	scale := min(room.W/iw, room.H/ih, maxScale)
	fit.W, fit.H = iw*scale, ih*scale
	v.zoom.clamp(fit.W, fit.H, room.W, room.H)
	z := v.zoom.factor()
	at.W, at.H = fit.W*z, fit.H*z
	at.X, at.Y = room.X+room.W/2+v.zoom.x-at.W/2, room.Y+room.H/2+v.zoom.y-at.H/2
	return fit, at
}

func (v *Viewer) room(c *ui.Context) ui.Rect {
	w, h := c.Size()
	return ui.Rect{X: viewerSide, Y: widget.TitleBarHeight, W: w - 2*viewerSide, H: h - widget.TitleBarHeight - viewerBottom}
}

// image 是中间的图：放在栏和翻页键之间，可以缩放、拖动（zoom.go）；还在取时转圈，取不到时说一声；没点过的网络图先是「加载图片」。
// fit 是原大时的大小；flying 时图正在开合（这里不画，画飞着的那张）。
func (v *Viewer) image(c *ui.Context, s shot, fit ui.Rect, flying bool) {
	k := widget.Of(c)
	room := v.room(c)
	box := ui.Column(c.Key("image/" + s.key)).Absolute().Left(viewerSide).Right(viewerSide).Top(widget.TitleBarHeight).
		Bottom(viewerBottom).Center()
	if v.from.waitsForTap(s.im) {
		box.Children(func() { v.from.remotePrompt(c, s.im) })
		return
	}
	if s.complexSVG && v.web != nil && !flying && !v.motion.closing {
		box.Padding(12).Children(func() {
			widget.Surface{Shape: widget.ShapeCard, Fill: widget.For(false).Card}.Paint(ui.Box(c)).Fill().Clip().Children(func() {
				ui.WebView(c, v.web.Native()).Fill()
			})
		})
		return
	}
	hasVisual := !isNilImageSource(s.src)
	// 图上一帧在框里的位置
	onImage := ui.Rect{X: v.at.X - room.X, Y: v.at.Y - room.Y, W: v.at.W, H: v.at.H}
	// 滚轮、捏合缩放，放大后拖动，双击切换（zoom.go）；按在图外面点一下是点了遮罩，关上。放大的图超出这块地方的部分不画，免得盖住两条栏
	box.Clip().HandleInput(func(ev ui.InputEvent) bool {
		took := hasVisual && v.zoom.handle(ev, room.W, room.H)
		if took {
			v.zoom.clamp(fit.W, fit.H, room.W, room.H)
		}
		on := onImage.Contains(ev.X, ev.Y)
		if v.tap.handle(ev, !on) {
			v.close()
			return true
		}
		// 没放大时按在图上的那一下留给图自己：按住拖是把图拖出去（viewerdrag.go）
		if ev.Kind == ui.InputPointerDown && on && !v.zoom.zoomed() && !took {
			return false
		}
		return took || pointer(ev)
	})
	if hasVisual && v.zoom.zoomed() {
		if v.zoom.dragging {
			box.Cursor(ui.CursorGrabbing)
		} else {
			box.Cursor(ui.CursorGrab)
		}
	}
	box.Children(func() {
		switch {
		case hasVisual && flying:
		case hasVisual:
			z := v.zoom.factor()
			shown := s.src
			if s.svg != nil {
				shown = s.svg.WithDark(false)
			}
			pic := ui.Image(c, shown).Size(fit.W, fit.H).Fit(ui.Contain).Scale(z, z).Translate(v.zoom.x, v.zoom.y).
				Label(locales.ChatImage()).Description(zoomText(z))
			if s.svg != nil {
				pic.Background(widget.For(false).Card)
			}
			if v.from.hasImageMenuFor(s.im, s.key) {
				pic.ContextMenu(func(m *ui.Menu) {
					v.from.imageMenu(m, s.key, s.mime != "", s.bmp != nil || s.svg != nil, v.busy(), true, func(act imageAction) { v.act(c, s, act) })
				})
			}
			v.dragOut(c, pic, s)
			if s.complexSVG {
				v.complexSVGBanner(c, s)
			}
		case s.done && s.complexSVG:
			ui.Column(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconImage).Size(40, 40).TextColor(k.Secondary)
				ui.Text(c, locales.PreviewComplexSVGNote()).FontSize(widget.SizeBodyM).TextColor(k.Secondary).TextAlign(ui.Center).MaxWidth(420)
				if v.canOpen(s) {
					widget.PrimaryButton(c, locales.PreviewOpenDefault()).OnClick(func() { v.act(c, s, actOpen) })
				}
			})
		case s.done:
			ui.Column(c).Gap(10).AlignItems(ui.Center).Tooltip(imageError(s.err)).Children(func() {
				ui.Icon(c, iconImage).Size(40, 40).TextColor(k.Secondary)
				ui.Text(c, locales.ChatImageUnavailable()).FontSize(widget.SizeBodyM).TextColor(k.Secondary)
			})
		default:
			widget.Spinner(c).Size(widget.SpinnerLG, widget.SpinnerLG).Label(locales.ChatImageLoading())
		}
	})
}

func (v *Viewer) complexSVGBanner(c *ui.Context, s shot) {
	k := widget.Of(c)
	widget.Surface{Shape: widget.ShapeControl, Fill: k.Card, Edge: k.Divider}.Paint(ui.Row(c)).
		Absolute().Top(8).Padding(6, 12).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.PreviewComplexSVGNote()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
		if v.canOpen(s) {
			widget.SmallButton(c, locales.PreviewOpenDefault()).OnClick(func() { v.act(c, s, actOpen) })
		}
	})
}

func (v *Viewer) top(c *ui.Context) {
	k := widget.Of(c)
	ui.Row(c).Absolute().Left(0).Right(0).Top(0).Height(widget.TitleBarHeight).Justify(ui.Center).AlignItems(ui.Center).
		DragWindow().Children(func() {
		if len(v.images) > 1 {
			ui.Text(c, strconv.Itoa(v.index+1)+" / "+strconv.Itoa(len(v.images))).FontSize(widget.SizeHeadlineS).FontWeight(widget.WeightMetric).
				TextColor(k.Text)
		}
	})
	widget.IconButton(c, widget.IconBack, locales.WidgetBack()).Absolute().Left(16).Top((widget.TitleBarHeight - 32) / 2).
		OnClick(v.close)
}

func pageButton(c *ui.Context, icon *ui.SVG, label string, enabled, left bool) ui.Element {
	_, h := c.Size()
	b := widget.IconButton(c, icon, label).Absolute().Top((widget.TitleBarHeight + h - viewerBottom - 32) / 2)
	if left {
		b.Left(18)
	} else {
		b.Right(18)
	}
	return b.Disabled(!enabled)
}

func (v *Viewer) bottom(c *ui.Context, s shot) {
	k := widget.Of(c)
	ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Height(viewerBottom).AlignItems(ui.Center).Justify(ui.End).
		Padding(0, 0, 18, 0).Gap(6).PassThrough().Children(func() {
		if len(v.images) > 1 {
			if len(v.images) <= maxViewerDots {
				ui.Row(c).Gap(6).Children(func() {
					for i := range v.images {
						dot := k.Quaternary
						if i == v.index {
							dot = k.Text
						}
						ui.Box(c.Key(i)).Size(6, 6).Radius(3).Background(dot)
					}
				})
			} else {
				ui.Text(c, strconv.Itoa(v.index+1)+" / "+strconv.Itoa(len(v.images))).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			}
		}
		ui.Row(c).Gap(8).Children(func() {
			barAction(c, widget.IconDownload, locales.CommonSave(), !v.canSave(s)).OnClick(func() { v.act(c, s, actSave) })
			barAction(c, widget.IconCopy, locales.CommonCopy(), !v.canCopy(s)).OnClick(func() { v.act(c, s, actCopy) })
		})
		v.note(c)
	})
}

func (v *Viewer) note(c *ui.Context) {
	k := widget.Of(c)
	note, saved := "", ""
	if s := v.task; s != nil {
		_, note, saved = s.state()
	}
	ui.Row(c).Gap(10).Height(16).AlignItems(ui.Center).Children(func() {
		ui.Text(c, note).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Ellipsis("…").MaxWidth(560).Shrink(1)
		if files := v.from.Files; saved != "" && files != nil {
			ui.Link(c, locales.ChatShowInFolder(), "").FontSize(widget.SizeBodyXS).OnClick(func() { files.Reveal(saved) })
		}
	})
}

func barAction(c *ui.Context, icon *ui.SVG, label string, disabled bool) ui.Element {
	k := widget.Of(c)
	b := widget.Surface{Shape: widget.ShapeCard}.PaintInteractive(c,
		ui.ButtonBase(c.Key(label)).Label(label).MinWidth(88).Padding(8, 12).Disabled(disabled),
	)
	b.Children(func() {
		ui.Column(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(24, 24).TextColor(k.Text)
			ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(k.Text)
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
