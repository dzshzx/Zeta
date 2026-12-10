package acctrpc

import (
	"cmp"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch"
	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// NormalizeTool 将工具名归一为 claude / codex / agy（默认 claude）。
func NormalizeTool(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case sessionproto.HarnessCodex:
		return acctlog.ToolCodex
	case sessionproto.HarnessAgy:
		return acctlog.ToolAgy
	default:
		return acctlog.ToolClaude
	}
}

// CurrentAccount 返回家目录 home 下 tool 默认槽位当前生效的账号或中转名称、稳定账号 ID 与是否为中转。
// 供切号、归档与客户端 RPC 路径使用：Claude 固定读取默认配置目录（不看 CLAUDE_CONFIG_DIR）。
func CurrentAccount(home, tool string) (name, accountID string, isTarget bool) {
	switch NormalizeTool(tool) {
	case acctlog.ToolCodex:
		return codex.CurrentAccount(home)
	case acctlog.ToolAgy:
		return agy.CurrentAccount(home)
	default:
		name = account.Current(home)
		isTarget = account.IsTarget(home, name)
		if !isTarget {
			accountID = claudeswitch.CurrentAccountID(home)
			name = claudeswitch.ResolveAccountName(home, name, accountID)
		}
		return name, accountID, isTarget
	}
}

// CurrentSessionAccount 返回当前会话进程（结合 CLAUDE_CONFIG_DIR）所属的账号或中转名称、稳定账号 ID 与是否为中转。
// 供 SessionStart hook 登记会话归属使用；独立 CLAUDE_CONFIG_DIR 会从该目录读取对应账号 ID，不混用主号。
func CurrentSessionAccount(home, tool string) (name, accountID string, isTarget bool) {
	switch NormalizeTool(tool) {
	case acctlog.ToolCodex:
		return codex.CurrentAccount(home)
	case acctlog.ToolAgy:
		return agy.CurrentAccount(home)
	default:
		name = account.NameAt(home)
		isTarget = account.IsTarget(home, name)
		if !isTarget {
			accountID = claudeswitch.CurrentAccountIDForEnv(home)
			name = claudeswitch.ResolveAccountNameForEnv(home, name, accountID)
		}
		return name, accountID, isTarget
	}
}

// RecordSwitch 在切号、归档或完成登录后向统一账号切换日志追加一条记录。
// 目标账号为空（如退出登录）时跳过写入。
func RecordSwitch(home, tool, targetName, before, action string, now time.Time) error {
	if home == "" {
		return nil
	}
	tool = NormalizeTool(tool)
	name, accountID, isTarget := CurrentAccount(home, tool)
	name = cmp.Or(name, strings.TrimSpace(targetName))
	if name == "" {
		return nil
	}
	return acctlog.AppendSwitch(acctlog.DataDir(home), acctlog.SwitchEntry{
		Tool:      tool,
		Account:   name,
		AccountID: accountID,
		Target:    isTarget,
		Before:    strings.TrimSpace(before),
		Action:    strings.TrimSpace(action),
	}, now)
}
