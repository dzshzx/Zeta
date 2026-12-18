package chatpage

import (
	"cmp"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	filePreviewReadTimeout = 30 * time.Second
	textPreviewBytes       = 512 << 10 // 文本类预览最多读这么多
	fileDownloadTimeout    = 30 * time.Minute
	mediaStreamThreshold   = 4 << 20
	maxMediaPreviewBytes   = 256 << 20
)

// previewWebView 抽象沙盒 WebView，使生产端 *mygo.WebView 与无头测试替身共用导航拦截与销毁逻辑。
type previewWebView interface {
	callerPage() *mygo.Page
	LoadURL(string) error
	Native() ui.NativeWebView
	ReloadIgnoringCache()
	OnWillNavigate(fn func(e *mygo.NavigateEvent)) (off func())
	SetWindowOpenHandler(fn func(req mygo.WindowOpenRequest) *mygo.WindowOptions)
	OnDidFinishLoad(fn func()) (off func())
	OnDidFailLoad(fn func(err *mygo.LoadError)) (off func())
	Destroy()
}

type realPreviewWebView struct {
	*mygo.Page
	wv *mygo.WebView
}

func (r *realPreviewWebView) callerPage() *mygo.Page   { return r.Page }
func (r *realPreviewWebView) Native() ui.NativeWebView { return r.wv }
func (r *realPreviewWebView) Destroy()                 { r.wv.Destroy() }

// webPreview 是 HTML / PDF / 音视频沙盒预览子页的状态。
type webPreview struct {
	kind    previewKind
	name    string
	path    string
	size    int64
	backend string

	loading bool
	failed  error

	raw       []byte
	mediaPath string
	source    string
	mode      int  // 0: 渲染预览，1: 源码（仅 HTML）
	allowExt  bool // 允许加载外部资源（仅 HTML 预览模式）
	copiedAt  time.Time

	sess   *previewSession
	webErr error // sess 为空时是预览组件起不来，否则是页面加载失败

	round      uint64
	busy       bool
	loadCancel context.CancelFunc
	code       workspaceCode
}

type downloadConfirm struct {
	name        string
	path        string
	mime        string
	size        int64
	limit       int64 // 超过应用内预览上限时是那个上限，否则为 0
	archivePath string
	entryPath   string
}

func (a *Page) createWebView(opts mygo.WebViewOptions) (previewWebView, error) {
	if a.newWebView != nil {
		return a.newWebView(opts)
	}
	if a.shell == nil || a.shell.Window() == nil {
		return nil, errors.ErrUnsupported
	}
	wv, err := a.shell.Window().NewWebView(opts)
	if err != nil {
		return nil, err
	}
	if wv == nil {
		return nil, errors.ErrUnsupported
	}
	return &realPreviewWebView{Page: wv.Page(), wv: wv}, nil
}

func (a *Page) enqueueOpenURL(raw string) {
	if !ui.SafeToOpen(raw) {
		return
	}
	a.post(func() {
		a.pendingOpenURLs = append(a.pendingOpenURLs, raw)
	})
}

func (a *Page) enqueueToast(t ui.Toast) {
	a.post(func() {
		a.toasts = append(a.toasts, t)
	})
}

// startPreview 先建立页面和预览会话的对应关系，再发起首次导航，首个请求也受相同的访问限制。
func (a *Page) startPreview(doc previewDocument, allowExternal bool, onFail func(error)) (*previewSession, error) {
	if err := registerPreviewProtocol(); err != nil {
		return nil, err
	}
	wv, err := a.createWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{
			Untrusted:   true,
			Session:     mygo.NewEphemeralSession(),
			ZoomControl: true,
			PinchZoom:   true,
		},
	})
	if err != nil {
		return nil, err
	}
	sess := newPreviewSession(wv, doc, allowExternal)
	sess.wireEvents(a.enqueueOpenURL, onFail)
	if err := wv.LoadURL(sess.url); err != nil {
		sess.Destroy()
		return nil, err
	}
	return sess, nil
}

func (sess *previewSession) wireEvents(onOpenExternal func(string), onFail func(error)) {
	sess.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e == nil || sess.sameSessionURL(e.URL) {
			return
		}
		e.PreventDefault()
		if e.UserInitiated {
			onOpenExternal(e.URL)
		}
	})
	sess.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if req.UserInitiated && !sess.sameSessionURL(req.URL) {
			onOpenExternal(req.URL)
		}
		return nil
	})
	if onFail != nil {
		sess.OnDidFailLoad(func(err *mygo.LoadError) {
			// 拦截外部跳转也会中止加载，只报告预览页自己的错误。
			if err != nil && (err.URL == "" || sess.sameSessionURL(err.URL)) {
				onFail(err)
			}
		})
	}
}

func (a *Page) newSVGWebView(data []byte) (chatview.ViewerWebView, error) {
	if len(data) == 0 {
		return nil, errors.New("empty svg")
	}
	sess, err := a.startPreview(previewDocument{kind: previewKindSVG, data: data}, false, nil)
	if err != nil {
		return nil, err
	}
	return sess, nil
}

// 聊天正文、文档和计划中的文件链接共享同一入口。任务中心没有主聊天，仍在自己的页栈里打开。
func (a *Page) openFileLink(p *chatPane, filePath string) {
	a.openFileAt(p, filePath, 0, 0)
}

func (a *Page) openFileAt(p *chatPane, filePath string, startLine, endLine int) {
	if p == nil || p.src == nil || a.hub == nil || strings.TrimSpace(filePath) == "" || p.src.Backend == "" {
		return
	}
	if a.hub.Off(p.src.Backend) {
		a.toast = clientlocales.HubOffline(a.hub.Name(p.src.Backend))
		return
	}
	if a.usesPageStack(p) {
		if resolved := a.resolveWorkspacePath(p, filePath); resolved != "" {
			a.probeFile(p, nil, resolved, startLine, endLine)
		}
	} else {
		a.workspaceFileRange(p, filePath, startLine, endLine, false)
	}
}

