package chatview

import (
	"bytes"
	"image/png"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const testSimpleSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="160" viewBox="0 0 240 160"><rect width="240" height="160" fill="#2563eb"/><circle cx="120" cy="80" r="40" fill="#ffffff"/></svg>`

const testComplexSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="160" viewBox="0 0 240 160"><defs><filter id="blur"><feGaussianBlur stdDeviation="4"/></filter></defs><rect width="240" height="160" fill="#2563eb" filter="url(#blur)"/></svg>`

type fakeViewerWebView struct {
	destroyed int
}

func (f *fakeViewerWebView) Native() ui.NativeWebView { return nil }
func (f *fakeViewerWebView) Destroy()                 { f.destroyed++ }

func TestIsComplexSVGDetection(t *testing.T) {
	complex := func(data []byte) bool {
		if !sessionproto.IsSVG(data) {
			return false
		}
		decoded, err := ui.DecodeImage(data)
		svg, _ := decoded.(*ui.SVG)
		return err != nil || isComplexSVG(data, svg)
	}
	if complex([]byte("not an svg")) {
		t.Fatal("普通文本不应判为复杂 SVG")
	}
	if complex([]byte(testSimpleSVG)) {
		t.Fatal("简单矢量 SVG 不应判为复杂 SVG")
	}
	for _, tc := range []struct {
		name string
		svg  string
	}{
		{"filter", testComplexSVG},
		{"foreignObject", `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><foreignObject width="100" height="100"><div>hi</div></foreignObject></svg>`},
		{"pattern", `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><defs><pattern id="p" width="10" height="10"><rect width="5" height="5"/></pattern></defs><rect fill="url(#p)" width="100" height="100"/></svg>`},
		{"image", `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><image href="a.png" width="50" height="50"/></svg>`},
		{"zeroSize", `<svg xmlns="http://www.w3.org/2000/svg" width="0" height="0"></svg>`},
		{"cssUnsupported", `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="50" height="50" style="filter:blur(2px)"/></svg>`},
		{"malformed", `<svg xmlns="http://www.w3.org/2000/svg"><unclosed>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !complex([]byte(tc.svg)) {
				t.Fatalf("%s 应判为复杂 SVG", tc.name)
			}
		})
	}
}

func TestSVGRendersInChatAndViewerAndExports(t *testing.T) {
	files := newFakeFiles(t)
	rawSVG := []byte(testSimpleSVG)
	var webCalls int
	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return rawSVG, nil }
	ch.NewSVGWebView = func(data []byte) (ViewerWebView, error) {
		webCalls++
		return &fakeViewerWebView{}, nil
	}
	ch.SetItems(userImages(t, 1))
	tt, w := viewerTesterWith(t, ch, false, files, true)
	settleImages(ch, tt)
	tt.Advance(time.Second)

	// 聊天列表里已显示 SVG 缩略图。
	rect := firstImage(t, tt)
	if rect.W <= 0 || rect.H <= 0 {
		t.Fatalf("SVG 缩略图尺寸无效：%v", rect)
	}

	// 打开看大图：简单 SVG 直接原生矢量渲染，不建 WebView。
	v := openFirst(t, tt, w)
	if webCalls != 0 {
		t.Fatalf("简单 SVG 不应创建 WebView，调用了 %d 次", webCalls)
	}
	if v == nil || v.web != nil {
		t.Fatalf("简单 SVG 看大图不应持有 WebView：%v", v)
	}

	// 另存为：必须原样保存为 .svg 文件。
	tt.Key(ui.Cmd, ui.KeyS)
	waitText(t, tt, "已保存到 ")
	saved := files.saves()
	if len(saved) != 1 {
		t.Fatalf("期望保存 1 次，实际 %d 次", len(saved))
	}
	if filepath.Ext(saved[0].name) != ".svg" {
		t.Fatalf("SVG 保存扩展名 = %q (%q), want .svg", filepath.Ext(saved[0].name), saved[0].name)
	}
	if !bytes.Equal(saved[0].data, rawSVG) {
		t.Fatalf("保存的 SVG 字节不一致")
	}

	// 复制图片：自动栅格化为有效 PNG 写入剪贴板。
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyC)
	waitText(t, tt, "已复制图片")
	clip, err := tt.ClipboardData().Read(transfer.PNG)
	if err != nil {
		t.Fatalf("读取剪贴板 PNG 失败：%v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(clip))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		t.Fatalf("剪贴板 PNG 无效：cfg=%+v err=%v", cfg, err)
	}
}

func TestComplexSVGViewerUsesWebViewAndCleansUp(t *testing.T) {
	files := newFakeFiles(t)
	rawSVG := []byte(testComplexSVG)
	var webCalls int
	var gotBytes []byte
	fakeWV := &fakeViewerWebView{}

	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return rawSVG, nil }
	ch.NewSVGWebView = func(data []byte) (ViewerWebView, error) {
		webCalls++
		gotBytes = slices.Clone(data)
		return fakeWV, nil
	}
	ch.SetItems(userImages(t, 1))
	tt, w := viewerTesterWith(t, ch, false, files, true)
	settleImages(ch, tt)
	tt.Advance(time.Second)

	v := openFirst(t, tt, w)
	if webCalls != 1 {
		t.Fatalf("复杂 SVG 应创建 1 次沙盒 WebView，实际 %d", webCalls)
	}
	if !bytes.Equal(gotBytes, rawSVG) {
		t.Fatalf("传入 WebView 的 SVG 字节不一致")
	}
	if v.web == nil {
		t.Fatal("Viewer 应持有沙盒 WebView")
	}

	// Esc 关闭时必须立即销毁 WebView。
	tt.Key(0, ui.KeyEscape)
	finish(tt)
	if fakeWV.destroyed != 1 {
		t.Fatalf("关闭 Viewer 后 WebView 应销毁，destroyed=%d", fakeWV.destroyed)
	}

	// 再打开并用 Viewer.Close() 直接销毁（模拟切换窗格）。
	v2 := openFirst(t, tt, w)
	v2.Close()
	if fakeWV.destroyed != 2 {
		t.Fatalf("Viewer.Close() 后应立即销毁 WebView，destroyed=%d", fakeWV.destroyed)
	}
}

func TestComplexSVGViewerFallbackWithoutWebView(t *testing.T) {
	files := newFakeFiles(t)
	rawSVG := []byte(testComplexSVG)

	ch := New()
	ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return rawSVG, nil }
	// 不提供 NewSVGWebView，触发降级提示与「用默认应用打开」按钮。
	ch.SetItems(userImages(t, 1))
	tt, w := viewerTesterWith(t, ch, false, files, true)
	settleImages(ch, tt)
	tt.Advance(time.Second)

	v := openFirst(t, tt, w)
	uitest.See(t, tt, locales.PreviewComplexSVGNote())
	tester.Update(tt, func() { v.task = &task{} })
	uitest.NotSee(t, tt, locales.PreviewOpenDefault())
	tester.Update(tt, func() { v.task.done = true })
	uitest.Click(t, tt, locales.PreviewOpenDefault())
	waitFor(t, tt, func() bool { return len(files.calls()) >= 2 })
	calls := files.calls()
	if !strings.HasPrefix(calls[1], "open ") || !strings.HasSuffix(calls[1], ".svg") {
		t.Fatalf("期望以默认应用打开 .svg 临时文件，calls=%q", calls)
	}
}

func TestChatAndDocumentOnOpenFileCallback(t *testing.T) {
	var openedFiles, openedLinks []string
	ch := New()
	ch.OnOpenFile = func(path string) { openedFiles = append(openedFiles, path) }
	ch.OpenLink = func(url string) { openedLinks = append(openedLinks, url) }
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a-file",
		Text: "查看 [report.html](file:///tmp/out/report.html#top) 与 [doc](https://example.com/a)。",
	}})
	tt := newTester(t, ch, 700, 500, false)
	tt.SetClipboard("")

	uitest.ClickRole(t, tt, ui.RoleLink, "report.html")
	if len(openedFiles) != 1 || openedFiles[0] != "/tmp/out/report.html" {
		t.Fatalf("Chat.OnOpenFile = %v", openedFiles)
	}
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("配置 OnOpenFile 时点击不应写入剪贴板，got %q", got)
	}
	uitest.ClickRole(t, tt, ui.RoleLink, "doc")
	if len(openedLinks) != 1 || openedLinks[0] != "https://example.com/a" {
		t.Fatalf("Chat.OpenLink = %v", openedLinks)
	}

	// Document 未设 OnOpenFile 时维持复制路径，设了 OnOpenFile 时交由回调处理。
	doc := NewDocument()
	ttDoc := tester.New(t, func() {
		doc.View("读取 [spec.md](file:///tmp/spec.md#s1)").Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 600, 400)
	ttDoc.SetClipboard("")
	uitest.ClickRole(t, ttDoc, ui.RoleLink, "spec.md")
	if got := ttDoc.Clipboard(); got != "/tmp/spec.md" {
		t.Fatalf("未设置 Document.OnOpenFile 时剪贴板 = %q", got)
	}

	var docFiles []string
	doc.OnOpenFile = func(path string) { docFiles = append(docFiles, path) }
	ttDoc.SetClipboard("")
	uitest.ClickRole(t, ttDoc, ui.RoleLink, "spec.md")
	if len(docFiles) != 1 || docFiles[0] != "/tmp/spec.md" {
		t.Fatalf("Document.OnOpenFile = %v", docFiles)
	}
	if got := ttDoc.Clipboard(); got != "" {
		t.Fatalf("设置 Document.OnOpenFile 后不应写剪贴板：%q", got)
	}
}
