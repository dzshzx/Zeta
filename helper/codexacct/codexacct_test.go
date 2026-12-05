package codexacct

import (
	"bytes"
	"context"
	"encoding/json"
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
)

// 编译期验证 *Host 与 QuotaStore 满足 helper/harness.go 的接口契约。
var (
	_ interface {
		List(context.Context) (accounts.State, error)
		Switch(context.Context, string) error
		Save(context.Context) (string, error)
		PrepareLogin(context.Context) (string, error)
		Remove(context.Context, string) error
		SaveRelay(context.Context, accounts.RelayInput) error
		RemoveRelay(context.Context, string) error
		RelayModels(context.Context, accounts.ModelsQuery) ([]accounts.RelayModel, error)
		LoginStart(context.Context) (any, error)
		LoginSubmit(context.Context, string) (any, error)
		LoginCancel()
		LoginActive() bool
		Logout(context.Context) error
	} = (*Host)(nil)

	_ interface {
		Get() (*accounts.Snapshot, error)
		Usage([]byte, time.Time) (accounts.Snapshot, bool, error)
		Event([]byte, time.Time) (accounts.Snapshot, bool, error)
		LoginStamp() string
	} = QuotaStore{}
)

func writeAuthFile(t *testing.T, home, content string) {
	t.Helper()
	p := authFilePath(home)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadAuthStatusAndNoSecretLeak(t *testing.T) {
	home := t.TempDir()
	if st := ReadAuthStatus(home); st.LoggedIn || st.Mode != AuthNone {
		t.Fatalf("expected logged out on empty home, got %+v", st)
	}

	const fakeToken = "dummy-oauth-token-sentinel-987654"
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"`+fakeToken+`"},"OPENAI_API_KEY":null,"last_refresh":"2026-12-05T10:00:00Z"}`)
	st := ReadAuthStatus(home)
	if !st.LoggedIn || st.Mode != AuthChatGPT || !st.HasTokens || st.HasAPIKey {
		t.Fatalf("unexpected ChatGPT auth status: %+v", st)
	}

	host := NewAccountHost(home, "zh", "test", nil)
	ctx := context.Background()
	listed, err := host.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	rawList, _ := json.Marshal(listed)
	if bytes.Contains(rawList, []byte(fakeToken)) {
		t.Fatalf("List output leaked token")
	}

	if _, err := host.Save(ctx); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stateRaw, err := os.ReadFile(stateFilePath(home))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stateRaw, []byte(fakeToken)) {
		t.Fatalf("state.json leaked token")
	}

	// API Key 模式
	const fakeKey = "sk-dummy-key-sentinel-123456"
	writeAuthFile(t, home, `{"auth_mode":"api_key","OPENAI_API_KEY":"`+fakeKey+`","tokens":null}`)
	st = ReadAuthStatus(home)
	if !st.LoggedIn || st.Mode != AuthAPIKey || !st.HasAPIKey || st.HasTokens {
		t.Fatalf("unexpected API key auth status: %+v", st)
	}

	// 空字段视为未登录
	writeAuthFile(t, home, `{"auth_mode":"","OPENAI_API_KEY":"","tokens":{}}`)
	if st := ReadAuthStatus(home); st.LoggedIn {
		t.Fatalf("expected logged out for empty fields, got %+v", st)
	}
}

func TestAccountLifecycleSwitchAndLogout(t *testing.T) {
	home := t.TempDir()
	host := NewAccountHost(home, "zh", "test", nil)
	ctx := context.Background()

	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-a"}}`)
	nameA, err := host.Save(ctx)
	if err != nil || nameA != "codex" {
		t.Fatalf("Save A = (%q, %v), want codex", nameA, err)
	}

	// 准备登录第二个账号，模拟新登录写入
	pending, err := host.PrepareLogin(ctx)
	if err != nil || pending != "codex-b" {
		t.Fatalf("PrepareLogin = (%q, %v), want codex-b", pending, err)
	}
	if ReadAuthStatus(home).LoggedIn {
		t.Fatalf("auth.json should be removed during PrepareLogin")
	}

	// 取消登录应恢复前一个账号
	host.restorePendingLogin()
	if !ReadAuthStatus(home).LoggedIn {
		t.Fatalf("restorePendingLogin did not restore previous auth")
	}

	// 再次准备并完成第二个账号登录
	pending, err = host.PrepareLogin(ctx)
	if err != nil {
		t.Fatalf("PrepareLogin 2: %v", err)
	}
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-b"}}`)
	nameB, err := host.finishLogin(pending)
	if err != nil || nameB != "codex-b" {
		t.Fatalf("finishLogin = (%q, %v)", nameB, err)
	}

	// 不能删除当前在用账号
	if err := host.Remove(ctx, nameB); err == nil {
		t.Fatalf("expected error removing active account")
	}

	// 切回 A，再删 B
	if err := host.Switch(ctx, nameA); err != nil {
		t.Fatalf("Switch A: %v", err)
	}
	st, err := host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != nameA {
		t.Fatalf("List after switch A: %+v, err=%v", st, err)
	}
	if err := host.Remove(ctx, nameB); err != nil {
		t.Fatalf("Remove B: %v", err)
	}

	// Logout 清空登录态
	if err := host.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if ReadAuthStatus(home).LoggedIn {
		t.Fatalf("still logged in after Logout")
	}
}

