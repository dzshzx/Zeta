package accounts

import (
	"context"
	"log"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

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
	mark := ReadProcEnv(pid, fsutil.HostMark)
	if m.SkipMark != nil && m.SkipMark(mark) {
		return Proc{}, false
	}
	return Proc{PID: pid, Owner: OwnerFromMark(mark), Status: "idle", Kind: m.Kind}, true
}

// ServiceBinary 返回重启常驻服务用的 CLI 路径：优先用该进程自己的可执行文件（去掉自更新后的 " (deleted)" 后缀），
// 路径不存在时按 cli 与家目录回退查找。
func ServiceBinary(pid int, cli, home string) string {
	if exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe"); err == nil {
		exe = fsutil.TrimDeletedPath(exe)
		if info, err := os.Stat(exe); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return exe
		}
	}
	return harnessdef.LookCLI(cli, home)
}

// WithoutEnv 从环境变量切片 env 中原地剔除 ZETA_HOST 及 extra 指定的键。
func WithoutEnv(env []string, extra ...string) []string {
	return slices.DeleteFunc(env, func(kv string) bool {
		if strings.HasPrefix(kv, fsutil.HostMark+"=") {
			return true
		}
		for _, key := range extra {
			if strings.HasPrefix(kv, key+"=") {
				return true
			}
		}
		return false
	})
}

// ExecServiceRestart 在 ctx 与 timeout 双重约束下执行常驻服务重启命令，返回合并输出、错误及是否因外层上下文取消而中止。
// 不使用整组 SIGKILL，避免中断重启 CLI 时误杀已拉起但尚未脱离进程组的新常驻服务；取消时记录告警日志。
func ExecServiceRestart(ctx context.Context, timeout time.Duration, logLabel, bin string, args, env []string, dir string) (out string, err error, cancelled bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		log.Printf("%s（已跳过，上下文已取消）: %v", logLabel, ctx.Err())
		return "", ctx.Err(), true
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(rctx, bin, args...)
	cmd.Env = env
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.WaitDelay = time.Second
	raw, err := cmd.CombinedOutput()
	if err != nil && ctx.Err() != nil {
		log.Printf("%s（因核心退出/上下文取消中止）: %v", logLabel, ctx.Err())
		return string(raw), err, true
	}
	return string(raw), err, false
}

// RunServiceRestart 在 ctx 与 timeout 双重约束下执行常驻服务重启命令。
// 不使用整组 SIGKILL，避免中断重启 CLI 时误杀已拉起但尚未脱离进程组的新常驻服务；取消时记录告警日志。
func RunServiceRestart(ctx context.Context, timeout time.Duration, logLabel, bin string, args, env []string, dir string) {
	out, err, cancelled := ExecServiceRestart(ctx, timeout, logLabel, bin, args, env, dir)
	if err != nil && !cancelled {
		log.Printf("%s: %v: %s", logLabel, err, LastLine(out))
	}
}
