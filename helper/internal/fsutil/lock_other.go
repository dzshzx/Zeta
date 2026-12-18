//go:build !unix

package fsutil

import "os"

var lockLoopErr = os.ErrInvalid

func lockOSFile(string) (func(), error) {
	return func() {}, nil
}
