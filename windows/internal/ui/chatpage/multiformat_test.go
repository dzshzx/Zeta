package chatpage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	img.Set(0, 0, color.RGBA{R: 0x10, G: 0x80, B: 0xF0, A: 0xFF})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCodeViewerLineRangeHighlightAndPlanRenderedPlan(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane

	// 1. 计划审批弹窗优先使用 Prompt.RenderedPlan 中的改写链接，点击可打开并标亮目标行范围。
	rawInput, _ := json.Marshal(map[string]string{"plan": "检查 src/main.go 原始未改写文案"})
	promptsJSON, _ := json.Marshal([]prompt.Prompt{{
		Kind:         prompt.KindPermission,
		RequestID:    "plan-1",
		ToolName:     "ExitPlanMode",
		IsPlan:       true,
		Input:        rawInput,
		RenderedPlan: "请审阅 [启动入口](file://" + root + "/src/main.go#L10-L15)。",
	}})
	f.link().Push(`{"type":"conv.state","conv":"w1","busy":true,"prompts":` + string(promptsJSON) + `}`)
	waitFor(t, f, func() bool { return f.tt.HasText("启动入口") })
	clickLink(t, f.tt, "启动入口")
	waitFor(t, f, func() bool {
		tab := p.ws.current()
		return tab != nil && tab.top().doc != nil && tab.top().doc.code.state != nil && f.shows(locales.WsFileLineRange(10, 15))
	})
	st := p.ws.current().top().doc.code.state
	if st.CursorPos().Line != 9 {
		t.Fatalf("光标行 = %d, want 9", st.CursorPos().Line)
	}
	if len(st.LineBackgrounds) != 1 || st.LineBackgrounds[0].First != 9 || st.LineBackgrounds[0].Last != 14 {
		t.Fatalf("行范围高亮 = %+v, want [9..14]", st.LineBackgrounds)
	}
	if st.LineBackgrounds[0].Color != widget.For(false).LineHighlight {
		t.Fatalf("高亮色与主题 Token 不符：%v", st.LineBackgrounds[0].Color)
	}
}

func TestMediaPreviewProtocolRangeAndProbeRouting(t *testing.T) {
	mp4Bytes := []byte("0123456789abcdefMP4PAYLOAD")
	sess := testPreview(t, previewDocument{
		kind:     previewKindVideo,
		fileName: "clip.mp4",
		data:     mp4Bytes,
		dark:     true,
	})

	// 1. 根路径返回沙盒 HTML5 播放器页（无脚本、仅允许自身媒体源）。
	code, hdr, body := getPreview(t, sess, "")
	if code != http.StatusOK || !strings.Contains(body, "<video controls") || !strings.Contains(body, "media/clip.mp4") {
		t.Fatalf("视频播放器包装页异常：code=%d body=%q", code, body)
	}
	if hdr.Get("Content-Security-Policy") != strictMediaCSP {
		t.Fatalf("媒体 CSP 异常：%q", hdr.Get("Content-Security-Policy"))
	}

	// 2. 媒体子路径支持 HEAD 与 Range 206 分段拖动。
	headResp := requestPreview(t, sess.callerPage(), http.MethodHead, sess.url+"media/clip.mp4")
	if headResp.Code != http.StatusOK || headResp.Header().Get("Accept-Ranges") != "bytes" || headResp.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("HEAD 媒体响应异常：code=%d hdr=%v", headResp.Code, headResp.Header())
	}

	rangeReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, sess.url+"media/clip.mp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	rangeReq.Header.Set("Range", "bytes=2-5")
	rangeRec := httptest.NewRecorder()
	servePreview(sess.callerPage(), rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent || rangeRec.Body.String() != "2345" {
		t.Fatalf("Range 请求异常：code=%d body=%q hdr=%v", rangeRec.Code, rangeRec.Body.String(), rangeRec.Header())
	}

	// 3. probeFile 将音频/视频文件路由到 webPreview（previewKindAudio / previewKindVideo）。
	f := newChatFixture(t)
	f.app.newWebView = func(opts mygo.WebViewOptions) (previewWebView, error) { return &fakePreviewWebView{opts: opts}, nil }
	f.newChat(t)
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/song.mp3": []byte("ID3fakeaudio"),
	}
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.FileStat{
			Path: "/home/box/song.mp3",
			Name: "song.mp3",
			Size: 12,
			Kind: coreapi.ArtifactAudio,
			Mime: "audio/mpeg",
		})
	})
	tester.Update(f.tt, func() { f.app.openFileLink(f.app.pane, "/home/box/song.mp3") })
	waitFor(t, f, func() bool {
		tab := f.app.pane.ws.current()
		return tab != nil && tab.top().web != nil && tab.top().web.sess != nil
	})
	wp := f.app.pane.ws.current().top().web
	if wp.kind != previewKindAudio {
		t.Fatalf("音频路由种类 = %v, want previewKindAudio", wp.kind)
	}
}

