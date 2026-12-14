package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// ctxAwareChatLink 包装 *hubtest.ChatLink，使被阻塞的 Call 在 ctx 取消时立刻返回 ctx.Err()，
// 以真实模拟 hostlink.Serve.Call 随 openAttempt.cancel() 立即解锁的行为。
type ctxAwareChatLink struct {
	inner    *hubtest.ChatLink
	onCancel func(method string, params map[string]any)
}

func (l *ctxAwareChatLink) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	type res struct {
		raw json.RawMessage
		err error
	}
	ch := make(chan res, 1)
	go func() {
		raw, err := l.inner.Call(ctx, method, params)
		ch <- res{raw, err}
	}()
	select {
	case r := <-ch:
		return r.raw, r.err
	case <-ctx.Done():
		if l.onCancel != nil {
			l.onCancel(method, params)
		}
		return nil, ctx.Err()
	}
}

func (l *ctxAwareChatLink) Close() error { return l.inner.Close() }

type ctxAwareConnector struct {
	*hubtest.Devices
	onCancel func(method string, params map[string]any)
}

func (c *ctxAwareConnector) OpenChat(h sshlink.Host, push func(line []byte), hello func(hostlink.Hello), problem func(why string)) host.ChatLink {
	inner := c.Devices.OpenChat(h, push, hello, problem).(*hubtest.ChatLink)
	return &ctxAwareChatLink{inner: inner, onCancel: c.onCancel}
}

func (c *ctxAwareConnector) OpenBulk(h sshlink.Host) host.ChatLink {
	return c.Devices.OpenBulk(h)
}

func TestHubFastSwitchCancelsAbandonedAttemptsAndDropsStaleFrames(t *testing.T) {
	d := hubtest.NewDevices()

	var mu sync.Mutex
	openEntered := map[string]chan struct{}{
		"sA": make(chan struct{}),
		"sB": make(chan struct{}),
		"sC": make(chan struct{}),
	}
	enteredClosed := map[string]bool{}
	canceledSessions := map[string]bool{}
	releaseC := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(releaseC) }) }
	defer releaseAll()
	openConvBySession := map[string]string{}
	openFenceBySession := map[string]float64{}
	closedConvs := map[string]bool{}
	closeCh := make(chan string, 8)

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
	}
	d.Handle("conv.open", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		sid := c.Str("session")
		var fence float64
		if v, ok := c.Params["fence"].(uint64); ok {
			fence = float64(v)
		} else if v, ok := c.Params["fence"].(float64); ok {
			fence = v
		}
		mu.Lock()
		openConvBySession[sid] = c.Conv()
		openFenceBySession[sid] = fence
		ch := openEntered[sid]
		alreadyClosed := enteredClosed[sid]
		if ch != nil && !alreadyClosed {
			enteredClosed[sid] = true
		}
		mu.Unlock()
		if ch != nil && !alreadyClosed {
			close(ch)
		}
		switch sid {
		case "sA", "sB":
			// 阻塞在等待 ctx 取消（模拟慢主机），验证 abandonOpenAttempt 立刻触发 cancel！
			// 这里借助读取请求上下文或外层 ctxAwareChatLink 解锁；同时等待外层测试释放后再返回避免 goroutine 泄漏。
			<-releaseC
			return nil, context.Canceled
		case "sC":
			<-releaseC
			l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sC","title":"会话 C"}`)
			l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","slot":"fg","fence":3,"full":true,"at":0,"remove":0,"items":[{"kind":"answer","id":"c1","text":"落地 C"}]}`)
			return nil, nil
		}
		return nil, nil
	})
	d.Handle("conv.close", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		convName := c.Conv()
		mu.Lock()
		closedConvs[convName] = true
		mu.Unlock()
		select {
		case closeCh <- convName:
		default:
		}
		return nil, nil
	})

	conn := &ctxAwareConnector{
		Devices: d,
		onCancel: func(method string, params map[string]any) {
			if method != "conv.open" {
				return
			}
			if sid, _ := params["session"].(string); sid != "" {
				mu.Lock()
				canceledSessions[sid] = true
				mu.Unlock()
			}
		},
	}
	ah := newAsyncHub(t, Ports{Conn: conn, Files: d, SSHConfig: d, Local: d})

	var backendID string
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		ah.hub.Start()
	})

	// 1. 发起 A -> B -> C 快速连续切换。
	ah.do(func() {
		ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sA", File: "/sA.jsonl", Cwd: "/w"})
	})
	<-openEntered["sA"]

	ah.do(func() {
		// 在主线程记录 A 的 ctx 已被取消后再切到 B；这里通过观察 conv.close 发出与 B 进入来验证。
		ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sB", File: "/sB.jsonl", Cwd: "/w"})
	})
	<-openEntered["sB"]

	var convA, convB string
	mu.Lock()
	convA = openConvBySession["sA"]
	convB = openConvBySession["sB"]
	mu.Unlock()

	ah.do(func() {
		ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sC", File: "/sC.jsonl", Cwd: "/w"})
	})
	<-openEntered["sC"]

	// 2. 验证 A 与 B 的 ctx 已立刻取消且 conv.close 均已发出，并验证 slot="fg" 单调分配 fence 1, 2, 3。
	ah.waitFor(t, 5*time.Second, "abandoned A and B cancelled ctx and sent conv.close", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return canceledSessions["sA"] && canceledSessions["sB"] && closedConvs[convA] && closedConvs[convB]
	})

	mu.Lock()
	fA, fB, fC := openFenceBySession["sA"], openFenceBySession["sB"], openFenceBySession["sC"]
	convC := openConvBySession["sC"]
	mu.Unlock()
	if fA != 1 || fB != 2 || fC != 3 {
		t.Fatalf("fg slot fences = (%v, %v, %v), want (1, 2, 3)", fA, fB, fC)
	}

	// 3. 模拟在途迟到的旧 fence conv.items（A fence=1 与 B fence=2）到达，必须被直接丢弃且不污染任何状态！
	link := d.Chat(backendID)
	link.Push(`{"type":"conv.items","conv":"` + convA + `","slot":"fg","fence":1,"full":true,"items":[{"kind":"answer","id":"staleA","text":"旧 A"}]}`)
	link.Push(`{"type":"conv.items","conv":"` + convB + `","slot":"fg","fence":2,"full":true,"items":[{"kind":"answer","id":"staleB","text":"旧 B"}]}`)

	// 4. 放行 C 并等待落地。
	releaseAll()
	ah.waitFor(t, 5*time.Second, "C opened in foreground", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Conv != nil && c.Session.ID == "sC" && len(c.Conv.Items()) == 1
	})
	ah.do(func() {
		fg := ah.hub.Conv(ah.hub.ForegroundID())
		if fg.Conv.Name() != convC {
			t.Fatalf("foreground conv name = %q, want %q", fg.Conv.Name(), convC)
		}
		if got := fg.Conv.Items(); len(got) != 1 || got[0].Text != "落地 C" {
			t.Fatalf("foreground items polluted: %+v", got)
		}
	})
}

