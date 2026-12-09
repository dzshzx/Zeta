package host

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// orphanScript 在后台起一个清空了环境（没有 ZETA_HOST 标记）的 sh，它报出自己的进程号后换成 sleep，起它的 bash 不等它就退出，
// sleep 就成了被收养的孤儿。sleep 的标准输出和标准错误改到 /dev/null（不拖住读进程号的一方），继承下来的 fd 3 一直开着：
// 持有管道写端的进程都退出后，读的一方才读到 EOF，测试等的是这个事件。
const orphanScript = `env -i /bin/sh -c 'echo $$; exec sleep 300 >/dev/null 2>&1' &`

// waitEOF 读完 r，读到 EOF 时（写端全部关闭，即持有它的进程都退出了）返回真；waitLimit 内没读完返回假。
func waitEOF(r io.Reader) bool {
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, r)
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(waitLimit):
		return false
	}
}

func readPID(t *testing.T, r *bufio.Reader) int {
	t.Helper()
	line, err := r.ReadString('\n')
	pid, convErr := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || convErr != nil || pid <= 0 {
		t.Fatalf("没读到进程号：%q %v %v", line, err, convErr)
	}
	return pid
}

// 外部 CLI 子进程拉起的孙进程清空了环境、身上没有标记，停止时按父子关系也要认出来一起结束。
func TestExecChildKillReapsUnmarkedGrandchild(t *testing.T) {
	mark := "zeta-test-reap/" + t.Name()
	env := append(os.Environ(), "ZETA_HOST="+mark)
	c, err := startExecChild("bash", []string{"-c", `env -i /bin/sh -c 'echo $$; exec sleep 300' & wait`}, t.TempDir(), env, io.Discard, mark)
	if err != nil {
		t.Fatal(err)
	}
	out := bufio.NewReader(c.Stdout())
	grandchild := readPID(t, out)
	t.Cleanup(func() { _ = syscall.Kill(grandchild, syscall.SIGKILL) })
	if procHasMark(grandchild, mark) {
		t.Fatal("孙进程不该带标记，用例前提不成立")
	}
	if got := hostedPIDs(mark, c.PID()); !slices.Contains(got, grandchild) {
		t.Fatalf("按父子关系应认出孙进程 %d，得到 %v", grandchild, got)
	}

	c.Kill()
	if !waitEOF(out) {
		t.Fatalf("Kill 后孙进程 %d 仍持有输出管道", grandchild)
	}
	c.Wait()
}

// 守护进程是会话首进程时，后代退成孤儿、父子链断了、环境也清空了，按会话仍能认出来。
// 本进程不是会话首进程，所以以 Setsid 重新起一份测试程序（TestMain 的 proctree-leader 分支）在那边做。
func TestSessionLeaderReapsDetachedOrphan(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cmd := exec.Command(os.Args[0], "proctree-leader")
	cmd.ExtraFiles = []*os.File{w}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	if !waitEOF(r) {
		_ = cmd.Process.Kill()
		t.Fatalf("会话首进程结束后代后，孤儿仍持有管道：%s", stderr.String())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("proctree-leader 失败：%v：%s", err, stderr.String())
	}
}

// runProctreeLeader 是 TestSessionLeaderReapsDetachedOrphan 在新会话里跑的一半：起一个清空了环境的孤儿（继承 fd 3），
// 核对它已脱离父子链、不在本进程的进程组、仍在本会话，再按没有标记、没有根进程的情形结束本会话的后代。
func runProctreeLeader() int {
	fd3 := os.NewFile(3, "pipe")
	cmd := exec.Command("bash", "-c", orphanScript)
	cmd.ExtraFiles = []*os.File{fd3}
	// 起它的 bash 自成进程组（同桥接起子进程的 Setpgid），bash 退出后孤儿所在的组没有组长，按进程组也认不出，只剩会话。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.Output()
	_ = fd3.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	orphan, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	self := os.Getpid()
	_, ppid, pgrp, sid, ok := fsutil.ProcLinks(orphan)
	if !ok || ppid == self || pgrp == self || sid != self {
		fmt.Fprintf(os.Stderr, "孤儿 %d 的前提不成立：ppid=%d pgrp=%d sid=%d ok=%v\n", orphan, ppid, pgrp, sid, ok)
		_ = syscall.Kill(orphan, syscall.SIGKILL)
		return 1
	}
	if got := hostedPIDs("", 0); !slices.Contains(got, orphan) {
		fmt.Fprintf(os.Stderr, "按会话应认出孤儿 %d，得到 %v\n", orphan, got)
		_ = syscall.Kill(orphan, syscall.SIGKILL)
		return 1
	}
	signalHosted("", nil, syscall.SIGKILL)
	return 0
}

// 不是会话首进程时，本进程所在的进程组和会话不归它：只有标记和根进程能当起点，测试进程的其他子进程不受牵连。
func TestHostedPIDsNotLeaderSparesUnrelated(t *testing.T) {
	cmd := exec.Command("sleep", "300")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	if got := hostedPIDs("zeta-test-none/"+t.Name(), 0); slices.Contains(got, cmd.Process.Pid) {
		t.Fatalf("无关的子进程 %d 不该算进来：%v", cmd.Process.Pid, got)
	}
}

// findMarkedPIDs 是 /proc 中环境变量 ZETA_HOST 为 mark 的进程号（核对残留用）。
func findMarkedPIDs(mark string) []int {
	var pids []int
	for _, pid := range fsutil.ProcIDs() {
		if procHasMark(pid, mark) {
			pids = append(pids, pid)
		}
	}
	return pids
}
