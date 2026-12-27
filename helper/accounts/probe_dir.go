package accounts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const quotaProbeRelDir = ".cache/zeta-quota-probe"

// EnsureQuotaProbeDir 返回额度探测子进程使用的专用空工作目录（默认 <home>/.cache/zeta-quota-probe，权限 0700），
// 避免在 /tmp 根目录拉起 CLI（如 agy / codex）时连带触发 MCP 服务（如 codebase-memory-mcp）的
// daemon.workspace.skipped (/tmp) 噪声，也不在宿主家目录或工作区残留文件。
// 若 home 不可用、目标路径不是归属当前用户的真目录（如符号链接或普通文件）或创建失败，则回退到按 UID 隔离的临时子目录；
// 所有安全候选目录均不可用时最终回退到 os.TempDir()。
func EnsureQuotaProbeDir(home string) string {
	if clean := validProbeHome(home); clean != "" {
		dir := filepath.Join(clean, quotaProbeRelDir)
		if ensurePrivateProbeDir(dir) {
			return dir
		}
	}
	fallback := filepath.Join(os.TempDir(), fmt.Sprintf("zeta-quota-probe-%d", os.Getuid()))
	if ensurePrivateProbeDir(fallback) {
		return fallback
	}
	return os.TempDir()
}

func validProbeHome(home string) string {
	trimmed := strings.TrimSpace(home)
	if trimmed == "" || !filepath.IsAbs(trimmed) {
		return ""
	}
	clean := filepath.Clean(trimmed)
	if clean == "/" || clean == filepath.Clean(os.TempDir()) {
		return ""
	}
	fi, err := os.Stat(clean)
	if err != nil || !fi.IsDir() {
		return ""
	}
	if realHome, err := filepath.EvalSymlinks(clean); err == nil {
		if realTmp, err := filepath.EvalSymlinks(os.TempDir()); err == nil && realHome == realTmp {
			return ""
		}
	}
	return clean
}

func ensurePrivateProbeDir(dir string) bool {
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if mkErr := os.MkdirAll(filepath.Dir(dir), 0o700); mkErr != nil {
			return false
		}
		if mkErr := os.Mkdir(dir, 0o700); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
			return false
		}
		fi, err = os.Lstat(dir)
	}
	if err != nil || !isSafePrivateProbeDir(fi) {
		return false
	}
	if perm := fi.Mode().Perm(); perm&0o077 != 0 || perm&0o500 != 0o500 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return false
		}
		fi, err = os.Lstat(dir)
		if err != nil || !isSafePrivateProbeDir(fi) || fi.Mode().Perm()&0o077 != 0 || fi.Mode().Perm()&0o500 != 0o500 {
			return false
		}
	}
	return true
}

func isSafePrivateProbeDir(fi os.FileInfo) bool {
	return fi.Mode().IsDir() && probeDirOwnedBySelf(fi)
}
