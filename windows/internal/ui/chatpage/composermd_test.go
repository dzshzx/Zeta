package chatpage

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 打字时样式跟着当前的文字走：每帧给输入框的区间是按这一帧的草稿算的；标记符号排在最后，压过加粗。
func TestDraftMarksFollowTyping(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.click(t, "消息")
	f.tt.Type("看 **这里**")
	f.tt.Frame()
	p := f.app.pane
	if p.draft != "看 **这里**" {
		t.Fatalf("draft %q", p.draft)
	}
	k := widget.For(false)
	got := p.marks.Of(k, p.draft, func(string, []ui.TextRange) { t.Error("这一帧应已按当前草稿算过区间，不该再重算") })
	want := []ui.TextRange{
		{Start: 2, End: 8, Weight: 700},
		{Start: 2, End: 4, Color: k.Tertiary, Weight: 400},
		{Start: 6, End: 8, Color: k.Tertiary, Weight: 400},
	}
	if len(got) != len(want) {
		t.Fatalf("ranges %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("range %d: %v, want %v", i, got[i], want[i])
		}
	}
}
