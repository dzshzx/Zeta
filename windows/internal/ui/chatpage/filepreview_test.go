package chatpage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/protocol"
	"github.com/egoist/mygo/ui"
)

type fakePreviewWebView struct {
	mu        sync.Mutex
	opts      mygo.WebViewOptions
	page      mygo.Page
	loaded    string
	loadErr   error
	reloaded  int
	destroyed int
	evals     []string
	evalErr   error
	evalCh    chan string

	willNav    func(*mygo.NavigateEvent)
	winOpen    func(mygo.WindowOpenRequest) *mygo.WindowOptions
	finishLoad func()
	failLoad   func(*mygo.LoadError)
}

func (f *fakePreviewWebView) callerPage() *mygo.Page { return &f.page }

func (f *fakePreviewWebView) LoadURL(rawURL string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.opts.URL != "" || f.willNav == nil || f.winOpen == nil || !protocol.IsHandled(previewScheme) {
		return errors.New("首次导航前必须注册协议和导航拦截")
	}
	if v, ok := previewPages.Load(&f.page); !ok || v.(*previewSession).url != rawURL {
		return errors.New("首次导航前必须绑定页面")
	}
	f.loaded = rawURL
	return f.loadErr
}

func (f *fakePreviewWebView) Native() ui.NativeWebView { return nil }

func (f *fakePreviewWebView) ReloadIgnoringCache() {
	f.mu.Lock()
	f.reloaded++
	f.mu.Unlock()
}

func (f *fakePreviewWebView) EvalContext(_ context.Context, code string) (any, error) {
	f.mu.Lock()
	f.evals = append(f.evals, code)
	err := f.evalErr
	ch := f.evalCh
	f.mu.Unlock()
	if ch != nil {
		select {
		case ch <- code:
		default:
		}
	}
	return nil, err
}

func (f *fakePreviewWebView) evalCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.evals)
}

func (f *fakePreviewWebView) triggerFinishLoad() {
	f.mu.Lock()
	fn := f.finishLoad
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (f *fakePreviewWebView) OnWillNavigate(fn func(e *mygo.NavigateEvent)) func() {
	f.mu.Lock()
	f.willNav = fn
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.willNav = nil
		f.mu.Unlock()
	}
}

func (f *fakePreviewWebView) SetWindowOpenHandler(fn func(req mygo.WindowOpenRequest) *mygo.WindowOptions) {
	f.mu.Lock()
	f.winOpen = fn
	f.mu.Unlock()
}

func (f *fakePreviewWebView) OnDidFinishLoad(fn func()) func() {
	f.mu.Lock()
	f.finishLoad = fn
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.finishLoad = nil
		f.mu.Unlock()
	}
}

func (f *fakePreviewWebView) OnDidFailLoad(fn func(err *mygo.LoadError)) func() {
	f.mu.Lock()
	f.failLoad = fn
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.failLoad = nil
		f.mu.Unlock()
	}
}

func (f *fakePreviewWebView) Destroy() {
	f.mu.Lock()
	f.destroyed++
	f.mu.Unlock()
}

func (f *fakePreviewWebView) snapshot() (reloaded, destroyed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reloaded, f.destroyed
}

func (f *fakePreviewWebView) triggerNavigate(rawURL string, user bool) *mygo.NavigateEvent {
	f.mu.Lock()
	fn := f.willNav
	f.mu.Unlock()
	ev := &mygo.NavigateEvent{URL: rawURL, UserInitiated: user}
	if fn != nil {
		fn(ev)
	}
	return ev
}

func (f *fakePreviewWebView) triggerWindowOpen(rawURL string, user bool) *mygo.WindowOptions {
	f.mu.Lock()
	fn := f.winOpen
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(mygo.WindowOpenRequest{URL: rawURL, UserInitiated: user})
}

func testPreview(t *testing.T, doc previewDocument) *previewSession {
	t.Helper()
	a := &Page{newWebView: func(opts mygo.WebViewOptions) (previewWebView, error) { return &fakePreviewWebView{opts: opts}, nil }}
	sess, err := a.startPreview(doc, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sess.Destroy)
	return sess
}

func requestPreview(t *testing.T, page *mygo.Page, method, rawURL string) *httptest.ResponseRecorder {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	servePreview(page, rec, req)
	return rec
}

func getPreview(t *testing.T, s *previewSession, rel string) (int, http.Header, string) {
	t.Helper()
	rec := requestPreview(t, s.callerPage(), http.MethodGet, s.url+rel)
	return rec.Code, rec.Header(), rec.Body.String()
}