func (a *Page) openWebEmbed(p *chatPane, embed sessionproto.WebEmbed) {
	if p == nil || p.src == nil || a.hub == nil || strings.TrimSpace(embed.Path) == "" {
		return
	}
	rawPath := embed.Path
	if ft, ok := sessionproto.ParseFileURL(rawPath); ok {
		rawPath = ft.Path
	}
	resolved := a.resolveWorkspacePath(p, rawPath)
	if resolved == "" {
		return
	}
	if a.hub.Off(p.src.Backend) {
		a.toast = clientlocales.HubOffline(a.hub.Name(p.src.Backend))
		return
	}
	title := cmp.Or(strings.TrimSpace(embed.Title), safeSaveFileName(resolved))
	var tab *workspaceTab
	if !a.usesPageStack(p) {
		var fresh bool
		tab, fresh = a.showWorkspaceFileRange(p, resolved, title, false, 0, 0)
		if !fresh {
			return
		}
	}
	a.openWebPreview(p, tab, coreapi.ArtifactHTML, title, resolved, 0, 0, 0)
}

func (a *Page) resolveBaseDirs(p *chatPane) (cwd, home string) {
	if p == nil || p.src == nil || a.hub == nil {
		return "", ""
	}
	cwd = a.workspaceRoot(p)
	if x, ok := a.hub.Host(p.src.Backend); ok {
		home = x.Home
	}
	return cwd, home
}

// 先占好标签位置。迟到的探测结果只能更新原来的标签，不能让正在看的标签失去焦点。
func (a *Page) probeFile(p *chatPane, tab *workspaceTab, filePath string, startLine, endLine int) {
	origin := a.location()
	tasks := a.shell != nil && a.shell.TasksShown()
	files := a.hub.FileClient(p.src.Backend)
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
		defer cancel()
		st, err := files.Stat(ctx, filePath)
		if st.Path == "" {
			st.Path = filePath
		}
		if st.Name == "" {
			st.Name = safeSaveFileName(st.Path)
		}
		image := st.Kind == coreapi.ArtifactImage || st.Kind == coreapi.ArtifactSVG
		media := st.Kind == coreapi.ArtifactAudio || st.Kind == coreapi.ArtifactVideo
		web := st.Kind == coreapi.ArtifactHTML || st.Kind == coreapi.ArtifactPDF || media
		archive := st.Kind == coreapi.ArtifactArchive
		tooLarge := (image || web) && st.Size > previewSizeLimit(st.Kind)
		var im items.Image
		if err == nil && image && !tooLarge && !st.Dir {
			var data []byte
			data, err = files.ReadBytes(ctx, st.Path, hub.MaxPreviewFileBytes)
			if errors.Is(err, hostlink.ErrTooLarge) {
				tooLarge, err = true, nil
			}
			if err == nil && !tooLarge {
				im = inlineImageItem(previewContentKey(st.Path, data), st.Path, data)
			}
		}
		return func() {
			if p != a.pane || (tab != nil && p.ws.byID(tab.id) != tab) || (tab == nil && (a.location() != origin || tasks != (a.shell != nil && a.shell.TasksShown()))) {
				return
			}
			// 即时操作（看图、下载确认等）只对仍然选中的请求生效。
			finish := func() bool {
				if tab == nil {
					return true
				}
				return a.dropFileTab(p, tab)
			}
			switch {
			case err != nil:
				if tab != nil {
					tab.stack[0].doc.failed = err
				} else {
					a.toast = fileReplyErrorText(filePath, err, true)
				}
			case st.Dir:
				if !finish() {
					return
				}
				if tab == nil {
					a.pendingCopy = st.Path
					a.toast = locales.PreviewDirectoryUnsupported()
					return
				}
				a.openWorkspace(p, wsFiles)
				if tree := p.ws.current(); tree != nil && tree.kind == wsFiles {
					a.newWorkspaceFiles(p, tree, st.Path)
				}
			case tooLarge:
				if finish() {
					a.openDownloadConfirm(p, st.Name, st.Path, st.Mime, st.Size, previewSizeLimit(st.Kind))
				}
			case image:
				if finish() {
					a.openImages(p.list, []items.Image{im}, 0)
				}
			case archive:
				a.openArchivePreview(p, tab, st.Name, st.Path, st.Size)
			case web:
				a.openWebPreview(p, tab, st.Kind, st.Name, st.Path, st.Size, startLine, endLine)
			case st.Kind == coreapi.ArtifactMarkdown || st.Kind == coreapi.ArtifactText || st.Kind == coreapi.ArtifactCSV:
				var d *artifactDoc
				if tab == nil {
					d = &artifactDoc{byFile: true, backend: p.src.Backend, md: a.newDocRenderer(p)}
					d.code.setTarget(startLine, endLine)
					p.pages.stack = append(p.pages.stack, subpage{doc: d})
				} else {
					d = tab.stack[0].doc
					tab.title, tab.path = st.Name, st.Path
				}
				d.name, d.path, d.kind = st.Name, st.Path, st.Kind
				a.loadArtifactDoc(p, d)
			default:
				if finish() {
					a.openDownloadConfirm(p, st.Name, st.Path, st.Mime, st.Size, 0)
				}
			}
		}
	})
}

func (a *Page) newDocRenderer(p *chatPane) *chatview.Document {
	md := chatview.NewDocument()
	md.WrapLines = a.wrapLines
	md.SetWrapLines = a.setWrapLines
	md.OnOpenFile = func(path string) { a.openFileLink(p, path) }
	md.OnOpenFileAt = func(path string, startLine, endLine int) { a.openFileAt(p, path, startLine, endLine) }
	md.OnOpenEmbed = func(embed sessionproto.WebEmbed) { a.openWebEmbed(p, embed) }
	md.ResolveBase = func() (string, string) { return a.resolveBaseDirs(p) }
	md.RenderMermaid = a.renderMermaidDiagram
	md.MermaidCache = a.mermaidCache
	md.OnOpenMermaidImage = func(png []byte, name string) {
		if p == nil || p.list == nil || len(png) == 0 {
			return
		}
		a.async(func() func() {
			im := inlineImageItem(previewContentKey(name, png), name, png)
			return func() {
				if p == a.pane {
					a.openImages(p.list, []items.Image{im}, 0)
				}
			}
		})
	}
	md.OnOpenConversation = func(id string) {
		a.openConversationLink(p, id)
		viewstate.Refresh()
	}
	images := a.newDocImageScope(p, "", nil)
	md.LoadImage = a.loadDocImages(p, images)
	md.OnOpenImage = func(rawURL string) { a.openDocImage(p, images, rawURL) }
	return md
}

