package claudecfg

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
)

// PhoneMcpServerName 是独立手机工具 MCP 服务器的固定名称。
const PhoneMcpServerName = phonehub.ServerName

// PhoneMcpEnvVars 是 Codex 配置中需要透传给 zeta-phone-use 的环境变量列表。
var PhoneMcpEnvVars = []string{"ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"}

// PhoneMcpHarnessStatus 是单个 Agent 工具上 zeta-phone-use 的配置与安装结果。
type PhoneMcpHarnessStatus struct {
	Harness          string `json:"harness"`
	CLIInstalled     bool   `json:"cliInstalled"`
	Configured       bool   `json:"configured"`
	Command          string `json:"command,omitempty"`
	UpToDate         bool   `json:"upToDate"`
	LegacyRulesCount int    `json:"legacyRulesCount,omitempty"`
	Action           string `json:"action,omitempty"`
	Error            string `json:"error,omitempty"`
}

// PhoneMcpStatus 是主机级 zeta-phone-use 可执行入口、本地工具缓存与三家工具配置的汇总状态。
type PhoneMcpStatus struct {
	Command     string                  `json:"command"`
	BinaryReady bool                    `json:"binaryReady"`
	CachedTools int                     `json:"cachedTools"`
	Harnesses   []PhoneMcpHarnessStatus `json:"harnesses"`
}

func (s *Store) zetaName() string {
	return cmp.Or(strings.TrimSpace(s.opts.ZetaName), "zeta")
}

// PhoneMcpCommand 返回该主机上 zeta-phone-use 的展开后绝对路径（不含字面量 ~）。
func (s *Store) PhoneMcpCommand() string {
	return filepath.Join(s.Home(), ".cache", s.zetaName(), "bin", PhoneMcpServerName)
}

func (s *Store) phoneCachePath() string {
	if dir := strings.TrimSpace(s.opts.CoreDir); dir != "" {
		return phonehub.CachePath(dir)
	}
	if p, err := core.Locate(s.Home(), s.zetaName()); err == nil {
		return phonehub.CachePath(filepath.Dir(p.Socket))
	}
	return phonehub.CachePath(filepath.Join(s.Home(), ".cache", s.zetaName(), "core"))
}

