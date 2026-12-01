package hostlink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

// 本机 Debian 环境常量，对齐 Kotlin 侧 LinuxEnv.kt 与 SharedFolders.kt。
const (
	LocalBackendID    = "local"
	DebianOwnBase     = "/data/local/zeta/debian"
	DebianOwnRootfs   = DebianOwnBase + "/rootfs"
	DebianWorkspace   = "/data/local/zeta/workspace"
	DebianOwnImage    = DebianOwnBase + "/rootfs.img"
	DebianImageScript = "/data/local/zeta/image.sh"
	SharedLinuxRoot   = "/mnt/shared"
)

// DebianConfig 描述本机 Debian 环境里执行命令所需的配置（对齐 Kotlin 的 LinuxEnvConfig）。
type DebianConfig struct {
	Rootfs      string // Debian rootfs 目录（如 /data/local/zeta/debian/rootfs）
	User        string // Linux 用户名
	UID         int    // Linux UID
	GID         int    // Linux GID
	Home        string // Linux 用户家目录
	DefaultCwd  string // 新对话默认工作目录（空时回退 Home 或 /workspace）
	BusyBox     string // 可选 BusyBox 路径；为空时自动搜索 ksu/magisk/ap 自带的 BusyBox
	LinuxName   string // ZETA_NAME（正式版 "zeta"，测试版 "zeta-dev"）；空时默认 "zeta"
	AndroidUser int    // Android 用户编号（用于 /sdcard -> /data/media/<n> 映射）
	DisplayName string // 错误提示与界面用的名字（空时默认 "local"）
}

// SharedFolder 是一个共享文件夹：Android 侧 Source 在 Debian 里绑到 /mnt/shared/<Name>。
type SharedFolder struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

var emulatedStorageRe = regexp.MustCompile(`^/storage/emulated/(\d+)(/.*)?$`)

// BindSource 计算共享文件夹在 Android 侧实际绑定的源目录：内部存储 FUSE 路径（/sdcard、/storage/emulated/N 等）
// 在 chroot 内普通用户无法访问，改绑底层真实目录 /data/media/<n>；其余路径保持原样（对齐 SharedFolders.bindSource）。
func BindSource(source string, androidUser int) string {
	if m := emulatedStorageRe.FindStringSubmatch(source); m != nil {
		return "/data/media/" + m[1] + m[2]
	}
	primary := "/data/media/" + strconv.Itoa(androidUser)
	for _, alias := range []string{"/sdcard", "/storage/self/primary", "/mnt/sdcard"} {
		if source == alias {
			return primary
		}
		if rest, ok := strings.CutPrefix(source, alias+"/"); ok {
			return primary + "/" + rest
		}
	}
	return source
}

// MountSpec 生成传给进环境脚本 $9 的共享文件夹挂载表：每行「名字<Tab>实际绑定源目录」（对齐 SharedFolders.mountSpec）。
func MountSpec(folders []SharedFolder, androidUser int) string {
	lines := make([]string, 0, len(folders))
	for _, f := range folders {
		lines = append(lines, f.Name+"\t"+BindSource(f.Source, androidUser))
	}
	return strings.Join(lines, "\n")
}

// mountImageScript：镜像尚未挂载时先挂上（对齐 LinuxEnv.MOUNT_IMAGE）。
const mountImageScript = `[ -f ` + DebianOwnImage + ` ] && ! "$BB" grep -q ' ` + DebianOwnRootfs + ` ' /proc/1/mounts && ` +
	`"$BB" sh ` + DebianImageScript + ` "$BB" mount >&2; `

// searchBusyBox 依次找 ksu/magisk/ap 自带的 BusyBox，找到时设进 BB，找不到时 BB 为空。
const searchBusyBox = `BB=; for b in /data/adb/ksu/bin/busybox /data/adb/magisk/busybox /data/adb/ap/bin/busybox; do ` +
	`[ -x "$b" ] && BB=$b && break; done; `

const defaultFindBusyBox = searchBusyBox + `[ -n "$BB" ] || { echo 'zeta: busybox not found' >&2; exit 126; }; `

