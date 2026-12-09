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

// sidebar 是左边的侧栏（布局照 ChatGPT 的 Windows 客户端）：灰底铺到窗口顶边，顶上一行品牌和收起侧栏的按钮同时是
// 标题栏（空白处拖动窗口）；然后是「新对话」、搜索框、设备切换，固定分「置顶 / 对话」两组的会话列表
// （支持常态左键拖拽改顺序与跨组置顶，见 sidebarsort.go；搜索时换成结果，看归档时换成归档的）；底下是「设置」和归档的入口。宽度能拖（App.View 里的 ui.Split）。多选照资源管理器，操作在右键菜单里（sessionops.go）。
func (a *App) sidebar(c *ui.Context) {
	if a.inSettings() {
		a.settingsNav(c)
		return
	}
	k := widget.Of(c)
	hosts := len(a.hub.Hosts()) > 0
	// 先同步搜索词与归档清空状态，再锁存本帧多选态与可见列表，避免同帧内状态变化导致顶栏/列表/底栏撕裂。
	if a.query != a.hub.Query() {
		a.hub.SetQuery(a.query)
		a.clearSelection()
	}
	if a.ops.archived && !a.hub.Searching() && len(a.hub.Archived(a.now(), a.currentSession())) == 0 {
		a.ops.archived = false
		a.clearSelection()
	}
	selecting := a.ops.selecting()
	var vis []hostlink.Session
	if hosts && selecting {
		vis = a.visible()
	}
	pane := ui.Column(c).Fill().Background(k.Sidebar)
	pane.Children(func() {
		a.sidebarTop(c)
		if hosts && selecting {
			a.selectionHeader(c, vis)
			if a.query != "" || a.layout.searchOpen {
				ui.Column(c).Padding(6, 10, 4, 10).Shrink(0).Children(func() { a.searchField(c) })
			}
		} else if hosts {
			ui.Column(c).Padding(0, 10, 8, 10).Gap(2).Shrink(0).Children(func() {
				widget.NavItem(c, widget.IconNewChat, locales.CommonNewChat(), "Ctrl+N", false).OnClick(a.newChat)
				a.chat.TasksEntry(c)
				a.searchField(c)
			})
			ui.Row(c).FillWidth().Padding(8, 10, 4, 10).Shrink(0).BorderWidth(1, 0, 0, 0).BorderColor(k.Divider).Children(func() {
				a.hostSwitcher(c)
			})
		}
		// 焦点在会话列表上（点过、Tab 到某一行）时 Ctrl+A 全选眼前列着的；在输入框里时归输入框（sessionops.go）
		rows := a.sideRows(c)
		a.sideList.Key = func(i int) any { return rows[i].key }
		ui.List(c.Key("sessions"), &a.sideList, len(rows), func(i int) { rows[i].build() }).
			Grow(1).MinHeight(0).Padding(0, 0, 12, 0).OnShortcut(ui.Cmd, ui.KeyA, a.selectAll)
		if hosts && selecting {
			a.selectionActions(c, vis)
		} else {
			ui.Row(c).Padding(8, 10).Gap(4).Shrink(0).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(k.Divider).
				Children(func() {
					widget.NavItemTip(c, widget.IconSettings, locales.CommonSettings(), "Ctrl+,", false, 8).OnClick(func() { a.open(pageSettings) }).Grow(1).
						Width(0)
					if hosts && !a.hub.Searching() {
						a.archiveToggle(c)
					}
				})
		}
	})
}

// sidebarTop 是侧栏顶上一行：品牌和收起侧栏的按钮，同时是标题栏。
func (a *App) sidebarTop(c *ui.Context) {
	k := widget.Of(c)
	ui.Row(c).Height(widget.TitleBarHeight).Padding(0, 10, 0, 20).Gap(8).AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
		brand(c, 22)
		ui.Text(c, "Zeta").FontSize(widget.SizeHeadlineXS).FontWeight(widget.SemiBold).TextColor(k.Text)
		ui.Spacer(c)
		widget.IconButton(c, widget.IconSidebar, locales.SidebarCollapse()).OnClick(a.toggleSidebar)
	})
}

// newChat 开一个新对话（侧栏的「新对话」、Ctrl+N）：回到聊天窗格并退出多选。还没有设备时什么也不做。
func (a *App) newChat() {
	if len(a.hub.Hosts()) == 0 {
		return
	}
	a.clearSelection()
	a.page = pageHome
	a.hub.NewChat()
}

