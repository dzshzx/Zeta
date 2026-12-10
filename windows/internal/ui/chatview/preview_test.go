package chatview

import (
	"image"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// previewScene 是预览图里的一个场景：先把条目摆上，prepare 在画之前点开些东西。
type previewScene struct {
	name    string
	items   func(t *testing.T) []items.Item
	earlier Earlier
	prepare func(t *testing.T, tt *ui.Tester)
	// find 不空时在对话里查它（查找栏在聊天页上，这里只画命中的高亮）。
	find string
}

// userMarkdownItems：用户消息里写了 Markdown，气泡照输入框的样子着色。
func userMarkdownItems(t *testing.T) []items.Item {
	user := "README 里还是 `./gradlew`，统一换成 `tools/gradle`，**别动** CLAUDE.md\n- 改完跑一遍 `tools/shots Chat`\n- 顺便看看 *docs/* 要不要同步"
	answer := "改好了：`README.md` 第 12 行换成了 `tools/gradle :app:assembleDebug`，CLAUDE.md 没动。"
	return decodeItems(t, `[{"kind":"user","id":"u1","text":`+quote(user)+`},{"kind":"answer","id":"a1","text":`+quote(answer)+`}]`)
}

func previewScenes(t *testing.T) []previewScene {
	fixtures := helperFixtures(t)
	scenes := []previewScene{
		{name: "demo", items: demoItems},
		{name: "demo-expanded", items: demoItems, prepare: func(t *testing.T, tt *ui.Tester) {
			mustClick(t, tt, "已完成 5 个步骤")
			mustClick(t, tt, "跑配置包的测试")
			mustClick(t, tt, "读取 screenshot.png")
		}},
		{name: "many-edits", items: func(t *testing.T) []items.Item { return manyEdits(t, 5) }},
		{name: "answer-images", items: answerImageItems},
		{name: "math", items: mathItems},
		{name: "peer", items: peerItems},
		{name: "user-markdown", items: userMarkdownItems},
		{name: "user-markdown-find", items: userMarkdownItems, find: "gradle"},
		{name: "earlier", items: func(*testing.T) []items.Item { return longConversation("", 2) }, earlier: Earlier{Skipped: 120}},
		{name: "earlier-loading", items: func(*testing.T) []items.Item { return longConversation("", 2) }, earlier: Earlier{Skipped: 120, Loading: true}},
		{name: "work-thinking-preview", items: workThinkingPreviewItems},
	}
	for name, list := range fixtures {
		scenes = append(scenes, previewScene{name: "helper-" + name, items: func(*testing.T) []items.Item { return list }})
	}
	return scenes
}

func mustClick(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	if err := tt.Click(text); err != nil {
		t.Fatalf("点 %q：%v；屏上的字：%q", text, err, tt.Texts())
	}
}

// TestPreviews 把各场景画成 PNG（简体中文浅色、深色，英文浅色）写到 $ZETA_PREVIEW_DIR，人工看样子（不做像素比对）。
// 没设这个变量时每个场景只按浅色中文摆一遍、不画。
func TestPreviews(t *testing.T) {
	dir := uitest.PreviewDir(t)
	shot := testPNG(t, 640, 400)
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	for _, scene := range previewScenes(t) {
		for _, look := range uitest.PreviewLooks(dir) {
			i18n.SetLocaleFunc(nil) // 按源语言的文字点开，画之前再换语言
			ch := New()
			ch.LoadImage = func(file, ref string, maxEdge, minEdge int) ([]byte, error) { return shot, nil }
			ch.LoadMarkdownImage = func(string) ([]byte, error) { return shot, nil }
			ch.LoadEarlier = func() {}
			ch.Earlier = scene.earlier
			ch.SetItems(scene.items(t))
			ch.SetFind(scene.find)
			tt := newTester(ch, 960, 1500, look.Dark)
			settleImages(ch, tt)
			if scene.prepare != nil {
				scene.prepare(t, tt)
				settleImages(ch, tt)
			}
			if look.Lang != "zh-Hans" {
				i18n.SetLocaleFunc(func() string { return look.Lang })
				tt.SetLocale(look.Lang)
				tt.Frame()
			}
			uitest.SavePreview(t, dir, scene.name+"-"+look.Suffix()+".png", func() image.Image { return tt.Image() })
		}
	}
}

// answerImageItems：一条长的用户消息（带三张图），回答里引用了两张主机上的图和一张网络图。
func answerImageItems(t *testing.T) []items.Item {
	return decodeItems(t, `[
		{"kind":"user","id":"u","text":"把这三张截图里的门店数据整理成区域汇总表和蚌马区域的明细表，做成两张样图给我看看，字号要能在手机上看清。",
			"images":[{"kind":"session","file":"/s.jsonl","ref":"1"},{"kind":"session","file":"/s.jsonl","ref":"2"},{"kind":"session","file":"/s.jsonl","ref":"3"}]},
		{"kind":"answer","id":"a","text":"样图出来了，用的是今天上午的数据：\n\n![区域汇总样图](/tmp/p/page-0.png)\n\n![蚌马区域样图](out/page-4.png)\n\n**改了什么：** 字号放大到 14。\n\n![参考](https://example.com/ref.png)",
			"answer_images":{"text":"样图出来了，用的是今天上午的数据：\n\n**改了什么：** 字号放大到 14。","groups":[
				[{"kind":"file","path":"/tmp/p/page-0.png"},{"kind":"file","path":"/w/out/page-4.png"}],
				[{"kind":"remote","url":"https://example.com/ref.png"}]
			]}}
	]`)
}

// workThinkingPreviewItems：折叠的思考单步与多步工作卡在思考进行中展示动态单行摘要。
func workThinkingPreviewItems(t *testing.T) []items.Item {
	return decodeItems(t, `[
		{"kind":"user","id":"u1","text":"帮我排查三模式忙态发送的排队状态"},
		{"kind":"work","id":"w1","steps":[
			{"kind":"thinking","id":"th1","text":"## **检查状态同步**\n已确认消息结构与协议字段。正在核对 Codex 与 Antigravity 的不可撤回队列交互逻辑。","running":true}
		]},
		{"kind":"user","id":"u2","text":"继续检查多步工作组在思考阶段的标题表现"},
		{"kind":"work","id":"w2","steps":[
			{"kind":"tool","id":"t1","name":"Read","input":{"file_path":"/work/project/work.go"},"status":"success","result":"package chatview"},
			{"kind":"thinking","id":"th2","text":"Checking bridge state. Evaluating the immediate interruption path.","running":true}
		]}
	]`)
}
