package agy

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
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

	snap, err := QueryUsage(context.Background(), home)
	if err != nil || len(snap.Windows) != 4 {
		t.Fatalf("QueryUsage: snap=%+v err=%v", snap, err)
	}

	if math.Abs(snap.Windows[0].Used-0.12345679) > 1e-12 {
		t.Fatalf("Gemini weekly Used = %.12f, want 0.12345679", snap.Windows[0].Used)
	}
	if math.Abs(snap.Windows[1].Used-0.00004) > 1e-12 {
		t.Fatalf("Gemini 5h Used = %.12f, want 0.00004", snap.Windows[1].Used)
	}
	if snap.Windows[2].Used != 1.0 || snap.Windows[3].Used != 0.0 {
		t.Fatalf("越界钳位不对：%+v", snap.Windows[2:])
	}
	if snap.Windows[0].LimitID != "gemini" || snap.Windows[0].WindowMinutes != 10080 || snap.Windows[0].Step != 0 ||
		snap.Windows[1].LimitID != "gemini" || snap.Windows[1].WindowMinutes != 300 || snap.Windows[1].Step != 0 ||
		snap.Windows[2].LimitID != "claude_gpt" || snap.Windows[2].WindowMinutes != 10080 || snap.Windows[2].Step != 0 ||
		snap.Windows[3].LimitID != "claude_gpt" || snap.Windows[3].WindowMinutes != 300 || snap.Windows[3].Step != 0 {
		t.Fatalf("agy 窗口元数据不符：%+v", snap.Windows)
	}

	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	qs := NewQuotaStore(home)
	if _, fresh, err := qs.Usage(snap, time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)); err != nil || !fresh {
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

	snap, err := QueryUsage(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsage: %v", err)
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

	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"type":"init"}` + "\n" +
			`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.75,"reset_time":"2026-12-12T22:01:12Z"}]}]}}}`), nil
	}
	CreditsCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"type":"init","status":"RUNNING"}` + "\n" +
			`{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":2331}}}`), nil
	}

	snap, err := QueryUsage(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsage(NDJSON): %v", err)
	}
	if snap.Extra == nil || !snap.Extra.Enabled || snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 2331 {
		t.Fatalf("NDJSON credits 解析不对：%+v", snap.Extra)
	}

	cancelled := make(chan struct{})
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return nil, errors.New("usage boom")
	}
	CreditsCommandFunc = func(ctx context.Context, _ string) ([]byte, error) {
		<-ctx.Done()
		close(cancelled)
		return nil, ctx.Err()
	}

	if _, err := QueryUsage(context.Background(), home); err == nil {
		t.Fatal("usage 失败时 QueryUsage 应返回错误")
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

func TestUsageBucketKinds(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	home, _ := setupAgyHost(t)
	store := NewQuotaStore(home)
	for _, tc := range []struct {
		field       string
		used        float64
		remaining   int64
		unavailable bool
		severity    accounts.Severity
	}{
		{`"remaining_fraction":0.25`, .75, -1, false, accounts.Normal},
		{`"remaining_fraction":0`, 1, -1, false, accounts.Critical},
		{`"remaining_amount":0`, 0, 0, false, accounts.Critical},
		{`"remaining_amount":7`, 0, 7, false, accounts.Normal},
		{`"remaining_amount":null`, 0, -1, true, accounts.Normal},
		{`"remaining_fraction":null`, 0, -1, true, accounts.Normal},
		{`"remaining_fraction":1,"remaining_amount":0`, 0, -1, false, accounts.Normal},
		{`"id":"missing"`, 0, -1, true, accounts.Normal},
	} {
		windows, err := parseAgyUsageWindows([]byte(`{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"weekly","reset_time":"2026-12-16T09:47:55Z",`+tc.field+`}]}]}}}`), nil)
		if err != nil || len(windows) != 1 {
			t.Fatalf("%s: %v %v", tc.field, windows, err)
		}
		snap, fresh, err := store.Usage(accounts.Snapshot{
			Subscription: "antigravity",
			Windows:      windows,
			Extra:        accounts.NewCreditsExtra(1500),
		}, now)
		if err != nil || !fresh || len(snap.Windows) != 1 || snap.Extra == nil {
			t.Fatalf("%s: %+v %v %v", tc.field, snap, fresh, err)
		}
		w := snap.Windows[0]
		if w.Used != tc.used || w.Unavailable != tc.unavailable || (w.Remaining == nil) != (tc.remaining < 0) || w.Remaining != nil && *w.Remaining != tc.remaining || w.Severity != tc.severity {
			t.Fatalf("%s: %+v", tc.field, w)
		}
		wire, err := json.Marshal(w)
		var view coreapi.QuotaWindow
		if err != nil || json.Unmarshal(wire, &view) != nil || view.Unavailable != tc.unavailable || (view.Ratio() == nil) != (tc.remaining >= 0 || tc.unavailable) || view.Remaining != nil && *view.Remaining != tc.remaining {
			t.Fatalf("%s: RPC %s", tc.field, wire)
		}
		entries := accounts.SnapshotReadingEntries("agy", "a", "", snap)
		if (len(entries) == 1) != (tc.remaining < 0 && !tc.unavailable) {
			t.Fatalf("%s: %+v", tc.field, entries)
		}
		now = now.Add(time.Minute)
	}
}

func TestActiveQuotaSkipsUnavailable(t *testing.T) {
	windows := []accounts.Window{{Group: "weekly", Unavailable: true}, {Group: "session", Remaining: new(int64(0))}}
	markDefaultActive(windows)
	if windows[0].Active || !windows[1].Active {
		t.Fatalf("%+v", windows)
	}
}

func TestUsageCannotFollowAccountSwitch(t *testing.T) {
	home, _ := loggedInAgy(t)
	store := NewQuotaStore(home)
	oldUsage, oldCredits := UsageCommandFunc, CreditsCommandFunc
	t.Cleanup(func() { UsageCommandFunc, CreditsCommandFunc = oldUsage, oldCredits })
	CreditsCommandFunc = nil
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return []byte(`{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"weekly","remaining_amount":3}]}]}}}`), nil
	}
	queried, err := QueryUsage(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	stamp := store.LoginStamp()
	writeFakeToken(t, home, `{"id_token_email":"next@example.com"}`)
	if stamp == "" || store.LoginStamp() == stamp || store.LoginStamp() == "" {
		t.Fatal("测试未切换到另一有效账号")
	}
	if snap, fresh, err := store.Usage(queried, time.Now()); err != nil || fresh || len(snap.Windows) != 0 {
		t.Fatalf("旧额度串入新账号: fresh=%v err=%v", fresh, err)
	}
	if snap, err := store.Get(); err != nil || snap != nil {
		t.Fatalf("新账号不应有额度缓存: %v", err)
	}
}

func TestRunAgyCommandUsesDedicatedProbeDir(t *testing.T) {
	home, _ := setupAgyHost(t)
	writeFakeToken(t, home, `{"id_token_email":"probe@example.com"}`)

	logDir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "fake-agy")
	script := `#!/bin/bash
set -euo pipefail
case "${1:-}" in
  usage)
    printf '%s\n%s\n%s\n' "$(pwd -P)" "$HOME" "$*" > "` + logDir + `/usage.txt"
    printf '{"conversation_id":"","status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.6,"reset_time":"2026-12-16T00:00:00Z"}]}]}}}\n'
    ;;
  -p)
    printf '%s\n%s\n%s\n' "$(pwd -P)" "$HOME" "$*" > "` + logDir + `/credits.txt"
    printf '{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":777}}}\n'
    ;;
  *)
    printf 'unexpected args: %s\n' "$*" >&2
    exit 2
    ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_AGY_BIN", bin)

	snap, err := QueryUsage(context.Background(), home)
	if err != nil || len(snap.Windows) != 1 || snap.Extra == nil || !snap.Extra.Enabled ||
		snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 777 {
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

	for _, tc := range []struct {
		file string
		args string
	}{
		{"usage.txt", "usage --json"},
		{"credits.txt", "-p /credits --output-format json"},
	} {
		data, err := os.ReadFile(filepath.Join(logDir, tc.file))
		if err != nil {
			t.Fatalf("读取 %s: %v", tc.file, err)
		}
		lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(lines) < 3 {
			t.Fatalf("%s 记录不完整: %q", tc.file, string(data))
		}
		if lines[0] != wantReal || lines[0] == tmpReal {
			t.Fatalf("%s cwd = %q, want %q (not %q)", tc.file, lines[0], wantReal, tmpReal)
		}
		if lines[1] != home {
			t.Fatalf("%s HOME = %q, want %q", tc.file, lines[1], home)
		}
		if lines[2] != tc.args {
			t.Fatalf("%s args = %q, want %q", tc.file, lines[2], tc.args)
		}
	}
}

func TestParseAgyUsageMaps166AuthRequiredCaseInsensitively(t *testing.T) {
	const msg166 = "Error: authentication required. Run 'agy login' or 'agy' to log in, then retry."
	cases := []struct {
		name   string
		raw    []byte
		runErr error
	}{
		{name: "166_stderr", runErr: errors.New(msg166)},
		{name: "166_stdout", raw: []byte(msg166)},
		{name: "uppercase_please_sign_in", raw: []byte("Please sign in to continue")},
		{name: "oauth_url", runErr: errors.New("open https://accounts.google.com/o/oauth2/auth")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseAgyUsageWindows(tc.raw, tc.runErr)
			le, ok := errors.AsType[*locales.Error](err)
			if !ok || le.Code() != "errNoSubscription" {
				t.Fatalf("parseAgyUsageWindows err = %v, want *locales.Error{errNoSubscription}", err)
			}
		})
	}

	home, host := setupAgyHost(t)
	writeFakeToken(t, home, `{"id_token_email":"unauth@example.com"}`)
	origUsage, origCredits := UsageCommandFunc, CreditsCommandFunc
	t.Cleanup(func() {
		UsageCommandFunc = origUsage
		CreditsCommandFunc = origCredits
	})
	UsageCommandFunc = func(context.Context, string) ([]byte, error) {
		return nil, errors.New(msg166)
	}
	CreditsCommandFunc = nil
	_, err := QueryUsage(context.Background(), home)
	le, ok := errors.AsType[*locales.Error](err)
	if !ok || le.Code() != "errNoSubscription" {
		t.Fatalf("QueryUsage err = %v, want *locales.Error{errNoSubscription}", err)
	}
	qs := NewQuotaStore(home)
	if !qs.IsLoginEnded() {
		t.Fatal("鉴权失败后应标记 LoginEnded")
	}
	if st, err := host.List(context.Background()); err != nil || st.Current == nil || !st.Current.LoginEnded {
		t.Fatalf("List 应返回 Current.LoginEnded=true，实际 %+v (%v)", st.Current, err)
	}
	writeFakeToken(t, home, `{"id_token_email":"unauth@example.com","refresh_token":"new-tok"}`)
	if qs.IsLoginEnded() {
		t.Fatal("覆写新凭据文件后应自动解除 LoginEnded")
	}
	if st, err := host.List(context.Background()); err != nil || st.Current == nil || st.Current.LoginEnded {
		t.Fatalf("重新登录后 List 应返回 LoginEnded=false，实际 %+v (%v)", st.Current, err)
	}
}

func BenchmarkAgyParseUsageAndCredits(b *testing.B) {
	usageRaw := []byte(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
		`{"name":"Gemini Models","buckets":[` +
		`{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.87654321,"reset_time":"2026-12-08T00:00:00Z"},` +
		`{"id":"gemini-5h","window":"5h","remaining_fraction":0.95,"reset_time":"2026-12-01T12:00:00Z"}` +
		`]},` +
		`{"name":"Claude and GPT models","buckets":[` +
		`{"id":"3p-weekly","window":"weekly","remaining_fraction":0.5,"reset_time":"2026-12-08T00:00:00Z"},` +
		`{"id":"3p-5h","window":"5h","remaining_fraction":0.8,"reset_time":"2026-12-01T12:00:00Z"}` +
		`]}]}}}`)
	creditsRaw := []byte(`{"conversation_id":"","status":"SUCCESS","command":{"name":"credits","data":{"remaining_credits":2331}}}`)
	b.ReportAllocs()
	for range b.N {
		if _, err := parseAgyUsageWindows(usageRaw, nil); err != nil {
			b.Fatal(err)
		}
		if ex := parseAgyCreditsExtra(creditsRaw); ex == nil {
			b.Fatal("nil extra")
		}
	}
}
