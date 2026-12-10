package agy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const fakeAgyEnv = "ZETA_AGY_TEST_FAKE_AGY"

func TestMain(m *testing.M) {
	if os.Getenv(fakeAgyEnv) == "1" {
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func setupAgyHost(t *testing.T) (string, *Host) {
	t.Helper()
	home := t.TempDir()
	h := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	h.Wait = 100 * time.Millisecond
	return home, h
}

func writeFakeToken(t *testing.T, home, content string) {
	t.Helper()
	p := oauthTokenPath(home)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func loggedInAgy(t *testing.T) (string, *Host) {
	t.Helper()
	home, h := setupAgyHost(t)
	writeFakeToken(t, home, "opaque-oauth-token-alpha")
	if name, err := h.Save(context.Background()); err != nil || name != "agy-a" {
		t.Fatalf("Save = %q, %v", name, err)
	}
	return home, h
}

func writeAgySettings(t *testing.T, home, content string) {
	t.Helper()
	p := agySettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readAgySettings(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(agySettingsPath(home))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("settings.json 不是 JSON：%s", data)
	}
	return m
}

func saveRelays(t *testing.T, h *Host, relays ...accounts.RelayInput) {
	t.Helper()
	for _, r := range relays {
		r.BaseURL, r.Key, r.Create = "https://relay.example.com", "k-"+r.Name, true
		if err := h.SaveRelay(context.Background(), r); err != nil {
			t.Fatalf("SaveRelay %s: %v", r.Name, err)
		}
	}
}

func TestRelaySettingsHooksRestoreAndValidate(t *testing.T) {
	home, h := loggedInAgy(t)
	ctx := context.Background()
	writeAgySettings(t, home, `{"model":"user-model","ui":{"theme":"dark"}}`)
	// 中转保留名仍为 "agy"
	var said *locales.Error
	if err := h.SaveRelay(ctx, accounts.RelayInput{Name: "agy", Key: "k-agy", Create: true}); !errors.As(err, &said) || said.Key != "errAgyRelayName" {
		t.Fatalf("SaveRelay(\"agy\") = %v, want errAgyRelayName", err)
	}
	saveRelays(t, h,
		accounts.RelayInput{Name: "r1", Model: "gemini-2.5-pro"},
		accounts.RelayInput{Name: "r2", Model: "gemini-2.5-flash"},
		accounts.RelayInput{Name: "r3"})
	user := map[string]any{"model": "user-model", "ui": map[string]any{"theme": "dark"}}
	onRelay := func(model string) map[string]any {
		return map[string]any{"model": model, "modelProvider": "gemini", "ui": map[string]any{"theme": "dark"}}
	}
	for _, step := range []struct {
		to   string
		want map[string]any
	}{
		{"r1", onRelay("gemini-2.5-pro")},
		{"r2", onRelay("gemini-2.5-flash")},
		{"agy-a", user},
		{"r3", onRelay("user-model")},
		{"agy-a", user},
	} {
		if err := h.Switch(ctx, step.to); err != nil {
			t.Fatalf("Switch %s: %v", step.to, err)
		}
		if got := readAgySettings(t, home); !reflect.DeepEqual(got, step.want) {
			t.Fatalf("换到 %s 后 settings.json = %v, want %v", step.to, got, step.want)
		}
	}

	// 用户原本没设 model：换回账号时移除中转写入的 model
	writeAgySettings(t, home, `{"ui":{"theme":"dark"}}`)
	if err := h.Switch(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	if err := h.Switch(ctx, "agy-a"); err != nil {
		t.Fatal(err)
	}
	if got := readAgySettings(t, home); !reflect.DeepEqual(got, map[string]any{"ui": map[string]any{"theme": "dark"}}) {
		t.Fatalf("settings.json = %v", got)
	}
}

func TestRelayRefusedWhenAgySettingsInvalidOrUnreadable(t *testing.T) {
	home, h := loggedInAgy(t)
	ctx := context.Background()
	saveRelays(t, h, accounts.RelayInput{Name: "r1", Model: "gemini-2.5-pro"})

	writeAgySettings(t, home, "{broken")
	wantInvalid := func(what string, err error) {
		t.Helper()
		var coded interface{ Code() string }
		if !errors.As(err, &coded) || coded.Code() != "cfgSettingsInvalid" {
			t.Fatalf("%s：%v", what, err)
		}
		if data, _ := os.ReadFile(agySettingsPath(home)); string(data) != "{broken" {
			t.Fatalf("%s 后 settings.json 被改写：%s", what, data)
		}
	}
	wantInvalid("换到中转", h.Switch(ctx, "r1"))
	if tok, _ := os.ReadFile(oauthTokenPath(home)); string(tok) != "opaque-oauth-token-alpha" {
		t.Fatalf("令牌不应被删：%q", tok)
	}

	writeAgySettings(t, home, "{}")
	if err := h.Switch(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	writeAgySettings(t, home, "{broken")
	_, err := store.SetRelayDefaultModel(ctx, home, "gemini-2.5-flash")
	wantInvalid("改在用中转的默认模型", err)
	wantInvalid("改在用中转", h.SaveRelay(ctx, accounts.RelayInput{Name: "r1", BaseURL: "https://relay.example.com", Model: "gemini-2.5-flash"}))
	if got, _ := store.RelayDefaultModel(ctx, home); got != "gemini-2.5-pro" {
		t.Fatalf("改不成时中转模型不应变：%q", got)
	}
	if err := h.Switch(ctx, "agy-a"); err != nil {
		t.Fatalf("从中转换回账号时坏 settings.json 不应阻断：%v", err)
	}

	// settings.json 是目录时应拦下切换
	home2, h2 := loggedInAgy(t)
	saveRelays(t, h2, accounts.RelayInput{Name: "r1", Model: "gemini-2.5-pro"})
	if err := os.MkdirAll(agySettingsPath(home2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h2.Switch(ctx, "r1"); err == nil {
		t.Fatal("settings.json 是目录时应报错")
	}
}

func TestRelayModelsGeminiAndOpenAICompat(t *testing.T) {
	_, h := setupAgyHost(t)
	var sawHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawHeader = r.Header.Get("x-goog-api-key")
		if r.URL.Path != "/v1beta/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{
			"models": [
				{"name": "models/gemini-2.5-pro", "displayName": "Gemini 2.5 Pro"},
				{"name": "models/gemini-2.5-flash", "displayName": ""}
			],
			"data": [
				{"id": "custom-model-1", "display_name": "Custom One"}
			]
		}`))
	}))
	defer srv.Close()

	models, err := h.RelayModels(context.Background(), accounts.ModelsQuery{BaseURL: srv.URL, Key: "test-api-key"})
	if err != nil {
		t.Fatalf("RelayModels: %v", err)
	}
	if sawHeader != "test-api-key" || len(models) != 3 || models[0].ID != "gemini-2.5-pro" || models[2].ID != "custom-model-1" {
		t.Fatalf("sawHeader=%q models=%+v", sawHeader, models)
	}
}

func TestQueryUsageParsingAndActiveWindow(t *testing.T) {
	home, h := setupAgyHost(t)
	writeFakeToken(t, home, "active-sub-token")

	origRunner := UsageCommandFunc
	origCredits := CreditsCommandFunc
	t.Cleanup(func() {
		UsageCommandFunc = origRunner
		CreditsCommandFunc = origCredits
	})
	CreditsCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":2331}}}`), nil
	}
	UsageCommandFunc = func(_ context.Context, gotHome string) ([]byte, error) {
		if gotHome != home {
			t.Errorf("home = %q, want %q", gotHome, home)
		}
		return []byte(`{"conversation_id":"","status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
			`{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":1.0,"reset_time":"1970-01-01T00:00:00Z"},{"id":"gemini-5h","window":"5h","remaining_fraction":0.75,"reset_time":"2026-12-01T12:00:00Z"}]},` +
			`{"name":"Claude and GPT models","buckets":[{"id":"3p-5h","window":"5h","remaining_fraction":0.4,"reset_time":"2026-12-01T10:00:00Z"}]}]}}}`), nil
	}

	raw, err := QueryUsageJSON(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsageJSON: %v", err)
	}
	qs := NewQuotaStore(home)
	snap, fresh, err := qs.Usage(raw, time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC))
	if err != nil || !fresh || snap.Plan != "Antigravity" || len(snap.Windows) != 3 {
		t.Fatalf("Usage: snap=%+v fresh=%v err=%v", snap, fresh, err)
	}
	if snap.Windows[0].Scope != "Gemini" || !snap.Windows[0].ResetsAt.IsZero() || !snap.Windows[0].Active ||
		coreapi.FormatPercent(snap.Windows[1].Used*100, snap.Windows[1].Step) != "25" || snap.Windows[2].Scope != "Claude / GPT" || coreapi.FormatPercent(snap.Windows[2].Used*100, snap.Windows[2].Step) != "60" {
		t.Fatalf("unexpected windows: %+v", snap.Windows)
	}
	if snap.Extra == nil || !snap.Extra.Enabled || snap.Extra.Currency != "credits" ||
		snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 2331 ||
		snap.Extra.DecimalPlaces == nil || *snap.Extra.DecimalPlaces != 0 {
		t.Fatalf("unexpected credits extra: %+v", snap.Extra)
	}

	// 切到中转后拒绝查询额度
	saveRelays(t, h, accounts.RelayInput{Name: "r1"})
	if err := h.Switch(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	_, err = QueryUsageJSON(context.Background(), home)
	var coded interface{ Code() string }
	if !errors.As(err, &coded) || coded.Code() != sessionproto.CodeNoSubscription {
		t.Fatalf("on relay want CodeNoSubscription, got %v", err)
	}
}

func TestQueryUsageSubcommandErrorsAndLoggedOutSkip(t *testing.T) {
	t.Run("sign_in_required_maps_to_no_subscription", func(t *testing.T) {
		home, _ := setupAgyHost(t)
		writeFakeToken(t, home, "expired-token")
		bin := filepath.Join(t.TempDir(), "fake-agy")
		script := "#!/bin/bash\nprintf 'Error: Please sign in to view account usage.\\n' >&2; exit 1\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ZETA_AGY_BIN", bin)
		_, err := QueryUsageJSON(context.Background(), home)
		var coded interface{ Code() string }
		if !errors.As(err, &coded) || coded.Code() != sessionproto.CodeNoSubscription {
			t.Fatalf("want CodeNoSubscription, got %v", err)
		}
	})

	t.Run("logged_out_skips_process", func(t *testing.T) {
		home, _ := setupAgyHost(t)
		orig := UsageCommandFunc
		origCredits := CreditsCommandFunc
		t.Cleanup(func() {
			UsageCommandFunc = orig
			CreditsCommandFunc = origCredits
		})
		UsageCommandFunc = func(context.Context, string) ([]byte, error) {
			t.Fatal("未登录不应调用 UsageCommandFunc")
			return nil, nil
		}
		CreditsCommandFunc = func(context.Context, string) ([]byte, error) {
			t.Fatal("未登录不应调用 CreditsCommandFunc")
			return nil, nil
		}
		_, err := QueryUsageJSON(context.Background(), home)
		var coded interface{ Code() string }
		if !errors.As(err, &coded) || coded.Code() != sessionproto.CodeNoSubscription {
			t.Fatalf("want CodeNoSubscription, got %v", err)
		}
	})
}

const printAgyLoginURL = `printf "Visit https://accounts.google.com/o/oauth2/v2/auth?client_id=test\nPaste code > "; `

func waitPIDGone(t *testing.T, pidFile string) {
	t.Helper()
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, state, ok := accounts.ReadProcStat(pid); !ok || state == 'Z' {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLoginFlowPlainCodeAndCallbackURL(t *testing.T) {
	home, h := setupAgyHost(t)
	orig := LoginCommandFunc
	t.Cleanup(func() { LoginCommandFunc = orig })
	for _, tc := range []struct{ code, want string }{
		{"4/0AeanS0examplePlainCode", "agy-a"},
		{"  https://antigravity.google/oauth-callback?code=4/0CallbackCode\n", "agy-b"},
	} {
		tokenPath := oauthTokenPath(home)
		LoginCommandFunc = func(string) *exec.Cmd {
			script := printAgyLoginURL + `IFS= read -r line; [ -n "$line" ] || exit 1; mkdir -p "$(dirname "$1")"; printf "tok-%s" "$line" > "$1"`
			return exec.Command("bash", "-c", script, "--", tokenPath)
		}
		var flow LoginFlow
		started, err := flow.Start(context.Background(), h)
		if err != nil || started["name"] != tc.want {
			t.Fatalf("Start = %+v, %v", started, err)
		}
		res, err := flow.Submit(context.Background(), h, tc.code)
		if err != nil || res["name"] != tc.want {
			t.Fatalf("Submit = %+v, %v", res, err)
		}
	}
}

func TestLoginFlowCancelAndTimeoutRestore(t *testing.T) {
	home, h := loggedInAgy(t)
	orig := LoginCommandFunc
	t.Cleanup(func() { LoginCommandFunc = orig })
	pidFile := filepath.Join(t.TempDir(), "pid")
	LoginCommandFunc = func(string) *exec.Cmd {
		return exec.Command("bash", "-c", `echo $$ > "$1"; `+printAgyLoginURL+`IFS= read -r line`, "--", pidFile)
	}
	var flow LoginFlow
	if _, err := flow.Start(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	flow.Cancel()
	waitPIDGone(t, pidFile)
	if tok, _ := os.ReadFile(oauthTokenPath(home)); string(tok) != "opaque-oauth-token-alpha" {
		t.Fatalf("Cancel 后应恢复原令牌：%q", tok)
	}
	if _, err := flow.Submit(context.Background(), h, "4/0Code"); err == nil {
		t.Fatal("取消后不应接受授权码")
	}

	oldWait := loginURLWait
	loginURLWait = 80 * time.Millisecond
	t.Cleanup(func() { loginURLWait = oldWait })
	LoginCommandFunc = func(string) *exec.Cmd {
		return exec.Command("bash", "-c", `IFS= read -r line`)
	}
	var flow2 LoginFlow
	_, err := flow2.Start(context.Background(), h)
	var said *locales.Error
	if !errors.As(err, &said) || said.Key != "errLoginURLTimeout" {
		t.Fatalf("want errLoginURLTimeout, got %v", err)
	}
	if tok, _ := os.ReadFile(oauthTokenPath(home)); string(tok) != "opaque-oauth-token-alpha" {
		t.Fatalf("超时后应恢复原令牌：%q", tok)
	}
}

func spawnFakeAgy(t *testing.T, home string, args []string, env ...string) (int, io.Closer) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "agy")
	if err := fsutil.LinkExecutable(bin); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), fakeAgyEnv + "=1"}, env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	buf := make([]byte, len("ready\n"))
	if _, err := io.ReadFull(stdout, buf); err != nil || string(buf) != "ready\n" {
		t.Fatalf("假 agy 未就绪：%q %v", buf, err)
	}
	return cmd.Process.Pid, stdin
}

func TestScanAgyProcsFiltersAndBlocks(t *testing.T) {
	home, h := loggedInAgy(t)
	h.Wait = time.Hour
	saveRelays(t, h, accounts.RelayInput{Name: "r1"})

	// 别的家目录和短命令 usage 不算阻碍
	spawnFakeAgy(t, t.TempDir(), nil)
	spawnFakeAgy(t, home, []string{"usage", "--json"})
	if procs := h.Procs(); len(procs) != 0 {
		t.Fatalf("无关进程不应算作阻碍：%+v", procs)
	}

	// 同家目录别处运行的 agy -> errAgyBlockedElsewhere
	pid, _ := spawnFakeAgy(t, home, nil)
	var busy *accounts.BusyError
	if err := h.Switch(context.Background(), "r1"); !errors.As(err, &busy) || busy.Own || busy.Blocker.Key != "errAgyBlockedElsewhere" {
		t.Fatalf("want errAgyBlockedElsewhere, got %+v (%v)", busy, err)
	}
	st, err := h.List(context.Background())
	if err != nil || len(st.Procs) != 1 || st.Procs[0].PID != pid || st.Blocker == "" {
		t.Fatalf("List procs=%+v blocker=%q err=%v", st.Procs, st.Blocker, err)
	}
}

func TestActiveRelayModelSyncAndRestore(t *testing.T) {
	home, h := loggedInAgy(t)
	ctx := context.Background()
	// 初始 OAuth 模型写入 settings.json，权限 0600 验证不会降权
	settingsPath := agySettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, []byte(`{"model":"oauth-orig-model"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 新建未设模型的中转并切过去，此时不应覆盖原模型
	saveRelays(t, h, accounts.RelayInput{Name: "r1"})
	if err := h.Switch(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	readModel := func() string {
		t.Helper()
		raw, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		v, _ := m["model"].(string)
		return v
	}
	if got := readModel(); got != "oauth-orig-model" {
		t.Fatalf("切到无模型中转后 model = %q, want oauth-orig-model", got)
	}

	// 在用期间设置默认模型，应写入中转模型并记录原模型，且保留 0600 权限
	if active, err := h.Store.SetRelayDefaultModel(ctx, home, "gemini-2.5-pro"); err != nil || !active {
		t.Fatalf("SetRelayDefaultModel: active=%v err=%v", active, err)
	}
	if got := readModel(); got != "gemini-2.5-pro" {
		t.Fatalf("设置中转模型后 model = %q, want gemini-2.5-pro", got)
	}
	if info, err := os.Stat(settingsPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("settings.json 权限应保持 0600，得到 %v (err=%v)", info.Mode().Perm(), err)
	}

	// 清空默认模型应立即恢复原 OAuth 模型
	if active, err := h.Store.SetRelayDefaultModel(ctx, home, ""); err != nil || !active {
		t.Fatalf("清空 SetRelayDefaultModel: active=%v err=%v", active, err)
	}
	if got := readModel(); got != "oauth-orig-model" {
		t.Fatalf("清空中转模型后 model = %q, want oauth-orig-model", got)
	}

	// 再次通过 SaveRelay 设置默认模型，随后切回账号也应恢复原 OAuth 模型
	if err := h.SaveRelay(ctx, accounts.RelayInput{Name: "r1", BaseURL: "https://relay.example.com", Model: "gemini-2.5-flash"}); err != nil {
		t.Fatal(err)
	}
	if got := readModel(); got != "gemini-2.5-flash" {
		t.Fatalf("SaveRelay 写入模型后 model = %q, want gemini-2.5-flash", got)
	}
	if err := h.Switch(ctx, "agy-a"); err != nil {
		t.Fatal(err)
	}
	if got := readModel(); got != "oauth-orig-model" {
		t.Fatalf("切回账号后 model = %q, want oauth-orig-model", got)
	}
}

func TestAuthChangesClearAccountCachesAndKeepSecrets(t *testing.T) {
	home, h := loggedInAgy(t)
	ctx := context.Background()

	// 准备第二个已归档账号 agy-b 与中转 r1。
	if pending, err := h.PrepareLogin(ctx); err != nil || pending != "agy-b" {
		t.Fatalf("PrepareLogin = %q, %v", pending, err)
	}
	writeFakeToken(t, home, "opaque-oauth-token-beta")
	if got, err := h.FinishLogin(ctx, ""); err != nil || got != "agy-b" {
		t.Fatalf("FinishLogin = %q, %v", got, err)
	}
	saveRelays(t, h, accounts.RelayInput{Name: "r1"})

	writeFile := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	clearedPaths := []string{
		filepath.Join(AgyDir(home), "cache", "onboarding.json"),
		filepath.Join(AgyDir(home), "cache", "acp-auth-state.json"),
		filepath.Join(home, ".config", "antigravity", "credential-user-scope"),
	}
	keptPaths := []string{
		filepath.Join(home, ".config", "antigravity", "plugin-secrets.json"),
		filepath.Join(AgyDir(home), "jetski_state.pbtxt"),
		filepath.Join(AgyDir(home), "cache", "conversation_metadata.json"),
	}

	seedAll := func(t *testing.T) {
		t.Helper()
		writeFile(clearedPaths[0], `{"consumerOnboardingComplete":true,"onboardingComplete":true}`)
		writeFile(clearedPaths[1], `{"methodId":"oauth-personal"}`)
		writeFile(clearedPaths[2], "test-scope-value")
		writeFile(keptPaths[0], `{"sample":{}}`)
		writeFile(keptPaths[1], "post_onboarding {}")
		writeFile(keptPaths[2], `{"conversations":{}}`)
	}
	assertState := func(t *testing.T, step string) {
		t.Helper()
		for _, p := range clearedPaths {
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s 后应清理缓存 %s (err=%v)", step, p, err)
			}
		}
		for _, p := range keptPaths {
			if _, err := os.Stat(p); err != nil {
				t.Fatalf("%s 后不应删掉保留文件 %s: %v", step, p, err)
			}
		}
	}

	// 1. 账号切账号：agy-b -> agy-a
	seedAll(t)
	if err := h.Switch(ctx, "agy-a"); err != nil {
		t.Fatalf("Switch agy-a: %v", err)
	}
	assertState(t, "Switch agy-b -> agy-a")

	// 2. 账号切中转：agy-a -> r1
	seedAll(t)
	if err := h.Switch(ctx, "r1"); err != nil {
		t.Fatalf("Switch r1: %v", err)
	}
	assertState(t, "Switch agy-a -> r1")

	// 3. PrepareLogin 与 FinishLogin
	seedAll(t)
	pending, err := h.PrepareLogin(ctx)
	if err != nil {
		t.Fatalf("PrepareLogin 2: %v", err)
	}
	assertState(t, "PrepareLogin")

	seedAll(t)
	writeFakeToken(t, home, "opaque-oauth-token-gamma")
	if _, err := h.FinishLogin(ctx, pending); err != nil {
		t.Fatalf("FinishLogin 2: %v", err)
	}
	assertState(t, "FinishLogin")

	// 4. Logout
	seedAll(t)
	if err := h.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	assertState(t, "Logout")

	// 5. XDG_CONFIG_HOME 边界：仅当 HOME == home 时才清理 XDG_CONFIG_HOME 下的作用域文件，且保留其 plugin-secrets.json
	if err := h.Switch(ctx, "agy-a"); err != nil {
		t.Fatalf("Switch agy-a before XDG checks: %v", err)
	}
	customXDG := filepath.Join(t.TempDir(), "custom-xdg")
	customScope := filepath.Join(customXDG, "antigravity", "credential-user-scope")
	customSecrets := filepath.Join(customXDG, "antigravity", "plugin-secrets.json")
	writeFile(customScope, "xdg-scope-match")
	writeFile(customSecrets, `{"keep":true}`)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", customXDG)
	if err := h.Switch(ctx, "agy-b"); err != nil {
		t.Fatalf("Switch agy-b (HOME==home): %v", err)
	}
	if _, err := os.Stat(customScope); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("HOME == home 时应清理 %s (err=%v)", customScope, err)
	}
	if _, err := os.Stat(customSecrets); err != nil {
		t.Fatalf("HOME == home 时应保留 %s: %v", customSecrets, err)
	}

	// HOME != home 时不得触碰外部 XDG_CONFIG_HOME
	outsideHome := t.TempDir()
	outsideXDG := filepath.Join(t.TempDir(), "outside-xdg")
	outsideScope := filepath.Join(outsideXDG, "antigravity", "credential-user-scope")
	writeFile(outsideScope, "xdg-scope-outside")
	t.Setenv("HOME", outsideHome)
	t.Setenv("XDG_CONFIG_HOME", outsideXDG)
	if err := h.Switch(ctx, "agy-a"); err != nil {
		t.Fatalf("Switch agy-a (HOME!=home): %v", err)
	}
	if got, err := os.ReadFile(outsideScope); err != nil || string(got) != "xdg-scope-outside" {
		t.Fatalf("HOME != home 时不得删改外部 %s: got=%q err=%v", outsideScope, got, err)
	}
}

func TestAgyStableAccountIDRefreshAndFallback(t *testing.T) {
	ctx := context.Background()

	// 1. 提取顶层 id_token_email（忽略大小写），OAuth access_token 刷新后写回槽位且身份键、套餐与额度不漂移。
	home1, h1 := setupAgyHost(t)
	tok1 := `{"id_token_email":"User@Example.com","access_token":"agy-access-v1","refresh_token":"agy-rt"}`
	tok2 := `{"id_token_email":"user@example.com","access_token":"agy-access-v2","refresh_token":"agy-rt"}`
	writeFakeToken(t, home1, tok1)
	name, err := h1.Save(ctx)
	if err != nil || name != "agy-a" {
		t.Fatalf("Save = (%q, %v)", name, err)
	}
	SaveCurrentPlan(home1, "Google AI Ultra")

	wantID := slotstore.AccountKey("user@example.com", "")
	if got := store.ActiveAccountID(home1); got != wantID {
		t.Fatalf("ActiveAccountID = %q, want %q", got, wantID)
	}
	if got := store.SlotAccountID(home1, name); got != wantID {
		t.Fatalf("SlotAccountID = %q, want %q", got, wantID)
	}

	resetsAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	payload := []byte(`{"rate_limits_available":true,"subscription_type":"antigravity","rate_limits":{"limits":[{"kind":"session","group":"session","percent":20,"resets_at":"` + resetsAt + `","is_active":true}]}}`)
	qs1 := NewQuotaStore(home1)
	if _, fresh, err := qs1.Usage(payload, time.Now()); err != nil || !fresh {
		t.Fatalf("Usage: fresh=%v err=%v", fresh, err)
	}

	writeFakeToken(t, home1, tok2)
	st, err := h1.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != name || st.Current.Plan != "Google AI Ultra" {
		t.Fatalf("刷新后 List = %+v (%v)", st.Current, err)
	}
	if slotRaw, err := os.ReadFile(store.SlotPath(home1, name)); err != nil || string(slotRaw) != tok2 {
		t.Fatalf("刷新后的 agy 令牌未写回槽位：%q (%v)", string(slotRaw), err)
	}
	if snap, err := qs1.Get(); err != nil || snap == nil || snap.Plan != "Google AI Ultra" || coreapi.FormatPercent(snap.Windows[0].Used*100, snap.Windows[0].Step) != "20" {
		t.Fatalf("刷新后额度缓存异常：%+v (%v)", snap, err)
	}
	entries, err := os.ReadDir(filepath.Join(home1, ".cache/zeta-quota"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("刷新后不应产生孤立缓存文件：len=%d err=%v", len(entries), err)
	}

	// 跨机使用不同访问令牌与不同大小写邮箱，产出相同账号 ID。
	home2, _ := setupAgyHost(t)
	writeFakeToken(t, home2, `{"id_token_email":"  USER@example.com ","access_token":"agy-other-host"}`)
	if got := store.ActiveAccountID(home2); got != wantID {
		t.Fatalf("跨机 ActiveAccountID = %q, want %q", got, wantID)
	}

	// 2. 缺失 id_token_email 时回退完整文件指纹前 16 位。
	homeFallback, _ := setupAgyHost(t)
	writeFakeToken(t, homeFallback, `{"access_token":"opaque-without-email"}`)
	fp, ok := store.FileFingerprint(oauthTokenPath(homeFallback))
	if !ok {
		t.Fatal("missing fallback fp")
	}
	if got, want := store.ActiveAccountID(homeFallback), slotstore.PlanKey(fp); got != want {
		t.Fatalf("缺失 id_token_email 回退键 = %q, want %q", got, want)
	}
}

func TestAgyEmailDisplaySingleAndMultiAccount(t *testing.T) {
	ctx := context.Background()
	home, h := setupAgyHost(t)

	// 单账号未建槽位，直接从 id_token_email 读取邮箱，且 SaveCurrentPlan 不清掉邮箱。
	writeFakeToken(t, home, `{"id_token_email":"alice@example.com","access_token":"tok-a"}`)
	SaveCurrentPlan(home, "Google AI Pro")
	st, err := h.List(ctx)
	if err != nil || st.Current == nil || st.Current.Email != "alice@example.com" || st.Current.Plan != "Google AI Pro" {
		t.Fatalf("单账号 agy 邮箱/套餐不对：%+v (%v)", st.Current, err)
	}

	// 建槽位并新增第二个账号，切回后两者都显示邮箱。
	if _, err := h.PrepareLogin(ctx); err != nil {
		t.Fatalf("PrepareLogin: %v", err)
	}
	writeFakeToken(t, home, `{"id_token_email":"bob@example.com","access_token":"tok-b"}`)
	if _, err := h.FinishLogin(ctx, ""); err != nil {
		t.Fatalf("FinishLogin: %v", err)
	}
	st, err = h.List(ctx)
	if err != nil || st.Current == nil || st.Current.Email != "bob@example.com" || len(st.Accounts) != 2 {
		t.Fatalf("多账号 agy List 异常：%+v (%v)", st, err)
	}
	if st.Accounts[1].Email != "alice@example.com" {
		t.Fatalf("未选中槽位缺少邮箱：%+v", st.Accounts[1])
	}
}

// 登录记下新号后问一次套餐名存下；问不到时套餐名仍是占位的 Antigravity，带「套餐未知」的种类码，额度也一样。
func TestLoginProbesPlanAndUnknownUntilKnown(t *testing.T) {
	home, h := setupAgyHost(t)
	orig := LoginCommandFunc
	t.Cleanup(func() { LoginCommandFunc = orig })
	tokenPath := oauthTokenPath(home)
	LoginCommandFunc = func(string) *exec.Cmd {
		script := printAgyLoginURL + `IFS= read -r line; mkdir -p "$(dirname "$1")"; printf "tok-%s" "$line" > "$1"`
		return exec.Command("bash", "-c", script, "--", tokenPath)
	}
	login := func(code string, probe func(context.Context, string) (string, error)) accounts.Account {
		t.Helper()
		h.ProbePlan = probe
		var flow LoginFlow
		if _, err := flow.Start(context.Background(), h); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if _, err := flow.Submit(context.Background(), h, code); err != nil {
			t.Fatalf("Submit: %v", err)
		}
		st, err := h.List(context.Background())
		if err != nil || st.Current == nil {
			t.Fatalf("List = %+v, %v", st, err)
		}
		return *st.Current
	}

	cur := login("4/0FirstCode", func(context.Context, string) (string, error) { return "", errors.New("agy acp 没起来") })
	if cur.Plan != "Antigravity" || cur.PlanCode != accounts.PlanUnknown {
		t.Fatalf("问不到套餐时 = %q/%q，want Antigravity/planUnknown", cur.Plan, cur.PlanCode)
	}
	resetsAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	payload := []byte(`{"rate_limits_available":true,"subscription_type":"antigravity","rate_limits":{"limits":[{"kind":"session","group":"session","percent":20,"resets_at":"` + resetsAt + `","is_active":true}]}}`)
	qs := NewQuotaStore(home)
	if _, _, err := qs.Usage(payload, time.Now()); err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if snap, err := qs.Get(); err != nil || snap == nil || snap.PlanCode != accounts.PlanUnknown {
		t.Fatalf("额度 = %+v, %v，want planUnknown", snap, err)
	}
	SaveCurrentPlan(home, "Google AI Pro")
	if snap, err := qs.Get(); err != nil || snap == nil || snap.Plan != "Google AI Pro" || snap.PlanCode != "" {
		t.Fatalf("知道套餐后额度 = %+v, %v", snap, err)
	}

	var probedHome string
	cur = login("4/0SecondCode", func(_ context.Context, home string) (string, error) {
		probedHome = home
		return "Google AI Ultra", nil
	})
	if probedHome != home || cur.Plan != "Google AI Ultra" || cur.PlanCode != "" {
		t.Fatalf("问到套餐后 = %q/%q（问的家目录 %q）", cur.Plan, cur.PlanCode, probedHome)
	}
}

// 存过的套餐名就是真的，哪怕恰好和占位名一样（Antigravity）也不说「套餐未知」；额度同样。
func TestSavedPlanEqualToPlaceholderIsKnown(t *testing.T) {
	home, h := loggedInAgy(t)
	SaveCurrentPlan(home, "Antigravity")
	st, err := h.List(context.Background())
	if err != nil || st.Current == nil || st.Current.Plan != "Antigravity" || st.Current.PlanCode != "" {
		t.Fatalf("List = %+v, %v", st.Current, err)
	}
	resetsAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	payload := []byte(`{"rate_limits_available":true,"subscription_type":"antigravity","rate_limits":{"limits":[{"kind":"session","group":"session","percent":20,"resets_at":"` + resetsAt + `","is_active":true}]}}`)
	qs := NewQuotaStore(home)
	if _, _, err := qs.Usage(payload, time.Now()); err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if snap, err := qs.Get(); err != nil || snap == nil || snap.Plan != "Antigravity" || snap.PlanCode != "" {
		t.Fatalf("额度 = %+v, %v", snap, err)
	}
}

// 问套餐的这几秒里换了号（在用的凭据变了）：问到的套餐不记到换上来的号名下。
func TestLoginProbeSkipsPlanAfterSwitch(t *testing.T) {
	home, h := setupAgyHost(t)
	orig := LoginCommandFunc
	t.Cleanup(func() { LoginCommandFunc = orig })
	tokenPath := oauthTokenPath(home)
	LoginCommandFunc = func(string) *exec.Cmd {
		script := printAgyLoginURL + `IFS= read -r line; mkdir -p "$(dirname "$1")"; printf "tok-%s" "$line" > "$1"`
		return exec.Command("bash", "-c", script, "--", tokenPath)
	}
	h.ProbePlan = func(context.Context, string) (string, error) {
		writeFakeToken(t, home, "tok-someone-else") // 别处换成了另一个号
		return "Google AI Ultra", nil
	}
	var flow LoginFlow
	if _, err := flow.Start(context.Background(), h); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := flow.Submit(context.Background(), h, "4/0Code"); err != nil {
		t.Fatalf("Submit: %v", err)
	}
	st, err := h.List(context.Background())
	if err != nil || st.Current == nil {
		t.Fatalf("List = %+v, %v", st, err)
	}
	if st.Current.Plan == "Google AI Ultra" {
		t.Fatalf("换上来的号被记成了新号的套餐：%+v", st.Current)
	}
}

func TestDefaultLoginCommandUsesLoginNoBrowser(t *testing.T) {
	cmd := defaultLoginCommand("/tmp/agy-home")
	joined := strings.Join(cmd.Args, " ")
	if !strings.Contains(joined, "login --no-browser") || strings.Contains(joined, "acp --login") {
		t.Fatalf("defaultLoginCommand 参数应使用 login --no-browser：%q", joined)
	}
	err := explainAgyLogin(`Error: token exchange failed: oauth2: "invalid_grant" "Malformed auth code."`)
	if err == nil || !strings.Contains(err.Error(), "授权码") && !strings.Contains(strings.ToLower(err.Error()), "rejected") && !strings.Contains(strings.ToLower(err.Error()), "invalid") {
		t.Fatalf("explainAgyLogin 应识别 invalid_grant：%v", err)
	}
}
