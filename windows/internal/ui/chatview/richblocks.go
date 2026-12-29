package chatview

import (
	"cmp"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const (
	embedBlockLang = "zeta-embed"
	mediaBlockLang = "zeta-media"
)

type mediaBlockPayload struct {
	Path string `json:"path"`
	Alt  string `json:"alt,omitempty"`
	Kind string `json:"kind"`
}

var mdImageInlineRe = regexp.MustCompile(`!\[([^\]]*)\]\((<[^>\r\n]+>|[^)\s\r\n]+)(?:\s+"[^"]*")?\)`)

// mediaExtHints 覆盖 sessionproto.MediaKindByExt 识别的全部音视频扩展名（统一小写），
// 以及 URL 编码的点号 "%2e"，用于不含音视频时跳过整段正则扫描。
var mediaExtHints = []string{
	".mp3", ".wav", ".m4a", ".aac", ".ogg", ".flac", ".opus", ".weba",
	".mp4", ".webm", ".mov", ".m4v", ".mkv", ".ogv", ".3gp",
	"%2e",
}

func mayContainMediaExt(src string) bool {
	if !strings.ContainsAny(src, ".%") {
		return false
	}
	lower := strings.ToLower(src)
	for _, ext := range mediaExtHints {
		if strings.Contains(lower, ext) {
			return true
		}
	}
	return false
}

const (
	defaultPreparedMaxEntries = 256
	defaultPreparedMaxBytes   = 4 << 20 // 4 MiB
)

type preparedDisplayKey struct {
	text      string
	cwd       string
	home      string
	streaming bool
}

type preparedDisplayItem struct {
	key    preparedDisplayKey
	output string
	bytes  int
}

// preparedDisplayCache 有界 LRU 缓存已完成嵌入/媒体改写与 LaTeX 归一化的 Markdown 文本。
// 仅在界面线程访问；按 (原文, cwd, home, streaming) 键入并记录所属条目以便精准失效。
type preparedDisplayCache struct {
	maxEntries int
	maxBytes   int
	bytes      int
	order      list.List
	entries    map[preparedDisplayKey]*list.Element
	byOwner    map[string]preparedDisplayKey
	misses     int
}

func newPreparedDisplayCache(maxEntries, maxBytes int) *preparedDisplayCache {
	if maxEntries <= 0 {
		maxEntries = defaultPreparedMaxEntries
	}
	if maxBytes <= 0 {
		maxBytes = defaultPreparedMaxBytes
	}
	return &preparedDisplayCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		entries:    map[preparedDisplayKey]*list.Element{},
		byOwner:    map[string]preparedDisplayKey{},
	}
}

func (c *preparedDisplayCache) getOrCompute(owner, src, cwd, home string, streaming bool, compute func() string) string {
	if c == nil {
		return compute()
	}
	key := preparedDisplayKey{text: src, cwd: cwd, home: home, streaming: streaming}
	if el, ok := c.entries[key]; ok {
		c.order.MoveToFront(el)
		if owner != "" {
			c.byOwner[owner] = key
		}
		return el.Value.(*preparedDisplayItem).output
	}
	c.misses++
	out := compute()
	size := len(src) + len(out)
	if size <= c.maxBytes {
		for len(c.entries) >= c.maxEntries || (c.bytes+size > c.maxBytes && c.order.Len() > 0) {
			back := c.order.Back()
			if back == nil {
				break
			}
			c.removeElement(back)
		}
		item := &preparedDisplayItem{key: key, output: out, bytes: size}
		c.entries[key] = c.order.PushFront(item)
		c.bytes += size
		if owner != "" {
			c.byOwner[owner] = key
		}
	}
	return out
}

func (c *preparedDisplayCache) invalidateOwner(owner string) {
	if c == nil || owner == "" {
		return
	}
	key, ok := c.byOwner[owner]
	if !ok {
		return
	}
	delete(c.byOwner, owner)
	if el, exists := c.entries[key]; exists {
		c.removeElement(el)
	}
}

func (c *preparedDisplayCache) retainOwners(keep map[string]struct{}) {
	if c == nil {
		return
	}
	for owner, key := range c.byOwner {
		if _, ok := keep[owner]; ok {
			continue
		}
		delete(c.byOwner, owner)
		if el, exists := c.entries[key]; exists {
			c.removeElement(el)
		}
	}
}

func (c *preparedDisplayCache) removeElement(el *list.Element) {
	c.order.Remove(el)
	item := el.Value.(*preparedDisplayItem)
	delete(c.entries, item.key)
	c.bytes -= item.bytes
}

