package occupancy

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	// LegacyClientFile 是传统托管目录里记录客户端设备 JSON 的文件名。
	LegacyClientFile = "client"
	// LegacyReleasedMark 是释放托管进程前留下的记号文件名。
	LegacyReleasedMark = "released"

	fifoLockWait = 2 * time.Second
)

var (
	sessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)
	sessionInLog     = regexp.MustCompile(`"session_id"\s*:\s*"([0-9a-fA-F-]{8,64})"`)
)

// LegacyHostBackend 适配传统的 ~/.cache/zeta*/hosts/<key> 托管目录（pid/harness/session/out.jsonl/in/client）。
type LegacyHostBackend struct {
	Home       string
	IsBusyFunc func(dir string) bool
	proc       procTable
}

func (b *LegacyHostBackend) procImpl() procTable {
	if b.proc != nil {
		return b.proc
	}
	return osProc{}
}

// ListHosts 列出所有 Zeta 包下当前仍在运行的托管进程。
func (b *LegacyHostBackend) ListHosts() []HostedProcess {
	cache := filepath.Join(strings.TrimRight(b.Home, "/"), ".cache")
	pkgs, err := os.ReadDir(cache)
	if err != nil {
		return nil
	}
	var out []HostedProcess
	for _, pkg := range pkgs {
		if !pkg.IsDir() || !strings.HasPrefix(pkg.Name(), "zeta") {
			continue
		}
		hostsDir := filepath.Join(cache, pkg.Name(), "hosts")
		entries, err := os.ReadDir(hostsDir)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			dir := filepath.Join(hostsDir, ent.Name())
			if hp, ok := b.inspectHostDir(dir, pkg.Name()); ok {
				out = append(out, hp)
			}
		}
	}
	return out
}

func (b *LegacyHostBackend) inspectHostDir(dir, pkg string) (HostedProcess, bool) {
	pid, known := readPidFile(filepath.Join(dir, "pid"))
	if !known || !b.hostRunning(dir, pid) {
		return HostedProcess{}, false
	}
	return HostedProcess{
		Dir:     dir,
		Package: pkg,
		PID:     pid,
		Harness: sessionproto.NormalizeHarness(readTrimmed(filepath.Join(dir, "harness"))),
		Session: HostSessionNow(dir),
		Device:  b.DeviceOf(dir),
	}, true
}

func (b *LegacyHostBackend) hostRunning(dir string, pid int) bool {
	if _, err := os.Stat(filepath.Join(dir, "exit")); err == nil {
		return false
	}
	p := b.procImpl()
	st, ok := p.Stat(pid)
	if !ok || !st.alive() {
		return false
	}
	argv, ok := p.Cmdline(pid)
	if !ok {
		return false
	}
	if len(argv) == 0 {
		return !st.Kthread
	}
	return IsSessionCmdline(argv)
}

// SessionOf 返回传统托管目录 dir 当前承载的会话号。
func (b *LegacyHostBackend) SessionOf(dir string) string {
	return HostSessionNow(dir)
}

// DeviceOf 读取传统托管目录 dir 中的 client 设备记录。
func (b *LegacyHostBackend) DeviceOf(dir string) Device {
	var d Device
	if data, err := os.ReadFile(filepath.Join(dir, LegacyClientFile)); err == nil {
		_ = json.Unmarshal(data, &d)
	}
	return d
}

// IsBusy 报告传统托管目录 dir 中的进程当前是否正忙。
func (b *LegacyHostBackend) IsBusy(dir string) bool {
	if b.IsBusyFunc == nil {
		return true
	}
	return b.IsBusyFunc(dir)
}

// RequestRelease 在传统托管目录写下 released 记号并向输入管道写入 end_session 控制请求。
func (b *LegacyHostBackend) RequestRelease(dir string) error {
	_ = os.WriteFile(filepath.Join(dir, LegacyReleasedMark), nil, 0o644)
	return writeFifo(dir, `{"type":"control_request","request_id":"zeta-release","request":{"subtype":"end_session"}}`+"\n")
}

// HostSessionNow 返回托管目录 dir 当前的会话号：优先取 out.jsonl 末尾最新的 session_id，其次取启动时写入的 session 文件。
func HostSessionNow(dir string) string {
	if s := LastSessionID(filepath.Join(dir, "out.jsonl")); s != "" {
		return s
	}
	return StartedSession(dir)
}

// StartedSession 返回托管目录 dir 中启动时写下的会话号，格式非法或不存在时返回空串。
func StartedSession(dir string) string {
	if s := readTrimmed(filepath.Join(dir, "session")); sessionIDPattern.MatchString(s) {
		return s
	}
	return ""
}

// LastSessionID 返回输出日志 path 末尾 64 KB 中最后一条 session_id。
func LastSessionID(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return ""
	}
	start := max(0, size-65536)
	buf := make([]byte, size-start)
	n, err := f.ReadAt(buf, start)
	if err != nil && err != io.EOF {
		return ""
	}
	found := sessionInLog.FindAllSubmatch(buf[:n], -1)
	if len(found) == 0 {
		return ""
	}
	return string(found[len(found)-1][1])
}

func writeFifo(dir, line string) error {
	if lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644); err == nil {
		defer lock.Close()
		deadline := time.Now().Add(fifoLockWait)
		for syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
	}
	f, err := os.OpenFile(filepath.Join(dir, "in"), os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := f.WriteString(line)
	if err == nil && n < len(line) {
		return errors.New("short write")
	}
	return err
}

func readPidFile(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid, err == nil && pid > 0
}

func readTrimmed(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
