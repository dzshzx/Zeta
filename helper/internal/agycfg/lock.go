package agycfg

import (
	"cmp"
	"path/filepath"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// SettingsLockPath 返回家目录 home 下 Antigravity settings.json 读-改-写共享锁文件路径。
// 与 accounts/agy 的状态锁与模型目录缓存共用 ~/.local/state/zeta-agy-accounts 目录，避免在 ~/.gemini/antigravity-cli 中残留额外文件。
func SettingsLockPath(home string) string {
	return filepath.Join(cmp.Or(home, "/"), ".local", "state", "zeta-agy-accounts", "settings.lock")
}

// WithSettingsLock 在同一把共享文件锁（同进程互斥锁 + 跨进程 flock）下串行执行 fn，
// 保护 Antigravity settings.json 的并发读-改-写不互相覆盖。
func WithSettingsLock(home string, fn func() error) error {
	return fsutil.WithFileLock(SettingsLockPath(home), fn)
}