// hostSwitcher 是换设备的胶囊和菜单：先是「全部设备」，然后是各台，最后是管理设备。
func (a *App) hostSwitcher(c *ui.Context) {
	h := a.hub
	all := h.AllHosts()
	label := locales.SidebarAllHosts()
	if !all {
		label = h.Name(h.Backend())
	}
	widget.MenuButton(c, func(t ui.Element) { widget.Pill(c, t, widget.IconServer, label) }, func(m *widget.Menu) {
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
	})
}

// sessionGroups 是侧栏的会话：列不出来时说原因，没有时说一声；否则固定分「置顶」与「对话」两组（见 hub.Groups）。
// 正开着的会话一直在里面；常态下各行可拖动改位置或跨组置顶/取消置顶（sidebarsort.go）。
func (a *App) sessionGroups(c *ui.Context, add addRow) {
	h := a.hub
	if len(h.Hosts()) == 0 {
		add("message", func() { paneMessage(c, locales.SidebarNoDevices()) })
		return
	}
	if why := h.Problem(); why != "" {
		add("problem", func() { paneMessage(c, why) })
	}
	groups := h.VisibleGroups(a.now(), a.currentSession())
	if len(groups) == 0 {
		if h.Problem() == "" {
			add("message", func() { paneMessage(c, locales.SidebarNoChats()) })
		}
		return
	}
	movable := a.canDrag()
	for i, group := range groups {
		kind := group.Kind
		title := groupKindTitle(kind)
		isFirst := i == 0
		add("group:"+title, func() { a.groupTitle(c, kind, title, isFirst, movable) })
		for _, s := range group.Sessions {
			add(hub.Key(s), func() { a.sessionRow(c, s, "", movable) })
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

// sideRow 是侧栏会话列表的一行：一个小标题、一个会话或一句提示。key 在这份列表里不重复，焦点、悬停跟着它走。
type sideRow struct {
	key   string
	build func()
}

// addRow 往会话列表里加一行（sideRows）。
type addRow func(key string, build func())

// sideRows 是会话列表这一帧要列的各行：搜索时是结果，看归档时是归档的，平时是几组会话。这里只记下每行怎么建，
// 真正建的只有 ui.List 显示出来的那几行。流式回答时界面每秒重建好几次，几百个会话全建一遍的话每次要几毫秒。
// 这份切片每帧重用（App.rows）。
func (a *App) sideRows(c *ui.Context) []sideRow {
	rows := a.rows[:0]
	add := func(key string, build func()) { rows = append(rows, sideRow{key, build}) }
	switch {
	case a.hub.Searching():
		a.searchResults(c, add)
	case a.ops.archived:
		a.archivedGroup(c, add)
	default:
		a.sessionGroups(c, add)
	}
	a.rows = rows
	return rows
}

// paneMessage 是侧栏里居中的一句灰字。
func paneMessage(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Secondary).TextAlign(ui.Center).FillWidth().Padding(24, 24, 8, 24)
}

func sectionTopPadding(first bool) float32 {
	if first {
		return 6
	}
	return 16
}

// sectionTitle 是一组会话的小标题（第一组离上面 6，别的 16）。
func sectionTitle(c *ui.Context, title string, first bool) {
	widget.SectionHeading(c, title).Padding(sectionTopPadding(first), 20, 4, 20)
}

// currentSession 是聊天窗格里开着的会话；新对话有了会话号以后也算，标题用核心报的。还没有会话号时是零值。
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
func (a *App) sessionRow(c *ui.Context, s hostlink.Session, snippet string, movable bool) {
	k := widget.Of(c)
	pinned := a.hub.Pinned(s)
	current := a.showing(s)
	selecting := a.ops.selecting()
	needle := strings.TrimSpace(a.hub.Query())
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
	row := ui.Row(c.Key(key)).Margin(2, 10).MinHeight(52).Padding(7, 8, 7, 10).Gap(10).AlignItems(ui.Center).
		Focusable().FocusRingOffset(-2).Label(chatpage.RowTitle(s)).Description(desc).Role(ui.RoleButton).Cursor(ui.CursorPointer)
	a.rowCard(c, row, s, st, draft, hasDraft, searching)
	line := noLine
	if movable {
		line = a.movable(row, s)
	}
	// 标题一律正文色，选中的加字重；已结束（没有活着的托管进程）仅由行首图标弱化表示，标题字照常。
	hovered := row.Hovered()
	chosen := a.ops.selected[key]
	emphasized := current
	if selecting {
		emphasized = chosen
	}
	titleWeight := 0
	if emphasized {
		titleWeight = widget.Medium
	}
	switch {
	case emphasized:
		widget.Surface{Shape: widget.ShapeRow, Fill: k.Selected, Edge: k.Divider}.Paint(row)
	case hovered:
		widget.Surface{Shape: widget.ShapeRow, Fill: k.SidebarHover}.Paint(row)
	default:
		widget.Surface{Shape: widget.ShapeRow}.Paint(row) // 焦点框跟着圆角
	}
	if row.Clicked() {
		a.clickRow(s, row.ClickModifiers())
	}
	row.PopoverMenu(func(m *ui.Menu) { a.sessionMenu(c, m, s) })
	row.Children(func() {
		harnessMark(c, s.Harness, chatpage.Harness(a.hub, s.Backend, s.Harness).Names.Title, s.Ended)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			highlighted(c, chatpage.RowTitle(s), needle, widget.SizeBodyM, titleWeight, k.Text).SingleLine().Ellipsis("…")
			sessionSubtitle(c, place, snippet, needle, draft, hasDraft)
		})
		a.rowTrailingSlot(c, s, key, st, selecting, chosen, hovered, row.FocusVisible(), searching, pinned)
		line.draw(c)
	})
}