func (a *Page) bindDocImages(p *chatPane, d *artifactDoc) {
	if d == nil || d.md == nil {
		return
	}
	var versions map[string]string
	docPath := d.path
	if d.content != nil {
		versions = d.content.ImageVersions
		if docPath == "" {
			docPath = d.content.Path
		}
	}
	images := a.newDocImageScope(p, docPath, versions)
	images.inArchive = d.inArchive
	if d.imageLoad == 0 {
		d.imageLoad = images.load
	}
	images.load = d.imageLoad
	d.md.LoadImage = a.loadDocImages(p, images)
	d.md.OnOpenImage = func(rawURL string) { a.openDocImage(p, images, rawURL) }
	// 音视频卡片里的相对路径和图片一样按文档所在目录找
	d.md.OnOpenFile = func(file string) {
		if file = images.local(file); file != "" {
			a.openFileLink(p, file)
		}
	}
}

// docImageScope 记着一份文档里的图片地址要用到的东西。建它要在主线程；之后只读，加载图片的后台 goroutine 可以直接用。
type docImageScope struct {
	docPath   string // 文档在主机上的路径，不是文件的（计划、卡片）为空
	cwd, home string
	inArchive bool // 压缩包里的文档：旁边的文件不在主机上，本地图片一律不取
	versions  map[string]string
	load      uint64 // 第几次载入；核心没给版本的图按它区分，重新打开或刷新时不用旧图
}

func (a *Page) newDocImageScope(p *chatPane, docPath string, versions map[string]string) docImageScope {
	a.docImageLoads++
	d := docImageScope{docPath: docPath, versions: versions, load: a.docImageLoads}
	d.cwd, d.home = a.resolveBaseDirs(p)
	return d
}

// local 把文档里写的本地路径变成主机上的绝对路径，认不出时返回空。
func (d docImageScope) local(file string) string {
	switch {
	case d.inArchive || file == "":
		return ""
	case path.IsAbs(file):
		return path.Clean(file)
	case file == "~" || strings.HasPrefix(file, "~/"):
		if abs, ok := hub.NormalizeCwd(file, d.home); ok {
			return path.Clean(abs)
		}
		return ""
	case d.docPath != "":
		return path.Join(path.Dir(d.docPath), file)
	case d.cwd != "":
		return path.Join(d.cwd, file)
	}
	return ""
}

func (d docImageScope) resolve(rawURL string) (target string, remote bool) {
	u := strings.TrimSpace(rawURL)
	if ft, ok := sessionproto.ParseFileURL(u); ok {
		return d.local(ft.Path), false
	}
	if isWebURL(u) {
		return u, true
	}
	if strings.Contains(u, "://") {
		return "", false
	}
	if plain, err := url.PathUnescape(u); err == nil {
		u = plain
	}
	return d.local(u), false
}

func (d docImageScope) cacheKey(backend, target, rawURL string, remote bool) docImageCacheKey {
	if remote {
		return docImageCacheKey{target: target}
	}
	ver := lookupDocImageVersion(d.versions, target, rawURL)
	if ver == "" {
		ver = fmt.Sprintf("#%d", d.load)
	}
	return docImageCacheKey{backend: backend, target: target, version: ver}
}

