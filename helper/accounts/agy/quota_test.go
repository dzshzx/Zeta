package agy

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/reading"
)

func TestQueryUsagePreservesRemainingFractionPrecision(t *testing.T) {
	home, _ := setupAgyHost(t)
	writeFakeToken(t, home, `{"id_token_email":"dev@example.com"}`)

	origRunner := UsageCommandFunc
	origCredits := CreditsCommandFunc
	t.Cleanup(func() {
		UsageCommandFunc = origRunner
		CreditsCommandFunc = origCredits
	})
	CreditsCommandFunc = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("credits unavailable")
	}
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
			`{"name":"Gemini Models","buckets":[` +
			`{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.87654321,"reset_time":"2026-12-08T00:00:00Z"},` +
			`{"id":"gemini-5h","window":"5h","remaining_fraction":0.99996,"reset_time":"2026-12-01T12:00:00Z"}` +
			`]},` +
			`{"name":"Claude and GPT models","buckets":[` +
			`{"id":"3p-weekly","window":"weekly","remaining_fraction":-0.1,"reset_time":"2026-12-08T00:00:00Z"},` +
			`{"id":"3p-5h","window":"5h","remaining_fraction":1.2,"reset_time":"2026-12-01T12:00:00Z"}` +
			`]}]}}}`), nil
	}

	raw, err := QueryUsageJSON(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsageJSON: %v", err)
	}
	snap, err := accounts.ParseUsage(raw, time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC))
	if err != nil || len(snap.Windows) != 4 {
		t.Fatalf("ParseUsage: snap=%+v err=%v", snap, err)
	}

	// 1 - 0.87654321 = 0.12345679，不应被截断到 0.1235
	if math.Abs(snap.Windows[0].Used-0.12345679) > 1e-12 {
		t.Fatalf("Gemini weekly Used = %.12f, want 0.12345679", snap.Windows[0].Used)
	}
	// 1 - 0.99996 = 0.00004（0.004%），不应被 0.01% 四舍五入抹成 0
	if math.Abs(snap.Windows[1].Used-0.00004) > 1e-12 {
		t.Fatalf("Gemini 5h Used = %.12f, want 0.00004", snap.Windows[1].Used)
	}
	// 越界比例钳位到 [0, 1]
	if snap.Windows[2].Used != 1.0 || snap.Windows[3].Used != 0.0 {
		t.Fatalf("越界钳位不对：%+v", snap.Windows[2:])
	}
	// LimitID / WindowMinutes / 显式连续步长 0（即使 100% / 0% 恰为整数也不误标为 1）
	if snap.Windows[0].LimitID != "gemini" || snap.Windows[0].WindowMinutes != 10080 || snap.Windows[0].Step != 0 ||
		snap.Windows[1].LimitID != "gemini" || snap.Windows[1].WindowMinutes != 300 || snap.Windows[1].Step != 0 ||
		snap.Windows[2].LimitID != "claude_gpt" || snap.Windows[2].WindowMinutes != 10080 || snap.Windows[2].Step != 0 ||
		snap.Windows[3].LimitID != "claude_gpt" || snap.Windows[3].WindowMinutes != 300 || snap.Windows[3].Step != 0 {
		t.Fatalf("agy 窗口元数据不符：%+v", snap.Windows)
	}

	// QuotaStore.Usage 自动保存结构化读数日志（含 step:0）
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	qs := NewQuotaStore(home)
	if _, fresh, err := qs.Usage(raw, time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)); err != nil || !fresh {
		t.Fatalf("qs.Usage: fresh=%v err=%v", fresh, err)
	}
	lines, bad, err := reading.ReadLog(reading.LogPathFor(reading.Dir(home), "agy", "agy-a"))
	if err != nil || bad != 0 || len(lines) != 4 {
		t.Fatalf("agy ReadLog = %d 条 (bad=%d err=%v)", len(lines), bad, err)
	}
	for i, l := range lines {
		if l.Step == nil || *l.Step != 0 {
			t.Fatalf("agy 读数 line[%d] 应显式带 step=0：%+v", i, l)
		}
	}
}

