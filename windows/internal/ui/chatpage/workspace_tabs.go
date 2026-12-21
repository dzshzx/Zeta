package chatpage

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func workspaceTabTitle(kind string) string {
	switch kind {
	case wsAgents:
		return locales.WsTabAgents()
	case wsAgent:
		return locales.SubagentTitle()
	case wsFiles:
		return locales.WsTabFiles()
	case wsReview:
		return locales.WsTabReview()
	case wsArtifacts:
		return locales.ChatArtifactsTitle()
	case wsPlan:
		return locales.WsTabPlan()
	case wsTasks:
		return locales.WsBackground()
	}
	return ""
}

func workspaceTabIcon(kind, path string) *ui.SVG {
	switch kind {
	case wsAgents, wsAgent:
		return widget.IconSubagent
	case wsFiles:
		return widget.IconFolder
	case wsReview:
		return widget.IconBranch
	case wsArtifacts:
		return widget.IconPuzzle
	case wsPlan:
		return widget.IconTodo
	case wsTasks:
		return widget.IconPulse
	case wsWeb:
		return widget.IconGlobe
	case wsArchive:
		return widget.IconFileArchive
	case wsFileActivity:
		return widget.IconSearch
	case wsCompaction:
		return widget.IconSummary
	}
	return chatview.FileIcon(path)
}

func workspaceTabIconFor(t *workspaceTab) *ui.SVG {
	if t == nil {
		return nil
	}
	if t.kind == wsFileActivity {
		if fa := t.top().fileActivity; fa != nil && fa.step.FileActivity != nil {
			switch fa.step.FileActivity.Kind {
			case items.FileActivityRead:
				return chatview.FileIcon(t.path)
			case items.FileActivityListDir:
				return widget.IconFolder
			default:
				return widget.IconSearch
			}
		}
	}
	return workspaceTabIcon(t.kind, t.path)
}

func workspaceLabel(t *workspaceTab) string {
	if t.title != "" {
		return t.title
	}
	if title := workspaceTabTitle(t.kind); title != "" {
		return title
	}
	if t.path != "" {
		return t.path
	}
	return locales.WsMissing()
}

func (a *Page) workspaceShortcuts(p *chatPane) {
	ui.Shortcut(ui.Ctrl|ui.Alt, ui.KeyB, viewstate.Action(func() { a.workspaceLaunch(p) }))
	ui.Shortcut(ui.Cmd, ui.KeyT, viewstate.Action(func() {
		p.ws.dismissSummary()
		if !p.ws.visible() {
			a.workspaceToggle(p)
		}
		p.ws.tabsMenu = true
	}))
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyT, viewstate.Action(func() { a.workspaceRestore(p) }))
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyG, viewstate.Action(func() { a.launchChoice(p, wsReview) }))
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyE, viewstate.Action(func() { a.workspaceNavigation(p) }))
	ui.Show(viewstate.Bind(p.ws.visible), func() {
		ui.Shortcut(ui.Cmd, ui.KeyW, viewstate.Action(func() {
			if t := p.ws.current(); t != nil {
				a.workspaceClose(p, t.id)
			} else {
				a.workspaceToggle(p)
			}
		}))
		ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyW, viewstate.Action(func() { a.closeWorkspaceSiblings(p, p.ws.current(), false) }))
		step := func(delta int) func() {
			return viewstate.Action(func() {
				tabs := p.ws.tabs
				if len(tabs) > 1 {
					i := slices.Index(tabs, p.ws.current())
					a.workspaceSelect(p, tabs[(i+len(tabs)+delta)%len(tabs)].id)
				}
			})
		}
		ui.Shortcut(ui.Cmd, ui.KeyPageUp, step(-1))
		ui.Shortcut(ui.Cmd, ui.KeyPageDown, step(1))
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft, step(-1))
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight, step(1))
	})
}

const (
	tabBarInset  = 8
	tabBarGap    = 3
	tabEndInset  = 5
	tabCloseSize = 20
	// 新建、溢出、全宽和收起按钮。
	tabActionsWidth = 4 * widget.ControlSM
)

