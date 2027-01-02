package ui

import (
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 左栏的设备、搜索和导航入口留在原位，项目列表独立滚动。搜索和归档共用同一列表。
func (a *App) sidebar() {
	ui.Show(viewstate.Bind(a.inSettings), a.settingsNav, a.sessionSidebar)
}

const sidebarFullHeight = 430

func (a *App) sessionSidebar() {
	k := widget.Of()
	hasHosts := viewstate.Bind(func() bool { return a.hub.HostCount() > 0 })
	selecting := viewstate.Bind(a.ops.selecting)
	size := ui.Current().Size()
	// 窗口较矮时收起次要操作，给会话和搜索结果留出位置。
	full := viewstate.Bind(func() bool { return size.Get().Height >= sidebarFullHeight })
	filtering := viewstate.Bind(func() bool { return a.layout.panel == nil && (a.layout.searchOpen || a.query != "") })
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(k.Sidebar)).Children(func() {
		a.sidebarTop()
		ui.Show(hasHosts, func() {
			ui.Show(selecting, func() {
				ui.DynamicOn(viewstate.Changes(), func(uint64) { a.selectionHeader(a.visible()) })
			}, func() {
				ui.Show(viewstate.Bind(func() bool { return !filtering() || full() }), func() {
					ui.Column().Style(style.Padding(7, 7, 11, 7), style.NoShrink(true)).Children(func() {
						widget.SidebarAction(ui.ButtonBase(), widget.IconSidebarNew, locales.CommonNewChat()).Tooltip(locales.LayoutNewChat()).KeyShortcuts(ui.Cmd, ui.KeyN).OnClick(viewstate.Action(a.newChat))
						a.chat.TasksEntry()
						ui.Show(viewstate.Bind(func() bool { return (full() || a.ops.archived) && (a.layout.panel != nil || !a.hub.Searching()) }), a.archiveToggle)
						ui.Show(full, a.sidebarMore)
					})
				})
			})
			ui.Show(filtering, func() { ui.Column().Style(style.Padding(0, 10, 6, 10), style.NoShrink(true)).Children(a.searchField) })
		})
		a.sessionsList()
		ui.Show(selecting, func() {
			ui.DynamicOn(viewstate.Changes(), func(uint64) { a.selectionActions(a.visible()) })
		}, func() {
			ui.Row().Style(style.Height(44), style.Padding(0, 12, 0, 15), style.Gap(9), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				ui.Show(hasHosts, func() {
					brand(18)
					a.hostSwitcher()
					widget.IconButtonTip(widget.IconSettings, locales.CommonSettings(), 8).OnClick(viewstate.Action(func() { a.open(pageSettings) }))
				}, func() {
					widget.NavItem(widget.IconSettings, locales.CommonSettings(), "Ctrl+,", false).OnClick(viewstate.Action(func() { a.open(pageSettings) }))
				})
			})
		})
	})
}

func (a *App) sidebarMore() {
	widget.MenuButton(func(t ui.Element) {
		widget.SidebarAction(t, widget.IconSidebarMore, locales.SidebarMore())
	}, func(m *widget.Menu) {
		m.Add(widget.Entry{Icon: widget.IconServer, Label: locales.SidebarManageDevices()}).OnClick(viewstate.Action(func() { a.open(pageSettings) }))
		m.Add(widget.Entry{Icon: widget.IconPlus, Label: locales.SettingsAddDevice()}).OnClick(viewstate.Action(func() { a.open(pageDevices) }))
		m.Separator()
		m.Add(widget.Entry{Icon: widget.IconWrench, Label: locales.SettingsDiagnostics()}).OnClick(viewstate.Action(func() { a.open(pageDiag) }))
		m.Add(widget.Entry{Icon: widget.IconInfo, Label: locales.SettingsAbout()}).OnClick(viewstate.Action(func() { a.open(pageAbout) }))
	}).Style(style.Width(style.Fill))
}

