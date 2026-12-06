package host

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

// ProbeScript 是加设备、检查连接时在那边查的几样：家目录、各 CLI 工具的版本、系统和 CPU、主机名。每样一行“zeta_<名字> <值>”，
// 查不到的值是空的；登录 shell 打出来的别的行（欢迎语之类）跳过（同 RemoteHosts.ProbeScript）。
const ProbeScript = `printf 'zeta_home %s\n' "$HOME"
printf 'zeta_claude %s\n' "$(claude --version 2>/dev/null | head -n 1)"
printf 'zeta_agy %s\n' "$(agy --version 2>/dev/null | head -n 1)"
printf 'zeta_codex %s\n' "$(codex --version 2>/dev/null | head -n 1)"
printf 'zeta_system %s\n' "$(uname -sm 2>/dev/null)"
printf 'zeta_hostname %s\n' "$(uname -n 2>/dev/null)"`

// Found 是连一次查到的情况。HostKey 是对方的主机公钥（base64），加设备时记下；MatchedKey 是直连探测通过认证的私钥标识。
type Found struct {
	Home       string
	Claude     string // 版本号
	Agy        string // 版本号
	Codex      string // 版本号
	System     string // uname -sm
	Hostname   string // 查不到是空
	HostKey    string
	MatchedKey string
}

// versions 是各工具探测到的版本，键是工具名。
func (f Found) versions() map[string]string {
	return map[string]string{
		sessionproto.HarnessClaude: f.Claude,
		sessionproto.HarnessAgy:    f.Agy,
		sessionproto.HarnessCodex:  f.Codex,
	}
}

// DefaultHarness 是根据探测结果推荐的默认 CLI 工具：按 harnessdef.All 的先后（默认工具在最前）第一个装了的，都没装时是默认工具。
func (f Found) DefaultHarness() string {
	v := f.versions()
	for _, h := range harnessdef.All {
		if v[h.Name()] != "" {
			return h.Name()
		}
	}
	return harnessdef.Default.Name()
}

// Summary 是给人看的一行：已检测到的 CLI 版本（工具描述里的名字加版本号）和系统。
func (f Found) Summary() string {
	var parts []string
	v := f.versions()
	for _, h := range harnessdef.All {
		if version := v[h.Name()]; version != "" {
			parts = append(parts, h.Info().Names.Title+" "+version)
		}
	}
	if f.System != "" {
		parts = append(parts, f.System)
	}
	return strings.Join(parts, " · ")
}

// FetchHostKey 执行两步 TOFU 第一步：仅完成传输层握手取回对方主机公钥与 SHA-256 指纹，不进入私钥认证也不执行命令。阻塞。
func FetchHostKey(ctx context.Context, links *sshlink.Links, target string) (sshlink.HostKeyInfo, error) {
	return links.FetchHostKey(ctx, target)
}

// ProbeVerifiedWithTZ 执行两步 TOFU 第二步：要求 expected 为用户已确认的非空主机公钥，仅在公钥匹配时完成私钥认证并运行探测脚本。
// 公钥为空或损坏返回错误，不匹配时返回 *sshlink.HostKeyChangedError。阻塞。
func ProbeVerifiedWithTZ(ctx context.Context, links *sshlink.Links, target, expected, key, tz string) (Found, error) {
	if tz == "" {
		tz = hostlink.LocalTimeZone()
	}
	command := hostlink.RemoteCommand(ProbeScript, LinuxName, tz, true)
	seen, matched, r, err := links.ProbePinnedKey(ctx, target, key, expected, command, sshlink.ProbeTimeout)
	if err != nil {
		return Found{}, err
	}
	f, err := parseProbe(r, lastLine)
	f.HostKey = seen
	f.MatchedKey = matched
	return f, err
}

// ProbeWithTZ 直连地址 target（私钥 key，空照 ~/.ssh/config）查一次，允许指定交给对端的 IANA 时区 tz（为空时回退本机时区）。
// expected 是记下的主机公钥（重新检查时），加设备时是空：谁都认，看到的放进结果。指纹不对时返回 *sshlink.HostKeyChangedError，别的问题是一句给人看的话。阻塞。
func ProbeWithTZ(links *sshlink.Links, target, expected, key, tz string) (Found, error) {
	if tz == "" {
		tz = hostlink.LocalTimeZone()
	}
	command := hostlink.RemoteCommand(ProbeScript, LinuxName, tz, true)
	seen, matched, r, err := links.ProbeWithKey(target, key, expected, command, sshlink.ProbeTimeout)
	if err != nil {
		return Found{}, err
	}
	f, err := parseProbe(r, lastLine)
	f.HostKey = seen
	f.MatchedKey = matched
	return f, err
}

