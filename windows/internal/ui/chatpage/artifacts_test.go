package chatpage

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const artifactsStateJSON = `"process":true,"artifacts":[
	{"name":"mockup_android.png","path":"/brain/s1/mockup_android.png","kind":"image","group":"image","size":368771,"updatedAt":"2026-11-29T05:10:45Z",
		"image":{"kind":"session","file":"/brain/s1/transcript.jsonl","ref":"agy-artifact:mockup_android.png"}},
	{"name":"mockup_windows.png","kind":"image","group":"image","size":512904,"updatedAt":"2026-11-29T05:12:51Z",
		"image":{"kind":"session","file":"/brain/s1/transcript.jsonl","ref":"agy-artifact:mockup_windows.png"}},
	{"name":"implementation_plan.md","path":"/brain/s1/implementation_plan.md","kind":"markdown","group":"document","summary":"产物页改成整页列表","size":6420,"updatedAt":"2026-11-29T05:10:45Z",
		"preview":"# 产物页改版\n\n产物入口收进顶栏的对话菜单，点开是一整页。\n\n## 要改的地方\n\n1. 图片排成按比例的大图，点开看大图\n2. 文档卡片露出正文开头\n3. 认不出的文件缩成小标签"},
	{"name":"task.md","kind":"markdown","group":"document","size":1180,"updatedAt":"2026-11-29T05:11:02Z",
		"preview":"# 任务\n\n- [x] 核心按内容认产物的种类\n- [x] 手机版产物页\n- [ ] 桌面版产物页"},
	{"name":"build.log","kind":"text","group":"document","size":48300,"updatedAt":"2026-11-29T05:10:45Z",
		"preview":"09:00:01  compile step 1\n09:00:02  compile step 2\n09:00:03  compile step 3\n09:00:04  compile step 4\n09:00:05  compile step 5\n09:00:06  compile step 6\n09:00:07  compile step 7\n09:00:08  compile step 8\n09:00:09  compile step 9\n09:00:10  compile step 10"},
	{"name":"trace.perfetto","path":"/brain/s1/trace.perfetto","kind":"binary","group":"other","size":2310000,"updatedAt":"2026-11-29T05:10:45Z"}]`

const artifactPlan = "# 产物页改版\n\n产物入口收进顶栏的对话菜单，点开是一整页，正文始终按页面宽度自动折行。\n\n## 要改的地方\n\n" +
	"1. 图片排成缩略图，点开看大图\n2. 文档点开按 **Markdown** 显示\n3. 认不出的文件只列名字\n\n" +
	"| 情形 | 期望 |\n| --- | --- |\n| 两张图片 | 都能看到缩略图 |\n| 长文档 | 滚动不卡 |\n\n" +
	"```go\nfunc artifactLongLineExample(name string) string { return \"artifact-preview-long-code-line-for-wrap-toggle:\" + name }\n```\n"

func (f *chatFixture) openArtifactsPage(t *testing.T) {
	t.Helper()
	f.newChat(t)
	shot := picture(160, 100, color.NRGBA{R: 70, G: 120, B: 210, A: 255}, color.NRGBA{R: 230, G: 170, B: 90, A: 255})
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return hubtest.PNG(shot)
	})
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method != "conv.artifact_read" {
			return nil, nil
		}
		switch c.Str("name") {
		case "implementation_plan.md":
			return json.Marshal(map[string]any{"name": c.Str("name"), "kind": "markdown", "content": artifactPlan, "size": 6420})
		case "build.log":
			return json.Marshal(map[string]any{"name": c.Str("name"), "kind": "text", "content": "09:00:01 compile step 1\n09:00:02 compile step 2", "size": 48300, "truncated": true})
		}
		return nil, hubtest.Refuse("没有这份产物", "errFailed")
	})
	f.push(artifactsStateJSON)
	f.click(t, "对话操作")
	f.clickMenuItem(t, "产物（6）")
	// 等两张异步缩略图都解码并完成折行排版，避免后续滚到底部后缩略图才落位把底部文件标签顶出视口。
	waitFor(t, f, func() bool {
		return slices.Contains(f.tt.Texts(), "mockup_android.png") && len(uitest.ImageBounds(f.tt)) == 2
	})
	f.tt.Frame()
}

