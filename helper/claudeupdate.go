package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 这台主机上的 Claude Code 与 Antigravity CLI：查版本（system.claude / system.agy）、
// 更新（system.claude_update / system.agy_update）和安装（system.claude_install / system.agy_install），
// 设置页每台主机一组（docs/core.md「主机」）。
// 和对话起的是同一个 CLI：登录 shell 的环境，PATH 末尾补 ~/.local/bin（同 helper/host 的 Start）。

const (
	claudeVersionTimeout = 20 * time.Second
	claudeUpdateTimeout  = 5 * time.Minute
	claudeOutputLines    = 8 // 更新或安装的输出交回最后几行

	cliInstallScript = `set -o pipefail
PATH="$PATH:$HOME/.local/bin"
tmp=$(mktemp "${TMPDIR:-/tmp}/zeta-cli-install.XXXXXX") || exit 1
trap 'rm -f "$tmp"' EXIT
if command -v curl >/dev/null 2>&1; then
  curl -fsSL --connect-timeout 20 --retry 2 "$1" -o "$tmp" || exit $?
elif command -v wget >/dev/null 2>&1; then
  wget -q --timeout=20 -O "$tmp" "$1" || exit $?
else
  echo "curl or wget is required" >&2
  exit 1
fi
bash "$tmp"`
)

type cliTool struct {
	mu              sync.Mutex
	script          string
	argv0           string
	installURL      string
	busyErr         func() error
	installBusyErr  func() error
	installNoBinErr func() error
	parseVersion    func(string) string
}

var (
	agySemverRe = regexp.MustCompile(`\d+\.\d+\.\d+(?:[-+][A-Za-z0-9._-]+)?`)
	claudeCLI   = cliTool{
		script:          `PATH="$PATH:$HOME/.local/bin"; exec claude "$@"`,
		argv0:           "zeta-claude",
		installURL:      "https://claude.ai/install.sh",
		busyErr:         func() error { return locales.Err("errClaudeUpdating") },
		installBusyErr:  func() error { return locales.Err("errClaudeInstalling") },
		installNoBinErr: func() error { return locales.Err("errClaudeInstallVerify") },
		parseVersion: func(out string) string {
			version, _, _ := strings.Cut(out, " ")
			return version
		},
	}
	agyCLI = cliTool{
		script:          `PATH="$PATH:$HOME/.local/bin"; exec "${ZETA_AGY_BIN:-agy}" "$@"`,
		argv0:           "zeta-agy",
		installURL:      "https://antigravity.google/cli/install.sh",
		busyErr:         func() error { return locales.Err("errAgyUpdating") },
		installBusyErr:  func() error { return locales.Err("errAgyInstalling") },
		installNoBinErr: func() error { return locales.Err("errAgyInstallVerify") },
		parseVersion:    parseAgyVersion,
	}
)

func (t *cliTool) run(e *env, timeout time.Duration, args ...string) (string, int, error) {
	return t.runScript(e, timeout, t.script, func() error { return locales.Err("errClaudeUpdateTimeout") }, args...)
}

func (t *cliTool) runScript(e *env, timeout time.Duration, script string, timeoutErr func() error, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-lc", script, t.argv0}, args...)...)
	home := e.home
	if home == "" {
		home = "/"
	}
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "HOME="+home)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	text := strings.TrimSpace(out.String())
	if ctx.Err() != nil {
		return text, -1, timeoutErr()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return text, exit.ExitCode(), nil
	}
	return text, 0, err
}

func (t *cliTool) version(e *env) string {
	out, code, err := t.run(e, claudeVersionTimeout, "--version")
	if err != nil || code != 0 || out == "" {
		return ""
	}
	return t.parseVersion(out)
}

func tailLines(out string, limit int) string {
	lines := strings.Split(out, "\n")
	return strings.Join(lines[max(0, len(lines)-limit):], "\n")
}

func (t *cliTool) update(e *env) (any, error) {
	if !t.mu.TryLock() {
		return nil, t.busyErr()
	}
	defer t.mu.Unlock()
	before := t.version(e)
	out, code, err := t.run(e, claudeUpdateTimeout, "update")
	if err != nil {
		return nil, err
	}
	reply := versionReply(t.version(e))
	reply["before"] = versionReply(before)["version"]
	reply["ok"] = code == 0
	reply["output"] = tailLines(out, claudeOutputLines)
	return reply, nil
}

func (t *cliTool) install(e *env) (any, error) {
	if !t.mu.TryLock() {
		return nil, t.installBusyErr()
	}
	defer t.mu.Unlock()
	before := t.version(e)
	out, code, err := t.runScript(e, claudeUpdateTimeout, cliInstallScript, func() error { return locales.Err("errCliInstallTimeout") }, t.installURL)
	if err != nil {
		return nil, err
	}
	after := t.version(e)
	ok := code == 0 && after != ""
	if code == 0 && after == "" {
		msg := t.installNoBinErr().Error()
		if out != "" {
			out += "\n" + msg
		} else {
			out = msg
		}
	}
	reply := versionReply(after)
	reply["before"] = versionReply(before)["version"]
	reply["ok"] = ok
	reply["output"] = tailLines(out, claudeOutputLines)
	return reply, nil
}

// versionReply 是 system.claude / system.agy 的结果：version 没装时为 null。
func versionReply(version string) obj {
	if version == "" {
		return obj{"version": nil}
	}
	return obj{"version": version}
}

func parseAgyVersion(out string) string {
	if m := agySemverRe.FindString(out); m != "" {
		return m
	}
	for _, field := range strings.Fields(out) {
		if strings.ToLower(field) != "agy" {
			return strings.Trim(field, "(),")
		}
	}
	return ""
}

func systemClaudeMethod(e *env, _ oneShotParams) (any, error) {
	return versionReply(claudeCLI.version(e)), nil
}

func systemClaudeUpdateMethod(e *env, _ oneShotParams) (any, error) { return claudeCLI.update(e) }

func systemClaudeInstallMethod(e *env, _ oneShotParams) (any, error) { return claudeCLI.install(e) }

func systemAgyMethod(e *env, _ oneShotParams) (any, error) {
	return versionReply(agyCLI.version(e)), nil
}

func systemAgyUpdateMethod(e *env, _ oneShotParams) (any, error) {
	rep, err := agyCLI.update(e)
	if err == nil {
		if m, ok := rep.(obj); ok && m["ok"] == true {
			agystore.InvalidateModelCatalog(e.home)
		}
	}
	return rep, err
}

func systemAgyInstallMethod(e *env, _ oneShotParams) (any, error) {
	rep, err := agyCLI.install(e)
	if err == nil {
		if m, ok := rep.(obj); ok && m["ok"] == true {
			agystore.InvalidateModelCatalog(e.home)
		}
	}
	return rep, err
}
