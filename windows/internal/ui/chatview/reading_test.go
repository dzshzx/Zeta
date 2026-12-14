package chatview

import (
	"math"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

func TestReadingPositionInsideLongAnswer(t *testing.T) {
	ch, tt := questionTester(12)
	if ch.Position().ID != "" {
		t.Fatal("底部不应锁定阅读位置")
	}
	if err := ch.Splice(5, 1, []items.Item{{ID: "long", Kind: items.Answer, Text: strings.Repeat("关于之前的问题还有这几条建议。\n\n", 90)}}); err != nil {
		t.Fatal(err)
	}
	ch.ScrollToRow(5)
	tt.Frame()
	// 滚到长回答中途。切换后不能只回到这条回答开头。
	ch.reading.scroll.Y += 371
	tt.Frame()
	tt.Frame()
	pos := ch.Position()
	if pos.ID != "long" || pos.offset < 365 {
		t.Fatalf("阅读位置 %+v", pos)
	}
	other, view := questionTester(2)
	other.SetItems(append([]items.Item{{ID: "older", Kind: items.User, Text: "匆忙中漏看了什么？"}}, ch.Items()...))
	other.Resume(pos)
	for range 5 {
		view.Frame()
	}
	if got := other.Position(); got.ID != pos.ID || math.Abs(float64(got.offset-pos.offset)) > 1 {
		t.Fatalf("有新历史时定位 %+v，想要 %+v", got, pos)
	}
	other.ScrollToEnd()
	view.Frame()
	view.Frame()
	if other.Position().ID != "" {
		t.Fatal("回到底部没有重新跟随新消息")
	}
}

func TestReadingPositionMissingRow(t *testing.T) {
	ch, tt := questionTester(15)
	ch.Resume(ReadingPosition{ID: "已删除"})
	tt.Frame()
	tt.Frame()
	if !ch.AtEnd() || ch.Position().ID != "" {
		t.Fatal("消息已删除不应跳转到其他消息")
	}
}
