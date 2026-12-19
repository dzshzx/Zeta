//go:build !unix

package fsutil

import "os"

var lockLoopErr = os.ErrInvalid

// lockOSFile 在非 Unix 平台为空操作。
func lockOSFile(string) (func(), error) {
	return func() {}, nil
}
