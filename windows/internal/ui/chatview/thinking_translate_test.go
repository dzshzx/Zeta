package chatview

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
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
	// 1. 默认上限 2048 条 / 4 MiB（与 helper/thinktranslate 对齐）。
	def := NewThinkingTranslateStore(0, 0)
	if def.MaxEntries() != 2048 || def.MaxBytes() != 4<<20 {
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

	// 1. 折叠态零请求：已结束思考仅展示完成标题，进行中思考在标题展示纯原文动态预览。
	mu.Lock()
	gotCalls := len(calls)
	mu.Unlock()
	if gotCalls != 0 {
		t.Fatalf("折叠态不应触发任何翻译请求，实际触发 %d 次", gotCalls)
	}
	if tt.HasText(liveText) || tt.HasText(histText) || !tt.HasText(runningText) {
		t.Fatalf("折叠态应仅展示进行中思考的纯原文动态预览：%q", tt.Texts())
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

	// 5. 进行中的思考步展开：仅未闭合尾段时不发请求（零浪费）。
	uitest.Click(t, tt, runningText)
	tt.Frame()
	mu.Lock()
	gotCalls = len(calls)
	mu.Unlock()
	if gotCalls != 2 {
		t.Fatalf("仅含未闭合尾段的进行中思考步展开不应触发翻译，实际调用 %d 次", gotCalls)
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

// C6: 返回 disabled、非本地 context.Canceled 或单条译文超 maxBytes 时，
// 实时思考步仅请求 1 次绝不陷入无限重试；且 Enabled false->true 后可重新自动翻译。
func TestThinkingTranslateTerminalStatesPreventRetryStormAndReenable(t *testing.T) {
	store := NewThinkingTranslateStore(8, 16)
	var cfgMu sync.Mutex
	cfg := ThinkingTranslateConfig{
		Backend: "dev-c6",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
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
	mode := "disabled"
	ch := New()
	ch.ThinkingTranslations = store
	ch.ThinkingTranslateConfig = getCfg
	ch.TranslateThinking = func(_ context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		calls.Add(1)
		switch mode {
		case "disabled":
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusDisabled}, nil
		case "canceled":
			return ThinkingTranslateResult{}, context.Canceled
		case "oversize":
			return ThinkingTranslateResult{
				Status:      ThinkingTranslateStatusTranslated,
				Translation: "123456789012345678901234567890", // > 16B
			}, nil
		default:
			return ThinkingTranslateResult{
				Status:      ThinkingTranslateStatusTranslated,
				Translation: "ok:" + text[5:6],
			}, nil
		}
	}

	sec1, sec2, sec3 := 1, 2, 3
	ch.SetItems([]items.Item{
		{
			Kind:  items.Work,
			ID:    "w-c6-dis",
			Steps: []items.Step{{Kind: items.Thinking, ID: "th-dis", Live: true, Seconds: &sec1, Text: "step-disabled-body"}},
		},
		{
			Kind:  items.Work,
			ID:    "w-c6-can",
			Steps: []items.Step{{Kind: items.Thinking, ID: "th-can", Live: true, Seconds: &sec2, Text: "step-canceled-body"}},
		},
		{
			Kind:  items.Work,
			ID:    "w-c6-big",
			Steps: []items.Step{{Kind: items.Thinking, ID: "th-big", Live: true, Seconds: &sec3, Text: "step-oversize-body"}},
		},
	})
	tt := newTester(t, ch, 800, 900, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	// 1. disabled 仅请求 1 次，多次刷新不重试。
	mode = "disabled"
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(1))
	waitCond(t, tt, func() bool { return calls.Load() >= 1 }, "disabled 场景未触发首轮请求")
	for range 5 {
		tester.Refresh(tt)
	}
	time.Sleep(30 * time.Millisecond)
	tt.Frame()
	if got := calls.Load(); got != 1 {
		t.Fatalf("disabled 场景应仅请求 1 次，实际 %d 次", got)
	}
	if st, _ := store.Lookup(getCfg(), "zh-Hans", "step-disabled-body"); st != ThinkingTranslateSkipped {
		t.Fatalf("disabled 场景应落为 Skipped 终态，实际 %v", st)
	}

	// 2. 非本地 context.Canceled 仅请求 1 次并落为 Failed 终态。
	mode = "canceled"
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(2))
	waitCond(t, tt, func() bool { return calls.Load() >= 2 }, "canceled 场景未触发首轮请求")
	for range 5 {
		tester.Refresh(tt)
	}
	time.Sleep(30 * time.Millisecond)
	tt.Frame()
	if got := calls.Load(); got != 2 {
		t.Fatalf("非本地 context.Canceled 应仅请求 1 次，实际 %d 次", got)
	}
	if st, _ := store.Lookup(getCfg(), "zh-Hans", "step-canceled-body"); st != ThinkingTranslateFailed {
		t.Fatalf("非本地 context.Canceled 应落为 Failed 终态，实际 %v", st)
	}

	// 3. 单条译文超 maxBytes 仅请求 1 次并落为 Skipped 终态。
	mode = "oversize"
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(3))
	waitCond(t, tt, func() bool { return calls.Load() >= 3 }, "oversize 场景未触发首轮请求")
	for range 5 {
		tester.Refresh(tt)
	}
	time.Sleep(30 * time.Millisecond)
	tt.Frame()
	if got := calls.Load(); got != 3 {
		t.Fatalf("超 maxBytes 译文应仅请求 1 次，实际 %d 次", got)
	}
	if st, _ := store.Lookup(getCfg(), "zh-Hans", "step-oversize-body"); st != ThinkingTranslateSkipped {
		t.Fatalf("超 maxBytes 译文应落为 Skipped 终态，实际 %v", st)
	}

	// 4. Enabled: true -> false -> true 后，attempts 应被清理，可重新自动翻译。
	mode = "ok"
	off := getCfg()
	off.Enabled = false
	setCfg(off)
	tester.Refresh(tt)
	on := getCfg()
	on.Enabled = true
	setCfg(on)
	tester.Refresh(tt)
	waitCond(t, tt, func() bool {
		return tt.HasText("ok:d")
	}, "Enabled false->true 后 disabled 步应清理 attempts 并重新自动翻译")
}

// C7: 同一 owner 取消旧 waitCtx 后在异步清理完成前立即用新 waitCtx 重调 Start，
// 底层在途请求不被误杀且新 onDone 准确回调。
func TestThinkingTranslateStoreReattachSameOwnerReplacesCanceledWaiter(t *testing.T) {
	store := NewThinkingTranslateStore(8, 1<<20)
	cfg := ThinkingTranslateConfig{
		Backend: "dev-c7",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var canceled atomic.Bool
	var calls atomic.Int32
	call := func(ctx context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		calls.Add(1)
		started <- struct{}{}
		select {
		case <-ctx.Done():
			canceled.Store(true)
			return ThinkingTranslateResult{}, ctx.Err()
		case <-release:
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "done:" + text}, nil
		}
	}

	const owner = uint64(999)
	ctx1, cancel1 := context.WithCancel(context.Background())
	var oldCalled atomic.Bool
	if !store.Start(ctx1, owner, cfg, "zh-Hans", "reattach-text", false, call, func() { oldCalled.Store(true) }) {
		t.Fatal("首次 Start 应进入在途状态")
	}
	<-started

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	newDone := make(chan struct{}, 1)
	normCfg := cfg.normalized()
	_, attemptKey := makeThinkingTranslateKeys(normCfg, "zh-Hans", "reattach-text")
	store.mu.Lock()
	cancel1()
	flight, startedNew := store.startLocked(ctx2, owner, normCfg, attemptKey, false, func() {
		select {
		case newDone <- struct{}{}:
		default:
		}
	})
	store.mu.Unlock()
	if !startedNew || flight != nil {
		t.Fatalf("取消后重挂应复用现有在途请求：started=%v newFlight=%v", startedNew, flight != nil)
	}

	time.Sleep(40 * time.Millisecond)
	if canceled.Load() {
		t.Fatal("同一 owner 立即重挂新 waitCtx 后，底层在途请求不应被旧 AfterFunc 误杀")
	}
	close(release)
	store.WaitPending()

	select {
	case <-newDone:
	default:
		t.Fatal("新挂载的 onDone 回调未被触发")
	}
	if oldCalled.Load() {
		t.Fatal("已被替换的旧 waiter 回调不应被触发")
	}
	if calls.Load() != 1 {
		t.Fatalf("应仅发起 1 次底层请求，实际 %d 次", calls.Load())
	}
	if st, tr := store.Lookup(cfg, "zh-Hans", "reattach-text"); st != ThinkingTranslateTranslated || tr != "done:reattach-text" {
		t.Fatalf("完成后应命中译文：st=%v tr=%q", st, tr)
	}
}

// C8: 视图 A 发起在途翻译、视图 B 展开同一思考块看到 Pending 后，视图 A 取消等待，
// 底层请求不取消且完成后视图 B 正常收到刷新并展示译文。
func TestThinkingTranslatePendingViewAttachesWaiterAndSurvivesInitiatorCancel(t *testing.T) {
	shared := NewThinkingTranslateStore(16, 1<<20)
	cfg := ThinkingTranslateConfig{
		Backend: "dev-c8",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var canceled atomic.Bool
	var calls atomic.Int32
	call := func(ctx context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		calls.Add(1)
		started <- struct{}{}
		select {
		case <-ctx.Done():
			canceled.Store(true)
			return ThinkingTranslateResult{}, ctx.Err()
		case <-release:
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "共享译文:" + text}, nil
		}
	}

	sec := 4
	body := "Shared pending thought across two views."
	makeItems := func() []items.Item {
		return []items.Item{{
			Kind: items.Work,
			ID:   "w-shared",
			Steps: []items.Step{{
				Kind:    items.Thinking,
				ID:      "th-shared",
				Live:    true,
				Seconds: &sec,
				Text:    body,
			}},
		}}
	}

	chA := New()
	chA.ThinkingTranslations = shared
	chA.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	chA.TranslateThinking = call
	chA.SetItems(makeItems())

	chB := New()
	chB.ThinkingTranslations = shared
	chB.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	chB.TranslateThinking = call
	chB.SetItems(makeItems())

	ttA := newTester(t, chA, 800, 600, false)
	ttA.SetLocale("zh-Hans")
	t.Cleanup(func() { ttA.SetLocale("") })
	ttA.Frame()

	ttB := newTester(t, chB, 800, 600, false)
	ttB.SetLocale("zh-Hans")
	t.Cleanup(func() { ttB.SetLocale("") })
	ttB.Frame()

	// 视图 A 展开触发翻译。
	uitest.Click(t, ttA, locales.ChatThinkingDoneIn(4))
	<-started

	// 视图 B 展开同一思考块，看到 Pending 并应挂上自己的 waiter。
	uitest.Click(t, ttB, locales.ChatThinkingDoneIn(4))
	ttB.Frame()
	if !ttB.HasText(locales.ChatThinkingTranslating()) {
		t.Fatalf("视图 B 应展示翻译中状态：%q", ttB.Texts())
	}

	// 视图 A 取消等待，共享在途请求不应被取消。
	chA.CancelThinkingTranslations()
	time.Sleep(40 * time.Millisecond)
	if canceled.Load() {
		t.Fatal("视图 A 取消等待不应连坐取消已展开的视图 B 共享请求")
	}

	close(release)
	shared.WaitPending()
	waitCond(t, ttB, func() bool { return ttB.HasText("共享译文:" + body) }, "视图 B 在发起方取消后未收到刷新并展示译文")
	if calls.Load() != 1 {
		t.Fatalf("应仅发起 1 次共享请求，实际 %d 次", calls.Load())
	}
}

func TestThinkingTranslateAttemptListNoStaleDuplicatesOnDeleteAndRetry(t *testing.T) {
	store := NewThinkingTranslateStore(8, 1<<20)
	mkKey := func(i int) thinkingTranslateAttemptKey {
		var hash [32]byte
		hash[0] = byte(i)
		hash[1] = byte(i >> 8)
		return thinkingTranslateAttemptKey{
			ThinkingTranslateKey: ThinkingTranslateKey{
				Backend:      "dev-w9",
				TargetLocale: "zh-Hans",
				BaseURL:      "https://api.example.com/v1",
				Model:        "m1",
				ContentHash:  hash,
			},
			KeyRev: 1,
		}
	}

	k0 := mkKey(0)
	store.mu.Lock()
	defer store.mu.Unlock()

	// 先写入 k0 并反复删除/重试，不应在 attemptOrd 中留下重复脏节点。
	store.setAttemptLocked(k0, ThinkingTranslateFailed)
	for range 5 {
		store.deleteAttemptLocked(k0)
		if store.attemptOrd.Len() != len(store.attempts) {
			t.Fatalf("deleteAttemptLocked 后链表长度与 map 不一致：list=%d map=%d", store.attemptOrd.Len(), len(store.attempts))
		}
		store.setAttemptLocked(k0, ThinkingTranslateFailed)
	}
	if store.attemptOrd.Len() != 1 || len(store.attempts) != 1 {
		t.Fatalf("反复重试同一键不应产生重复记录：list=%d map=%d", store.attemptOrd.Len(), len(store.attempts))
	}

	// 填满上限前再插入 k1..k1022，然后更新 k0 使其移到队尾（最新）。
	for i := 1; i < maxThinkingTranslateAttempts; i++ {
		store.setAttemptLocked(mkKey(i), ThinkingTranslateFailed)
	}
	store.setAttemptLocked(k0, ThinkingTranslateSkipped)
	if store.attemptOrd.Len() != maxThinkingTranslateAttempts || len(store.attempts) != maxThinkingTranslateAttempts {
		t.Fatalf("写满上限后长度不对：list=%d map=%d want=%d", store.attemptOrd.Len(), len(store.attempts), maxThinkingTranslateAttempts)
	}

	// 再新增一条 k1024：应淘汰最旧的 k1，而不是被更新移至队尾的 k0。
	store.setAttemptLocked(mkKey(maxThinkingTranslateAttempts), ThinkingTranslateFailed)
	if store.attemptOrd.Len() != maxThinkingTranslateAttempts || len(store.attempts) != maxThinkingTranslateAttempts {
		t.Fatalf("淘汰后长度不对：list=%d map=%d want=%d", store.attemptOrd.Len(), len(store.attempts), maxThinkingTranslateAttempts)
	}
	if got := store.attemptStateLocked(mkKey(1)); got != ThinkingTranslateIdle {
		t.Fatalf("最旧的 k1 应被淘汰，实际 %v", got)
	}
	if got := store.attemptStateLocked(k0); got != ThinkingTranslateSkipped {
		t.Fatalf("更新/重试移至队尾的 k0 不应被提前淘汰，实际 %v", got)
	}
}

func makeProseParagraph(label string, minLen int) string {
	base := "Thinking paragraph " + label + " analyzing the streaming translation pipeline and prefix stability. "
	var out string
	for len(out) < minLen {
		out += base
	}
	return out[:minLen]
}

func TestThinkingTranslateReasoningEffortKeyAndInvalidation(t *testing.T) {
	store := NewThinkingTranslateStore(32, 1<<20)
	cfgA := ThinkingTranslateConfig{
		Backend:         "host-a",
		Enabled:         true,
		BaseURL:         "https://a.example/v1",
		Model:           "m1",
		ReasoningEffort: "low",
		KeyRev:          1,
	}
	cfgB := ThinkingTranslateConfig{
		Backend:         "host-b",
		Enabled:         true,
		BaseURL:         "https://b.example/v1",
		Model:           "m1",
		ReasoningEffort: "low",
		KeyRev:          1,
	}
	okCall := func(_ context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "tr:" + text}, nil
	}
	store.Start(context.Background(), 1, cfgA, "zh-Hans", "seg-effort", false, okCall, nil)
	store.Start(context.Background(), 1, cfgB, "zh-Hans", "seg-effort", false, okCall, nil)
	store.WaitPending()

	// 同主机变更 ReasoningEffort：应清 host-a 译文并保留 host-b。
	cfgANone := cfgA
	cfgANone.ReasoningEffort = "none"
	if st, _ := store.Lookup(cfgANone, "zh-Hans", "seg-effort"); st != ThinkingTranslateIdle {
		t.Fatalf("ReasoningEffort 变更后 host-a 旧译文应清空，实际 %v", st)
	}
	if st, tr := store.Lookup(cfgB, "zh-Hans", "seg-effort"); st != ThinkingTranslateTranslated || tr != "tr:seg-effort" {
		t.Fatalf("host-a 变更 ReasoningEffort 不应影响 host-b 缓存：st=%v tr=%q", st, tr)
	}

	// 变更 ReasoningEffort 应取消在途请求。
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	store.Start(context.Background(), 2, cfgANone, "zh-Hans", "seg-inflight", false, func(ctx context.Context, _, _ string, _ bool) (ThinkingTranslateResult, error) {
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return ThinkingTranslateResult{}, ctx.Err()
	}, nil)
	<-started
	cfgAHigh := cfgANone
	cfgAHigh.ReasoningEffort = "high"
	store.SyncConfig(cfgAHigh)
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("ReasoningEffort 变更后未取消该主机在途翻译请求")
	}
	store.WaitPending()

	// 仅轮换 KeyRev 不应丢弃同 ReasoningEffort 下的有效译文。
	store.Start(context.Background(), 3, cfgAHigh, "zh-Hans", "seg-keyrev", false, okCall, nil)
	store.WaitPending()
	cfgAHighKey2 := cfgAHigh
	cfgAHighKey2.KeyRev = 2
	if st, tr := store.Lookup(cfgAHighKey2, "zh-Hans", "seg-keyrev"); st != ThinkingTranslateTranslated || tr != "tr:seg-keyrev" {
		t.Fatalf("仅 KeyRev 轮换不应丢弃有效译文：st=%v tr=%q", st, tr)
	}
}

