package hub

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

type phoneRetryLink struct {
	mu      sync.Mutex
	online  bool
	closed  bool
	changed chan struct{}
	problem func(string)

	onPhoneRegister   func(ctx context.Context, attempt int) error
	onPhoneUnregister func(ctx context.Context) error
	registerCalls     atomic.Int32
	unregisterCalls   atomic.Int32
}

func newPhoneRetryLink(problem func(string)) *phoneRetryLink {
	return &phoneRetryLink{
		online:  true,
		changed: make(chan struct{}),
		problem: problem,
	}
}

func (l *phoneRetryLink) drop(why string) {
	l.mu.Lock()
	l.online = false
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()
	l.problem(why)
}

func (l *phoneRetryLink) connect() {
	l.mu.Lock()
	l.online = true
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()
	l.problem("")
}

func (l *phoneRetryLink) setOnPhoneRegister(fn func(ctx context.Context, attempt int) error) {
	l.mu.Lock()
	l.onPhoneRegister = fn
	l.mu.Unlock()
}

func (l *phoneRetryLink) Call(ctx context.Context, method string, _ map[string]any) (json.RawMessage, error) {
	switch method {
	case "phone.register":
		n := int(l.registerCalls.Add(1))
		l.mu.Lock()
		hook := l.onPhoneRegister
		l.mu.Unlock()
		if hook != nil {
			if err := hook(ctx, n); err != nil {
				return nil, err
			}
		}
		return json.RawMessage(`{}`), nil
	case "phone.unregister":
		l.unregisterCalls.Add(1)
		l.mu.Lock()
		hook := l.onPhoneUnregister
		l.mu.Unlock()
		if hook != nil {
			if err := hook(ctx); err != nil {
				return nil, err
			}
		}
		return json.RawMessage(`{}`), nil
	case "quota.watch":
		return json.RawMessage(`{}`), nil
	default:
		return json.RawMessage(`{}`), nil
	}
}

func (l *phoneRetryLink) Close() error {
	l.mu.Lock()
	l.closed = true
	l.online = false
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()
	return nil
}

type phoneRetryDevices struct {
	*hubtest.Devices
	mu              sync.Mutex
	link            *phoneRetryLink
	onPhoneRegister func(ctx context.Context, attempt int) error
}

func (d *phoneRetryDevices) OpenChat(_ sshlink.Host, _ func(string, []byte), _ func(hostlink.Hello), problem func(string)) host.ChatLink {
	l := newPhoneRetryLink(problem)
	d.mu.Lock()
	l.onPhoneRegister = d.onPhoneRegister
	d.link = l
	d.mu.Unlock()
	l.problem("")
	return l
}

func (d *phoneRetryDevices) currentLink() *phoneRetryLink {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.link
}

func openPhoneRetryChat(t *testing.T, retryDelay time.Duration) (*asyncHub, *phoneRetryLink, string) {
	t.Helper()
	dev := &phoneRetryDevices{Devices: hubtest.NewDevices()}
	ah := newAsyncHub(t, Ports{Conn: dev, Files: dev.Devices, SSHConfig: dev.Devices})
	ah.hub.reconnectRetry = func(int) time.Duration { return retryDelay }

	var hostID string
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", dev.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		hostID = x.ID
		ah.hub.NewChat()
	})
	waitUntil(t, 2*time.Second, "initial chat open", func() bool {
		var ok bool
		ah.do(func() {
			c := ah.hub.Conv(ah.hub.ForegroundID())
			ok = c != nil && c.Conv != nil && c.Conv.Connected()
		})
		return ok
	})
	return ah, dev.currentLink(), hostID
}

func testPhoneConfig() PhoneProviderConfig {
	return PhoneProviderConfig{
		Enabled:  true,
		Tools:    []json.RawMessage{json.RawMessage(`{"name":"device_info"}`)},
		Device:   "Xiaomi 17",
		DeviceID: "dev-1",
	}
}

