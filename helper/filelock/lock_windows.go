//go:build windows

package filelock

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

var lockLoopErr = os.ErrInvalid

// lockOSFile 打开 path 并经 LockFileEx 加跨进程独占字节范围锁，返回解锁并关闭文件的回调。
func lockOSFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	var ov windows.Overlapped
	if err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK,
		0,
		^uint32(0),
		^uint32(0),
		&ov,
	); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		var unlockOv windows.Overlapped
		_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, ^uint32(0), ^uint32(0), &unlockOv)
		_ = f.Close()
	}, nil
}

// tryLockOSFile 非阻塞打开 path 并尝试经 LockFileEx 加跨进程独占字节范围锁；
// 若锁被其他进程持有则返回 ErrBusy。
func tryLockOSFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	var ov windows.Overlapped
	if err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		^uint32(0),
		^uint32(0),
		&ov,
	); err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() {
		var unlockOv windows.Overlapped
		_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, ^uint32(0), ^uint32(0), &unlockOv)
		_ = f.Close()
	}, nil
}