func TestPreviewPageIsolation(t *testing.T) {
	doc := previewDocument{kind: previewKindHTML, remotePath: "/work/index.html", data: []byte("page")}
	first, second := testPreview(t, doc), testPreview(t, doc)
	if first.host == second.host || !strings.HasPrefix(first.url, "zeta-preview://") || first.host != strings.ToLower(first.host) {
		t.Fatal("每个预览都要有独立的虚拟主机", first.url, second.url)
	}
	for _, method := range []string{http.MethodPost, http.MethodHead} {
		resp := requestPreview(t, first.callerPage(), method, first.url)
		if resp.Code != http.StatusMethodNotAllowed || resp.Header().Get("Allow") != http.MethodGet {
			t.Fatalf("%s = %d", method, resp.Code)
		}
	}
	for _, page := range []*mygo.Page{nil, {}, second.callerPage()} {
		if resp := requestPreview(t, page, http.MethodGet, first.url); resp.Code != http.StatusForbidden {
			t.Fatalf("错误来源读取预览，状态码 %d", resp.Code)
		}
	}
	for _, raw := range []string{second.url, "https://" + first.host + "/", previewScheme + "://user@" + first.host + "/", previewScheme + "://" + first.host + ":80/", previewScheme + "://" + first.host + ".invalid/"} {
		if first.sameSessionURL(raw) || requestPreview(t, first.callerPage(), http.MethodGet, raw).Code != http.StatusForbidden {
			t.Fatalf("不应接受其他源 %q", raw)
		}
	}
	req, err := http.NewRequest(http.MethodGet, first.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = second.host
	rec := httptest.NewRecorder()
	servePreview(first.callerPage(), rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatal("伪造 Host 未被拒绝")
	}
	first.Destroy()
	if code, _, _ := getPreview(t, first, ""); code != http.StatusForbidden {
		t.Fatalf("关闭后状态码 %d", code)
	}
	if code, _, body := getPreview(t, second, ""); code != http.StatusOK || body != "page" {
		t.Fatal("关闭预览不应影响另一个页面")
	}
}

func TestPreviewCancelsFailedNavigation(t *testing.T) {
	failed := errors.New("加载失败")
	wv := &fakePreviewWebView{loadErr: failed}
	a := &Page{newWebView: func(opts mygo.WebViewOptions) (previewWebView, error) {
		wv.opts = opts
		return wv, nil
	}}
	sess, err := a.startPreview(previewDocument{kind: previewKindHTML, data: []byte("page")}, false, nil)
	if sess != nil || !errors.Is(err, failed) {
		t.Fatalf("首次导航失败后返回 %v, %v", sess, err)
	}
	if _, destroyed := wv.snapshot(); destroyed != 1 || wv.loaded == "" {
		t.Fatal("首次加载失败后应销毁 WebView")
	}
	if resp := requestPreview(t, wv.callerPage(), http.MethodGet, wv.loaded); resp.Code != http.StatusForbidden {
		t.Fatal("加载失败后未撤销预览权限")
	}
}

func TestPreviewHTMLAssetsAndCSP(t *testing.T) {
	htmlBody := []byte(`<!doctype html><html><head><link rel="stylesheet" href="style.css"></head><body><img src="sub/logo.png"></body></html>`)
	var assetReads []string
	var assetMu sync.Mutex
	assets := map[string][]byte{
		"/work/out/图 标.svg":      []byte("<svg/>"),
		"/work/out/frame.xhtml":  []byte("<html/>"),
		"/work/out/style.css":    []byte("body { color: #111; }"),
		"/work/out/sub/logo.png": []byte("\x89PNG\r\n\x1a\npngdata"),
	}
	fetch := func(_ context.Context, p string, _ int64) ([]byte, error) {
		assetMu.Lock()
		assetReads = append(assetReads, p)
		assetMu.Unlock()
		if b, ok := assets[p]; ok {
			return b, nil
		}
		return nil, errors.New("missing")
	}
	sess := testPreview(t, previewDocument{kind: previewKindHTML, remotePath: "/work/out/report.html", data: htmlBody, fetch: fetch})
	code, hdr, body := getPreview(t, sess, "")
	if code != http.StatusOK || body != string(htmlBody) {
		t.Fatalf("HTML 根文档响应异常：code=%d body=%q", code, body)
	}
	if ct := hdr.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	csp := hdr.Get("Content-Security-Policy")
	if !strings.Contains(csp, "'self'") || !strings.Contains(csp, "data:") || !strings.Contains(csp, "blob:") {
		t.Fatalf("严格 CSP 缺少允许策略：%q", csp)
	}
	if strings.Contains(csp, " http:") || strings.Contains(csp, " https: ") {
		t.Fatalf("默认严格 CSP 不得放行通配 http:/https:：%q", csp)
	}
	for _, host := range []string{"https://cdn.jsdelivr.net", "https://cdnjs.cloudflare.com", "https://unpkg.com", "https://www.gstatic.com", "https://fonts.googleapis.com", "https://fonts.gstatic.com"} {
		if !strings.Contains(csp, host) {
			t.Fatalf("默认严格 CSP 应放行白名单 CDN %s：%q", host, csp)
		}
	}
	if !strings.Contains(csp, "connect-src 'self' data: blob:;") {
		t.Fatalf("默认严格 CSP 的 connect-src 不得放行外网：%q", csp)
	}
	if hdr.Get("Cache-Control") != "no-store" || hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("预览页缺少保护响应头", hdr)
	}
	if code, _, same := getPreview(t, sess, "report.html?copy=1"); code != http.StatusOK || same != string(htmlBody) {
		t.Fatal("按原始文件名访问时应复用根文档")
	}

	// 允许读取同目录及子目录相对静态资源并缓存。
	code, hdr, cssBody := getPreview(t, sess, "style.css?v=1")
	if code != http.StatusOK || cssBody != "body { color: #111; }" || hdr.Get("Content-Type") != "text/css; charset=utf-8" {
		t.Fatalf("相对 CSS 资源响应异常：code=%d ct=%q body=%q", code, hdr.Get("Content-Type"), cssBody)
	}
	code, hdr, pngBody := getPreview(t, sess, "sub/logo.png?width=24")
	if code != http.StatusOK || pngBody != string(assets["/work/out/sub/logo.png"]) || hdr.Get("Content-Type") != "image/png" {
		t.Fatalf("子目录图片资源响应异常：code=%d ct=%q", code, hdr.Get("Content-Type"))
	}
	// 第二次读同一 CSS 应直接命中会话缓存。
	_, _, _ = getPreview(t, sess, "style.css")
	assetMu.Lock()
	readCount := len(assetReads)
	assetMu.Unlock()
	if readCount != 2 {
		t.Fatalf("命中缓存后总共应只拉取 2 次资源，实际 %d (%v)", readCount, assetReads)
	}

	// 严禁路径穿越（../、%2e%2e、双斜杠绝对路径等），绝不能调用远端读取。
	for _, bad := range []string{
		"../secret.txt",
		"%2e%2e/secret.txt",
		"sub/../../etc/passwd",
		"/etc/passwd",
		"%2Fetc/passwd",
		"sub%5Cfile.js",
		"bad%00path",
	} {
		if code, _, _ := getPreview(t, sess, bad); code != http.StatusForbidden {
			t.Fatalf("路径穿越 %q 应返回 403，实际 %d", bad, code)
		}
	}
	assetMu.Lock()
	readCountAfter := len(assetReads)
	assetMu.Unlock()
	if readCountAfter != readCount {
		t.Fatalf("路径穿越被拦截后不应触发文件读取：%v", assetReads)
	}

	_, hdr, _ = getPreview(t, sess, "frame.xhtml")
	if hdr.Get("Content-Security-Policy") != strictHTMLCSP {
		t.Fatal("子文档未继承内容安全策略")
	}

	// 开启外部资源开关后放宽 CSP 允许 http:/https:，关闭后恢复严格 CSP。
	sess.setAllowExternal(true)
	code, hdr, _ = getPreview(t, sess, "")
	if code != http.StatusOK || !strings.Contains(hdr.Get("Content-Security-Policy"), "http:") || !strings.Contains(hdr.Get("Content-Security-Policy"), "https:") {
		t.Fatalf("放宽 CSP 后应包含 http:/https:：%q", hdr.Get("Content-Security-Policy"))
	}
	code, hdr, icon := getPreview(t, sess, "%E5%9B%BE%20%E6%A0%87.svg?size=2")
	if code != http.StatusOK || icon != "<svg/>" || hdr.Get("Content-Security-Policy") != strictSVGCSP {
		t.Fatal("放宽 HTML 策略不能让 SVG 执行脚本", code, hdr)
	}
	sess.setAllowExternal(false)
	_, hdr, _ = getPreview(t, sess, "")
	if hdr.Get("Content-Security-Policy") != strictHTMLCSP {
		t.Fatalf("关掉开关后应恢复默认严格 CSP：%q", hdr.Get("Content-Security-Policy"))
	}
}