func TestArtifactsPageGroupsAndPreviews(t *testing.T) {
	f := newChatFixture(t)
	f.openArtifactsPage(t)
	f.see(t, "对话产物", "mockup_android.png", "mockup_windows.png", "implementation_plan.md", "产物页改版", "task.md", "桌面版产物页",
		"build.log", "无法在此预览的文件", "trace.perfetto")
	for _, gone := range []string{"文档", "其他文件"} {
		if slices.Contains(f.tt.Texts(), gone) {
			t.Errorf("页面不该再有分组标题 %q", gone)
		}
	}
	if got := f.sent("conv.artifact_read"); len(got) != 0 {
		t.Fatalf("打开产物页不该读正文：%v", got)
	}

	f.click(t, "implementation_plan.md")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "要改的地方") })
	if got := f.sent("conv.artifact_read"); len(got) != 1 || !strings.Contains(got[0], `"name":"implementation_plan.md"`) {
		t.Fatalf("conv.artifact_read：%v", got)
	}
	f.tt.SetClipboard("")
	f.click(t, "复制路径")
	if got := f.tt.Clipboard(); got != "/brain/s1/implementation_plan.md" {
		t.Fatalf("文档详情页复制路径 = %q", got)
	}
	const plan = "implementation_plan.md"
	f.devices.DownloadFiles = map[string][]byte{"/brain/s1/" + plan: []byte(artifactPlan)}
	dir := t.TempDir()
	testSystem(f.app).PickSave = func(title, name string, filters []mygo.FileFilter) (string, error) {
		return filepath.Join(dir, name), nil
	}
	f.click(t, locales.PreviewSaveToLocal())
	dest := filepath.Join(dir, plan)
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), locales.PreviewSaved(dest)) })
	if data, err := os.ReadFile(dest); err != nil || string(data) != artifactPlan {
		t.Fatalf("产物文档保存到本地：%q %v", data, err)
	}
	f.click(t, "返回")
	// 保存和复制后的通知占着窗口底部，等它们从测试窗口消失再操作文件标签。
	f.tt.MoveTo(ui.Point{X: 20, Y: 20})
	f.tt.Advance(5 * time.Second)
	f.notSee(t, locales.PreviewSaved(dest))

	// 右键「其他文件」标签保留复制路径；左键点击改为弹出确认下载到本地弹窗。
	f.tt.SetClipboard("")
	// 窄工作区把文档改为单列，滚到底部后仍可对文件标签操作。
	f.tt.Scroll(ui.Point{X: 1100, Y: 500}, 0, 1400)
	f.tt.Frame()
	f.menu(t, "trace.perfetto", "复制路径")
	if got := f.tt.Clipboard(); got != "/brain/s1/trace.perfetto" {
		t.Fatalf("不可预览产物右键复制路径 = %q", got)
	}
	f.menu(t, "trace.perfetto", locales.ChatCopyFileName())
	if got := f.tt.Clipboard(); got != "trace.perfetto" {
		t.Fatalf("不可预览产物右键复制文件名 = %q", got)
	}
	f.click(t, "trace.perfetto")
	f.see(t, locales.PreviewDownloadTitle(), "/brain/s1/trace.perfetto", "2.31 MB", locales.PreviewSaveAs(), locales.PreviewOpenDirect())
	f.click(t, locales.CommonCancel())
	f.tt.Frame()
	if slices.Contains(f.tt.Texts(), locales.PreviewDownloadTitle()) {
		t.Fatal("取消后下载确认弹窗未关闭")
	}

	f.click(t, "build.log")
	waitFor(t, f, func() bool {
		doc := f.app.pane.ws.current().top().doc
		return doc != nil && doc.code.state != nil && strings.Contains(doc.code.state.Buffer.String(), "compile step 2")
	})
	f.see(t, "内容较长，只显示了前 512 KiB（共 48.3 KB）")
	f.click(t, "返回")
	f.tt.Key(ui.Cmd, ui.KeyW)
	f.tt.Frame()
	if _, ok := f.tt.AccessNamed("产物（6）"); ok {
		t.Error("输入栏不该再有产物按钮")
	}
}