func TestHubBackgroundOpenNotCancelledByForegroundSwitch(t *testing.T) {
	d := hubtest.NewDevices()
	bgEntered := make(chan struct{})
	releaseBG := make(chan struct{})
	var mu sync.Mutex
	var bgCall hubtest.Call

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
	}
	d.Handle("conv.open", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		switch c.Str("session") {
		case "sBG":
			mu.Lock()
			bgCall = c
			mu.Unlock()
			close(bgEntered)
			<-releaseBG
			l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"sBG","busy":true}`)
			l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","full":true,"items":[{"kind":"answer","id":"bg1","text":"后台任务结果"}]}`)
		default:
			l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","full":true,"session":"` + c.Str("session") + `"}`)
			l.Push(`{"type":"conv.items","conv":"` + c.Conv() + `","slot":"` + c.Str("slot") + `","fence":` + jsonNumStr(c.Params["fence"]) + `,"full":true,"items":[]}`)
		}
		return nil, nil
	})

	conn := &ctxAwareConnector{Devices: d}
	ah := newAsyncHub(t, Ports{Conn: conn, Files: d, SSHConfig: d, Local: d})

	var backendID string
	bgDone := make(chan error, 1)
	var bgConvID string
	ah.do(func() {
		x, err := ah.hub.AddHost("srv", "", d.Found("srv"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		ah.hub.SetTrackRunning(true)
		ah.hub.Start()
		bgConvID = ah.hub.OpenBackground(BackgroundOpenSpec{Backend: backendID, SessionID: "sBG"}, func(_ string, err error) {
			bgDone <- err
		})
	})
	<-bgEntered

	// 在后台打开仍阻塞期间，连续切换前台会话 s1 -> s2。
	ah.do(func() {
		ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s1", File: "/s1.jsonl", Cwd: "/w"})
		ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s2", File: "/s2.jsonl", Cwd: "/w"})
	})
	ah.waitFor(t, 5*time.Second, "s2 foreground settled", func() bool {
		c := ah.hub.Conv(ah.hub.ForegroundID())
		return c != nil && !c.Opening && c.Session.ID == "s2"
	})

	close(releaseBG)
	select {
	case err := <-bgDone:
		if err != nil {
			t.Fatalf("OpenBackground failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OpenBackground timed out")
	}

	mu.Lock()
	gotBGCall := bgCall
	mu.Unlock()
	if gotBGCall.Str("slot") != "" || gotBGCall.Params["fence"] != nil {
		t.Fatalf("background open must have empty slot and zero fence, got %s", gotBGCall.JSON())
	}
	ah.do(func() {
		bg := ah.hub.Conv(bgConvID)
		if bg == nil || bg.Conv == nil || len(bg.Conv.Items()) != 1 || bg.Conv.Items()[0].Text != "后台任务结果" {
			t.Fatalf("background conv not intact after fg switches: %+v", bg)
		}
	})
}

type noopCoreCaller struct{}

func (noopCoreCaller) Call(context.Context, string, map[string]any) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func TestChatClientDropsStaleSlotItemsEvenIfConvStillPresent(t *testing.T) {
	var notified atomic.Int32
	cl := chat.NewClient(noopCoreCaller{}, func() { notified.Add(1) })
	c1, err := cl.Open(context.Background(), chat.Spec{Session: "s1", Cwd: "/w", Slot: "fg"})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := cl.Open(context.Background(), chat.Spec{Session: "s2", Cwd: "/w", Slot: "fg"})
	if err != nil {
		t.Fatal(err)
	}
	beforeNotify := notified.Load()

	// 即使 c1 仍留在 cl 中，携带旧 fence=1 的 conv.items 也必须被 Handle 立刻丢弃且不触发 notify。
	if !cl.Handle([]byte(`{"type":"conv.items","conv":"` + c1.Name() + `","slot":"fg","fence":1,"full":true,"items":[{"kind":"answer","id":"a1","text":"stale"}]}`)) {
		t.Fatal("Handle should consume conv.items")
	}
	if len(c1.Items()) != 0 {
		t.Fatalf("stale fence conv.items mutated c1: %+v", c1.Items())
	}
	if notified.Load() != beforeNotify {
		t.Fatalf("stale fence conv.items triggered notify")
	}

	if !cl.Handle([]byte(`{"type":"conv.items","conv":"` + c2.Name() + `","slot":"fg","fence":2,"full":true,"items":[{"kind":"answer","id":"a2","text":"fresh"}]}`)) {
		t.Fatal("Handle should consume c2 conv.items")
	}
	if got := c2.Items(); len(got) != 1 || got[0].Text != "fresh" {
		t.Fatalf("c2 items = %+v, want fresh", got)
	}
}

func jsonNumStr(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestForegroundToActiveAndKeepAliveClearsSlotFenceAndSurvivesReconnect(t *testing.T) {
	d := hubtest.NewDevices()
	conn := &ctxAwareConnector{Devices: d}

	var mu sync.Mutex
	var openCalls []hubtest.Call
	var sAFirstDone atomic.Bool
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				mu.Lock()
				openCalls = append(openCalls, c)
				mu.Unlock()
				sess := c.Str("session")
				busy := sess == "sA" && !sAFirstDone.Swap(true)
				l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":%q,"title":"init-%s","busy":%v}`, c.Conv(), sess, sess, busy))
				l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[{"kind":"user","id":"u-%s","text":"hi"}]}`, c.Conv(), sess))
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, Ports{Conn: conn, Files: d, SSHConfig: d, Local: d})
	var backendID, idA, idB, convAName string
	ah.do(func() {
		ah.hub.SetTrackRunning(true)
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		idA = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sA", File: "/sA.jsonl", Cwd: "/w"})
	})
	ah.waitFor(t, 3*time.Second, "sA ready", func() bool {
		c := ah.hub.Conv(idA)
		if c != nil && !c.Opening && c.Conv != nil && c.Conv.Opened() && c.Conv.Busy() {
			convAName = c.Conv.Name()
			return true
		}
		return false
	})

	// Switch to sB in foreground while sA stays open as an active background conversation.
	ah.do(func() {
		idB = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sB", File: "/sB.jsonl", Cwd: "/w"})
	})
	ah.waitFor(t, 3*time.Second, "sB foreground ready", func() bool {
		cb := ah.hub.Conv(idB)
		ca := ah.hub.Conv(idA)
		return cb != nil && !cb.Opening && ca != nil && !ca.Opening && ah.hub.ForegroundID() == idB
	})

	// Live conv.state, conv.items, and conv.turn(finished) for background sA MUST still be applied after sB bumped fg fence.
	link := d.Chat(backendID)
	link.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"title":"后台更新","busy":false}`, convAName))
	link.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"at":1,"remove":0,"items":[{"kind":"answer","id":"a-bg","text":"后台完成"}]}`, convAName))
	link.Push(fmt.Sprintf(`{"type":"conv.turn","conv":%q,"phase":"finished","outcome":"done"}`, convAName))
	ah.waitFor(t, 3*time.Second, "sA receives background live updates", func() bool {
		ca := ah.hub.Conv(idA)
		if ca == nil || ca.Conv == nil {
			return false
		}
		if ca.Conv.State().Title != "后台更新" || ca.Conv.Busy() {
			return false
		}
		items := ca.Conv.Items()
		return len(items) == 2 && items[1].ID == "a-bg" && items[1].Text == "后台完成"
	})

	// Disconnect and reconnect MUST reopen sA without context.Canceled or slot=fg.
	mu.Lock()
	openCalls = nil
	mu.Unlock()
	link.Drop("net drop")
	ah.waitFor(t, 3*time.Second, "sA disconnected", func() bool {
		ca := ah.hub.Conv(idA)
		return ca != nil && ca.Conv != nil && !ca.Conv.Connected()
	})
	link.Connect()
	ah.waitFor(t, 3*time.Second, "sA & sB reconnected", func() bool {
		ca, cb := ah.hub.Conv(idA), ah.hub.Conv(idB)
		return ca != nil && ca.Conv != nil && ca.Conv.Connected() &&
			cb != nil && cb.Conv != nil && cb.Conv.Connected() &&
			ah.hub.ConvLinkProblem(idA) == ""
	})

	mu.Lock()
	reopenCalls := append([]hubtest.Call(nil), openCalls...)
	openCalls = nil
	mu.Unlock()
	var sawReopenA bool
	for _, c := range reopenCalls {
		if c.Str("session") == "sA" {
			sawReopenA = true
			if slot := c.Str("slot"); slot != "" {
				t.Fatalf("reopened background sA unexpectedly sent slot=%q: %+v", slot, c.Params)
			}
		}
	}
	if !sawReopenA {
		t.Fatalf("expected reopen conv.open for sA, got %+v", reopenCalls)
	}

	// Pinned keepAlive chat MUST never receive slot="fg" even when focused then moved to background.
	var idC, idD string
	ah.do(func() {
		idC = ah.hub.OpenBackground(BackgroundOpenSpec{Backend: backendID, SessionID: "sC", File: "/sC.jsonl", Cwd: "/w"}, nil)
	})
	ah.waitFor(t, 3*time.Second, "keepAlive sC ready", func() bool {
		cc := ah.hub.Conv(idC)
		return cc != nil && !cc.Opening && cc.KeepAlive && cc.Conv != nil && cc.Conv.Opened()
	})
	ah.do(func() {
		if !ah.hub.Focus(idC) {
			t.Fatal("Focus(idC) failed")
		}
		idD = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sD", File: "/sD.jsonl", Cwd: "/w"})
	})
	ah.waitFor(t, 3*time.Second, "sD ready while sC stays keepAlive", func() bool {
		cd, cc := ah.hub.Conv(idD), ah.hub.Conv(idC)
		return cd != nil && !cd.Opening && cc != nil && !cc.Opening && cc.KeepAlive
	})

	mu.Lock()
	openCalls = nil
	mu.Unlock()
	link.Drop("drop keepAlive")
	ah.waitFor(t, 3*time.Second, "sC disconnected", func() bool {
		cc := ah.hub.Conv(idC)
		return cc != nil && cc.Conv != nil && !cc.Conv.Connected()
	})
	link.Connect()
	ah.waitFor(t, 3*time.Second, "keepAlive sC reconnected", func() bool {
		cc := ah.hub.Conv(idC)
		return cc != nil && cc.Conv != nil && cc.Conv.Connected() && ah.hub.ConvLinkProblem(idC) == ""
	})
	mu.Lock()
	keepAliveCalls := append([]hubtest.Call(nil), openCalls...)
	mu.Unlock()
	for _, c := range keepAliveCalls {
		if c.Str("session") == "sC" && c.Str("slot") != "" {
			t.Fatalf("keepAlive sC sent slot=%q on reopen: %+v", c.Str("slot"), c.Params)
		}
	}
}

func TestFastSwitchForgottenConvStillCachesStateRefsForNext(t *testing.T) {
	d := hubtest.NewDevices()
	conn := &ctxAwareConnector{Devices: d}

	s1Entered := make(chan string, 1)
	releaseS1 := make(chan struct{})
	s1StatePushed := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method != "conv.open" {
				return nil, nil
			}
			switch c.Str("session") {
			case "s1":
				s1Entered <- c.Conv()
				<-releaseS1
				return nil, context.Canceled
			case "s2":
				// Ensure forgotten w1's conv.state arrives on the wire BEFORE s2's digest-only conv.state.
				<-s1StatePushed
				l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":"s2","commands_digest":"cmd-fast","models_digest":"mod-fast"}`, c.Conv()))
				l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[]}`, c.Conv()))
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, Ports{Conn: conn, Files: d, SSHConfig: d, Local: d})
	var backendID, id1, id2 string
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		id1 = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s1", File: "/s1.jsonl", Cwd: "/w"})
	})

	w1Name := <-s1Entered
	// Switch to s2 BEFORE s1's conv.state arrives, so hub abandons & Forgets w1.
	ah.do(func() {
		id2 = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s2", File: "/s2.jsonl", Cwd: "/w"})
	})
	_ = id1

	// Late conv.state from forgotten w1 arrives on the wire with full commands & models.
	d.Chat(backendID).Push(fmt.Sprintf(
		`{"type":"conv.state","conv":%q,"full":true,"session":"s1","commands_digest":"cmd-fast","commands":[{"name":"/fast","description":"Fast cmd"}],"models_digest":"mod-fast","models":[{"value":"claude-fast","displayName":"FastModel","description":"m"}]}`,
		w1Name,
	))
	close(s1StatePushed)
	close(releaseS1)

	ah.waitFor(t, 3*time.Second, "s2 ready with hydrated commands and models", func() bool {
		c2 := ah.hub.Conv(id2)
		if c2 == nil || c2.Opening || c2.Conv == nil {
			return false
		}
		st := c2.Conv.State()
		return len(st.Commands) == 1 && st.Commands[0].Name == "/fast" &&
			len(st.Models) == 1 && st.Models[0].Value == "claude-fast"
	})
}

func TestFastSwitchAbandoningOpeningEntryNeverEmitsConvClosed(t *testing.T) {
	d := hubtest.NewDevices()
	conn := &ctxAwareConnector{Devices: d}

	slowEntered := make(chan struct{})
	releaseSlow := make(chan struct{})
	var closeSlowOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseSlow) }) })

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method != "conv.open" {
				return nil, nil
			}
			if c.Str("session") == "sSlow" {
				closeSlowOnce.Do(func() { close(slowEntered) })
				<-releaseSlow
				return nil, context.Canceled
			}
			l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":%q}`, c.Conv(), c.Str("session")))
			l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[]}`, c.Conv()))
			return nil, nil
		})
	}

	ah := newAsyncHub(t, Ports{Conn: conn, Files: d, SSHConfig: d, Local: d})
	var evMu sync.Mutex
	var closed []ConvEvent
	var backendID, idSlow, idFast string
	ah.do(func() {
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventConvClosed {
				evMu.Lock()
				closed = append(closed, ev)
				evMu.Unlock()
			}
		})
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		ah.hub.snapshotCache().Put(backendID, "sSlow", chat.Snapshot{
			Items: []items.Item{{Kind: items.User, ID: "seed-u1", Text: "seeded"}},
		})
		idSlow = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sSlow", File: "/sSlow.jsonl", Cwd: "/w"})
	})

	<-slowEntered
	ah.waitFor(t, 3*time.Second, "sSlow seeded conv during convOpening", func() bool {
		e := ah.hub.convs.get(idSlow)
		return e != nil && e.status == convOpening && e.conv != nil
	})

	// Fast switch to sFast abandons opening sSlow; must NOT emit EventConvClosed for sSlow.
	ah.do(func() {
		idFast = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sFast", File: "/sFast.jsonl", Cwd: "/w"})
	})
	releaseOnce.Do(func() { close(releaseSlow) })
	ah.waitFor(t, 3*time.Second, "sFast ready", func() bool {
		c := ah.hub.Conv(idFast)
		return c != nil && !c.Opening && ah.hub.Conv(idSlow) == nil
	})

	evMu.Lock()
	defer evMu.Unlock()
	for _, ev := range closed {
		if ev.ConvID == idSlow || ev.SessionID == "sSlow" {
			t.Fatalf("seeded convOpening emitted spurious EventConvClosed: %+v", ev)
		}
	}
}

func TestActiveSeededConvOpeningDefocusedReopensWithoutSlot(t *testing.T) {
	run := func(t *testing.T, useLeave bool) {
		d := hubtest.NewDevices()
		var mu sync.Mutex
		var slowOpens []hubtest.Call
		firstSlowEntered := make(chan string, 1)
		secondSlowEntered := make(chan struct{}, 1)
		releaseFirst := make(chan struct{})
		var releaseOnce sync.Once
		t.Cleanup(func() { releaseOnce.Do(func() { close(releaseFirst) }) })
		closedConvs := map[string]bool{}
		canceledConvs := map[string]bool{}

		d.OnChat = func(l *hubtest.ChatLink) {
			l.Connect()
			l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
				switch c.Method {
				case "conv.open":
					sess := c.Str("session")
					if sess == "sSlow" {
						mu.Lock()
						n := len(slowOpens)
						slowOpens = append(slowOpens, c)
						mu.Unlock()
						if n == 0 {
							firstSlowEntered <- c.Conv()
							<-releaseFirst
							return nil, context.Canceled
						}
						select {
						case secondSlowEntered <- struct{}{}:
						default:
						}
						l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":"sSlow","busy":true}`, c.Conv()))
						l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[{"kind":"user","id":"u1","text":"hi"}]}`, c.Conv()))
						return nil, nil
					}
					l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":%q}`, c.Conv(), sess))
					l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[]}`, c.Conv()))
				case "conv.close":
					mu.Lock()
					closedConvs[c.Conv()] = true
					mu.Unlock()
				}
				return nil, nil
			})
		}

		conn := &ctxAwareConnector{
			Devices: d,
			onCancel: func(method string, params map[string]any) {
				if method == "conv.open" {
					if name, _ := params["conv"].(string); name != "" {
						mu.Lock()
						canceledConvs[name] = true
						mu.Unlock()
					}
				}
			},
		}
		ah := newAsyncHub(t, Ports{Conn: conn, Files: d, SSHConfig: d, Local: d})
		var backendID, idSlow, idOther string
		ah.do(func() {
			ah.hub.SetTrackRunning(true)
			x, err := ah.hub.AddHost("box", "", d.Found("box"))
			if err != nil {
				t.Fatal(err)
			}
			backendID = x.ID
			ah.hub.snapshotCache().Put(backendID, "sSlow", chat.Snapshot{
				Items: []items.Item{{Kind: items.User, ID: "seed-u1", Text: "seeded"}},
			})
			idSlow = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sSlow", File: "/sSlow.jsonl", Cwd: "/w"})
		})

		firstConvName := <-firstSlowEntered
		// 模拟首条 conv.state(busy=true) 在 conv.open 应答前到达，使 seeded convOpening 变为活跃态（不设 keepAlive）。
		d.Chat(backendID).Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":"sSlow","busy":true}`, firstConvName))
		ah.waitFor(t, 3*time.Second, "seeded convOpening becomes active", func() bool {
			e := ah.hub.convs.get(idSlow)
			return e != nil && e.status == convOpening && e.conv != nil && !e.keepAlive && isConvActive(e.conv)
		})

		leaveDone := make(chan error, 1)
		ah.do(func() {
			if useLeave {
				ah.hub.Leave(idSlow, false, func(err error) { leaveDone <- err })
			} else {
				idOther = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sOther", File: "/sOther.jsonl", Cwd: "/w"})
			}
		})
		if useLeave {
			select {
			case err := <-leaveDone:
				if err != nil {
					t.Fatalf("Leave(false) failed: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("Leave(false) timed out")
			}
		}

		select {
		case <-secondSlowEntered:
		case <-time.After(5 * time.Second):
			t.Fatal("expected un-slotted background reopen for active seeded convOpening")
		}
		releaseOnce.Do(func() { close(releaseFirst) })

		ah.waitFor(t, 5*time.Second, "abandoned fg open closed and background sSlow ready", func() bool {
			mu.Lock()
			okClose := canceledConvs[firstConvName] && closedConvs[firstConvName]
			mu.Unlock()
			cSlow := ah.hub.Conv(idSlow)
			if !okClose || cSlow == nil || cSlow.Opening || cSlow.Conv == nil || !cSlow.Conv.Opened() || cSlow.Foreground {
				return false
			}
			if useLeave {
				return ah.hub.ForegroundID() == ""
			}
			cOther := ah.hub.Conv(idOther)
			return cOther != nil && !cOther.Opening && ah.hub.ForegroundID() == idOther
		})

		mu.Lock()
		opens := append([]hubtest.Call(nil), slowOpens...)
		mu.Unlock()
		if len(opens) < 2 {
			t.Fatalf("expected at least 2 conv.open calls for sSlow, got %d", len(opens))
		}
		if opens[0].Str("slot") != "fg" {
			t.Fatalf("first sSlow open should carry slot=fg, got %s", opens[0].JSON())
		}
		if opens[1].Str("slot") != "" || opens[1].Params["fence"] != nil {
			t.Fatalf("reopened background sSlow must omit slot and fence, got %s", opens[1].JSON())
		}
	}

	t.Run("defocus_via_OpenSession_trackRunning", func(t *testing.T) { run(t, false) })
	t.Run("defocus_via_Leave_nonForce", func(t *testing.T) { run(t, true) })
}

