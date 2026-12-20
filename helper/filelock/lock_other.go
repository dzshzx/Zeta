//go:build !unix && !windows

package filelock

import "os"

var lockLoopErr = os.ErrInvalid

// lockOSFile 在非 Unix/Windows 平台为空操作。
func lockOSFile(string) (func(), error) {
	return func() {}, nil
}

// tryLockOSFile 在非 Unix/Windows 平台为空操作。
func tryLockOSFile(string) (func(), error) {
	return func() {}, nil
}
