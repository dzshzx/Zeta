package sshlink

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Route 是一个地址实际连到哪、用哪些私钥登录；Keys 是给人看的私钥名。
// SignerIDs 与 Signers 一一对应（可为空），记录每把签名器对应的 Host.Key 值；非空且设备未指定 Key 时，认证通过后由调用方记下。
type Route struct {
	Target    Target
	Signers   []ssh.Signer
	SignerIDs []string
	Keys      string
}

// Resolver 给出地址实际连到哪、用哪些私钥（Links 每次连都问，配置改了下次连接就照新的）。
type Resolver interface {
	// Resolve 算地址 target 连到哪；key 是用户给这台设备选的私钥，空是照默认的。用不了时返回 Problem。
	Resolve(target, key string) (Route, error)
	// Rejected 是对方不认 route 的私钥时给人看的一句话。
	Rejected(route Route) string
}

// Problem 是已经写成一句给人看的话的连接问题。
type Problem string

func (p Problem) Error() string { return string(p) }

// ConfigHint 是地址的写法。
const ConfigHint = "输入 SSH 配置中的主机名，或 用户@主机[:端口]。"

// OpenSSH 照这台电脑的 OpenSSH 配置直连：地址（别名或 用户@主机[:端口]）交给 ssh -G 算出实际的主机、用户、端口和
// IdentityFile（Include、Match、通配都照 OpenSSH 自己的规矩），再用这几个私钥文件登录；设备也可以另选 ~/.ssh 里的一把，
// 这时只用那一把。不问口令，所以设了口令的私钥不支持；ProxyJump、ProxyCommand 也不支持，配了就明说。不读 known_hosts：
// 主机指纹由 Links 照设备记下的核对。
type OpenSSH struct {
	Home      string     // ~ 所在（Windows 上是 %USERPROFILE%）
	LocalUser string     // 可选：用于展开 %u 的本地用户名；为空时取当前系统用户
	SSH       string     // OpenSSH 客户端的命令
	Config    string     // 不是空时用 -F 换掉 ~/.ssh/config（测试用）
	Env       OpenSSHEnv // 执行 ssh、判断文件存在、读文件的可替换接口（nil 时走本机 OS）
}

func (a *OpenSSH) env() OpenSSHEnv {
	if a.Env != nil {
		return a.Env
	}
	return osOpenSSHEnv{}
}

func (a *OpenSSH) userName() string {
	if a.LocalUser != "" {
		return a.LocalUser
	}
	return localUser()
}

// NewOpenSSH 照这个用户的家目录和系统带的 ssh。
func NewOpenSSH() *OpenSSH {
	home, _ := os.UserHomeDir()
	return &OpenSSH{Home: home, SSH: sshCommand()}
}

// sshCommand 是 Windows 自带的 OpenSSH 客户端；不在那里（别的系统、自己装的）时交给 PATH 找。
func sshCommand() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		path := filepath.Join(root, "System32", "OpenSSH", "ssh.exe")
		if isFile(path) {
			return path
		}
	}
	return "ssh"
}

// Resolve 见 Resolver。
func (a *OpenSSH) Resolve(target, key string) (Route, error) {
	args, _, err := SSHGArgs(target)
	if err != nil {
		return Route{}, err
	}
	output, err := a.run(args)
	if err != nil {
		return Route{}, err
	}
	cfg, err := ParseResolvedConfig(target, output, a.Home, a.userName())
	if err != nil {
		return Route{}, err
	}
	if cfg.HasProxy() {
		return Route{}, Problem("暂不支持通过跳板机连接（" + target + "）")
	}
	files, err := a.keyFiles(target, key, cfg)
	if err != nil {
		return Route{}, err
	}
	signers, names := a.loadKeys(files)
	if len(signers) == 0 {
		return Route{}, Problem("无法读取 SSH 密钥 " + names + "（暂不支持有密码保护的密钥）")
	}
	return Route{Target: cfg.Target, Signers: signers, Keys: names}, nil
}

