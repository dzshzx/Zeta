package sshtest

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// WaitGone 等 pidFile 里记的那边进程结束：本机超时只关通道，那边的命令要靠在那边限时（sshlink.Limited）自己到点结束。
func WaitGone(t *testing.T, pidFile string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	// 本机到点时那边可能还没来得及写下进程号
	var pid int
	for {
		b, err := os.ReadFile(pidFile)
		if err == nil {
			pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("远端命令没写下 pid：%v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	for proc.Signal(syscall.Signal(0)) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("远端进程 %d 超时后还在跑", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
