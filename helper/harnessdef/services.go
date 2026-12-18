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

// IsCodexManagedDaemonCmdline 判断 argv 是否为 Codex 自管的常驻后台服务：
// 远程控制用的 `codex app-server --managed-daemon`，以及 `codex app-server daemon <子命令>`（看门更新进程 pid-update-loop、start/restart 等管理命令）。
// 这类进程由 Codex 自己拉起和续命，不是用户能退出的会话；账号切换后由 accounts/codex 重启服务让它读到新登录。
func IsCodexManagedDaemonCmdline(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	if base := filepath.Base(argv[0]); base != "codex" && !strings.HasPrefix(base, "codex-") {
		return false
	}
	i := slices.Index(argv, "app-server")
	if i < 0 {
		return false
	}
	return slices.Contains(argv[i+1:], "--managed-daemon") || (i+1 < len(argv) && argv[i+1] == "daemon")
}
