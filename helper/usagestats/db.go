// SQLite 连接封装：单连接、显式事务、按列名取值的行；schema 版本不匹配时删除旧库（含 WAL/SHM）重建。
package usagestats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	_ "modernc.org/sqlite"
)

// DB 持有一条 SQLite 连接。语句各自提交，要一起生效或一起作废的写入放进 Tx；查询结果整体读入内存后再返回。
type DB struct {
	conn      *sql.Conn
	db        *sql.DB
	inTx      bool
	stmts     map[string]*sql.Stmt
	seq       int64
	seqLoaded bool
}

func openSQLite(path string) (*DB, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(60000)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	conn, err := sqlDB.Conn(context.Background())
	if err != nil {
		sqlDB.Close()
		return nil, err
	}
	return &DB{conn: conn, db: sqlDB, stmts: map[string]*sql.Stmt{}}, nil
}

func (d *DB) stmt(query string) (*sql.Stmt, error) {
	if s, ok := d.stmts[query]; ok {
		return s, nil
	}
	s, err := d.conn.PrepareContext(context.Background(), query)
	if err != nil {
		return nil, err
	}
	d.stmts[query] = s
	return s, nil
}

// openDB 打开（必要时新建）数据目录里的 usage.db。
// 若已有库的 PRAGMA user_version 与当前 schemaVersion 不符，直接删除旧库（含 -wal/-shm）并新建空库，
// 由调用方随后从本地日志与读数重新入库，下次 sync 自动从对端补拉远端历史。
func openDB(dataDir string) (*DB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dataDir, "usage.lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "usage.db")
	_, existedErr := os.Stat(path)
	existed := existedErr == nil
	db, err := openSQLite(path)
	if err != nil {
		if !existed || !isCorruptSQLiteErr(err) {
			return nil, err
		}
		removeDBFiles(path)
		if db, err = openSQLite(path); err != nil {
			return nil, err
		}
		existed = false
	}
	if existed {
		ver, verr := db.userVersion()
		if verr != nil {
			db.Close()
			if !isCorruptSQLiteErr(verr) {
				return nil, verr
			}
			removeDBFiles(path)
			if db, err = openSQLite(path); err != nil {
				return nil, err
			}
		} else if ver != schemaVersion {
			db.Close()
			removeDBFiles(path)
			if db, err = openSQLite(path); err != nil {
				return nil, err
			}
		}
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}
	if err := createSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := db.setUserVersion(schemaVersion); err != nil {
		db.Close()
		return nil, err
	}
	if err := runCalibrationRepairsOnce(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := repriceUltrafastOnce(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := repriceCodexAstraOnce(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

const usageCalibrationRepairMetaKey = "usage_calibration_v2"

// runCalibrationRepairsOnce 首次升级时在单事务内原位修正三项存量数据：
// 1) 清空倍率已校准模型（claude-fable-5-2、claude-mythos-5-2、gpt-6.2-astra）的旧金额，由后续 RepriceMissing 重算；
// 2) 将 Codex 中带 provider 前缀的第三方中转模型迁至 @target:codex；
// 3) 将 Antigravity 旧读数键 seven_day_gemini / seven_day_claude_gpt 对齐抖动后归一至 gemini / claude_gpt。
func runCalibrationRepairsOnce(db *DB) error {
	if v, err := db.meta(usageCalibrationRepairMetaKey); err != nil || v != nil {
		return err
	}
	return db.Tx(func() error {
		stmts := []string{
			"UPDATE events SET cost=NULL, price_id=NULL WHERE (tool='claude' AND (model LIKE 'claude-fable-5-2%' OR model LIKE 'claude-mythos-5-2%')) OR (tool='codex' AND model LIKE 'gpt-6.2-astra%')",
			"UPDATE events SET source='@target:codex', account='@target' WHERE tool='codex' AND source!='@target:codex' AND model LIKE '%/%'",
		}
		for _, q := range stmts {
			if _, err := db.Exec(q); err != nil {
				return err
			}
		}
		if err := mergeAgyLegacyReadingLimit(db, "seven_day_gemini", "gemini"); err != nil {
			return err
		}
		if err := mergeAgyLegacyReadingLimit(db, "seven_day_claude_gpt", "claude_gpt"); err != nil {
			return err
		}
		return db.setMeta(usageCalibrationRepairMetaKey, "1")
	})
}

const ultrafastRepriceMetaKey = "usage_ultrafast_reprice_v2"

// repriceUltrafastOnce 使可能沿用前一档速度的 Codex 记录在下次同步时从头解析。
// 原始日志已移走的保留已有事件，仍按已知档位重算 Ultrafast 金额。
func repriceUltrafastOnce(db *DB) error {
	if v, err := db.meta(ultrafastRepriceMetaKey); err != nil || v != nil {
		return err
	}
	return db.Tx(func() error {
		if _, err := db.Exec("UPDATE events SET cost=NULL, price_id=NULL WHERE tool='codex' AND tier='ultrafast'"); err != nil {
			return err
		}
		// 子代理的事件文件名前还带有根会话号和 /subagents/，游标只存文件名。
		if _, err := db.Exec(`DELETE FROM files WHERE source=? AND
			(instr(state, '"service_tier"') > 0 OR name IN (
				SELECT CASE WHEN instr(file, '/subagents/') > 0
					THEN substr(file, instr(file, '/subagents/') + length('/subagents/')) ELSE file END
				FROM events WHERE tool='codex' AND origin IS NULL AND tier <> 'standard'
			))`, codexPrimary.name); err != nil {
			return err
		}
		return db.setMeta(ultrafastRepriceMetaKey, "1")
	})
}

const codexAstraRepriceMetaKey = "usage_codex_astra_reprice_v1"

// repriceCodexAstraOnce 只清空订阅下两代 Astra 的旧估值，报表按原 token 和速度档补算。
// 沿用计价时的模型名归一化，覆盖带日期、推理档位和展示名的历史记录。
func repriceCodexAstraOnce(db *DB) error {
	if v, err := db.meta(codexAstraRepriceMetaKey); err != nil || v != nil {
		return err
	}
	return db.Tx(func() error {
		const subscription = "tool='codex' AND source LIKE 'codex:%' AND cost IS NOT NULL"
		rows, err := db.Query("SELECT DISTINCT model FROM events WHERE " + subscription)
		if err != nil {
			return err
		}
		var models []any
		for _, row := range rows {
			model := row.Str("model")
			switch codexPrimary.ModelKey(model) {
			case "gpt-6.2-astra", "gpt-6.3-astra":
				models = append(models, model)
			}
		}
		if len(models) > 0 {
			q := "UPDATE events SET cost=NULL, price_id=NULL WHERE " + subscription + " AND model IN (" + placeholders(len(models)) + ")"
			if _, err := db.Exec(q, models...); err != nil {
				return err
			}
		}
		return db.setMeta(codexAstraRepriceMetaKey, "1")
	})
}

func mergeAgyLegacyReadingLimit(db *DB, oldLimit, newLimit string) error {
	rows, err := db.Query("SELECT id, source, resets_at FROM readings WHERE tool='agy' AND limit_id=?", oldLimit)
	if err != nil {
		return err
	}
	for _, r := range rows {
		resets := r.Int("resets_at")
		if canon, err := db.Scalar(
			"SELECT resets_at FROM readings WHERE source=? AND limit_id=? AND ABS(resets_at - ?) <= ? ORDER BY resets_at LIMIT 1",
			r.Str("source"), newLimit, resets, resetsJitterSeconds,
		); err != nil {
			return err
		} else if canon != nil {
			resets = toInt(canon)
		}
		if _, err := db.Exec("UPDATE OR IGNORE readings SET limit_id=?, resets_at=? WHERE id=?", newLimit, resets, r.Int("id")); err != nil {
			return err
		}
	}
	_, err = db.Exec("DELETE FROM readings WHERE tool='agy' AND limit_id=?", oldLimit)
	return err
}

func isCorruptSQLiteErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not a database") ||
		strings.Contains(msg, "malformed") ||
		strings.Contains(msg, "corrupt")
}

func removeDBFiles(path string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(path + suffix)
	}
}

func createSchema(db *DB) error {
	if err := db.ExecScript(schema); err != nil {
		return err
	}
	return createEventIndexes(db)
}

func createEventIndexes(db *DB) error {
	for _, idx := range eventIndexes {
		if _, err := db.Exec(idx.ddl); err != nil {
			return err
		}
	}
	return nil
}

func dropBulkIndexes(db *DB) error {
	for _, idx := range eventIndexes {
		if idx.rebuild {
			if _, err := db.Exec("DROP INDEX " + idx.name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *DB) ownSeq() (int64, error) {
	v, err := d.Scalar("SELECT MAX(COALESCE((SELECT MAX(seq) FROM events WHERE origin IS NULL), 0), " +
		"COALESCE((SELECT MAX(seq) FROM readings WHERE origin IS NULL), 0))")
	return toInt(v), err
}

// nextSeq 发一个本机序号：本机日志入库的请求新增或补全、读数新增时记上，同步按它判断对端缺哪些。
// 序号取「上一个加一」与「当前微秒时刻」中较大的（混合逻辑时钟）：库从备份恢复后新写的行，序号也大于恢复前发出过的，
// 对端不会以为已经有了而漏收。写入都在 BEGIN IMMEDIATE 的事务里，同一时间只有一个进程在发号；事务外每次都从库里读上一个。
func (d *DB) nextSeq() (int64, error) {
	if !d.seqLoaded || !d.inTx {
		v, err := d.ownSeq()
		if err != nil {
			return 0, err
		}
		d.seq, d.seqLoaded = v, d.inTx
	}
	d.seq = max(d.seq+1, int64(now()*1e6))
	return d.seq, nil
}

func (d *DB) Close() error {
	for _, s := range d.stmts {
		s.Close()
	}
	d.stmts = map[string]*sql.Stmt{}
	err := d.conn.Close()
	if e := d.db.Close(); err == nil {
		err = e
	}
	return err
}

// Exec 执行一条语句；在 Tx 外执行时立即提交。
func (d *DB) Exec(query string, args ...any) (sql.Result, error) {
	s, err := d.stmt(query)
	if err != nil {
		return nil, err
	}
	return s.ExecContext(context.Background(), args...)
}

// ExecScript 执行多条语句的脚本（建表）。
func (d *DB) ExecScript(script string) error {
	_, err := d.conn.ExecContext(context.Background(), script)
	return err
}

// Tx 在一个事务里执行 fn：fn 返回 nil 时提交；fn 出错或提交失败时回滚，返回原错误。不能嵌套。
// 用 BEGIN IMMEDIATE 一开始就占写锁（另一个进程正在写时按 busy_timeout 等待）：fn 先读后写，
// 普通 BEGIN 下读完之后别的进程提交过，写入会不等待直接报 database is locked。
func (d *DB) Tx(fn func() error) error {
	if d.inTx {
		return errors.New("事务不能嵌套")
	}
	bg := context.Background()
	if _, err := d.conn.ExecContext(bg, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	d.inTx, d.seqLoaded = true, false
	defer func() { d.inTx = false }()
	err := fn()
	if err == nil {
		if _, err = d.conn.ExecContext(bg, "COMMIT"); err == nil {
			return nil
		}
	}
	if _, rbErr := d.conn.ExecContext(bg, "ROLLBACK"); rbErr != nil {
		return errors.Join(err, rbErr)
	}
	return err
}

// Row 是按列名取值的一行；INTEGER 为 int64，REAL 为 float64，TEXT 为 string，NULL 为 nil。
type Row map[string]any

// Query 执行查询并返回全部行。
func (d *DB) Query(query string, args ...any) ([]Row, error) {
	s, err := d.stmt(query)
	if err != nil {
		return nil, err
	}
	rows, err := s.QueryContext(context.Background(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []Row
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := make(Row, len(cols))
		for i, c := range cols {
			r[c] = vals[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Each 执行查询，逐行调用 fn，fn 用 scan 按 SELECT 的列序取值；结果不整体读入内存，适合几十万行的导出。
func (d *DB) Each(query string, args []any, fn func(scan func(dest ...any) error) error) error {
	s, err := d.stmt(query)
	if err != nil {
		return err
	}
	rows, err := s.QueryContext(context.Background(), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// QueryRow 返回第一行；没有结果时为 nil。
func (d *DB) QueryRow(query string, args ...any) (Row, error) {
	rows, err := d.Query(query, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// Scalar 返回第一行第一列（按 SELECT 列顺序取不到时按列名唯一的那一列）。
func (d *DB) Scalar(query string, args ...any) (any, error) {
	s, err := d.stmt(query)
	if err != nil {
		return nil, err
	}
	rows, err := s.QueryContext(context.Background(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var v any
	if err := rows.Scan(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func (r Row) IsNull(k string) bool { return r[k] == nil }

func (r Row) Str(k string) string {
	s, _ := r[k].(string)
	return s
}

func (r Row) StrP(k string) *string {
	if s, ok := r[k].(string); ok {
		return &s
	}
	return nil
}

// Float 把 INTEGER 或 REAL 列读成 float64；NULL 为 0。
func (r Row) Float(k string) float64 {
	return toFloat(r[k])
}

func (r Row) FloatP(k string) *float64 {
	if r[k] == nil {
		return nil
	}
	return floatp(toFloat(r[k]))
}

// Int 把 INTEGER 或 REAL 列读成 int64；NULL 为 0。
func (r Row) Int(k string) int64 {
	return toInt(r[k])
}

func (r Row) IntP(k string) *int64 {
	if r[k] == nil {
		return nil
	}
	return intp(toInt(r[k]))
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}

func toInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case int:
		return int64(x)
	}
	return 0
}

func scalarFloatP(v any) *float64 {
	if v == nil {
		return nil
	}
	return floatp(toFloat(v))
}

func (d *DB) userVersion() (int64, error) {
	v, err := d.Scalar("PRAGMA user_version")
	return toInt(v), err
}

func (d *DB) setUserVersion(v int64) error {
	_, err := d.Exec(fmt.Sprintf("PRAGMA user_version=%d", v))
	return err
}

func (d *DB) meta(key string) (*string, error) {
	v, err := d.Scalar("SELECT value FROM meta WHERE key=?", key)
	if err != nil || v == nil {
		return nil, err
	}
	s := jsonText(v)
	return &s, nil
}

func (d *DB) setMeta(key, value string) error {
	_, err := d.Exec("INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)", key, value)
	return err
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

func tableColumns(db *DB, table string) (map[string]bool, error) {
	rows, err := db.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	cols := make(map[string]bool, len(rows))
	for _, r := range rows {
		cols[r.Str("name")] = true
	}
	return cols, nil
}