func (a *App) sessionsList() {
	if a.sort.scroll == nil {
		a.sort.scroll = ui.NewScrollState()
		a.sort.rowHeights = make(map[string]float32)
	}
	wrap := ui.Box().Key("sessions-wrap").Style(style.Grow(1), style.MinHeight(0))
	wrap.Children(func() {
		a.sort.list = wrap
		size := wrap.Size()
		ui.Watch(size.Get, func(_, _ ui.Size) { a.sort.listRect = wrap.LayoutBounds() })
		rows := ui.NewMemoFunc(viewstate.Bind(a.sideRows), slices.Equal)
		// 列表按会话键保留可见行。字段更新时只更新那行的内容，菜单锚点和正在拖动的行始终是同一元素。
		keys := ui.NewMemoFunc(func() []string {
			list := rows.Get()
			out := make([]string, len(list))
			for i := range list {
				out[i] = list[i].key
			}
			return out
		}, slices.Equal)
		byKey := ui.NewMemoFunc(func() map[string]sideRow {
			list := rows.Get()
			items := make(map[string]sideRow, len(list))
			for _, item := range list {
				items[item.key] = item
			}
			return items
		}, nil)
		a.sideList = ui.List(keys, func(key string) string { return key }, func(key string, _ ui.ListRow) {
			item := ui.NewMemo(func() sideRow { return byKey.Get()[key] })
			if it := item.Peek(); it.session != (hostlink.Session{}) {
				a.sessionRow(key, item.Get)
			} else {
				ui.DynamicOn(item.Get, func(it sideRow) { a.sideHeading(it) })
			}
		})
		a.sideList.Keep(func() []int {
			if key := a.sort.key; key != "" {
				if i := slices.Index(keys.Peek(), key); i >= 0 {
					return []int{i}
				}
			}
			return nil
		}).KeepOffset(viewstate.Bind(func() bool { return a.sort.dragging() || a.sort.scroll.Y() == 0 })).
			Key("sessions").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 0, 12, 0)).
			TrackScroll(a.sort.scroll).OnShortcut(ui.Cmd, ui.KeyA, viewstate.Action(a.selectAll))
		type listView struct {
			searching bool
			query     string
			archived  bool
			allHosts  bool
			backend   string
			projects  bool
		}
		var lastView listView
		var hasLastView bool
		ui.Watch(viewstate.Bind(func() listView {
			h := a.hub
			searching := a.layout.panel == nil && h.Searching()
			query := ""
			if searching {
				query = strings.TrimSpace(h.Query())
			}
			return listView{
				searching: searching,
				query:     query,
				archived:  !searching && a.ops.archived && len(h.Archived(a.now(), a.currentSession())) > 0,
				allHosts:  h.AllHosts(),
				backend:   h.Backend(),
				projects:  h.Settings().GroupSessionsByProject(),
			}
		}), func(cur, _ listView) {
			if !hasLastView {
				lastView, hasLastView = cur, true
				return
			}
			if cur != lastView {
				lastView = cur
				if a.sideList != nil {
					a.sideList.ScrollTo(0, style.Start)
				}
			}
		})
		ui.Show(viewstate.Bind(a.sort.dragging), func() {
			ui.Shortcut(0, ui.KeyEscape, viewstate.Action(a.sort.dismiss))
			a.draggedSessionOverlay()
		})
		ui.OnCleanup(a.sort.cancel)
	})
}

func (a *App) sidebarTop() {
	k := widget.Of()
	ui.Row().Style(style.Height(widget.TitleBarHeight), style.Padding(0, 16, 0, 9), style.Align(style.Center), style.NoShrink(true), style.Gap(2)).DragWindow().Children(func() {
		widget.MenuButton(func(t ui.Element) {
			t.Label(locales.SidebarZetaMenu()).Style(style.Align(style.Center), style.Height(34), style.Padding(0, 6), style.Gap(6))
			widget.Surface{Shape: widget.ShapeControl}.PaintSidebarInteractive(t).Children(func() {
				ui.Text("Zeta").Style(style.FontWeight(style.Weight(widget.WeightStrong)), style.FontSize(widget.SizeHeadlineM), style.TextColor(k.Secondary), style.SingleLine(true))
				ui.Icon(widget.IconChevronDown).Style(style.Width(12), style.Height(12), style.TextColor(k.Tertiary))
			})
		}, func(m *widget.Menu) {
			if a.hub.HostCount() > 0 {
				a.hostMenu(m)
				if ui.Current().Size().Get().Height < sidebarFullHeight && !a.ops.archived && !a.hub.Searching() {
					m.Separator()
					n := len(a.hub.Archived(a.now(), a.currentSession()))
					m.Add(widget.Entry{Label: locales.SessionArchive(), Icon: widget.IconArchive, Disabled: n == 0}).OnClick(viewstate.Action(a.showArchives))
				}
			} else {
				m.Item(locales.SettingsAddDevice()).OnClick(viewstate.Action(func() { a.open(pageDevices) }))
			}
		})
		ui.Spacer()
		ui.Show(viewstate.Bind(func() bool { return a.hub.HostCount() > 0 && !a.ops.selecting() }), func() {
			a.sidebarFilterButton()
			widget.IconButton(widget.IconSearch, locales.ShortcutSearch()).Tooltip(locales.ShortcutSearch()+"  Ctrl+K").KeyShortcuts(ui.Cmd, ui.KeyK).KeepFocus().OnClick(viewstate.Action(a.focusSearch))
		})
	})
}

