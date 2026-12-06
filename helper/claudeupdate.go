package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 这台主机上各工具 CLI 的版本查询（system.cli）、更新（system.cli_update）和安装（system.cli_install），
// 按 harness 经 harness.cli() 接缝分发（docs/core.md「主机」）。
// 和对话起的是同一个 CLI：登录 shell 的环境，PATH 末尾补 ~/.local/bin（同 helper/host 的 Start）。

const (
	claudeVersionTimeout = 20 * time.Second
	claudeOutputLines    = 8 // 更新或安装的输出交回最后几行

	cliInstallScript = `set -o pipefail
PATH="$PATH:$HOME/.local/bin"
if command -v curl >/dev/null 2>&1; then
  curl -fsSL --connect-timeout 20 --retry 2 "$1" -o "$2" || exit $?
elif command -v wget >/dev/null 2>&1; then
  wget --no-verbose --tries=3 --timeout=20 -O "$2" "$1" || exit $?
else
  echo "curl or wget is required" >&2
  exit 1
fi
bash "$2"`

	codexNpmInstallScript = `set -o pipefail
PATH="$PATH:$HOME/.local/bin"
if ! command -v npm >/dev/null 2>&1; then
  echo "npm is required to install or update @openai/codex" >&2
  exit 1
fi
npm install -g @openai/codex@latest`
)

var (
	claudeUpdateTimeout = 5 * time.Minute
	agySemverRe         = regexp.MustCompile(`\d+\.\d+\.\d+(?:[-+][A-Za-z0-9._-]+)?`)
)

type cliTool struct {
	mu              sync.Mutex
	script          string
	argv0           string
	installURL      string
	updateScript    string
	installScript   string
	busyErr         func() error
	installNoBinMsg locales.Msg
	parseVersion    func(string) string
	onSuccess       func(home string)
	enrichStatus    func(home string, reply obj)
}

func (t *cliTool) run(e *env, timeout time.Duration, args ...string) (string, int, error) {
	return t.runScript(e, timeout, t.script, func() error { return locales.Err("errClaudeUpdateTimeout") }, args...)
}

func (t *cliTool) runScript(e *env, timeout time.Duration, script string, timeoutErr func() error, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-lc", script, t.argv0}, args...)...)
	home := e.tilde()
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "HOME="+home)
	// 单独进程组，超时时连同 curl/wget/安装脚本派生的子进程一起结束，避免子进程占着管道阻塞 cmd.Run 导致互斥锁不释放。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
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

func (t *cliTool) status(e *env) obj {
	reply := versionReply(t.version(e))
	if t.enrichStatus != nil {
		t.enrichStatus(e.tilde(), reply)
	}
	return reply
}

func tailLines(out string, limit int) string {
	lines := strings.Split(out, "\n")
	return strings.Join(lines[max(0, len(lines)-limit):], "\n")
}

func (t *cliTool) runAction(e *env, lang string, timeoutErr func() error, script string, verifyBin bool, args ...string) (any, error) {
	if !t.mu.TryLock() {
		return nil, t.busyErr()
	}
	defer t.mu.Unlock()
	before := t.version(e)
	out, code, err := t.runScript(e, claudeUpdateTimeout, script, timeoutErr, args...)
	if err != nil {
		return nil, err
	}
	after := t.version(e)
	ok := code == 0
	if verifyBin && code == 0 && after == "" {
		ok = false
		msg := t.installNoBinMsg.In(lang)
		if out != "" {
			out += "\n" + msg
		} else {
			out = msg
		}
	}
	if ok && t.onSuccess != nil {
		t.onSuccess(e.tilde())
	}
	reply := versionReply(after)
	reply["before"] = versionReply(before)["version"]
	reply["ok"] = ok
	reply["output"] = tailLines(out, claudeOutputLines)
	return reply, nil
}

func (t *cliTool) update(e *env) (any, error) {
	if t.updateScript != "" {
		return t.runAction(e, "", func() error { return locales.Err("errClaudeUpdateTimeout") }, t.updateScript, false)
	}
	return t.runAction(e, "", func() error { return locales.Err("errClaudeUpdateTimeout") }, t.script, false, "update")
}

func (t *cliTool) install(e *env, lang string) (any, error) {
	if t.installScript != "" {
		return t.runAction(e, lang, func() error { return locales.Err("errCliInstallTimeout") }, t.installScript, true)
	}
	tmp, err := os.CreateTemp("", "zeta-cli-install-*.sh")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	return t.runAction(e, lang, func() error { return locales.Err("errCliInstallTimeout") }, cliInstallScript, true, t.installURL, tmpPath)
}

// versionReply 是 system.cli 的结果：version 没装时为 null。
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

// claudeLastUpdateResult 是 ~/.claude/.last-update-result.json 记录的上次自动/手动更新结果。
type claudeLastUpdateResult struct {
	Timestamp   string `json:"timestamp,omitempty"`
	Path        string `json:"path,omitempty"`
	Outcome     string `json:"outcome,omitempty"`
	Status      string `json:"status,omitempty"`
	VersionFrom string `json:"version_from,omitempty"`
	VersionTo   string `json:"version_to,omitempty"`
	ErrorCode   string `json:"error_code,omitempty"`
}

func (r claudeLastUpdateResult) empty() bool {
	return r.Timestamp == "" && r.Path == "" && r.Outcome == "" && r.Status == "" &&
		r.VersionFrom == "" && r.VersionTo == "" && r.ErrorCode == ""
}

// enrichClaudeStatus 从 ~/.claude.json、~/.claude/settings.json 与 ~/.claude/.last-update-result.json
// 补充安装方式、更新通道与上次更新结果；文件缺失或解析失败时静默跳过，保持向后兼容。
func enrichClaudeStatus(home string, reply obj) {
	if home == "" {
		return
	}
	if data, err := os.ReadFile(filepath.Join(home, ".claude.json")); err == nil {
		var cfg struct {
			InstallMethod string `json:"installMethod"`
		}
		if json.Unmarshal(data, &cfg) == nil && cfg.InstallMethod != "" {
			reply["installMethod"] = cfg.InstallMethod
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); err == nil {
		var settings struct {
			AutoUpdatesChannel string `json:"autoUpdatesChannel"`
		}
		if json.Unmarshal(data, &settings) == nil && settings.AutoUpdatesChannel != "" {
			reply["autoUpdatesChannel"] = settings.AutoUpdatesChannel
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, ".claude", ".last-update-result.json")); err == nil {
		var last claudeLastUpdateResult
		if json.Unmarshal(data, &last) == nil && !last.empty() {
			reply["lastUpdateResult"] = last
		}
	}
}

func systemCLIMethod(e *env, p oneShotParams) (any, error) {
	return harnessFor(p.Harness).cli().status(e), nil
}

func systemCLIUpdateMethod(e *env, p oneShotParams) (any, error) {
	return harnessFor(p.Harness).cli().update(e)
}

func systemCLIInstallMethod(e *env, p oneShotParams) (any, error) {
	return harnessFor(p.Harness).cli().install(e, p.lang)
}
