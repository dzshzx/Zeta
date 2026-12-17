package main

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// fakeClaude 起一个命令行里带 claude 的进程（一个叫 claude 的脚本），ignoreTerm 为真时忽略 SIGTERM。
// 返回它的 pid 和一个在它退出后关闭的通道（测试进程替它收尸，不留僵尸）。
func fakeClaude(t *testing.T, ignoreTerm bool) (int, <-chan struct{}) {
	t.Helper()
	if ignoreTerm {
		return trapped(t, "trap '' TERM")
	}
	return trapped(t, ":")
}

// register 像 Claude Code 那样登记进程 pid 在用会话 session；start 是登记里的启动时刻，空串时取它真的启动时刻。
// extra 是另加的键（以逗号开头的 JSON 片段）。
func register(t *testing.T, e *env, pid int, session, start string, extra ...string) {
	t.Helper()
	if start == "" {
		var ok bool
		if start, ok = fsutil.ProcStart(pid); !ok {
			t.Fatalf("pid %d is not running", pid)
		}
	}
	writeFile(t, filepath.Join(e.Sessions, strconv.Itoa(pid)+".json"),
		`{"pid":`+strconv.Itoa(pid)+`,"sessionId":"`+session+`","procStart":"`+start+`","kind":"interactive"`+strings.Join(extra, "")+`}`)
}

func exited(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	case <-time.After(30 * time.Second): // 只防卡死：一退出就返回
		return false
	}
}

func TestEndWithNothingToEndReportsZero(t *testing.T) {
	e := testEnv(t)
	if ended, err := e.EndElsewhere("dddddddd-1111-4222-8333-444444444444"); ended != 0 || err != nil {
		t.Fatalf("ended %d, want 0", ended)
	}
}
