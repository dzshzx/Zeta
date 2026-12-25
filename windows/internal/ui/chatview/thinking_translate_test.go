package chatview

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

type uiTesterFrame interface {
	Frame()
}

func waitCond(t *testing.T, tt uiTesterFrame, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if tt != nil {
			tt.Frame()
		}
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestThinkingTranslateStoreLRUDualBoundsAndInvalidation(t *testing.T) {
	// 1. 默认上限 256 条 / 4 MiB。
	def := NewThinkingTranslateStore(0, 0)
	if def.MaxEntries() != 256 || def.MaxBytes() != 4<<20 {
		t.Fatalf("默认缓存上限不对：entries=%d bytes=%d", def.MaxEntries(), def.MaxBytes())
	}

	// 2. 条数上限 + MRU 提升。
	cfgA := ThinkingTranslateConfig{Backend: "host-a", Enabled: true, BaseURL: "https://a.example/v1", Model: "m1", KeyRev: 1}
	cfgB := ThinkingTranslateConfig{Backend: "host-b", Enabled: true, BaseURL: "https://b.example/v1", Model: "m1", KeyRev: 1}

	store := NewThinkingTranslateStore(2, 1024)
	okCall := func(_ context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "tr:" + text}, nil
	}
	store.Start(context.Background(), 1, cfgA, "zh-Hans", "step-1", false, okCall, nil)
	store.WaitPending()
	store.Start(context.Background(), 1, cfgA, "zh-Hans", "step-2", false, okCall, nil)
	store.WaitPending()
	// 访问 step-1 将其提升为 MRU，插入 step-3 应淘汰 step-2。
	if st, tr := store.Lookup(cfgA, "zh-Hans", "step-1"); st != ThinkingTranslateTranslated || tr != "tr:step-1" {
		t.Fatalf("step-1 应命中译文：st=%v tr=%q", st, tr)
	}
	store.Start(context.Background(), 1, cfgA, "zh-Hans", "step-3", false, okCall, nil)
	store.WaitPending()
	if store.Len() != 2 {
		t.Fatalf("条数上限应为 2，实际 %d", store.Len())
	}
	if st, _ := store.Lookup(cfgA, "zh-Hans", "step-2"); st != ThinkingTranslateIdle {
		t.Fatalf("最久未用的 step-2 应被淘汰，实际 st=%v", st)
	}
	if st, _ := store.Lookup(cfgA, "zh-Hans", "step-1"); st != ThinkingTranslateTranslated {
		t.Fatalf("已提升至 MRU 的 step-1 不应被淘汰，实际 st=%v", st)
	}

	// 3. 字节上限淘汰与单条超限跳过（不清空已有缓存）。
	byteStore := NewThinkingTranslateStore(10, 20)
	byteStore.Start(context.Background(), 1, cfgA, "zh-Hans", "short1", false, func(context.Context, string, string, bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "1234567890"}, nil
	}, nil)
	byteStore.WaitPending()
	byteStore.Start(context.Background(), 1, cfgA, "zh-Hans", "short2", false, func(context.Context, string, string, bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "abcdefghij"}, nil
	}, nil)
	byteStore.WaitPending()
	if byteStore.Len() != 2 || byteStore.UsedBytes() != 20 {
		t.Fatalf("期望 2 条 / 20 字节，实际 len=%d bytes=%d", byteStore.Len(), byteStore.UsedBytes())
	}
	// 单条超预算（25B > 20B）跳过且不清空已有条目。
	byteStore.Start(context.Background(), 1, cfgA, "zh-Hans", "huge", false, func(context.Context, string, string, bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "1234567890123456789012345"}, nil
	}, nil)
	byteStore.WaitPending()
	if byteStore.Len() != 2 || byteStore.UsedBytes() != 20 {
		t.Fatalf("超预算单条不应清空已有缓存：len=%d bytes=%d", byteStore.Len(), byteStore.UsedBytes())
	}
	// 新增 12B 条目应淘汰旧条目满足 20B 预算。
	byteStore.Start(context.Background(), 1, cfgA, "zh-Hans", "short3", false, func(context.Context, string, string, bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "123456789012"}, nil
	}, nil)
	byteStore.WaitPending()
	if byteStore.UsedBytes() > 20 || byteStore.Len() != 1 {
		t.Fatalf("超出字节预算后应淘汰旧条目：len=%d bytes=%d", byteStore.Len(), byteStore.UsedBytes())
	}

	// 4. 配置定向失效：仅 KeyRev 变更清 failed 态并保留译文；BaseURL/Model 变更清该主机译文与 failed 态，不影响另一主机。
	inv := NewThinkingTranslateStore(16, 1<<20)
	inv.Start(context.Background(), 1, cfgA, "zh-Hans", "ok-a", false, okCall, nil)
	inv.Start(context.Background(), 1, cfgB, "zh-Hans", "ok-b", false, okCall, nil)
	inv.Start(context.Background(), 1, cfgA, "zh-Hans", "fail-a", false, func(context.Context, string, string, bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusError}, nil
	}, nil)
	inv.WaitPending()

	if st, _ := inv.Lookup(cfgA, "zh-Hans", "fail-a"); st != ThinkingTranslateFailed {
		t.Fatalf("fail-a 应处于 failed 态，实际 %v", st)
	}
	// 仅轮换 KeyRev：host-a 的 fail-a 应清掉，ok-a 保留。
	cfgAKey2 := cfgA
	cfgAKey2.KeyRev = 2
	if st, _ := inv.Lookup(cfgAKey2, "zh-Hans", "fail-a"); st != ThinkingTranslateIdle {
		t.Fatalf("仅 KeyRev 变更后 fail-a 失败态应失效，实际 %v", st)
	}
	if st, tr := inv.Lookup(cfgAKey2, "zh-Hans", "ok-a"); st != ThinkingTranslateTranslated || tr != "tr:ok-a" {
		t.Fatalf("仅 KeyRev 变更不应丢弃已有译文：st=%v tr=%q", st, tr)
	}
	// 仅关闭开关：保留已有译文。
	cfgADisabled := cfgAKey2
	cfgADisabled.Enabled = false
	inv.SyncConfig(cfgADisabled)
	if st, tr := inv.Lookup(cfgAKey2, "zh-Hans", "ok-a"); st != ThinkingTranslateTranslated || tr != "tr:ok-a" {
		t.Fatalf("关闭开关后应保留同配置已有译文：st=%v tr=%q", st, tr)
	}
	// 切换语言：en 不命中 zh-Hans 译文。
	if st, _ := inv.Lookup(cfgAKey2, "en", "ok-a"); st != ThinkingTranslateIdle {
		t.Fatalf("切换语言后旧语言译文不应命中：st=%v", st)
	}
	// 修改 Model：host-a 的译文被清空，host-b 不受影响。
	cfgAModel2 := cfgAKey2
	cfgAModel2.Model = "m2"
	inv.SyncConfig(cfgAModel2)
	if st, _ := inv.Lookup(cfgAKey2, "zh-Hans", "ok-a"); st != ThinkingTranslateIdle {
		t.Fatalf("Model 变更后 host-a 旧译文应清空，实际 %v", st)
	}
	if st, tr := inv.Lookup(cfgB, "zh-Hans", "ok-b"); st != ThinkingTranslateTranslated || tr != "tr:ok-b" {
		t.Fatalf("host-a 配置变更不应影响 host-b 缓存：st=%v tr=%q", st, tr)
	}

	// 5. 同键并发单飞去重 + 单方取消不连坐 + 全部取消释放上游且不记 failed。
	sf := NewThinkingTranslateStore(16, 1<<20)
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	call := func(ctx context.Context, _ string, _ string, _ bool) (ThinkingTranslateResult, error) {
		calls.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		select {
		case canceled <- struct{}{}:
		default:
		}
		return ThinkingTranslateResult{}, ctx.Err()
	}
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	sf.Start(ctx1, 101, cfgA, "zh-Hans", "shared-thought", false, call, nil)
	sf.Start(ctx2, 102, cfgA, "zh-Hans", "shared-thought", false, call, nil)
	<-started
	if calls.Load() != 1 {
		t.Fatalf("同键并发应单飞合并为 1 次上游调用，实际 %d", calls.Load())
	}
	cancel1()
	select {
	case <-canceled:
		t.Fatal("第一个等待者取消不应连坐取消仍有活跃等待者的共享请求")
	case <-time.After(30 * time.Millisecond):
	}
	cancel2()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("全部等待者取消后应立即取消上游请求")
	}
	sf.WaitPending()
	if st, _ := sf.Lookup(cfgA, "zh-Hans", "shared-thought"); st != ThinkingTranslateIdle {
		t.Fatalf("主动取消的请求不应写入 failed 态，实际 %v", st)
	}
}

