package chatpage

import (
	"time"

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

func (a *Page) workspaceFull(p *chatPane) bool {
	return p.ws.visible() && (p.ws.full || a.chatPageWidth() < workspaceMin+workspaceChatMin+1)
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
		widget.IconButton(widget.IconSidebar, label).Style(style.ScaleX(-1)).Key("workspace-toggle").Expanded(open).KeepFocus().Tooltip(label + "  Ctrl+Alt+B").OnClick(viewstate.Action(func() { a.workspaceToggle(p) })).ContextMenu(func(m *ui.Menu) {
			m.Item(locales.WsResetWidth()).OnClick(viewstate.Action(func() {
				p.ws.ratio = 0
				p.ws.width.Set(workspaceDefaultPercent)
				a.workspaceSave(p)
			}))
		})
	})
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
	a.workspaceShortcuts(p)
	a.workspaceAgentDialogs(p)
	ui.Show(viewstate.Bind(func() bool { return p.pages.stop.open }), func() { a.stopDialog(p) })
	// 缩窄窗口时暂时收起，手动打开窄窗则占满主区域。只有自动收起才自动恢复。
	narrow := viewstate.Bind(func() bool {
		bound := float32(720)
		if !a.shell.SidebarHidden() {
			bound = 960
		}
		return c.Size().Get().Width <= bound || a.chatPageWidth() < workspaceMin+workspaceChatMin+1
	})
	ui.Watch(narrow, func(now, old bool) {
		if now == old || !w.open || w.full {
			return
		}
		if now {
			w.autoHidden = true
			a.syncWorkspaceWatch(p)
		} else if w.autoHidden {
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
				if a.hub.Off(p.src.Backend) {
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
				ui.Split(w.summary, func() {
					ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(viewstate.Bind(func() style.Edges {
						left := float32(0)
						if show() && a.summaryInGutter(p) {
							left = w.summary.Get() + 1
						}
						return style.Pad(0, 0, 0, left)
					}))).Children(main)
				}, func() { ui.Show(show, func() { a.inspectorRail(p, false) }) }).Second().
					Limits(ui.SplitLimits{FirstMin: inspectorMainMinWidth, SecondMin: 240, SecondMax: 480}).Reset(inspectorRailWidth).
					Collapsed(func() bool { return !show() }).Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(resized)
			}, func() { ui.Show(viewstate.Bind(w.visible), panel) }).Second().
				Limits(ui.SplitLimits{FirstMin: workspaceChatMin, SecondMin: workspaceMin}).Reset(workspaceDefaultPercent).
				Collapsed(viewstate.Bind(func() bool { return !w.visible() })).
				Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(resized)
		})
		ui.Show(viewstate.Bind(func() bool { return w.popup && a.inspectorAvailable(p) }), func() {
			ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { w.popup = false }))
			ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0)).OnClick(viewstate.Action(func() { w.popup = false }))
			a.inspectorRail(p, true)
		})
	})
}

func (a *Page) crewDetailsVisible(p *chatPane) bool {
	return a.inspectorFits() || (p.ws.visible() && p.ws.active == wsTasks)
}
