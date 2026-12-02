package agyacct

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func setupIsolatedAgyEnv(t *testing.T) (string, *Host) {
	t.Helper()
	home := t.TempDir()
	h := &Host{
		Home:    home,
		Lang:    "zh-Hans",
		Package: "zeta-test",
		Wait:    100 * time.Millisecond,
	}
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

func TestAccountLifecycleAndRelaySwitch(t *testing.T) {
	home, h := setupIsolatedAgyEnv(t)
	ctx := context.Background()

	writeFakeToken(t, home, "opaque-oauth-token-alpha")
	st, err := h.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != "" || st.Current.DisplayName != "Google OAuth" || !st.Current.Current {
		t.Fatalf("unexpected Current before save: %+v (%v)", st.Current, err)
	}
	if savedName, err := h.Save(ctx); err != nil || savedName != "agy" {
		t.Fatalf("Save = %q, %v; want agy", savedName, err)
	}
	if fi, err := os.Stat(tokenSlotPath(home, "agy")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("slot perm = %v, %v", fi, err)
	}

	nextName, err := h.PrepareLogin(ctx)
	if err != nil || nextName != "agy-b" {
		t.Fatalf("PrepareLogin = %q, %v; want agy-b", nextName, err)
	}
	writeFakeToken(t, home, "opaque-oauth-token-beta")
	if gotFinish, err := h.finishLogin(nextName); err != nil || gotFinish != "agy-b" {
		t.Fatalf("finishLogin = %q, %v", gotFinish, err)
	}

	verifyRelaySwitchAndRestore(t, ctx, home, h)
}

func verifyRelaySwitchAndRestore(t *testing.T, ctx context.Context, home string, h *Host) {
	t.Helper()
	err := h.SaveRelay(ctx, accounts.RelayInput{
		Name:    "my-gemini",
		BaseURL: "https://relay.example.com",
		Key:     "fake-gemini-key-123",
		Model:   "gemini-2.5-pro",
		Create:  true,
	})
	if err != nil || h.Switch(ctx, "my-gemini") != nil || CurrentRelay(home) != "my-gemini" {
		t.Fatalf("SaveRelay / Switch failed: %v", err)
	}
	envMap := ActiveRelayEnv(home)
	if envMap["GEMINI_API_KEY"] != "fake-gemini-key-123" || envMap["GOOGLE_GEMINI_BASE_URL"] != "https://relay.example.com" {
		t.Fatalf("ActiveRelayEnv = %+v", envMap)
	}
	if settingsRaw, err := os.ReadFile(agySettingsPath(home)); err != nil || !strings.Contains(string(settingsRaw), `"modelProvider": "gemini"`) {
		t.Fatalf("settings.json after relay switch: %s (%v)", settingsRaw, err)
	}

	if err := h.Switch(ctx, "agy"); err != nil || CurrentRelay(home) != "" || ActiveRelayEnv(home) != nil {
		t.Fatalf("Switch back to agy: %v", err)
	}
	if tokBytes, err := os.ReadFile(oauthTokenPath(home)); err != nil || string(tokBytes) != "opaque-oauth-token-alpha" {
		t.Fatalf("restored token mismatch: %q (%v)", tokBytes, err)
	}
	if settingsRaw, _ := os.ReadFile(agySettingsPath(home)); strings.Contains(string(settingsRaw), `"modelProvider"`) {
		t.Fatalf("expected modelProvider removed from settings.json: %s", settingsRaw)
	}
	if err := h.Remove(ctx, "agy-b"); err != nil || h.RemoveRelay(ctx, "my-gemini") != nil {
		t.Fatalf("Remove / RemoveRelay failed: %v", err)
	}
}

func TestRelayModelsGeminiAndOpenAICompat(t *testing.T) {
	_, h := setupIsolatedAgyEnv(t)
	ctx := context.Background()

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

	models, err := h.RelayModels(ctx, accounts.ModelsQuery{
		BaseURL: srv.URL,
		Key:     "test-api-key",
	})
	if err != nil {
		t.Fatalf("RelayModels: %v", err)
	}
	if sawHeader != "test-api-key" {
		t.Fatalf("x-goog-api-key = %q; want test-api-key", sawHeader)
	}
	if len(models) != 3 || models[0].ID != "gemini-2.5-pro" || models[0].DisplayName != "Gemini 2.5 Pro" || models[2].ID != "custom-model-1" {
		t.Fatalf("unexpected models: %+v", models)
	}
}

func TestLoginFlowAcceptsPlainCodeAndCallbackURL(t *testing.T) {
	home, h := setupIsolatedAgyEnv(t)
	ctx := context.Background()

	origCmd := LoginCommandFunc
	t.Cleanup(func() { LoginCommandFunc = origCmd })

	for _, tc := range []struct {
		name string
		code string
		want string
	}{
		{"plain_code", "4/0AeanS0examplePlainCode", "agy"},
		// 回调 URL 原样交给 agy（由它取出 code），只去掉首尾空白
		{"callback_url", "  https://antigravity.google/oauth-callback?code=4/0CallbackCode&scope=email\n", "agy-b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokenPath := oauthTokenPath(home)
			LoginCommandFunc = func(_ string) *exec.Cmd {
				script := `printf "Visit https://accounts.google.com/o/oauth2/v2/auth?client_id=test\nPaste code > "; IFS= read -r line; if [ -z "$line" ]; then exit 1; fi; mkdir -p "$(dirname "$1")"; printf "tok-%s" "$line" > "$1"; exit 0`
				return exec.Command("bash", "-c", script, "--", tokenPath)
			}
			var flow LoginFlow
			started, err := flow.Start(ctx, h)
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			if !strings.HasPrefix(started["url"], "https://accounts.google.com/") || started["name"] != tc.want {
				t.Fatalf("Start = %+v; want name %s", started, tc.want)
			}
			res, err := flow.Submit(ctx, h, tc.code)
			if err != nil {
				t.Fatalf("Submit: %v", err)
			}
			if res["name"] != tc.want {
				t.Fatalf("Submit = %+v; want %s", res, tc.want)
			}
			// 假 agy 把读到的那一行写成令牌：核对交给它的就是去掉首尾空白的输入，存档的也是这份令牌
			want := "tok-" + strings.TrimSpace(tc.code)
			if got, err := os.ReadFile(tokenPath); err != nil || string(got) != want {
				t.Fatalf("交给 agy 的授权码：令牌 %q (%v)，want %q", got, err, want)
			}
			if got, err := os.ReadFile(tokenSlotPath(home, tc.want)); err != nil || string(got) != want {
				t.Fatalf("存档的令牌 %q (%v)，want %q", got, err, want)
			}
		})
	}
}

