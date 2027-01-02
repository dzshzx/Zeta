package hub

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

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
	h.Leave(bgID, false, nil)
	if !link.Closed() {
		t.Fatal("后台对话关掉以后对话连接还留着")
	}
}

func TestAwayClosesChatConnAfterFailedBackgroundOpen(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				return nil, errors.New("session gone")
			}
			return nil, nil
		})
	}
	h.Start()
	h.SetAway(true)

	var openErr error
	h.OpenBackground(BackgroundOpenSpec{Backend: id, SessionID: "sid-gone"}, func(_ string, err error) {
		openErr = err
	})
	if openErr == nil {
		t.Fatal("预期后台打开失败")
	}
	link := f.link()
	if link == nil || !link.Closed() {
		t.Fatalf("后台打开失败后空闲对话连接还留着：%v", link)
	}
}

func TestAwayClosesChatConnAfterCancelledBackgroundOpen(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	release := make(chan struct{})
	openDone := make(chan error, 1)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				select {
				case <-openEntered:
				default:
					close(openEntered)
				}
				<-release
				return nil, errors.New("cancelled")
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var id, convID string
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		id = x.ID
		ah.hub.Start()
		ah.hub.SetAway(true)
		convID = ah.hub.OpenBackground(BackgroundOpenSpec{Backend: id, SessionID: "sid-cancel"}, func(_ string, err error) {
			openDone <- err
		})
	})
	<-openEntered

	var link *hubtest.ChatLink
	ah.do(func() {
		if ch := ah.hub.Conv(convID); ch == nil || !ch.Opening {
			t.Fatalf("预期在途打开，实际 %+v", ch)
		}
		link = d.Chat(id)
		ah.hub.Leave(convID, false, nil)
	})
	close(release)
	<-openDone
	ah.waitFor(t, 3*time.Second, "取消在途后台打开并收尾后关闭空闲对话连接", func() bool {
		return link != nil && link.Closed()
	})
}

func TestAwayKeepsChatConnWhileCoreCallInFlight(t *testing.T) {
	d := hubtest.NewDevices()
	callEntered := make(chan struct{})
	release := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "system.cli_update" {
				close(callEntered)
				<-release
				return json.RawMessage(`{"ok":true,"before":"1.5.21","version":"1.5.22"}`), nil
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var (
		id string
		r  *Remote
	)
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		id = x.ID
		ah.hub.Start()
		r = ah.hub.Remote(id)
	})
	callDone := make(chan error, 1)
	go func() {
		_, err := r.Core.Caller().Call(context.Background(), "system.cli_update", map[string]any{"harness": "agy"})
		callDone <- err
	}()
	<-callEntered

	var link *hubtest.ChatLink
	ah.do(func() {
		link = d.Chat(id)
		ah.hub.SetAway(true)
	})
	if link == nil || link.Closed() {
		t.Fatal("核心 RPC 还在途，切后台不该关对话连接")
	}

	close(release)
	if err := <-callDone; err != nil {
		t.Fatalf("核心 RPC 失败：%v", err)
	}
	ah.do(func() {})
	if !link.Closed() {
		t.Fatal("核心 RPC 结束后且仍在后台，空闲对话连接还留着")
	}
}
