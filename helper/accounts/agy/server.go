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
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const (
	// serverRestartTimeout 是重启 agy 共享 server 的上限；实测空闲时一次约 4 秒。
	serverRestartTimeout = 30 * time.Second
	// serverStatusTimeout 是本地摘要判空闲时向 agy server status 兜底探测活跃任务的短超时上限。
	serverStatusTimeout = 3 * time.Second
	// serverStatusCacheTTL 是默认探针的极短缓存时长，避免换号前高频轮询重复同步 fork 外部子进程。
	serverStatusCacheTTL = 1500 * time.Millisecond
	// tokenSeededEnv 是 agy 起后台 server 时给它设的内部标记，不带给新的那个。
	tokenSeededEnv = "AGY_CLI_TOKEN_SEEDED"
)

type sharedServerProc struct {
	pid     int
	start   string
	globals []string
}

type serverStatusCacheKey struct {
	home  string
	pid   int
	start string
}

type serverStatusCacheEntry struct {
	active    bool
	startedAt time.Time
	expiresAt time.Time
}

var serverStatusCache struct {
	mu      sync.Mutex
	entries map[serverStatusCacheKey]serverStatusCacheEntry
}

func resetSharedServerStatusCache() {
	serverStatusCache.mu.Lock()
	clear(serverStatusCache.entries)
	serverStatusCache.mu.Unlock()
}

// sharedServerStatusProbe 在本地 SQLite 摘要未发现忙会话时，向共享 server 探测是否存在内存态活跃任务/子代理；
// 单测可替换以避免依赖外部进程。
var sharedServerStatusProbe = defaultSharedServerStatusProbe

