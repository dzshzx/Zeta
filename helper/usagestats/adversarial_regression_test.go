package usagestats

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/reading"
)

// TestAdversarial_NoDeadlockSentinelAndOnDemandProbe 验证：
//  1. 干净库打开后不再写入永久死锁哨兵，后续出现的 claude-switch/current、session-accounts.jsonl、
//     account-switches.jsonl（含 target=true 的 before=bare）与裸名 DB 行都能被轻量按需探测并迁移；
//  2. import 窗口期收到无 account_id 裸名行时归一至 <tool>-a（归档历史切点前归 <tool>-legacy），不分裂裸名；
//  3. openContext 在迁移之后构造 CycleIndex，避免缓存残留旧 bareSrc。
func TestAdversarial_NoDeadlockSentinelAndOnDemandProbe(t *testing.T) {
	t.Run("on_demand_probe_after_clean_open", func(t *testing.T) {
		_, args := setupMigrateHome(t)
		// 首次在完全干净的空库上 openContext
		db, _, err := openContext(args, false)
		if err != nil {
			t.Fatalf("clean openContext: %v", err)
		}
		db.Close()

		// 事后出现仅 claude-switch/current=claude 与日志中的裸名（含切往中转 target=true 的 before=claude）
		writeFile(t, filepath.Join(args.SwitchStateDir, "current"), "claude\n")
		writeJSONL(t, acctlog.SessionLogPath(args.DataDir),
			obj{"ts": 1795000001, "tool": "claude", "session_id": "s-bare", "account": "claude"},
		)
		writeJSONL(t, acctlog.SwitchLogPath(args.DataDir),
			obj{"ts": 1795000002, "tool": "claude", "account": "cpa", "before": "claude", "target": true, "action": "switch"},
		)

		db2, _, err := openContext(args, false)
		if err != nil {
			t.Fatalf("second openContext: %v", err)
		}
		db2.Close()

		cur, err := os.ReadFile(filepath.Join(args.SwitchStateDir, "current"))
		if err != nil {
			t.Fatalf("read current: %v", err)
		}
		if got := strings.TrimSpace(string(cur)); got != "claude-a" {
			t.Fatalf("claude-switch/current 未迁移为 claude-a，实际 %q", got)
		}
		sessions, _, err := acctlog.ReadSessions(args.DataDir, acctlog.ToolClaude)
		if err != nil || len(sessions) != 1 || sessions[0].Account != "claude-a" {
			t.Fatalf("session-accounts.jsonl 未迁移: %+v err=%v", sessions, err)
		}
		switches, _, err := acctlog.ReadSwitches(args.DataDir, acctlog.ToolClaude)
		if err != nil || len(switches) != 1 || switches[0].Before != "claude-a" {
			t.Fatalf("account-switches.jsonl 中 target=true 的 before 未迁移: %+v err=%v", switches, err)
		}
	})

	t.Run("import_window_bare_without_account_id", func(t *testing.T) {
		// 构造一个未升级旧对端的导出流：事件带裸名 codex / claude 且无 account_id
		_, srcArgs := setupMigrateHome(t)
		srcDB, err := openDB(srcArgs.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		srcCtx, err := newContext(srcDB, srcArgs)
		if err != nil {
			t.Fatal(err)
		}
		resetSources()
		url, rows, err := cachedFixturePrices(primary)
		if err != nil {
			t.Fatal(err)
		}
		if err := srcDB.Tx(func() error { return storePrices(srcDB, primary, url, now(), rows) }); err != nil {
			t.Fatal(err)
		}
		evCodex := testEvent("codex:bare-win-1", now()-3600, "f.jsonl", "gpt-5.4", "codex", 1_000_000)
		evCodex.Tool, evCodex.Account, evCodex.AccountID = acctlog.ToolCodex, "codex", ""
		mustAddEvent(t, srcCtx, toolSource(acctlog.ToolCodex, "codex"), evCodex)
		evClaudeOld := testEvent("claude:bare-old-1", 1795000000, "f.jsonl", "claude-opus-5", "seven_day", 1_000_000)
		evClaudeOld.Tool, evClaudeOld.Account, evClaudeOld.AccountID = acctlog.ToolClaude, "claude", ""
		mustAddEvent(t, srcCtx, primary, evClaudeOld)

		var exported bytes.Buffer
		if err := writeMessage(srcCtx, newFrameWriter(&exported), map[string]int64{}, true); err != nil {
			t.Fatalf("writeMessage: %v", err)
		}
		srcDB.Close()

		// 目标端已迁移并归档了 claude-legacy（2026-11-25 约 1795536000）
		_, dstArgs := setupMigrateHome(t)
		writeFile(t, dstArgs.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"claude-legacy":"2026-11-25"}}`)
		// 先打开一次模拟已就绪环境
		dstDB0, _, err := openContext(dstArgs, false)
		if err != nil {
			t.Fatal(err)
		}
		dstDB0.Close()

		stats, err := runImport(dstArgs, bytes.NewReader(exported.Bytes()))
		if err != nil {
			t.Fatalf("runImport: %v", err)
		}
		if stats.EventsAdded != 2 {
			t.Fatalf("期望导入 2 条事件，实际 %+v", stats)
		}

		dstDB, err := openDB(dstArgs.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		defer dstDB.Close()
		bareN, err := dstDB.Scalar("SELECT COUNT(*) FROM events WHERE source IN ('claude','codex:codex','agy:agy')")
		if err != nil || toInt(bareN) != 0 {
			t.Fatalf("import 窗口期不应写入裸名来源，实际裸名数=%v err=%v", bareN, err)
		}
		codexAN, err := dstDB.Scalar("SELECT COUNT(*) FROM events WHERE source='codex:codex-a'")
		if err != nil || toInt(codexAN) != 1 {
			t.Fatalf("无 account_id 裸 codex 应落入 codex:codex-a，实际=%v err=%v", codexAN, err)
		}
		claudeLegacyN, err := dstDB.Scalar("SELECT COUNT(*) FROM events WHERE source='claude-legacy'")
		if err != nil || toInt(claudeLegacyN) != 1 {
			t.Fatalf("早于归档日的无 account_id 裸 claude 应落入 claude-legacy，实际=%v err=%v", claudeLegacyN, err)
		}
	})

	t.Run("openContext_cycleIndex_built_after_migration", func(t *testing.T) {
		_, args := setupMigrateHome(t)
		db, err := openDB(args.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		ctx, err := newContext(db, args)
		if err != nil {
			t.Fatal(err)
		}
		resets := int64(now()) + 3*86400
		if _, err := ctx.AddReadingFull("codex:codex", acctlog.ToolCodex, "codex", "", "codex", weekMinutes, now()-100, 30, 1, resets, nil); err != nil {
			t.Fatal(err)
		}
		db.Close()

		db2, ctx2, err := openContext(args, false)
		if err != nil {
			t.Fatalf("openContext: %v", err)
		}
		defer db2.Close()
		if len(ctx2.Cycles.known[[2]string{"codex:codex-a", "codex"}]) == 0 {
			t.Fatalf("openContext 后 CycleIndex 应包含迁移后的 codex:codex-a，但为空")
		}
		if len(ctx2.Cycles.known[[2]string{"codex:codex", "codex"}]) != 0 {
			t.Fatalf("openContext 后 CycleIndex 不应残留旧裸名 codex:codex")
		}
	})
}

// TestAdversarial_ReadingMergeOffsetResetAnd5ColDedup 验证：
// 1. 合并无尾换行的新旧读数日志后不粘连 JSON 行，且 @rate-limits 偏移量归零重扫不漏读数；
// 2. readings 去重严格对齐 5 列唯一键（含 resets_at），不同 resets_at 的读数不被误删。
func TestAdversarial_ReadingMergeOffsetResetAnd5ColDedup(t *testing.T) {
	home, args := setupMigrateHome(t)
	codexID := slotstore.AccountKey("codex-merge-1", "")
	writeFile(t, filepath.Join(home, codex.StateRelDir, "auths", "codex.json"), `{"tokens":{"account_id":"codex-merge-1"}}`)
	writeFile(t, filepath.Join(home, codex.StateRelDir, "auths", "codex-a.json"), `{"tokens":{"account_id":"codex-merge-1"}}`)

	resets1 := int64(now()) + 3*86400
	resets2 := resets1 + 7*86400
	tsCommon := float64(resets1 - 3600)

	// 故意都不带末尾换行，测试合并换行边界；同时 codex-a.jsonl 尚未入库（files 里无 target 行，但 bare 有较大 offset）
	bareLine, _ := json.Marshal(obj{
		"ts": tsCommon, "tool": "codex", "account": "codex", "account_id": codexID,
		"limit_id": "codex", "window_minutes": 10080, "used_percentage": 25, "resets_at": resets1, "step": 1,
	})
	targetLine, _ := json.Marshal(obj{
		"ts": tsCommon + 60, "tool": "codex", "account": "codex-a", "account_id": codexID,
		"limit_id": "codex", "window_minutes": 10080, "used_percentage": 45, "resets_at": resets1, "step": 1,
	})
	bareLog := reading.LogPathFor(args.DataDir, acctlog.ToolCodex, "codex")
	targetLog := reading.LogPathFor(args.DataDir, acctlog.ToolCodex, "codex-a")
	writeFile(t, bareLog, string(bareLine))
	writeFile(t, targetLog, string(targetLine))

	db, err := openDB(args.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := newContext(db, args)
	if err != nil {
		t.Fatal(err)
	}
	// 先把 bareLog 同步入库，使 files 表中 (codex:codex, '@rate-limits') 有非零 offset
	if err := toolSource(acctlog.ToolCodex, "codex").CollectReadings(ctx); err != nil {
		t.Fatal(err)
	}
	// 另外在 DB 里制造同 (limit_id, ts, used_percent) 但不同 resets_at 的两行，验证 5 列唯一键不误删
	if _, err := ctx.AddReadingFull("codex:codex", acctlog.ToolCodex, "codex", codexID, "codex", weekMinutes, tsCommon+120, 50, 1, resets1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.AddReadingFull("codex:codex-a", acctlog.ToolCodex, "codex-a", codexID, "codex", weekMinutes, tsCommon+120, 50, 1, resets2, nil); err != nil {
		t.Fatal(err)
	}

	rep, err := MigrateBareSlots(db, args, true)
	if err != nil {
		t.Fatalf("MigrateBareSlots: %v", err)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("同账号合并意外告警: %v", rep.Warnings)
	}

	// 验证合并后的 targetLog 可完整解析 2 行（无粘连坏行）
	lines, bad, err := reading.ReadLog(targetLog)
	if err != nil || bad != 0 || len(lines) != 2 {
		t.Fatalf("合并后读数日志应有 2 条有效行且 0 坏行，实际 len=%d bad=%d err=%v", len(lines), bad, err)
	}

	// 验证 CollectReadings 重扫后把 targetLine（used=45）也补入库
	if err := toolSource(acctlog.ToolCodex, "codex-a").CollectReadings(ctx); err != nil {
		t.Fatalf("CollectReadings: %v", err)
	}
	n45, err := db.Scalar("SELECT COUNT(*) FROM readings WHERE source='codex:codex-a' AND used_percent=45")
	if err != nil || toInt(n45) != 1 {
		t.Fatalf("归零 @rate-limits 重扫后应入库原 targetLog 的 used=45 读数，实际=%v err=%v", n45, err)
	}
	// 验证 5 列唯一键：同 (limit_id, ts, used_percent=50) 但不同 resets_at 的两行均被保留
	n50, err := db.Scalar("SELECT COUNT(*) FROM readings WHERE source='codex:codex-a' AND used_percent=50")
	if err != nil || toInt(n50) != 2 {
		t.Fatalf("不同 resets_at 的两行读数不应被误删，期望 2，实际=%v err=%v", n50, err)
	}
	db.Close()
}

// TestAdversarial_ExternalDataDirIsolationAndMigration 验证：
// 1. 外置 AGENT_USAGE_DATA_DIR 在 $HOME 之外时，Codex / Agy 裸槽位仍正常迁移；
// 2. 独立 --data-dir（非 AGENT_USAGE_DATA_DIR）测试未覆写 --claude-switch-dir 时，不触碰真实 $HOME 下的 claude-switch。
func TestAdversarial_ExternalDataDirIsolationAndMigration(t *testing.T) {
	t.Run("external_env_data_dir_migrates_codex_and_agy", func(t *testing.T) {
		home := t.TempDir()
		extData := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("AGENT_USAGE_DATA_DIR", extData)
		t.Setenv("AGENT_USAGE_CONFIG", "")
		t.Setenv("CLAUDE_SWITCH_STATE_DIR", "")
		args := defaultArgs()

		writeFile(t, filepath.Join(home, codex.StateRelDir, "auths", "codex.json"), `{"tokens":{"account_id":"ext-codex"}}`)
		writeFile(t, filepath.Join(home, agy.StateRelDir, "tokens", "agy.token"), `{"id_token_email":"ext@example.com"}`)

		db, err := openDB(args.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		rep, err := MigrateBareSlots(db, args, true)
		if err != nil {
			t.Fatalf("MigrateBareSlots: %v", err)
		}
		if len(rep.Warnings) != 0 {
			t.Fatalf("意外告警: %v", rep.Warnings)
		}
		if _, err := os.Stat(filepath.Join(home, codex.StateRelDir, "auths", "codex-a.json")); err != nil {
			t.Fatalf("外置 AGENT_USAGE_DATA_DIR 下 codex.json 漏迁: %v", err)
		}
		if _, err := os.Stat(filepath.Join(home, agy.StateRelDir, "tokens", "agy-a.token")); err != nil {
			t.Fatalf("外置 AGENT_USAGE_DATA_DIR 下 agy.token 漏迁: %v", err)
		}
	})

	t.Run("isolated_flag_data_dir_does_not_touch_home_claude_switch", func(t *testing.T) {
		home := t.TempDir()
		isoData := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("AGENT_USAGE_DATA_DIR", "")
		t.Setenv("CLAUDE_SWITCH_STATE_DIR", "")
		args := defaultArgs()
		args.DataDir = isoData // 模拟独立 --data-dir 参数，未覆写 --claude-switch-dir

		writeFile(t, filepath.Join(home, ".local/state/claude-switch/current"), "claude\n")
		writeFile(t, filepath.Join(home, ".local/state/claude-switch/accounts.json"), `{"claude":"uuid-real"}`)

		db, err := openDB(args.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		if _, err := MigrateBareSlots(db, args, true); err != nil {
			t.Fatalf("MigrateBareSlots: %v", err)
		}
		cur, err := os.ReadFile(filepath.Join(home, ".local/state/claude-switch/current"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(cur)) != "claude" {
			t.Fatalf("独立 --data-dir 测试不应改动真实 HOME 的 claude-switch/current，实际=%q", string(cur))
		}
	})
}

// TestAdversarial_ConflictDetectionReadingAndClaudeJSON 验证：
// 1. 空库下仅读数文件内 account_id 冲突时，拒绝合并并报警告；
// 2. accounts.json 为空，但存档 claude.json 与当前 ~/.claude.json 的 accountUuid 不同时，拒绝迁移并报警告。
func TestAdversarial_ConflictDetectionReadingAndClaudeJSON(t *testing.T) {
	t.Run("reading_file_account_id_conflict_with_empty_db", func(t *testing.T) {
		_, args := setupMigrateHome(t)
		resets := int64(now()) + 3*86400
		writeJSONL(t, reading.LogPathFor(args.DataDir, acctlog.ToolAgy, "agy"),
			obj{"ts": int64(now()) - 100, "tool": "agy", "account": "agy", "account_id": "id-old", "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 10, "resets_at": resets, "step": 0},
		)
		writeJSONL(t, reading.LogPathFor(args.DataDir, acctlog.ToolAgy, "agy-a"),
			obj{"ts": int64(now()) - 50, "tool": "agy", "account": "agy-a", "account_id": "id-new", "limit_id": "gemini", "window_minutes": 10080, "used_percentage": 20, "resets_at": resets, "step": 0},
		)
		db, err := openDB(args.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		rep, err := MigrateBareSlots(db, args, true)
		if err != nil {
			t.Fatalf("MigrateBareSlots: %v", err)
		}
		if len(rep.Warnings) == 0 {
			t.Fatalf("空库但读数文件 account_id 不同时应跳过并告警，实际无告警: %+v", rep)
		}
		if _, err := os.Stat(reading.LogPathFor(args.DataDir, acctlog.ToolAgy, "agy")); err != nil {
			t.Fatalf("冲突时不应删除旧读数文件: %v", err)
		}
	})

	t.Run("claude_slot_and_live_claude_json_uuid_conflict", func(t *testing.T) {
		home, args := setupMigrateHome(t)
		// accounts.json 不存在；claude.json 存档属于 uuid-old，~/.claude.json（current=claude-a）属于 uuid-new
		writeFile(t, filepath.Join(args.SwitchStateDir, "claude.json"),
			`{"credentials":{},"config":{"oauthAccount":{"accountUuid":"uuid-old"}}}`)
		writeFile(t, filepath.Join(args.SwitchStateDir, "current"), "claude-a\n")
		writeFile(t, filepath.Join(home, ".claude.json"),
			`{"oauthAccount":{"accountUuid":"uuid-new"}}`)

		db, err := openDB(args.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		rep, err := MigrateBareSlots(db, args, true)
		if err != nil {
			t.Fatalf("MigrateBareSlots: %v", err)
		}
		if len(rep.Warnings) == 0 {
			t.Fatalf("claude.json 存档与 ~/.claude.json UUID 不同时应检出冲突并跳过，实际: %+v", rep)
		}
		if _, err := os.Stat(filepath.Join(args.SwitchStateDir, "claude.json")); err != nil {
			t.Fatalf("冲突时不应删除 claude.json: %v", err)
		}
	})
}

// TestAdversarial_ArchivedBareWithAccountIDMigratesToLegacy 验证已归档且无本地槽位的裸名即使带 account_id 也迁入 -legacy 而非 -a。
func TestAdversarial_ArchivedBareWithAccountIDMigratesToLegacy(t *testing.T) {
	_, args := setupMigrateHome(t)
	writeFile(t, args.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"claude":"2026-11-25"}}`)

	db, err := openDB(args.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := newContext(db, args)
	if err != nil {
		t.Fatal(err)
	}
	ev := testEvent("claude:arch-id-1", 1795000000, "f.jsonl", "claude-opus-5", "seven_day", 1_000_000)
	ev.Tool, ev.Account, ev.AccountID = acctlog.ToolClaude, "claude", "uuid-archived-old"
	mustAddEvent(t, ctx, primary, ev)

	rep, err := MigrateBareSlots(db, args, true)
	if err != nil {
		t.Fatalf("MigrateBareSlots: %v", err)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("意外告警: %v", rep.Warnings)
	}
	nLegacy, err := db.Scalar("SELECT COUNT(*) FROM events WHERE source='claude-legacy'")
	if err != nil || toInt(nLegacy) != 1 {
		t.Fatalf("已归档无本地槽位的裸名带 account_id 应迁入 claude-legacy，实际 legacy=%v err=%v", nLegacy, err)
	}
	nFirst, err := db.Scalar("SELECT COUNT(*) FROM events WHERE source='claude-a'")
	if err != nil || toInt(nFirst) != 0 {
		t.Fatalf("不应错迁入 claude-a，实际=%v err=%v", nFirst, err)
	}
	cfg, err := loadConfig(args)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Archived["claude-legacy"] != "2026-11-25" || cfg.Archived["claude-a"] != "" {
		t.Fatalf("config.json 应归档 claude-legacy 而非 claude-a: %+v", cfg.Archived)
	}
	db.Close()
}

// TestAdversarial_InvalidArchivedDateFailsBeforeDBWrite 验证非法归档日期在落盘迁移/入库前即报错退出。
func TestAdversarial_InvalidArchivedDateFailsBeforeDBWrite(t *testing.T) {
	_, args := setupMigrateHome(t)
	writeFile(t, args.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"claude":"not-a-date"}}`)
	writeFile(t, filepath.Join(args.SwitchStateDir, "current"), "claude\n")

	if _, err := execute(args); err == nil {
		t.Fatalf("非法归档日期应报错")
	}
	// 数据库文件不应被创建，current 也不应被迁移改写
	if _, err := os.Stat(filepath.Join(args.DataDir, "usage.db")); !os.IsNotExist(err) {
		t.Fatalf("非法归档日期报错前不应创建/写入 usage.db")
	}
	cur, err := os.ReadFile(filepath.Join(args.SwitchStateDir, "current"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(cur)) != "claude" {
		t.Fatalf("非法归档日期报错前不应迁移 claude-switch/current，实际=%q", string(cur))
	}
}

// TestAdversarial_EmptyDBPricesAndPrimarySyncCount 验证：
// 1. 空库执行 usage prices 返回非空价格表（不为空 sources: {}）；
// 2. 三家主源 Sync() 返回的新增事件计数与实际入库事件数一致（不为 0）。
func TestAdversarial_EmptyDBPricesAndPrimarySyncCount(t *testing.T) {
	t.Run("empty_db_usage_prices_non_empty", func(t *testing.T) {
		_, args := setupMigrateHome(t)
		args.Offline = false
		args.NoSync = true
		args.Command = "prices"
		args.PricingURL = fileURL(fixturePath(t, "anthropic-pricing.md"))

		res, err := execute(args)
		if err != nil {
			t.Fatalf("execute(prices): %v", err)
		}
		if len(res.Sources) == 0 {
			t.Fatalf("空库 usage prices 不应返回空的 sources")
		}
		var foundPrices int64
		for _, blk := range res.Sources {
			if blk.Prices != nil {
				foundPrices += blk.Prices.Models
			}
		}
		if foundPrices == 0 {
			t.Fatalf("空库 usage prices 应返回已拉取的价格条目，实际=%+v", res.Sources)
		}
	})

	t.Run("primary_sync_returns_nonzero_events_added", func(t *testing.T) {
		_, args := setupMigrateHome(t)
		args.NoSync = false
		ts := now() - 600
		// 1) Claude 会话日志
		writeJSONL(t, filepath.Join(args.ClaudeHome, "projects/p/s1.jsonl"),
			obj{
				"type": "assistant", "timestamp": isoOf(ts), "sessionId": "s1",
				"message": obj{
					"id": "msg_sync_1", "model": "claude-opus-5",
					"usage": obj{"input_tokens": 100, "output_tokens": 50},
				},
			},
		)
		// 2) Codex 会话日志
		writeJSONL(t, filepath.Join(args.CodexHome, "sessions/2026/12/10/rollout-2026-12-10T10-00-00-11111111-1111-1111-1111-111111111111.jsonl"),
			obj{"timestamp": isoOf(ts), "type": "session_meta", "payload": obj{"id": "11111111-1111-1111-1111-111111111111", "cwd": "/tmp"}},
			obj{"timestamp": isoOf(ts + 1), "type": "turn_context", "payload": obj{"model": "gpt-5.4"}},
			obj{"timestamp": isoOf(ts + 2), "type": "event_msg", "payload": obj{
				"type": "token_count",
				"info": obj{"last_token_usage": obj{"input_tokens": 200, "cached_input_tokens": 0, "output_tokens": 40, "reasoning_output_tokens": 0}},
			}},
		)
		// 3) Agy 会话步骤日志
		writeFile(t, filepath.Join(args.AgyHome, "brain/dddd4444-4444-4444-8444-444444444444/.system_generated/logs/transcript.jsonl"),
			`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T10:00:00Z","model":"claude-sonnet-5-5","input_tokens":100000,"cache_read_tokens":0,"output_tokens":10000}`+"\n")

		db, err := openDB(args.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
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

		cStats, err := primary.Sync(ctx)
		if err != nil {
			t.Fatalf("primary.Sync: %v", err)
		}
		if cStats.EventsAdded != 1 {
			t.Errorf("claude primary.Sync EventsAdded = %d, want 1", cStats.EventsAdded)
		}
		xStats, err := codexPrimary.Sync(ctx)
		if err != nil {
			t.Fatalf("codexPrimary.Sync: %v", err)
		}
		if xStats.EventsAdded != 1 {
			t.Errorf("codexPrimary.Sync EventsAdded = %d, want 1", xStats.EventsAdded)
		}
		aStats, err := agyPrimary.Sync(ctx)
		if err != nil {
			t.Fatalf("agyPrimary.Sync: %v", err)
		}
		if aStats.EventsAdded != 1 {
			t.Errorf("agyPrimary.Sync EventsAdded = %d, want 1", aStats.EventsAdded)
		}
	})
}
