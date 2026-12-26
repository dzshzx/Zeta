package thinktranslate

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/dzshzx/Zeta/helper/openaiclient"
)

const sampleEnglishThinking = "Let me carefully analyze how the HTTP client handles redirects and ensures API keys are never leaked across origins."

func TestHeuristicAndManualBypass(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		lang     string
		manual   bool
		wantSkip bool
		wantSt   Status
	}{
		{
			name:     "blank text skipped even manual",
			text:     "   \n\t  ",
			lang:     "zh-Hans",
			manual:   true,
			wantSkip: true,
			wantSt:   StatusSkipped,
		},
		{
			name:     "short English skipped in auto",
			text:     "Checking the file now.",
			lang:     "zh-Hans",
			manual:   false,
			wantSkip: true,
			wantSt:   StatusSkipped,
		},
		{
			name:     "short English allowed in manual",
			text:     "Checking the file now.",
			lang:     "zh-Hans",
			manual:   true,
			wantSkip: false,
		},
		{
			name:     "pure fenced code block skipped",
			text:     "```go\nfunc veryLongFunctionNameThatShouldBeStrippedCompletely() {\n\treturn 42\n}\n```\nDone.",
			lang:     "zh-Hans",
			manual:   false,
			wantSkip: true,
			wantSt:   StatusSkipped,
		},
		{
			name:     "inline code and URLs stripped before length check",
			text:     "Look at `veryLongIdentifierNameHereAndMore` and https://example.com/a/very/long/path/that/should/be/stripped/completely okay?",
			lang:     "zh-Hans",
			manual:   false,
			wantSkip: true,
			wantSt:   StatusSkipped,
		},
		{
			name:     "Chinese prose skipped for zh-Hans",
			text:     "我们需要仔细检查配置文件读取上限、原子写入权限以及跨源重定向校验逻辑，确保不会在任何情况下泄漏用户密钥。",
			lang:     "zh-CN",
			manual:   false,
			wantSkip: true,
			wantSt:   StatusSkipped,
		},
		{
			name:     "mixed Chinese-English technical prose skipped for zh-Hans",
			text:     "我们需要检查 `helper/openaiclient` 中的 ClientConfig 和 CheckRedirect，确保跨源重定向被拦截并且不会泄漏密钥。",
			lang:     "zh-Hans",
			manual:   false,
			wantSkip: true,
			wantSt:   StatusSkipped,
		},
		{
			name:     "mixed Chinese-English technical prose translated for en",
			text:     "我们需要检查 `helper/openaiclient` 中的 ClientConfig 和 CheckRedirect，确保跨源重定向被拦截并且不会泄漏密钥。",
			lang:     "en-US",
			manual:   false,
			wantSkip: false,
		},
		{
			name:     "English with short Chinese term translated for zh-Hans",
			text:     "Let's inspect the UI label 思维链自动翻译 in HostSettingsScreen to make sure it uses the proper design tokens and collapses cleanly.",
			lang:     "zh-Hans",
			manual:   false,
			wantSkip: false,
		},
		{
			name:     "English with short Chinese term skipped for en",
			text:     "Let's inspect the UI label 思维链自动翻译 in HostSettingsScreen to make sure it uses the proper design tokens and collapses cleanly.",
			lang:     "en",
			manual:   false,
			wantSkip: true,
			wantSt:   StatusSkipped,
		},
		{
			name:     "Japanese prose not falsely skipped for zh-Hans",
			text:     "この関数は設定ファイルを読み込んで検証したあと、アトミックに保存します。エラー時は元の状態を保持します。",
			lang:     "zh-Hans",
			manual:   false,
			wantSkip: false,
		},
		{
			name:     "auto length limit returns too_long",
			text:     strings.Repeat("Analyze this step carefully. ", 900), // > 24,000 runes
			lang:     "zh-Hans",
			manual:   false,
			wantSkip: true,
			wantSt:   StatusTooLong,
		},
		{
			name:     "manual bypasses auto length limit",
			text:     strings.Repeat("Analyze this step carefully. ", 900),
			lang:     "zh-Hans",
			manual:   true,
			wantSkip: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, skip := CheckHeuristic(tc.text, tc.lang, tc.manual)
			if skip != tc.wantSkip || st != tc.wantSt {
				t.Fatalf("CheckHeuristic = (%q, %v), want (%q, %v)", st, skip, tc.wantSt, tc.wantSkip)
			}
		})
	}
}

