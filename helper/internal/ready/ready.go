// Package ready 用启动者单独传给子进程的管道报告就绪，避开登录脚本的标准输出。
package ready

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const marker = "ZETA_READY_FD"

// Take 在启动其他程序前取走通知管道。手动启动时无须通知。
func Take() (func(), error) {
	spec := os.Getenv(marker)
	if spec == "" {
		return func() {}, nil
	}
	_ = os.Unsetenv(marker)
	var parentFD int
	var inode uint64
	if n, err := fmt.Sscanf(spec, "%d:%d", &parentFD, &inode); err != nil || n != 2 || parentFD < 0 {
		return nil, fmt.Errorf("无效的就绪管道标识")
	}
	var w *os.File
	if samePipe(3, inode) {
		syscall.CloseOnExec(3)
		w = os.NewFile(3, "ready")
	} else {
		// 登录脚本可以重定向描述符 3。只重开启动者仍持有的原管道，绝不向被替换的文件写入。
		var err error
		w, err = os.OpenFile(fmt.Sprintf("/proc/%d/fd/%d", os.Getppid(), parentFD), os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return nil, err
		}
		if !samePipe(int(w.Fd()), inode) {
			_ = w.Close()
			return nil, fmt.Errorf("就绪管道已被替换")
		}
	}
	return func() { _, _ = w.Write([]byte{1}); _ = w.Close() }, nil
}

func samePipe(fd int, inode uint64) bool {
	var st syscall.Stat_t
	return syscall.Fstat(fd, &st) == nil && st.Mode&syscall.S_IFMT == syscall.S_IFIFO && st.Ino == inode
}

// Start 等待本次启动的子进程就绪，返回它的退出结果通道。
// 就绪前退出（包括正常退出）返回 ExitError，由调用方区分抢锁落败和启动失败。
func Start(cmd *exec.Cmd, deadline time.Time) (<-chan error, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	defer w.Close()
	if err := r.SetReadDeadline(deadline); err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{w}
	var st syscall.Stat_t
	if err := syscall.Fstat(int(w.Fd()), &st); err != nil {
		return nil, err
	}
	cmd.Env = append(cmd.Environ(), fmt.Sprintf("%s=%d:%d", marker, w.Fd(), st.Ino))
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	exited := reap(cmd, w)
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
		_ = r.Close()
		<-exited
		return nil, os.ErrDeadlineExceeded
	}
}

// 父进程和子进程使用同一管道，退出标记一定排在子进程已写出的就绪字节之后。
// 即使登录脚本的后台任务还持有写端，也不必等 EOF。
func reap(cmd *exec.Cmd, w *os.File) <-chan error {
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_, _ = w.Write([]byte{0})
		exited <- err
	}()
	return exited
}
