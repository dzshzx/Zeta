package usagestats

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/reading"
)

func setupMigrateHome(t *testing.T) (string, *Args) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	t.Setenv("AGENT_USAGE_CONFIG", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("AGY_HOME", "")
	t.Setenv("CLAUDE_SWITCH_STATE_DIR", "")
	args := defaultArgs()
	args.Offline = true
	args.NoSync = true
	return home, args
}

func TestMigrateBareSlotsIdempotentAndStatusConsistent(t *testing.T) {
	home, args := setupMigrateHome(t)
	writeFile(t, args.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"claude":"2026-11-25"}}`)

	// agy 与 codex 本地槽位与 state.json
	agyID := slotstore.AccountKey("a@example.com", "")
	codexID := slotstore.AccountKey("raw-codex-1", "")
	writeFile(t, filepath.Join(home, agy.StateRelDir, "tokens", "agy.token"), `{"id_token_email":"a@example.com"}`)
	writeFile(t, filepath.Join(home, agy.StateRelDir, "state.json"), `{"current":"agy","accounts":{"agy":{"displayName":"Google OAuth"}}}`)
	writeFile(t, filepath.Join(home, codex.StateRelDir, "auths", "codex.json"), `{"tokens":{"account_id":"raw-codex-1"}}`)
	writeFile(t, filepath.Join(home, codex.StateRelDir, "state.json"), `{"current":"codex","accounts":{"codex":{"displayName":"ChatGPT OAuth"}}}`)

	// 历史读数与归属日志
	resets := int64(now()) + 3*86400
	begin := resets - cycWeek
	writeJSONL(t, reading.LogPathFor(args.DataDir, acctlog.ToolAgy, "agy"),
		obj{"ts": begin + 1000, "tool": "agy", "account": "agy", "account_id": agyID, "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 10.0, "resets_at": resets, "step": 0},
		obj{"ts": begin + 5000, "tool": "agy", "account": "agy", "account_id": agyID, "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 50.0, "resets_at": resets, "step": 0},
	)
	writeFile(t, reading.StatePath(args.DataDir, acctlog.ToolAgy, "agy", "gemini", 10080), `{"ts":1}`)
	writeJSONL(t, reading.LogPathFor(args.DataDir, acctlog.ToolCodex, "codex"),
		obj{"ts": begin + 1000, "tool": "codex", "account": "codex", "limit_id": "codex", "window_minutes": 10080, "used_percentage": 20, "resets_at": resets, "step": 1},
		obj{"ts": begin + 5000, "tool": "codex", "account": "codex", "account_id": codexID, "limit_id": "codex", "window_minutes": 10080, "used_percentage": 60, "resets_at": resets, "step": 1},
	)
	writeJSONL(t, reading.LogPath(args.DataDir, "claude"),
		obj{"ts": 1795000000, "tool": "claude", "account": "claude", "limit_id": "seven_day", "window_minutes": 10080, "used_percentage": 40, "resets_at": 1795500000, "step": 1},
	)
	writeJSONL(t, acctlog.SwitchLogPath(args.DataDir),
		obj{"ts": begin + 100, "tool": "codex", "account": "codex", "account_id": codexID, "before": "codex-b", "action": "switch"},
	)
	writeJSONL(t, acctlog.SessionLogPath(args.DataDir),
		obj{"ts": 1795000000, "tool": "claude", "session_id": "s-old", "account": "claude"},
		obj{"ts": begin + 200, "tool": "agy", "session_id": "s-agy", "account": "agy", "account_id": agyID},
	)

	// 写入迁移前数据库（含无 account_id 历史记录 + 带 account_id 记录）
	db, err := openDB(args.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := newContext(db, args)
	if err != nil {
		t.Fatal(err)
	}
	resetSources()
	url, rows, err := cachedFixturePrices(primary)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Tx(func() error { return storePrices(db, primary, url, now(), rows) }); err != nil {
		t.Fatal(err)
	}
	// 写入 agy / codex / claude 事件与读数
	addEv := func(tool, acct, aid, ukey, model, limit string, ts float64) {
		ev := testEvent(ukey, ts, "f.jsonl", model, limit, 1_000_000)
		ev.Tool, ev.Account, ev.AccountID = tool, acct, aid
		mustAddEvent(t, ctx, toolSource(tool, acct), ev)
	}
	addEv(acctlog.ToolAgy, "agy", "", "agy:null-1", "gemini-4-neon-high", "gemini", float64(begin+2000))
	addEv(acctlog.ToolAgy, "agy", agyID, "agy:id-1", "gemini-4-neon-high", "gemini", float64(begin+3000))
	addEv(acctlog.ToolCodex, "codex", "", "codex:null-1", "gpt-5.4", "codex", float64(begin+2000))
	addEv(acctlog.ToolCodex, "codex", codexID, "codex:id-1", "gpt-5.4", "codex", float64(begin+3000))
	addEv(acctlog.ToolClaude, "claude", "", "claude:old-1", "claude-opus-5", "seven_day", 1795000000)
	for _, src := range []Source{toolSource(acctlog.ToolAgy, "agy"), toolSource(acctlog.ToolCodex, "codex"), primary} {
		if err := src.CollectReadings(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// 记录迁移前 agy:agy / codex:codex 的周期金额与总额度估算
	beforeAgy, err := sourceBlock(db, ctx, toolSource(acctlog.ToolAgy, "agy"))
	if err != nil {
		t.Fatal(err)
	}
	beforeCodex, err := sourceBlock(db, ctx, toolSource(acctlog.ToolCodex, "codex"))
	if err != nil {
		t.Fatal(err)
	}

	// 执行迁移 #1
	rep1, err := MigrateBareSlots(db, args, false)
	if err != nil {
		t.Fatalf("MigrateBareSlots #1: %v", err)
	}
	if len(rep1.Warnings) != 0 {
		t.Fatalf("意外警告: %v", rep1.Warnings)
	}

	// 核对裸名计数为 0
	for _, tbl := range []string{"events", "readings"} {
		n, err := db.Scalar("SELECT COUNT(*) FROM " + tbl + " WHERE source IN ('claude','codex:codex','agy:agy')")
		if err != nil || toInt(n) != 0 {
			t.Fatalf("%s 仍残留裸名记录: n=%v err=%v", tbl, n, err)
		}
	}
	// 核对槽位与 state.json 已迁
	if _, err := os.Stat(filepath.Join(home, agy.StateRelDir, "tokens", "agy-a.token")); err != nil {
		t.Fatalf("agy-a.token 缺失: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, codex.StateRelDir, "auths", "codex-a.json")); err != nil {
		t.Fatalf("codex-a.json 缺失: %v", err)
	}
	// 核对 config.json archived 已由 claude -> claude-legacy
	cfg, err := loadConfig(args)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Archived["claude-legacy"] != "2026-11-25" || cfg.Archived["claude"] != "" {
		t.Fatalf("config.json archived 未正确迁移: %+v", cfg.Archived)
	}
	db.Close()

	// 通过 CLI 跑 status --text 与 migrate-slots（验证幂等性与指标一致性）
	var out1, errBuf bytes.Buffer
	if code := Run([]string{"status", "--offline", "--no-sync", "--text"}, "test", nil, &out1, &errBuf); code != 0 {
		t.Fatalf("status 失败 %d: %s", code, errBuf.String())
	}
	text1 := out1.String()
	for _, want := range []string{"━━ agy:agy-a (USD)", "━━ codex:codex-a (USD)"} {
		if !strings.Contains(text1, want) {
			t.Errorf("status --text 缺少 %q:\n%s", want, text1)
		}
	}
	for _, bad := range []string{"━━ agy:agy (USD)", "━━ codex:codex (USD)", "━━ claude (USD)"} {
		if strings.Contains(text1, bad) {
			t.Errorf("status --text 不应包含裸名 %q:\n%s", bad, text1)
		}
	}

	// 核对迁移后金额与估算总额度一致
	db2, ctx2, err := openContext(args, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	afterAgy, err := sourceBlock(db2, ctx2, toolSource(acctlog.ToolAgy, "agy-a"))
	if err != nil {
		t.Fatal(err)
	}
	afterCodex, err := sourceBlock(db2, ctx2, toolSource(acctlog.ToolCodex, "codex-a"))
	if err != nil {
		t.Fatal(err)
	}
	if !approx(beforeAgy.Cycles[0].Cost, afterAgy.Cycles[0].Cost) ||
		!approx(beforeAgy.Cycles[0].QuotaEstimate.Estimate, afterAgy.Cycles[0].QuotaEstimate.Estimate) {
		t.Errorf("agy 迁移前后指标不一致: before=(%v,%v) after=(%v,%v)",
			beforeAgy.Cycles[0].Cost, beforeAgy.Cycles[0].QuotaEstimate.Estimate,
			afterAgy.Cycles[0].Cost, afterAgy.Cycles[0].QuotaEstimate.Estimate)
	}
	if !approx(beforeCodex.Cycles[0].Cost, afterCodex.Cycles[0].Cost) ||
		!approx(beforeCodex.Cycles[0].QuotaEstimate.Estimate, afterCodex.Cycles[0].QuotaEstimate.Estimate) {
		t.Errorf("codex 迁移前后指标不一致: before=(%v,%v) after=(%v,%v)",
			beforeCodex.Cycles[0].Cost, beforeCodex.Cycles[0].QuotaEstimate.Estimate,
			afterCodex.Cycles[0].Cost, afterCodex.Cycles[0].QuotaEstimate.Estimate)
	}

	// 再次强制运行迁移（验证幂等）
	rep2, err := MigrateBareSlots(db2, args, true)
	if err != nil {
		t.Fatalf("MigrateBareSlots #2: %v", err)
	}
	for _, r := range rep2.Results {
		if r.Action != "noop" {
			t.Errorf("重复迁移应为 noop，实际 %+v", r)
		}
	}
}

func TestMigrateBareSlotsConflictSkipsDifferentAccountIDAndMergesSame(t *testing.T) {
	// 1) 不同 account_id：安全跳过，两份槽位均保留并报 warning
	home1, args1 := setupMigrateHome(t)
	writeFile(t, filepath.Join(home1, agy.StateRelDir, "tokens", "agy.token"), `{"id_token_email":"old@example.com"}`)
	writeFile(t, filepath.Join(home1, agy.StateRelDir, "tokens", "agy-a.token"), `{"id_token_email":"new@example.com"}`)
	db1, err := openDB(args1.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()
	rep1, err := MigrateBareSlots(db1, args1, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep1.Warnings) == 0 {
		t.Fatalf("不同 account_id 冲突应记录告警: %+v", rep1)
	}
	if _, err := os.Stat(filepath.Join(home1, agy.StateRelDir, "tokens", "agy.token")); err != nil {
		t.Errorf("冲突时不应删除 agy.token: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home1, agy.StateRelDir, "tokens", "agy-a.token")); err != nil {
		t.Errorf("冲突时不应覆盖/删除 agy-a.token: %v", err)
	}

	// 2) 相同 account_id：合并保留 -a 并清理裸名
	home2, args2 := setupMigrateHome(t)
	writeFile(t, filepath.Join(home2, agy.StateRelDir, "tokens", "agy.token"), `{"id_token_email":"same@example.com"}`)
	writeFile(t, filepath.Join(home2, agy.StateRelDir, "tokens", "agy-a.token"), `{"id_token_email":"same@example.com"}`)
	db2, err := openDB(args2.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	rep2, err := MigrateBareSlots(db2, args2, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.Warnings) != 0 {
		t.Fatalf("同 account_id 合并应无告警: %+v", rep2)
	}
	if _, err := os.Stat(filepath.Join(home2, agy.StateRelDir, "tokens", "agy.token")); !os.IsNotExist(err) {
		t.Errorf("同 account_id 合并后应清理 agy.token: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home2, agy.StateRelDir, "tokens", "agy-a.token")); err != nil {
		t.Errorf("同 account_id 合并后应保留 agy-a.token: %v", err)
	}
}

func TestMigrateBareSlotsRebuildReingestAndNewClaudeA(t *testing.T) {
	_, args := setupMigrateHome(t)
	writeFile(t, args.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"claude":"2026-11-25"}}`)

	// 写入旧无登记会话（早于 2026-11-25）、旧已登记会话、旧 rate-limits.jsonl，以及 2026-12-10 的新无登记会话
	projects := filepath.Join(args.ClaudeHome, "projects", "proj")
	writeJSONL(t, filepath.Join(projects, "old-unreg.jsonl"),
		claudeMessage("m_old_unreg", 10, "2026-11-20T00:00:00Z", "claude-opus-5"))
	writeJSONL(t, filepath.Join(projects, "old-reg.jsonl"),
		with(claudeMessage("m_old_reg", 10, "2026-11-22T00:00:00Z", "claude-opus-5"), obj{"sessionId": "s-old-reg"}))
	writeJSONL(t, filepath.Join(projects, "new-a.jsonl"),
		claudeMessage("m_new_a", 10, "2026-12-10T00:00:00Z", "claude-opus-5"))
	writeJSONL(t, acctlog.SessionLogPath(args.DataDir),
		obj{"ts": float64(time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC).Unix()), "session_id": "s-old-reg", "account": "claude"},
	)
	writeJSONL(t, reading.LogPath(args.DataDir, "claude"),
		obj{"ts": float64(time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC).Unix()), "window": "seven_day", "used_percentage": 35, "resets_at": float64(time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC).Unix())},
	)

	// 先迁移，再模拟删库重建
	args.NoSync = false
	db1, _, err := openContext(args, true)
	if err != nil {
		t.Fatal(err)
	}
	db1.Close()

	removeDBFiles(filepath.Join(args.DataDir, "usage.db"))
	db2, ctx2, err := openContext(args, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	// 核对：无裸名复活，旧会话全部归入 claude-legacy，新会话归入 claude-a，零串账
	got := acctSources(t, ctx2)
	want := map[string]string{
		"m_old_unreg": "claude-legacy",
		"m_old_reg":   "claude-legacy",
		"m_new_a":     "claude-a",
	}
	if enc1, _ := json.Marshal(got); string(enc1) == "" {
		t.Fatal("empty")
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("删库重扫后 %s 归属 = %q，期望 %q（全部=%v）", k, got[k], w, got)
		}
	}
	nBare, err := db2.Scalar("SELECT COUNT(*) FROM events WHERE source='claude'")
	if err != nil || toInt(nBare) != 0 {
		t.Errorf("删库重扫后不应复活裸名 claude: n=%v err=%v", nBare, err)
	}
	nLegacyRd, err := db2.Scalar("SELECT COUNT(*) FROM readings WHERE source='claude-legacy'")
	if err != nil || toInt(nLegacyRd) != 1 {
		t.Errorf("删库重扫后旧读数应归入 claude-legacy: n=%v err=%v", nLegacyRd, err)
	}
}