func (a *App) newChat() {
	if a.hub.HostCount() == 0 {
		return
	}
	a.clearSelection()
	a.ops.archived = false
	delete(a.layout.folded, hub.GroupChats)
	a.page = pageHome
	a.leaveNarrowSidebar()
	a.hub.NewChat()
}

func (a *App) hostSwitcher() {
	h := a.hub
	ui.DynamicOn(viewstate.Bind(func() string {
		if h.AllHosts() {
			return locales.SidebarAllHosts()
		}
		return h.Name(h.Backend())
	}), func(label string) {
		widget.MenuButton(func(t ui.Element) {
			t.Style(style.Height(widget.ControlMD), style.MinWidth(0), style.Width(style.Fill), style.Justify(style.Start), style.Align(style.Center)).Label(label).Tooltip(label)
			widget.Surface{Shape: widget.ShapeControl}.PaintSidebarInteractive(t).Children(func() {
				ui.Text(label).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1), style.FontSize(widget.SizeBodyM), style.TextColor(widget.Of().Tertiary))
			})
		}, a.hostMenu).Style(style.NoShrink(false), style.Width(0), style.Grow(1), style.MinWidth(0))
	})
}

func (a *App) hostMenu(m *widget.Menu) {
	h := a.hub
	all := h.AllHosts()
	m.Choice(locales.SidebarAllHosts(), all).OnClick(viewstate.Action(func() {
		a.clearSelection()
		h.ListAll()
	}))
	m.Separator()
	for _, x := range h.Hosts() {
		name := x.Name()
		if off := chatpage.OffLabel(x); off != "" {
			name += " · " + off
		}
		m.Choice(name, !all && x.ID == h.Backend()).OnClick(viewstate.Action(func() {
			a.clearSelection()
			h.ListOnly(x.ID)
		}))
	}
	m.Separator()
	m.Item(locales.SidebarManageDevices()).OnClick(viewstate.Action(func() { a.open(pageSettings) }))
}

// 置顶始终单列。项目模式在每个工作目录下列会话，平铺模式支持全局拖动重排和跨组置顶。
func (a *App) sessionGroups(add addRow) {
	h := a.hub
	if h.HostCount() == 0 {
		a.sort.syncView(false, false, "", false, nil)
		add(sideRow{key: "message", text: locales.SidebarNoDevices()})
		return
	}
	why := h.Problem()
	hasProblem := why != ""
	if hasProblem {
		add(sideRow{key: "problem", text: why})
	}
	groups := h.VisibleGroups(a.now(), a.currentSession())
	projects := h.Settings().GroupSessionsByProject()
	movable := !projects && a.canDrag()
	a.sort.syncView(movable, h.AllHosts(), h.Backend(), hasProblem, groups)
	if len(a.layout.folded) > 0 && (len(groups) > 0 || !hasProblem) {
		for kind := range a.layout.folded {
			if !slices.ContainsFunc(groups, func(g hub.SessionGroup) bool { return g.Kind == kind }) {
				delete(a.layout.folded, kind)
			}
		}
	}
	if len(groups) == 0 {
		if h.Problem() == "" {
			add(sideRow{key: "message", text: locales.SidebarNoChats()})
		}
		return
	}
	if a.sort.dragging() {
		clear(a.layout.folded)
	}
	if movable {
		groups = a.sort.displayGroups(groups)
	}
	for i, group := range groups {
		kind := group.Kind
		title := groupKindTitle(kind)
		if projects && kind == hub.GroupChats {
			title = locales.SidebarProjects()
		}
		isFirst := i == 0
		pinned := kind == hub.GroupPinned
		add(sideRow{key: groupHeaderKey(kind), text: title, group: kind, first: isFirst, movable: movable})
		if a.layout.folded[kind] {
			continue
		}
		if projects && !pinned {
			a.projectRows(group.Sessions, add)
			continue
		}
		for _, s := range group.Sessions {
			add(sideRow{key: hub.Key(s), session: s, movable: movable, pinnedGroup: pinned})
		}
	}
}

