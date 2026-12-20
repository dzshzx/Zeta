//go:build unix

package fsutil

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// SetProcessGroupKill 将子进程置于独立进程组，取消时向整个进程组发送 SIGKILL（忽略 ESRCH），并设置 WaitDelay。
func SetProcessGroupKill(cmd *exec.Cmd, waitDelay time.Duration) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
	cmd.WaitDelay = waitDelay
}
