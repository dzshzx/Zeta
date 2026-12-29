//go:build !unix

package fsutil

import (
	"os/exec"
	"time"
)

// SetProcessGroupKill 在非 Unix 平台仅设置 WaitDelay（进程组 SIGKILL 仅 Unix 支持）。
// 为保持跨平台契约一致，cmd 应由 exec.CommandContext 创建。
func SetProcessGroupKill(cmd *exec.Cmd, waitDelay time.Duration) {
	if cmd == nil {
		return
	}
	cmd.WaitDelay = waitDelay
}

// SetDetachedSessionKill 在非 Unix 平台退化为 SetProcessGroupKill。
func SetDetachedSessionKill(cmd *exec.Cmd, waitDelay time.Duration) {
	SetProcessGroupKill(cmd, waitDelay)
}
