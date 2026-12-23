package usagestats

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func run(argv []string, stdout, stderr io.Writer) int {
	return Run(argv, "", os.Stdin, stdout, stderr)
}

func cliRun(t *testing.T, ctx *Context, argv ...string) map[string]any {
	t.Helper()
	if err := ctx.DB.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
		t.Fatal(err)
	}
	full := append(append([]string{}, argv...), cliPathArgs(ctx)...)
	var out, errBuf bytes.Buffer
	if code := run(full, &out, &errBuf); code != 0 {
		t.Fatalf("run 返回 %d，stderr: %s", code, errBuf.String())
	}
	var parsed map[string]any
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("输出不是 JSON: %v\n%s", err, out.String())
	}
	return parsed
}

func cliPathArgs(ctx *Context) []string {
	a := ctx.Args
	return []string{
		"--data-dir", a.DataDir,
		"--codex-home", a.CodexHome, "--agy-home", a.AgyHome,
		"--config", a.ConfigPath,
	}
}

func cliWriteSession(t *testing.T, ctx *Context, model string) {
	t.Helper()
	ev := &Event{
		Tool:             "agy",
		Ukey:             "agy:m1",
		Ts:               mustParseTs(t, "2026-09-02T00:00:00Z"),
		File:             "proj/transcript.jsonl",
		Model:            strp(model),
		Tier:             "standard",
		FreshInputTokens: 2,
		OutputTokens:     10,
		LimitID:          strp("claude_gpt"),
		Agent:            strp(mainAgent),
	}
	if _, err := ctx.AddEvent(accountSource("agy:agy-a"), ev); err != nil {
		t.Fatal(err)
	}
}

func cliSources(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	s, ok := out["sources"].(map[string]any)
	if !ok {
		t.Fatalf("sources 不是对象: %#v", out["sources"])
	}
	return s
}

func cliWarnings(t *testing.T, out map[string]any) []string {
	t.Helper()
	raw, ok := out["warnings"].([]any)
	if !ok {
		t.Fatalf("warnings 不是数组: %#v", out["warnings"])
	}
	ws := make([]string, 0, len(raw))
	for _, w := range raw {
		ws = append(ws, w.(string))
	}
	return ws
}

func TestStatusSyncsAndWarnsWithoutActiveCycle(t *testing.T) {
	ctx := newTestContext(t)
	cliWriteSession(t, ctx, "claude-opus-5")
	out := cliRun(t, ctx, "status", "--offline", "--source", "agy:agy-a")
	srcs := cliSources(t, out)
	if len(srcs) != 1 {
		t.Fatalf("sources 应只有 agy:agy-a: %v", srcs)
	}
	block, ok := srcs["agy:agy-a"].(map[string]any)
	if !ok {
		t.Fatalf("缺少 agy:agy-a 块: %v", srcs)
	}
	if block["currency"] != agyPrimary.Currency() {
		t.Errorf("currency = %v，期望 %v", block["currency"], agyPrimary.Currency())
	}
	if _, ok := block["sync"]; !ok {
		t.Error("缺少 sync")
	}
	if cycles, ok := block["cycles"].([]any); !ok || len(cycles) != 0 {
		t.Errorf("cycles 应为空数组: %#v", block["cycles"])
	}
	if _, ok := block["quota_reference"]; !ok {
		t.Error("缺少 quota_reference")
	}
	prices := block["prices"].(map[string]any)
	if prices["refreshed_now"] != false {
		t.Errorf("refreshed_now = %v，期望 false", prices["refreshed_now"])
	}
	want := "agy:agy-a: 当前没有进行中的周期（本周期内尚无读数）"
	if ws := cliWarnings(t, out); !slices.Contains(ws, want) {
		t.Errorf("warnings %q 缺少 %q", ws, want)
	}
}

