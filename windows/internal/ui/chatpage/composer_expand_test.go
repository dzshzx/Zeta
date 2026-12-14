package chatpage

import (
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestExpandedEditorSelectionAndSend(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("短消息")
	f.notSee(t, locales.ComposerExpand())
	f.tt.Type("\n改动待核对")
	f.tt.Key(ui.Cmd, ui.KeyHome)
	f.tt.Key(ui.Shift, ui.KeyRight)
	old := f.draftHeight(t)
	f.click(t, locales.ComposerExpand())
	f.tt.Frame()
	if got := f.draftHeight(t); got < 2*old || !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatalf("展开后输入框高度 %.1f，原高度 %.1f，焦点 %t", got, old, f.tt.Focused(locales.ComposerMessage()))
	}
	f.see(t, locales.ComposerExpandedKeys(), locales.ComposerCollapse())
	f.tt.Type("长")
	if f.app.pane.draft != "长消息\n改动待核对" {
		t.Fatalf("展开后选区丢失，草稿 %q", f.app.pane.draft)
	}
	f.tt.Key(ui.Cmd, ui.KeyEnd)
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Type("继续")
	if calls := f.sent("conv.send"); len(calls) > 0 || !strings.HasSuffix(f.app.pane.draft, "\n继续") {
		t.Fatalf("展开时回车未换行，发送 %v，草稿 %q", calls, f.app.pane.draft)
	}
	f.tt.Key(ui.Cmd, ui.KeyEnter)
	f.tt.Frame()
	if sent := f.sent("conv.send"); len(sent) != 1 || !strings.Contains(sent[0], `"text":"长消息\n改动待核对\n继续"`) {
		t.Fatalf("Ctrl+Enter 发送了 %q", sent)
	}
	if f.app.pane.editorExpanded || f.app.pane.draft != "" {
		t.Fatalf("发送成功后未还原输入区")
	}
}