func TestThinkingTranslateStreamingSegmentedAndTransition(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-stream",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	var mu sync.Mutex
	calls := map[string]int{}
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		mu.Lock()
		calls[text]++
		mu.Unlock()
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "ZH:" + text[:18]}, nil
	}

	seg0 := makeProseParagraph("seg0", 200)
	fence := "```go\nfunc hello() { return }\n```"
	tail := "Still streaming final sentence without blank line"
	runningBody := seg0 + "\n\n" + fence + "\n\n" + tail

	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-stream",
		Steps: []items.Step{{
			Kind:     items.Thinking,
			ID:       "th-stream",
			Thinking: true,
			Live:     true,
			Text:     runningBody,
		}},
	}})
	tt := newTester(t, ch, 800, 900, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	// 折叠态零请求，且 LivePreview 保持纯原文。
	if !tt.HasText(tail) {
		t.Fatalf("折叠态运行中思考步应展示纯原文 LivePreview：%q", tt.Texts())
	}
	mu.Lock()
	if len(calls) != 0 {
		t.Fatalf("折叠态运行中思考步不应触发任何请求，实际 %+v", calls)
	}
	mu.Unlock()

	// 展开运行中思考步：仅闭合正文段 seg0 触发翻译；围栏代码块与未闭合尾段保持原文且不发请求。
	uitest.Click(t, tt, tail)
	waitCond(t, tt, func() bool { return tt.HasText("ZH:" + seg0[:18]) }, "运行中思考步展开后未自动翻译已闭合首段")
	if !tt.HasText("func hello() { return }") || !tt.HasText(tail) {
		t.Fatalf("围栏代码块与未闭合尾段应原样保留：%q", tt.Texts())
	}
	mu.Lock()
	if calls[seg0] != 1 || calls[fence] != 0 || calls[tail] != 0 || len(calls) != 1 {
		t.Fatalf("运行中只应翻译闭合正文段 seg0，实际 calls=%+v", calls)
	}
	mu.Unlock()

	// 运行结束（running: true -> false）：seg0 命中缓存零重翻，围栏代码块仍直通，原尾段闭合后被翻译 1 次。
	sec := 4
	finishedTail := tail + " and now completed."
	finishedBody := seg0 + "\n\n" + fence + "\n\n" + finishedTail
	tester.Update(tt, func() {
		ch.SetItems([]items.Item{{
			Kind: items.Work,
			ID:   "w-stream",
			Steps: []items.Step{{
				Kind:     items.Thinking,
				ID:       "th-stream",
				Thinking: false,
				Live:     true,
				Seconds:  &sec,
				Text:     finishedBody,
			}},
		}})
	})
	waitCond(t, tt, func() bool { return tt.HasText("ZH:" + finishedTail[:18]) }, "结束后原未闭合尾段未自动翻译")
	mu.Lock()
	if calls[seg0] != 1 || calls[fence] != 0 || calls[finishedTail] != 1 || len(calls) != 2 {
		t.Fatalf("running->finished 转换不应重翻 seg0 且不应翻译围栏块，实际 calls=%+v", calls)
	}
	mu.Unlock()
}

