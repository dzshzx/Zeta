package reading

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func readRawLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestNextStructuredReadingKeepsOnlyChanges(t *testing.T) {
	const resets = 1_790_442_000
	step1 := 1.0
	last := Line{
		TS:            1,
		Tool:          "claude",
		Account:       "claude",
		Window:        "seven_day",
		LimitID:       "seven_day",
		WindowMinutes: WeeklyMinutes,
		Used:          50,
		ResetsAt:      resets,
		Step:          &step1,
	}
	drop := 50.0
	dropEdge := 10.2
	for _, c := range []struct {
		name    string
		e       Entry
		last    Line
		ok      bool
		used    float64
		resets  int64
		step    float64
		dropped *float64
	}{
		{"头一份连续精度", Entry{Tool: "agy", Account: "agy", LimitID: "gemini", WindowMinutes: WeeklyMinutes, Used: 10, ResetsAt: resets, Step: 0}, Line{}, true, 10, resets, 0, nil},
		{"同一窗口升高", Entry{Tool: "claude", Account: "claude", LimitID: "seven_day", WindowMinutes: WeeklyMinutes, Used: 51, ResetsAt: resets + 1, Step: 1}, last, true, 51, resets, 1, nil},
		{"同一窗口没变", Entry{Tool: "claude", Account: "claude", LimitID: "seven_day", WindowMinutes: WeeklyMinutes, Used: 50, ResetsAt: resets, Step: 1}, last, false, 0, 0, 0, nil},
		{"乱序到达小幅回落", Entry{Tool: "claude", Account: "claude", LimitID: "seven_day", WindowMinutes: WeeklyMinutes, Used: 48, ResetsAt: resets, Step: 1}, last, false, 0, 0, 0, nil},
		{"中途清零", Entry{Tool: "claude", Account: "claude", LimitID: "seven_day", WindowMinutes: WeeklyMinutes, Used: 2, ResetsAt: resets, Step: 1}, last, true, 2, resets, 1, &drop},
		{"新窗口", Entry{Tool: "claude", Account: "claude", LimitID: "seven_day", WindowMinutes: WeeklyMinutes, Used: 1, ResetsAt: resets + 7*86400, Step: 0.1}, last, true, 1, resets + 7*86400, 0.1, nil},
		{"旧窗口迟到", Entry{Tool: "claude", Account: "claude", LimitID: "seven_day", WindowMinutes: WeeklyMinutes, Used: 99, ResetsAt: resets - 7*86400, Step: 1}, last, false, 0, 0, 0, nil},
		{"浮点边界恰好回落3个点", Entry{Tool: "claude", Account: "claude", LimitID: "seven_day", WindowMinutes: WeeklyMinutes, Used: 7.2, ResetsAt: resets, Step: 0.1}, Line{Used: 10.2, ResetsAt: resets}, true, 7.2, resets, 0.1, &dropEdge},
		{"无效重置时刻不记", Entry{Tool: "agy", Account: "agy", LimitID: "gemini", WindowMinutes: WeeklyMinutes, Used: 0, ResetsAt: 0, Step: 0}, Line{}, false, 0, 0, 0, nil},
	} {
		got, ok := Next(c.e, 100, c.last)
		if ok != c.ok {
			t.Errorf("%s: ok = %v，期望 %v", c.name, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if got.Used != c.used || got.ResetsAt != c.resets || got.TS != 100 || got.Step == nil || *got.Step != c.step ||
			(got.DroppedFrom == nil) != (c.dropped == nil) || (c.dropped != nil && *got.DroppedFrom != *c.dropped) {
			t.Errorf("%s: = %+v", c.name, got)
		}
	}
}

func TestLogPathAndParseLogFileNameNoCollision(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		tool, acct, wantBase string
	}{
		{"claude", "claude", "rate-limits.jsonl"},
		{"claude", "work", "rate-limits.work.jsonl"},
		// 允许 Claude 账号命名为 codex / agy，绝不与 Codex / Agy 的 rate-limits.<tool>.<acct>.jsonl 冲突
		{"claude", "codex", "rate-limits.codex.jsonl"},
		{"claude", "agy", "rate-limits.agy.jsonl"},
		{"codex", "codex", "rate-limits.codex.codex.jsonl"},
		{"codex", "codex-b", "rate-limits.codex.codex-b.jsonl"},
		{"agy", "agy", "rate-limits.agy.agy.jsonl"},
	}
	for _, tc := range cases {
		p := LogPathFor(dir, tc.tool, tc.acct)
		if filepath.Base(p) != tc.wantBase {
			t.Fatalf("LogPathFor(%s, %s) = %s, want %s", tc.tool, tc.acct, filepath.Base(p), tc.wantBase)
		}
		gotTool, gotAcct, ok := ParseLogFileName(tc.wantBase)
		if !ok || gotTool != tc.tool || gotAcct != tc.acct {
			t.Fatalf("ParseLogFileName(%s) = (%q, %q, %v), want (%q, %q, true)", tc.wantBase, gotTool, gotAcct, ok, tc.tool, tc.acct)
		}
		if err := os.WriteFile(p, []byte("\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 无关文件与 .state 文件应被 ListLogs 忽略
	for _, ignore := range []string{"rate-limits.state", "rate-limits.codex.codex.codex.300m.state", "rate-limits.lock", "other.jsonl"} {
		if err := os.WriteFile(filepath.Join(dir, ignore), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	logs, err := ListLogs(dir)
	if err != nil || len(logs) != len(cases) {
		t.Fatalf("ListLogs = %+v (%v), want %d", logs, err, len(cases))
	}
}

func TestIndependentStatePerToolAccountLimitAndWindow(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1_795_000_000, 0)
	entries := []Entry{
		{Tool: "codex", Account: "codex", AccountID: "id-c1", LimitID: "codex", WindowMinutes: FiveHourMinutes, Used: 15, ResetsAt: 1_795_010_000, Step: 1},
		{Tool: "codex", Account: "codex", AccountID: "id-c1", LimitID: "codex", WindowMinutes: WeeklyMinutes, Used: 30, ResetsAt: 1_795_500_000, Step: 1},
		{Tool: "codex", Account: "codex", AccountID: "id-c1", LimitID: "codex_bengalfox", WindowMinutes: FiveHourMinutes, Used: 50, ResetsAt: 1_795_010_000, Step: 1},
		{Tool: "codex", Account: "codex", AccountID: "id-c1", LimitID: "codex_bengalfox", WindowMinutes: WeeklyMinutes, Used: 80, ResetsAt: 1_795_500_000, Step: 1},
	}
	for _, e := range entries {
		rec, err := Append(dir, e, now)
		if err != nil || !rec {
			t.Fatalf("首次 Append(%s/%dm) = (%v, %v)", e.LimitID, e.WindowMinutes, rec, err)
		}
		// 重复相同读数应被对应 4 元组 .state 去重
		rec2, err := Append(dir, e, now.Add(time.Second))
		if err != nil || rec2 {
			t.Fatalf("重复 Append(%s/%dm) = (%v, %v), want false", e.LimitID, e.WindowMinutes, rec2, err)
		}
	}

	// 同账号各窗口的 .state 路径互不相同且均已写入文件
	seenStates := map[string]bool{}
	for _, e := range entries {
		sp := StatePath(dir, e.Tool, e.Account, e.LimitID, e.WindowMinutes)
		if seenStates[sp] {
			t.Fatalf("重复的 state 路径：%s", sp)
		}
		seenStates[sp] = true
		if _, err := os.Stat(sp); err != nil {
			t.Fatalf("缺少独立 state 文件 %s: %v", sp, err)
		}
	}

	got, bad, err := ReadLog(LogPathFor(dir, "codex", "codex"))
	if err != nil || bad != 0 || len(got) != 4 {
		t.Fatalf("ReadLog = %d 条 (bad=%d err=%v)", len(got), bad, err)
	}
	var keys []string
	for _, l := range got {
		keys = append(keys, l.EffectiveLimitID())
	}
	if !slices.Equal(keys, []string{"codex", "codex", "codex_bengalfox", "codex_bengalfox"}) {
		t.Fatalf("limit_ids = %v", keys)
	}
}

func TestReadLogBackwardsCompatibilityAndExplicitZeroStep(t *testing.T) {
	dir := t.TempDir()
	path := LogPath(dir, "claude")
	raw := strings.Join([]string{
		`{"ts":1795000000,"window":"seven_day","used_percentage":40,"resets_at":1795500000}`,
		`{"ts":1795000010,"window":"seven_day","used_percentage":40.3,"resets_at":1795500000}`,
		`{"ts":1795000020,"tool":"agy","account":"agy","account_id":"aid-1","window":"gemini","limit_id":"gemini","window_minutes":10080,"used_percentage":40,"resets_at":1795500000,"step":0}`,
		`{"ts":1795000030,"tool":"claude","account":"claude","limit_id":"seven_day","window_minutes":10080,"used_percentage":40,"resets_at":1795500000,"step":0.1}`,
		`not json`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	lines, bad, err := ReadLog(path)
	if err != nil || bad != 1 || len(lines) != 4 {
		t.Fatalf("ReadLog = %d 条 (bad=%d err=%v)", len(lines), bad, err)
	}
	// 历史缺省行：默认 claude / seven_day / 10080m / 整数步长 1
	if lines[0].EffectiveTool() != "claude" || lines[0].EffectiveLimitID() != "seven_day" ||
		lines[0].EffectiveWindowMinutes() != WeeklyMinutes || lines[0].EffectiveStep() != 1 {
		t.Fatalf("历史整数行兼容失败：%+v", lines[0])
	}
	// 历史缺省小数行：EffectiveStep 为 0
	if lines[1].EffectiveStep() != 0 {
		t.Fatalf("历史小数行 step = %v, want 0", lines[1].EffectiveStep())
	}
	// 显式 step=0 且值恰为整数 40：保持 0，不误判为 1
	if lines[2].EffectiveTool() != "agy" || lines[2].EffectiveLimitID() != "gemini" || lines[2].EffectiveStep() != 0 {
		t.Fatalf("显式 step=0 行解析失败：%+v", lines[2])
	}
	// 显式 step=0.1 且值恰为整数 40：保持 0.1
	if lines[3].EffectiveStep() != 0.1 {
		t.Fatalf("显式 step=0.1 行解析失败：%+v", lines[3])
	}
}

func TestLegacyStateFallbackForClaudeSevenDay(t *testing.T) {
	dir := t.TempDir()
	// 升级前保存的旧 rate-limits.state
	legacy := `{"ts":1795000000,"window":"seven_day","used_percentage":50,"resets_at":1795500000}`
	if err := os.WriteFile(filepath.Join(dir, "rate-limits.state"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	// 相同 50% 读数应命中旧 state 去重，不重复追加
	rec, err := Append(dir, Entry{
		Tool: "claude", Account: "claude", LimitID: "seven_day",
		WindowMinutes: WeeklyMinutes, Used: 50, ResetsAt: 1795500000, Step: 1,
	}, time.Unix(1795000010, 0))
	if err != nil || rec {
		t.Fatalf("同值读数应命中旧 state 去重：rec=%v err=%v", rec, err)
	}
	// 升高至 51% 后追加并写入新 4 元组 state
	rec, err = Append(dir, Entry{
		Tool: "claude", Account: "claude", LimitID: "seven_day",
		WindowMinutes: WeeklyMinutes, Used: 51, ResetsAt: 1795500000, Step: 1,
	}, time.Unix(1795000020, 0))
	if err != nil || !rec {
		t.Fatalf("升高读数应写入：rec=%v err=%v", rec, err)
	}
}

func TestConcurrentRecordsStayOrdered(t *testing.T) {
	dir := t.TempDir()
	const n = 20
	var wg sync.WaitGroup
	for i := 1; i <= n; i++ {
		wg.Add(1)
		go func(v int) {
			defer wg.Done()
			e := Entry{
				Tool: "claude", Account: "claude", LimitID: Window,
				WindowMinutes: WeeklyMinutes, Used: float64(v), ResetsAt: 1_790_442_000, Step: 1,
			}
			if _, err := Append(dir, e, time.Unix(1790000000, 0)); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	lines := readRawLines(t, LogPath(dir, "claude"))
	prev := 0.0
	for i, l := range lines {
		var r Line
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("行 %q 读不出：%v", l, err)
		}
		switch {
		case r.DroppedFrom == nil && r.Used > prev:
		case r.DroppedFrom != nil && *r.DroppedFrom == prev && r.Used <= prev-DropMin:
		default:
			t.Fatalf("第 %d 行对不上上一行 %v：%q", i+1, prev, lines)
		}
		prev = r.Used
	}
	state, err := os.ReadFile(StatePath(dir, "claude", "claude", Window, WeeklyMinutes))
	if err != nil || string(state) != lines[len(lines)-1] {
		t.Errorf(".state = %q，期望最后一行 %q", state, lines[len(lines)-1])
	}
}
