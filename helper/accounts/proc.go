package accounts

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// ReadProcStat 读 /proc/<pid>/stat，返回启动时刻（第 22 项）和状态字符（第 3 项）。
func ReadProcStat(pid int) (start string, state byte, ok bool) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", 0, false
	}
	i := bytes.LastIndexByte(data, ')')
	if i < 0 {
		return "", 0, false
	}
	fields := strings.Fields(string(data[i+1:]))
	if len(fields) < 20 {
		return "", 0, false
	}
	return fields[19], fields[0][0], true
}

// ProcAlive 报告启动时刻为 start 的进程 pid 是否仍存活且不是僵尸进程。
func ProcAlive(pid int, start string) bool {
	cur, state, ok := ReadProcStat(pid)
	return ok && cur == start && state != 'Z'
}

// ReadProcEnv 读取 /proc/<pid>/environ 里指定环境变量的值，不存在或不可读时为空。
func ReadProcEnv(pid int, key string) string {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil || len(data) == 0 {
		return ""
	}
	prefix := []byte(key + "=")
	val := ""
	for item := range bytes.SplitSeq(data, []byte{0}) {
		if v, ok := bytes.CutPrefix(item, prefix); ok {
			val = string(v)
		}
	}
	return val
}

// ReadCmdline 读取 /proc/<pid>/cmdline，去掉空段后返回参数切片。
func ReadCmdline(pid int) []string {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil
	}
	var out []string
	for part := range bytes.SplitSeq(data, []byte{0}) {
		if len(part) > 0 {
			out = append(out, string(part))
		}
	}
	return out
}