func isWebURL(u string) bool {
	lower := strings.ToLower(u)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

const (
	docImageCacheMaxEntries = 64
	docImageCacheMaxBytes   = 32 << 20
)

type docImageCacheKey struct {
	backend string
	target  string
	version string
}

type docImageCacheEntry struct {
	src        ui.ImageSource
	data       []byte
	contentKey string
}

type docImageLRUItem struct {
	key   docImageCacheKey
	val   docImageCacheEntry
	bytes int64
	elem  *list.Element
}

type docImagePending struct {
	done    chan struct{}
	val     docImageCacheEntry
	err     error
	waiters int
}

type docImageCache struct {
	mu         sync.Mutex
	budget     int64
	maxEntries int
	used       int64
	gen        uint64
	entries    map[docImageCacheKey]*docImageLRUItem
	order      *list.List // Front=MRU, Back=LRU
	pending    map[docImageCacheKey]*docImagePending
}

func newDocImageCache() *docImageCache {
	return newDocImageCacheWith(docImageCacheMaxEntries, docImageCacheMaxBytes)
}

func newDocImageCacheWith(maxEntries int, budgetBytes int64) *docImageCache {
	if budgetBytes <= 0 {
		budgetBytes = docImageCacheMaxBytes
	}
	return &docImageCache{
		budget:     budgetBytes,
		maxEntries: maxEntries,
		entries:    map[docImageCacheKey]*docImageLRUItem{},
		order:      list.New(),
		pending:    map[docImageCacheKey]*docImagePending{},
	}
}

func docImageEntryBytes(src ui.ImageSource, data []byte) int64 {
	total := int64(len(data))
	switch v := src.(type) {
	case *ui.Bitmap:
		if v != nil {
			w, h := v.Size()
			total += max(int64(w)*int64(h)*4, 1)
		}
	case *ui.SVG:
		total += max(int64(len(data))*3, 4096)
	default:
		total = max(total, 4096)
	}
	return max(total, 1)
}

func (c *docImageCache) get(k docImageCacheKey) (docImageCacheEntry, bool) {
	if c == nil {
		return docImageCacheEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.entries[k]
	if !ok {
		return docImageCacheEntry{}, false
	}
	if it.elem != nil {
		c.order.MoveToFront(it.elem)
	}
	return it.val, true
}

func (c *docImageCache) put(k docImageCacheKey, e docImageCacheEntry) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.putLocked(k, e)
}

func (c *docImageCache) putLocked(k docImageCacheKey, e docImageCacheEntry) {
	if c.entries == nil {
		c.entries = map[docImageCacheKey]*docImageLRUItem{}
	}
	if c.order == nil {
		c.order = list.New()
	}
	sz := docImageEntryBytes(e.src, e.data)
	if old, ok := c.entries[k]; ok {
		c.removeLocked(old)
	}
	if sz > c.budget {
		return
	}
	it := &docImageLRUItem{key: k, val: e, bytes: sz}
	it.elem = c.order.PushFront(it)
	c.entries[k] = it
	c.used += sz
	for (c.used > c.budget || (c.maxEntries > 0 && c.order.Len() > c.maxEntries)) && c.order.Len() > 0 {
		c.removeLocked(c.order.Back().Value.(*docImageLRUItem))
	}
}

func (c *docImageCache) removeLocked(it *docImageLRUItem) {
	if it == nil {
		return
	}
	if c.entries[it.key] == it {
		delete(c.entries, it.key)
	}
	if it.elem != nil {
		c.order.Remove(it.elem)
		it.elem = nil
		c.used -= it.bytes
		if c.used < 0 {
			c.used = 0
		}
	}
}

func (c *docImageCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	clear(c.entries)
	if c.order != nil {
		c.order.Init()
	}
	c.used = 0
}

func (c *docImageCache) load(k docImageCacheKey, fetch func() (docImageCacheEntry, error)) (docImageCacheEntry, error) {
	if c == nil {
		return fetch()
	}
	c.mu.Lock()
	if it, ok := c.entries[k]; ok {
		if it.elem != nil {
			c.order.MoveToFront(it.elem)
		}
		val := it.val
		c.mu.Unlock()
		return val, nil
	}
	if p, ok := c.pending[k]; ok {
		p.waiters++
		c.mu.Unlock()
		<-p.done
		return p.val, p.err
	}
	if c.pending == nil {
		c.pending = map[docImageCacheKey]*docImagePending{}
	}
	p := &docImagePending{done: make(chan struct{})}
	c.pending[k] = p
	gen := c.gen
	c.mu.Unlock()

	var (
		val     docImageCacheEntry
		err     error
		fetched bool
	)
	defer func() {
		if !fetched && err == nil {
			err = errors.New("doc image load aborted")
		}
		c.mu.Lock()
		if c.pending[k] == p {
			delete(c.pending, k)
		}
		if fetched && err == nil && c.gen == gen {
			c.putLocked(k, val)
		}
		p.val, p.err = val, err
		close(p.done)
		c.mu.Unlock()
	}()

	val, err = fetch()
	fetched = true
	return val, err
}

func lookupDocImageVersion(versions map[string]string, target, rawURL string) string {
	if len(versions) == 0 {
		return ""
	}
	if v := versions[target]; v != "" {
		return v
	}
	return versions[rawURL]
}

func (a *Page) loadDocImages(p *chatPane, images docImageScope) func(string) (ui.ImageSource, error) {
	if p == nil || p.src == nil || a.hub == nil {
		return nil
	}
	backend := p.src.Backend
	conv := p.src.Conv
	files := a.hub.FileClient(backend)
	var mdLoad func(string) ([]byte, error)
	if conv != nil {
		mdLoad = a.hub.MarkdownImageLoader(backend, conv, "")
	}
	cache, settings := a.docImages, a.hub.Settings()
	return func(rawURL string) (ui.ImageSource, error) {
		target, remote := images.resolve(rawURL)
		if target == "" {
			return nil, errors.New("invalid image path")
		}
		// 没开「自动加载网络图片」时不取，点开看大图时再由看图器问
		if remote && !settings.AutoLoadRemoteImages() {
			return nil, errors.New("remote image not loaded")
		}
		key := images.cacheKey(backend, target, rawURL, remote)
		entry, err := cache.load(key, func() (docImageCacheEntry, error) {
			var data []byte
			var fetchErr error
			if remote {
				if mdLoad == nil {
					return docImageCacheEntry{}, errors.ErrUnsupported
				}
				data, fetchErr = mdLoad(target)
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
				data, fetchErr = files.ReadBytes(ctx, target, hub.MaxPreviewFileBytes)
				cancel()
				if fetchErr != nil && mdLoad != nil {
					data, fetchErr = mdLoad(target)
				}
			}
			if fetchErr != nil {
				return docImageCacheEntry{}, fetchErr
			}
			var src ui.ImageSource
			if sessionproto.IsSVG(data) {
				src, fetchErr = ui.ParseSVG(data)
			} else {
				src, fetchErr = ui.DecodeImage(data)
			}
			if fetchErr != nil {
				return docImageCacheEntry{}, fetchErr
			}
			return docImageCacheEntry{
				src:        src,
				data:       data,
				contentKey: previewContentKey(target+"@"+key.version, data),
			}, nil
		})
		if err != nil {
			return nil, err
		}
		return entry.src, nil
	}
}

func (a *Page) openDocImage(p *chatPane, images docImageScope, rawURL string) {
	if p == nil || p.list == nil {
		return
	}
	target, remote := images.resolve(rawURL)
	if target == "" {
		return
	}
	if remote {
		a.openImages(p.list, []items.Image{{Kind: items.Remote, URL: target}}, 0)
		return
	}
	ver := lookupDocImageVersion(images.versions, target, rawURL)
	if p.src != nil && a.docImages != nil {
		if cached, ok := a.docImages.get(images.cacheKey(p.src.Backend, target, rawURL, false)); ok && len(cached.data) > 0 {
			a.async(func() func() {
				im := inlineImageItem(cached.contentKey, target, cached.data)
				return func() {
					if p == a.pane {
						a.openImages(p.list, []items.Image{im}, 0)
					}
				}
			})
			return
		}
	}
	if p.src != nil && a.hub != nil {
		files := a.hub.FileClient(p.src.Backend)
		a.async(func() func() {
			ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
			data, err := files.ReadBytes(ctx, target, hub.MaxPreviewFileBytes)
			cancel()
			im := items.Image{Kind: items.File, Path: target, Version: ver}
			if err == nil {
				im = inlineImageItem(previewContentKey(target+"@"+ver, data), target, data)
			}
			return func() {
				if p != a.pane {
					return
				}
				a.openImages(p.list, []items.Image{im}, 0)
			}
		})
		return
	}
	a.openImages(p.list, []items.Image{{Kind: items.File, Path: target, Version: ver}}, 0)
}

func previewKindForArtifact(fileKind string) previewKind {
	switch fileKind {
	case coreapi.ArtifactPDF:
		return previewKindPDF
	case coreapi.ArtifactAudio:
		return previewKindAudio
	case coreapi.ArtifactVideo:
		return previewKindVideo
	default:
		return previewKindHTML
	}
}

func (a *Page) openWebPreview(p *chatPane, tab *workspaceTab, fileKind string, name, remotePath string, size int64, startLine, endLine int) {
	if p == nil || p.src == nil {
		return
	}
	if name == "" {
		name = safeSaveFileName(remotePath)
	}
	kind := previewKindForArtifact(fileKind)
	if size > previewSizeLimit(fileKind) {
		a.openDownloadConfirm(p, name, remotePath, "", size, previewSizeLimit(fileKind))
		return
	}
	wp := &webPreview{
		kind:    kind,
		name:    name,
		path:    remotePath,
		size:    size,
		backend: p.src.Backend,
		loading: true,
	}
	if tab != nil && tab.top().doc != nil && startLine == 0 {
		startLine, endLine = tab.top().doc.code.line, tab.top().doc.code.endLine
	}
	if startLine > 0 && kind == previewKindHTML {
		wp.code.setTarget(startLine, endLine)
		wp.mode = 1
	}
	if tab != nil {
		tab.kind, tab.title, tab.path = wsWeb, name, remotePath
		tab.stack = []subpage{{web: wp}}
	} else {
		p.pages.stack = append(p.pages.stack, subpage{web: wp})
	}
	a.loadWebPreview(p, wp)
}

func (a *Page) loadWebPreview(p *chatPane, wp *webPreview) {
	if p == nil || wp == nil || a.hub == nil {
		return
	}
	wp.close()
	wp.round++
	round := wp.round
	loadCtx, loadCancel := context.WithCancel(context.Background())
	wp.loadCancel = loadCancel
	wp.loading = true
	wp.failed = nil
	wp.webErr = nil

	backend := wp.backend
	if backend == "" && p.src != nil {
		backend = p.src.Backend
		wp.backend = backend
	}
	files := a.hub.FileClient(backend)
	remotePath := wp.path
	kind := wp.kind
	name := wp.name
	size := wp.size
	isMedia := kind == previewKindAudio || kind == previewKindVideo
	tempStore := a.tempFiles
	// HTML 片段在后台包装，深浅色须先在界面线程取好；其余种类启动预览时再取。
	var dark bool
	if kind == previewKindHTML {
		dark = widget.Of().Dark
	}

	a.async(func() func() {
		defer loadCancel()
		var data []byte
		var mediaPath string
		var err error
		if isMedia && size > mediaStreamThreshold {
			var dst string
			dst, err = tempStore.PrepareTempPath("media:"+backend+":"+remotePath, name)
			if err == nil {
				ctx, cancel := context.WithTimeout(loadCtx, fileDownloadTimeout)
				_, err = files.DownloadTo(ctx, remotePath, dst, maxMediaPreviewBytes, nil)
				cancel()
				if err == nil {
					mediaPath = dst
				}
			}
		} else {
			limit := hub.MaxPreviewFileBytes
			if isMedia {
				limit = maxMediaPreviewBytes
			}
			ctx, cancel := context.WithTimeout(loadCtx, filePreviewReadTimeout)
			data, err = files.ReadBytes(ctx, remotePath, limit)
			cancel()
		}
		doc := previewDocument{kind: kind, remotePath: remotePath, fileName: name, data: data, mediaPath: mediaPath, dark: dark}
		var source string
		if err == nil && kind == previewKindHTML {
			source = string(data)
			doc.data = []byte(sessionproto.WrapHTMLFragment(source, dark))
			doc.fetch = files.HTMLAssets(remotePath).ReadBytes
		}
		return func() {
			if wp.round != round {
				return
			}
			wp.loadCancel = nil
			if !paneHasSubpage(p, subpage{web: wp}) {
				return
			}
			wp.loading = false
			if err != nil {
				wp.failed = err
				return
			}
			wp.raw = data
			wp.mediaPath = mediaPath
			if wp.size <= 0 && len(data) > 0 {
				wp.size = int64(len(data))
			}
			wp.source = source
			if kind != previewKindHTML {
				doc.dark = widget.Of().Dark
			}
			wp.sess, wp.webErr = a.startPreview(doc, wp.allowExt, func(loadErr error) {
				a.post(func() {
					if wp.round == round && paneHasSubpage(p, subpage{web: wp}) {
						wp.webErr = loadErr
					}
				})
			})
		}
	})
}

func (wp *webPreview) close() {
	if wp == nil {
		return
	}
	if wp.loadCancel != nil {
		wp.loadCancel()
		wp.loadCancel = nil
	}
	wp.round++
	if wp.sess != nil {
		wp.sess.Destroy()
		wp.sess = nil
	}
	wp.raw = nil
	wp.mediaPath = ""
	wp.source = ""
	wp.code.state = nil
}

func (a *Page) webPreviewPage(p *chatPane, wp *webPreview) {
	tab := p.subpageTab(subpage{web: wp})
	wrapped := a.wrapLines()

	subtitle := ""
	if wp.kind == previewKindPDF || wp.kind == previewKindAudio || wp.kind == previewKindVideo {
		if wp.size > 0 {
			subtitle = attach.FormatBytes(wp.size)
		}
	}

	hasData := wp.raw != nil || wp.mediaPath != ""
	var right func()
	if wp.path != "" || hasData {
		right = func() {
			if wp.kind == previewKindHTML && wp.raw != nil {
				widget.Segmented("preview-mode", locales.PreviewModeLabel(), &wp.mode,
					locales.PreviewModeRender(), locales.PreviewModeSource())
				if wp.mode == 0 {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						ui.Text(locales.PreviewAllowExternal()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.Of().Secondary), style.SingleLine(true))
						widget.Switch(&wp.allowExt).Label(locales.PreviewAllowExternal()).OnChange(func() {
							if wp.sess != nil {
								wp.webErr = nil
								wp.sess.setAllowExternal(wp.allowExt)
							}
						})
					})
				} else {
					widget.WrapLinesButton(wrapped, a.setWrapLines)
					widget.CopyIconButton(&wp.copiedAt, locales.ChatCopyAll(), func() string { return wp.source })
				}
			}
			if wp.path != "" {
				widget.IconButton(widget.IconFile, locales.ChatCopyFilePath()).Tooltip(wp.path).
					OnClick(func() { chatview.CopyFilePath(wp.path) })
			}
			if hasData {
				widget.IconButton(widget.IconDownload, locales.PreviewSaveToLocal()).Disabled(wp.busy).
					OnClick(viewstate.Action(func() { a.saveWebPreviewToLocal(p, wp) }))
				widget.IconButton(widget.IconExternal, locales.PreviewOpenDefault()).Disabled(wp.busy).
					OnClick(viewstate.Action(func() { a.openWebPreviewDefault(wp) }))
			}
		}
	}

	if tab != nil {
		a.fileToolbar(p, tab, subtitle, right)
	} else {
		ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
		widget.HeaderSubtitle(wp.name, subtitle, func() { a.back(p) }, right)
	}

	a.fileContent(p, tab, func() {
		switch {
		case wp.failed != nil:
			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				widget.PageMessage(locales.PreviewLoadFailed(fileReplyErrorText(wp.path, wp.failed, false)), "", locales.CommonRetry(), func() {
					a.loadWebPreview(p, wp)
				})
			})
		case wp.loading:
			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				widget.LoadingCenter("")
			})
		case wp.kind == previewKindHTML && wp.mode == 1:
			wp.code.view(wp.name, wp.source, wrapped, "")
		case wp.webErr != nil || wp.sess == nil:
			a.webPreviewFallback(p, wp)
		default:
			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				ui.WebView(wp.sess.Native()).Style(style.Width(style.Fill), style.Height(style.Fill))
			})
		}
	})
}

