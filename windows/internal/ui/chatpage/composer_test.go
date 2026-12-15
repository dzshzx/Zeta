package chatpage

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestComposerCardAlignsWithAnswer(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"answer","id":"a1","text":"这是一行回答"}]`)
	f.click(t, "消息")
	f.tt.Type("正在输入")
	f.tt.Key(ui.Cmd, ui.KeyHome)
	f.tt.Frame()
	answer, ok := f.tt.Find("这是一行回答")
	caret, visible := f.tt.TextCaret()
	if !ok || !visible || absDiff(caret.X-answer.X, composerPadding+draftPadding) > 1 {
		t.Fatalf("回答 %v 应与输入卡片左边线对齐，光标 %v 留出卡片内边距", answer, caret)
	}
	for _, win := range []float32{1302, 980, 700} {
		f.tt.Resize(win, 802)
		f.tt.Frame()
		field, exists := f.tt.Find("消息")
		ans, shown := f.tt.Find("这是一行回答")
		width := min(float32(736), win-f.shell.width-1-2*12)
		left := (win + f.shell.width + 1 - width) / 2
		if !exists || !shown || absDiff(ans.X, left) > 1 || absDiff(field.X, left+12) > 1 || absDiff(field.W, width-24) > 1 {
			t.Fatalf("窗口 %.0f 下正文和输入卡片应共用 %.0f 宽居中列，正文 %v，输入框 %v", win, width, ans, field)
		}
	}
}

func absDiff(a, b float32) float32 { return max(a-b, b-a) }

func TestComposerHeight(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	empty := f.draftHeight(t)
	line := empty / composerMinLines // 实际排出来的一行有多高
	if line < composerFontSize || line > 2*composerFontSize {
		t.Fatalf("empty input %.1f: a line of %.1f", empty, line)
	}
	// 五行：按实际多出的行数增高
	f.app.pane.draft = strings.Repeat("line\n", 4) + "line"
	tester.Refresh(f.tt)
	want := 5 * line
	if five := f.draftHeight(t); max(five-want, want-five) > 0.5 { // 行高不是整数，允许取整的误差
		t.Errorf("five lines %.1f, empty %.1f, line %.1f", five, empty, line)
	}
	// 一百行：停在窗口高度的三分之一（差不到一行），不把对话挤没
	f.app.pane.draft = strings.Repeat("line\n", 99) + "line"
	for _, winH := range []float32{860, 1400} {
		f.tt.Resize(1280, winH)
		tester.Refresh(f.tt)
		capped := f.draftHeight(t)
		if capped > winH/3 || capped < winH/3-line {
			t.Errorf("window %.0f: input %.1f, want just under a third", winH, capped)
		}
	}
	f.click(t, "消息")
	f.tt.Key(ui.Ctrl, ui.KeyEnd)
	f.tt.Type("末")
	box, _ := f.tt.AccessNamed("消息")
	if caret, ok := f.tt.TextCaret(); !ok || caret.Y < box.Bounds.Y || caret.Y+caret.H > box.Bounds.Y+box.Bounds.H {
		t.Errorf("caret %v outside the input %v", caret, box.Bounds)
	}
	// 常规最小窗口仍可输入六行，放大到 200% 后给最后的回答留出空间。
	f.tt.Resize(900, 480)
	tester.Refresh(f.tt)
	if h := f.draftHeight(t); h < 6*line-1 || h > max(480.0/3, 6*line)+1 {
		t.Errorf("窗口高 480 时输入区文字高 %.1f，实际行高 %.1f", h, line)
	}
	f.tt.Resize(900, 240)
	tester.Refresh(f.tt)
	if got := f.draftHeight(t); got > line+1 {
		t.Errorf("窗口只有 240 高时，长草稿仍占据 %.1f", got)
	}
}

func (f *chatFixture) draftHeight(t *testing.T) float32 {
	t.Helper()
	a, ok := f.tt.AccessNamed("消息")
	if !ok {
		t.Fatalf("no input in %q", f.tt.Texts())
	}
	return a.Bounds.H
}

// 输入法正在组字时一轮回答结束（输入栏上面的「正在回答」等状态条随之消失），输入框还是原来那个：焦点和组到一半的字都在，
// 接着上屏的字进输入框。输入框要是跟着上面状态条的个数换了身份，Windows 会取消正在组的字。
func TestComposingSurvivesTurnEnd(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"busy":true,"status":"正在回答"`)
	f.click(t, "消息")
	f.tt.Type("先打的")
	f.tt.Compose("ni hao", 6)
	f.tt.Frame()
	f.push(`"busy":false,"status":""`)
	if !f.tt.Focused("消息") {
		t.Fatal("回答结束后输入框丢了焦点")
	}
	if caret, ok := f.tt.TextCaret(); !ok || caret.H == 0 {
		t.Fatal("回答结束后输入法没在输入框上组字")
	}
	f.tt.Type("你好")
	if got := f.app.pane.draft; got != "先打的你好" {
		t.Fatalf("输入框里是 %q", got)
	}
}

