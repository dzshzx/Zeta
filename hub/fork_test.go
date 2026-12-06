package hub

import (
	"context"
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
	srcID := f.hub.OpenSession(hostlink.Session{ID: "s1", Backend: f.id, Cwd: "/home/box/web", Title: "修登录页"})
	l := f.link()
	l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.fork" {
			l.Push(`{"type":"conv.state","conv":"` + c.Str("as") + `","full":true,"key":"c2","title":"分支 · 修登录页","cwd":"/home/box/web"}`)
		}
		return nil, nil
	})
	l.Took()
	var (
		forkID string
		failed error
	)
	f.hub.Fork(context.Background(), srcID, "a1", func(id string, err error) { forkID, failed = id, err })
	c := f.hub.Conv(f.hub.ForegroundID())
	if failed != nil || forkID == "" || forkID == srcID || c == nil || c.ConvID != forkID || c.Conv == nil || c.Backend != f.id || c.Session.Cwd != "/home/box/web" || !c.Fresh() {
		t.Fatalf("分支后：id=%q ch=%+v，出错 %v", forkID, c, failed)
	}
	if got := l.Methods(); len(got) != 2 || got[0] != "conv.fork" || got[1] != "conv.close" {
		t.Fatalf("请求：%v", got)
	}
	if s := c.Conv.State(); s.Title != "分支 · 修登录页" {
		t.Fatalf("新对话：%+v", s)
	}

	// 没分成：原对话完全不动，错误直接交回
	l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		return nil, errors.New("不能从这里分支：找不到这一项，或下一轮的消息 Claude Code 不认得")
	})
	var errID string
	f.hub.Fork(context.Background(), forkID, "zz", func(id string, err error) { errID, failed = id, err })
	if errID != "" || failed == nil || f.hub.ForegroundID() != forkID || f.hub.Conv(forkID).Conv != c.Conv {
		t.Fatalf("没分成：id=%q err=%v fg=%q", errID, failed, f.hub.ForegroundID())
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
	fx.ah = newAsyncHub(t, testPorts(d))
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
		ch := fx.ah.hub.Conv(fx.ah.hub.ForegroundID())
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

// Fork 不做抢先占位：等待远端 conv.fork 期间焦点留在原对话，成功后再切焦点并关闭原对话，失败直接留在原对话返错。
func TestForkWaitsBeforeSwitchingAndKeepsSourceOnFailure(t *testing.T) {
	fx := newGatedForkFixture(t)
	var (
		srcID   string
		srcConv *chat.Conversation
	)
	fx.ah.do(func() {
		srcID = fx.ah.hub.ForegroundID()
		srcConv = fx.ah.hub.Conv(srcID).Conv
	})

	// 1. 失败路径：等待期间不抢占前台，失败后原对话毫发无损且不发 conv.close
	wantErr := errors.New("fork rejected")
	entered, release := fx.armFork(wantErr)
	fx.link.Took()

	type forkRes struct {
		id  string
		err error
	}
	resCh := make(chan forkRes, 1)
	fx.ah.do(func() {
		fx.ah.hub.Fork(context.Background(), srcID, "a1", func(id string, err error) {
			resCh <- forkRes{id: id, err: err}
		})
		if fx.ah.hub.ForegroundID() != srcID {
			t.Fatalf("fork must not preempt foregroundID while in-flight: got %q want %q", fx.ah.hub.ForegroundID(), srcID)
		}
	})
	<-entered
	close(release)
	res := <-resCh
	if !errors.Is(res.err, wantErr) || res.id != "" {
		t.Fatalf("fork failure result = %+v, want err %v", res, wantErr)
	}
	fx.ah.do(func() {
		ch := fx.ah.hub.Conv(fx.ah.hub.ForegroundID())
		if ch == nil || ch.ConvID != srcID || ch.Conv != srcConv || ch.Opening {
			t.Fatalf("source chat should stay untouched after failed fork: %+v", ch)
		}
	})
	if m := fx.link.Methods(); slices.Contains(m, "conv.close") {
		t.Fatalf("failed fork must not close source: %v", m)
	}

	// 2. 成功路径：等待期间焦点仍在原对话，成功后切到新 convID 并关闭原对话
	entered, release = fx.armFork(nil)
	fx.link.Took()
	fx.ah.do(func() {
		fx.ah.hub.Fork(context.Background(), srcID, "a2", func(id string, err error) {
			resCh <- forkRes{id: id, err: err}
		})
		if fx.ah.hub.ForegroundID() != srcID {
			t.Fatalf("fork must not switch before remote succeeds: got %q want %q", fx.ah.hub.ForegroundID(), srcID)
		}
	})
	<-entered
	close(release)
	res = <-resCh
	if res.err != nil || res.id == "" || res.id == srcID {
		t.Fatalf("fork success result = %+v, srcID=%q", res, srcID)
	}
	fx.ah.do(func() {
		ch := fx.ah.hub.Conv(fx.ah.hub.ForegroundID())
		if ch == nil || ch.ConvID != res.id || ch.Conv == nil || ch.Opening {
			t.Fatalf("foreground after fork success = %+v, want %q", ch, res.id)
		}
	})
	if m := waitCloseCall(fx.link); !slices.Contains(m, "conv.close") {
		t.Fatalf("source conv should close on fork success, got %v", m)
	}
	fx.evMu.Lock()
	hasClosedSrc := slices.Contains(fx.sawEvents, EventConvClosed+":"+srcID)
	fx.evMu.Unlock()
	if !hasClosedSrc {
		t.Fatalf("expected conv_closed for src=%s, got %v", srcID, fx.sawEvents)
	}
}

// 等待 conv.fork 期间用户切到别的对话：远端返回后必须立即 conv.close 释放孤立分支，绝不抢切当前焦点。
func TestForkAbortsAndClosesOrphanWhenFocusMoves(t *testing.T) {
	fx := newGatedForkFixture(t)
	var srcID string
	fx.ah.do(func() { srcID = fx.ah.hub.ForegroundID() })

	entered, release := fx.armFork(nil)
	type forkRes struct {
		id  string
		err error
	}
	resCh := make(chan forkRes, 1)
	fx.ah.do(func() {
		fx.ah.hub.Fork(context.Background(), srcID, "a1", func(id string, err error) {
			resCh <- forkRes{id: id, err: err}
		})
	})
	<-entered

	// 等待期间用户切到 s2
	var s2ID string
	fx.ah.do(func() {
		s2ID = fx.ah.hub.OpenSession(hostlink.Session{ID: "s2", Backend: fx.hostID, Cwd: "/w"})
	})
	fx.ah.waitFor(t, 5*time.Second, "s2 ready", func() bool {
		ch := fx.ah.hub.Conv(s2ID)
		return ch != nil && ch.Conv != nil
	})
	fx.link.Took()

	// 放行远端 fork：必须关闭孤立分支且焦点牢牢停在 s2
	close(release)
	res := <-resCh
	if res.err == nil || res.id != "" {
		t.Fatalf("fork after focus change should fail with empty id, got %+v", res)
	}
	if m := waitCloseCall(fx.link); !slices.Contains(m, "conv.close") {
		t.Fatalf("orphan fork must be closed via conv.close, got %v", m)
	}
	fx.ah.do(func() {
		if fx.ah.hub.ForegroundID() != s2ID {
			t.Fatalf("foreground stolen: got %q want %q", fx.ah.hub.ForegroundID(), s2ID)
		}
		if len(fx.ah.hub.Convs()) != 1 {
			t.Fatalf("orphan fork leaked in convTable: %+v", fx.ah.hub.Convs())
		}
	})
}

func TestWaitReadyUnblocksImmediatelyWhenOpeningClosed(t *testing.T) {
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
	ah := newAsyncHub(t, testPorts(d))
	var convID string
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		convID = ah.hub.OpenSession(hostlink.Session{ID: "s-slow", Backend: x.ID, Cwd: "/w"})
	})
	<-openEntered

	readyErr := make(chan error, 1)
	ah.do(func() {
		ah.hub.WaitReady(context.Background(), convID, func(_ *chat.Conversation, err error) {
			readyErr <- err
		})
		ah.hub.CloseChat()
	})
	select {
	case err := <-readyErr:
		if err == nil || err.Error() != locales.Err(locales.MobileChatNotOpen).Error() {
			t.Fatalf("WaitReady err=%v, want MobileChatNotOpen", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitReady blocked after CloseChat detached in-flight open")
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
	offID := h.OpenSession(hostlink.Session{ID: "s-off", Backend: direct.ID})
	if offID == "" || h.ForegroundID() != offID || h.Conv(offID) == nil || h.Conv(offID).Conv != nil {
		t.Fatalf("offline foreground chat should still have conv_id: ch=%+v id=%q", h.Conv(offID), offID)
	}

	deb, err := h.AddHostVia("deb-host", sshlink.ViaDebian, "", d.Found("deb"))
	if err != nil {
		t.Fatal(err)
	}
	debID := h.NewChatOn(deb.ID)
	ch := h.Conv(debID)
	if debID == "" || debID == offID || h.ForegroundID() != debID || ch == nil || ch.Conv != nil || ch.Problem == nil {
		t.Fatalf("unusable foreground chat should have conv_id & Problem: ch=%+v id=%q", ch, debID)
	}
}
