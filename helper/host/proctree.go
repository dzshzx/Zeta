package host

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// 托管进程停止时要连带结束它拉起的全部后代。归属按进程关系认：
//   - 父子：根进程（外部 CLI 子进程）的子孙；
//   - 进程组：组长是已认定的后代（桥接按 Setpgid 起的子进程，组里的孙进程父进程先退了也跟着组走）；
//   - 会话：host-run 起来后自己开新会话（detachSession），之后同一会话里的进程都是它拉起的，父进程先退、被收养的孤儿也在里面。
//     登录 shell 读 profile 时用 & 起的后台进程（如转发 ssh-agent 的 socat）在开新会话之前就有了，留在原来的会话里；
//     它们的父进程虽然是 host-run（shell exec 成了它），但本进程不当起点，不会被认进来。
//
// 环境标记 ZETA_HOST=<mark> 只作补充，认自己另开了会话又脱离了父子链的后代：/proc/<pid>/environ 只是进程启动时的环境，
// 正在 exec 的进程读出来是空的，用 env -i 清空了环境的后代更没有标记，只靠它会漏。
//
// host-run 不是会话首进程时（测试里在测试进程内直接跑守护进程），会话和它自己所在的进程组都不是它独占的，不按这两项认。
//
// 工具自管的常驻服务（agy 的共享 server、Codex 的常驻后台服务）及其子孙不算后代：在托管的对话里拉起时它带着 ZETA_HOST、
// 可能也还在这个会话里，但它同时托管着终端、Agent View、远程控制打开的对话，不随这个对话结束。

// detachSession 让 host-run 自成一个会话：托管的进程不随起它的那一方（核心、终端）的会话一起收到信号，停止时按会话认后代。
// 在登录 shell exec 成 host-run 之后才开（spawnDaemon 不给 shell 设 Setsid），shell 读 profile 时拉起的后台进程不进这个会话。
// 已经是进程组组长时 setsid 会失败，这时照旧在原来的会话里，按父子、进程组与标记认后代。
func detachSession() {
	_, _ = syscall.Setsid()
}

// hostedPasses 是发 SIGKILL 时最多扫几遍：扫描和发信号之间刚 fork 出来的进程，下一遍按进程组、会话还能认出来。
const hostedPasses = 4

// hostRoot 是外部 CLI 子进程：start 是起它时读到的启动时刻（fsutil.ProcStart），认后代前核对，
// 它退出被回收、进程号又被别的进程复用时不把那个进程的子孙当成后代。
type hostRoot struct {
	proc  *os.Process
	start string
}

