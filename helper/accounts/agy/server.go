package agy

import (
	"bytes"
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	// serverRestartTimeout 是重启 agy 共享 server 的上限；实测空闲时一次约 4 秒。
	serverRestartTimeout = 30 * time.Second
	// tokenSeededEnv 是 agy 起后台 server 时给它设的内部标记，不带给新的那个。
	tokenSeededEnv = "AGY_CLI_TOKEN_SEEDED"
)

// restartSharedServer 在登录文件变动、放开账号锁之后（slotstore.Spec.AfterAuthChanged）重启属于该家目录的 agy 共享 server（agy server，见 agystore.SharedServerCommand）。
// 登录文件被换掉后，正在跑的 server 还会拿内存里的旧登录答话（agy 1.6.0 实测），重启才会改用新的。
// 没有在跑的 server 时不做事。登录文件不在时（退出登录、登录流程进行中）也不做：agy 会先停掉旧 server 再因为没登录起不来，
// 而旧 server 自己认得出登录没了；登录完成后会再走到这里。
//
// 不带 --force：还有会话在回答时 agy 拒绝重启，宁可让它继续用旧登录也不打断（扫描进程时已经把这种情况算作阻碍，这里只剩竞态）。
func restartSharedServer(ctx context.Context, home string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	if _, err := os.Stat(oauthTokenPath(home)); err != nil {
		return
	}
	pid, globals := findSharedServer(home)
	if pid <= 0 {
		return
	}
	env, ok := serverRestartEnv(pid)
	if !ok {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, serverRestartTimeout)
	defer cancel()
	cmd := exec.CommandContext(rctx, accounts.ServiceBinary(pid, "agy", home), serverRestartArgs(globals)...)
	cmd.Env = env
	// 新 server 也继承执行 restart 的进程的工作目录；原目录已被删除（带 " (deleted)" 或不存在）时留空回退当前目录
	if cwd, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd"); err == nil && !strings.HasSuffix(cwd, fsutil.DeletedProcSuffix) {
		if st, err := os.Stat(cwd); err == nil && st.IsDir() {
			cmd.Dir = cwd
		}
	}
	fsutil.SetProcessGroupKill(cmd, time.Second)
	if out, err := cmd.CombinedOutput(); err != nil && ctx.Err() == nil {
		log.Printf("agy: 换登录后重启共享 server 失败: %v: %s", err, accounts.LastLine(string(out)))
	}
}

// findSharedServer 找属于该家目录的共享 server，返回其进程号及子命令前的参数（含 argv[0]）。
// 只认命令行（SharedServerCommand）：远程控制的常驻进程也持有 server 锁，
// 但这里不重启它，换号时 scanAgyBridgeAndServerProcs 把它当作还在运行的 agy 挡住，请用户自己退出。
func findSharedServer(home string) (int, []string) {
	cleanHome := filepath.Clean(home)
	for _, pid := range fsutil.ProcIDs() {
		argv := agystore.ReadCmdline(pid)
		if at, ok := agystore.SharedServerCommand(argv); ok && agyProcMatchesHome(pid, cleanHome) {
			return pid, argv[:at]
		}
	}
	return 0, nil
}

// busySharedServerFor 检查属于该家目录的共享 server（pid）是否有托管的会话还在回答；没有时返回 0。
// 重启会打断那一轮，所以这时挡住换号；闲着的不挡，换完由 restartSharedServer 重启它。
// heldSessions 是已被其他占用者持锁的会话集合：退出终端后约 30 秒内 server 仍开着会话库，
// 期间由 Zeta 或独立终端续聊的会话不算 server 在忙（与 occupancy.dropShadowedUnattached 同口径）。
// 附着着它的终端另有进程，由 scanAgyBridgeAndServerProcs 认出来。
func busySharedServerFor(home string, pid int, heldSessions map[string]bool) int {
	if pid <= 0 {
		return 0
	}
	agyDir := AgyDir(home)
	running := func(id string) bool { return agystore.SessionRunStatus(agyDir, id) == sessionproto.StatusBusy }
	attached, unattached := agystore.SharedServerSessions(fsutil.ProcFDTargets(pid),
		fsutil.ResolvedPrefix(agyDir, "presence"), fsutil.ResolvedPrefix(agyDir, "conversations"), running)
	if slices.ContainsFunc(unattached, func(id string) bool { return !heldSessions[id] }) || slices.ContainsFunc(attached, running) {
		return pid
	}
	return 0
}

// serverRestartArgs 把 server 子命令前的参数 globals（含 argv[0]）换成重启它的参数：全局参数（如 --add-dir）照旧，
// agy 不会替它们续上；--log-file 是 agy 起后台进程时自己加的，去掉。
func serverRestartArgs(globals []string) []string {
	var args []string
	for i := 1; i < len(globals); i++ {
		if globals[i] == "--log-file" {
			i++
			continue
		}
		if !strings.HasPrefix(globals[i], "--log-file=") {
			args = append(args, globals[i])
		}
	}
	return append(args, "server", "restart")
}

// serverRestartEnv 是重启用的环境：新 server 继承执行 restart 的进程的环境，所以用旧 server 自己的那份
// （代理、AGY_* 设置都在里面），而不是核心进程的。读不到时（server 刚好退出了）ok 为假，不重启。
//
// 去掉 ZETA_HOST：server 若是在某个 Zeta 托管的会话里拉起的，会带着那个会话的标记，托管进程结束时会按标记把它当后代一起结束。
func serverRestartEnv(pid int) (env []string, ok bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return nil, false
	}
	trimmed := bytes.TrimRight(data, "\x00")
	if len(trimmed) == 0 {
		return nil, false
	}
	for item := range bytes.SplitSeq(trimmed, []byte{0}) {
		if len(item) > 0 {
			env = append(env, string(item))
		}
	}
	env = accounts.WithoutEnv(env, tokenSeededEnv)
	if len(env) == 0 {
		return nil, false
	}
	return env, true
}
