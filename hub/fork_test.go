package hub

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

func TestForkSwitchesTheChat(t *testing.T) {
	f := newChatFixture(t)
	f.hub.OpenSession(hostlink.Session{ID: "s1", Backend: f.id, Cwd: "/home/box/web", Title: "修登录页"})
	src := f.hub.Chat()
	l := f.link()
	l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.fork" {
			l.Push(`{"type":"conv.state","conv":"` + c.Str("as") + `","full":true,"key":"c2","title":"分支 · 修登录页","cwd":"/home/box/web"}`)
		}
		return nil, nil
	})
	l.Took()
	var failed error
	f.hub.Fork("a1", func(err error) { failed = err })
	c := f.hub.Chat()
	if failed != nil || c == src || c.Conv == nil || c.Backend != f.id || c.Session.Cwd != "/home/box/web" || !c.Fresh() {
		t.Fatalf("分支后：%+v，出错 %v", c, failed)
	}
	if got := l.Methods(); len(got) != 2 || got[0] != "conv.fork" || got[1] != "conv.close" {
		t.Fatalf("请求：%v", got)
	}
	if s := c.Conv.State(); s.Title != "分支 · 修登录页" {
		t.Fatalf("新对话：%+v", s)
	}

	// 没分成：聊天窗格不换，原因交回
	l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		return nil, errors.New("不能从这里分支：找不到这一项，或下一轮的消息 Claude Code 不认得")
	})
	f.hub.Fork("zz", func(err error) { failed = err })
	if f.hub.Chat() != c || failed == nil {
		t.Fatalf("没分成：%v", failed)
	}
}

type gatedForkFixture struct {
	ah          *asyncHub
	link        *hubtest.ChatLink
	hostID      string
	mu          sync.Mutex
	forkEntered chan struct{}
	releaseFork chan struct{}
	forkErr     error
	evMu        sync.Mutex
	sawEvents   []string
}

func newGatedForkFixture(t *testing.T) *gatedForkFixture {
	t.Helper()
	d := hubtest.NewDevices()
	fx := &gatedForkFixture{}
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			return fx.handleCall(l, c)
		})
	}
	fx.ah = newAsyncHub(t, d)
	fx.ah.do(func() {
		x, err := fx.ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		fx.hostID = x.ID
		fx.ah.hub.OnConvEvent(func(ev ConvEvent) {
			fx.evMu.Lock()
			fx.sawEvents = append(fx.sawEvents, ev.Type+":"+ev.ConvID)
			fx.evMu.Unlock()
		})
		fx.ah.hub.OpenSession(hostlink.Session{ID: "s1", Backend: fx.hostID, Cwd: "/w"})
	})
	fx.ah.waitFor(t, 5*time.Second, "open ready", func() bool {
		ch := fx.ah.hub.Chat()
		return ch != nil && ch.Conv != nil && !ch.Opening
	})
	fx.link = d.Chat(fx.hostID)
	return fx
}

func (fx *gatedForkFixture) handleCall(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
	switch c.Method {
	case "conv.open":
		for _, line := range hubtest.Recorded("open", c.Conv()) {
			l.Push(line)
		}
	case "conv.fork":
		fx.mu.Lock()
		entered, release, err := fx.forkEntered, fx.releaseFork, fx.forkErr
		fx.mu.Unlock()
		if entered != nil {
			close(entered)
		}
		if release != nil {
			<-release
		}
		if err != nil {
			return nil, err
		}
		l.Push(`{"type":"conv.state","conv":"` + c.Str("as") + `","full":true,"key":"c-fork","title":"分支 · 对话","cwd":"/w"}`)
	}
	return nil, nil
}

func (fx *gatedForkFixture) armFork(err error) (entered, release chan struct{}) {
	entered = make(chan struct{})
	release = make(chan struct{})
	fx.mu.Lock()
	fx.forkEntered, fx.releaseFork, fx.forkErr = entered, release, err
	fx.mu.Unlock()
	return entered, release
}

func waitCloseCall(l *hubtest.ChatLink) []string {
	var methods []string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		methods = append(methods, l.Methods()...)
		if slices.Contains(methods, "conv.close") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return methods
}

func TestForkPreallocatesConvIDWaitsAndRestoresOnFailure(t *testing.T) {
	fx := newGatedForkFixture(t)
	var srcID string
	fx.ah.do(func() { srcID = fx.ah.hub.ChatConvID() })

	forkedConv, forkConvID := verifyForkSuccessPath(t, fx, srcID)
	verifyForkFailureRestores(t, fx, forkedConv, forkConvID)
}

