package sshtest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var selfStart = procStartTime(os.Getpid())

// cleanupDirProcesses 结束所有当前目录或任一环境变量指向 dirs 的晚起进程，并等它们退出。
// SSH 命令起的核心和它用 setsid 起的 host-run（helper/host 的 spawnDaemon）连同子进程（如假 Claude）不会随 SSH 断开退出，
// 在 t.TempDir() 删除前把它们清掉，避免后台写文件与 os.RemoveAll 并发报 directory not empty。
func cleanupDirProcesses(t testing.TB, dirs ...string) {
	t.Helper()
	if selfStart == 0 {
		return
	}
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
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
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
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		st := procStartTime(pid)
		if st == 0 || st <= selfStart {
			continue
		}
		if procMatchesDir(pid, inside) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func procMatchesDir(pid int, inside func(string) bool) bool {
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

func procStartTime(pid int) int64 {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(data)
	idx := strings.LastIndex(s, ") ")
	if idx < 0 {
		return 0
	}
	fields := strings.Split(s[idx+2:], " ")
	if len(fields) <= 19 || fields[0] == "Z" {
		return 0
	}
	v, _ := strconv.ParseInt(fields[19], 10, 64)
	return v
}