func TestThinkingTranslateCollapsedZeroRequestsAndLiveVsHistoryGating(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-1",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		HasKey:  true,
		KeyRev:  1,
	}
	var mu sync.Mutex
	type callRec struct {
		text   string
		lang   string
		manual bool
	}
	var calls []callRec
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, lang string, manual bool) (ThinkingTranslateResult, error) {
		mu.Lock()
		calls = append(calls, callRec{text: text, lang: lang, manual: manual})
		mu.Unlock()
		return ThinkingTranslateResult{
			Status:      ThinkingTranslateStatusTranslated,
			Translation: "译文：" + text,
		}, nil
	}

	secLive, secHist := 3, 5
	liveText := "Live thinking step body about bridge protocol."
	histText := "Historical thinking step loaded from transcript."
	runningText := "Currently streaming thinking text."
	ch.SetItems([]items.Item{
		{
			Kind: items.Work,
			ID:   "w-hist",
			Steps: []items.Step{{
				Kind:     items.Thinking,
				ID:       "th-hist",
				Thinking: false,
				Live:     false,
				Seconds:  &secHist,
				Text:     histText,
			}},
		},
		{
			Kind: items.Work,
			ID:   "w-live",
			Steps: []items.Step{{
				Kind:     items.Thinking,
				ID:       "th-live",
				Thinking: false,
				Live:     true,
				Seconds:  &secLive,
				Text:     liveText,
			}},
		},
		{
			Kind: items.Work,
			ID:   "w-run",
			Steps: []items.Step{{
				Kind:     items.Thinking,
				ID:       "th-run",
				Thinking: true,
				Live:     true,
				Text:     runningText,
			}},
		},
	})

	tt := newTester(t, ch, 800, 900, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	// 1. 折叠态零请求，折叠预览保持纯原文。
	mu.Lock()
	gotCalls := len(calls)
	mu.Unlock()
	if gotCalls != 0 {
		t.Fatalf("折叠态不应触发任何翻译请求，实际触发 %d 次", gotCalls)
	}
	if !tt.HasText(liveText) || !tt.HasText(histText) {
		t.Fatalf("折叠态预览应展示纯原文：%q", tt.Texts())
	}

	// 2. 展开历史步（Live=false）：绝不自动触发，仅展示轻量「翻译」按钮。
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(5))
	tt.Frame()
	mu.Lock()
	gotCalls = len(calls)
	mu.Unlock()
	if gotCalls != 0 {
		t.Fatalf("历史回放思考步展开绝不应自动触发翻译，实际触发 %d 次", gotCalls)
	}
	if !tt.HasText(locales.ChatThinkingTranslate()) || !tt.HasText(histText) {
		t.Fatalf("历史步展开应显示原文与「翻译」按钮：%q", tt.Texts())
	}
	// 点击「翻译」按钮 -> 发起 manual=true 并替换为译文。
	uitest.Click(t, tt, locales.ChatThinkingTranslate())
	waitCond(t, tt, func() bool { return tt.HasText("译文：" + histText) }, "历史步手动翻译未展示译文")
	mu.Lock()
	if len(calls) != 1 || !calls[0].manual || calls[0].text != histText {
		t.Fatalf("历史步手动翻译入参不对：%+v", calls)
	}
	mu.Unlock()
	if !tt.HasText(locales.ChatThinkingShowOriginal()) {
		t.Fatalf("译文就绪后应展示「原文」切换按钮：%q", tt.Texts())
	}

	// 3. 切回原文 / 切回译文，且原始 items.Step.Text 绝不被污染。
	uitest.Click(t, tt, locales.ChatThinkingShowOriginal())
	tt.Frame()
	if !tt.HasText(histText) || tt.HasText("译文："+histText) || !tt.HasText(locales.ChatThinkingShowTranslation()) {
		t.Fatalf("切回原文失败：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatThinkingShowTranslation())
	tt.Frame()
	if !tt.HasText("译文："+histText) || !tt.HasText(locales.ChatThinkingShowOriginal()) {
		t.Fatalf("切回译文失败：%q", tt.Texts())
	}
	if ch.Items()[0].Steps[0].Text != histText {
		t.Fatalf("原始思考正文被污染：%q", ch.Items()[0].Steps[0].Text)
	}

	// 4. 展开实时步（Live=true）：首次展开自动触发 manual=false 并默认展示译文。
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(3))
	waitCond(t, tt, func() bool { return tt.HasText("译文：" + liveText) }, "实时步展开懒翻译未自动触发并展示译文")
	mu.Lock()
	if len(calls) != 2 || calls[1].manual || calls[1].text != liveText || calls[1].lang != "zh-Hans" {
		t.Fatalf("实时步自动翻译入参不对：%+v", calls)
	}
	mu.Unlock()

	// 5. 进行中的思考步展开不触发翻译。
	uitest.Click(t, tt, runningText)
	tt.Frame()
	mu.Lock()
	gotCalls = len(calls)
	mu.Unlock()
	if gotCalls != 2 {
		t.Fatalf("进行中思考步展开不应触发翻译，实际调用 %d 次", gotCalls)
	}
}