func (a *Page) webPreviewFallback(p *chatPane, wp *webPreview) {
	k := widget.Of()
	title := locales.PreviewWebViewUnavailableTitle()
	detail := locales.PreviewWebViewUnavailableSummary()
	if wp.sess != nil && wp.webErr != nil {
		title = locales.PreviewWebViewLoadFailed(clientlocales.ErrorText(wp.webErr))
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(32), style.Gap(16)).Children(func() {
		ui.Column().Style(style.MaxWidth(460), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(widget.SizeHeadlineXS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.TextAlign(style.Center))
			ui.Text(detail).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.45), style.TextColor(k.Secondary), style.TextAlign(style.Center))
		})
		ui.Row().Style(style.Gap(8), style.Wrap(true), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
			widget.DialogButton(locales.PreviewSaveToLocal(), widget.Plain).Disabled(wp.busy).
				OnClick(viewstate.Action(func() { a.saveWebPreviewToLocal(p, wp) }))
			widget.PrimaryButton(locales.PreviewOpenDefault()).Disabled(wp.busy).
				OnClick(viewstate.Action(func() { a.openWebPreviewDefault(wp) }))
		})
	})
}

func (a *Page) saveWebPreviewToLocal(p *chatPane, wp *webPreview) {
	if wp == nil || wp.busy {
		return
	}
	if wp.raw != nil {
		a.saveBytesToLocal(wp.name, wp.raw, &wp.busy)
		return
	}
	if wp.mediaPath != "" {
		wp.busy = true
		src := wp.mediaPath
		safeName := safeSaveFileName(wp.name)
		sys := a.sys
		a.run(func() {
			savedPath, err := sys.SavePath(locales.PreviewSaveDialogTitle(), safeName, fileFiltersForName(safeName))
			if err == nil && savedPath != "" {
				err = copyFileAtomic(src, savedPath)
			}
			a.finishSaveToLocal(sys, &wp.busy, savedPath, err)
		})
		return
	}
	if wp.path != "" {
		a.downloadRemoteFile(p, wp.name, wp.path)
	}
}

