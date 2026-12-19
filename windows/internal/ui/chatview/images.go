package chatview

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

var (
	errNoLoader    = errors.New("没有取图片的办法")
	errLoadAborted = errors.New("image load aborted")
)

// loadedImage 是取到并解码的一张图。
type loadedImage struct {
	bmp        *ui.Bitmap
	svg        *ui.SVG
	src        ui.ImageSource
	complexSVG bool
	svgData    []byte
	original   []byte // 原始数据，只有 ImageStore.Load 留
	// mime 是按内容认出的类型（sessionproto.ImageMime 或 image/svg+xml），认不出时为空：这时不能复制、保存、打开、拖出去。
	mime string
}

type imageEntry struct {
	mu sync.Mutex
	loadedImage
	err     error
	done    bool
	waiters []func()
	// keep 是查看器请求保留原图时使用的文件服务，完成时释放。
	keep ImageFiles
}

func decodeLoaded(data []byte) (loadedImage, error) {
	var im loadedImage
	if !sessionproto.IsSVG(data) {
		bmp, err := ui.DecodeBitmap(data)
		if err != nil {
			return im, err
		}
		im.bmp, im.src, im.mime = bmp, bmp, sessionproto.ImageMime(data)
		return im, nil
	}
	im.mime = "image/svg+xml"
	decoded, err := ui.DecodeImage(data)
	if err == nil {
		im.src = decoded
		switch v := decoded.(type) {
		case *ui.SVG:
			im.svg = v
		case *ui.Bitmap:
			im.bmp = v
		}
		im.complexSVG = isComplexSVG(data, im.svg)
	} else {
		if parsed, parseErr := ui.ParseSVG(data); parseErr == nil {
			im.svg = parsed
		}
		im.complexSVG = true
	}
	if im.complexSVG {
		im.svgData = data
	}
	return im, err
}

// publish 记下取图的结果，返回的函数通知等着它的各处。有查看器要留原图时，记下之前先把它的文件服务交给 keep；
// 查看 e.keep 与标记完成在同一把锁里，不会漏掉刚登记的。
func (e *imageEntry) publish(im loadedImage, err error, keep func(ImageFiles)) (notify func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if files := e.keep; files != nil && keep != nil {
		e.mu.Unlock()
		keep(files)
		e.mu.Lock()
	}
	e.keep = nil
	e.loadedImage, e.err, e.done = im, err, true
	waiters := e.waiters
	e.waiters = nil
	return func() {
		for _, fn := range waiters {
			fn()
		}
	}
}

func (e *imageEntry) result() (*ui.Bitmap, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.bmp, e.done, e.err
}

func (e *imageEntry) source() (src ui.ImageSource, complexSVG, done bool, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.src, e.complexSVG, e.done, e.err
}

// loadSource 返回供 ImageStore 使用的图像源：无尺寸但成功解析的 SVG 回退返回 e.svg，
// 不覆写共享条目的 e.src 与 e.err，以免污染聊天图片的 complexSVG 占位徽章。
func (e *imageEntry) loadSource() (src ui.ImageSource, done bool, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !isNilImageSource(e.src) {
		return e.src, e.done, e.err
	}
	if e.svg != nil {
		return e.svg, e.done, nil
	}
	return nil, e.done, e.err
}

func (e *imageEntry) viewerState() (src ui.ImageSource, svg *ui.SVG, bmp *ui.Bitmap, complexSVG bool, svgData []byte, done bool, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.src, e.svg, e.bmp, e.complexSVG, e.svgData, e.done, e.err
}

func isNilImageSource(src ui.ImageSource) bool {
	if src == nil {
		return true
	}
	switch v := src.(type) {
	case *ui.Bitmap:
		return v == nil
	case *ui.SVG:
		return v == nil
	}
	return false
}

func isComplexSVG(data []byte, s *ui.SVG) bool {
	if hasUnsupportedSVGTag(data) || s == nil {
		return true
	}
	w, h := s.Size()
	if w <= 0 || h <= 0 {
		return true
	}
	return len(s.Unsupported()) > 0
}

func hasUnsupportedSVGTag(data []byte) bool {
	lower := strings.ToLower(string(data))
	for _, tag := range []string{"<filter", "<foreignobject", "<pattern", "<image"} {
		rest := lower
		for {
			idx := strings.Index(rest, tag)
			if idx < 0 {
				break
			}
			after := idx + len(tag)
			if after == len(rest) {
				return true
			}
			switch rest[after] {
			case ' ', '\t', '\r', '\n', '>', '/':
				return true
			}
			rest = rest[after:]
		}
	}
	return false
}

