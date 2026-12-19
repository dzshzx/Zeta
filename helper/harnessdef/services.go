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

const agyServerLockSuffix = "/" + AgyServerLock

// IsAgySharedServerLockHolder 判断命令名为 agy 的进程是否持有 agy 共享 server 锁后缀（用于不知道家目录时的进程树排除）。
func IsAgySharedServerLockHolder(argv, targets []string) bool {
	if len(argv) == 0 || filepath.Base(argv[0]) != "agy" {
		return false
	}
	return slices.ContainsFunc(targets, func(target string) bool {
		return strings.HasSuffix(strings.TrimSuffix(target, " (deleted)"), agyServerLockSuffix)
	})
}

// codexGlobalValueFlags 是 codex 子命令前可出现且值可写成下一个参数的全局选项。
var codexGlobalValueFlags = map[string]bool{
	"-c": true, "--config": true,
	"-C": true, "--cd": true,
	"-m": true, "--model": true,
	"-p": true, "--profile": true,
	"-s": true, "--sandbox": true,
	"-a": true, "--ask-for-approval": true,
	"-i": true, "--image": true,
	"--add-dir": true, "--local-provider": true,
	"--enable": true, "--disable": true,
}

func codexAppServerIndex(argv []string) int {
	if len(argv) == 0 {
		return -1
	}
	if base := filepath.Base(argv[0]); base != "codex" && !strings.HasPrefix(base, "codex-") {
		return -1
	}
	for i := 1; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			return -1
		}
		if strings.HasPrefix(arg, "-") {
			if codexGlobalValueFlags[arg] {
				i++
			}
			continue
		}
		if arg == "app-server" {
			return i - 1
		}
		return -1
	}
	return -1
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
