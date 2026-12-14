package ui

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 侧栏顶端是窗口控制和导航，底端是设备、归档和设置。中间的会话按需显示状态和草稿。
func (a *App) sidebar(c *ui.Context) {
	if a.inSettings() {
		a.settingsNav(c)
		return
	}
	k := widget.Of(c)
	hosts := a.hub.HostCount() > 0
	// 先同步搜索词与归档清空状态，再锁存本帧多选态与可见列表，避免同帧内状态变化导致顶栏/列表/底栏撕裂。
	a.layout.searchActive = false
	if a.layout.panel == nil && a.query != a.hub.Query() {
		a.layout.searchCursor = ""
		a.hub.SetQuery(a.query)
		a.clearSelection()
	}
	if a.ops.archived && !a.hub.Searching() && len(a.hub.Archived(a.now(), a.currentSession())) == 0 {
		a.ops.archived = false
		a.clearSelection()
	}
	selecting := a.ops.selecting()
	_, height := c.Size()
	shortSearch := height < 320 && a.layout.searchOpen
	var vis []hostlink.Session
	if hosts && selecting {
		vis = a.visible()
	}
	pane := ui.Column(c).Fill().Background(k.Sidebar)
	pane.Children(func() {
		a.sidebarTop(c)
		if hosts && selecting {
			a.selectionHeader(c, vis)
			if a.layout.panel == nil && (a.query != "" || a.layout.searchOpen) {
				ui.Column(c).Padding(6, 10, 4, 10).Shrink(0).Children(func() { a.searchField(c) })
			}
		} else if hosts {
			ui.Column(c).Padding(0, 10, 8, 10).Gap(2).Shrink(0).Children(func() {
				// 大幅放大时先保证能看清完整的搜索结果，退出搜索后还原导航。
				if shortSearch {
					a.searchField(c)
					return
				}
				widget.NavItem(c, widget.IconNewChat, locales.CommonNewChat(), "Ctrl+N", false).OnClick(a.newChat)
				a.searchField(c)
				a.chat.TasksEntry(c)
			})
		}
		// 焦点在会话列表上（点过、Tab 到某一行）时 Ctrl+A 全选眼前列着的；在输入框里时归输入框（sessionops.go）
		listWrap := ui.Box(c.Key("sessions-wrap")).Grow(1).MinHeight(0)
		a.sort.beginFrame(listWrap.LayoutBounds())
		listWrap.Children(func() {
			rows := a.sideRows(c)
			if a.sort.stepEdgeScroll(c) {
				if a.sort.updatePlacement() {
					rows = a.sideRows(c)
				}
			}
			if a.sort.dragging() {
				c.OnWindowShortcut(0, ui.KeyEscape, a.sort.dismiss)
			}
			a.sideList.Key = func(i int) any { return rows[i].key }
			a.sideList.KeepOffset = a.sort.dragging()
			if a.sort.dragging() {
				a.sideList.MoveAnimation = &sidebarMoveAnim
			} else {
				a.sideList.MoveAnimation = nil
			}
			list := ui.List(c.Key("sessions"), &a.sideList, len(rows), func(i int) { rows[i].build() }).
				Fill().TrackScroll(&a.sort.scroll).Padding(0, 0, 12, 0).OnShortcut(ui.Cmd, ui.KeyA, a.selectAll)
			if a.layout.searchActive && a.hub.Searching() {
				list.Role(ui.RoleListBox).Label(locales.SearchResults())
			}
			a.sort.afterList(c, a)
			a.draggedSessionOverlay(c)
		})
		if hosts && selecting {
			a.selectionActions(c, vis)
		} else if !shortSearch {
			ui.Row(c).Padding(8, 10).Gap(4).Shrink(0).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(k.Divider).
				Children(func() {
					if hosts {
						ui.Icon(c, widget.IconServer).Size(18, 18).TextColor(k.Secondary).Margin(0, 0, 0, 8).Shrink(0)
						a.hostSwitcher(c)
					}
					ui.Spacer(c)
					if !hosts {
						widget.NavItem(c, widget.IconSettings, locales.CommonSettings(), "Ctrl+,", false).OnClick(func() { a.open(pageSettings) })
					} else {
						widget.IconButtonTip(c, widget.IconSettings, locales.CommonSettings(), 8).Shrink(0).OnClick(func() { a.open(pageSettings) })
					}
					if hosts && (a.layout.panel != nil || !a.hub.Searching()) {
						a.archiveToggle(c)
					}
				})
		}
	})
}

