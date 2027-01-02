package harnesscfg

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// HostMcpEnvVars 是 Codex 配置中需要透传给主机托管 MCP 服务器（zeta-phone-use / zeta-peers）的环境变量列表。
var HostMcpEnvVars = []string{"ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"}

func (s *Store) zetaName() string {
	return cmp.Or(strings.TrimSpace(s.opts.ZetaName), "zeta")
}

func (s *Store) mcpToolCommand(serverName string) string {
	return filepath.Join(s.Home(), ".cache", s.zetaName(), "bin", serverName)
}

func (s *Store) coreCacheDir() string {
	if dir := strings.TrimSpace(s.opts.CoreDir); dir != "" {
		return dir
	}
	if p, err := core.Locate(s.Home(), s.zetaName()); err == nil {
		return filepath.Dir(p.Socket)
	}
	return filepath.Join(s.Home(), ".cache", s.zetaName(), "core")
}

func (s *Store) ensureMcpSymlink(serverName string) (string, error) {
	linkPath := s.mcpToolCommand(serverName)
	binDir := filepath.Dir(linkPath)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", err
	}
	exe := strings.TrimSpace(s.opts.HelperExe)
	if exe == "" {
		var err error
		exe, err = os.Executable()
		if err != nil {
			return "", err
		}
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	target := exe
	if filepath.Dir(exe) == binDir && filepath.Base(exe) != serverName {
		target = filepath.Base(exe)
	}
	tmpLink := filepath.Join(binDir, fmt.Sprintf(".%s.link.%d.%d", serverName, os.Getpid(), time.Now().UnixNano()))
	_ = os.Remove(tmpLink)
	if err := os.Symlink(target, tmpLink); err != nil {
		return "", err
	}
	if err := os.Rename(tmpLink, linkPath); err != nil {
		_ = os.Remove(tmpLink)
		return "", err
	}
	return linkPath, nil
}

func resolveHostMcpTargets(names []string) ([]harnessdef.Harness, bool) {
	if len(names) == 0 {
		return slices.Clone(harnessdef.All), false
	}
	var out []harnessdef.Harness
	for _, raw := range names {
		want := strings.TrimSpace(raw)
		for _, h := range harnessdef.All {
			if h.Name() == want && !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
	}
	return out, true
}

// hostMcpEntryUpToDate 判定托管 MCP 服务器（zeta-phone-use / zeta-peers 共用基线）的 command 与 env_vars 是否最新。
func hostMcpEntryUpToDate(requiredEnvVars []string, cfg *object, wantCmd string) bool {
	cmd, _ := cfg.str("command")
	if cmd != wantCmd {
		return false
	}
	if len(requiredEnvVars) > 0 {
		gotVars := stringItems(cfg.vals["env_vars"])
		for _, want := range requiredEnvVars {
			if !slices.Contains(gotVars, want) {
				return false
			}
		}
	}
	return true
}

func mergeStringItems(existing, required []string) []any {
	merged := make([]string, 0, len(existing)+len(required))
	for _, v := range existing {
		if !slices.Contains(merged, v) {
			merged = append(merged, v)
		}
	}
	for _, want := range required {
		if !slices.Contains(merged, want) {
			merged = append(merged, want)
		}
	}
	return toAnySlice(merged)
}

func (s *Store) findUserMcp(serverName string) (mcpEntry, bool, error) {
	entries, err := s.scanMcp(s.Home())
	if err != nil {
		return mcpEntry{}, false, err
	}
	for _, e := range entries {
		if e.scope == "user" && e.name == serverName {
			return e, true, nil
		}
	}
	return mcpEntry{}, false, nil
}

func (s *Store) installHostMcpForHarness(ctx context.Context, h harnessdef.Harness, serverName, cmdPath string, codexMinToolTimeoutSec int64) error {
	sub, err := s.ForHarness(h.Name())
	if err != nil {
		return err
	}
	if h == harnessdef.Codex && codexMinToolTimeoutSec > 0 {
		return sub.upsertCodexHostMcp(serverName, cmdPath, sub.spec.mcp.hostEnvVars, codexMinToolTimeoutSec)
	}
	cfg := newObject()
	cfg.set("type", "stdio")
	cfg.set("command", cmdPath)
	cfg.set("args", []any{})
	if len(sub.spec.mcp.hostEnvVars) > 0 {
		cfg.set("env_vars", toAnySlice(sub.spec.mcp.hostEnvVars))
	}
	return sub.spec.mcp.addJSON(sub, ctx, "", "user", serverName, cfg)
}

func (s *Store) installHostMcpTargets(
	ctx context.Context,
	serverName string,
	harnesses []string,
	codexMinToolTimeoutSec int64,
) (installedMap map[harnessdef.Harness]bool, actions, errs map[harnessdef.Harness]string, err error) {
	cmdPath, err := s.ensureMcpSymlink(serverName)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("准备 %s 入口失败: %w", serverName, err)
	}
	targets, explicit := resolveHostMcpTargets(harnesses)
	installedMap = s.detectInstalledCLIs(ctx)
	actions = map[harnessdef.Harness]string{}
	errs = map[harnessdef.Harness]string{}
	for _, h := range targets {
		if !installedMap[h] && !explicit {
			actions[h] = "skipped"
			continue
		}
		if err := s.installHostMcpForHarness(ctx, h, serverName, cmdPath, codexMinToolTimeoutSec); err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		actions[h] = "installed"
	}
	return installedMap, actions, errs, nil
}

