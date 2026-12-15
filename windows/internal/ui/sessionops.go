package ui

import (
	"errors"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 侧栏对会话的操作：右键菜单（或行尾的「…」）里置顶、重命名、导出、复制会话链接（有会话号的）、归档、结束对话（还在运行的），删除单独一组。多选照 Windows 资源管理器：
// Ctrl+点击加选或去掉一个，Shift+点击从上次点的那个选到这个，焦点在侧栏列表上时 Ctrl+A 全选眼前列着的（多选时右键菜单
// 最上面也有「全选」）；在选中的行上右键是对这几个一起归档、导出、结束、删除，Delete 删除选中的，Esc 或不带键地点一下别的行
// 取消选择。归档的会话收在底部的入口里单独看。事情交给中枢，没成时弹框说原因。

type sessionOps struct {
	selected map[string]bool // 非 nil 表示处于多选模式（空 map 表示多选态下 0 选中，nil 表示非多选态）；键为 hub.Key
	anchor   string          // 上次不带 Shift 点的那个（hub.Key），Shift+点击从它选起
	archived bool            // 侧栏在看归档

	renaming struct {
		target hostlink.Session
		draft  string
		open   bool
	}
	// deleting、batch 是删除一个、几个的确认框。正在进行的删不删由核心定（hub.Delete），这边不筛。
	deleting struct {
		target hostlink.Session
		open   bool
	}
	batch struct {
		list []hostlink.Session
		open bool
	}
	// confirming 是先问再做的确认框（结束、归档还在运行的）：字在打开时定下，确认后做 action（同手机版 ConfirmPrompt）。
	confirming struct {
		title, summary, button string
		action                 func()
		open                   bool
	}
}

func (o *sessionOps) selecting() bool { return o.selected != nil }

func (a *App) sessionMenu(m *ui.Menu, s hostlink.Session) {
	c := ui.Current()
	if chosen := a.chosen(); len(chosen) > 1 && a.ops.selected[hub.Key(s)] {
		a.batchMenu(m, chosen)
		return
	}
	if a.ops.selecting() {
		a.selectAllItem(m) // 多选着（哪怕只选了一个）时最上面是全选
	}
	// 全窗快捷键只操作当前会话，右键其他行不应显示这些提示。
	current := a.showing(s)
	item := func(label string, active bool, mods ui.Modifiers, key ui.Key) *ui.MenuItem {
		it := m.Item(label)
		if active {
			it.Shortcut(mods, key)
		}
		return it
	}
	pin := locales.SessionPin()
	if a.hub.Pinned(s) {
		pin = locales.SessionUnpin()
	}
	item(pin, current, ui.Ctrl|ui.Alt, ui.KeyP).OnClick(viewstate.Action(func() {
		a.togglePin(s)
	}))
	item(locales.SessionRename(), current, ui.Ctrl|ui.Alt, ui.KeyR).OnClick(viewstate.Action(func() {
		a.rename(s)
	}))
	m.Item(locales.SessionExport()).OnClick(viewstate.Action(func() {
		a.export([]hostlink.Session{s})
	}))
	if link := a.hub.RowLink(s); link != "" {
		canCopy := current && a.chatVisible() && !a.hub.Off(s.Backend)
		item(locales.SessionCopyLink(), canCopy, ui.Ctrl|ui.Alt, ui.KeyL).OnClick(viewstate.Action(func() {
			c.WriteClipboard(link)
			c.Toast(locales.CommonCopied())
		}))
	}
	if !a.ops.selecting() {
		m.Item(locales.SessionSelect()).OnClick(viewstate.Action(func() { a.enterSelection(s) }))
	}
	archive := locales.SessionArchive()
	if s.Archived {
		archive = locales.SessionUnarchive()
	}
	item(archive, current, ui.Ctrl|ui.Shift, ui.KeyA).OnClick(viewstate.Action(func() {
		a.archive(s)
	}))
	if !s.Ended {
		m.Item(locales.SessionEnd()).OnClick(viewstate.Action(func() { a.end([]hostlink.Session{s}) }))
	}
	m.Separator()
	// 正在进行的也不置灰：能不能删以核心的应答为准（hub.Delete）
	m.Item(locales.CommonDelete()).Danger().OnClick(viewstate.Action(func() {
		a.ops.deleting.target, a.ops.deleting.open = s, true
	}))
}

func (a *App) failed(title string) func(error) {
	return func(err error) { a.say(title, err.Error()) }
}

func (a *App) deleteFailed(err error) {
	title := locales.SessionDeleteFailed()
	if errors.Is(err, hub.ErrActive) {
		title = locales.SessionActive()
	}
	a.say(title, err.Error())
}

// forgetDeletedDrafts 是删会话成功后的 gone 回调：清掉已删会话在内存与盘上的草稿。
func (a *App) forgetDeletedDrafts(gone []hostlink.Session) (wait func()) {
	ids := make([]string, 0, len(gone))
	for _, s := range gone {
		ids = append(ids, s.ID)
	}
	return a.chat.ForgetDrafts(ids)
}

func (a *App) export(list []hostlink.Session) {
	if len(list) == 0 {
		return
	}
	many := len(list) > 1
	a.hub.Export(list, a.now(), func(e hub.Exported) {
		a.async(func() func() {
			path, err := a.sys.SaveFile(locales.SessionExportDialogTitle(), e.Name, []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}}, []byte(e.Content))
			return func() {
				switch {
				case err != nil:
					a.say(locales.SessionExportFailed(), err.Error())
				case path != "" && many:
					a.clearSelection()
				}
			}
		})
	}, a.failed(locales.SessionExportFailed()))
}