// signalHosted 给托管 mark 的后代发信号 sig。root 是外部 CLI 子进程（进程内桥接时为 nil）：先认出它的后代再给它发信号，
// 免得它先退了、子孙被收养后父子链断开；它自己经 os.Process 发（不怕进程号被复用），不在按 /proc 认出的那批里重复发。
// 发 SIGKILL 时重扫到没有新进程为止（至多 hostedPasses 遍），SIGTERM 只发一遍，给进程留自己收尾的机会。
func signalHosted(mark string, root *hostRoot, sig syscall.Signal) {
	rootPID, rootStart := 0, ""
	if root != nil {
		rootPID, rootStart = root.proc.Pid, root.start
	}
	sent := map[int]bool{}
	for pass := range hostedPasses {
		pids := hostedPIDs(mark, rootPID, rootStart)
		if pass == 0 && root != nil {
			_ = root.proc.Signal(sig)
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

type procLink struct {
	ppid, pgrp, sid int
	zombie          bool
}

// hostedPIDs 是托管 mark 的后代进程号（从小到大），不含 root、本进程和本进程的祖先，也不含已成僵尸的。
// root 的启动时刻和 rootStart 对不上（已回收、进程号被复用）时不拿它当起点。僵尸进程（还没被回收，进程号不会被复用）
// 照样参与认亲：已退出的进程组组长、父进程身后的子孙仍要认出来，只是不给僵尸本身发信号。
func hostedPIDs(mark string, root int, rootStart string) []int {
	self := os.Getpid()
	procs := scanProcs()
	leader := procs[self].sid == self
	excluded := excludedPIDs(procs, self, root)
	in := hostedSeeds(procs, excluded, mark, root, rootStart)
	growHosted(procs, excluded, in, leader, self)
	if len(in) == 0 {
		return nil
	}
	// 仅在存在待结束候选进程时才扫描共享服务并重算，避免已清空的后续轮次重复读全系统 /proc/<pid>/cmdline。
	if excludeSharedServices(procs, excluded, nil) {
		in = hostedSeeds(procs, excluded, mark, root, rootStart)
		growHosted(procs, excluded, in, leader, self)
	}

	var out []int
	for pid := range in {
		if !excluded[pid] && !procs[pid].zombie {
			out = append(out, pid)
		}
	}
	slices.Sort(out)
	return out
}

// killAbortedSession 在启动超时且 host-run 已被回收后清理其独立会话。
// 登录脚本在 detachSession 前派生的后台进程留在原会话，不能按父子关系或同名标记把它们算进去。
func killAbortedSession(sid int) {
	for range hostedPasses {
		procs := scanProcs()
		if _, reused := procs[sid]; reused || sid <= 1 {
			return
		}
		in := make(map[int]bool)
		excluded := excludedPIDs(procs, os.Getpid(), sid)
		growHosted(procs, excluded, in, true, sid)
		if len(in) > 0 && excludeSharedServices(procs, excluded, in) {
			in = make(map[int]bool)
			growHosted(procs, excluded, in, true, sid)
		}
		live := false
		for pid := range in {
			if !procs[pid].zombie {
				live = true
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		if !live {
			return
		}
	}
}

// scanProcs 读一遍 /proc 里每个进程的父进程、进程组与会话（已彻底退出的 X 不算）。
func scanProcs() map[int]procLink {
	procs := map[int]procLink{}
	for _, pid := range fsutil.ProcIDs() {
		if state, ppid, pgrp, sid, ok := fsutil.ProcLinks(pid); ok && state != 'X' {
			procs[pid] = procLink{ppid, pgrp, sid, state == 'Z'}
		}
	}
	return procs
}

// excludedPIDs 是永远不算后代的进程号：0、1、本进程、根进程（它另经 os.Process 发信号）与本进程的祖先。
func excludedPIDs(procs map[int]procLink, self, root int) map[int]bool {
	excluded := map[int]bool{0: true, 1: true, self: true, root: true}
	for p := procs[self].ppid; p > 1 && !excluded[p]; p = procs[p].ppid {
		excluded[p] = true
	}
	return excluded
}

// agyServerLock 是 agy 共享 server 持有的锁文件路径的结尾。不知道是谁的家目录，只比最后两段：agy 数据目录可能是指向
// 别的名字的符号链接，fd 目标是解析后的路径。按锁认也认得出命令行不是 agy server 的远程控制常驻进程；
// server 刚起、还没拿到锁的那一会儿认不出。
const agyServerLock = "/" + harnessdef.AgyServerLock

// excludeSharedServices 把工具自管的常驻服务和它们的子孙（替各个对话执行的命令）加进 excluded，返回是否命中了常驻服务。
// candidates 非空时仅检查该集合内的进程（用于无外部种子的 killAbortedSession），为空时扫描全部 procs。
// 服务自成会话或进程组时，同一会话、进程组里的也算：它替对话起的后台命令在中间那层退出、被收养后断了父子链，还在这里面。
// 服务不是会话首进程、也不是组长时，这种被收养的命令和托管的后代分不出来，照旧算后代。
func excludeSharedServices(procs map[int]procLink, excluded map[int]bool, candidates map[int]bool) bool {
	var stack []int
	if candidates != nil {
		for pid := range candidates {
			if l, ok := procs[pid]; ok && !l.zombie && !excluded[pid] && isSharedService(pid) {
				stack = append(stack, pid)
			}
		}
	} else {
		for pid, l := range procs {
			if !l.zombie && !excluded[pid] && isSharedService(pid) {
				stack = append(stack, pid)
			}
		}
	}
	if len(stack) == 0 {
		return false
	}
	services := map[int]bool{}
	for _, pid := range stack {
		services[pid] = true
	}
	children := map[int][]int{}
	for pid, l := range procs {
		children[l.ppid] = append(children[l.ppid], pid)
		if services[l.sid] || services[l.pgrp] {
			stack = append(stack, pid)
		}
	}
	for len(stack) > 0 {
		pid := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if excluded[pid] {
			continue
		}
		excluded[pid] = true
		stack = append(stack, children[pid]...)
	}
	return true
}

// isSharedService 报告 pid 是不是 agy 的共享 server（命令名是 agy、持有 agyServerLock）或 Codex 的常驻后台服务。
func isSharedService(pid int) bool {
	argv := fsutil.ProcCmdline(pid)
	if harnessdef.IsCodexManagedDaemonCmdline(argv) {
		return true
	}
	if len(argv) == 0 || filepath.Base(argv[0]) != "agy" {
		return false
	}
	return slices.ContainsFunc(fsutil.ProcFDTargets(pid), func(target string) bool {
		return strings.HasSuffix(fsutil.TrimDeletedPath(target), agyServerLock)
	})
}

func hostedSeeds(procs map[int]procLink, excluded map[int]bool, mark string, root int, rootStart string) map[int]bool {
	in := map[int]bool{}
	if start, ok := fsutil.ProcStart(root); root > 0 && rootStart != "" && ok && start == rootStart {
		in[root] = true
	}
	if mark == "" {
		return in
	}
	for pid, l := range procs {
		if !excluded[pid] && !l.zombie && procHasMark(pid, mark) {
			in[pid] = true
		}
	}
	return in
}

func growHosted(procs map[int]procLink, excluded, in map[int]bool, leader bool, self int) {
	for changed := true; changed; {
		changed = false
		for pid, l := range procs {
			if !in[pid] && !excluded[pid] && (in[l.ppid] || in[l.pgrp] || (leader && l.sid == self)) {
				in[pid] = true
				changed = true
			}
		}
	}
}

func procHasMark(pid int, mark string) bool {
	v, ok := fsutil.ProcEnv(pid, "ZETA_HOST")
	return ok && v == mark
}
