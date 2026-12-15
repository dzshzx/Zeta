package acctrpc

import (
	"cmp"
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch"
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
		return codex.CurrentAttribution(home)
	case acctlog.ToolAgy:
		return agy.CurrentAttribution(home)
	default:
		return claudeswitch.CurrentAccount(home)
	}
}

// CurrentSessionAccount 返回当前会话进程（结合环境变量覆盖）所属的账号或中转名称、稳定账号 ID 与是否为非订阅目标。
// 供 SessionStart hook 登记会话归属使用；独立 CLAUDE_CONFIG_DIR 或 Codex 的 OPENAI_BASE_URL/OPENAI_API_KEY 会优先按当前进程环境登记，不串用默认槽位。
func CurrentSessionAccount(home, tool string) (name, accountID string, isTarget bool) {
	switch NormalizeTool(tool) {
	case acctlog.ToolCodex:
		if !sessionproto.IsOfficialOpenAIBaseURL(os.Getenv("OPENAI_BASE_URL")) {
			return cmp.Or(codex.CurrentRelay(home), "env-relay"), "", true
		}
		name, accountID, isTarget := codex.CurrentAttribution(home)
		if name == "" && accountID == "" && !isTarget {
			if key := strings.TrimSpace(os.Getenv("OPENAI_API_KEY")); key != "" {
				return "apikey", "apikey:" + slotstore.AccountKey("env:openai", key), true
			}
		}
		return name, accountID, isTarget
	case acctlog.ToolAgy:
		return agy.CurrentAttribution(home)
	default:
		return claudeswitch.CurrentSessionAccount(home)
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