func (e *imageEntry) addNotify(fn func()) {
	if fn == nil {
		return
	}
	e.mu.Lock()
	done := e.done
	if !done {
		e.waiters = append(e.waiters, fn)
	}
	e.mu.Unlock()
	if done {
		fn()
	}
}

func (ch *Chat) scopedImageKey(im items.Image) string {
	if scope := ch.ImageScope; scope != nil {
		if k := scope(im); k != "" {
			return k
		}
	}
	return im.CacheKey()
}

// imageCache 按图片的缓存键记着载入结果（Chat.image）：同一张图只取一次、只解码一次。entries 只在界面线程上读写。
type imageCache struct {
	entries map[string]*imageEntry
	pending sync.WaitGroup // 还在载入的；测试等它们做完
}

func (ch *Chat) ensureImage(im items.Image, keep ImageFiles) *imageEntry {
	c := ui.Current()
	ic, key := &ch.images, ch.scopedImageKey(im)
	e, hit := ic.entries[key]
	var storeItem *imageStoreItem
	if !hit {
		if ic.entries == nil {
			ic.entries = map[string]*imageEntry{}
		}
		if ch.Images != nil {
			e, storeItem, hit = ch.Images.acquire(key)
			if hit {
				e.addNotify(func() { c.Post(viewstate.Refresh) })
			}
		} else {
			e = &imageEntry{}
		}
		ic.entries[key] = e
	}
	// 新请求先登记再启动。列表已在加载时，与发布加载结果共用同一把锁。
	if keep != nil {
		e.mu.Lock()
		if !e.done {
			e.keep = keep
		}
		e.mu.Unlock()
	}
	if hit {
		return e
	}
	fetch := ch.fetcher(im)
	ic.pending.Add(1)
	store := ch.Images
	go func() {
		defer ic.pending.Done()
		data, err := fetch()
		var loaded loadedImage
		if err == nil {
			loaded, err = decodeLoaded(data)
		}
		if store != nil && storeItem != nil {
			loaded.original = data
		}
		notify := e.publish(loaded, err, func(files ImageFiles) { keepLoaded(files, key, im, data, loaded.mime) })
		if store != nil && storeItem != nil {
			finishSrc, finishErr := storeFinishArgs(loaded, err)
			store.finish(storeItem, finishSrc, int64(len(data)), finishErr)
		}
		c.Post(viewstate.Refresh)
		notify()
	}()
	return e
}

func (ch *Chat) exportableImage(im items.Image) string {
	return ch.exportable(ch.scopedImageKey(im))
}

// ImageBytes 是一张图的原始数据（阻塞，在后台调用）：实时收到的带着 base64 时就地解开，只带了 key 的经 loadInline 取；
// 会话记录里的经 load 取。
func ImageBytes(im items.Image, load func(file, ref string, maxEdge, minEdge int) ([]byte, error), loadInline func(key string) ([]byte, error)) ([]byte, error) {
	switch im.Kind {
	case items.Inline:
		if im.Data != "" {
			return base64.StdEncoding.DecodeString(im.Data)
		}
		if loadInline == nil {
			return nil, errNoLoader
		}
		return loadInline(im.Key)
	case items.Session:
		if load == nil {
			return nil, errNoLoader
		}
		return load(im.File, im.Ref, im.MaxEdge, im.MinEdge)
	}
	return nil, fmt.Errorf("不认识的图片种类 %q", im.Kind)
}

// 在界面线程绑定本次请求的连接。重新连接会替换 Chat 上的加载函数。
func (ch *Chat) fetcher(im items.Image) func() ([]byte, error) {
	switch im.Kind {
	case items.File, items.Remote, items.Linked:
		load := ch.LoadMarkdownImage
		path := im.URL
		if im.Kind == items.File {
			path = im.Path
		}
		return func() ([]byte, error) {
			if load == nil {
				return nil, errNoLoader
			}
			return load(path)
		}
	}
	load, inline := ch.LoadImage, ch.LoadInlineImage
	return func() ([]byte, error) { return ImageBytes(im, load, inline) }
}

// keepLoaded 把看大图正显示着、刚取到的图写成交出去用的本地文件（ImageFiles.Temp），用的是载入时取到的这份数据：
// 拖出去、复制、保存、打开时同一张图从这个文件拿，不再经网络取。图在看大图显示它之前已经载入了的，那时数据没留着，
// 交出去时照旧经 fetcher 再取一次（同一张图这次运行也只取一次）。在后台调。
func keepLoaded(files ImageFiles, key string, im items.Image, data []byte, mime string) {
	if mime == "" {
		return
	}
	name := exportName(im, mime)
	if _, err := files.Temp(key, name, func() ([]byte, error) { return data, nil }); err != nil {
		log.Printf("chat: 看大图的图片没写进临时文件：%v", err)
	}
}