func TestArtifactEmbeddedImagesLoadAndOpenViewer(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	pngBytes := makeTinyPNG(t)
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24"><circle cx="12" cy="12" r="10"/></svg>`)
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/brain/arch.png": pngBytes,
		"/home/box/brain/icon.svg": svgBytes,
	}
	f.answers["conv.artifact_read"] = `{"name":"report.md","path":"/home/box/brain/report.md","kind":"markdown","content":"# 架构说明\n\n![架构图](file:///home/box/brain/arch.png)\n\n![矢量图标](icon.svg)\n","size":120,"image_versions":{"/home/box/brain/arch.png":"v1","/home/box/brain/icon.svg":"v2"}}`
	tester.Update(f.tt, func() {
		f.app.openArtifact(f.app.pane, coreapi.ArtifactInfo{
			Name:  "report.md",
			Path:  "/home/box/brain/report.md",
			Kind:  coreapi.ArtifactMarkdown,
			Group: coreapi.ArtifactGroupDocument,
		})
	})
	waitFor(t, f, func() bool {
		_, hasImg := f.tt.Find("架构图")
		return f.shows("架构说明") && hasImg
	})
	f.click(t, "架构图")
	waitFor(t, f, func() bool { return f.app.viewer != nil && f.app.viewer.Open() })
}

func TestMermaidProtocolServesOfflineAsset(t *testing.T) {
	sess := testPreview(t, previewDocument{kind: previewKindMermaid})
	code, hdr, body := getPreview(t, sess, "")
	if code != http.StatusOK || !strings.Contains(body, "mermaid.min.js") || hdr.Get("Content-Security-Policy") != strictMermaidCSP {
		t.Fatalf("Mermaid 离线承载页异常：code=%d csp=%q", code, hdr.Get("Content-Security-Policy"))
	}
	code, hdr, js := getPreview(t, sess, "mermaid.min.js")
	if code != http.StatusOK || len(js) < 10000 || !strings.Contains(hdr.Get("Content-Type"), "javascript") {
		t.Fatalf("Mermaid 离线脚本响应异常：code=%d len=%d ct=%q", code, len(js), hdr.Get("Content-Type"))
	}
}

func TestWebEmbedOpensWrappedFragment(t *testing.T) {
	f := newChatFixture(t)
	var lastSess *previewSession
	f.app.newWebView = func(opts mygo.WebViewOptions) (previewWebView, error) {
		return &fakePreviewWebView{opts: opts}, nil
	}
	f.newChat(t)
	fragment := `<div id="chart">Sales</div><script>console.log(1)</script>`
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/charts/sales.html": []byte(fragment),
	}
	tester.Update(f.tt, func() {
		f.app.openWebEmbed(f.app.pane, sessionproto.WebEmbed{
			Path:     "file:///home/box/charts/sales.html",
			Title:    "销售图表",
			Fragment: true,
		})
	})
	waitFor(t, f, func() bool {
		tab := f.app.pane.ws.current()
		return tab != nil && tab.top().web != nil && tab.top().web.sess != nil
	})
	wp := f.app.pane.ws.current().top().web
	lastSess = wp.sess
	if wp.source != fragment {
		t.Fatalf("源码视图应保留原始片段：got %q", wp.source)
	}
	code, _, rendered := getPreview(t, lastSess, "")
	if code != http.StatusOK || !strings.Contains(rendered, "<!doctype html>") || !strings.Contains(rendered, fragment) {
		t.Fatalf("渲染视图应自动包裹 HTML5 外壳：code=%d body=%q", code, rendered)
	}
}

func TestCSVAndTSVTablePreviewAndSourceToggle(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	csvText := "Name,Score,Note\nAlice,98,\"Line, A\"\nBob,87,OK\n"
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.FileStat{
			Path: "/home/box/scores.csv",
			Name: "scores.csv",
			Size: int64(len(csvText)),
			Kind: coreapi.ArtifactCSV,
			Mime: "text/csv; charset=utf-8",
		})
	})
	f.devices.Handle("files.read", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.FilePreview{
			Size: int64(len(csvText)),
			Text: csvText,
		})
	})

	tester.Update(f.tt, func() { f.app.openFileLink(f.app.pane, "/home/box/scores.csv") })
	waitFor(t, f, func() bool { return f.shows("Alice") && f.shows(locales.PreviewTableRows(2, 3)) })
	f.see(t, "Name", "Score", "Line, A", "Bob")

	// 切换至纯文本源码视图。
	f.click(t, locales.PreviewModeSource())
	tester.Refresh(f.tt)
	doc := f.app.pane.ws.current().top().doc
	if doc.mode != 1 || doc.code.state == nil || doc.code.state.Buffer.String() != csvText {
		t.Fatalf("切换源码视图失败：mode=%d state=%v", doc.mode, doc.code.state)
	}

	// 验证 TSV 解析器。
	tsv := parseCSVTable("data.tsv", "Col1\tCol2\nfoo\tbar\n")
	if len(tsv.headers) != 2 || len(tsv.rows) != 1 || tsv.rows[0].cells[1] != "bar" {
		t.Fatalf("TSV 解析结果异常：%+v", tsv)
	}
}

