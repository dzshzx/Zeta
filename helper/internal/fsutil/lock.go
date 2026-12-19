package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

type fileLockEntry struct {
	mu   sync.Mutex
	refs int
}

var fileLocks = struct {
	mu sync.Mutex
	m  map[string]*fileLockEntry
}{
	m: map[string]*fileLockEntry{},
}

func acquireProcessLock(key string) func() {
	fileLocks.mu.Lock()
	entry := fileLocks.m[key]
	if entry == nil {
		entry = &fileLockEntry{}
		fileLocks.m[key] = entry
	}
	entry.refs++
	fileLocks.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		fileLocks.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(fileLocks.m, key)
		}
		fileLocks.mu.Unlock()
	}
}

// ResolveWritePath 将目标路径解引到实际要写入的目标；若解引后仍为符号链接或父目录段存在符号链接成环，返回 ELOOP 错误。
func ResolveWritePath(path string) (string, error) {
	real := RealPath(path)
	if IsLink(real) {
		return "", &os.PathError{Op: "readlink", Path: path, Err: lockLoopErr}
	}
	if _, err := os.Lstat(real); err != nil && errors.Is(err, lockLoopErr) {
		return "", &os.PathError{Op: "readlink", Path: path, Err: lockLoopErr}
	}
	return real, nil
}

// LockFile 拿住 lockPath 这把锁（进程内互斥锁，Unix 上再加跨进程 flock），拿到前一直等，返回放开锁的回调。
// 进程内按解析符号链接后的锁文件路径键控互斥锁，避免进程内锁与跨进程文件锁割裂。锁不可重入。
// 锁要跨函数拿着、或拿锁的出错要另外报时用它，其余用 WithFileLock。
func LockFile(lockPath string) (func(), error) {
	if lockPath == "" {
		return nil, os.ErrInvalid
	}
	target, err := ResolveWritePath(lockPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return nil, err
	}
	releaseProc := acquireProcessLock(target)
	unlockFile, err := lockOSFile(target)
	if err != nil {
		releaseProc()
		return nil, err
	}
	return func() {
		unlockFile()
		releaseProc()
	}, nil
}

// WithFileLock 拿着 lockPath 这把锁（见 LockFile）运行 fn。
func WithFileLock(lockPath string, fn func() error) error {
	unlock, err := LockFile(lockPath)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}
