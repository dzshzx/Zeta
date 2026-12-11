// Package hostlink 在一台远程主机上跑命令：交给那边 shell 的写法（RemoteCommand）、
// zeta-helper 这类程序按内容哈希装到 ~/.cache/<ZETA_NAME>/bin 再调用、到 zeta-helper serve 的常驻连接（会话列表的订阅、
// 对话的请求），和会话列表的格式。连接经 sshlink；客户端共用（Windows 桌面版与中枢链接），
// 不碰界面，也不管是哪个客户端：Zeta 在那边的目录名、带着的程序由调用方给。
package hostlink

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

// Quote 给 shell 加单引号（同 sshlink.Quote）。
func Quote(s string) string { return sshlink.Quote(s) }

// RemoteCommand 是交给那边用户 shell（bash、zsh、fish 都行）的一行：换成 bash 跑 command，带上 Zeta 的目录名和这台电脑的时区。
// 命令一律在 C.UTF-8 下跑（输出要解析）；那边原来的 LANG 放进 ZETA_LANG，host-run 起 Claude Code 时用它（见 helper/host/env.go 的 resolveHostLang）。
// login 时是 bash 的登录 shell，PATH 再补上 ~/.local/bin（Claude Code 的安装程序放在那里，有的设备只在交互 shell 里加进
// PATH）；不是时不读那边的登录配置（只用 bash、coreutils 和按绝对路径执行的 zeta-helper 的命令，省下登录配置的几十毫秒）。
func RemoteCommand(command, linuxName, timeZone string, login bool) string {
	prefix := "exec env ZETA_NAME=" + Quote(linuxName) + " TZ=" + Quote(timeZone) + ` ZETA_LANG="$LANG" LANG=C.UTF-8 TERM=dumb bash `
	if login {
		return prefix + "-lc " + Quote(`PATH="$PATH:$HOME/.local/bin"; `+command)
	}
	return prefix + "-c " + Quote(command)
}

// Transport 抽象在某台 Linux（直连远程、本机 Debian 或经 Debian OpenSSH 连远程）上启动与执行命令的底层通道。
// Shell 在 Transport 之上统一提供 zeta-helper 安装、serve 常驻连接、文件上传与路径检查。
type Transport interface {
	// DisplayName 返回这台设备在错误提示里显示的名字（如主机名、目标地址或本机名）。
	DisplayName() string
	// Start 在目标 Linux 的登录 shell 里启动 command，返回可流式读写的进程句柄。
	Start(command string) (*sshlink.Process, error)
	// StartPlain 同 Start，不需要登录 shell 设的环境（远程主机省去 ~/.profile 等开销；本机 Debian 照 Start 跑）。
	StartPlain(command string) (*sshlink.Process, error)
	// Run 跑完 command 并收齐输出，到 timeout 还没结束就结束它并标成 TimedOut；plain 时不起登录 shell。
	Run(command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error)
	// LinkProblem 判断命令结果 r 是否代表底层网络连接断开；是时返回给人看的一句话，否则返回空。
	// 本机 Debian 不存在网络断开，恒返回空。
	LinkProblem(r sshlink.Result) string
}

// ContextTransport 是支持随 ctx 取消在途拨号与命令执行的 Transport 可选扩展。
type ContextTransport interface {
	StartPlainContext(ctx context.Context, command string) (*sshlink.Process, error)
	RunContext(ctx context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error)
}

// DirectTransport 经 sshlink.Links 直连远程主机，实现 Transport。
type DirectTransport struct {
	Links *sshlink.Links
	Host  sshlink.Host
	Name  string // Zeta 在那边的目录名（ZETA_NAME）
	TZ    string // 交给那边的时区（TZ 环境变量），为空时取 LocalTimeZone()
}

func (t DirectTransport) tz() string { return orLocalTimeZone(t.TZ) }

// orLocalTimeZone 是 tz，为空时取 LocalTimeZone()。
func orLocalTimeZone(tz string) string {
	if tz != "" {
		return tz
	}
	return LocalTimeZone()
}

// DisplayName 见 Transport。
func (t DirectTransport) DisplayName() string { return t.Host.Name() }

// Start 在那边的登录 shell 里起 command。
func (t DirectTransport) Start(command string) (*sshlink.Process, error) {
	return t.Links.Start(t.Host, RemoteCommand(command, t.Name, t.tz(), true))
}

// StartPlain 同 Start，只是不起登录 shell（见 RemoteCommand）。
func (t DirectTransport) StartPlain(command string) (*sshlink.Process, error) {
	return t.StartPlainContext(context.Background(), command)
}

// StartPlainContext 同 StartPlain，ctx 取消时中断在途拨号与开通道。
func (t DirectTransport) StartPlainContext(ctx context.Context, command string) (*sshlink.Process, error) {
	return t.Links.StartContext(ctx, t.Host, RemoteCommand(command, t.Name, t.tz(), false))
}