// prepareMarkdownDisplay 在送入 mygo Markdown 解析器之前，将交互式小网页标记与本地音视频图片转为专用展示块；
// 流式未定稿阶段同时执行文件链接改写，并隐藏尾部尚未闭合的嵌入标记，避免源码闪烁。
func prepareMarkdownDisplay(src, cwd, home string, streaming bool) string {
	if src == "" {
		return src
	}
	if streaming {
		src = sessionproto.StripIncompleteEmbedTail(src)
		src = sessionproto.RewriteFileLinks(src, cwd, home)
	} else {
		src = sessionproto.NormalizeWebEmbeds(src, cwd, home)
	}
	hasMedia := strings.Contains(src, "![") && mayContainMediaExt(src)
	if !hasMedia && !sessionproto.HasAgentEmbed(src) {
		return src
	}
	var ownLines map[string]bool
	if hasMedia {
		ownLines = imageOnlyLines(src)
	}
	return sessionproto.TransformOutsideCode(src, func(seg string) string {
		seg = sessionproto.ReplaceAgentEmbeds(seg, func(match string, e sessionproto.WebEmbed, ok bool) string {
			if !ok {
				return match
			}
			raw, err := json.Marshal(e)
			if err != nil {
				return match
			}
			return "\n\n````" + embedBlockLang + "\n" + string(raw) + "\n````\n\n"
		})
		if hasMedia {
			seg = rewriteMediaImages(seg, cwd, home, ownLines)
		}
		return seg
	})
}

var (
	mdImageOnlyLineRe = regexp.MustCompile(`^(?:` + mdImageInlineRe.String() + `[ \t]*)+\r?$`)
	findMarkStripper  = strings.NewReplacer("<mark>", "", "</mark>", "", "<u>", "", "</u>", "")
)

// imageOnlyLines 收集顶格写、整行只有图片的行：只有这些行里的音视频能换成卡片，别处（表格、列表、句子、链接里）插进
// 一个代码块会把原来的排版拆散。
func imageOnlyLines(src string) map[string]bool {
	if !mayContainMediaExt(src) {
		return nil
	}
	own := map[string]bool{}
	for line := range strings.SplitSeq(src, "\n") {
		if strings.HasPrefix(line, "![") && mdImageOnlyLineRe.MatchString(line) {
			own[line] = true
		}
	}
	return own
}

// rewriteMediaImages 把用图片写法引用的本地音视频换成卡片；不是独占一行的换成普通文件链接。
func rewriteMediaImages(seg, cwd, home string, ownLines map[string]bool) string {
	if !strings.Contains(seg, "![") {
		return seg
	}
	lines := strings.Split(seg, "\n")
	for n, line := range lines {
		hits := mdImageInlineRe.FindAllStringSubmatchIndex(line, -1)
		if len(hits) == 0 {
			continue
		}
		var b strings.Builder
		from := 0
		for _, h := range hits {
			alt := findMarkStripper.Replace(strings.TrimSpace(line[h[2]:h[3]]))
			file, kind := localMediaTarget(line[h[4]:h[5]])
			if kind == "" {
				continue
			}
			b.WriteString(line[from:h[0]])
			from = h[1]
			name := cmp.Or(alt, path.Base(file))
			switch {
			case ownLines[line]:
				// 编码字符串组成的结构不会失败
				raw, _ := json.Marshal(mediaBlockPayload{Path: file, Alt: alt, Kind: kind})
				b.WriteString("\n\n````" + mediaBlockLang + "\n" + string(raw) + "\n````\n\n")
			case h[0] > 0 && line[h[0]-1] == '[' && strings.HasPrefix(line[h[1]:], "]("):
				b.WriteString(name) // 已经在链接里，只留文字
			default:
				if abs := absoluteIn(file, cwd, home); abs != "" {
					b.WriteString("[" + name + "](" + sessionproto.FormatFileURL(abs, 0, 0) + ")")
				} else {
					b.WriteString(name)
				}
			}
		}
		b.WriteString(line[from:])
		lines[n] = b.String()
	}
	return strings.Join(lines, "\n")
}

// localMediaTarget 认图片地址里的本地音视频文件，不是时 kind 为空。
func localMediaTarget(dest string) (file, kind string) {
	dest = strings.TrimSpace(dest)
	if strings.HasPrefix(dest, "<") && strings.HasSuffix(dest, ">") {
		dest = dest[1 : len(dest)-1]
	}
	if ft, ok := fileLinkTarget(dest); ok {
		file = ft.Path
	} else if strings.Contains(dest, "://") {
		return "", ""
	} else if plain, err := url.PathUnescape(dest); err == nil {
		file = plain
	} else {
		file = dest
	}
	kind, _ = sessionproto.MediaKindByExt(file)
	return file, kind
}

