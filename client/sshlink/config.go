package sshlink

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// OpenSSHEnv 抽象 OpenSSH 配置解析所需的外部交互：执行命令、判断文件存在、读取文件与展开通配符。
// Windows 与桌面端默认走本机文件系统与进程；Android 端可在 Debian 里实现同一接口。
type OpenSSHEnv interface {
	Run(name string, args ...string) (stdout, stderr string, err error)
	IsFile(path string) bool
	ReadFile(path string) ([]byte, error)
	Glob(pattern string) ([]string, error)
}

// ExitError 表示经非本机 OpenSSHEnv（如本机 Debian）执行的命令以非零退出码结束。
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// ExitCode 返回退出码。
func (e *ExitError) ExitCode() int { return e.Code }

type osOpenSSHEnv struct{}

func (osOpenSSHEnv) Run(name string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return stdout.String(), stderr.String(), ctx.Err()
	}
	return stdout.String(), stderr.String(), err
}

func (osOpenSSHEnv) IsFile(p string) bool { return isFile(p) }

func (osOpenSSHEnv) ReadFile(p string) ([]byte, error) { return os.ReadFile(p) }

func (osOpenSSHEnv) Glob(pattern string) ([]string, error) { return filepath.Glob(pattern) }

// ResolvedConfig 是从 `ssh -G` 输出里解析出的完整主机连接信息。
type ResolvedConfig struct {
	Target          Target   // 解析出的 用户@主机:端口
	OriginalHost    string   // 用于 %n 展开的原始目标主机/别名
	HostKeyAlias    string   // 省略或 none 时为空
	ProxyJump       string   // 省略或 none 时为空
	ProxyCommand    string   // 省略或 none 时为空
	IdentityFiles   []string // 已展开 ~ 与 %d/%h/%r/%u/%p/%n/%% 的候选私钥路径（去重、尚未按文件存在过滤）
	KnownHostsFiles []string // 已展开并过滤 none 的 userknownhostsfile 路径列表（去重）
}

// HasProxy 判断该配置是否依赖跳板机或代理命令（这两种无法直接经 Zeta 直连）。
func (c ResolvedConfig) HasProxy() bool {
	return c.ProxyJump != "" || c.ProxyCommand != ""
}

// KnownHostsLookupKey 返回传给 `ssh-keygen -F` 的主机查询标识（遵循 OpenSSH HostKeyAlias 与非 22 端口规则）。
func (c ResolvedConfig) KnownHostsLookupKey() string {
	if c.HostKeyAlias != "" {
		return c.HostKeyAlias
	}
	if c.Target.Port != 22 {
		return fmt.Sprintf("[%s]:%d", c.Target.Host, c.Target.Port)
	}
	return c.Target.Host
}

// SSHGArgs 根据输入目标（别名或 用户@主机[:端口]）构造 `ssh -G` 的参数（不含 `-F`）。
func SSHGArgs(target string) ([]string, string, error) {
	if t, ok := ParseTarget(target); ok {
		return []string{"-G", "-l", t.User, "-p", strconv.Itoa(t.Port), "--", t.Host}, t.Host, nil
	}
	if alias, ok := Alias(target); ok {
		return []string{"-G", "--", alias}, alias, nil
	}
	return nil, "", Problem(ConfigHint)
}

