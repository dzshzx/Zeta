package chatpage

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/egoist/mygo"
)

type previewKind int

const (
	previewKindHTML previewKind = iota + 1
	previewKindPDF
	previewKindSVG
)

const (
	// strictHTMLCSP 默认只允许本预览源与内联/data/blob，彻底阻断 http:/https: 外网请求。
	strictHTMLCSP = "default-src 'self' data: blob:; " +
		"script-src 'self' 'unsafe-inline' 'unsafe-eval' data: blob:; " +
		"style-src 'self' 'unsafe-inline' data: blob:; " +
		"img-src 'self' data: blob:; " +
		"font-src 'self' data: blob:; " +
		"media-src 'self' data: blob:; " +
		"connect-src 'self' data: blob:; " +
		"worker-src 'self' blob:; " +
		"frame-src 'self' data: blob:; " +
		"object-src 'none'; " +
		"base-uri 'self'"

	// relaxedHTMLCSP 在用户显式开启「允许加载外部资源」后放行 http:/https: 子资源。
	relaxedHTMLCSP = "default-src 'self' http: https: data: blob:; " +
		"script-src 'self' 'unsafe-inline' 'unsafe-eval' http: https: data: blob:; " +
		"style-src 'self' 'unsafe-inline' http: https: data: blob:; " +
		"img-src 'self' http: https: data: blob:; " +
		"font-src 'self' http: https: data: blob:; " +
		"media-src 'self' http: https: data: blob:; " +
		"connect-src 'self' http: https: data: blob:; " +
		"worker-src 'self' blob:; " +
		"frame-src 'self' http: https: data: blob:; " +
		"object-src 'none'; " +
		"base-uri 'self'"

	strictSVGCSP = "default-src 'none'; " +
		"style-src 'self' 'unsafe-inline' data:; " +
		"img-src 'self' data: blob:; " +
		"font-src 'self' data:; " +
		"script-src 'none'; " +
		"object-src 'none'; " +
		"base-uri 'none'"

	previewAssetTimeout  = 30 * time.Second
	previewMaxAssetCache = 64 << 20 // 每个 HTML 预览会话最多缓存 64 MiB 静态资源
	previewScheme        = "zeta-preview"
)

type previewByteReader func(ctx context.Context, path string, limit int64) ([]byte, error)

// mygo 在创建 WebView 时安装协议过滤器。Windows 上的虚拟主机请求由 WebView2
// 直接交给这个处理函数，不监听本机端口，也不把远端目录映射到本地磁盘。
var registerPreviewProtocol = sync.OnceValue(func() error {
	return mygo.Protocol.HandleFunc(previewScheme, func(w http.ResponseWriter, req *http.Request) {
		servePreview(mygo.CallerPage(req.Context()), w, req)
	})
})

// 每个 WebView 有独立的源。即使知道另一个预览的地址，也不能借自己的页面读取它。
var previewPages sync.Map // *mygo.Page -> *previewSession

type previewDocument struct {
	kind       previewKind
	remotePath string
	fileName   string
	data       []byte
	fetch      previewByteReader
}

type previewSession struct {
	previewWebView
	previewDocument
	host string
	url  string

	ctx    context.Context
	cancel context.CancelFunc

	allowExternal atomic.Bool

	assetMu    sync.Mutex
	pending    map[string]*assetRead
	assets     map[string][]byte
	assetBytes int64
}

type assetRead struct {
	done chan struct{}
	data []byte
	err  error
}

func newPreviewSession(wv previewWebView, doc previewDocument, allowExternal bool) *previewSession {
	host := "p-" + strings.ToLower(rand.Text())
	rawURL := previewScheme + "://" + host + "/"
	if doc.kind == previewKindPDF {
		if doc.fileName == "" && doc.remotePath != "" {
			doc.fileName = path.Base(strings.ReplaceAll(doc.remotePath, "\\", "/"))
		}
		rawURL += url.PathEscape(doc.fileName)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &previewSession{
		previewWebView:  wv,
		previewDocument: doc,
		host:            host,
		url:             rawURL,
		ctx:             ctx,
		cancel:          cancel,
		assets:          make(map[string][]byte),
		pending:         make(map[string]*assetRead),
	}
	s.allowExternal.Store(allowExternal)
	previewPages.Store(wv.callerPage(), s)
	return s
}

func (s *previewSession) sameOrigin(u *url.URL) bool {
	return u != nil && u.Scheme == previewScheme && u.Host == s.host && u.User == nil
}

func (s *previewSession) setAllowExternal(allow bool) {
	if s.allowExternal.Swap(allow) != allow {
		// 浏览器在收到文档时确定内容安全策略，切换后需要重新请求。
		s.ReloadIgnoringCache()
	}
}

func (s *previewSession) sameSessionURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && s.sameOrigin(u)
}