func copyFileAtomic(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = hub.WriteFileAtomic(dstPath, func(w io.Writer) (int64, error) { return io.Copy(w, in) })
	return err
}

func (a *Page) saveBytesToLocal(name string, data []byte, busy *bool) {
	if data == nil || (busy != nil && *busy) {
		return
	}
	if busy != nil {
		*busy = true
	}
	sys := a.sys
	safeName := safeSaveFileName(name)
	a.run(func() {
		savedPath, err := sys.SaveFile(locales.PreviewSaveDialogTitle(), safeName, fileFiltersForName(safeName), data)
		a.finishSaveToLocal(sys, busy, savedPath, err)
	})
}

func (a *Page) saveArtifactDocToLocal(p *chatPane, d *artifactDoc) {
	if d == nil || d.content == nil || d.saving {
		return
	}
	d.saving = true
	truncated := d.content.Truncated
	content := d.content.Content
	remotePath := d.path
	if remotePath == "" {
		remotePath = d.content.Path
	}
	name := safeSaveFileName(d.name)
	var files hub.FileClient
	hasFiles := false
	if a.hub != nil {
		backend := d.backend
		if backend == "" && p != nil && p.src != nil {
			backend = p.src.Backend
		}
		if backend != "" {
			files = a.hub.FileClient(backend)
			hasFiles = true
		}
	}
	sys := a.sys
	a.run(func() {
		var savedPath string
		var err error
		if hasFiles && remotePath != "" {
			savedPath, err = sys.SavePath(locales.PreviewSaveDialogTitle(), name, fileFiltersForName(name))
			if err == nil && savedPath != "" {
				ctx, cancel := context.WithTimeout(context.Background(), fileDownloadTimeout)
				_, err = files.DownloadTo(ctx, remotePath, savedPath, 0, nil)
				cancel()
			}
		} else if truncated {
			err = errors.New(locales.PreviewFileMissing(remotePath))
		} else {
			savedPath, err = sys.SaveFile(locales.PreviewSaveDialogTitle(), name, fileFiltersForName(name), []byte(content))
		}
		a.finishSaveToLocal(sys, &d.saving, savedPath, err)
	})
}

func (a *Page) finishSaveToLocal(sys System, busy *bool, savedPath string, err error) {
	a.post(func() {
		if busy != nil {
			*busy = false
		}
		if err != nil {
			a.toast = locales.PreviewSaveFailed(clientlocales.ErrorText(err))
			return
		}
		if savedPath == "" {
			return
		}
		a.toasts = append(a.toasts, ui.Toast{
			Title:    locales.PreviewSaved(savedPath),
			Action:   locales.ChatShowInFolder(),
			OnAction: func() { sys.Reveal(savedPath) },
		})
	})
}

func inlineImageItem(key, filePath string, data []byte) items.Image {
	return items.Image{
		Kind: items.Inline,
		Key:  key,
		Path: filePath,
		Data: base64.StdEncoding.EncodeToString(data),
	}
}

