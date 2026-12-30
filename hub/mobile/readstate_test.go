package mobile

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestSessionReadingBottomSeenAndSessionReadEvent(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	var mu sync.Mutex
	var readEvents []Event
	var sawUrgent bool
	c.SetEventHandler(func(ev Event) {
		if ev.Type == hub.EventSessionRead {
			mu.Lock()
			readEvents = append(readEvents, ev)
			sawUrgent = c.awayUrgent.Load()
			mu.Unlock()
		}
	})
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Title: "会话一", Updated: 10})
	d.PushReadState(id, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "完成"},
		},
	})
	c.Do(func() {})

	// 通过 mobile RPC 设置上翻，再通过 session.seen 手动标已读并验证 sessionRead 事件。
	call[OKReply](t, c, "session.reading_bottom", map[string]any{"at_bottom": false})
	c.Do(func() {
		if got := c.hub.Status(hostlink.Session{Backend: id, ID: "s1"}, hub.Local{}).Activity; got != hub.Unread {
			t.Fatalf("expected Unread before seen, got %v", got)
		}
	})
	c.awayUrgent.Store(false)
	call[OKReply](t, c, "session.seen", map[string]any{"backend": id, "id": "s1"})
	until(t, c, changed, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(readEvents) == 1
	})
	mu.Lock()
	got := slices.Clone(readEvents)
	urgent := sawUrgent
	mu.Unlock()
	if got[0].Backend != id || got[0].SessionID != "s1" || got[0].Seq == 0 {
		t.Fatalf("unexpected sessionRead event: %+v", got[0])
	}
	if !urgent {
		t.Fatal("EventSessionRead should mark awayUrgent so Android withdraws notifications promptly")
	}
	call[OKReply](t, c, "session.reading_bottom", map[string]any{"at_bottom": true})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if d.ReadState(id)["s1"].SeenAt == 100 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session.seen did not reach host readstate: %+v", d.ReadState(id))
}

func TestSessionWindowFocusedRPC(t *testing.T) {
	c, d, _ := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				l.Push(`{"type":"conv.state","conv":"` + call.Conv() + `","full":true,"session":"s1","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":100}`)
			}
			return nil, nil
		})
	}
	id := addDevice(t, c, d, hostlink.Session{ID: "s1", Title: "分屏焦点", Updated: 10})
	d.PushReadState(id, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "未读"},
		},
	})
	call[OKReply](t, c, "session.window_focused", map[string]any{"focused": false})
	c.Do(func() {
		c.hub.OpenSession(hostlink.Session{Backend: id, ID: "s1", Harness: "agy"})
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ready := false
		c.Do(func() {
			if ch := c.hub.Conv(c.hub.ForegroundID()); ch != nil && ch.Conv != nil && ch.Conv.ReadyForRead() {
				ready = true
			}
		})
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !slices.Contains(d.Watching(), id) {
		t.Fatal("session.window_focused(false) must not drop WatchSessions")
	}
	c.Do(func() {
		if got := c.hub.Status(hostlink.Session{Backend: id, ID: "s1"}, hub.Local{}).Activity; got != hub.Unread {
			t.Fatalf("unfocused window must keep Unread, got %v", got)
		}
	})
	call[OKReply](t, c, "session.window_focused", map[string]any{"focused": true})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if d.ReadState(id)["s1"].SeenAt == 100 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session.window_focused(true) did not auto-mark read: %+v", d.ReadState(id))
}