// exportable 是缓存键为 key 的图载入了、认得出类型时它的类型，别的时候为空：只有这时能复制、保存、打开、拖出去。在界面线程上调。
func (ch *Chat) exportable(key string) string {
	e := ch.images.entries[key]
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.bmp == nil && e.svg == nil && !e.complexSVG {
		return ""
	}
	return e.mime
}

func (ch *Chat) thumbnail(im items.Image, size float32) {
	ch.cover(im, size, size, 0.5)
}

// Tile 是 list 的第 index 张图裁切填满 w×h 的一格（裁掉的是两边和下面，竖长的图露出顶上那一段），点了看大图、左右能翻到 list 里
// 别的图（同聊天里的图）；over 不为空时画在图上面（压在图上的文件名）。给盖在聊天窗格上、要显示这个对话的图的页用（对话产物）。
// 格子里画的是短边 TileMinEdge、长边上限 TileMaxEdge 的缩略图（见 TileThumbnail），看大图时才取原图。
// Tile 画一格缩略图并支持点开看大图；copyPath 不为空时悬停显示路径并在右键菜单附带「复制路径」。
func (ch *Chat) Tile(list []items.Image, index int, w, h float32, copyPath string, over func()) ui.Element {
	shown := TileThumbnail(list[index])
	return widget.Surface{Shape: widget.ShapeCard}.Paint(ch.opensShown(ui.Box(), list, index, shown, copyPath)).Style(style.Overflow(style.Clip)).Children(func() {
		ch.cover(shown, w, h, 0)
		if over != nil {
			over()
		}
	})
}

const (
	// TileMinEdge 是 Tile 格缩略图的短边目标像素：200dp 高的格子在 300% DPI 下需 600px 短边才不放大模糊。
	TileMinEdge = 600
	// TileMaxEdge 是 Tile 格缩略图的最长边安全上限（TileMinEdge 的 3 倍），避免超长图体积失控。
	TileMaxEdge = 1800
)

// TileThumbnail 把会话图片 im 转成 Tile 格子使用的缩略图引用：与 Aspect 共用同一缓存键，只取一次。
func TileThumbnail(im items.Image) items.Image {
	return im.ThumbnailMinEdge(TileMinEdge, TileMaxEdge)
}

// Aspect 在组件挂载时开始取图，返回宽高比的绑定。载入前或失败时值为零。
func (ch *Chat) Aspect(im items.Image) func() float32 {
	e := ch.ensureImage(im, nil)
	return viewstate.Bind(func() float32 {
		src, _, _, _ := e.source()
		w, h := imageSourceSize(src)
		if w <= 0 || h <= 0 {
			return 0
		}
		return w / h
	})
}

func imageSourceSize(src ui.ImageSource) (w, h float32) {
	switch v := src.(type) {
	case *ui.Bitmap:
		if v == nil {
			return 0, 0
		}
		iw, ih := v.Size()
		return float32(iw), float32(ih)
	case *ui.SVG:
		if v == nil {
			return 0, 0
		}
		return v.Size()
	}
	return 0, 0
}

func (ch *Chat) cover(im items.Image, w, h, y float32) {
	e := ch.ensureImage(im, nil)
	e.display(func() { coverResult(e, w, h, y) })
}

func coverResult(e *imageEntry, w, h, y float32) {
	k := widget.Of()
	src, complexSVG, done, err := e.source()
	if !isNilImageSource(src) {
		fill := k.Chip
		if s, ok := src.(*ui.SVG); ok {
			fill = widget.For(false).Card
			src = s.WithDark(false)
		}
		widget.PaintImage(ui.Box().Style(style.Width(w), style.Height(h)).Role(ui.RoleImage).Label(locales.ChatImage()), widget.ShapeCard, src, ui.Cover, y, fill)
		return
	}
	box := widget.Surface{Shape: widget.ShapeCard, Fill: k.Chip}.Paint(ui.Box()).Style(style.Width(w), style.Height(h))
	if done {
		if complexSVG {
			box.Style(style.Align(style.Center), style.Justify(style.Center)).Role(ui.RoleImage).Label(locales.ChatImage()).Children(func() {
				ui.Column().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					ui.Icon(iconImage).Style(style.Width(22), style.Height(22), style.TextColor(k.Secondary))
					ui.Text("SVG").Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
				})
			})
			return
		}
		box.Style(style.Align(style.Center), style.Justify(style.Center)).Tooltip(imageError(err)).Children(func() {
			ui.Icon(iconImage).Style(style.Width(22), style.Height(22), style.TextColor(k.Secondary)).Label(locales.ChatImageUnavailable())
		})
		return
	}
	box.Label(locales.ChatImageLoading())
}