func TestArchiveTreeBrowserAndEntryPreview(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)

	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.FileStat{
			Path: "/home/box/bundle.zip",
			Name: "bundle.zip",
			Size: 4096,
			Kind: coreapi.ArtifactArchive,
			Mime: "application/zip",
		})
	})
	f.devices.Handle("files.archive_ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.ArchiveListing{
			Path:   "/home/box/bundle.zip",
			Format: "zip",
			Total:  2,
			Entries: []coreapi.ArchiveEntry{
				{Path: "docs/readme.md", Size: 20, Kind: coreapi.ArtifactMarkdown},
				{Path: "docs/hello.txt", Size: 11, Kind: coreapi.ArtifactText},
			},
		})
	})
	f.devices.ArchiveEntries = map[string]map[string][]byte{
		"/home/box/bundle.zip": {
			"docs/hello.txt": []byte("hello zip!\n"),
		},
	}

	tester.Update(f.tt, func() { f.app.openFileLink(f.app.pane, "/home/box/bundle.zip") })
	// 单顶层目录 docs 默认展开，直接可见条目与「下载整个压缩包」按钮。
	waitFor(t, f, func() bool {
		_, hasDownload := f.tt.Find(locales.PreviewArchiveDownloadAll())
		return f.shows("hello.txt") && hasDownload
	})
	f.click(t, "hello.txt")
	waitFor(t, f, func() bool {
		tab := f.app.pane.ws.current()
		return tab != nil && tab.top().doc != nil && tab.top().doc.code.state != nil && tab.top().doc.code.state.Buffer.String() == "hello zip!\n"
	})

	// 点击返回应退回压缩包目录树。
	f.click(t, locales.WidgetBack())
	tester.Refresh(f.tt)
	ar := f.app.pane.ws.current().top().archive
	if ar == nil {
		t.Fatal("返回后未回到压缩包目录树")
	}
	// 点击目录可正常收起/展开，且仅由内层列表订阅 ar.revision 局部刷新。
	f.click(t, "docs")
	tester.Refresh(f.tt)
	if f.shows("hello.txt") {
		t.Fatal("收起 docs 目录后不应再显示 hello.txt")
	}
	f.click(t, "docs")
	tester.Refresh(f.tt)
	if !f.shows("hello.txt") {
		t.Fatal("重新展开 docs 目录后应恢复显示 hello.txt")
	}
}

func TestBinaryDirectOpenExcludesAPK(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)

	xlsxBytes := []byte("PK\x03\x04fake-xlsx-content")
	apkBytes := []byte("PK\x03\x04fake-apk-content")
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/report.xlsx": xlsxBytes,
		"/home/box/release.APK": apkBytes,
	}
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		p := c.Str("path")
		return json.Marshal(coreapi.FileStat{
			Path: p,
			Name: safeSaveFileName(p),
			Size: int64(len(f.devices.DownloadFiles[p])),
			Kind: coreapi.ArtifactBinary,
		})
	})

	// 1. Office 二进制文件同时提供「直接打开」与「另存为」，点击「直接打开」下载至受管临时目录并调用 OpenPath。
	tester.Update(f.tt, func() { f.app.openFileLink(f.app.pane, "/home/box/report.xlsx") })
	waitFor(t, f, func() bool { return f.shows(locales.PreviewDownloadTitle()) })
	f.see(t, locales.PreviewSaveAs(), locales.PreviewOpenDirect())
	f.click(t, locales.PreviewOpenDirect())

	sys := testSystem(f.app)
	waitFor(t, f, func() bool {
		opened, _ := sys.Got()
		return len(opened) == 1
	})
	opened, _ := sys.Got()
	if !strings.HasSuffix(opened[0], "report.xlsx") {
		t.Fatalf("直接打开路径异常：%v", opened)
	}
	if data, err := os.ReadFile(opened[0]); err != nil || !bytes.Equal(data, xlsxBytes) {
		t.Fatalf("临时文件内容不匹配：err=%v len=%d", err, len(data))
	}

	// 2. .apk（含大写 .APK）仅提供「另存为」，严禁提供「直接打开」。
	tester.Update(f.tt, func() { f.app.openFileLink(f.app.pane, "/home/box/release.APK") })
	waitFor(t, f, func() bool { return f.shows("release.APK") })
	f.see(t, locales.PreviewSaveAs())
	if slices.Contains(f.tt.Texts(), locales.PreviewOpenDirect()) {
		t.Fatalf(".apk 文件不应提供「直接打开」按钮：%v", f.tt.Texts())
	}
	f.click(t, locales.CommonCancel())
}