func TestOpenAIRelayAndModels(t *testing.T) {
	home := t.TempDir()
	host := NewAccountHost(home, "zh", "test", nil)
	ctx := context.Background()

	const relayKey = "sk-relay-dummy-999888777"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+relayKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.4"},{"id":"gpt-5.3-codex"},{"id":"` + relayKey + `"}]}`))
	}))
	defer srv.Close()

	if err := host.SaveRelay(ctx, accounts.RelayInput{
		Name:    "my-openai",
		BaseURL: srv.URL,
		Key:     relayKey,
		Model:   "gpt-5.4",
		Create:  true,
	}); err != nil {
		t.Fatalf("SaveRelay: %v", err)
	}

	// 拉取模型并过滤反射密钥
	models, err := host.RelayModels(ctx, accounts.ModelsQuery{Name: "my-openai"})
	if err != nil {
		t.Fatalf("RelayModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models (secret filtered), got %+v", models)
	}

	// 切换到中转
	if err := host.Switch(ctx, "my-openai"); err != nil {
		t.Fatalf("Switch relay: %v", err)
	}
	if got := CurrentRelay(home); got != "my-openai" {
		t.Fatalf("CurrentRelay=%q, want my-openai", got)
	}
	env := ActiveRelayEnv(home)
	if env["OPENAI_API_KEY"] != relayKey || env["OPENAI_BASE_URL"] != srv.URL {
		t.Fatalf("ActiveRelayEnv mismatch (key present=%v, url=%q)", env["OPENAI_API_KEY"] != "", env["OPENAI_BASE_URL"])
	}
	if got := RelayDefaultModel(home); got != "gpt-5.4" {
		t.Fatalf("RelayDefaultModel=%q", got)
	}
	changed, err := SetRelayDefaultModel(home, "gpt-5.3-codex")
	if err != nil || !changed || RelayDefaultModel(home) != "gpt-5.3-codex" {
		t.Fatalf("SetRelayDefaultModel: changed=%v err=%v model=%q", changed, err, RelayDefaultModel(home))
	}

	cat, err := ReadModelCatalog(ctx, home)
	if err != nil || cat.Relay != "my-openai" || cat.Model != "gpt-5.3-codex" || len(cat.Models) != 2 {
		t.Fatalf("ReadModelCatalog=%+v err=%v", cat, err)
	}

	// 在用中转不能删除
	if err := host.RemoveRelay(ctx, "my-openai"); !errors.Is(err, accounts.ErrRelayInUse) {
		t.Fatalf("expected ErrRelayInUse, got %v", err)
	}

	// Logout 后可删除
	if err := host.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if err := host.RemoveRelay(ctx, "my-openai"); err != nil {
		t.Fatalf("RemoveRelay: %v", err)
	}
}

