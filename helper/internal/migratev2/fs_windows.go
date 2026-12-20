//go:build windows

package migratev2

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// windowsRenameBackoffs 与 helper/atomicfile 保持一致：遇杀软/索引器短暂占住句柄时做有界退避重试。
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

func renameStaged(oldpath, newpath string) error {
	err := os.Rename(oldpath, newpath)
	if err == nil || !isTransientWindowsRenameErr(err) {
		return err
	}
	for _, d := range windowsRenameBackoffs {
		time.Sleep(d)
		err = os.Rename(oldpath, newpath)
		if err == nil || !isTransientWindowsRenameErr(err) {
			return err
		}
	}
	return err
}

func syncDir(string) error {
	return nil
}