func TestPreviewAssetTransferErrors(t *testing.T) {
	fetch := func(_ context.Context, path string, limit int64) ([]byte, error) {
		if limit != hub.MaxPreviewFileBytes {
			t.Errorf("资源大小上限 %d", limit)
		}
		if path == "/site/large.png" {
			return nil, hostlink.ErrTooLarge
		}
		return nil, io.EOF
	}
	sess := testPreview(t, previewDocument{kind: previewKindHTML, remotePath: "/site/index.html", fetch: fetch})
	if code, _, _ := getPreview(t, sess, "large.png"); code != http.StatusRequestEntityTooLarge {
		t.Fatal(code)
	}
	if code, _, _ := getPreview(t, sess, "interrupted.png"); code != http.StatusBadGateway {
		t.Fatal(code)
	}
}

func TestPreviewPDFAndSVG(t *testing.T) {
	pdfBytes := []byte("%PDF-1.7\nsample pdf payload\n%%EOF")
	pdfSess := testPreview(t, previewDocument{kind: previewKindPDF, remotePath: "/work/doc/报告 1.pdf", data: pdfBytes})
	if !strings.HasSuffix(pdfSess.url, "/%E6%8A%A5%E5%91%8A%201.pdf") {
		t.Fatal(pdfSess.url)
	}
	code, hdr, body := getPreview(t, pdfSess, "")
	if code != http.StatusOK || body != string(pdfBytes) {
		t.Fatalf("PDF 响应异常：code=%d body=%q", code, body)
	}
	if hdr.Get("Content-Type") != "application/pdf" || hdr.Get("Content-Disposition") != "inline" {
		t.Fatalf("PDF 响应头异常：ct=%q cd=%q", hdr.Get("Content-Type"), hdr.Get("Content-Disposition"))
	}
	if csp := hdr.Get("Content-Security-Policy"); strings.Contains(csp, "object-src 'none'") {
		t.Fatalf("PDF 响应不得注入禁用内建查看器的 object-src 'none'：%q", csp)
	}

	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><filter id="f"/></svg>`)
	svgSess := testPreview(t, previewDocument{kind: previewKindSVG, data: svgBytes})
	code, hdr, body = getPreview(t, svgSess, "")
	if code != http.StatusOK || body != string(svgBytes) {
		t.Fatalf("SVG 响应异常：code=%d", code)
	}
	if ct := hdr.Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("SVG Content-Type = %q", ct)
	}
	if csp := hdr.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'none'") {
		t.Fatalf("SVG 必须注入禁脚本 CSP：%q", csp)
	}
}

func TestPreviewAssetSharedRead(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	fetch := func(ctx context.Context, _ string, _ int64) ([]byte, error) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return []byte("body"), nil
		}
	}
	sess := testPreview(t, previewDocument{kind: previewKindHTML, remotePath: "/dir/index.html", data: []byte("page"), fetch: fetch})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := sess.readAsset(ctx, "/dir/a.css")
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(release)
	data, err := sess.readAsset(t.Context(), "/dir/a.css")
	if err != nil || string(data) != "body" || len(started) != 0 {
		t.Fatalf("未复用下载 %q %v", data, err)
	}
	sess.Destroy()
	if string(sess.data) != "page" {
		t.Fatal("关闭时不能修改处理中请求的正文")
	}
}

func TestPreviewDestroyCancelsAssetRead(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	fetch := func(ctx context.Context, _ string, _ int64) ([]byte, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}
	sess := testPreview(t, previewDocument{kind: previewKindHTML, remotePath: "/work/index.html", fetch: fetch})
	result := make(chan error, 1)
	go func() { _, err := sess.readAsset(t.Context(), "/work/main.js"); result <- err }()
	<-started
	sess.Destroy()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("关闭预览后仍在后台读取文件")
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestPreviewFileIdentity(t *testing.T) {
	if previewContentKey("a", []byte("1")) == previewContentKey("a", []byte("2")) {
		t.Fatal("等长改写应使用不同缓存")
	}
	if got := previewOpenName("report.bin", previewKindPDF); got != "report.bin.pdf" {
		t.Fatal(got)
	}
	if got := previewOpenName("report.HTM", previewKindHTML); got != "report.HTM" {
		t.Fatal(got)
	}
}

func TestFileLinkRoutingAndDownloadConfirmation(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)

	pngBytes := picture(40, 30, color.NRGBA{R: 40, G: 120, B: 220, A: 255}, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	simpleSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="80" height="60" viewBox="0 0 80 60"><rect width="80" height="60" fill="#2563eb"/></svg>`)
	complexSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="80" height="60"><defs><filter id="b"><feGaussianBlur stdDeviation="2"/></filter></defs><rect width="80" height="60" filter="url(#b)"/></svg>`)
	zipBytes := bytes.Repeat([]byte("ZIPDATA!"), 128) // 1024 B
	mdContent := "# 远端文档\n\n点击 [notes](file:///home/box/notes.txt) 继续。\n"
	txtContent := "line1: ok\nline2: done\n"

	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/pic.png":     pngBytes,
		"/home/box/notes.txt":   []byte{0xc4, 0xe3, 0xba, 0xc3},
		"/home/box/chart.svg":   simpleSVG,
		"/home/box/complex.svg": complexSVG,
		"/home/box/archive.zip": zipBytes,
	}

	stats := map[string]coreapi.FileStat{
		"/home/box/src":         {Path: "/home/box/src", Name: "src", Dir: true},
		"/home/box/pic.png":     {Path: "/home/box/pic.png", Name: "pic.png", Size: int64(len(pngBytes)), Kind: coreapi.ArtifactImage, Mime: "image/png"},
		"/home/box/chart.svg":   {Path: "/home/box/chart.svg", Name: "chart.svg", Size: int64(len(simpleSVG)), Kind: coreapi.ArtifactSVG, Mime: "image/svg+xml"},
		"/home/box/complex.svg": {Path: "/home/box/complex.svg", Name: "complex.svg", Size: int64(len(complexSVG)), Kind: coreapi.ArtifactSVG, Mime: "image/svg+xml"},
		"/home/box/readme.md":   {Path: "/home/box/readme.md", Name: "readme.md", Size: int64(len(mdContent)), Kind: coreapi.ArtifactMarkdown},
		"/home/box/notes.txt":   {Path: "/home/box/notes.txt", Name: "notes.txt", Size: int64(len(txtContent)), Kind: coreapi.ArtifactText},
		"/home/box/big.html":    {Path: "/home/box/big.html", Name: "big.html", Size: hub.MaxPreviewFileBytes + 1024, Kind: coreapi.ArtifactHTML},
		"/home/box/big.pdf":     {Path: "/home/box/big.pdf", Name: "big.pdf", Size: hub.MaxPreviewFileBytes + 2048, Kind: coreapi.ArtifactPDF},
		"/home/box/archive.zip": {Path: "/home/box/archive.zip", Name: "archive.zip", Size: int64(len(zipBytes)), Kind: coreapi.ArtifactBinary},
	}
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		p := c.Str("path")
		switch p {
		case "/home/box/missing.txt":
			return nil, hubtest.Refuse("文件不存在", coreapi.FileMissing)
		case "/home/box/secret.txt":
			return nil, hubtest.Refuse("没有权限", coreapi.FileDenied)
		}
		st, ok := stats[p]
		if !ok {
			return nil, hubtest.Refuse("文件不存在", coreapi.FileMissing)
		}
		return hubtest.JSON(st)
	})
	f.devices.Handle("files.read", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		switch c.Str("path") {
		case "/home/box/readme.md":
			return hubtest.JSON(coreapi.FilePreview{Size: int64(len(mdContent)), Text: mdContent})
		case "/home/box/notes.txt":
			return hubtest.JSON(coreapi.FilePreview{Size: int64(len(txtContent)), Text: txtContent})
		}
		return nil, hubtest.Refuse("文件不存在", coreapi.FileMissing)
	})

	var mu sync.Mutex
	var webViews []*fakePreviewWebView
	f.app.newWebView = func(opts mygo.WebViewOptions) (previewWebView, error) {
		wv := &fakePreviewWebView{opts: opts}
		mu.Lock()
		webViews = append(webViews, wv)
		mu.Unlock()
		return wv, nil
	}

	f.pushItems(`[{"kind":"answer","id":"a-links","text":"` +
		`[src](file:///home/box/src) ` +
		`[pic.png](file:///home/box/pic.png) ` +
		`[chart.svg](file:///home/box/chart.svg) ` +
		`[complex.svg](file:///home/box/complex.svg) ` +
		`[readme.md](file:///home/box/readme.md) ` +
		`[big.html](file:///home/box/big.html) ` +
		`[big.pdf](file:///home/box/big.pdf) ` +
		`[archive.zip](file:///home/box/archive.zip) ` +
		`[missing.txt](file:///home/box/missing.txt) ` +
		`[secret.txt](file:///home/box/secret.txt)"}]`)
	f.tt.Advance(2 * time.Second)
	f.tt.Frame()

	// 1. 右键 file:// 链接继续保留「复制路径」。
	f.tt.SetClipboard("")
	info, ok := f.tt.AccessByRole(ui.RoleLink, "archive.zip")
	if !ok {
		t.Fatal("找不到 archive.zip 链接")
	}
	f.tt.RightClickAt(info.Bounds.Center())
	if !slices.Contains(uitest.MenuItems(f.tt), "复制路径") {
		t.Fatalf("链接右键菜单缺少复制路径：%v", uitest.MenuItems(f.tt))
	}
	if err := uitest.ChooseMenuItem(f.tt, "复制路径"); err != nil {
		t.Fatal(err)
	}
	if got := f.tt.Clipboard(); got != "/home/box/archive.zip" {
		t.Fatalf("右键复制路径 = %q", got)
	}

	// 2. 目录链接直接打开主机文件树，保留剪贴板内容。
	f.devices.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return hubtest.JSON(coreapi.Listing{Path: c.Str("path"), Entries: []coreapi.DirEntry{{Name: "inside.txt", Kind: "file"}}})
	})
	f.tt.SetClipboard("keep")
	clickLink(t, f.tt, "src")
	waitFor(t, f, func() bool { return f.shows("inside.txt") })
	if got := f.tt.Clipboard(); got != "keep" {
		t.Fatalf("打开目录意外覆盖剪贴板：%q", got)
	}
	f.tt.Key(ui.Cmd, ui.KeyW)
	f.tt.Frame()

	// 3. 图片与简单 SVG：打开 Viewer。
	clickLink(t, f.tt, "pic.png")
	waitFor(t, f, func() bool { return f.app.viewer != nil })
	f.tt.Key(0, ui.KeyEscape)
	waitFor(t, f, func() bool { return f.app.viewer == nil })

	clickLink(t, f.tt, "chart.svg")
	waitFor(t, f, func() bool { return f.app.viewer != nil })
	f.tt.Key(0, ui.KeyEscape)
	waitFor(t, f, func() bool { return f.app.viewer == nil })

	// 4. 复杂 SVG：在 Viewer 内挂载沙盒 WebView，关闭后立即销毁。
	clickLink(t, f.tt, "complex.svg")
	waitFor(t, f, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(webViews) == 1
	})
	f.tt.Key(0, ui.KeyEscape)
	waitFor(t, f, func() bool { return f.app.viewer == nil })
	if _, destroyed := webViews[0].snapshot(); destroyed != 1 {
		t.Fatalf("关闭复杂 SVG 看大图后 WebView 应销毁，destroyed=%d", destroyed)
	}

	// 5. Markdown 文档通过 FileClient.ReadText 加载，内嵌 file:// 链接继续路由到纯文本预览页，且支持保存到本地。
	clickLink(t, f.tt, "readme.md")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "远端文档") })
	clickLink(t, f.tt, "notes")
	waitFor(t, f, func() bool {
		doc := f.app.pane.ws.current().top().doc
		return doc != nil && doc.code.state != nil && doc.code.state.Buffer.String() == txtContent
	})

	docDir := t.TempDir()
	testSystem(f.app).PickSave = func(title, name string, filters []mygo.FileFilter) (string, error) {
		return filepath.Join(docDir, name), nil
	}
	f.click(t, locales.PreviewSaveToLocal())
	dest := filepath.Join(docDir, "notes.txt")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), locales.PreviewSaved(dest)) })
	if data, err := os.ReadFile(dest); err != nil || !bytes.Equal(data, f.devices.DownloadFiles["/home/box/notes.txt"]) {
		t.Fatalf("文档未保留原始字节：%x %v", data, err)
	}
	f.tt.Advance(10 * time.Second) // 清掉之前的 toast，避免和后续下载完成 toast 叠在一起
	f.tt.Frame()
	f.click(t, "返回") // 返回 readme.md
	f.click(t, "返回") // 返回聊天流

	// 6. 超过 30 MiB 的 HTML / PDF 弹出超限下载确认框，不直接拉取全文。
	for _, big := range []string{"big.html", "big.pdf"} {
		clickLink(t, f.tt, big)
		waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), locales.PreviewDownloadTooLargeTitle()) })
		f.see(t, big)
		f.click(t, locales.CommonCancel())
		f.tt.Frame()
	}

	// 7. 二进制交付物弹窗确认 -> 另存为流式下载 -> 完成 toast 含「在文件夹中显示」。
	localDest := filepath.Join(t.TempDir(), "downloaded-archive.zip")
	testSystem(f.app).PickSave = func(title, name string, filters []mygo.FileFilter) (string, error) {
		if name != "archive.zip" {
			t.Errorf("默认保存名 = %q, want archive.zip", name)
		}
		return localDest, nil
	}
	clickLink(t, f.tt, "archive.zip")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), locales.PreviewDownloadTitle()) })
	f.see(t, "/home/box/archive.zip", "1.02 KB")
	f.click(t, locales.PreviewSaveAs())
	waitFor(t, f, func() bool {
		return slices.Contains(f.tt.Texts(), locales.PreviewDownloaded(localDest))
	})
	gotFile, err := os.ReadFile(localDest)
	if err != nil || !bytes.Equal(gotFile, zipBytes) {
		t.Fatalf("流式下载写入内容不匹配：err=%v len=%d", err, len(gotFile))
	}
	f.click(t, locales.ChatShowInFolder())
	_, revealed := testSystem(f.app).Got()
	if !slices.Equal(revealed, []string{localDest}) {
		t.Fatalf("点击完成 toast 后 Reveal = %v, want [%q]", revealed, localDest)
	}

	// 8. 不存在 / 无权限错误在各自标签显示，并可重试。
	clickLink(t, f.tt, "missing.txt")
	waitFor(t, f, func() bool {
		return slices.Contains(f.tt.Texts(), locales.PreviewFileMissing("/home/box/missing.txt"))
	})
	clickLink(t, f.tt, "secret.txt")
	waitFor(t, f, func() bool {
		return slices.Contains(f.tt.Texts(), locales.PreviewFileDenied("/home/box/secret.txt"))
	})
}

