package accounts

import "github.com/dzshzx/Zeta/helper/internal/fsutil"

// ReadProcStat 读 /proc/<pid>/stat，返回启动时刻（第 22 项）和状态字符（第 3 项）。
func ReadProcStat(pid int) (start string, state byte, ok bool) {
	return fsutil.ProcStat(pid)
}

// ProcAlive 报告启动时刻为 start 的进程 pid 是否仍存活且不是僵尸进程。
func ProcAlive(pid int, start string) bool {
	cur, state, ok := fsutil.ProcStat(pid)
	return ok && cur == start && state != 'Z'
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

// SessionProcMatch 是按 /proc 认出某个工具会话进程的规则。
// Cmdline 判断命令行是不是该工具的会话进程；Env 按进程环境变量核对它属于当前账号目录；
// SkipMark 非空时，对宿主标记（ZETA_HOST）返回真的进程不算。
type SessionProcMatch struct {
	Kind     string
	Cmdline  func(argv []string) bool
	Env      func(pid int) bool
	SkipMark func(mark string) bool
}

// InspectSessionProc 按 m 检查 pid：排除读不到或已成僵尸的进程，命令行与环境变量都对上时返回空闲状态的 Proc。
func InspectSessionProc(pid int, m SessionProcMatch) (Proc, bool) {
	if _, state, ok := ReadProcStat(pid); !ok || state == 'Z' {
		return Proc{}, false
	}
	argv := ReadCmdline(pid)
	if len(argv) == 0 || !m.Cmdline(argv) || !m.Env(pid) {
		return Proc{}, false
	}
	mark := ReadProcEnv(pid, "ZETA_HOST")
	if m.SkipMark != nil && m.SkipMark(mark) {
		return Proc{}, false
	}
	return Proc{PID: pid, Owner: OwnerFromMark(mark), Status: "idle", Kind: m.Kind}, true
}
