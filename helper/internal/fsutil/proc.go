package fsutil

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ProcStart 是进程的启动时刻（/proc/<pid>/stat 第 22 项，开机后的时钟滴答数，原样的文字），用来识别 pid 被别的进程复用。
func ProcStart(pid int) (string, bool) {
	start, _, ok := ProcStat(pid)
	return start, ok
}

// ProcStat 读一次 /proc/<pid>/stat，给出启动时刻（同 ProcStart）和状态（第 3 项，比如 R、S、Z）。
func ProcStat(pid int) (start string, state byte, ok bool) {
	fields := procStatFields(pid)
	if len(fields) < 20 {
		return "", 0, false
	}
	return fields[19], fields[0][0], true
}

// ProcLinks 读一次 /proc/<pid>/stat，给出状态（第 3 项）、父进程、进程组与会话（第 4 至 6 项）。
// 这几项进程 exec 途中、清空环境以后都照样读得到，按归属找后代靠它们。
func ProcLinks(pid int) (state byte, ppid, pgrp, sid int, ok bool) {
	fields := procStatFields(pid)
	if len(fields) < 4 {
		return 0, 0, 0, 0, false
	}
	var err [3]error
	ppid, err[0] = strconv.Atoi(fields[1])
	pgrp, err[1] = strconv.Atoi(fields[2])
	sid, err[2] = strconv.Atoi(fields[3])
	if err[0] != nil || err[1] != nil || err[2] != nil {
		return 0, 0, 0, 0, false
	}
	return fields[0][0], ppid, pgrp, sid, true
}

func procStatFields(pid int) []string {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	i := bytes.LastIndexByte(data, ')')
	if i < 0 {
		return nil
	}
	return strings.Fields(DecodeString(data[i+1:]))
}

// ProcArgv 是进程的命令行各段（按 NUL 分开，末尾那段通常是空的）。
func ProcArgv(pid int) ([][]byte, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil, false
	}
	return bytes.Split(data, []byte{0}), true
}

// ProcCmdline 读取 /proc/<pid>/cmdline，去掉空段后返回参数切片。
func ProcCmdline(pid int) []string {
	parts, ok := ProcArgv(pid)
	if !ok {
		return nil
	}
	var out []string
	for _, part := range parts {
		if len(part) > 0 {
			out = append(out, string(part))
		}
	}
	return out
}

// ProcStarted 是进程启动的时刻（秒，Unix 时间）；进程不在了时 ok 为假。
// 启动时刻读到了、但换算不出来时给 0：当它很早以前就在了，按时间判断的东西一律不删。
func ProcStarted(pid int) (float64, bool) {
	ticks, ok := ProcStart(pid)
	if !ok {
		return 0, false
	}
	boot, ok := bootTime()
	n, err := strconv.ParseInt(ticks, 10, 64)
	if !ok || err != nil {
		return 0, true
	}
	return float64(boot) + float64(n)/float64(clockTicks()), true
}

func bootTime() (int64, bool) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(line, "btime "); ok {
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				return 0, false
			}
			n, err := strconv.ParseInt(fields[0], 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// clockTicks 是每秒的时钟滴答数（sysconf(_SC_CLK_TCK)，内核经辅助向量 AT_CLKTCK 给出）；读不到时取 Linux 的惯用值 100。
func clockTicks() int64 {
	const atClkTck = 17
	data, err := os.ReadFile("/proc/self/auxv")
	if err != nil || strconv.IntSize != 64 {
		return 100
	}
	for i := 0; i+16 <= len(data); i += 16 {
		if binary.NativeEndian.Uint64(data[i:]) == atClkTck {
			if v := binary.NativeEndian.Uint64(data[i+8:]); v > 0 {
				return int64(v)
			}
		}
	}
	return 100
}

// ProcHome 是进程的 HOME 环境变量（真实路径）；读不了（别的用户的进程）、没有时 ok 为假。
func ProcHome(pid int) (string, bool) {
	home, ok := ProcEnv(pid, "HOME")
	if !ok {
		return "", false
	}
	return RealPath(home), true
}

// ProcEnv 是进程启动时的环境变量 name（/proc/<pid>/environ，进程起来后自己改的看不到）；读不了（别的用户的进程）、没有时 ok 为假。
func ProcEnv(pid int, name string) (string, bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return "", false
	}
	for _, item := range bytes.Split(data, []byte{0}) {
		if v, ok := bytes.CutPrefix(item, []byte(name+"=")); ok {
			return DecodeString(v), true
		}
	}
	return "", false
}