func TestMigrateBareSlotsWindowPeriodSyncWithUnupgradedPeer(t *testing.T) {
	// A 端已迁（agy:agy-a，含历史 NULL + 带 aid），B 端未升级（agy:agy，带同 aid）
	a := newTestContext(t)
	b := newTestContext(t)
	agyID := slotstore.AccountKey("shared@example.com", "")

	// A 端写入已迁 agy-a（1 条 NULL + 1 条带 aid）
	evNull := testEvent("agy:a-null", now()-7200, "f1", "gemini-4-neon-high", "gemini", 100000)
	evNull.Tool, evNull.Account = acctlog.ToolAgy, "agy-a"
	mustAddEvent(t, a, toolSource(acctlog.ToolAgy, "agy-a"), evNull)

	evID := testEvent("agy:a-id", now()-3600, "f2", "gemini-4-neon-high", "gemini", 100000)
	evID.Tool, evID.Account, evID.AccountID = acctlog.ToolAgy, "agy-a", agyID
	mustAddEvent(t, a, toolSource(acctlog.ToolAgy, "agy-a"), evID)

	// B 端模拟未升级，仍使用裸名 agy 且有同 account_id
	evB := testEvent("agy:b-old", now()-1800, "f3", "gemini-4-neon-high", "gemini", 100000)
	evB.Tool, evB.Account, evB.AccountID = acctlog.ToolAgy, "agy", agyID
	mustAddEvent(t, b, toolSource(acctlog.ToolAgy, "agy"), evB)

	// 通过真实 exchange / servePeer 管道双向同步
	r1, w1 := io.Pipe()
	r2, w2 := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := servePeer(b, r1, w2)
		_ = w2.Close()
		done <- err
	}()
	pulled, pushed, err := exchange(a, r2, w1)
	_ = w1.Close()
	peerErr := <-done
	if err != nil || peerErr != nil {
		t.Fatalf("窗口期双向同步出错: exchange=%v peer=%v", err, peerErr)
	}
	if pulled.EventsAdded != 1 || pushed.EventsAdded != 2 {
		t.Fatalf("同步条数不符: pulled=%+v pushed=%+v", pulled, pushed)
	}
	// A 端全部归并到 agy:agy-a，无裸名分裂
	if got := count(t, a, "events", "source='agy:agy-a'"); got != 3 {
		t.Errorf("A 端 agy:agy-a 事件数 = %d，期望 3", got)
	}
	if got := count(t, a, "events", "source='agy:agy'"); got != 0 {
		t.Errorf("A 端不应分裂出 agy:agy，实际 %d", got)
	}
	// B 端全部归并到 agy:agy，无分裂
	if got := count(t, b, "events", "source='agy:agy'"); got != 3 {
		t.Errorf("B 端 agy:agy 事件数 = %d，期望 3", got)
	}
	if got := count(t, b, "events", "source='agy:agy-a'"); got != 0 {
		t.Errorf("B 端不应分裂出 agy:agy-a，实际 %d", got)
	}
}
