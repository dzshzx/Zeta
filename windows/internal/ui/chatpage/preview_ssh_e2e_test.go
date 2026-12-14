package chatpage

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

// 经临时 SSH 主机和真实的 zeta-helper 读取网页与资源，目录边界由主机在打开文件时复核。
func TestHTMLPreviewThroughCore(t *testing.T) {
	f := newCoreFixture(t, 860)
	f.fakeClaude(t, `{"steps":[{"text":"好"}]}
`)
	root := f.core.Server.Home
	site := filepath.Join(root, "网站 1")
	if err := os.MkdirAll(filepath.Join(site, "style"), 0700); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(site, "经营周报.html")
	const doc = `<!doctype html><meta charset="utf-8"><link rel="stylesheet" href="style/主 样式.css">`
	for name, data := range map[string]string{
		page: doc,
		filepath.Join(site, "style", "主 样式.css"): "body{color:green}",
		filepath.Join(root, "outside.css"):       "should not be read",
	} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../../outside.css", filepath.Join(site, "style", "linked.css")); err != nil {
		t.Fatal(err)
	}
	a := f.app
	a.newWebView = func(opts mygo.WebViewOptions) (previewWebView, error) { return &fakePreviewWebView{opts: opts}, nil }
	f.hub.NewChat()
	f.until(t, "打开新对话", func() bool { return a.pane != nil && a.pane.src.Conv != nil && a.pane.connected })
	a.openFileLink(a.pane, page)
	var wp *webPreview
	f.until(t, "在 SSH 主机上打开 HTML", func() bool {
		stack := a.pane.pages.stack
		if len(stack) == 0 {
			return false
		}
		wp = stack[len(stack)-1].web
		return wp != nil && !wp.loading
	})
	if wp.sess == nil || wp.source != doc {
		t.Fatalf("读取 HTML 失败 %v %v", wp.failed, wp.webErr)
	}
	defer wp.close()
	if code, hdr, body := getPreview(t, wp.sess, "style/主%20样式.css?v=2"); code != http.StatusOK || hdr.Get("Content-Type") != "text/css; charset=utf-8" || body != "body{color:green}" {
		t.Fatalf("经 SSH 读取 CSS 失败 %d %v %q", code, hdr, body)
	}
	for rel, want := range map[string]int{"missing.css": http.StatusNotFound, "style/linked.css": http.StatusForbidden} {
		if code, _, body := getPreview(t, wp.sess, rel); code != want || body == "should not be read" {
			t.Errorf("资源 %q，响应码 %d，期望 %d", rel, code, want)
		}
	}
}
