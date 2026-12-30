package hub

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func TestConvTableMergesConcurrentOpens(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	var openCount atomic.Int32
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("session") == "s-shared" {
				if openCount.Add(1) == 1 {
					close(openEntered)
				}
				<-releaseOpen
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"s-shared","busy":true}`)
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var hostID, fgID, bgReturnedID string
	bgDone := make(chan string, 1)
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		fgID = ah.hub.OpenSession(hostlink.Session{Backend: hostID, ID: "s-shared"})
		bgReturnedID = ah.hub.OpenBackground(BackgroundOpenSpec{Backend: hostID, SessionID: "s-shared"}, func(id string, err error) {
			if err != nil {
				t.Errorf("OpenBackground err: %v", err)
			}
			bgDone <- id
		})
	})
	<-openEntered
	close(releaseOpen)

	gotBgID := <-bgDone
	if fgID == "" || bgReturnedID != fgID || gotBgID != fgID {
		t.Fatalf("merged convID mismatch: fg=%q bgRet=%q bgDone=%q", fgID, bgReturnedID, gotBgID)
	}
	if n := openCount.Load(); n != 1 {
		t.Fatalf("expected 1 conv.open call, got %d", n)
	}
	ah.do(func() {
		ch := ah.hub.Conv(fgID)
		if ch == nil || !ch.KeepAlive || !ch.Foreground || ch.Conv == nil {
			t.Fatalf("merged entry state unexpected: %+v", ch)
		}
	})
}

func TestConvTableKeepAliveSurvivesFocusAndDefocus(t *testing.T) {
	h, d := newSyncHub(t)
	h.SetTrackRunning(true)
	remote := mustAddHost(t, h, "me@srv")
	h.Start()

	bgID := mustOpenBackground(t, h, BackgroundOpenSpec{
		Backend:    remote.ID,
		SessionID:  "s-sched",
		Unattended: &Unattended{RunID: "r1", Name: "巡检", Source: "schedule"},
	})
	link := d.Chat(remote.ID)
	bgConv := h.Conv(bgID).Conv
	link.Push(`{"type":"conv.state","conv":"` + bgConv.Name() + `","full":true,"session":"s-sched","busy":false,"loading_history":false,"items_sync":"unchanged","turn_end":100}`)
	link.Took()

	d.PushReadState(remote.ID, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{"s-sched": {TurnEnd: 100, TurnOutcome: "done", TurnPreview: "完成"}},
	})
	if _, isUnread := h.unreadEntry(remote.ID, "s-sched"); !isUnread {
		t.Fatal("background session should be unread before Focus")
	}
	if !h.Focus(bgID) {
		t.Fatal("Focus(bgID) failed")
	}
	if _, stillUnread := h.unreadEntry(remote.ID, "s-sched"); stillUnread {
		t.Fatal("Focus(bgID) should clear unread state for the focused session")
	}
	if h.ForegroundID() != bgID {
		t.Fatalf("ForegroundID = %q, want %q", h.ForegroundID(), bgID)
	}
	otherID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-other"})
	if h.ForegroundID() != otherID {
		t.Fatalf("ForegroundID = %q, want %q", h.ForegroundID(), otherID)
	}

	if ch := h.Conv(bgID); ch == nil || !ch.KeepAlive || ch.Foreground || ch.Conv != bgConv {
		t.Fatalf("keepAlive conv should survive defocus while idle: %+v", ch)
	}
	if findCall(link.Took(), "conv.close") != nil {
		t.Fatal("keepAlive conv must not be closed on defocus")
	}

	thirdID := h.OpenSession(hostlink.Session{Backend: remote.ID, ID: "s-third"})
	if h.ForegroundID() != thirdID {
		t.Fatalf("ForegroundID = %q, want %q", h.ForegroundID(), thirdID)
	}
	if h.Conv(otherID) != nil {
		t.Fatalf("idle non-keepAlive conv should be released on defocus: %+v", h.Conv(otherID))
	}
	if findCall(link.Took(), "conv.close") == nil {
		t.Fatal("expected conv.close for idle non-keepAlive conv on defocus")
	}

	h.Leave(bgID, false, nil)
	if h.Conv(bgID) != nil {
		t.Fatalf("keepAlive conv should close after explicit Leave: %+v", h.Conv(bgID))
	}
}

func TestWaitReadyTimeoutMutuallyExclusiveWithExecution(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				close(openEntered)
				<-releaseOpen
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var convID string
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		convID = ah.hub.OpenSession(hostlink.Session{Backend: x.ID, ID: "s-slow"})
	})
	<-openEntered

	var executed atomic.Bool
	runDone := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	ah.do(func() {
		ah.hub.RunOnConv(ctx, convID, func(_ context.Context, _ *chat.Conversation) error {
			executed.Store(true)
			return nil
		}, func(err error) {
			runDone <- err
		})
	})

	cancel()
	select {
	case err := <-runDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RunOnConv err = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RunOnConv did not unblock on ctx cancel")
	}

	close(releaseOpen)
	ah.waitFor(t, 3*time.Second, "open settled", func() bool {
		ch := ah.hub.Conv(convID)
		return ch != nil && !ch.Opening && ch.Conv != nil
	})
	if executed.Load() {
		t.Fatal("RunOnConv executed do(ctx, conv) after WaitReady ctx was canceled")
	}
}

func TestFullTraversalCoversInFlightOpeningConversations(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	var mu sync.Mutex
	var optionsCalls []hubtest.Call
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			switch c.Method {
			case "conv.open":
				close(openEntered)
				<-releaseOpen
			case "conv.options":
				mu.Lock()
				optionsCalls = append(optionsCalls, c)
				mu.Unlock()
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var convID string
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		convID = ah.hub.OpenSession(hostlink.Session{Backend: x.ID, ID: "s-inflight"})
	})
	<-openEntered

	ah.do(func() {
		ah.hub.SetAway(true)
	})
	close(releaseOpen)

	ah.waitFor(t, 3*time.Second, "in-flight conv receives updated away option", func() bool {
		ch := ah.hub.Conv(convID)
		if ch == nil || ch.Conv == nil {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		for _, c := range optionsCalls {
			if strings.Contains(c.JSON(), `"away":true`) {
				return true
			}
		}
		return false
	})
}
