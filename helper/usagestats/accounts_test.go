package usagestats

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

func acctSources(t *testing.T, ctx *Context) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range mustQuery(t, ctx, "SELECT ukey, source FROM events ORDER BY ukey") {
		out[r.Str("ukey")] = r.Str("source")
	}
	return out
}

func TestMultiAccountReadingsFromOwnFiles(t *testing.T) {
	ctx := newTestContext(t)
	line := `{"ts": 1790000100, "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 22.0, "resets_at": 1790442000, "step": 0}` + "\n"
	writeFile(t, ctx.Args.rateLimitLogFor(acctlog.ToolAgy, "agy-a"), line)
	writeFile(t, ctx.Args.rateLimitLogFor(acctlog.ToolAgy, "agy-b"), strings.Replace(line, "22.0", "44.0", 1))
	for _, name := range []string{"agy:agy-a", "agy:agy-b"} {
		if err := accountSource(name).CollectReadings(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		where string
		want  int64
	}{
		{"source='agy:agy-a' AND used_percent=22", 1},
		{"source='agy:agy-b' AND used_percent=44", 1},
	} {
		if got := count(t, ctx, "readings", c.where); got != c.want {
			t.Errorf("readings %s = %d, want %d", c.where, got, c.want)
		}
	}
}

func TestUnknownToolRejectedSafely(t *testing.T) {
	if _, ok := specForTool("claude"); ok {
		t.Error("specForTool(claude) 应返回 ok=false")
	}
	if _, ok := specForTool("unknown"); ok {
		t.Error("specForTool(unknown) 应返回 ok=false")
	}
	if s := toolSource("claude", "claude-a"); s != nil {
		t.Errorf("toolSource(claude, claude-a) 应返回 nil，实际 %v", s)
	}
	if s := accountSource("claude-a"); s != nil {
		t.Errorf("accountSource(claude-a) 应返回 nil，实际 %v", s)
	}
	if s := accountSource("@target"); s != nil {
		t.Errorf("accountSource(@target) 应返回 nil，实际 %v", s)
	}
}

func TestReportListsDiscoveredAccounts(t *testing.T) {
	ctx := newTestContext(t)
	writeFile(t, ctx.Args.rateLimitLogFor(acctlog.ToolAgy, "work"), "")
	writeFile(t, ctx.Args.rateLimitLogFor(acctlog.ToolAgy, "not-a-name!"), "")
	writeFile(t, ctx.Args.rateLimitLogFor(acctlog.ToolCodex, "codex-b"), "")
	syncAddEvent(t, ctx, "agy:agy-b", "m_b", 7200)
	syncAddEvent(t, ctx, targetSourceFor(acctlog.ToolAgy), "m_target", 7200)
	mustAddEvent(t, ctx, accountSource("codex:codex-a"), testEvent("m_codex", now()-7200, "f", "gpt-5.4", "codex", 10))
	resetSources()
	if err := discoverAccounts(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := sourceNames(), []string{"agy:agy-b", "agy:work", "codex:codex-a", "codex:codex-b"}; !slices.Equal(got, want) {
		t.Errorf("发现的账号 = %v, want %v", got, want)
	}
}
