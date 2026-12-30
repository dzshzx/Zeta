package codex

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/coreapi"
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
