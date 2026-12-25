package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/thinktranslate"
)

func TestThinkingTranslateRPCOverServe(t *testing.T) {
	var seenAuth atomic.Value
	var seenSystem atomic.Value
	var upstreamHits atomic.Int32
	var forceErr atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		seenAuth.Store(r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		if len(req.Messages) > 0 {
			seenSystem.Store(req.Messages[0].Content)
		}
		if forceErr.Load() {
			http.Error(w, "upstream rejected key sk-live-secret-999999999999999999 and custom-opaque-key", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"译文内容"}}]}`))
	}))
	defer srv.Close()

	_, c := startOneShots(t)

	longEnglish := "Let us carefully inspect the transport layer, verify the origin comparison semantics, and confirm that no secret key leaks across hosts."

	// 1. 默认关闭时返回 disabled
	disabledRes := result(c, "system.translate_thinking", `"text":`+quoted(longEnglish))
	if disabledRes["status"] != "disabled" {
		t.Fatalf("expected disabled by default, got %v", disabledRes)
	}

	// 2. 通过 system.set_settings 启用并写入密钥（回包绝不含密钥）
	secret := "custom-opaque-key"
	setRes := result(c, "system.set_settings",
		`"thinking_translate_enabled":true,`+
			`"thinking_translate_base_url":`+quoted(srv.URL+"/v1")+`,`+
			`"thinking_translate_model":"gpt-4o-mini",`+
			`"thinking_translate_api_key":`+quoted(secret))
	if setRes["thinking_translate_enabled"] != true || setRes["thinking_translate_has_key"] != true || num(t, setRes["thinking_translate_key_rev"]) != 1 {
		t.Fatalf("unexpected set_settings result: %v", setRes)
	}
	rawSet, _ := json.Marshal(setRes)
	if strings.Contains(string(rawSet), secret) {
		t.Fatalf("secret leaked in set_settings response: %s", rawSet)
	}

	// 3. 缺省 lang 时自动回退到 c.Lang() / zh-Hans 并翻译成功
	trRes := result(c, "system.translate_thinking", `"text":`+quoted(longEnglish))
	if trRes["status"] != "translated" || trRes["translation"] != "译文内容" {
		t.Fatalf("translate_thinking failed: %v", trRes)
	}
	if gotAuth, _ := seenAuth.Load().(string); gotAuth != "Bearer "+secret {
		t.Fatalf("unexpected Authorization header: %q", gotAuth)
	}
	if gotSys, _ := seenSystem.Load().(string); !strings.Contains(gotSys, "Simplified Chinese") {
		t.Fatalf("expected Simplified Chinese default target, got system prompt: %q", gotSys)
	}

	// 4. 切换客户端语言为 en，缺省 lang 自动跟进 c.Lang() -> English
	c.ok("core.client", `"protocol":`+quotedInt(core.Protocol)+`,"lang":"en"`)
	longChinese := "我们需要仔细检查跨源重定向边界、密钥文件权限以及高并发下的单飞去重逻辑，确保所有场景都不会发生密钥泄露或缓存污染。"
	trEn := result(c, "system.translate_thinking", `"text":`+quoted(longChinese))
	if trEn["status"] != "translated" {
		t.Fatalf("translate_thinking with c.Lang()=en failed: %v", trEn)
	}
	if gotSys, _ := seenSystem.Load().(string); !strings.Contains(gotSys, "English") {
		t.Fatalf("expected English target from c.Lang(), got system prompt: %q", gotSys)
	}

	// 5. 上游报错含密钥时，reason 必须脱敏
	forceErr.Store(true)
	trErr := result(c, "system.translate_thinking", `"text":`+quoted(longEnglish+" extra sentence to avoid cache hit.")+`,"lang":"zh-Hans","manual":true`)
	if trErr["status"] != "error" {
		t.Fatalf("expected error status, got %v", trErr)
	}
	reason := asString(trErr["reason"])
	if strings.Contains(reason, secret) || strings.Contains(reason, "sk-live-secret-999999999999999999") {
		t.Fatalf("secret leaked in translate_thinking reason: %q", reason)
	}
	forceErr.Store(false)

	// 6. system.test_thinking_translate 三态 api_key 与换源站防泄密
	// 6a. 同源站省略 api_key -> 沿用已存密钥
	testSame := result(c, "system.test_thinking_translate", `"base_url":`+quoted(srv.URL+"/v2"))
	if testSame["ok"] != true {
		t.Fatalf("same-origin test should succeed: %v", testSame)
	}
	if gotAuth, _ := seenAuth.Load().(string); gotAuth != "Bearer "+secret {
		t.Fatalf("same-origin omitted api_key should reuse stored key, got %q", gotAuth)
	}

	// 6b. 同源站显式 api_key="" -> 无密钥探测（无 Authorization 头）
	testEmpty := result(c, "system.test_thinking_translate", `"api_key":""`)
	if testEmpty["ok"] != true {
		t.Fatalf("empty api_key test should succeed: %v", testEmpty)
	}
	if gotAuth, _ := seenAuth.Load().(string); gotAuth != "" {
		t.Fatalf("empty api_key should not send Authorization header, got %q", gotAuth)
	}

	// 6c. 同源站传草稿密钥 -> 用草稿密钥
	draftKey := "draft-key-xyz"
	testDraft := result(c, "system.test_thinking_translate", `"api_key":`+quoted(draftKey))
	if testDraft["ok"] != true {
		t.Fatalf("draft api_key test should succeed: %v", testDraft)
	}
	if gotAuth, _ := seenAuth.Load().(string); gotAuth != "Bearer "+draftKey {
		t.Fatalf("draft api_key header = %q, want Bearer %s", gotAuth, draftKey)
	}

	// 6d. 换源站且省略或 null api_key -> 拒绝沿用旧密钥且绝不发任何 HTTP 请求
	var otherHits atomic.Int32
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		seenAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`))
	}))
	defer otherSrv.Close()

	crossOmit := result(c, "system.test_thinking_translate", `"base_url":`+quoted(otherSrv.URL+"/v1"))
	if crossOmit["ok"] != false || asString(crossOmit["error"]) == "" {
		t.Fatalf("cross-origin omitted api_key must fail: %v", crossOmit)
	}
	crossNull := result(c, "system.test_thinking_translate", `"base_url":`+quoted(otherSrv.URL+"/v1")+`,"api_key":null`)
	if crossNull["ok"] != false || asString(crossNull["error"]) == "" {
		t.Fatalf("cross-origin null api_key must fail: %v", crossNull)
	}
	if otherHits.Load() != 0 {
		t.Fatalf("cross-origin rejected test must not hit other server, hits=%d", otherHits.Load())
	}

	// 6e. 换源站显式 api_key="" -> 允许无密钥探测，不带旧密钥
	crossEmpty := result(c, "system.test_thinking_translate", `"base_url":`+quoted(otherSrv.URL+"/v1")+`,"api_key":""`)
	if crossEmpty["ok"] != true {
		t.Fatalf("cross-origin empty api_key should succeed: %v", crossEmpty)
	}
	if otherHits.Load() != 1 {
		t.Fatalf("expected 1 hit on otherSrv, got %d", otherHits.Load())
	}
	if gotAuth, _ := seenAuth.Load().(string); gotAuth != "" {
		t.Fatalf("cross-origin empty api_key leaked Authorization: %q", gotAuth)
	}

	// 6f. 上游报错含草稿密钥时，system.test_thinking_translate 错误必须脱敏
	forceErr.Store(true)
	testErr := result(c, "system.test_thinking_translate", `"api_key":`+quoted(secret))
	if testErr["ok"] != false {
		t.Fatalf("expected ok=false on upstream error: %v", testErr)
	}
	errMsg := asString(testErr["error"])
	if strings.Contains(errMsg, secret) || strings.Contains(errMsg, "sk-live-secret-999999999999999999") {
		t.Fatalf("secret leaked in test_thinking_translate error: %q", errMsg)
	}

	// 6g. 含 userinfo 的非法 BaseURL 直接拒绝且不泄露密码
	badURLRes := result(c, "system.test_thinking_translate", `"base_url":"https://alice:topsecret@api.example.com/v1","api_key":""`)
	if badURLRes["ok"] != false || strings.Contains(asString(badURLRes["error"]), "topsecret") {
		t.Fatalf("userinfo base_url not safely rejected: %v", badURLRes)
	}
}

