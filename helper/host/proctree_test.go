package host

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
// 超时返回后读的 goroutine 还挂在 r 上，调用方结束写端的持有者（或关掉 r）后它才退出。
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

func readPID(r *bufio.Reader) (pid int, line string, ok bool) {
	line, err := r.ReadString('\n')
	pid, convErr := strconv.Atoi(strings.TrimSpace(line))
	return pid, line, err == nil && convErr == nil && pid > 0
}

func TestBridgeChildKillReapsUnmarkedGrandchild(t *testing.T) {
	mark := "zeta-test-reap/" + t.Name()
	cmd := exec.Command("bash", "-c", `env -i /bin/sh -c 'echo $$; exec sleep 300' & wait`)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "ZETA_HOST="+mark)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	start, _ := fsutil.ProcStart(cmd.Process.Pid)
	root := hostRoot{proc: cmd.Process, start: start}
	t.Cleanup(func() {
		signalHosted(mark, &root, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	out := bufio.NewReader(stdout)
	grandchild, line, ok := readPID(out)
	if !ok {
		t.Fatalf("没读到孙进程的进程号：%q", line)
	}
	t.Cleanup(func() { _ = syscall.Kill(grandchild, syscall.SIGKILL) })
	if procHasMark(grandchild, mark) {
		t.Fatal("孙进程不该带标记，用例前提不成立")
	}
	if got := hostedPIDs(mark, cmd.Process.Pid, root.start); !slices.Contains(got, grandchild) {
		t.Fatalf("按父子关系应认出孙进程 %d，得到 %v", grandchild, got)
	}
	if got := hostedPIDs(mark, cmd.Process.Pid, root.start+"0"); slices.Contains(got, grandchild) {
		t.Fatalf("根进程启动时刻对不上时不该拿它当起点，得到 %v", got)
	}

	signalHosted(mark, &root, syscall.SIGKILL)
	if !waitEOF(out) {
		t.Fatalf("Kill 后孙进程 %d 仍持有输出管道", grandchild)
	}
}

// 守护进程自己开了新会话（detachSession）后，后代退成孤儿、父子链断了、环境也清空了，按会话仍能认出来；
// 开会话之前就由它拉起的后台进程（登录 shell 读 profile 时用 & 起的）留在原来的会话里，不算后代。
// 本进程不能改自己的会话，所以重新起一份测试程序（TestMain 的 proctree-leader 分支）在那边做，它先报出孤儿的进程号，
// 这边据此在失败时也能把孤儿结束掉。
func TestSessionLeaderReapsDetachedOrphan(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cmd := exec.Command(os.Args[0], "proctree-leader")
	cmd.ExtraFiles = []*os.File{w}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	orphan, line, ok := readPID(bufio.NewReader(stdout))
	if ok {
		t.Cleanup(func() { _ = syscall.Kill(orphan, syscall.SIGKILL) })
	}
	if !ok || !waitEOF(r) {
		if ok {
			_ = syscall.Kill(orphan, syscall.SIGKILL)
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("孤儿没被结束（进程号行 %q）：%s", line, stderr.String())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("proctree-leader 失败：%v：%s", err, stderr.String())
	}
}

// runProctreeLeader 是 TestSessionLeaderReapsDetachedOrphan 在另一个进程里跑的一半：先起一个「profile 后台进程」，
// 再开新会话，起一个清空了环境的孤儿（继承 fd 3）并把它的进程号写到标准输出；核对孤儿已脱离父子链、不在本进程的进程组、
// 仍在本会话，按没有标记、没有根进程的情形认后代：认出孤儿、不认 profile 后台进程，最后结束本会话的后代。
func runProctreeLeader() int {
	fd3 := os.NewFile(3, "pipe")
	profileJob := exec.Command("sleep", "300")
	if err := profileJob.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		_ = profileJob.Process.Kill()
		_ = profileJob.Wait()
	}()
	detachSession()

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
	fmt.Println(orphan)
	self := os.Getpid()
	_, ppid, pgrp, sid, ok := fsutil.ProcLinks(orphan)
	if !ok || ppid == self || pgrp == self || sid != self {
		fmt.Fprintf(os.Stderr, "孤儿 %d 的前提不成立：ppid=%d pgrp=%d sid=%d ok=%v\n", orphan, ppid, pgrp, sid, ok)
		return 1
	}
	got := hostedPIDs("", 0, "")
	if !slices.Contains(got, orphan) {
		fmt.Fprintf(os.Stderr, "按会话应认出孤儿 %d，得到 %v\n", orphan, got)
		return 1
	}
	if slices.Contains(got, profileJob.Process.Pid) {
		fmt.Fprintf(os.Stderr, "开会话之前拉起的后台进程 %d 不该算进来，得到 %v\n", profileJob.Process.Pid, got)
		return 1
	}
	signalHosted("", nil, syscall.SIGKILL)
	return 0
}

func TestHostedPIDsNotLeaderSparesUnrelated(t *testing.T) {
	cmd := exec.Command("sleep", "300")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	if got := hostedPIDs("zeta-test-none/"+t.Name(), 0, ""); slices.Contains(got, cmd.Process.Pid) {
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

func TestAbortedDaemonReapsStartedCLI(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	idle, release, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	defer release.Close()
	cmd := exec.Command("bash", "-c", `/bin/sh -c 'echo $$; read -r line <&3' & wait`)
	cmd.ExtraFiles = []*os.File{idle}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	_ = w.Close()
	if err := r.SetReadDeadline(time.Now().Add(waitLimit)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(r)
	_, _, ok := readPID(br)
	if !ok {
		t.Fatal("未收到 CLI 就绪通知")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	killAbortedSession(cmd.Process.Pid)
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("启动失败后 CLI 仍持有管道：%v", err)
	}
}

// 在托管的对话里拉起的 agy 共享 server 带着同一个 ZETA_HOST，但它和它替别的对话执行的命令都不算后代；
// 带着标记的别的进程照算。
func TestHostedPIDsSpareSharedServices(t *testing.T) {
	mark := "zeta-test/" + t.Name()
	// agy 数据目录是指向别的名字的符号链接时，fd 目标是解析后的路径，目录名不是 antigravity-cli
	lock := filepath.Join(t.TempDir(), "agy-data", "daemon", "cli-server.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		t.Fatal(err)
	}
	// start 用 sh 跑 script，命令行显示为 argv；服务替别的对话起的命令号码由 script 打印出来。setsid 时服务自成会话
	start := func(setsid bool, script string, argv ...string) (server, child int) {
		cmd := exec.Command("/bin/sh", append([]string{"-c", script}, argv[1:]...)...)
		cmd.Args[0] = argv[0]
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: setsid}
		cmd.Env = append(os.Environ(), "ZETA_HOST="+mark, "LOCK="+lock)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if setsid { // 自成会话也自成进程组，连同它起的、被收养的一起结束
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		})
		if script == "exec sleep 300" {
			return cmd.Process.Pid, 0
		}
		child, line, ok := readPID(bufio.NewReader(out))
		if !ok {
			t.Fatalf("读子进程号失败：%q", line)
		}
		t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
		return cmd.Process.Pid, child
	}
	// agy server 持有锁，替别的对话起的命令不持锁；Codex 常驻后台服务按命令行认
	agy, agyChild := start(false, `exec 9>>"$LOCK"; sleep 300 9>&- >/dev/null & echo $!; wait`, "/opt/agy/agy")
	codex, codexChild := start(false, `sleep 300 >/dev/null & echo $!; wait`, "/opt/codex/codex", "app-server", "--managed-daemon")
	// 自成会话的服务替对话起的后台命令，中间那层 shell 退出后被收养，只剩会话还连着
	daemon, orphan := start(true, `(sleep 300 >/dev/null & echo $!); sleep 300 >/dev/null & wait`, "/opt/codex/codex", "app-server", "--managed-daemon")
	other, _ := start(false, "exec sleep 300", "sh")

	var got []int
	deadline := time.Now().Add(waitLimit)
	for time.Now().Before(deadline) {
		if got = hostedPIDs(mark, 0, ""); slices.Contains(got, other) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !slices.Contains(got, other) {
		t.Fatalf("带标记的普通进程 %d 应算进来：%v", other, got)
	}
	for _, pid := range []int{agy, agyChild, codex, codexChild, daemon, orphan} {
		if slices.Contains(got, pid) {
			t.Fatalf("常驻服务 agy %d（子进程 %d）、codex %d（子进程 %d）、自成会话的 %d（被收养的 %d）都不该算进来：%v",
				agy, agyChild, codex, codexChild, daemon, orphan, got)
		}
	}
}
