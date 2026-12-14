package ui

import (
	"errors"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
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
	// moreOpen 是行尾操作菜单开着的那一行（hub.Key）；moreFocus 是行尾操作键当前持有键盘焦点的那一行：
	// 两者在按钮本应隐藏的帧里保活，待帧尾未再建到（菜单关闭、失焦、行被滤掉或侧栏收起）时由 App.frame 清零。
	moreOpen      string
	moreSeen      bool
	moreFocus     string
	moreFocusSeen bool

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

func (a *App) sessionMenu(c *ui.Context, m *ui.Menu, s hostlink.Session) {
	if chosen := a.chosen(); len(chosen) > 1 && a.ops.selected[hub.Key(s)] {
		a.batchMenu(m, chosen)
		return
	}
	if a.ops.selecting() {
		a.selectAllItem(m) // 多选着（哪怕只选了一个）时最上面是全选
	}
	// 这些全窗快捷键只作用于当前会话。右键别的行时仍可点击菜单，但不提示会操作另一行的键。
	current := a.showing(s)
	picked := func(label string, active bool, mods ui.Modifiers, key ui.Key) bool {
		it := m.Item(label)
		if active {
			it.Shortcut(mods, key)
		}
		return it.Chosen()
	}
	pin := locales.SessionPin()
	if a.hub.Pinned(s) {
		pin = locales.SessionUnpin()
	}
	if picked(pin, current, ui.Ctrl|ui.Alt, ui.KeyP) {
		a.togglePin(s)
	}
	if picked(locales.SessionRename(), current, ui.Ctrl|ui.Alt, ui.KeyR) {
		a.rename(s)
	}
	if m.Item(locales.SessionExport()).Chosen() {
		a.export([]hostlink.Session{s})
	}
	canCopyLink := current && a.chatVisible() && !a.hub.Off(s.Backend)
	if link := a.hub.RowLink(s); link != "" && picked(locales.SessionCopyLink(), canCopyLink, ui.Ctrl|ui.Alt, ui.KeyL) {
		c.Services().WriteClipboard(link)
		c.Toast(locales.CommonCopied())
	}
	if !a.ops.selecting() && m.Item(locales.SessionSelect()).Chosen() {
		a.enterSelection(s)
	}
	archive := locales.SessionArchive()
	if s.Archived {
		archive = locales.SessionUnarchive()
	}
	if picked(archive, current, ui.Ctrl|ui.Shift, ui.KeyA) {
		a.archive(s)
	}
	if !s.Ended && m.Item(locales.SessionEnd()).Chosen() {
		a.end([]hostlink.Session{s})
	}
	m.Separator()
	// 正在进行的也不置灰：能不能删以核心的应答为准（hub.Delete）
	if m.Item(locales.CommonDelete()).Danger().Chosen() {
		a.ops.deleting.target, a.ops.deleting.open = s, true
	}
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
	if m.Item(locales.SessionSelectAll()).Shortcut(ui.Cmd, ui.KeyA).Disabled(a.allSelected()).Chosen() {
		a.selectAll()
	}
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
	if m.Item(label).Chosen() {
		a.archiveList(chosen, archive)
		a.clearSelection()
	}
	if m.Item(locales.SessionBatchExport(n)).Chosen() {
		a.export(chosen)
	}
	if running := runningOf(chosen); len(running) > 0 && m.Item(locales.SessionBatchEnd(len(running))).Chosen() {
		a.end(running)
		a.clearSelection()
	}
	m.Separator()
	if m.Item(locales.SessionBatchDelete(n)).Shortcut(0, ui.KeyDelete).Danger().Chosen() {
		a.ops.batch.list, a.ops.batch.open = chosen, true
	}
}

func (a *App) selectionKeys(c *ui.Context) {
	if !a.ops.selecting() {
		return
	}
	c.OnWindowShortcut(0, ui.KeyDelete, func() {
		if chosen := a.chosen(); len(chosen) > 0 {
			a.ops.batch.list, a.ops.batch.open = chosen, true
		}
	})
	c.OnWindowShortcut(0, ui.KeyEscape, a.clearSelection)
}

func (a *App) selectionHeader(c *ui.Context, vis []hostlink.Session) {
	k := widget.Of(c)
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
	ui.Row(c).FillWidth().Padding(6, 10, 6, 20).Gap(4).AlignItems(ui.Center).Shrink(0).
		BorderWidth(1, 0, 1, 0).BorderColor(k.Divider).Children(func() {
		ui.Text(c, title).FontSize(widget.SizeBodyM).FontWeight(widget.WeightPageTitle).TextColor(k.Text).
			SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		allBtn := widget.ToggleIconButton(c, widget.IconTodo, allTip, all).Disabled(!canAll)
		if allBtn.Clicked() {
			a.toggleSelectAll(vis, all)
		}
		widget.IconButton(c, widget.IconClose, locales.SessionExitSelection()).OnClick(a.clearSelection)
	})
}

func (a *App) selectionActions(c *ui.Context, vis []hostlink.Session) {
	k := widget.Of(c)
	chosen := a.chosenIn(vis)
	n := len(chosen)
	enabled := n > 0
	archive := n == 0 || slices.ContainsFunc(chosen, func(s hostlink.Session) bool { return !s.Archived })
	archIcon, archLabel := widget.IconArchive, locales.SessionArchive()
	if !archive {
		archIcon, archLabel = widget.IconUnarchive, locales.SessionUnarchive()
	}
	hasRunning := slices.ContainsFunc(chosen, func(s hostlink.Session) bool { return !s.Ended })
	ui.Row(c).FillWidth().Padding(6, 8).Gap(2).AlignItems(ui.Center).Shrink(0).
		BorderWidth(1, 0, 0, 0).BorderColor(k.Divider).Children(func() {
		selectionActionButton(c, archIcon, archLabel, enabled, false, func() {
			a.archiveList(chosen, archive)
			a.clearSelection()
		})
		selectionActionButton(c, widget.IconDownload, locales.SessionExport(), enabled, false, func() {
			a.export(chosen)
		})
		selectionActionButton(c, widget.IconExit, locales.SessionEndShort(), hasRunning, false, func() {
			a.end(runningOf(chosen))
			a.clearSelection()
		})
		selectionActionButton(c, widget.IconDelete, locales.CommonDelete(), enabled, true, func() {
			a.ops.batch.list, a.ops.batch.open = chosen, true
		})
	})
}

func selectionActionButton(c *ui.Context, icon *ui.SVG, label string, enabled, danger bool, onClick func()) {
	k := widget.Of(c)
	ink := k.Text
	if danger {
		ink = k.Error
	}
	if !enabled {
		ink = k.DisabledText
	}
	b := ui.ButtonBase(c).Label(label).Disabled(!enabled).Grow(1).Width(0).MinHeight(44).Padding(5, 2).
		Justify(ui.Center).AlignItems(ui.Center)
	widget.Surface{Shape: widget.ShapeRow}.PaintSidebarInteractive(c, b)
	if enabled {
		b.OnClick(onClick)
	}
	b.Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(3).Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(ink)
			ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(ink).SingleLine().Ellipsis("…")
		})
	})
}

