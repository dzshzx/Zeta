package mobile

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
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