func TestThinkingTranslateMaxTwoConcurrentAndCancelQueue(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-conc",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	var curInFlight, maxInFlight, totalCalls atomic.Int32
	gate := make(chan struct{})
	started := make(chan string, 10)
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(ctx context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		cur := curInFlight.Add(1)
		defer curInFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		totalCalls.Add(1)
		started <- text[:22]
		select {
		case <-ctx.Done():
			return ThinkingTranslateResult{}, ctx.Err()
		case <-gate:
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "T:" + text[:22]}, nil
		}
	}

	// 用围栏代码块分隔出 5 个独立闭合正文段。
	fence := "```txt\ncode\n```"
	segs := []string{
		makeProseParagraph("c0", 200),
		makeProseParagraph("c1", 200),
		makeProseParagraph("c2", 200),
		makeProseParagraph("c3", 200),
		makeProseParagraph("c4", 200),
	}
	body := segs[0] + "\n\n" + fence + "\n\n" + segs[1] + "\n\n" + fence + "\n\n" + segs[2] + "\n\n" + fence + "\n\n" + segs[3] + "\n\n" + fence + "\n\n" + segs[4]
	sec := 8
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-conc",
		Steps: []items.Step{{
			Kind:    items.Thinking,
			ID:      "th-conc",
			Live:    true,
			Seconds: &sec,
			Text:    body,
		}},
	}})
	tt := newTester(t, ch, 800, 900, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	uitest.Click(t, tt, locales.ChatThinkingDoneIn(8))
	// 等待首批并发启动，确认最多并发 2 段且按自上而下顺序。
	<-started
	<-started
	time.Sleep(30 * time.Millisecond)
	tt.Frame()
	if got := maxInFlight.Load(); got > 2 {
		t.Fatalf("单思考块最多允许并发 2 段，实际 maxInFlight=%d", got)
	}
	if got := totalCalls.Load(); got != 2 {
		t.Fatalf("首批应只发出 2 段请求，实际 %d", got)
	}

	// 取消后放行 gate：后续 3 段队列不得再被派发。
	ch.CancelThinkingTranslations()
	close(gate)
	ch.thinkingTranslateStore().WaitPending()
	tester.Refresh(tt)
	time.Sleep(30 * time.Millisecond)
	tt.Frame()
	if got := totalCalls.Load(); got != 2 {
		t.Fatalf("CancelThinkingTranslations 后不应再派发后续段队列，实际总调用 %d", got)
	}
}

