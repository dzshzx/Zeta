package codex

import (
	"encoding/json"
	"math"
	"slices"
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

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for range 20 {
		raw, email, plan, err := FormatUsageAndMetaFromRaw(acctRaw, limitsRaw)
		if err != nil || email != "dev@example.com" || plan != "ChatGPT Pro" {
			t.Fatalf("FormatUsageAndMetaFromRaw: email=%q plan=%q err=%v", email, plan, err)
		}
		snap, err := accounts.ParseUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseUsage: %v", err)
		}
		var gotOrder []string
		for _, w := range snap.Windows {
			gotOrder = append(gotOrder, w.Kind+"|"+w.Scope)
		}
		if !slices.Equal(gotOrder, wantOrder) {
			t.Fatalf("窗口次序不稳定或不符：\ngot  %q\nwant %q", gotOrder, wantOrder)
		}
		// 保留原始浮点精度，不做 0.01% 截断
		if math.Abs(snap.Windows[0].Used-0.1234567) > 1e-12 {
			t.Fatalf("默认桶 5h 精度丢失：%.12f", snap.Windows[0].Used)
		}
		if math.Abs(snap.Windows[4].Used-0.95125) > 1e-12 {
			t.Fatalf("Spark 周限精度丢失：%.12f", snap.Windows[4].Used)
		}
		if math.Abs(snap.Windows[5].Used-0.000045) > 1e-12 {
			t.Fatalf("Zebra 5h 精度丢失：%.12f", snap.Windows[5].Used)
		}
		// 默认桶周限为唯一 Active，且 Headline 不会被高用量的 Spark 桶抢占
		if !snap.Windows[1].Active || snap.Windows[4].Active {
			t.Fatalf("Active 标记错误：default=%v spark=%v", snap.Windows[1].Active, snap.Windows[4].Active)
		}
		h, ok := toCoreAPISnapshot(t, snap).Headline()
		if !ok || h.Kind != "weekly_all" || h.Scope != "" || h.Percent() != 25 {
			t.Fatalf("Headline 被非默认桶抢占：%+v (ok=%v)", h, ok)
		}
	}
}

func TestRateLimitsTopLevelNonDefaultDoesNotOverwriteDefaultBucket(t *testing.T) {
	raw, _, _, err := FormatUsageAndMetaFromRaw(nil, json.RawMessage(`{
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
	if err != nil {
		t.Fatalf("FormatUsageAndMetaFromRaw: %v", err)
	}
	snap, err := accounts.ParseUsage(raw, time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	if err != nil || len(snap.Windows) != 3 {
		t.Fatalf("ParseUsage = %+v (%v)", snap, err)
	}
	if snap.Windows[0].Kind != "session" || snap.Windows[0].Used != 0.1 ||
		snap.Windows[1].Kind != "weekly_all" || snap.Windows[1].Used != 0.2 || !snap.Windows[1].Active ||
		snap.Windows[2].Kind != "session_scoped" || snap.Windows[2].Scope != "GPT-5.3-Codex-Spark" || snap.Windows[2].Used != 0.8 {
		t.Fatalf("非默认 rateLimits 不应覆盖默认桶：%+v", snap.Windows)
	}
}

func TestFormatRateLimitEventInfoDrivesMultiBucketQuotaStore(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-tok","account_id":"acct-codex-multi"}}`)
	qs := NewQuotaStore(home)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	// 1. 初始默认桶快照
	initUsage, _, _, err := FormatUsageAndMetaFromRaw(nil, json.RawMessage(`{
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

	// 2. 收到 Spark 桶的 account/rateLimits/updated 通知
	sparkInfo, err := FormatRateLimitEventInfo(json.RawMessage(`{
		"rateLimits": {
			"limitId": "codex_bengalfox",
			"limitName": "GPT-5.3-Codex-Spark",
			"primary": {"usedPercent": 42.125, "resetsAt": 1893456000, "windowDurationMins": 300},
			"secondary": {"usedPercent": 88.5, "resetsAt": 1894000000, "windowDurationMins": 10080},
			"planType": "pro"
		}
	}`))
	if err != nil || len(sparkInfo) == 0 {
		t.Fatalf("FormatRateLimitEventInfo: %s (%v)", sparkInfo, err)
	}
	snap, changed, err := qs.Event(sparkInfo, now.Add(time.Second))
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

	// 3. 相同 Spark 事件再发一次不触发变化
	if _, changed, err := qs.Event(sparkInfo, now.Add(2*time.Second)); err != nil || changed {
		t.Fatalf("重复事件不应算变化：changed=%v err=%v", changed, err)
	}

	// 4. 再读缓存核对 Headline 仍在默认周限
	stored, err := qs.Get()
	if err != nil || stored == nil || len(stored.Windows) != 4 {
		t.Fatalf("Get: %+v (%v)", stored, err)
	}
	if h, ok := toCoreAPISnapshot(t, *stored).Headline(); !ok || h.Kind != "weekly_all" || h.Scope != "" || h.Percent() != 30 {
		t.Fatalf("Headline 应保持默认桶周限：%+v (ok=%v)", h, ok)
	}

	// 5. 空窗口通知返回 nil, nil
	emptyInfo, err := FormatRateLimitEventInfo(json.RawMessage(`{"rateLimits":{}}`))
	if err != nil || emptyInfo != nil {
		t.Fatalf("空窗口通知应忽略：info=%s err=%v", emptyInfo, err)
	}

	// 6. 核对默认桶与 Spark 桶的 LimitID / WindowMinutes / 显式步长 1 及自动保存的读数日志
	if stored.Windows[0].LimitID != "codex" || stored.Windows[0].WindowMinutes != 300 || stored.Windows[0].Step != 1 ||
		stored.Windows[1].LimitID != "codex" || stored.Windows[1].WindowMinutes != 10080 || stored.Windows[1].Step != 1 ||
		stored.Windows[2].LimitID != "codex_bengalfox" || stored.Windows[2].WindowMinutes != 300 || stored.Windows[2].Step != 1 ||
		stored.Windows[3].LimitID != "codex_bengalfox" || stored.Windows[3].WindowMinutes != 10080 || stored.Windows[3].Step != 1 {
		t.Fatalf("Codex 窗口元数据不符：%+v", stored.Windows)
	}
	lines, bad, err := reading.ReadLog(reading.LogPathFor(reading.Dir(home), "codex", "codex"))
	if err != nil || bad != 0 || len(lines) != 4 {
		t.Fatalf("Codex ReadLog = %d 条 (bad=%d err=%v): %+v", len(lines), bad, err, lines)
	}
}
