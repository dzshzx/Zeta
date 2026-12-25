package sessions

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestSettingsHandlerNotifiesAndBroadcastsOnKeyRotation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store := sysops.NewSettingsStore(filepath.Join(dir, "settings.json"), "", nil)

	var authMode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantAuth := "Bearer sk-good-key-1234567890"
		if authMode.Load() == 0 || r.Header.Get("Authorization") != wantAuth {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"这是翻译后的思考内容。"}}]}`))
	}))
	defer srv.Close()

	svc := thinktranslate.NewService(thinktranslate.Config{})
	defer svc.Drain()

	var onChangedCalls atomic.Int32
	store.OnChange(func(_, snap sessionproto.CoreSettings) {
		onChangedCalls.Add(1)
		_, key, err := store.ReadThinkingTranslateConfig()
		if err != nil {
			t.Errorf("ReadThinkingTranslateConfig: %v", err)
			return
		}
		if err := svc.UpdateConfig(thinktranslate.Config{
			Enabled: snap.ThinkingTranslateEnabled,
			BaseURL: snap.ThinkingTranslateBaseURL,
			APIKey:  key,
			Model:   snap.ThinkingTranslateModel,
		}); err != nil {
			t.Errorf("UpdateConfig: %v", err)
		}
	})
	h := NewSettingsHandler(store)

	// 通过真实 core.Server 启动一个订阅客户端，验证 settings_watch 推送与不含明文密钥。
	sock := filepath.Join(dir, "core.sock")
	lock := filepath.Join(dir, "core.lock")
	server, err := core.Listen(core.Paths{Socket: sock, Lock: lock}, core.Info{Protocol: core.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	var m core.Mux
	m.Handle("system.settings", h)
	m.Handle("system.set_settings", h)
	m.Handle("system.settings_watch", h)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, &m, time.Minute) }()
	defer func() {
		cancel()
		<-done
	}()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	sc := bufio.NewScanner(conn)
	readLine := func() string {
		t.Helper()
		if !sc.Scan() {
			t.Fatalf("unexpected EOF: %v", sc.Err())
		}
		return sc.Text()
	}
	send := func(line string) {
		t.Helper()
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}

	// core_hello + core.client 握手
	_ = readLine()
	send(`{"id":1,"method":"core.client","protocol":` + jsonInt(core.Protocol) + `,"lang":"zh-Hans"}`)
	_ = readLine()

	// 订阅 settings_watch（先收到初始推送，再收到 reply）
	send(`{"id":2,"method":"system.settings_watch","watch":true}`)
	_ = readLine()
	_ = readLine()

	// 1. 写入错误密钥并启用翻译
	badKey := "sk-wrong-key-0000000000"
	patch1, _ := json.Marshal(map[string]any{
		"id":                          3,
		"method":                      "system.set_settings",
		"thinking_translate_enabled":  true,
		"thinking_translate_base_url": srv.URL + "/v1",
		"thinking_translate_model":    "gpt-4o-mini",
		"thinking_translate_api_key":  badKey,
	})
	send(string(patch1))
	push1 := readLine()
	reply1 := readLine()
	if strings.Contains(push1, badKey) || strings.Contains(reply1, badKey) {
		t.Fatalf("plaintext key leaked in wire messages: push=%s reply=%s", push1, reply1)
	}
	cs1, err := sessionproto.ParseCoreSettings([]byte(push1))
	if err != nil {
		t.Fatalf("ParseCoreSettings(push1): %v (%s)", err, push1)
	}
	if !cs1.ThinkingTranslateHasKey || cs1.ThinkingTranslateKeyRev != 1 {
		t.Fatalf("push1 unexpected: %#v", cs1)
	}

	// 自动翻译失败后记入 autoFailed
	longEnglish := "Let me carefully analyze the architecture of this distributed system and verify every concurrency invariant before writing code."
	resFail := svc.Translate(context.Background(), thinktranslate.Request{Text: longEnglish, Lang: "zh-Hans", Manual: false})
	if resFail.Status != thinktranslate.StatusError {
		t.Fatalf("expected error with bad key, got %#v", resFail)
	}
	// 再次自动翻译直接命中 autoFailed，不打上游
	resCachedFail := svc.Translate(context.Background(), thinktranslate.Request{Text: longEnglish, Lang: "zh-Hans", Manual: false})
	if resCachedFail.Status != thinktranslate.StatusError || !strings.Contains(resCachedFail.Reason, "previously failed") {
		t.Fatalf("expected autoFailed hit, got %#v", resCachedFail)
	}

	// 2. 原地轮换为正确密钥（HasKey 仍为 true，KeyRev 递增到 2），应触发 onChanged 清 autoFailed 并广播推送
	authMode.Store(1)
	goodKey := "sk-good-key-1234567890"
	patch2, _ := json.Marshal(map[string]any{
		"id":                         4,
		"method":                     "system.set_settings",
		"thinking_translate_api_key": goodKey,
	})
	send(string(patch2))
	push2 := readLine()
	reply2 := readLine()
	if strings.Contains(push2, goodKey) || strings.Contains(reply2, goodKey) {
		t.Fatalf("plaintext goodKey leaked in wire messages: push=%s reply=%s", push2, reply2)
	}
	cs2, err := sessionproto.ParseCoreSettings([]byte(push2))
	if err != nil {
		t.Fatalf("ParseCoreSettings(push2): %v", err)
	}
	if !cs2.ThinkingTranslateHasKey || cs2.ThinkingTranslateKeyRev != 2 {
		t.Fatalf("push2 should bump KeyRev to 2: %#v", cs2)
	}
	if onChangedCalls.Load() != 2 {
		t.Fatalf("onChanged call count = %d, want 2", onChangedCalls.Load())
	}

	// 热更新后自动翻译立即成功（autoFailed 已被清空且新密钥已生效）
	resOK := svc.Translate(context.Background(), thinktranslate.Request{Text: longEnglish, Lang: "zh-Hans", Manual: false})
	if resOK.Status != thinktranslate.StatusTranslated || resOK.Translation != "这是翻译后的思考内容。" {
		t.Fatalf("expected translated after key rotation, got %#v", resOK)
	}

	// 3. 写入完全相同的密钥：changed=false，不触发 onChanged 也不发多余推送
	patch3, _ := json.Marshal(map[string]any{
		"id":                         5,
		"method":                     "system.set_settings",
		"thinking_translate_api_key": goodKey,
	})
	send(string(patch3))
	reply3 := readLine()
	if !strings.Contains(reply3, `"type":"zeta_reply"`) {
		t.Fatalf("expected direct zeta_reply without broadcast push, got %s", reply3)
	}
	if onChangedCalls.Load() != 2 {
		t.Fatalf("unchanged key should not trigger onChanged, count=%d", onChangedCalls.Load())
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestSettingsHandlerServesSnapshotWhenKeyFileIsCorrupt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	keyPath := filepath.Join(dir, "thinking-translate-key")
	store := sysops.NewSettingsStore(settingsPath, "", nil)
	autoOff := false
	idle30 := 30
	baseURL := "https://api.example.com/v1"
	model := "gpt-4o-mini"
	if _, _, err := store.Update(sessionproto.CoreSettingsPatch{
		AutoTitle:                &autoOff,
		IdleMinutes:              &idle30,
		ThinkingTranslateBaseURL: &baseURL,
		ThinkingTranslateModel:   &model,
	}); err != nil {
		t.Fatal(err)
	}
	// 写入超长坏密钥文件（> 64 KiB）
	if err := os.WriteFile(keyPath, make([]byte, (64<<10)+1), 0o600); err != nil {
		t.Fatal(err)
	}

	h := NewSettingsHandler(store)
	sock := filepath.Join(dir, "core.sock")
	lock := filepath.Join(dir, "core.lock")
	server, err := core.Listen(core.Paths{Socket: sock, Lock: lock}, core.Info{Protocol: core.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	var m core.Mux
	m.Handle("system.settings", h)
	m.Handle("system.set_settings", h)
	m.Handle("system.settings_watch", h)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, &m, time.Minute) }()
	defer func() {
		cancel()
		<-done
	}()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	sc := bufio.NewScanner(conn)
	readLine := func() string {
		t.Helper()
		if !sc.Scan() {
			t.Fatalf("unexpected EOF: %v", sc.Err())
		}
		return sc.Text()
	}
	send := func(line string) {
		t.Helper()
		if _, err := conn.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}

	_ = readLine()
	send(`{"id":1,"method":"core.client","protocol":` + jsonInt(core.Protocol) + `,"lang":"zh-Hans"}`)
	_ = readLine()

	// 1. system.settings 在坏密钥文件下仍应返回 settings.json 快照（HasKey=false），不得整体失败
	send(`{"id":2,"method":"system.settings"}`)
	replyLine := readLine()
	var reply struct {
		OK     bool            `json:"ok"`
		Error  string          `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal([]byte(replyLine), &reply); err != nil {
		t.Fatalf("unmarshal reply: %v (%s)", err, replyLine)
	}
	if !reply.OK {
		t.Fatalf("坏密钥文件不应阻断 system.settings：reply=%s", replyLine)
	}
	var got sessionproto.CoreSettings
	if err := json.Unmarshal(reply.Result, &got); err != nil {
		t.Fatalf("unmarshal CoreSettings: %v (%s)", err, reply.Result)
	}
	if got.AutoTitle || got.IdleMinutes != 30 || got.ThinkingTranslateBaseURL != baseURL || got.ThinkingTranslateHasKey {
		t.Fatalf("system.settings 降级快照不符：%+v", got)
	}

	// 2. system.settings_watch 在坏密钥文件下仍应推送初始快照（HasKey=false）
	send(`{"id":3,"method":"system.settings_watch","watch":true}`)
	first := readLine()
	if !strings.Contains(first, `"type":"system.settings"`) {
		t.Fatalf("坏密钥文件下 settings_watch 应先推送初始快照，实得：%s", first)
	}
	pushed, err := sessionproto.ParseCoreSettings([]byte(first))
	if err != nil {
		t.Fatalf("ParseCoreSettings(push): %v (%s)", err, first)
	}
	if pushed.IdleMinutes != 30 || pushed.ThinkingTranslateHasKey {
		t.Fatalf("settings_watch 初始降级快照不符：%+v", pushed)
	}
	_ = readLine()
}