func findBusyBoxScript(custom string) string {
	if custom != "" {
		return "BB=" + Quote(custom) + `; [ -x "$BB" ] || { echo 'zeta: busybox not found' >&2; exit 126; }; `
	}
	return defaultFindBusyBox
}

// optionalBusyBoxScript 用于递归查杀脚本：优先使用管理器或指定的 BusyBox，找不到时不退出而是回退系统 ps/awk。
func optionalBusyBoxScript(custom string) string {
	if custom != "" {
		return "BB=; [ -x " + Quote(custom) + " ] && BB=" + Quote(custom) + "; "
	}
	return searchBusyBox
}

func mountAndChrootScript(linuxName string) string {
	return `BB=$1; R=$2
[ -x "$R/bin/sh" ] || { echo "zeta: rootfs not found: $R" >&2; exit 125; }
"$BB" mount -o bind "$R" "$R" && "$BB" mount -o remount,bind,suid "$R" "$R"
"$BB" mount -t proc proc "$R/proc" || exit 125
"$BB" mount -o rbind /dev "$R/dev" || exit 125
"$BB" mount -o rbind /sys "$R/sys" 2>/dev/null
[ -d /storage/emulated/0 ] && "$BB" mount -o bind /storage/emulated/0 "$R/storage/emulated/0" 2>/dev/null
"$BB" mkdir -p "$R/data/local/tmp" "$R/workspace"
[ -d ` + DebianWorkspace + ` ] || { "$BB" mkdir -p ` + DebianWorkspace + ` && "$BB" chown "$6:$7" ` + DebianWorkspace + `; }
"$BB" mount -o bind /data/local/tmp "$R/data/local/tmp"
"$BB" mount -o bind ` + DebianWorkspace + ` "$R/workspace"
[ -n "$9" ] && printf '%s\n' "$9" | while IFS="$(printf '\t')" read -r n s; do
  [ -n "$n" ] && [ -d "$s" ] && "$BB" mkdir -p "$R` + SharedLinuxRoot + `/$n" &&
    "$BB" mount -o bind "$s" "$R` + SharedLinuxRoot + `/$n"
done 2>/dev/null
exec "$BB" chroot "$R" /usr/bin/env -i HOME="$4" USER="$5" LOGNAME="$5" SHELL=/bin/bash \
  LANG=C.UTF-8 TERM=dumb TZ="$8" ZETA_NAME=` + Quote(linuxName) + ` /usr/bin/setpriv --reuid="$6" --regid="$7" --init-groups /bin/bash -lc "$3"`
}

// LimitedBash 把短命令 command 包成在 Debian 内限时 timeout 的 bash 命令，防孤儿进程残留。
// 限时规则同 sshlink.Limited；timeout 不大于 0 时原样返回。
func LimitedBash(command string, timeout time.Duration) string {
	if timeout <= 0 {
		return command
	}
	return sshlink.LimitedShell("bash", command, timeout)
}

// subtreeAwkScript 在单次 awk 调用里读取 `ps` 的 `PID PPID` 输出，从 root 广度遍历出全部子孙进程并按叶到根顺序输出。
const subtreeAwkScript = `{
  p = $1; pp = $2
  if (p ~ /^[0-9]+$/ && pp ~ /^[0-9]+$/) {
    kids[pp] = kids[pp] " " p
  }
}
END {
  q[1] = root; head = 1; tail = 1; seen[root] = 1
  while (head <= tail) {
    cur = q[head++]
    n = split(kids[cur], arr, " ")
    for (i = 1; i <= n; i++) {
      c = arr[i]
      if (c != "" && !(c in seen)) {
        seen[c] = 1
        q[++tail] = c
      }
    }
  }
  for (i = tail; i >= 1; i--) print q[i]
}`

