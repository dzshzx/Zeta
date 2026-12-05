package chatpage

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// 输入框空着时就有三行高，随内容长高，到上限（窗口高度的三分之一）后不再长、在框里滚动；窗口高了上限跟着高。
// 内容用拉丁字母：框的行高按正文字体算，中文落到后备字体上时一行更高，那是字体的事，各机器装的中文字体也不同。
func TestComposerHeight(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	const pad = 10 // 输入框上下的内边距
	empty := f.draftHeight(t)
	line := (empty - pad) / composerMinLines // 实际排出来的一行有多高
	if line < composerFontSize || line > 2*composerFontSize {
		t.Fatalf("empty input %.1f: a line of %.1f", empty, line)
	}
	// 五行：比空着时高出两行
	f.app.pane.draft = strings.Repeat("line\n", 4) + "line"
	f.tt.Frame()
	if five := f.draftHeight(t); max(five-(empty+2*line), empty+2*line-five) > 0.5 { // 行高不是整数，允许取整的误差
		t.Errorf("five lines %.1f, empty %.1f, line %.1f", five, empty, line)
	}
	// 一百行：停在窗口高度的三分之一（差不到一行），不把对话挤没
	f.app.pane.draft = strings.Repeat("line\n", 99) + "line"
	for _, winH := range []float32{860, 1400} {
		f.tt.SetSize(1280, int(winH))
		f.tt.Frame()
		capped := f.draftHeight(t) - pad
		if capped > winH/3 || capped < winH/3-line {
			t.Errorf("window %.0f: input %.1f, want just under a third", winH, capped)
		}
	}
	// 到上限后在框里滚动：在最后一行打字，光标仍在框里看得见
	f.click(t, "消息")
	f.tt.Key(ui.Ctrl, ui.KeyEnd)
	f.tt.Type("末")
	box, _ := f.tt.Access("消息")
	if caret, ok := f.tt.TextCaret(); !ok || caret.Y < box.Bounds.Y || caret.Y+caret.H > box.Bounds.Y+box.Bounds.H {
		t.Errorf("caret %v outside the input %v", caret, box.Bounds)
	}
	// 小窗口里也不少于手机版的 6 行
	if got := composerMaxLines(300, line); got != 6 {
		t.Errorf("small window max %d", got)
	}
}

// draftHeight 是输入框的高度（DIP）。
func (f *chatFixture) draftHeight(t *testing.T) float32 {
	t.Helper()
	a, ok := f.tt.Access("消息")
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

// contextNotes 按工具的 Caps.AutoCompact 决定是否展示自动压缩关闭提示和压缩点：不支持自动压缩的工具（如 agy）不显示不适用提示。
func TestContextNotesAutoCompact(t *testing.T) {
	tokens := int64(50000)
	compactAt := int64(180000)
	off := false
	u := usage.Usage{
		ContextTokens: &tokens,
		AutoCompact:   &off,
		CompactAt:     &compactAt,
	}
	withCap := contextNotes(u, true)
	if !slices.Contains(withCap, locales.ComposerContextOff()) {
		t.Fatalf("支持自动压缩时应提示已关闭：%q", withCap)
	}
	withoutCap := contextNotes(u, false)
	if slices.Contains(withoutCap, locales.ComposerContextOff()) || slices.Contains(withoutCap, locales.ComposerContextFullOff()) {
		t.Fatalf("不支持自动压缩时不应显示关闭提示：%q", withoutCap)
	}
	if !slices.Contains(withoutCap, locales.ComposerContextMeasured()) {
		t.Fatalf("不支持自动压缩时应显示实测值提示：%q", withoutCap)
	}
	on := true
	u.AutoCompact = &on
	withoutCapOn := contextNotes(u, false)
	for _, line := range withoutCapOn {
		if strings.Contains(line, usage.FormatTokens(compactAt)) {
			t.Fatalf("不支持自动压缩时不应显示自动压缩点：%q", withoutCapOn)
		}
	}
}
