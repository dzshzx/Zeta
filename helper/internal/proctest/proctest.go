// Package proctest 让测试程序自己扮别的程序：起进程、等它就绪、等它退出。只给测试用。
package proctest

import (
	"bufio"
	"io"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// Link 把测试程序自己链接成临时目录下名为 name 的程序（进程名取文件名），返回它的路径。
func Link(t testing.TB, name string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	if err := fsutil.LinkExecutable(bin); err != nil {
		t.Fatal(err)
	}
	return bin
}

// Start 起 cmd，等它在标准输出写出一行 ready 才返回；测试结束时按 PID 结束它。返回 PID 和它的标准输入。
// cmd.Start 返回时子进程的 exec 可能还没做完，/proc/<pid>/environ 会读成空内容而不报错，所以要等它自己报 ready。
func Start(t testing.TB, cmd *exec.Cmd) (int, io.Closer) {
	t.Helper()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	if line, err := bufio.NewReader(stdout).ReadString('\n'); line != "ready\n" {
		t.Fatalf("%s 没报 ready：%q %v", cmd.Path, line, err)
	}
	return cmd.Process.Pid, stdin
}

// WaitExit 等进程 pid 退出（还没被收尸也算），10 秒内没退出就报错。
func WaitExit(t testing.TB, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, state, ok := fsutil.ProcStat(pid); !ok || state == 'Z' {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("进程 %d 没退出", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