func TestArtifactDocumentCopyAndWrap(t *testing.T) {
	f := newChatFixture(t)
	f.openArtifactsPage(t)
	f.click(t, "implementation_plan.md")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "要改的地方") })

	f.click(t, "复制全文")
	if f.tt.Clipboard() != artifactPlan {
		t.Errorf("复制全文 = %q，期望 %q", f.tt.Clipboard(), artifactPlan)
	}

	wrappedBox, ok := f.tt.AccessNamed("代码")
	if !ok {
		t.Fatal("找不到代码块")
	}
	f.click(t, "取消折行")
	f.tt.Frame()
	if f.hub.Settings().WrapLines() {
		t.Fatal("产物页取消折行后全局设置应持久变为 false")
	}
	unwrappedBox, ok := f.tt.AccessNamed("代码")
	if !ok {
		t.Fatal("取消折行后找不到代码块")
	}
	if unwrappedBox.Bounds.H >= wrappedBox.Bounds.H {
		t.Errorf("取消自动折行后代码块高度应变小：折行时 %v，不折行时 %v", wrappedBox.Bounds.H, unwrappedBox.Bounds.H)
	}
	f.click(t, "自动折行")
	f.tt.Frame()
	if !f.hub.Settings().WrapLines() {
		t.Fatal("产物页开启折行后全局设置应持久变为 true")
	}
	restoredBox, ok := f.tt.AccessNamed("代码")
	if !ok {
		t.Fatal("重新折行后找不到代码块")
	}
	if restoredBox.Bounds.H != wrappedBox.Bounds.H {
		t.Errorf("重新开启折行后高度应恢复：期望 %v，实际 %v", wrappedBox.Bounds.H, restoredBox.Bounds.H)
	}
}

func TestArtifactDocumentLoadFailureRetry(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	failRead := true
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method != "conv.artifact_read" {
			return nil, nil
		}
		if failRead {
			return nil, hubtest.Refuse("暂时读不到产物", "errFailed")
		}
		return json.Marshal(map[string]any{"name": c.Str("name"), "kind": "markdown", "content": artifactPlan, "size": 6420})
	})
	f.push(artifactsStateJSON)
	f.click(t, "对话操作")
	f.clickMenuItem(t, "产物（6）")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "implementation_plan.md") })

	f.click(t, "implementation_plan.md")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "重试") })
	failRead = false
	f.click(t, "重试")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "要改的地方") })
	if got := f.sent("conv.artifact_read"); len(got) != 2 {
		t.Fatalf("重试后 conv.artifact_read 次数 = %d，期望 2", len(got))
	}
	f.click(t, "返回")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "对话产物") })
}

func TestArtifactGroupsFollowCore(t *testing.T) {
	shot := &coreapi.ArtifactImageRef{Kind: "session", File: "/brain/s1/transcript.jsonl", Ref: "agy-artifact:shot.png"}
	images, docs, others := artifactGroups([]coreapi.ArtifactInfo{
		{Name: "b.md", Kind: coreapi.ArtifactMarkdown, Group: coreapi.ArtifactGroupDocument},
		{Name: "shot.png", Kind: coreapi.ArtifactImage, Group: coreapi.ArtifactGroupImage, Image: shot},
		{Name: "a.log", Kind: coreapi.ArtifactText, Group: coreapi.ArtifactGroupDocument},
		{Name: "lost.png", Kind: coreapi.ArtifactImage, Group: coreapi.ArtifactGroupImage},
		{Name: "new.kind", Kind: coreapi.ArtifactText, Group: "table"},
		{Name: "dump.bin", Kind: coreapi.ArtifactBinary, Group: coreapi.ArtifactGroupOther},
	})
	names := func(list []coreapi.ArtifactInfo) []string {
		out := make([]string, len(list))
		for i, a := range list {
			out[i] = a.Name
		}
		return out
	}
	for _, c := range []struct {
		group     string
		got, want []string
	}{
		{"图片", names(images), []string{"shot.png"}},
		{"文档", names(docs), []string{"b.md", "a.log"}},
		{"其余", names(others), []string{"lost.png", "new.kind", "dump.bin"}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s = %v，应为 %v", c.group, c.got, c.want)
		}
	}
}

