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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

var errNoLoader = errors.New("没有取图片的办法")

type imageEntry struct {
	mu         sync.Mutex
	bmp        *ui.Bitmap
	svg        *ui.SVG
	src        ui.ImageSource
	complexSVG bool
	svgData    []byte
	// mime 是按内容认出的类型（sessionproto.ImageMime 或 image/svg+xml），认不出时为空：这时不能复制、保存、打开、拖出去。
	mime    string
	err     error
	done    bool
	waiters []func()
	// keep：看大图在它载入时正显示着它（imageCache.keep），取到的原始数据交给 imageCache.loaded。
	keep bool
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

// IsComplexSVG 判断 SVG 内容是否包含 mygo 暂不支持的高级特性（<filter、<foreignObject、<pattern、<image 等）
// 或无法由原生 SVG 解析器完整解码。
func IsComplexSVG(data []byte) bool {
	if !sessionproto.IsSVG(data) {
		return false
	}
	if hasUnsupportedSVGTag(data) {
		return true
	}
	s, err := ui.ParseSVG(data)
	if err != nil {
		return true
	}
	w, h := s.Size()
	if w <= 0 || h <= 0 {
		return true
	}
	return len(s.Unsupported()) > 0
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
	if ch.ImageScope != nil {
		if k := ch.ImageScope(im); k != "" {
			return k
		}
	}
	return im.CacheKey()
}

// imageCache 按图片的缓存键记着载入结果（Chat.image）：同一张图只取一次、只解码一次。entries 只在界面线程上读写。
type imageCache struct {
	entries map[string]*imageEntry
	pending sync.WaitGroup // 还在载入的；测试等它们做完
	// loaded 在标了 keep 的图取到、认出类型之后、标成载入之前调（后台），给它这次取到的原始数据（Chat.keepLoaded）。
	loaded func(im items.Image, data []byte, mime string)
}

func (ch *Chat) ensureImage(c *ui.Context, im items.Image) *imageEntry {
	ic, key := &ch.images, ch.scopedImageKey(im)
	e, ok := ic.entries[key]
	if ok {
		return e
	}
	if ic.entries == nil {
		ic.entries = map[string]*imageEntry{}
	}
	var storeItem *imageStoreItem
	if ch.Images != nil {
		var hit bool
		e, storeItem, hit = ch.Images.acquire(key)
		ic.entries[key] = e
		if hit {
			e.addNotify(c.Services().Invalidate)
			return e
		}
	} else {
		e = &imageEntry{}
		ic.entries[key] = e
	}
	services, fetch := c.Services(), ch.fetcher(im)
	ic.pending.Add(1)
	loaded := ic.loaded
	store := ch.Images
	go func() {
		defer ic.pending.Done()
		data, err := fetch()
		var bmp *ui.Bitmap
		var svg *ui.SVG
		var src ui.ImageSource
		var complexSVG bool
		var svgData []byte
		var mime string
		var rawBytes int64
		if err == nil {
			rawBytes = int64(len(data))
			if sessionproto.IsSVG(data) {
				mime = "image/svg+xml"
				decoded, decErr := ui.DecodeImage(data)
				if decErr == nil {
					src = decoded
					switch v := decoded.(type) {
					case *ui.SVG:
						svg = v
					case *ui.Bitmap:
						bmp = v
					}
					complexSVG = isComplexSVG(data, svg)
				} else {
					if parsed, parseErr := ui.ParseSVG(data); parseErr == nil {
						svg = parsed
					}
					complexSVG = true
					err = decErr
				}
				if complexSVG {
					svgData = data
				}
			} else {
				bmp, err = ui.DecodeBitmap(data)
				if err == nil {
					src = bmp
					mime = sessionproto.ImageMime(data)
				}
			}
		}
		e.mu.Lock()
		keep := e.keep
		e.mu.Unlock()
		if keep && mime != "" && loaded != nil {
			loaded(im, data, mime)
		}
		e.mu.Lock()
		e.bmp, e.svg, e.src, e.complexSVG, e.svgData = bmp, svg, src, complexSVG, svgData
		e.mime, e.err, e.done = mime, err, true
		waiters := e.waiters
		e.waiters = nil
		e.mu.Unlock()
		if store != nil && storeItem != nil {
			store.finish(storeItem, src, rawBytes, err)
		}
		services.Invalidate()
		for _, notify := range waiters {
			notify()
		}
	}()
	return e
}

func (ch *Chat) imageSource(c *ui.Context, im items.Image) (src ui.ImageSource, complexSVG, done bool, err error) {
	return ch.ensureImage(c, im).source()
}

func (ch *Chat) viewerImage(c *ui.Context, im items.Image) (src ui.ImageSource, svg *ui.SVG, bmp *ui.Bitmap, complexSVG bool, svgData []byte, done bool, err error) {
	return ch.ensureImage(c, im).viewerState()
}

func (ch *Chat) keepImage(im items.Image) {
	ch.images.keep(ch.scopedImageKey(im))
}

func (ch *Chat) exportableImage(im items.Image) string {
	return ch.exportable(ch.scopedImageKey(im))
}

// keep 标记缓存键为 key、还在载入的图：载入时取到的原始数据交给 loaded。已经载入了的不用标（数据没留着）。在界面线程上调。
func (ic *imageCache) keep(key string) {
	if e := ic.entries[key]; e != nil {
		e.mu.Lock()
		e.keep = !e.done
		e.mu.Unlock()
	}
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

func (ch *Chat) imageBytes(im items.Image) ([]byte, error) {
	switch im.Kind {
	case items.File:
		if ch.LoadMarkdownImage == nil {
			return nil, errNoLoader
		}
		return ch.LoadMarkdownImage(im.Path)
	case items.Remote, items.Linked:
		if ch.LoadMarkdownImage == nil {
			return nil, errNoLoader
		}
		return ch.LoadMarkdownImage(im.URL)
	}
	return ImageBytes(im, ch.LoadImage, ch.LoadInlineImage)
}

func (ch *Chat) fetcher(im items.Image) func() ([]byte, error) {
	return func() ([]byte, error) { return ch.imageBytes(im) }
}

// keepLoaded 把看大图正显示着、刚取到的图写成交出去用的本地文件（ImageFiles.Temp），用的是载入时取到的这份数据：
// 拖出去、复制、保存、打开时同一张图从这个文件拿，不再经网络取。图在看大图显示它之前已经载入了的，那时数据没留着，
// 交出去时照旧经 fetcher 再取一次（同一张图这次运行也只取一次）。在后台调。
func (ch *Chat) keepLoaded(im items.Image, data []byte, mime string) {
	files := ch.Files
	if files == nil || mime == "" {
		return
	}
	name := exportName(im, mime)
	if _, err := files.Temp(im.CacheKey(), name, func() ([]byte, error) { return data, nil }); err != nil {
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

func (ch *Chat) thumbnail(c *ui.Context, im items.Image, size float32) {
	ch.cover(c, im, size, size, 0.5)
}

// Tile 是 list 的第 index 张图裁切填满 w×h 的一格（裁掉的是两边和下面，竖长的图露出顶上那一段），点了看大图、左右能翻到 list 里
// 别的图（同聊天里的图）；over 不为空时画在图上面（压在图上的文件名）。给盖在聊天窗格上、要显示这个对话的图的页用（对话产物）。
// 格子里画的是短边 TileMinEdge、长边上限 TileMaxEdge 的缩略图（见 TileThumbnail），看大图时才取原图。
// Tile 画一格缩略图并支持点开看大图；copyPath 不为空时悬停显示路径并在右键菜单附带「复制路径」。
func (ch *Chat) Tile(c *ui.Context, list []items.Image, index int, w, h float32, copyPath string, over func()) ui.Element {
	shown := TileThumbnail(list[index])
	return widget.Surface{Shape: widget.ShapeCard}.Paint(ch.opensShown(c, ui.Box(c), list, index, shown, copyPath)).Clip().Children(func() {
		ch.cover(c, shown, w, h, 0)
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

// Aspect 是图 im 的宽比高；还没取到、取不到时是 0（第一次问时开始取）。
func (ch *Chat) Aspect(c *ui.Context, im items.Image) float32 {
	src, _, _, _ := ch.imageSource(c, im)
	w, h := imageSourceSize(src)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w / h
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

func (ch *Chat) cover(c *ui.Context, im items.Image, w, h, y float32) {
	k := widget.Of(c)
	src, complexSVG, done, err := ch.imageSource(c, im)
	if !isNilImageSource(src) {
		fill := k.Chip
		if s, ok := src.(*ui.SVG); ok {
			fill = widget.For(false).Card
			src = s.WithDark(false)
		}
		widget.PaintImage(ui.Box(c).Size(w, h).Role(ui.RoleImage).Label(locales.ChatImage()), widget.ShapeCard, src, ui.Cover, y, fill)
		return
	}
	box := widget.Surface{Shape: widget.ShapeCard, Fill: k.Chip}.Paint(ui.Box(c)).Size(w, h)
	if done {
		if complexSVG {
			box.Center().Role(ui.RoleImage).Label(locales.ChatImage()).Children(func() {
				ui.Column(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconImage).Size(22, 22).TextColor(k.Secondary)
					ui.Text(c, "SVG").FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
				})
			})
			return
		}
		box.Center().Tooltip(imageError(err)).Children(func() {
			ui.Icon(c, iconImage).Size(22, 22).TextColor(k.Secondary).Label(locales.ChatImageUnavailable())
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

func (ch *Chat) picture(c *ui.Context, im items.Image) {
	src, complexSVG, done, err := ch.imageSource(c, im)
	k := widget.Of(c)
	switch {
	case !isNilImageSource(src):
		w, h := fitSizeSource(src)
		fill := ui.Color{}
		if s, ok := src.(*ui.SVG); ok {
			fill = widget.For(false).Card
			src = s.WithDark(false)
		}
		widget.PaintImage(ui.Box(c).Size(w, h).Role(ui.RoleImage).Label(locales.ChatImage()), widget.ShapeCard, src, ui.Contain, 0.5, fill)
	case done && complexSVG:
		widget.Surface{Shape: widget.ShapeControl, Fill: k.Tint}.Paint(ui.Row(c)).Gap(6).AlignItems(ui.Center).Padding(6, 11).
			Role(ui.RoleImage).Label(locales.ChatImage()).Children(func() {
			ui.Icon(c, iconImage).Size(14, 14).TextColor(k.Secondary)
			ui.Text(c, "SVG").FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
		})
	case done:
		widget.Surface{Shape: widget.ShapeControl, Fill: k.Tint}.Paint(ui.Row(c)).Gap(6).AlignItems(ui.Center).Padding(6, 11).
			Tooltip(imageError(err)).Children(func() {
			ui.Icon(c, iconImage).Size(14, 14).TextColor(k.Secondary)
			ui.Text(c, locales.ChatImageUnavailable()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
		})
	default:
		widget.Surface{Shape: widget.ShapeCard, Fill: k.Tint}.Paint(ui.Box(c)).Size(imageMaxWidth/2, 120).Label(locales.ChatImageLoading())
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

func (ch *Chat) remotePrompt(c *ui.Context, im items.Image) {
	k := widget.Of(c)
	site := im.URL[strings.Index(im.URL, "://")+3:]
	if i := strings.IndexByte(site, '/'); i >= 0 {
		site = site[:i]
	}
	b := ui.ButtonBase(c).Label(locales.ChatLoadImage(site)).Tooltip(im.URL).Cursor(ui.CursorPointer).Radius(widget.RadiusPill).Padding(7, 11)
	switch {
	case b.Pressed():
		b.Background(k.Press)
	case b.Hovered():
		b.Background(k.Hover)
	default:
		b.Background(k.Tint)
	}
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconImage).Size(15, 15).TextColor(k.PrimaryText)
			ui.Text(c, locales.ChatLoadImage(site)).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1)
		})
	})
	b.OnClick(func() { ch.allowed[im.CacheKey()] = true })
}
