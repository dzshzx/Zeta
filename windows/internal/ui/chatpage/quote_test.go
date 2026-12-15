package chatpage

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestQuoteSelectedAnswerAndContinue(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"user","id":"q","text":"怎样继续？"},{"kind":"answer","id":"a","text":"保留会话标识，避免选择跳动。\n\n继续验证边界情况。"}]`)
	p := f.app.pane
	f.click(t, locales.ComposerMessage())
	f.tt.Type("我想确认")
	f.tt.Frame()
	r, ok := f.tt.Find("保留会话标识，避免选择跳动。")
	if !ok {
		t.Fatalf("找不到回答 %v", f.tt.Texts())
	}
	x, y := r.X+1, r.Y+r.H/2
	f.tt.Press(ui.Point{X: x, Y: y}, 0)
	f.tt.MoveTo(ui.Point{X: r.X + 78, Y: y})
	f.tt.Frame()
	if _, ok := f.tt.AccessByRole(ui.RoleButton, locales.ChatQuoteSelection()); ok {
		t.Fatal("选择还没完成时不应挡住正文")
	}
	f.tt.Release(ui.Point{X: r.X + 78, Y: y})
	f.tt.Frame()
	btn, ok := f.tt.AccessByRole(ui.RoleButton, locales.ChatQuoteSelection())
	if !ok || btn.Bounds.Y < 0 || btn.Bounds.W <= 32 {
		t.Fatalf("选中文字后没看到追问入口 %+v，内容 %v", btn, f.tt.Texts())
	}
	f.tt.Key(ui.Cmd, ui.KeyC)
	copied := strings.TrimSpace(f.tt.Clipboard())
	if !strings.HasPrefix(copied, "保留") || strings.Contains(copied, "继续") {
		t.Fatalf("原生复制选区变了 %q", copied)
	}
	f.click(t, locales.ChatQuoteSelection())
	f.tt.Frame()
	if !f.tt.Focused(locales.ComposerMessage()) || len(f.sent("conv.send")) != 0 {
		t.Fatal("引用时没有把焦点交给草稿或发生误发")
	}
	f.tt.Type("依据是什么？")
	want := "我想确认\n> " + copied + "\n依据是什么？"
	if p.draft != want {
		t.Fatalf("引用后追问 %q，想要 %q", p.draft, want)
	}
	f.tt.Key(0, ui.KeyEnter)
	f.checkSentDraft(t, want)
}

func TestQuoteFullAnswerIsOneUndo(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"answer","id":"a","text":"先看 **A**。\n\n再看 B。"}]`)
	p := f.app.pane
	f.click(t, locales.ComposerMessage())
	f.tt.Type("开始继续")
	f.tt.Key(0, ui.KeyLeft)
	f.tt.Key(0, ui.KeyLeft)
	f.click(t, locales.ChatQuoteAnswer())
	f.tt.Frame()
	if got, want := p.draft, "开始\n> 先看 **A**。\n> \n> 再看 B。\n\n继续"; got != want {
		t.Fatalf("引用整条回答破坏草稿 %q，期望 %q", got, want)
	}
	if pos, _ := p.input.doc.Selection(); p.input.doc.Text().ParagraphStyleAt(pos).Quote {
		t.Fatal("新段落还在引用里")
	}
	f.tt.Key(ui.Cmd, ui.KeyZ)
	if p.draft != "开始继续" {
		t.Fatalf("没有一步撤回引用 %q", p.draft)
	}
}

func TestQuotePreservesRichDraftAndCode(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	f.tt.SetClipboardData(webClip("现有的例子", "<p><strong>现有的例子</strong></p><pre><code>one\ntwo</code></pre>"))
	f.tt.Key(ui.Cmd, ui.KeyV)
	before := p.draft
	d := &p.input.doc
	d.SetSelection(d.Text().Len()-2, d.Text().Len()-1)
	p.quoteReply("新回复")
	f.tt.Frame()
	f.tt.Type("再说说")
	if !strings.Contains(before, "**现有的例子**") || p.draft != before+"\n> 新回复\n再说说" {
		t.Fatalf("原格式 %q，引用后 %q", before, p.draft)
	}
}

