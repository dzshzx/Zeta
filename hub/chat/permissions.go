package chat

import (
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// PermissionMode 是一种权限模式：Label 在显示时按当前语言取字。
type PermissionMode struct {
	Value string
	Label func() string
}

// NormalizePermissionMode 规范化权限模式名称，把 CLI 别名 manual 映射为 default。
func NormalizePermissionMode(mode string) string {
	if mode == "manual" {
		return "default"
	}
	return mode
}

func dontAskModeLabel() string {
	if strings.HasPrefix(strings.ToLower(i18n.Locale()), "en") {
		return "Don't ask"
	}
	return "不再询问"
}

// PermissionModes 是输入栏与设备设置页共用的权限模式选项和叫法，按菜单先后；各工具有哪几个见 PermissionModesFor。
var PermissionModes = []PermissionMode{
	{"default", locales.ClaudecfgModeDefault},
	{"acceptEdits", locales.ClaudecfgModeAcceptEdits},
	{"plan", locales.ClaudecfgModePlan},
	{"auto", locales.ClaudecfgModeAuto},
	{"dontAsk", dontAskModeLabel},
	{"bypassPermissions", locales.ComposerModeBypass},
}

// PermissionModesFor 是工具 harness 的模式选项：工具描述里列的（PermissionModes），这里有叫法的那些，按这里的先后。
// Antigravity 没有完全放行：全部放行不是模式，是单独的开关（State.AllowAll）。
func PermissionModesFor(harness string) []PermissionMode {
	return modesByHarness()[harnessdef.For(harness).Name()]
}

// modesByHarness 是各工具的模式选项，只算一次（输入栏每次画都要取）。结果只读。
var modesByHarness = sync.OnceValue(func() map[string][]PermissionMode {
	out := map[string][]PermissionMode{}
	for _, h := range harnessdef.All {
		modes := h.Info().PermissionModes
		out[h.Name()] = slices.DeleteFunc(slices.Clone(PermissionModes), func(m PermissionMode) bool { return !slices.Contains(modes, m.Value) })
	}
	return out
})