func TestMermaidRendererCloseWhileBlockedDoesNotDeadlock(t *testing.T) {
	r := &mermaidRenderer{}
	posted := make(chan struct{}, 1)
	// 模拟 UI 线程尚未执行 post 回调时，Page.Close() 在 UI 线程直接调用 r.close()。
	a := &Page{
		post: func(fn func()) {
			select {
			case posted <- struct{}{}:
			default:
			}
			// 故意不调用 fn，模拟主线程正在关窗。
		},
	}
	errCh := make(chan error, 1)
	go func() {
		_, err := r.render(a, "graph TD\nA-->B", false)
		errCh <- err
	}()
	select {
	case <-posted:
	case <-time.After(2 * time.Second):
		t.Fatal("render 未投递 post")
	}

	closeDone := make(chan struct{})
	go func() {
		r.close()
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("r.close() 在 render 阻塞于 post 时死锁")
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("关闭后 render 错误 = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("r.render() 未在 close() 后解除阻塞")
	}
}

func TestWorkspaceCodeDarkModeHighlightAndJumpClear(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane
	tester.Update(f.tt, func() { ui.Current().SetTheme(widget.Theme(true)) })
	tester.Refresh(f.tt)

	tester.Update(f.tt, func() { f.app.openFileAt(p, root+"/src/main.go", 10, 15) })
	waitFor(t, f, func() bool {
		tab := p.ws.current()
		return tab != nil && tab.top().doc != nil && tab.top().doc.code.state != nil && f.shows(locales.WsFileLineRange(10, 15))
	})
	doc := p.ws.current().top().doc
	st := doc.code.state
	if len(st.LineBackgrounds) != 1 || st.LineBackgrounds[0].Color != widget.For(true).LineHighlight {
		t.Fatalf("深色主题首次打开行高亮异常：got %+v, want dark %v", st.LineBackgrounds, widget.For(true).LineHighlight)
	}
	if !doc.code.hlSet || !doc.code.hlDark {
		t.Fatalf("深色主题高亮状态未记录：hlSet=%v hlDark=%v", doc.code.hlSet, doc.code.hlDark)
	}

	// jump(0, 0) 应清除原有行高亮。
	tester.Update(f.tt, func() { doc.code.jump(0, 0) })
	tester.Refresh(f.tt)
	if len(st.LineBackgrounds) != 0 {
		t.Fatalf("jump(0, 0) 后残留高亮：%+v", st.LineBackgrounds)
	}
}

func TestDocImageLoaderVersionedCacheAndSaveMediaStream(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	pngBytes := makeTinyPNG(t)
	f.devices.DownloadFiles = map[string][]byte{
		"/home/box/brain/diagram.png": pngBytes,
	}

	// 1. 同版本命中缓存（不再重复远端读取），版本号变化后自动失效重拉。
	loaderV1 := f.app.loadDocImages(f.app.pane, f.app.newDocImageScope(f.app.pane, "/home/box/brain/doc.md", map[string]string{"/home/box/brain/diagram.png": "v1"}))
	if _, err := loaderV1("diagram.png"); err != nil {
		t.Fatalf("首次加载失败：%v", err)
	}
	// 删除远端文件以验证二次读取严格命中本地版本缓存。
	delete(f.devices.DownloadFiles, "/home/box/brain/diagram.png")
	if _, err := loaderV1("diagram.png"); err != nil {
		t.Fatalf("同版本二次加载应命中缓存：%v", err)
	}
	// 版本升级为 v2 时必须重拉远端；此时远端不存在应返回错误，证明缓存按版本号失效。
	loaderV2 := f.app.loadDocImages(f.app.pane, f.app.newDocImageScope(f.app.pane, "/home/box/brain/doc.md", map[string]string{"/home/box/brain/diagram.png": "v2"}))
	if _, err := loaderV2("diagram.png"); err == nil {
		t.Fatal("版本变更后未触发缓存失效")
	}

	// 2. saveWebPreviewToLocal 对大媒体临时文件使用流式拷贝并先弹 SavePath 对话框。
	srcMedia := filepath.Join(t.TempDir(), "movie.mp4")
	dstMedia := filepath.Join(t.TempDir(), "saved-movie.mp4")
	payload := []byte("streamed-media-bytes-0123456789")
	if err := os.WriteFile(srcMedia, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	sys := testSystem(f.app)
	saveFileCalled := false
	sys.Save = func(_, _ string, _ []mygo.FileFilter, _ []byte) (string, error) {
		saveFileCalled = true
		return "", nil
	}
	sys.PickSave = func(_, _ string, _ []mygo.FileFilter) (string, error) {
		return dstMedia, nil
	}
	wp := &webPreview{kind: previewKindVideo, name: "movie.mp4", mediaPath: srcMedia}
	tester.Update(f.tt, func() { f.app.saveWebPreviewToLocal(f.app.pane, wp) })
	waitFor(t, f, func() bool { return !wp.busy })
	if saveFileCalled {
		t.Fatal("大媒体保存不应把整文件读入内存调用 SaveFile")
	}
	got, err := os.ReadFile(dstMedia)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("流式保存内容不匹配：err=%v got=%q", err, got)
	}
}

func TestArchiveEntryDownloadLimitExceedsPreviewCap(t *testing.T) {
	if got := archiveEntryDownloadLimit(50 << 20); got < 50<<20 {
		t.Fatalf("archiveEntryDownloadLimit(50MiB) = %d, want >= 50MiB", got)
	}
	if got := archiveEntryDownloadLimit(0); got <= hub.MaxPreviewFileBytes {
		t.Fatalf("archiveEntryDownloadLimit(0) = %d, want > MaxPreviewFileBytes (%d)", got, hub.MaxPreviewFileBytes)
	}
}

func makeSizedPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 0x30, G: 0x70, B: 0xC0, A: 0xFF})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDocImageCacheLRUPixelBudgetAndDedup(t *testing.T) {
	// 1. 像素体积 (4*w*h) + 原始字节预算 LRU 淘汰，且超限大图不驱逐已有缓存。
	pngSmall := makeSizedPNG(t, 20, 20) // 1600B 像素 + ~90B PNG
	pngHuge := makeSizedPNG(t, 80, 80)  // 25600B 像素 > 4000B budget
	bmpSmall, err := ui.DecodeImage(pngSmall)
	if err != nil {
		t.Fatal(err)
	}
	bmpHuge, err := ui.DecodeImage(pngHuge)
	if err != nil {
		t.Fatal(err)
	}

	cache := newDocImageCacheWith(64, 4000)
	k1 := docImageCacheKey{backend: "b", target: "/1.png", version: "v1"}
	k2 := docImageCacheKey{backend: "b", target: "/2.png", version: "v1"}
	k3 := docImageCacheKey{backend: "b", target: "/3.png", version: "v1"}
	kHuge := docImageCacheKey{backend: "b", target: "/huge.png", version: "v1"}

	cache.put(k1, docImageCacheEntry{src: bmpSmall, data: pngSmall, contentKey: "k1"})
	cache.put(k2, docImageCacheEntry{src: bmpSmall, data: pngSmall, contentKey: "k2"})
	if len(cache.entries) != 2 || cache.used > 4000 {
		t.Fatalf("初始 LRU 状态异常：len=%d used=%d", len(cache.entries), cache.used)
	}
	// 访问 k1 使其成为 MRU，写入 k3 必须淘汰 LRU 的 k2。
	if _, ok := cache.get(k1); !ok {
		t.Fatal("k1 应命中")
	}
	cache.put(k3, docImageCacheEntry{src: bmpSmall, data: pngSmall, contentKey: "k3"})
	if _, ok := cache.get(k2); ok {
		t.Fatal("LRU k2 应已被淘汰")
	}
	if _, ok := cache.get(k1); !ok {
		t.Fatal("MRU k1 不应被淘汰")
	}
	if _, ok := cache.get(k3); !ok {
		t.Fatal("新项 k3 应在缓存中")
	}
	// 超预算大图不得入池，也不得清空 k1 / k3。
	cache.put(kHuge, docImageCacheEntry{src: bmpHuge, data: pngHuge, contentKey: "huge"})
	if _, ok := cache.get(kHuge); ok {
		t.Fatal("超预算大图不应进入缓存")
	}
	if _, ok := cache.get(k1); !ok {
		t.Fatal("超预算大图不应驱逐已有缓存")
	}

	// 2. 并发在途去重：同一缓存键并发加载只触发一次底层读取。
	started := make(chan struct{})
	release := make(chan struct{})
	var fetches atomic.Int32
	sharedKey := docImageCacheKey{backend: "b", target: "/home/box/shared.png", version: "v1"}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = cache.load(sharedKey, func() (docImageCacheEntry, error) {
				if fetches.Add(1) == 1 {
					close(started)
					<-release
				}
				return docImageCacheEntry{src: bmpSmall, data: pngSmall, contentKey: "shared"}, nil
			})
		}(i)
		if i == 0 {
			<-started
		}
	}
	close(release)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("并发请求 %d 失败：%v", i, err)
		}
	}
	if got := fetches.Load(); got != 1 {
		t.Fatalf("并发同键加载应去重为 1 次远端读取，实际 %d 次", got)
	}
}