func (a *App) archiveToggle(c *ui.Context) {
	if a.ops.archived {
		widget.IconButtonTip(c, widget.IconBack, locales.SessionBackToAll(), 9).OnClick(func() {
			a.clearSelection()
			a.ops.archived = false
		})
		return
	}
	if n := len(a.hub.Archived(a.now(), a.currentSession())); n > 0 {
		widget.IconButtonTip(c, widget.IconArchive, locales.SessionArchivedCount(n), 9).OnClick(func() {
			a.clearSelection()
			a.ops.archived = true
		})
	}
}

func (a *App) archivedGroup(c *ui.Context, add addRow) {
	list := a.hub.Archived(a.now(), a.currentSession())
	if len(list) == 0 {
		a.ops.archived = false // 都取消归档了：当帧直接回到全部对话，不闪空提示
		a.sessionGroups(c, add)
		return
	}
	add("title", func() { sectionTitle(c, locales.SessionArchivedCount(len(list)), true) })
	for _, s := range list {
		add(hub.Key(s), func() { a.sessionRow(c, s, "", false, false) })
	}
}

func (a *App) sessionDialogs(c *ui.Context) {
	o := &a.ops
	h := a.hub
	if r := &o.renaming; r.open {
		if widget.InputDialog(c, &r.open, locales.SessionRename(), "", &r.draft, locales.SessionRenamePlaceholder(), locales.CommonOk(), strings.TrimSpace(r.draft) != "") {
			h.Rename(r.target, r.draft, a.failed(locales.SessionRenameFailed()))
		}
	}
	if d := &o.deleting; d.open {
		if widget.Alert(c, &d.open, locales.SessionDeleteTitle(), locales.SessionDeleteMessage(deleteName(d.target)),
			widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive}) == 1 {
			h.Delete([]hostlink.Session{d.target}, a.forgetDeletedDrafts, a.deleteFailed)
			a.dropFromSelection([]hostlink.Session{d.target})
		}
	}
	if b := &o.batch; b.open {
		if widget.Alert(c, &b.open, locales.SessionBatchDeleteTitle(len(b.list)), locales.SessionBatchDeleteMessage(),
			widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive}) == 1 {
			h.Delete(b.list, a.forgetDeletedDrafts, a.deleteFailed)
			a.clearSelection()
		}
	}
	if p := &o.confirming; p.open {
		if widget.Alert(c, &p.open, p.title, p.summary,
			widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: p.button, Style: widget.Destructive}) == 1 {
			p.action()
		}
		if !p.open {
			p.action = nil // 关了就放掉它拿着的会话列表
		}
	}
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