const thumbRadius = widget.RadiusCard

// 按原比例显示的图（工具结果里的）：最宽这么多，很高的图限制高度，免得一张图占满几屏。
const (
	imageMaxWidth  = 480
	imageMaxHeight = 340
)

func (ch *Chat) picture(im items.Image) {
	e := ch.ensureImage(im, nil)
	e.display(func() { pictureResult(e) })
}

// display 在取图结束时把占位内容换成图片。
func (e *imageEntry) display(draw func()) {
	ui.DynamicOn(viewstate.Bind(func() bool {
		_, done, _ := e.result()
		return done
	}), func(bool) { draw() })
}

func pictureResult(e *imageEntry) {
	src, complexSVG, done, err := e.source()
	k := widget.Of()
	switch {
	case !isNilImageSource(src):
		w, h := fitSizeSource(src)
		fill := style.Color{}
		if s, ok := src.(*ui.SVG); ok {
			fill = widget.For(false).Card
			src = s.WithDark(false)
		}
		widget.PaintImage(ui.Box().Style(style.Width(w), style.Height(h)).Role(ui.RoleImage).Label(locales.ChatImage()), widget.ShapeCard, src, ui.Contain, 0.5, fill)
	case done && complexSVG:
		widget.Surface{Shape: widget.ShapeControl, Fill: k.Tint}.Paint(ui.Row()).Style(style.Gap(6), style.Align(style.Center), style.Padding(6, 11)).
			Role(ui.RoleImage).Label(locales.ChatImage()).Children(func() {
			ui.Icon(iconImage).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary))
			ui.Text("SVG").Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
		})
	case done:
		widget.Surface{Shape: widget.ShapeControl, Fill: k.Tint}.Paint(ui.Row()).Style(style.Gap(6), style.Align(style.Center), style.Padding(6, 11)).
			Tooltip(imageError(err)).Children(func() {
			ui.Icon(iconImage).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary))
			ui.Text(locales.ChatImageUnavailable()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary))
		})
	default:
		widget.Surface{Shape: widget.ShapeCard, Fill: k.Tint}.Paint(ui.Box()).Style(style.Width(imageMaxWidth/2), style.Height(120)).Label(locales.ChatImageLoading())
	}
}

func fitSizeSource(src ui.ImageSource) (w, h float32) {
	iw, ih := imageSourceSize(src)
	if iw <= 0 || ih <= 0 {
		return 0, 0
	}
	w, h = iw, ih
	if w > imageMaxWidth {
		w, h = imageMaxWidth, h*imageMaxWidth/w
	}
	if h > imageMaxHeight {
		w, h = w*imageMaxHeight/h, imageMaxHeight
	}
	return w, h
}

func imageError(err error) string {
	if err == nil {
		return locales.ChatImageUnavailable()
	}
	return locales.ChatImageUnavailableWhy(err.Error())
}

func (ch *Chat) waitsForTap(im items.Image) bool {
	if !im.Remote() || ch.allowed[im.CacheKey()] || ch.AutoLoadRemote != nil && ch.AutoLoadRemote() {
		return false
	}
	scopedKey := ch.scopedImageKey(im)
	if _, started := ch.images.entries[scopedKey]; started {
		return false
	}
	if ch.Images != nil && ch.Images.HasCompleted(scopedKey) {
		return false
	}
	return true
}

func (ch *Chat) remotePrompt(im items.Image) {
	k := widget.Of()
	site := im.URL[strings.Index(im.URL, "://")+3:]
	if i := strings.IndexByte(site, '/'); i >= 0 {
		site = site[:i]
	}
	b := ui.ButtonBase().Label(locales.ChatLoadImage(site)).Tooltip(im.URL).Style(widget.ButtonFeedback(k.Tint, k.Hover, k.Press), style.Radius(widget.RadiusPill), style.Padding(7, 11))
	b.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Icon(iconImage).Style(style.Width(15), style.Height(15), style.TextColor(k.PrimaryText))
			ui.Text(locales.ChatLoadImage(site)).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
		})
	})
	b.OnClick(viewstate.Action(func() { ch.allowed[im.CacheKey()] = true }))
}
