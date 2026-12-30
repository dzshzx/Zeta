package occupancy

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// procStatInfo 是从 /proc/<pid>/stat 解析出的核心字段。
type procStatInfo struct {
	Start   string
	State   byte
	PPID    int
	Kthread bool
}

// alive 报告进程是否仍在运行（排除僵尸 Z 与已消亡 X）。
func (s procStatInfo) alive() bool {
	return s.State != 'Z' && s.State != 'X'
}

// procTable 是读取进程状态与发送信号的内部接缝，生产环境读 /proc，单元测试使用内存假进程表。
type procTable interface {
	SelfPID() int
	PIDs() []int
	Stat(pid int) (procStatInfo, bool)
	Cmdline(pid int) ([]string, bool)
	Env(pid int, key string) (string, bool)
	Envs(pid int, keys ...string) map[string]string
	Cwd(pid int) string
	FDTargets(pid int) []string
	Signal(pid int, sig syscall.Signal) error
}

// osProc 通过 Linux /proc 与系统调用实现 procTable。
type osProc struct{}

func (osProc) SelfPID() int { return os.Getpid() }

func (osProc) PIDs() []int { return fsutil.ProcIDs() }

func (osProc) Stat(pid int) (procStatInfo, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return procStatInfo{}, false
	}
	return parseProcStat(data)
}

func parseProcStat(data []byte) (procStatInfo, bool) {
	const pfKthread = 0x00200000
	i := bytes.LastIndexByte(data, ')')
	if i < 0 {
		return procStatInfo{}, false
	}
	fields := strings.Fields(string(data[i+1:]))
	if len(fields) < 20 || len(fields[0]) == 0 {
		return procStatInfo{}, false
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return procStatInfo{}, false
	}
	flags, err := strconv.ParseUint(fields[6], 10, 64)
	if err != nil {
		return procStatInfo{}, false
	}
	return procStatInfo{
		Start:   fields[19],
		State:   fields[0][0],
		PPID:    ppid,
		Kthread: flags&pfKthread != 0,
	}, true
}

func (osProc) Cmdline(pid int) ([]string, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil, false
	}
	if len(data) == 0 {
		return nil, true
	}
	parts := bytes.Split(data, []byte{0})
	args := make([]string, 0, len(parts))
	for _, part := range parts {
		if len(part) > 0 {
			args = append(args, string(part))
		}
	}
	return args, true
}

func (osProc) Env(pid int, key string) (string, bool) {
	vals := (osProc{}).Envs(pid, key)
	v, ok := vals[key]
	return v, ok
}

func (osProc) Envs(pid int, keys ...string) map[string]string {
	if len(keys) == 0 {
		return nil
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return nil
	}
	want := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		want[k] = struct{}{}
	}
	out := make(map[string]string, len(keys))
	for item := range bytes.SplitSeq(data, []byte{0}) {
		k, v, ok := bytes.Cut(item, []byte{'='})
		if !ok {
			continue
		}
		ks := string(k)
		if _, match := want[ks]; match {
			out[ks] = string(v)
			if len(out) == len(want) {
				break
			}
		}
	}
	return out
}

func (osProc) Cwd(pid int) string {
	cwd, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd")
	if err != nil || strings.HasSuffix(cwd, fsutil.DeletedProcSuffix) {
		return ""
	}
	return cwd
}

func (osProc) FDTargets(pid int) []string { return fsutil.ProcFDTargets(pid) }

func (osProc) Signal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}

// IsSessionCmdline 报告命令行 argv 是否属于 Antigravity、Codex 的会话进程或 host-run 托管守护进程。
func IsSessionCmdline(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	if len(argv) >= 2 && argv[1] == "host-run" {
		return true
	}
	return agystore.IsAgySessionCmdline(argv) || codexstore.IsCodexSessionCmdline(argv)
}

func (m *Manager) running(pid int, start string) bool {
	if pid <= 0 {
		return false
	}
	st, ok := m.proc.Stat(pid)
	return ok && st.alive() && st.Start == start
}

func (m *Manager) aliveSessionProcess(pid int, start string) bool {
	if pid <= 0 {
		return false
	}
	st, ok := m.proc.Stat(pid)
	if !ok || !st.alive() {
		return false
	}
	if start != "" && st.Start != start {
		return false
	}
	argv, ok := m.proc.Cmdline(pid)
	if !ok {
		return false
	}
	if len(argv) == 0 {
		// exec 切换映像期间 /proc/<pid>/cmdline 短暂为空，排除内核线程后仍视为存活。
		return !st.Kthread
	}
	return IsSessionCmdline(argv)
}

func (m *Manager) ancestors(pid int) map[int]bool {
	out := map[int]bool{}
	for range 64 {
		st, ok := m.proc.Stat(pid)
		if !ok || st.PPID <= 1 || out[st.PPID] {
			break
		}
		out[st.PPID] = true
		pid = st.PPID
	}
	return out
}

func (m *Manager) signalHolders(holders []Holder, sig syscall.Signal) map[int]string {
	signaled := map[int]string{}
	for _, h := range holders {
		// 调用方已经挡下共享 server，这里再兜一次底：向它发信号会连带结束它托管的所有会话
		if h.Shared {
			continue
		}
		if m.aliveSessionProcess(h.PID, h.Start) && m.proc.Signal(h.PID, sig) == nil {
			signaled[h.PID] = h.Start
		}
	}
	return signaled
}

func (m *Manager) escalateContext(ctx context.Context, procs map[int]string, grace time.Duration, signals ...syscall.Signal) {
	left := m.waitGoneContext(ctx, procs, grace)
	for _, sig := range signals {
		if len(left) == 0 || (ctx != nil && ctx.Err() != nil) {
			return
		}
		for pid, start := range left {
			if m.running(pid, start) {
				_ = m.proc.Signal(pid, sig)
			}
		}
		wait := m.sigtermWait
		if sig == syscall.SIGKILL {
			wait = m.sigkillWait
		}
		left = m.waitGoneContext(ctx, left, wait)
	}
}

func (m *Manager) waitGoneContext(ctx context.Context, procs map[int]string, limit time.Duration) map[int]string {
	left := make(map[int]string, len(procs))
	for pid, start := range procs {
		left[pid] = start
	}
	deadline := m.now().Add(limit)
	for {
		for pid, start := range left {
			if !m.running(pid, start) {
				delete(left, pid)
			}
		}
		if len(left) == 0 || !m.now().Before(deadline) || !m.sleepContext(ctx, m.pollInterval) {
			return left
		}
	}
}

// SleepContext 休眠 d 或在 ctx 取消时提前返回 false。
func SleepContext(ctx context.Context, d time.Duration) bool {
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	if ctx == nil || ctx.Done() == nil {
		time.Sleep(d)
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (m *Manager) sleepContext(ctx context.Context, d time.Duration) bool {
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	if m.sleep != nil {
		m.sleep(d)
		return ctx == nil || ctx.Err() == nil
	}
	return SleepContext(ctx, d)
}