// Run 跑完 command 收齐输出：stdin 写进标准输入后关掉，到 timeout 还没结束就关掉通道、结果标成超时（那边也限时，见 sshlink.Limited）。
func (t DirectTransport) Run(command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	return t.RunContext(context.Background(), command, stdin, timeout, plain)
}

// RunContext 同 Run，ctx 取消时中止在途拨号或立即关闭已启动进程。
func (t DirectTransport) RunContext(ctx context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	if err := ctx.Err(); err != nil {
		return sshlink.Result{}, err
	}
	p, err := t.Links.StartContext(ctx, t.Host, sshlink.Limited(RemoteCommand(command, t.Name, t.tz(), !plain), timeout))
	if err != nil {
		return sshlink.Result{}, err
	}
	stop := context.AfterFunc(ctx, p.Close)
	defer stop()
	r := p.Capture(stdin, timeout)
	if err := ctx.Err(); err != nil {
		return sshlink.Result{}, err
	}
	return r, nil
}

// LinkProblem 见 Transport。
func (t DirectTransport) LinkProblem(r sshlink.Result) string {
	return remoteLinkProblem(t.Host.Name(), r)
}

func remoteLinkProblem(hostName string, r sshlink.Result) string {
	if r.Code != sshlink.ConnectionFailed || r.TimedOut {
		return ""
	}
	why := lastLine(r.Stderr)
	if why == "" {
		why = "连接断了"
	}
	return "连不上 " + hostName + "：" + why
}

// Shell 在一台 Linux（直连远程、本机 Debian 或经 Debian 连远程）上跑命令、装程序与传附件，命令都经嵌入的 Transport 执行。
type Shell struct {
	Transport
	Name string // Zeta 在那边的目录名（ZETA_NAME）：同一个包的几个客户端用同一个，见 RemoteCommand
	// SameDevice：那边就在这台设备上（本机 Debian），传过去不走网络。装程序时直接传，不让它去下载（见 Program.Ensure）。
	SameDevice bool
}

func (s Shell) startPlainContext(ctx context.Context, command string) (*sshlink.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ct, ok := s.Transport.(ContextTransport); ok {
		return ct.StartPlainContext(ctx, command)
	}
	p, err := s.StartPlain(command)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

func (s Shell) runContext(ctx context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	if err := ctx.Err(); err != nil {
		return sshlink.Result{}, err
	}
	if ct, ok := s.Transport.(ContextTransport); ok {
		return ct.RunContext(ctx, command, stdin, timeout, plain)
	}
	return s.Run(command, stdin, timeout, plain)
}

// NewDirectShell 是设备 h 上的直连 Shell，目录名是 name（ZETA_NAME），允许显式传入 IANA 时区 tz（为空时回退 LocalTimeZone）。
func NewDirectShell(links *sshlink.Links, h sshlink.Host, name, tz string) Shell {
	return NewShellWithTransport(DirectTransport{Links: links, Host: h, Name: name, TZ: tz}, name)
}

// NewShellWithTransport 用任意 Transport（如本机 Debian、经 Debian 连远程或测试假传输）构造 Shell。
func NewShellWithTransport(t Transport, name string) Shell {
	return Shell{Name: name, Transport: t}
}

// LocalTimeZone 是交给那边的时区：TZ 环境变量，或系统时区的 IANA 名字；Windows 上 Go 拿不到 IANA 名字，
// 换成 POSIX 写法的固定偏移（如 <+08>-8），时刻对、夏令时不跟。这种写法 bash、glibc 认，那边的 Go 程序
// （agy、zeta-helper）不认、按 UTC 算，所以只作退路：桌面版启动时问系统要 IANA 名字，经 SetTimeZone 交给中枢。
func LocalTimeZone() string {
	if tz := os.Getenv("TZ"); tz != "" {
		return tz
	}
	if name := time.Local.String(); name != "Local" && name != "" {
		return name
	}
	if runtime.GOOS != "windows" {
		if link, err := os.Readlink("/etc/localtime"); err == nil {
			if _, name, ok := strings.Cut(link, "zoneinfo/"); ok {
				return name
			}
		}
	}
	return posixZone(time.Now())
}

// posixZone 是 now 所在时区的固定偏移，写成 POSIX 的 TZ（东八区是 <+08>-8，偏移的正负和 UTC+8 相反）。
func posixZone(now time.Time) string {
	_, offset := now.Zone()
	sign, inverse := "+", "-"
	if offset < 0 {
		sign, inverse, offset = "-", "", -offset
	}
	h, m := offset/3600, offset%3600/60
	if m != 0 {
		return fmt.Sprintf("<%s%02d%02d>%s%d:%02d", sign, h, m, inverse, h, m)
	}
	return fmt.Sprintf("<%s%02d>%s%d", sign, h, inverse, h)
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// tail 是 text 去掉首尾空白后的最后 n 个字符。
func tail(text string, n int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) > n {
		r = r[len(r)-n:]
	}
	return string(r)
}
