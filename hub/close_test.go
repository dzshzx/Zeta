package hub

import (
	"context"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

type closeSpyDevices struct {
	*hubtest.Devices
	dropAllCalls int
	retainCalls  [][]string
}

func (d *closeSpyDevices) DropAll() {
	d.dropAllCalls++
	d.Devices.DropAll()
}

func (d *closeSpyDevices) Retain(ids []string) {
	d.retainCalls = append(d.retainCalls, slices.Clone(ids))
	d.Devices.Retain(ids)
}

func TestHubCloseDrainsWaitersClosesLinksSilentlyAndBlocksReopen(t *testing.T) {
	d := &closeSpyDevices{Devices: hubtest.NewDevices()}
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var queued []func()
	run := func(f func()) { queued = append(queued, f) }
	post := func(f func()) { f() }

	h := New(s, Ports{Conn: d, Files: d.Devices, SSHConfig: d.Devices}, run, post)
	h.SearchDelay = 0
	h.Start()

	a, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.Watching(), []string{a.ID}) {
		t.Fatalf("expected watch on %s, got %v", a.ID, d.Watching())
	}
	if _, err := h.BulkCaller(a.ID); err != nil {
		t.Fatalf("BulkCaller: %v", err)
	}
	if len(h.bulks) != 1 {
		t.Fatalf("expected 1 bulk link, got %d", len(h.bulks))
	}

	convID := h.OpenSession(hostlink.Session{Backend: a.ID, ID: "s-open"})
	if convID == "" {
		t.Fatal("OpenSession returned empty convID")
	}
	if len(h.conns) != 1 {
		t.Fatalf("expected 1 chat conn, got %d", len(h.conns))
	}

	var waitCalled bool
	var waitConv *chat.Conversation
	var waitErr error
	h.WaitReady(context.Background(), convID, func(conv *chat.Conversation, err error) {
		waitCalled = true
		waitConv = conv
		waitErr = err
	})
	if waitCalled {
		t.Fatal("WaitReady fired before Close while open was still queued")
	}

	d.dropAllCalls = 0
	d.retainCalls = nil
	openedBefore := d.Opened(a.ID)

	h.Close()

	wantErr := locales.Err(locales.MobileChatNotOpen).Error()
	if !waitCalled || waitConv != nil || waitErr == nil || waitErr.Error() != wantErr {
		t.Fatalf("WaitReady after Close = (called=%v, conv=%v, err=%v), want %q", waitCalled, waitConv, waitErr, wantErr)
	}
	if len(h.watches) != 0 || len(h.conns) != 0 || len(h.bulks) != 0 || len(h.convs.list()) != 0 {
		t.Fatalf("Close left active state: watches=%d conns=%d bulks=%d convs=%d",
			len(h.watches), len(h.conns), len(h.bulks), len(h.convs.list()))
	}
	if len(d.Watching()) != 0 {
		t.Fatalf("expected no active watches after Close, got %v", d.Watching())
	}
	if d.dropAllCalls != 0 {
		t.Fatalf("Close must disconnect silently via Retain(nil), not DropAll(); got %d DropAll calls", d.dropAllCalls)
	}
	if len(d.retainCalls) != 1 || len(d.retainCalls[0]) != 0 {
		t.Fatalf("expected single Retain(nil) call, got %v", d.retainCalls)
	}

	// Idempotent second Close and no-op lifecycle triggers after Close.
	h.Close()
	h.Start()
	h.Refresh()
	h.RecoverDeadLinks()

	if len(d.retainCalls) != 1 || d.dropAllCalls != 0 {
		t.Fatalf("second Close/post-Close triggers caused unexpected conn calls: retain=%v dropAll=%d", d.retainCalls, d.dropAllCalls)
	}
	if len(d.Watching()) != 0 || d.Opened(a.ID) != openedBefore {
		t.Fatalf("post-Close triggers reopened watch: watching=%v opened=%d (before=%d)", d.Watching(), d.Opened(a.ID), openedBefore)
	}

	// Draining stale queued background jobs after Close must not resurrect watches or convs.
	for _, fn := range queued {
		fn()
	}
	if len(h.watches) != 0 || len(h.conns) != 0 || len(h.convs.list()) != 0 {
		t.Fatalf("stale queued work resurrected state after Close: watches=%d conns=%d convs=%d",
			len(h.watches), len(h.conns), len(h.convs.list()))
	}
}
