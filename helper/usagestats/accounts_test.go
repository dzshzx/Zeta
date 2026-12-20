package usagestats

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func acctSources(t *testing.T, ctx *Context) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range mustQuery(t, ctx, "SELECT ukey, source FROM events ORDER BY ukey") {
		out[r.Str("ukey")] = r.Str("source")
	}
	return out
}

func TestClaudeSyncStopsScanningProjectsDir(t *testing.T) {
	ctx := newTestContext(t)
	writeJSONL(t, filepath.Join(ctx.Args.ClaudeHome, "projects", "proj", "s.jsonl"),
		claudeMessage("m_ignored", 10, "2026-10-17T01:00:00Z", "claude-opus-5"))

	stats, err := primary.Sync(ctx)
	if err != nil {
		t.Fatalf("primary.Sync: %v", err)
	}
	if stats.FilesScanned != 0 || stats.FilesRead != 0 || stats.EventsAdded != 0 {
		t.Fatalf("claude Sync 应停止扫描 ~/.claude/projects，实际 %+v", stats)
	}
	if len(ctx.Warnings) != 0 {
		t.Fatalf("claude Sync 不应产生警告，实际 %q", ctx.Warnings)
	}
	if got := count(t, ctx, "events", ""); got != 0 {
		t.Fatalf("不应入库 Claude 项目日志，实际 %d 行", got)
	}
}

func TestClaudeBReadingsFromOwnFile(t *testing.T) {
	ctx := newTestContext(t)
	line := `{"ts": 1790000100, "window": "seven_day", "used_percentage": 22.0, "resets_at": 1790442000}` + "\n"
	writeFile(t, ctx.Args.rateLimitLog("claude"), line)
	writeFile(t, ctx.Args.rateLimitLog("claude-b"), strings.Replace(line, "22.0", "44.0", 1))
	for _, name := range []string{"claude", "claude-b"} {
		if err := accountSource(name).CollectReadings(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		where string
		want  int64
	}{
		{"source='claude' AND used_percent=22", 1},
		{"source='claude-b' AND used_percent=44", 1},
	} {
		if got := count(t, ctx, "readings", c.where); got != c.want {
			t.Errorf("readings %s = %d, want %d", c.where, got, c.want)
		}
	}
}

func TestClaudeBDoesNotFetchPrices(t *testing.T) {
	ctx := newTestContext(t)
	orig := fetchText
	fetchText = func(url string) (string, error) {
		t.Errorf("claude-b 不应抓取价格页: %s", url)
		return "", errors.New("claude-b 不应抓取价格页")
	}
	t.Cleanup(func() { fetchText = orig })
	ctx.Args = &Args{Offline: false, RefreshPrices: false, MaxPriceAge: 7.0}
	before := count(t, ctx, "price_checks", "")
	refreshed, err := ctx.ensurePrices(accountSource("claude-b"), false)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed {
		t.Error("ensurePrices 返回 true, want false")
	}
	if got := count(t, ctx, "price_checks", ""); got != before {
		t.Errorf("price_checks = %d, want %d", got, before)
	}
	state, err := priceState(ctx.DB, accountSource("claude-b"))
	if err != nil {
		t.Fatal(err)
	}
	if state.LastAlignedAt == nil {
		t.Error("LastAlignedAt 为空")
	}
}

func TestMainUsesSharedPriceTableForClaudeB(t *testing.T) {
	ctx := newTestContext(t)
	db := ctx.DB
	for _, q := range []string{
		"UPDATE price_checks SET checked_at = checked_at - 7200",
		"INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, " +
			"cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, limit_id) " +
			"VALUES ('claude-b', 'claude', 'claude-b', 'u', 1000, 'f', 'mystery-1', 'standard', 1, 0, 0, 0, 1, 0, 'seven_day')",
		"PRAGMA user_version=2",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var fetched []string
	orig := fetchText
	fetchText = func(url string) (string, error) { fetched = append(fetched, url); return "", nil }
	t.Cleanup(func() { fetchText = orig })
	t.Setenv("AGENT_USAGE_DATA_DIR", ctx.Args.DataDir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"prices", "--source", "claude-b", "--no-sync"}, &stdout, &stderr); code != 0 {
		t.Fatalf("退出码 %d, stderr: %s", code, stderr.String())
	}
	var out struct {
		Sources map[string]struct {
			Prices struct {
				LastAlignedAt *string `json:"last_aligned_at"`
			} `json:"prices"`
			PricesTable []any `json:"prices_table"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("输出不是 JSON: %v\n%s", err, stdout.String())
	}
	block := out.Sources["claude-b"]
	if len(fetched) != 0 {
		t.Errorf("抓取了价格页: %v", fetched)
	}
	if block.Prices.LastAlignedAt == nil {
		t.Error("last_aligned_at 为空")
	}
	if len(block.PricesTable) == 0 {
		t.Errorf("prices_table 为空: %s", strings.TrimSpace(stdout.String()))
	}
}

func TestReportListsDiscoveredAccounts(t *testing.T) {
	ctx := newTestContext(t)
	writeFile(t, ctx.Args.rateLimitLog("claude-b"), "")
	writeFile(t, ctx.Args.rateLimitLog("not-a-name!"), "")
	writeFile(t, ctx.Args.rateLimitLogFor("agy", "work"), "")
	syncAddEvent(t, ctx, "claude-c", "m_c", 7200)
	syncAddEvent(t, ctx, targetSource, "m_target", 7200)
	mustAddEvent(t, ctx, accountSource("codex:codex-a"), testEvent("m_codex", now()-7200, "f", "gpt-5.4", "codex", 10))
	resetSources()
	if err := discoverAccounts(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := sourceNames(), []string{"agy:work", "claude-b", "claude-c", "codex:codex-a"}; !slices.Equal(got, want) {
		t.Errorf("发现的账号 = %v, want %v", got, want)
	}
}