// ParseResolvedConfig 是解析 `ssh -G` 输出的纯函数：提取用户、主机、端口、HostKeyAlias、ProxyJump/ProxyCommand、
// IdentityFile 与 UserKnownHostsFile，并按 home、localUser、originalHost 与端口展开路径记号。
func ParseResolvedConfig(target, output, home, localUser string) (ResolvedConfig, error) {
	_, origHost, _ := SSHGArgs(target)
	if origHost == "" {
		origHost = strings.TrimSpace(target)
	}
	options := ParseOptions(output)
	first := func(name string) string {
		if v := options[name]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	optOrEmpty := func(name string) string {
		v := first(name)
		if v == "" || strings.EqualFold(v, "none") {
			return ""
		}
		return v
	}
	host, usr := first("hostname"), first("user")
	if host == "" {
		return ResolvedConfig{}, Problem("SSH 配置中缺少 " + target + " 的 HostName")
	}
	if usr == "" {
		return ResolvedConfig{}, Problem("SSH 配置中缺少 " + target + " 的 User")
	}
	port, err := strconv.Atoi(first("port"))
	if err != nil || port < 1 || port > 65535 {
		port = 22
	}
	cfg := ResolvedConfig{
		Target:       Target{User: usr, Host: host, Port: port},
		OriginalHost: origHost,
		HostKeyAlias: optOrEmpty("hostkeyalias"),
		ProxyJump:    optOrEmpty("proxyjump"),
		ProxyCommand: optOrEmpty("proxycommand"),
	}
	posix := strings.HasPrefix(home, "/")
	seenID := map[string]bool{}
	for _, raw := range options["identityfile"] {
		if raw == "" || strings.EqualFold(raw, "none") {
			continue
		}
		expanded := ExpandSSHPath(raw, home, host, usr, localUser, origHost, port, posix)
		if !seenID[expanded] {
			seenID[expanded] = true
			cfg.IdentityFiles = append(cfg.IdentityFiles, expanded)
		}
	}
	seenKH := map[string]bool{}
	for _, line := range options["userknownhostsfile"] {
		for _, tok := range strings.Fields(line) {
			if tok == "" || strings.EqualFold(tok, "none") {
				continue
			}
			expanded := ExpandSSHPath(tok, home, host, usr, localUser, origHost, port, posix)
			if !seenKH[expanded] {
				seenKH[expanded] = true
				cfg.KnownHostsFiles = append(cfg.KnownHostsFiles, expanded)
			}
		}
	}
	return cfg, nil
}

// ExpandSSHPath 展开 OpenSSH 路径中的 ~ 与 %d %h %r %u %p %n %%；posix 为真时保留 POSIX `/` 分隔符。
func ExpandSSHPath(p, home, host, usr, localUsr, origHost string, port int, posix bool) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		p = home + p[1:]
	}
	portStr := strconv.Itoa(port)
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] != '%' || i+1 == len(p) {
			b.WriteByte(p[i])
			continue
		}
		switch p[i+1] {
		case 'd':
			b.WriteString(home)
		case 'h':
			b.WriteString(host)
		case 'r':
			b.WriteString(usr)
		case 'u':
			b.WriteString(localUsr)
		case 'p':
			b.WriteString(portStr)
		case 'n':
			b.WriteString(origHost)
		case '%':
			b.WriteByte('%')
		default:
			b.WriteString(p[i : i+2])
		}
		i++
	}
	out := b.String()
	if posix {
		return path.Clean(strings.ReplaceAll(out, `\`, "/"))
	}
	return filepath.FromSlash(out)
}

// ParseKnownHostsOutput 解析一个或多个 `ssh-keygen -F` 的汇总输出，兼容普通主机记录与散列记录（HashKnownHosts yes），
// 返回去重后的全部可信主机公钥（跳过注释和 @revoked 记录）。
func ParseKnownHostsOutput(output string) []ssh.PublicKey {
	var keys []ssh.PublicKey
	seen := map[string]bool{}
	rest := []byte(output)
	for len(rest) > 0 {
		marker, _, pub, _, next, err := ssh.ParseKnownHosts(rest)
		if err != nil {
			// 跳过无法解析的单行，继续解析后续行
			idx := bytes.IndexByte(rest, '\n')
			if idx < 0 {
				break
			}
			rest = rest[idx+1:]
			continue
		}
		rest = next
		if marker == "revoked" || pub == nil {
			continue
		}
		b64 := EncodeHostKey(pub)
		if !seen[b64] {
			seen[b64] = true
			keys = append(keys, pub)
		}
	}
	return keys
}

// ParseKnownHostsBase64 同 ParseKnownHostsOutput，返回 base64 编码的公钥列表。
func ParseKnownHostsBase64(output string) []string {
	pubs := ParseKnownHostsOutput(output)
	out := make([]string, 0, len(pubs))
	for _, pub := range pubs {
		out = append(out, EncodeHostKey(pub))
	}
	return out
}

// ParseIncludePatterns 从 SSH 配置文件文本中提取 Include 行的路径模式（按出现顺序，相对路径以 sshDir 为基准）。
func ParseIncludePatterns(text, sshDir, home string, posix bool) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(line) <= 7 || !strings.EqualFold(line[:7], "include") || (line[7] != ' ' && line[7] != '\t') {
			continue
		}
		for _, tok := range strings.Fields(line[8:]) {
			if strings.HasPrefix(tok, "#") {
				break
			}
			p := tok
			if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
				p = home + p[1:]
			} else if !isAbsPath(p, posix) {
				if posix {
					p = path.Join(sshDir, p)
				} else {
					p = filepath.Join(sshDir, filepath.FromSlash(p))
				}
			}
			out = append(out, p)
		}
	}
	return out
}

func isAbsPath(p string, posix bool) bool {
	if posix {
		return strings.HasPrefix(p, "/")
	}
	return filepath.IsAbs(p)
}

// CollectConfigAliases 读取入口配置文件并按 Include 递归收集 Host 别名（防循环、限深 8 层）。
func CollectConfigAliases(env OpenSSHEnv, roots []string, sshDir, home string, posix bool) ([]string, error) {
	visited := map[string]bool{}
	var buf bytes.Buffer
	var walk func(filePath string, depth int) error
	walk = func(filePath string, depth int) error {
		if depth > 8 || visited[filePath] {
			return nil
		}
		visited[filePath] = true
		data, err := env.ReadFile(filePath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		text := string(data)
		buf.WriteString(text)
		buf.WriteByte('\n')
		for _, pattern := range ParseIncludePatterns(text, sshDir, home, posix) {
			matches, _ := env.Glob(pattern)
			slices.Sort(matches)
			for _, m := range matches {
				if !env.IsFile(m) {
					continue
				}
				_ = walk(m, depth+1)
			}
		}
		return nil
	}
	for _, root := range roots {
		if err := walk(root, 0); err != nil {
			return nil, err
		}
	}
	return ParseAliases(buf.String()), nil
}
