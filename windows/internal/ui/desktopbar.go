package ui

import (
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 访问历史只在本窗口保留。前进后退按实际访问顺序走，不随侧栏的排序、折叠或筛选改变。
type desktopHistory struct {
	visits []desktopVisit
	index  int
}

type desktopVisit struct {
	page, device           string
	backend, session, conv string
	key, cwd, tool         string
}

func (a *App) desktopVisit() desktopVisit {
	v := desktopVisit{page: a.page}
	switch a.page {
	case pageDevice:
		v.device = a.device
	case pageHome:
		if st, c := a.chat.State(); c != nil {
			v.backend, v.session, v.conv = c.Backend, c.Session.ID, c.ConvID
			if v.session == "" && st != nil {
				v.session = st.Session
				if v.session == "" {
					v.key, v.cwd, v.tool = st.Key, st.Cwd, c.Harness()
				}
			}
		}
	}
	return v
}

func (v desktopVisit) matches(w desktopVisit) bool {
	return v.page == w.page && v.device == w.device && v.backend == w.backend && (v.conv == w.conv || v.session != "" && v.session == w.session)
}

func (a *App) syncDesktopHistory() {
	h := &a.navigation
	v := a.desktopVisit()
	if len(h.visits) > 0 {
		if h.visits[h.index].matches(v) {
			// 首条消息拿到正式会话号、会话换了连接时，更新原记录。
			h.visits[h.index] = v
			return
		}
		h.visits = h.visits[:h.index+1]
	}
	h.visits = append(h.visits, v)
	const limit = 100
	if len(h.visits) > limit {
		h.visits = h.visits[1:]
	}
	h.index = len(h.visits) - 1
}

func (a *App) desktopTarget(step int) int {
	h := &a.navigation
	for i := h.index + step; i >= 0 && i < len(h.visits); i += step {
		v := h.visits[i]
		switch v.page {
		case pageDevice:
			if _, ok := a.hub.Host(v.device); !ok {
				continue
			}
		case pageHome:
			// 没有会话的欢迎页不能用来强行关闭正在进行的对话。已删除的会话也不再打开。
			if v.conv == "" {
				if a.hub.ForegroundID() != "" {
					continue
				}
			} else if v.session == "" {
				if _, ok := a.hub.Host(v.backend); !ok {
					continue
				}
			} else if a.hub.Conv(v.conv) == nil {
				if _, ok := a.hub.Session(v.backend, v.session); !ok {
					continue
				}
			}
		}
		return i
	}
	return -1
}

func (a *App) desktopNested() bool {
	return a.inSettings() && a.escBack() != nil || !a.inSettings() && a.chat.SubpageOpen()
}

func (a *App) desktopCanGo(step int) bool {
	return step < 0 && a.desktopNested() || a.desktopTarget(step) >= 0
}

func (a *App) desktopGo(step int) {
	if a.layout.panel != nil {
		return
	}
	if step < 0 && a.desktopNested() {
		if a.inSettings() {
			a.escapeSettings()
		} else {
			a.chat.DesktopBack()
		}
		return
	}
	i := a.desktopTarget(step)
	if i < 0 {
		return
	}
	h := &a.navigation
	h.index = i
	v := h.visits[i]
	a.clearSelection()
	a.leaveNarrowSidebar()
	switch v.page {
	case pageHome:
		a.page = pageHome
		a.clearSearch()
		if v.conv != "" {
			if a.hub.Focus(v.conv) {
				if cur := a.currentSession(); cur.ID != "" {
					a.revealSession(cur)
				}
			} else if v.session == "" {
				// 新对话尚未分配会话号。接回原主机的对话，同时取回该主机的草稿。
				h.visits[i].conv = a.hub.ReopenChat(v.backend, v.key, v.cwd, v.tool)
			} else if s, ok := a.hub.Session(v.backend, v.session); ok {
				a.openSession(s)
			}
		}
	case pageTasks:
		a.chat.OpenAllTasks()
	default:
		if v.page == pageDevice {
			a.device = v.device
		}
		a.open(v.page)
	}
}

const (
	desktopBarStart      = 2
	desktopBarEnd        = 6
	desktopIconWidth     = 34
	desktopMenuWidth     = 51
	desktopControlHeight = 29
)

// 桌面菜单和原生窗口按钮共用一条拖动区域。缩窄时把四个菜单收入同一个入口。
func (a *App) desktopBar() {
	c := ui.Current()
	k := widget.Of()
	available := func() float32 { return c.Size().Get().Width - widget.EndInset(desktopBarEnd) - desktopBarStart }
	hidden := viewstate.Bind(func() bool { return !a.inSettings() && a.layout.sidebarHidden() })
	for _, step := range []int{-1, 1} {
		key := ui.KeyLeft
		if step > 0 {
			key = ui.KeyRight
		}
		ui.Shortcut(ui.Alt, key, viewstate.Action(func() { a.desktopGo(step) }))
	}
	ui.Row().Key("desktop-bar").DragWindow().Style(style.Width(style.Fill), style.Height(widget.DesktopBarHeight), style.NoShrink(true), style.Align(style.Center), style.Background(k.Sidebar), style.Padding(func() style.Edges { return style.Pad(0, widget.EndInset(desktopBarEnd), 0, desktopBarStart) })).Children(func() {
		ui.Show(func() bool { return available() >= 2*desktopIconWidth }, func() {
			ui.DynamicOn(hidden, func(collapsed bool) {
				label := locales.SidebarCollapse()
				if collapsed {
					label = locales.LayoutShowSidebar()
				}
				desktopIcon(widget.IconSidebar, label, 18, viewstate.Bind(func() bool { return !a.inSettings() }), a.toggleSidebar)
			})
		})
		ui.Show(func() bool { return available() >= 4*desktopIconWidth }, func() {
			back := ui.NewMemo(viewstate.Bind(func() bool { return a.desktopCanGo(-1) }))
			forward := ui.NewMemo(viewstate.Bind(func() bool { return a.desktopCanGo(1) }))
			desktopIcon(widget.IconChevronBack, locales.DesktopBack(), 16, back.Get, func() { a.desktopGo(-1) })
			desktopIcon(widget.IconForward, locales.DesktopForward(), 16, forward.Get, func() { a.desktopGo(1) })
		})
		newChat := viewstate.Bind(func() bool { return hidden() && a.hub.HostCount() > 0 && available() >= 5*desktopIconWidth })
		ui.Show(newChat, func() {
			desktopIcon(widget.IconNewChat, locales.LayoutNewChat(), 17, func() bool { return true }, a.newChat)
		})
		menus := []struct {
			label string
			key   ui.Key
			build func(*widget.Menu)
		}{
			{locales.DesktopFile(), ui.KeyF, a.desktopFileMenu},
			{locales.CommonEdit(), ui.KeyE, a.desktopEditMenu},
			{locales.DesktopView(), ui.KeyV, a.desktopViewMenu},
			{locales.DesktopHelp(), ui.KeyH, a.desktopHelpMenu},
		}
		ui.Show(func() bool {
			width := available()
			if newChat() {
				width -= desktopIconWidth
			}
			return width >= 3*desktopIconWidth+float32(len(menus))*desktopMenuWidth
		}, func() {
			for _, item := range menus {
				widget.MenuButtonShortcut(ui.Alt, item.key, func(t ui.Element) {
					widget.Surface{Shape: widget.ShapeCompact}.PaintSidebarInteractive(t).Label(item.label).KeepFocus().Style(style.Width(desktopMenuWidth), style.Height(desktopControlHeight), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(item.label).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary), style.SingleLine(true))
					})
				}, item.build)
			}
		}, func() {
			widget.MenuButton(func(t ui.Element) {
				widget.FlatButtonOf(t, widget.IconMore, locales.DesktopMenu(), widget.FlatSize{Box: 30, Icon: 17}).KeepFocus()
			}, func(m *widget.Menu) {
				if available() < 4*desktopIconWidth {
					desktopAction(m, locales.DesktopBack(), "Alt+←", a.desktopCanGo(-1), func() { a.desktopGo(-1) })
					desktopAction(m, locales.DesktopForward(), "Alt+→", a.desktopCanGo(1), func() { a.desktopGo(1) })
					m.Separator()
				}
				for _, item := range menus {
					m.Sub(item.label, "", item.build)
				}
			})
		})
	})
}

