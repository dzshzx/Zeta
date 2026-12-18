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
	embedBlockLang   = "zeta-embed"
	mediaBlockLang   = "zeta-media"
	visPrefix        = "\uE200visualize\uE202"
	agentEmbedPrefix = "<agent-embed"
)

type mediaBlockPayload struct {
	Path string `json:"path"`
	Alt  string `json:"alt,omitempty"`
	Kind string `json:"kind"`
}

var (
	agentEmbedInlineRe = regexp.MustCompile(`(?is)<agent-embed\b[^>]*?(?:/>|>\s*</agent-embed>)`)
	mdImageInlineRe    = regexp.MustCompile(`!\[([^\]]*)\]\((<[^>\r\n]+>|[^)\s\r\n]+)(?:\s+"[^"]*")?\)`)
)

// prepareMarkdownDisplay 在送入 mygo Markdown 解析器之前，将交互式小网页标记与本地音视频图片转为专用展示块；
// 流式未定稿阶段同时执行文件链接改写，并隐藏尾部尚未闭合的嵌入标记，避免源码闪烁。
func prepareMarkdownDisplay(src, cwd, home string, streaming bool) string {
	if src == "" {
		return src
	}
	if streaming {
		src = stripIncompleteTailMarker(src)
		src = sessionproto.RewriteFileLinks(src, cwd, home)
	} else if strings.Contains(src, visPrefix) || containsASCIIFold(src, agentEmbedPrefix) {
		src = sessionproto.NormalizeWebEmbeds(src, cwd, home)
	}
	hasEmbed := containsASCIIFold(src, agentEmbedPrefix)
	hasMedia := strings.Contains(src, "![")
	if !hasEmbed && !hasMedia {
		return src
	}
	return sessionproto.TransformOutsideCode(src, func(seg string) string {
		if hasEmbed && containsASCIIFold(seg, agentEmbedPrefix) {
			seg = agentEmbedInlineRe.ReplaceAllStringFunc(seg, func(match string) string {
				e, ok := sessionproto.ParseAgentEmbedTag(match)
				if !ok {
					return match
				}
				raw, err := json.Marshal(e)
				if err != nil {
					return match
				}
				return "\n\n````" + embedBlockLang + "\n" + string(raw) + "\n````\n\n"
			})
		}
		if hasMedia && strings.Contains(seg, "![") {
			seg = mdImageInlineRe.ReplaceAllStringFunc(seg, func(match string) string {
				m := mdImageInlineRe.FindStringSubmatch(match)
				if len(m) < 3 {
					return match
				}
				alt := strings.TrimSpace(m[1])
				dest := strings.TrimSpace(m[2])
				if strings.HasPrefix(dest, "<") && strings.HasSuffix(dest, ">") {
					dest = dest[1 : len(dest)-1]
				}
				filePath := dest
				if ft, ok := sessionproto.ParseFileURL(dest); ok {
					filePath = ft.Path
				} else if strings.Contains(dest, "://") {
					return match
				}
				kind, _ := sessionproto.MediaKindByExt(filePath)
				if kind == "" {
					return match
				}
				raw, err := json.Marshal(mediaBlockPayload{Path: filePath, Alt: alt, Kind: kind})
				if err != nil {
					return match
				}
				return "\n\n````" + mediaBlockLang + "\n" + string(raw) + "\n````\n\n"
			})
		}
		return seg
	})
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func asciiFoldMatch(s, lowerNeedle string) bool {
	for i := 0; i < len(lowerNeedle); i++ {
		if asciiLowerByte(s[i]) != lowerNeedle[i] {
			return false
		}
	}
	return true
}

func containsASCIIFold(s, lowerNeedle string) bool {
	n := len(lowerNeedle)
	if n == 0 {
		return true
	}
	if len(s) < n {
		return false
	}
	first := lowerNeedle[0]
	for i := 0; i <= len(s)-n; i++ {
		if asciiLowerByte(s[i]) == first && asciiFoldMatch(s[i+1:i+n], lowerNeedle[1:]) {
			return true
		}
	}
	return false
}

func lastIndexASCIIFold(s, lowerNeedle string) int {
	n := len(lowerNeedle)
	if n == 0 {
		return len(s)
	}
	if len(s) < n {
		return -1
	}
	first := lowerNeedle[0]
	for i := len(s) - n; i >= 0; i-- {
		if asciiLowerByte(s[i]) == first && asciiFoldMatch(s[i+1:i+n], lowerNeedle[1:]) {
			return i
		}
	}
	return -1
}

func nextPlainLine(s string, pos int) (noNL string, nextPos int) {
	nl := strings.IndexByte(s[pos:], '\n')
	if nl < 0 {
		noNL = s[pos:]
		nextPos = len(s)
	} else {
		noNL = s[pos : pos+nl]
		nextPos = pos + nl + 1
	}
	return strings.TrimRight(noNL, "\r"), nextPos
}

func stripIncompleteTailMarker(src string) string {
	// 快路径：仅当原文尾部可能存在未闭合嵌入标记时才扫描代码围栏与行内反引号。
	visIdx := strings.LastIndex(src, visPrefix)
	hasUnclosedVis := visIdx >= 0 && !strings.Contains(src[visIdx:], "\uE201")
	embIdx := lastIndexASCIIFold(src, agentEmbedPrefix)
	hasUnclosedEmbed := embIdx >= 0 && !containsASCIIFold(src[embIdx:], "/>") && !containsASCIIFold(src[embIdx:], "</agent-embed>")
	if !hasUnclosedVis && !hasUnclosedEmbed {
		return src
	}

	// 仅在代码围栏与行内反引号之外的末尾纯文本区间裁剪尚未闭合的嵌入标记。
	fenceChar := byte(0)
	fenceLen := 0
	plainStart := 0
	for pos := 0; pos < len(src); {
		noNL, nextPos := nextPlainLine(src, pos)
		pos = nextPos
		trimmed := strings.TrimLeft(noNL, " ")
		if len(noNL)-len(trimmed) <= 3 && len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			ch := trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == ch {
				n++
			}
			rest := trimmed[n:]
			if fenceChar == 0 {
				if !(ch == '`' && strings.ContainsRune(rest, '`')) {
					fenceChar, fenceLen = ch, n
					continue
				}
			} else if ch == fenceChar && n >= fenceLen && strings.TrimSpace(rest) == "" {
				fenceChar, fenceLen = 0, 0
				plainStart = pos
				continue
			}
		}
	}
	if fenceChar != 0 {
		return src
	}

	tail := src[plainStart:]
	i := 0
	segStart := 0
	for i < len(tail) {
		if tail[i] != '`' {
			i++
			continue
		}
		ticks := 0
		for i+ticks < len(tail) && tail[i+ticks] == '`' {
			ticks++
		}
		marker := tail[i : i+ticks]
		closeAt := -1
		for j := i + ticks; j+ticks <= len(tail); j++ {
			if tail[j:j+ticks] == marker {
				prevOK := j == i+ticks || tail[j-1] != '`'
				nextOK := j+ticks == len(tail) || tail[j+ticks] != '`'
				if prevOK && nextOK {
					closeAt = j + ticks
					break
				}
			}
		}
		if closeAt < 0 {
			// 末尾处于未闭合的行内反引号中，不裁剪。
			return src
		}
		i = closeAt
		segStart = closeAt
	}
	if segStart >= len(tail) {
		return src
	}

	lastStart := plainStart + segStart
	cutAt := len(src)
	if hasUnclosedVis && visIdx >= lastStart {
		cutAt = min(cutAt, visIdx)
	}
	if hasUnclosedEmbed && embIdx >= lastStart {
		cutAt = min(cutAt, embIdx)
	}
	return src[:cutAt]
}

