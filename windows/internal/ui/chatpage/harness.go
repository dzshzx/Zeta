package chatpage

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// HarnessDisplayName 是工具 h 给人看的名字。
func HarnessDisplayName(h string) string {
	if sessionproto.NormalizeHarness(h) == sessionproto.HarnessAgy {
		return "Antigravity"
	}
	return "Claude Code"
}

// HarnessCLIName 是工具 h 命令行版的名字。
func HarnessCLIName(h string) string {
	if sessionproto.NormalizeHarness(h) == sessionproto.HarnessAgy {
		return "Antigravity CLI"
	}
	return "Claude Code"
}

// HarnessIcon 是工具 h 的图标。
func HarnessIcon(h string) *ui.SVG {
	if sessionproto.NormalizeHarness(h) == sessionproto.HarnessAgy {
		return widget.IconHarnessAgy
	}
	return widget.IconHarnessClaude
}