func absoluteIn(file, cwd, home string) string {
	switch rest, inHome := strings.CutPrefix(file, "~/"); {
	case path.IsAbs(file):
		return path.Clean(file)
	case inHome && home != "":
		return path.Join(home, rest)
	case !inHome && cwd != "":
		return path.Join(cwd, file)
	}
	return ""
}

const (
	defaultMermaidCacheBudget = 32 << 20 // 32 MiB 解码位图像素预算
	maxMermaidFailedEntries   = 256
	maxMermaidAttempts        = 3
)

// mermaidCacheKey 唯一标识一组 (Mermaid 源码, 深浅色) 渲染结果。
type mermaidCacheKey struct {
	code string
	dark bool
}

type mermaidCacheEntry struct {
	mu        sync.Mutex
	png       []byte
	bmp       *ui.Bitmap
	err       error
	done      bool
	running   bool
	attempts  int
	nextRetry time.Time
	waiters   []*ui.Context
}

type mermaidLRUItem struct {
	key    mermaidCacheKey
	entry  *mermaidCacheEntry
	bytes  int64
	failed bool
	elem   *list.Element
}

// MermaidCache 是按解码位图像素与 PNG 字节预算淘汰的 LRU 渲染缓存，避免滚动重绘重复调用 WebView2 并限制内存占用。
type MermaidCache struct {
	mu          sync.Mutex
	budget      int64
	used        int64
	entries     map[mermaidCacheKey]*mermaidLRUItem
	order       *list.List // Front=MRU, Back=LRU（成功位图）
	failedOrder *list.List // 有界失败记录，不占像素预算
}

// NewMermaidCache 创建按字节预算淘汰的 Mermaid 渲染缓存；budgetBytes <= 0 时使用默认 32 MiB。
func NewMermaidCache(budgetBytes int64) *MermaidCache {
	if budgetBytes <= 0 {
		budgetBytes = defaultMermaidCacheBudget
	}
	return &MermaidCache{
		budget:      budgetBytes,
		entries:     map[mermaidCacheKey]*mermaidLRUItem{},
		order:       list.New(),
		failedOrder: list.New(),
	}
}

// BudgetBytes 返回 Mermaid 缓存字节预算。
func (c *MermaidCache) BudgetBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.budget
}

// UsedBytes 返回当前已缓存成功渲染条目占用的估算像素与 PNG 字节数。
func (c *MermaidCache) UsedBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used
}

// Len 返回当前缓存中的条目总数（含成功、失败与进行中）。
func (c *MermaidCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Clear 清空缓存中的所有 Mermaid 渲染条目。
func (c *MermaidCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
	c.order.Init()
	c.failedOrder.Init()
	c.used = 0
}

func mermaidNow(nowFn func() time.Time) time.Time {
	if nowFn != nil {
		return nowFn()
	}
	return time.Now()
}

func isTransientMermaidError(err error) bool {
	return err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled))
}

func (c *MermaidCache) peek(key mermaidCacheKey) *mermaidCacheEntry {
	c.mu.Lock()
	it := c.entries[key]
	c.mu.Unlock()
	if it == nil {
		return nil
	}
	return it.entry
}

func (c *MermaidCache) acquire(key mermaidCacheKey, render func(string, bool) ([]byte, error), ctx *ui.Context, nowFn func() time.Time) *mermaidCacheEntry {
	c.mu.Lock()
	it, ok := c.entries[key]
	if !ok {
		e := &mermaidCacheEntry{running: true, attempts: 1}
		if ctx != nil {
			e.waiters = []*ui.Context{ctx}
		}
		it = &mermaidLRUItem{key: key, entry: e}
		c.entries[key] = it
		c.mu.Unlock()
		c.startRender(it, render, nowFn)
		return e
	}
	e := it.entry
	e.mu.Lock()
	if e.running {
		if ctx != nil && !slices.Contains(e.waiters, ctx) {
			e.waiters = append(e.waiters, ctx)
		}
		e.mu.Unlock()
		c.mu.Unlock()
		return e
	}
	if e.done && e.err == nil && e.bmp != nil {
		if it.elem != nil && !it.failed {
			c.order.MoveToFront(it.elem)
		}
		e.mu.Unlock()
		c.mu.Unlock()
		return e
	}
	now := mermaidNow(nowFn)
	if e.done && isTransientMermaidError(e.err) && e.attempts < maxMermaidAttempts && !now.Before(e.nextRetry) {
		if it.elem != nil && it.failed {
			c.failedOrder.Remove(it.elem)
			it.elem = nil
			it.failed = false
		}
		e.running = true
		e.done = false
		e.err = nil
		e.attempts++
		if ctx != nil && !slices.Contains(e.waiters, ctx) {
			e.waiters = append(e.waiters, ctx)
		}
		e.mu.Unlock()
		c.mu.Unlock()
		c.startRender(it, render, nowFn)
		return e
	}
	e.mu.Unlock()
	c.mu.Unlock()
	return e
}