// rowTrailingSlot 是会话行尾固定 24×24 槽位：多选态画标准复选标记，非多选态在状态记号与操作键之间原地切换，
// 保证标题与行尾中心横坐标零跳动；高优先级待确认状态不因悬停或行聚焦而遮挡。
func (a *App) rowTrailingSlot(c *ui.Context, s hostlink.Session, key string, st hub.Status, selecting, chosen, hovered, focused, searching, pinned bool) {
	k := widget.Of(c)
	ui.Box(c).Size(24, 24).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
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
			statusLabel(c, st)
			return
		}
		if searching && pinned {
			ui.Icon(c, widget.IconPin).Size(14, 14).TextColor(k.Tertiary).Shrink(0).Label(locales.SidebarPinned())
		}
	})
}

// sessionSubtitle 是标题下方的一行说明：优先显示搜索命中片段，其次警告色草稿开头，默认显示所在目录（全部设备时含设备名）。
func sessionSubtitle(c *ui.Context, place, snippet, needle, draft string, hasDraft bool) {
	k := widget.Of(c)
	switch {
	case snippet != "":
		highlighted(c, snippet, needle, widget.SizeBodyXS, 0, k.Secondary).MaxLines(2).Ellipsis("…")
	case hasDraft:
		ui.RichText(c,
			ui.Span{Text: locales.SidebarDraft() + " ", Size: widget.SizeBodyXS, Weight: widget.Medium, Color: k.Warning},
			ui.Span{Text: draft, Size: widget.SizeBodyXS, Color: k.Secondary},
		).SingleLine().Ellipsis("…")
	default:
		ui.Text(c, place).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Ellipsis("…")
	}
}

// harnessMark 是会话行首固定宽度的工具图标（读屏读工具名 title）：活跃会话用正文色，已结束会话用弱化图标色。
func harnessMark(c *ui.Context, harness, title string, ended bool) {
	k := widget.Of(c)
	ink := k.Text
	if ended {
		ink = k.EndedIcon
	}
	ui.Box(c).Size(20, 20).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).Label(title).Children(func() {
		ui.Icon(c, chatpage.HarnessIcon(harness)).Size(16, 16).TextColor(ink)
	})
}

// rowStatus 是会话 s 行尾的状态：复用 hub.RowStatus，等确认时保持静态等待角标。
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
					ui.Text(c, chatpage.RowTitle(s)).FontSize(widget.SizeBodyM).FontWeight(widget.SemiBold).TextColor(k.Text).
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

// ago 是 t 离 now 多久：刚刚、几分钟前、几小时前、几天前、几周前，再早写日期。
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

// place 是一行会话读屏用的说明（悬停卡片里是同样这些）：工作目录的最后一级，列着全部设备时前面是设备名，别处在运行的注明；搜索时归档的也注明。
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

// showing：会话 s 是聊天窗格里开着的那个（新对话第一轮以后也算它）。在别的页时也算：回去就是它。
func (a *App) showing(s hostlink.Session) bool {
	return hub.IsSameSession(s, a.currentSession())
}