type blockingLoadURLWebView struct {
	*fakePreviewWebView
	onLoad func() error
}

func (b *blockingLoadURLWebView) LoadURL(rawURL string) error {
	if err := b.fakePreviewWebView.LoadURL(rawURL); err != nil {
		return err
	}
	if b.onLoad != nil {
		return b.onLoad()
	}
	return nil
}

func TestMermaidEnsureSessionCloseRaceDestroysSession(t *testing.T) {
	r := &mermaidRenderer{}
	loadStarted := make(chan struct{})
	releaseLoad := make(chan struct{})
	postDone := make(chan struct{})

	var wv *blockingLoadURLWebView
	a := &Page{
		post: func(fn func()) {
			go func() {
				defer close(postDone)
				fn()
			}()
		},
		newWebView: func(opts mygo.WebViewOptions) (previewWebView, error) {
			wv = &blockingLoadURLWebView{
				fakePreviewWebView: &fakePreviewWebView{opts: opts},
				onLoad: func() error {
					close(loadStarted)
					<-releaseLoad
					return nil
				},
			}
			return wv, nil
		},
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := r.render(a, "graph TD\nA-->B", false)
		errCh <- err
	}()

	select {
	case <-loadStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("ensureSession 未进入 LoadURL")
	}

	// 在 LoadURL 尚未返回时调用 r.close()，令 ensureSession 走 <-baseCtx.Done() 分支返回。
	r.close()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("关闭后 render 错误 = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("r.render() 未在 close() 后返回")
	}

	// 放行 LoadURL：a.post 应在持 stateMu 检查 r.closed 后就地销毁新建的会话。
	close(releaseLoad)
	select {
	case <-postDone:
	case <-time.After(2 * time.Second):
		t.Fatal("a.post 未完成")
	}
	_, destroyed := wv.snapshot()
	if destroyed != 1 {
		t.Fatalf("LoadURL 竞态期间关闭必须销毁已创建会话，destroyed=%d", destroyed)
	}
	r.stateMu.Lock()
	sess := r.sess
	r.stateMu.Unlock()
	if sess != nil {
		t.Fatal("关闭后 r.sess 应保持为空")
	}
}

