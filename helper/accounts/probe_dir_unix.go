//go:build unix

package accounts

import (
	"os"
	"syscall"
)

func probeDirOwnedBySelf(fi os.FileInfo) bool {
	sys, ok := fi.Sys().(*syscall.Stat_t)
	return ok && sys != nil && int(sys.Uid) == os.Getuid()
}
