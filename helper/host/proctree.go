package host

import (
	"os"
	"slices"
	"syscall"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// 托管进程停止时要连带结束它拉起的全部后代。归属按进程关系认：
//   - 父子：根进程（外部 CLI 子进程）的子孙；
//   - 进程组：组长是已认定的后代（桥接按 Setpgid 起的子进程，组里的孙进程父进程先退了也跟着组走）；
//   - 会话：host-run 由 spawnDaemon 以 Setsid 起成会话首进程，同一会话里的进程都是它拉起的，父进程先退、被收养的孤儿也在里面。
//
// 环境标记 ZETA_HOST=<mark> 只作补充，认自己另开了会话又脱离了父子链的后代：/proc/<pid>/environ 只是进程启动时的环境，
// 正在 exec 的进程读出来是空的，用 env -i 清空了环境的后代更没有标记，只靠它会漏。
//
// host-run 不是会话首进程时（测试里在测试进程内直接跑守护进程），会话和它自己所在的进程组都不是它独占的，不按这两项认。

// hostedPasses 是发 SIGKILL 时最多扫几遍：扫描和发信号之间刚 fork 出来的进程，下一遍按进程组、会话还能认出来。
const hostedPasses = 4

// signalHosted 给托管 mark 的后代发信号 sig。root 是外部 CLI 子进程（进程内桥接时为 nil）：先认出它的后代再给它发信号，
// 免得它先退了、子孙被收养后父子链断开；它自己经 os.Process 发（不怕进程号被复用），不在按 /proc 认出的那批里重复发。
// 发 SIGKILL 时重扫到没有新进程为止（至多 hostedPasses 遍），SIGTERM 只发一遍，给进程留自己收尾的机会。
func signalHosted(mark string, root *os.Process, sig syscall.Signal) {
	rootPID := 0
	if root != nil {
		rootPID = root.Pid
	}
	sent := map[int]bool{}
	for pass := range hostedPasses {
		pids := hostedPIDs(mark, rootPID)
		if pass == 0 && root != nil {
			_ = root.Signal(sig)
		}
		fresh := false
		for _, p := range pids {
			if !sent[p] {
				sent[p] = true
				fresh = true
				_ = syscall.Kill(p, sig)
			}
		}
		if !fresh || sig != syscall.SIGKILL {
			return
		}
	}
}

type procLink struct{ ppid, pgrp, sid int }

// hostedPIDs 是托管 mark 的后代进程号（从小到大），不含 root、本进程和本进程的祖先，也不含已成僵尸的。
func hostedPIDs(mark string, root int) []int {
	self := os.Getpid()
	procs := map[int]procLink{}
	for _, pid := range fsutil.ProcIDs() {
		if state, ppid, pgrp, sid, ok := fsutil.ProcLinks(pid); ok && state != 'Z' && state != 'X' {
			procs[pid] = procLink{ppid, pgrp, sid}
		}
	}
	leader := procs[self].sid == self
	excluded := map[int]bool{0: true, 1: true, self: true, root: true}
	for p := procs[self].ppid; p > 1 && !excluded[p]; p = procs[p].ppid {
		excluded[p] = true
	}

	in := map[int]bool{}
	if root > 0 {
		in[root] = true
	}
	if leader {
		in[self] = true
	}
	if mark != "" {
		for pid := range procs {
			if !excluded[pid] && procHasMark(pid, mark) {
				in[pid] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for pid, l := range procs {
			if in[pid] || excluded[pid] {
				continue
			}
			if in[l.ppid] || in[l.pgrp] || (leader && l.sid == self) {
				in[pid] = true
				changed = true
			}
		}
	}

	var out []int
	for pid := range in {
		if !excluded[pid] {
			out = append(out, pid)
		}
	}
	slices.Sort(out)
	return out
}

// procHasMark：进程 pid 启动时的环境里 ZETA_HOST 是 mark。
func procHasMark(pid int, mark string) bool {
	v, ok := fsutil.ProcEnv(pid, "ZETA_HOST")
	return ok && v == mark
}
