package chat

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

// PermissionMode 是一种权限模式：Label 在显示时按当前语言取字。
type PermissionMode struct {
	Value string
	Label func() string
}

// PermissionModes 是 Claude Code 对话输入栏与设备设置页共用的有序权限模式选项。
var PermissionModes = []PermissionMode{
	{"default", locales.ClaudecfgModeDefault},
	{"acceptEdits", locales.ClaudecfgModeAcceptEdits},
	{"plan", locales.ClaudecfgModePlan},
	{"auto", locales.ClaudecfgModeAuto},
	{"bypassPermissions", locales.ComposerModeBypass},
}

// AgyPermissionModes 是 Antigravity 的四种模式（settings.json 的 agentMode）。全部放行不是模式，是单独的开关（State.AllowAll）。
var AgyPermissionModes = PermissionModes[:4:4]

// PermissionModesFor 是工具 harness 的模式选项。
func PermissionModesFor(harness string) []PermissionMode {
	if sessionproto.NormalizeHarness(harness) == sessionproto.HarnessAgy {
		return AgyPermissionModes
	}
	return PermissionModes
}
