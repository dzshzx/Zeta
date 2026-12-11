package chatview

import (
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 用户消息照输入框的样子着色（同一份 widget.MarkdownMarks，换成字节位置），字还是原文；查找命中的底色叠在着色上面。
func TestUserTextMarksAndFind(t *testing.T) {
	ch := New()
	it := items.Item{Kind: items.User, ID: "u1", Text: "改 **加粗** `gradle`"}
	ch.SetItems([]items.Item{it})
	k := widget.For(false)
	marks := ch.userMarks(k, it)
	soft, strong := k.FindMatch, k.FindCurrent
	spans := styledSpans(it.Text, marks, []Match{{Item: "u1", Start: len("改 **加粗** `"), End: len(it.Text) - 1}}, 0, soft, strong)
	var text string
	for _, s := range spans {
		text += s.Text
	}
	if text != it.Text {
		t.Fatalf("拼回来的字 %q，原文 %q", text, it.Text)
	}
	want := map[string]ui.Span{
		"**":     {Color: k.Tertiary, Weight: 400},
		"加粗":     {Weight: 700},
		"`":      {Color: k.Tertiary, Weight: 400},
		"gradle": {Color: k.Purple, Background: strong},
	}
	for _, s := range spans {
		w, ok := want[s.Text]
		if !ok {
			continue
		}
		if s.Color != w.Color || s.Weight != w.Weight || s.Background != w.Background {
			t.Errorf("%q：颜色 %v 字重 %d 底色 %v，应为 %v %d %v", s.Text, s.Color, s.Weight, s.Background, w.Color, w.Weight, w.Background)
		}
	}
	if got := ch.userMarks(k, it); &got[0] != &marks[0] {
		t.Error("原文和配色没变时应照用算好的区间")
	}
}

// 另一个会话发来的消息不着色：不是在输入框里写的。
func TestPeerTextNotMarked(t *testing.T) {
	ch := New()
	peer := items.Item{Kind: items.User, ID: "p1", Peer: "home-repo-e8", Text: "**已合入**"}
	ch.SetItems([]items.Item{peer})
	var plain bool
	tt := tester.New(func(c *ui.Context) {
		ch.bubbleText(c, peer)
		plain = len(ch.marks) == 0
	}, 400, 300)
	tt.Frame()
	if !plain {
		t.Fatal("会话消息不该算着色区间")
	}
}
