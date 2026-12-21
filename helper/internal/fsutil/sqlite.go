package fsutil

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	sqliteBinOnce        sync.Once
	sqliteBinPath        string
	sqliteURIPathEscaper = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")
)

// SQLiteFileURI 将本地或 Windows UNC 文件路径转义为 SQLite file: URI，并可选附加查询参数（不带前导 '?'）。
func SQLiteFileURI(path, query string) string {
	escaped := sqliteURIPathEscaper.Replace(filepath.ToSlash(path))
	// Windows UNC 路径（//server/share/...）需显式使用空 authority（file:////server/share/...）。
	prefix := "file:"
	if strings.HasPrefix(escaped, "//") && !strings.HasPrefix(escaped, "///") {
		prefix = "file://"
	}
	if query = strings.TrimPrefix(query, "?"); query != "" {
		return prefix + escaped + "?" + query
	}
	return prefix + escaped
}

// SQLite3Path 返回宿主机 PATH 中的 sqlite3 可执行文件路径，不存在时为空串。
func SQLite3Path() string {
	sqliteBinOnce.Do(func() {
		if p, err := exec.LookPath("sqlite3"); err == nil {
			sqliteBinPath = p
		}
	})
	return sqliteBinPath
}

// QuoteSQL 清理可能破坏 sqlite3 CLI 逐行解析的 NUL 与换行控制字符，并对单引号做 SQL 字面量转义。
func QuoteSQL(s string) string {
	s = strings.NewReplacer("\x00", "", "\r", " ", "\n", " ").Replace(s)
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
	out, err := exec.CommandContext(ctx, sqliteBin, "-cmd", ".timeout 3000", "-readonly", "-json", dbPath, query).Output()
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
	cmd.Stdin = strings.NewReader(".bail off\n.timeout 3000\n" + sql + "\n")
	_ = cmd.Run()
}
