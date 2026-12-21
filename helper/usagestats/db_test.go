package usagestats

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func TestTxCommitsOrRollsBack(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "usage.db")
	db, err := openSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := createSchema(db); err != nil {
		t.Fatal(err)
	}
	insert := func(name string) error {
		_, err := db.Exec("INSERT INTO files VALUES ('s', ?, 0, NULL)", name)
		return err
	}
	if err := insert("outside"); err != nil {
		t.Fatal(err)
	}
	if err := db.Tx(func() error { return insert("kept") }); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if err := db.Tx(func() error {
		if err := insert("dropped"); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("Tx err = %v，期望 boom", err)
	}
	nested := db.Tx(func() error { return db.Tx(func() error { return insert("nested") }) })
	if nested == nil {
		t.Fatal("嵌套的 Tx 应报错")
	}
	other, err := openSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var got []string
	rows, err := other.Query("SELECT name FROM files ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		got = append(got, r.Str("name"))
	}
	if len(got) != 2 || got[0] != "kept" || got[1] != "outside" {
		t.Errorf("已提交的行 = %v，期望 [kept outside]", got)
	}
}

func TestTxWritesAfterConcurrentCommit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	b, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	if _, err := b.Exec("PRAGMA busy_timeout=50"); err != nil {
		t.Fatal(err)
	}
	err = a.Tx(func() error {
		if _, err := a.Query("SELECT * FROM files"); err != nil {
			return err
		}
		b.Exec("INSERT INTO files VALUES ('s', 'b', 0, NULL)")
		_, err := a.Exec("INSERT INTO files VALUES ('s', 'a', 0, NULL)")
		return err
	})
	if err != nil {
		t.Fatalf("Tx = %v，期望先读后写的事务照常提交", err)
	}
}

// seedV2DB 创建一个包含历史空 tool 行与多工具行的 schema v2 数据库。
func seedV2DB(t *testing.T, dir string) string {
	t.Helper()
	dbPath := filepath.Join(dir, "usage.db")
	db, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	if err := createSchema(db); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`INSERT INTO meta (key, value) VALUES ('instance', 'inst-v2-keep')`,
		`INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, limit_id, agent, cost)
		 VALUES ('claude-a', '', 'claude-a', 'u-empty-tool', 1790001000, 'proj/s1.jsonl', 'claude-opus-5-5', 'standard', 1000000, 0, 0, 0, 0, 0, 'seven_day', 'main', 4.0)`,
		`INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, limit_id, agent, cost)
		 VALUES ('codex:codex-a', 'codex', 'codex-a', 'u-codex', 1790002000, 'r1.jsonl', 'gpt-5.4', 'standard', 500000, 0, 0, 0, 0, 0, 'codex', 'main', 1.25)`,
		`INSERT INTO readings (source, tool, account, limit_id, window_minutes, ts, used_percent, step, resets_at)
		 VALUES ('claude-a', '', 'claude-a', 'seven_day', 10080, 1790003000, 25.0, 1.0, 1790600000)`,
		`PRAGMA user_version=2`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return dbPath
}

