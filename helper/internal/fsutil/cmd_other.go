//go:build !unix

package fsutil

import (
	"os/exec"
	"time"
)

// SetProcessGroupKill 在非 Unix 平台仅设置 WaitDelay（进程组 SIGKILL 仅 Unix 支持）。
func SetProcessGroupKill(cmd *exec.Cmd, waitDelay time.Duration) {
	if cmd == nil {
		return
	}
	cmd.WaitDelay = waitDelay
}
