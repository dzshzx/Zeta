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
	mediaMime string
	source    string
	mode      int  // 0: 渲染预览，1: 源码（仅 HTML）
	allowExt  bool // 允许加载外部资源（仅 HTML 预览模式）
	copiedAt  time.Time

	sess    *previewSession
	webErr  error
	unavail bool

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
	tooLarge    bool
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
				active := p.ws.current() == tab && p.ws.visible()
				tab.preview = true
				a.workspaceClose(p, tab.id)
				return active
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
					a.openDownloadConfirm(p, st.Name, st.Path, st.Mime, st.Size, true)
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
					a.openDownloadConfirm(p, st.Name, st.Path, st.Mime, st.Size, false)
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
		if a.run != nil && a.post != nil {
			a.async(func() func() {
				im := inlineImageItem(previewContentKey(name, png), name, png)
				return func() {
					if p == a.pane {
						a.openImages(p.list, []items.Image{im}, 0)
					}
				}
			})
			return
		}
		a.openImages(p.list, []items.Image{inlineImageItem(previewContentKey(name, png), name, png)}, 0)
	}
	md.OnOpenConversation = func(id string) {
		a.openConversationLink(p, id)
		viewstate.Refresh()
	}
	md.LoadImage = a.docImageLoader(p, "", nil)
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
	d.md.LoadImage = a.docImageLoader(p, docPath, versions)
	d.md.OnOpenImage = func(rawURL string) {
		a.openDocImage(p, docPath, versions, rawURL)
	}
}

func (a *Page) resolveDocImagePath(p *chatPane, docPath, rawURL string) (target string, remote bool) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return "", false
	}
	if ft, ok := sessionproto.ParseFileURL(u); ok {
		return ft.Path, false
	}
	lower := strings.ToLower(u)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return u, true
	}
	if strings.Contains(u, "://") {
		return "", false
	}
	if path.IsAbs(u) {
		return path.Clean(u), false
	}
	if docPath != "" {
		return path.Clean(path.Join(path.Dir(docPath), u)), false
	}
	if p != nil {
		return a.resolveWorkspacePath(p, u), false
	}
	return "", false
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

func (a *Page) docImageLoader(p *chatPane, docPath string, versions map[string]string) func(string) (ui.ImageSource, error) {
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
	cache := a.docImages
	return func(rawURL string) (ui.ImageSource, error) {
		target, remote := a.resolveDocImagePath(p, docPath, rawURL)
		if target == "" {
			return nil, errors.New("invalid image path")
		}
		ver := lookupDocImageVersion(versions, target, rawURL)
		cacheBackend := backend
		if remote {
			cacheBackend = ""
		}
		key := docImageCacheKey{backend: cacheBackend, target: target, version: ver}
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
				contentKey: previewContentKey(target+"@"+ver, data),
			}, nil
		})
		if err != nil {
			return nil, err
		}
		return entry.src, nil
	}
}