func TestOpenDBUpgradesV2ToV3AtomicallyAndBackfillsEmptyTool(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seedV2DB(t, dir)

	db, err := openDB(dir)
	if err != nil {
		t.Fatalf("openDB(v2): %v", err)
	}
	if v, err := db.userVersion(); err != nil || v != 3 {
		t.Fatalf("user_version = %d (err=%v), want 3", v, err)
	}
	inst, err := db.meta("instance")
	if err != nil || inst == nil || *inst != "inst-v2-keep" {
		t.Fatalf("升级不应重建删库：instance = %v (err=%v)", inst, err)
	}
	evTool, err := db.Scalar("SELECT tool FROM events WHERE ukey='u-empty-tool'")
	if err != nil || jsonText(evTool) != "claude" {
		t.Fatalf("空 tool 事件应回填为 claude，实际 %v (err=%v)", evTool, err)
	}
	codexTool, err := db.Scalar("SELECT tool FROM events WHERE ukey='u-codex'")
	if err != nil || jsonText(codexTool) != "codex" {
		t.Fatalf("非空 tool 事件不应被改写，实际 %v (err=%v)", codexTool, err)
	}
	rdTool, err := db.Scalar("SELECT tool FROM readings WHERE source='claude-a'")
	if err != nil || jsonText(rdTool) != "claude" {
		t.Fatalf("空 tool 读数应回填为 claude，实际 %v (err=%v)", rdTool, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// 二次打开幂等且数据保持完整。
	db2, err := openDB(dir)
	if err != nil {
		t.Fatalf("second openDB: %v", err)
	}
	defer db2.Close()
	if v, err := db2.userVersion(); err != nil || v != 3 {
		t.Fatalf("second user_version = %d (err=%v), want 3", v, err)
	}
	if n, err := db2.Scalar("SELECT COUNT(*) FROM events"); err != nil || toInt(n) != 2 {
		t.Fatalf("events count = %v (err=%v), want 2", n, err)
	}
}

func TestOpenDBV2ToV3RollbackOnRepairFailure(t *testing.T) {
	dir := t.TempDir()
	dbPath := seedV2DB(t, dir)

	boom := errors.New("injected repair boom")
	prevHook := testHookAfterRepair
	testHookAfterRepair = func(*DB) error { return boom }
	t.Cleanup(func() { testHookAfterRepair = prevHook })

	if db, err := openDB(dir); !errors.Is(err, boom) {
		if db != nil {
			db.Close()
		}
		t.Fatalf("openDB err = %v, want %v", err, boom)
	}

	// 事务回滚后 user_version 必须仍为 2，且空 tool 行保持原值（原子性）。
	raw, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if v, err := raw.userVersion(); err != nil || v != 2 {
		t.Fatalf("回滚后 user_version = %d (err=%v), want 2", v, err)
	}
	evTool, err := raw.Scalar("SELECT tool FROM events WHERE ukey='u-empty-tool'")
	if err != nil || jsonText(evTool) != "" {
		t.Fatalf("回滚后空 tool 应保持空串，实际 %q (err=%v)", jsonText(evTool), err)
	}
	rdTool, err := raw.Scalar("SELECT tool FROM readings WHERE source='claude-a'")
	if err != nil || jsonText(rdTool) != "" {
		t.Fatalf("回滚后读数空 tool 应保持空串，实际 %q (err=%v)", jsonText(rdTool), err)
	}
}

func TestOpenDBFailClosedOnCorruptNewerV1AndUnversioned(t *testing.T) {
	t.Parallel()

	t.Run("corrupt_file_not_deleted", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "usage.db")
		payload := []byte("definitely not a sqlite database")
		if err := os.WriteFile(dbPath, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		if db, err := openDB(dir); err == nil {
			db.Close()
			t.Fatal("损坏的 usage.db 应 fail-closed 拒开")
		}
		got, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("损坏文件被删除或不可读: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("损坏文件内容被改写: got %q, want %q", got, payload)
		}
	})

	t.Run("higher_user_version_fail_closed", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "usage.db")
		db, err := openSQLite(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.ExecScript("CREATE TABLE keep (id INTEGER PRIMARY KEY); INSERT INTO keep VALUES (42); PRAGMA user_version=4;"); err != nil {
			t.Fatal(err)
		}
		db.Close()

		if opened, err := openDB(dir); err == nil {
			opened.Close()
			t.Fatal("更高 user_version=4 应 fail-closed 拒开")
		}
		check, err := openSQLite(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer check.Close()
		if v, err := check.userVersion(); err != nil || v != 4 {
			t.Fatalf("高版本库不应被删改：user_version=%d err=%v", v, err)
		}
		if n, err := check.Scalar("SELECT COUNT(*) FROM keep"); err != nil || toInt(n) != 1 {
			t.Fatalf("高版本库数据被破坏: n=%v err=%v", n, err)
		}
	})

	t.Run("legacy_v1_fail_closed_without_delete", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "usage.db")
		db, err := openSQLite(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.ExecScript("CREATE TABLE events (id INTEGER PRIMARY KEY, input_tokens INTEGER); INSERT INTO events VALUES (1, 123); PRAGMA user_version=1;"); err != nil {
			t.Fatal(err)
		}
		db.Close()

		if opened, err := openDB(dir); err == nil {
			opened.Close()
			t.Fatal("不受支持的旧 v1 库应 fail-closed 拒开而非自动删库")
		}
		check, err := openSQLite(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer check.Close()
		if v, err := check.userVersion(); err != nil || v != 1 {
			t.Fatalf("v1 库不应被删改：user_version=%d err=%v", v, err)
		}
		if n, err := check.Scalar("SELECT COUNT(*) FROM events"); err != nil || toInt(n) != 1 {
			t.Fatalf("v1 库数据被破坏: n=%v err=%v", n, err)
		}
	})

	t.Run("unversioned_nonempty_fail_closed", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "usage.db")
		db, err := openSQLite(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.ExecScript("CREATE TABLE foreign_table (x TEXT); INSERT INTO foreign_table VALUES ('ok');"); err != nil {
			t.Fatal(err)
		}
		db.Close()

		if opened, err := openDB(dir); err == nil {
			opened.Close()
			t.Fatal("user_version=0 且已有数据表的库应 fail-closed 拒开")
		}
	})
}

