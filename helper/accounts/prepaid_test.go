package accounts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// prepaidAnswer 是 prepaid/credits 应答（字段结构照 2026-12 实测，金额是示例，只留与余额有关的字段）：余额放在 balance.credits，
// balance.money 为 null，amount 是同一笔按分计的旧写法。
const prepaidAnswer = `{"amount":2000,"currency":"USD","balance":{"money":null,"credits":{"amount_minor":2000,"exponent":2}},` +
	`"balance_credits":20,"auto_reload_settings":null,"tranches":[{"remaining_amount_minor_units":2000,"currency":"USD"}]}`

// usageNoBalance 是 get_usage 应答里额外用量那段（Claude Code 2.1.339 实测）：开着额外用量、没有月上限，spend.balance 为 null。
const usageNoBalance = `{"subscription_type":"max","rate_limits_available":true,"rate_limits":{` +
	`"seven_day":{"utilization":20,"resets_at":"2026-12-16T04:00:00Z"},` +
	`"extra_usage":{"is_enabled":true,"monthly_limit":null,"used_credits":0,"utilization":null,"currency":"USD","decimal_places":2},` +
	`"spend":{"used":{"amount_minor":0,"currency":"USD","exponent":2},"limit":null,"percent":0,"enabled":true,"cap":null,"balance":null}}}`

func TestParsePrepaid(t *testing.T) {
	cases := []struct {
		name, raw string
		want      Prepaid
		ok        bool
	}{
		{"balance.credits", prepaidAnswer, Prepaid{AmountMinor: 2000, Currency: "USD", DecimalPlaces: 2}, true},
		{"balance.money 优先", `{"currency":"USD","balance":{"money":{"amount_minor":1234,"currency":"EUR","exponent":2},"credits":{"amount_minor":1}}}`,
			Prepaid{AmountMinor: 1234, Currency: "EUR", DecimalPlaces: 2}, true},
		{"只有 amount", `{"amount":550,"currency":"USD"}`, Prepaid{AmountMinor: 550, Currency: "USD", DecimalPlaces: 2}, true},
		{"没有余额", `{"amount":null,"balance":null}`, Prepaid{}, false},
		{"不是 JSON", `<html>`, Prepaid{}, false},
	}
	for _, c := range cases {
		got, ok := parsePrepaid([]byte(c.raw))
		if ok != c.ok || got != c.want {
			t.Errorf("%s：得到 %+v %v，应为 %+v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// setOrg 给在用的登录写上所属组织（~/.claude.json 的 oauthAccount.organizationUuid），expiresAtMillis 非零时写上令牌过期时刻（毫秒）。
func (h *testHost) setOrg(org string, expiresAtMillis int64) {
	h.t.Helper()
	var config map[string]any
	data, err := os.ReadFile(filepath.Join(h.home, ".claude.json"))
	if err != nil || json.Unmarshal(data, &config) != nil {
		h.t.Fatalf("读不了 .claude.json：%v", err)
	}
	config["oauthAccount"].(map[string]any)["organizationUuid"] = org
	h.write(".claude.json", config)
	if expiresAtMillis == 0 {
		return
	}
	var creds map[string]any
	data, err = os.ReadFile(filepath.Join(h.home, credentialsFile))
	if err != nil || json.Unmarshal(data, &creds) != nil {
		h.t.Fatalf("读不了凭据：%v", err)
	}
	creds["claudeAiOauth"].(map[string]any)["expiresAt"] = expiresAtMillis
	h.write(credentialsFile, creds)
}

// prepaidServer 起一个假的 Anthropic 接口，核对路径与令牌后答 prepaidAnswer；返回收到的请求数。
func prepaidServer(t *testing.T, org, token string) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/oauth/organizations/"+org+"/prepaid/credits" ||
			r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("anthropic-beta") == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(prepaidAnswer))
	}))
	t.Cleanup(srv.Close)
	old := prepaidBaseURL
	prepaidBaseURL = srv.URL
	t.Cleanup(func() { prepaidBaseURL = old })
	return &hits
}

