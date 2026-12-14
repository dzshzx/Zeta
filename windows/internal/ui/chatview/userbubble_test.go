package chatview

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestUserBubbleActionsDoNotMoveMessage(t *testing.T) {
	ch := New()
	edited := ""
	ch.EditUser = func(it items.Item, later int) { edited = it.ID }
	const text = "测试复制 **标题**，保留格式。"
	ch.SetItems([]items.Item{{Kind: items.User, ID: "question", Text: text, Rewindable: true}})
	tt := newTester(t, ch, 950, 380, false)
	tt.Frame()
	r, ok := tt.Find(text)
	if !ok {
		t.Fatal("找不到提问")
	}
	tt.MoveTo(ui.Point{X: r.X + 4, Y: r.Y + 4})
	tt.Frame()
	if after, _ := tt.Find(text); after != r {
		t.Fatalf("工具出现导致提问移位 %+v -> %+v", r, after)
	}
	uitest.Click(t, tt, locales.ChatCopyMessage())
	if got := tt.Clipboard(); got != text {
		t.Fatalf("消息复制成了 %q", got)
	}
	if md, err := tt.ClipboardData().Read(transfer.Markdown); err != nil || string(md) != text {
		t.Fatalf("消息粘贴到编辑器后无法还原格式 %q %v", md, err)
	}
	uitest.Click(t, tt, locales.ChatEditMessage())
	if edited != "question" {
		t.Fatalf("没有编辑正确的消息 %q", edited)
	}
	tt.MoveTo(ui.Point{X: 18, Y: 361})
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ChatEditMessage()); ok {
		t.Fatal("指针移开后没有收起操作")
	}
}

func TestLongUserBubbleSearchAndCopy(t *testing.T) {
	ch := New()
	text := "请看这段日志。\n" + strings.Repeat("原样保留 🙂 \\test\\input.go\n", 326) + "处理中断的位置"
	ch.SetItems([]items.Item{{Kind: items.User, ID: "long", Text: text}})
	tt := newTester(t, ch, 840, 520, false)
	tt.Frame()
	if _, ok := tt.Find(text); ok {
		t.Fatal("长消息不应默认铺满屏幕")
	}
	ch.SetFind("中断")
	tt.Frame()
	hits, n := ch.FindCount()
	if n != 1 {
		t.Fatalf("在折叠消息里没有查到中断 %d/%d", hits, n)
	}
	var preview string
	for _, s := range tt.Texts() {
		if strings.Contains(s, "中断") {
			preview = s
			break
		}
	}
	if !strings.Contains(preview, "处理中断的位置") || len(preview) > 512 {
		t.Fatalf("应就地展示包含命中的片段 %q", preview)
	}
	r, _ := tt.Find(preview)
	tt.MoveTo(ui.Point{X: r.X + 4, Y: r.Y + 4})
	tt.Frame()
	uitest.Click(t, tt, locales.ChatCopyMessage())
	if got := tt.Clipboard(); got != text {
		t.Fatalf("复制长度 %d，想要整条消息 %d", len(got), len(text))
	}
	ch.SetFind("")
	tt.Frame()
	uitest.Click(t, tt, locales.ChatExpandMessage())
	tt.Frame()
	if _, ok := tt.Find(text); !ok {
		t.Fatal("展开后仍然只有摘要")
	}
	ch.ScrollToEnd()
	tt.Frame()
	uitest.Click(t, tt, locales.ChatCollapseMessage())
	tt.Frame()
	if _, ok := tt.AccessNamed(locales.ChatExpandMessage()); !ok {
		t.Fatal("无法重新收起完整消息")
	}
}

func TestCopyAnswerRichFormats(t *testing.T) {
	ch := New()
	const text = "请看 **这段** 和 `file.go`。"
	ch.SetItems([]items.Item{{Kind: items.Answer, ID: "a", Text: text}})
	tt := newTester(t, ch, 800, 400, false)
	tt.Frame()
	uitest.Click(t, tt, locales.CommonCopy())
	data := tt.ClipboardData()
	raw, _ := data.Read(transfer.Markdown)
	html, _ := data.Read(transfer.HTML)
	if tt.Clipboard() != text || string(raw) != text || !strings.Contains(string(html), "<b>这段</b>") || !strings.Contains(string(html), "<code>file.go</code>") {
		t.Fatalf("回答复制缺少原文或富文本，Markdown 为 %q，HTML 为 %q", raw, html)
	}
}
