package hub

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/chat"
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