func TestQueryUsageCreditsAndTempConversationCleanup(t *testing.T) {
	home, _ := setupAgyHost(t)
	writeFakeToken(t, home, `{"id_token_email":"dev@example.com"}`)

	convID := "12345678-1234-4123-8123-123456789abc"
	convDir := filepath.Join(AgyDir(home), "brain", convID)
	if err := os.MkdirAll(convDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(convDir, "meta.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	origUsage := UsageCommandFunc
	origCredits := CreditsCommandFunc
	t.Cleanup(func() {
		UsageCommandFunc = origUsage
		CreditsCommandFunc = origCredits
	})
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"conversation_id":"","status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
			`{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.5,"reset_time":"2026-12-12T22:01:12Z"}]}]}}}`), nil
	}
	CreditsCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"conversation_id":"` + convID + `","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":0}}}`), nil
	}

	raw, err := QueryUsageJSON(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsageJSON: %v", err)
	}
	snap, err := accounts.ParseUsage(raw, time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseUsage: %v", err)
	}
	if snap.Extra == nil || !snap.Extra.Enabled || snap.Extra.Currency != "credits" ||
		snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 0 ||
		snap.Extra.DecimalPlaces == nil || *snap.Extra.DecimalPlaces != 0 {
		t.Fatalf("0 积分余额应保留显示：%+v", snap.Extra)
	}
	if _, err := os.Stat(convDir); !os.IsNotExist(err) {
		t.Fatalf("credits 返回临时会话 ID 时应清理目录，但 stat=%v", err)
	}
}

func TestQueryUsageCreditsNDJSONAndEarlyCancel(t *testing.T) {
	home, _ := setupAgyHost(t)
	writeFakeToken(t, home, `{"id_token_email":"dev@example.com"}`)

	origUsage := UsageCommandFunc
	origCredits := CreditsCommandFunc
	t.Cleanup(func() {
		UsageCommandFunc = origUsage
		CreditsCommandFunc = origCredits
	})

	// 1. 多行 NDJSON 输出：前导 init 行与无关行不应阻断或污染后续 credits 行解析
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"type":"init"}` + "\n" +
			`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.75,"reset_time":"2026-12-12T22:01:12Z"}]}]}}}`), nil
	}
	CreditsCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"type":"init","status":"RUNNING"}` + "\n" +
			`{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":2331}}}`), nil
	}

	raw, err := QueryUsageJSON(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsageJSON(NDJSON): %v", err)
	}
	snap, err := accounts.ParseUsage(raw, time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ParseUsage(NDJSON): %v", err)
	}
	if snap.Extra == nil || !snap.Extra.Enabled || snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 2331 {
		t.Fatalf("NDJSON credits 解析不对：%+v", snap.Extra)
	}

	// 2. UsageCommandFunc 失败时提前取消 CreditsCommandFunc 上下文，不空等积分命令
	cancelled := make(chan struct{})
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("usage boom")
	}
	CreditsCommandFunc = func(ctx context.Context, _ string) ([]byte, error) {
		<-ctx.Done()
		close(cancelled)
		return nil, ctx.Err()
	}

	if _, err := QueryUsageJSON(context.Background(), home); err == nil {
		t.Fatal("usage 失败时 QueryUsageJSON 应返回错误")
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("usage 失败返回前应已取消并等待 credits 协程结束")
	}
}

func TestParseAgyCreditsExtraDistinguishesFailureFromNoCredits(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantNil bool
		enabled bool
	}{
		{"查询失败无输出", "", true, false},
		{"输出无法识别", "Error: something went wrong", true, false},
		{"应答没有余额字段", `{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{}}}`, false, false},
		{"有余额", `{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":2331}}}`, false, true},
	}
	for _, c := range cases {
		got := parseAgyCreditsExtra([]byte(c.raw))
		if (got == nil) != c.wantNil {
			t.Fatalf("%s：nil=%v，期望 nil=%v", c.name, got == nil, c.wantNil)
		}
		if got != nil && got.Enabled != c.enabled {
			t.Fatalf("%s：Enabled=%v，期望 %v", c.name, got.Enabled, c.enabled)
		}
	}
}

