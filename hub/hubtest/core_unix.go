//go:build unix

package hubtest

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	helperhost "github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/hub/host"
)

// StopCore 结束端到端测试在家目录 home 里拉起的所有托管进程与核心：先经 host.sock 并发停止托管进程，
// 再校验 core.lock 归属当前测试 home 后发 SIGTERM 并等待退出（超时补 SIGKILL）。
func StopCore(home string) {
	mgr := &helperhost.Manager{Home: home, Name: host.LinuxName}
	snaps := mgr.List()
	var wg sync.WaitGroup
	for _, snap := range snaps {
		key := snap.Key
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = mgr.Stop(key, true)
		}()
	}
	wg.Wait()

	data, err := os.ReadFile(filepath.Join(home, ".cache", host.LinuxName, "core", "core.lock"))
	if err != nil {
		return
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	if pid <= 0 || !coreBelongsToHome(pid, home) {
		return
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !coreAliveInHome(pid, home) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if coreBelongsToHome(pid, home) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

func coreAliveInHome(pid int, home string) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	if isZombie(pid) {
		return false
	}
	return coreBelongsToHome(pid, home)
}

func isZombie(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}
	s := string(data)
	idx := strings.LastIndex(s, ") ")
	if idx < 0 || idx+2 >= len(s) {
		return false
	}
	st := s[idx+2]
	return st == 'Z' || st == 'X'
}

func coreBelongsToHome(pid int, home string) bool {
	if home == "" || isZombie(pid) {
		return false
	}
	base := "/proc/" + strconv.Itoa(pid)
	absHome, _ := filepath.Abs(home)
	if exe, err := os.Readlink(base + "/exe"); err == nil {
		clean := strings.TrimSuffix(exe, " (deleted)")
		if absHome != "" && (clean == absHome || strings.HasPrefix(clean, absHome+"/")) {
			return true
		}
	}
	data, err := os.ReadFile(base + "/environ")
	if err != nil {
		return false
	}
	needle := []byte("HOME=" + absHome)
	for entry := range bytes.SplitSeq(data, []byte{0}) {
		if bytes.Equal(entry, needle) {
			return true
		}
	}
	return false
}