func TestExpandedEditorScrollAndEscape(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.longChat()
	list, _ := f.tt.Find("对话内容")
	f.tt.Scroll(list.X+list.W/2, list.Y+list.H/2, 0, -2600)
	f.tt.Advance(time.Second)
	f.see(t, "回到底部")
	f.click(t, "消息")
	text := strings.Repeat("请将这些条目分别整理成表格。", 48)
	f.tt.Type(text)
	f.tt.Frame()
	f.click(t, locales.ComposerExpand())
	f.tt.Frame()
	f.notSee(t, "回到底部")
	f.tt.Compose("wan", 3)
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Type("完")
	if !f.app.pane.editorExpanded || f.app.pane.draft != text+"完" {
		t.Fatal("组字中断或回车误发送")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.see(t, "回到底部")
	if f.app.pane.editorExpanded || !f.tt.Focused(locales.ComposerMessage()) || f.app.pane.draft != text+"完" {
		t.Fatal("Esc 没有恢复对话或草稿")
	}
	f.tt.Key(0, ui.KeyEnter)
	if sent := f.sent("conv.send"); len(sent) != 1 {
		t.Fatalf("普通模式回车发送 %d 次", len(sent))
	}
}

func TestExpandedEditorAttachmentsAndNarrowWidth(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pickReturns(localFiles(t)["需求说明.pdf"])
	f.tt.Key(ui.Cmd, ui.KeyU)
	f.tt.Type("说明\n第二行")
	f.click(t, locales.ComposerExpand())
	for _, size := range [][2]int{{1200, 820}, {720, 480}, {960, 620}} {
		f.tt.SetSize(size[0], size[1])
		f.tt.Frame()
		draft, ok := f.tt.Access("消息")
		send, ready := f.tt.AccessByRole(ui.RoleButton, "发送")
		if !ok || !ready || draft.Bounds.H < 60 || draft.Bounds.Y+draft.Bounds.H > send.Bounds.Y+0.5 || send.Bounds.X+send.Bounds.W > float32(size[0]) || send.Bounds.Y+send.Bounds.H > float32(size[1]) {
			t.Fatalf("窗口 %v 输入框 %v 发送按钮 %v", size, draft.Bounds, send.Bounds)
		}
		f.see(t, "需求说明.pdf", locales.ComposerCollapse())
	}
	f.click(t, locales.ComposerCollapse())
	f.tt.Frame()
	f.see(t, "需求说明.pdf")
	if !f.tt.Focused("消息") || f.app.pane.editorExpanded || f.app.pane.draft != "说明\n第二行" {
		t.Fatal("点击收起时草稿或焦点丢失")
	}
}

func TestExpandedEditorBlankAndFind(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("第一行\n第二行")
	f.click(t, locales.ComposerExpand())
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(0, ui.KeyBackspace)
	f.tt.Key(ui.Cmd, ui.KeyEnter)
	if !f.app.pane.editorExpanded || len(f.sent("conv.send")) != 0 {
		t.Fatal("空输入误发送或退出编辑")
	}
	f.tt.Type("多行\n输入")
	f.tt.Key(ui.Cmd, ui.KeyF)
	f.tt.Frame()
	if f.app.pane.editorExpanded || !f.tt.Focused(locales.FindPlaceholder()) {
		t.Fatal("对话查找没有显示在正文上方")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if !f.tt.Focused("消息") || f.app.pane.draft != "多行\n输入" {
		t.Fatal("查找后未恢复草稿或焦点")
	}
}

func TestExpandedEditEscapeKeepsChanges(t *testing.T) {
	f := openedForActions(t)
	f.click(t, locales.ComposerMessage())
	f.tt.Type("编辑前的草稿")
	f.menu(t, "看看有什么文件", locales.CommonEdit())
	f.click(t, locales.ComposerMessage())
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("改成\n两行")
	f.click(t, locales.ComposerExpand())
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	p := f.app.pane
	if p.editorExpanded || p.acts.editing == nil || p.draft != "改成\n两行" {
		t.Fatalf("第一次 Esc 应收起并保留更改，草稿 %q，编辑 %t", p.draft, p.acts.editing != nil)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if p.acts.editing != nil || p.draft != "编辑前的草稿" {
		t.Fatalf("第二次 Esc 应恢复原草稿，实际 %q", p.draft)
	}
}

func TestExpandedAsyncQuestionKeepsEnter(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetSize(560, 360)
	f.tt.Frame()
	f.tt.Type("还有\n一半")
	f.click(t, locales.ComposerExpand())
	f.push(`"busy":true,"prompts":[{"kind":"permission","request_id":"async","tool_name":"AskUserQuestion","async_question":true,"no_clarify":true,"questions":[{"question":"选一个环境","answer_key":"key","options":[{"label":"测试环境"}]}]}]`)
	f.tt.Frame()
	if h := f.draftHeight(t); h < 42 {
		t.Fatalf("后台问题挤掉了正在编辑的输入框，高度 %.1f", h)
	}
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Type("未写完")
	f.tt.Frame()
	p := f.app.pane
	if !p.editorExpanded || !f.tt.Focused(locales.ComposerMessage()) || p.draft != "还有\n一半\n未写完" || len(f.sent("conv.send")) > 0 {
		t.Fatalf("问题出现后展开状态 %t，草稿 %q", p.editorExpanded, p.draft)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.click(t, locales.ComposerExpand())
	f.tt.Frame()
	if !p.editorExpanded || len(f.sent("conv.answer")) > 0 {
		t.Fatal("异步问题仍在时无法重新展开或误跳过问题")
	}
	f.see(t, locales.NotifyQuestions(), "选一个环境")
	f.click(t, locales.NotifyQuestions())
	f.see(t, "测试环境")
	if p.editorExpanded {
		t.Fatal("展开问题卡后输入框仍占满窗口")
	}
	f.tt.SetSize(900, 700)
	f.tt.Frame()
	f.click(t, locales.ComposerExpand())
	f.push(`"prompts":[]`)
	if !p.editorExpanded {
		t.Fatal("问题结束后编辑器被意外收起")
	}
}

func TestExpandedEditorHidesOutline(t *testing.T) {
	f := openedForActions(t)
	f.click(t, locales.ComposerMessage())
	f.tt.Type("保留\n当前草稿")
	f.click(t, locales.ComposerExpand())
	f.click(t, locales.ChatActions())
	f.see(t, locales.ShortcutFind())
	f.notSee(t, locales.ChatQuestions())
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.click(t, locales.ComposerCollapse())
	f.click(t, locales.ChatActions())
	f.see(t, locales.ChatQuestions())
}
