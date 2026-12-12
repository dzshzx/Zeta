package hub

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

type serveLikeLink struct {
	mu      sync.Mutex
	gen     int
	online  bool
	closed  bool
	changed chan struct{}
	opened  map[string]bool
	closes  int
	problem func(string)

	onOpen func(ctx context.Context, gen int, conv string) (handled bool, err error)
}

func newServeLikeLink(problem func(string)) *serveLikeLink {
	return &serveLikeLink{
		online:  true,
		changed: make(chan struct{}),
		opened:  map[string]bool{},
		problem: problem,
	}
}

func (l *serveLikeLink) broadcastLocked() {
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *serveLikeLink) drop(why string) {
	l.mu.Lock()
	l.online = false
	l.broadcastLocked()
	l.mu.Unlock()
	l.problem(why)
}

func (l *serveLikeLink) connect() {
	l.mu.Lock()
	l.gen++
	l.online = true
	l.opened = map[string]bool{}
	l.broadcastLocked()
	l.mu.Unlock()
	l.problem("")
}

func (l *serveLikeLink) waitOnline(ctx context.Context) (int, error) {
	for {
		l.mu.Lock()
		online, closed, gen, ch := l.online, l.closed, l.gen, l.changed
		l.mu.Unlock()
		if closed {
			return 0, errors.New("closed")
		}
		if online {
			return gen, nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

func (l *serveLikeLink) handleOpen(ctx context.Context, gen int, conv string) error {
	l.mu.Lock()
	hook := l.onOpen
	l.mu.Unlock()
	if hook != nil {
		if handled, herr := hook(ctx, gen, conv); handled {
			return herr
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.online || l.gen != gen {
		return errors.New("dropped")
	}
	if l.opened[conv] {
		return errors.New("duplicate conversation: " + conv)
	}
	l.opened[conv] = true
	return nil
}

func (l *serveLikeLink) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	gen, err := l.waitOnline(ctx)
	if err != nil {
		return nil, err
	}
	conv, _ := params["conv"].(string)
	switch method {
	case "quota.watch":
		return json.RawMessage(`{}`), nil
	case "conv.close":
		l.mu.Lock()
		if l.gen == gen {
			l.closes++
			delete(l.opened, conv)
		}
		l.mu.Unlock()
		return nil, nil
	case "conv.open":
		return nil, l.handleOpen(ctx, gen, conv)
	default:
		return nil, nil
	}
}

func (l *serveLikeLink) Close() error {
	l.mu.Lock()
	l.closed = true
	l.online = false
	l.broadcastLocked()
	l.mu.Unlock()
	return nil
}

type serveLikeDevices struct {
	*hubtest.Devices
	mu   sync.Mutex
	link *serveLikeLink
}

func (d *serveLikeDevices) OpenChat(_ sshlink.Host, _ func([]byte), _ func(hostlink.Hello), problem func(string)) host.ChatLink {
	l := newServeLikeLink(problem)
	d.mu.Lock()
	d.link = l
	d.mu.Unlock()
	l.problem("")
	return l
}

func (d *serveLikeDevices) currentLink() *serveLikeLink {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.link
}

type asyncHub struct {
	t    *testing.T
	hub  *Hub
	loop *hubtest.Loop
}

func newAsyncHub(t *testing.T, p Ports) *asyncHub {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &asyncHub{t: t, loop: hubtest.NewLoop(t)}
	t.Cleanup(func() {
		a.do(func() {
			for id := range a.hub.conns {
				a.hub.closeConn(id)
			}
		})
	})
	a.hub = New(s, p, func(fn func()) { go fn() }, a.loop.Post)
	a.hub.SearchDelay = 0
	a.hub.reconnectRetry = func(int) time.Duration { return 10 * time.Millisecond }
	return a
}

func (a *asyncHub) do(fn func()) {
	a.t.Helper()
	a.loop.Do(fn)
}

func (a *asyncHub) waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	waitUntil(t, timeout, desc, func() bool {
		var ok bool
		a.do(func() { ok = cond() })
		return ok
	})
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func openAsyncChat(t *testing.T) (*asyncHub, *serveLikeLink, string) {
	t.Helper()
	dev := &serveLikeDevices{Devices: hubtest.NewDevices()}
	ah := newAsyncHub(t, Ports{Conn: dev, Files: dev.Devices, SSHConfig: dev.Devices, Local: dev.Devices})
	var hostID string
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", dev.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		ah.hub.NewChat()
	})
	waitUntil(t, 3*time.Second, "initial chat open", func() bool {
		var ok bool
		ah.do(func() {
			c := ah.hub.Conv(ah.hub.ForegroundID())
			ok = c != nil && c.Conv != nil && c.Conv.Connected()
		})
		return ok
	})
	return ah, dev.currentLink(), hostID
}

func TestReconnectConcurrentReopenRaceDoesNotLeaveDisconnected(t *testing.T) {
	ah, link, _ := openAsyncChat(t)

	g1Entered := make(chan struct{})
	g1Canceled := make(chan struct{})
	var firstHook atomic.Bool

	link.mu.Lock()
	link.onOpen = func(ctx context.Context, _ int, conv string) (bool, error) {
		if firstHook.CompareAndSwap(false, true) {
			close(g1Entered)
			<-ctx.Done()
			close(g1Canceled)
			return true, ctx.Err()
		}
		return false, nil
	}
	link.mu.Unlock()

	link.drop("drop-1")
	link.connect()
	select {
	case <-g1Entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first reconnect did not start")
	}

	link.drop("drop-2")
	select {
	case <-g1Canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("first reconnect was not canceled on second drop")
	}

	link.connect()
	waitUntil(t, 3*time.Second, "conversation reconnected after concurrent drops", func() bool {
		var ok bool
		ah.do(func() {
			id := ah.hub.ForegroundID()
			c := ah.hub.Conv(id)
			ok = c != nil && c.Conv != nil && c.Conv.Connected() && ah.hub.ConvLinkProblem(id) == ""
		})
		return ok
	})

	for range 5 {
		link.drop("flap")
		link.connect()
	}
	waitUntil(t, 3*time.Second, "conversation reconnected after rapid flapping", func() bool {
		var ok bool
		ah.do(func() {
			id := ah.hub.ForegroundID()
			c := ah.hub.Conv(id)
			ok = c != nil && c.Conv != nil && c.Conv.Connected() && ah.hub.ConvLinkProblem(id) == ""
		})
		return ok
	})
}

func TestReconnectRetriesAfterTransientOpenFailure(t *testing.T) {
	ah, link, _ := openAsyncChat(t)

	var attempts atomic.Int32
	link.mu.Lock()
	link.onOpen = func(_ context.Context, _ int, _ string) (bool, error) {
		if attempts.Add(1) <= 2 {
			return true, errors.New("transient core busy")
		}
		return false, nil
	}
	link.mu.Unlock()

	link.drop("eof")
	link.connect()

	waitUntil(t, 3*time.Second, "conversation recovered after transient errors", func() bool {
		var ok bool
		ah.do(func() {
			c := ah.hub.Conv(ah.hub.ForegroundID())
			ok = c != nil && c.Conv != nil && c.Conv.Connected()
		})
		return ok
	})
	if got := attempts.Load(); got < 3 {
		t.Fatalf("expected at least 3 open attempts, got %d", got)
	}
}

func TestReconnectRecoversFromDuplicateNameAfterTimeout(t *testing.T) {
	ah, link, _ := openAsyncChat(t)

	var first atomic.Bool
	link.mu.Lock()
	link.onOpen = func(_ context.Context, gen int, conv string) (bool, error) {
		if first.CompareAndSwap(false, true) {
			link.mu.Lock()
			if link.gen == gen {
				link.opened[conv] = true
			}
			link.mu.Unlock()
			return true, context.DeadlineExceeded
		}
		return false, nil
	}
	link.mu.Unlock()

	link.drop("timeout-drop")
	link.connect()

	waitUntil(t, 3*time.Second, "conversation recovered after duplicate-name timeout", func() bool {
		var ok bool
		ah.do(func() {
			c := ah.hub.Conv(ah.hub.ForegroundID())
			ok = c != nil && c.Conv != nil && c.Conv.Connected()
		})
		return ok
	})
	link.mu.Lock()
	closes := link.closes
	link.mu.Unlock()
	if closes == 0 {
		t.Fatal("expected conv.close before retry to clear stale duplicate name")
	}
}

func TestReconnectRetryStopsWhenConnClosed(t *testing.T) {
	ah, link, hostID := openAsyncChat(t)

	firstFailed := make(chan struct{})
	var attempts atomic.Int32
	link.mu.Lock()
	link.onOpen = func(_ context.Context, _ int, _ string) (bool, error) {
		if attempts.Add(1) == 1 {
			close(firstFailed)
		}
		return true, errors.New("still failing")
	}
	link.mu.Unlock()

	link.drop("eof")
	link.connect()
	select {
	case <-firstFailed:
	case <-time.After(3 * time.Second):
		t.Fatal("retry loop did not attempt reopen")
	}

	var doneCh chan struct{}
	ah.do(func() {
		if c := ah.hub.conns[hostID]; c != nil {
			c.reconnMu.Lock()
			doneCh = c.reconnDone
			c.reconnMu.Unlock()
		}
		ah.hub.closeConn(hostID)
	})
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("reconnect retry goroutine did not exit after closeConn")
	}
}
