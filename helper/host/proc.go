package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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
	root   hostRoot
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
	start, _ := fsutil.ProcStart(cmd.Process.Pid)
	return &execChild{cmd: cmd, stdin: stdin, stdout: stdout, mark: mark, root: hostRoot{proc: cmd.Process, start: start}}, nil
}

func (c *execChild) PID() int              { return c.cmd.Process.Pid }
func (c *execChild) Stdin() io.WriteCloser { return c.stdin }
func (c *execChild) Stdout() io.ReadCloser { return c.stdout }

func (c *execChild) Wait() int {
	return exitCode(c.cmd.Wait())
}

func (c *execChild) Terminate() {
	signalHosted(c.mark, &c.root, syscall.SIGTERM)
}

func (c *execChild) Kill() {
	signalHosted(c.mark, &c.root, syscall.SIGKILL)
}

// bridgeChild 在 host-run 进程内直接运行桥接函数，不 fork 子进程。
type bridgeChild struct {
	stdinW  *io.PipeWriter
	stdoutR *io.PipeReader
	cancel  context.CancelFunc
	mark    string
	done    chan int
	once    sync.Once
	code    int
}

func startBridgeChild(fn BridgeFunc, args []string, errLog io.Writer, mark string) *bridgeChild {
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	bc := &bridgeChild{
		stdinW:  stdinW,
		stdoutR: stdoutR,
		cancel:  cancel,
		mark:    mark,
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

func (b *bridgeChild) Terminate() {
	b.cancel()
	signalHosted(b.mark, nil, syscall.SIGTERM)
}

func (b *bridgeChild) Kill() {
	b.cancel()
	_ = b.stdinW.Close()
	signalHosted(b.mark, nil, syscall.SIGKILL)
}

// ErrNoWorkDir 表示工作目录进不去：不存在、不是目录或没有进入权限。Manager.Start 在起 host-run 之前查，
// 返回的错误包着它，对话（helper/conv）据此给出「去哪改工作目录」的提示，而不是笼统的启动失败。
var ErrNoWorkDir = errors.New("进不去工作目录")

// checkWorkDir 检查 cwd 能不能进入（同 chdir 的要求：是目录、当前用户有搜索权限），进不去时返回包着 ErrNoWorkDir 的错误。
func checkWorkDir(cwd string) error {
	fi, err := os.Stat(cwd)
	if err == nil && !fi.IsDir() {
		err = errors.New("不是目录")
	}
	if err == nil {
		err = syscall.Access(cwd, 1) // X_OK
	}
	if err != nil {
		return fmt.Errorf("%w %s: %w", ErrNoWorkDir, cwd, err)
	}
	return nil
}
