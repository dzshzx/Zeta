// SQLite 封装的显式事务：成功提交、出错整体回滚、不能嵌套；事务外的语句各自提交。旧版本库删除重建。
package usagestats

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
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

// 事务先读后写时，另一个进程在两者之间提交了写入：Tx 一开始就占写锁，另一边按 busy_timeout 等待或报忙，
// 本事务的写入照常成功。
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

// 旧 schema 版本（含 -wal/-shm 伴随文件）打开时直接删旧库重建空库（新 instance、空 origins、最新 user_version），
// 不走旧口径迁移分支；随后从本地日志可重新完整入库。
func TestOpenDBRebuildsOnOldSchemaVersion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "usage.db")
	old, err := openSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.ExecScript(`
		PRAGMA journal_mode=WAL;
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		CREATE TABLE origins (origin TEXT PRIMARY KEY, seq INTEGER NOT NULL);
		CREATE TABLE events (id INTEGER PRIMARY KEY, source TEXT, ukey TEXT, input_tokens INTEGER);
		INSERT INTO meta VALUES ('instance', 'legacy-inst');
		INSERT INTO origins VALUES ('peer-old', 999);
		INSERT INTO events (source, ukey, input_tokens) VALUES ('claude', 'old-msg', 123);
		PRAGMA user_version=1;
	`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	// 伪造残留的 -wal 与 -shm 文件，验证重建时一并清理
	_ = os.WriteFile(dbPath+"-wal", []byte("stale wal"), 0o644)
	_ = os.WriteFile(dbPath+"-shm", []byte("stale shm"), 0o644)

	db, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if v, err := db.userVersion(); err != nil || v != schemaVersion {
		t.Fatalf("重建后 user_version = %d (err=%v)，期望 %d", v, err, schemaVersion)
	}
	inst, vec, err := vector(db)
	if err != nil {
		t.Fatal(err)
	}
	if inst == "legacy-inst" || len(vec) != 1 || vec[inst] != 0 {
		t.Errorf("重建后版本向量应为空且换新编号：inst=%q vec=%v", inst, vec)
	}
	if n, err := db.Scalar("SELECT COUNT(*) FROM events"); err != nil || toInt(n) != 0 {
		t.Errorf("旧事件未清空: n=%v err=%v", n, err)
	}
	cols, err := tableColumns(db, "events")
	if err != nil {
		t.Fatal(err)
	}
	if !cols["fresh_input_tokens"] || cols["input_tokens"] {
		t.Errorf("重建后的 events 列应为正交列而非旧 input_tokens: %v", cols)
	}
}

// eventFields 加上 id 正好是 events 表的全部列。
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
