package chatpage

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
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

// launchSet：对话已经设了启动项（胶囊上标 ●）；Claude 对话只看子代理和附加目录。
func launchSet(p *chatPane) bool {
	agy := p.tool() == sessionproto.HarnessAgy
	return (agy && p.state.Sandbox) || (p.state.Agent != nil && *p.state.Agent != "") || len(p.state.ExtraDirs) > 0
}

func (a *Page) launchButton(c *ui.Context, p *chatPane) {
	if !p.canSwitchHarness() {
		return
	}
	label := locales.ComposerLaunch()
	if launchSet(p) {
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
	agy := p.tool() == sessionproto.HarnessAgy
	title := locales.ComposerClaudeLaunchTitle()
	if agy {
		title = locales.ComposerAgyLaunchTitle()
	}
	widget.Dialog(c, &s.open, func() {
		k := widget.Of(c)
		ui.Column(c).FillWidth().Padding(widget.DialogPadding, widget.DialogPadding, 8, widget.DialogPadding).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(widget.SizeHeadlineXS).FontWeight(600).TextColor(k.Text)
			if agy {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, locales.ClaudecfgAgySandbox()).FontSize(widget.SizeBodyM).TextColor(k.Text).Grow(1)
					widget.Switch(c.Key("launch-sandbox"), &s.sandbox).Label(locales.ClaudecfgAgySandbox())
				})
			}
			ui.Text(c, "--agent").FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
			widget.Input(c.Key("launch-agent"), &s.agent).Placeholder(locales.ComposerLaunchAgentPlaceholder()).Label(locales.ComposerLaunchAgentPlaceholder()).FillWidth()
			ui.Text(c, "--add-dir").FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
			ui.TextAreaBase(c.Key("launch-dirs"), &s.dirsRaw).Lines(3, 6).Padding(8, 12).FontSize(widget.SizeBodyM).FillWidth()
		})
		widget.ButtonBar(c, func() {
			widget.DialogButton(c, locales.CommonCancel(), widget.Plain).OnClick(func() { s.open = false })
			widget.DialogButton(c, locales.CommonSave(), widget.Recommend).OnClick(func() { a.applyLaunch(p, agy) })
		})
	})
}

// applyLaunch 把弹框里的值交给核心：子代理、附加目录，Antigravity 对话再加终端沙箱。没成时原因显示在输入栏上方（act）。
func (a *Page) applyLaunch(p *chatPane, agy bool) {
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
		if !agy {
			return nil
		}
		return conv.SetSandbox(ctx, sandbox)
	})
}