func (a *App) enterSelection(s hostlink.Session) {
	key := hub.Key(s)
	a.ops.selected = map[string]bool{key: true}
	a.ops.anchor = key
}

func (a *App) clearSelection() {
	a.ops.selected = nil
}

func (a *App) visible() []hostlink.Session {
	h := a.hub
	switch {
	case a.layout.panel == nil && h.Searching():
		return h.Results(a.currentSession(), a.now())
	case a.ops.archived:
		return h.Archived(a.now(), a.currentSession())
	}
	g := h.Groups(a.now(), a.currentSession())
	if a.layout.folded[hub.GroupPinned] {
		g.Pinned = nil
	}
	if a.layout.folded[hub.GroupChats] {
		g.Chats = nil
	} else if h.Settings().GroupSessionsByProject() {
		g.Chats = a.projectSessions(g.Chats)
	}
	switch {
	case len(g.Pinned) == 0:
		return g.Chats
	case len(g.Chats) == 0:
		return g.Pinned
	}
	return slices.Concat(g.Pinned, g.Chats)
}

// chosen 是当前可见列表中被选中的会话，按侧栏显示顺序筛选，已不在当前列表中的不算，避免批量操作误及不可见会话。
func (a *App) chosen() []hostlink.Session {
	if len(a.ops.selected) == 0 {
		return nil
	}
	return a.chosenIn(a.visible())
}

