package chat

import (
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/i18n"
)

// PermissionMode 是一种权限模式：Label 在显示时按当前语言取字，Risk 标识图标与风险着色档位。
type PermissionMode struct {
	Value string
	Label func() string
	Risk  string
}

// NormalizePermissionMode 规范化权限模式名称，把 CLI 别名 manual 映射为 default。
func NormalizePermissionMode(mode string) string {
	if mode == "manual" {
		return "default"
	}
	return mode
}

// PermissionModesForInfo 从工具描述 info 生成有序模式选项：
// 优先使用结构化 PermissionModeOptions，缺失（旧版本核心）时回退到 PermissionModes 字符串列表。
func PermissionModesForInfo(info sessionproto.HarnessInfo) []PermissionMode {
	if len(info.PermissionModeOptions) > 0 {
		out := make([]PermissionMode, 0, len(info.PermissionModeOptions))
		for _, opt := range info.PermissionModeOptions {
			o := opt
			out = append(out, PermissionMode{
				Value: o.Value,
				Label: func() string { return o.In(i18n.Locale()).Label },
				Risk:  o.Risk,
			})
		}
		return out
	}
	out := make([]PermissionMode, 0, len(info.PermissionModes))
	for _, val := range info.PermissionModes {
		v := val
		out = append(out, PermissionMode{
			Value: v,
			Label: func() string { return v },
		})
	}
	return out
}

// PermissionModesFor 是工具 harness 的模式选项（取编进中枢的工具描述）。
// Antigravity 没有完全放行：全部放行不是模式，是单独的开关（State.AllowAll）。
func PermissionModesFor(harness string) []PermissionMode {
	return PermissionModesForInfo(harnessdef.For(harness).Info())
}
