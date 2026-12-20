//go:build !unix && !windows

package filelock

import "os"

var lockLoopErr = os.ErrInvalid

func unlockAndClose(f *os.File) func() {
	return func() { _ = f.Close() }
}

// tryLockOSHandle 在非 Unix/Windows 平台为空操作。
func tryLockOSHandle(*os.File) error {
	return nil
}

// lockOSFile 在非 Unix/Windows 平台为空操作。
func lockOSFile(string, bool) (func(), error) {
	return func() {}, nil
}