func (a *App) chosenIn(vis []hostlink.Session) []hostlink.Session {
	if len(a.ops.selected) == 0 {
		return nil
	}
	out := make([]hostlink.Session, 0, min(len(a.ops.selected), len(vis)))
	for _, s := range vis {
		if s.ID != "" && a.ops.selected[hub.Key(s)] {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) clickRow(s hostlink.Session, mods ui.Modifiers) {
	o := &a.ops
	key := hub.Key(s)
	switch {
	case mods&ui.Shift != 0:
		a.selectRange(key)
	case o.selecting() || mods&ui.Cmd != 0:
		if o.selected == nil {
			o.selected = map[string]bool{}
			if cur := a.currentSession(); cur.ID != "" {
				curKey := hub.Key(cur)
				if slices.ContainsFunc(a.visible(), func(x hostlink.Session) bool { return hub.Key(x) == curKey }) {
					o.selected[curKey] = true
				}
			}
		}
		if o.selected[key] {
			delete(o.selected, key)
		} else {
			o.selected[key] = true
		}
		o.anchor = key
	default:
		a.clearSelection()
		o.anchor = key
		a.openSession(s)
	}
}

func (a *App) selectRange(key string) {
	list := a.visible()
	if len(list) == 0 {
		return
	}
	index := func(k string) int {
		return slices.IndexFunc(list, func(s hostlink.Session) bool { return hub.Key(s) == k })
	}
	to := index(key)
	if to < 0 {
		return
	}
	from := index(a.ops.anchor)
	if from < 0 {
		from = index(hub.Key(a.currentSession()))
	}
	if from < 0 {
		from = to
	}
	if from > to {
		from, to = to, from
	}
	a.ops.selected = map[string]bool{}
	for _, s := range list[from : to+1] {
		a.ops.selected[hub.Key(s)] = true
	}
}

func (a *App) selectAll() { a.selectAllIn(a.visible()) }

func (a *App) selectAllIn(vis []hostlink.Session) {
	selected := make(map[string]bool, len(vis))
	for _, s := range vis {
		if s.ID != "" {
			selected[hub.Key(s)] = true
		}
	}
	if len(selected) > 0 || a.ops.selecting() {
		a.ops.selected = selected
	}
}

func (a *App) toggleSelectAll(vis []hostlink.Session, all bool) {
	if all {
		a.ops.selected = map[string]bool{}
		return
	}
	a.selectAllIn(vis)
}

func (a *App) allSelected() bool {
	if len(a.ops.selected) == 0 {
		return false
	}
	total, chosen := a.selectionCounts(a.visible())
	return total > 0 && chosen == total
}

func (a *App) selectionCounts(vis []hostlink.Session) (total, chosen int) {
	for _, s := range vis {
		if s.ID == "" {
			continue
		}
		total++
		if a.ops.selected[hub.Key(s)] {
			chosen++
		}
	}
	return total, chosen
}

func (a *App) dropFromSelection(list []hostlink.Session) {
	if !a.ops.selecting() {
		return
	}
	for _, s := range list {
		delete(a.ops.selected, hub.Key(s))
	}
	if len(a.chosen()) == 0 {
		a.clearSelection()
	}
}

func (a *App) selectAllItem(m *ui.Menu) {
	m.Item(locales.SessionSelectAll()).Shortcut(ui.Cmd, ui.KeyA).Disabled(a.allSelected()).OnClick(viewstate.Action(func() {
		a.selectAll()
	}))
	m.Separator()
}

func (a *App) batchMenu(m *ui.Menu, chosen []hostlink.Session) {
	a.selectAllItem(m)
	n := len(chosen)
	archive := slices.ContainsFunc(chosen, func(s hostlink.Session) bool { return !s.Archived })
	label := locales.SessionBatchArchive(n)
	if !archive {
		label = locales.SessionBatchUnarchive(n)
	}
	m.Item(label).OnClick(viewstate.Action(func() {
		a.archiveList(chosen, archive)
		a.clearSelection()
	}))
	m.Item(locales.SessionBatchExport(n)).OnClick(viewstate.Action(func() {
		a.export(chosen)
	}))
	if running := runningOf(chosen); len(running) > 0 {
		m.Item(locales.SessionBatchEnd(len(running))).OnClick(viewstate.Action(func() {
			a.end(running)
			a.clearSelection()
		}))
	}
	m.Separator()
	m.Item(locales.SessionBatchDelete(n)).Shortcut(0, ui.KeyDelete).Danger().OnClick(viewstate.Action(func() {
		a.ops.batch.list, a.ops.batch.open = chosen, true
	}))
}

func (a *App) selectionKeys() {
	ui.Show(viewstate.Bind(func() bool { return a.layout.panel == nil && a.ops.selecting() }), func() {
		ui.Shortcut(0, ui.KeyDelete, viewstate.Action(func() {
			if chosen := a.chosen(); len(chosen) > 0 {
				a.ops.batch.list, a.ops.batch.open = chosen, true
			}
		}))
		ui.Shortcut(0, ui.KeyEscape, viewstate.Action(a.clearSelection))
	})
}

func (a *App) selectionHeader(vis []hostlink.Session) {
	k := widget.Of()
	total, n := a.selectionCounts(vis)
	canAll := total > 0
	all := canAll && n == total
	title := locales.SessionSelectConversations()
	if n > 0 {
		title = locales.SessionSelectedCount(n)
	}
	allTip := locales.SessionSelectAll()
	if all {
		allTip = locales.SessionSelectNone()
	}
	ui.Row().Style(style.Width(style.Fill), style.Padding(6, 10, 6, 20), style.Gap(4), style.Align(style.Center), style.NoShrink(true), style.BorderColor(k.Divider), style.BorderWidth(1, 0, 1, 0)).Children(func() {
		ui.Text(title).Style(style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightPageTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		allBtn := widget.ToggleIconButton(widget.IconTodo, allTip, all).Disabled(!canAll)
		allBtn.OnClick(viewstate.Action(func() {
			a.toggleSelectAll(vis, all)
		}))
		widget.IconButton(widget.IconClose, locales.SessionExitSelection()).OnClick(viewstate.Action(a.clearSelection))
	})
}

func (a *App) selectionActions(vis []hostlink.Session) {
	k := widget.Of()
	chosen := a.chosenIn(vis)
	n := len(chosen)
	enabled := n > 0
	archive := n == 0 || slices.ContainsFunc(chosen, func(s hostlink.Session) bool { return !s.Archived })
	archIcon, archLabel := widget.IconArchive, locales.SessionArchive()
	if !archive {
		archIcon, archLabel = widget.IconUnarchive, locales.SessionUnarchive()
	}
	hasRunning := slices.ContainsFunc(chosen, func(s hostlink.Session) bool { return !s.Ended })
	ui.Row().Style(style.Width(style.Fill), style.Padding(6, 8), style.Gap(2), style.Align(style.Center), style.NoShrink(true), style.BorderColor(k.Divider), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		selectionActionButton(archIcon, archLabel, enabled, false, func() {
			a.archiveList(chosen, archive)
			a.clearSelection()
		})
		selectionActionButton(widget.IconDownload, locales.SessionExport(), enabled, false, func() {
			a.export(chosen)
		})
		selectionActionButton(widget.IconExit, locales.SessionEndShort(), hasRunning, false, func() {
			a.end(runningOf(chosen))
			a.clearSelection()
		})
		selectionActionButton(widget.IconDelete, locales.CommonDelete(), enabled, true, func() {
			a.ops.batch.list, a.ops.batch.open = chosen, true
		})
	})
}

func selectionActionButton(icon *ui.SVG, label string, enabled, danger bool, onClick func()) {
	k := widget.Of()
	ink := k.Text
	if danger {
		ink = k.Error
	}
	if !enabled {
		ink = k.DisabledText
	}
	b := ui.ButtonBase().Label(label).Disabled(!enabled).Style(style.Grow(1), style.Width(0), style.MinHeight(44), style.Padding(5, 2), style.Justify(style.Center), style.Align(style.Center))
	widget.Surface{Shape: widget.ShapeRow}.PaintSidebarInteractive(b)
	if enabled {
		b.OnClick(viewstate.Action(onClick))
	}
	b.Children(func() {
		ui.Column().Style(style.Align(style.Center), style.Gap(3)).Children(func() {
			ui.Icon(icon).Style(style.Width(16), style.Height(16), style.TextColor(ink))
			ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(ink), style.SingleLine(true), style.Ellipsis("…"))
		})
	})
}

func (a *App) showArchives() {
	a.clearSelection()
	a.ops.archived = true
}

func (a *App) archiveToggle() {
	ui.DynamicOn(viewstate.Bind(func() int {
		if a.ops.archived {
			return -1
		}
		return len(a.hub.Archived(a.now(), a.currentSession()))
	}), func(n int) {
		if n < 0 {
			widget.SidebarAction(ui.ButtonBase(), widget.IconBack, locales.SessionBackToAll()).OnClick(viewstate.Action(func() {
				a.clearSelection()
				a.ops.archived = false
			}))
			return
		}
		row := widget.SidebarAction(ui.ButtonBase(), widget.IconArchive, locales.SessionArchive())
		if n == 0 {
			row.Disabled(true).Tooltip(locales.SidebarEmptyArchive())
			return
		}
		row.Label(locales.SessionArchivedCount(n)).Tooltip(locales.SessionArchivedCount(n)).OnClick(viewstate.Action(a.showArchives))
	})
}

func (a *App) archivedGroup(add addRow) {
	list := a.hub.Archived(a.now(), a.currentSession())
	if len(list) == 0 {
		a.ops.archived = false // 都取消归档了：当帧直接回到全部对话，不闪空提示
		a.sessionGroups(add)
		return
	}
	add(sideRow{key: "title", text: locales.SessionArchivedCount(len(list))})
	for _, s := range list {
		add(sideRow{key: hub.Key(s), session: s})
	}
}

func (a *App) sessionDialogs() {
	o := &a.ops
	ui.Show(viewstate.Bind(func() bool { return o.renaming.open }), func() {
		r := &o.renaming
		widget.InputDialog(&r.open, locales.SessionRename(), "", &r.draft, locales.SessionRenamePlaceholder(), locales.CommonOk(),
			func() bool { return strings.TrimSpace(r.draft) != "" }, func() {
				a.hub.Rename(r.target, r.draft, a.failed(locales.SessionRenameFailed()))
			})
	})
	ui.Show(viewstate.Bind(func() bool { return o.deleting.open }), func() {
		d := &o.deleting
		widget.Alert(&d.open, locales.SessionDeleteTitle(), locales.SessionDeleteMessage(deleteName(d.target)),
			widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
				list := []hostlink.Session{d.target}
				a.hub.Delete(list, a.forgetDeletedDrafts, a.deleteFailed)
				a.dropFromSelection(list)
			}})
	})
	ui.Show(viewstate.Bind(func() bool { return o.batch.open }), func() {
		b := &o.batch
		widget.Alert(&b.open, locales.SessionBatchDeleteTitle(len(b.list)), locales.SessionBatchDeleteMessage(),
			widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
				a.hub.Delete(b.list, a.forgetDeletedDrafts, a.deleteFailed)
				a.clearSelection()
			}})
	})
	ui.Show(viewstate.Bind(func() bool { return o.confirming.open }), func() {
		p := &o.confirming
		widget.Alert(&p.open, p.title, p.summary, widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: p.button, Style: widget.Destructive, Run: p.action})
		ui.OnCleanup(func() { p.action = nil })
	})
}