func (c *MermaidCache) startRender(it *mermaidLRUItem, render func(string, bool) ([]byte, error), nowFn func() time.Time) {
	e := it.entry
	go func() {
		pngData, err := render(it.key.code, it.key.dark)
		var bmp *ui.Bitmap
		if err == nil {
			bmp, err = ui.DecodeBitmap(pngData)
			if err == nil && bmp == nil {
				err = errors.New("empty mermaid bitmap")
			}
		}
		e.mu.Lock()
		e.running = false
		e.done = true
		if err == nil {
			e.png, e.bmp, e.err = pngData, bmp, nil
			e.nextRetry = time.Time{}
		} else {
			e.png, e.bmp, e.err = nil, nil, err
			if isTransientMermaidError(err) && e.attempts < maxMermaidAttempts {
				backoff := time.Second << (e.attempts - 1)
				e.nextRetry = mermaidNow(nowFn).Add(backoff)
			} else {
				e.nextRetry = time.Time{}
			}
		}
		waiters := e.waiters
		e.waiters = nil
		e.mu.Unlock()

		c.finish(it, pngData, bmp, err)

		for _, wc := range waiters {
			if wc != nil {
				wc.Post(viewstate.Refresh)
			}
		}
	}()
}

func (c *MermaidCache) finish(it *mermaidLRUItem, pngData []byte, bmp *ui.Bitmap, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries[it.key] != it {
		return
	}
	if it.elem != nil {
		if it.failed {
			c.failedOrder.Remove(it.elem)
		} else {
			c.order.Remove(it.elem)
			c.used -= it.bytes
			if c.used < 0 {
				c.used = 0
			}
		}
		it.elem = nil
		it.bytes = 0
		it.failed = false
	}
	if err != nil || bmp == nil {
		it.failed = true
		it.elem = c.failedOrder.PushFront(it)
		for c.failedOrder.Len() > maxMermaidFailedEntries {
			c.removeLocked(c.failedOrder.Back().Value.(*mermaidLRUItem))
		}
		return
	}
	w, h := bmp.Size()
	sz := max(int64(len(pngData))+max(int64(w)*int64(h)*4, 1), 1)
	if sz > c.budget {
		c.removeLocked(it)
		return
	}
	it.bytes = sz
	it.elem = c.order.PushFront(it)
	c.used += sz
	for c.used > c.budget && c.order.Len() > 0 {
		c.removeLocked(c.order.Back().Value.(*mermaidLRUItem))
	}
}

func (c *MermaidCache) removeLocked(it *mermaidLRUItem) {
	if it == nil {
		return
	}
	if c.entries[it.key] == it {
		delete(c.entries, it.key)
	}
	if it.elem != nil {
		if it.failed {
			c.failedOrder.Remove(it.elem)
		} else {
			c.order.Remove(it.elem)
			c.used -= it.bytes
			if c.used < 0 {
				c.used = 0
			}
		}
		it.elem = nil
		it.bytes = 0
		it.failed = false
	}
}

func (e *mermaidCacheEntry) snapshot() (png []byte, bmp *ui.Bitmap, done bool, attempts int, nextRetry time.Time, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.png, e.bmp, e.done, e.attempts, e.nextRetry, e.err
}

type richBlockHooks struct {
	opts            *markdown.Options
	fallbackCode    func(*markdown.CodeBlockView)
	getWrap         func() bool
	setWrap         func(bool)
	resolveBase     func() (string, string)
	prepareDisplay  func(src, cwd, home string, streaming bool) string
	onOpenFile      func(string)
	onOpenEmbed     func(sessionproto.WebEmbed)
	hasMermaid      func() bool
	renderMermaid   func(string, bool) ([]byte, error)
	openMermaid     func([]byte, string)
	getMermaidCache func() *MermaidCache
	now             func() time.Time
	allowCarousel   bool
	loadImage       func(string) (ui.ImageSource, error)
	openImage       func(string)
}

