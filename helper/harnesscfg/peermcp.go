package harnesscfg

import (
	"context"

	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// PeerMcpServerName 是独立跨对话互通 MCP 服务器的固定名称。
const PeerMcpServerName = "zeta-peers"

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

// PeerMcpStatus 是主机级 zeta-peers 软链接入口与各工具（Antigravity / Codex）配置的汇总状态。
type PeerMcpStatus struct {
	Command     string                 `json:"command"`
	BinaryReady bool                   `json:"binaryReady"`
	Harnesses   []PeerMcpHarnessStatus `json:"harnesses"`
}

// PeerMcpCommand 返回该主机上 zeta-peers 的绝对路径（不含字面量 ~）。
func (s *Store) PeerMcpCommand() string {
	return s.mcpToolCommand(PeerMcpServerName)
}

// EnsurePeerMcpSymlink 防御性原子确保 ~/.cache/<ZETA_NAME>/bin/zeta-peers 指向当前 zeta-helper 可执行文件。
func (s *Store) EnsurePeerMcpSymlink() (string, error) {
	return s.ensureMcpSymlink(PeerMcpServerName)
}

// PeerMcpStatus 查询本主机上 zeta-peers 入口与各工具（Antigravity / Codex）的配置状态。
func (s *Store) PeerMcpStatus(ctx context.Context) (PeerMcpStatus, error) {
	return s.peerMcpStatusWithInstalled(s.detectInstalledCLIs(ctx)), nil
}

// InstallPeerMcp 在指定（或全部已安装）的工具用户级配置中幂等安装 zeta-peers。
func (s *Store) InstallPeerMcp(ctx context.Context, harnesses []string) (PeerMcpStatus, error) {
	installedMap, actions, errs, err := s.installHostMcpTargets(ctx, PeerMcpServerName, harnesses, 0)
	if err != nil {
		return PeerMcpStatus{}, err
	}
	return s.peerStatusWithActions(installedMap, actions, errs), nil
}

// UninstallPeerMcp 从指定（或全部已配置）的工具用户级配置中幂等移除 zeta-peers。
func (s *Store) UninstallPeerMcp(ctx context.Context, harnesses []string) (PeerMcpStatus, error) {
	installedMap, actions, errs := s.uninstallHostMcpTargets(ctx, PeerMcpServerName, harnesses)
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

func (s *Store) inspectPeerMcpHarness(h harnessdef.Harness, cliInstalled bool, wantCmd string) PeerMcpHarnessStatus {
	sub, _ := s.ForHarness(h.Name())
	st := PeerMcpHarnessStatus{
		Harness:      h.Name(),
		CLIInstalled: cliInstalled,
	}
	entry, found, err := sub.findUserMcp(PeerMcpServerName)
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
	st.UpToDate = hostMcpEntryUpToDate(sub.spec.mcp.hostEnvVars, entry.config, wantCmd)
	return st
}
