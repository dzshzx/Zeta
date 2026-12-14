package chatpage

import (
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
)

func TestReadingPositionFollowsOpenConversation(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetSize(800, 480)
	f.click(t, "修登录页")
	p := f.app.pane
	if !p.list.AtEnd() {
		t.Fatal("首次打开应在底部")
	}
	p.list.ScrollToRow(1)
	f.tt.Frame()
	f.tt.Frame()
	want := p.list.Position()
	if want.ID == "" {
		t.Fatal("还在底部，无法验证回到阅读位置")
	}
	f.newChat(t)
	if got := f.app.pane.list.Position(); got.ID != "" {
		t.Fatalf("读到了上一条会话的位置 %+v", got)
	}
	f.click(t, "修登录页")
	for range 4 {
		f.tt.Frame()
	}
	got := f.app.pane.list.Position()
	if got.ID != want.ID {
		t.Fatalf("切回对话时应恢复 %q，实际 %q", want.ID, got.ID)
	}
	f.click(t, locales.ChatScrollToBottom())
	f.tt.Frame()
	f.tt.Frame()
	if !f.app.pane.list.AtEnd() {
		t.Fatalf("点击回到底部后仍在历史消息 %+v", f.app.pane.list.Position())
	}
	f.newChat(t)
	f.click(t, "修登录页")
	f.tt.Frame()
	if !f.app.pane.list.AtEnd() {
		t.Fatalf("回到底部后切换会话不应恢复旧位置，实际 %+v，记住了 %+v", f.app.pane.list.Position(), f.app.reading)
	}
}
