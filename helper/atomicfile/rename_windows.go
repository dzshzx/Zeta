//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// windowsRenameBackoffs 是 Windows 重命名遇短暂句柄占用（杀软/索引器）时的有界退避序列（共 8 次尝试，最长 450ms）。
var windowsRenameBackoffs = []time.Duration{
	10 * time.Millisecond,
	20 * time.Millisecond,
	40 * time.Millisecond,
	80 * time.Millisecond,
	100 * time.Millisecond,
	100 * time.Millisecond,
	100 * time.Millisecond,
}

func isTransientWindowsRenameErr(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func renameFile(oldpath, newpath string) error {
	return renameWithRetry(oldpath, newpath, os.Rename, isTransientWindowsRenameErr, windowsRenameBackoffs, time.Sleep)
}