func installRichCodeBlocks(o *markdown.Options, h richBlockHooks) {
	if o.Code == nil {
		o.Code = map[string]func(*markdown.CodeBlockView){}
	}
	o.Code[embedBlockLang] = func(b *markdown.CodeBlockView) {
		renderEmbedCard(b, h.onOpenEmbed, h.onOpenFile)
	}
	o.Code[mediaBlockLang] = func(b *markdown.CodeBlockView) {
		renderMediaCard(b, h.onOpenFile)
	}
	o.Code["mermaid"] = func(b *markdown.CodeBlockView) {
		renderMermaidBlock(b, h)
	}
	if h.allowCarousel {
		o.Code["carousel"] = func(b *markdown.CodeBlockView) {
			renderCarouselBlock(b, h)
		}
	} else {
		delete(o.Code, "carousel")
	}
	// 语言名不分大小写：mygo 按原样查，没查到的会落到这里
	if plain := o.CodeBlock; plain != nil {
		o.CodeBlock = func(b *markdown.CodeBlockView) {
			if draw := o.Code[strings.ToLower(b.Language)]; draw != nil {
				draw(b)
				return
			}
			plain(b)
		}
	}
}

func renderMermaidBlock(b *markdown.CodeBlockView, h richBlockHooks) {
	c := ui.Current()
	showSource := ui.NewSignal(false)
	copiedAt := new(time.Time)

	var (
		lastCache *MermaidCache
		lastKey   mermaidCacheKey
		lastEntry *mermaidCacheEntry
	)

	type state struct {
		open, source, dark, done, retryReady, wrap bool
		attempts                                   int
		code                                       string
	}
	ui.DynamicOn(viewstate.Bind(func() state {
		code := strings.TrimSpace(b.Code())
		open := b.Open()
		dark := widget.Of().Dark
		st := state{open: open, source: showSource.Get(), dark: dark, wrap: h.getWrap != nil && h.getWrap(), code: code}
		if !open && code != "" && h.hasMermaid() {
			cache := h.getMermaidCache()
			key := mermaidCacheKey{code, dark}
			e := cache.peek(key)
			if e == nil && lastEntry != nil && lastCache == cache && lastKey == key {
				e = lastEntry
			}
			if e != nil {
				_, _, done, attempts, nextRetry, err := e.snapshot()
				st.done = done
				st.attempts = attempts
				st.retryReady = done && isTransientMermaidError(err) && attempts < maxMermaidAttempts && !mermaidNow(h.now).Before(nextRetry)
			}
		}
		return st
	}), func(st state) {
		if st.open || st.code == "" || !h.hasMermaid() {
			lastCache = nil
			lastKey = mermaidCacheKey{}
			lastEntry = nil
			h.fallbackCode(b)
			return
		}
		cache := h.getMermaidCache()
		key := mermaidCacheKey{st.code, st.dark}
		var e *mermaidCacheEntry
		if ce := cache.peek(key); ce != nil || lastEntry == nil || lastCache != cache || lastKey != key || st.retryReady {
			e = cache.acquire(key, h.renderMermaid, c, h.now)
		} else {
			e = lastEntry
		}
		lastCache = cache
		lastKey = key
		lastEntry = e
		pngData, bmp, done, attempts, nextRetry, err := e.snapshot()
		if done && (err != nil || bmp == nil) {
			if isTransientMermaidError(err) && attempts < maxMermaidAttempts {
				if delay := nextRetry.Sub(mermaidNow(h.now)); delay > 0 && c != nil {
					ui.OnCleanup(c.After(delay, viewstate.Refresh))
				}
			}
			h.fallbackCode(b)
			return
		}
		k := widget.Of()
		if st.source {
			box := widget.OutputSurface(k).Paint(ui.Column()).Style(s.AlignSelf(s.Stretch), s.Overflow(s.Clip), s.Margin(2, 0, 2, 0))
			box.Role(ui.RoleGroup).Label(locales.PreviewMermaidTitle())
			box.Children(func() {
				ui.Row().Style(s.MinHeight(36), s.Padding(6, 6, 6, 14), s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Text("mermaid").Style(s.FontSize(widget.SizeBodyXS), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(k.Secondary)).Unselectable()
					ui.Spacer()
					widget.FlatToggleButton(widget.IconImage, locales.PreviewMermaidShowDiagram(), widget.FlatSM, false).OnClick(viewstate.Action(func() {
						showSource.Set(false)
					}))
					widget.FlatCopyButton(copiedAt, locales.ChatCopyCode(), b.Code, widget.FlatSM)
				})
				ui.Divider().Style(s.Background(k.CodeEdge))
				if h.getWrap != nil {
					h.opts.WrapCode = st.wrap
				}
				b.Body().Style(s.Padding(6, 0, 0, 0))
			})
			return
		}

		box := widget.OutputSurface(k).Paint(ui.Column()).Style(s.AlignSelf(s.Stretch), s.Overflow(s.Clip), s.Margin(4, 0, 4, 0))
		box.Role(ui.RoleGroup).Label(locales.PreviewMermaidTitle())
		box.Children(func() {
			ui.Row().Style(s.MinHeight(36), s.Padding(6, 6, 6, 14), s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(locales.PreviewMermaidTitle()).Style(s.FontSize(widget.SizeBodyXS), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(k.Secondary)).Unselectable()
				ui.Spacer()
				if done && bmp != nil && h.openMermaid != nil {
					widget.FlatButton(widget.IconExpand, locales.PreviewMermaidZoom(), widget.FlatSM).OnClick(viewstate.Action(func() {
						h.openMermaid(pngData, "mermaid.png")
					}))
				}
				widget.FlatToggleButton(widget.IconCode, locales.PreviewMermaidShowSource(), widget.FlatSM, false).OnClick(viewstate.Action(func() {
					showSource.Set(true)
				}))
				widget.FlatCopyButton(copiedAt, locales.ChatCopyCode(), b.Code, widget.FlatSM)
			})
			ui.Divider().Style(s.Background(k.CodeEdge))
			if !done {
				ui.Row().Style(s.Width(s.Fill), s.Padding(20, 14), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
					widget.Spinner().Style(s.Width(widget.SpinnerSM), s.Height(widget.SpinnerSM))
				})
				return
			}
			iw, ih := bmp.Size()
			// WebView2 2x 光栅化尺寸折半回逻辑 DIP，再按可视上限约束高度。
			w, hDip := float32(iw)/2, float32(ih)/2
			if w <= 0 || hDip <= 0 {
				w, hDip = 320, 180
			}
			const maxMermaidHeight = 420
			if hDip > maxMermaidHeight {
				w = w * maxMermaidHeight / hDip
				hDip = maxMermaidHeight
			}
			btn := ui.ButtonBase().Label(locales.PreviewMermaidZoom()).Style(s.Width(s.Fill), s.Padding(12, 14), s.Align(s.Center), s.Justify(s.Center))
			if h.openMermaid != nil {
				btn.OnClick(viewstate.Action(func() { h.openMermaid(pngData, "mermaid.png") }))
			}
			btn.Children(func() {
				ui.Image(bmp).Fit(ui.Contain).Style(s.MaxWidth(s.Percent(100)), s.Width(w), s.Height(s.Auto), s.AspectRatio(w/hDip)).Label(locales.PreviewMermaidTitle())
			})
		})
	})
}

