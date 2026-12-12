package proctest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// selfStart 是测试程序自己的启动时刻（开机以来的时钟滴答数），只有比它晚起的进程才可能是测试起的。
var selfStart = startedAt(os.Getpid())

// KillUsing 结束所有当前目录或环境变量指向 dirs 的晚起进程，并等它们退出。
func KillUsing(t testing.TB, dirs ...string) {
	t.Helper()
	roots := collectRoots(dirs)
	inside := func(p string) bool {
		for _, r := range roots {
			if p == r || strings.HasPrefix(p, r+"/") {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		left := processesUsing(inside)
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%v 还有进程用着：%v", dirs, left)
		}
		for _, pid := range left {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func collectRoots(dirs []string) []string {
	seen := make(map[string]bool, len(dirs)*2)
	var roots []string
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			roots = append(roots, p)
		}
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			add(abs)
		}
		if realDir, err := filepath.EvalSymlinks(d); err == nil {
			add(realDir)
		}
	}
	return roots
}

func processesUsing(inside func(string) bool) []int {
	var pids []int
	for _, pid := range fsutil.ProcIDs() {
		if startedAt(pid) > selfStart && procUsesDir(pid, inside) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// startedAt 是进程 pid 的启动时刻；进程没了或已是僵尸时为 0。
func startedAt(pid int) int64 {
	start, state, ok := fsutil.ProcStat(pid)
	if !ok || state == 'Z' {
		return 0
	}
	v, _ := strconv.ParseInt(start, 10, 64)
	return v
}

func procUsesDir(pid int, inside func(string) bool) bool {
	base := "/proc/" + strconv.Itoa(pid)
	if cwd, err := os.Readlink(base + "/cwd"); err == nil && inside(strings.TrimSuffix(cwd, " (deleted)")) {
		return true
	}
	if exe, err := os.Readlink(base + "/exe"); err == nil && inside(strings.TrimSuffix(exe, " (deleted)")) {
		return true
	}
	data, err := os.ReadFile(base + "/environ")
	if err != nil {
		return false
	}
	for _, kv := range strings.Split(string(data), "\x00") {
		if _, val, ok := strings.Cut(kv, "="); ok && inside(val) {
			return true
		}
	}
	return false
}
