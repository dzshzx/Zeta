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

// sidebar 是左边的侧栏（布局照 ChatGPT 的 Windows 客户端）：灰底铺到窗口顶边，顶上一行品牌和收起侧栏的按钮同时是
// 标题栏（空白处拖动窗口）；然后是「新对话」、搜索、后台任务，固定分「置顶 / 对话」两组的会话列表
// （支持常态左键拖拽改顺序与跨组置顶，见 sidebarsort.go；搜索时换成结果，看归档时换成归档的）；底下是设备、设置和归档的入口。宽度能拖（App.View 里的 ui.Split）。多选照资源管理器，操作在右键菜单里（sessionops.go）。
func (a *App) sidebar() {
	ui.Show(viewstate.Bind(a.inSettings), a.settingsNav, a.sessionSidebar)
}

func (a *App) sessionSidebar() {
	k := widget.Of()
	hasHosts := viewstate.Bind(func() bool { return a.hub.HostCount() > 0 })
	selecting := viewstate.Bind(a.ops.selecting)
	size := ui.Current().Size()
	// 大幅放大时，优先为搜索结果留出高度。
	full := viewstate.Bind(func() bool { return size.Get().Height >= 320 || !a.layout.searchOpen })
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(k.Sidebar)).Children(func() {
		a.sidebarTop()
		ui.Show(hasHosts, func() {
			ui.Show(selecting, func() {
				ui.DynamicOn(viewstate.Changes(), func(uint64) { a.selectionHeader(a.visible()) })
				ui.Show(viewstate.Bind(func() bool { return a.layout.panel == nil && (a.query != "" || a.layout.searchOpen) }), func() {
					ui.Column().Style(style.Padding(6, 10, 4, 10), style.NoShrink(true)).Children(a.searchField)
				})
			}, func() {
				ui.Column().Style(style.Padding(0, 10, 8, 10), style.Gap(2), style.NoShrink(true)).Children(func() {
					ui.Show(full, func() {
						widget.NavItem(widget.IconNewChat, locales.CommonNewChat(), "Ctrl+N", false).OnClick(viewstate.Action(a.newChat))
					})
					a.searchField()
					ui.Show(full, a.chat.TasksEntry)
				})
			})
		})
		a.sessionsList()
		ui.Show(selecting, func() {
			ui.DynamicOn(viewstate.Changes(), func(uint64) { a.selectionActions(a.visible()) })
		}, func() {
			ui.Show(full, func() {
				ui.Row().Style(style.Padding(8, 10), style.Gap(4), style.NoShrink(true), style.Align(style.Center), style.BorderColor(k.Divider), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Show(hasHosts, func() {
						ui.Icon(widget.IconServer).Style(style.Width(18), style.Height(18), style.TextColor(k.Secondary), style.Margin(0, 0, 0, 8), style.NoShrink(true))
						a.hostSwitcher()
						widget.IconButtonTip(widget.IconSettings, locales.CommonSettings(), 8).Style(style.NoShrink(true)).OnClick(viewstate.Action(func() { a.open(pageSettings) }))
						ui.Show(viewstate.Bind(func() bool { return a.layout.panel != nil || !a.hub.Searching() }), a.archiveToggle)
					}, func() {
						widget.NavItem(widget.IconSettings, locales.CommonSettings(), "Ctrl+,", false).OnClick(viewstate.Action(func() { a.open(pageSettings) }))
					})
				})
			})
		})
	})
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
		}).KeepOffset(viewstate.Bind(a.sort.dragging)).
			Key("sessions").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 0, 12, 0)).
			TrackScroll(a.sort.scroll).OnShortcut(ui.Cmd, ui.KeyA, viewstate.Action(a.selectAll))
		ui.Show(viewstate.Bind(a.sort.dragging), func() {
			ui.Shortcut(0, ui.KeyEscape, viewstate.Action(a.sort.dismiss))
			a.draggedSessionOverlay()
		})
		ui.OnCleanup(a.sort.cancel)
	})
}

func (a *App) sidebarTop() {
	k := widget.Of()
	ui.Row().Style(style.Height(widget.TitleBarHeight), style.Padding(viewstate.Bind(func() style.Edges {
		end := float32(10)
		if a.layout.narrow {
			end = widget.EndInset(end)
		}
		return style.Pad(0, end, 0, 20)
	})), style.Gap(8), style.Align(style.Center), style.NoShrink(true)).DragWindow().Children(func() {
		brand(22)
		ui.Text("Zeta").Style(style.NoShrink(true), style.FontSize(widget.SizeHeadlineXS), style.FontWeight(style.Weight(widget.WeightStrong)), style.TextColor(k.Text))
		ui.Spacer()
		widget.IconButton(widget.IconSidebar, locales.SidebarCollapse()).OnClick(viewstate.Action(a.toggleSidebar))
	})
}