func (a *App) sidebarTop(c *ui.Context) {
	k := widget.Of(c)
	end := float32(10)
	if a.layout.narrow {
		end = widget.EndInset(c, end)
	}
	ui.Row(c).Height(widget.TitleBarHeight).Padding(0, end, 0, 20).Gap(8).AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
		brand(c, 22)
		ui.Text(c, "Zeta").Shrink(0).FontSize(widget.SizeHeadlineXS).FontWeight(widget.WeightStrong).TextColor(k.Text)

		ui.Spacer(c)
		widget.IconButton(c, widget.IconSidebar, locales.SidebarCollapse()).OnClick(a.toggleSidebar).Shrink(0)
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

func (a *App) hostSwitcher(c *ui.Context) {
	h := a.hub
	all := h.AllHosts()
	label := locales.SidebarAllHosts()
	if !all {
		label = h.Name(h.Backend())
	}
	widget.MenuButton(c, func(t ui.Element) {
		widget.Pill(c, t, nil, label)
		t.Tooltip(label)
	}, func(m *widget.Menu) {
		if m.Choice(locales.SidebarAllHosts(), all) {
			a.clearSelection()
			h.ListAll()
		}
		m.Separator()
		for _, x := range h.Hosts() {
			name := x.Name()
			if off := chatpage.OffLabel(x); off != "" {
				name += " · " + off
			}
			if m.Choice(name, !all && x.ID == h.Backend()) {
				a.clearSelection()
				h.ListOnly(x.ID)
			}
		}
		m.Separator()
		if m.Item(locales.SidebarManageDevices()) {
			a.open(pageSettings)
		}
	}).Shrink(1).MinWidth(0)
}

// sessionGroups 是侧栏的会话：列不出来时说原因，没有时说一声；否则固定分「置顶」与「对话」两组（见 hub.Groups）。
// 正开着的会话一直在里面；常态下各行可拖动改位置或跨组置顶/取消置顶（sidebarsort.go）。
func (a *App) sessionGroups(c *ui.Context, add addRow) {
	h := a.hub
	if h.HostCount() == 0 {
		a.sort.syncView(false, false, "", false, nil)
		add("message", func() { paneMessage(c, locales.SidebarNoDevices()) })
		return
	}
	why := h.Problem()
	hasProblem := why != ""
	if hasProblem {
		add("problem", func() {
			el := paneMessage(c, why)
			a.sort.recordPrefixHeight(el.LayoutBounds().H)
		})
	}
	groups := h.VisibleGroups(a.now(), a.currentSession())
	movable := a.canDrag()
	a.sort.syncView(movable, h.AllHosts(), h.Backend(), hasProblem, groups)
	if len(groups) == 0 {
		if h.Problem() == "" {
			add("message", func() { paneMessage(c, locales.SidebarNoChats()) })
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
		add(groupHeaderKey(kind), func() { a.groupTitle(c, kind, title, isFirst, movable) })
		if a.layout.folded[kind] {
			continue
		}
		for _, s := range group.Sessions {
			add(hub.Key(s), func() { a.sessionRow(c, s, "", movable, pinned) })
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
	key   string
	build func()
}

type addRow func(key string, build func())

// sideRows 是会话列表这一帧要列的各行：搜索时是结果，看归档时是归档的，平时是几组会话。这里只记下每行怎么建，
// 真正建的只有 ui.List 显示出来的那几行。流式回答时界面每秒重建好几次，几百个会话全建一遍的话每次要几毫秒。
// 这份切片每帧重用（App.rows）。
func (a *App) sideRows(c *ui.Context) []sideRow {
	rows := a.rows[:0]
	add := func(key string, build func()) { rows = append(rows, sideRow{key, build}) }
	switch {
	case a.layout.panel == nil && a.hub.Searching():
		a.sort.syncView(false, false, "", false, nil)
		a.searchResults(c, add)
	case a.ops.archived:
		a.sort.syncView(false, false, "", false, nil)
		a.archivedGroup(c, add)
	default:
		a.sessionGroups(c, add)
	}
	a.rows = rows
	return rows
}

func paneMessage(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Secondary).TextAlign(ui.Center).FillWidth().Padding(24, 24, 8, 24)
}

func sectionTopPadding(first bool) float32 {
	if first {
		return 6
	}
	return 6 + sortHeaderDeltaH
}

func sectionTitle(c *ui.Context, title string, first bool) {
	widget.SectionHeading(c, title).Padding(sectionTopPadding(first), 20, 4, 20)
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

// 每行固定保留工具标识、标题和行尾操作。跨设备、草稿、搜索命中或别处运行时补充第二行。
// movable 时能拖动改位置或跨组置顶（sidebarsort.go）。
func (a *App) sessionRow(c *ui.Context, s hostlink.Session, snippet string, movable, inPinnedGroup bool) {
	k := widget.Of(c)
	pinned := a.hub.Pinned(s)
	current := a.showing(s)
	selecting := a.ops.selecting()
	var needle string
	if a.layout.panel == nil {
		needle = strings.TrimSpace(a.hub.Query())
	}
	searching := needle != ""
	place := a.place(s, searching)
	draft, hasDraft := a.chat.RowDraft(s)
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
	st := a.rowStatus(s, current)
	key := hub.Key(s)
	row := ui.Row(c.Key(key)).Margin(sortRowMarginY, 10).MinHeight(sortDefaultRowH).Padding(4, 8).Gap(10).AlignItems(ui.Center).
		Focusable().FocusRingOffset(-2).Label(chatpage.RowTitle(s)).Description(desc).Role(ui.RoleButton).Cursor(ui.CursorPointer)
	if movable {
		a.sort.trackRow(row, s, inPinnedGroup)
	}
	anyDragging := a.sort.dragging() && !a.sort.finishPending
	selfDragging := movable && a.sort.isDragging(key) && !a.sort.finishPending
	if selfDragging {
		row.Opacity(0).Cursor(ui.CursorGrabbing)
	}
	if !anyDragging {
		a.rowCard(c, row, s, st, draft, hasDraft, searching)
	}
	// 标题一律正文色，选中的加字重；已结束（没有活着的托管进程）仅由行首图标弱化表示，标题字照常。
	hovered := !anyDragging && row.Hovered()
	chosen := a.ops.selected[key]
	emphasized := current
	if selecting {
		emphasized = chosen
	} else if searching && a.layout.searchActive {
		emphasized = key == a.layout.searchCursor
		row.Role(ui.RoleOption).AccessSelected(emphasized)
	}
	titleWeight := 0
	if emphasized {
		titleWeight = widget.WeightSelected
	}
	switch {
	case emphasized:
		widget.Surface{Shape: widget.ShapeRow, Fill: k.Press}.Paint(row)
	case hovered:
		widget.Surface{Shape: widget.ShapeRow, Fill: k.SidebarHover}.Paint(row)
	default:
		widget.Surface{Shape: widget.ShapeRow}.Paint(row) // 焦点框跟着圆角
	}
	if row.Clicked() && a.sort.suppressClick != key && !anyDragging {
		a.clickRow(s, row.ClickModifiers())
	}
	row.PopoverMenu(func(m *ui.Menu) { a.sessionMenu(c, m, s) })
	row.Children(func() {
		a.sessionRowBody(c, s, snippet, needle, place, draft, hasDraft, titleWeight, st, selecting, chosen, hovered, !anyDragging && row.FocusVisible(), searching, pinned)
	})
}

func (a *App) sessionRowBody(c *ui.Context, s hostlink.Session, snippet, needle, place, draft string, hasDraft bool, titleWeight int, st hub.Status, selecting, chosen, hovered, focused, searching, pinned bool) {
	k := widget.Of(c)
	harnessMark(c, s.Harness, chatpage.Harness(a.hub, s.Backend, s.Harness).Names.Title, s.Ended)
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		highlighted(c, chatpage.RowTitle(s), needle, widget.SizeBodyM, titleWeight, k.Text).SingleLine().Ellipsis("…")
		if hasDraft || searching || s.External || a.hub.AllHosts() {
			sessionSubtitle(c, place, snippet, needle, draft, hasDraft)
		}
	})
	a.rowTrailingSlot(c, s, hub.Key(s), st, selecting, chosen, hovered, focused, searching, pinned)
}

func (a *App) rowTrailingSlot(c *ui.Context, s hostlink.Session, key string, st hub.Status, selecting, chosen, hovered, focused, searching, pinned bool) {
	k := widget.Of(c)
	// 同一行的时间、状态和菜单共用槽位，悬停时标题不变宽。
	width := float32(24)
	if !searching && s.Updated > 0 {
		width = 54
	}
	ui.Row(c).Size(width, 24).Shrink(0).AlignItems(ui.Center).Justify(ui.End).Children(func() {
		if selecting {
			widget.MarkLook(c, widget.MarkCheck, chosen)
			return
		}
		open := a.ops.moreOpen == key
		showMore := open || ((hovered || focused || a.ops.moreFocus == key) && st.Activity != hub.Waiting)
		if showMore {
			more := ui.ButtonBase(c.Key("more")).PopoverMenuButton(func(m *ui.Menu) { a.sessionMenu(c, m, s) },
				ui.PopoverMenuButtonOptions{Open: &open})
			if open {
				a.ops.moreOpen, a.ops.moreSeen = key, true
			}
			if more.Focused() {
				a.ops.moreFocus, a.ops.moreFocusSeen = key, true
			}
			widget.FlatButtonOf(c, more, widget.IconMore, locales.SidebarRowActions(), 24, 16)
			return
		}
		if st.Activity != hub.Quiet {
			ui.Box(c).Size(24, 24).Center().Children(func() { statusLabel(c, st) })
			return
		}
		if !searching && s.Updated > 0 {
			ui.Text(c, shortAge(time.UnixMilli(s.Updated), a.now())).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine().Ellipsis("…")
		} else if searching && pinned {
			ui.Icon(c, widget.IconPin).Size(14, 14).TextColor(k.Tertiary).Shrink(0).Label(locales.SidebarPinned())
		}
	})
}

func sessionSubtitle(c *ui.Context, place, snippet, needle, draft string, hasDraft bool) {
	k := widget.Of(c)
	switch {
	case snippet != "":
		highlighted(c, snippet, needle, widget.SizeBodyXS, 0, k.Secondary).MaxLines(2).Ellipsis("…")
	case hasDraft:
		ui.RichText(c,
			ui.Span{Text: locales.SidebarDraft() + " ", Size: widget.SizeBodyXS, Weight: widget.WeightLabel, Color: k.Warning},
			ui.Span{Text: draft, Size: widget.SizeBodyXS, Color: k.Secondary},
		).SingleLine().Ellipsis("…")
	default:
		ui.Text(c, place).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine().Ellipsis("…")
	}
}

const sessionHarnessIconSize float32 = 18

func harnessMark(c *ui.Context, harness, title string, ended bool) {
	k := widget.Of(c)
	ink := k.Secondary
	if ended {
		ink = k.EndedIcon
	}
	ui.Icon(c, chatpage.HarnessIcon(harness)).Size(sessionHarnessIconSize, sessionHarnessIconSize).TextColor(ink).Shrink(0).Label(title)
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
func (a *App) rowCard(c *ui.Context, row ui.Element, s hostlink.Session, st hub.Status, draft string, hasDraft, searching bool) {
	ui.TooltipBase(c, row, func(tip ui.Element) {
		k := widget.Of(c)
		tip.AttachTo(row, ui.AnchorEnd, ui.AnchorStart).MarginStart(8)
		widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(tip), k)
		tip.Width(300).Padding(10, 14)
		line := func(icon *ui.SVG, text string, ink ui.Color) {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon).Size(15, 15).TextColor(k.Tertiary).Shrink(0)
				ui.Text(c, text).FontSize(widget.SizeBodyS).TextColor(ink).SingleLine().Ellipsis("…").MinWidth(0)
			})
		}
		tip.Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, chatpage.RowTitle(s)).FontSize(widget.SizeBodyM).FontWeight(widget.WeightSectionTitle).TextColor(k.Text).
						SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					if s.Updated > 0 {
						ui.Text(c, ago(time.UnixMilli(s.Updated), a.now())).FontSize(widget.SizeBodyXS).
							TextColor(k.Tertiary).SingleLine().Shrink(0)
					}
				})
				if st.Activity != hub.Quiet {
					color := statusColor(k, st.Activity)
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						statusMark(c, st, widget.SpinnerXS)
						ui.Text(c, statusText(st)).FontSize(widget.SizeBodyS).TextColor(color).SingleLine().Ellipsis("…").MinWidth(0)
					})
				}
				line(widget.IconFolder, s.Place(), k.Secondary)
				if s.Cwd != "" && s.Cwd != s.Place() {
					ui.Text(c, s.Cwd).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).MaxWidthPercent(100)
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