func desktopIcon(icon *ui.SVG, label string, size float32, enabled func() bool, run func()) {
	k := widget.Of()
	b := ui.ButtonBase().KeepFocus().Label(label).Tooltip(label).Disabled(func() bool { return !enabled() }).Style(style.Width(desktopIconWidth), style.Height(desktopControlHeight), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))
	widget.Surface{Shape: widget.ShapeCompact}.PaintSidebarInteractive(b)
	b.OnClick(viewstate.Action(run)).Children(func() {
		ui.Icon(icon).Style(style.Width(size), style.Height(size), style.TextColor(func() style.Color {
			if enabled() {
				return k.Secondary
			}
			return k.DisabledText
		}))
	})
}

func desktopAction(m *widget.Menu, label, keys string, enabled bool, run func()) {
	m.Add(widget.Entry{Label: label, Shortcut: keys, Disabled: !enabled}).OnClick(viewstate.Action(run))
}

func (a *App) desktopFileMenu(m *widget.Menu) {
	hasHost := a.hub.HostCount() > 0
	desktopAction(m, locales.CommonNewChat(), "Ctrl+N", hasHost, a.newChat)
	desktopAction(m, locales.ShortcutSearch(), "Ctrl+K", hasHost, a.focusSearch)
	s := a.currentSession()
	desktopAction(m, locales.SessionExport(), "", a.chatVisible() && s.ID != "", func() { a.export([]hostlink.Session{s}) })
	m.Separator()
	desktopAction(m, locales.SettingsAddDevice(), "", true, func() { a.open(pageDevices) })
	desktopAction(m, locales.CommonSettings(), "Ctrl+,", true, func() { a.open(pageSettings) })
}