func renderCarouselBlock(b *markdown.CodeBlockView, h richBlockHooks) {
	active := ui.NewSignal(0)
	slideOpts := cloneMarkdownOptions(h.opts)
	// 代码块的折行写在 opts 上，这一页要用自己的那份
	slideCode := CodeBlockHandler(&slideOpts, h.getWrap, h.setWrap)
	slideOpts.CodeBlock = slideCode
	slideH := h
	slideH.opts = &slideOpts
	slideH.fallbackCode = slideCode
	slideH.allowCarousel = false
	installRichCodeBlocks(&slideOpts, slideH)
	if h.loadImage != nil {
		slideOpts.LoadImage = h.loadImage
	}
	if h.openImage != nil {
		block := slideOpts.Block
		slideOpts.Block = func(doc *parser.Document, i int) bool {
			return block != nil && block(doc, i) || standaloneImageBlock(doc, i, &slideOpts, h.openImage)
		}
	}

	// 只跟着正在看的这一页变：流式写后面几页时不重排它。
	type state struct {
		slide      string
		idx, count int
		open, dark bool
	}
	ui.DynamicOn(viewstate.Bind(func() state {
		st := state{dark: widget.Of().Dark}
		slides := sessionproto.SplitCarouselSlides(b.Code())
		if st.count = len(slides); st.count == 0 {
			st.open = b.Open()
			return st
		}
		st.idx = min(max(active.Get(), 0), st.count-1)
		st.slide = slides[st.idx]
		return st
	}), func(st state) {
		if st.count == 0 {
			if !st.open {
				h.fallbackCode(b)
			}
			return
		}
		idx := st.idx
		k := widget.Of()

		var cwd, home string
		if h.resolveBase != nil {
			cwd, home = h.resolveBase()
		}
		var slideSrc string
		if h.prepareDisplay != nil {
			slideSrc = h.prepareDisplay(st.slide, cwd, home, false)
		} else {
			slideSrc = mathtex.Source(prepareMarkdownDisplay(st.slide, cwd, home, false))
		}

		card := widget.CardSurface(k).Paint(ui.Column()).Style(s.AlignSelf(s.Stretch), s.Overflow(s.Clip), s.Margin(4, 0, 4, 0))
		card.Role(ui.RoleGroup).Label(locales.PreviewCarouselPage(idx+1, st.count))
		card.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16)).Children(func() {
				markdown.View(slideSrc, &slideOpts).Style(s.Width(s.Fill))
			})
			if st.count > 1 {
				ui.Divider().Style(s.Background(k.Divider))
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(38), s.Padding(6, 10), s.Align(s.Center), s.Gap(8)).Children(func() {
					widget.FlatButton(widget.IconChevronBack, locales.PreviewCarouselPrev(), widget.FlatSM).
						Disabled(idx == 0).
						OnClick(viewstate.Action(func() { active.Set(max(0, idx-1)) }))
					ui.Spacer()
					ui.Text(locales.PreviewCarouselPage(idx+1, st.count)).
						Style(s.FontSize(widget.SizeBodyXS), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(k.Secondary)).Unselectable()
					ui.Spacer()
					widget.FlatButton(widget.IconForward, locales.PreviewCarouselNext(), widget.FlatSM).
						Disabled(idx >= st.count-1).
						OnClick(viewstate.Action(func() { active.Set(min(st.count-1, idx+1)) }))
				})
			}
		})
	})
}