// KillSubtreeScript 生成经 `su -c` 递归查杀进程树 root 的脚本：
// 单次 ps + 单次 awk 收集整棵子树，先发 SIGTERM，等待短宽限（零 fork 轮询且跳过僵尸），
// 仍有存活时重新收集并向整棵子树（含新派生或已过继子孙）发 SIGKILL。
func KillSubtreeScript(pid int, busybox string) string {
	return optionalBusyBoxScript(busybox) +
		"root=" + strconv.Itoa(pid) + "\n" +
		`collect() {
  {
    if [ -n "$BB" ]; then
      "$BB" ps -o pid,ppid 2>/dev/null || ps -e -o pid,ppid 2>/dev/null || ps -A -o pid,ppid 2>/dev/null
    else
      ps -e -o pid,ppid 2>/dev/null || ps -A -o pid,ppid 2>/dev/null
    fi
  } | ${BB:+"$BB"} awk -v root="$1" ` + Quote(subtreeAwkScript) + `
}
alive() {
  for p in $1; do
    kill -0 "$p" 2>/dev/null || continue
    if [ -r "/proc/$p/stat" ]; then
      IFS= read -r st < "/proc/$p/stat" 2>/dev/null || continue
      case "${st##*) }" in Z*|X*) continue ;; esac
    fi
    return 0
  done
  return 1
}
pids=$(collect "$root")
[ -n "$pids" ] || exit 0
kill -TERM $pids 2>/dev/null
i=0
while [ "$i" -lt 4 ]; do
  alive "$pids" || exit 0
  if [ -n "$BB" ]; then
    "$BB" usleep 50000 2>/dev/null || sleep 0.05 2>/dev/null || sleep 1
  else
    sleep 0.05 2>/dev/null || sleep 1
  fi
  i=$((i + 1))
done
if alive "$pids"; then
  pids2=$(collect "$root")
  kill -KILL $pids $pids2 2>/dev/null
fi
exit 0`
}

// killSubtreeTimeout 是单次 `su -c` 递归查杀脚本的最大等待时间。
const killSubtreeTimeout = 5 * time.Second

// DebianEnv 在手机本机 Debian 环境里执行命令（通过 `su -c` 进入 chroot 并降权到目标 Linux 用户），实现 Transport。
// 支持运行期线程安全更新配置、共享文件夹列表与 IANA 时区。
type DebianEnv struct {
	mu       sync.RWMutex
	cfg      DebianConfig
	shared   []SharedFolder
	tz       string
	suBinary string
}

// NewDebianEnv 用配置 cfg 创建本机 Debian 执行环境。
func NewDebianEnv(cfg DebianConfig) *DebianEnv {
	return &DebianEnv{cfg: cfg, suBinary: "su"}
}

// Config 返回当前的 DebianConfig 快照。
func (e *DebianEnv) Config() DebianConfig {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg
}

// SetConfig 更新 DebianConfig。
func (e *DebianEnv) SetConfig(cfg DebianConfig) {
	e.mu.Lock()
	e.cfg = cfg
	e.mu.Unlock()
}

// SharedFolders 返回当前共享文件夹列表副本。
func (e *DebianEnv) SharedFolders() []SharedFolder {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return slices.Clone(e.shared)
}

// SetSharedFolders 更新共享文件夹挂载列表（对之后启动的命令生效）。
func (e *DebianEnv) SetSharedFolders(folders []SharedFolder) {
	e.mu.Lock()
	e.shared = slices.Clone(folders)
	e.mu.Unlock()
}

// SetTimeZone 设置传给 Debian 环境的 IANA 时区（如 "Asia/Shanghai"）；空串表示回退本机默认时区。
func (e *DebianEnv) SetTimeZone(tz string) {
	e.mu.Lock()
	e.tz = strings.TrimSpace(tz)
	e.mu.Unlock()
}

// SetSuBinary 替换 root 执行程序（默认 "su"），供离线单测注入假 su 脚本。
func (e *DebianEnv) SetSuBinary(bin string) {
	e.mu.Lock()
	if bin == "" {
		bin = "su"
	}
	e.suBinary = bin
	e.mu.Unlock()
}