func TestContextNotesAutoCompact(t *testing.T) {
	tokens := int64(50000)
	compactAt := int64(180000)
	compactFrac := float32(0.9)
	off := false
	u := usage.Usage{
		ContextTokens: &tokens,
		AutoCompact:   &off,
		CompactAt:     &compactAt,
	}
	withCap := contextNotes(u, true)
	if !slices.Equal(withCap, []string{locales.ComposerContextOff()}) {
		t.Fatalf("支持自动压缩且关闭时 = %q, want [%q]", withCap, locales.ComposerContextOff())
	}
	withoutCap := contextNotes(u, false)
	if len(withoutCap) != 0 {
		t.Fatalf("不支持自动压缩且常态实测时应为空：%q", withoutCap)
	}
	on := true
	u.AutoCompact = &on
	u.CompactFraction = &compactFrac
	u.Compactions = 2
	u.Model = "claude-opus-5-5"
	u.AppliedEffort = "high"
	withoutCapOn := contextNotes(u, false)
	if !slices.Equal(withoutCapOn, []string{"Opus 5.5 · 思考 高", "已压缩 2 次"}) {
		t.Fatalf("不支持自动压缩时不应显示自动压缩点：%q", withoutCapOn)
	}
	withCapOn := contextNotes(u, true)
	if !slices.Equal(withCapOn, []string{"Opus 5.5 · 思考 高", "自动压缩 180K（90%） · 已压缩 2 次"}) {
		t.Fatalf("支持自动压缩时合并行不对：%q", withCapOn)
	}
	u.CompactFraction = nil
	u.Compactions = 0
	u.Model = ""
	u.AppliedEffort = ""
	if got := contextNotes(u, true); !slices.Equal(got, []string{"自动压缩 180K"}) {
		t.Fatalf("无比例自动压缩点 = %q", got)
	}
}

func TestComposerHintFollowsToolAndIME(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	hint := func(want string) {
		t.Helper()
		f.tt.Frame()
		field, ok := f.tt.AccessByRole(ui.RoleTextField, locales.ComposerMessage())
		if !ok || field.Description != want || !f.tt.Focused(locales.ComposerMessage()) {
			t.Fatalf("输入区提示 %q，预期 %q，焦点 %t", field.Description, want, f.tt.Focused(locales.ComposerMessage()))
		}
	}
	f.push(`"harness":"codex"`)
	hint(locales.ComposerDescribe("Codex"))
	f.push(`"busy":true`)
	hint(locales.ComposerHintBusy("Codex"))
	f.tt.Compose("shi", 3)
	hint("")
	f.push(`"busy":false`)
	hint("")
	f.tt.Compose("", 0)
	hint(locales.ComposerDescribe("Codex"))
	f.tt.Type("试")
	hint("")
	f.tt.Key(ui.Cmd, ui.KeyZ)
	hint(locales.ComposerDescribe("Codex"))
}