func TestHistoryListsUnpricedModels(t *testing.T) {
	ctx := newTestContext(t)
	cliWriteSession(t, ctx, "mystery-9")
	out := cliRun(t, ctx, "history", "--offline", "--source", "agy:agy-a")
	block := cliSources(t, out)["agy:agy-a"].(map[string]any)
	if cycles, ok := block["cycles"].([]any); !ok || len(cycles) != 1 {
		t.Errorf("cycles 应有 1 个: %#v", block["cycles"])
	}
	want := []string{"agy:agy-a: 以下模型在价格表中找不到，其请求未计入金额: mystery-9"}
	if ws := cliWarnings(t, out); !slices.Equal(ws, want) {
		t.Errorf("warnings = %q，期望 %q", ws, want)
	}
}

func TestDailyAndPricesBlocks(t *testing.T) {
	cases := []struct {
		command string
		key     string
	}{
		{"daily", "daily"},
		{"prices", "prices_table"},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			ctx := newTestContext(t)
			cliWriteSession(t, ctx, "claude-opus-5")
			out := cliRun(t, ctx, tc.command, "--offline", "--no-sync")
			srcs := cliSources(t, out)
			var got []string
			for name := range srcs {
				got = append(got, name)
			}
			slices.Sort(got)
			if !slices.Equal(got, sourceNames()) {
				t.Fatalf("sources = %v，期望 %v", got, sourceNames())
			}
			for name, raw := range srcs {
				block := raw.(map[string]any)
				if _, ok := block[tc.key]; !ok {
					t.Errorf("%s 缺少 %s", name, tc.key)
				}
				for _, absent := range []string{"cycles", "sync"} {
					if _, ok := block[absent]; ok {
						t.Errorf("%s 不应有 %s", name, absent)
					}
				}
			}
		})
	}
}