// debianSnapshot 是一次启动所用的环境状态，取一次后脚本与查杀共用，避免两次读到不同版本。
type debianSnapshot struct {
	cfg       DebianConfig
	shared    []SharedFolder
	tz        string
	suBin     string
	linuxName string
}

// resolveLinuxName 按「配置里的名字 → fallback → "zeta"」取 Debian 环境名。
func resolveLinuxName(cfgName, fallback string) string {
	if cfgName != "" {
		return cfgName
	}
	if fallback != "" {
		return fallback
	}
	return "zeta"
}

func (e *DebianEnv) snapshot(linuxNameOverride string) debianSnapshot {
	e.mu.RLock()
	s := debianSnapshot{cfg: e.cfg, shared: slices.Clone(e.shared), tz: e.tz, suBin: e.suBinary}
	e.mu.RUnlock()
	s.tz = orLocalTimeZone(s.tz)
	s.linuxName = resolveLinuxName(s.cfg.LinuxName, linuxNameOverride)
	return s
}

// enterScript 构造交给 `su -c` 的整段进 Debian 脚本（对齐 Kotlin 的 LinuxEnv.enterScript）。
func (s debianSnapshot) enterScript(command string) string {
	cfg := s.cfg
	return findBusyBoxScript(cfg.BusyBox) +
		mountImageScript +
		`exec "$BB" nsenter -t 1 -m -- "$BB" unshare -m --propagation private "$BB" sh -c ` +
		Quote(mountAndChrootScript(s.linuxName)) +
		` zeta "$BB" ` +
		Quote(cfg.Rootfs) + " " +
		Quote(command) + " " +
		Quote(cfg.Home) + " " +
		Quote(cfg.User) + " " +
		strconv.Itoa(cfg.UID) + " " +
		strconv.Itoa(cfg.GID) + " " +
		Quote(s.tz) + " " +
		Quote(MountSpec(s.shared, cfg.AndroidUser))
}

// DisplayName 见 Transport。
func (e *DebianEnv) DisplayName() string {
	e.mu.RLock()
	name := e.cfg.DisplayName
	e.mu.RUnlock()
	if name != "" {
		return name
	}
	return LocalBackendID
}

// Start 在本机 Debian 中以目标用户登录 shell 启动流式/常驻命令（不套短命令 timeout）。
func (e *DebianEnv) Start(command string) (*sshlink.Process, error) {
	return debianNamedTransport{env: e}.Start(command)
}

// StartPlain 同 Start：手机本机 Debian 登录配置很轻，照 Start 跑（对齐 Kotlin EnvShell）。
func (e *DebianEnv) StartPlain(command string) (*sshlink.Process, error) {
	return e.Start(command)
}

// Run 在本机 Debian 中执行短命令并收齐输出：自动套 LimitedBash 超时防孤儿残留，超时或关闭时经 `su -c` 递归查杀整棵子树。
func (e *DebianEnv) Run(command string, stdin []byte, timeout time.Duration, quiet bool) (sshlink.Result, error) {
	return debianNamedTransport{env: e}.Run(command, stdin, timeout, quiet)
}

// LinkProblem 见 Transport：本机 Debian 不存在网络断连，恒返回空。
func (e *DebianEnv) LinkProblem(sshlink.Result) string { return "" }

func resolveSuBinary(suBin string) string {
	if suBin != "su" {
		return suBin
	}
	if p, err := exec.LookPath(suBin); err == nil {
		return p
	}
	// KernelSU 只在内核拦截 execve("/system/bin/su")，未必通过 exec.LookPath 的 stat/access 检查；
	// PATH 查找失败时直接回退 /system/bin/su，跳过 LookPath 直接触发 execve。
	return "/system/bin/su"
}

