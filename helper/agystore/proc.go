package agystore

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// Holder 是一个正打开着 ~/.gemini/antigravity-cli/presence/<id>.lock 的 agy 进程。
type Holder struct {
	PID        int
	Start      string
	Session    string
	HostMark   string // 进程环境里的 ZETA_HOST=<pkg>/<key>，没有时为空
	Entrypoint string // "cli"（终端）或 "acp"
}

// ActiveHolders 扫描 /proc/<pid>/fd，找出正持有着 presence/<session>.lock（session 为空时为全部会话）的本用户进程。
func ActiveHolders(agyDir, session string) []Holder {
	if st, err := os.Stat(filepath.Join(agyDir, "presence")); err != nil || !st.IsDir() {
		return nil
	}
	prefix := fsutil.ResolvedPrefix(agyDir, "presence")
	procEntries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var out []Holder
	for _, pe := range procEntries {
		pid, err := strconv.Atoi(pe.Name())
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		if h, ok := inspectProcLocks(pid, prefix, session); ok {
			out = append(out, h...)
		}
	}
	return out
}

func inspectProcLocks(pid int, presencePrefix, wantSession string) ([]Holder, bool) {
	matched := lockedSessionsForPID(pid, presencePrefix, wantSession)
	if len(matched) == 0 {
		return nil, false
	}
	start, state, ok := ReadProcStat(pid)
	if !ok || state == 'Z' {
		return nil, false
	}
	mark := ReadProcEnv(pid, "ZETA_HOST")
	ep := entrypointOfCmdline(pid)
	holders := make([]Holder, 0, len(matched))
	for _, id := range matched {
		holders = append(holders, Holder{
			PID:        pid,
			Start:      start,
			Session:    id,
			HostMark:   mark,
			Entrypoint: ep,
		})
	}
	return holders, true
}

// SharedServerLock 是共享 server 持有的锁文件（harnessdef.AgyServerLock）解析符号链接后的路径。
func SharedServerLock(agyDir string) string {
	return fsutil.ResolvedPrefix(agyDir, path.Dir(harnessdef.AgyServerLock)) + path.Base(harnessdef.AgyServerLock)
}

// SessionIDsIn 从进程打开的文件 targets 里取出 prefix（fsutil.ResolvedPrefix）下名为「会话号+ext」的文件对应的 agy 会话号，去重，保持先后。
func SessionIDsIn(targets []string, prefix, ext string) []string {
	return fsutil.IDsIn(targets, prefix, ext, IsSessionID)
}

// SharedServerSessions 从共享 server 打开的文件 targets 里认出它正托管的会话，前缀取自 fsutil.ResolvedPrefix。
//
// attached 是有终端或 Agent View 附着的，server 持有它们的 presence/<id>.lock。unattached 是没人附着、在后台接着跑的：
// server 不持锁，只开着 conversations/<id>.db（agy 1.6.0 实测），只有 running 说它在跑时才算。跑完闲下来后 server
// 约 30 秒才关掉会话库，这段时间它不再写，不算占着；但 running 读的是摘要库，分不出是谁在跑，这段时间别的进程
// （如 Zeta 托管的 agy acp）接着跑这个会话时也会算进来，调用方要看还有没有别的占用者。
func SharedServerSessions(targets []string, presencePrefix, conversationsPrefix string, running func(id string) bool) (attached, unattached []string) {
	attached = SessionIDsIn(targets, presencePrefix, ".lock")
	for _, id := range SessionIDsIn(targets, conversationsPrefix, ".db") {
		if !slices.Contains(attached, id) && running(id) {
			unattached = append(unattached, id)
		}
	}
	return attached, unattached
}

func lockedSessionsForPID(pid int, presencePrefix, wantSession string) []string {
	ids := SessionIDsIn(fsutil.ProcFDTargets(pid), presencePrefix, ".lock")
	if wantSession != "" {
		ids = slices.DeleteFunc(ids, func(id string) bool { return id != wantSession })
	}
	return ids
}

// ReadProcStat 读 /proc/<pid>/stat，返回启动时刻（第 22 项）和状态字符（第 3 项）。
func ReadProcStat(pid int) (start string, state byte, ok bool) {
	return fsutil.ProcStat(pid)
}

// ReadProcEnv 读取 /proc/<pid>/environ 里指定环境变量的值，不存在或不可读时为空。
func ReadProcEnv(pid int, key string) string {
	val, _ := fsutil.ProcEnv(pid, key)
	return val
}

// ReadCmdline 读取 /proc/<pid>/cmdline，去掉空段后返回参数切片。
func ReadCmdline(pid int) []string {
	return fsutil.ProcCmdline(pid)
}

// globalValueFlags 是 agy 子命令前可以出现、且值可能写成下一个参数的全局参数（agy 1.6.0 / 1.6.1 的 agy --help）。
var globalValueFlags = map[string]bool{
	"--add-dir": true, "--agent": true, "--conversation": true, "--resume": true, "-r": true, "--effort": true,
	"--hub-port": true, "--input-format": true, "--json-schema": true, "--log-file": true, "--mode": true,
	"--model": true, "--output-format": true, "--print-timeout": true, "--project": true, "--settings": true,
	"-p": true, "--print": true, "--prompt": true, "-i": true, "--prompt-interactive": true,
}