func (s *Store) uninstallHostMcpTargets(
	ctx context.Context,
	serverName string,
	harnesses []string,
) (installedMap map[harnessdef.Harness]bool, actions, errs map[harnessdef.Harness]string) {
	targets, _ := resolveHostMcpTargets(harnesses)
	installedMap = s.detectInstalledCLIs(ctx)
	actions = map[harnessdef.Harness]string{}
	errs = map[harnessdef.Harness]string{}
	for _, h := range targets {
		sub, err := s.ForHarness(h.Name())
		if err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		_, found, err := sub.findUserMcp(serverName)
		if err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		if !found {
			actions[h] = "skipped"
			continue
		}
		if err := sub.RemoveMcp(ctx, "user", serverName, s.Home()); err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		actions[h] = "uninstalled"
	}
	return installedMap, actions, errs
}

// detectInstalledCLIs 通过单次登录 shell 批量探测全部工具的 CLI 二进制，避免串行拉起多次 bash -lc。
func (s *Store) detectInstalledCLIs(ctx context.Context) map[harnessdef.Harness]bool {
	out := make(map[harnessdef.Harness]bool, len(harnessdef.All))
	if s.opts.CLIInstalled != nil {
		for _, h := range harnessdef.All {
			out[h] = s.opts.CLIInstalled(ctx, h)
		}
		return out
	}
	var b strings.Builder
	b.WriteString(harnessdef.ShellPath)
	for _, h := range harnessdef.All {
		if bin := cliBinaryFor(h); bin != "" {
			fmt.Fprintf(&b, "command -v %s >/dev/null 2>&1 && echo %s; ", bin, h.Name())
		}
	}
	b.WriteString("true")
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	text, code, err := run(checkCtx, s.loginCommand(checkCtx, b.String(), nil, nil), nil)
	if err != nil || code != 0 {
		return out
	}
	for line := range strings.SplitSeq(text, "\n") {
		name := strings.TrimSpace(line)
		for _, h := range harnessdef.All {
			if h.Name() == name {
				out[h] = true
			}
		}
	}
	return out
}

func cliBinaryFor(h harnessdef.Harness) string {
	switch h {
	case harnessdef.Agy:
		return harnessdef.AgyBin
	case harnessdef.Codex:
		return harnessdef.CodexBin
	default:
		return ""
	}
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}
