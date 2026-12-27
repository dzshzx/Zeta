//go:build !unix

package accounts

import "os"

func probeDirOwnedBySelf(os.FileInfo) bool { return true }
