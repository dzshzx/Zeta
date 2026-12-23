package usagestats

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/reading"
)

func TestAdversarial_NoDeadlockSentinelAndOnDemandProbe(t *testing.T) {
	t.Run("on_demand_probe_after_clean_open", func(t *testing.T) {
		_, args := setupMigrateHome(t)
		db, _, err := openContext(args, false)
		if err != nil {
			t.Fatalf("clean openContext: %v", err)
		}
		db.Close()

		writeJSONL(t, acctlog.SessionLogPath(args.DataDir),
			obj{"ts": 1795000001, "tool": "codex", "session_id": "s-bare", "account": "codex"},
		)
		writeJSONL(t, acctlog.SwitchLogPath(args.DataDir),
			obj{"ts": 1795000002, "tool": "codex", "account": "cpa", "before": "codex", "target": true, "action": "switch"},
		)

		db2, _, err := openContext(args, false)
		if err != nil {
			t.Fatalf("second openContext: %v", err)
		}
		db2.Close()

		sessions, _, err := acctlog.ReadSessions(args.DataDir, acctlog.ToolCodex)
		if err != nil || len(sessions) != 1 || sessions[0].Account != "codex-a" {
			t.Fatalf("session-accounts.jsonl 未迁移: %+v err=%v", sessions, err)
		}
		switches, _, err := acctlog.ReadSwitches(args.DataDir, acctlog.ToolCodex)
		if err != nil || len(switches) != 1 || switches[0].Before != "codex-a" {
			t.Fatalf("account-switches.jsonl 中 target=true 的 before 未迁移: %+v err=%v", switches, err)
		}
	})

	t.Run("import_window_bare_without_account_id", func(t *testing.T) {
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
		evCodex := testEvent("codex:bare-win-1", now()-3600, "f.jsonl", "gpt-5.4", "codex", 1_000_000)
		evCodex.Tool, evCodex.Account, evCodex.AccountID = acctlog.ToolCodex, "codex", ""
		mustAddEvent(t, srcCtx, toolSource(acctlog.ToolCodex, "codex"), evCodex)
		evAgyOld := testEvent("agy:bare-old-1", 1795000000, "f.jsonl", "claude-opus-5", "claude_gpt", 1_000_000)
		evAgyOld.Tool, evAgyOld.Account, evAgyOld.AccountID = acctlog.ToolAgy, "agy", ""
		mustAddEvent(t, srcCtx, agyPrimary, evAgyOld)

		var exported bytes.Buffer
		if err := writeMessage(srcCtx, newFrameWriter(&exported), map[string]int64{}, true); err != nil {
			t.Fatalf("writeMessage: %v", err)
		}
		srcDB.Close()

		_, dstArgs := setupMigrateHome(t)
		writeFile(t, dstArgs.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"agy:agy-legacy":"2026-11-25"}}`)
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
		bareN, err := dstDB.Scalar("SELECT COUNT(*) FROM events WHERE source IN ('codex:codex','agy:agy')")
		if err != nil || toInt(bareN) != 0 {
			t.Fatalf("import 窗口期不应写入裸名来源，实际裸名数=%v err=%v", bareN, err)
		}
		codexAN, err := dstDB.Scalar("SELECT COUNT(*) FROM events WHERE source='codex:codex-a'")
		if err != nil || toInt(codexAN) != 1 {
			t.Fatalf("无 account_id 裸 codex 应落入 codex:codex-a，实际=%v err=%v", codexAN, err)
		}
		agyLegacyN, err := dstDB.Scalar("SELECT COUNT(*) FROM events WHERE source='agy:agy-legacy'")
		if err != nil || toInt(agyLegacyN) != 1 {
			t.Fatalf("早于归档日的无 account_id 裸 agy 应落入 agy:agy-legacy，实际=%v err=%v", agyLegacyN, err)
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

func TestAdversarial_ReadingMergeOffsetResetAnd5ColDedup(t *testing.T) {
	home, args := setupMigrateHome(t)
	codexID := slotstore.AccountKey("codex-merge-1", "")
	writeFile(t, filepath.Join(home, codex.StateRelDir, "auths", "codex.json"), `{"tokens":{"account_id":"codex-merge-1"}}`)
	writeFile(t, filepath.Join(home, codex.StateRelDir, "auths", "codex-a.json"), `{"tokens":{"account_id":"codex-merge-1"}}`)

	resets1 := int64(now()) + 3*86400
	resets2 := resets1 + 7*86400
	tsCommon := float64(resets1 - 3600)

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
	if err := toolSource(acctlog.ToolCodex, "codex").CollectReadings(ctx); err != nil {
		t.Fatal(err)
	}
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

	lines, bad, err := reading.ReadLog(targetLog)
	if err != nil || bad != 0 || len(lines) != 2 {
		t.Fatalf("合并后读数日志应有 2 条有效行且 0 坏行，实际 len=%d bad=%d err=%v", len(lines), bad, err)
	}

	if err := toolSource(acctlog.ToolCodex, "codex-a").CollectReadings(ctx); err != nil {
		t.Fatalf("CollectReadings: %v", err)
	}
	n45, err := db.Scalar("SELECT COUNT(*) FROM readings WHERE source='codex:codex-a' AND used_percent=45")
	if err != nil || toInt(n45) != 1 {
		t.Fatalf("归零 @rate-limits 重扫后应入库原 targetLog 的 used=45 读数，实际=%v err=%v", n45, err)
	}
	n50, err := db.Scalar("SELECT COUNT(*) FROM readings WHERE source='codex:codex-a' AND used_percent=50")
	if err != nil || toInt(n50) != 2 {
		t.Fatalf("不同 resets_at 的两行读数不应被误删，期望 2，实际=%v err=%v", n50, err)
	}
	db.Close()
}

func TestAdversarial_ExternalDataDirMigration(t *testing.T) {
	home := t.TempDir()
	extData := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", extData)
	t.Setenv("AGENT_USAGE_CONFIG", "")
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
}

func TestAdversarial_ConflictDetectionReading(t *testing.T) {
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
}

func TestAdversarial_ArchivedBareWithAccountIDMigratesToLegacy(t *testing.T) {
	_, args := setupMigrateHome(t)
	writeFile(t, args.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"agy:agy":"2026-11-25"}}`)

	db, err := openDB(args.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := newContext(db, args)
	if err != nil {
		t.Fatal(err)
	}
	ev := testEvent("agy:arch-id-1", 1795000000, "f.jsonl", "claude-opus-5", "claude_gpt", 1_000_000)
	ev.Tool, ev.Account, ev.AccountID = acctlog.ToolAgy, "agy", "uuid-archived-old"
	mustAddEvent(t, ctx, agyPrimary, ev)

	rep, err := MigrateBareSlots(db, args, true)
	if err != nil {
		t.Fatalf("MigrateBareSlots: %v", err)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("意外告警: %v", rep.Warnings)
	}
	nLegacy, err := db.Scalar("SELECT COUNT(*) FROM events WHERE source='agy:agy-legacy'")
	if err != nil || toInt(nLegacy) != 1 {
		t.Fatalf("已归档无本地槽位的裸名带 account_id 应迁入 agy:agy-legacy，实际 legacy=%v err=%v", nLegacy, err)
	}
	nFirst, err := db.Scalar("SELECT COUNT(*) FROM events WHERE source='agy:agy-a'")
	if err != nil || toInt(nFirst) != 0 {
		t.Fatalf("不应错迁入 agy:agy-a，实际=%v err=%v", nFirst, err)
	}
	cfg, err := loadConfig(args)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Archived["agy:agy-legacy"] != "2026-11-25" || cfg.Archived["agy:agy-a"] != "" {
		t.Fatalf("config.json 应归档 agy:agy-legacy 而非 agy:agy-a: %+v", cfg.Archived)
	}
	db.Close()
}

func TestAdversarial_InvalidArchivedDateFailsBeforeDBWrite(t *testing.T) {
	_, args := setupMigrateHome(t)
	writeFile(t, args.ConfigPath, `{"peers":[],"auto_sync_minutes":0,"archived":{"agy:agy":"not-a-date"}}`)

	if _, err := execute(args); err == nil {
		t.Fatalf("非法归档日期应报错")
	}
	if _, err := os.Stat(filepath.Join(args.DataDir, "usage.db")); !os.IsNotExist(err) {
		t.Fatalf("非法归档日期报错前不应创建/写入 usage.db")
	}
}

func TestAdversarial_PrimarySyncReturnsNonzeroEventsAdded(t *testing.T) {
	_, args := setupMigrateHome(t)
	args.NoSync = false
	ts := now() - 600
	writeJSONL(t, filepath.Join(args.CodexHome, "sessions/2026/12/10/rollout-2026-12-10T10-00-00-11111111-1111-1111-1111-111111111111.jsonl"),
		obj{"timestamp": isoOf(ts), "type": "session_meta", "payload": obj{"id": "11111111-1111-1111-1111-111111111111", "cwd": "/tmp"}},
		obj{"timestamp": isoOf(ts + 1), "type": "turn_context", "payload": obj{"model": "gpt-5.4"}},
		obj{"timestamp": isoOf(ts + 2), "type": "event_msg", "payload": obj{
			"type": "token_count",
			"info": obj{"last_token_usage": obj{"input_tokens": 200, "cached_input_tokens": 0, "output_tokens": 40, "reasoning_output_tokens": 0}},
		}},
	)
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
}