// agySubcommand 返回 agy 命令行里的子命令和它在 argv 里的位置，跳过前面的全局参数；没有子命令（交互式 agy、-p）时是 "" 和 -1。
// 共享 server 的后台进程就把全局参数写在子命令前面：agy --add-dir=… --log-file=… server run。
func agySubcommand(argv []string) (string, int) {
	for i := 1; i < len(argv); i++ {
		if argv[i] == "--" {
			return "", -1
		}
		if !strings.HasPrefix(argv[i], "-") {
			return argv[i], i
		}
		if globalValueFlags[argv[i]] {
			i++
		}
	}
	return "", -1
}

// SharedServerCommand 认出 agy 的共享 server（1.6.0 起的 agy server，后台进程是 agy … server run，前台是 agy server），
// 返回子命令 server 在 argv 里的位置。agy server status/start/stop/restart 是管理它的短命令，不算。
//
// 共享 server 一个进程托管多个会话：agy --server 终端和 Agent View 打开的会话，presence/<id>.lock 都由它持有，
// 附着的终端自己不持锁。它不是用户能退出的会话，向它发信号会连带结束它托管的所有会话。
func SharedServerCommand(argv []string) (int, bool) {
	if len(argv) == 0 || filepath.Base(argv[0]) != "agy" {
		return 0, false
	}
	sub, i := agySubcommand(argv)
	if sub != "server" {
		return 0, false
	}
	arg, ok := subcommandTarget(argv[i+1:])
	return i, ok && (arg == "" || arg == "run")
}

// IsSharedServer 报告命令行是 argv、打开着 targets 的进程是不是共享 server：命令行是 agy server（SharedServerCommand），
// 或持有 serverLock（SharedServerLock）。远程控制的常驻进程也是共享 server，命令行不同，但用的是同一把锁。
func IsSharedServer(argv, targets []string, serverLock string) bool {
	if _, ok := SharedServerCommand(argv); ok {
		return true
	}
	if serverLock == "" {
		return false
	}
	return slices.ContainsFunc(targets, func(target string) bool { return fsutil.TrimDeletedPath(target) == serverLock })
}

// commandSandboxEnv 只出现在 agy 共享 server 执行命令时派生的沙箱进程里（agy 1.6.0 实测），它跑的命令不带。
const commandSandboxEnv = "_EXEBOX_SBOXSERVE"

// IsCommandSandbox 报告 pid 是不是共享 server 执行命令时派生的沙箱进程。它的命令行只有 agy 一项，
// 与独立终端一样，IsAgySessionCmdline 分不出来，按命令行找会话进程时要再用它排除。
func IsCommandSandbox(pid int) bool {
	_, ok := fsutil.ProcEnv(pid, commandSandboxEnv)
	return ok
}

// IsAgySessionCmdline 识别活着的 agy 会话进程（交互式 agy、agy acp 或 zeta-helper host-run --harness agy），
// 排除短命令、-p 单次调用与共享 server（见 SharedServerCommand）。共享 server 的命令沙箱要另用 IsCommandSandbox 排除。
func IsAgySessionCmdline(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	if isHostRunFor(argv, "agy") {
		return true
	}
	if filepath.Base(argv[0]) != "agy" {
		return false
	}
	if len(argv) >= 2 {
		switch argv[1] {
		// --bg-updater 是终端起的后台自更新进程，终端退出后可能还在下载
		case "--version", "-v", "--help", "-h", "--bg-updater":
			return false
		}
	}
	switch sub, at := agySubcommand(argv); sub {
	case "agent", "agents", "changelog", "conversations", "help", "install", "login", "logout", "mcp", "mic-serve",
		"models", "plugin", "plugins", "server", "update", "usage":
		return false
	case "acp":
		return !slices.Contains(argv[1:], "--login")
	case "remote-control":
		// 远程控制的常驻进程（run / start）不会随换号重启，算作还在运行的 agy；
		// status / stop / pair / unpair（1.6.1 新增）及帮助参数是短命令。
		arg, ok := subcommandTarget(argv[at+1:])
		if !ok {
			return false
		}
		switch arg {
		case "status", "stop", "pair", "unpair":
			return false
		default:
			return true
		}
	}
	// -p、--print、--prompt 是单次调用，答完就退出（agy --help）
	return !slices.ContainsFunc(argv[1:], func(arg string) bool {
		name, _, _ := strings.Cut(arg, "=")
		return name == "-p" || name == "--print" || name == "--prompt"
	})
}

// subcommandTarget 扫描子命令后的参数：跳过已知带值选项的参数值、遇 "--" 停止选项解析；
// 任意选项位出现 --help/-h 返回 "", false；否则返回首个非选项位置参数（没有时为空串）与 true。
func subcommandTarget(rest []string) (string, bool) {
	var target string
	hasTarget := false
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if arg == "--" {
			if !hasTarget && i+1 < len(rest) {
				target = rest[i+1]
			}
			break
		}
		if arg == "--help" || arg == "-h" {
			return "", false
		}
		if strings.HasPrefix(arg, "-") {
			if globalValueFlags[arg] {
				i++
			}
			continue
		}
		if !hasTarget {
			target = arg
			hasTarget = true
		}
	}
	return target, true
}

func isHostRunFor(argv []string, harness string) bool {
	if len(argv) < 2 || argv[1] != "host-run" {
		return false
	}
	for i := 2; i < len(argv); i++ {
		if argv[i] == "--" {
			break
		}
		if argv[i] == "--harness="+harness {
			return true
		}
		if argv[i] == "--harness" && i+1 < len(argv) && argv[i+1] == harness {
			return true
		}
	}
	return false
}

func entrypointOfCmdline(pid int) string {
	if slices.Contains(ReadCmdline(pid), "acp") {
		return "sdk-cli"
	}
	return "cli"
}
