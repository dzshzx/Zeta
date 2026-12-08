//go:build !unix

package fsutil

import "os"

func fileStatInode(os.FileInfo) uint64 { return 0 }