// 收起和关闭是两种操作，前者保留当前页和所有标签。窄栏中仅标签滚动，操作按钮留在视口里。
func (a *Page) workspaceBar(p *chatPane) {
	k := widget.Of()
	bar := ui.Row().Key("workspace-bar").Style(style.Width(style.Fill), style.Height(widget.TitleBarHeight), style.NoShrink(true), style.Align(style.Center), style.Padding(0, tabBarInset), style.Gap(tabBarGap), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider))
	bar.Children(func() {
		// 预留左右内边距、操作区、标签内的关闭键以及间距。
		maxLabelWidth := ui.NewMemo(func() float32 {
			return max(70, min(210, bar.Size().Get().Width-2*tabBarInset-tabActionsWidth-tabCloseSize-tabEndInset-6*tabBarGap))
		})
		// 空间紧张时只给活动标签留关闭键，避免在最左侧露出孤立的关闭图标。
		compact := ui.NewMemo(viewstate.Bind(func() bool { return bar.Size().Get().Width < tabActionsWidth+float32(len(p.ws.tabs))*108 }))
		scroll := ui.NewScrollState()
		strip := ui.Row().Role(ui.RoleTabList).TrackScroll(scroll).Scrollbars(false).Style(style.Overflow(style.ScrollX), style.MinWidth(0), style.Shrink(1), style.Height(widget.ControlMD), style.Align(style.Center), style.Gap(tabBarGap))
		strip.Children(func() {
			ui.For(viewstate.Bind(func() []*workspaceTab { return p.ws.tabs }), func(t *workspaceTab) string { return t.id }, func(t *workspaceTab) {
				a.workspaceTabButton(p, t, strip, maxLabelWidth, compact)
			})
		})
		a.workspaceNewButton(p)
		ui.Spacer()
		ui.Show(func() bool { return scroll.MaxX() > .5 }, func() {
			widget.MenuButton(func(trigger ui.Element) {
				widget.FlatButtonOf(trigger, widget.IconChevronDown, locales.WsTabList(), widget.FlatToolbar.WithIcon(15))
			}, func(m *widget.Menu) {
				for _, t := range p.ws.tabs {
					m.Choice(workspaceLabel(t), t.id == p.ws.active).Key(t.id).Tooltip(cmp.Or(t.path, workspaceLabel(t))).OnClick(viewstate.Action(func() { a.workspaceSelect(p, t.id) }))
				}
			})
		})
		// 窗口窄到只能显示一个面板时，工作区已自动占满，不能再分栏。
		ui.Show(viewstate.Bind(a.canSplitWorkspace), func() {
			ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyB, viewstate.Action(func() { a.workspaceExpand(p) }))
			ui.DynamicOn(viewstate.Bind(func() bool { return p.ws.full }), func(full bool) {
				icon, text := widget.IconExpand, locales.WsTabExpand()
				if full {
					icon, text = widget.IconCollapse, locales.WsTabCollapse()
				}
				widget.FlatButton(icon, text, widget.FlatToolbar.WithIcon(17)).KeyShortcuts(ui.Cmd|ui.Shift, ui.KeyB).Tooltip(text + "  Ctrl+Shift+B").OnClick(viewstate.Action(func() { a.workspaceExpand(p) }))
			})
		})
		widget.FlatButton(widget.IconSidebar, locales.WsTabHide(), widget.FlatToolbar.WithIcon(17)).Style(style.ScaleX(-1)).KeyShortcuts(ui.Ctrl|ui.Alt, ui.KeyB).Tooltip(locales.WsTabHide() + "  Ctrl+Alt+B").OnClick(viewstate.Action(func() { a.workspaceToggle(p) }))
	})
}

