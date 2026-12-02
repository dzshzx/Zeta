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
	"github.com/egoist/mygo/ui"
)

// errNoLoader：调用方没给取这种图的函数。
var errNoLoader = errors.New("没有取图片的办法")

// imageEntry 是一张图的载入结果。载入在单独的 goroutine 里做，做完置 done。
type imageEntry struct {
	mu  sync.Mutex
	bmp *ui.Bitmap
	// mime 是按内容认出的类型（sessionproto.ImageMime），认不出时为空：这时不能复制、保存、打开、拖出去。
	mime string
	err  error
	done bool
	// keep：看大图在它载入时正显示着它（imageCache.keep），取到的原始数据交给 imageCache.loaded。
	keep bool
}

func (e *imageEntry) result() (*ui.Bitmap, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.bmp, e.done, e.err
}

// imageCache 按图片的缓存键记着载入结果（Chat.image）：同一张图只取一次、只解码一次。entries 只在界面线程上读写。
type imageCache struct {
	entries map[string]*imageEntry
	pending sync.WaitGroup // 还在载入的；测试等它们做完
	// loaded 在标了 keep 的图取到、认出类型之后、标成载入之前调（后台），给它这次取到的原始数据（Chat.keepLoaded）。
	loaded func(im items.Image, data []byte, mime string)
}

// image 返回这个列表里的一张图：还在载入时 done 为 false，第一次见到时在后台开始载入（取法见 fetcher），载完让窗口重画。
func (ch *Chat) image(c *ui.Context, im items.Image) (bmp *ui.Bitmap, done bool, err error) {
	ic, key := &ch.images, im.CacheKey()
	e, ok := ic.entries[key]
	if !ok {
		if ic.entries == nil {
			ic.entries = map[string]*imageEntry{}
		}
		e = &imageEntry{}
		ic.entries[key] = e
		services, fetch := c.Services(), ch.fetcher(im)
		ic.pending.Add(1)
		loaded := ic.loaded
		go func() {
			defer ic.pending.Done()
			data, err := fetch()
			var bmp *ui.Bitmap
			var mime string
			if err == nil {
				bmp, err = ui.DecodeBitmap(data)
			}
			if err == nil {
				mime = sessionproto.ImageMime(data)
			}
			e.mu.Lock()
			keep := e.keep
			e.mu.Unlock()
			if keep && err == nil && loaded != nil {
				loaded(im, data, mime)
			}
			e.mu.Lock()
			e.bmp, e.mime, e.err, e.done = bmp, mime, err, true
			e.mu.Unlock()
			services.Invalidate()
		}()
	}
	return e.result()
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
func ImageBytes(im items.Image, load func(file, ref string, maxEdge int) ([]byte, error), loadInline func(key string) ([]byte, error)) ([]byte, error) {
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
		return load(im.File, im.Ref, im.MaxEdge)
	}
	return nil, fmt.Errorf("不认识的图片种类 %q", im.Kind)
}

// imageBytes 是这个列表里一张图的原始数据：回答里写的图（linked）经 LoadMarkdownImage 取，别的同 ImageBytes。阻塞。
func (ch *Chat) imageBytes(im items.Image) ([]byte, error) {
	if im.Kind == items.Linked {
		if ch.LoadMarkdownImage == nil {
			return nil, errNoLoader
		}
		return ch.LoadMarkdownImage(im.URL)
	}
	return ImageBytes(im, ch.LoadImage, ch.LoadInlineImage)
}

// fetcher 返回取图 im 原始数据的函数（阻塞，在后台调）：读不到时改取 readImage 的那张。条目只在界面线程上读，
// 所以那张先在这里找好。
func (ch *Chat) fetcher(im items.Image) func() ([]byte, error) {
	read, ok := ch.readImage(im)
	return func() ([]byte, error) {
		data, err := ch.imageBytes(im)
		if err != nil && ok {
			return ch.imageBytes(read)
		}
		return data, err
	}
}

// readImage 是回答里写的主机上的图片文件 im 读不到（被删了、挪走了）时用来代替的图：工具读这个文件时结果里的那张（核心给读图片的工具读到的图
// 标上读的文件，items.Image 的 ReadFrom），读过几次取最后一次；不是主机上的文件、没读过、结果里没图时 ok 为 false。同手机版 ChatImage.kt 的 readImage。
// 工具记的是绝对路径，~ 开头的先按 Home 展开再比（手机版在拆回答时就展开了）。
func (ch *Chat) readImage(im items.Image) (items.Image, bool) {
	if im.Kind != items.Linked || im.Remote() {
		return items.Image{}, false
	}
	path := im.URL
	if rest, ok := strings.CutPrefix(path, "~/"); ok && ch.Home != "" {
		path = strings.TrimRight(ch.Home, "/") + "/" + rest
	}
	for i := len(ch.items) - 1; i >= 0; i-- {
		steps := ch.items[i].Steps
		for j := len(steps) - 1; j >= 0; j-- {
			for _, read := range steps[j].Images {
				if read.ReadFrom == path {
					return read, true
				}
			}
		}
	}
	return items.Image{}, false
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
	if e.bmp == nil {
		return ""
	}
	return e.mime
}

// thumbnail 是固定大小、裁切填满的小图（用户消息带的图）。
func (ch *Chat) thumbnail(c *ui.Context, im items.Image, size float32) {
	ch.cover(c, im, size, size, 0.5)
}

// Tile 是 list 的第 index 张图裁切填满 w×h 的一格（裁掉的是两边和下面，竖长的图露出顶上那一段），点了看大图、左右能翻到 list 里
// 别的图（同聊天里的图）；over 不为空时画在图上面（压在图上的文件名）。给盖在聊天窗格上、要显示这个对话的图的页用（会话产物）。
// 格子里画的是最长边 TileEdge 的缩略图，看大图时才取原图。
func (ch *Chat) Tile(c *ui.Context, list []items.Image, index int, w, h float32, over func()) ui.Element {
	return ch.TileWithPath(c, list, index, w, h, "", over)
}

