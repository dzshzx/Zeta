package agystore

import (
	"bufio"
	"cmp"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type lockHolder struct {
	pid   int
	stdin io.Closer
}

// holdLocks 起一个开着 paths 各文件的进程（命令行参数 args、额外环境变量 env），等它报 ready 才返回。
// 关上 stdin 它就退出；测试结束时按 PID 结束它。
func holdLocks(t *testing.T, paths []string, args []string, env ...string) lockHolder {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	cmd.Env = append([]string{holdEnv + "=" + strings.Join(paths, ":")}, env...)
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
		t.Fatalf("开锁文件的进程没报 ready：%q %v", line, err)
	}
	return lockHolder{pid: cmd.Process.Pid, stdin: stdin}
}

// holders 是 ActiveHolders 的结果，按进程号、会话排好，只留进程号以外要核对的几项。
func holders(t *testing.T, agyDir, session string) []Holder {
	t.Helper()
	out := ActiveHolders(agyDir, session)
	for i := range out {
		start, _, ok := ReadProcStat(out[i].PID)
		if !ok || out[i].Start != start {
			t.Fatalf("进程 %d 的启动时刻 %q，/proc 里是 %q", out[i].PID, out[i].Start, start)
		}
		out[i].Start = ""
	}
	slices.SortFunc(out, func(a, b Holder) int { return cmp.Or(cmp.Compare(a.PID, b.PID), strings.Compare(a.Session, b.Session)) })
	return out
}

// 认开着 presence/<会话>.lock 的进程：一个进程开着几个会话就报几条，带上它的 ZETA_HOST 记号和入口（acp 是 sdk-cli）；
// 锁文件被删了（fd 链接带 " (deleted)"）还开着的照样算；不是会话号的、不在 presence 下的不算；presence 是符号链接时
// 按它指向的目录认；进程退出后（还没被收尸）不再算。
func TestActiveHolders(t *testing.T) {
	agyDir := t.TempDir()
	if ActiveHolders(agyDir, "") != nil {
		t.Fatal("没有 presence 目录时应为空")
	}
	real := filepath.Join(agyDir, "presence-real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(agyDir, "presence")); err != nil {
		t.Fatal(err)
	}
	const (
		sidA = "a1111111-1111-1111-1111-111111111111"
		sidB = "b2222222-2222-2222-2222-222222222222"
		sidC = "c3333333-3333-3333-3333-333333333333"
		sidD = "d4444444-4444-4444-4444-444444444444"
	)
	presence := func(name string) string { return filepath.Join(agyDir, "presence", name) }
	other := filepath.Join(agyDir, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}

	acp := holdLocks(t, []string{presence(sidA + ".lock"), presence(sidB + ".lock")}, []string{"acp"}, "ZETA_HOST=zeta/k1")
	holdLocks(t, []string{presence("not-a-session.lock"), presence(sidC + ".txt"), filepath.Join(other, sidC+".lock")}, nil)
	deleted := holdLocks(t, []string{presence(sidD + ".lock")}, nil)
	if err := os.Remove(presence(sidD + ".lock")); err != nil {
		t.Fatal(err)
	}

	want := []Holder{
		{PID: acp.pid, Session: sidA, HostMark: "zeta/k1", Entrypoint: "sdk-cli"},
		{PID: acp.pid, Session: sidB, HostMark: "zeta/k1", Entrypoint: "sdk-cli"},
		{PID: deleted.pid, Session: sidD, Entrypoint: "cli"},
	}
	slices.SortFunc(want, func(a, b Holder) int { return cmp.Or(cmp.Compare(a.PID, b.PID), strings.Compare(a.Session, b.Session)) })
	if got := holders(t, agyDir, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("全部会话的：\n%+v\nwant\n%+v", got, want)
	}
	if got := holders(t, agyDir, sidB); !reflect.DeepEqual(got, []Holder{{PID: acp.pid, Session: sidB, HostMark: "zeta/k1", Entrypoint: "sdk-cli"}}) {
		t.Fatalf("只看 %s：%+v", sidB, got)
	}

	// 开着被删锁文件的那个退出：等它成了僵尸或没了，就不再算
	_ = deleted.stdin.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, state, ok := ReadProcStat(deleted.pid); !ok || state == 'Z' {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("进程没退出")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := holders(t, agyDir, sidD); len(got) != 0 {
		t.Fatalf("退出的进程还算着：%+v", got)
	}
}
