package chatpage

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDraftMarksFollowTyping(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	for _, r := range "看 **这里**" {
		f.tt.Type(string(r))
	}
	p := f.app.pane
	d := &p.input.doc
	if p.draft != "看 **这里**" || d.Text().String() != "看 这里" || !d.Text().AttributesAt(2).Bold() {
		t.Fatalf("显示 %q，草稿 %q，属性 %+v", d.Text(), p.draft, d.Text().AttributesAt(2))
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyC)
	if got := f.tt.Clipboard(); got != "看 这里" {
		t.Fatalf("纯文本含有加粗标记：%q", got)
	}
}

func TestDraftCodeFences(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	d := &p.input.doc
	f.tt.Type("请检查")
	f.tt.Key(ui.Shift, ui.KeyEnter)
	tick := func() {
		for range 3 {
			f.tt.Type("`")
		}
	}
	tick()
	f.tt.Type("x := 1")
	if got := p.draft; got != "请检查\n```\nx := 1\n```" || d.Text().String() != "请检查\nx := 1" {
		t.Fatalf("开始代码块后 %q，显示 %q", got, d.Text())
	}
	f.tt.Key(ui.Shift, ui.KeyEnter)
	tick()
	f.tt.Type("谢谢")
	if got := p.draft; got != "请检查\n```\nx := 1\n```\n谢谢" {
		t.Fatalf("打完结束标记后 %q", got)
	}
	f.tt.Key(0, ui.KeyUp)
	f.tt.Key(ui.Cmd, ui.KeyEnter)
	f.tt.Type("还有")
	if got := p.draft; got != "请检查\n```\nx := 1\n```\n还有\n谢谢" {
		t.Fatalf("用 Ctrl+Enter 跳出代码块后 %q", got)
	}
}

func TestDraftKeepsLiteralNextToBold(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	for _, s := range "**看** " {
		f.tt.Type(string(s))
	}
	const path = `C:\repo\file_name.go`
	f.tt.SetClipboard(path)
	f.tt.Key(ui.Cmd, ui.KeyV)
	f.tt.Key(0, ui.KeyEnter)
	f.checkSentDraft(t, "**看** "+path)
}

func TestDraftListPaths(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("1.")
	f.tt.Type(" ")
	const path = `C:\项目\src_v2\file_name.go`
	f.tt.SetClipboard(path)
	f.tt.Key(ui.Cmd, ui.KeyV)
	doc := &f.app.pane.input.doc
	doc.SetSelection(doc.Text().Len(), doc.Text().Len()-len("file_name.go"))
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyC)
	if part := f.tt.Clipboard(); part != "file_name.go" {
		t.Fatalf("部分复制时带上了编号 %q", part)
	}
	f.tt.Key(0, ui.KeyRight)
	f.tt.Key(ui.Shift, ui.KeyEnter)
	f.tt.Type("检查结果")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyC)
	const want = "1. " + path + "\n2. 检查结果"
	if got := f.tt.Clipboard(); got != want {
		t.Errorf("复制列表改了路径 %q", got)
	}
	f.tt.Key(0, ui.KeyEnter)
	f.checkSentDraft(t, want)
}

func TestDraftCodeFenceHistory(t *testing.T) {
	const fence = "```"
	for _, operation := range []string{"删除再撤销", "粘贴第三个字符", "重做粘贴", "撤销自动转换"} {
		t.Run(operation, func(t *testing.T) {
			f := newChatFixture(t)
			f.newChat(t)
			p := f.app.pane
			d := &p.input.doc
			switch operation {
			case "删除再撤销":
				f.tt.SetClipboard(fence)
				f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
				f.tt.Key(0, ui.KeyBackspace)
				f.tt.Key(ui.Cmd, ui.KeyZ)
			case "粘贴第三个字符", "重做粘贴":
				f.tt.Type("``")
				f.tt.SetClipboard("`")
				f.tt.Key(ui.Cmd|ui.Shift, ui.KeyV)
				if operation == "重做粘贴" {
					f.tt.Command("undo")
					f.tt.Command("redo")
				}
			case "撤销自动转换":
				for range 3 {
					f.tt.Type("`")
				}
				if !d.Text().ParagraphStyleAt(0).CodeBlock {
					t.Fatal("逐字输入没有切换代码块")
				}
				f.tt.Command("undo")
			}
			if p.draft != fence || d.Text().ParagraphStyleAt(0).CodeBlock {
				t.Fatalf("应为原文，实际 %q，可重做 %t", p.draft, d.CanRedo())
			}
			switch operation {
			case "删除再撤销":
				f.tt.Key(ui.Cmd, ui.KeyY)
				if p.draft != "``" {
					t.Fatalf("重做删除得到 %q", p.draft)
				}
			case "撤销自动转换":
				f.tt.Command("redo")
				if !d.Text().ParagraphStyleAt(0).CodeBlock {
					t.Fatal("丢失重做")
				}
			}
		})
	}
}