func TestLRUCache_DualBoundsEntriesAndBytes(t *testing.T) {
	// Entry bound: DefaultMaxCacheEntries (2048)
	if DefaultMaxCacheEntries != 2048 {
		t.Fatalf("DefaultMaxCacheEntries = %d, want 2048", DefaultMaxCacheEntries)
	}
	c := newLRUCache(DefaultMaxCacheEntries, DefaultMaxCacheBytes)
	for i := 0; i < DefaultMaxCacheEntries+5; i++ {
		k := cacheKey("zh-Hans", "", strings.Repeat("x", i+1))
		c.Put(k, "v")
	}
	if c.Len() != DefaultMaxCacheEntries {
		t.Fatalf("Len = %d, want %d", c.Len(), DefaultMaxCacheEntries)
	}
	if _, ok := c.Get(cacheKey("zh-Hans", "", "x")); ok {
		t.Fatal("oldest key should have been evicted")
	}
	if _, ok := c.Get(cacheKey("zh-Hans", "", strings.Repeat("x", DefaultMaxCacheEntries+5))); !ok {
		t.Fatal("newest key should remain cached")
	}

	// Byte bound: 4 MiB
	c2 := newLRUCache(DefaultMaxCacheEntries, DefaultMaxCacheBytes)
	chunk := strings.Repeat("a", 1<<20) // 1 MiB
	for i := 0; i < 6; i++ {
		c2.Put(cacheKey("zh-Hans", "", string(rune('A'+i))), chunk)
	}
	if c2.Bytes() > DefaultMaxCacheBytes {
		t.Fatalf("Bytes = %d, exceeds cap %d", c2.Bytes(), DefaultMaxCacheBytes)
	}
	if c2.Len() != 4 {
		t.Fatalf("Len = %d, want 4 (4 x 1 MiB = 4 MiB)", c2.Len())
	}
	if _, ok := c2.Get(cacheKey("zh-Hans", "", "A")); ok {
		t.Fatal("evicted 1 MiB entry A should not remain")
	}
	if _, ok := c2.Get(cacheKey("zh-Hans", "", "F")); !ok {
		t.Fatal("most recent 1 MiB entry F should remain")
	}

	// Entry larger than maxBytes is ignored without wiping existing cache.
	c2.Put(cacheKey("zh-Hans", "", "HUGE"), strings.Repeat("b", DefaultMaxCacheBytes+1))
	if c2.Len() != 4 || c2.Bytes() != DefaultMaxCacheBytes {
		t.Fatalf("oversized Put mutated cache: len=%d bytes=%d", c2.Len(), c2.Bytes())
	}
}

func TestService_RequestShapeSuccessEmptyContentErrorsAndEmptyKey(t *testing.T) {
	var calls atomic.Int32
	var mu sync.Mutex
	var lastAuth string
	var lastBody map[string]any
	var mode atomic.Int32 // 0=ok, 1=empty content with reasoning, 2=400, 3=429, 4=slow timeout

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		lastAuth = r.Header.Get("Authorization")
		lastBody = body
		mu.Unlock()

		switch mode.Load() {
		case 0:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"  让我仔细分析 HTTP 客户端如何处理重定向。  ","reasoning_content":"hidden"}}]}`))
		case 1:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"   ","reasoning_content":"only reasoning"}}]}`))
		case 2:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("bad request for sk-my-secret-key"))
		case 3:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("rate limit sk-my-secret-key"))
		case 4:
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}
	}))
	defer srv.Close()

	svc := NewService(Config{
		Enabled:        true,
		BaseURL:        srv.URL,
		APIKey:         "", // empty key: no Authorization header
		Model:          "qwen2.5:7b",
		RequestTimeout: 80 * time.Millisecond,
	})
	defer svc.Drain()

	res := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-CN"})
	if res.Status != StatusTranslated || res.Translation != "让我仔细分析 HTTP 客户端如何处理重定向。" {
		t.Fatalf("Translate ok = %+v", res)
	}
	mu.Lock()
	if lastAuth != "" {
		t.Fatalf("empty APIKey sent Authorization=%q", lastAuth)
	}
	if lastBody["max_tokens"] != float64(DefaultMaxTokens) {
		t.Fatalf("max_tokens = %v, want %d", lastBody["max_tokens"], DefaultMaxTokens)
	}
	if _, hasRE := lastBody["reasoning_effort"]; hasRE {
		t.Fatalf("reasoning_effort must be omitted, got %v", lastBody["reasoning_effort"])
	}
	if lastBody["stream"] != false {
		t.Fatalf("stream = %v, want false", lastBody["stream"])
	}
	msgs, _ := lastBody["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages len = %d, want 2 (system + user)", len(msgs))
	}
	mu.Unlock()

	// Cache hit for equivalent normalized locale ("zh-Hans" == "zh-CN")
	res2 := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"})
	if res2.Status != StatusTranslated || calls.Load() != 1 {
		t.Fatalf("expected cache hit without new call: res=%+v calls=%d", res2, calls.Load())
	}

	// Empty content (even with reasoning_content) -> error
	mode.Store(1)
	resEmpty := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking + " [empty]", Lang: "zh-Hans", Manual: true})
	if resEmpty.Status != StatusError {
		t.Fatalf("empty content status = %+v, want error", resEmpty)
	}

	// Switch API key to verify redaction on 400 / 429 and MaxRetries=-1 (no retry on 429!)
	if err := svc.UpdateConfig(Config{
		Enabled:        true,
		BaseURL:        srv.URL,
		APIKey:         "sk-my-secret-key",
		Model:          "qwen2.5:7b",
		RequestTimeout: 80 * time.Millisecond,
	}); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}

	mode.Store(2)
	res400 := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking + " [400]", Lang: "zh-Hans", Manual: true})
	if res400.Status != StatusError || strings.Contains(res400.Reason, "sk-my-secret-key") {
		t.Fatalf("400 result leaked secret or wrong status: %+v", res400)
	}

	before429 := calls.Load()
	mode.Store(3)
	res429 := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking + " [429]", Lang: "zh-Hans", Manual: true})
	if res429.Status != StatusError || strings.Contains(res429.Reason, "sk-my-secret-key") {
		t.Fatalf("429 result = %+v", res429)
	}
	if calls.Load()-before429 != 1 {
		t.Fatalf("429 must not auto-retry (MaxRetries=-1), got %d calls", calls.Load()-before429)
	}

	// Upstream timeout
	mode.Store(4)
	resTO := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking + " [timeout]", Lang: "zh-Hans", Manual: true})
	if resTO.Status != StatusError {
		t.Fatalf("timeout status = %+v, want error", resTO)
	}
}