func cloneMarkdownOptions(src *markdown.Options) markdown.Options {
	if src == nil {
		return markdown.Options{}
	}
	return markdown.Options{
		Theme:              src.Theme,
		Extensions:         src.Extensions,
		PreserveLineBreaks: src.PreserveLineBreaks,
		OnLink:             src.OnLink,
		LinkMenu:           src.LinkMenu,
		Menu:               src.Menu,
		Preview:            src.Preview,
		LinkIcon:           src.LinkIcon,
		LinkColor:          src.LinkColor,
		OnTask:             src.OnTask,
		Resolve:            src.Resolve,
		CodeLink:           src.CodeLink,
		Anchor:             src.Anchor,
		AnchorBlock:        src.AnchorBlock,
		LoadImage:          src.LoadImage,
		CodeBlock:          src.CodeBlock,
		Code:               maps.Clone(src.Code),
		WrapCode:           src.WrapCode,
		Math:               src.Math,
		InlineMath:         src.InlineMath,
		HTML:               src.HTML,
		Block:              src.Block,
		Reveal:             src.Reveal,
		ShareSelection:     src.ShareSelection,
	}
}

type fileActionCard struct {
	title, subtitle, action, tooltip, copyPath string
	icon                                       *ui.SVG
	onOpen                                     func()
}

func renderFileActionCard(card fileActionCard) {
	k := widget.Of()
	btn := ui.ButtonBase().Label(card.title).Description(card.subtitle).Tooltip(card.tooltip).
		Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(10), s.Align(s.Center), s.Margin(4, 0)).
		ContextMenu(func(m *ui.Menu) { CopyFilePathAndNameItems(m, card.copyPath) })
	widget.Surface{Shape: widget.ShapeRow, Fill: k.Card, Edge: k.Divider}.PaintInteractive(btn)
	if card.onOpen != nil {
		btn.OnClick(viewstate.Action(card.onOpen))
	}
	btn.Children(func() {
		ui.Icon(card.icon).Style(s.Width(18), s.Height(18), s.TextColor(k.PrimaryText), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			widget.RowLabel(card.title, widget.SizeBodyM, k.Text).Style(s.FontWeight(s.Weight(widget.WeightItemTitle)))
			ui.Text(card.subtitle).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true))
		})
		ui.Text(card.action).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.PrimaryText), s.SingleLine(true), s.NoShrink(true))
		ui.Icon(widget.IconForward).Style(s.Width(16), s.Height(16), s.TextColor(k.Tertiary), s.NoShrink(true))
	})
}

func renderEmbedCard(b *markdown.CodeBlockView, onOpenEmbed func(sessionproto.WebEmbed), onOpenFile func(string)) {
	var e sessionproto.WebEmbed
	if err := json.Unmarshal([]byte(strings.TrimSpace(b.Code())), &e); err != nil || strings.TrimSpace(e.Path) == "" {
		return
	}
	displayPath := e.Path
	if ft, ok := sessionproto.ParseFileURL(e.Path); ok {
		displayPath = ft.Path
	}
	renderFileActionCard(fileActionCard{
		title:    cmp.Or(strings.TrimSpace(e.Title), path.Base(displayPath), locales.PreviewEmbedCard()),
		subtitle: locales.PreviewEmbedCard(),
		action:   locales.PreviewOpenEmbed(),
		tooltip:  displayPath,
		copyPath: displayPath,
		icon:     widget.IconGlobe,
		onOpen: func() {
			if onOpenEmbed != nil {
				onOpenEmbed(e)
			} else if onOpenFile != nil {
				onOpenFile(displayPath)
			}
		},
	})
}