func groupKindTitle(kind hub.SessionGroupKind) string {
	switch kind {
	case hub.GroupPinned:
		return locales.SidebarGroupPinned()
	default:
		return locales.SidebarGroupChats()
	}
}

type sideRow struct {
	key, text                   string
	session                     hostlink.Session
	group                       hub.SessionGroupKind
	first, movable, pinnedGroup bool
	inProject                   bool
	project                     sidebarProjectKey
	status                      hub.Status
}

type addRow func(sideRow)

func (a *App) sideRows() []sideRow {
	var rows []sideRow
	add := func(it sideRow) { rows = append(rows, it) }
	switch {
	case a.layout.panel == nil && a.hub.Searching():
		a.sort.syncView(false, false, "", false, nil)
		a.searchResults(add)
	case a.ops.archived:
		a.sort.syncView(false, false, "", false, nil)
		a.archivedGroup(add)
	default:
		a.sessionGroups(add)
	}
	return rows
}

func (a *App) sideHeading(it sideRow) {
	if strings.HasPrefix(it.key, "project:") {
		a.projectHeading(it)
		return
	}
	switch it.key {
	case sortPinnedHeaderKey, sortChatsHeaderKey:
		a.groupTitle(it.group, it.text, it.first, it.movable)
	case "title":
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(sectionTopPadding(true), 20, 4, 20)).Children(func() {
			widget.SectionHeading(it.text)
			ui.Spacer()
			ui.Show(viewstate.Bind(func() bool { return a.layout.searchCursor != "" }), func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
					searchKeys()
					ui.Text("Enter").Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.Of().Tertiary), style.SingleLine(true))
				})
			})
		})
	case "message":
		paneMessage(it.text)
	case "problem":
		el := paneMessage(it.text).Size()
		ui.Watch(el.Get, func(sz, _ ui.Size) { a.sort.recordPrefixHeight(sz.Height) })
	case "footer":
		ui.Text(it.text).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.Of().Secondary), style.Width(style.Fill), style.Padding(12, 20))
	}
}

func paneMessage(text string) ui.Element {
	return ui.Text(text).Style(style.FontSize(widget.SizeBodyM), style.TextColor(widget.Of().Secondary), style.TextAlign(style.Center), style.Width(style.Fill), style.Padding(24, 24, 8, 24))
}

func sectionTopPadding(first bool) float32 {
	if first {
		return 6
	}
	return 6 + sortHeaderDeltaH
}

func (a *App) currentSession() hostlink.Session {
	c := a.hub.Conv(a.hub.ForegroundID())
	if c == nil {
		return hostlink.Session{}
	}
	if state, src := a.chat.State(); state != nil && src != nil && src.ConvID == c.ConvID {
		return hub.MergeCurrentSession(c, state)
	}
	return hub.MergeCurrentSession(c, nil)
}

// 项目下的会话与文件夹名称左对齐，设备与目录由项目行显示。平铺与搜索行保留工具图标和副标题。
// 行尾为固定 24×24 槽位：多选态画标准方框勾选标记，非多选态默认放状态记号（搜索结果中无状态时显示置顶图钉），
// 悬停、菜单展开或键盘聚焦时原地切换为操作键（等确认态不因悬停遮挡提示）。
// movable 时能拖动改位置或跨组置顶（sidebarsort.go）。
type sessionLook struct {
	session                                                                          hostlink.Session
	title, needle, snippet, place, draft, description, harnessTitle, age             string
	hasDraft, selecting, chosen, current, emphasized, pinned, subtitle, searchOption bool
	inProject                                                                        bool
	status                                                                           hub.Status
}