func verifyForkSuccessPath(t *testing.T, fx *gatedForkFixture, srcID string) (*chat.Conversation, string) {
	t.Helper()
	entered, release := fx.armFork(nil)
	var forkConvID string
	readyDone := make(chan *chat.Conversation, 1)
	fx.ah.do(func() {
		fx.ah.hub.Fork("a1", func(err error) { t.Errorf("unexpected fork err: %v", err) })
		ch := fx.ah.hub.Chat()
		if ch == nil || !ch.Opening || ch.Conv != nil {
			t.Fatalf("fork should enter Opening immediately: %+v", ch)
		}
		forkConvID = fx.ah.hub.ChatConvID()
		if forkConvID == "" || forkConvID == srcID {
			t.Fatalf("forkConvID=%q srcID=%q", forkConvID, srcID)
		}
		fx.ah.hub.WaitChatReady(func(conv *chat.Conversation, err error) {
			if err != nil {
				t.Errorf("WaitChatReady err=%v", err)
			}
			readyDone <- conv
		})
	})
	<-entered
	select {
	case got := <-readyDone:
		t.Fatalf("WaitChatReady fired prematurely: %v", got)
	default:
	}

	fx.link.Took()
	close(release)
	forkedConv := <-readyDone
	fx.ah.waitFor(t, 5*time.Second, "fork ready", func() bool {
		ch := fx.ah.hub.Chat()
		return ch != nil && ch.Conv == forkedConv && !ch.Opening
	})
	fx.ah.do(func() {
		if got := fx.ah.hub.ChatConvID(); got != forkConvID {
			t.Fatalf("ChatConvID=%q, want %q", got, forkConvID)
		}
	})
	if m := waitCloseCall(fx.link); !slices.Equal(m, []string{"conv.close"}) {
		t.Fatalf("src conv should only close on fork success, got %v", m)
	}
	fx.evMu.Lock()
	hasClosedSrc := slices.Contains(fx.sawEvents, EventConvClosed+":"+srcID)
	fx.evMu.Unlock()
	if !hasClosedSrc {
		t.Fatalf("expected conv_closed for src=%s, got %v", srcID, fx.sawEvents)
	}
	return forkedConv, forkConvID
}

func verifyForkFailureRestores(t *testing.T, fx *gatedForkFixture, prevConv *chat.Conversation, prevID string) {
	t.Helper()
	wantErr := errors.New("fork rejected")
	entered, release := fx.armFork(wantErr)
	fx.link.Took()

	readyErr := make(chan error, 1)
	failedCh := make(chan error, 1)
	fx.ah.do(func() {
		fx.ah.hub.Fork("a2", func(err error) { failedCh <- err })
		if ch := fx.ah.hub.Chat(); ch == nil || !ch.Opening {
			t.Fatalf("second fork should enter Opening: %+v", ch)
		}
		fx.ah.hub.WaitChatReady(func(_ *chat.Conversation, err error) { readyErr <- err })
	})
	<-entered
	close(release)
	if err := <-readyErr; !errors.Is(err, wantErr) {
		t.Fatalf("WaitChatReady err=%v, want %v", err, wantErr)
	}
	if err := <-failedCh; !errors.Is(err, wantErr) {
		t.Fatalf("failed cb err=%v, want %v", err, wantErr)
	}
	fx.ah.do(func() {
		ch := fx.ah.hub.Chat()
		if ch == nil || ch.Opening || ch.Conv != prevConv || fx.ah.hub.ChatConvID() != prevID {
			t.Fatalf("fork failure should restore previous chat cleanly: %+v id=%q", ch, fx.ah.hub.ChatConvID())
		}
	})
	if m := fx.link.Methods(); slices.Contains(m, "conv.close") {
		t.Fatalf("failed fork must not close src: %v", m)
	}
}

func TestWaitChatReadyUnblocksImmediatelyWhenOpeningClosed(t *testing.T) {
	d := hubtest.NewDevices()
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	defer close(releaseOpen)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				select {
				case <-openEntered:
				default:
					close(openEntered)
				}
				<-releaseOpen
			}
			return nil, nil
		})
	}
	ah := newAsyncHub(t, d)
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		ah.hub.OpenSession(hostlink.Session{ID: "s-slow", Backend: x.ID, Cwd: "/w"})
	})
	<-openEntered

	readyErr := make(chan error, 1)
	ah.do(func() {
		ah.hub.WaitChatReady(func(_ *chat.Conversation, err error) {
			readyErr <- err
		})
		ah.hub.CloseChat()
	})
	select {
	case err := <-readyErr:
		if err == nil || err.Error() != locales.Err(locales.MobileChatNotOpen).Error() {
			t.Fatalf("WaitChatReady err=%v, want MobileChatNotOpen", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitChatReady blocked after CloseChat detached in-flight open")
	}
}

func TestOpenOfflineAndUnusableAssignsForegroundConvID(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)

	direct, err := h.AddHost("me@direct", "", d.Found("direct"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SetConnected(direct.ID, false); err != nil {
		t.Fatal(err)
	}
	h.OpenSession(hostlink.Session{ID: "s-off", Backend: direct.ID})
	offID := h.ChatConvID()
	if offID == "" || h.Chat() == nil || h.Chat().Conv != nil {
		t.Fatalf("offline foreground chat should still have conv_id: ch=%+v id=%q", h.Chat(), offID)
	}
	if _, _, ok := h.FindConv(offID); ok {
		t.Fatalf("offline convID %q must not be in FindConv", offID)
	}

	deb, err := h.AddHostVia("deb-host", sshlink.ViaDebian, "", d.Found("deb"))
	if err != nil {
		t.Fatal(err)
	}
	h.NewChatOn(deb.ID)
	debID := h.ChatConvID()
	if debID == "" || debID == offID || h.Chat() == nil || h.Chat().Conv != nil || h.Chat().Problem == nil {
		t.Fatalf("unusable foreground chat should have conv_id & Problem: ch=%+v id=%q", h.Chat(), debID)
	}
	if _, _, ok := h.FindConv(debID); ok {
		t.Fatalf("unusable convID %q must not be in FindConv", debID)
	}
}
