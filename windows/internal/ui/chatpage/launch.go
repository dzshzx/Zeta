package chatpage

import (
	"context"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 新对话的启动项（Claude Code 和 Antigravity 都有）：顶栏右上角菜单的「启动项」点开弹框，填子代理（--agent）和附加目录（--add-dir）；
// 终端沙箱（--sandbox）只有 Antigravity 有，Claude 对话不显示也不发 conv.set_sandbox（核心会答 errSandboxAgyOnly）。
// 只在还能换工具的新对话里显示：对话开始后核心答 errLaunchLocked。

type launchState struct {
	open    bool
	agent   string
	dirsRaw string
	sandbox bool
	agents  []string
}

func (a *Page) launchSet(p *chatPane) bool {
	h := a.harness(p)
	return (h.Caps.Sandbox && p.state.Sandbox) || (p.state.Agent != nil && *p.state.Agent != "") || len(p.state.ExtraDirs) > 0
}

func (a *Page) openLaunch(p *chatPane) {
	if !p.canSwitchHarness() {
		return
	}
	p.prepareModal()
	init := launchState{dirsRaw: strings.Join(p.state.ExtraDirs, "\n"), sandbox: p.state.Sandbox}
	if p.state.Agent != nil {
		init.agent = *p.state.Agent
	}
	target := p.dialog.openLaunch(init)
	a.loadLaunchAgents(p, target)
}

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

func (p *chatPane) closeLockedLaunch() {
	if p.dialog.kind == paneDialogLaunch && !p.canSwitchHarness() {
		p.dialog.close()
	}
}

func (a *Page) launchDialog(p *chatPane) {
	s := p.dialog.launchState()
	if s == nil {
		return
	}
	h := a.harness(p)
	title := locales.ComposerLaunchTitle(h.Names.Title)
	widget.Dialog(&s.open, func() {
		widget.DialogTitle(title, "")
		ui.ScrollView().Key("launch-body").Style(style.Width(style.Fill), style.MaxHeight(420), style.Shrink(1)).Children(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				if h.Caps.Sandbox {
					chatBranch(func() bool { return s.sandbox }, func() {
						widget.Choice(locales.ClaudecfgSandbox(), "", widget.MarkSwitch, s.sandbox).Key("launch-sandbox").OnClick(viewstate.Action(func() { s.sandbox = !s.sandbox }))
					})
				}
				ui.Column().Style(style.Width(style.Fill), style.Padding(4, widget.DialogPadding, 8, widget.DialogPadding), style.Gap(12)).Children(func() {
					widget.FormField("--agent", "", "", func() {
						widget.Input(&s.agent).Placeholder(locales.ComposerLaunchAgentPlaceholder()).OnSubmit(viewstate.Action(func() { a.applyLaunch(p) })).
							Label(locales.ComposerLaunchAgentPlaceholder()).Style(style.Width(style.Fill)).AutoFocus()
						chatBranch(func() [2]string { return [2]string{strings.Join(s.agents, "\x00"), s.agent} }, func() { agentCandidates(s.agents, &s.agent) })
					})
					widget.FormField("--add-dir", "", "", func() {
						widget.TextArea(&s.dirsRaw, 3, 6).Key("launch-dirs").Style(style.Width(style.Fill))
					})
				})
			})
		})
		widget.ButtonBar(func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(p.dialog.close))
			widget.DialogButton(locales.CommonSave(), widget.Recommend).OnClick(viewstate.Action(func() { a.applyLaunch(p) }))
		})
	}, p.dialog.close)
}

func (a *Page) applyLaunch(p *chatPane) {
	p.closeLockedLaunch()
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

func agentCandidates(agents []string, target *string) {
	if len(agents) == 0 {
		return
	}
	cur := strings.TrimSpace(*target)
	ui.Row().Key("launch-agent-candidates").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
		for _, name := range agents {
			active := cur == name
			widget.FilterChip(name, active).Key("agent:" + name).OnClick(viewstate.Action(func() {
				if active {
					*target = ""
				} else {
					*target = name
				}
			}))
		}
	})
}
