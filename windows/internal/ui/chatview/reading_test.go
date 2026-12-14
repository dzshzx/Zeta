package chatview

import (
	"math"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestReadingPositionInsideLongAnswer(t *testing.T) {
	ch, tt := questionTester(t, 12)
	if ch.Position().ID != "" {
		t.Fatal("底部不应锁定阅读位置")
	}
	if err := ch.Splice(5, 1, []items.Item{{ID: "long", Kind: items.Answer, Text: strings.Repeat("关于之前的问题还有这几条建议。\n\n", 90)}}); err != nil {
		t.Fatal(err)
	}
	ch.ScrollToRow(5)
	tt.Frame()
	// 滚到长回答中途。切换后不能只回到这条回答开头。
	ch.list.ScrollBy(371)
	tt.Frame()
	tt.Frame()
	pos := ch.Position()
	if pos.ID != "long" || pos.offset < 365 {
		t.Fatalf("阅读位置 %+v", pos)
	}
	other, view := questionTester(t, 2)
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
	ch, tt := questionTester(t, 15)
	ch.Resume(ReadingPosition{ID: "已删除"})
	tt.Frame()
	tt.Frame()
	if !ch.AtEnd() || ch.Position().ID != "" {
		t.Fatal("消息已删除不应跳转到其他消息")
	}
}

func expandedLog(t *testing.T) (*Chat, *ui.Tester) {
	t.Helper()
	ch, tt := questionTester(t, 26)
	const row = 4
	log := items.Item{ID: "log", Kind: items.User, Text: strings.Repeat("正在检查远程日志与本地的时间差。\n", 350)}
	if err := ch.Splice(row, 1, []items.Item{log}); err != nil {
		t.Fatal(err)
	}
	ch.ScrollToRow(row)
	tt.Frame()
	uitest.Click(t, tt, locales.ChatExpandMessage())
	tt.Frame()
	if !ch.isOpen("prompt:log") {
		t.Fatal("未展开日志")
	}
	return ch, tt
}

func TestReadingPositionInsideExpandedLog(t *testing.T) {
	ch, tt := expandedLog(t)
	ch.list.ScrollBy(1659)
	tt.Frame()
	tt.Frame()
	pos := ch.Position()
	if pos.ID != "log" || pos.offset < 1650 {
		t.Fatalf("未在日志中段 %+v", pos)
	}
	other, view := questionTester(t, 2)
	other.SetItems(append([]items.Item{{ID: "earlier", Kind: items.User, Text: "之前的问题"}}, ch.Items()...))
	other.Resume(pos)
	for range 5 {
		view.Frame()
	}
	if got := other.Position(); got.ID != pos.ID || !other.isOpen("prompt:log") || math.Abs(float64(got.offset-pos.offset)) > 1 || other.reading.resume.ID != "" {
		t.Fatalf("重开实际 %+v，展开 %t，期望 %+v", got, other.isOpen("prompt:log"), pos)
	}
}

func TestReadingPositionShorterMessage(t *testing.T) {
	ch, tt := questionTester(t, 24)
	ch.Resume(ReadingPosition{ID: ch.items[5].ID, offset: 1800})
	for range 5 {
		tt.Frame()
	}
	if got := ch.Position(); got.ID != ch.items[5].ID || got.offset > 300 || ch.reading.resume.ID != "" {
		t.Fatalf("消息缩短后套用了旧偏移，实际 %+v", got)
	}
}

func TestLongUserBubbleCollapseKeepsQuestion(t *testing.T) {
	ch, tt := expandedLog(t)
	ch.list.ScrollTo(4, s.End)
	tt.Frame()
	tt.Frame()
	if pos := ch.Position(); pos.ID != "log" || pos.offset < 2000 {
		t.Fatalf("未到日志末尾 %+v", pos)
	}
	uitest.Click(t, tt, locales.ChatCollapseMessage())
	tt.Frame()
	tt.Frame()
	if pos := ch.Position(); pos.ID != "log" || pos.offset > 1 || ch.isOpen("prompt:log") {
		t.Fatalf("收起后跳离了问题 %+v", pos)
	}
	if _, ok := tt.AccessNamed(locales.ChatExpandMessage()); !ok {
		t.Fatal("不能在原地重新展开")
	}
}
