package agyacct

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTokenRefreshKeepsAccountIdentityAndPlan(t *testing.T) {
	home := t.TempDir()
	h := &Host{Home: home}

	tokenPath := oauthTokenPath(home)
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("opaque-token-v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := h.Save(context.Background())
	if err != nil || name == "" {
		t.Fatalf("Save() = %q, %v", name, err)
	}
	SaveCurrentPlan(home, "Google AI Ultra")
	qs := QuotaStore{Home: home}
	// 重置时刻取当前时间之后：过了重置时刻的窗口读出来会清零
	resetsAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	usagePayload := []byte(`{"rate_limits_available":true,"subscription_type":"antigravity","rate_limits":{"limits":[{"kind":"session_scoped","group":"session","percent":29,"resets_at":"` + resetsAt + `","is_active":true,"scope":{"model":{"display_name":"Gemini"}}}]}}`)
	if _, fresh, err := qs.Usage(usagePayload, time.Now()); err != nil || !fresh {
		t.Fatalf("Usage() = %v, %v", fresh, err)
	}

	// 模拟 agy 自动刷新 OAuth 令牌，内容变化但仍属同一账号
	if err := os.WriteFile(tokenPath, []byte("opaque-token-v2-refreshed"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := h.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Current == nil || st.Current.Name != name {
		t.Fatalf("refreshed token lost identity: got %+v, want name %q", st.Current, name)
	}
	if st.Current.Plan != "Google AI Ultra" {
		t.Fatalf("refreshed token lost plan: got %q", st.Current.Plan)
	}
	if len(st.Accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(st.Accounts))
	}
	snap, err := qs.Get()
	if err != nil || snap == nil || len(snap.Windows) != 1 || snap.Windows[0].Percent() != 29 {
		t.Fatalf("refreshed token lost quota cache: snap=%+v err=%v", snap, err)
	}
}

func TestRestorePendingLoginAndLogout(t *testing.T) {
	home := t.TempDir()
	h := &Host{Home: home}

	tokenPath := oauthTokenPath(home)
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("opaque-token-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := h.Save(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.PrepareLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 登录取消时应恢复先前的账号
	h.restorePendingLogin()
	st, err := h.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Current == nil || st.Current.Name != name {
		t.Fatalf("restorePendingLogin failed: got %+v, want %q", st.Current, name)
	}

	// Logout 后活跃账号应为空
	if err := h.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, err = h.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != nil {
		t.Fatalf("after Logout expected Current=nil, got %+v", st.Current)
	}
}
