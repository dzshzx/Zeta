package chatpage

import (
	"encoding/json"
	"errors"
	"image/color"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func webClip(plain, markup string, more ...transfer.Representation) transfer.Data {
	return transfer.New(transfer.NewItem(append([]transfer.Representation{
		transfer.Bytes(transfer.Text, []byte(plain)), transfer.Bytes(transfer.HTML, []byte(markup)),
	}, more...)...))
}

func (f *chatFixture) checkSentDraft(t *testing.T, want string) {
	t.Helper()
	var msg struct{ Text string }
	got := f.sent("conv.send")
	if len(got) != 1 || json.Unmarshal([]byte(got[0]), &msg) != nil || msg.Text != want {
		t.Fatalf("发送 %d 次，正文 %q，期望 %q", len(got), msg.Text, want)
	}
}

func TestDraftClipboardAvoidsUnusedFormats(t *testing.T) {
	unused := func(format transfer.Format) transfer.Representation {
		return transfer.Lazy(format, func() ([]byte, error) {
			t.Errorf("不应读取 %q", format)
			return nil, nil
		})
	}
	const src = "**加粗**"
	text := transfer.Bytes(transfer.Text, []byte(src))
	vs := transfer.New(transfer.NewItem(text, transfer.Bytes(vscodeData, []byte("1")), unused(transfer.HTML), unused(transfer.Markdown)))
	if plain, md, html := pasteFormats(vs); plain != src || md != "" || html != "" {
		t.Fatalf("VS Code 粘贴改变了原文 %q %q %q", plain, md, html)
	}
	reply := transfer.New(transfer.NewItem(text, transfer.Bytes(transfer.Markdown, []byte(src)), unused(transfer.HTML)))
	if plain, md, html := pasteFormats(reply); plain != src || md != src || html != "" {
		t.Fatalf("没有优先还原 Markdown %q %q %q", plain, md, html)
	}
}

func TestDraftClipboardRichAndPlain(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	const plain = "检查代码\r\n看这里和说明。\r\n验证 Ctrl+V\r\nif ok {\r\n    run()\r\n}"
	const markup = `<h3>检查代码</h3><p>看<strong>这里</strong>和<a href="https://example.org/docs">说明</a>。</p><ul><li>验证 <code>Ctrl+V</code></li></ul><pre>if ok {
    run()
}</pre>`
	const want = "### 检查代码\n看**这里**和[说明](https://example.org/docs)。\n- 验证 `Ctrl+V`\n```\nif ok {\n    run()\n}\n```"
	data := webClip(plain, markup)
	f.tt.SetClipboardData(data)
	f.tt.Key(ui.Cmd, ui.KeyV)
	d := &p.input.doc
	if got := d.Text(); got.String() != strings.ReplaceAll(plain, "\r\n", "\n") || !got.AttributesAt(6).Bold() || got.ParagraphStyleAt(0).Heading != 3 || !got.ParagraphStyleAt(got.Len()).CodeBlock {
		t.Fatalf("网页粘贴后显示 %q，草稿 %q", got, p.draft)
	}
	if p.draft != want {
		t.Errorf("发送前正文 %q，期望 %q", p.draft, want)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Command("copy")
	html := clipString(f.tt.ClipboardData(), transfer.HTML)
	if !richtext.ParseHTML(html).AttributesAt(6).Bold() || !strings.Contains(html, "https://example.org/docs") {
		t.Errorf("丢失 HTML 格式 %q", html)
	}
	f.tt.Command("paste")
	if p.draft != want {
		t.Errorf("原位粘回后 %q", p.draft)
	}
	f.tt.SetClipboardData(data)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if p.draft != strings.ReplaceAll(plain, "\r\n", "\n") || hasDraftFormatting(d.Text()) {
		t.Errorf("纯文本粘贴后 %q，原文 %q", p.draft, plain)
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if p.draft != want {
		t.Errorf("撤销一次后 %q", p.draft)
	}
	f.tt.Key(0, ui.KeyEnter)
	f.checkSentDraft(t, want)
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if d.Text().Len() > 0 {
		t.Fatal("新消息里撤销恢复了上一条已发的草稿")
	}
}

func TestDraftClipboardWhitespaceAndCut(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	const raw = "α\r\n\r\n\t  **原文** \\tmp\\zeta\r第三行  \r\n"
	const want = "α\n\n\t  **原文** \\tmp\\zeta\n第三行  \n"
	f.tt.Type("左右")
	f.tt.Key(0, ui.KeyLeft)
	f.tt.SetClipboardData(webClip(raw, "<div><b>代码配色</b></div>", transfer.Bytes("vscode-editor-data", []byte("1"))))
	f.tt.Key(ui.Cmd, ui.KeyV)
	p := f.app.pane
	if p.draft != "左"+want+"右" {
		t.Fatalf("粘贴后 %q", p.draft)
	}
	d := &p.input.doc
	d.SetSelection(d.Text().Len()-1, 1)
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyX)
	if p.draft != "左右" || f.tt.Clipboard() != want {
		t.Fatalf("剪切后 %q，剪贴板 %q", p.draft, f.tt.Clipboard())
	}
	f.tt.Command("paste")
	if p.draft != "左"+want+"右" {
		t.Fatalf("粘回后 %q", p.draft)
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if p.draft != "左右" {
		t.Errorf("撤销粘贴后 %q", p.draft)
	}
	f.tt.Key(ui.Cmd, ui.KeyY)
	f.tt.Key(0, ui.KeyEnter)
	f.checkSentDraft(t, "左"+want+"右")
}

func TestDraftClipboardSelectedLink(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("参阅文档。")
	d := &f.app.pane.input.doc
	d.SetSelection(4, 2)
	f.tt.Frame()
	const link = "https://example.org/docs"
	f.tt.SetClipboard(link)
	f.tt.Key(ui.Cmd, ui.KeyV)
	if got := f.app.pane.draft; got != "参阅[文档]("+link+")。" || d.Text().String() != "参阅文档。" {
		t.Fatalf("文字被链接覆盖 %q", got)
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if got := f.app.pane.draft; got != "参阅"+link+"。" {
		t.Fatalf("纯文本未覆盖原选区 %q", got)
	}
}

func TestDraftClipboardCodeBlock(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboardData(webClip("检查\r\nresult := 1\r\n\treturn result", "<p>检查</p><pre>result := 1\n\treturn result</pre>"))
	f.tt.Key(ui.Cmd, ui.KeyV)
	d := &f.app.pane.input.doc
	f.tt.Key(ui.Cmd, ui.KeyA)
	if a, b := selected(d); a != 3 || b != d.Text().Len() {
		t.Fatalf("首次全选的范围为 [%d, %d)", a, b)
	}
	f.tt.Key(ui.Cmd, ui.KeyC)
	if got := f.tt.Clipboard(); got != "result := 1\n\treturn result" {
		t.Fatalf("代码带了围栏或少了缩进 %q", got)
	}
	f.tt.SetClipboardData(webClip("plain\r\n\tline", "<p><b>plain</b></p><p>line</p>"))
	f.tt.Key(ui.Cmd, ui.KeyV)
	if got := f.app.pane.draft; got != "检查\n```\nplain\n\tline\n```" {
		t.Fatalf("代码块中的粘贴 %q", got)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(0, ui.KeyBackspace)
	f.tt.Type("正文")
	if got := f.app.pane.draft; got != "正文" {
		t.Fatalf("全选删除后仍有代码样式 %q", got)
	}
}

func TestDraftClipboardMixedData(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	shot := transfer.Bytes(transfer.PNG, picture(32, 32, color.NRGBA{R: 180, A: 255}, color.NRGBA{B: 220, A: 255}))
	f.tt.SetClipboardData(webClip("文字", `<style>p{}</style><img src="https://example.org/i.png"><span hidden>没复制</span><strong>文字</strong><i style="display: none">隐藏</i>`, shot))
	f.tt.Key(ui.Cmd, ui.KeyV)
	p := f.app.pane
	if p.draft != "**文字**" || len(f.devices.Uploaded()) > 0 {
		t.Fatalf("复制混排网页后 %q，上传 %d 次", p.draft, len(f.devices.Uploaded()))
	}
	f.tt.SetClipboardData(webClip("图片说明", `<img alt="图片说明" src="https://example.org/i.png">`, shot))
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if p.input.doc.Text().String() != "文字图片说明" || len(f.devices.Uploaded()) > 0 {
		t.Fatalf("纯文本误传图片 %q", p.draft)
	}
	f.tt.Key(ui.Cmd, ui.KeyV)
	if len(f.devices.Uploaded()) != 1 {
		t.Fatalf("单独复制图片未添加附件")
	}
}

func TestDraftClipboardLongLocal(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("前后")
	f.tt.Key(0, ui.KeyLeft)
	raw := strings.Repeat("🙂", widget.FoldTextAt/2-1) + "\r\n"
	full := "前" + strings.TrimSuffix(raw, "\r\n") + "\n后"
	f.tt.SetClipboard(raw)
	f.tt.Key(ui.Cmd, ui.KeyV)
	p := f.app.pane
	d := &p.input.doc
	if d.Text().String() != "前"+string(richtext.ObjectReplacement)+"后" || p.draft != full || len(f.devices.Uploaded()) > 0 {
		t.Fatalf("折叠后显示 %d 个字符，正文 %d 字节，上传 %d 次", d.Text().Len(), len(p.draft), len(f.devices.Uploaded()))
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if p.draft != "前后" {
		t.Fatalf("撤销没有回到原文")
	}
	f.tt.Key(ui.Cmd, ui.KeyY)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyC)
	if f.tt.Clipboard() != full {
		t.Fatalf("复制后丢失了折叠内容")
	}
	field, _ := f.tt.AccessNamed("消息")
	f.tt.ClickAt(ui.Point{X: field.Bounds.X + 80, Y: field.Bounds.Y + 12})
	f.tt.Frame()
	if d.Text().String() != full {
		t.Fatalf("点击没有展开，仍有 %d 个字符", d.Text().Len())
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if d.Text().Len() != 3 {
		t.Fatalf("撤销展开后有 %d 个字符", d.Text().Len())
	}
	f.click(t, "发送")
	f.checkSentDraft(t, full)
}

func TestDraftClipboardMenu(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboardData(webClip("原文", "<b>原文</b>"))
	f.tt.Command("paste")
	f.tt.Key(ui.Cmd, ui.KeyA)
	open := func(name string) {
		t.Helper()
		field, _ := f.tt.AccessNamed("消息")
		f.tt.RightClickAt(ui.Point{X: field.Bounds.X + 8, Y: field.Bounds.Y + 9})
		if err := f.tt.ChooseMenuItem(name); err != nil {
			t.Fatalf("菜单 %v：%v", f.tt.Menu(), err)
		}
		f.tt.Frame()
	}
	open("复制为 Markdown")
	if got := f.tt.Clipboard(); got != "**原文**" {
		t.Fatalf("复制 Markdown 得到 %q", got)
	}
	if md, err := f.tt.ClipboardData().Read(transfer.Markdown); err != nil || string(md) != "**原文**" {
		t.Fatalf("草稿菜单没有提供 Markdown 格式 %q，错误 %v", md, err)
	}
	f.tt.SetClipboardData(webClip("纯文本", "<a href='https://example.org/'>纯文本</a>"))
	open("粘贴为纯文本")
	if got := f.app.pane.draft; got != "纯文本" {
		t.Fatalf("菜单粘贴得到 %q", got)
	}
}

func TestDraftClipboardSwitch(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.click(t, "消息")
	f.tt.SetClipboardData(webClip("提示：", "<strong>提示</strong>："))
	f.tt.Key(ui.Cmd, ui.KeyV)
	raw := strings.Repeat("一行内容\n", 1001)
	f.tt.SetClipboard(raw)
	f.tt.Key(ui.Cmd, ui.KeyV)
	f.tt.Key(0, ui.KeyLeft)
	f.newChat(t)
	if f.app.pane.draft != "" {
		t.Fatal("另一条会话带上了之前的正文")
	}
	f.click(t, "修登录页")
	p := f.app.pane
	if p.draft != "**提示**："+raw {
		t.Fatalf("切换后丢失了原文，现有 %d 字节", len(p.draft))
	}
	doc := &p.input.doc
	a, b := doc.Selection()
	if doc.Text().Len() != 4 || !doc.Text().AttributesAt(0).Bold() || a != 3 || b != 3 {
		t.Fatalf("切换后显示 %d 个字符，选区 [%d, %d)", doc.Text().Len(), a, b)
	}
	f.newChat(t)
	f.app.SaveDrafts()
	f.app.drafts = nil
	f.click(t, "修登录页")
	if got := f.app.pane.draft; got != "**提示**："+raw {
		t.Fatalf("从磁盘恢复后的正文长度为 %d", len(got))
	}
}

func TestDraftClipboardTableWithPreview(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	png := transfer.Bytes(transfer.PNG, picture(32, 32, color.NRGBA{A: 255}, color.NRGBA{A: 255}))
	const plain = "文件\t状态\r\nmain.go\t通过\r\nui.go\t<重试>\r\n"
	const markup = "<table><tr><th>文件</th><th>状态</th></tr><tr><td>main.go</td><td>通过</td></tr><tr><td>ui.go</td><td>&lt;重试&gt;</td></tr></table>"
	data := webClip(plain, markup, png)
	f.tt.SetClipboardData(data)
	f.tt.Key(ui.Cmd, ui.KeyV)
	p := f.app.pane
	d := &p.input.doc
	if len(f.devices.Uploaded()) != 0 || d.Text().ParagraphStyleAt(0).Row != richtext.HeaderRow || !strings.Contains(p.draft, "| main.go | 通过 |") {
		t.Fatalf("表格粘贴后 %q", p.draft)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyC)
	if f.tt.Clipboard() != "文件\t状态\nmain.go\t通过\nui.go\t<重试>" || !strings.Contains(clipString(f.tt.ClipboardData(), transfer.HTML), "<td>&lt;重试&gt;</td>") {
		t.Fatalf("复制表格后 %q，HTML 为 %q", f.tt.Clipboard(), clipString(f.tt.ClipboardData(), transfer.HTML))
	}
	f.tt.SetClipboardData(data)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if p.draft != pasteLines(plain) || d.Text().ParagraphStyleAt(0).Row != richtext.NoRow {
		t.Fatalf("以纯文本粘贴表格后 %q", p.draft)
	}
}

func TestDraftClipboardCodeOnly(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboardData(webClip("x", "<pre>x</pre>"))
	f.tt.Key(ui.Cmd, ui.KeyV)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.SetClipboard("a := 1\r\n\treturn a")
	f.tt.Key(ui.Cmd, ui.KeyV)
	if got := f.app.pane.draft; got != "```\na := 1\n\treturn a\n```" {
		t.Fatalf("替换代码内容后 %q", got)
	}
}

func TestDraftClipboardLocalFiles(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	path := localFiles(t)["需求说明.pdf"]
	files, err := transfer.FileData(path)
	if err != nil {
		t.Fatal(err)
	}
	data := webClip("文件名", "", transfer.Bytes(transfer.FileList, []byte(clipString(files, transfer.FileList))))
	f.tt.SetClipboardData(data)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	p := f.app.pane
	if p.draft != "文件名" || len(p.att.Files) > 0 {
		t.Fatalf("纯文本粘贴时出现了附件")
	}
	f.tt.Key(ui.Cmd, ui.KeyV)
	if p.draft != "文件名" || len(p.att.Files) != 1 || p.att.Files[0].Name != "需求说明.pdf" {
		t.Fatalf("粘贴本地文件后 %q，附件数 %d", p.draft, len(p.att.Files))
	}
}

func TestDraftClipboardFoldThreshold(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	d := &f.app.pane.input.doc
	s := strings.Repeat("中", widget.FoldTextAt-1)
	f.tt.SetClipboard(s)
	f.tt.Key(ui.Cmd, ui.KeyV)
	if d.Text().String() != s {
		t.Fatal("短于 5,000 个 UTF-16 单元的文本被折叠")
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	long := strings.Repeat(`{"path":"C:\\src\\file_name.go"}`+"\r\n", 5000)
	f.tt.SetClipboard(long)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if d.Text().Len() != 1 || f.app.pane.draft != pasteLines(long) {
		t.Fatal("长日志没有完整折叠")
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if d.Text().String() != s {
		t.Fatal("撤销长日志粘贴没有还原选区内容")
	}
}

func TestDraftClipboardKeepsTypingStyle(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboardData(webClip("加粗", "<strong>加粗</strong>"))
	f.tt.Key(ui.Cmd, ui.KeyV)
	f.tt.Type("正文")
	if got := f.app.pane.draft; got != "**加粗**正文" {
		t.Fatalf("粘贴后继续打字仍有加粗样式 %q", got)
	}
}

func TestDraftClipboardLiteralMarkdown(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	const md = "**重点** 和 `file_name.go`"
	f.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Markdown, []byte(md)), transfer.Bytes(transfer.Text, []byte(md)))))
	f.tt.Command("paste")
	p := f.app.pane
	if p.input.doc.Text().String() != "重点 和 file_name.go" || p.draft != md {
		t.Fatalf("声明的 Markdown 未按原样还原：%q，显示 %q", p.draft, p.input.doc.Text())
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if p.input.doc.Text().String() != md || p.draft != md || hasDraftFormatting(p.input.doc.Text()) {
		t.Fatalf("纯文本粘贴误解了 Markdown %q", p.draft)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.SetClipboard(md)
	f.tt.Key(ui.Cmd, ui.KeyV)
	if p.input.doc.Text().String() != md || p.draft != md {
		t.Fatalf("普通文本被重新解释为 Markdown %q", p.draft)
	}
}

func TestDraftClipboardSkipsBuildingFoldedTable(t *testing.T) {
	plain := strings.Repeat("编号\t正文\n", 1000)
	table := `<table><tr><td>编号</td><td>正文</td></tr></table>`
	if rich, image := readDraftHTML(table, plain); image || rich.Len() != 0 {
		t.Fatalf("长表格应直接交给折叠逻辑，段落数 %d，图片 %t", rich.ParagraphCount(), image)
	}
}

func TestDraftClipboardReplaceFold(t *testing.T) {
	for _, how := range []string{"打字", "贴原文", "先删除"} {
		t.Run(how, func(t *testing.T) {
			f := newChatFixture(t)
			f.newChat(t)
			f.tt.Type("前后")
			f.tt.Key(0, ui.KeyLeft)
			log := strings.Repeat("0", widget.FoldTextAt+1)
			f.tt.SetClipboard(log)
			f.tt.Key(ui.Cmd, ui.KeyV)
			f.tt.Key(ui.Shift, ui.KeyLeft)
			p := f.app.pane
			d := &p.input.doc
			switch how {
			case "打字":
				f.tt.Type("新")
			case "贴原文":
				f.tt.SetClipboard("新")
				f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
			case "先删除":
				f.tt.Key(0, ui.KeyBackspace)
				f.tt.Type("新")
			}
			if p.draft != "前新后" || d.Text().AttributesAt(1).Link != "" {
				t.Errorf("替换后还带有内部链接，正文长度 %d", len(p.draft))
			}
			f.tt.Key(ui.Cmd, ui.KeyA)
			f.tt.Key(ui.Cmd, ui.KeyC)
			if f.tt.Clipboard() != "前新后" || strings.Contains(clipString(f.tt.ClipboardData(), transfer.HTML), pasteLinkPrefix) {
				t.Error("剪贴板带入了本地折叠标签的内部链接")
			}
			f.tt.Key(0, ui.KeyEnter)
			f.checkSentDraft(t, "前新后")
		})
	}
}

func TestDraftClipboardPartialList(t *testing.T) {
	doc := richtext.ParseHTML("<ul><li>甲乙</li><li>丙丁</li><li>戊己</li></ul>")
	for _, tc := range []struct {
		start, end int
		want       string
	}{
		{1, 3, "乙\n"}, {1, 4, "乙\n丙"}, {0, 3, "- 甲乙\n"}, {1, 6, "乙\n- 丙丁\n"}, {1, 7, "乙\n- 丙丁\n戊"}, {0, 8, "- 甲乙\n- 丙丁\n- 戊己"},
	} {
		data := copyDraft(doc, tc.start, tc.end)
		if got := clipString(data, transfer.Text); got != tc.want {
			t.Errorf("选区 [%d,%d] 得到 %q，期望 %q", tc.start, tc.end, got, tc.want)
		}
		if got := strings.Count(clipString(data, transfer.HTML), "<li>"); got != strings.Count(tc.want, "- ") {
			t.Errorf("选区 [%d,%d] 的 HTML 多出或缺少列表项，共 %d 项", tc.start, tc.end, got)
		}
	}
}

func TestDraftClipboardEmphasisEdges(t *testing.T) {
	for _, tc := range []struct{ html, want string }{
		{"<b>foo.</b>bar", "<strong>foo.</strong>bar"},
		{"left<i>.bar</i>", "left<em>.bar</em>"},
		{"左<b>，重点。</b>右", "左**，重点。**右"},
		{"<b>foo.</b> 例子", "**foo.** 例子"},
		{"<b>看</b>这里", "**看**这里"},
		{"<b>foo.</b>bar_name &amp; C:\\src\\a_b.go", "<strong>foo.</strong>bar_name & C:\\src\\a_b.go"},
	} {
		doc := richtext.ParseHTML(tc.html)
		got := promptText(doc)
		if parsed := richtext.ParseMarkdown(got); parsed.String() != doc.String() || parsed.AttributesAt(1).Bold() != doc.AttributesAt(1).Bold() {
			t.Errorf("还原后得到 %q，期望 %q", parsed.String(), doc.String())
		}
		if got != tc.want {
			t.Errorf("片段 %q 得到 %q，期望 %q", tc.html, got, tc.want)
		}
	}
}

func TestDraftClipboardMarkdownBeatsIncompleteHTML(t *testing.T) {
	for _, src := range []string{
		"**结果** ![图](https://example.org/a.png)",
		"**开头**  正文\t两列\n\n结尾\n\n",
		"**结论**\n\n- 甲\n- 乙\n\n> 仍需验证",
	} {
		f := newChatFixture(t)
		f.newChat(t)
		f.tt.SetClipboardData(webClip(strings.ReplaceAll(src, "\n", "\r\n"), richtext.ParseMarkdown(src).HTML(), transfer.Bytes(transfer.Markdown, []byte(src))))
		f.tt.Key(ui.Cmd, ui.KeyV)
		if !f.app.pane.input.doc.Text().AttributesAt(0).Bold() {
			t.Errorf("保留原文时丢掉了开头的加粗格式 %q", src)
		}
		if got := f.app.pane.draft; got != src {
			t.Errorf("丢失 Markdown 原文，得到 %q，期望 %q", got, src)
		}
		if len(f.devices.Uploaded()) != 0 {
			t.Fatal("粘贴图片地址不应上传文件")
		}
	}
}

func TestDraftClipboardRichWhitespace(t *testing.T) {
	for _, raw := range []string{"结论  正文", "结论\t正文\n\n", "  结论 正文  \n", "结论\n\n正文"} {
		f := newChatFixture(t)
		f.newChat(t)
		f.tt.SetClipboardData(webClip(raw, "<p><strong>结论</strong> 正文</p>"))
		f.tt.Key(ui.Cmd, ui.KeyV)
		if got, want := f.app.pane.draft, strings.Replace(raw, "结论", "**结论**", 1); got != want {
			t.Errorf("得到 %q，期望 %q", got, want)
		}
	}
}

func TestDraftClipboardMixedTable(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	d := &p.input.doc
	table := clipboardTable("文件\t状态\nmain.go\t<通过>")
	var parts []richtext.Paragraph
	for _, section := range []richtext.Text{richtext.ParseHTML("<strong>变更</strong>"), table, richtext.ParseHTML("<i>下一步</i>")} {
		for _, para := range section.Paragraphs() {
			parts = append(parts, para)
		}
	}
	original := richtext.TextOf(parts...)
	d.SetText(original)
	d.SetSelection(0, original.Len())
	tester.Refresh(f.tt)
	before := p.draft
	f.tt.Key(ui.Cmd, ui.KeyC)
	data := f.tt.ClipboardData()
	markup := clipString(data, transfer.HTML)
	if !strings.Contains(markup, "<table>") || !strings.Contains(markup, "<td>&lt;通过&gt;</td>") {
		t.Errorf("复制出的 HTML 没有表格结构 %q", markup)
	}
	if got := f.tt.Clipboard(); got != original.String() {
		t.Errorf("纯文本丢失分列 %q", got)
	}
	f.tt.Key(ui.Cmd, ui.KeyV)
	if p.draft != before || d.Text().String() != original.String() || d.Text().ParagraphStyleAt(3).Row != richtext.HeaderRow || !d.Text().AttributesAt(0).Bold() || !d.Text().AttributesAt(d.Text().Len()-1).Italic {
		t.Fatalf("粘回后正文 %q，原文 %q", p.draft, before)
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if p.draft != before {
		t.Fatal("混合表格无法一步撤销")
	}
	f.tt.Key(0, ui.KeyEnter)
	f.checkSentDraft(t, before)
}

func TestDraftClipboardFoldedCodeCopy(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboardData(webClip("x", "<pre>x</pre>"))
	f.tt.Key(ui.Cmd, ui.KeyV)
	f.tt.Key(ui.Cmd, ui.KeyA)
	raw := strings.Repeat("  print('测试')\n", 500)
	f.tt.SetClipboard(raw)
	f.tt.Key(ui.Cmd, ui.KeyV)
	d := &f.app.pane.input.doc
	if d.Text().Len() != 1 || !d.Text().ParagraphStyleAt(0).CodeBlock {
		t.Fatal("代码粘贴没有折叠")
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyC)
	if got := f.tt.Clipboard(); got != raw {
		t.Fatalf("复制代码 %d 字节，开头 %q，期望 %d 字节原文", len(got), got[:min(12, len(got))], len(raw))
	}
	if d.Text().Len() != 1 {
		t.Fatal("复制不应展开原始编辑器中的代码")
	}
}

// 模拟 Windows 上 mygo 的整批读取。任一请求的格式损坏时，只会退回纯文本。
type windowsPaste struct{ data transfer.Data }

func (c windowsPaste) Text() string               { return clipString(c.data, transfer.Text) }
func (c windowsPaste) Formats() []transfer.Format { return c.data.Formats() }
func (c windowsPaste) Data(formats ...transfer.Format) transfer.Data {
	if data, err := c.data.Materialize(formats); err == nil {
		return data
	}
	if plain := c.Text(); plain != "" {
		return transfer.TextData(plain)
	}
	return transfer.Data{}
}

func TestDraftClipboardBrokenHTMLKeepsAttachments(t *testing.T) {
	files, err := transfer.FileData(localFiles(t)["需求说明.pdf"])
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, plain string
		rep         transfer.Representation
	}{
		{"图片", "", transfer.Bytes(transfer.PNG, testImagePNG(t))},
		{"文件", "文件说明", transfer.Bytes(transfer.FileList, []byte(clipString(files, transfer.FileList)))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			f.newChat(t)
			broken := transfer.Lazy(transfer.HTML, func() ([]byte, error) { return nil, errors.New("HTML 数据不完整") })
			clip := windowsPaste{transfer.New(transfer.NewItem(tc.rep, transfer.Bytes(transfer.Text, []byte(tc.plain)), broken))}
			p := f.app.pane
			f.app.pasteDraft(p, clip, false)
			tester.Refresh(f.tt)
			if len(f.devices.Uploaded()) != 1 || p.draft != "" {
				t.Fatalf("有效附件没有粘贴，上传 %d 次，正文 %q", len(f.devices.Uploaded()), p.draft)
			}
		})
	}
}
