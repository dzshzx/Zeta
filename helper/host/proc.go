package host

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

// BridgeFunc 是进程内桥接（如 agy / codex）的运行入口。
// 实现方从 stdin 读取 stream-json 请求，向 stdout 写出 stream-json 事件，将诊断日志写入 stderr，并返回退出码。
type BridgeFunc func(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int

// childProc 统一封装外部 CLI 子进程与进程内桥接的生命周期操作。
type childProc interface {
	PID() int
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Wait() int
	Terminate()
	Kill()
}

// execChild 托管一个外部可执行程序子进程（如 claude 或 fake-claude.sh）。
type execChild struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	mark   string // ZETA_HOST=<name>/<key>
}

func startExecChild(bin string, args []string, cwd string, env []string, errLog io.Writer, mark string) (*execChild, error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stderr = errLog
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	return &execChild{cmd: cmd, stdin: stdin, stdout: stdout, mark: mark}, nil
}

func (c *execChild) PID() int              { return c.cmd.Process.Pid }
func (c *execChild) Stdin() io.WriteCloser { return c.stdin }
func (c *execChild) Stdout() io.ReadCloser { return c.stdout }

func (c *execChild) Wait() int {
	return exitCode(c.cmd.Wait())
}

func (c *execChild) Terminate() { c.signalAll(syscall.SIGTERM) }
func (c *execChild) Kill()      { c.signalAll(syscall.SIGKILL) }

func (c *execChild) signalAll(sig syscall.Signal) {
	pids := map[int]bool{c.cmd.Process.Pid: true}
	for _, p := range findMarkedPIDs(c.mark) {
		pids[p] = true
	}
	self := os.Getpid()
	for p := range pids {
		if p > 0 && p != self {
			_ = syscall.Kill(p, sig)
		}
	}
}

// findMarkedPIDs 扫描 /proc 中环境变量包含 ZETA_HOST=<mark> 的进程号。
func findMarkedPIDs(mark string) []int {
	if mark == "" {
		return nil
	}
	needle := []byte("ZETA_HOST=" + mark)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if procHasEnv(pid, needle) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func procHasEnv(pid int, needle []byte) bool {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
	if err != nil {
		return false
	}
	for _, entry := range bytes.Split(data, []byte{0}) {
		if bytes.Equal(entry, needle) {
			return true
		}
	}
	return false
}

// bridgeChild 在 host-run 进程内直接运行桥接函数，不 fork 子进程。
type bridgeChild struct {
	stdinW  *io.PipeWriter
	stdoutR *io.PipeReader
	cancel  context.CancelFunc
	done    chan int
	once    sync.Once
	code    int
}

func startBridgeChild(fn BridgeFunc, args []string, errLog io.Writer) *bridgeChild {
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	bc := &bridgeChild{
		stdinW:  stdinW,
		stdoutR: stdoutR,
		cancel:  cancel,
		done:    make(chan int, 1),
	}
	go func() {
		defer stdoutW.Close()
		defer stdinR.Close()
		code := fn(ctx, args, stdinR, stdoutW, errLog)
		bc.done <- code
	}()
	return bc
}

func (b *bridgeChild) PID() int              { return os.Getpid() }
func (b *bridgeChild) Stdin() io.WriteCloser { return b.stdinW }
func (b *bridgeChild) Stdout() io.ReadCloser { return b.stdoutR }

func (b *bridgeChild) Wait() int {
	b.once.Do(func() {
		b.code = <-b.done
	})
	return b.code
}

func (b *bridgeChild) Terminate() { b.cancel() }
func (b *bridgeChild) Kill()      { b.cancel(); _ = b.stdinW.Close() }

// checkDirError 用于在启动前验证工作目录可进入。
func checkWorkDir(cwd string) error {
	fi, err := os.Stat(cwd)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New("工作目录不是目录：" + cwd)
	}
	return nil
}