func (e *DebianEnv) startWith(command, linuxNameOverride string) (*sshlink.Process, error) {
	snap := e.snapshot(linuxNameOverride)
	suBin := resolveSuBinary(snap.suBin)
	cmd := exec.Command(suBin, "-c", snap.enterScript(command))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// 标准输出、标准错误用自己建的管道，不用 cmd.StdoutPipe、cmd.StderrPipe：那两个的读端在 cmd.Wait 看到进程退出时就被关掉，
	// 调用方还没读走的输出会丢。sshlink.Process 的用法是 Wait 和读可以同时进行（SSH 会话就是这样），本机这条照样做到。
	stdout, stdoutW, err := outputPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderr, stderrW, err := outputPipe()
	if err != nil {
		_ = stdin.Close()
		_, _ = stdout.f.Close(), stdoutW.Close()
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = stdoutW, stderrW
	err = cmd.Start()
	// 写端已经交给子进程（没起成就没人写了）：这边关掉，子进程那头都关了读端才读得到结尾
	_, _ = stdoutW.Close(), stderrW.Close()
	if err != nil {
		_, _, _ = stdin.Close(), stdout.f.Close(), stderr.f.Close()
		return nil, err
	}
	p := &debianProcess{cmd: cmd, stdin: stdin, stdout: stdout, stderr: stderr, suBin: suBin, busybox: snap.cfg.BusyBox}
	return sshlink.NewProcess(stdin, stdout, stderr, p.wait, p.close), nil
}

// outputReader 是子进程标准输出或标准错误的读端：读到结尾（写的那头都关了）或出错时把自己关掉。
type outputReader struct{ f *os.File }

func (r outputReader) Read(b []byte) (int, error) {
	n, err := r.f.Read(b)
	if err != nil {
		_ = r.f.Close()
	}
	return n, err
}

// outputPipe 建一条给子进程写、这边读的管道。
func outputPipe() (outputReader, *os.File, error) {
	r, w, err := os.Pipe()
	return outputReader{f: r}, w, err
}

// debianProcess 只留结束与查杀要用的字段，进程句柄活多久它就活多久，不连带整份环境快照。
type debianProcess struct {
	cmd            *exec.Cmd
	stdin          io.WriteCloser
	stdout, stderr outputReader
	suBin, busybox string
	exited         atomic.Bool
	waitOnce       sync.Once
	exitCode       int
}

func (p *debianProcess) wait() int {
	p.waitOnce.Do(func() {
		err := p.cmd.Wait()
		p.exited.Store(true)
		p.exitCode = commandExitCode(err)
	})
	return p.exitCode
}

func (p *debianProcess) close() {
	if !p.exited.Load() {
		_ = p.stdin.Close()
		if err := killSubtree(p.suBin, p.busybox, p.cmd.Process.Pid); err != nil && !p.exited.Load() {
			_ = p.cmd.Process.Kill()
		}
	}
	// 关掉读端：还有别的进程拿着写端（命令留下的后台进程）时，读的那边也不会一直等下去
	_, _ = p.stdout.f.Close(), p.stderr.f.Close()
}

func (e *DebianEnv) runWith(command string, stdin []byte, timeout time.Duration, linuxNameOverride string) (sshlink.Result, error) {
	p, err := e.startWith(LimitedBash(command, timeout), linuxNameOverride)
	if err != nil {
		return sshlink.Result{}, err
	}
	return p.Capture(stdin, timeout), nil
}

// killSubtree 用已解析好的 suBin 经 `su -c` 查杀 pid 的整棵子树。
func killSubtree(suBin, busybox string, pid int) error {
	if pid <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), killSubtreeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, suBin, "-c", KillSubtreeScript(pid, busybox))
	return cmd.Run()
}

func commandExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

// NewLocalShell 构造指向本机 Debian 环境 env 的 Shell；linuxName 为空时采用 env.Config().LinuxName（再为空默认 "zeta"）。
// 每次启动时的环境名由快照按同一优先级决定，transport 只存调用方给的名字。
func NewLocalShell(env *DebianEnv, linuxName string) Shell {
	name := resolveLinuxName(env.Config().LinuxName, linuxName)
	shell := NewShellWithTransport(debianNamedTransport{env: env, linuxName: linuxName}, name)
	shell.SameDevice = true
	return shell
}

type debianNamedTransport struct {
	env       *DebianEnv
	linuxName string
}

