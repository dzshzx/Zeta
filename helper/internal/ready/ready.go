// Package ready 用启动者单独传给子进程的管道报告就绪，避开登录脚本的标准输出。
package ready

import (
	"os"
	"os/exec"
	"time"
)

const marker = "ZETA_READY_FD"

// Take 在启动其他程序前取走通知管道。手动启动时无须通知。
func Take() func() {
	if os.Getenv(marker) != "3" {
		return func() {}
	}
	_ = os.Unsetenv(marker)
	w := os.NewFile(3, "ready")
	return func() {
		_, _ = w.Write([]byte{1})
		_ = w.Close()
	}
}

// Start 等待本次启动的子进程就绪，返回它的退出结果通道。
// 就绪前退出（包括正常退出）返回 ExitError，由调用方区分抢锁落败和启动失败。
func Start(cmd *exec.Cmd, deadline time.Time) (<-chan error, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if err := r.SetReadDeadline(deadline); err != nil {
		_ = w.Close()
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{w}
	cmd.Env = append(cmd.Environ(), marker+"=3")
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
		// 登录脚本的后台任务可能还持有写端，不能只等 EOF。
		_ = r.Close()
	}()
	var b [1]byte
	if n, _ := r.Read(b[:]); n == 1 && b[0] == 1 {
		return exited, nil
	}
	select {
	case err := <-exited:
		if err == nil {
			err = &exec.ExitError{ProcessState: cmd.ProcessState}
		}
		return nil, err
	case <-time.After(time.Until(deadline)):
		_ = cmd.Process.Kill()
		<-exited
		return nil, os.ErrDeadlineExceeded
	}
}