// 打开产物页时按 TileMinEdge / TileMaxEdge 取缩略图，Aspect 与 Tile 共用同一缓存键、每张图只取一次。
func TestArtifactsImageRequestsMinAndMaxEdgeOnce(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	shot := picture(60, 130, color.NRGBA{R: 70, G: 120, B: 210, A: 255}, color.NRGBA{R: 230, G: 170, B: 90, A: 255})
	type req struct{ min, max any }
	var mu sync.Mutex
	got := map[string][]req{}
	f.devices.Handle("sessions.image", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		got[c.Str("ref")] = append(got[c.Str("ref")], req{c.Params["min_edge"], c.Params["max_edge"]})
		mu.Unlock()
		return hubtest.PNG(shot)
	})
	f.push(artifactsStateJSON)
	f.click(t, "对话操作")
	f.clickMenuItem(t, "产物（6）")
	waitFor(t, f, func() bool {
		return slices.Contains(f.tt.Texts(), "mockup_android.png") && len(uitest.ImageBounds(f.tt)) == 2
	})
	f.tt.Frame()
	mu.Lock()
	defer mu.Unlock()
	for _, ref := range []string{"agy-artifact:mockup_android.png", "agy-artifact:mockup_windows.png"} {
		reqs := got[ref]
		if len(reqs) != 1 || reqs[0] != (req{min: 600, max: 1800}) {
			t.Errorf("%s 取图参数 = %+v，期望只取一次 {min:600 max:1800}", ref, reqs)
		}
	}
}

func TestArtifactsPageHTMLPDFAndSVG(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	htmlBytes := []byte("<html><head><title>Coverage Summary</title></head><body><h1>OK</h1></body></html>")
	pdfBytes := []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF")
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="160" height="120" viewBox="0 0 160 120"><rect width="160" height="120" fill="#16a34a"/></svg>`)
	f.devices.DownloadFiles = map[string][]byte{
		"/brain/s1/report.html": htmlBytes,
		"/brain/s1/spec.pdf":    pdfBytes,
	}
	f.devices.Handle("sessions.image", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		return hubtest.JSON(map[string]any{"media_type": "image/svg+xml", "data": svgBytes})
	})

	const extraArtifacts = `"process":true,"artifacts":[
		{"name":"diagram.svg","path":"/brain/s1/diagram.svg","kind":"svg","group":"image","size":160,"updatedAt":"2026-11-29T05:10:45Z",
			"image":{"kind":"session","file":"/brain/s1/transcript.jsonl","ref":"agy-artifact:diagram.svg"}},
		{"name":"report.html","path":"/brain/s1/report.html","kind":"html","group":"document","summary":"Line and branch report","size":2048,"updatedAt":"2026-11-29T05:11:00Z",
			"preview":"Coverage Summary"},
		{"name":"spec.pdf","path":"/brain/s1/spec.pdf","kind":"pdf","group":"document","size":4096,"updatedAt":"2026-11-29T05:12:00Z"}
	]`
	f.push(extraArtifacts)
	f.click(t, "对话操作")
	f.clickMenuItem(t, "产物（3）")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "diagram.svg") })

	// HTML 与 PDF 卡片应展示对应格式标签、提取标题与大小提示。
	f.see(t, "HTML", "Coverage Summary", "Line and branch report", "PDF", "spec.pdf", "4.1 KB")

	// 点 HTML 卡片进入 HTML 预览子页。
	f.click(t, "report.html")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), locales.PreviewModeSource()) })
	f.see(t, "report.html", locales.PreviewModeRender(), locales.PreviewModeSource())
	f.click(t, "返回")

	// 点 PDF 卡片进入 PDF 预览子页（展示文件名与大小）。
	f.click(t, "spec.pdf")
	waitFor(t, f, func() bool {
		return slices.Contains(f.tt.Texts(), "4.1 KB") && slices.Contains(f.tt.Texts(), locales.PreviewSaveToLocal())
	})
	f.click(t, "返回")

	// 点 SVG 产物缩略图进入看大图（Viewer）。
	f.tt.Frame()
	f.click(t, "diagram.svg")
	waitFor(t, f, func() bool { return f.app.viewer != nil })
	f.tt.Key(0, ui.KeyEscape)
}