func TestThinkingTranslateHandlerContextCancelAndDrain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store := sysops.NewSettingsStore(filepath.Join(dir, "settings.json"), "", nil)

	started := make(chan struct{}, 2)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"译文"}}]}`))
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	enabled := true
	baseURL := srv.URL + "/v1"
	model := "gpt-4o-mini"
	if _, _, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateEnabled: &enabled,
		ThinkingTranslateBaseURL: &baseURL,
		ThinkingTranslateModel:   &model,
	}); err != nil {
		t.Fatal(err)
	}

	svc := newThinkingTranslateService(store)
	probeStarted := make(chan struct{}, 1)
	h := newThinkingTranslateHandler(store, svc, func(ctx context.Context, _ thinktranslate.Config) error {
		select {
		case probeStarted <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	})

	// 验证 ContextHandler 在途请求响应取消
	reqCtx, reqCancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		res, err := h.RequestContext(reqCtx, nil, core.Request{
			Method: "system.test_thinking_translate",
			Raw:    json.RawMessage(`{"method":"system.test_thinking_translate","api_key":""}`),
		})
		if err != nil {
			errCh <- err
			return
		}
		tr, ok := res.(thinkingTranslateTestResult)
		if !ok || tr.OK {
			errCh <- errors.New("expected ok=false on canceled probe")
			return
		}
		errCh <- nil
	}()
	select {
	case <-probeStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("probe did not start")
	}
	reqCancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("canceled probe failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RequestContext did not respond to ctx cancellation")
	}

	// 验证 Mux.Drain() 双路由挂载时可幂等排空并回收在途翻译请求
	var m core.Mux
	m.HandleAsync("system.translate_thinking", h)
	m.HandleAsync("system.test_thinking_translate", h)

	longText := "This is a sufficiently long English reasoning trace to ensure the heuristic passes and hits the mock upstream server."
	go func() {
		_, _ = h.RequestContext(context.Background(), nil, core.Request{
			Method: "system.translate_thinking",
			Raw:    json.RawMessage(`{"text":` + quoted(longText) + `,"lang":"zh-Hans","manual":true}`),
		})
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight translate request did not reach mock upstream")
	}
	if h.Idle() {
		t.Fatal("handler should report not idle while flight is active")
	}

	drainDone := make(chan struct{})
	go func() {
		m.Drain()
		// 再次调用 Drain 验证幂等性
		h.Drain()
		close(drainDone)
	}()
	select {
	case <-drainDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Mux.Drain did not finish promptly")
	}
	if !h.Idle() {
		t.Fatal("handler should report idle after Drain")
	}
}

func quotedInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
