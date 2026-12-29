//go:build windows && webview2test

package chatpage

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/protocol"
	"github.com/egoist/mygo/ui"
)

// WebView2 需要在主线程运行 mygo 事件循环。只在显式选择原生测试时启动，窗口始终隐藏。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "zeta-preview-*")
	if err != nil {
		panic(err)
	}
	defer clearPreviewData(dir)
	if err := os.Setenv("LOCALAPPDATA", dir); err != nil {
		panic(err)
	}
	if err := os.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(dir, "webview")); err != nil {
		panic(err)
	}
	mygo.App.SetName("ZetaPreviewTest")
	for _, p := range []mygo.PathName{mygo.PathUserData, mygo.PathCache, mygo.PathLogs} {
		mygo.App.SetPath(p, dir)
	}
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		go func() {
			m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}

func clearPreviewData(dir string) {
	// WebView2 子进程退出后才会释放临时配置目录。mygo 的崩溃日志也在这里。
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := os.RemoveAll(dir)
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			panic(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestWebView2Preview(t *testing.T) {
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="34" height="21"/>`
	const doc = `<!doctype html><meta charset="utf-8"><link href="styles/main.css?v=1" rel="stylesheet">
<button onclick="this.textContent='完成'">切换</button>
<img id="local" src="images/图%20标.svg">
<img id="external" src="http://preview-outside.localhost/icon.svg">
<script type="module" src="/app.mjs"></script>`
	// 第二个虚拟主机用来实测跨源图片，全程不需要外部网站。
	err := protocol.HandleFunc("preview-outside", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(svg))
	})
	if err != nil {
		t.Fatal(err)
	}
	defer protocol.Unhandle("preview-outside")
	win := mygo.NewWindow(mygo.WindowOptions{Hidden: true, Content: ui.View(func() {})})
	defer win.Destroy()
	loaded := make(chan error, 4)
	a := &Page{newWebView: func(opts mygo.WebViewOptions) (previewWebView, error) {
		v, err := win.NewWebView(opts)
		if err != nil {
			return nil, err
		}
		v.Page().OnDidFinishLoad(func() { loaded <- nil })
		return &realPreviewWebView{Page: v.Page(), wv: v}, nil
	}}
	assets := map[string]string{
		"/site/styles/main.css": "body{margin:17px}",
		"/site/images/图 标.svg":  svg,
		"/site/app.mjs":         "document.title='已执行'",
	}
	fetch := func(_ context.Context, path string, _ int64) ([]byte, error) {
		data, ok := assets[path]
		if !ok {
			return nil, os.ErrNotExist
		}
		return []byte(data), nil
	}
	page := previewDocument{kind: previewKindHTML, remotePath: "/site/index.html", data: []byte(doc), fetch: fetch}
	sess, err := a.startPreview(page, false, func(err error) { loaded <- err })
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Destroy()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for i, allow := range []bool{false, true, false} {
		if i > 0 {
			sess.setAllowExternal(allow)
		}
		select {
		case err := <-loaded:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		externalWidth := 0
		if allow {
			externalWidth = 34
		}
		script := fmt.Sprintf(`(async () => {
  const html = await fetch(location.href);
  const svg = await fetch('images/图%%20标.svg');
  const button = document.querySelector('button');
  button.click();
  const checks = {
    html: await html.text() === %q,
    htmlPolicy: html.headers.get('content-security-policy') === %q,
    svg: await svg.text() === %q,
    svgPolicy: svg.headers.get('content-security-policy') === %q,
    style: getComputedStyle(document.body).marginTop === '17px',
    module: document.title === '已执行',
    button: button.textContent === '完成',
    local: document.querySelector('#local').naturalWidth === 34,
    external: document.querySelector('#external').naturalWidth === %d,
  };
  return Object.keys(checks).filter(k => !checks[k]).join(', ');
})()`, doc, sess.htmlCSP(), svg, strictSVGCSP, externalWidth)
		result, err := sess.callerPage().EvalContext(ctx, script)
		if err != nil || result != "" {
			t.Fatalf("允许外部资源=%v，未通过的检查 %v，执行错误 %v", allow, result, err)
		}
	}
}