func TestV2SchemaUpgradesInPlaceWithoutDeletingDB(t *testing.T) {
	ctx := newTestContext(t)
	cliWriteSession(t, ctx, "claude-opus-5")
	if err := ctx.DB.setUserVersion(2); err != nil {
		t.Fatal(err)
	}
	dir := ctx.Args.DataDir
	cliRun(t, ctx, "history", "--offline", "--source", "agy:agy-a")
	db, err := openSQLite(filepath.Join(dir, "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if v, err := db.userVersion(); err != nil || v != schemaVersion {
		t.Errorf("user_version = %d (err=%v)，期望 %d", v, err, schemaVersion)
	}
	toolVal, err := db.Scalar("SELECT tool FROM events WHERE ukey='agy:m1'")
	if err != nil || jsonText(toolVal) != "agy" {
		t.Errorf("v2 升级至 v3 后 tool 应保持 agy，实际 %v (err=%v)", toolVal, err)
	}
}

func TestPricesCommandOutputsBuiltInPricing(t *testing.T) {
	ctx := newTestContext(t)
	// 空库时 prices 仍默认回退输出 codex:codex-a 与 agy:agy-a 两份内建价目表
	out := cliRun(t, ctx, "prices", "--offline", "--no-sync")
	srcs := cliSources(t, out)
	for _, name := range []string{"agy:agy-a", "codex:codex-a"} {
		block, ok := srcs[name].(map[string]any)
		if !ok {
			t.Fatalf("缺少来源 %s: %v", name, srcs)
		}
		state, ok := block["prices"].(map[string]any)
		if !ok || state["url"] != "builtin" || state["models"].(float64) <= 0 || state["refreshed_now"] != false {
			t.Fatalf("%s prices 状态不对: %#v", name, block["prices"])
		}
		table, ok := block["prices_table"].([]any)
		if !ok || len(table) == 0 {
			t.Fatalf("%s prices_table 不应为空: %#v", name, block["prices_table"])
		}
	}

	findEntry := func(srcName, model, tier string) map[string]any {
		t.Helper()
		table := srcs[srcName].(map[string]any)["prices_table"].([]any)
		for _, raw := range table {
			e := raw.(map[string]any)
			if e["model"] == model && e["tier"] == tier {
				return e
			}
		}
		t.Fatalf("%s 缺少 (%s, %s) 价目表条目", srcName, model, tier)
		return nil
	}

	// agy：包含 Gemini（Carbon 2026-12-01 起按 3x = 12/0.6/60）与 claude_gpt 池模型（含 Haiku 5.5 100K 长上下文）
	carbon := findEntry("agy:agy-a", "gemini-4-carbon", "standard")
	if carbon["input"] != 12.0 || carbon["cached_input"] != 0.6 || carbon["output"] != 60.0 || carbon["valid_from"] != "2026-12-01T00:00:00Z" {
		t.Errorf("agy gemini-4-carbon = %#v", carbon)
	}
	haiku := findEntry("agy:agy-a", "claude-haiku-5-5", "standard")
	if haiku["long_threshold"] != 100000.0 || haiku["long_input"] != 0.5 || haiku["long_output"] != 2.5 {
		t.Errorf("agy claude-haiku-5-5 长上下文 = %#v", haiku)
	}

	// codex：订阅等值单价（gpt-6.3-astra 0.55x standard/fast、gpt-6.2-astra 1.5x ultrafast、免写缓存费与长上下文加价）
	astra63Std := findEntry("codex:codex-a", "gpt-6.3-astra", "standard")
	if astra63Std["input"] != 4.4 || astra63Std["cached_input"] != 0.22 || astra63Std["output"] != 22.0 ||
		astra63Std["cache_write"] != nil || astra63Std["long_threshold"] != nil {
		t.Errorf("codex gpt-6.3-astra standard = %#v", astra63Std)
	}
	astra63Fast := findEntry("codex:codex-a", "gpt-6.3-astra", "fast")
	if astra63Fast["input"] != 8.8 || astra63Fast["cached_input"] != 0.44 || astra63Fast["output"] != 44.0 {
		t.Errorf("codex gpt-6.3-astra fast = %#v", astra63Fast)
	}
	astra62Ultra := findEntry("codex:codex-a", "gpt-6.2-astra", "ultrafast")
	if astra62Ultra["input"] != 72.0 || astra62Ultra["cached_input"] != 3.6 || astra62Ultra["output"] != 360.0 {
		t.Errorf("codex gpt-6.2-astra ultrafast = %#v", astra62Ultra)
	}

	// --text 应打印真实价目行，且 ultrafast 与「入」之间保留空格
	var stdout, stderr bytes.Buffer
	if code := run([]string{"prices", "--offline", "--no-sync", "--text", "--data-dir", ctx.Args.DataDir,
		"--codex-home", ctx.Args.CodexHome, "--agy-home", ctx.Args.AgyHome, "--config", ctx.Args.ConfigPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("prices --text 返回 %d: %s", code, stderr.String())
	}
	text := stdout.String()
	for _, want := range []string{"gemini-4-carbon", "claude-haiku-5-5", "输入超过 100000 tokens", "gpt-6.3-astra", "ultrafast 入 "} {
		if !strings.Contains(text, want) {
			t.Errorf("prices --text 缺少 %q:\n%s", want, text)
		}
	}
}

func TestParseArgsRejectsBadArguments(t *testing.T) {
	for _, c := range []struct {
		argv []string
		msg  string
	}{
		{[]string{"status", "daily"}, "unrecognized arguments: daily"},
		{[]string{"bogus"}, "argument command: invalid choice: 'bogus' (choose from 'status', 'history', 'daily', 'prices', 'segments', 'sync', 'export', 'import', 'peer', 'record', 'migrate-slots', 'version')"},
		{[]string{"status", "--account", "agy:agy-a"}, `参数 --account 只用于 record，且须为账号名："agy:agy-a"`},
		{[]string{"record", "--account", "@target"}, `参数 --account 只用于 record，且须为账号名："@target"`},
		{[]string{"record", "--account", "claude"}, `参数 --account 只用于 record，且须为账号名："claude"`},
		{[]string{"--source", "claude"}, `参数 --source 不是账号名："claude"`},
		{[]string{"--source", "Nope"}, `参数 --source 不是账号名："Nope"`},
		{[]string{"--source", "@target"}, `参数 --source 不是账号名："@target"`},
		{[]string{"status", "--after", "x"}, "unrecognized arguments: --after"},
		{[]string{"export", "--text"}, "export、import、peer 不接受 --text 与 --source"},
		{[]string{"--days", "x"}, "argument --days: invalid int value: 'x'"},
		{[]string{"--refresh-prices"}, "unrecognized arguments: --refresh-prices"},
		{[]string{"--max-price-age", "7"}, "unrecognized arguments: --max-price-age"},
		{[]string{"--pricing-url", "https://example.com"}, "unrecognized arguments: --pricing-url"},
		{[]string{"status", "--since", "2026-09-01"}, "--since、--until、--split 只用于 segments"},
		{[]string{"segments", "--since", "2026-09-03", "--until", "2026-09-01"}, "--since 须早于 --until"},
	} {
		var stdout, stderr bytes.Buffer
		args, code := parseArgs(c.argv, &stdout, &stderr)
		if args != nil || code != 2 {
			t.Errorf("%v: args = %+v、退出码 %d，期望 nil 与 2", c.argv, args, code)
		}
		if want := usageLine + "zeta-helper usage: error: " + c.msg + "\n"; stderr.String() != want {
			t.Errorf("%v: stderr = %q，期望 %q", c.argv, stderr.String(), want)
		}
	}
}

func TestParseArgsReadsValues(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args, code := parseArgs([]string{"daily", "--days", "3", "--source", "codex:codex-b"}, &stdout, &stderr)
	if code != 0 || args == nil {
		t.Fatalf("退出码 %d，stderr: %s", code, stderr.String())
	}
	if args.Command != "daily" || args.Days != 3 || !slices.Equal(args.Sources, []string{"codex:codex-b"}) {
		t.Errorf("args = %+v，期望 daily、3 天、[codex:codex-b]", args)
	}
}

func TestDailyModelsOrderedByCostDescending(t *testing.T) {
	ctx := newTestContext(t)
	ts := float64(time.Now().Unix())
	for i, row := range []struct {
		model string
		cost  any
	}{{"cheap", 0.5}, {"unpriced", nil}, {"dear", 7.25}, {"mid", 2.0}} {
		if _, err := ctx.DB.Exec("INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, "+
			"cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, cost) "+
			"VALUES ('agy:agy', 'agy', 'agy', ?, ?, 'f', ?, 'standard', 1, 0, 0, 0, 1, 0, ?)", "u"+strconv.Itoa(i), ts, row.model, row.cost); err != nil {
			t.Fatal(err)
		}
	}
	days, err := dailyReport(ctx.DB, agyPrimary, 1)
	if err != nil || len(days) != 1 {
		t.Fatalf("days = %v, err = %v", days, err)
	}
	b, err := json.Marshal(days[0].Models)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"dear":7.25,"mid":2,"cheap":0.5,"unpriced":0}`; string(b) != want {
		t.Errorf("models = %s，期望 %s", b, want)
	}
}

func TestSourcesListedByName(t *testing.T) {
	ctx := newTestContext(t)
	if err := ctx.DB.Close(); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	a := ctx.Args
	if code := run([]string{"prices", "--offline", "--no-sync", "--text", "--source", "codex:codex-a", "--source", "agy:agy-a",
		"--data-dir", a.DataDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("退出码 %d：%s", code, stderr.String())
	}
	text := stdout.String()
	if i, j := strings.Index(text, "━━ agy:agy-a (USD)"), strings.Index(text, "━━ codex:codex-a (USD)"); i < 0 || j < 0 || i > j {
		t.Errorf("--text 的来源顺序不对:\n%s", text)
	}
}

func TestVersionPrintsTheInjectedVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"version"}, "v1.2.3", nil, &stdout, &stderr); code != 0 || stdout.String() != "zeta-helper usage v1.2.3\n" {
		t.Errorf("退出码 %d、stdout %q，期望 0 与 %q", code, stdout.String(), "zeta-helper usage v1.2.3\n")
	}
	stdout.Reset()
	if code := Run([]string{"version"}, "", nil, &stdout, &stderr); code != 0 || stdout.String() != "zeta-helper usage dev\n" {
		t.Errorf("未传版本时：退出码 %d、stdout %q，期望 0 与 %q", code, stdout.String(), "zeta-helper usage dev\n")
	}
}