// get_usage 不带预付余额：另问到的余额并进已存的额度，之后的 get_usage 应答与 rate_limit_event 都不把它冲掉。
func TestRefreshPrepaidKeepsBalanceAcrossUsageAndEvents(t *testing.T) {
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	h.setOrg("org-a", 0)
	hits := prepaidServer(t, "org-a", "fake-access-uuid-a")
	ctx := context.Background()

	if _, changed, err := s.RefreshPrepaid(ctx, now); err != nil || changed {
		t.Fatalf("还没有额度时不该写：%v %v", changed, err)
	}
	if _, _, err := s.Usage([]byte(usageNoBalance), now); err != nil {
		t.Fatal(err)
	}
	snap, changed, err := s.RefreshPrepaid(ctx, now)
	if err != nil || !changed || snap.Extra == nil || snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 2000 ||
		snap.Extra.Currency != "USD" || !snap.Extra.Enabled {
		t.Fatalf("并进余额：%+v %v %v", snap.Extra, changed, err)
	}
	if _, changed, _ := s.RefreshPrepaid(ctx, now); changed {
		t.Fatal("余额没变不该算变了")
	}
	if hits.Load() != 2 {
		t.Fatalf("问了 %d 次接口（还没有额度时不该问）", hits.Load())
	}

	assertBalance := func(step string) {
		t.Helper()
		got, err := s.Get()
		if err != nil || got == nil || got.Extra == nil || got.Extra.BalanceMin == nil || *got.Extra.BalanceMin != 2000 {
			t.Fatalf("%s后余额没了：%+v %v", step, got, err)
		}
	}
	if _, _, err := s.Usage([]byte(usageNoBalance), now); err != nil {
		t.Fatal(err)
	}
	assertBalance("再收 get_usage ")
	event := `{"status":"allowed","extra_usage":{"is_enabled":true,"used_credits":150,"currency":"USD","decimal_places":2}}`
	snap, changed, err = s.Event([]byte(event), now)
	if err != nil || !changed || *snap.Extra.UsedMin != 150 {
		t.Fatalf("事件：%+v %v %v", snap.Extra, changed, err)
	}
	assertBalance("收 rate_limit_event ")
}

// 没有所属组织、令牌过期时不问接口（不续期令牌），也不报错。
func TestPrepaidSkipsWithoutUsableLogin(t *testing.T) {
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	hits := prepaidServer(t, "org-a", "fake-access-uuid-a")
	ctx := context.Background()
	if _, _, err := s.Usage([]byte(usageNoBalance), now); err != nil {
		t.Fatal(err)
	}

	if _, changed, err := s.RefreshPrepaid(ctx, now); changed || err != nil {
		t.Fatalf("没有组织：%v %v", changed, err)
	}
	h.setOrg("org-a", now.UnixMilli()-1)
	if _, ok, err := fetchPrepaid(ctx, h.home, "org-a", now); ok || err != nil {
		t.Fatalf("令牌过期：%v %v", ok, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("不该问接口，问了 %d 次", hits.Load())
	}
	h.setOrg("org-a", now.UnixMilli()+60_000)
	if p, ok, err := fetchPrepaid(ctx, h.home, "org-a", now); !ok || err != nil || p.AmountMinor != 2000 {
		t.Fatalf("令牌没过期：%+v %v %v", p, ok, err)
	}
}

// carryBalance：金额型这次没带余额时沿用上次的；整份没带时跟着这次走；积分型整份沿用；这次带了就用这次的。
func TestCarryBalance(t *testing.T) {
	bal, newBal := 2000.0, 1500.0
	usd := &Extra{Enabled: true, Currency: "USD", BalanceMin: &bal}
	credits := &Extra{Currency: CurrencyCredits, BalanceMin: &bal}
	if got := carryBalance(&Extra{Enabled: true, Currency: "USD"}, usd); got.BalanceMin == nil || *got.BalanceMin != 2000 {
		t.Fatalf("没带余额：%+v", got)
	}
	if got := carryBalance(&Extra{Currency: "USD", BalanceMin: &newBal}, usd); *got.BalanceMin != 1500 {
		t.Fatalf("带了余额：%+v", got)
	}
	if got := carryBalance(nil, usd); got != nil {
		t.Fatalf("金额型整份没带：%+v", got)
	}
	if got := carryBalance(nil, credits); got != credits {
		t.Fatalf("积分型整份没带：%+v", got)
	}
	if got := carryBalance(&Extra{Currency: "USD"}, credits); got.BalanceMin != nil {
		t.Fatalf("积分余额不该并进金额型：%+v", got)
	}
}

// 问余额的时候换了号：问到的是旧号组织的余额，不写进新号的额度，旧号的也不动。
func TestMergePrepaidSkipsWhenAccountSwitched(t *testing.T) {
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	if _, _, err := s.Usage([]byte(usageNoBalance), now); err != nil {
		t.Fatal(err)
	}
	h.login("uuid-b", "b@example.com", "max")
	if _, _, err := s.Usage([]byte(usageNoBalance), now); err != nil {
		t.Fatal(err)
	}
	if _, changed, err := s.mergePrepaid("uuid-a", Prepaid{AmountMinor: 2000, Currency: "USD", DecimalPlaces: 2}); changed || err != nil {
		t.Fatalf("换了号还写了：%v %v", changed, err)
	}
	for _, uuid := range []string{"uuid-a", "uuid-b"} {
		if snap, _ := s.load(uuid); snap == nil || snap.Extra == nil || snap.Extra.BalanceMin != nil {
			t.Fatalf("%s 的额度不该有余额：%+v", uuid, snap)
		}
	}
}
