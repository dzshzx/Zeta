//go:build windows

package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

var lockLoopErr = os.ErrInvalid

func unlockAndClose(f *os.File) func() {
	return func() {
		var unlockOv windows.Overlapped
		_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, ^uint32(0), ^uint32(0), &unlockOv)
		_ = f.Close()
	}
}

// tryLockOSHandle 在已打开的文件句柄上非阻塞尝试经 LockFileEx 加跨进程独占字节范围锁。
func tryLockOSHandle(f *os.File) error {
	var ov windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		^uint32(0),
		^uint32(0),
		&ov,
	)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return ErrBusy
	}
	return err
}

// openLockFile 打开或创建锁文件。
func openLockFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

// lockOSFile 打开 path 并经 LockFileEx 加跨进程独占字节范围锁；blocking 为 false 且被占用时返回 ErrBusy。
func lockOSFile(path string, blocking bool) (func(), error) {
	f, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	if blocking {
		var ov windows.Overlapped
		err = windows.LockFileEx(
			windows.Handle(f.Fd()),
			windows.LOCKFILE_EXCLUSIVE_LOCK,
			0,
			^uint32(0),
			^uint32(0),
			&ov,
		)
	} else {
		err = tryLockOSHandle(f)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return unlockAndClose(f), nil
}