func TestDocImageCachePanicCleanupAndGenIsolation(t *testing.T) {
	pngBytes := makeSizedPNG(t, 16, 16)
	bmp, err := ui.DecodeImage(pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	cache := newDocImageCacheWith(16, 1<<20)

	// 1. fetch panic 时，defer 必须清理 pending 并关闭 done，防止并发等待协程永久阻塞。
	panicKey := docImageCacheKey{backend: "b", target: "/panic.png", version: "v1"}
	started := make(chan struct{})
	release := make(chan struct{})
	panicDone := make(chan any, 1)
	waiterErr := make(chan error, 1)

	go func() {
		defer func() {
			panicDone <- recover()
		}()
		_, _ = cache.load(panicKey, func() (docImageCacheEntry, error) {
			close(started)
			<-release
			panic("fetch boom")
		})
	}()
	<-started

	go func() {
		_, err := cache.load(panicKey, func() (docImageCacheEntry, error) {
			return docImageCacheEntry{src: bmp, data: pngBytes, contentKey: "unexpected"}, nil
		})
		waiterErr <- err
	}()
	// 轮询等待第二条协程已挂到 pending，再触发 panic。
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		cache.mu.Lock()
		p := cache.pending[panicKey]
		waiters := 0
		if p != nil {
			waiters = p.waiters
		}
		cache.mu.Unlock()
		if waiters > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(release)

	select {
	case rec := <-panicDone:
		if rec == nil {
			t.Fatal("期望原始调用正常向上传播 panic")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("panic 协程未结束")
	}
	select {
	case err := <-waiterErr:
		if err == nil {
			t.Fatal("等待协程在 fetch panic 后应收到错误而非空值")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fetch panic 后等待协程永久阻塞")
	}
	cache.mu.Lock()
	pendingLen := len(cache.pending)
	cache.mu.Unlock()
	if pendingLen != 0 {
		t.Fatalf("panic 后应清理 pending，当前 len=%d", pendingLen)
	}

	// 2. clear() 递增代际 gen，清池前在途请求完成后不得污染清空后的 entries。
	genKey := docImageCacheKey{backend: "b", target: "/stale.png", version: "v1"}
	genStarted := make(chan struct{})
	genRelease := make(chan struct{})
	genDone := make(chan error, 1)
	go func() {
		_, err := cache.load(genKey, func() (docImageCacheEntry, error) {
			close(genStarted)
			<-genRelease
			return docImageCacheEntry{src: bmp, data: pngBytes, contentKey: "stale"}, nil
		})
		genDone <- err
	}()
	<-genStarted
	cache.clear()
	close(genRelease)

	select {
	case err := <-genDone:
		if err != nil {
			t.Fatalf("clear 期间在途请求返回错误：%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clear 期间在途请求未完成")
	}
	if _, ok := cache.get(genKey); ok {
		t.Fatal("clear() 之前的在途加载结果不应写回清空后的缓存")
	}
}

type blockingDownloadFiles struct {
	*hubtest.Devices
	started  chan struct{}
	canceled chan error
}

func (b *blockingDownloadFiles) Download(ctx context.Context, _ sshlink.Host, _, _ string, _ io.Writer, _ int64, _ func(int64)) (int64, error) {
	select {
	case <-b.started:
	default:
		close(b.started)
	}
	<-ctx.Done()
	b.canceled <- ctx.Err()
	return 0, ctx.Err()
}

func TestWebPreviewCloseCancelsInFlightMediaDownload(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	files := &blockingDownloadFiles{
		Devices:  d,
		started:  make(chan struct{}),
		canceled: make(chan error, 1),
	}
	var uiMu sync.Mutex
	post := func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	h := hub.New(s, hub.Ports{Conn: d, Files: files, SSHConfig: d}, func(fn func()) { fn() }, post)
	h.SearchDelay = 0
	hubfix.ServeChats(d, nil)
	hosts := hubfix.AddHosts(t, h, d, "box")
	h.Start()

	var wg sync.WaitGroup
	t.Cleanup(wg.Wait)
	a := New(h, func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}, post, time.Now, nil, &uitest.System{}, t.TempDir())
	p := &chatPane{src: &hub.Chat{Backend: hosts[0].ID}}
	wp := &webPreview{
		kind:    previewKindVideo,
		name:    "big-video.mp4",
		path:    "/home/box/big-video.mp4",
		size:    mediaStreamThreshold + 1024,
		backend: hosts[0].ID,
	}
	p.pages.stack = append(p.pages.stack, subpage{web: wp})

	uiMu.Lock()
	a.loadWebPreview(p, wp)
	uiMu.Unlock()
	select {
	case <-files.started:
	case <-time.After(2 * time.Second):
		t.Fatal("大媒体预览未触发 Download")
	}

	uiMu.Lock()
	wp.close()
	canceledCleared := wp.loadCancel == nil
	uiMu.Unlock()
	if !canceledCleared {
		t.Fatal("wp.close() 后 loadCancel 应清空")
	}
	select {
	case err := <-files.canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("关闭预览后下载 context 错误 = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("关闭大媒体预览未取消在途下载")
	}
	wg.Wait()
}

func TestBinaryDirectOpenExcludesAPKMime(t *testing.T) {
	// 1. 直接验证 canDirectOpenFile 扩展名与 MIME（含带分号参数）拦截逻辑。
	for _, tc := range []struct {
		name, mime string
		want       bool
	}{
		{"app.apk", "", false},
		{"APP.APK", "application/octet-stream", false},
		{"payload.bin", "application/vnd.android.package-archive", false},
		{"payload.bin", "Application/VND.Android.Package-Archive; charset=binary", false},
		{"report.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", true},
		{"raw.bin", "", true},
		{"setup.EXE", "", false},
		{"run.bat. ", "", false},
		{"link.lnk", "", false},
	} {
		if got := canDirectOpenFile(tc.name, tc.mime); got != tc.want {
			t.Fatalf("canDirectOpenFile(%q, %q) = %v, want %v", tc.name, tc.mime, got, tc.want)
		}
	}

	// 2. probeFile 与压缩包条目在扩展名非 .apk 但 MIME 为 APK 时，均只提供「另存为」。
	f := newChatFixture(t)
	f.newChat(t)
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		p := c.Str("path")
		if p == "/home/box/bundle.zip" {
			return json.Marshal(coreapi.FileStat{
				Path: p,
				Name: "bundle.zip",
				Size: 4096,
				Kind: coreapi.ArtifactArchive,
				Mime: "application/zip",
			})
		}
		return json.Marshal(coreapi.FileStat{
			Path: p,
			Name: "renamed-installer.bin",
			Size: 1024,
			Kind: coreapi.ArtifactBinary,
			Mime: "application/vnd.android.package-archive; charset=binary",
		})
	})
	f.devices.Handle("files.archive_ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return json.Marshal(coreapi.ArchiveListing{
			Path:   "/home/box/bundle.zip",
			Format: "zip",
			Total:  1,
			Entries: []coreapi.ArchiveEntry{
				{Path: "dist/payload.bin", Size: 2048, Kind: coreapi.ArtifactBinary, Mime: "application/vnd.android.package-archive"},
			},
		})
	})

	tester.Update(f.tt, func() { f.app.openFileLink(f.app.pane, "/home/box/renamed-installer.bin") })
	waitFor(t, f, func() bool { return f.shows("renamed-installer.bin") })
	f.see(t, locales.PreviewSaveAs())
	if slices.Contains(f.tt.Texts(), locales.PreviewOpenDirect()) {
		t.Fatalf("APK MIME 远端文件不应提供「直接打开」：%v", f.tt.Texts())
	}
	f.click(t, locales.CommonCancel())
	f.tt.Frame()

	tester.Update(f.tt, func() { f.app.openFileLink(f.app.pane, "/home/box/bundle.zip") })
	waitFor(t, f, func() bool { return f.shows("payload.bin") })
	f.click(t, "payload.bin")
	waitFor(t, f, func() bool { return f.shows(locales.PreviewDownloadTitle()) })
	f.see(t, locales.PreviewSaveAs())
	if slices.Contains(f.tt.Texts(), locales.PreviewOpenDirect()) {
		t.Fatalf("压缩包内 APK MIME 条目不应提供「直接打开」：%v", f.tt.Texts())
	}
	f.click(t, locales.CommonCancel())
}