func TestAnswerCopyAndPastePreservesFormat(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	const src = "检查 **边界** 和 `main.go`。"
	f.pushItems(`[{"kind":"answer","id":"a","text":"` + src + `"}]`)
	f.click(t, locales.CommonCopy())
	f.click(t, locales.ComposerMessage())
	f.tt.Key(ui.Cmd, ui.KeyV)
	p := f.app.pane
	if p.draft != src || p.input.visible != "检查 边界 和 main.go。" {
		t.Fatalf("普通粘贴没有还原复制的回答 %q / %q", p.draft, p.input.visible)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if p.input.visible != src || p.draft != src {
		t.Fatalf("纯文本粘贴改写了回答 %q / %q", p.draft, p.input.visible)
	}
}

func TestQuoteRestoresAfterSavingAndSending(t *testing.T) {
	const raw = "我想确认\n> 第一条\n> \n> 第二条\n**你怎么看？**"
	doc := restoreDraftText(raw)
	if got := promptText(doc); got != raw {
		t.Fatalf("恢复草稿改写了原文 %q", got)
	}
	var quoted []bool
	for _, p := range doc.Paragraphs() {
		quoted = append(quoted, p.Style.Quote)
	}
	if len(quoted) != 5 || quoted[0] || !quoted[1] || !quoted[2] || !quoted[3] || quoted[4] {
		t.Fatalf("引用段落错位 %v", quoted)
	}
	const code = "```\n> /dev/null\n```"
	if d := restoreDraftText(code); d.ParagraphStyleAt(0).Quote || promptText(d) != code {
		t.Fatal("代码块被误认为引用")
	}
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"user","id":"q","text":"我想确认\n> 保留这句话\n**你怎么看？**"}]`)
	f.tt.Frame()
	f.see(t, "保留这句话", "你怎么看？")
	if _, ok := f.tt.Find("> 保留这句话"); ok {
		t.Fatal("已发引用仍显示标记")
	}
	r, ok := f.tt.Find("保留这句话")
	if !ok {
		t.Fatal("找不到气泡中的原话")
	}
	f.tt.MoveTo(ui.Point{X: r.X + 8, Y: r.Y + 5})
	f.tt.Frame()
	f.click(t, locales.ChatCopyMessage())
	if got := f.tt.Clipboard(); got != "我想确认\n> 保留这句话\n**你怎么看？**" {
		t.Fatalf("气泡复制丢失格式 %q", got)
	}
	markup, err := f.tt.ClipboardData().Read(transfer.HTML)
	if err != nil || !strings.Contains(string(markup), "<blockquote") || !strings.Contains(string(markup), "<b>你怎么看？</b>") {
		t.Fatalf("复制已发送的提问没有向文档提供引用和粗体 %q，错误 %v", markup, err)
	}
	f.click(t, locales.ComposerMessage())
	f.tt.Key(ui.Cmd, ui.KeyV)
	if got := f.app.pane.draft; got != f.tt.Clipboard() {
		t.Fatalf("普通粘贴改写原提问 %q，原文 %q", got, f.tt.Clipboard())
	}
	f.tt.Key(ui.Cmd, ui.KeyF)
	f.tt.Type("保留")
	f.tt.Frame()
	if _, n := f.app.pane.list.FindCount(); n != 1 {
		t.Fatal("无法在引用里查找")
	}
}

func selectAnswerStart(t *testing.T, src, needle string) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	f.newChat(t)
	text, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	f.pushItems(`[{"kind":"answer","id":"a","text":` + string(text) + `}]`)
	line := ""
	for _, s := range f.tt.Texts() {
		if strings.Contains(s, needle) {
			line = s
			break
		}
	}
	r, ok := f.tt.Find(line)
	if !ok || line == "" {
		t.Fatalf("没有找到 %q，可见内容 %q", needle, f.tt.Texts())
	}
	before, _, _ := strings.Cut(line, needle)
	y := r.Y + r.H*(float32(strings.Count(before, "\n"))+0.5)/float32(strings.Count(line, "\n")+1)
	f.tt.Press(ui.Point{X: r.X + 1, Y: y}, 0)
	f.tt.MoveTo(ui.Point{X: r.X + 39, Y: y})
	f.tt.Release(ui.Point{X: r.X + 39, Y: y})
	f.tt.Frame()
	f.see(t, locales.ChatQuoteSelection())
	return f
}
func TestQuoteFollowsKeyboardSelection(t *testing.T) {
	const text = "复核边界条件和撤销记录。"
	for _, key := range []ui.Key{ui.KeyRight, ui.KeyA} {
		f := selectAnswerStart(t, text, "复核边界")
		f.tt.Key(ui.Cmd, ui.KeyC)
		before := f.tt.Clipboard()
		if key == ui.KeyA {
			f.tt.Key(ui.Cmd, key)
		} else {
			f.tt.Key(ui.Shift, key)
		}
		f.tt.Frame()
		f.tt.Key(ui.Cmd, ui.KeyC)
		selected := f.tt.Clipboard()
		if before == selected || selected == "" {
			t.Fatalf("调整选区失败，得到 %q", selected)
		}
		f.click(t, locales.ChatQuoteSelection())
		if got := f.app.pane.draft; got != "> "+selected+"\n" {
			t.Fatalf("引用 %q，调整后原生复制 %q，调整前 %q", got, selected, before)
		}
	}
}

func TestQuoteFollowsScroll(t *testing.T) {
	const line = "需要继续确认的内容"
	f := selectAnswerStart(t, strings.Repeat("上文\n\n", 40)+line+strings.Repeat("\n\n下文", 5), line)
	before, _ := f.tt.Find(line)
	btn, _ := f.tt.AccessByRole(ui.RoleButton, locales.ChatQuoteSelection())
	f.tt.Scroll(before.Center(), 0, -60)
	f.tt.Frame()
	after, _ := f.tt.Find(line)
	moved, ok := f.tt.AccessByRole(ui.RoleButton, locales.ChatQuoteSelection())
	if !ok || after.Y <= before.Y || absDiff(moved.Bounds.Y-btn.Bounds.Y, after.Y-before.Y) > 1 {
		t.Fatalf("追问入口没有随选区滚动，正文 %v → %v，按钮 %v → %v", before, after, btn.Bounds, moved.Bounds)
	}
}

func TestQuoteHidesAfterFocusMoves(t *testing.T) {
	f := selectAnswerStart(t, "先看这句，再输入后续问题。", "先看这句")
	f.click(t, locales.ComposerMessage())
	f.tt.Type("接着问")
	f.notSee(t, locales.ChatQuoteSelection())
}

func TestQuoteSelectionPreservesMathAndEmptyLines(t *testing.T) {
	for _, tc := range []struct{ src, needle string }{
		{"由 $x_i$ 和 $y^2$ 推得结论。", "推得结论"},
		{"验算 $$a+b$$ 得到的值。", "验算"},
		{"```go\n\nalpha()\n\n\nbeta()\n\n```", "alpha()"},
	} {
		f := selectAnswerStart(t, tc.src, tc.needle)
		f.tt.Key(ui.Cmd, ui.KeyA)
		f.tt.Key(ui.Cmd, ui.KeyC)
		copied := strings.ReplaceAll(f.tt.Clipboard(), "\r\n", "\n")
		if !strings.Contains(copied, tc.needle) || strings.Contains(copied, "\ufffc") {
			t.Fatalf("原生复制异常 %q", copied)
		}
		f.tt.SetClipboard("不应覆盖的内容")
		f.click(t, locales.ChatQuoteSelection())
		want := "> " + strings.ReplaceAll(copied, "\n", "\n> ") + "\n"
		if got := f.app.pane.draft; got != want || f.tt.Clipboard() != "不应覆盖的内容" {
			t.Errorf("追问草稿 %q，应与复制得到的 %q 一致，并保留原剪贴板", got, want)
		}
	}
}

func TestQuoteOnlySecondFormula(t *testing.T) {
	f := selectAnswerStart(t, "由 $x_i$ 得到 $y^2$", "得到")
	r, ok := f.tt.Find("由 \ufffc 得到 \ufffc")
	if !ok {
		t.Fatal(f.tt.Texts())
	}
	copied := f.quoteLastRune(t, r)
	if !strings.Contains(copied, "y^2") || strings.Contains(copied, "x_i") {
		t.Fatalf("没有选中第二个公式 %q", copied)
	}
}

func TestQuoteRepeatedFormulaParagraph(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"answer","id":"a","text":"计算 $x_i$\n\n计算 $y_i$"}]`)
	var r ui.Rect
	for _, n := range f.tt.AccessAll() {
		if strings.HasPrefix(n.Name, "计算 ") && n.Bounds.Y > r.Y {
			r = n.Bounds
		}
	}
	if r.W == 0 {
		t.Fatalf("找不到含有第二个公式的段落 %+v", f.tt.Texts())
	}
	copied := f.quoteLastRune(t, r)
	if !strings.Contains(copied, "y_i") {
		t.Fatalf("选中 %q", copied)
	}
}

