package chatpage

import (
	"time"

	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	workspaceDefaultPercent float32 = 38
	workspaceMin            float32 = 320
	workspaceChatMin        float32 = 352
)

func (w *workspace) percentage() float32 {
	if w.ratio > 0 && w.ratio < 1 {
		return 100 * w.ratio
	}
	return workspaceDefaultPercent
}
func (w *workspace) summaryWidth() float32 {
	if w.summarySize > 0 {
		return w.summarySize
	}
	return inspectorRailWidth
}

func (w *workspace) visible() bool { return w.open && !w.autoHidden }

func (a *Page) canSplitWorkspace() bool { return a.chatPageWidth() >= workspaceMin+workspaceChatMin+1 }

func (a *Page) workspaceFull(p *chatPane) bool {
	return p.ws.visible() && (p.ws.full || !a.canSplitWorkspace())
}
func (a *Page) workspaceWidth(p *chatPane) float32 {
	width := a.chatPageWidth()
	if !p.ws.visible() {
		return 0
	}
	if a.workspaceFull(p) {
		return width
	}
	percent := p.ws.percentage()
	if p.ws.width != nil {
		percent = p.ws.width.Get()
	}
	room := width - 1
	return max(workspaceMin, min(room-workspaceChatMin, room*percent/100))
}

func (a *Page) workspaceToggleButton(p *chatPane) {
	chatBranch(p.ws.visible, func() {
		open := p.ws.visible()
		label := locales.WsShow()
		if open {
			label = locales.WsHide()
		}
		widget.ToggleIconButton(widget.IconSidebar, label, open).Style(style.ScaleX(-1)).Key("workspace-toggle").Expanded(open).KeepFocus().Tooltip(label + "  Ctrl+Alt+B").OnClick(viewstate.Action(func() { a.workspaceLaunch(p) })).ContextMenu(func(m *ui.Menu) {
			m.Item(locales.WsResetWidth()).OnClick(viewstate.Action(func() {
				p.ws.ratio = 0
				p.ws.width.Set(workspaceDefaultPercent)
				a.workspaceSave(p)
			}))
		})
	})
}

func (a *Page) workspaceNarrow() bool {
	bound := float32(720)
	if !a.shell.SidebarHidden() {
		bound = 960
	}
	return ui.Current().Size().Get().Width <= bound || !a.canSplitWorkspace()
}

func (a *Page) workspaceLayout(p *chatPane, main func()) {
	c := ui.Current()
	w := &p.ws
	if w.width == nil {
		w.width = ui.NewSignal(w.percentage())
	}
	if w.summary == nil {
		w.summary = ui.NewSignal(w.summaryWidth())
	}
	resized := func() {
		w.ratio = w.width.Get() / 100
		w.summarySize = w.summary.Get()
		if w.cancelSave != nil {
			w.cancelSave()
		}
		w.cancelSave = c.After(180*time.Millisecond, func() { w.cancelSave = nil; a.workspaceSave(p) })
	}
	a.watchWorkspaceRepo(p)
	a.workspaceShortcuts(p)
	a.workspaceAgentDialogs(p)
	ui.Show(viewstate.Bind(func() bool { return p.pages.stop.open }), func() { a.stopDialog(p) })
	// 缩窄窗口时暂时收起，手动打开窄窗则占满主区域。只有自动收起才自动恢复。
	narrow := viewstate.Bind(a.workspaceNarrow)
	ui.Watch(narrow, func(now, _ bool) {
		if !w.open || now == w.autoHidden {
			return
		}
		w.dismissSummary()
		if now {
			w.autoHidden = true
			w.tabsMenu = false
			p.focusInput()
			a.syncAgentWatch(p)
		} else {
			w.autoHidden = false
			a.workspaceLoad(p, w.current())
		}
		viewstate.Refresh()
	})
	panel := func() {
		ui.Column().Key("workspace").Style(style.Height(style.Fill), style.Width(style.Fill), style.MinWidth(0), style.Background(widget.Of().Window)).Children(func() {
			a.workspaceBar(p)
			type focus struct {
				tab     *workspaceTab
				agent   *subagentView
				offline bool
			}
			chatBranch(func() focus {
				t := w.current()
				return focus{t, t.top().agent, a.hub.Off(p.src.Backend)}
			}, func() {
				if a.hub.Off(p.src.Backend) && (w.current() == nil || (w.current().kind != wsFileActivity && w.current().kind != wsCompaction)) {
					widget.PageMessage(locales.WsOffline(), "", "", nil)
					return
				}
				a.workspaceBody(p, w.current())
			})
		})
	}
	ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		ui.Show(viewstate.Bind(func() bool { return a.workspaceFull(p) }), panel, func() {
			ui.SplitPercent(w.width, func() {
				// 摘要和工作区独立记宽度。两者都收起时主聊天保持挂载，输入和选区不丢。
				show := viewstate.Bind(func() bool { return a.showInspectorRail(p) })
				split := ui.Split(w.summary, func() {
					ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(viewstate.Bind(func() style.Edges {
						if !show() {
							return style.Pad(0)
						}
						left, right := a.summaryInsets(p)
						return style.Pad(0, right, 0, left)
					}))).Children(main)
				}, func() { ui.Show(show, func() { a.inlineSummary(p) }) }).Second().Gap(1).
					Reset(inspectorRailWidth)
				split.Collapsed(func() bool { return !show() }).Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(resized)
				// 用户拖宽摘要时不能越过摘要自身的显示门槛，否则拖柄会在鼠标下消失。
				ui.Watch(viewstate.Bind(func() ui.SplitLimits {
					limits := ui.SplitLimits{FirstMin: summaryMinRoom - 1, SecondMin: settings.MinSummaryWidth, SecondMax: settings.MaxSummaryWidth}
					if w.docked {
						limits.FirstMin = inspectorMainMinWidth
						limits.SecondMax = max(limits.SecondMin, min(limits.SecondMax, a.transcriptRoom(p)/2))
					}
					return limits
				}), func(limits, _ ui.SplitLimits) { split.Limits(limits) })
			}, func() { ui.Show(viewstate.Bind(w.visible), panel) }).Second().
				Limits(ui.SplitLimits{FirstMin: workspaceChatMin, SecondMin: workspaceMin}).Reset(workspaceDefaultPercent).
				Collapsed(viewstate.Bind(func() bool { return !w.visible() })).
				Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(resized)
		})
	})
}

func (a *Page) crewDetailsVisible(p *chatPane) bool {
	return a.showInspectorRail(p) || (p.ws.visible() && p.ws.active == wsTasks)
}