// runningOf 是 list 里还在运行（有活着的 Claude Code 进程）的会话。
func runningOf(list []hostlink.Session) []hostlink.Session {
	return slices.DeleteFunc(slices.Clone(list), func(s hostlink.Session) bool { return s.Ended })
}

func (a *App) end(list []hostlink.Session) {
	failed := a.failed(locales.SessionEndFailed())
	if cf := a.hub.RequestEndSessions(list, false, i18n.Locale(), failed); cf != nil {
		a.confirm(cf.Title, cf.Summary, cf.Button, func() {
			a.hub.RequestEndSessions(list, true, i18n.Locale(), failed)
		})
	}
}

func (a *App) archiveList(list []hostlink.Session, archive bool) {
	failed := locales.SessionArchiveFailed()
	if !archive {
		failed = locales.SessionUnarchiveFailed()
	}
	endFailed, archiveFailed := a.failed(locales.SessionEndFailed()), a.failed(failed)
	if cf := a.hub.RequestArchiveSessions(list, archive, false, i18n.Locale(), endFailed, archiveFailed); cf != nil {
		a.confirm(cf.Title, cf.Summary, cf.Button, func() {
			a.hub.RequestArchiveSessions(list, archive, true, i18n.Locale(), endFailed, archiveFailed)
			a.dropFromSelection(list)
		})
		return
	}
	a.dropFromSelection(list)
}

func (a *App) confirm(title, summary, button string, action func()) {
	p := &a.ops.confirming
	p.title, p.summary, p.button, p.action, p.open = title, summary, button, action, true
}

func deleteName(s hostlink.Session) string {
	name := []rune(chatpage.RowTitle(s))
	return string(name[:min(60, len(name))])
}

func (a *App) togglePin(s hostlink.Session) {
	failed := locales.SessionPinFailed()
	if a.hub.Pinned(s) {
		failed = locales.SessionUnpinFailed()
	}
	a.hub.TogglePin(s, a.failed(failed))
}

func (a *App) rename(s hostlink.Session) {
	r := &a.ops.renaming
	r.target, r.draft, r.open = s, chatpage.RowTitle(s), true
	if s.Title == "" {
		first := []rune(hub.SessionLabel(s, i18n.Locale()))
		r.draft = string(first[:min(40, len(first))])
	}
}

func (a *App) archive(s hostlink.Session) {
	a.archiveList([]hostlink.Session{s}, !s.Archived)
}
