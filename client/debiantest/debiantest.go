// Package debiantest 在临时目录里搭一个假的手机本机 Debian：假 su 和假 BusyBox 把 hostlink.DebianEnv 拼出来的
// su → nsenter → unshare → chroot → setpriv 那串命令剥掉，在这台电脑上直接用 bash 跑，环境变量照 Debian 里给的。
// 用法：hostlink.NewDebianEnv 的 Rootfs、Home、BusyBox 填这里的，再 SetSuBinary(Su)。只给测试用。
//
// 这个包不引用 hostlink：hostlink 自己的测试也要用它。
package debiantest

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Fake 是搭好的假 Debian，测试结束时整个目录删掉。
type Fake struct {
	Dir    string // 下面几样都在这个目录里
	Rootfs string // chroot 的目标，只放了 bin/sh（进环境前查它可执行）
	Home   string // Linux 用户的家目录
	// Bin 排在 Debian 里命令的 PATH 最前：放进去的同名程序顶替这台电脑上的（比如假的 ssh）
	Bin     string
	Su      string // 假 su，交给 DebianEnv.SetSuBinary
	BusyBox string // 假 BusyBox，填进 DebianConfig.BusyBox

	SuLog    string // 每进一次环境（每次 su）记一行
	MountLog string // 每次 mount 的参数记一行
	AwkLog   string // 每次 awk 记一行
}

// New 搭一个假 Debian。Windows 上没有 POSIX shell，跳过。
func New(t testing.TB) *Fake {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("假 su 和假 BusyBox 要 POSIX shell")
	}
	// 不用 t.TempDir()：路径要短，OpenSSH 的 ControlPath 这类 Unix 套接字放在家目录下，路径最多一百来个字节
	dir, err := os.MkdirTemp("", "zd-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	f := &Fake{
		Dir:      dir,
		Rootfs:   filepath.Join(dir, "rootfs"),
		Home:     filepath.Join(dir, "home"),
		Bin:      filepath.Join(dir, "bin"),
		Su:       filepath.Join(dir, "fake-su"),
		BusyBox:  filepath.Join(dir, "fake-busybox"),
		SuLog:    filepath.Join(dir, "su.log"),
		MountLog: filepath.Join(dir, "mounts.log"),
		AwkLog:   filepath.Join(dir, "awk.log"),
	}
	for _, p := range []string{filepath.Join(f.Rootfs, "bin"), f.Home, f.Bin} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	su := "#!/bin/sh\n" +
		"printf 'su\\n' >> " + quote(f.SuLog) + "\n" +
		"export FAKE_ROOTFS=" + quote(f.Rootfs) + "\n" +
		"export FAKE_MOUNT_LOG=" + quote(f.MountLog) + "\n" +
		"export FAKE_AWK_LOG=" + quote(f.AwkLog) + "\n" +
		"export FAKE_PATH=" + quote(f.Bin+":"+os.Getenv("PATH")) + "\n" +
		"if [ \"$1\" = \"-c\" ]; then shift; fi\n" +
		"exec /bin/sh -c \"$1\"\n"
	for path, body := range map[string]string{
		// MOUNT_AND_CHROOT 进环境前查 $R/bin/sh 可执行
		filepath.Join(f.Rootfs, "bin", "sh"): "#!/bin/sh\nexit 0\n",
		f.Su:                                 su,
		f.BusyBox:                            busyBox,
	} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// busyBox 是假 BusyBox：nsenter、unshare 直接跑后面的命令，mount、chown 只记下不做，chroot 跳过 setpriv、
// 按 env 给的几个变量在这台电脑上起 bash。
const busyBox = `#!/bin/sh
cmd="$1"; shift
case "$cmd" in
  nsenter)
    while [ $# -gt 0 ]; do
      if [ "$1" = "--" ]; then shift; break; fi
      shift
    done
    exec "$@"
    ;;
  unshare)
    while [ $# -gt 0 ]; do
      case "$1" in
        -m) shift ;;
        --propagation) shift 2 ;;
        *) break ;;
      esac
    done
    exec "$@"
    ;;
  sh) exec /bin/sh "$@" ;;
  grep) exec grep "$@" ;;
  mount)
    [ -n "$FAKE_MOUNT_LOG" ] && printf '%s\n' "$*" >> "$FAKE_MOUNT_LOG"
    exit 0
    ;;
  mkdir)
    for a in "$@"; do
      case "$a" in "$FAKE_ROOTFS"*) mkdir -p "$a" 2>/dev/null || true ;; esac
    done
    exit 0
    ;;
  chown) exit 0 ;;
  ps) exec ps -e -o pid,ppid ;;
  awk)
    [ -n "$FAKE_AWK_LOG" ] && printf 'awk\n' >> "$FAKE_AWK_LOG"
    exec awk "$@"
    ;;
  usleep) exec sleep 0.05 ;;
  chroot)
    shift # rootfs
    [ "$1" = "/usr/bin/env" ] && shift
    [ "$1" = "-i" ] && shift
    # 收下环境变量，跳过 setpriv
    env_home=""; env_user=""; env_tz=""; env_zeta=""; env_lang="C.UTF-8"; env_term="dumb"
    while [ $# -gt 0 ]; do
      case "$1" in
        HOME=*) env_home="${1#HOME=}"; shift ;;
        USER=*) env_user="${1#USER=}"; shift ;;
        TZ=*) env_tz="${1#TZ=}"; shift ;;
        ZETA_NAME=*) env_zeta="${1#ZETA_NAME=}"; shift ;;
        LANG=*) env_lang="${1#LANG=}"; shift ;;
        TERM=*) env_term="${1#TERM=}"; shift ;;
        *=*) shift ;;
        /usr/bin/setpriv)
          shift
          while [ $# -gt 0 ]; do
            case "$1" in --*) shift ;; *) break ;; esac
          done
          break
          ;;
        *) break ;;
      esac
    done
    # 剩下的是 /bin/bash -lc <命令>
    if [ "$1" = "/bin/bash" ] && [ "$2" = "-lc" ]; then
      shift 2
      exec env PATH="$FAKE_PATH" HOME="$env_home" USER="$env_user" LOGNAME="$env_user" \
        LANG="$env_lang" TERM="$env_term" TZ="$env_tz" ZETA_NAME="$env_zeta" /bin/bash -c "$1"
    fi
    exec "$@"
    ;;
  *) exec "$cmd" "$@" ;;
esac
`

// quote 把 s 包成 POSIX shell 的单引号字面量。
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
