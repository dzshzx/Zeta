package harnesscfg

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// PhoneMcpServerName 是独立手机工具 MCP 服务器的固定名称。
const PhoneMcpServerName = "zeta-phone-use"

// codexPhoneMcpMinToolTimeoutSec 是 Codex 上 zeta-phone-use 要求的最小工具超时（秒），
// 用于容纳长程视觉任务（run_gui_task）而不被 Codex 默认短超时中断。
const codexPhoneMcpMinToolTimeoutSec int64 = 600

const phoneToolsCacheFile = "phone-tools-cache.json"

type phoneToolCache struct {
	Tools []json.RawMessage `json:"tools"`
}

func readPhoneToolCache(path string) (phoneToolCache, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return phoneToolCache{}, err
	}
	var c phoneToolCache
	if err := json.Unmarshal(data, &c); err != nil {
		return phoneToolCache{}, err
	}
	return c, nil
}

// PhoneMcpEnvVars 是 Codex 配置中需要透传给 zeta-phone-use 的环境变量列表。
var PhoneMcpEnvVars = []string{"ZETA_HOST", "ZETA_NAME", "ZETA_CORE_DIR"}

// PhoneMcpHarnessStatus 是单个 Agent 工具上 zeta-phone-use 的配置与安装结果。
type PhoneMcpHarnessStatus struct {
	Harness      string `json:"harness"`
	CLIInstalled bool   `json:"cliInstalled"`
	Configured   bool   `json:"configured"`
	Command      string `json:"command,omitempty"`
	UpToDate     bool   `json:"upToDate"`
	Action       string `json:"action,omitempty"`
	Error        string `json:"error,omitempty"`
}

// PhoneMcpStatus 是主机级 zeta-phone-use 可执行入口、本地工具缓存与各工具配置的汇总状态。
type PhoneMcpStatus struct {
	Command     string                  `json:"command"`
	BinaryReady bool                    `json:"binaryReady"`
	CachedTools int                     `json:"cachedTools"`
	Harnesses   []PhoneMcpHarnessStatus `json:"harnesses"`
	ToolBudgets []McpToolBudget         `json:"toolBudgets,omitempty"`
}

func (s *Store) zetaName() string {
	return cmp.Or(strings.TrimSpace(s.opts.ZetaName), "zeta")
}

