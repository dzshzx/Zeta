package acctrpc

import (
	"cmp"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ParseTool 严格校验工具名，仅接受 agy / codex；缺失或未知时报错（零回退）。
func ParseTool(name string) (string, error) {
	h, err := sessionproto.ParseHarness(name)
	if err != nil {
		return "", err
	}
	switch h {
	case sessionproto.HarnessCodex:
		return acctlog.ToolCodex, nil
	case sessionproto.HarnessAgy:
		return acctlog.ToolAgy, nil
	default:
		return "", sessionproto.ErrUnsupportedHarness
	}
}

// CurrentAccount 返回家目录 home 下 tool 默认槽位当前生效的账号或中转名称、稳定账号 ID 与是否为中转。
func CurrentAccount(home, tool string) (name, accountID string, isTarget bool) {
	parsed, err := ParseTool(tool)
	if err != nil {
		return "", "", false
	}
	switch parsed {
	case acctlog.ToolCodex:
		return codex.CurrentAccount(home)
	case acctlog.ToolAgy:
		return agy.CurrentAccount(home)
	default:
		return "", "", false
	}
}

func currentSwitchAttribution(home, tool string) (name, accountID string, isTarget bool) {
	parsed, err := ParseTool(tool)
	if err != nil {
		return "", "", false
	}
	if parsed == acctlog.ToolCodex {
		return codex.CurrentAttribution(home)
	}
	return CurrentAccount(home, parsed)
}

// CurrentSessionAccount 返回当前会话进程（结合环境变量覆盖）所属的账号或中转名称、稳定账号 ID 与是否为非订阅目标。
// 供 SessionStart hook 登记会话归属使用；Codex 的 OPENAI_BASE_URL/OPENAI_API_KEY 会优先按当前进程环境登记，不串用默认槽位。
func CurrentSessionAccount(home, tool string) (name, accountID string, isTarget bool) {
	parsed, err := ParseTool(tool)
	if err != nil {
		return "", "", false
	}
	switch parsed {
	case acctlog.ToolCodex:
		return codex.CurrentSessionAttribution(home)
	case acctlog.ToolAgy:
		return agy.CurrentAccount(home)
	default:
		return "", "", false
	}
}

// RecordSwitch 在切号、归档或完成登录后向统一账号切换日志追加一条记录。
// 目标账号为空（如退出登录）时跳过写入。
func RecordSwitch(home, tool, targetName, before, action string, now time.Time) error {
	if home == "" {
		return nil
	}
	parsed, err := ParseTool(tool)
	if err != nil {
		return err
	}
	name, accountID, isTarget := currentSwitchAttribution(home, parsed)
	name = cmp.Or(name, strings.TrimSpace(targetName))
	if name == "" {
		return nil
	}
	return acctlog.AppendSwitch(acctlog.DataDir(home), acctlog.SwitchEntry{
		Tool:      parsed,
		Account:   name,
		AccountID: accountID,
		Target:    isTarget,
		Before:    strings.TrimSpace(before),
		Action:    strings.TrimSpace(action),
	}, now)
}
