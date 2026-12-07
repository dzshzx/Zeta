package acctrpc

import (
	"cmp"
	"os"
	"path/filepath"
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

// CurrentAccount 返回家目录 home 下 tool 当前生效的账号或中转名称、稳定账号 ID 与是否为中转。
// Claude 在默认配置目录外另设 CLAUDE_CONFIG_DIR 时沿用其目录名语义。
func CurrentAccount(home, tool string) (name, accountID string, isTarget bool) {
	switch NormalizeTool(tool) {
	case acctlog.ToolCodex:
		return codex.CurrentAccount(home)
	case acctlog.ToolAgy:
		return agy.CurrentAccount(home)
	default:
		name = currentClaudeName(home)
		isTarget = account.IsTarget(home, name)
		if !isTarget {
			accountID = claudeswitch.CurrentAccountID(home)
		}
		return name, accountID, isTarget
	}
}

func currentClaudeName(home string) string {
	if raw := os.Getenv("CLAUDE_CONFIG_DIR"); raw != "" {
		resolved := account.ConfigDir(raw, home)
		if resolved != account.ConfigDir(filepath.Join(home, ".claude"), home) {
			return strings.TrimLeft(filepath.Base(resolved), ".")
		}
	}
	return account.Current(home)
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
