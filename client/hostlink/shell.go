// Package hostlink 在一台远程主机上跑命令：交给那边 shell 的写法（RemoteCommand）、
// zeta-helper 这类程序按内容哈希装到 ~/.cache/<ZETA_NAME>/bin 再调用、到 zeta-helper serve 的常驻连接（会话列表的订阅、
// 对话的请求），和会话列表的格式。连接经 sshlink；客户端共用（Windows 桌面版与中枢链接），
// 不碰界面，也不管是哪个客户端：Zeta 在那边的目录名、带着的程序由调用方给。
package hostlink

import (
	"context"
	"fmt"
	"os"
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

// Transport 抽象在远程主机上启动与执行命令的底层通道。
// Shell 在 Transport 之上统一提供 zeta-helper 安装、serve 常驻连接、文件上传与路径检查。
type Transport interface {
	// DisplayName 返回这台设备在错误提示里显示的名字（如主机名、目标地址）。
	DisplayName() string
	// StartPlain 启动 command，不起登录 shell（省去 ~/.profile 等开销），返回可流式读写的进程句柄；ctx 取消时中断在途拨号与开通道。
	StartPlain(ctx context.Context, command string) (*sshlink.Process, error)
	// Run 跑完 command 并收齐输出，到 timeout 还没结束就结束它并标成 TimedOut；plain 时不起登录 shell。
	// ctx 取消时中止在途拨号或立即关闭已启动进程。
	Run(ctx context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error)
}

// DirectTransport 经 sshlink.Links 直连远程主机，实现 Transport。
type DirectTransport struct {
	Links *sshlink.Links
	Host  sshlink.Host
	Name  string // Zeta 在那边的目录名（ZETA_NAME）
	TZ    string // 交给那边的时区（TZ 环境变量），为空时取 LocalTimeZone()
}

func (t DirectTransport) tz() string { return orLocalTimeZone(t.TZ) }

func orLocalTimeZone(tz string) string {
	if tz != "" {
		return tz
	}
	return LocalTimeZone()
}

// DisplayName 见 Transport。
func (t DirectTransport) DisplayName() string { return t.Host.Name() }

// StartPlain 见 Transport。
func (t DirectTransport) StartPlain(ctx context.Context, command string) (*sshlink.Process, error) {
	return t.Links.StartContext(ctx, t.Host, RemoteCommand(command, t.Name, t.tz(), false))
}

// Run 跑完 command 收齐输出：stdin 写进标准输入后关掉，到 timeout 还没结束就关掉通道、结果标成超时（那边也限时，见 sshlink.Limited）。
func (t DirectTransport) Run(ctx context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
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

// Shell 在一台远程 Linux 主机上跑命令、装程序与传附件，命令都经嵌入的 Transport 执行。
type Shell struct {
	Transport
	Name string // Zeta 在那边的目录名（ZETA_NAME）：同一个包的几个客户端用同一个，见 RemoteCommand
}

// LinkProblem 判断命令结果 r 是否代表底层网络连接断开；是时返回给人看的一句话，否则返回空。
func (s Shell) LinkProblem(r sshlink.Result) string {
	if r.Code != sshlink.ConnectionFailed || r.TimedOut {
		return ""
	}
	return "连不上 " + s.DisplayName() + "：" + orDefault(lastLine(r.Stderr), "连接断了")
}

// NewDirectShell 是设备 h 上的直连 Shell，目录名是 name（ZETA_NAME），允许显式传入 IANA 时区 tz（为空时回退 LocalTimeZone）。
func NewDirectShell(links *sshlink.Links, h sshlink.Host, name, tz string) Shell {
	return NewShellWithTransport(DirectTransport{Links: links, Host: h, Name: name, TZ: tz}, name)
}

// NewShellWithTransport 用任意 Transport（如直连或测试假传输）构造 Shell。
func NewShellWithTransport(t Transport, name string) Shell {
	return Shell{Name: name, Transport: t}
}

// LocalTimeZone 是交给那边的时区：TZ 环境变量，或系统时区的 IANA 名字（time.Local 不带名字时问系统，
// 见 systemZoneName）。都拿不到时才写 POSIX 写法的固定偏移（如 <+08>-8），时刻对、夏令时不跟；这种写法
// bash、glibc 认，那边的 Go 程序（agy、zeta-helper）不认、按 UTC 算，所以只作最后的退路。
func LocalTimeZone() string {
	if tz := os.Getenv("TZ"); tz != "" {
		return tz
	}
	if name := time.Local.String(); name != "Local" && name != "" {
		return name
	}
	if name := systemZoneName(); name != "" {
		return name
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

func tail(text string, n int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) > n {
		r = r[len(r)-n:]
	}
	return string(r)
}
