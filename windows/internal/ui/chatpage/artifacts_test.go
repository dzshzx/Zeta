package chatpage

import (
	"encoding/json"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
)

// artifactsStateJSON 是带产物的对话状态：两张图片、两份 Markdown、一份文字（都带正文开头的预览）、一个认不出的文件。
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

// openArtifactsPage 摆出带产物的对话，在顶栏的对话菜单里点「产物」；读正文的请求照 name 答。
func (f *chatFixture) openArtifactsPage(t *testing.T) {
	t.Helper()
	f.newChat(t)
	shot := picture(1600, 1000, color.NRGBA{R: 70, G: 120, B: 210, A: 255}, color.NRGBA{R: 230, G: 170, B: 90, A: 255})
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
	f.clickMenuItem(t, "产物 (6)")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "mockup_android.png") })
}

// 产物入口在顶栏的对话菜单里，输入栏不放按钮；页面不分组：图片上压着文件名，文档卡片露出清单带来的正文开头（不另读正文），
// 认不出的文件是末尾的小标签；文档点开才读正文，图片不当文字读。
func TestArtifactsPageGroupsAndPreviews(t *testing.T) {
	f := newChatFixture(t)
	f.openArtifactsPage(t)
	f.see(t, "对话产物", "mockup_android.png", "mockup_windows.png", "implementation_plan.md", "产物页改版", "task.md", "桌面版产物页",
		"build.log", "不能在这里预览的文件", "trace.perfetto")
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
	f.click(t, "返回")

	f.tt.SetClipboard("")
	f.click(t, "trace.perfetto")
	if got := f.tt.Clipboard(); got != "/brain/s1/trace.perfetto" {
		t.Fatalf("不可预览产物点击复制路径 = %q", got)
	}

	f.click(t, "build.log")
	waitFor(t, f, func() bool {
		return slices.ContainsFunc(f.tt.Texts(), func(s string) bool { return strings.Contains(s, "compile step 2") })
	})
	f.see(t, "内容较长，只显示了前 512 KiB（共 48.3 KB）")
	f.click(t, "返回")
	f.click(t, "返回")
	if _, ok := f.tt.Access("产物 (6)"); ok {
		t.Error("输入栏不该再有产物按钮")
	}
}

// 文档产物页支持一键复制全文与代码块折行切换：开启折行后代码块高度变大且保持完整圆角框，取消后恢复。
func TestArtifactDocumentCopyAndWrap(t *testing.T) {
	f := newChatFixture(t)
	f.openArtifactsPage(t)
	f.click(t, "implementation_plan.md")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "要改的地方") })

	f.click(t, "复制全文")
	if f.tt.Clipboard() != artifactPlan {
		t.Errorf("复制全文 = %q，期望 %q", f.tt.Clipboard(), artifactPlan)
	}

	beforeBox, ok := f.tt.Access("代码")
	if !ok {
		t.Fatal("找不到代码块")
	}
	f.click(t, "自动折行")
	f.tt.Frame()
	afterBox, ok := f.tt.Access("代码")
	if !ok {
		t.Fatal("折行后找不到代码块")
	}
	if afterBox.Bounds.H <= beforeBox.Bounds.H {
		t.Errorf("开启自动折行后代码块高度应变大：前 %v，后 %v", beforeBox.Bounds.H, afterBox.Bounds.H)
	}
	f.click(t, "取消折行")
	f.tt.Frame()
	restoredBox, ok := f.tt.Access("代码")
	if !ok {
		t.Fatal("取消折行后找不到代码块")
	}
	if restoredBox.Bounds.H != beforeBox.Bounds.H {
		t.Errorf("取消折行后高度应恢复：期望 %v，实际 %v", beforeBox.Bounds.H, restoredBox.Bounds.H)
	}
}

// 产物文档读不到时给出重试按钮，点重试在原页面恢复，不重复压栈（返回一次就回到产物列表）。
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
	f.clickMenuItem(t, "产物 (6)")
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

// TestArtifactsPreviews 在设了 ZETA_PREVIEW_DIR 时把对话产物页和点开的 Markdown 画成 PNG（简体中文浅色、深色）。
func TestArtifactsPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	for _, scene := range []struct {
		name string
		open string
		wrap bool
	}{
		{"artifacts-list", "", false},
		{"artifacts-markdown", "implementation_plan.md", false},
		{"artifacts-markdown-wrap", "implementation_plan.md", true},
		{"artifacts-menu", "menu", false},
	} {
		for _, look := range uitest.PreviewLooks(dir, uitest.Looks[:2]...) {
			i18n.SetLocaleFunc(nil)
			f := newChatFixture(t)
			switch scene.open {
			case "menu":
				f.newChat(t)
				f.push(artifactsStateJSON)
				f.click(t, "对话操作")
			case "":
				f.openArtifactsPage(t)
			default:
				f.openArtifactsPage(t)
				f.click(t, scene.open)
				waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "要改的地方") })
				if scene.wrap {
					f.click(t, "自动折行")
					f.tt.Frame()
				}
			}
			look.Speak(t, f.tt)
			f.tt.SetTitleBar(uitest.WindowTitleBar)
			f.tt.SetDark(look.Dark)
			uitest.SettlePreview(f.tt, dir, 2*time.Second)
			f.tt.Frame()
			uitest.SavePreview(t, dir, scene.name+"-"+look.Suffix()+".png", func() image.Image { return uitest.WithCaptionButtons(f.tt.Image(), look.Dark) })
		}
	}
}

// 产物页照核心给的分组分块，组内保持核心给的顺序；认不出的分组、没带位置的图片放进其余。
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
	shot := picture(600, 1300, color.NRGBA{R: 70, G: 120, B: 210, A: 255}, color.NRGBA{R: 230, G: 170, B: 90, A: 255})
	type req struct{ min, max any }
	got := map[string][]req{}
	f.devices.Handle("sessions.image", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		got[c.Str("ref")] = append(got[c.Str("ref")], req{c.Params["min_edge"], c.Params["max_edge"]})
		return hubtest.PNG(shot)
	})
	f.push(artifactsStateJSON)
	f.click(t, "对话操作")
	f.clickMenuItem(t, "产物 (6)")
	waitFor(t, f, func() bool { return slices.Contains(f.tt.Texts(), "mockup_android.png") })
	f.tt.Frame()
	for _, ref := range []string{"agy-artifact:mockup_android.png", "agy-artifact:mockup_windows.png"} {
		reqs := got[ref]
		if len(reqs) != 1 || reqs[0] != (req{min: 600, max: 1800}) {
			t.Errorf("%s 取图参数 = %+v，期望只取一次 {min:600 max:1800}", ref, reqs)
		}
	}
}