func TestThinkingTranslateAutoBudget24kAndContinueButton(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-budget",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	var mu sync.Mutex
	var autoTexts, manualTexts []string
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, _ string, manual bool) (ThinkingTranslateResult, error) {
		mu.Lock()
		if manual {
			manualTexts = append(manualTexts, text[:24])
		} else {
			autoTexts = append(autoTexts, text[:24])
		}
		mu.Unlock()
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "B:" + text[:24]}, nil
	}

	// 构造总长度超过 24,000 runes 的实时思考块（16 个 ~1600 runes 段落，约 25,600 runes）。
	fence := "```txt\nsep\n```"
	parts := make([]string, 0, 16)
	for i := range 16 {
		parts = append(parts, makeProseParagraph("p"+string(rune('A'+i)), 1600))
	}
	var body string
	for i, p := range parts {
		if i > 0 {
			body += "\n\n" + fence + "\n\n"
		}
		body += p
	}

	sec := 12
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-budget",
		Steps: []items.Step{{
			Kind:    items.Thinking,
			ID:      "th-budget",
			Live:    true,
			Seconds: &sec,
			Text:    body,
		}},
	}})
	tt := newTester(t, ch, 800, 900, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	uitest.Click(t, tt, locales.ChatThinkingDoneIn(12))
	// 15 * 1600 = 24000 正好触顶，第 16 段超出预算 -> 应出现「继续翻译」按钮且第 16 段仍为原文。
	waitCond(t, tt, func() bool { return tt.HasText(locales.ChatThinkingContinueTranslate()) }, "超过 24k 自动预算后应展示「继续翻译」按钮")
	mu.Lock()
	autoCount := len(autoTexts)
	mu.Unlock()
	if autoCount != 15 {
		t.Fatalf("24k 自动预算应恰好自动翻译前 15 段（24,000 runes），实际 %d 段", autoCount)
	}
	if tt.HasText("B:"+parts[15][:24]) || !tt.HasText(parts[15][:24]) {
		t.Fatalf("超预算的第 16 段应保持原文：%q", tt.Texts())
	}

	// 点击「继续翻译」以 manual=true 续翻第 16 段，完成后变为「原文」切换按钮。
	uitest.Click(t, tt, locales.ChatThinkingContinueTranslate())
	waitCond(t, tt, func() bool {
		return tt.HasText("B:"+parts[15][:24]) && tt.HasText(locales.ChatThinkingShowOriginal())
	}, "点击「继续翻译」后未续翻剩余段并切换为「原文」按钮")
	mu.Lock()
	if len(manualTexts) != 1 {
		t.Fatalf("继续翻译应仅以 manual=true 请求剩余 1 段，实际 %+v", manualTexts)
	}
	mu.Unlock()
}

