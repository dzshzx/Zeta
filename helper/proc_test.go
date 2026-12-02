package main

import (
	"os/exec"
	"strings"
	"testing"
)

// sessionArgv 认活着的 Claude Code：命令行里有 claude 的算，别的程序、僵尸不算（内核线程见 TestStatExecing）。
// 命令行读出来是空的那一下（进程正在 exec）也算活着；HostTasksTest 起的假 Claude 就可能被 hosts 碰在这一下。
func TestClaudeArgvAlive(t *testing.T) {
	start := func(t *testing.T, args ...string) *exec.Cmd {
		cmd := exec.Command(args[0], args[1:]...)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	t.Run("命令行里有 claude", func(t *testing.T) {
		cmd := start(t, "bash", "-c", "exec -a claude-fake sleep 30")
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		// 起来后马上看（可能正在 exec）、等 exec 完再看，都算活着
		if _, alive := sessionArgv(cmd.Process.Pid, true); !alive {
			t.Error("刚起来时不算活着")
		}
		waitFor(t, func() bool { a, _ := procArgv(cmd.Process.Pid); return len(a) > 0 && string(a[0]) == "claude-fake" })
		if argv, alive := sessionArgv(cmd.Process.Pid, true); !alive || string(argv[0]) != "claude-fake" {
			t.Errorf("exec 完了不算活着：%q %v", argv, alive)
		}
	})
	t.Run("别的程序", func(t *testing.T) {
		cmd := start(t, "sleep", "30")
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		waitFor(t, func() bool { a, _ := procArgv(cmd.Process.Pid); return len(a) > 0 && string(a[0]) == "sleep" })
		if _, alive := sessionArgv(cmd.Process.Pid, true); alive {
			t.Error("sleep 算成了 Claude Code")
		}
	})
	t.Run("僵尸", func(t *testing.T) {
		cmd := start(t, "bash", "-c", "exec -a claude-fake true")
		defer func() { _ = cmd.Wait() }()
		waitFor(t, func() bool { _, state, _ := procStat(cmd.Process.Pid); return state == 'Z' })
		if _, alive := sessionArgv(cmd.Process.Pid, true); alive {
			t.Error("没收尸的进程（命令行是空的）算成了活着")
		}
	})
}

// 命令行读出来是空的进程算不算还在跑，只看 /proc/<pid>/stat：僵尸和内核线程（flags 带 PF_KTHREAD）不算，
// 读不出 flags 的也不算。样本是 /proc/<pid>/stat 里命令名之后的部分。
func TestStatExecing(t *testing.T) {
	const kthreadd = " S 0 0 0 0 -1 2129984 0 0 0 0 0 0 0 0 20 0 1 0 4 0 0 18446744073709551615 0 0 0 0 0 0 0 2147483647 0 0 0 0 0 1 0"
	const user = " R 2217396 2217400 2217396 0 -1 4194304 491 0 0 0 0 0 0 0 20 0 1 0 42463491 18214912 1892"
	for _, c := range []struct {
		name, stat   string
		kthread, kok bool
		execing      bool
	}{
		{"内核线程", kthreadd, true, true, false},
		{"普通进程", user, false, true, true},
		{"睡着的普通进程", strings.Replace(user, "R", "S", 1), false, true, true},
		{"僵尸", strings.Replace(user, "R", "Z", 1), false, true, false},
		{"已死", strings.Replace(user, "R", "X", 1), false, true, false},
		{"flags 不是数", " R 1 1 1 0 -1 x 0", false, false, false},
		{"字段不够", " R 1 1 1 0", false, false, false},
		{"读不到", "", false, false, false},
	} {
		fields := strings.Fields(c.stat)
		if kthread, ok := statKthread(fields); kthread != c.kthread || ok != c.kok {
			t.Errorf("%s：statKthread = %v, %v，应为 %v, %v", c.name, kthread, ok, c.kthread, c.kok)
		}
		if got := statExecing(fields); got != c.execing {
			t.Errorf("%s：statExecing = %v，应为 %v", c.name, got, c.execing)
		}
	}
}
