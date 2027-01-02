package usagestats

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "agent-usage-test-")
	if err != nil {
		panic(err)
	}
	for k, v := range map[string]string{
		"HOME":                 dir,
		"AGENT_USAGE_CONFIG":   filepath.Join(dir, "config.json"),
		"AGENT_USAGE_DATA_DIR": filepath.Join(dir, "data"),
		"CODEX_HOME":           filepath.Join(dir, "codex"),
		"AGY_HOME":             filepath.Join(dir, "agy"),
	} {
		os.Setenv(k, v)
	}
	remoteRun = func(*Args, string, []string, func(io.WriteCloser, io.Reader) error) error {
		panic("测试里不能经 ssh 连真实主机：先替换 remoteRun")
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func fixtureText(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(fixturePath(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func updateGolden(t *testing.T, name, content string) bool {
	t.Helper()
	if os.Getenv("UPDATE_GOLDEN") != "1" {
		return false
	}
	if err := os.WriteFile(fixturePath(t, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return true
}

func newTestContext(t *testing.T) *Context {
	t.Helper()
	resetSources()
	dir := t.TempDir()
	db, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	args := &Args{
		Command:    "status",
		Days:       14,
		Offline:    true,
		CodexHome:  filepath.Join(dir, "codex"),
		AgyHome:    filepath.Join(dir, "agy"),
		ConfigPath: filepath.Join(dir, "config.json"),
		DataDir:    dir,
	}
	ctx, err := newContext(db, args)
	if err != nil {
		t.Fatal(err)
	}
	ctx.localSynced = true
	return ctx
}

func writeJSONL(t *testing.T, path string, records ...any) string {
	t.Helper()
	var b strings.Builder
	for _, r := range records {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	writeFile(t, path, b.String())
	return path
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type obj = map[string]any

func count(t *testing.T, ctx *Context, table, where string) int64 {
	t.Helper()
	if where == "" {
		where = "1"
	}
	v, err := ctx.DB.Scalar("SELECT COUNT(*) FROM " + table + " WHERE " + where)
	if err != nil {
		t.Fatal(err)
	}
	return toInt(v)
}

func with(base obj, extra obj) obj {
	out := make(obj, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func mustParseTs(t *testing.T, s string) float64 {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, strings.Replace(s, "Z", "+00:00", 1))
	if err != nil {
		parsed, err = time.ParseInLocation("2006-01-02T15:04:05.999999999", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
	}
	return float64(parsed.UnixMicro()) / 1e6
}

func approx(a, b float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	tol := 1e-12
	if r := 1e-6 * absFloat(b); r > tol {
		tol = r
	}
	return diff <= tol
}

func approxAbs(a, b, abs float64) bool {
	return absFloat(a-b) <= abs
}

func absFloat(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func testEvent(ukey string, ts float64, file, model, limitID string, freshInputTokens int64) *Event {
	ev := &Event{Ukey: ukey, Ts: ts, File: file, Model: strp(model), Tier: "standard", FreshInputTokens: freshInputTokens}
	if limitID != "" {
		ev.LimitID = strp(limitID)
	}
	return ev
}

func mustAddEvent(t *testing.T, ctx *Context, src *builtInToolSource, ev *Event) bool {
	t.Helper()
	added, err := ctx.AddEvent(src, ev)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func mustAddReading(t *testing.T, ctx *Context, source, limitID string, window int64, ts, used float64, resets int64) {
	t.Helper()
	tool, acct, ok := parseSourceKey(source)
	if !ok {
		t.Fatalf("非法读数来源：%q", source)
	}
	step := 0.0
	if used == float64(int64(used)) {
		step = 1.0
	}
	if _, err := ctx.AddReadingFull(source, tool, acct, "", limitID, window, ts, used, step, resets, nil); err != nil {
		t.Fatal(err)
	}
}

func mustQuery(t *testing.T, ctx *Context, query string, args ...any) []Row {
	t.Helper()
	rows, err := ctx.DB.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