func TestThinkingTranslateIdempotentRelayoutAndSessionSwitchCancel(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-1",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	var calls atomic.Int32
	started := make(chan struct{}, 4)
	canceled := make(chan struct{}, 4)
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(ctx context.Context, _ string, _ string, _ bool) (ThinkingTranslateResult, error) {
		calls.Add(1)
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return ThinkingTranslateResult{}, ctx.Err()
	}

	sec := 2
	body := "Investigating relayout idempotency and session switch cancellation."
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-1",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-1",
			Thinking: false,
			Live:     true,
			Seconds:  &sec,
			Text:     body,
		}},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	uitest.Click(t, tt, locales.ChatThinkingDoneIn(2))
	<-started
	if !tt.HasText(locales.ChatThinkingTranslating()) || !tt.HasText(body) {
		t.Fatalf("翻译中应展示轻量状态且保留原文可读：%q", tt.Texts())
	}

	// 反复重排、缩放与刷新不应重入发起第二次请求。
	for range 5 {
		tester.Refresh(tt)
	}
	tt.Resize(640, 500)
	tt.Frame()
	if calls.Load() != 1 {
		t.Fatalf("展开重排应幂等防重入（仅 1 次请求），实际 %d 次", calls.Load())
	}

	// 模拟切换会话取消等待：底层 ctx 应立刻收到取消，且不记为 failed 态。
	ch.CancelThinkingTranslations()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("切换会话调用 CancelThinkingTranslations 未取消在途翻译请求")
	}
	ch.thinkingTranslateStore().WaitPending()
	if st, _ := ch.thinkingTranslateStore().Lookup(cfg, "zh-Hans", body); st != ThinkingTranslateIdle {
		t.Fatalf("切换会话取消后不应污染为 failed 态，实际 %v", st)
	}
}

