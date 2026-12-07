package agy

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
)

func TestQueryUsagePreservesRemainingFractionPrecision(t *testing.T) {
	home, _ := setupAgyHost(t)
	writeFakeToken(t, home, `{"id_token_email":"dev@example.com"}`)

	origRunner := UsageCommandFunc
	t.Cleanup(func() { UsageCommandFunc = origRunner })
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
}
