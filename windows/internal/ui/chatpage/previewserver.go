package chatpage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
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
	previewTokenNumBytes = 16
)

type previewByteReader func(ctx context.Context, path string, limit int64) ([]byte, error)

// previewServer 是本地环回只读预览服务器：仅监听 127.0.0.1:0、校验 Host 与高熵随机 token，
// 仅接受 GET 请求，按预览会话的策略提供 HTML（含相对子资源与 CSP 隔离）、PDF（inline）与复杂 SVG。
type previewServer struct {
	mu     sync.Mutex
	addr   string
	srv    *http.Server
	routes map[string]*previewRoute
}

type previewRoute struct {
	token      string
	kind       previewKind
	remotePath string
	fileName   string
	data       []byte
	fetch      previewByteReader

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

type previewSession struct {
	server *previewServer
	route  *previewRoute
	url    string
	origin string
}

func newPreviewServer() *previewServer {
	return &previewServer{routes: map[string]*previewRoute{}}
}

func (s *previewServer) register(kind previewKind, remotePath, fileName string, data []byte, fetch previewByteReader) (*previewSession, error) {
	if s == nil {
		return nil, errors.New("preview server is nil")
	}
	tok, err := randomPreviewToken()
	if err != nil {
		return nil, err
	}
	if fileName == "" && remotePath != "" {
		fileName = path.Base(strings.ReplaceAll(remotePath, "\\", "/"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	route := &previewRoute{
		token:      tok,
		kind:       kind,
		remotePath: remotePath,
		fileName:   fileName,
		data:       data,
		fetch:      fetch,
		ctx:        ctx,
		cancel:     cancel,
		assets:     map[string][]byte{},
		pending:    map[string]*assetRead{},
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureListeningLocked(); err != nil {
		cancel()
		return nil, err
	}
	if s.routes == nil {
		s.routes = map[string]*previewRoute{}
	}
	s.routes[tok] = route

	origin := "http://" + s.addr
	rootURL := origin + "/p/" + tok + "/"
	if kind == previewKindPDF && fileName != "" {
		rootURL += url.PathEscape(fileName)
	}
	return &previewSession{
		server: s,
		route:  route,
		url:    rootURL,
		origin: origin,
	}, nil
}

func (s *previewServer) ensureListeningLocked() error {
	if s.srv != nil && s.addr != "" {
		return nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := ln.Addr().String()
	srv := &http.Server{
		Addr:              addr,
		Handler:           http.HandlerFunc(s.serveHTTP),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.addr = addr
	s.srv = srv
	go func(server *http.Server, listener net.Listener) {
		_ = server.Serve(listener)
	}(srv, ln)
	return nil
}

func (s *previewServer) unregister(token string) {
	if s == nil || token == "" {
		return
	}
	var route *previewRoute
	var srv *http.Server
	s.mu.Lock()
	if s.routes != nil {
		route = s.routes[token]
		delete(s.routes, token)
		if len(s.routes) == 0 && s.srv != nil {
			srv = s.srv
			s.srv = nil
			s.addr = ""
		}
	}
	s.mu.Unlock()

	if route != nil {
		route.close()
	}
	if srv != nil {
		_ = srv.Close()
	}
}

// Close 立即停止预览服务器并销毁全部活动会话与缓存（如窗口关闭或测试清理）。
func (s *previewServer) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	routes := s.routes
	s.routes = map[string]*previewRoute{}
	srv := s.srv
	s.srv = nil
	s.addr = ""
	s.mu.Unlock()

	for _, r := range routes {
		r.close()
	}
	if srv != nil {
		_ = srv.Close()
	}
}

func (ps *previewSession) SetAllowExternal(allow bool) {
	if ps == nil || ps.route == nil {
		return
	}
	ps.route.allowExternal.Store(allow)
}

func (ps *previewSession) AllowExternal() bool {
	if ps == nil || ps.route == nil {
		return false
	}
	return ps.route.allowExternal.Load()
}

// SameSessionURL 判断目标 URL 是否仍属于本预览会话的 origin 与 token 前缀（用于拦截外部跳转）。
func (ps *previewSession) SameSessionURL(raw string) bool {
	if ps == nil || ps.route == nil {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	if "http://"+u.Host != ps.origin {
		return false
	}
	prefix := "/p/" + ps.route.token + "/"
	return strings.HasPrefix(u.EscapedPath(), prefix) || strings.HasPrefix(u.Path, prefix)
}

func (ps *previewSession) Close() {
	if ps == nil || ps.server == nil || ps.route == nil {
		return
	}
	ps.server.unregister(ps.route.token)
}

func (r *previewRoute) close() {
	if r == nil {
		return
	}
	if r.cancel != nil {
		r.cancel()
	}
	r.assetMu.Lock()
	r.assets = nil
	r.assetBytes = 0
	r.assetMu.Unlock()
}

func (s *previewServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	expectedHost := s.addr
	routes := s.routes
	s.mu.Unlock()

	if expectedHost == "" || r.Host != expectedHost {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	rawPath := rawRequestPath(r)
	const prefix = "/p/"
	if !strings.HasPrefix(rawPath, prefix) {
		http.NotFound(w, r)
		return
	}
	rest := rawPath[len(prefix):]
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		http.NotFound(w, r)
		return
	}
	token := rest[:slash]
	relPath := rest[slash+1:]

	s.mu.Lock()
	route := routes[token]
	s.mu.Unlock()
	if route == nil {
		http.NotFound(w, r)
		return
	}

	route.serve(w, r, relPath)
}

func rawRequestPath(r *http.Request) string {
	raw := r.RequestURI
	if raw == "" && r.URL != nil {
		raw = r.URL.EscapedPath()
		if raw == "" {
			raw = r.URL.Path
		}
	}
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	return raw
}

func (r *previewRoute) serve(w http.ResponseWriter, req *http.Request, relPath string) {
	switch r.kind {
	case previewKindPDF:
		if relPath != "" && relPath != r.fileName && relPath != url.PathEscape(r.fileName) {
			if unesc, err := url.PathUnescape(relPath); err != nil || unesc != r.fileName {
				http.NotFound(w, req)
				return
			}
		}
		h := w.Header()
		h.Set("Content-Type", "application/pdf")
		h.Set("Content-Disposition", "inline")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(r.data)

	case previewKindSVG:
		if relPath != "" {
			http.NotFound(w, req)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "image/svg+xml; charset=utf-8")
		h.Set("Content-Security-Policy", strictSVGCSP)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(r.data)

	case previewKindHTML:
		if relPath == "" {
			h := w.Header()
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Set("Content-Security-Policy", r.htmlCSP())
			h.Set("Cache-Control", "no-store")
			h.Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(r.data)
			return
		}
		r.serveHTMLAsset(w, req, relPath)

	default:
		http.NotFound(w, req)
	}
}

func (r *previewRoute) htmlCSP() string {
	if r.allowExternal.Load() {
		return relaxedHTMLCSP
	}
	return strictHTMLCSP
}

func (r *previewRoute) serveHTMLAsset(w http.ResponseWriter, req *http.Request, relPath string) {
	target, ok := sessionproto.ResolveHTMLAssetPath(r.remotePath, relPath)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	var data []byte
	var err error
	if normalizeRemotePath(target) == normalizeRemotePath(r.remotePath) {
		data = r.data
	} else {
		data, err = r.readAsset(req.Context(), target)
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
	if mime == "" {
		mime = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(mime, "image/svg") {
		h.Set("Content-Security-Policy", strictSVGCSP)
	} else {
		h.Set("Content-Security-Policy", r.htmlCSP())
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (r *previewRoute) readAsset(reqCtx context.Context, assetPath string) ([]byte, error) {
	r.assetMu.Lock()
	if cached, ok := r.assets[assetPath]; ok {
		r.assetMu.Unlock()
		return cached, nil
	}
	if r.fetch == nil || r.ctx.Err() != nil {
		r.assetMu.Unlock()
		return nil, errors.New("preview unavailable")
	}
	read := r.pending[assetPath]
	if read == nil {
		read = &assetRead{done: make(chan struct{})}
		r.pending[assetPath] = read
		go r.fetchAsset(assetPath, read)
	}
	r.assetMu.Unlock()
	select {
	case <-reqCtx.Done():
		return nil, reqCtx.Err()
	case <-r.ctx.Done():
		return nil, r.ctx.Err()
	case <-read.done:
		return read.data, read.err
	}
}

func (r *previewRoute) fetchAsset(assetPath string, read *assetRead) {
	ctx, cancel := context.WithTimeout(r.ctx, previewAssetTimeout)
	defer cancel()
	data, err := r.fetch(ctx, assetPath, hub.MaxPreviewFileBytes)
	r.assetMu.Lock()
	defer r.assetMu.Unlock()
	delete(r.pending, assetPath)
	if err == nil && r.assets != nil && r.assetBytes+int64(len(data)) <= previewMaxAssetCache {
		r.assets[assetPath] = data
		r.assetBytes += int64(len(data))
	}
	read.data, read.err = data, err
	close(read.done)
}

func normalizeRemotePath(p string) string {
	return path.Clean(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
}

func randomPreviewToken() (string, error) {
	buf := make([]byte, previewTokenNumBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