func TestAppServerQueryAndQuotaStore(t *testing.T) {
	// 1. 测试 JSONL 协议解析（服务端不带 jsonrpc 字段）
	var reqBuf bytes.Buffer
	respStream := strings.Join([]string{
		`{"id":1,"result":{"userAgent":"codex/0.174.0","codexHome":"/tmp/c"}}`,
		`{"method":"some/notification","params":{}}`,
		`{"id":2,"result":{"account":{"type":"chatgpt","email":"dev@example.com","planType":"pro"}}}`,
		`{"id":3,"result":{"rateLimits":{"primary":{"usedPercent":25.5,"resetsAt":1893456000,"windowDurationMins":300},"secondary":{"usedPercent":40,"resetsAt":"2026-12-12T00:00:00Z","windowDurationMins":10080},"planType":"pro"}}}`,
	}, "\n") + "\n"

	snap, err := runAppServerQuery(context.Background(), &reqBuf, strings.NewReader(respStream))
	if err != nil {
		t.Fatalf("runAppServerQuery: %v", err)
	}
	if snap.Email != "dev@example.com" || snap.PlanType != "pro" || snap.Primary == nil || snap.Secondary == nil {
		t.Fatalf("unexpected snap: %+v", snap)
	}
	if snap.Primary.UsedPercent != 25.5 || snap.Secondary.UsedPercent != 40 {
		t.Fatalf("unexpected percentages: primary=%+v secondary=%+v", snap.Primary, snap.Secondary)
	}

	// 2. 测试 QueryUsageJSON + QuotaStore 持久化与按账号隔离
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-q"}}`)
	host := NewAccountHost(home, "zh", "test", nil)
	if _, err := host.Save(context.Background()); err != nil {
		t.Fatalf("Save: %v", err)
	}

	orig := AppServerQueryFunc
	t.Cleanup(func() { AppServerQueryFunc = orig })
	AppServerQueryFunc = func(context.Context, string) (AppServerSnapshot, error) {
		return snap, nil
	}

	raw, err := QueryUsageJSON(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsageJSON: %v", err)
	}

	qs := NewQuotaStore(home)
	if qs.LoginStamp() == "" {
		t.Fatalf("expected non-empty LoginStamp")
	}
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	saved, fresh, err := qs.Usage(raw, now)
	if err != nil || !fresh {
		t.Fatalf("QuotaStore.Usage: fresh=%v err=%v", fresh, err)
	}
	if saved.Plan != "ChatGPT Pro" {
		t.Fatalf("Plan=%q, want ChatGPT Pro", saved.Plan)
	}
	got, err := qs.Get()
	if err != nil || got == nil || len(got.Windows) != 2 {
		t.Fatalf("QuotaStore.Get: %+v err=%v", got, err)
	}

	// 核对 account/read 写回的邮箱与套餐已反映到 List
	listed, err := host.List(context.Background())
	if err != nil || listed.Current == nil || listed.Current.Email != "dev@example.com" || listed.Current.Plan != "ChatGPT Pro" {
		t.Fatalf("List meta not updated: %+v err=%v", listed.Current, err)
	}

	// 优雅降级：API Key 模式返回 errNoSubscription
	writeAuthFile(t, home, `{"auth_mode":"api_key","OPENAI_API_KEY":"sk-dummy-only"}`)
	if _, err := QueryUsageJSON(context.Background(), home); err == nil {
		t.Fatalf("expected error for API key mode in QueryUsageJSON")
	}
}

func TestFormatUsageFromRawAndAPIKeyLogin(t *testing.T) {
	acctRaw := json.RawMessage(`{"account":{"type":"chatgpt","email":"a@b.com","planType":"plus"}}`)
	rlRaw := json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":12.5,"windowDurationMins":300},"planType":"plus"}}`)
	out, err := FormatUsageFromRaw(acctRaw, rlRaw)
	if err != nil {
		t.Fatalf("FormatUsageFromRaw: %v", err)
	}
	if !strings.Contains(string(out), `"ChatGPT Plus"`) || !strings.Contains(string(out), `"rate_limits_available":true`) {
		t.Fatalf("unexpected FormatUsageFromRaw output: %s", string(out))
	}

	// 验证 LoginFlow.Submit 提交 sk- API key 走 APIKeyLoginCommandFunc 并归档成功
	home := t.TempDir()
	host := NewAccountHost(home, "zh", "test", nil)
	orig := APIKeyLoginCommandFunc
	t.Cleanup(func() { APIKeyLoginCommandFunc = orig })
	APIKeyLoginCommandFunc = func(h string) *exec.Cmd {
		script := `mkdir -p "$HOME/.codex" && printf '{"auth_mode":"api_key","OPENAI_API_KEY":"sk-test-dummy"}' > "$HOME/.codex/auth.json"`
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = append(os.Environ(), "HOME="+h)
		return cmd
	}
	res, err := host.LoginSubmit(context.Background(), "sk-test-dummy")
	if err != nil {
		t.Fatalf("LoginSubmit api key: %v", err)
	}
	m, _ := res.(map[string]string)
	if m["name"] == "" {
		t.Fatalf("expected saved account name, got %v", res)
	}
}
