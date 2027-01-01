package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/reading"
)

func toCoreAPISnapshot(t *testing.T, s accounts.Snapshot) coreapi.QuotaSnapshot {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var out coreapi.QuotaSnapshot
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFormatUsagePreservesPrecisionAndDeterministicBuckets(t *testing.T) {
	acctRaw := json.RawMessage(`{"account":{"type":"chatgpt","email":"dev@example.com","planType":"pro"}}`)
	limitsRaw := json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex",
			"primary": {"usedPercent": 12.34567, "resetsAt": 1893456000, "windowDurationMins": 300},
			"secondary": {"usedPercent": 24.5, "resetsAt": 1894000000, "windowDurationMins": 10080},
			"planType": "pro"
		},
		"rateLimitsByLimitId": {
			"codex_zebra": {
				"limitId": "codex_zebra",
				"limitName": "Zebra",
				"primary": {"usedPercent": 0.0045, "resetsAt": 1893456000, "windowDurationMins": 300}
			},
			"codex_bengalfox": {
				"limitId": "codex_bengalfox",
				"limitName": "GPT-5.3-Codex-Spark",
				"primary": {"usedPercent": 60, "resetsAt": 1893456000, "windowDurationMins": 300},
				"secondary": {"usedPercent": 95.125, "resetsAt": 1894000000, "windowDurationMins": 10080}
			},
			"codex_alpha": {
				"primary": {"usedPercent": 5, "resetsAt": 1893456000, "windowDurationMins": 300}
			},
			"codex": {
				"limitId": "codex",
				"limitName": "Codex",
				"primary": {"usedPercent": 12.34567, "resetsAt": 1893456000, "windowDurationMins": 300},
				"secondary": {"usedPercent": 24.5, "resetsAt": 1894000000, "windowDurationMins": 10080},
				"planType": "pro"
			}
		}
	}`)

	wantOrder := []string{
		"session|",
		"weekly_all|",
		"session_scoped|codex_alpha",
		"session_scoped|GPT-5.3-Codex-Spark",
		"weekly_scoped|GPT-5.3-Codex-Spark",
		"session_scoped|Zebra",
	}

	for range 20 {
		snap, email, plan, err := UsageAndMetaFromRaw("", acctRaw, limitsRaw)
		if err != nil || email != "dev@example.com" || plan != "ChatGPT Pro 200" {
			t.Fatalf("UsageAndMetaFromRaw: email=%q plan=%q err=%v", email, plan, err)
		}
		var gotOrder []string
		for _, w := range snap.Windows {
			gotOrder = append(gotOrder, w.Kind+"|"+w.Scope)
		}
		if !slices.Equal(gotOrder, wantOrder) {
			t.Fatalf("窗口次序不稳定或不符：\ngot  %q\nwant %q", gotOrder, wantOrder)
		}
		if math.Abs(snap.Windows[0].Used-0.1234567) > 1e-12 {
			t.Fatalf("默认桶 5h 精度丢失：%.12f", snap.Windows[0].Used)
		}
		if math.Abs(snap.Windows[4].Used-0.95125) > 1e-12 {
			t.Fatalf("Spark 周限精度丢失：%.12f", snap.Windows[4].Used)
		}
		if math.Abs(snap.Windows[5].Used-0.000045) > 1e-12 {
			t.Fatalf("Zebra 5h 精度丢失：%.12f", snap.Windows[5].Used)
		}
		if !snap.Windows[1].Active || snap.Windows[4].Active {
			t.Fatalf("Active 标记错误：default=%v spark=%v", snap.Windows[1].Active, snap.Windows[4].Active)
		}
		h, ok := toCoreAPISnapshot(t, snap).Headline()
		if !ok || h.Kind != "weekly_all" || h.Scope != "" || h.PercentText() != "25" {
			t.Fatalf("Headline 被非默认桶抢占：%+v (ok=%v)", h, ok)
		}
	}
}

func TestRateLimitsTopLevelNonDefaultDoesNotOverwriteDefaultBucket(t *testing.T) {
	snap, _, _, err := UsageAndMetaFromRaw("", nil, json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex_bengalfox",
			"limitName": "GPT-5.3-Codex-Spark",
			"primary": {"usedPercent": 80, "windowDurationMins": 300}
		},
		"rateLimitsByLimitId": {
			"codex": {
				"limitId": "codex",
				"primary": {"usedPercent": 10, "windowDurationMins": 300},
				"secondary": {"usedPercent": 20, "windowDurationMins": 10080}
			},
			"codex_bengalfox": {
				"limitId": "codex_bengalfox",
				"limitName": "GPT-5.3-Codex-Spark",
				"primary": {"usedPercent": 80, "windowDurationMins": 300}
			}
		}
	}`))
	if err != nil || len(snap.Windows) != 3 {
		t.Fatalf("UsageAndMetaFromRaw = %+v (%v)", snap, err)
	}
	if snap.Windows[0].Kind != "session" || snap.Windows[0].Used != 0.1 ||
		snap.Windows[1].Kind != "weekly_all" || snap.Windows[1].Used != 0.2 || !snap.Windows[1].Active ||
		snap.Windows[2].Kind != "session_scoped" || snap.Windows[2].Scope != "GPT-5.3-Codex-Spark" || snap.Windows[2].Used != 0.8 {
		t.Fatalf("非默认 rateLimits 不应覆盖默认桶：%+v", snap.Windows)
	}
}

