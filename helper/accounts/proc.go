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