const (
	defaultMermaidCacheBudget = 32 << 20 // 32 MiB 解码位图像素预算
	maxMermaidFailedEntries   = 256
	maxMermaidAttempts        = 3
)

// mermaidCacheKey 唯一标识一组 (Mermaid 源码哈希, 深浅色) 渲染结果。
type mermaidCacheKey struct {
	hash string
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

func mermaidKey(code string, dark bool) mermaidCacheKey {
	sum := sha256.Sum256([]byte(code))
	return mermaidCacheKey{hash: hex.EncodeToString(sum[:16]), dark: dark}
}

func isTransientMermaidError(err error) bool {
	return err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled))
}

func (c *MermaidCache) peek(code string, dark bool) *mermaidCacheEntry {
	if c == nil {
		return nil
	}
	key := mermaidKey(code, dark)
	c.mu.Lock()
	it := c.entries[key]
	c.mu.Unlock()
	if it == nil {
		return nil
	}
	return it.entry
}

func (c *MermaidCache) acquire(code string, dark bool, render func(string, bool) ([]byte, error), ctx *ui.Context, nowFn func() time.Time) *mermaidCacheEntry {
	key := mermaidKey(code, dark)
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
		c.startRender(it, code, dark, render, nowFn)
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
		c.startRender(it, code, dark, render, nowFn)
		return e
	}
	e.mu.Unlock()
	c.mu.Unlock()
	return e
}

func (c *MermaidCache) startRender(it *mermaidLRUItem, code string, dark bool, render func(string, bool) ([]byte, error), nowFn func() time.Time) {
	e := it.entry
	go func() {
		pngData, err := render(code, dark)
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
	onOpenFile      func(string)
	onOpenEmbed     func(sessionproto.WebEmbed)
	hasMermaid      func() bool
	renderMermaid   func(string, bool) ([]byte, error)
	openMermaid     func([]byte, string)
	getMermaidCache func() *MermaidCache
	now             func() time.Time
	allowCarousel   bool
	loadImage       func(string) (ui.ImageSource, error)
	onOpenImage     func(string)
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
	}
}