func TestThinkingTranslatePartialFailureRetryOnlyFailedAndButtonPriority(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-prio",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	fence := "```txt\nsep\n```"
	seg0 := makeProseParagraph("ok0", 1600)
	seg1 := makeProseParagraph("fl1", 1600)
	var parts []string
	parts = append(parts, seg0, seg1)
	for i := range 14 {
		parts = append(parts, makeProseParagraph("bk"+string(rune('A'+i)), 1600))
	}
	var body string
	for i, p := range parts {
		if i > 0 {
			body += "\n\n" + fence + "\n\n"
		}
		body += p
	}

	var mu sync.Mutex
	calls := map[string]int{}
	var failSeg1 atomic.Bool
	failSeg1.Store(true)
	gate := make(chan struct{})
	started := make(chan struct{}, 20)
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		key := text[:24]
		mu.Lock()
		calls[key]++
		mu.Unlock()
		started <- struct{}{}
		<-gate
		if text == seg1 && failSeg1.Load() {
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusError}, nil
		}
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "P:" + key}, nil
	}

	sec := 9
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-prio",
		Steps: []items.Step{{
			Kind:    items.Thinking,
			ID:      "th-prio",
			Live:    true,
			Seconds: &sec,
			Text:    body,
		}},
	}})
	tt := newTester(t, ch, 800, 900, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	hasExactText := func(want string) bool {
		for _, txt := range tt.Texts() {
			if txt == want {
				return true
			}
		}
		return false
	}

	// 1. 在途态：仅显示「正在翻译…」，绝不同时出现重试/继续翻译/原文/翻译按钮。
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(9))
	<-started
	tt.Frame()
	if !hasExactText(locales.ChatThinkingTranslating()) ||
		hasExactText(locales.CommonRetry()) ||
		hasExactText(locales.ChatThinkingContinueTranslate()) ||
		hasExactText(locales.ChatThinkingShowOriginal()) ||
		hasExactText(locales.ChatThinkingTranslate()) {
		t.Fatalf("在途态应严格仅显示「正在翻译…」：%q", tt.Texts())
	}

	// 2. 放行 gate：前 15 段完成（seg1 失败、其余成功），第 16 段超预算。
	// 优先级：重试 > 继续翻译 > 原文/译文 > 翻译 -> 必须仅显示「重试」！
	close(gate)
	waitCond(t, tt, func() bool { return hasExactText(locales.CommonRetry()) }, "存在失败段且无在途时应显示「重试」")
	if hasExactText(locales.ChatThinkingTranslating()) ||
		hasExactText(locales.ChatThinkingContinueTranslate()) ||
		hasExactText(locales.ChatThinkingShowOriginal()) ||
		hasExactText(locales.ChatThinkingTranslate()) {
		t.Fatalf("失败态应严格仅显示「重试」：%q", tt.Texts())
	}
	// seg0 译文保留，seg1 保留原文。
	if !tt.HasText("P:"+seg0[:24]) || !tt.HasText(seg1[:24]) {
		t.Fatalf("部分失败应保留成功段译文且失败段回退原文：%q", tt.Texts())
	}

	// 3. 点击「重试」：仅补翻 seg1（绝不重翻 seg0，也不提前翻超预算的第 16 段）。
	failSeg1.Store(false)
	uitest.Click(t, tt, locales.CommonRetry())
	waitCond(t, tt, func() bool { return hasExactText(locales.ChatThinkingContinueTranslate()) }, "失败段重试成功后仍有超预算段应显示「继续翻译」")
	mu.Lock()
	if calls[seg0[:24]] != 1 || calls[seg1[:24]] != 2 || calls[parts[15][:24]] != 0 {
		t.Fatalf("重试应仅补翻失败段 seg1：calls=%+v", calls)
	}
	mu.Unlock()
	if hasExactText(locales.ChatThinkingTranslating()) ||
		hasExactText(locales.CommonRetry()) ||
		hasExactText(locales.ChatThinkingShowOriginal()) ||
		hasExactText(locales.ChatThinkingTranslate()) {
		t.Fatalf("超预算态应严格仅显示「继续翻译」：%q", tt.Texts())
	}

	// 4. 点击「继续翻译」续翻第 16 段后，应严格仅显示「原文」。
	uitest.Click(t, tt, locales.ChatThinkingContinueTranslate())
	waitCond(t, tt, func() bool { return hasExactText(locales.ChatThinkingShowOriginal()) }, "全部完成后应显示「原文」")
	if hasExactText(locales.ChatThinkingTranslating()) ||
		hasExactText(locales.CommonRetry()) ||
		hasExactText(locales.ChatThinkingContinueTranslate()) ||
		hasExactText(locales.ChatThinkingTranslate()) {
		t.Fatalf("已译态应严格仅显示「原文」：%q", tt.Texts())
	}
}