func TestService_AutoFailMarkerAndManualIsolation(t *testing.T) {
	var calls atomic.Int32
	var shouldFail atomic.Bool
	shouldFail.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if shouldFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"翻译成功"}}]}`))
	}))
	defer srv.Close()

	svc := NewService(Config{Enabled: true, BaseURL: srv.URL, Model: "m"})
	defer svc.Drain()

	// 1. Manual failure must NOT pollute auto-fail marker.
	keyA := sampleEnglishThinking + " [manual-fail-first]"
	if r := svc.Translate(context.Background(), Request{Text: keyA, Lang: "zh-Hans", Manual: true}); r.Status != StatusError {
		t.Fatalf("manual fail = %+v", r)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	// Auto call for keyA must still attempt upstream (not blocked by prior manual failure).
	if r := svc.Translate(context.Background(), Request{Text: keyA, Lang: "zh-Hans", Manual: false}); r.Status != StatusError {
		t.Fatalf("auto fail = %+v", r)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 (manual failure must not block auto)", calls.Load())
	}

	// 2. Subsequent auto call is blocked by auto-fail marker (0 new upstream calls).
	if r := svc.Translate(context.Background(), Request{Text: keyA, Lang: "zh-Hans", Manual: false}); r.Status != StatusError {
		t.Fatalf("second auto = %+v", r)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 (auto-fail marker should suppress repeat auto call)", calls.Load())
	}

	// 3. Manual retry bypasses auto-fail marker and populates cache on success.
	shouldFail.Store(false)
	if r := svc.Translate(context.Background(), Request{Text: keyA, Lang: "zh-Hans", Manual: true}); r.Status != StatusTranslated || r.Translation != "翻译成功" {
		t.Fatalf("manual retry = %+v", r)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
	// Now auto call hits cache cleanly.
	if r := svc.Translate(context.Background(), Request{Text: keyA, Lang: "zh-Hans", Manual: false}); r.Status != StatusTranslated || calls.Load() != 3 {
		t.Fatalf("auto cache hit after manual retry = %+v calls=%d", r, calls.Load())
	}
}

func TestService_SingleflightDecoupledCancelAndRefcount(t *testing.T) {
	reqStarted := make(chan struct{}, 4)
	upstreamCanceled := make(chan struct{}, 4)
	var calls atomic.Int32
	var relMu sync.Mutex
	release := make(chan struct{})
	getRelease := func() chan struct{} {
		relMu.Lock()
		defer relMu.Unlock()
		return release
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		calls.Add(1)
		reqStarted <- struct{}{}
		select {
		case <-getRelease():
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"共享译文"}}]}`))
		case <-r.Context().Done():
			upstreamCanceled <- struct{}{}
		}
	}))
	defer srv.Close()

	svc := NewService(Config{Enabled: true, BaseURL: srv.URL, Model: "m"})
	defer svc.Drain()

	ctx1, cancel1 := context.WithCancel(context.Background())
	res1Ch := make(chan Result, 1)
	res2Ch := make(chan Result, 1)

	go func() {
		res1Ch <- svc.Translate(ctx1, Request{Text: sampleEnglishThinking, Lang: "zh-Hans"})
	}()
	<-reqStarted

	// Caller 2 joins the same in-flight key.
	go func() {
		res2Ch <- svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"})
	}()
	// Wait briefly to ensure Caller 2 joined the flight.
	time.Sleep(25 * time.Millisecond)

	// Cancel Caller 1: must NOT cancel the shared upstream request!
	cancel1()
	r1 := <-res1Ch
	if r1.Status != StatusError {
		t.Fatalf("canceled caller 1 = %+v, want error", r1)
	}
	select {
	case <-upstreamCanceled:
		t.Fatal("canceling one caller must not cancel shared singleflight upstream request")
	case <-time.After(30 * time.Millisecond):
	}

	// Release upstream: Caller 2 must succeed, total upstream calls == 1.
	close(getRelease())
	r2 := <-res2Ch
	if r2.Status != StatusTranslated || r2.Translation != "共享译文" {
		t.Fatalf("caller 2 = %+v, want shared translation", r2)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}

	// Now test refcount reaching 0 cancels upstream AND does not pollute auto-fail marker!
	nextRelease := make(chan struct{})
	relMu.Lock()
	release = nextRelease
	relMu.Unlock()

	keyB := sampleEnglishThinking + " [all-cancel]"
	ctxOnly, cancelOnly := context.WithCancel(context.Background())
	resOnlyCh := make(chan Result, 1)
	go func() {
		resOnlyCh <- svc.Translate(ctxOnly, Request{Text: keyB, Lang: "zh-Hans"})
	}()
	<-reqStarted
	cancelOnly()
	<-resOnlyCh

	select {
	case <-upstreamCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream request should be canceled when last waiter disconnects")
	}

	// Ensure auto-fail marker was NOT set after caller-initiated cancel.
	close(nextRelease)
	rRetry := svc.Translate(context.Background(), Request{Text: keyB, Lang: "zh-Hans"})
	if rRetry.Status != StatusTranslated {
		t.Fatalf("auto retry after caller-cancel = %+v, want translated", rRetry)
	}
}