func TestOpenDBWalCheckpointTruncateBusyFailsClosed(t *testing.T) {
	prevTimeout := sqliteBusyTimeoutMs
	sqliteBusyTimeoutMs = 50
	t.Cleanup(func() { sqliteBusyTimeoutMs = prevTimeout })

	dir := t.TempDir()
	dbPath := seedV2DB(t, dir)

	// 制造未 checkpoint 的 WAL 帧，并由另一条连接持读事务钉住旧快照，触发 wal_checkpoint(TRUNCATE) 返回 busy=1。
	reader, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.Exec("BEGIN"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Scalar("SELECT COUNT(*) FROM events"); err != nil {
		t.Fatal(err)
	}
	writer, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec("INSERT INTO meta (key, value) VALUES ('wal_frame', '1')"); err != nil {
		t.Fatal(err)
	}
	writer.Close()

	db, err := openDB(dir)
	if err == nil {
		db.Close()
		t.Fatal("存在阻塞 WAL 截断的并发读事务时，openDB 应报错退回")
	}
	if !strings.Contains(err.Error(), "busy=") {
		t.Fatalf("期望报错包含 busy=，实际 %v", err)
	}
	if _, err := reader.Exec("ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	reader.Close()

	// 确认仍停留在 v2 且未删库，释放读事务后再次 openDB 可正常升至 v3。
	check, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	vBefore, err := check.userVersion()
	check.Close()
	if err != nil || vBefore != 2 {
		t.Fatalf("退回后 user_version = %d (err=%v), want 2", vBefore, err)
	}

	upgraded, err := openDB(dir)
	if err != nil {
		t.Fatalf("释放读事务后升级应成功: %v", err)
	}
	defer upgraded.Close()
	if v, err := upgraded.userVersion(); err != nil || v != 3 {
		t.Fatalf("升级后 user_version = %d (err=%v), want 3", v, err)
	}
}

func TestOpenDBSteadyStateV3FastPathIsLockFree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	initDB, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := initDB.Close(); err != nil {
		t.Fatal(err)
	}

	// 占住 usage.lock，验证稳态 v3 + WAL 走无锁快检，不会阻塞在 usage.lock 上。
	unlock, err := lockUsageDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	done := make(chan error, 1)
	go func() {
		db, err := openDB(dir)
		if err != nil {
			done <- err
			return
		}
		done <- db.Close()
	}()
	if err := <-done; err != nil {
		t.Fatalf("稳态无锁快检 openDB 失败: %v", err)
	}
}

func TestHistoricalClaudeReadOnlyContractsAndNoClaudeProjectsScan(t *testing.T) {
	dir := t.TempDir()
	claudeHome := filepath.Join(dir, "claude")
	codexHome := filepath.Join(dir, "codex")
	agyHome := filepath.Join(dir, "agy")
	cfgPath := filepath.Join(dir, "config.json")
	switchDir := filepath.Join(dir, "claude-switch")

	// 1. 构造含历史 claude-a 主会话 + 子代理事件（空 tool、无 DB prices 行）的 v2 库，验证升级 + 静态只读价表 + segments / history --by-session。
	dbPath := filepath.Join(dir, "usage.db")
	old, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	if err := createSchema(old); err != nil {
		t.Fatal(err)
	}
	var resets int64 = 1_790_600_000
	baseTS := float64(resets - 3600)
	for _, q := range []string{
		`INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, limit_id, agent, cost)
		 VALUES ('claude-a', '', 'claude-a', 'hist-main', 1790596400, 'proj/sess-1.jsonl', 'claude-opus-5-5', 'standard', 1000000, 0, 0, 0, 0, 0, 'seven_day', 'main', NULL)`,
		`INSERT INTO events (source, tool, account, ukey, ts, file, model, tier, fresh_input_tokens, cached_input_tokens, cache_write_5m_tokens, cache_write_1h_tokens, output_tokens, reasoning_tokens, limit_id, agent, cost)
		 VALUES ('claude-a', '', 'claude-a', 'hist-sub', 1790596500, 'proj/sess-1/subagents/agent-1.jsonl', 'claude-sonnet-5-5', 'standard', 500000, 0, 0, 0, 0, 0, 'seven_day', 'Explore', NULL)`,
		`INSERT INTO readings (source, tool, account, limit_id, window_minutes, ts, used_percent, step, resets_at)
		 VALUES ('claude-a', '', 'claude-a', 'seven_day', 10080, 1790596600, 15.0, 1.0, 1790600000)`,
		`PRAGMA user_version=2`,
	} {
		if _, err := old.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	// 2. 在 ~/.claude/projects 放新文件（必须被忽略），同时放 AGY + Codex 新文件（必须被采集）。
	writeJSONL(t, filepath.Join(claudeHome, "projects", "p", "ignored.jsonl"),
		claudeMessage("claude-should-not-ingest", 99, isoOf(baseTS+60), "claude-opus-5-5"))
	writeJSONL(t, filepath.Join(codexHome, "sessions", "2026", "12", "10", "rollout-2026-12-10T10-00-00-22222222-2222-4222-8222-222222222222.jsonl"),
		obj{"timestamp": "2026-12-10T10:00:00Z", "type": "session_meta", "payload": obj{"id": "22222222-2222-4222-8222-222222222222", "cwd": "/tmp"}},
		obj{"timestamp": "2026-12-10T10:00:01Z", "type": "turn_context", "payload": obj{"model": "gpt-5.4"}},
		obj{"timestamp": "2026-12-10T10:00:02Z", "type": "event_msg", "payload": obj{
			"type": "token_count",
			"info": obj{"last_token_usage": obj{"input_tokens": 1000, "cached_input_tokens": 0, "output_tokens": 200, "reasoning_output_tokens": 0}},
		}},
	)
	writeFile(t, filepath.Join(agyHome, "brain", "33333333-3333-4333-8333-333333333333", ".system_generated", "logs", "transcript.jsonl"),
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T10:00:00Z","model":"gemini-4-neon","input_tokens":10000,"cache_read_tokens":0,"output_tokens":1000}`+"\n")

	commonFlags := []string{
		"--data-dir", dir,
		"--claude-home", claudeHome,
		"--codex-home", codexHome,
		"--agy-home", agyHome,
		"--claude-switch-dir", switchDir,
		"--config", cfgPath,
		"--offline",
	}

	// 3. 运行 history --by-session（同步本地：采集 AGY+Codex，忽略 ~/.claude/projects，保留历史 claude-a 并用静态价格补价）。
	var outBuf, errBuf bytes.Buffer
	if code := Run(append([]string{"history", "--by-session"}, commonFlags...), "test", nil, &outBuf, &errBuf); code != 0 {
		t.Fatalf("history --by-session exit=%d stderr=%s", code, errBuf.String())
	}
	var hist map[string]any
	if err := json.Unmarshal(outBuf.Bytes(), &hist); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, outBuf.String())
	}
	srcs := hist["sources"].(map[string]any)
	if _, ok := srcs["codex:codex-a"]; !ok {
		t.Fatalf("应采集到 codex:codex-a，实际 sources=%v", maps.Keys(srcs))
	}
	if _, ok := srcs["agy:agy-a"]; !ok {
		t.Fatalf("应采集到 agy:agy-a，实际 sources=%v", maps.Keys(srcs))
	}
	claudeBlk, ok := srcs["claude-a"].(map[string]any)
	if !ok {
		t.Fatalf("应保留历史 claude-a，实际 sources=%v", srcs)
	}
	cycles := claudeBlk["cycles"].([]any)
	if len(cycles) != 1 {
		t.Fatalf("claude-a cycles = %d, want 1", len(cycles))
	}
	sessions := cycles[0].(map[string]any)["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("claude-a sessions = %+v, want 1", sessions)
	}
	sess := sessions[0].(map[string]any)
	if sess["subagent_cost"].(float64) <= 0 {
		t.Fatalf("history --by-session 应返回正的 subagent_cost，实际 %+v", sess)
	}

	// 验证 ~/.claude/projects 里的文件未被入库。
	checkDB, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()
	if n, err := checkDB.Scalar("SELECT COUNT(*) FROM events WHERE ukey='claude-should-not-ingest'"); err != nil || toInt(n) != 0 {
		t.Fatalf("不应扫描入库 ~/.claude/projects：n=%v err=%v", n, err)
	}

	// 4. 验证 zeta-helper usage segments 契约在历史 claude-a 上正常工作。
	outBuf.Reset()
	errBuf.Reset()
	segArgs := append([]string{"segments", "--source", "claude-a", "--since", isoOf(baseTS - 600), "--until", isoOf(baseTS + 600)}, commonFlags...)
	if code := Run(segArgs, "test", nil, &outBuf, &errBuf); code != 0 {
		t.Fatalf("segments exit=%d stderr=%s", code, errBuf.String())
	}
	var segOut map[string]any
	if err := json.Unmarshal(outBuf.Bytes(), &segOut); err != nil {
		t.Fatalf("segments invalid json: %v\n%s", err, outBuf.String())
	}
	segBlk := segOut["sources"].(map[string]any)["claude-a"].(map[string]any)
	segs := segBlk["segments"].([]any)
	if len(segs) != 1 {
		t.Fatalf("segments len = %d, want 1", len(segs))
	}
	seg0 := segs[0].(map[string]any)
	if seg0["requests"].(float64) != 2 || seg0["cost"].(float64) <= 0 || seg0["subagent_cost"].(float64) <= 0 {
		t.Fatalf("segments 契约异常: %+v", seg0)
	}
}

func TestEventFieldsCoverTable(t *testing.T) {
	ctx := newTestContext(t)
	cols, err := tableColumns(ctx.DB, "events")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"id": true}
	for _, f := range eventFields {
		want[f] = true
	}
	if !maps.Equal(cols, want) {
		t.Errorf("events 的列 %v，eventFields 加 id 是 %v", cols, want)
	}
}

func TestOpenSQLiteEscapesURIPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a#b?c%20d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "usage.db")
	d, err := openSQLite(dbPath)
	if err != nil {
		t.Fatalf("openSQLite(%q): %v", dbPath, err)
	}
	defer d.Close()
	if err := d.ExecScript(`CREATE TABLE t (x INTEGER); INSERT INTO t (x) VALUES (7);`); err != nil {
		t.Fatalf("ExecScript: %v", err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("数据库文件未按原路径 %q 创建: %v", dbPath, err)
	}
}

func TestDBTxRollsBackAndResetsOnPanic(t *testing.T) {
	ctx := newTestContext(t)
	if err := ctx.DB.ExecScript(`CREATE TABLE tx_test (v INTEGER);`); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("预期捕获 panic")
			}
		}()
		_ = ctx.DB.Tx(func() error {
			if _, err := ctx.DB.Exec(`INSERT INTO tx_test (v) VALUES (1)`); err != nil {
				t.Fatal(err)
			}
			panic("boom")
		})
	}()
	if ctx.DB.inTx {
		t.Fatal("Tx panic 后必须复位 inTx = false")
	}
	rows, err := ctx.DB.Query(`SELECT COUNT(*) AS c FROM tx_test`)
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0]["c"].(int64); got != 0 {
		t.Fatalf("Tx panic 后必须自动 ROLLBACK，实际行数=%d", got)
	}
	// 后续事务仍可正常开启与提交
	if err := ctx.DB.Tx(func() error {
		_, err := ctx.DB.Exec(`INSERT INTO tx_test (v) VALUES (2)`)
		return err
	}); err != nil {
		t.Fatalf("panic 后后续事务失败: %v", err)
	}
}