// EnsurePhoneMcpSymlink 防御性原子确保 ~/.cache/<ZETA_NAME>/bin/zeta-phone-use 指向当前 zeta-helper 可执行文件。
func (s *Store) EnsurePhoneMcpSymlink() (string, error) {
	linkPath := s.PhoneMcpCommand()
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
	if filepath.Dir(exe) == binDir && filepath.Base(exe) != PhoneMcpServerName {
		target = filepath.Base(exe)
	}
	tmpLink := filepath.Join(binDir, fmt.Sprintf(".%s.link.%d.%d", PhoneMcpServerName, os.Getpid(), time.Now().UnixNano()))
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

// PhoneMcpStatus 查询本主机上 zeta-phone-use 入口与三家工具（Claude / Antigravity / Codex）的配置状态。
func (s *Store) PhoneMcpStatus(ctx context.Context) (PhoneMcpStatus, error) {
	cmdPath := s.PhoneMcpCommand()
	st := PhoneMcpStatus{
		Command:     cmdPath,
		BinaryReady: isExecutableFile(cmdPath),
		CachedTools: countCachedPhoneTools(s.phoneCachePath()),
		Harnesses:   make([]PhoneMcpHarnessStatus, 0, len(harnessdef.All)),
	}
	for _, h := range harnessdef.All {
		st.Harnesses = append(st.Harnesses, s.inspectPhoneMcpHarness(ctx, h, cmdPath))
	}
	return st, nil
}

// InstallPhoneMcp 在指定（或全部已安装）的 Agent 工具用户级配置中幂等安装 zeta-phone-use。
// 单个工具失败或未安装 CLI 时记录分工具状态，不阻断其余工具。
func (s *Store) InstallPhoneMcp(ctx context.Context, harnesses []string) (PhoneMcpStatus, error) {
	cmdPath, err := s.EnsurePhoneMcpSymlink()
	if err != nil {
		return PhoneMcpStatus{}, fmt.Errorf("准备 %s 入口失败: %w", PhoneMcpServerName, err)
	}
	targets, explicit := resolvePhoneMcpTargets(harnesses)
	actions := map[harnessdef.Harness]string{}
	errs := map[harnessdef.Harness]string{}

	for _, h := range targets {
		installed := s.isCLIInstalled(ctx, h)
		if !explicit && !installed {
			actions[h] = "skipped"
			continue
		}
		if h == harnessdef.Claude && !installed {
			actions[h] = "skipped"
			continue
		}
		if err := s.installPhoneMcpForHarness(ctx, h, cmdPath); err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		actions[h] = "installed"
	}

	st, err := s.PhoneMcpStatus(ctx)
	if err != nil {
		return PhoneMcpStatus{}, err
	}
	for i := range st.Harnesses {
		h := harnessdef.For(st.Harnesses[i].Harness)
		if act, ok := actions[h]; ok {
			st.Harnesses[i].Action = act
			st.Harnesses[i].Error = errs[h]
		}
	}
	return st, nil
}

// UninstallPhoneMcp 从指定（或全部已配置）的 Agent 工具用户级配置中幂等移除 zeta-phone-use。
func (s *Store) UninstallPhoneMcp(ctx context.Context, harnesses []string) (PhoneMcpStatus, error) {
	targets, _ := resolvePhoneMcpTargets(harnesses)
	actions := map[harnessdef.Harness]string{}
	errs := map[harnessdef.Harness]string{}

	for _, h := range targets {
		sub := s.ForHarness(h.Name())
		entry, found, err := sub.findUserPhoneMcp()
		if err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		if !found {
			actions[h] = "skipped"
			continue
		}
		_ = entry
		if h == harnessdef.Claude && !s.isCLIInstalled(ctx, h) {
			actions[h] = "error"
			errs[h] = "未找到 claude 命令，无法移除用户级 MCP 配置"
			continue
		}
		if err := sub.RemoveMcp(ctx, "user", PhoneMcpServerName, s.Home()); err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		actions[h] = "uninstalled"
	}

	st, err := s.PhoneMcpStatus(ctx)
	if err != nil {
		return PhoneMcpStatus{}, err
	}
	for i := range st.Harnesses {
		h := harnessdef.For(st.Harnesses[i].Harness)
		if act, ok := actions[h]; ok {
			st.Harnesses[i].Action = act
			st.Harnesses[i].Error = errs[h]
		}
	}
	return st, nil
}

func resolvePhoneMcpTargets(names []string) ([]harnessdef.Harness, bool) {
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

func (s *Store) inspectPhoneMcpHarness(ctx context.Context, h harnessdef.Harness, wantCmd string) PhoneMcpHarnessStatus {
	sub := s.ForHarness(h.Name())
	st := PhoneMcpHarnessStatus{
		Harness:          h.Name(),
		CLIInstalled:     s.isCLIInstalled(ctx, h),
		LegacyRulesCount: sub.countLegacyPhoneRules(h),
	}
	entry, found, err := sub.findUserPhoneMcp()
	if err != nil {
		st.Error = err.Error()
		return st
	}
	if !found {
		return st
	}
	st.Configured = true
	cmd, _ := entry.config.str("command")
	st.Command = cmd
	st.UpToDate = phoneMcpEntryUpToDate(h, entry.config, wantCmd)
	return st
}

func phoneMcpEntryUpToDate(h harnessdef.Harness, cfg *object, wantCmd string) bool {
	cmd, _ := cfg.str("command")
	if cmd != wantCmd {
		return false
	}
	if h == harnessdef.Codex {
		gotVars := stringItems(cfg.vals["env_vars"])
		for _, want := range PhoneMcpEnvVars {
			if !slices.Contains(gotVars, want) {
				return false
			}
		}
	}
	return true
}

func (s *Store) findUserPhoneMcp() (mcpEntry, bool, error) {
	entries, err := s.scanMcp(s.Home())
	if err != nil {
		return mcpEntry{}, false, err
	}
	for _, e := range entries {
		if e.scope == "user" && e.name == PhoneMcpServerName {
			return e, true, nil
		}
	}
	return mcpEntry{}, false, nil
}

func (s *Store) installPhoneMcpForHarness(ctx context.Context, h harnessdef.Harness, cmdPath string) error {
	sub := s.ForHarness(h.Name())
	cfg := newObject()
	cfg.set("command", cmdPath)
	cfg.set("args", []any{})

	switch h {
	case harnessdef.Claude:
		cfg.set("type", "stdio")
		return sub.claudeUpsertUserMcp(ctx, PhoneMcpServerName, cfg)
	case harnessdef.Agy:
		return sub.addAgyJSON("user", PhoneMcpServerName, cfg)
	case harnessdef.Codex:
		envVars := make([]any, len(PhoneMcpEnvVars))
		for i, k := range PhoneMcpEnvVars {
			envVars[i] = k
		}
		cfg.set("env_vars", envVars)
		return sub.addCodexMcpJSON("user", PhoneMcpServerName, cfg)
	default:
		return fmt.Errorf("不支持的工具: %s", h)
	}
}

// claudeUpsertUserMcp 幂等覆盖 Claude Code 用户级 MCP 配置：
// 若已存在同名条目则先删再加，重加失败时把原配置写回回滚。
func (s *Store) claudeUpsertUserMcp(ctx context.Context, name string, cfg *object) error {
	orig, found, err := s.findUserPhoneMcp()
	if err != nil {
		return err
	}
	if found {
		if err := s.claudeRemoveMcp(ctx, "user", name, s.Home()); err != nil {
			return err
		}
		if err := s.claudeAddJSON(ctx, s.Home(), "user", name, cfg); err != nil {
			_ = s.claudeAddJSON(ctx, s.Home(), "user", name, orig.config)
			return err
		}
		return nil
	}
	return s.claudeAddJSON(ctx, s.Home(), "user", name, cfg)
}

func (s *Store) isCLIInstalled(ctx context.Context, h harnessdef.Harness) bool {
	if s.opts.CLIInstalled != nil {
		return s.opts.CLIInstalled(ctx, h)
	}
	bin := cliBinaryFor(h)
	if bin == "" {
		return false
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	script := harnessdef.ShellPath + `command -v ` + bin + ` >/dev/null 2>&1`
	_, code, err := run(checkCtx, s.loginCommand(checkCtx, script, nil, nil), nil)
	return err == nil && code == 0
}

func cliBinaryFor(h harnessdef.Harness) string {
	switch h {
	case harnessdef.Claude:
		return harnessdef.ClaudeBin
	case harnessdef.Agy:
		return harnessdef.AgyBin
	case harnessdef.Codex:
		return harnessdef.CodexBin
	default:
		return ""
	}
}

func (s *Store) countLegacyPhoneRules(h harnessdef.Harness) int {
	if h == harnessdef.Codex {
		return 0
	}
	rules, err := s.Permissions()
	if err != nil {
		return 0
	}
	count := 0
	for _, r := range rules {
		text := strings.TrimSpace(r.Text)
		if text == "mcp__phone" || strings.HasPrefix(text, "mcp__phone__") || strings.HasPrefix(text, "mcp(phone/") {
			count++
		}
	}
	return count
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}

func countCachedPhoneTools(cachePath string) int {
	c, err := phonehub.ReadCache(cachePath)
	if err != nil {
		var pathErr *os.PathError
		_ = errors.As(err, &pathErr)
		return 0
	}
	return len(c.Tools)
}

// decodeRawPhoneTools 确保 JSON 序列化字段完整（编译期验证导出类型）。
var _ = json.RawMessage(nil)