func TestHTMLPreviewModeToggleExternalCSPNavAndLifecycle(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)

	htmlData := []byte("<html><head><title>Preview</title></head><body><p>Hello HTML Preview</p></body></html>")
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/out/report.html": htmlData,
		"/home/box/out/js/main.mjs": []byte("export default 42"),
	}
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.FileStat{
			Path: "/home/box/out/report.html",
			Name: "report.html",
			Size: int64(len(htmlData)),
			Kind: coreapi.ArtifactHTML,
			Mime: "text/html; charset=utf-8",
		})
	})

	var mu sync.Mutex
	var wv *fakePreviewWebView
	f.app.newWebView = func(opts mygo.WebViewOptions) (previewWebView, error) {
		if !opts.Page.Untrusted || !opts.Page.ZoomControl || !opts.Page.PinchZoom || opts.Page.Session == nil || !opts.Page.Session.IsEphemeral() {
			return nil, fmt.Errorf("unexpected webview options: %+v", opts.Page)
		}
		v := &fakePreviewWebView{opts: opts}
		mu.Lock()
		wv = v
		mu.Unlock()
		return v, nil
	}

	f.pushItems(`[{"kind":"answer","id":"a-html","text":"请看 [report.html](file:///home/box/out/report.html)"}]`)
	f.tt.Advance(2 * time.Second)
	f.tt.Frame()

	clickLink(t, f.tt, "report.html")
	waitFor(t, f, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return wv != nil
	})
	f.see(t, "report.html", locales.PreviewModeRender(), locales.PreviewModeSource(), locales.PreviewAllowExternal())

	// 1. 默认 CSP 严格阻断外部资源；开启「允许加载外部资源」后放宽 CSP 并 ReloadIgnoringCache。
	sub := f.app.pane.ws.current().top().web
	if sub == nil || sub.sess == nil || sub.sess.allowExternal.Load() {
		t.Fatalf("默认应严格阻断外部资源：%v", sub)
	}
	code, hdr, js := getPreview(t, sub.sess, "js/main.mjs?v=1")
	if code != http.StatusOK || js != "export default 42" || hdr.Get("Content-Type") != "application/javascript; charset=utf-8" {
		t.Fatalf("远端模块读取失败 %d %s %q", code, hdr.Get("Content-Type"), js)
	}
	f.clickRole(t, ui.RoleSwitch, locales.PreviewAllowExternal())
	f.tt.Frame()
	if !sub.sess.allowExternal.Load() {
		t.Fatal("开启外部资源开关后会话策略未放宽")
	}
	if reloaded, _ := wv.snapshot(); reloaded != 1 {
		t.Fatalf("切换外部资源开关后应触发 ReloadIgnoringCache，reloaded=%d", reloaded)
	}

	// 2. 拦截顶层外部跳转 / window.open，仅放行安全网址到系统 OpenURL；当前预览的内链不拦截。
	extEv := wv.triggerNavigate("https://example.com/guide", true)
	if !extEv.DefaultPrevented() {
		t.Fatal("外部链接跳转必须被 PreventDefault 阻止")
	}
	badEv := wv.triggerNavigate("javascript:alert(1)", true)
	if !badEv.DefaultPrevented() {
		t.Fatal("javascript: 链接必须被阻止")
	}
	sameEv := wv.triggerNavigate(sub.sess.url+"sub.html", true)
	if sameEv.DefaultPrevented() {
		t.Fatal("同预览源内链不应被阻止")
	}
	if got := wv.triggerWindowOpen("https://docs.example.org/ref", true); got != nil {
		t.Fatal("window.open 不得在 WebView 中打开新窗口")
	}
	f.tt.Frame()
	if opened := f.tt.OpenedURLs(); !slices.Equal(opened, []string{"https://example.com/guide", "https://docs.example.org/ref"}) {
		t.Fatalf("OpenedURLs = %v", opened)
	}

	// 3. 切到源码模式：等宽展示、隐藏外部资源开关、复制全文与用默认应用打开（先原子写临时文件再 OpenPath）。
	f.click(t, locales.PreviewModeSource())
	f.tt.Frame()
	if slices.Contains(f.tt.Texts(), locales.PreviewAllowExternal()) {
		t.Fatal("源码模式不应显示外部资源开关")
	}
	if sub.code.state == nil || sub.code.state.Buffer.String() != string(htmlData) || !sub.code.state.ReadOnly {
		t.Fatal("源码视图没有以只读模式完整加载原始 HTML")
	}
	f.click(t, locales.ChatCopyAll())
	if got := f.tt.Clipboard(); got != string(htmlData) {
		t.Fatalf("复制 HTML 源码：%q", got)
	}

	f.click(t, locales.PreviewOpenDefault())
	waitFor(t, f, func() bool {
		opened, _ := testSystem(f.app).Got()
		return len(opened) == 1
	})
	openedFiles, _ := testSystem(f.app).Got()
	tempHTML, err := os.ReadFile(openedFiles[0])
	if err != nil || !bytes.Equal(tempHTML, htmlData) || filepath.Ext(openedFiles[0]) != ".html" {
		t.Fatalf("默认应用打开临时 HTML 异常：path=%q err=%v data=%q", openedFiles[0], err, string(tempHTML))
	}

	// 4. 退出预览子页后立即销毁 WebView 并撤销对预览资源的访问。
	sessURL := sub.sess.url
	f.click(t, locales.PreviewModeRender())
	f.tt.Frame()
	if sub.sess.url != sessURL || !sub.sess.allowExternal.Load() {
		t.Fatal("切回预览后应保持页面和外部资源设置")
	}
	f.clickRole(t, ui.RoleSwitch, locales.PreviewAllowExternal())
	f.tt.Frame()
	if reloads, _ := wv.snapshot(); sub.sess.allowExternal.Load() || reloads != 2 {
		t.Fatal("关闭开关后应使用严格策略重新加载")
	}
	f.click(t, "返回")
	f.tt.Frame()
	if _, destroyed := wv.snapshot(); destroyed != 1 {
		t.Fatalf("退出预览子页后 WebView 应立即销毁，destroyed=%d", destroyed)
	}
	if resp := requestPreview(t, wv.callerPage(), http.MethodGet, sessURL); resp.Code != http.StatusForbidden {
		t.Fatalf("退出后仍能读取预览资源，状态码 %d", resp.Code)
	}
}

