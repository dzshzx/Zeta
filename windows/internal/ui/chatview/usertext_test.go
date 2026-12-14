package chatview

import (
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
)

func TestUserTextMarksAndFind(t *testing.T) {
	ch := New()
	it := items.Item{Kind: items.User, ID: "u1", Text: "改 **加粗** `gradle`"}
	ch.SetItems([]items.Item{it})
	k := widget.For(false)
	marks := ch.userMarks(k, it)
	soft, strong := k.FindMatch, k.FindCurrent
	matches := []Match{{Item: "u1", Start: len("改 **加粗** `"), End: len(it.Text) - 1}}
	spans := styledSpans(it.Text, marks, matches, 0, soft, strong)
	var text string
	for _, s := range spans {
		text += s.Text
	}
	if text != it.Text {
		t.Fatalf("拼回来的字 %q，原文 %q", text, it.Text)
	}
	type runLook struct {
		color, background style.Color
		weight            style.Weight
	}
	want := map[string]runLook{
		"**":     {color: k.Tertiary, weight: widget.WeightBody},
		"加粗":     {weight: widget.WeightStrong},
		"`":      {color: k.Tertiary, weight: widget.WeightBody},
		"gradle": {color: k.Purple, background: strong},
	}
	for _, s := range spans {
		appearance := style.Resolve(s.Style)
		look := runLook{color: appearance.TextColor(), background: appearance.Background(), weight: appearance.FontWeight()}
		w, ok := want[s.Text]
		if !ok {
			continue
		}
		if look != w {
			t.Errorf("%q 的字色、字重和搜索底色 = %+v，应为 %+v", s.Text, look, w)
		}
	}
	if got := ch.userMarks(k, it); &got[0] != &marks[0] {
		t.Error("原文和配色没变时应照用算好的区间")
	}
}

func TestPeerTextNotMarked(t *testing.T) {
	ch := New()
	peer := items.Item{Kind: items.User, ID: "p1", Peer: "home-repo-e8", Text: "**已合入**"}
	ch.SetItems([]items.Item{peer})
	var plain bool
	tt := tester.New(t, func() {
		ch.bubbleText(peer)
		plain = len(ch.marks) == 0
	}, 400, 300)
	tt.Frame()
	if !plain {
		t.Fatal("会话消息不该算着色区间")
	}
}