func TestThinkingTranslateHistoricalInterruptedShowsContinueAndFinishesRemaining(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-hist-resume",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	fence := "```txt\nsep\n```"
	seg0 := makeProseParagraph("h0", 200)
	seg1 := makeProseParagraph("h1", 200)
	seg2 := makeProseParagraph("h2", 200)
	seg3 := makeProseParagraph("h3", 200)
	body := seg0 + "\n\n" + fence + "\n\n" + seg1 + "\n\n" + fence + "\n\n" + seg2 + "\n\n" + fence + "\n\n" + seg3

	var mu sync.Mutex
	calls := map[string]int{}
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, _ string, manual bool) (ThinkingTranslateResult, error) {
		if !manual {
			return ThinkingTranslateResult{}, errors.New("unexpected auto translate on historical step")
		}
		key := text[:24]
		mu.Lock()
		calls[key]++
		mu.Unlock()
		return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "H:" + key}, nil
	}

	// 预先模拟前 2 段已译出写入共享 store（例如手动翻译到一半被切会话中断），后 2 段仍处于 Idle 且全部在 24k 预算内。
	store := ch.thinkingTranslateStore()
	store.Start(context.Background(), 99, cfg, "zh-Hans", seg0, true, ch.TranslateThinking, nil)
	store.Start(context.Background(), 99, cfg, "zh-Hans", seg1, true, ch.TranslateThinking, nil)
	store.WaitPending()

	sec := 7
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-hist-resume",
		Steps: []items.Step{{
			Kind:    items.Thinking,
			ID:      "th-hist-resume",
			Live:    false,
			Seconds: &sec,
			Text:    body,
		}},
	}})
	tt := newTester(t, ch, 800, 900, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	// 展开该历史步：前 2 段展示缓存译文，后 2 段仍为原文，按钮必须显示「继续翻译」而非「原文」。
	uitest.Click(t, tt, locales.ChatThinkingDoneIn(7))
	tt.Frame()
	if !tt.HasText("H:"+seg0[:24]) || !tt.HasText("H:"+seg1[:24]) {
		t.Fatalf("历史步已译前两段应展示缓存译文：%q", tt.Texts())
	}
	if !tt.HasText(seg2[:24]) || !tt.HasText(seg3[:24]) {
		t.Fatalf("历史步未译后两段应保留原文：%q", tt.Texts())
	}
	if !tt.HasText(locales.ChatThinkingContinueTranslate()) {
		t.Fatalf("历史多段思考步部分已译且仍有 Idle 段时应显示「继续翻译」，实际文本：%q", tt.Texts())
	}

	// 点击「继续翻译」：仅续翻后 2 段（前 2 段命中缓存不重发），完成后切换为「原文」。
	uitest.Click(t, tt, locales.ChatThinkingContinueTranslate())
	waitCond(t, tt, func() bool {
		return tt.HasText("H:"+seg2[:24]) && tt.HasText("H:"+seg3[:24]) && tt.HasText(locales.ChatThinkingShowOriginal())
	}, "点击「继续翻译」后未续翻历史步剩余段并切换为「原文」")
	mu.Lock()
	defer mu.Unlock()
	if calls[seg0[:24]] != 1 || calls[seg1[:24]] != 1 || calls[seg2[:24]] != 1 || calls[seg3[:24]] != 1 {
		t.Fatalf("每段应恰好请求 1 次（不重翻缓存段）：calls=%+v", calls)
	}
}

