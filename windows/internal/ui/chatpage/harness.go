package chatpage

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 工具描述：叫什么、能做什么、配置页用哪几张表，都照设备的核心下发的（hub.Hub 的 Harness、Harnesses；
// 中枢存的时候已去掉本版不认识的工具），桌面版不按工具名分支。

func parseHarnessOrDefault(name string) string {
	if parsed, err := sessionproto.ParseHarness(name); err == nil {
		return parsed
	}
	return sessionproto.DefaultNewHarness()
}

// Harness 是设备 id 上工具 name 的描述（源语言）；name 为空或不认识时按默认新建工具（Antigravity）查。
// 那台的核心没下发这种工具时能力和表都是空的，叫法用中枢编进去的那份，界面上不出现空名字。主线程上调用。
func Harness(h *hub.Hub, id, name string) sessionproto.HarnessInfo {
	name = parseHarnessOrDefault(name)
	info := h.Harness(id, name)
	if info.Names.Title == "" {
		if builtin, ok := sessionproto.FindHarness(hub.BuiltinHarnesses(), name); ok {
			info.Name, info.Names = builtin.Name, builtin.Names
		}
	}
	return info
}

// harnessIcons 是给工具配的图标；未列出或未知工具回退到默认新建工具（Antigravity）。
var harnessIcons = map[string]*ui.SVG{
	sessionproto.HarnessAgy:   widget.IconHarnessAgy,
	sessionproto.HarnessCodex: widget.IconHarnessCodex,
}

// HarnessIcon 是工具 name 的图标。
func HarnessIcon(name string) *ui.SVG {
	if icon, ok := harnessIcons[parseHarnessOrDefault(name)]; ok {
		return icon
	}
	return widget.IconHarnessAgy
}