func previewSizeLimit(fileKind string) int64 {
	if fileKind == coreapi.ArtifactAudio || fileKind == coreapi.ArtifactVideo {
		return maxMediaPreviewBytes
	}
	return hub.MaxPreviewFileBytes
}

func previewContentKey(name string, data []byte) string {
	return fmt.Sprintf("preview:%x:%s", sha256.Sum256(data), name)
}

func previewOpenName(name string, kind previewKind) string {
	name = safeSaveFileName(name)
	ext := strings.ToLower(path.Ext(name))
	switch kind {
	case previewKindPDF:
		if ext != ".pdf" {
			return name + ".pdf"
		}
	case previewKindHTML:
		if ext != ".html" && ext != ".htm" {
			return name + ".html"
		}
	}
	return name
}

func (a *Page) openWebPreviewDefault(wp *webPreview) {
	if wp == nil || (wp.raw == nil && wp.mediaPath == "") || wp.busy {
		return
	}
	wp.busy = true
	name := previewOpenName(wp.name, wp.kind)
	raw := wp.raw
	mediaPath := wp.mediaPath
	imgs := a.images
	sys := a.sys
	a.run(func() {
		var tempPath string
		var err error
		if mediaPath != "" {
			tempPath = mediaPath
		} else {
			tempPath, err = imgs.Temp(previewContentKey(name, raw), name, func() ([]byte, error) { return raw, nil })
		}
		if err == nil {
			err = sys.OpenPath(tempPath)
		}
		a.post(func() {
			wp.busy = false
			if err != nil {
				a.toast = locales.PreviewOpenFailed(clientlocales.ErrorText(err))
			}
		})
	})
}

func (a *Page) openDownloadConfirm(p *chatPane, name, remotePath, mime string, size, limit int64) {
	if p == nil || remotePath == "" {
		return
	}
	if name == "" {
		name = safeSaveFileName(remotePath)
	}
	p.prepareModal()
	p.dialog.openDownload(&downloadConfirm{
		name:  name,
		path:  remotePath,
		mime:  mime,
		size:  size,
		limit: limit,
	})
}

// runnableExts 是在 Windows 上打开就会执行、安装、挂载或改系统设置的扩展名；主机上的这类文件只给「另存为」。
var runnableExts = func() map[string]bool {
	m := map[string]bool{}
	for ext := range strings.FieldsSeq(`apk
		exe com scr pif cpl dll ocx sys bat cmd ps1 psm1 psd1 ps1xml vbs vbe vb js jse wsf wsh ws wsc sct hta
		msi msp mst msc msu msix msixbundle appx appxbundle appinstaller application appref-ms
		lnk url website scf inf ins isp reg gadget chm hlp shb shs job jar jnlp py pyw pyz pyzw pyc rb pl
		iso img vhd vhdx library-ms search-ms searchconnector-ms settingcontent-ms diagcab xll`) {
		m["."+ext] = true
	}
	return m
}()

func canDirectOpenFile(name, mime string) bool {
	// Windows 会去掉文件名结尾的点和空格
	if runnableExts[strings.ToLower(path.Ext(strings.TrimRight(name, ". \t")))] {
		return false
	}
	mediaType, _, _ := strings.Cut(mime, ";")
	return !strings.EqualFold(strings.TrimSpace(mediaType), "application/vnd.android.package-archive")
}

func (a *Page) downloadDialog(p *chatPane) {
	dc := p.dialog.downloadState()
	if dc == nil {
		return
	}
	open := true
	title := locales.PreviewDownloadTitle()
	summary := ""
	if dc.limit > 0 {
		title = locales.PreviewDownloadTooLargeTitle()
		summary = locales.PreviewDownloadTooLargeNote(attach.FormatBytes(dc.limit))
	}
	sizeText := locales.PreviewDownloadUnknownSize()
	if dc.size > 0 {
		sizeText = attach.FormatBytes(dc.size)
	}
	directAllowed := canDirectOpenFile(dc.name, dc.mime) && canDirectOpenFile(dc.path, dc.mime)

	saveAction := func() {
		p.dialog.close()
		if dc.archivePath != "" && dc.entryPath != "" {
			a.downloadArchiveEntryFile(p, "", dc.archivePath, dc.entryPath, dc.name, dc.size)
			return
		}
		a.downloadRemoteFile(p, dc.name, dc.path)
	}

	widget.Dialog(&open, func() {
		widget.DialogTitle(title, summary)
		widget.ScrollBody().Children(func() {
			widget.DialogList(func() {
				downloadMetaRow(locales.PreviewDownloadFileName(), dc.name, true)
				downloadMetaRow(locales.PreviewDownloadFilePath(), dc.path, true)
				downloadMetaRow(locales.PreviewDownloadFileSize(), sizeText, false)
			})
		})
		widget.ButtonBarWith(func() {
			widget.DialogButton(locales.ChatCopyFilePath(), widget.Plain).OnClick(func() { chatview.CopyFilePath(dc.path) })
		}, func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(p.dialog.close))
			if directAllowed {
				widget.DialogButton(locales.PreviewSaveAs(), widget.Plain).OnClick(viewstate.Action(saveAction))
				widget.DialogButton(locales.PreviewOpenDirect(), widget.Recommend).AutoFocus().OnClick(viewstate.Action(func() {
					p.dialog.close()
					a.openRemoteFileDirect(p, dc)
				}))
			} else {
				widget.DialogButton(locales.PreviewSaveAs(), widget.Recommend).AutoFocus().OnClick(viewstate.Action(saveAction))
			}
		})
	}, p.dialog.close)
}