func TestThinkingTranslateFailureSilentFallbackRetryAndNoAutoRetry(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-1",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	var calls atomic.Int32
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, _ string, manual bool) (ThinkingTranslateResult, error) {
		n := calls.Add(1)
		if n == 1 {
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusError, Reason: "upstream timeout"}, errors.New("boom")
		}
		if !manual {
			return ThinkingTranslateResult{}, errors.New("unexpected auto retry")
		}
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "重试成功译文：" + text}, nil
	}

	sec := 6
	body := "Checking silent fallback on error without auto retry."
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-fail",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-fail",
			Thinking: false,
			Live:     true,
			Seconds:  &sec,
			Text:     body,
		}},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	uitest.Click(t, tt, locales.ChatThinkingDoneIn(6))
	waitCond(t, tt, func() bool { return tt.HasText(locales.CommonRetry()) }, "失败后应显示「重试」按钮")
	if !tt.HasText(body) || tt.HasText("upstream timeout") || tt.HasText("boom") {
		t.Fatalf("失败应静默回退原文且不露出原始报错：%q", tt.Texts())
	}

	// 收起再展开、多次刷新都不应自动重试。
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(6))
	tt.Frame()
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(6))
	for range 3 {
		tester.Refresh(tt)
	}
	if calls.Load() != 1 {
		t.Fatalf("失败后严禁自动重试，实际调用 %d 次", calls.Load())
	}

	// 点击「重试」按钮触发 manual=true 并成功展示译文。
	uitest.Click(t, tt, locales.CommonRetry())
	waitCond(t, tt, func() bool { return tt.HasText("重试成功译文：" + body) }, "手动点击重试未恢复译文")
	if calls.Load() != 2 {
		t.Fatalf("手动重试后总调用应为 2 次，实际 %d 次", calls.Load())
	}
}