func TestWebPreviewFallbackWhenWebViewUnavailable(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)

	pdfBytes := []byte("%PDF-1.7\nhello fallback pdf\n%%EOF")
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/guide.pdf": pdfBytes,
	}
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.FileStat{
			Path: "/home/box/guide.pdf",
			Name: "guide.pdf",
			Size: int64(len(pdfBytes)),
			Kind: coreapi.ArtifactPDF,
			Mime: "application/pdf",
		})
	})

	// 默认 testWindow.NewWebView 返回 errors.ErrUnsupported（模拟无 WebView2 Runtime 或 Linux）。
	f.pushItems(`[{"kind":"answer","id":"a-pdf","text":"下载或预览 [guide.pdf](file:///home/box/guide.pdf)"}]`)
	f.tt.Advance(2 * time.Second)
	f.tt.Frame()

	clickLink(t, f.tt, "guide.pdf")
	waitFor(t, f, func() bool {
		return slices.Contains(f.tt.Texts(), locales.PreviewWebViewUnavailableTitle())
	})
	f.see(t, "guide.pdf", locales.PreviewWebViewUnavailableSummary(), locales.PreviewSaveToLocal(), locales.PreviewOpenDefault())

	f.click(t, locales.PreviewOpenDefault())
	waitFor(t, f, func() bool {
		opened, _ := testSystem(f.app).Got()
		return len(opened) == 1
	})
	opened, _ := testSystem(f.app).Got()
	gotTemp, err := os.ReadFile(opened[0])
	if err != nil || !bytes.Equal(gotTemp, pdfBytes) || filepath.Ext(opened[0]) != ".pdf" {
		t.Fatalf("降级后用默认应用打开失败：path=%q err=%v", opened[0], err)
	}
}