func TestParseRateLimitUpdateDrivesMultiBucketQuotaStore(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-tok","account_id":"acct-codex-multi"}}`)
	qs := NewQuotaStore(home)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	initUsage, _, _, err := UsageAndMetaFromRaw("", nil, json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex",
			"primary": {"usedPercent": 15, "resetsAt": 1893456000, "windowDurationMins": 300},
			"secondary": {"usedPercent": 30, "resetsAt": 1894000000, "windowDurationMins": 10080},
			"planType": "pro"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, fresh, err := qs.Usage(initUsage, now); err != nil || !fresh {
		t.Fatalf("Usage: fresh=%v err=%v", fresh, err)
	}

	sparkUpdate, err := ParseRateLimitUpdate(json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex_bengalfox",
			"limitName": "GPT-5.3-Codex-Spark",
			"primary": {"usedPercent": 42.125, "resetsAt": 1893456000, "windowDurationMins": 300},
			"secondary": {"usedPercent": 88.5, "resetsAt": 1894000000, "windowDurationMins": 10080},
			"planType": "pro"
		}
	}`))
	if err != nil || sparkUpdate.IsEmpty() {
		t.Fatalf("ParseRateLimitUpdate: %+v (%v)", sparkUpdate, err)
	}
	snap, changed, err := qs.Event(sparkUpdate, now.Add(time.Second))
	if err != nil || !changed || len(snap.Windows) != 4 {
		t.Fatalf("Event(spark): changed=%v err=%v wins=%+v", changed, err, snap.Windows)
	}
	if snap.Windows[1].Kind != "weekly_all" || snap.Windows[1].Used != 0.3 || !snap.Windows[1].Active {
		t.Fatalf("默认桶不应被覆盖：%+v", snap.Windows[:2])
	}
	if snap.Windows[2].Kind != "session_scoped" || snap.Windows[2].Scope != "GPT-5.3-Codex-Spark" || math.Abs(snap.Windows[2].Used-0.42125) > 1e-12 ||
		snap.Windows[3].Kind != "weekly_scoped" || snap.Windows[3].Scope != "GPT-5.3-Codex-Spark" || snap.Windows[3].Active {
		t.Fatalf("Spark 桶窗口不对：%+v", snap.Windows[2:])
	}

	if _, changed, err := qs.Event(sparkUpdate, now.Add(2*time.Second)); err != nil || changed {
		t.Fatalf("重复事件不应算变化：changed=%v err=%v", changed, err)
	}

	stored, err := qs.Get()
	if err != nil || stored == nil || len(stored.Windows) != 4 {
		t.Fatalf("Get: %+v (%v)", stored, err)
	}
	if h, ok := toCoreAPISnapshot(t, *stored).Headline(); !ok || h.Kind != "weekly_all" || h.Scope != "" || h.PercentText() != "30" {
		t.Fatalf("Headline 应保持默认桶周限：%+v (ok=%v)", h, ok)
	}

	emptyUpdate, err := ParseRateLimitUpdate(json.RawMessage(`{"rateLimits":{}}`))
	if err != nil || !emptyUpdate.IsEmpty() {
		t.Fatalf("空窗口通知应忽略：update=%+v err=%v", emptyUpdate, err)
	}

	if stored.Windows[0].LimitID != "codex" || stored.Windows[0].WindowMinutes != 300 || stored.Windows[0].Step != 1 ||
		stored.Windows[1].LimitID != "codex" || stored.Windows[1].WindowMinutes != 10080 || stored.Windows[1].Step != 1 ||
		stored.Windows[2].LimitID != "codex_bengalfox" || stored.Windows[2].WindowMinutes != 300 || stored.Windows[2].Step != 1 ||
		stored.Windows[3].LimitID != "codex_bengalfox" || stored.Windows[3].WindowMinutes != 10080 || stored.Windows[3].Step != 1 {
		t.Fatalf("Codex 窗口元数据不符：%+v", stored.Windows)
	}
	lines, bad, err := reading.ReadLog(reading.LogPathFor(reading.Dir(home), "codex", "codex-a"))
	if err != nil || bad != 0 || len(lines) != 4 {
		t.Fatalf("Codex ReadLog = %d 条 (bad=%d err=%v): %+v", len(lines), bad, err, lines)
	}
}

func TestCodexCreditsParsing(t *testing.T) {
	t.Run("字符串余额四舍五入并透传 credits 单位", func(t *testing.T) {
		snap, _, _, err := UsageAndMetaFromRaw("", nil, json.RawMessage(`{
			"rateLimits": {
				"limitId": "codex",
				"primary": {"usedPercent": 4, "windowDurationMins": 300, "resetsAt": 1796795118},
				"secondary": {"usedPercent": 35, "windowDurationMins": 10080, "resetsAt": 1796890687},
				"credits": {"hasCredits": true, "unlimited": false, "balance": "48211.6841785000"},
				"planType": "plus"
			}
		}`))
		if err != nil {
			t.Fatal(err)
		}
		assertCodexCreditsBalance(t, snap.Extra, 48212)
	})

	t.Run("unlimited 与仅 credits 无窗口均有效", func(t *testing.T) {
		snap, _, _, err := UsageAndMetaFromRaw("", nil, json.RawMessage(`{
			"rateLimits": {
				"limitId": "codex",
				"credits": {"hasCredits": true, "unlimited": true, "balance": null},
				"planType": "enterprise"
			}
		}`))
		if err != nil {
			t.Fatal(err)
		}
		if snap.Extra == nil || !snap.Extra.Enabled || !snap.Extra.Unlimited || snap.Extra.Currency != "credits" {
			t.Fatalf("unlimited credits 解析不对：%+v", snap.Extra)
		}
	})

	t.Run("hasCredits 为假时显式标记未启用", func(t *testing.T) {
		snap, _, _, err := UsageAndMetaFromRaw("", nil, json.RawMessage(`{
			"rateLimits": {
				"limitId": "codex",
				"primary": {"usedPercent": 10, "windowDurationMins": 300},
				"credits": {"hasCredits": false, "unlimited": false, "balance": "0"}
			}
		}`))
		if err != nil {
			t.Fatal(err)
		}
		if snap.Extra == nil || snap.Extra.Enabled {
			t.Fatalf("hasCredits=false 应返回 Enabled=false：%+v", snap.Extra)
		}
	})
}

func TestCodexCreditsEventUpdates(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-tok","account_id":"acct-codex-credits"}}`)
	qs := NewQuotaStore(home)

	ev1, err := ParseRateLimitUpdate(json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex",
			"primary": {"usedPercent": 100, "windowDurationMins": 300, "resetsAt": 1893456000},
			"credits": {"hasCredits": true, "unlimited": false, "balance": "500.2"}
		}
	}`))
	if err != nil || ev1.IsEmpty() {
		t.Fatalf("ev1=%+v err=%v", ev1, err)
	}
	snap1, changed, err := qs.Event(ev1, now)
	if err != nil || !changed {
		t.Fatalf("初次事件不对：changed=%v err=%v", changed, err)
	}
	assertCodexCreditsBalance(t, snap1.Extra, 500)

	if _, changed, err := qs.Event(ev1, now.Add(time.Second)); err != nil || changed {
		t.Fatalf("同值 credits 事件不应触发变化：changed=%v err=%v", changed, err)
	}

	ev2, err := ParseRateLimitUpdate(json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex",
			"primary": {"usedPercent": 100, "windowDurationMins": 300, "resetsAt": 1893456000},
			"credits": {"hasCredits": true, "unlimited": false, "balance": "420.9"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	snap2, changed, err := qs.Event(ev2, now.Add(2*time.Second))
	if err != nil || !changed {
		t.Fatalf("credits 扣减应触发更新：changed=%v err=%v", changed, err)
	}
	assertCodexCreditsBalance(t, snap2.Extra, 421)

	ev3, err := ParseRateLimitUpdate(json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex",
			"primary": {"usedPercent": 100, "windowDurationMins": 300, "resetsAt": 1893456000},
			"credits": {"hasCredits": false, "unlimited": false, "balance": "0"}
		}
	}`))
	if err != nil || ev3.IsEmpty() {
		t.Fatalf("ev3=%+v err=%v", ev3, err)
	}
	snap3, changed, err := qs.Event(ev3, now.Add(3*time.Second))
	if err != nil || !changed || snap3.Extra == nil || snap3.Extra.Enabled {
		t.Fatalf("hasCredits=false 事件应清除旧积分：changed=%v err=%v extra=%+v", changed, err, snap3.Extra)
	}
}