func TestConvReadyForegroundMovedToBackgroundDetachesSlot(t *testing.T) {
	run := func(t *testing.T, silentMode, keepAlive, useLeave, inFlight bool) {
		d := hubtest.NewDevices()
		var mu sync.Mutex
		var detached []string

		d.OnChat = func(l *hubtest.ChatLink) {
			l.Connect()
			l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
				switch c.Method {
				case "conv.open":
					sess := c.Str("session")
					loading := sess == "sA" && !silentMode && !inFlight
					busy := sess == "sA"
					l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":%q,"busy":%v,"loading_history":%v}`, c.Conv(), sess, busy, loading))
					if !((silentMode || inFlight) && sess == "sA") {
						l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[]}`, c.Conv()))
					}
				case "conv.detach_slot":
					mu.Lock()
					detached = append(detached, c.Conv())
					mu.Unlock()
				}
				return nil, nil
			})
		}

		ah := newAsyncHub(t, testPorts(d))
		var backendID, idA, idB, convAName string
		ah.do(func() {
			ah.hub.SetTrackRunning(true)
			if silentMode {
				ah.hub.SetSilent(true)
			}
			x, err := ah.hub.AddHost("box", "", d.Found("box"))
			if err != nil {
				t.Fatal(err)
			}
			backendID = x.ID
			idA = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sA", File: "/sA.jsonl", Cwd: "/w"})
		})
		ah.waitFor(t, 3*time.Second, "sA ready with fg slot", func() bool {
			c := ah.hub.Conv(idA)
			if c != nil && !c.Opening && c.Conv != nil && c.Conv.Opened() && c.Conv.OpenedWithSlot() {
				convAName = c.Conv.Name()
				return true
			}
			return false
		})

		ah.do(func() {
			if keepAlive {
				ah.hub.MarkKeepAlive(idA, nil)
			}
			if useLeave {
				ah.hub.Leave(idA, false, nil)
			} else {
				idB = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sB", File: "/sB.jsonl", Cwd: "/w"})
			}
		})

		ah.waitFor(t, 3*time.Second, "conv.detach_slot sent for backgrounded sA", func() bool {
			mu.Lock()
			n := len(detached)
			var first string
			if n > 0 {
				first = detached[0]
			}
			mu.Unlock()
			cA := ah.hub.Conv(idA)
			return n == 1 && first == convAName && cA != nil && cA.Conv != nil && !cA.Conv.OpenedWithSlot()
		})

		// 再次切回前台并移入后台，不得重复发送 conv.detach_slot。
		ah.do(func() {
			if !ah.hub.Focus(idA) {
				t.Fatal("Focus(idA) failed")
			}
			if useLeave {
				ah.hub.Leave(idA, false, nil)
			} else if idB != "" {
				ah.hub.Focus(idB)
			}
		})
		ah.do(func() {})
		mu.Lock()
		count := len(detached)
		mu.Unlock()
		if count != 1 {
			t.Fatalf("conv.detach_slot count = %d, want 1 (%v)", count, detached)
		}
	}

	t.Run("SnapshotInFlight", func(t *testing.T) { run(t, false, true, false, true) })
	t.Run("LoadingHistory_trackRunning", func(t *testing.T) { run(t, false, false, false, false) })
	t.Run("LoadingHistory_keepAlive", func(t *testing.T) { run(t, false, true, false, false) })
	t.Run("LoadingHistory_Leave", func(t *testing.T) { run(t, false, false, true, false) })
	t.Run("Silent_keepAlive", func(t *testing.T) { run(t, true, true, false, false) })
	t.Run("Silent_trackRunning", func(t *testing.T) { run(t, true, false, false, false) })
}

func TestReleaseChatsForDisconnectOnSeededConvOpeningNeverEmitsConvClosed(t *testing.T) {
	d := hubtest.NewDevices()
	conn := &ctxAwareConnector{Devices: d}

	slowEntered := make(chan struct{})
	releaseSlow := make(chan struct{})
	var closeSlowOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseSlow) }) })

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" && c.Str("session") == "sSlow" {
				closeSlowOnce.Do(func() { close(slowEntered) })
				<-releaseSlow
				return nil, nil
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, Ports{Conn: conn, Files: d, SSHConfig: d, Local: d})
	var evMu sync.Mutex
	var closed []ConvEvent
	var backendID, idSlow string
	ah.do(func() {
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventConvClosed {
				evMu.Lock()
				closed = append(closed, ev)
				evMu.Unlock()
			}
		})
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		ah.hub.snapshotCache().Put(backendID, "sSlow", chat.Snapshot{
			Items: []items.Item{{Kind: items.User, ID: "seed-u1", Text: "seeded"}},
		})
		idSlow = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sSlow", File: "/sSlow.jsonl", Cwd: "/w"})
	})

	<-slowEntered
	ah.waitFor(t, 3*time.Second, "sSlow seeded conv during convOpening", func() bool {
		e := ah.hub.convs.get(idSlow)
		return e != nil && e.status == convOpening && e.conv != nil
	})

	// 主机断开触发 releaseChatsForDisconnect：seeded convOpening 尚未就绪，绝不得发 EventConvClosed。
	ah.do(func() {
		if err := ah.hub.SetConnected(backendID, false); err != nil {
			t.Fatal(err)
		}
	})
	releaseOnce.Do(func() { close(releaseSlow) })
	ah.waitFor(t, 3*time.Second, "sSlow entry transitioned out of opening after disconnect", func() bool {
		c := ah.hub.Conv(idSlow)
		return c != nil && !c.Opening && c.Conv == nil
	})
	ah.do(func() {})

	evMu.Lock()
	defer evMu.Unlock()
	for _, ev := range closed {
		if ev.ConvID == idSlow || ev.SessionID == "sSlow" {
			t.Fatalf("releaseChatsForDisconnect on seeded convOpening emitted spurious EventConvClosed: %+v", ev)
		}
	}
}

func TestAbandonedSeededConvOpeningLateCloseNeverEmitsConvClosed(t *testing.T) {
	d := hubtest.NewDevices()

	slowEntered := make(chan string, 1)
	releaseSlow := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseSlow) }) })

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method != "conv.open" {
				return nil, nil
			}
			if c.Str("session") == "sSlow" {
				slowEntered <- c.Conv()
				// 不感知 ctx 取消，模拟核心恰好已处理完 conv.open 并在放弃后成功返回。
				<-releaseSlow
				return nil, nil
			}
			l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":%q}`, c.Conv(), c.Str("session")))
			l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[]}`, c.Conv()))
			return nil, nil
		})
	}

	ah := newAsyncHub(t, testPorts(d))
	var evMu sync.Mutex
	var closed []ConvEvent
	var backendID, idSlow, idFast string
	var abandonedConv *chat.Conversation
	ah.do(func() {
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventConvClosed {
				evMu.Lock()
				closed = append(closed, ev)
				evMu.Unlock()
			}
		})
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		ah.hub.snapshotCache().Put(backendID, "sSlow", chat.Snapshot{
			Items: []items.Item{{Kind: items.User, ID: "seed-u1", Text: "seeded"}},
		})
		idSlow = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sSlow", File: "/sSlow.jsonl", Cwd: "/w"})
	})

	slowConvName := <-slowEntered
	ah.waitFor(t, 3*time.Second, "sSlow seeded conv during convOpening", func() bool {
		e := ah.hub.convs.get(idSlow)
		if e != nil && e.status == convOpening && e.conv != nil {
			abandonedConv = e.conv
			return true
		}
		return false
	})

	// 快切到 sFast 放弃 sSlow。
	ah.do(func() {
		idFast = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "sFast", File: "/sFast.jsonl", Cwd: "/w"})
	})
	// 放行 sSlow 迟到的 conv.open 应答，并触发迟到的 conv.close / Close 路径。
	releaseOnce.Do(func() { close(releaseSlow) })
	d.Chat(backendID).Push(fmt.Sprintf(`{"type":"conv.close","conv":%q}`, slowConvName))
	_ = abandonedConv.Close(context.Background())

	ah.waitFor(t, 3*time.Second, "sFast ready", func() bool {
		c := ah.hub.Conv(idFast)
		return c != nil && !c.Opening && ah.hub.Conv(idSlow) == nil
	})
	ah.do(func() {})

	evMu.Lock()
	defer evMu.Unlock()
	for _, ev := range closed {
		if ev.ConvID == idSlow || ev.SessionID == "sSlow" {
			t.Fatalf("late close on abandoned seeded convOpening emitted spurious EventConvClosed: %+v", ev)
		}
	}
}

func TestSilentOpenedConvDetachesSlotAfterSetSilentFalseBeforeWake(t *testing.T) {
	d := hubtest.NewDevices()

	var callsMu sync.Mutex
	var detachConvs []string
	var open1Conv string
	releaseOpt := make(chan struct{})
	var releaseOptOnce sync.Once
	t.Cleanup(func() { releaseOptOnce.Do(func() { close(releaseOpt) }) })

	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			switch c.Method {
			case "conv.open":
				sid := c.Str("session")
				if sid == "s1" {
					callsMu.Lock()
					open1Conv = c.Conv()
					callsMu.Unlock()
					// 静默模式下仅推 conv.state，不推 conv.items。
					l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":"s1","busy":true}`, c.Conv()))
				} else {
					l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":%q}`, c.Conv(), sid))
					l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[]}`, c.Conv()))
				}
			case "conv.options":
				// 模拟亮屏后 FlushOptions 仍在途尚未抵达核心。
				<-releaseOpt
			case "conv.detach_slot":
				callsMu.Lock()
				detachConvs = append(detachConvs, c.Conv())
				callsMu.Unlock()
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, testPorts(d))
	var backendID, id1 string
	ah.do(func() {
		ah.hub.SetTrackRunning(true)
		ah.hub.SetSilent(true)
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		id1 = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s1", File: "/s1.jsonl", Cwd: "/w"})
	})

	ah.waitFor(t, 3*time.Second, "s1 ready while silent", func() bool {
		c := ah.hub.Conv(id1)
		return c != nil && !c.Opening && c.Conv != nil
	})

	// 亮屏将 h.silent 置为 false，但 conv.options 仍在途；立即保活并切换到 s2。
	ah.do(func() {
		ah.hub.SetSilent(false)
		ah.hub.MarkKeepAlive(id1, nil)
		ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s2", File: "/s2.jsonl", Cwd: "/w"})
	})

	ah.waitFor(t, 3*time.Second, "conv.detach_slot sent despite SetSilent(false) in flight", func() bool {
		callsMu.Lock()
		defer callsMu.Unlock()
		return len(detachConvs) == 1 && detachConvs[0] == open1Conv
	})
	releaseOptOnce.Do(func() { close(releaseOpt) })
}

func TestReopenSeededConvOpeningNeverEmitsConvClosedOrDuplicateClose(t *testing.T) {
	d := hubtest.NewDevices()

	slowEntered := make(chan string, 1)
	releaseSlow := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseSlow) }) })

	var closeMu sync.Mutex
	closeCounts := map[string]int{}
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			switch c.Method {
			case "conv.open":
				if c.Str("session") == "s1" && c.Str("slot") != "" {
					select {
					case slowEntered <- c.Conv():
					default:
					}
					<-releaseSlow
				}
				l.Push(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"session":%q,"busy":true}`, c.Conv(), c.Str("session")))
				l.Push(fmt.Sprintf(`{"type":"conv.items","conv":%q,"full":true,"items":[]}`, c.Conv()))
			case "conv.close":
				closeMu.Lock()
				closeCounts[c.Conv()]++
				closeMu.Unlock()
			}
			return nil, nil
		})
	}

	ah := newAsyncHub(t, testPorts(d))
	var evMu sync.Mutex
	var closed []ConvEvent
	var backendID, id1 string
	ah.do(func() {
		ah.hub.OnConvEvent(func(ev ConvEvent) {
			if ev.Type == EventConvClosed {
				evMu.Lock()
				closed = append(closed, ev)
				evMu.Unlock()
			}
		})
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		backendID = x.ID
		ah.hub.snapshotCache().Put(backendID, "s1", chat.Snapshot{
			State: chat.State{Session: "s1", Busy: true},
			Items: []items.Item{{Kind: items.User, ID: "u1", Text: "seed"}},
		})
		id1 = ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s1", File: "/s1.jsonl", Cwd: "/w"})
	})

	firstConv := <-slowEntered
	ah.do(func() {
		ah.hub.MarkKeepAlive(id1, nil)
		// 离焦保活的 seeded convOpening -> reopenEntry 无槽位重开。
		ah.hub.OpenSession(hostlink.Session{Backend: backendID, ID: "s2", File: "/s2.jsonl", Cwd: "/w"})
	})

	ah.waitFor(t, 3*time.Second, "s1 reopened ready", func() bool {
		c := ah.hub.Conv(id1)
		return c != nil && !c.Opening
	})
	releaseOnce.Do(func() { close(releaseSlow) })
	ah.waitFor(t, 3*time.Second, "firstConv closed once", func() bool {
		closeMu.Lock()
		defer closeMu.Unlock()
		return closeCounts[firstConv] >= 1
	})
	ah.do(func() {})

	closeMu.Lock()
	gotCloseCount := closeCounts[firstConv]
	closeMu.Unlock()
	if gotCloseCount != 1 {
		t.Fatalf("abandoned seeded convOpening closed %d times, want 1", gotCloseCount)
	}
	evMu.Lock()
	defer evMu.Unlock()
	if len(closed) != 0 {
		t.Fatalf("reopening seeded convOpening emitted spurious EventConvClosed: %+v", closed)
	}
}
