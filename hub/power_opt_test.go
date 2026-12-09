package hub

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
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

// TestSilentPausesAndResumesQuotaWatchRespectingLogin 验证息屏静默时非登录态暂停 quota.watch，
// 退出静默补订；OAuth 登录进行中进入静默不退订。
func TestSilentPausesAndResumesQuotaWatchRespectingLogin(t *testing.T) {
	f := newChatFixture(t)
	h, id := f.hub, f.id
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "accounts.list" {
				return json.RawMessage(`{"accounts":[],"blockers":[]}`), nil
			}
			if c.Method == "accounts.login_start" {
				return json.RawMessage(`{"url":"https://example.test/oauth","id":"login-1"}`), nil
			}
			return nil, nil
		})
	}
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

	// 进入息屏静默（非登录态）：退订 quota.watch=false
	h.SetSilent(true)
	waitWatch(false, afterInit+1)
	afterPause := len(link.QuotaWatches())

	// 退出息屏静默：补订 quota.watch=true
	h.SetSilent(false)
	waitWatch(true, afterPause+1)
	afterResume := len(link.QuotaWatches())

	// 开始 OAuth 登录后进入息屏静默：必须保持订阅不发 watch=false
	r := h.Remote(id)
	if r == nil {
		t.Fatal("预期拿到 Remote")
	}
	r.AccountsFor("claude").StartLogin()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := r.AccountsFor("claude").Login(); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := r.AccountsFor("claude").Login(); !ok {
		t.Fatal("预期 StartLogin 进入登录态")
	}
	h.SetSilent(true)
	time.Sleep(60 * time.Millisecond)
	for _, w := range link.QuotaWatches()[afterResume:] {
		if v, _ := w.Params["watch"].(bool); !v {
			t.Fatalf("OAuth 登录进行中进入静默不应退订 quota.watch，收到 %+v", link.QuotaWatches()[afterResume:])
		}
	}
}
