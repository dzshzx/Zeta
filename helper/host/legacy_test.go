package host

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func startLegacyWaitProc(t *testing.T, mark string) int {
	t.Helper()
	cmd := exec.Command("bash", "-c", "printf 'ready\\n'; read -r _")
	cmd.Env = append(os.Environ(), "ZETA_HOST="+mark)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	// 等子进程完成 execve 并输出就绪行，避免立刻读 /proc/<pid>/environ 时仍看到父进程环境
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatalf("等待旧版测试子进程就绪失败: %v", err)
	}
	return cmd.Process.Pid
}

func TestListPreservesLiveLegacyHostDir(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	selfPID := os.Getpid()

	// 1. 仍在运行且带匹配 ZETA_HOST 环境变量的旧版托管目录不得被 List 删掉
	liveDir := HostDir(home, testName, "legacy-live")
	livePID := startLegacyWaitProc(t, testName+"/legacy-live")
	writeFile(t, filepath.Join(liveDir, "pid"), strconv.Itoa(livePID)+"\n", 0o644)

	// 2. 无 exit 但 pid 指向无匹配 ZETA_HOST 的无关进程（模拟 PID 复用）应当被清理
	reusedDir := HostDir(home, testName, "legacy-reused-pid")
	writeFile(t, filepath.Join(reusedDir, "pid"), strconv.Itoa(selfPID)+"\n", 0o644)

	// 3. 已写 exit 但仍有活着的 attach.d 接入方（启动时刻匹配）的旧版目录不得被删掉
	selfStart, _, ok := fsutil.ProcStat(selfPID)
	if !ok {
		t.Fatal("读取当前进程 /proc/stat 失败")
	}
	attachedDir := HostDir(home, testName, "legacy-attached")
	writeFile(t, filepath.Join(attachedDir, "exit"), "0\n", 0o644)
	writeFile(t, filepath.Join(attachedDir, "attach.d", strconv.Itoa(selfPID)), selfStart+"\n", 0o644)

	// 4. 已写 exit 且 attach.d 启动时刻不匹配的旧版目录应当被清理
	staleAttachDir := HostDir(home, testName, "legacy-stale-attach")
	writeFile(t, filepath.Join(staleAttachDir, "exit"), "0\n", 0o644)
	writeFile(t, filepath.Join(staleAttachDir, "attach.d", strconv.Itoa(selfPID)), "0\n", 0o644)

	// 5. 已写 exit 且 attach.d 为空文件的旧版目录应当被清理
	emptyAttachDir := HostDir(home, testName, "legacy-empty-attach")
	writeFile(t, filepath.Join(emptyAttachDir, "exit"), "0\n", 0o644)
	writeFile(t, filepath.Join(emptyAttachDir, "attach.d", strconv.Itoa(selfPID)), "\n", 0o644)

	// 6. 进程号不存在的旧版目录应当被清理
	deadDir := HostDir(home, testName, "legacy-dead")
	writeFile(t, filepath.Join(deadDir, "pid"), "99999999\n", 0o644)

	_ = mgr.List()

	if _, err := os.Stat(liveDir); err != nil {
		t.Fatalf("仍在运行的旧版托管目录被误删: %v", err)
	}
	if !DirAlive(liveDir + string(filepath.Separator)) {
		t.Fatal("带末尾斜杠的仍在运行旧版目录未被 DirAlive 识别为存活")
	}
	if _, err := os.Stat(reusedDir); !os.IsNotExist(err) {
		t.Fatal("PID 被无关进程复用的旧版目录未被清理")
	}
	if _, err := os.Stat(attachedDir); err != nil {
		t.Fatalf("仍有接入方的旧版托管目录被误删: %v", err)
	}
	if _, err := os.Stat(staleAttachDir); !os.IsNotExist(err) {
		t.Fatal("接入方已失效的旧版目录未被清理")
	}
	if _, err := os.Stat(emptyAttachDir); !os.IsNotExist(err) {
		t.Fatal("attach.d 为空的旧版目录未被清理")
	}
	if _, err := os.Stat(deadDir); !os.IsNotExist(err) {
		t.Fatal("进程已不存在的旧版目录未被清理")
	}
}
