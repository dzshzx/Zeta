package usagestats

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

func TestEventStaysWithItsAccount(t *testing.T) {
	ctx := newTestContext(t)
	syncAddEvent(t, ctx, "agy:agy-a", "m", 60)
	more := syncEvent("m", 60)
	more.OutputTokens = 900
	if added, err := ctx.AddEvent(accountSource("agy:agy-b"), more); err != nil || added {
		t.Errorf("另一个账号写同一消息: added=%v err=%v", added, err)
	}
	rows := mustQuery(t, ctx, "SELECT source, output_tokens FROM events")
	if len(rows) != 1 || rows[0].Str("source") != "agy:agy-a" || rows[0].Int("output_tokens") != 10 {
		t.Errorf("库里 = %v", rows)
	}
}

func TestAgyReadingsFromReadingLog(t *testing.T) {
	ctx := newTestContext(t)
	var b strings.Builder
	for _, r := range []obj{
		{"ts": 1790000100, "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 31.0, "resets_at": 1790442000},
		{"ts": 1790000200, "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 32.0, "resets_at": 1790442000},
	} {
		line, _ := json.Marshal(r)
		b.Write(line)
		b.WriteByte('\n')
	}
	b.WriteString("not json\n")
	writeFile(t, ctx.Args.rateLimitLogFor(acctlog.ToolAgy, "agy-a"), b.String())
	src := toolSource(acctlog.ToolAgy, "agy-a")
	for range 2 {
		if err := src.CollectReadings(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(t, ctx, "readings", "source='agy:agy-a' AND limit_id='gemini'"); got != 2 {
		t.Errorf("readings = %d, want 2", got)
	}
}

func TestBadLinesAreSkippedWithLocationAndProgressKept(t *testing.T) {
	ctx := newTestContext(t)
	logPath := ctx.Args.rateLimitLogFor(acctlog.ToolAgy, "agy-a")
	writeFile(t, logPath,
		`{"ts": 1790000100, "used_percentage": 31.0}`+"\n"+
			`not json`+"\n"+
			`{"ts": 1790000200, "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 32.0, "resets_at": 1790442000}`+"\n")
	src := toolSource(acctlog.ToolAgy, "agy-a")
	if err := src.CollectReadings(ctx); err != nil {
		t.Fatal(err)
	}

	if got := count(t, ctx, "readings", "source='agy:agy-a'"); got != 1 {
		t.Errorf("agy readings = %d, want 1", got)
	}
	if len(ctx.Warnings) != 1 || !strings.Contains(ctx.Warnings[0], logPath+" 第 1, 2 行") {
		t.Fatalf("warnings = %q", ctx.Warnings)
	}
	ctx.Warnings = nil
	if err := src.CollectReadings(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ctx.Warnings) != 0 {
		t.Errorf("再次同步仍有警告: %q", ctx.Warnings)
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	offsets := mustQuery(t, ctx, "SELECT name, offset FROM files WHERE source='agy:agy-a' AND name='@rate-limits'")
	if len(offsets) != 1 || offsets[0].Int("offset") != info.Size() {
		t.Errorf("读数日志进度 = %v, want offset %d", offsets, info.Size())
	}
}

func TestEmptyEnvVarFallsBackToDefault(t *testing.T) {
	def := t.TempDir()
	for _, c := range []struct{ value, want string }{
		{"", def},
		{"/x", "/x"},
	} {
		t.Run("CODEX_HOME="+c.value, func(t *testing.T) {
			t.Setenv("CODEX_HOME", c.value)
			if got := envPath("CODEX_HOME", def); got != c.want {
				t.Errorf("envPath = %q, want %q", got, c.want)
			}
		})
	}
}
