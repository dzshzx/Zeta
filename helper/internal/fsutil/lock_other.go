//go:build !unix

package fsutil

import "os"

var lockLoopErr = os.ErrInvalid

// LockOSFile 在非 Unix 平台为空操作。
func LockOSFile(string) (func(), error) {
	return func() {}, nil
}