func (a *Page) openRemoteFileDirect(p *chatPane, dc *downloadConfirm) {
	if p == nil || p.src == nil || a.hub == nil || dc == nil || !canDirectOpenFile(dc.name, dc.mime) || !canDirectOpenFile(dc.path, dc.mime) {
		return
	}
	backend := p.src.Backend
	if backend == "" {
		return
	}
	if a.hub.Off(backend) {
		a.toast = clientlocales.HubOffline(a.hub.Name(backend))
		return
	}
	files := a.hub.FileClient(backend)
	sys := a.sys
	tempStore := a.tempFiles
	safeName := safeSaveFileName(dc.name)
	toastID := "open:" + dc.path
	remotePath := dc.path
	archivePath, entryPath := dc.archivePath, dc.entryPath

	a.run(func() {
		a.enqueueToast(ui.Toast{
			ID:      toastID,
			Title:   locales.PreviewOpeningFile(safeName),
			Timeout: -1,
		})
		// 每次打开都换一个目录：上次打开的那份可能还被别的程序占着，写不进去
		key := fmt.Sprintf("open:%s:%s:%s:%d", backend, remotePath, entryPath, time.Now().UnixNano())
		localPath, err := tempStore.PrepareTempPath(key, safeName)
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), fileDownloadTimeout)
			if archivePath != "" && entryPath != "" {
				_, err = files.DownloadArchiveEntryTo(ctx, archivePath, entryPath, localPath, archiveEntryDownloadLimit(dc.size), nil)
			} else {
				_, err = files.DownloadTo(ctx, remotePath, localPath, 0, nil)
			}
			cancel()
		}
		if err == nil {
			err = sys.OpenPath(localPath)
		}
		if err != nil {
			a.enqueueToast(ui.Toast{
				ID:      toastID,
				Title:   locales.PreviewOpenFailed(fileReplyErrorText(remotePath, err, false)),
				Type:    "error",
				Timeout: 5 * time.Second,
			})
			return
		}
		a.enqueueToast(ui.Toast{
			ID:       toastID,
			Title:    locales.PreviewSaved(localPath),
			Type:     "success",
			Timeout:  4 * time.Second,
			Action:   locales.ChatShowInFolder(),
			OnAction: func() { sys.Reveal(localPath) },
		})
	})
}

func downloadMetaRow(label, value string, divider bool) {
	k := widget.Of()
	row := ui.Row().Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(12), style.Align(style.Start))
	if divider {
		row.Style(style.BorderColor(k.Divider), style.BorderWidth(0, 0, 1, 0))
	}
	row.Children(func() {
		ui.Text(label).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightLabel)), style.TextColor(k.Secondary), style.Width(84), style.NoShrink(true))
		ui.Text(value).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0)).Selectable()
	})
}

func (a *Page) downloadToLocal(p *chatPane, backend, name, errTarget, toastID string, transfer func(ctx context.Context, files hub.FileClient, localPath string, progress func(int64)) error) {
	if p == nil || a.hub == nil {
		return
	}
	if backend == "" && p.src != nil {
		backend = p.src.Backend
	}
	if backend == "" {
		return
	}
	if a.hub.Off(backend) {
		a.toast = clientlocales.HubOffline(a.hub.Name(backend))
		return
	}
	files := a.hub.FileClient(backend)
	sys := a.sys
	safeName := localFileName(name)

	a.run(func() {
		localPath, err := sys.SavePath(locales.PreviewSaveDialogTitle(), safeName, fileFiltersForName(safeName))
		if err != nil {
			a.enqueueToast(ui.Toast{
				ID:      toastID,
				Title:   locales.PreviewDownloadFailed(clientlocales.ErrorText(err)),
				Type:    "error",
				Timeout: 5 * time.Second,
			})
			return
		}
		if localPath == "" {
			return
		}
		a.enqueueToast(ui.Toast{
			ID:      toastID,
			Title:   locales.PreviewDownloading(safeName),
			Timeout: -1,
		})

		// 每次更新都会让整窗重新求值，只按时间限流。
		var lastAt time.Time
		progress := func(done int64) {
			now := time.Now()
			if done <= 0 || now.Sub(lastAt) < 150*time.Millisecond {
				return
			}
			lastAt = now
			a.enqueueToast(ui.Toast{
				ID:      toastID,
				Title:   locales.PreviewDownloadingProgress(safeName, attach.FormatBytes(done)),
				Timeout: -1,
			})
		}

		ctx, cancel := context.WithTimeout(context.Background(), fileDownloadTimeout)
		err = transfer(ctx, files, localPath, progress)
		cancel()

		if err != nil {
			a.enqueueToast(ui.Toast{
				ID:      toastID,
				Title:   locales.PreviewDownloadFailed(fileReplyErrorText(errTarget, err, false)),
				Type:    "error",
				Timeout: 5 * time.Second,
			})
			return
		}
		a.enqueueToast(ui.Toast{
			ID:       toastID,
			Title:    locales.PreviewDownloaded(localPath),
			Type:     "success",
			Timeout:  8 * time.Second,
			Action:   locales.ChatShowInFolder(),
			OnAction: func() { sys.Reveal(localPath) },
		})
	})
}

func (a *Page) downloadRemoteFile(p *chatPane, name, remotePath string) {
	if remotePath == "" {
		return
	}
	a.downloadToLocal(p, "", name, remotePath, "dl:"+remotePath, func(ctx context.Context, files hub.FileClient, localPath string, progress func(int64)) error {
		_, err := files.DownloadTo(ctx, remotePath, localPath, 0, progress)
		return err
	})
}

func fileReplyErrorText(remotePath string, err error, wrapLoadFailed bool) string {
	if code, ok := hostlink.ReplyCode(err); ok {
		switch code {
		case coreapi.FileMissing:
			return locales.PreviewFileMissing(remotePath)
		case coreapi.FileDenied:
			return locales.PreviewFileDenied(remotePath)
		case coreapi.FileNotFile:
			return locales.PreviewFileNotRegular(remotePath)
		}
	}
	if wrapLoadFailed {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return locales.PreviewFileMissing(remotePath)
		case errors.Is(err, os.ErrPermission):
			return locales.PreviewFileDenied(remotePath)
		}
		return locales.PreviewLoadFailed(clientlocales.ErrorText(err))
	}
	return clientlocales.ErrorText(err)
}

func fileFiltersForName(name string) []mygo.FileFilter {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	if ext == "" {
		return nil
	}
	return []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}}
}

func safeSaveFileName(name string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	base := path.Base(cleaned)
	if base == "" || base == "." || base == "/" || base == ".." {
		return "file"
	}
	return base
}

// localFileName 是存到这台电脑上时用的文件名：主机上合法、Windows 不收的字符换成下划线。
func localFileName(name string) string {
	base := strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, safeSaveFileName(name))
	if base = strings.TrimRight(base, ". "); base == "" {
		return "file"
	}
	stem, _, _ := strings.Cut(base, ".")
	switch strings.ToUpper(strings.TrimSpace(stem)) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "_" + base
	}
	return base
}