func (a *Page) workspaceTabButton(p *chatPane, t *workspaceTab, strip ui.Element, maxLabelWidth *ui.Memo[float32], compact *ui.Memo[bool]) {
	k := widget.Of()
	selected := ui.NewMemo(viewstate.Bind(func() bool { return p.ws.active == t.id })).Get
	label := ui.NewMemo(viewstate.Bind(func() string { return workspaceLabel(t) })).Get
	tooltip := viewstate.Bind(func() string {
		title := cmp.Or(t.path, label())
		if t.preview {
			return locales.WsTabPreview(title)
		}
		return title
	})
	over := ui.NewSignal(false)
	box := ui.Row().Key("workspace-tab/"+t.id).Style(style.Height(widget.ControlMD), style.NoShrink(true), style.Align(style.Center), style.Padding(0, tabEndInset, 0, 0))
	ui.Watch(func() style.Color {
		if over.Get() {
			return k.Press
		}
		if selected() {
			return k.Chip
		}
		return style.Color{}
	}, func(fill, _ style.Color) {
		widget.Surface{Shape: widget.ShapeControl, Fill: fill}.PaintInteractive(box)
	})
	box.ContextMenu(func(m *ui.Menu) { a.workspaceTabMenu(p, t, m) })
	box.OnDragOver(func(src *workspaceTab, on bool) { over.Set(on && src != t) })
	box.OnDrop(func(src *workspaceTab, _ ui.Point) {
		from, to := slices.Index(p.ws.tabs, src), slices.Index(p.ws.tabs, t)
		if from >= 0 && to >= 0 && from != to {
			a.workspaceMove(p, src.id, to-from)
			a.workspaceSelect(p, src.id)
			viewstate.Refresh()
		}
	})
	box.Children(func() {
		tab := ui.ButtonBase().Role(ui.RoleTab).Label(label).Checked(selected).Tooltip(tooltip).Drag(t).
			Style(style.Height(widget.ControlMD), style.MinWidth(0), style.Align(style.Center), style.Gap(6), style.Padding(0, tabEndInset, 0, tabBarInset), style.MaxWidth(maxLabelWidth), widget.PointerCursor()).
			OnClick(viewstate.Action(func() { a.workspaceSelect(p, t.id) }))
		widget.Surface{Shape: widget.ShapeCompact}.Paint(tab)
		tab.OnPointer(func(e ui.PointerEvent) {
			switch {
			case e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 && t.preview:
				a.workspaceKeep(p, t.id)
				viewstate.Refresh()
			case e.Kind == ui.PointerRelease && e.Button == 2:
				a.workspaceClose(p, t.id)
				viewstate.Refresh()
			}
		})
		tab.Children(func() {
			if t.kind == wsAgent {
				agentAvatar(strings.TrimPrefix(t.id, wsAgent+":"), 16)
			} else {
				ui.Icon(workspaceTabIconFor(t)).Style(style.Width(16), style.Height(16), style.TextColor(k.Secondary), style.NoShrink(true))
			}
			ui.Text(label).Style(style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.Italic(viewstate.Bind(func() bool { return t.preview }))).TruncateMiddle()
		})
		ui.Show(func() bool { return selected() || !compact.Get() }, func() {
			closeLabel := ui.NewMemo(func() string { return locales.WsTabCloseNamed(label()) }).Get
			widget.FlatButton(widget.IconClose, closeLabel(), widget.FlatSize{Box: tabCloseSize, Icon: 11}).Label(closeLabel).Tooltip(closeLabel).OnClick(viewstate.Action(func() { a.workspaceClose(p, t.id) }))
		})
	})
	// 标题和队列次序也可能在后台加载结束后改变。不要在每帧刷新时把用户手动滚动的位置拉回去。
	type tabPlace struct {
		index           int
		viewport, width float32
	}
	ui.Watch(viewstate.Bind(func() tabPlace {
		if !selected() {
			return tabPlace{}
		}
		return tabPlace{slices.Index(p.ws.tabs, t), strip.Size().Get().Width, box.Size().Get().Width}
	}), func(r, _ tabPlace) {
		if r.viewport > 0 && r.width > 0 {
			box.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		}
	})
}

func (a *Page) workspaceTabMenu(p *chatPane, t *workspaceTab, m *ui.Menu) {
	i := slices.Index(p.ws.tabs, t)
	if i < 0 {
		return
	}
	if t.preview {
		m.Item(locales.WsFileKeep()).OnClick(viewstate.Action(func() { a.workspaceKeep(p, t.id) }))
		m.Separator()
	}
	m.Item(locales.WsTabMoveLeft()).Disabled(i == 0).OnClick(viewstate.Action(func() { a.workspaceMove(p, t.id, -1) }))
	m.Item(locales.WsTabMoveRight()).Disabled(i == len(p.ws.tabs)-1).OnClick(viewstate.Action(func() { a.workspaceMove(p, t.id, 1) }))
	m.Separator()
	m.Item(locales.WsTabClose()).Shortcut(ui.Cmd, ui.KeyW).OnClick(viewstate.Action(func() { a.workspaceClose(p, t.id) }))
	m.Item(locales.WsTabCloseOthers()).Shortcut(ui.Cmd|ui.Alt, ui.KeyW).Disabled(len(p.ws.tabs) == 1).OnClick(viewstate.Action(func() { a.closeWorkspaceSiblings(p, t, false) }))
	m.Item(locales.WsTabCloseRight()).Disabled(i == len(p.ws.tabs)-1).OnClick(viewstate.Action(func() { a.closeWorkspaceSiblings(p, t, true) }))
	m.Separator()

	m.Item(locales.WsTabRestore()).Shortcut(ui.Cmd|ui.Shift, ui.KeyT).Disabled(len(p.ws.closed) == 0).OnClick(viewstate.Action(func() { a.workspaceRestore(p) }))
}

