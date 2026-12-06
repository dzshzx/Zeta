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

// serveLikeLink 模拟 hostlink.Serve + helper/conv.Manager 的关键行为：
// - 断线时 Call 阻塞等待下次 Connect（除非 ctx 取消），与真实 Serve.connection 一致；
// - 同一条连接代次上重复 conv.open 同名对话返回冲突错误（模拟核心拒绝同名打开）；
// - conv.close 释放该名字占位；
// - 每次 Connect 切换到新连接代次并清空已打开名字表。
type serveLikeLink struct {
	mu      sync.Mutex
	gen     int
	online  bool
	closed  bool
	changed chan struct{}
	opened  map[string]bool
	closes  int
	problem func(string)

	// onOpen 可拦截 conv.open（返回 handled=true 时使用其返回的 err，不再走默认逻辑）。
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

// serveLikeDevices 复用 hubtest.Devices，只把 OpenChat 换成 serveLikeLink。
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

// asyncHub 使用真实异步 goroutine 运行 h.run，通过串行队列跑 h.post，贴近 mobile.Core 的并发时序。
type asyncHub struct {
	hub     *Hub
	post    chan func()
	stepped chan struct{}
	done    chan struct{}
	mu      sync.Mutex
	closed  bool
}

func newAsyncHub(t *testing.T, p Ports) *asyncHub {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &asyncHub{
		post:    make(chan func(), 256),
		stepped: make(chan struct{}, 1),
		done:    make(chan struct{}),
	}
	go func() {
		defer close(a.done)
		for fn := range a.post {
			fn()
			select {
			case a.stepped <- struct{}{}:
			default:
			}
		}
	}()
	t.Cleanup(func() {
		a.do(func() {
			for id := range a.hub.conns {
				a.hub.closeConn(id)
			}
		})
		a.mu.Lock()
		a.closed = true
		close(a.post)
		a.mu.Unlock()
		<-a.done
	})
	a.hub = New(s, p, func(fn func()) { go fn() }, func(fn func()) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.closed {
			return
		}
		a.post <- fn
	})
	a.hub.SearchDelay = 0
	a.hub.reconnectRetry = func(int) time.Duration { return 10 * time.Millisecond }
	return a
}

func (a *asyncHub) do(fn func()) {
	ch := make(chan struct{})
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	a.post <- func() {
		defer close(ch)
		fn()
	}
	a.mu.Unlock()
	<-ch
}

// waitFor 按主线程每次处理完任务的事件等待 cond 成立，不用轮询休眠。
func (a *asyncHub) waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		var ok bool
		a.do(func() { ok = cond() })
		if ok {
			return
		}
		select {
		case <-a.stepped:
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", desc)
		}
	}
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
			ok = c != nil && c.Conv != nil && c.Conv.Take().Connected
		})
		return ok
	})
	return ah, dev.currentLink(), hostID
}

// 复现根因 A（并发 Reconnected 竞态）：
// 第一次重连的 G1 读到 drops=1 后在发出 conv.open 前遇到第二次断连，
// 第二次重连时 G1 被取消且不会与 G2 在新连接上并发发同名 conv.open，对话最终恢复 connected=true。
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

	// 第二次断连必须立刻取消尚未完成的 G1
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
			ok = c != nil && c.Conv != nil && c.Conv.Take().Connected && ah.hub.ConvLinkProblem(id) == ""
		})
		return ok
	})

	// 连续快速抖动多轮断连/重连后依然稳定恢复
	for range 5 {
		link.drop("flap")
		link.connect()
	}
	waitUntil(t, 3*time.Second, "conversation reconnected after rapid flapping", func() bool {
		var ok bool
		ah.do(func() {
			id := ah.hub.ForegroundID()
			c := ah.hub.Conv(id)
			ok = c != nil && c.Conv != nil && c.Conv.Take().Connected && ah.hub.ConvLinkProblem(id) == ""
		})
		return ok
	})
}

// 复现根因 A（瞬态失败零重试）：
// 重连后前两次 conv.open 返回瞬态错误，底层连接保持在线不再发 Problem("")，
// 中枢必须自动退避重试，最终将对话恢复为 connected=true。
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
			ok = c != nil && c.Conv != nil && c.Conv.Take().Connected
		})
		return ok
	})
	if got := attempts.Load(); got < 3 {
		t.Fatalf("expected at least 3 open attempts, got %d", got)
	}
}

// 若前一次重连的 conv.open 已在核心占位但客户端超时（DeadlineExceeded），
// 下一次重试前应先发 conv.close 释放同名占位，再 conv.open 成功接回。
func TestReconnectRecoversFromDuplicateNameAfterTimeout(t *testing.T) {
	ah, link, _ := openAsyncChat(t)

	var first atomic.Bool
	link.mu.Lock()
	link.onOpen = func(_ context.Context, gen int, conv string) (bool, error) {
		if first.CompareAndSwap(false, true) {
			// 核心已经把同名对话打开，但客户端侧超时没收到应答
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
			ok = c != nil && c.Conv != nil && c.Conv.Take().Connected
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

// 正在重试重连期间若设备连接关闭（closeConn），重试循环必须立即退出，不再继续发请求。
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