// restartSharedServer 在登录文件变动、放开账号锁之后（slotstore.Spec.AfterAuthChanged）重启属于该家目录的 agy 共享 server（agy server，见 agystore.SharedServerCommand）。
// 登录文件被换掉后，正在跑的 server 还会拿内存里的旧登录答话（agy 1.6.0 实测），重启才会改用新的。
// 没有在跑的 server 时不做事。登录文件不在时（退出登录、登录流程进行中）也不做：agy 会先停掉旧 server 再因为没登录起不来，
// 而旧 server 自己认得出登录没了；登录完成后会再走到这里。
//
// 不带 --force：还有活跃会话、后台任务或子代理时 agy 1.6.2 保护性拒绝重启，宁可让它继续用旧登录也不打断
// （扫描进程时已通过本地摘要 + agy server status 拦阻，这里只剩竞态，遇到拒绝时打印清晰提示避免静默误导）。
func restartSharedServer(ctx context.Context, home string) {
	if ctx != nil && ctx.Err() != nil {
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
	const logLabel = "agy: 换登录后重启共享 server 失败"
	out, err, cancelled := accounts.ExecServiceRestart(ctx, serverRestartTimeout, logLabel,
		accounts.ServiceBinary(pid, "agy", home), serverSubcommandArgs(globals, "restart"), env, serverProcessDir(pid))
	if err == nil || cancelled {
		return
	}
	if isSharedServerRestartRefused(out) {
		log.Printf("agy: 账号已切换，但共享 server 因仍有活跃会话、后台任务或子代理未重启（仍沿用旧登录，请待空闲后执行 agy server restart）: %v: %s",
			err, accounts.LastLine(out))
		return
	}
	log.Printf("%s: %v: %s", logLabel, err, accounts.LastLine(out))
}

func isSharedServerRestartRefused(output string) bool {
	return strings.Contains(output, "not restarted to protect work in flight")
}

// serverProcessDir 返回进程 pid 当前工作目录；原目录已被删除（带 " (deleted)" 或不存在）时留空回退当前目录。
func serverProcessDir(pid int) string {
	if cwd, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd"); err == nil && !strings.HasSuffix(cwd, fsutil.DeletedProcSuffix) {
		if st, err := os.Stat(cwd); err == nil && st.IsDir() {
			return cwd
		}
	}
	return ""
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

// busySharedServerFor 检查属于该家目录的共享 server（srv）是否有托管的会话、后台任务或子代理仍在运行；没有时返回 0。
// 重启会打断那一轮，所以这时挡住换号；闲着的不挡，换完由 restartSharedServer 重启它。
// heldSessions 是已被其他占用者持锁的会话集合：退出终端后约 30 秒内 server 仍开着会话库，
// 期间由 Zeta 或独立终端续聊的会话不算 server 在忙（与 occupancy.dropShadowedUnattached 同口径）。
// 本地 SQLite 摘要均判空闲时，再经短超时 agy server status 探测 1.6.2 内存态运行中的后台任务/子代理。
// 附着着它的终端另有进程，由 scanAgyBridgeAndServerProcs 认出来。
func busySharedServerFor(ctx context.Context, home string, srv sharedServerProc, heldSessions map[string]bool) int {
	if srv.pid <= 0 {
		return 0
	}
	agyDir := AgyDir(home)
	running := func(id string) bool { return isAgySessionActive(agystore.SessionRunStatus(agyDir, id)) }
	attached, unattached := agystore.SharedServerSessions(fsutil.ProcFDTargets(srv.pid),
		fsutil.ResolvedPrefix(agyDir, "presence"), fsutil.ResolvedPrefix(agyDir, "conversations"), running)
	if slices.ContainsFunc(unattached, func(id string) bool { return !heldSessions[id] }) || slices.ContainsFunc(attached, running) {
		return srv.pid
	}
	if sharedServerStatusProbe != nil && sharedServerStatusProbe(ctx, home, srv) {
		return srv.pid
	}
	return 0
}

func defaultSharedServerStatusProbe(ctx context.Context, home string, srv sharedServerProc) bool {
	if srv.pid <= 0 {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return false
	}
	started := time.Now()
	cacheKey := serverStatusCacheKey{home: filepath.Clean(home), pid: srv.pid, start: srv.start}
	if cacheKey.start != "" {
		serverStatusCache.mu.Lock()
		if entry, ok := serverStatusCache.entries[cacheKey]; ok && started.Before(entry.expiresAt) {
			serverStatusCache.mu.Unlock()
			return entry.active
		}
		serverStatusCache.mu.Unlock()
	}
	globals := srv.globals
	if len(globals) == 0 {
		argv := agystore.ReadCmdline(srv.pid)
		at, ok := agystore.SharedServerCommand(argv)
		if !ok {
			return false
		}
		globals = argv[:at]
	}
	env, ok := serverRestartEnv(srv.pid)
	if !ok {
		return false
	}
	bin := accounts.ServiceBinary(srv.pid, "agy", home)
	if bin == "" {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, serverStatusTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, bin, serverSubcommandArgs(globals, "status")...)
	cmd.Env = env
	if dir := serverProcessDir(srv.pid); dir != "" {
		cmd.Dir = dir
	}
	fsutil.SetProcessGroupKill(cmd, 500*time.Millisecond)
	out, err := cmd.CombinedOutput()
	active := parseSharedServerActive(string(out))
	if cacheKey.start != "" && (err == nil || active) {
		done := time.Now()
		serverStatusCache.mu.Lock()
		if serverStatusCache.entries == nil {
			serverStatusCache.entries = map[serverStatusCacheKey]serverStatusCacheEntry{}
		} else if len(serverStatusCache.entries) >= 16 {
			for k, v := range serverStatusCache.entries {
				if !done.Before(v.expiresAt) {
					delete(serverStatusCache.entries, k)
				}
			}
			if len(serverStatusCache.entries) >= 16 {
				clear(serverStatusCache.entries)
			}
		}
		if existing, ok := serverStatusCache.entries[cacheKey]; !ok || !existing.startedAt.After(started) {
			serverStatusCache.entries[cacheKey] = serverStatusCacheEntry{
				active:    active,
				startedAt: started,
				expiresAt: done.Add(serverStatusCacheTTL),
			}
		}
		serverStatusCache.mu.Unlock()
	}
	return active
}

// parseSharedServerActive 解析 agy server status / restart 输出中的活跃计数：
// 识别 `Active turns: N` 与 `Active conversations (N):`，任一计数 > 0 返回真。
func parseSharedServerActive(output string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(trimmed, "Active turns:"); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n > 0 {
				return true
			}
		}
		if rest, ok := strings.CutPrefix(trimmed, "Active conversations ("); ok {
			if numStr, _, ok := strings.Cut(rest, ")"); ok {
				if n, err := strconv.Atoi(strings.TrimSpace(numStr)); err == nil && n > 0 {
					return true
				}
			}
		}
	}
	return false
}

// serverSubcommandArgs 把 server 子命令前的参数 globals（含 argv[0]）换成指定子命令（status / restart）的参数：
// 全局参数（如 --add-dir）照旧，--log-file 是 agy 起后台进程时自己加的，去掉。
func serverSubcommandArgs(globals []string, subcmd string) []string {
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
	return append(args, "server", subcmd)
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