func renderMediaCard(b *markdown.CodeBlockView, onOpenFile func(string)) {
	var p mediaBlockPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(b.Code())), &p); err != nil || strings.TrimSpace(p.Path) == "" {
		return
	}
	icon := widget.IconAudio
	subtitle := locales.PreviewAudioCard()
	if p.Kind == sessionproto.ArtifactVideo {
		icon = widget.IconVideo
		subtitle = locales.PreviewVideoCard()
	}
	renderFileActionCard(fileActionCard{
		title:    cmp.Or(strings.TrimSpace(p.Alt), path.Base(p.Path), subtitle),
		subtitle: subtitle,
		action:   locales.PreviewPlayMedia(),
		tooltip:  p.Path,
		copyPath: p.Path,
		icon:     icon,
		onOpen: func() {
			if onOpenFile != nil {
				onOpenFile(p.Path)
			}
		},
	})
}

func mermaidInlineImage(pngBytes []byte, name string) items.Image {
	sum := sha256.Sum256(pngBytes)
	return items.Image{
		Kind: items.Inline,
		Key:  "mermaid:" + hex.EncodeToString(sum[:16]),
		Path: name,
		Data: base64.StdEncoding.EncodeToString(pngBytes),
	}
}

// standaloneImageBlock 检查段落是否为纯图片段落并在提供 onOpenImage 时渲染可点击打开看图器的图片块。
func standaloneImageBlock(d *parser.Document, i int, o *markdown.Options, onOpen func(string)) bool {
	if onOpen == nil || o.LoadImage == nil || d.Block(i).Kind != parser.Paragraph {
		return false
	}
	in := d.Inlines(i)
	if len(in) == 0 {
		return false
	}
	type ref struct{ dest, alt, title string }
	var refs []ref
	for k := 0; k < len(in); k = in[k].Next {
		n := &in[k]
		switch n.Kind {
		case parser.Image:
			if n.Pending || strings.TrimSpace(n.Dest) == "" {
				return false
			}
			refs = append(refs, ref{dest: n.Dest, alt: parser.PlainText(in[k+1 : n.Next]), title: n.Title})
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(n.Text) != "" {
				return false
			}
		default:
			return false
		}
	}
	if len(refs) == 0 {
		return false
	}
	c := ui.Current()
	load := o.LoadImage
	ui.Column().Style(s.Gap(8), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		for _, r := range refs {
			dest, alt, title := r.dest, r.alt, r.title
			sig := ui.NewSignal[ui.ImageSource](nil)
			done := ui.NewSignal(false)
			alive := true
			ui.OnCleanup(func() { alive = false })
			go func() {
				src, _ := load(dest)
				c.Post(func() {
					if alive {
						sig.Set(src)
						done.Set(true)
					}
				})
			}()
			ui.DynamicOn(func() ui.ImageSource {
				done.Get()
				return sig.Get()
			}, func(src ui.ImageSource) {
				if isNilImageSource(src) {
					label := cmp.Or(alt, locales.ChatImage())
					k := widget.Of()
					btn := ui.ButtonBase().Label(label).Style(s.Padding(6, 10)).OnClick(viewstate.Action(func() { onOpen(dest) }))
					widget.Surface{Shape: widget.ShapeControl, Fill: k.Tint}.PaintInteractive(btn).Children(func() {
						ui.Text(label).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
					})
					return
				}
				w, h := fitSizeSource(src)
				shown := src
				fill := s.Color{}
				if sv, ok := src.(*ui.SVG); ok {
					fill = widget.For(false).Card
					shown = sv.WithDark(false)
				}
				btn := ui.ButtonBase().Label(cmp.Or(alt, locales.ChatImage())).OnClick(viewstate.Action(func() { onOpen(dest) }))
				if title != "" {
					btn.Tooltip(title)
				}
				btn.Children(func() {
					widget.PaintImage(ui.Box().Style(s.Width(w), s.Height(h)).Role(ui.RoleImage).Label(cmp.Or(alt, locales.ChatImage())), widget.ShapeCard, shown, ui.Contain, 0.5, fill)
				})
			})
		}
	})
	return true
}
