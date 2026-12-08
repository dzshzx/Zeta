package chatpage

import (
	"context"
	"strings"
	"time"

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
	agents  []string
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
		p.prepareModal()
		init := launchState{dirsRaw: strings.Join(p.state.ExtraDirs, "\n"), sandbox: p.state.Sandbox}
		if p.state.Agent != nil {
			init.agent = *p.state.Agent
		}
		target := p.dialog.openLaunch(init)
		a.loadLaunchAgents(p, target)
	})
}

// loadLaunchAgents 拉取设备已有 Subagent 名称列表供 --agent 候选点选；不支持或拉取失败时静默留空，不影响手填。
func (a *Page) loadLaunchAgents(p *chatPane, target *launchState) {
	h := a.harness(p)
	if h.Files.Agents == "" || p.src == nil {
		return
	}
	r := a.hub.Remote(p.src.Backend)
	if r == nil {
		return
	}
	core := r.CoreFor(h.Name)
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := core.Agents(ctx)
		if err != nil {
			return func() {}
		}
		seen := make(map[string]bool, len(list))
		names := make([]string, 0, len(list))
		for _, item := range list {
			name := strings.TrimSpace(item.Name)
			if name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		return func() {
			if a.pane == p && p.dialog.launchState() == target {
				target.agents = names
			}
		}
	})
}

func (a *Page) launchDialog(c *ui.Context, p *chatPane) {
	if !p.canSwitchHarness() {
		p.dialog.close()
		return
	}
	s := p.dialog.launchState()
	if s == nil {
		return
	}
	h := a.harness(p)
	title := locales.ComposerLaunchTitle(h.Names.Title)
	widget.Dialog(c, &s.open, func() {
		save := false
		widget.DialogTitle(c, title, "")
		ui.Scroll(c.Key("launch-body")).FillWidth().MaxHeight(420).Shrink(1).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				if h.Caps.Sandbox {
					widget.Choice(c.Key("launch-sandbox"), locales.ClaudecfgSandbox(), "", widget.MarkSwitch, s.sandbox).
						OnClick(func() { s.sandbox = !s.sandbox })
				}
				ui.Column(c).FillWidth().Padding(4, widget.DialogPadding, 8, widget.DialogPadding).Gap(12).Children(func() {
					widget.FormField(c, "--agent", "", "", func() {
						if widget.Input(c.Key("launch-agent"), &s.agent).Placeholder(locales.ComposerLaunchAgentPlaceholder()).Label(locales.ComposerLaunchAgentPlaceholder()).FillWidth().AutoFocus().Submitted() {
							save = true
						}
						agentCandidates(c, s.agents, &s.agent)
					})
					widget.FormField(c, "--add-dir", "", "", func() {
						widget.TextArea(c.Key("launch-dirs"), &s.dirsRaw, 3, 6).FillWidth()
					})
				})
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
	if !s.open {
		p.dialog.close()
	}
}

// applyLaunch 把弹框里的值交给核心：子代理、附加目录，工具有启动沙箱时再加终端沙箱。没成时原因显示在输入栏上方（act）。
func (a *Page) applyLaunch(p *chatPane) {
	s := p.dialog.launchState()
	if s == nil {
		return
	}
	hasSandbox := a.harness(p).Caps.Sandbox
	agent := strings.TrimSpace(s.agent)
	sandbox := s.sandbox
	var dirs []string
	for line := range strings.SplitSeq(s.dirsRaw, "\n") {
		if d := strings.TrimSpace(line); d != "" {
			dirs = append(dirs, d)
		}
	}
	p.dialog.close()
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

// agentCandidates 在 --agent 输入框下方画出已有 Subagent 候选按钮，点选填入输入框，再点已选中的清空。
func agentCandidates(c *ui.Context, agents []string, target *string) {
	if len(agents) == 0 {
		return
	}
	cur := strings.TrimSpace(*target)
	ui.Row(c.Key("launch-agent-candidates")).FillWidth().Wrap().Gap(6).Children(func() {
		for _, name := range agents {
			active := cur == name
			btn := widget.SmallButton(c.Key("agent:"+name), name)
			if active {
				btn = widget.SmallPrimaryButton(c.Key("agent:"+name), name)
			}
			btn.OnClick(func() {
				if active {
					*target = ""
				} else {
					*target = name
				}
			})
		}
	})
}
