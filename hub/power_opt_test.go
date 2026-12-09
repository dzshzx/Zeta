package hub

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// TestSetBaseOptionsPreservesAwayAndSilentUnderConcurrency 验证 ApplyOptions / SetBaseOptions
// 与 SetAway / SetSilent 并发执行时不会覆写掉最新的 Away/Silent 期望态。
func TestSetBaseOptionsPreservesAwayAndSilentUnderConcurrency(t *testing.T) {
	f := newChatFixture(t)
	h := f.hub
	var optMu sync.Mutex
	var lastOpts coreapi.Options
	var found bool
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.options" {
				raw, _ := json.Marshal(c.Params)
				var p struct {
					Options coreapi.Options `json:"options"`
				}
				if json.Unmarshal(raw, &p) == nil {
					optMu.Lock()
					lastOpts = p.Options
					found = true
					optMu.Unlock()
				}
			}
			return nil, nil
		})
	}
	h.Start()
	h.NewChat()
	fg := h.Conv(h.ForegroundID())
	if fg == nil || fg.Conv == nil {
		t.Fatal("预期前台对话已打开")
	}
	conv := fg.Conv

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_ = conv.SetBaseOptions(context.Background(), coreapi.Options{
				AutoTitle:      i%2 == 0,
				CompactPercent: 75,
				Away:           false,
				Silent:         false,
			})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			conv.SetDesiredPresence(true, true)
			_ = conv.FlushOptions(context.Background())
		}
	}()
	wg.Wait()

	// 最终状态必须保留 Away=true, Silent=true，且最后一次发出的 conv.options 必须对齐。
	conv.SetDesiredPresence(true, true)
	if err := conv.FlushOptions(context.Background()); err != nil {
		t.Fatal(err)
	}
	optMu.Lock()
	gotFound, gotOpts := found, lastOpts
	optMu.Unlock()
	if !gotFound || !gotOpts.Away || !gotOpts.Silent {
		t.Fatalf("期望最后一次 conv.options 保留 Away=true 与 Silent=true，实际 found=%v opts=%+v", gotFound, gotOpts)
	}
}

// TestTrackRunningActivityGhostEntryReapedWhenActivityClears 验证 openRunningFromActivity 接回的条目
// 在 conv.activity 变闲后自动回收并释放空闲连接；若在此之前切到前台则不会被误回收。
func TestTrackRunningActivityGhostEntryReapedWhenActivityClears(t *testing.T) {
	f := newChatFixture(t)
	h, d, id := f.hub, f.devices, f.id
	h.SetTrackRunning(true)
	h.Start()

	// 推送一条进行中的会话忙闲，但 conv.state 未置 busy（模拟打开瞬间已结束的竞态窗口）
	d.Push(id, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{ID: "sid-ghost", Cwd: "/w", Title: "Ghost"}},
	})
	d.PushActivity(id, map[string]hostlink.Activity{
		"sid-ghost": {State: "answering"},
	})
	if len(h.Convs()) != 1 {
		t.Fatalf("activityInProgress 期间应保留条目避免刚打开误杀，实际 %d", len(h.Convs()))
	}

	// conv.activity 变闲（会话从忙闲表中移除）：幽灵条目应立即自动回收
	d.PushActivity(id, map[string]hostlink.Activity{})
	if len(h.Convs()) != 0 {
		t.Fatalf("conv.activity 变闲后幽灵条目应自动回收，实际残留 %d", len(h.Convs()))
	}

	// 再次接回，但在变闲前用户点开切到前台：reuseExisting 重置 closeWhenIdle=false，变闲后不得误回收
	d.PushActivity(id, map[string]hostlink.Activity{
		"sid-fg": {State: "answering"},
	})
	h.OpenSession(hostlink.Session{Backend: id, ID: "sid-fg", Cwd: "/w"})
	d.PushActivity(id, map[string]hostlink.Activity{})
	if h.ForegroundID() == "" || len(h.Convs()) != 1 {
		t.Fatalf("切到前台后的对话不应被 conv.activity 变闲误回收，fg=%q convs=%d", h.ForegroundID(), len(h.Convs()))
	}
}

