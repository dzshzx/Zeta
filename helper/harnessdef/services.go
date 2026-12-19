package harnessdef

import (
	"path/filepath"
	"slices"
	"strings"
)

// 工具自管的常驻服务一个进程托管多个对话（agy 的共享 server、Codex 的常驻后台服务），不是用户能退出的会话，
// 向它发信号会连带结束它托管的所有对话。下面是认它们用的、不依赖主机的规则；helper/host 不能引用各工具的存储包，也要用。

// AgyServerLock 是 agy 共享 server 持有的锁文件在 agy 数据目录（~/.gemini/antigravity-cli）下的位置。
const AgyServerLock = "daemon/cli-server.lock"

func codexAppServerIndex(argv []string) int {
	if len(argv) == 0 {
		return -1
	}
	if base := filepath.Base(argv[0]); base != "codex" && !strings.HasPrefix(base, "codex-") {
		return -1
	}
	return slices.Index(argv[1:], "app-server")
}

// IsCodexAppServerCmdline 判断 argv 是否为 Codex 的 app-server 进程（含常驻后台服务与 IDE 起的 app-server）。
func IsCodexAppServerCmdline(argv []string) bool {
	return codexAppServerIndex(argv) >= 0
}

// IsCodexManagedDaemonProcess 判断 argv 是否为实际托管会话的 Codex 常驻后台服务进程（app-server --managed-daemon）。
func IsCodexManagedDaemonProcess(argv []string) bool {
	i := codexAppServerIndex(argv)
	return i >= 0 && slices.Contains(argv[i+2:], "--managed-daemon")
}

// IsCodexManagedDaemonCmdline 判断 argv 是否为 Codex 自管的常驻后台服务：
// 远程控制用的 `codex app-server --managed-daemon`，以及 `codex app-server daemon <子命令>`（看门更新进程 pid-update-loop、start/restart 等管理命令）。
// 这类进程由 Codex 自己拉起和续命，不是用户能退出的会话；账号切换后由 accounts/codex 重启服务让它读到新登录。
func IsCodexManagedDaemonCmdline(argv []string) bool {
	i := codexAppServerIndex(argv)
	if i < 0 {
		return false
	}
	rest := argv[i+2:]
	return slices.Contains(rest, "--managed-daemon") || (len(rest) > 0 && rest[0] == "daemon")
}