func (f *chatFixture) quoteLastRune(t *testing.T, r ui.Rect) string {
	t.Helper()
	f.tt.ClickAt(ui.Point{X: r.X + r.W - 1, Y: r.Y + r.H/2})
	f.tt.Key(ui.Shift, ui.KeyLeft)
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyC)
	copied := f.tt.Clipboard()
	f.click(t, locales.ChatQuoteSelection())
	if got := f.app.pane.draft; got != "> "+copied+"\n" {
		t.Fatalf("选中 %q，实际 %q", copied, got)
	}
	return copied
}

func TestQuoteFullAnswerKeepsImageSource(t *testing.T) {
	for _, prefix := range []string{"", "看图 "} {
		f := newChatFixture(t)
		f.newChat(t)
		text := prefix + "![图](/tmp/diagram.png)"
		f.pushItems(`[{"kind":"answer","id":"a","text":"` + text + `","answer_images":{"text":"` + prefix + `","groups":[[{"kind":"file","path":"/tmp/diagram.png","version":"k1-9"}]]}}]`)
		f.click(t, locales.ChatQuoteAnswer())
		if got := f.app.pane.draft; got != "> "+text+"\n" {
			t.Errorf("原回答 %q，引用后 %q", text, got)
		}
	}
}

func TestCopyMarkdownSelectionBackToComposer(t *testing.T) {
	const src = "这里有 **需要强调的文字**。"
	f := selectAnswerStart(t, src, "需要强调")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	plain := f.tt.Clipboard()
	md, err := f.tt.ClipboardData().Read(transfer.Markdown)
	if err != nil || string(md) != plain || !strings.Contains(plain, "**需要强调的文字**") {
		t.Fatalf("剪贴板纯文本 %q，Markdown %q，错误 %v", plain, md, err)
	}
	f.click(t, locales.ComposerMessage())
	f.tt.Key(ui.Cmd, ui.KeyV)
	if got := f.app.pane.input.visible; !strings.Contains(got, "需要强调的文字") || strings.Contains(got, "**") {
		t.Fatalf("粘贴未还原加粗 %q", got)
	}
}