func (t debianNamedTransport) DisplayName() string { return t.env.DisplayName() }
func (t debianNamedTransport) Start(command string) (*sshlink.Process, error) {
	return t.env.startWith(command, t.linuxName)
}
func (t debianNamedTransport) StartPlain(command string) (*sshlink.Process, error) {
	return t.Start(command)
}
func (t debianNamedTransport) Run(command string, stdin []byte, timeout time.Duration, _ bool) (sshlink.Result, error) {
	return t.env.runWith(command, stdin, timeout, t.linuxName)
}
func (t debianNamedTransport) LinkProblem(sshlink.Result) string { return "" }

// configHostsTimeout 是单次进本机 Debian 扫描 ~/.ssh/config 别名的限时。
const configHostsTimeout = 15 * time.Second

// debianConfigHostsScript 在单次进入本机 Debian 时递归扫描 ~/.ssh/config（含 Include，按 readlink -f 防循环、限深 8 层）
// 与 ~/.ssh/config.local 的 Host 行；自身总以 0 退出，非 0 表示未能进入 Debian 或超时。
// 展开 Include 通配符时在独立函数内设 local IFS="" 并启用 nullglob，避免含空格路径被拆断及命令注入。
const debianConfigHostsScript = `shopt -s nullglob
ssh_dir="$HOME/.ssh"
visited=()
seen_file() {
  local x
  for x in "${visited[@]}"; do
    [ "$x" = "$1" ] && return 0
  done
  return 1
}
glob_matches() {
  local IFS=""
  matches=($1)
}
scan_ssh_cfg() {
  local file="$1" depth="$2" real inc_line pat m
  [ "$depth" -gt 8 ] && return 0
  [ -f "$file" ] && [ -r "$file" ] || return 0
  real=$(readlink -f -- "$file" 2>/dev/null || printf '%s' "$file")
  seen_file "$real" && return 0
  visited+=("$real")
  grep -iE '^[[:space:]]*Host[[:space:]]' -- "$file" 2>/dev/null || true
  while IFS= read -r inc_line || [ -n "$inc_line" ]; do
    local -a pats=()
    IFS=$' \t\r' read -r -a pats <<< "$inc_line"
    for pat in "${pats[@]}"; do
      case "$pat" in '#'*) break ;; esac
      case "$pat" in
        '~') pat="$HOME" ;;
        '~/'*) pat="$HOME/${pat#'~/'}" ;;
        '/'*) ;;
        *) pat="$ssh_dir/$pat" ;;
      esac
      local -a matches=()
      glob_matches "$pat"
      for m in "${matches[@]}"; do
        [ -f "$m" ] && scan_ssh_cfg "$m" $((depth + 1))
      done
    done
  done < <(sed -n -E 's/^[[:space:]]*[Ii][Nn][Cc][Ll][Uu][Dd][Ee][[:space:]]+//p' -- "$file" 2>/dev/null)
}
scan_ssh_cfg "$ssh_dir/config" 0
scan_ssh_cfg "$ssh_dir/config.local" 0
exit 0`

// ConfigHosts 在单次进入本机 Debian 时递归扫描 ~/.ssh/config（含 Include，readlink -f 防循环、限深 8 层）
// 与 ~/.ssh/config.local，返回解析去重后的具体主机别名列表。
func (e *DebianEnv) ConfigHosts() ([]string, error) {
	r, err := e.Run(debianConfigHostsScript, nil, configHostsTimeout, true)
	if err != nil {
		return nil, err
	}
	if r.TimedOut {
		return nil, context.DeadlineExceeded
	}
	if r.Code != 0 {
		return nil, errors.New(orDefault(strings.TrimSpace(r.Stderr), fmt.Sprintf("read ssh config failed (exit %d)", r.Code)))
	}
	return sshlink.ParseAliases(r.Stdout), nil
}

