package chatpage

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 工具描述（docs/core.md「工具描述」）：叫什么、能做什么、配置页用哪几张表，都照设备的核心下发的（hub.Hub 的 Harness、Harnesses），
// 桌面版不按工具名分支。描述里不认识的字段解码时就丢了；不认识的工具（比本版新的核心下发的）不列出来。

// Harnesses 是设备 id 上本版认得的工具的描述（源语言），默认工具在最前。主线程上调用。
func Harnesses(h *hub.Hub, id string) []sessionproto.HarnessInfo { return known(h.Harnesses(id)) }

// known 是 list 里本版认得的那些（中枢编进去的描述里有的工具名），先后不变。
func known(list []sessionproto.HarnessInfo) []sessionproto.HarnessInfo {
	var out []sessionproto.HarnessInfo
	for _, info := range list {
		if _, ok := sessionproto.FindHarness(hub.BuiltinHarnesses(), info.Name); ok && info.Name != "" {
			out = append(out, info)
		}
	}
	return out
}

// Harness 是设备 id 上工具 name 的描述（源语言）；name 为空或不认识时是默认工具的。主线程上调用。
func Harness(h *hub.Hub, id, name string) sessionproto.HarnessInfo {
	return h.Harness(id, sessionproto.NormalizeHarness(name))
}

// harnessIcons 是给工具配的图标；没列的用 Claude Code 的。
var harnessIcons = map[string]*ui.SVG{sessionproto.HarnessAgy: widget.IconHarnessAgy}

// HarnessIcon 是工具 name 的图标。
func HarnessIcon(name string) *ui.SVG {
	if icon, ok := harnessIcons[sessionproto.NormalizeHarness(name)]; ok {
		return icon
	}
	return widget.IconHarnessClaude
}