func TestQueryUsageParsesSubcommandOutputAndCaches(t *testing.T) {
	home, h := setupIsolatedAgyEnv(t)
	writeFakeToken(t, home, "active-sub-token")

	origRunner := UsageCommandFunc
	t.Cleanup(func() { UsageCommandFunc = origRunner })
	calls := 0
	UsageCommandFunc = func(_ context.Context, gotHome string) ([]byte, error) {
		calls++
		if gotHome != home {
			t.Errorf("UsageCommandFunc home = %q, want %q", gotHome, home)
		}
		return []byte(`{"conversation_id":"","status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
			`{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":1.0,"reset_time":"1970-01-01T00:00:00Z"},{"id":"gemini-5h","window":"5h","remaining_fraction":0.75,"reset_time":"2026-12-01T12:00:00Z"}]},` +
			`{"name":"Claude and GPT models","buckets":[{"id":"3p-5h","window":"5h","remaining_fraction":0.4,"reset_time":"2026-12-01T10:00:00Z"}]}]}}}`), nil
	}

	raw, err := QueryUsageJSON(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsageJSON: %v", err)
	}
	if calls != 1 {
		t.Fatalf("UsageCommandFunc calls = %d, want 1", calls)
	}

	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	store := QuotaStore{Home: home}
	snap, fresh, err := store.Usage(raw, now)
	if err != nil || !fresh || snap.Plan != "Antigravity" || len(snap.Windows) != 3 {
		t.Fatalf("QuotaStore.Usage: snap=%+v fresh=%v err=%v", snap, fresh, err)
	}
	verifyParsedAgyWindows(t, snap)
	if cached, err := store.Get(); err != nil || cached == nil || len(cached.Windows) != 3 {
		t.Fatalf("store.Get() = %+v, %v", cached, err)
	}
	verifyRelayBlocksUsageQuery(t, home, h, store)
}

func verifyParsedAgyWindows(t *testing.T, snap accounts.Snapshot) {
	t.Helper()
	if snap.Windows[0].Scope != "Gemini" || !snap.Windows[0].ResetsAt.IsZero() || snap.Windows[0].Percent() != 0 || !snap.Windows[0].Active {
		t.Fatalf("expected window[0] Gemini weekly active with cleared 1970 reset_time: %+v", snap.Windows[0])
	}
	if snap.Windows[1].Scope != "Gemini" || snap.Windows[1].Percent() != 25 || snap.Windows[1].ResetsAt.IsZero() || snap.Windows[1].Active {
		t.Fatalf("unexpected window[1]: %+v", snap.Windows[1])
	}
	if snap.Windows[2].Scope != "Claude / GPT" || snap.Windows[2].Percent() != 60 || snap.Windows[2].Active {
		t.Fatalf("expected window[2] inactive at 60%%: %+v", snap.Windows[2])
	}
	if snap.Extra != nil {
		t.Fatalf("expected nil Extra, got %+v", snap.Extra)
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func writeFakeAgyScript(t *testing.T, dir, body string) (binPath, logPath string) {
	t.Helper()
	binPath = filepath.Join(dir, "fake-agy")
	logPath = filepath.Join(dir, "argv.log")
	script := "#!/bin/bash\nprintf '%s\\n' \"$*\" >> " + shellQuote(logPath) + "\n" + body + "\n"
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return binPath, logPath
}

func TestQueryUsageInvokesUsageSubcommandWithoutFallback(t *testing.T) {
	t.Run("success_argv_and_no_session_files", func(t *testing.T) {
		home, _ := setupIsolatedAgyEnv(t)
		writeFakeToken(t, home, "active-sub-token")
		binDir := t.TempDir()
		bin, argvLog := writeFakeAgyScript(t, binDir, `cat <<'EOF'
{"conversation_id":"","status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"5h","remaining_fraction":0.8,"reset_time":"2026-12-02T15:00:31Z"}]}]}}}
EOF`)
		t.Setenv("ZETA_AGY_BIN", bin)

		raw, err := QueryUsageJSON(context.Background(), home)
		if err != nil {
			t.Fatalf("QueryUsageJSON: %v", err)
		}
		args, err := os.ReadFile(argvLog)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(args)); got != "usage --json" {
			t.Fatalf("agy argv = %q, want %q", got, "usage --json")
		}
		snap, err := accounts.ParseUsage(raw, time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
		if err != nil || len(snap.Windows) != 1 || snap.Windows[0].Percent() != 20 {
			t.Fatalf("ParseUsage = %+v, %v", snap, err)
		}
	})

	t.Run("old_cli_unsupported_fails_without_fallback", func(t *testing.T) {
		home, _ := setupIsolatedAgyEnv(t)
		writeFakeToken(t, home, "active-sub-token")
		binDir := t.TempDir()
		bin, argvLog := writeFakeAgyScript(t, binDir, `printf 'Usage of agy:\n' >&2; exit 2`)
		t.Setenv("ZETA_AGY_BIN", bin)

		if _, err := QueryUsageJSON(context.Background(), home); err == nil {
			t.Fatal("expected error when agy does not support usage subcommand")
		}
		args, err := os.ReadFile(argvLog)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(args)); got != "usage --json" {
			t.Fatalf("expected single call without -p fallback, got %q", got)
		}
	})

	t.Run("sign_in_required_stderr_maps_to_no_subscription", func(t *testing.T) {
		home, _ := setupIsolatedAgyEnv(t)
		writeFakeToken(t, home, "expired-token")
		binDir := t.TempDir()
		bin, _ := writeFakeAgyScript(t, binDir, `printf '\n'; printf 'Error: Please sign in to view account usage. Launch the CLI without arguments to sign in.\n' >&2; exit 1`)
		t.Setenv("ZETA_AGY_BIN", bin)

		_, err := QueryUsageJSON(context.Background(), home)
		var coded interface{ Code() string }
		if !errors.As(err, &coded) || coded.Code() != sessionproto.CodeNoSubscription {
			t.Fatalf("expected CodeNoSubscription on sign-in error, got %v", err)
		}
	})
}

func verifyRelayBlocksUsageQuery(t *testing.T, home string, h *Host, store QuotaStore) {
	t.Helper()
	if err := h.SaveRelay(context.Background(), accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatalf("SaveRelay: %v", err)
	}
	if err := h.Switch(context.Background(), "r1"); err != nil {
		t.Fatalf("Switch 到中转: %v", err)
	}
	_, err := QueryUsageJSON(context.Background(), home)
	var coded interface{ Code() string }
	if !errors.As(err, &coded) || coded.Code() != sessionproto.CodeNoSubscription {
		t.Fatalf("expected CodeNoSubscription on relay, got %v", err)
	}
	if got, _ := store.Get(); got != nil {
		t.Fatalf("expected nil quota snapshot on relay, got %+v", got)
	}
}

func TestMarkDefaultActivePrioritizesGeminiWeekly(t *testing.T) {
	rows := []outUsageRow{
		{Kind: "weekly_scoped", Group: "weekly", Percent: 19, Scope: &outScope{Model: &outScopeName{DisplayName: "Gemini"}}},
		{Kind: "session_scoped", Group: "session", Percent: 80, Scope: &outScope{Model: &outScopeName{DisplayName: "Gemini"}}},
		{Kind: "weekly_scoped", Group: "weekly", Percent: 50, Scope: &outScope{Model: &outScopeName{DisplayName: "Claude / GPT"}}},
	}
	markDefaultActive(rows)
	if !rows[0].Active || rows[1].Active || rows[2].Active {
		t.Fatalf("应优先标 Gemini 周限：%+v", rows)
	}

	noGeminiWeekly := []outUsageRow{
		{Kind: "session_scoped", Group: "session", Percent: 90, Scope: &outScope{Model: &outScopeName{DisplayName: "Gemini"}}},
		{Kind: "weekly_scoped", Group: "weekly", Percent: 30, Scope: &outScope{Model: &outScopeName{DisplayName: "Claude / GPT"}}},
	}
	markDefaultActive(noGeminiWeekly)
	if noGeminiWeekly[0].Active || !noGeminiWeekly[1].Active {
		t.Fatalf("无 Gemini 周限时应退回其他周限：%+v", noGeminiWeekly)
	}

	sessionOnly := []outUsageRow{
		{Kind: "session_scoped", Group: "session", Percent: 20, Scope: &outScope{Model: &outScopeName{DisplayName: "Gemini"}}},
		{Kind: "session_scoped", Group: "session", Percent: 60, Scope: &outScope{Model: &outScopeName{DisplayName: "Claude / GPT"}}},
	}
	markDefaultActive(sessionOnly)
	if sessionOnly[0].Active || !sessionOnly[1].Active {
		t.Fatalf("无周限时应退回最满窗口：%+v", sessionOnly)
	}
}

func TestSaveCurrentPlanUpdatesAccountAndQuota(t *testing.T) {
	home := t.TempDir()
	agyDir := AgyDir(home)
	if err := os.MkdirAll(agyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "antigravity-oauth-token"), []byte("tok-plan-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &Host{Home: home, Lang: "zh-Hans"}
	if _, err := h.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	SaveCurrentPlan(home, "Google AI Ultra")
	if got := CurrentPlan(home); got != "Google AI Ultra" {
		t.Fatalf("CurrentPlan = %q, want Google AI Ultra", got)
	}
	st, err := h.List(context.Background())
	if err != nil || st.Current == nil || st.Current.Plan != "Google AI Ultra" {
		t.Fatalf("List current plan = %+v, err=%v", st.Current, err)
	}
	// 切到另一令牌指纹的账号后，不应串用上一个账号的套餐名
	if err := os.WriteFile(filepath.Join(agyDir, "antigravity-oauth-token"), []byte("tok-plan-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := CurrentPlan(home); got != "" {
		t.Fatalf("other token CurrentPlan = %q, want empty", got)
	}
}

func TestQueryUsageSkipsProcessWhenLoggedOut(t *testing.T) {
	home, _ := setupIsolatedAgyEnv(t)
	origRunner := UsageCommandFunc
	t.Cleanup(func() { UsageCommandFunc = origRunner })
	called := false
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		called = true
		return nil, errors.New("should not run")
	}
	_, err := QueryUsageJSON(context.Background(), home)
	if called {
		t.Fatal("QueryUsageJSON 不应在未登录时拉起 agy 子进程")
	}
	var coded interface{ Code() string }
	if !errors.As(err, &coded) || coded.Code() != sessionproto.CodeNoSubscription {
		t.Fatalf("expected CodeNoSubscription when logged out, got %v", err)
	}
}