// PhoneMcpCommand 返回该主机上 zeta-phone-use 的展开后绝对路径（不含字面量 ~）。
func (s *Store) PhoneMcpCommand() string {
	return s.mcpToolCommand(PhoneMcpServerName)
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

func (s *Store) phoneCachePath() string {
	return filepath.Join(s.coreCacheDir(), phoneToolsCacheFile)
}

// EnsurePhoneMcpSymlink 防御性原子确保 ~/.cache/<ZETA_NAME>/bin/zeta-phone-use 指向当前 zeta-helper 可执行文件。
func (s *Store) EnsurePhoneMcpSymlink() (string, error) {
	return s.ensureMcpSymlink(PhoneMcpServerName)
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

// PhoneMcpStatus 查询本主机上 zeta-phone-use 入口与各工具（Antigravity / Codex）的配置状态。
func (s *Store) PhoneMcpStatus(ctx context.Context) (PhoneMcpStatus, error) {
	return s.phoneMcpStatusWithInstalled(ctx, s.detectInstalledCLIs(ctx)), nil
}

// InstallPhoneMcp 在指定（或全部已安装）的 Agent 工具用户级配置中幂等安装 zeta-phone-use。
// 单个工具失败或未安装 CLI 时记录分工具状态，不阻断其余工具。
func (s *Store) InstallPhoneMcp(ctx context.Context, harnesses []string) (PhoneMcpStatus, error) {
	installedMap, actions, errs, err := s.installHostMcpTargets(ctx, PhoneMcpServerName, harnesses)
	if err != nil {
		return PhoneMcpStatus{}, err
	}
	return s.statusWithActions(ctx, installedMap, actions, errs), nil
}

// UninstallPhoneMcp 从指定（或全部已配置）的 Agent 工具用户级配置中幂等移除 zeta-phone-use。
func (s *Store) UninstallPhoneMcp(ctx context.Context, harnesses []string) (PhoneMcpStatus, error) {
	installedMap, actions, errs := s.uninstallHostMcpTargets(ctx, PhoneMcpServerName, harnesses)
	return s.statusWithActions(ctx, installedMap, actions, errs), nil
}

func (s *Store) phoneMcpStatusWithInstalled(ctx context.Context, installedMap map[harnessdef.Harness]bool) PhoneMcpStatus {
	cmdPath := s.PhoneMcpCommand()
	st := PhoneMcpStatus{
		Command:     cmdPath,
		BinaryReady: isExecutableFile(cmdPath),
		CachedTools: countCachedPhoneTools(s.phoneCachePath()),
		Harnesses:   make([]PhoneMcpHarnessStatus, 0, len(harnessdef.All)),
	}
	for _, h := range harnessdef.All {
		hs := s.inspectPhoneMcpHarness(h, installedMap[h], cmdPath)
		st.Harnesses = append(st.Harnesses, hs)
		if (hs.CLIInstalled || hs.Configured) && harnessToolLimit(h) > 0 {
			if sub, err := s.ForHarness(h.Name()); err == nil {
				if b, err := sub.McpToolBudget(ctx, "", false, false); err == nil && b.Limit > 0 {
					st.ToolBudgets = append(st.ToolBudgets, b)
				}
			}
		}
	}
	return st
}

func (s *Store) statusWithActions(
	ctx context.Context,
	installedMap map[harnessdef.Harness]bool,
	actions map[harnessdef.Harness]string,
	errs map[harnessdef.Harness]string,
) PhoneMcpStatus {
	st := s.phoneMcpStatusWithInstalled(ctx, installedMap)
	for i := range st.Harnesses {
		h, err := harnessdef.Lookup(st.Harnesses[i].Harness)
		if err != nil {
			continue
		}
		if act, ok := actions[h]; ok {
			st.Harnesses[i].Action = act
			st.Harnesses[i].Error = errs[h]
		}
	}
	return st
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

func (s *Store) inspectPhoneMcpHarness(h harnessdef.Harness, cliInstalled bool, wantCmd string) PhoneMcpHarnessStatus {
	sub, _ := s.ForHarness(h.Name())
	st := PhoneMcpHarnessStatus{
		Harness:      h.Name(),
		CLIInstalled: cliInstalled,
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
	st.UpToDate = phoneMcpEntryUpToDate(h, sub.spec.mcp.phoneEnvVars, entry.config, wantCmd)
	return st
}

// phoneMcpEntryUpToDate 判定 zeta-phone-use 配置是否已是最新：
// 除公共 command/env_vars 校验外，仅对 Codex 判定 tool_timeout_sec >= 600（Agy 不写无定义字段）。
func phoneMcpEntryUpToDate(h harnessdef.Harness, requiredEnvVars []string, cfg *object, wantCmd string) bool {
	if !hostMcpEntryUpToDate(requiredEnvVars, cfg, wantCmd) {
		return false
	}
	if h == harnessdef.Codex && !toolTimeoutAtLeast(cfg, codexPhoneMcpMinToolTimeoutSec) {
		return false
	}
	return true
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

func toolTimeoutAtLeast(cfg *object, minSec int64) bool {
	if cfg == nil {
		return false
	}
	v, ok := cfg.get("tool_timeout_sec")
	if !ok {
		return false
	}
	switch x := v.(type) {
	case json.Number:
		if n, err := strconv.ParseInt(x.String(), 10, 64); err == nil {
			return n >= minSec
		}
		f, err := strconv.ParseFloat(x.String(), 64)
		return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && f >= float64(minSec)
	case int:
		return int64(x) >= minSec
	case int64:
		return x >= minSec
	case float64:
		return !math.IsNaN(x) && !math.IsInf(x, 0) && x >= float64(minSec)
	default:
		return false
	}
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

func (s *Store) findUserPhoneMcp() (mcpEntry, bool, error) {
	return s.findUserMcp(PhoneMcpServerName)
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

func (s *Store) installHostMcpForHarness(ctx context.Context, h harnessdef.Harness, serverName, cmdPath string) error {
	sub, err := s.ForHarness(h.Name())
	if err != nil {
		return err
	}
	if h == harnessdef.Codex && serverName == PhoneMcpServerName {
		return sub.upsertCodexPhoneMcp(serverName, cmdPath, sub.spec.mcp.phoneEnvVars, codexPhoneMcpMinToolTimeoutSec)
	}
	cfg := newObject()
	cfg.set("type", "stdio")
	cfg.set("command", cmdPath)
	cfg.set("args", []any{})
	if len(sub.spec.mcp.phoneEnvVars) > 0 {
		cfg.set("env_vars", toAnySlice(sub.spec.mcp.phoneEnvVars))
	}
	return sub.spec.mcp.upsertUser(sub, ctx, serverName, cfg)
}

func (s *Store) installHostMcpTargets(
	ctx context.Context,
	serverName string,
	harnesses []string,
) (installedMap map[harnessdef.Harness]bool, actions, errs map[harnessdef.Harness]string, err error) {
	cmdPath, err := s.ensureMcpSymlink(serverName)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("准备 %s 入口失败: %w", serverName, err)
	}
	targets, explicit := resolvePhoneMcpTargets(harnesses)
	installedMap = s.detectInstalledCLIs(ctx)
	actions = map[harnessdef.Harness]string{}
	errs = map[harnessdef.Harness]string{}
	for _, h := range targets {
		if !installedMap[h] && !explicit {
			actions[h] = "skipped"
			continue
		}
		if err := s.installHostMcpForHarness(ctx, h, serverName, cmdPath); err != nil {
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
	targets, _ := resolvePhoneMcpTargets(harnesses)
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

func countCachedPhoneTools(cachePath string) int {
	c, err := readPhoneToolCache(cachePath)
	if err != nil {
		return 0
	}
	return len(c.Tools)
}