func TestThinkingTranslateControlInlineInHeaderAndHiddenWhenCollapsed(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-inline",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	const translatedBody = "同行内嵌布局译文内容。"
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(ctx context.Context, _, _ string, _ bool) (ThinkingTranslateResult, error) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return ThinkingTranslateResult{}, ctx.Err()
		case <-release:
			return ThinkingTranslateResult{
				Status:      ThinkingTranslateStatusTranslated,
				Translation: translatedBody,
			}, nil
		}
	}

	sec := 4
	const rawBody = "Inspect fold header geometry for inline translation toggle."
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-inline",
		Steps: []items.Step{{
			Kind:    items.Thinking,
			ID:      "th-inline",
			Live:    true,
			Seconds: &sec,
			Text:    rawBody,
		}},
	}})
	tt := newTester(t, ch, 800, 600, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	// 1. 折叠态不渲染任何翻译控件，且整行右侧空白仍属折叠触发区，点击即可展开。
	for _, hidden := range []string{
		locales.ChatThinkingTranslating(),
		locales.ChatThinkingShowOriginal(),
		locales.ChatThinkingShowTranslation(),
		locales.ChatThinkingTranslate(),
	} {
		if tt.HasText(hidden) {
			t.Fatalf("折叠态不应露出翻译控件 %q：%q", hidden, tt.Texts())
		}
	}
	headerText := locales.ChatThinkingDoneIn(4)
	collapsedTitle, ok := tt.Find(headerText)
	if !ok {
		t.Fatalf("找不到思考标题：%q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: 520, Y: collapsedTitle.Y + collapsedTitle.H/2})
	<-started
	tt.Frame()

	// 2. 在途态：「正在翻译…」与思考标题同行紧邻折角右侧，不再掉到标题下方的独立行。
	titleRect, ok := tt.Find(headerText)
	if !ok {
		t.Fatalf("展开后找不到思考标题：%q", tt.Texts())
	}
	pendingRect, ok := tt.Find(locales.ChatThinkingTranslating())
	if !ok {
		t.Fatalf("在途态缺少「%s」：%q", locales.ChatThinkingTranslating(), tt.Texts())
	}
	if !(pendingRect.Y < titleRect.Y+titleRect.H && titleRect.Y < pendingRect.Y+pendingRect.H) {
		t.Fatalf("加载态文案应与思考标题同行：title=%v pending=%v", titleRect, pendingRect)
	}
	if abs((pendingRect.Y+pendingRect.H/2)-(titleRect.Y+titleRect.H/2)) > 1.5 {
		t.Fatalf("加载态文案中线未对齐思考标题：title=%v pending=%v", titleRect, pendingRect)
	}
	if pendingRect.X < titleRect.X+titleRect.W || pendingRect.X-(titleRect.X+titleRect.W) > 48 {
		t.Fatalf("加载态文案应紧邻标题折角右侧（而非推到远右端）：title=%v pending=%v", titleRect, pendingRect)
	}

	// 3. 翻译完成：「原文」保持同一水平左缘（零横跳），正文紧接标题行下方且左缘对齐标题文字。
	close(release)
	waitCond(t, tt, func() bool { return tt.HasText(translatedBody) }, "译文未渲染")
	origRect, ok := tt.Find(locales.ChatThinkingShowOriginal())
	if !ok {
		t.Fatalf("完成后缺少「原文」按钮：%q", tt.Texts())
	}
	bodyRect, ok := tt.Find(translatedBody)
	if !ok {
		t.Fatalf("找不到译文正文：%q", tt.Texts())
	}
	if !(origRect.Y < titleRect.Y+titleRect.H && titleRect.Y < origRect.Y+origRect.H) {
		t.Fatalf("「原文」按钮应与思考标题同行：title=%v orig=%v", titleRect, origRect)
	}
	if abs(origRect.X-pendingRect.X) > 0.5 {
		t.Fatalf("加载态切到可点态左缘发生横跳：pending.X=%v orig.X=%v", pendingRect.X, origRect.X)
	}
	if bodyRect.Y < titleRect.Y+titleRect.H {
		t.Fatalf("思考正文应直接位于标题行下方：title=%v body=%v", titleRect, bodyRect)
	}
	if abs(bodyRect.X-titleRect.X) > 0.5 {
		t.Fatalf("思考正文左缘 %v 未对齐标题文字左缘 %v", bodyRect.X, titleRect.X)
	}

	// 4. 点击「原文」仅切换原文/译文而不误收起；点击按钮右侧空白亦不误收起；点击左侧标题正常收起并隐藏控件。
	uitest.Click(t, tt, locales.ChatThinkingShowOriginal())
	tt.Frame()
	if !ch.open["step:th-inline"].Peek() || !tt.HasText(rawBody) || !tt.HasText(locales.ChatThinkingShowTranslation()) {
		t.Fatalf("点击「原文」不应误收起思考块：%q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: 620, Y: titleRect.Y + titleRect.H/2})
	tt.Frame()
	if !ch.open["step:th-inline"].Peek() {
		t.Fatal("展开态点击翻译控件右侧空白不应误收起思考块")
	}
	uitest.Click(t, tt, headerText)
	tt.Frame()
	if ch.open["step:th-inline"].Peek() || tt.HasText(locales.ChatThinkingShowOriginal()) || tt.HasText(locales.ChatThinkingShowTranslation()) {
		t.Fatalf("点击左侧标题收起后应隐藏译文切换控件：%q", tt.Texts())
	}
}

func TestThinkingTranslateLongEnglishHeaderWithTokensKeepsControlVisible(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-narrow-en",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, _, _ string, _ bool) (ThinkingTranslateResult, error) {
		return ThinkingTranslateResult{
			Status:      ThinkingTranslateStatusTranslated,
			Translation: "Translated long header thinking block.",
		}, nil
	}

	sec := 14
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-narrow-en",
		Steps: []items.Step{{
			Kind:          items.Thinking,
			ID:            "th-narrow-en",
			Live:          true,
			Seconds:       &sec,
			ThoughtTokens: 2400,
			Text:          "Original long English reasoning text.",
		}},
	}})
	// 352 DIP 是分栏模式下聊天区的最小保留宽度（见 docs/desktop.md）。
	const paneWidth = 352
	tt := newTester(t, ch, paneWidth, 600, false)
	tt.SetLocale("en")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	titleText := locales.In("en").ChatThinkingDoneIn(14) + " · " + locales.In("en").ChatThoughtTokens("2.4k")
	uitest.Click(t, tt, titleText)
	waitCond(t, tt, func() bool { return tt.HasText("Translated long header thinking block.") }, "英文长标题下未完成自动翻译")

	// 切换到原文以展示更长的 "Translation" 按钮文案，核对窄分栏下不裁切且同行可点。
	uitest.Click(t, tt, locales.In("en").ChatThinkingShowOriginal())
	tt.Frame()
	toggleBtn, ok := tt.AccessNamed(locales.In("en").ChatThinkingShowTranslation())
	if !ok {
		t.Fatalf("找不到 Translation 按钮：%q", tt.Texts())
	}
	if toggleBtn.Bounds.W <= 0 || toggleBtn.Bounds.X+toggleBtn.Bounds.W > paneWidth {
		t.Fatalf("窄分栏英文长标题下 Translation 按钮被挤出可视区：bounds=%+v paneWidth=%d", toggleBtn.Bounds, paneWidth)
	}
	uitest.Click(t, tt, locales.In("en").ChatThinkingShowTranslation())
	tt.Frame()
	if !tt.HasText("Translated long header thinking block.") {
		t.Fatalf("窄分栏下点击 Translation 未切回译文：%q", tt.Texts())
	}
}