func (a *Page) closeWorkspaceSiblings(p *chatPane, t *workspaceTab, rightOnly bool) {
	index := slices.Index(p.ws.tabs, t)
	if index < 0 {
		return
	}
	if rightOnly && index == len(p.ws.tabs)-1 || len(p.ws.tabs) == 1 {
		return
	}
	// 保留逐项释放和撤销顺序，等批量关闭完成后再写一次布局。
	previous := p.ws.suspendSave
	p.ws.suspendSave = true
	defer func() { p.ws.suspendSave = previous; a.workspaceSave(p) }()
	// 先切到保留页，避免逐个关闭时依次加载即将移除的文档。
	if current := slices.Index(p.ws.tabs, p.ws.current()); current != index && (!rightOnly || current > index) {
		a.workspaceSelect(p, t.id)
	}
	for i := len(p.ws.tabs) - 1; i >= 0; i-- {
		if i == index {
			if rightOnly {
				break
			}
			continue
		}
		a.workspaceClose(p, p.ws.tabs[i].id)
	}
}

func (a *Page) workspaceNewButton(p *chatPane) {
	open := ui.NewSignal(false)
	widget.MenuButtonOpen(open, func(trigger ui.Element) {
		widget.FlatButtonOf(trigger, widget.IconPlus, locales.WsTabNew(), widget.FlatToolbar).Tooltip(locales.WsTabNew()+"  Ctrl+T").KeyShortcuts(ui.Cmd, ui.KeyT)
	}, func(m *widget.Menu) {
		for _, kind := range a.workspaceChoices(p) {
			item := widget.Entry{Label: workspaceTabTitle(kind), Icon: workspaceTabIcon(kind, "")}
			if kind == wsReview {
				item.Shortcut = "Ctrl+Shift+G"
			}
			m.Add(item).OnClick(viewstate.Action(func() { a.launchChoice(p, kind) }))
		}
		m.Separator()
		m.Add(widget.Entry{Label: locales.WsTabRestore(), Shortcut: "Ctrl+Shift+T", Disabled: len(p.ws.closed) == 0}).OnClick(viewstate.Action(func() { a.workspaceRestore(p) }))
	})
	ui.Watch(viewstate.Changes(), func(uint64, uint64) {
		if p.ws.tabsMenu {
			p.ws.tabsMenu = false
			open.Set(true)
		}
	})
}

func (a *Page) workspaceEmpty(p *chatPane) {
	k := widget.Of()
	widget.ScrollPage().Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(28, 16)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(348), style.Gap(3)).Children(func() {
				ui.Text(locales.WsTabNew()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary), style.Padding(6, 12))
				ui.Show(viewstate.Bind(func() bool { return len(a.workspaceChoices(p)) == 0 }), func() { widget.Footnote(locales.WsFileNoRoot()) })
				ui.For(viewstate.Bind(func() []string { return a.workspaceChoices(p) }), func(kind string) string { return kind }, func(kind string) {
					title := workspaceTabTitle(kind)
					b := ui.ButtonBase().Label(title).Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Start), style.Height(40), style.Padding(0, 12), style.Gap(10))
					widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
					b.OnClick(viewstate.Action(func() { a.launchChoice(p, kind) })).Children(func() {
						ui.Icon(workspaceTabIcon(kind, "")).Style(style.Width(17), style.Height(17), style.TextColor(k.Secondary))
						ui.Text(title).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Text))
					})
				})
			})
		})
	})
}