func (a *Page) openDocImage(p *chatPane, docPath string, versions map[string]string, rawURL string) {
	if p == nil || p.list == nil {
		return
	}
	target, remote := a.resolveDocImagePath(p, docPath, rawURL)
	if target == "" {
		return
	}
	if remote {
		a.openImages(p.list, []items.Image{{Kind: items.Remote, URL: target}}, 0)
		return
	}
	ver := lookupDocImageVersion(versions, target, rawURL)
	if p.src != nil && a.docImages != nil {
		if cached, ok := a.docImages.get(docImageCacheKey{backend: p.src.Backend, target: target, version: ver}); ok && len(cached.data) > 0 {
			key := cached.contentKey
			data := cached.data
			if a.run != nil && a.post != nil {
				a.async(func() func() {
					im := inlineImageItem(key, target, data)
					return func() {
						if p == a.pane {
							a.openImages(p.list, []items.Image{im}, 0)
						}
					}
				})
				return
			}
			a.openImages(p.list, []items.Image{inlineImageItem(key, target, data)}, 0)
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
		a.openDownloadConfirm(p, name, remotePath, "", size, true)
		return
	}
	wp := &webPreview{
		kind:      kind,
		name:      name,
		path:      remotePath,
		size:      size,
		backend:   p.src.Backend,
		mediaMime: sessionproto.MimeByExt(name),
		loading:   true,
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
	wp.unavail = false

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

	a.async(func() func() {
		defer loadCancel()
		var data []byte
		var mediaPath string
		var err error
		if isMedia && size > mediaStreamThreshold && tempStore != nil {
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
		var source string
		if err == nil && kind == previewKindHTML {
			source = string(data)
		}
		return func() {
			if wp.round != round {
				return
			}
			wp.loadCancel = nil
			if !paneHasSubpage(p, func(s subpage) bool { return s.web != nil && s.web == wp }) {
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
			dark := widget.Of().Dark
			doc := previewDocument{
				kind:       kind,
				remotePath: remotePath,
				fileName:   name,
				data:       data,
				mediaPath:  mediaPath,
				mediaMime:  wp.mediaMime,
				dark:       dark,
			}
			if kind == previewKindHTML {
				doc.data = []byte(sessionproto.WrapHTMLFragment(source, dark))
				doc.fetch = files.HTMLAssets(remotePath).ReadBytes
			}
			wp.sess, wp.webErr = a.startPreview(doc, wp.allowExt, func(loadErr error) {
				a.post(func() {
					if wp.round == round && paneHasSubpage(p, func(s subpage) bool { return s.web != nil && s.web == wp }) {
						wp.webErr = loadErr
					}
				})
			})
			wp.unavail = wp.webErr != nil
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
	tab := p.subpageTab(func(s subpage) bool { return s.web != nil && s.web == wp })
	wrapped := a.wrapLines()

	subtitle := ""
	if wp.kind == previewKindPDF || wp.kind == previewKindAudio || wp.kind == previewKindVideo {
		sz := wp.size
		if sz <= 0 && len(wp.raw) > 0 {
			sz = int64(len(wp.raw))
		}
		if sz > 0 {
			subtitle = attach.FormatBytes(sz)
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
					wrapLabel := locales.ChatWrapLines()
					if wrapped {
						wrapLabel = locales.ChatUnwrapLines()
					}
					widget.ToggleIconButton(widget.IconWrapText, wrapLabel, wrapped).OnClick(viewstate.Action(func() {
						wrapped = !wrapped
						a.setWrapLines(wrapped)
					}))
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
	if !wp.unavail && wp.webErr != nil {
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
		a.downloadRemoteFile(p, wp.name, wp.path, wp.size)
	}
}

func copyFileAtomic(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".zeta-save-*.part")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dstPath); err != nil {
		return err
	}
	keep = true
	return nil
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
		} else if imgs != nil {
			tempPath, err = imgs.Temp(previewContentKey(name, raw), name, func() ([]byte, error) { return raw, nil })
		} else {
			tempPath, err = writeAtomicTempFile(name, raw)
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

func writeAtomicTempFile(name string, data []byte) (string, error) {
	dir, err := os.MkdirTemp("", "zeta-preview-*")
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, safeSaveFileName(name))
	tmp := dst + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

func (a *Page) openDownloadConfirm(p *chatPane, name, remotePath, mime string, size int64, tooLarge bool) {
	if p == nil || remotePath == "" {
		return
	}
	if name == "" {
		name = safeSaveFileName(remotePath)
	}
	p.prepareModal()
	p.dialog.openDownload(&downloadConfirm{
		name:     name,
		path:     remotePath,
		mime:     mime,
		size:     size,
		tooLarge: tooLarge,
	})
}

func canDirectOpenFile(name, mime string) bool {
	if strings.EqualFold(filepath.Ext(strings.TrimSpace(name)), ".apk") {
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
	if dc.tooLarge {
		title = locales.PreviewDownloadTooLargeTitle()
		summary = locales.PreviewDownloadTooLargeNote(attach.FormatBytes(hub.MaxPreviewFileBytes))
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
		a.downloadRemoteFile(p, dc.name, dc.path, dc.size)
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
		var localPath string
		var err error
		key := fmt.Sprintf("open:%s:%s:%s:%d", backend, remotePath, entryPath, dc.size)
		if tempStore != nil {
			localPath, err = tempStore.PrepareTempPath(key, safeName)
		} else {
			var dir string
			dir, err = os.MkdirTemp("", "zeta-open-*")
			if err == nil {
				localPath = filepath.Join(dir, safeName)
			}
		}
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
	safeName := safeSaveFileName(name)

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

		var mu sync.Mutex
		var lastAt time.Time
		var lastBytes int64
		progress := func(done int64) {
			now := time.Now()
			mu.Lock()
			shouldUpdate := done > 0 && (now.Sub(lastAt) >= 150*time.Millisecond || done-lastBytes >= 256<<10)
			if shouldUpdate {
				lastAt = now
				lastBytes = done
			}
			mu.Unlock()
			if shouldUpdate {
				a.enqueueToast(ui.Toast{
					ID:      toastID,
					Title:   locales.PreviewDownloadingProgress(safeName, attach.FormatBytes(done)),
					Timeout: -1,
				})
			}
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

func (a *Page) downloadRemoteFile(p *chatPane, name, remotePath string, size int64) {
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