// OpenSSH 构造使用本机 Debian 环境里的 ~/.ssh 与 ssh 命令解析 OpenSSH 配置的 *sshlink.OpenSSH。
func (e *DebianEnv) OpenSSH() *sshlink.OpenSSH {
	cfg := e.Config()
	return &sshlink.OpenSSH{
		Home:      cfg.Home,
		LocalUser: cfg.User,
		SSH:       "ssh",
		Env:       NewDebianOpenSSHEnv(e),
	}
}

// openSSHEnvTimeout 是 DebianOpenSSHEnv 每条命令的限时。
const openSSHEnvTimeout = 10 * time.Second

// DebianOpenSSHEnv 在给定的本机 Debian Transport 里实现 sshlink.OpenSSHEnv（第 3 步接口与本地 Debian 执行层合并）。
type DebianOpenSSHEnv struct {
	Transport Transport
}

// NewDebianOpenSSHEnv 用 transport 创建 sshlink.OpenSSHEnv 实现。
func NewDebianOpenSSHEnv(t Transport) *DebianOpenSSHEnv {
	return &DebianOpenSSHEnv{Transport: t}
}

// Run 在本机 Debian 中执行外部命令（如 `ssh -G`、`ssh-keygen -F`）。
func (d *DebianOpenSSHEnv) Run(name string, args ...string) (string, string, error) {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, Quote(name))
	for _, a := range args {
		parts = append(parts, Quote(a))
	}
	r, err := d.Transport.Run(strings.Join(parts, " "), nil, openSSHEnvTimeout, false)
	if err != nil {
		return "", "", err
	}
	if r.TimedOut {
		return r.Stdout, r.Stderr, context.DeadlineExceeded
	}
	if r.Code == 127 {
		return r.Stdout, r.Stderr, fmt.Errorf("command not found: %s", name)
	}
	if r.Code != 0 {
		return r.Stdout, r.Stderr, &sshlink.ExitError{Code: r.Code}
	}
	return r.Stdout, r.Stderr, nil
}

// IsFile 判断路径 p 在本机 Debian 里是否为普通文件。
func (d *DebianOpenSSHEnv) IsFile(p string) bool {
	r, err := d.Transport.Run("test -f "+Quote(p), nil, openSSHEnvTimeout, true)
	return err == nil && !r.TimedOut && r.Code == 0
}

// ReadFile 从本机 Debian 读取文件 p 的完整字节；文件不存在时返回 os.ErrNotExist。
func (d *DebianOpenSSHEnv) ReadFile(p string) ([]byte, error) {
	cmd := "p=" + Quote(p) + `; [ -e "$p" ] || exit 44; cat -- "$p"`
	r, err := d.Transport.Run(cmd, nil, openSSHEnvTimeout, true)
	if err != nil {
		return nil, err
	}
	if r.TimedOut {
		return nil, context.DeadlineExceeded
	}
	if r.Code == 44 {
		return nil, os.ErrNotExist
	}
	if r.Code != 0 {
		return nil, errors.New(orDefault(strings.TrimSpace(r.Stderr), fmt.Sprintf("read %s failed (exit %d)", p, r.Code)))
	}
	return []byte(r.Stdout), nil
}

// Glob 在本机 Debian 里安全展开通配符 pattern（不触发词法拆分或命令替换）。
func (d *DebianOpenSSHEnv) Glob(pattern string) ([]string, error) {
	cmd := `bash -c 'shopt -s nullglob; IFS=""; for f in $1; do printf "%s\0" "$f"; done' _ ` + Quote(pattern)
	r, err := d.Transport.Run(cmd, nil, openSSHEnvTimeout, true)
	if err != nil {
		return nil, err
	}
	if r.TimedOut {
		return nil, context.DeadlineExceeded
	}
	if r.Code != 0 {
		return nil, errors.New(orDefault(strings.TrimSpace(r.Stderr), fmt.Sprintf("glob %s failed (exit %d)", pattern, r.Code)))
	}
	if r.Stdout == "" {
		return nil, nil
	}
	raw := strings.Split(strings.TrimSuffix(r.Stdout, "\x00"), "\x00")
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if item != "" {
			out = append(out, item)
		}
	}
	return out, nil
}