// TileWithPath 同 Tile，另带主机文件路径 copyPath：悬停显示路径，右键菜单附带「复制路径」。
func (ch *Chat) TileWithPath(c *ui.Context, list []items.Image, index int, w, h float32, copyPath string, over func()) ui.Element {
	shown := list[index].Thumbnail(TileEdge)
	return ch.opensShownWithPath(c, ui.Box(c), list, index, shown, copyPath).Radius(thumbRadius).Clip().Children(func() {
		ch.cover(c, shown, w, h, 0)
		if over != nil {
			over()
		}
	})
}

// TileEdge 是 Tile 的格子里画的缩略图最长边多少像素：格子最大约 320×200，高分屏上放大两三倍也够。
const TileEdge = 1024

// Aspect 是图 im 的宽比高；还没取到、取不到时是 0（第一次问时开始取）。
func (ch *Chat) Aspect(c *ui.Context, im items.Image) float32 {
	bmp, _, _ := ch.image(c, im)
	if bmp == nil {
		return 0
	}
	w, h := bmp.Size()
	if w <= 0 || h <= 0 {
		return 0
	}
	return float32(w) / float32(h)
}

// cover 是裁切填满 w×h 的一张图：还在取时是浅灰的占位，取不到时是一个图标。y 是上下裁掉时露出哪一段（ObjectPosition 的 y：0 是顶上，0.5 是中间）。
func (ch *Chat) cover(c *ui.Context, im items.Image, w, h, y float32) {
	bmp, done, err := ch.image(c, im)
	box := ui.Box(c).Size(w, h).Radius(thumbRadius).Clip().Background(c.Theme().Text.Alpha(0.06))
	switch {
	case bmp != nil:
		box.Children(func() { ui.Image(c, bmp).Size(w, h).Fit(ui.Cover).ObjectPosition(0.5, y).Label(locales.ChatImage()) })
	case done:
		box.Center().Tooltip(imageError(err)).Children(func() {
			ui.Icon(c, iconImage).FontSize(22).TextColor(c.Theme().TextMuted).Label(locales.ChatImageUnavailable())
		})
	default:
		box.Label(locales.ChatImageLoading())
	}
}

// thumbRadius 是聊天里图的圆角（thumbnail、picture），看大图开合时从它变到 0。
const thumbRadius = 12

// 按原比例显示的图（工具结果里的）：最宽这么多，很高的图限制高度，免得一张图占满几屏。
const (
	imageMaxWidth  = 480
	imageMaxHeight = 340
)

// picture 是按原比例铺开的一张图；网络图先是「加载图片」，点了才取。
func (ch *Chat) picture(c *ui.Context, im items.Image) {
	if ch.waitsForTap(im) {
		ch.remotePrompt(c, im)
		return
	}
	bmp, done, err := ch.image(c, im)
	t := c.Theme()
	switch {
	case bmp != nil:
		w, h := fitSize(bmp)
		ui.Image(c, bmp).Size(w, h).Fit(ui.Contain).Radius(thumbRadius).Label(locales.ChatImage())
	case done:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(6, 11).Radius(10).Background(t.Text.Alpha(0.05)).
			Tooltip(imageError(err)).Children(func() {
			ui.Icon(c, iconImage).FontSize(14).TextColor(t.TextMuted)
			ui.Text(c, locales.ChatImageUnavailable()).FontSize(12).TextColor(t.TextMuted)
		})
	default:
		ui.Box(c).Size(imageMaxWidth/2, 120).Radius(thumbRadius).Background(t.Text.Alpha(0.05)).Label(locales.ChatImageLoading())
	}
}

// fitSize 是图按原比例放进最大宽高后的大小（像素当作 DIP）。
func fitSize(bmp *ui.Bitmap) (w, h float32) {
	iw, ih := bmp.Size()
	if iw <= 0 || ih <= 0 {
		return 0, 0
	}
	w, h = float32(iw), float32(ih)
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

// waitsForTap：网络图还没经用户点过（同手机版的 waitsForTap，访问图片地址会把这台电脑的 IP 交给对方的服务器）。
// 设置里开着「自动加载网络图片」（AutoLoadRemote）时不等。
func (ch *Chat) waitsForTap(im items.Image) bool {
	if !im.Remote() || ch.allowed[im.CacheKey()] || ch.AutoLoadRemote != nil && ch.AutoLoadRemote() {
		return false
	}
	_, started := ch.images.entries[im.CacheKey()]
	return !started
}

// remotePrompt 是网络图取之前的一行「加载图片 · 网站」（同手机版的 RemoteImagePrompt），点了取图。
func (ch *Chat) remotePrompt(c *ui.Context, im items.Image) {
	t := c.Theme()
	site := im.URL[strings.Index(im.URL, "://")+3:]
	if i := strings.IndexByte(site, '/'); i >= 0 {
		site = site[:i]
	}
	b := ui.ButtonBase(c).Label(locales.ChatLoadImage(site)).Tooltip(im.URL).Cursor(ui.CursorPointer).Radius(16).Padding(7, 11)
	b.Background(t.Text.Alpha(0.05))
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.09))
	}
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconImage).FontSize(15).TextColor(t.Accent)
			ui.Text(c, locales.ChatLoadImage(site)).FontSize(12.5).TextColor(t.TextMuted).SingleLine().Ellipsis("…").Shrink(1)
		})
	})
	b.OnClick(func() { ch.allowed[im.CacheKey()] = true })
}
