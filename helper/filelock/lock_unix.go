//go:build unix

package filelock

import (
	"errors"
	"os"
	"syscall"
)

var lockLoopErr = syscall.ELOOP

// lockOSFile 打开 path 并加跨进程独占 flock（处理 EINTR 重试），返回解锁并关闭文件的回调。
func lockOSFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
