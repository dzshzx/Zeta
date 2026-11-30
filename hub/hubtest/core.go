package hubtest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/host"
)

// StopCore 结束端到端测试在家目录 home 里拉起的核心（program 是装上去的 zeta-helper）：它的进程号写在锁文件里
// （见 docs/core.md「对话」），发 SIGTERM。没拉起过（没有锁文件）时什么也不做。serve 跟着 SSH 关掉就退出。
func StopCore(home string, program *hostlink.Program) {
	data, err := os.ReadFile(filepath.Join(home, ".cache", host.LinuxName, "core", program.Version+".lock"))
	if err != nil {
		return
	}
	if pid, _ := strconv.Atoi(strings.TrimSpace(string(data))); pid > 0 {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Signal(syscall.SIGTERM)
		}
	}
}