func (a *App) sessionLook(it sideRow) sessionLook {
	s := it.session
	needle := ""
	if a.layout.panel == nil {
		needle = strings.TrimSpace(a.hub.Query())
	}
	draft, hasDraft := a.chat.RowDraft(s)
	place := a.place(s, needle != "")
	desc := place
	if hasDraft {
		desc += "\n" + locales.SidebarDraftLine(draft)
	}
	if s.Ended {
		if desc != "" {
			desc += "\n"
		}
		desc += locales.SidebarEnded()
	}
	current := a.showing(s)
	searchOption := needle != "" && a.layout.searchActive && !a.ops.selecting()
	// 多选态解耦「当前正在查看的会话」与「已勾选的批量操作项」：仅当前会话保留 emphasized 加粗与选中底色，
	// 其余已勾选行改用柔和副底色与勾选框标记，避免主视口当前对话与批量勾选行撞色。
	emphasized := current
	if !a.ops.selecting() && searchOption {
		emphasized = it.key == a.layout.searchCursor
	}
	age := ""
	if !it.inProject && needle == "" && s.Updated > 0 {
		age = shortAge(time.UnixMilli(s.Updated), a.now())
	}
	return sessionLook{
		current: current, emphasized: emphasized, searchOption: searchOption, age: age,
		inProject: it.inProject, subtitle: hasDraft || !it.inProject && (needle != "" || s.External || a.hub.AllHosts()),
		session: s, title: chatpage.RowTitle(s), needle: needle, snippet: it.text, place: place, draft: draft, description: desc,
		harnessTitle: chatpage.Harness(a.hub, s.Backend, s.Harness).Names.Title, hasDraft: hasDraft,
		selecting: a.ops.selecting(), chosen: a.ops.selected[it.key], pinned: a.hub.Pinned(s), status: a.rowStatus(s, current),
	}
}

func (a *App) sessionRow(key string, item func() sideRow) {
	c := ui.Current()
	k := widget.Of()
	look := ui.NewMemo(viewstate.Bind(func() sessionLook { return a.sessionLook(item()) }))
	project := func() bool { return look.Get().inProject }
	row := ui.Row().Key(key).Style(style.Margin(sortRowMarginY, 10), style.MinHeight(sortDefaultRowH), style.Padding(4, 8), style.Gap(10), style.Align(style.Center),
		style.When(project, style.Margin(0.5, 7), style.MinHeight(30), style.Padding(3, 6, 3, 32), style.Gap(3))).
		Focusable().FocusRingOffset(-2).Role(ui.RoleButton).
		Label(func() string { return look.Get().title }).Description(func() string { return look.Get().description })
	hover := ui.NewSignal(false)
	row.OnHover(hover.Set)
	ui.Watch(func() bool { return look.Get().searchOption }, func(on, _ bool) {
		if on {
			row.Role(ui.RoleOption).AccessSelected(func() bool { return look.Get().emphasized })
		} else {
			row.Role(ui.RoleButton)
		}
	})
	a.sort.trackRow(row, item, a)
	row.Style(style.Cursor(viewstate.Bind(func() style.CursorShape {
		if a.sort.isDragging(key) {
			return style.CursorGrabbing
		}
		return style.CursorPointer
	})), style.Disabled(style.Cursor(style.CursorDefault)), style.Opacity(viewstate.Bind(func() float32 {
		if a.sort.isDragging(key) {
			return 0
		}
		return 1
	})))
	widget.Surface{Shape: widget.ShapeRow}.Paint(row)
	ui.Watch(viewstate.Bind(func() [2]style.Color {
		v := look.Get()
		if v.selecting {
			if v.current {
				return [2]style.Color{k.Selected, k.Divider}
			}
			if v.chosen {
				return [2]style.Color{k.Tint}
			}
		} else if v.emphasized {
			return [2]style.Color{k.Selected}
		}
		if hover.Get() && !a.sort.dragging() {
			return [2]style.Color{k.SidebarHover}
		}
		return [2]style.Color{}
	}), func(inks, _ [2]style.Color) {
		row.Material(widget.Surface{Shape: widget.ShapeRow, Fill: inks[0], Edge: inks[1]})
	})
	row.OnClick(viewstate.Action(func() {
		if a.sort.suppressClick == key || a.sort.dragging() {
			return
		}
		a.clickRow(item().session, c.Modifiers())
	}))
	menu := func(m *ui.Menu) { a.sessionMenu(m, item().session) }
	row.PopoverMenu(menu)
	a.rowCard(row, look.Get)
	row.Children(func() {
		ui.DynamicOn(look.Get, func(v sessionLook) { sessionRowText(v) })
		a.rowTrailingSlot(row, look.Get, hover, menu)
	})
}

