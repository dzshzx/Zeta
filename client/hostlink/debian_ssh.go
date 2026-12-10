package hostlink

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

// debianSSHControlPath 是经本机 Debian OpenSSH 复用连接时的 ControlPath（对齐 Kotlin 的 DebianSshShell）。
const debianSSHControlPath = "~/.ssh/zeta-%C"

// debianSSHOptions 是经本机 Debian OpenSSH 连远程时使用的选项列表，与 Kotlin 的 DebianSshShell.Options 逐项一致。
var debianSSHOptions = []string{
	"BatchMode=yes",
	"ConnectTimeout=15",
	"StrictHostKeyChecking=accept-new",
	"ServerAliveInterval=15",
	"ServerAliveCountMax=3",
	"Compression=yes",
	"ControlMaster=auto",
	"ControlPath=" + debianSSHControlPath,
	"ControlPersist=300",
}

// debianSSHCommand 构造在本机 Debian 里执行的 OpenSSH 命令：连到 target 并把 remote 交给对端 shell（对齐 DebianSshShell.sshCommand）。
func debianSSHCommand(target, remote string) string {
	var b strings.Builder
	b.WriteString("exec ssh -T ")
	for i, opt := range debianSSHOptions {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString("-o ")
		b.WriteString(Quote(opt))
	}
	b.WriteString(" -- ")
	b.WriteString(Quote(target))
	b.WriteByte(' ')
	b.WriteString(Quote(remote))
	return b.String()
}

// closeMastersCommand 构造在本机 Debian 里关闭 targets 的 ControlMaster 主连接的脚本（对齐 DebianSshShell.closeMasters）。
// 没有主连接的目标 ssh 报错退出不影响后续；整段总是以 0 结束。
func closeMastersCommand(targets []string) string {
	var b strings.Builder
	opt := Quote("ControlPath=" + debianSSHControlPath)
	for _, target := range targets {
		b.WriteString("ssh -o ")
		b.WriteString(opt)
		b.WriteString(" -O exit -- ")
		b.WriteString(Quote(target))
		b.WriteString(" 2>/dev/null; ")
	}
	b.WriteString("exit 0")
	return b.String()
}

const defaultCloseMastersTimeout = 15 * time.Second

// CloseMasters 经本机 Debian 传输层 local 清理 targets 对应的 OpenSSH ControlMaster 套接字（去重、空清单不执行）。
func CloseMasters(local Transport, targets []string, timeout time.Duration) error {
	unique := dedupeTargets(targets)
	if local == nil || len(unique) == 0 {
		return nil
	}
	if timeout <= 0 {
		timeout = defaultCloseMastersTimeout
	}
	start := time.Now()
	_, err := local.Run(closeMastersCommand(unique), nil, timeout, false)
	if err != nil {
		log.Printf("host: close_masters targets=%v elapsed=%v err=%v", unique, time.Since(start).Round(time.Millisecond), err)
	} else {
		log.Printf("host: close_masters targets=%v elapsed=%v", unique, time.Since(start).Round(time.Millisecond))
	}
	return err
}

func dedupeTargets(targets []string) []string {
	seen := make(map[string]bool, len(targets))
	out := make([]string, 0, len(targets))
	for _, target := range targets {
		if target == "" || seen[target] {
			continue
		}
		seen[target] = true
		out = append(out, target)
	}
	return out
}

// DebianSSHTransport 经手机本机 Debian 里的 OpenSSH 连接远程主机（Host.Via == ViaDebian），实现 Transport。
type DebianSSHTransport struct {
	Local Transport    // 本机 Debian 的传输层（通常是 *DebianEnv）
	Host  sshlink.Host // 远程主机信息
	Name  string       // ZETA_NAME
	TZ    string       // 交给远程主机的时区（TZ），空时回退 LocalTimeZone()
}

func (t DebianSSHTransport) tz() string { return orLocalTimeZone(t.TZ) }

// DisplayName 见 Transport。
func (t DebianSSHTransport) DisplayName() string { return t.Host.Name() }

// Start 在远程主机的登录 shell 里起 command（经本机 Debian 的 OpenSSH）。
func (t DebianSSHTransport) Start(command string) (*sshlink.Process, error) {
	return t.Local.Start(debianSSHCommand(t.Host.Target, RemoteCommand(command, t.Name, t.tz(), true)))
}

// StartPlain 同 Start，在远程主机上不起登录 shell（省去 ~/.profile 等加载开销）。
func (t DebianSSHTransport) StartPlain(command string) (*sshlink.Process, error) {
	return t.StartPlainContext(context.Background(), command)
}

// StartPlainContext 同 StartPlain，ctx 取消时中断经 Debian 的在途启动。
func (t DebianSSHTransport) StartPlainContext(ctx context.Context, command string) (*sshlink.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := debianSSHCommand(t.Host.Target, RemoteCommand(command, t.Name, t.tz(), false))
	if ct, ok := t.Local.(ContextTransport); ok {
		return ct.StartPlainContext(ctx, cmd)
	}
	p, err := t.Local.Start(cmd)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// Run 经本机 Debian 的 OpenSSH 在远程主机上跑完短命令并收齐输出（对端与本机双层限时，防孤儿残留）。
func (t DebianSSHTransport) Run(command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	return t.RunContext(context.Background(), command, stdin, timeout, plain)
}

// RunContext 同 Run，ctx 取消时中断经 Debian 的在途短命令。
func (t DebianSSHTransport) RunContext(ctx context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	if err := ctx.Err(); err != nil {
		return sshlink.Result{}, err
	}
	remote := sshlink.Limited(RemoteCommand(command, t.Name, t.tz(), !plain), timeout)
	cmd := debianSSHCommand(t.Host.Target, remote)
	if ct, ok := t.Local.(ContextTransport); ok {
		return ct.RunContext(ctx, cmd, stdin, timeout, false)
	}
	return t.Local.Run(cmd, stdin, timeout, false)
}

// LinkProblem 见 Transport。
func (t DebianSSHTransport) LinkProblem(r sshlink.Result) string {
	return remoteLinkProblem(t.Host.Name(), r)
}

// NewDebianSSHShell 构造经本机 Debian OpenSSH 连远程主机 h 的 Shell。
func NewDebianSSHShell(local Transport, h sshlink.Host, name, tz string) Shell {
	return NewShellWithTransport(DebianSSHTransport{Local: local, Host: h, Name: name, TZ: tz}, name)
}