// ProcFDTargets 是进程 pid 打开的各描述符指向的路径；读不到的跳过。
func ProcFDTargets(pid int) []string {
	dir := "/proc/" + strconv.Itoa(pid) + "/fd"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	targets := make([]string, 0, len(entries))
	for _, e := range entries {
		if target, err := os.Readlink(dir + "/" + e.Name()); err == nil {
			targets = append(targets, target)
		}
	}
	return targets
}

// ResolvedPrefix 是 dir 下子目录 sub 解析符号链接后的路径加上分隔符。ProcFDTargets 给出的是解析后的路径，
// 拿它比对前要这样换算；扫描时算一次，不要逐个目标算。
func ResolvedPrefix(dir, sub string) string {
	dir = filepath.Clean(filepath.Join(dir, sub))
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir + string(filepath.Separator)
}

const (
	// HostMark 是托管进程环境变量名，值为 <包名>/<托管标识>（例如 zeta/abc 或 zeta-dev/abc）。
	HostMark = "ZETA_HOST"
	// DeletedProcSuffix 是 Linux /proc/<pid>/{exe,fd/*} 指向已被替换或删除文件时的后缀。
	DeletedProcSuffix = " (deleted)"
)

// TrimDeletedPath 去掉 Linux /proc 路径末尾的 " (deleted)" 后缀。
func TrimDeletedPath(p string) string {
	return strings.TrimSuffix(p, DeletedProcSuffix)
}

// IDsIn 从进程打开的文件 targets（ProcFDTargets）里取出 prefix（ResolvedPrefix）下名为「id+ext」、valid(id) 为真的文件
// 对应的 id（会话号），去重，保持先后。已删掉的文件（目标带 " (deleted)"）照样算。
func IDsIn(targets []string, prefix, ext string, valid func(string) bool) []string {
	return idsIn(targets, prefix, ext, valid, true)
}

// LiveIDsIn 同 IDsIn，但忽略已从文件系统删除的目标（路径末尾带 " (deleted)"）。
func LiveIDsIn(targets []string, prefix, ext string, valid func(string) bool) []string {
	return idsIn(targets, prefix, ext, valid, false)
}

func idsIn(targets []string, prefix, ext string, valid func(string) bool, includeDeleted bool) []string {
	var ids []string
	for _, target := range targets {
		if !includeDeleted && strings.HasSuffix(target, DeletedProcSuffix) {
			continue
		}
		name, ok := strings.CutPrefix(TrimDeletedPath(target), prefix)
		if !ok {
			continue
		}
		if id, ok := strings.CutSuffix(name, ext); ok && valid(id) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// ReplaceEnv 按 KEY= 前缀（大小写精确匹配）移除 base 中将被 overrides 覆盖的环境变量，并在末尾追加 overrides。
func ReplaceEnv(base []string, overrides ...string) []string {
	if len(overrides) == 0 {
		return slices.Clone(base)
	}
	keys := make(map[string]struct{}, len(overrides))
	for _, kv := range overrides {
		if k, _, ok := strings.Cut(kv, "="); ok && k != "" {
			keys[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok {
			if _, drop := keys[k]; drop {
				continue
			}
		}
		out = append(out, kv)
	}
	return append(out, overrides...)
}

// ProcIDs 是 /proc 下的进程号。
func ProcIDs() []int {
	var pids []int
	for _, name := range Children("/proc") {
		if IsDigits(name) {
			if pid, err := strconv.Atoi(name); err == nil {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}