func assertCodexCreditsBalance(t *testing.T, extra *accounts.Extra, want float64) {
	t.Helper()
	if extra == nil || !extra.Enabled || extra.Unlimited || extra.Currency != "credits" ||
		extra.BalanceMin == nil || *extra.BalanceMin != want ||
		extra.DecimalPlaces == nil || *extra.DecimalPlaces != 0 {
		t.Fatalf("Codex credits 解析不对：%+v, want %.0f", extra, want)
	}
}

func TestFormatPlanType(t *testing.T) {
	for raw, want := range map[string]string{
		"plus":        "ChatGPT Plus",
		"prolite":     "ChatGPT Pro 100",
		" Pro ":       "ChatGPT Pro 200",
		"promax":      "ChatGPT Pro 500",
		"team":        "ChatGPT Business",
		"business":    "ChatGPT Enterprise",
		"finserv":     "ChatGPT Enterprise",
		"sci_plus":    "ChatGPT Academic Researchers Plus",
		"future_plan": "future_plan",
		"":            "",
	} {
		if got := formatPlanType(raw); got != want {
			t.Errorf("formatPlanType(%q) = %q，应为 %q", raw, got, want)
		}
	}
}

func TestUnknownPlanReplacesSavedPlan(t *testing.T) {
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-1","access_token":"tok"}}`)
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	for _, c := range []struct{ raw, plan, code string }{
		{"plus", "ChatGPT Plus", ""},
		{"unknown", "Codex", accounts.PlanUnknown},
	} {
		usage, email, plan, err := UsageAndMetaFromRaw("",
			json.RawMessage(`{"account":{"type":"chatgpt","email":"a@example.com","planType":"`+c.raw+`"}}`),
			json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":10,"windowDurationMins":300}}}`),
		)
		if err != nil {
			t.Fatal(err)
		}
		SaveCurrentMeta(home, NewQuotaStore(home).LoginStamp(), email, plan)
		listed, err := host.List(t.Context())
		if err != nil || listed.Current == nil || listed.Current.Plan != c.plan || listed.Current.PlanCode != c.code {
			t.Errorf("%s：账号 = %+v (%v)，应为 %q/%q", c.raw, listed.Current, err, c.plan, c.code)
		}
		snap, _, err := NewQuotaStore(home).Usage(usage, time.Now())
		if err != nil || snap.Plan != c.plan || snap.PlanCode != c.code {
			t.Errorf("%s：额度 = %q/%q (%v)，应为 %q/%q", c.raw, snap.Plan, snap.PlanCode, err, c.plan, c.code)
		}
	}
}