func TestPhoneRegisterRetriesAfterTransientFailure(t *testing.T) {
	ah, link, _ := openPhoneRetryChat(t, 5*time.Millisecond)

	var retryMu sync.Mutex
	var retryAttempts []int
	ah.hub.reconnectRetry = func(attempt int) time.Duration {
		retryMu.Lock()
		retryAttempts = append(retryAttempts, attempt)
		retryMu.Unlock()
		return 5 * time.Millisecond
	}

	link.setOnPhoneRegister(func(_ context.Context, attempt int) error {
		if attempt <= 2 {
			return context.DeadlineExceeded
		}
		return nil
	})

	var readyCount atomic.Int32
	ah.do(func() {
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventPhoneProviderReady {
				readyCount.Add(1)
			}
		})
		ah.hub.SetPhoneProvider(testPhoneConfig())
	})

	waitUntil(t, 2*time.Second, "phone.register retry succeeds", func() bool {
		return readyCount.Load() == 1
	})
	if got := link.registerCalls.Load(); got != 3 {
		t.Fatalf("phone.register attempts = %d, want 3", got)
	}
	retryMu.Lock()
	gotAttempts := slices.Clone(retryAttempts)
	retryMu.Unlock()
	if !slices.Equal(gotAttempts, []int{1, 2}) {
		t.Fatalf("backoff attempt sequence = %v, want [1 2]", gotAttempts)
	}
}

func TestPhoneRegisterRetryStopsOnDisconnectAndRestartsOnReconnect(t *testing.T) {
	ah, link, _ := openPhoneRetryChat(t, 40*time.Millisecond)

	firstFail := make(chan struct{}, 1)
	link.setOnPhoneRegister(func(_ context.Context, _ int) error {
		select {
		case firstFail <- struct{}{}:
		default:
		}
		return errors.New("transient error")
	})

	var readyCount atomic.Int32
	ah.do(func() {
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventPhoneProviderReady {
				readyCount.Add(1)
			}
		})
		ah.hub.SetPhoneProvider(testPhoneConfig())
	})

	select {
	case <-firstFail:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial phone.register attempt")
	}

	link.drop("network lost")
	callsAtDrop := link.registerCalls.Load()

	// 等待超过退避间隔，确认断连状态下不再触发重试。
	time.Sleep(100 * time.Millisecond)
	if got := link.registerCalls.Load(); got != callsAtDrop {
		t.Fatalf("phone.register retried while disconnected: before=%d after=%d", callsAtDrop, got)
	}

	// 恢复连接后首轮 phone.register 再超时一次，验证 runConnected 路径也会自动退避重试并最终就绪。
	var reconnectFails atomic.Int32
	reconnectFails.Store(1)
	link.setOnPhoneRegister(func(_ context.Context, _ int) error {
		if reconnectFails.Add(-1) >= 0 {
			return context.DeadlineExceeded
		}
		return nil
	})
	link.connect()
	waitUntil(t, 2*time.Second, "phone.register retries and succeeds after reconnect", func() bool {
		return readyCount.Load() == 1
	})
	if got := link.registerCalls.Load(); got < callsAtDrop+2 {
		t.Fatalf("expected reconnect retry attempt, callsAtDrop=%d got=%d", callsAtDrop, got)
	}
}

func TestPhoneRegisterRetryStopsOnCloseConn(t *testing.T) {
	ah, closedLink, hostID := openPhoneRetryChat(t, 30*time.Millisecond)

	firstFail := make(chan struct{}, 1)
	closedLink.setOnPhoneRegister(func(_ context.Context, _ int) error {
		select {
		case firstFail <- struct{}{}:
		default:
		}
		return context.DeadlineExceeded
	})

	ah.do(func() {
		ah.hub.SetPhoneProvider(testPhoneConfig())
	})

	select {
	case <-firstFail:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial phone.register attempt")
	}

	ah.do(func() { ah.hub.closeConn(hostID) })
	callsAtClose := closedLink.registerCalls.Load()

	time.Sleep(100 * time.Millisecond)
	if got := closedLink.registerCalls.Load(); got != callsAtClose {
		t.Fatalf("phone.register retried after closeConn: before=%d after=%d", callsAtClose, got)
	}
}

