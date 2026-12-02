package chat

import (
	"slices"

	"github.com/dzshzx/Zeta/helper/harnessdef"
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

// PermissionModesFor 是工具 harness 的模式选项：工具描述里列的（PermissionModes），这里有叫法的那些，按这里的先后。
// Antigravity 没有完全放行：全部放行不是模式，是单独的开关（State.AllowAll）。
func PermissionModesFor(harness string) []PermissionMode {
	modes := harnessdef.For(harness).Info().PermissionModes
	return slices.DeleteFunc(slices.Clone(PermissionModes), func(m PermissionMode) bool { return !slices.Contains(modes, m.Value) })
}
