package agystore

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
	presenceDir := filepath.Clean(filepath.Join(agyDir, "presence"))
	if st, err := os.Stat(presenceDir); err != nil || !st.IsDir() {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(presenceDir); err == nil {
		presenceDir = resolved
	}
	prefix := presenceDir + string(filepath.Separator)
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

// SharedServerSessions 从共享 server 打开的文件 targets（ReadFDTargets）里认出它正托管的会话。
//
// 有终端或 Agent View 附着的会话，server 持有 presence/<id>.lock。没人附着、在后台接着跑的会话它不持锁，只开着
// conversations/<id>.db（agy 1.6.0 实测），这种只有 running 说它还在跑时才算：跑完闲下来后 server 约 30 秒才关掉会话库，
// 这段时间它不再写，不算占着。
func SharedServerSessions(agyDir string, targets []string, running func(id string) bool) []string {
	var ids []string
	for _, target := range targets {
		if id, ok := sessionFileID(agyDir, "presence", ".lock", target); ok && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, target := range targets {
		if id, ok := sessionFileID(agyDir, "conversations", ".db", target); ok && !slices.Contains(ids, id) && running(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func sessionFileID(agyDir, sub, ext, target string) (string, bool) {
	dir := filepath.Join(agyDir, sub)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	name, ok := strings.CutPrefix(strings.TrimSuffix(target, " (deleted)"), dir+string(filepath.Separator))
	if !ok {
		return "", false
	}
	id, ok := strings.CutSuffix(name, ext)
	return id, ok && IsSessionID(id)
}

func lockedSessionsForPID(pid int, presencePrefix, wantSession string) []string {
	fdDir := "/proc/" + strconv.Itoa(pid) + "/fd"
	fds, err := os.ReadDir(fdDir)
	if err != nil {
		return nil
	}
	var matched []string
	seen := map[string]bool{}
	for _, fd := range fds {
		id, ok := parseLockFDTarget(fdDir+"/"+fd.Name(), presencePrefix)
		if !ok || seen[id] || (wantSession != "" && id != wantSession) {
			continue
		}
		seen[id] = true
		matched = append(matched, id)
	}
	return matched
}

func parseLockFDTarget(fdPath, presencePrefix string) (string, bool) {
	target, err := os.Readlink(fdPath)
	if err != nil {
		return "", false
	}
	target = strings.TrimSuffix(target, " (deleted)")
	rest, ok := strings.CutPrefix(target, presencePrefix)
	if !ok {
		return "", false
	}
	id, ok := strings.CutSuffix(rest, ".lock")
	return id, ok && IsSessionID(id)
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

// ReadFDTargets 读取 /proc/<pid>/fd 里各描述符指向的路径。
func ReadFDTargets(pid int) []string {
	return fsutil.ProcFDTargets(pid)
}

// ReadCmdline 读取 /proc/<pid>/cmdline，去掉空段后返回参数切片。
func ReadCmdline(pid int) []string {
	return fsutil.ProcCmdline(pid)
}

// globalValueFlags 是 agy 子命令前可以出现、且值可能写成下一个参数的全局参数（agy 1.6.0 的 agy --help）。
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
	for _, arg := range argv[i+1:] {
		if !strings.HasPrefix(arg, "-") {
			return i, arg == "run"
		}
	}
	return i, true
}

// IsAgySessionCmdline 识别活着的 agy 会话进程（交互式 agy、agy acp 或 zeta-helper host-run --harness agy），
// 排除短命令、-p 单次调用与共享 server（见 SharedServerCommand）。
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
		case "--version", "-v", "--help", "-h":
			return false
		case "--bg-updater": // 终端起的后台自更新进程，终端退出后可能还在下载
			return false
		}
	}
	switch sub, _ := agySubcommand(argv); sub {
	case "agent", "agents", "changelog", "conversations", "help", "install", "login", "logout", "mcp", "mic-serve",
		"models", "plugin", "plugins", "server", "update", "usage":
		return false
	case "acp":
		return !slices.Contains(argv[1:], "--login")
	}
	return !slices.Contains(argv[1:], "-p")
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