// TestSilentPausesAndResumesQuotaWatch 验证息屏静默时暂停 quota.watch，退出静默补订。
func TestSilentPausesAndResumesQuotaWatch(t *testing.T) {
	f := newChatFixture(t)
	h := f.hub
	h.Start()
	h.NewChat()
	link := f.link()

	waitWatch := func(want bool, minCount int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			ws := link.QuotaWatches()
			if len(ws) >= minCount {
				last, _ := ws[len(ws)-1].Params["watch"].(bool)
				if last == want {
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("等待 quota.watch=%v 超时，已收到 %+v", want, link.QuotaWatches())
	}

	// 初始连接订阅 quota.watch=true
	waitWatch(true, 1)
	afterInit := len(link.QuotaWatches())

	// 进入息屏静默：退订 quota.watch=false
	h.SetSilent(true)
	waitWatch(false, afterInit+1)
	afterPause := len(link.QuotaWatches())

	// 退出息屏静默：补订 quota.watch=true
	h.SetSilent(false)
	waitWatch(true, afterPause+1)
}

// TestAwayParksIdleForegroundAndReattachesOnReturn 验证退后台后闲置前台对话在宽限期满后释放远端句柄并关闭空闲连接，
// 回前台时沿用原 convID 无缝重接。
func TestAwayParksIdleForegroundAndReattachesOnReturn(t *testing.T) {
	f := newChatFixture(t)
	h := f.hub
	uiCh := make(chan func(), 128)
	uiQuit := make(chan struct{})
	uiDone := make(chan struct{})
	go func() {
		defer close(uiDone)
		for {
			select {
			case fn := <-uiCh:
				fn()
			case <-uiQuit:
				return
			}
		}
	}()
	h.post = func(fn func()) {
		select {
		case uiCh <- fn:
		case <-uiQuit:
		}
	}
	onUI := func(fn func()) {
		done := make(chan struct{})
		select {
		case uiCh <- func() {
			defer close(done)
			fn()
		}:
			<-done
		case <-uiQuit:
		}
	}
	t.Cleanup(func() {
		onUI(func() { h.stopAwayParkTimer() })
		close(uiQuit)
		<-uiDone
	})
	h.awayParkDelay = 30 * time.Millisecond
	onUI(func() { h.Start() })
	var fgID string
	onUI(func() {
		fgID = h.OpenSession(hostlink.Session{Backend: f.id, ID: "sid-fg-idle", Cwd: "/w"})
	})
	link := f.link()
	if link == nil || link.Closed() {
		t.Fatal("预期前台对话打开后连接处于存活状态")
	}

	var beforeParkHash uint64
	onUI(func() {
		beforeParkHash = h.AwayUrgentHash()
		h.SetAway(true)
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if link.Closed() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !link.Closed() {
		t.Fatal("退后台宽限期满后闲置前台对话应释放远端句柄并关闭空闲连接")
	}
	var gotFG string
	var afterParkHash uint64
	onUI(func() {
		gotFG = h.ForegroundID()
		afterParkHash = h.AwayUrgentHash()
	})
	if gotFG != fgID {
		t.Fatalf("释放远端句柄后应保留前台条目 convID=%q，实际 %q", fgID, gotFG)
	}
	if afterParkHash != beforeParkHash {
		t.Fatalf("convReady->convParked 不应改变 AwayUrgentHash（避免后台误唤醒），before=%d after=%d", beforeParkHash, afterParkHash)
	}

	// 回到前台：沿用同一 convID 无缝重接
	onUI(func() { h.SetAway(false) })
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var ready bool
		onUI(func() {
			ch := h.Conv(fgID)
			ready = ch != nil && ch.Conv != nil && !ch.Opening
		})
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	onUI(func() {
		ch := h.Conv(fgID)
		if ch == nil || ch.Conv == nil || ch.Opening {
			t.Fatalf("回前台后应沿用原 convID 无缝重接，实际 %+v", ch)
		}
	})

	// 再次退后台停泊后，即使尚未 SetAway(false)，WaitReady 也应触发无缝重接并返回就绪会话
	onUI(func() { h.SetAway(true) })
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var parked bool
		onUI(func() {
			ch := h.Conv(fgID)
			parked = ch != nil && ch.Conv == nil
		})
		if parked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	onUI(func() {
		ch := h.Conv(fgID)
		if ch == nil || ch.Conv != nil {
			t.Fatalf("再次退后台宽限期满后应进入 convParked，实际 %+v", ch)
		}
	})
	waitRes := make(chan struct {
		conv *chat.Conversation
		err  error
	}, 1)
	onUI(func() {
		h.WaitReady(context.Background(), fgID, func(c *chat.Conversation, err error) {
			waitRes <- struct {
				conv *chat.Conversation
				err  error
			}{c, err}
		})
	})
	select {
	case res := <-waitRes:
		if res.err != nil || res.conv == nil {
			t.Fatalf("convParked 状态下 WaitReady 应自动重接并就绪，实际 conv=%v err=%v", res.conv, res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("等待 convParked 条目 WaitReady 超时")
	}
}