func TestPhoneRegisterRetryCanceledWhenDisabled(t *testing.T) {
	ah, link, _ := openPhoneRetryChat(t, 40*time.Millisecond)

	firstFail := make(chan struct{}, 1)
	link.setOnPhoneRegister(func(_ context.Context, _ int) error {
		select {
		case firstFail <- struct{}{}:
		default:
		}
		return context.DeadlineExceeded
	})

	ah.do(func() {
		ah.hub.SetPhoneProvider(testPhoneConfig())
	})

	select {
	case <-firstFail:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial phone.register attempt")
	}

	ah.do(func() {
		ah.hub.SetPhoneProvider(PhoneProviderConfig{Enabled: false})
	})
	callsAtDisable := link.registerCalls.Load()

	time.Sleep(100 * time.Millisecond)
	if got := link.registerCalls.Load(); got != callsAtDisable {
		t.Fatalf("phone.register retried after disabling phone tools: before=%d after=%d", callsAtDisable, got)
	}
}

func TestPhoneRegisterCallerCancelDoesNotScheduleRetry(t *testing.T) {
	ah, link, hostID := openPhoneRetryChat(t, 20*time.Millisecond)
	var readyCount atomic.Int32
	var conn *chatConn
	ah.do(func() {
		conn = ah.hub.conns[hostID]
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventPhoneProviderReady {
				readyCount.Add(1)
			}
		})
		ah.hub.SetPhoneProvider(testPhoneConfig())
	})
	waitUntil(t, 2*time.Second, "initial phone.register", func() bool {
		return readyCount.Load() == 1
	})
	// 等首次后台 syncPhoneProvider 完全退出并释放 phoneRegMu，避免后续替换钩子或递增 phoneGen 与旧循环竞态。
	conn.phoneRegMu.Lock()
	syncedGen := conn.phoneRegGen
	conn.phoneRegMu.Unlock()
	if syncedGen == 0 {
		t.Fatal("initial phone.register did not record synced generation")
	}
	// 重置代次以便直接测试带可取消 ctx 的 syncPhoneProvider。
	started := make(chan struct{}, 1)
	link.setOnPhoneRegister(func(ctx context.Context, _ int) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	})
	ah.do(func() {
		ah.hub.phoneMu.Lock()
		ah.hub.phoneGen++
		ah.hub.phoneMu.Unlock()
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.syncPhoneProvider(ctx, ah.hub, 5*time.Second)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for phone.register to start")
	}
	callsBeforeCancel := link.registerCalls.Load()
	cancel()
	<-done
	time.Sleep(100 * time.Millisecond)
	if got := link.registerCalls.Load(); got != callsBeforeCancel {
		t.Fatalf("caller cancel should not schedule retry: before=%d after=%d", callsBeforeCancel, got)
	}
}

func TestPhoneRegisterDisableInFlightSuppressesReadyEvent(t *testing.T) {
	ah, link, _ := openPhoneRetryChat(t, 50*time.Millisecond)
	inFlight := make(chan struct{}, 1)
	release := make(chan struct{})
	link.setOnPhoneRegister(func(_ context.Context, _ int) error {
		select {
		case inFlight <- struct{}{}:
		default:
		}
		<-release
		return nil
	})
	var readyCount atomic.Int32
	ah.do(func() {
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventPhoneProviderReady {
				readyCount.Add(1)
			}
		})
		ah.hub.SetPhoneProvider(testPhoneConfig())
	})
	select {
	case <-inFlight:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for in-flight phone.register")
	}
	// 在途期间关闭手机工具，再放行旧的 phone.register 成功返回。
	ah.do(func() {
		ah.hub.SetPhoneProvider(PhoneProviderConfig{Enabled: false})
	})
	close(release)
	waitUntil(t, 2*time.Second, "phone.unregister sent", func() bool {
		return link.unregisterCalls.Load() >= 1
	})
	time.Sleep(60 * time.Millisecond)
	if got := readyCount.Load(); got != 0 {
		t.Fatalf("EventPhoneProviderReady emitted after disabling in flight: %d", got)
	}
}
