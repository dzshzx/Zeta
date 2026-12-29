//go:build unix

package fsutil

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

func setKillConfig(cmd *exec.Cmd, attr *syscall.SysProcAttr, waitDelay time.Duration) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = attr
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

// SetProcessGroupKill 将子进程置于独立进程组，取消时向整个进程组发送 SIGKILL（忽略 ESRCH），并设置 WaitDelay。
// 注意：Unix 平台会设置 cmd.Cancel，因此 cmd 必须由 exec.CommandContext 创建（无 context 的 exec.Command 会在 Start 时报错）。
func SetProcessGroupKill(cmd *exec.Cmd, waitDelay time.Duration) {
	setKillConfig(cmd, &syscall.SysProcAttr{Setpgid: true}, waitDelay)
}

// SetDetachedSessionKill 将子进程置于新会话（Setsid，脱离控制终端 /dev/tty 且 pgid == pid），
// 取消时向整个进程组发送 SIGKILL（忽略 ESRCH），并设置 WaitDelay。
// 注意：Unix 平台会设置 cmd.Cancel，因此 cmd 必须由 exec.CommandContext 创建。
func SetDetachedSessionKill(cmd *exec.Cmd, waitDelay time.Duration) {
	setKillConfig(cmd, &syscall.SysProcAttr{Setsid: true}, waitDelay)
}