func (s *previewSession) Destroy() {
	if !previewPages.CompareAndDelete(s.callerPage(), s) {
		return
	}
	s.cancel()
	s.assetMu.Lock()
	s.assets = nil
	s.assetBytes = 0
	s.assetMu.Unlock()
	s.previewWebView.Destroy()
}

func servePreview(page *mygo.Page, w http.ResponseWriter, req *http.Request) {
	value, _ := previewPages.Load(page)
	s, ok := value.(*previewSession)
	if !ok || !s.sameOrigin(req.URL) || req.Host != s.host {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if req.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// 保留转义，交给 ResolveHTMLAssetPath 解码一次并检查目录边界。
	relPath, ok := strings.CutPrefix(req.URL.EscapedPath(), "/")
	if !ok {
		http.NotFound(w, req)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	switch s.kind {
	case previewKindPDF:
		if relPath != "" && req.URL.Path != "/"+s.fileName {
			http.NotFound(w, req)
			return
		}
		h.Set("Content-Type", "application/pdf")
		h.Set("Content-Disposition", "inline")
	case previewKindSVG:
		if relPath != "" {
			http.NotFound(w, req)
			return
		}
		h.Set("Content-Type", "image/svg+xml; charset=utf-8")
		h.Set("Content-Security-Policy", strictSVGCSP)
	case previewKindHTML:
		if relPath != "" {
			s.serveHTMLAsset(w, req, relPath)
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", s.htmlCSP())
	default:
		http.NotFound(w, req)
		return
	}
	_, _ = w.Write(s.data)
}

func (s *previewSession) htmlCSP() string {
	if s.allowExternal.Load() {
		return relaxedHTMLCSP
	}
	return strictHTMLCSP
}

func (s *previewSession) serveHTMLAsset(w http.ResponseWriter, req *http.Request, relPath string) {
	target, ok := sessionproto.ResolveHTMLAssetPath(s.remotePath, relPath)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	var data []byte
	var err error
	if normalizeRemotePath(target) == normalizeRemotePath(s.remotePath) {
		data = s.data
	} else {
		data, err = s.readAsset(req.Context(), target)
	}
	if err != nil {
		if code, ok := hostlink.ReplyCode(err); ok {
			switch code {
			case coreapi.FileMissing:
				http.NotFound(w, req)
				return
			case coreapi.FileDenied:
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		if errors.Is(err, io.EOF) || errors.Is(err, hostlink.ErrTooLarge) {
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "bad gateway", http.StatusBadGateway)
		return
	}

	mime := sessionproto.MimeByExt(target)
	h := w.Header()
	h.Set("Content-Type", mime)
	if strings.HasPrefix(mime, "image/svg") {
		h.Set("Content-Security-Policy", strictSVGCSP)
	} else {
		h.Set("Content-Security-Policy", s.htmlCSP())
	}
	_, _ = w.Write(data)
}

func (s *previewSession) readAsset(reqCtx context.Context, assetPath string) ([]byte, error) {
	s.assetMu.Lock()
	if cached, ok := s.assets[assetPath]; ok {
		s.assetMu.Unlock()
		return cached, nil
	}
	if s.fetch == nil || s.ctx.Err() != nil {
		s.assetMu.Unlock()
		return nil, errors.New("preview unavailable")
	}
	read := s.pending[assetPath]
	if read == nil {
		read = &assetRead{done: make(chan struct{})}
		s.pending[assetPath] = read
		go s.fetchAsset(assetPath, read)
	}
	s.assetMu.Unlock()
	select {
	case <-reqCtx.Done():
		return nil, reqCtx.Err()
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	case <-read.done:
		return read.data, read.err
	}
}

func (s *previewSession) fetchAsset(assetPath string, read *assetRead) {
	ctx, cancel := context.WithTimeout(s.ctx, previewAssetTimeout)
	defer cancel()
	data, err := s.fetch(ctx, assetPath, hub.MaxPreviewFileBytes)
	s.assetMu.Lock()
	defer s.assetMu.Unlock()
	delete(s.pending, assetPath)
	if err == nil && s.assets != nil && s.assetBytes+int64(len(data)) <= previewMaxAssetCache {
		s.assets[assetPath] = data
		s.assetBytes += int64(len(data))
	}
	read.data, read.err = data, err
	close(read.done)
}

func normalizeRemotePath(p string) string {
	return path.Clean(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
}
