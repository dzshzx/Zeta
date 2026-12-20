//go:build unix

package filelock

import (
	"errors"
	"os"
	"syscall"
)

var lockLoopErr = syscall.ELOOP

func flockRetry(f *os.File, how int) error {
	var err error
	for {
		err = syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func unlockAndClose(f *os.File) func() {
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
}

// tryLockOSHandle 在已打开的文件句柄上非阻塞尝试加跨进程独占 flock（处理 EINTR 重试）。
func tryLockOSHandle(f *os.File) error {
	err := flockRetry(f, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return ErrBusy
	}
	return err
}

// lockOSFile 打开 path 并加跨进程独占 flock（处理 EINTR 重试）；blocking 为 false 且被占用时返回 ErrBusy。
func lockOSFile(path string, blocking bool) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if blocking {
		err = flockRetry(f, syscall.LOCK_EX)
	} else {
		err = tryLockOSHandle(f)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return unlockAndClose(f), nil
}