func (a *App) desktopEditMenu(m *widget.Menu) {
	chat := a.chatVisible()
	if chat && a.chat.DesktopDraftMenu(m) {
		m.Separator()
	}
	desktopAction(m, locales.ChatFindInThread(), "Ctrl+F", chat, a.chat.OpenFind)
	desktopAction(m, locales.SavedPromptsTitle(), "", chat, a.chat.OpenPrompts)
	if s := a.currentSession(); chat && s.ID != "" {
		m.Separator()
		desktopAction(m, locales.SessionRename(), "Ctrl+Alt+R", true, func() { a.rename(s) })
		if _, c := a.chat.State(); c != nil {
			link := a.hub.ChatLink(c)
			desktopAction(m, locales.SessionCopyLink(), "Ctrl+Alt+L", link != "", func() { ui.Current().WriteClipboard(link); ui.Current().Toast(locales.CommonCopied()) })
		}
	}
}

func (a *App) desktopViewMenu(m *widget.Menu) {
	desktopAction(m, locales.ShortcutToggleSidebar(), "Ctrl+B", !a.inSettings(), a.toggleSidebar)
	if a.chatVisible() {
		a.chat.DesktopViewMenu(m)
	}
	desktopAction(m, locales.ActiveChatsTitle(), "", a.hub.HostCount() > 0, a.chat.OpenAllTasks)
	m.Separator()
	desktopAction(m, locales.ShortcutZoomIn(), "Ctrl++", a.zoom != zoomStep(a.zoom, 1), func() { a.setZoom(zoomStep(a.zoom, 1)) })
	desktopAction(m, locales.ShortcutZoomOut(), "Ctrl+-", a.zoom != zoomStep(a.zoom, -1), func() { a.setZoom(zoomStep(a.zoom, -1)) })
	desktopAction(m, locales.ShortcutZoomReset(), "Ctrl+0", a.zoom != 100, func() { a.setZoom(100) })
}

func (a *App) desktopHelpMenu(m *widget.Menu) {
	desktopAction(m, locales.SettingsDiagnostics(), "", true, func() { a.open(pageDiag) })
	desktopAction(m, locales.SettingsAbout(), "", true, func() { a.open(pageAbout) })
}
