package chatpage

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 新对话的启动项（Claude Code 和 Antigravity 都有）：输入栏的「启动项」胶囊点开弹框，填子代理（--agent）和附加目录（--add-dir）；
// 终端沙箱（--sandbox）只有 Antigravity 有，Claude 对话不显示也不发 conv.set_sandbox（核心会答 errSandboxAgyOnly）。
// 只在还能换工具的新对话里显示：对话开始后核心答 errLaunchLocked。

// launchState 是启动项弹框里正在改的值，打开时从对话状态取。
type launchState struct {
	open    bool
	agent   string
	dirsRaw string
	sandbox bool
}

// launchSet：对话已经设了启动项（胶囊上标 ●）；工具没有启动沙箱时只看子代理和附加目录。
func (a *Page) launchSet(p *chatPane) bool {
	h := a.harness(p)
	return (h.Caps.Sandbox && p.state.Sandbox) || (p.state.Agent != nil && *p.state.Agent != "") || len(p.state.ExtraDirs) > 0
}

func (a *Page) launchButton(c *ui.Context, p *chatPane) {
	if !p.canSwitchHarness() {
		return
	}
	label := locales.ComposerLaunch()
	if a.launchSet(p) {
		label += " ●"
	}
	b := ui.ButtonBase(c.Key("launch")).Cursor(ui.CursorPointer).Label(locales.ComposerLaunch())
	widget.ToolPill(c, b, nil, label, ui.Color{})
	b.OnClick(func() {
		s := &p.launch
		*s = launchState{open: true, dirsRaw: strings.Join(p.state.ExtraDirs, "\n"), sandbox: p.state.Sandbox}
		if p.state.Agent != nil {
			s.agent = *p.state.Agent
		}
	})
	a.launchDialog(c, p)
}

func (a *Page) launchDialog(c *ui.Context, p *chatPane) {
	s := &p.launch
	if !s.open {
		return
	}
	h := a.harness(p)
	title := locales.ComposerLaunchTitle(h.Names.Title)
	widget.Dialog(c, &s.open, func() {
		save := false
		widget.DialogTitle(c, title, "")
		if h.Caps.Sandbox {
			widget.Choice(c.Key("launch-sandbox"), locales.ClaudecfgSandbox(), "", widget.MarkSwitch, s.sandbox).
				OnClick(func() { s.sandbox = !s.sandbox })
		}
		ui.Column(c).FillWidth().Padding(4, widget.DialogPadding, 8, widget.DialogPadding).Gap(12).Children(func() {
			widget.FormField(c, "--agent", "", "", func() {
				if widget.Input(c.Key("launch-agent"), &s.agent).Placeholder(locales.ComposerLaunchAgentPlaceholder()).Label(locales.ComposerLaunchAgentPlaceholder()).FillWidth().AutoFocus().Submitted() {
					save = true
				}
			})
			widget.FormField(c, "--add-dir", "", "", func() {
				widget.TextArea(c.Key("launch-dirs"), &s.dirsRaw, 3, 6).FillWidth()
			})
		})
		widget.ButtonBar(c, func() {
			widget.DialogButton(c, locales.CommonCancel(), widget.Plain).OnClick(func() { s.open = false })
			widget.DialogButton(c, locales.CommonSave(), widget.Recommend).OnClick(func() { a.applyLaunch(p) })
		})
		if save {
			a.applyLaunch(p)
		}
	})
}

// applyLaunch 把弹框里的值交给核心：子代理、附加目录，工具有启动沙箱时再加终端沙箱。没成时原因显示在输入栏上方（act）。
func (a *Page) applyLaunch(p *chatPane) {
	hasSandbox := a.harness(p).Caps.Sandbox
	s := &p.launch
	agent := strings.TrimSpace(s.agent)
	sandbox := s.sandbox
	var dirs []string
	for line := range strings.SplitSeq(s.dirsRaw, "\n") {
		if d := strings.TrimSpace(line); d != "" {
			dirs = append(dirs, d)
		}
	}
	s.open = false
	a.act(func(ctx context.Context, conv *chat.Conversation) error {
		if err := conv.SetAgent(ctx, agent); err != nil {
			return err
		}
		if err := conv.SetExtraDirs(ctx, dirs); err != nil {
			return err
		}
		if !hasSandbox {
			return nil
		}
		return conv.SetSandbox(ctx, sandbox)
	})
}