func TestOpenInMemoryWebPreviewHandlesNilPaneSrc(t *testing.T) {
	a := &Page{
		newWebView: func(opts mygo.WebViewOptions) (previewWebView, error) {
			return &fakePreviewWebView{opts: opts}, nil
		},
		post: func(fn func()) { fn() },
	}
	tt := tester.New(t, func() { ui.Box() }, 400, 300)
	p := &chatPane{} // p.src == nil
	tester.Update(tt, func() {
		a.openInMemoryWebPreview(p, nil, "box-backend", coreapi.ArtifactHTML, "index.html", []byte("<h1>hi</h1>"), nil)
		a.openInMemoryWebPreview(p, nil, "", coreapi.ArtifactPDF, "doc.pdf", []byte("%PDF-1.4"), nil)
	})
	if len(p.pages.stack) != 2 || p.pages.stack[0].web == nil || p.pages.stack[1].web == nil {
		t.Fatalf("p.src 为 nil 时未正常压入内存网页预览：%v", p.pages.stack)
	}
	if p.pages.stack[0].web.backend != "box-backend" {
		t.Fatalf("wp.backend = %q, want box-backend", p.pages.stack[0].web.backend)
	}
	if p.pages.stack[1].web.backend != "" {
		t.Fatalf("backend 与 p.src 均为空时状态异常：%q", p.pages.stack[1].web.backend)
	}
	p.pages.stack[0].web.close()
	p.pages.stack[1].web.close()
}

