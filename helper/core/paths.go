package core

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DirEnv 指定核心的目录（套接字、锁、日志放在里面），盖过默认的 ~/.cache/<ZETA_NAME>/core。测试用它把套接字放到短路径下。
const DirEnv = "ZETA_CORE_DIR"

// maxSocketPath 是 unix 套接字路径的上限：sun_path 108 字节，含结尾的 0。
const maxSocketPath = 107

// ErrRunning 表示已经有一个核心在听，新起的不用再跑。
var ErrRunning = errors.New("another core is already listening")

const lockWait = 5 * time.Second

// Paths 是核心用的几个文件，都在同一个只有本人能进的目录里。
type Paths struct {
	Socket string // core.sock：核心在这里听
	Lock   string // core.lock：持着它的就是正在跑的那个核心，里面写着它的进程号
	Log    string // core.log：serve 拉起核心时，核心的标准错误追加到这里
}

// Locate 算出一个包的核心文件：目录是 $ZETA_CORE_DIR，没设时是 home/.cache/name/core。每个用户、每个包只有一个核心，
// 不按 helper 版本分（新版本的 serve 让旧核心交班，见 docs/core.md「托管进程与核心交班」）。套接字路径超过 unix 套接字的长度上限时报错。
func Locate(home, name string) (Paths, error) {
	return LocateIn(os.Getenv, home, name)
}

// LocateIn 同 Locate，允许调用方注入环境变量读取函数（供测试或独立入口复用路径布局与长度校验）。
func LocateIn(getenv func(string) string, home, name string) (Paths, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	dir := strings.TrimSpace(getenv(DirEnv))
	if dir == "" {
		dir = filepath.Join(strings.TrimRight(home, "/"), ".cache", name, "core")
	}
	base := filepath.Join(dir, "core")
	p := Paths{Socket: base + ".sock", Lock: base + ".lock", Log: base + ".log"}
	if n := len(p.Socket); n > maxSocketPath {
		return Paths{}, fmt.Errorf("core socket path %s is %d bytes, over the %d-byte limit of unix sockets (%s can point to a shorter directory)",
			p.Socket, n, maxSocketPath, DirEnv)
	}
	return p, nil
}

// ResolvePaths 按优先级解析核心套接字与目录：
// ZETA_CORE_DIR -> ZETA_NAME -> ZETA_HOST 前缀 -> 自身软链接/可执行文件路径 -> "zeta"。
func ResolvePaths(getenv func(string) string, argv0, exe string) (Paths, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	home := strings.TrimSpace(getenv("HOME"))
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	name := ResolveZetaName(getenv, argv0, exe)
	return LocateIn(getenv, home, name)
}

// ResolveZetaName 按优先级推导 Zeta 目录名：
// ZETA_NAME -> ZETA_HOST 前缀 -> 自身软链接/可执行文件路径 -> "zeta"。
func ResolveZetaName(getenv func(string) string, argv0, exe string) string {
	if getenv == nil {
		getenv = os.Getenv
	}
	if n := strings.TrimSpace(getenv("ZETA_NAME")); n != "" {
		return n
	}
	if h := strings.TrimSpace(getenv("ZETA_HOST")); h != "" {
		if prefix, _, ok := strings.Cut(h, "/"); ok && prefix != "" {
			return prefix
		}
	}
	for _, candidate := range expandPathCandidates(argv0, exe) {
		if name, ok := inferZetaNameFromPath(candidate); ok {
			return name
		}
	}
	return "zeta"
}

func expandPathCandidates(argv0, exe string) []string {
	var out []string
	if argv0 != "" {
		if filepath.IsAbs(argv0) {
			out = append(out, filepath.Clean(argv0))
		} else if strings.ContainsRune(argv0, filepath.Separator) {
			if abs, err := filepath.Abs(argv0); err == nil {
				out = append(out, abs)
			}
		} else if found, err := exec.LookPath(argv0); err == nil {
			if abs, err := filepath.Abs(found); err == nil {
				out = append(out, abs)
			}
		}
	}
	if exe != "" {
		out = append(out, filepath.Clean(exe))
	}
	return out
}

func inferZetaNameFromPath(p string) (string, bool) {
	binDir := filepath.Dir(filepath.Clean(p))
	if filepath.Base(binDir) != "bin" {
		return "", false
	}
	nameDir := filepath.Dir(binDir)
	name := filepath.Base(nameDir)
	cacheDir := filepath.Dir(nameDir)
	if filepath.Base(cacheDir) != ".cache" || name == "" || name == "." || name == "/" {
		return "", false
	}
	return name, true
}

func (p Paths) dir() string { return filepath.Dir(p.Socket) }

func (p Paths) makeDir() error {
	if err := os.MkdirAll(p.dir(), 0o700); err != nil {
		return err
	}
	return os.Chmod(p.dir(), 0o700)
}

// acquire 拿到锁就返回锁文件（关掉它就放开锁），并把自己的进程号写进去。锁被占着时：套接字连得上说明那个核心
// 在听，返回 ErrRunning；连不上说明它正在起或正在退出，等到它听上或放开锁，最多等 lockWait。
func (p Paths) acquire() (*os.File, error) {
	f, err := os.OpenFile(p.Lock, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := p.waitLock(f, syscall.LOCK_EX, time.Now().Add(lockWait)); err != nil {
		_ = f.Close()
		return nil, err
	}
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return f, nil
}

// WaitForHandover 等旧核心释放锁，或另一位接班者已监听，不改锁文件里的进程号。
func (p Paths) WaitForHandover(deadline time.Time) error {
	f, err := os.Open(p.Lock)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	err = p.waitLock(f, syscall.LOCK_SH, deadline)
	if errors.Is(err, ErrRunning) {
		return nil
	}
	return err
}

func (p Paths) waitLock(f *os.File, mode int, deadline time.Time) error {
	for {
		err := syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB)
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, syscall.EWOULDBLOCK):
			return fmt.Errorf("lock %s: %w", p.Lock, err)
		case listening(p.Socket, deadline):
			return ErrRunning
		case !time.Now().Before(deadline):
			return fmt.Errorf("lock %s is held but nobody listens on %s", p.Lock, p.Socket)
		}
		time.Sleep(min(20*time.Millisecond, time.Until(deadline)))
	}
}

func listening(socket string, deadline time.Time) bool {
	d := net.Dialer{Deadline: deadline}
	c, err := d.Dial("unix", socket)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