func TestWithAppServerUsesDedicatedProbeDir(t *testing.T) {
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-tok","account_id":"acct-probe"}}`)

	logFile := filepath.Join(t.TempDir(), "codex-probe.txt")
	bin := filepath.Join(t.TempDir(), "fake-codex")
	script := `#!/bin/bash
set -euo pipefail
printf '%s\n%s\n%s\n%s\n%s\n' "$(pwd -P)" "$HOME" "${CODEX_HOME:-}" "${ZETA_CODEX_QUOTA_PROBE:-}" "$*" > "` + logFile + `"
while IFS= read -r line; do
  case "$line" in
    *'"id":1'*)
      printf '{"id":1,"result":{"userAgent":"fake-codex"}}\n'
      ;;
    *'"id":2'*)
      printf '{"id":2,"result":{"account":{"type":"chatgpt","email":"probe@example.com","planType":"plus"}}}\n'
      ;;
    *'"id":3'*)
      printf '{"id":3,"result":{"accountId":"acct-probe","rateLimits":{"limitId":"codex","primary":{"usedPercent":12,"windowDurationMins":300},"secondary":{"usedPercent":34,"windowDurationMins":10080},"planType":"plus"}}}\n'
      ;;
  esac
done
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_CODEX_BIN", bin)

	snap, err := QueryUsage(context.Background(), home)
	if err != nil || len(snap.Windows) != 2 || snap.Subscription != "codex" {
		t.Fatalf("QueryUsage: snap=%+v err=%v", snap, err)
	}

	wantDir := filepath.Join(home, ".cache", "zeta-quota-probe")
	info, err := os.Lstat(wantDir)
	if err != nil {
		t.Fatalf("专用探测目录未创建 (%s): %v", wantDir, err)
	}
	if !info.Mode().IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("专用探测目录类型/权限异常: mode=%v", info.Mode())
	}
	if entries, err := os.ReadDir(wantDir); err != nil || len(entries) != 0 {
		t.Fatalf("专用探测目录应保持为空: len=%d err=%v", len(entries), err)
	}
	wantReal, err := filepath.EvalSymlinks(wantDir)
	if err != nil {
		t.Fatal(err)
	}
	tmpReal, _ := filepath.EvalSymlinks(os.TempDir())

	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("读取日志失败: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) < 5 {
		t.Fatalf("记录不完整: %q", string(data))
	}
	if lines[0] != wantReal || lines[0] == tmpReal {
		t.Fatalf("cwd = %q, want %q (not %q)", lines[0], wantReal, tmpReal)
	}
	if lines[1] != home {
		t.Fatalf("HOME = %q, want %q", lines[1], home)
	}
	if lines[2] != CodexDir(home) {
		t.Fatalf("CODEX_HOME = %q, want %q", lines[2], CodexDir(home))
	}
	if lines[3] != "1" {
		t.Fatalf("ZETA_CODEX_QUOTA_PROBE = %q, want 1", lines[3])
	}
	if lines[4] != "app-server --listen stdio://" {
		t.Fatalf("args = %q, want %q", lines[4], "app-server --listen stdio://")
	}
}

func BenchmarkCodexUsageAndRateLimitUpdate(b *testing.B) {
	acctRaw := json.RawMessage(`{"account":{"type":"chatgpt","email":"dev@example.com","planType":"pro"}}`)
	limitsRaw := json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex",
			"primary": {"usedPercent": 12.5, "resetsAt": 1893456000, "windowDurationMins": 300},
			"secondary": {"usedPercent": 24.5, "resetsAt": 1894000000, "windowDurationMins": 10080},
			"credits": {"hasCredits": true, "unlimited": false, "balance": "48211.68"},
			"planType": "pro"
		},
		"rateLimitsByLimitId": {
			"codex_bengalfox": {
				"limitId": "codex_bengalfox",
				"limitName": "GPT-5.3-Codex-Spark",
				"primary": {"usedPercent": 60, "resetsAt": 1893456000, "windowDurationMins": 300},
				"secondary": {"usedPercent": 95, "resetsAt": 1894000000, "windowDurationMins": 10080}
			}
		}
	}`)
	b.Run("UsageAndMetaFromRaw", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, _, _, err := UsageAndMetaFromRaw("", acctRaw, limitsRaw); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ParseRateLimitUpdate", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := ParseRateLimitUpdate(limitsRaw); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestCodexQuotaRefreshOn401AndSyncSlot(t *testing.T) {
	var reqBuf bytes.Buffer
	respStream := strings.Join([]string{
		`{"id":1,"result":{"userAgent":"fake-codex"}}`,
		`{"id":2,"result":{"account":{"type":"chatgpt","email":"old@example.com","planType":"plus"}}}`,
		`{"id":3,"error":{"code":-32603,"message":"failed to fetch codex rate limits: GET https://chatgpt.com/backend-api/wham/usage failed: 401 Unauthorized; body={\"error\":{\"code\":\"token_expired\"}}"}}`,
		`{"id":4,"result":{"account":{"type":"chatgpt","email":"new@example.com","planType":"pro"}}}`,
		`{"id":5,"result":{"accountId":"acct-refresh","rateLimits":{"limitId":"codex","primary":{"usedPercent":18,"windowDurationMins":300},"planType":"pro"}}}`,
	}, "\n") + "\n"

	snap, err := runAppServerQuery(context.Background(), &reqBuf, strings.NewReader(respStream))
	if err != nil {
		t.Fatalf("runAppServerQuery: %v", err)
	}
	if snap.Email != "new@example.com" || snap.PlanType != "pro" || snap.Primary == nil || snap.Primary.UsedPercent != 18 {
		t.Fatalf("续期后快照不符：%+v", snap)
	}
	sent := reqBuf.String()
	if !strings.Contains(sent, `"id":4,"method":"account/read","params":{"refreshToken":true}`) &&
		!(strings.Contains(sent, `"id":4`) && strings.Contains(sent, `"refreshToken":true`)) {
		t.Fatalf("未发送 refreshToken:true 请求：%s", sent)
	}
	if !strings.Contains(sent, `"id":5`) || !strings.Contains(sent, `"account/rateLimits/read"`) {
		t.Fatalf("续期后未重试 rateLimits/read：%s", sent)
	}

	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-refresh","access_token":"tok-old"}}`)
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	slot, err := host.Save(context.Background())
	if err != nil || slot == "" {
		t.Fatalf("Save slot: %q %v", slot, err)
	}
	orig := AppServerQueryFunc
	t.Cleanup(func() { AppServerQueryFunc = orig })
	AppServerQueryFunc = func(_ context.Context, h string) (AppServerSnapshot, error) {
		writeAuthFile(t, h, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-refresh","access_token":"tok-new"}}`)
		return snap, nil
	}
	got, err := QueryUsage(context.Background(), home)
	if err != nil || got.Plan != "ChatGPT Pro 200" {
		t.Fatalf("QueryUsage: %+v (%v)", got, err)
	}
	slotBytes, err := os.ReadFile(filepath.Join(home, StateRelDir, "auths", slot+".json"))
	if err != nil || !strings.Contains(string(slotBytes), `"tok-new"`) {
		t.Fatalf("刷新后的活跃凭据未同步回槽位：%q (%v)", string(slotBytes), err)
	}
	if NewQuotaStore(home).IsLoginEnded() {
		t.Fatal("续期成功不应标记 LoginEnded")
	}
}

func TestCodexQuotaMarksAndClearsLoginEnded(t *testing.T) {
	// 1. account/read(refreshToken:true) 返回 account=null + requiresOpenaiAuth=true，立即判定掉登录且不再发 id=5。
	var reqBuf bytes.Buffer
	stream1 := strings.Join([]string{
		`{"id":1,"result":{"userAgent":"fake-codex"}}`,
		`{"id":2,"result":{"account":{"type":"chatgpt","email":"a@example.com","planType":"plus"}}}`,
		`{"id":3,"error":{"code":-32603,"message":"401 Unauthorized token_expired"}}`,
		`{"id":4,"result":{"account":null,"requiresOpenaiAuth":true}}`,
	}, "\n") + "\n"
	if _, err := runAppServerQuery(context.Background(), &reqBuf, strings.NewReader(stream1)); !errors.Is(err, errCodexLoginEnded) {
		t.Fatalf("expected errCodexLoginEnded, got %v", err)
	}
	if strings.Contains(reqBuf.String(), `"id":5`) {
		t.Fatalf("已确认 requiresOpenaiAuth=true 后不应再发 id=5：%s", reqBuf.String())
	}

	// 2. 重试 id=5 仍返回 401，同样判定掉登录。
	reqBuf.Reset()
	stream2 := strings.Join([]string{
		`{"id":1,"result":{"userAgent":"fake-codex"}}`,
		`{"id":2,"error":{"code":-32603,"message":"Your access token could not be refreshed because your refresh token was already used. Please log out and sign in again."}}`,
		`{"id":3,"error":{"code":-32603,"message":"401 Unauthorized token_expired"}}`,
		`{"id":4,"error":{"code":-32603,"message":"refresh_token_reused"}}`,
		`{"id":5,"error":{"code":-32603,"message":"401 Unauthorized token_expired"}}`,
	}, "\n") + "\n"
	if _, err := runAppServerQuery(context.Background(), &reqBuf, strings.NewReader(stream2)); !errors.Is(err, errCodexLoginEnded) {
		t.Fatalf("expected errCodexLoginEnded on retry 401, got %v", err)
	}

	// 3. QueryUsage 写入 LoginEnded 指纹；List 返回 LoginEnded=true；外部重新登录改写 auth.json 后自动清除。
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-dead","access_token":"tok-dead"}}`)
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	if _, err := host.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	orig := AppServerQueryFunc
	t.Cleanup(func() { AppServerQueryFunc = orig })
	AppServerQueryFunc = func(context.Context, string) (AppServerSnapshot, error) {
		return AppServerSnapshot{}, errCodexLoginEnded
	}
	_, err := QueryUsage(context.Background(), home)
	le, ok := errors.AsType[*locales.Error](err)
	if !ok || le.Code() != "errNoSubscription" {
		t.Fatalf("QueryUsage err = %v, want errNoSubscription", err)
	}
	qs := NewQuotaStore(home)
	if !qs.IsLoginEnded() {
		t.Fatal("QueryUsage 确认掉登录后应置位 IsLoginEnded")
	}
	if st, err := host.List(context.Background()); err != nil || st.Current == nil || !st.Current.LoginEnded {
		t.Fatalf("List 应返回 Current.LoginEnded=true，实际 %+v (%v)", st.Current, err)
	}
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-dead","access_token":"tok-relogin"}}`)
	if qs.IsLoginEnded() {
		t.Fatal("外部重新登录改写 auth.json 后应自动解除 IsLoginEnded")
	}
	if st, err := host.List(context.Background()); err != nil || st.Current == nil || st.Current.LoginEnded {
		t.Fatalf("重新登录后 List 应返回 LoginEnded=false，实际 %+v (%v)", st.Current, err)
	}
}

func TestCodexQuotaNonAuthErrorDoesNotRefreshOrMarkEnded(t *testing.T) {
	cases := []struct {
		name   string
		stream string
		want   error
	}{
		{
			name: "http_502",
			stream: strings.Join([]string{
				`{"id":1,"result":{}}`,
				`{"id":2,"result":{"account":{"type":"chatgpt"}}}`,
				`{"id":3,"error":{"code":-32603,"message":"502 Bad Gateway"}}`,
			}, "\n") + "\n",
		},
		{
			name: "workspace_routing",
			stream: strings.Join([]string{
				`{"id":1,"result":{}}`,
				`{"id":2,"error":{"code":-32603,"message":"workspace routing discovery failed"}}`,
				`{"id":3,"error":{"code":-32603,"message":"workspace routing discovery timed out"}}`,
			}, "\n") + "\n",
		},
		{
			name: "eof",
			stream: strings.Join([]string{
				`{"id":1,"result":{}}`,
				`{"id":2,"result":{"account":{"type":"chatgpt"}}}`,
			}, "\n") + "\n",
			want: io.ErrUnexpectedEOF,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var reqBuf bytes.Buffer
			_, err := runAppServerQuery(context.Background(), &reqBuf, strings.NewReader(tc.stream))
			if err == nil || errors.Is(err, errCodexLoginEnded) {
				t.Fatalf("非认证错误不应返回 nil 或 errCodexLoginEnded：%v", err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err=%v, want %v", err, tc.want)
			}
			if strings.Contains(reqBuf.String(), `"refreshToken":true`) {
				t.Fatalf("非认证错误不应发起 refreshToken:true：%s", reqBuf.String())
			}
		})
	}
}
