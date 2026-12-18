package codex

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/occupancy"
)

// daemonRestartTimeout 是重启 Codex 常驻后台服务的上限；实测一次约 0.4 秒。
const daemonRestartTimeout = 30 * time.Second

// restartManagedDaemon 在登录文件变动、放开账号锁之后（slotstore.Spec.AfterAuthChanged）重启属于该账号目录的 Codex 常驻后台服务（远程控制用的 app-server --managed-daemon），
// 让它丢掉内存里的旧登录、按新的 auth.json 重新启动；没有在跑的服务时不做事，避免替用户拉起本未开启的服务。
// 服务由 Codex 自己的看门进程续命，切换账号时不把它当作需要用户退出的会话，改由这里重启。
func restartManagedDaemon(home string) {
	pid := findManagedDaemon(home)
	if pid <= 0 {
		return
	}
	bin, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), daemonRestartTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "app-server", "daemon", "restart")
	// 去掉 ZETA_HOST：在 Zeta 托管的会话里运行 zeta switch 时带着那个会话的标记，新服务继承了也不算那个会话的进程
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, occupancy.HostMark+"=") })
	cmd.Env = append(env, "HOME="+home)
	if codexHome := accounts.ReadProcEnv(pid, "CODEX_HOME"); codexHome != "" {
		cmd.Env = append(cmd.Env, "CODEX_HOME="+codexHome)
	}
	_ = cmd.Run()
}

func findManagedDaemon(home string) int {
	cleanHome := filepath.Clean(home)
	cleanCodexDir := filepath.Clean(CodexDir(home))
	match := accounts.SessionProcMatch{
		Cmdline: func(argv []string) bool {
			return slices.Contains(argv, "--managed-daemon") && harnessdef.IsCodexManagedDaemonCmdline(argv)
		},
		Env: func(pid int) bool { return codexProcMatchesHome(pid, cleanHome, cleanCodexDir) },
	}
	for _, pid := range fsutil.ProcIDs() {
		if _, ok := accounts.InspectSessionProc(pid, match); ok {
			return pid
		}
	}
	return 0
}
