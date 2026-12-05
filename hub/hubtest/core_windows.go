//go:build windows

package hubtest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/hub/host"
)

// StopCore 结束端到端测试在家目录 home 里拉起的核心。Windows 下直接按 core.lock 强杀。
func StopCore(home string) {
	data, err := os.ReadFile(filepath.Join(home, ".cache", host.LinuxName, "core", "core.lock"))
	if err != nil {
		return
	}
	if pid, _ := strconv.Atoi(strings.TrimSpace(string(data))); pid > 0 {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
}