// ProbeDebian 经手机本机 Debian（local）里的 OpenSSH 探测远程 target 一次。阻塞。
func ProbeDebian(local hostlink.Transport, target, tz string) (Found, error) {
	if !sshlink.ValidOpenSSH(target) {
		return Found{}, sshlink.Problem(locales.HostProbeBadTarget())
	}
	if tz == "" {
		tz = hostlink.LocalTimeZone()
	}
	shell := hostlink.NewDebianSSHShell(local, sshlink.Host{ID: "probe", Target: target, Via: sshlink.ViaDebian}, LinuxName, tz)
	r, err := shell.Run(ProbeScript, nil, sshlink.ProbeTimeout, false)
	if err != nil {
		return Found{}, sshlink.Problem(err.Error())
	}
	return parseProbe(r, openSSHProblem)
}

// parseProbe 看 ProbeScript 跑出来的结果。没连上时原因是 why(标准错误)，它给空时说「无法连接」。
func parseProbe(r sshlink.Result, why func(stderr string) string) (Found, error) {
	values := map[string]string{}
	for _, line := range strings.Split(r.Stdout, "\n") {
		if rest, ok := strings.CutPrefix(line, "zeta_"); ok {
			name, value, _ := strings.Cut(rest, " ")
			values[name] = strings.TrimSpace(value)
		}
	}
	f := Found{Home: values["home"], System: values["system"], Hostname: values["hostname"]}
	f.Claude = cleanCLIVersion(values["claude"], "claude")
	f.Agy = cleanCLIVersion(values["agy"], "agy", "antigravity")
	f.Codex = cleanCLIVersion(values["codex"], "codex-cli", "codex")
	switch {
	case r.TimedOut:
		return f, sshlink.Problem(locales.HostProbeTimeout())
	case r.Code == sshlink.ConnectionFailed || f.Home == "":
		reason := why(r.Stderr)
		if reason == "" {
			reason = locales.HostProbeNotConnected()
		}
		return f, sshlink.Problem(reason)
	case f.Claude == "" && f.Agy == "" && f.Codex == "":
		return f, sshlink.Problem(locales.HostProbeNoClaude())
	case !hostlink.HelperRuns(f.System):
		system := f.System
		if system == "" {
			system = locales.HostProbeUnknownSystem()
		}
		return f, sshlink.Problem(locales.HostProbeUnsupported(system))
	}
	return f, nil
}

// cleanCLIVersion 清理 --version 输出的首行，去掉括号后缀与前导命令名。
func cleanCLIVersion(raw string, names ...string) string {
	v, _, _ := strings.Cut(strings.TrimSpace(raw), " (")
	lower := strings.ToLower(v)
	for _, n := range names {
		if strings.HasPrefix(lower, n+" ") {
			v = strings.TrimSpace(v[len(n)+1:])
			lower = strings.ToLower(v)
		}
	}
	if strings.HasPrefix(lower, "version ") {
		v = strings.TrimSpace(v[len("version "):])
	}
	return v
}

// openSSHProblem 把手机 Debian 里 OpenSSH 连不上时在标准错误里说的原因翻成一句按界面语言说的话（同 Kotlin 版的
// RemoteHosts.sshProblem）；认不出的原样给最后一行，最多 maxRawProblem 个字。直连走的是 Go 的 SSH，报错的说法不同，不用这个。
func openSSHProblem(stderr string) string {
	text := strings.TrimSpace(stderr)
	has := func(subs ...string) bool {
		for _, sub := range subs {
			if strings.Contains(text, sub) {
				return true
			}
		}
		return false
	}
	switch {
	case text == "":
		return ""
	case has("Permission denied"):
		return locales.HostSshKeyRejected()
	case has("Could not resolve hostname"):
		return locales.HostSshHostNotFound()
	case has("Host key verification failed", "REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return locales.HostSshHostKeyChanged()
	case has("timed out"):
		return locales.HostProbeTimeout()
	case has("Connection refused"):
		return locales.HostSshRefused()
	case has("No route to host", "Network is unreachable"):
		return locales.HostSshUnreachable()
	}
	line := []rune(lastLine(text))
	if len(line) > maxRawProblem {
		line = line[:maxRawProblem]
	}
	return string(line)
}

// maxRawProblem 是 OpenSSH 的原话认不出、原样给出时最多留几个字。
const maxRawProblem = 200

// lastLine 是 text 去掉首尾空白后的最后一行。
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
