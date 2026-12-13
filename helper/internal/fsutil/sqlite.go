package fsutil

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	sqliteBinOnce sync.Once
	sqliteBinPath string
)

// SQLite3Path 返回宿主机 PATH 中的 sqlite3 可执行文件路径，不存在时为空串。
func SQLite3Path() string {
	sqliteBinOnce.Do(func() {
		if p, err := exec.LookPath("sqlite3"); err == nil {
			sqliteBinPath = p
		}
	})
	return sqliteBinPath
}

// QuoteSQL 对 SQL 单引号字面量内容做转义。
func QuoteSQL(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// QuerySQLiteJSON 以只读 JSON 模式执行查询，返回裁剪后的原始字节；工具不可用或执行失败时 ok 为假。
func QuerySQLiteJSON(dbPath, query string) ([]byte, bool) {
	sqliteBin := SQLite3Path()
	if sqliteBin == "" {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, sqliteBin, "-readonly", "-json", dbPath, query).Output()
	if err != nil {
		return nil, false
	}
	return bytes.TrimSpace(out), true
}

// ExecSQLite 以最佳努力模式在已存在的 SQLite 文件上执行写语句；文件不存在或无 sqlite3 时跳过。
func ExecSQLite(dbPath, sql string) {
	st, err := os.Stat(dbPath)
	if err != nil || st.IsDir() {
		return
	}
	sqliteBin := SQLite3Path()
	if sqliteBin == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sqliteBin, dbPath)
	cmd.Stdin = strings.NewReader(".bail off\n" + sql + "\n")
	_ = cmd.Run()
}
