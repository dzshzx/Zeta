package claudecfg

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/peerhub"
)

// PeerMcpServerName 是独立跨对话互通 MCP 服务器的固定名称。
const PeerMcpServerName = peerhub.ServerName

// PeerMcpHarnessStatus 是单个 Agent 工具上 zeta-peers 的配置与安装结果。
type PeerMcpHarnessStatus struct {
	Harness      string `json:"harness"`
	CLIInstalled bool   `json:"cliInstalled"`
	Configured   bool   `json:"configured"`
	Command      string `json:"command,omitempty"`
	UpToDate     bool   `json:"upToDate"`
	Action       string `json:"action,omitempty"`
	Error        string `json:"error,omitempty"`
}

// PeerMcpStatus 是主机级 zeta-peers 软链接入口与三家工具配置的汇总状态。
type PeerMcpStatus struct {
	Command     string                 `json:"command"`
	BinaryReady bool                   `json:"binaryReady"`
	Harnesses   []PeerMcpHarnessStatus `json:"harnesses"`
}

// PeerMcpCommand 返回该主机上 zeta-peers 的绝对路径（不含字面量 ~）。
func (s *Store) PeerMcpCommand() string {
	return filepath.Join(s.Home(), ".cache", s.zetaName(), "bin", PeerMcpServerName)
}

// EnsurePeerMcpSymlink 防御性原子确保 ~/.cache/<ZETA_NAME>/bin/zeta-peers 指向当前 zeta-helper 可执行文件。
func (s *Store) EnsurePeerMcpSymlink() (string, error) {
	linkPath := s.PeerMcpCommand()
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
	if filepath.Dir(exe) == binDir && filepath.Base(exe) != PeerMcpServerName {
		target = filepath.Base(exe)
	}
	tmpLink := filepath.Join(binDir, fmt.Sprintf(".%s.link.%d.%d", PeerMcpServerName, os.Getpid(), time.Now().UnixNano()))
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

// PeerMcpStatus 查询本主机上 zeta-peers 入口与三家工具的配置状态。
func (s *Store) PeerMcpStatus(ctx context.Context) (PeerMcpStatus, error) {
	return s.peerMcpStatusWithInstalled(s.detectInstalledCLIs(ctx)), nil
}

// InstallPeerMcp 在指定（或全部已安装）的工具用户级配置中幂等安装 zeta-peers。
func (s *Store) InstallPeerMcp(ctx context.Context, harnesses []string) (PeerMcpStatus, error) {
	cmdPath, err := s.EnsurePeerMcpSymlink()
	if err != nil {
		return PeerMcpStatus{}, fmt.Errorf("准备 %s 入口失败: %w", PeerMcpServerName, err)
	}
	targets, explicit := resolvePhoneMcpTargets(harnesses)
	installedMap := s.detectInstalledCLIs(ctx)
	actions := map[harnessdef.Harness]string{}
	errs := map[harnessdef.Harness]string{}

	for _, h := range targets {
		if !installedMap[h] && (!explicit || h == harnessdef.Claude) {
			actions[h] = "skipped"
			continue
		}
		if err := s.installPeerMcpForHarness(ctx, h, cmdPath); err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		actions[h] = "installed"
	}
	return s.peerStatusWithActions(installedMap, actions, errs), nil
}

// UninstallPeerMcp 从指定（或全部已配置）的工具用户级配置中幂等移除 zeta-peers。
func (s *Store) UninstallPeerMcp(ctx context.Context, harnesses []string) (PeerMcpStatus, error) {
	targets, _ := resolvePhoneMcpTargets(harnesses)
	installedMap := s.detectInstalledCLIs(ctx)
	actions := map[harnessdef.Harness]string{}
	errs := map[harnessdef.Harness]string{}

	for _, h := range targets {
		sub := s.ForHarness(h.Name())
		_, found, err := sub.findUserPeerMcp()
		if err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		if !found {
			actions[h] = "skipped"
			continue
		}
		if h == harnessdef.Claude && !installedMap[h] {
			actions[h] = "error"
			errs[h] = "未找到 claude 命令，无法移除用户级 MCP 配置"
			continue
		}
		if err := sub.RemoveMcp(ctx, "user", PeerMcpServerName, s.Home()); err != nil {
			actions[h] = "error"
			errs[h] = err.Error()
			continue
		}
		actions[h] = "uninstalled"
	}
	return s.peerStatusWithActions(installedMap, actions, errs), nil
}

func (s *Store) peerMcpStatusWithInstalled(installedMap map[harnessdef.Harness]bool) PeerMcpStatus {
	cmdPath := s.PeerMcpCommand()
	st := PeerMcpStatus{
		Command:     cmdPath,
		BinaryReady: isExecutableFile(cmdPath),
		Harnesses:   make([]PeerMcpHarnessStatus, 0, len(harnessdef.All)),
	}
	for _, h := range harnessdef.All {
		st.Harnesses = append(st.Harnesses, s.inspectPeerMcpHarness(h, installedMap[h], cmdPath))
	}
	return st
}

func (s *Store) peerStatusWithActions(
	installedMap map[harnessdef.Harness]bool,
	actions map[harnessdef.Harness]string,
	errs map[harnessdef.Harness]string,
) PeerMcpStatus {
	st := s.peerMcpStatusWithInstalled(installedMap)
	for i := range st.Harnesses {
		h := harnessdef.For(st.Harnesses[i].Harness)
		if act, ok := actions[h]; ok {
			st.Harnesses[i].Action = act
			st.Harnesses[i].Error = errs[h]
		}
	}
	return st
}

func (s *Store) inspectPeerMcpHarness(h harnessdef.Harness, cliInstalled bool, wantCmd string) PeerMcpHarnessStatus {
	sub := s.ForHarness(h.Name())
	st := PeerMcpHarnessStatus{
		Harness:      h.Name(),
		CLIInstalled: cliInstalled,
	}
	entry, found, err := sub.findUserPeerMcp()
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
	st.UpToDate = phoneMcpEntryUpToDate(sub.spec.mcp.phoneEnvVars, entry.config, wantCmd)
	return st
}

func (s *Store) findUserPeerMcp() (mcpEntry, bool, error) {
	entries, err := s.scanMcp(s.Home())
	if err != nil {
		return mcpEntry{}, false, err
	}
	for _, e := range entries {
		if e.scope == "user" && e.name == PeerMcpServerName {
			return e, true, nil
		}
	}
	return mcpEntry{}, false, nil
}

func (s *Store) installPeerMcpForHarness(ctx context.Context, h harnessdef.Harness, cmdPath string) error {
	sub := s.ForHarness(h.Name())
	cfg := newObject()
	cfg.set("type", "stdio")
	cfg.set("command", cmdPath)
	cfg.set("args", []any{})
	if len(sub.spec.mcp.phoneEnvVars) > 0 {
		cfg.set("env_vars", toAnySlice(sub.spec.mcp.phoneEnvVars))
	}
	return sub.spec.mcp.upsertUser(sub, ctx, PeerMcpServerName, cfg)
}
