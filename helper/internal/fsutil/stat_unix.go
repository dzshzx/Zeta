//go:build unix

package fsutil

import (
	"os"
	"syscall"
)

const nonblock = syscall.O_NONBLOCK

func fileStatInode(fi os.FileInfo) uint64 {
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok && sys != nil {
		return sys.Ino
	}
	return 0
}