func TestService_ConcurrencyLimitAndSlotCtxCancel(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var totalCalls atomic.Int32
	twoRunning := make(chan struct{})
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		totalCalls.Add(1)
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur == DefaultMaxConcurrent {
			select {
			case twoRunning <- struct{}{}:
			default:
			}
		}
		<-release
		inFlight.Add(-1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"并发译文"}}]}`))
	}))
	defer srv.Close()

	svc := NewService(Config{Enabled: true, BaseURL: srv.URL, Model: "m"})
	defer svc.Drain()

	if DefaultMaxConcurrent != 3 {
		t.Fatalf("DefaultMaxConcurrent = %d, want 3", DefaultMaxConcurrent)
	}
	if DefaultRequestTimeout != 40*time.Second {
		t.Fatalf("DefaultRequestTimeout = %v, want 40s", DefaultRequestTimeout)
	}

	var wg sync.WaitGroup
	wg.Add(DefaultMaxConcurrent)
	for i := 0; i < DefaultMaxConcurrent; i++ {
		text := sampleEnglishThinking + " [slot-" + string(rune('1'+i)) + "]"
		go func() {
			defer wg.Done()
			r := svc.Translate(context.Background(), Request{Text: text, Lang: "zh-Hans"})
			if r.Status != StatusTranslated {
				t.Errorf("slot worker failed: %+v", r)
			}
		}()
	}
	<-twoRunning

	// (DefaultMaxConcurrent+1)th distinct key tries to acquire slot with short ctx timeout: must fail fast and never reach server.
	ctxExtra, cancelExtra := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancelExtra()
	rExtra := svc.Translate(ctxExtra, Request{Text: sampleEnglishThinking + " [slot-extra]", Lang: "zh-Hans"})
	if rExtra.Status != StatusError {
		t.Fatalf("extra caller = %+v, want canceled error", rExtra)
	}

	close(release)
	wg.Wait()

	if maxInFlight.Load() > DefaultMaxConcurrent {
		t.Fatalf("max concurrent upstream calls = %d, want <= %d", maxInFlight.Load(), DefaultMaxConcurrent)
	}
	if totalCalls.Load() != DefaultMaxConcurrent {
		t.Fatalf("canceled queued extra caller must not hit upstream; totalCalls = %d, want %d", totalCalls.Load(), DefaultMaxConcurrent)
	}
}

func TestService_GenerationFencePreventsStaleWriteback(t *testing.T) {
	started := make(chan struct{}, 1)
	allowFinish := make(chan struct{})
	var gen1Done sync.WaitGroup
	gen1Done.Add(1)

	// Custom RoundTripper ignores ctx cancellation on the first call to simulate a late response
	// racing with UpdateConfig (worst-case generation fence test).
	var reqNum atomic.Int32
	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			n := reqNum.Add(1)
			if n == 1 {
				started <- struct{}{}
				<-allowFinish
				defer gen1Done.Done()
				return jsonResponse(`{"choices":[{"message":{"content":"STALE_GEN1_TRANSLATION"}}]}`), nil
			}
			return jsonResponse(`{"choices":[{"message":{"content":"FRESH_GEN2_TRANSLATION"}}]}`), nil
		}),
	}

	svc := NewService(Config{
		Enabled:    true,
		BaseURL:    "http://example.invalid/v1",
		Model:      "model-a",
		HTTPClient: hc,
	})
	defer svc.Drain()

	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	done1 := make(chan Result, 1)
	go func() {
		done1 <- svc.Translate(ctx1, Request{Text: sampleEnglishThinking, Lang: "zh-Hans"})
	}()
	<-started

	// Hot-reload to model-b while gen1 request is still in flight.
	if err := svc.UpdateConfig(Config{
		Enabled:    true,
		BaseURL:    "http://example.invalid/v1",
		Model:      "model-b",
		HTTPClient: hc,
	}); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}

	// Let gen1 finish late.
	close(allowFinish)
	gen1Done.Wait()
	<-done1

	// Give finishFlight a moment to complete; gen2 cache must be clean!
	entries, _ := svc.CacheStats()
	if entries != 0 {
		t.Fatalf("stale gen1 writeback polluted gen2 cache: entries = %d, want 0", entries)
	}

	// Gen2 request must hit upstream and get FRESH_GEN2_TRANSLATION.
	res2 := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"})
	if res2.Status != StatusTranslated || res2.Translation != "FRESH_GEN2_TRANSLATION" {
		t.Fatalf("gen2 Translate = %+v, want FRESH_GEN2_TRANSLATION", res2)
	}
}

func TestService_HotReloadCacheAndAutoFailMatrix(t *testing.T) {
	var failCalls atomic.Bool
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if failCalls.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("bad key"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"热更新译文"}}]}`))
	}))
	defer srv.Close()

	svc := NewService(Config{Enabled: true, BaseURL: srv.URL, APIKey: "k1", Model: "m1"})
	defer svc.Drain()

	// Populate cache with key1.
	key1 := sampleEnglishThinking + " [cached]"
	if r := svc.Translate(context.Background(), Request{Text: key1, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("initial translate = %+v", r)
	}
	// Populate autoFailed with key2.
	failCalls.Store(true)
	key2 := sampleEnglishThinking + " [failed]"
	if r := svc.Translate(context.Background(), Request{Text: key2, Lang: "zh-Hans"}); r.Status != StatusError {
		t.Fatalf("initial fail = %+v", r)
	}

	// 1. Disabling preserves cache for same endpoint/model; Translate returns disabled.
	_ = svc.UpdateConfig(Config{Enabled: false, BaseURL: srv.URL, APIKey: "k1", Model: "m1"})
	if r := svc.Translate(context.Background(), Request{Text: key1, Lang: "zh-Hans"}); r.Status != StatusDisabled {
		t.Fatalf("disabled status = %+v, want disabled", r)
	}
	if entries, _ := svc.CacheStats(); entries != 1 {
		t.Fatalf("disabling should preserve cache, entries = %d", entries)
	}

	// Re-enable with same config: cache hit without upstream call.
	failCalls.Store(false)
	_ = svc.UpdateConfig(Config{Enabled: true, BaseURL: srv.URL, APIKey: "k1", Model: "m1"})
	beforeReenable := calls.Load()
	if r := svc.Translate(context.Background(), Request{Text: key1, Lang: "zh-Hans"}); r.Status != StatusTranslated || calls.Load() != beforeReenable {
		t.Fatalf("re-enabled cache hit failed: r=%+v calls=%d", r, calls.Load())
	}

	// 2. Changing APIKey clears autoFailed but preserves cache.
	_ = svc.UpdateConfig(Config{Enabled: true, BaseURL: srv.URL, APIKey: "k2", Model: "m1"})
	if entries, _ := svc.CacheStats(); entries != 1 {
		t.Fatalf("changing APIKey should preserve cache, entries = %d", entries)
	}
	if r := svc.Translate(context.Background(), Request{Text: key2, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("changing APIKey should clear autoFailed and allow key2: %+v", r)
	}

	// 3. Changing Model clears cache AND autoFailed.
	_ = svc.UpdateConfig(Config{Enabled: true, BaseURL: srv.URL, APIKey: "k2", Model: "m2"})
	if entries, bytes := svc.CacheStats(); entries != 0 || bytes != 0 {
		t.Fatalf("changing Model must clear cache, got entries=%d bytes=%d", entries, bytes)
	}

	// Re-populate cache, then change BaseURL -> must clear cache.
	if r := svc.Translate(context.Background(), Request{Text: key1, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("translate on m2 = %+v", r)
	}
	_ = svc.UpdateConfig(Config{Enabled: true, BaseURL: srv.URL + "/v2", APIKey: "k2", Model: "m2"})
	if entries, bytes := svc.CacheStats(); entries != 0 || bytes != 0 {
		t.Fatalf("changing BaseURL must clear cache, got entries=%d bytes=%d", entries, bytes)
	}
}

func TestService_DrainAndIdle(t *testing.T) {
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		started <- struct{}{}
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	defer srv.Close()

	svc := NewService(Config{Enabled: true, BaseURL: srv.URL, Model: "m"})
	if !svc.Idle() {
		t.Fatal("new service must start Idle() == true")
	}

	resCh := make(chan Result, 1)
	go func() {
		resCh <- svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"})
	}()
	<-started

	if svc.Idle() {
		t.Fatal("service with in-flight request must report Idle() == false")
	}

	svc.Drain()
	if !svc.Idle() {
		t.Fatal("after Drain(), Idle() must be true")
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("Drain() did not cancel in-flight upstream request")
	}
	<-resCh

	if r := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"}); r.Status != StatusDisabled {
		t.Fatalf("Translate after Drain() = %+v, want disabled", r)
	}
}

func TestProbe(t *testing.T) {
	var emptyMode atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if emptyMode.Load() {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""}}]}`))
			return
		}
		if r.Header.Get("Authorization") == "Bearer sk-bad-probe-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("rejected sk-bad-probe-key"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer srv.Close()

	if err := Probe(context.Background(), Config{BaseURL: srv.URL, Model: "m"}); err != nil {
		t.Fatalf("Probe ok failed: %v", err)
	}

	err := Probe(context.Background(), Config{BaseURL: srv.URL, APIKey: "sk-bad-probe-key", Model: "m"})
	if err == nil || strings.Contains(err.Error(), "sk-bad-probe-key") {
		t.Fatalf("Probe auth error leaked secret or nil: %v", err)
	}

	emptyMode.Store(true)
	if err := Probe(context.Background(), Config{BaseURL: srv.URL, Model: "m"}); err == nil {
		t.Fatal("Probe should fail on empty content")
	}
}

func TestService_CloseIdleConnectionsOnUpdateConfigDrainAndProbe(t *testing.T) {
	idleCh := make(chan struct{}, 16)
	closedCh := make(chan struct{}, 16)

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"连接池译文"}}]}`))
	}))
	srv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		switch st {
		case http.StateIdle:
			select {
			case idleCh <- struct{}{}:
			default:
			}
		case http.StateClosed:
			select {
			case closedCh <- struct{}{}:
			default:
			}
		}
	}
	srv.Start()
	defer srv.Close()

	waitClosed := func(label string) {
		t.Helper()
		select {
		case <-closedCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s did not close idle HTTP connection", label)
		}
	}

	// 1. UpdateConfig closes idle connection of replaced client.
	svc := NewService(Config{Enabled: true, BaseURL: srv.URL, Model: "m1"})
	if r := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("Translate m1 = %+v", r)
	}
	<-idleCh
	if err := svc.UpdateConfig(Config{Enabled: true, BaseURL: srv.URL, Model: "m2"}); err != nil {
		t.Fatalf("UpdateConfig m2: %v", err)
	}
	waitClosed("UpdateConfig")

	// 2. Drain closes idle connection of active client.
	if r := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("Translate m2 = %+v", r)
	}
	<-idleCh
	svc.Drain()
	waitClosed("Drain")

	// 3. Probe closes idle connection via defer.
	if err := Probe(context.Background(), Config{BaseURL: srv.URL, Model: "m3"}); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	waitClosed("Probe")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       &stringReadCloser{Reader: strings.NewReader(body)},
	}
}