func renderMermaidBlock(b *markdown.CodeBlockView, h richBlockHooks) {
	c := ui.Current()
	showSource := ui.NewSignal(false)
	copiedAt := new(time.Time)
	var fallbackCache *MermaidCache
	cacheOf := func() *MermaidCache {
		if h.getMermaidCache != nil {
			if mc := h.getMermaidCache(); mc != nil {
				return mc
			}
		}
		if fallbackCache == nil {
			fallbackCache = NewMermaidCache(0)
		}
		return fallbackCache
	}

	var (
		lastCache *MermaidCache
		lastKey   mermaidCacheKey
		lastEntry *mermaidCacheEntry
	)

	type state struct {
		open, source, dark, done, retryReady bool
		attempts                             int
		code                                 string
	}
	ui.DynamicOn(viewstate.Bind(func() state {
		code := strings.TrimSpace(b.Code())
		open := b.Open()
		dark := widget.Of().Dark
		st := state{open: open, source: showSource.Get(), dark: dark, code: code}
		hasRenderer := h.renderMermaid != nil && (h.hasMermaid == nil || h.hasMermaid())
		if !open && code != "" && hasRenderer {
			cache := cacheOf()
			key := mermaidKey(code, dark)
			e := cache.peek(code, dark)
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
		hasRenderer := h.renderMermaid != nil && (h.hasMermaid == nil || h.hasMermaid())
		if st.open || st.code == "" || !hasRenderer {
			lastCache = nil
			lastKey = mermaidCacheKey{}
			lastEntry = nil
			h.fallbackCode(b)
			return
		}
		cache := cacheOf()
		key := mermaidKey(st.code, st.dark)
		var e *mermaidCacheEntry
		if ce := cache.peek(st.code, st.dark); ce != nil || lastEntry == nil || lastCache != cache || lastKey != key || st.retryReady {
			e = cache.acquire(st.code, st.dark, h.renderMermaid, c, h.now)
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
				ui.Image(bmp).Fit(ui.Contain).Style(s.MaxWidth(s.Percent(100)), s.Width(w), s.Height(hDip)).Label(locales.PreviewMermaidTitle())
			})
		})
	})
}

func renderCarouselBlock(b *markdown.CodeBlockView, h richBlockHooks) {
	active := ui.NewSignal(0)
	slideOpts := cloneMarkdownOptions(h.opts)
	slideH := h
	slideH.opts = &slideOpts
	slideH.allowCarousel = false
	installRichCodeBlocks(&slideOpts, slideH)
	if h.loadImage != nil {
		slideOpts.LoadImage = h.loadImage
	}

	type state struct {
		code string
		open bool
		idx  int
		dark bool
	}
	ui.DynamicOn(viewstate.Bind(func() state {
		return state{code: b.Code(), open: b.Open(), idx: active.Get(), dark: widget.Of().Dark}
	}), func(st state) {
		slides := sessionproto.SplitCarouselSlides(st.code)
		if len(slides) == 0 {
			if !st.open {
				h.fallbackCode(b)
			}
			return
		}
		idx := min(max(st.idx, 0), len(slides)-1)
		k := widget.Of()

		var cwd, home string
		if h.resolveBase != nil {
			cwd, home = h.resolveBase()
		}
		slideSrc := mathtex.Source(prepareMarkdownDisplay(slides[idx], cwd, home, false))

		card := widget.CardSurface(k).Paint(ui.Column()).Style(s.AlignSelf(s.Stretch), s.Overflow(s.Clip), s.Margin(4, 0, 4, 0))
		card.Role(ui.RoleGroup).Label(locales.PreviewCarouselPage(idx+1, len(slides)))
		card.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16)).Children(func() {
				markdown.View(slideSrc, &slideOpts).Style(s.Width(s.Fill))
			})
			if len(slides) > 1 {
				ui.Divider().Style(s.Background(k.Divider))
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(38), s.Padding(6, 10), s.Align(s.Center), s.Gap(8)).Children(func() {
					widget.FlatButton(widget.IconChevronBack, locales.PreviewCarouselPrev(), widget.FlatSM).
						Disabled(idx == 0).
						OnClick(viewstate.Action(func() { active.Set(max(0, idx-1)) }))
					ui.Spacer()
					ui.Text(locales.PreviewCarouselPage(idx+1, len(slides))).
						Style(s.FontSize(widget.SizeBodyXS), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(k.Secondary)).Unselectable()
					ui.Spacer()
					widget.FlatButton(widget.IconForward, locales.PreviewCarouselNext(), widget.FlatSM).
						Disabled(idx >= len(slides)-1).
						OnClick(viewstate.Action(func() { active.Set(min(len(slides)-1, idx+1)) }))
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
		ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, card.copyPath) })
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