func TestThinkingTranslateInvalidateOnLocaleConfigAndKeyRevChange(t *testing.T) {
	shared := NewThinkingTranslateStore(32, 1<<20)
	ch := New()
	ch.ThinkingTranslations = shared

	var cfgMu sync.Mutex
	cfg := ThinkingTranslateConfig{
		Backend: "dev-1",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "model-a",
		KeyRev:  1,
	}
	getCfg := func() ThinkingTranslateConfig {
		cfgMu.Lock()
		defer cfgMu.Unlock()
		return cfg
	}
	setCfg := func(next ThinkingTranslateConfig) {
		cfgMu.Lock()
		cfg = next
		cfgMu.Unlock()
	}

	var calls atomic.Int32
	var failStepB atomic.Bool
	failStepB.Store(true)

	ch.ThinkingTranslateConfig = getCfg
	ch.TranslateThinking = func(_ context.Context, text, lang string, _ bool) (ThinkingTranslateResult, error) {
		calls.Add(1)
		if text == "step-b-body" && failStepB.Load() {
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusError}, nil
		}
		c := getCfg()
		return ThinkingTranslateResult{
			Status:      ThinkingTranslateStatusTranslated,
			Translation: lang + "|" + c.Model + "|" + text,
		}, nil
	}

	secA, secB := 2, 4
	ch.SetItems([]items.Item{
		{
			Kind: items.Work,
			ID:   "w-a",
			Steps: []items.Step{{
				Kind:    items.Thinking,
				ID:      "th-a",
				Live:    true,
				Seconds: &secA,
				Text:    "step-a-body",
			}},
		},
		{
			Kind: items.Work,
			ID:   "w-b",
			Steps: []items.Step{{
				Kind:    items.Thinking,
				ID:      "th-b",
				Live:    true,
				Seconds: &secB,
				Text:    "step-b-body",
			}},
		},
	})

	tt := newTester(t, ch, 800, 800, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	// 展开 A（成功）与 B（失败）。
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(2))
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(4))
	waitCond(t, tt, func() bool {
		return tt.HasText("zh-Hans|model-a|step-a-body") && tt.HasText(locales.CommonRetry())
	}, "A 应翻译成功且 B 应进入失败重试态")
	callsAfterInitial := calls.Load()

	// 1. 仅轮换 KeyRev（1 -> 2）：A 译文保留零重发，B 失败态清除并自动重翻成功。
	failStepB.Store(false)
	next := getCfg()
	next.KeyRev = 2
	setCfg(next)
	tester.Refresh(tt)
	waitCond(t, tt, func() bool { return tt.HasText("zh-Hans|model-a|step-b-body") }, "KeyRev 轮换后 B 失败态应失效并重新翻译成功")
	if got := calls.Load() - callsAfterInitial; got != 1 {
		t.Fatalf("仅 KeyRev 轮换时 A 应命中已有译文、仅 B 重发 1 次请求，实际新增 %d 次", got)
	}

	// 2. 切换界面语言（zh-Hans -> en）：按新语言重新翻译。
	tt.SetLocale("en")
	tt.Frame()
	waitCond(t, tt, func() bool {
		return tt.HasText("en|model-a|step-a-body") && tt.HasText("en|model-a|step-b-body")
	}, "切换界面语言后应失效旧语言译文并按新语言重翻")

	// 3. 修改 Model（model-a -> model-b）：清旧译文并按新模型重翻。
	next = getCfg()
	next.Model = "model-b"
	setCfg(next)
	tester.Refresh(tt)
	waitCond(t, tt, func() bool {
		return tt.HasText("en|model-b|step-a-body") && tt.HasText("en|model-b|step-b-body")
	}, "修改 Model 后应失效旧译文并按新模型重翻")
}