type stringReadCloser struct{ *strings.Reader }

func (*stringReadCloser) Close() error { return nil }

func TestStripFencedCodeBlocksAndURLsEdgeCases(t *testing.T) {
	fenceCases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"trailing newline", "hello\n", "hello\n"},
		{"crlf fenced block", "a\r\n```go\r\ncode\r\n```\r\nb", "a\r\n\nb"},
		{"last line fence opener", "keep\n```go", "keep\n"},
		{"starts with fence and trailing newline", "```go\ncode\n```\n", "\n"},
		{"backtick info string stays prose", "```foo`bar\nkeep", "```foo`bar\nkeep"},
		{"tilde fence", "a\n~~~\ncode\n~~~\nb", "a\n\nb"},
	}
	for _, tc := range fenceCases {
		t.Run("fence/"+tc.name, func(t *testing.T) {
			if got := stripFencedCodeBlocks(tc.in); got != tc.want {
				t.Fatalf("stripFencedCodeBlocks(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	urlCases := []struct {
		name string
		in   string
		want string
	}{
		{"no scheme fast path", "plain prose without links", "plain prose without links"},
		{"mixed case scheme", "See HTTPS://Example.COM/Path here", "See   here"},
		{"adjacent and nested urls", "http://a)https://b (ws://c/d)", " )  ( )"},
		{"prefix without word boundary", "prefixhttp://example.com/x ok", "prefix  ok"},
		{"unknown scheme before known scheme", "foo://http://bar", "foo:// "},
		{"trailing empty path", "visit https://", "visit  "},
		{"conversation scheme", "open conversation://12345 now", "open   now"},
	}
	for _, tc := range urlCases {
		t.Run("url/"+tc.name, func(t *testing.T) {
			if got := stripURLs(tc.in); got != tc.want {
				t.Fatalf("stripURLs(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestProbe_PreservesErrorChainAndRedactsKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("invalid key sk-probe-chain-secret"))
	}))
	defer srv.Close()

	err := Probe(context.Background(), Config{
		BaseURL: srv.URL,
		APIKey:  "sk-probe-chain-secret",
		Model:   "m",
	})
	if err == nil {
		t.Fatal("expected API status error")
	}
	if strings.Contains(err.Error(), "sk-probe-chain-secret") {
		t.Fatalf("Probe leaked API key: %v", err)
	}
	var statusErr *openaiclient.APIStatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected *openaiclient.APIStatusError(401), got %T %v", err, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = Probe(ctx, Config{
		BaseURL: srv.URL,
		APIKey:  "sk-probe-chain-secret",
		Model:   "m",
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestCachePutClonesTrimmedSubstringToAvoidPinningBackingArray(t *testing.T) {
	padding := strings.Repeat(" ", 4096)
	padded := padding + "短译文" + padding
	trimmed := strings.TrimSpace(padded)

	c := newLRUCache(8, 1024)
	key := cacheKey("zh-Hans", "", "src")
	c.Put(key, trimmed)
	got, ok := c.Get(key)
	if !ok || got != "短译文" {
		t.Fatalf("cache Get = (%q, %v), want (%q, true)", got, ok, "短译文")
	}

	baseAddr := uintptr(unsafe.Pointer(unsafe.StringData(padded)))
	endAddr := baseAddr + uintptr(len(padded))
	gotAddr := uintptr(unsafe.Pointer(unsafe.StringData(got)))
	if gotAddr >= baseAddr && gotAddr < endAddr {
		t.Fatalf("lruCache.Put 保留了原大字符串底层数组引用（base=%x got=%x end=%x），可能绕过 4 MiB 内存上限", baseAddr, gotAddr, endAddr)
	}
}

func TestService_ReasoningEffortPassThroughAndHotReload(t *testing.T) {
	var mu sync.Mutex
	var seenEfforts []any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		seenEfforts = append(seenEfforts, body["reasoning_effort"])
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"强度译文"}}]}`))
	}))
	defer srv.Close()

	svc := NewService(Config{
		Enabled:         true,
		BaseURL:         srv.URL,
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "none",
	})
	defer svc.Drain()

	if r := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("translate none = %+v", r)
	}
	// Changing ReasoningEffort must invalidate cache & autoFailed and send the new value.
	if err := svc.UpdateConfig(Config{
		Enabled:         true,
		BaseURL:         srv.URL,
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "low",
	}); err != nil {
		t.Fatalf("UpdateConfig low: %v", err)
	}
	if entries, _ := svc.CacheStats(); entries != 0 {
		t.Fatalf("changing ReasoningEffort must clear cache, got entries=%d", entries)
	}
	if r := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("translate low = %+v", r)
	}
	// Clearing ReasoningEffort back to "" omits the key again.
	if err := svc.UpdateConfig(Config{
		Enabled:         true,
		BaseURL:         srv.URL,
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "",
	}); err != nil {
		t.Fatalf("UpdateConfig empty: %v", err)
	}
	if r := svc.Translate(context.Background(), Request{Text: sampleEnglishThinking, Lang: "zh-Hans"}); r.Status != StatusTranslated {
		t.Fatalf("translate empty = %+v", r)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenEfforts) != 3 || seenEfforts[0] != "none" || seenEfforts[1] != "low" || seenEfforts[2] != nil {
		t.Fatalf("seen reasoning_effort = %#v, want [\"none\", \"low\", <nil>]", seenEfforts)
	}
}

func TestService_TruncatedFinishReasonRejectedNotCachedAndSanitizedLog(t *testing.T) {
	var logsMu sync.Mutex
	var logs []string
	origLogf := logf
	logf = func(format string, args ...any) {
		logsMu.Lock()
		logs = append(logs, strings.TrimSpace(format)+"|"+strings.Join(func() []string {
			out := make([]string, len(args))
			for i, a := range args {
				out[i] = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(toString(a), "\n", " "), "\r", " "))
			}
			return out
		}(), "|"))
		logsMu.Unlock()
	}
	defer func() { logf = origLogf }()

	secretSource := "SECRET_SOURCE_PROSE_NEVER_LOG_ME analyzing redirect validation and keep-alive transport boundaries carefully."
	secretTranslation := "SECRET_PARTIAL_TRANSLATION_NEVER_LOG_ME"
	secretKey := "sk-super-secret-translate-key"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"` + secretTranslation + `"}}],"usage":{"prompt_tokens":120,"completion_tokens":8192,"completion_tokens_details":{"reasoning_tokens":7900}}}`))
	}))
	defer srv.Close()

	svc := NewService(Config{
		Enabled:         true,
		BaseURL:         srv.URL,
		APIKey:          secretKey,
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "high",
	})
	defer svc.Drain()

	res := svc.Translate(context.Background(), Request{Text: secretSource, Lang: "zh-Hans"})
	if res.Status != StatusError || !strings.Contains(strings.ToLower(res.Reason), "truncat") {
		t.Fatalf("truncated reply = %+v, want StatusError with truncation reason", res)
	}
	if entries, _ := svc.CacheStats(); entries != 0 {
		t.Fatalf("truncated reply must never be cached, entries=%d", entries)
	}

	logsMu.Lock()
	joined := strings.Join(logs, "\n")
	logsMu.Unlock()
	if joined == "" {
		t.Fatal("expected sanitized failure log entry")
	}
	for _, forbidden := range []string{secretSource, secretTranslation, secretKey} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("failure log leaked forbidden text %q: %s", forbidden, joined)
		}
	}
	if !strings.Contains(joined, "length") || !strings.Contains(joined, "7900") {
		t.Fatalf("expected finish_reason and reasoning_tokens in sanitized log, got: %s", joined)
	}
}

