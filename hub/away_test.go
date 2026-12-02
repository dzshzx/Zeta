package hub

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
)

// 界面不在眼前时不留连接：会话列表订阅断开、列表留着上次的，聊天窗格的对话关掉后对话连接也关；
// 这期间别处叫 Refresh 也不重新订阅。回到眼前时重新订阅，对话连接等要用时再起。
func TestAwayDropsSubscriptionsAndIdleChatConn(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.Start()
	d.Push(id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "s1"}}})
	h.NewChat()
	link := f.link()
	if !slices.Contains(d.Watching(), id) || link == nil {
		t.Fatalf("起来后：订阅 %v，对话连接 %v", d.Watching(), link)
	}

	h.SetAway(true)
	if slices.Contains(d.Watching(), id) {
		t.Fatalf("不在眼前还订阅着：%v", d.Watching())
	}
	if link.Closed() {
		t.Fatal("聊天窗格的对话还开着，对话连接不该关")
	}
	if len(h.Sessions()) != 1 {
		t.Fatalf("断开订阅后列表没留着：%v", ids(h.Sessions()))
	}
	h.Refresh()
	if slices.Contains(d.Watching(), id) {
		t.Fatalf("不在眼前时 Refresh 又订阅了：%v", d.Watching())
	}

	h.CloseChat()
	if !link.Closed() {
		t.Fatal("没有开着的对话了，对话连接还留着")
	}

	chats, opened := d.Chats(), d.Opened(id)
	h.SetAway(false)
	if !slices.Contains(d.Watching(), id) || d.Opened(id) != opened+1 {
		t.Fatalf("回到眼前没重新订阅：%v，订阅过 %d 次", d.Watching(), d.Opened(id))
	}
	if d.Chats() != chats {
		t.Fatalf("回到眼前就起了对话连接：%d → %d", chats, d.Chats())
	}
	h.NewChat()
	if d.Chats() != chats+1 || f.link().Closed() {
		t.Fatalf("要用时没起新的对话连接：%d", d.Chats())
	}
}

// 不在眼前时后台还开着对话的那台，对话连接留着（对话在跑、要发通知）；后台对话关掉以后才关。
func TestAwayKeepsChatConnWhileBackgroundConvOpen(t *testing.T) {
	f := newChatFixture(t)
	h, id := f.hub, f.id
	h.Start()
	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{Backend: id, SessionID: "sid-bg"})
	link := f.link()

	h.SetAway(true)
	if link.Closed() {
		t.Fatal("后台还开着对话，对话连接被关了")
	}
	h.BackgroundLeave(bgID, nil)
	if !link.Closed() {
		t.Fatal("后台对话关掉以后对话连接还留着")
	}
}