func sessionRowText(v sessionLook) {
	k := widget.Of()
	titleWeight := 0
	if v.emphasized && !v.inProject {
		titleWeight = widget.WeightSelected
	}
	ink := k.Text
	if !v.inProject {
		harnessMark(v.session.Harness, v.harnessTitle, v.session.Ended)
	} else if !v.emphasized {
		ink = k.Secondary
	}
	ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		highlighted(v.title, v.needle, widget.SizeBodyM, titleWeight, ink).Style(style.SingleLine(true), style.Ellipsis("…"))
		if v.subtitle {
			sessionSubtitle(v.place, v.snippet, v.needle, v.draft, v.hasDraft)
		}
	})
}

func (v sessionLook) trailingWidth() float32 {
	if v.age != "" {
		return 54
	}
	return 24
}

func sessionMark(v sessionLook) {
	switch {
	case v.selecting:
		widget.MarkLook(widget.MarkCheck, v.chosen)
	case v.status.Activity != hub.Quiet:
		ui.Box().Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			if v.inProject && v.status.Activity == hub.Answering {
				widget.SpinnerColored(widget.StatusColor(widget.Of(), widget.StatusRunning)).Style(style.Width(12), style.Height(12)).Label(statusText(v.status))
				return
			}
			statusMark(v.status, widget.SpinnerSM)
		})
	case v.inProject && v.session.External:
		ui.Icon(widget.IconTerminal).Style(style.Width(14), style.Height(14), style.TextColor(widget.Of().Tertiary)).Label(locales.SidebarRunningElsewhere())
	case v.age != "":
		ui.Text(v.age).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.Of().Tertiary), style.SingleLine(true), style.Ellipsis("…"))
	case v.needle != "" && v.pinned:
		ui.Icon(widget.IconPin).Style(style.Width(14), style.Height(14), style.TextColor(widget.Of().Tertiary), style.NoShrink(true)).Label(locales.SidebarPinned())
	}
}

func (a *App) rowTrailingSlot(row ui.Element, look func() sessionLook, hover *ui.Signal[bool], menu func(*ui.Menu)) {
	// 时间、状态和操作按钮共用一块区域，悬停或打开菜单时不挤压标题。
	ui.Row().Style(style.Width(func() style.Length { return style.Px(look().trailingWidth()) }), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.End)).Children(func() {
		open := ui.NewSignal(false)
		more := ui.ButtonBase().Key("more").PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{Open: open})
		widget.FlatButtonOf(more, widget.IconMore, locales.SidebarRowActions(), widget.FlatSM.WithIcon(16))
		show := viewstate.Bind(func() bool {
			v := look()
			return !v.selecting && !a.sort.dragging() && (open.Get() || v.status.Activity != hub.Waiting && (hover.Get() || row.FocusVisible() || more.Focused()))
		})
		more.Hidden(func() bool { return !show() })
		ui.Show(func() bool { return !show() }, func() { ui.DynamicOn(look, sessionMark) })
	})
}

func sessionSubtitle(place, snippet, needle, draft string, hasDraft bool) {
	k := widget.Of()
	switch {
	case snippet != "":
		highlighted(snippet, needle, widget.SizeBodyXS, 0, k.Secondary).Style(style.MaxLines(2), style.Ellipsis("…"))
	case hasDraft:
		ui.RichText(func() {
			ui.Text(locales.SidebarDraft()+" ").Style(style.FontSize(widget.SizeBodyXS), style.FontWeight(style.Weight(widget.WeightLabel)), style.TextColor(k.Warning))
			ui.Text(draft).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary))
		}).Style(style.SingleLine(true), style.Ellipsis("…"))
	default:
		ui.Text(place).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
	}
}

const sessionHarnessIconSize float32 = 18

func harnessMark(harness, title string, ended bool) {
	k := widget.Of()
	ink := k.Text
	if ended {
		ink = k.EndedIcon
	}
	ui.Icon(chatpage.HarnessIcon(harness)).Style(style.Width(sessionHarnessIconSize), style.Height(sessionHarnessIconSize), style.TextColor(ink), style.NoShrink(true)).Label(title)
}

func (a *App) rowStatus(s hostlink.Session, current bool) hub.Status {
	var local hub.Local
	if state, _ := a.chat.State(); current && state != nil {
		local = hub.LocalFromState(*state)
	}
	return a.hub.RowStatus(s, current, local)
}

