package harnesscfg

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"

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

// PhoneMcpCommand 返回该主机上 zeta-phone-use 的展开后绝对路径（不含字面量 ~）。
func (s *Store) PhoneMcpCommand() string {
	return s.mcpToolCommand(PhoneMcpServerName)
}

func (s *Store) phoneCachePath() string {
	return filepath.Join(s.coreCacheDir(), phoneToolsCacheFile)
}

// EnsurePhoneMcpSymlink 防御性原子确保 ~/.cache/<ZETA_NAME>/bin/zeta-phone-use 指向当前 zeta-helper 可执行文件。
func (s *Store) EnsurePhoneMcpSymlink() (string, error) {
	return s.ensureMcpSymlink(PhoneMcpServerName)
}

// PhoneMcpStatus 查询本主机上 zeta-phone-use 入口与各工具（Antigravity / Codex）的配置状态。
func (s *Store) PhoneMcpStatus(ctx context.Context) (PhoneMcpStatus, error) {
	return s.phoneMcpStatusWithInstalled(ctx, s.detectInstalledCLIs(ctx)), nil
}

// InstallPhoneMcp 在指定（或全部已安装）的 Agent 工具用户级配置中幂等安装 zeta-phone-use。
// 单个工具失败或未安装 CLI 时记录分工具状态，不阻断其余工具。
func (s *Store) InstallPhoneMcp(ctx context.Context, harnesses []string) (PhoneMcpStatus, error) {
	installedMap, actions, errs, err := s.installHostMcpTargets(ctx, PhoneMcpServerName, harnesses, codexPhoneMcpMinToolTimeoutSec)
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
	st.UpToDate = phoneMcpEntryUpToDate(h, sub.spec.mcp.hostEnvVars, entry.config, wantCmd)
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

func (s *Store) findUserPhoneMcp() (mcpEntry, bool, error) {
	return s.findUserMcp(PhoneMcpServerName)
}

func countCachedPhoneTools(cachePath string) int {
	c, err := readPhoneToolCache(cachePath)
	if err != nil {
		return 0
	}
	return len(c.Tools)
}
