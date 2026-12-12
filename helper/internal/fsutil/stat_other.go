//go:build !unix

package fsutil

import "os"

const nonblock = 0

func fileStatInode(os.FileInfo) uint64 { return 0 }