func TestQueryUsageOmitsMissingRemainingFractionBuckets(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name        string
		usageJSON   string
		wantWindows int
		wantUsed    []float64
		wantFresh   bool
	}{
		{
			name: "部分桶缺失remaining_fraction时不合成假0%",
			usageJSON: `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
				`{"name":"Gemini Models","buckets":[` +
				`{"id":"gemini-weekly","window":"weekly","reset_time":"2026-12-16T09:47:55Z"},` +
				`{"id":"gemini-5h","window":"5h","remaining_fraction":0.25,"reset_time":"2026-12-10T12:00:00Z"}` +
				`]},` +
				`{"name":"Claude and GPT models","buckets":[` +
				`{"id":"3p-weekly","window":"weekly","remaining_fraction":0,"reset_time":"2026-12-16T09:47:55Z"},` +
				`{"id":"3p-5h","window":"5h"}` +
				`]}]}}}`,
			wantWindows: 2,
			wantUsed:    []float64{0.75, 1.0},
			wantFresh:   true,
		},
		{
			name: "全部桶缺失remaining_fraction时返回空窗口并触发保留旧窗口兜底",
			usageJSON: `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
				`{"name":"Gemini Models","buckets":[` +
				`{"id":"gemini-weekly","window":"weekly","reset_time":"2026-12-16T09:47:55Z"},` +
				`{"id":"gemini-5h","window":"5h"}` +
				`]}]}}}`,
			wantWindows: 0,
			wantFresh:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home, _ := setupAgyHost(t)
			writeFakeToken(t, home, `{"id_token_email":"dev@example.com"}`)
			t.Setenv("AGENT_USAGE_DATA_DIR", "")

			origUsage := UsageCommandFunc
			origCredits := CreditsCommandFunc
			t.Cleanup(func() {
				UsageCommandFunc = origUsage
				CreditsCommandFunc = origCredits
			})
			CreditsCommandFunc = func(context.Context, string) ([]byte, error) {
				return []byte(`{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":1500}}}`), nil
			}

			// 先写入一份有效的旧窗口快照，验证全部桶缺失时走保留旧窗口兜底。
			qs := NewQuotaStore(home)
			UsageCommandFunc = func(context.Context, string) ([]byte, error) {
				return []byte(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
					`{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.6,"reset_time":"2026-12-16T09:47:55Z"}]}]}}}`), nil
			}
			seedRaw, err := QueryUsageJSON(context.Background(), home)
			if err != nil {
				t.Fatalf("seed QueryUsageJSON: %v", err)
			}
			if _, fresh, err := qs.Usage(seedRaw, now); err != nil || !fresh {
				t.Fatalf("seed qs.Usage: fresh=%v err=%v", fresh, err)
			}

			// 再执行本次用例输出
			UsageCommandFunc = func(context.Context, string) ([]byte, error) {
				return []byte(tc.usageJSON), nil
			}
			raw, err := QueryUsageJSON(context.Background(), home)
			if err != nil {
				t.Fatalf("QueryUsageJSON: %v", err)
			}
			parsed, err := accounts.ParseUsage(raw, now.Add(time.Minute))
			if err != nil {
				t.Fatalf("ParseUsage: %v", err)
			}
			if len(parsed.Windows) != tc.wantWindows {
				t.Fatalf("parsed.Windows = %d，期望 %d：%+v", len(parsed.Windows), tc.wantWindows, parsed.Windows)
			}
			for i, want := range tc.wantUsed {
				if math.Abs(parsed.Windows[i].Used-want) > 1e-12 {
					t.Fatalf("window[%d].Used = %.6f，期望 %.6f", i, parsed.Windows[i].Used, want)
				}
			}

			merged, fresh, err := qs.Usage(raw, now.Add(time.Minute))
			if err != nil {
				t.Fatalf("qs.Usage: %v", err)
			}
			if fresh != tc.wantFresh {
				t.Fatalf("qs.Usage fresh = %v，期望 %v", fresh, tc.wantFresh)
			}
			if !tc.wantFresh {
				if len(merged.Windows) != 1 || math.Abs(merged.Windows[0].Used-0.4) > 1e-12 {
					t.Fatalf("全部桶缺失时应保留旧窗口（Used=0.4）：%+v", merged.Windows)
				}
				if merged.Extra == nil || !merged.Extra.Enabled || merged.Extra.BalanceMin == nil || *merged.Extra.BalanceMin != 1500 {
					t.Fatalf("保留旧窗口时应同时更新新积分余额：%+v", merged.Extra)
				}
			}
		})
	}
}
