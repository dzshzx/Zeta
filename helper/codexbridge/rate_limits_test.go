package codexbridge

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	codexacct "github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/internal/acctrpc"
)

func TestRateLimitsUpdatedDrivesMultiBucketQuotaSink(t *testing.T) {
	home := t.TempDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-bridge-tok","account_id":"acct-bridge-1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Home: home}})

	// 先发一条空窗口通知，桥接不应发出 rate_limit_event
	h.srv.notify("account/rateLimits/updated", map[string]any{"rateLimits": map[string]any{}})

	// 1. 默认桶更新
	h.srv.notify("account/rateLimits/updated", map[string]any{
		"rateLimits": map[string]any{
			"limitId":   "codex",
			"primary":   map[string]any{"usedPercent": 18.25, "resetsAt": 1893456000, "windowDurationMins": 300},
			"secondary": map[string]any{"usedPercent": 33.5, "resetsAt": 1894000000, "windowDurationMins": 10080},
			"planType":  "pro",
		},
	})
	ev1 := h.waitEvent(func(m map[string]any) bool { return m["type"] == "rate_limit_event" })

	// 2. 非默认 Spark 桶更新（独立额度桶 codex_bengalfox）
	h.srv.notify("account/rateLimits/updated", map[string]any{
		"rateLimits": map[string]any{
			"limitId":   "codex_bengalfox",
			"limitName": "GPT-5.3-Codex-Spark",
			"primary":   map[string]any{"usedPercent": 11.125, "resetsAt": 1893456000, "windowDurationMins": 300},
			"secondary": map[string]any{"usedPercent": 92.0, "resetsAt": 1894000000, "windowDurationMins": 10080},
			"planType":  "pro",
		},
	})
	ev2 := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "rate_limit_event" {
			return false
		}
		raw, _ := json.Marshal(m["rate_limit_info"])
		return json.Valid(raw) && string(raw) != "" && containsScope(raw, "GPT-5.3-Codex-Spark")
	})

	// 沿着 QuotaSink -> slotstore.QuotaStore -> QuotaWatch 回调链验证实时推送与多桶隔离
	qs := codexacct.NewQuotaStore(home)
	watchTriggers := 0
	sink := acctrpc.NewQuotaSink(acctrpc.NewQuotaBackend(
		"codex",
		qs,
		func() string { return codexacct.CurrentRelay(home) },
		nil,
		nil,
	), func() { watchTriggers++ })
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	sink.Now = func() time.Time { return now }

	info1, err := json.Marshal(ev1["rate_limit_info"])
	if err != nil {
		t.Fatal(err)
	}
	info2, err := json.Marshal(ev2["rate_limit_info"])
	if err != nil {
		t.Fatal(err)
	}

	sink.RateLimit(info1)
	if watchTriggers != 1 {
		t.Fatalf("默认桶推送后 watchTriggers = %d, want 1", watchTriggers)
	}
	now = now.Add(time.Second)
	sink.RateLimit(info2)
	if watchTriggers != 2 {
		t.Fatalf("Spark 桶推送后 watchTriggers = %d, want 2", watchTriggers)
	}
	// 同值再次推送不得重复唤醒 QuotaWatch
	now = now.Add(time.Second)
	sink.RateLimit(info2)
	if watchTriggers != 2 {
		t.Fatalf("同值重复推送不应触发 QuotaWatch：watchTriggers = %d", watchTriggers)
	}

	stored, err := qs.Get()
	if err != nil || stored == nil || len(stored.Windows) != 4 {
		t.Fatalf("缓存快照应保留全部 4 个窗口：%+v (%v)", stored, err)
	}
	if stored.Plan != "ChatGPT Pro 200" {
		t.Fatalf("Plan = %q, want ChatGPT Pro 200", stored.Plan)
	}
	if math.Abs(stored.Windows[0].Used-0.1825) > 1e-12 ||
		math.Abs(stored.Windows[1].Used-0.335) > 1e-12 ||
		stored.Windows[2].Scope != "GPT-5.3-Codex-Spark" || math.Abs(stored.Windows[2].Used-0.11125) > 1e-12 ||
		stored.Windows[3].Scope != "GPT-5.3-Codex-Spark" || math.Abs(stored.Windows[3].Used-0.92) > 1e-12 {
		t.Fatalf("多桶窗口数值或归属不对：%+v", stored.Windows)
	}

	// 验证客户端侧 Headline 仍为默认周限，不被高占用的 Spark 桶抢占
	rawSnap, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var apiSnap coreapi.QuotaSnapshot
	if err := json.Unmarshal(rawSnap, &apiSnap); err != nil {
		t.Fatal(err)
	}
	if head, ok := apiSnap.Headline(); !ok || head.Kind != "weekly_all" || head.Scope != "" || head.PercentText() != "34" {
		t.Fatalf("Headline 应为默认周限(34%%)：%+v (ok=%v)", head, ok)
	}

	// 确认空窗口通知未产生多余的 rate_limit_event（总共仅 2 条）
	rateEvents := 0
	for _, line := range h.outBuf.Lines() {
		if line["type"] == "rate_limit_event" {
			rateEvents++
		}
	}
	if rateEvents != 2 {
		t.Fatalf("rate_limit_event 计数 = %d, want 2", rateEvents)
	}
}

func containsScope(raw []byte, want string) bool {
	var p struct {
		Limits []struct {
			Scope *struct {
				Model *struct {
					DisplayName string `json:"display_name"`
				} `json:"model"`
			} `json:"scope"`
		} `json:"limits"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return false
	}
	for _, r := range p.Limits {
		if r.Scope != nil && r.Scope.Model != nil && r.Scope.Model.DisplayName == want {
			return true
		}
	}
	return false
}