// keyFiles 是要试的私钥文件：选了 key 就只有它，否则是配置里在的那几个 IdentityFile。
func (a *OpenSSH) keyFiles(target, key string, cfg ResolvedConfig) ([]string, error) {
	env := a.env()
	posix := strings.HasPrefix(a.Home, "/")
	if key != "" {
		path := ExpandSSHPath(key, a.Home, cfg.Target.Host, cfg.Target.User, a.userName(), cfg.OriginalHost, cfg.Target.Port, posix)
		if !env.IsFile(path) {
			return nil, Problem("找不到 SSH 密钥 " + KeyName(key))
		}
		return []string{path}, nil
	}
	var files []string
	seen := map[string]bool{}
	for _, p := range cfg.IdentityFiles {
		if env.IsFile(p) && !seen[p] {
			seen[p] = true
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return nil, Problem("没有可用于 " + target + " 的 SSH 密钥，请选择一个")
	}
	return files, nil
}

// loadKeys 读私钥文件；读不了、设了口令的跳过。names 是这几个文件的名字。
func (a *OpenSSH) loadKeys(files []string) (signers []ssh.Signer, names string) {
	env := a.env()
	var list []string
	for _, p := range files {
		list = append(list, filepath.Base(p))
		data, err := env.ReadFile(p)
		if err != nil {
			continue
		}
		if signer, _, err := ParseKey(string(data), ""); err == nil {
			signers = append(signers, signer)
		}
	}
	return signers, strings.Join(list, ", ")
}

// Rejected 见 Resolver。
func (a *OpenSSH) Rejected(route Route) string { return "服务器拒绝了 SSH 密钥 " + route.Keys }

// ConfigHosts 是 ~/.ssh/config（含 Include 子文件）与 config.local 里 Host 行列的具体主机（ParseAliases）；都不在时是空的。
func (a *OpenSSH) ConfigHosts() ([]string, error) {
	posix := strings.HasPrefix(a.Home, "/")
	join := filepath.Join
	if posix {
		join = path.Join
	}
	sshDir := join(a.Home, ".ssh")
	roots := []string{join(sshDir, "config"), join(sshDir, "config.local")}
	if a.Config != "" {
		roots = []string{a.Config}
	}
	return CollectConfigAliases(a.env(), roots, sshDir, a.Home, posix)
}

// Keys 是 ~/.ssh 里旁边有同名 .pub 的私钥文件，写成 ~/.ssh/名字，按名字排。
func (a *OpenSSH) Keys() []string {
	dir := filepath.Join(a.Home, ".ssh")
	entries, _ := os.ReadDir(dir)
	var keys []string
	for _, e := range entries {
		if e.Type().IsRegular() && isFile(filepath.Join(dir, e.Name()+".pub")) {
			keys = append(keys, "~/.ssh/"+e.Name())
		}
	}
	sort.Strings(keys)
	return keys
}

// KeyName 是私钥（Keys 里的一项）给人看的名字。
func KeyName(key string) string {
	if i := strings.LastIndexAny(key, `/\`); i >= 0 {
		return key[i+1:]
	}
	return key
}

// run 跑 ssh [-F config] args，返回标准输出；跑不起来、超时、不是 0 时返回 Problem，带上它说的原因。
func (a *OpenSSH) run(args []string) (string, error) {
	if a.Config != "" {
		args = append([]string{"-F", a.Config}, args...)
	}
	stdout, stderr, err := a.env().Run(a.SSH, args...)
	var exit *exec.ExitError
	var envExit *ExitError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "", Problem("读取 SSH 配置超时")
	case errors.As(err, &exit), errors.As(err, &envExit):
		return "", Problem("SSH 配置有误：" + clip(lastLine(stderr), 200))
	case err != nil:
		return "", Problem("未找到 OpenSSH 客户端（" + a.SSH + "）：" + clip(err.Error(), 120))
	}
	return stdout, nil
}

// localUser 是这台电脑上的用户名（Windows 上去掉前面的域名）。
func localUser() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	name := u.Username
	if i := strings.LastIndex(name, `\`); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// ParseOptions 读 ssh -G 的输出：每行“名字 值”，名字小写；IdentityFile 这类能写好几个的按先后都留着。
func ParseOptions(output string) map[string][]string {
	options := map[string][]string{}
	for _, line := range strings.Split(output, "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && name != "" {
			name = strings.ToLower(name)
			options[name] = append(options[name], strings.TrimSpace(value))
		}
	}
	return options
}

// ParseAliases 是 ssh 配置文本里 Host 行列的别名，按出现的先后、去重；带通配符的（*、?、!）不是一台具体的主机，跳过。
func ParseAliases(text string) []string {
	var aliases []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if len(line) <= 4 || !strings.EqualFold(line[:4], "host") || (line[4] != ' ' && line[4] != '\t') {
			continue
		}
		for _, alias := range strings.Fields(line[5:]) {
			if strings.ContainsAny(alias, "*?!") || !validOpenSSH(alias) || seen[alias] {
				continue
			}
			seen[alias] = true
			aliases = append(aliases, alias)
		}
	}
	return aliases
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// clip 截到最多 n 个字符。
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// KeyAuth 用一把给定的私钥登录，地址只认写明用户的（不读 ~/.ssh 的配置）。测试里用它代替 OpenSSH。
type KeyAuth struct{ Signer ssh.Signer }

// Resolve 见 Resolver。
func (a KeyAuth) Resolve(target, _ string) (Route, error) {
	t, ok := ParseTarget(target)
	if !ok {
		return Route{}, Problem("地址写成 用户@主机，端口不是 22 的写成 用户@主机:端口")
	}
	return Route{Target: t, Signers: []ssh.Signer{a.Signer}, Keys: "给定的密钥"}, nil
}

// Rejected 见 Resolver。
func (a KeyAuth) Rejected(Route) string { return "服务器拒绝了给定的密钥" }
