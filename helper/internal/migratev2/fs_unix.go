//go:build !windows

package migratev2

import "os"

func renameStaged(oldpath, newpath string) error {
	return os.Rename(oldpath, newpath)
}

func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = handle.Sync()
	if closeErr := handle.Close(); err == nil {
		err = closeErr
	}
	return err
}