// rowCard 是会话行的悬停卡片（参考 ChatGPT 客户端）：标题和多久以前动过，下面一行一项——状态、目录、设备、
// 别处在运行或已结束、草稿的开头、搜索时的已归档。贴在行的右边，读屏读行的 Description（同样这些字）。
func (a *App) rowCard(row ui.Element, look func() sessionLook) {
	row.TooltipPlacement(ui.Placement{Side: ui.SideRight, Align: style.Center, Offset: 8})
	ui.TooltipBase(row, viewstate.Bind(func() string {
		if a.sort.dragging() {
			return ""
		}
		return look().description
	}), func(tip ui.Element) {
		if a.sort.dragging() {
			return
		}
		v := look()
		s, st, draft, hasDraft, searching := v.session, v.status, v.draft, v.hasDraft, v.needle != ""
		k := widget.Of()

		widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(tip), k)
		tip.Style(style.Width(300), style.Padding(10, 14))
		line := func(icon *ui.SVG, text string, ink style.Color) {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Icon(icon).Style(style.Width(15), style.Height(15), style.TextColor(k.Tertiary), style.NoShrink(true))
				ui.Text(text).Style(style.FontSize(widget.SizeBodyS), style.TextColor(ink), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			})
		}
		tip.Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					widget.RowLabel(chatpage.RowTitle(s), widget.SizeBodyM, k.Text).Style(style.FontWeight(style.Weight(widget.WeightSectionTitle)))
					if s.Updated > 0 {
						ui.Text(ago(time.UnixMilli(s.Updated), a.now())).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.NoShrink(true))
					}
				})
				if st.Activity != hub.Quiet {
					color := statusColor(k, st.Activity)
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						statusMark(st, widget.SpinnerXS)
						ui.Text(statusText(st)).Style(style.FontSize(widget.SizeBodyS), style.TextColor(color), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					})
				}
				line(widget.IconFolder, s.Place(), k.Secondary)
				if s.Cwd != "" && s.Cwd != s.Place() {
					ui.Text(s.Cwd).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.MaxWidth(style.Fill))
				}
				line(widget.IconServer, a.hub.Name(s.Backend), k.Secondary)
				line(chatpage.HarnessIcon(s.Harness), chatpage.Harness(a.hub, s.Backend, s.Harness).Names.CLI, k.Secondary)
				switch {
				case s.External:
					line(widget.IconTerminal, locales.SidebarRunningElsewhere(), k.Secondary)
				case s.Ended:
					line(widget.IconClock, locales.SidebarEnded(), k.Tertiary)
				}
				if hasDraft {
					line(widget.IconEdit, locales.SidebarDraftLine(draft), k.Secondary)
				}
				if searching && s.Archived {
					line(widget.IconArchive, locales.SidebarArchived(), k.Secondary)
				}
			})
		})
	})
}

func shortAge(t, now time.Time) string {
	switch d := now.Sub(t); {
	case d < time.Minute:
		return locales.SidebarAgoJustNow()
	case d < time.Hour:
		return locales.SidebarAgeMinutes(int(d / time.Minute))
	case d < 24*time.Hour:
		return locales.SidebarAgeHours(int(d / time.Hour))
	case d < 7*24*time.Hour:
		return locales.SidebarAgeDays(int(d / (24 * time.Hour)))
	case d < 5*7*24*time.Hour:
		return locales.SidebarAgeWeeks(int(d / (7 * 24 * time.Hour)))
	default:
		return locales.SidebarAgoDate(t)
	}
}

func ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return locales.SidebarAgoJustNow()
	case d < time.Hour:
		return locales.SidebarAgoMinutes(int(d / time.Minute))
	case d < 24*time.Hour:
		return locales.SidebarAgoHours(int(d / time.Hour))
	case d < 7*24*time.Hour:
		return locales.SidebarAgoDays(int(d / (24 * time.Hour)))
	case d < 5*7*24*time.Hour:
		return locales.SidebarAgoWeeks(int(d / (7 * 24 * time.Hour)))
	case t.Year() == now.Year():
		return locales.SidebarAgoDate(t)
	}
	return locales.SidebarAgoDateYear(t)
}

func (a *App) place(s hostlink.Session, searching bool) string {
	place := s.Place()
	if a.hub.AllHosts() {
		place = a.hub.Name(s.Backend) + " · " + place
	}
	if s.External {
		place = locales.SidebarPlaceRunningElsewhere(place)
	}
	if searching && s.Archived {
		place = locales.SidebarPlaceArchived(place)
	}
	return place
}

func (a *App) showing(s hostlink.Session) bool {
	return hub.IsSameSession(s, a.currentSession())
}