func TestThinkingTranslateSkippedAllowsManualOverrideAndFixtureLivePassThrough(t *testing.T) {
	// 1. 校验 helper/testdata/transcript 夹具中 live-stream / interrupted 实时思考步 Live=true，history 思考步 Live=false。
	fixtures := helperFixtures(t)
	findLive := func(name string) (hasLive, hasHist bool) {
		for _, it := range fixtures[name] {
			for _, s := range it.Steps {
				if s.Kind == items.Thinking {
					if s.Live {
						hasLive = true
					} else {
						hasHist = true
					}
				}
			}
		}
		return hasLive, hasHist
	}
	if live, _ := findLive("live-stream"); !live {
		t.Fatal("live-stream 夹具应包含 Live=true 的思考步")
	}
	if live, _ := findLive("interrupted"); !live {
		t.Fatal("interrupted 夹具应包含 Live=true 的思考步")
	}
	if live, hist := findLive("history"); live || !hist {
		t.Fatalf("history 夹具思考步应全为 Live=false：hasLive=%v hasHist=%v", live, hist)
	}

	// 2. 自动翻译返回 skipped 时停止自动重发，展示「翻译」按钮供手动 manual=true 绕过语种预判。
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-1",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	var calls atomic.Int32
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, _ string, manual bool) (ThinkingTranslateResult, error) {
		calls.Add(1)
		if !manual {
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusSkipped}, nil
		}
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "手动强翻：" + text}, nil
	}

	sec := 2
	body := "Short or mixed thinking text."
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-skip",
		Steps: []items.Step{{
			Kind:    items.Thinking,
			ID:      "th-skip",
			Live:    true,
			Seconds: &sec,
			Text:    body,
		}},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	uitest.Click(t, tt, locales.ChatThinkingDoneIn(2))
	waitCond(t, tt, func() bool { return tt.HasText(locales.ChatThinkingTranslate()) && calls.Load() == 1 }, "skipped 后应展示「翻译」按钮")
	tester.Refresh(tt)
	if calls.Load() != 1 {
		t.Fatalf("skipped 后重排不应自动重发，实际调用 %d 次", calls.Load())
	}

	uitest.Click(t, tt, locales.ChatThinkingTranslate())
	waitCond(t, tt, func() bool { return tt.HasText("手动强翻：" + body) }, "手动点击「翻译」应绕过 skipped 并展示译文")
	if calls.Load() != 2 {
		t.Fatalf("手动补翻后总调用应为 2 次，实际 %d 次", calls.Load())
	}
}
