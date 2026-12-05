package host

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// legacyDirAlive 判断 dir 是否仍是旧版脚本托管（无 host.sock、含 pid 或 attach.d）且仍在运行的目录。
// 所有主机升级到 host-run 且不再存在旧版托管目录后，可整文件删除本文件及 legacy_test.go，并去掉 DirAlive 中的回退调用。
func legacyDirAlive(dir string) bool {
	if legacyHostProcessAlive(dir) {
		return true
	}
	entries, err := os.ReadDir(filepath.Join(dir, "attach.d"))
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		apid, err := strconv.Atoi(entry.Name())
		if err != nil || apid <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "attach.d", entry.Name()))
		if err != nil {
			continue
		}
		if legacyAttacherAlive(apid, strings.TrimSpace(string(raw))) {
			return true
		}
	}
	return false
}

func legacyHostProcessAlive(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "exit")); !os.IsNotExist(err) {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return false
	}
	state, _, ok := legacyProcStat(pid)
	if !ok || state == 'Z' || state == 'X' {
		return false
	}
	cleanDir := filepath.Clean(dir)
	mark := filepath.Base(filepath.Dir(filepath.Dir(cleanDir))) + "/" + filepath.Base(cleanDir)
	return procHasEnv(pid, []byte("ZETA_HOST="+mark))
}

func legacyAttacherAlive(pid int, wantStart string) bool {
	if wantStart == "" {
		return false
	}
	state, start, ok := legacyProcStat(pid)
	if !ok || state == 'Z' || state == 'X' {
		return false
	}
	return start == wantStart
}

func legacyProcStat(pid int) (state byte, start string, ok bool) {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, "", false
	}
	s := string(data)
	idx := strings.LastIndexByte(s, ')')
	if idx < 0 || idx+2 >= len(s) {
		return 0, "", false
	}
	fields := strings.Fields(s[idx+2:])
	if len(fields) <= 19 || len(fields[0]) == 0 {
		return 0, "", false
	}
	return fields[0][0], fields[19], true
}