func TestDocImageScopeResolve(t *testing.T) {
	doc := docImageScope{docPath: "/w/docs/a.md", cwd: "/w", home: "/home/u"}
	card := docImageScope{cwd: "/w", home: "/home/u"}
	sealed := docImageScope{cwd: "/w", home: "/home/u", inArchive: true}
	for _, tc := range []struct {
		scope  docImageScope
		raw    string
		want   string
		remote bool
	}{
		{doc, "img/a%20b.png", "/w/docs/img/a b.png", false},
		{doc, "~/x.png", "/home/u/x.png", false},
		{doc, "file:///srv/x.png", "/srv/x.png", false},
		{doc, "HTTPS://x.test/a%20b.png", "HTTPS://x.test/a%20b.png", true},
		{doc, "ftp://x.test/a.png", "", false},
		{card, "img/a.png", "/w/img/a.png", false},
		{sealed, "img/a.png", "", false},
		{sealed, "/etc/a.png", "", false},
	} {
		if got, remote := tc.scope.resolve(tc.raw); got != tc.want || remote != tc.remote {
			t.Errorf("%q → %q %v，应为 %q %v", tc.raw, got, remote, tc.want, tc.remote)
		}
	}
}

func TestDocImagesReloadPerOpenAndRespectRemoteSetting(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.devices.DownloadFiles = map[string][]byte{"/w/a.png": makeTinyPNG(t)}
	p := f.app.pane
	if _, err := f.app.loadDocImages(p, f.app.newDocImageScope(p, "/w/a.md", nil))("a.png"); err != nil {
		t.Fatal(err)
	}
	delete(f.devices.DownloadFiles, "/w/a.png")
	if _, err := f.app.loadDocImages(p, f.app.newDocImageScope(p, "/w/a.md", nil))("a.png"); err == nil {
		t.Error("重新载入文档后还在用旧图")
	}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Write(makeTinyPNG(t))
	}))
	t.Cleanup(srv.Close)
	load := f.app.loadDocImages(p, f.app.newDocImageScope(p, "/w/a.md", nil))
	if _, err := load(srv.URL + "/a.png"); err == nil || hits != 0 {
		t.Errorf("没开自动加载也取了网络图：%d 次，%v", hits, err)
	}
}

func TestLocalFileName(t *testing.T) {
	for name, want := range map[string]string{
		"/a/报告.pdf": "报告.pdf", "a:b?.txt": "a_b_.txt", "x.exe. ": "x.exe", "con.txt": "_con.txt", "COM1": "_COM1", "...": "file",
	} {
		if got := localFileName(name); got != want {
			t.Errorf("%q → %q，应为 %q", name, got, want)
		}
	}
}

func TestCSVTableRaggedAndTooWide(t *testing.T) {
	tbl := parseCSVTable("a.csv", "h\n1,2,3\n4\n")
	if len(tbl.headers) != 3 || len(tbl.colWidths) != 3 || len(tbl.rows) != 2 || len(tbl.rows[1].cells) != 1 {
		t.Fatalf("长短不一的表 = %+v", tbl)
	}
	if parseCSVTable("a.csv", strings.Repeat(",", csvMaxColumns)+"\n1\n") != nil {
		t.Fatal("列太多时不应给表格视图")
	}
}

func TestArchiveEntryOpensOnceAndOnlyWhileShown(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.devices.ArchiveEntries = map[string]map[string][]byte{"/w/a.zip": {"a.txt": []byte("hi")}}
	p := f.app.pane
	ar := &archivePreview{name: "a.zip", path: "/w/a.zip", backend: p.src.Backend, openDirs: map[string]bool{}}
	entry := coreapi.ArchiveEntry{Path: "a.txt", Size: 2, Kind: coreapi.ArtifactText}
	stack := func() int { return len(p.pages.stack) }
	tester.Update(f.tt, func() {
		p.pages.stack = []subpage{{archive: ar}}
		f.app.openArchiveEntry(p, nil, ar, entry)
		f.app.openArchiveEntry(p, nil, ar, entry)
	})
	waitFor(t, f, func() bool { return !ar.busy })
	if stack() != 2 {
		t.Fatalf("连点两次打开了 %d 页", stack()-1)
	}
	tester.Update(f.tt, func() {
		p.pages.stack = p.pages.stack[:1]
		f.app.openArchiveEntry(p, nil, ar, entry)
		p.pages.stack = nil
	})
	waitFor(t, f, func() bool { return !ar.busy })
	if stack() != 0 {
		t.Fatal("返回之后又弹出了条目")
	}
}