func (a *App) newChat() {
	if a.hub.HostCount() == 0 {
		return
	}
	a.clearSelection()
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
			widget.Pill(t, nil, label)
			t.Style(style.MinWidth(0), style.Width(style.Fill), style.Justify(style.Start), style.Padding(0, 4)).Tooltip(label)
		}, func(m *widget.Menu) {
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
		}).Style(style.NoShrink(false), style.Width(0), style.Grow(1), style.MinWidth(0))
	})
}

// sessionGroups 是侧栏的会话：列不出来时说原因，没有时说一声；否则固定分「置顶」与「对话」两组（见 hub.Groups）。
// 正开着的会话一直在里面；常态下各行可拖动改位置或跨组置顶/取消置顶（sidebarsort.go）。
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
	movable := a.canDrag()
	a.sort.syncView(movable, h.AllHosts(), h.Backend(), hasProblem, groups)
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
		isFirst := i == 0
		pinned := kind == hub.GroupPinned
		add(sideRow{key: groupHeaderKey(kind), text: title, group: kind, first: isFirst, movable: movable})
		if a.layout.folded[kind] {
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

// sessionRow 是一行会话（与移动端 SessionRow 对齐）：左侧工具图标（活跃用正文色、已结束用弱化图标色）；中间两行——标题与副标题
// （搜索命中片段、警告色草稿开头，或目录名——全部设备时前缀设备名，别处运行与搜索中的已归档追加在后）；
// 行尾为固定 24×24 槽位：多选态画标准方框勾选标记，非多选态默认放状态记号（搜索结果中无状态时显示置顶图钉），
// 悬停、菜单展开或键盘聚焦时原地切换为操作键（等确认态不因悬停遮挡提示）。
// movable 时能拖动改位置或跨组置顶（sidebarsort.go）。
type sessionLook struct {
	session                                                                 hostlink.Session
	title, needle, snippet, place, draft, description, harnessTitle, age    string
	hasDraft, selecting, chosen, emphasized, pinned, subtitle, searchOption bool
	status                                                                  hub.Status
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
	emphasized := current
	if a.ops.selecting() {
		emphasized = a.ops.selected[it.key]
	} else if searchOption {
		emphasized = it.key == a.layout.searchCursor
	}
	age := ""
	if needle == "" && s.Updated > 0 {
		age = shortAge(time.UnixMilli(s.Updated), a.now())
	}
	return sessionLook{
		emphasized: emphasized, searchOption: searchOption, age: age,
		subtitle: hasDraft || needle != "" || s.External || a.hub.AllHosts(),
		session:  s, title: chatpage.RowTitle(s), needle: needle, snippet: it.text, place: place, draft: draft, description: desc,
		harnessTitle: chatpage.Harness(a.hub, s.Backend, s.Harness).Names.Title, hasDraft: hasDraft,
		selecting: a.ops.selecting(), chosen: a.ops.selected[it.key], pinned: a.hub.Pinned(s), status: a.rowStatus(s, current),
	}
}

func (a *App) sessionRow(key string, item func() sideRow) {
	c := ui.Current()
	k := widget.Of()
	look := ui.NewMemo(viewstate.Bind(func() sessionLook { return a.sessionLook(item()) }))
	row := ui.Row().Key(key).Style(style.Margin(sortRowMarginY, 10), style.MinHeight(sortDefaultRowH), style.Padding(4, 8), style.Gap(10), style.Align(style.Center)).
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
	})), style.Opacity(viewstate.Bind(func() float32 {
		if a.sort.isDragging(key) {
			return 0
		}
		return 1
	})))
	widget.Surface{Shape: widget.ShapeRow}.Paint(row)
	ui.Watch(viewstate.Bind(func() [2]style.Color {
		v := look.Get()
		if v.emphasized {
			return [2]style.Color{k.Press}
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
	if v.emphasized {
		titleWeight = widget.WeightSelected
	}
	harnessMark(v.session.Harness, v.harnessTitle, v.session.Ended)
	ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		highlighted(v.title, v.needle, widget.SizeBodyM, titleWeight, k.Text).Style(style.SingleLine(true), style.Ellipsis("…"))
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
		ui.Box().Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() { statusLabel(v.status) })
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
		widget.FlatButtonOf(more, widget.IconMore, locales.SidebarRowActions(), 24, 16)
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
	ink := k.Secondary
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
					ui.Text(chatpage.RowTitle(s)).Style(style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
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
