package fsutil

import "github.com/dzshzx/Zeta/helper/filelock"

// ResolveWritePath 将目标路径解引到实际要写入的目标；若解引后仍为符号链接或父目录段存在符号链接成环，返回错误。
func ResolveWritePath(path string) (string, error) {
	return filelock.ResolveWritePath(path)
}

// LockFile 拿住 lockPath 这把锁（进程内互斥锁 + 跨进程文件锁），拿到前一直等，返回放开锁的回调。
// 实际实现位于公共包 helper/filelock，保留本转发以兼容 helper/internal/fsutil 调用方。
func LockFile(lockPath string) (func(), error) {
	return filelock.LockFile(lockPath)
}

// WithFileLock 拿着 lockPath 这把锁（见 LockFile）运行 fn。
func WithFileLock(lockPath string, fn func() error) error {
	return filelock.WithFileLock(lockPath, fn)
}