func TestProbe_ReasoningEffortMaxTokensAndLengthDiagnostic(t *testing.T) {
	var mu sync.Mutex
	var lastBody map[string]any
	var mode atomic.Int32 // 0=ok, 1=length+empty content, 2=json 400, 3=html 502

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		lastBody = body
		mu.Unlock()

		switch mode.Load() {
		case 0:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"OK"}}]}`))
		case 1:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"thinking forever..."}}]}`))
		case 2:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid_param","message":"unsupported reasoning_effort for sk-secret-json"}}`))
		case 3:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`<html><body>502 Bad Gateway sk-secret-html</body></html>`))
		}
	}))
	defer srv.Close()

	// Normal effort -> MaxTokens 1024 and reasoning_effort forwarded.
	if err := Probe(context.Background(), Config{BaseURL: srv.URL, Model: "qwen4-35b-a3b", ReasoningEffort: "none"}); err != nil {
		t.Fatalf("Probe none failed: %v", err)
	}
	mu.Lock()
	if lastBody["reasoning_effort"] != "none" || lastBody["max_tokens"] != float64(DefaultProbeMaxTokens) {
		t.Fatalf("Probe none body = %#v, want reasoning_effort=none max_tokens=%d", lastBody, DefaultProbeMaxTokens)
	}
	mu.Unlock()

	// High effort -> MaxTokens 2048.
	if err := Probe(context.Background(), Config{BaseURL: srv.URL, Model: "qwen4-35b-a3b", ReasoningEffort: "high"}); err != nil {
		t.Fatalf("Probe high failed: %v", err)
	}
	mu.Lock()
	if lastBody["reasoning_effort"] != "high" || lastBody["max_tokens"] != float64(DefaultHighEffortProbeMaxTokens) {
		t.Fatalf("Probe high body = %#v, want reasoning_effort=high max_tokens=%d", lastBody, DefaultHighEffortProbeMaxTokens)
	}
	mu.Unlock()

	// finish_reason=length with empty content -> actionable diagnostic error.
	mode.Store(1)
	err := Probe(context.Background(), Config{BaseURL: srv.URL, Model: "qwen4-35b-a3b", ReasoningEffort: "high"})
	if err == nil || (!strings.Contains(err.Error(), "截断") && !strings.Contains(strings.ToLower(err.Error()), "truncat")) {
		t.Fatalf("Probe length+empty err = %v, want truncation diagnostic", err)
	}

	// JSON 400 -> extracts redacted JSON error message and preserves APIStatusError chain.
	mode.Store(2)
	err = Probe(context.Background(), Config{BaseURL: srv.URL, APIKey: "sk-secret-json", Model: "m"})
	if err == nil || !strings.Contains(err.Error(), "invalid_param") || strings.Contains(err.Error(), "sk-secret-json") {
		t.Fatalf("Probe json 400 err = %v", err)
	}
	var statusErr *openaiclient.APIStatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusBadRequest {
		t.Fatalf("Probe json 400 lost APIStatusError chain: %v", err)
	}

	// Non-JSON HTML 502 -> drops raw HTML body and preserves APIStatusError chain.
	mode.Store(3)
	err = Probe(context.Background(), Config{BaseURL: srv.URL, APIKey: "sk-secret-html", Model: "m"})
	if err == nil || strings.Contains(err.Error(), "<html>") || strings.Contains(err.Error(), "sk-secret-html") {
		t.Fatalf("Probe html 502 err = %v", err)
	}
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("Probe html 502 lost APIStatusError chain: %v", err)
	}
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case error:
		return x.Error()
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}