func TestThinkingTranslateStickyHeaderToggleAndUniformSegmentSpacing(t *testing.T) {
	ch := New()
	ch.Top = 44
	cfg := ThinkingTranslateConfig{
		Backend: "dev-sticky",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	const (
		trSeg0  = "第一段已闭合译文：纵观各个模块可以发现整体架构具有连贯性。"
		trParaA = "第二段首句译文：在多传感器对数几率向量上拟合先验平衡校准。"
		trParaB = "第二段次句译文：直接在训练分割上拟合单调一维似然比校准器。"
	)
	seg0 := makeProseParagraph("seg0-long", 220)
	seg1 := "Paragraph A short.\n\nParagraph B short."
	tailFiller := strings.Repeat("\n\nFiller paragraph line for scrolling deep below sticky header. ", 24)

	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(_ context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		switch {
		case strings.HasPrefix(text, "Thinking paragraph seg0-long"):
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: trSeg0}, nil
		case strings.HasPrefix(text, "Paragraph A short."):
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: trParaA + "\n\n" + trParaB + tailFiller}, nil
		default:
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "译：" + text}, nil
		}
	}

	sec := 12
	ch.SetItems([]items.Item{
		{
			Kind: items.Work,
			ID:   "w-sticky",
			Steps: []items.Step{{
				Kind:    items.Thinking,
				ID:      "th-sticky",
				Live:    true,
				Seconds: &sec,
				Text:    seg0 + "\n\n" + seg1,
			}},
		},
		{Kind: items.Answer, ID: "a-after", Text: "后续回答。"},
	})
	tt := newTester(t, ch, 760, 420, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	headerText := locales.ChatThinkingDoneIn(12)
	uitest.Click(t, tt, headerText)
	waitCond(t, tt, func() bool { return tt.HasText(trSeg0) && tt.HasText(trParaB) }, "多段译文未就绪")

	// 1. 核对跨段间距（seg0 -> paraA）与同段内段落间距（paraA -> paraB）一致，无分段拼缝。
	r0, ok0 := tt.Find(trSeg0)
	rA, okA := tt.Find(trParaA)
	rB, okB := tt.Find(trParaB)
	if !ok0 || !okA || !okB {
		t.Fatalf("未找到分段译文段落：ok0=%v okA=%v okB=%v texts=%q", ok0, okA, okB, tt.Texts())
	}
	interSegGap := rA.Y - (r0.Y + r0.H)
	intraSegGap := rB.Y - (rA.Y + rA.H)
	if abs(interSegGap-intraSegGap) > 1.0 {
		t.Fatalf("跨段间距 %v 与段内段落间距 %v 不一致", interSegGap, intraSegGap)
	}

	// 2. 向下滚动长思考块后，标题行与内联「原文」按钮一同吸顶停在 ch.Top，点击吸顶「原文」可在原位切回原文。
	tt.Scroll(ui.Point{X: 350, Y: 240}, 0, 220)
	tt.Frame()
	stickyTitle, okT := tt.Find(headerText)
	stickyToggle, okBtn := tt.Find(locales.ChatThinkingShowOriginal())
	if !okT || !okBtn {
		t.Fatalf("滚动后吸顶标题或内联翻译按钮丢失：okT=%v okBtn=%v", okT, okBtn)
	}
	if stickyTitle.Y < ch.Top || stickyTitle.Y > ch.Top+20 || stickyToggle.Y < ch.Top || stickyToggle.Y > ch.Top+20 {
		t.Fatalf("吸顶标题与内联按钮未停留在 ch.Top(%v) 附近：title=%v toggle=%v", ch.Top, stickyTitle, stickyToggle)
	}
	tt.ClickAt(stickyToggle.Center())
	tt.Frame()
	if !ch.open["step:th-sticky"].Peek() || !tt.HasText(locales.ChatThinkingShowTranslation()) {
		t.Fatalf("点击吸顶「原文」按钮应切换至原文且保持展开：%q", tt.Texts())
	}
}

func TestThinkingTranslateCollapseStopsUnlaunchedManualQueue(t *testing.T) {
	ch := New()
	cfg := ThinkingTranslateConfig{
		Backend: "dev-collapse-stop",
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		KeyRev:  1,
	}
	var totalCalls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 8)
	ch.ThinkingTranslateConfig = func() ThinkingTranslateConfig { return cfg }
	ch.TranslateThinking = func(ctx context.Context, text, _ string, _ bool) (ThinkingTranslateResult, error) {
		totalCalls.Add(1)
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return ThinkingTranslateResult{}, ctx.Err()
		case <-gate:
			return ThinkingTranslateResult{Status: ThinkingTranslateStatusTranslated, Translation: "M:" + text[:20]}, nil
		}
	}

	fence := "```txt\nsep\n```"
	body := makeProseParagraph("m0", 200) + "\n\n" + fence + "\n\n" +
		makeProseParagraph("m1", 200) + "\n\n" + fence + "\n\n" +
		makeProseParagraph("m2", 200) + "\n\n" + fence + "\n\n" +
		makeProseParagraph("m3", 200)
	sec := 5
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-collapse-stop",
		Steps: []items.Step{{
			Kind:    items.Thinking,
			ID:      "th-collapse-stop",
			Live:    false,
			Seconds: &sec,
			Text:    body,
		}},
	}})
	tt := newTester(t, ch, 800, 700, false)
	tt.SetLocale("zh-Hans")
	t.Cleanup(func() { tt.SetLocale("") })
	tt.Frame()

	headerText := locales.ChatThinkingDoneIn(5)
	uitest.Click(t, tt, headerText)
	tt.Frame()
	uitest.Click(t, tt, locales.ChatThinkingTranslate())
	<-started
	<-started
	if got := totalCalls.Load(); got != 2 {
		t.Fatalf("手动翻译首批应并发启动 2 段，实际 %d", got)
	}

	// 收起思考块后放行首批请求：未派发的后 2 段队列必须停止派发。
	uitest.Click(t, tt, headerText)
	tt.Frame()
	close(gate)
	ch.thinkingTranslateStore().WaitPending()
	tester.Refresh(tt)
	time.Sleep(30 * time.Millisecond)
	tt.Frame()
	if got := totalCalls.Load(); got != 2 {
		t.Fatalf("收起思考块后不应继续派发未启动的后续段队列，实际总调用 %d", got)
	}
}
