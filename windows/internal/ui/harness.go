package ui

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func harnessDisplayName(h string) string {
	if sessionproto.NormalizeHarness(h) == sessionproto.HarnessAgy {
		return "Antigravity"
	}
	return "Claude Code"
}

func harnessCLIName(h string) string {
	if sessionproto.NormalizeHarness(h) == sessionproto.HarnessAgy {
		return "Antigravity CLI"
	}
	return "Claude Code"
}

func harnessIcon(h string) *ui.SVG {
	if sessionproto.NormalizeHarness(h) == sessionproto.HarnessAgy {
		return widget.IconHarnessAgy
	}
	return widget.IconHarnessClaude
}
