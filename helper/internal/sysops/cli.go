package sysops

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

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	cliVersionTimeout = 20 * time.Second
	cliOutputLines    = 8

	cliInstallScript = `set -o pipefail
` + harnessdef.ShellPath + `if command -v curl >/dev/null 2>&1; then
  curl -fsSL --connect-timeout 20 --retry 2 "$1" -o "$2" || exit $?
elif command -v wget >/dev/null 2>&1; then
  wget --no-verbose --tries=3 --timeout=20 -O "$2" "$1" || exit $?
else
  echo "curl or wget is required" >&2
  exit 1
fi
bash "$2"`
)

var (
	CLIUpdateTimeout = 5 * time.Minute
	agySemverRe      = regexp.MustCompile(`\d+\.\d+\.\d+(?:[-+][A-Za-z0-9._-]+)?`)
)

// CLITool 封装一种 CLI 的版本查询、更新与安装行为。
type CLITool struct {
	mu               sync.Mutex
	Script           string
	Argv0            string
	CLIName          string
	Command          string
	InstallURL       string
	InstallEnv       []string
	BusyErr          func() error
	InstallNoBinMsg  locales.Msg
	ParseVersion     func(string) string
	OnSuccess        func(home string)
	OnInstallSuccess func(home string) error
	EnrichStatus     func(home string, reply fsutil.Obj)
}

func (t *CLITool) runScript(parent context.Context, home string, timeout time.Duration, script string, extraEnv []string, timeoutErr func() error, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{"-lc", script, t.Argv0}, args...)...)
	cmd.Dir = home
	cmd.Env = append(append(os.Environ(), "HOME="+home), extraEnv...)
	// 单独进程组，超时或取消时连同 curl/wget/安装脚本派生的子进程一起结束，避免子进程占着管道阻塞 cmd.Run 导致互斥锁不释放。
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
		if errors.Is(ctx.Err(), context.Canceled) {
			return text, -1, context.Canceled
		}
		return text, -1, timeoutErr()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return text, exit.ExitCode(), nil
	}
	return text, 0, err
}

func (t *CLITool) Version(home string) string {
	return t.VersionContext(context.Background(), home)
}

func (t *CLITool) VersionContext(ctx context.Context, home string) string {
	out, code, err := t.runScript(ctx, home, cliVersionTimeout, t.Script, nil, func() error { return context.DeadlineExceeded }, "--version")
	if err != nil || code != 0 || out == "" {
		return ""
	}
	return t.ParseVersion(out)
}

func (t *CLITool) Status(home string) fsutil.Obj {
	reply, _ := t.StatusContext(context.Background(), home)
	return reply
}

func (t *CLITool) StatusContext(ctx context.Context, home string) (fsutil.Obj, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ver := t.VersionContext(ctx, home)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reply := VersionReply(ver)
	if t.EnrichStatus != nil {
		t.EnrichStatus(home, reply)
	}
	return reply, nil
}

func tailLines(out string, limit int) string {
	lines := strings.Split(out, "\n")
	return strings.Join(lines[max(0, len(lines)-limit):], "\n")
}

func lastNonEmptyLine(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return lines[i]
		}
	}
	return ""
}

func (t *CLITool) actionNote(isInstall, ok bool, before, after, output, lang string) string {
	if isInstall {
		if !ok || after == "" {
			reason := any(lastNonEmptyLine(output))
			if reason == "" {
				reason = locales.M("cliInstallError", "cli", t.CLIName)
			}
			return locales.M("cliInstallFailed", "reason", reason).In(lang)
		}
		return locales.M("cliInstalled", "version", after).In(lang)
	}
	if !ok {
		reason := any(lastNonEmptyLine(output))
		if reason == "" {
			reason = locales.M("cliUpdateError", "command", t.Command)
		}
		return locales.M("cliUpdateFailed", "reason", reason).In(lang)
	}
	if after != "" && after != before {
		prev := any(before)
		if before == "" {
			prev = locales.M("cliNotInstalled")
		}
		return locales.M("cliUpdated", "before", prev, "version", after).In(lang)
	}
	return locales.M("cliUpToDate").In(lang)
}

func (t *CLITool) runAction(ctx context.Context, home, lang string, isInstall bool, extraEnv []string, timeoutErr func() error, script string, verifyBin bool, args ...string) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !t.mu.TryLock() {
		return nil, t.BusyErr()
	}
	defer t.mu.Unlock()
	before := t.VersionContext(ctx, home)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, code, err := t.runScript(ctx, home, CLIUpdateTimeout, script, extraEnv, timeoutErr, args...)
	if err != nil {
		return nil, err
	}
	after := t.VersionContext(ctx, home)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ok := code == 0
	if verifyBin && code == 0 && after == "" {
		ok = false
		msg := t.InstallNoBinMsg.In(lang)
		if out != "" {
			out += "\n" + msg
		} else {
			out = msg
		}
	}
	if ok && t.OnSuccess != nil {
		t.OnSuccess(home)
	}
	if ok && isInstall && t.OnInstallSuccess != nil {
		if hookErr := t.OnInstallSuccess(home); hookErr != nil {
			if out != "" {
				out += "\n" + hookErr.Error()
			} else {
				out = hookErr.Error()
			}
		}
	}
	tail := tailLines(out, cliOutputLines)
	reply := VersionReply(after)
	reply["before"] = VersionReply(before)["version"]
	reply["ok"] = ok
	reply["output"] = tail
	reply["note"] = t.actionNote(isInstall, ok, before, after, tail, lang)
	return reply, nil
}

func (t *CLITool) Update(home, lang string) (any, error) {
	return t.UpdateContext(context.Background(), home, lang)
}

func (t *CLITool) UpdateContext(ctx context.Context, home, lang string) (any, error) {
	return t.runAction(ctx, home, lang, false, nil, func() error { return locales.Err("errClaudeUpdateTimeout") }, t.Script, true, "update")
}

func (t *CLITool) Install(home, lang string) (any, error) {
	return t.InstallContext(context.Background(), home, lang)
}

func (t *CLITool) InstallContext(ctx context.Context, home, lang string) (any, error) {
	tmp, err := os.CreateTemp("", "zeta-cli-install-*.sh")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	return t.runAction(ctx, home, lang, true, t.InstallEnv, func() error { return locales.Err("errCliInstallTimeout") }, cliInstallScript, true, t.InstallURL, tmpPath)
}

func VersionReply(version string) fsutil.Obj {
	if version == "" {
		return fsutil.Obj{"version": nil}
	}
	return fsutil.Obj{"version": version}
}

func ParseAgyVersion(out string) string {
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

// EnrichClaudeStatus 从 ~/.claude.json、~/.claude/settings.json 与 ~/.claude/.last-update-result.json 补充状态字段。
func EnrichClaudeStatus(home string, reply fsutil.Obj) {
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