func TestEnableWALRejectsNonWALForFileDB(t *testing.T) {
	t.Parallel()
	mem, err := openSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	if err := mem.enableWAL(":memory:"); err != nil {
		t.Fatalf(":memory: 应允许返回 memory 模式，实际报错: %v", err)
	}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "usage.db")
	initDB, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := createSchema(initDB); err != nil {
		initDB.Close()
		t.Fatal(err)
	}
	if err := initDB.Close(); err != nil {
		t.Fatal(err)
	}

	// immutable=1 下的文件库无法切换到 WAL，PRAGMA journal_mode=WAL 返回非 wal，enableWAL 必须显式报错。
	rawSQL, err := sql.Open("sqlite", fsutil.SQLiteFileURI(dbPath, "immutable=1"))
	if err != nil {
		t.Fatal(err)
	}
	defer rawSQL.Close()
	conn, err := rawSQL.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ro := &DB{conn: conn, db: rawSQL, stmts: map[string]*sql.Stmt{}}
	if err := ro.enableWAL(dbPath); err == nil {
		t.Fatal("非 :memory: 文件库未能进入 WAL 模式时 enableWAL 必须返回错误")
	}
}

func TestSQLiteURIUNCAndSpecialChars(t *testing.T) {
	t.Parallel()
	if got := sqliteURI(`//server/share/dir/usage.db`); !strings.HasPrefix(got, "file:////server/share/dir/usage.db?_pragma=busy_timeout(") {
		t.Fatalf("UNC sqliteURI = %q, want file:////server/share/dir/usage.db...", got)
	}
	if got := sqliteURI(`/tmp/a%b?c#d/usage.db`); !strings.HasPrefix(got, "file:/tmp/a%25b%3fc%23d/usage.db?_pragma=busy_timeout(") {
		t.Fatalf("escaped sqliteURI = %q", got)
	}
	if got := sqliteURI(`///triple/slash/usage.db`); !strings.HasPrefix(got, "file:///triple/slash/usage.db?_pragma=busy_timeout(") {
		t.Fatalf("triple-slash sqliteURI = %q, must not prepend extra //", got)
	}
}
