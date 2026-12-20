//go:build !unix && !windows

package filelock

import "os"

var lockLoopErr = os.ErrInvalid

func unlockAndClose(f *os.File) func() {
	return func() { _ = f.Close() }
}

// openLockFile 打开或创建锁文件。
func openLockFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

// tryLockOSHandle 在非 Unix/Windows 平台为空操作。
func tryLockOSHandle(*os.File) error {
	return nil
}

// lockOSFile 在非 Unix/Windows 平台为空操作。
func lockOSFile(string, bool) (func(), error) {
	return func() {}, nil
}
