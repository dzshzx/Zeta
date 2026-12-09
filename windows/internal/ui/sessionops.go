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

// sessionOps 是侧栏这些操作的界面状态。
type sessionOps struct {
	selected map[string]bool // 非 nil 表示处于多选模式（空 map 表示多选态下 0 选中，nil 表示非多选态）；键为 hub.Key
	anchor   string          // 上次不带 Shift 点的那个（hub.Key），Shift+点击从它选起
	archived bool            // 侧栏在看归档
	// moreOpen 是行尾「…」的菜单开着的那一行（hub.Key）：按钮平时只在悬停时出现，菜单开着时也要照建，
	// 不然鼠标一移到菜单上行就不算悬停，按钮不建，mygo 连菜单一起收掉。moreSeen 是这一帧建到了菜单开着的那一行：
	// 一帧建完没建到（菜单关了、行被搜索滤掉、侧栏收起、进了设置）就清掉 moreOpen（App.frame），免得那一行再出现时菜单自己弹开
	moreOpen string
	moreSeen bool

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

// selecting 报告侧栏是否处于多选模式（selected 非 nil）。
func (o *sessionOps) selecting() bool { return o.selected != nil }

// sessionMenu 是一行会话的右键菜单。
func (a *App) sessionMenu(c *ui.Context, m *ui.Menu, s hostlink.Session) {
	if chosen := a.chosen(); len(chosen) > 1 && a.ops.selected[hub.Key(s)] {
		a.batchMenu(m, chosen)
		return
	}
	if a.ops.selecting() {
		a.selectAllItem(m) // 多选着（哪怕只选了一个）时最上面是全选
	}
	pin := locales.SessionPin()
	if a.hub.Pinned(s) {
		pin = locales.SessionUnpin()
	}
	if m.Item(pin).Shortcut(ui.Ctrl|ui.Alt, ui.KeyP).Chosen() {
		a.togglePin(s)
	}
	if m.Item(locales.SessionRename()).Shortcut(ui.Ctrl|ui.Alt, ui.KeyR).Chosen() {
		a.rename(s)
	}
	if m.Item(locales.SessionExport()).Chosen() {
		a.export([]hostlink.Session{s})
	}
	if link := a.hub.RowLink(s); link != "" && m.Item(locales.SessionCopyLink()).Chosen() {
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
	if m.Item(archive).Shortcut(ui.Ctrl|ui.Shift, ui.KeyA).Chosen() {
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

// failed 是操作没成时弹框说一声的办法。
func (a *App) failed(title string) func(error) {
	return func(err error) { a.say(title, err.Error()) }
}

// deleteFailed 是删除没成时弹框说一声：核心答正在进行的（有一个就算）说「这个对话正在进行」。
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

// export 导出 list：中枢取来 Markdown，经 saveFile 选好地方存下。几个一起导出、存好了退出多选。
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

// enterSelection 进入多选模式并默认选中会话 s。
func (a *App) enterSelection(s hostlink.Session) {
	key := hub.Key(s)
	a.ops.selected = map[string]bool{key: true}
	a.ops.anchor = key
}

// clearSelection 退出多选并清空已选会话。
func (a *App) clearSelection() {
	a.ops.selected = nil
}

// visible 是侧栏眼前这份列表（搜索结果、归档或几组会话），按显示的先后。结果只读。
func (a *App) visible() []hostlink.Session {
	h := a.hub
	switch {
	case h.Searching():
		return h.Results(a.currentSession(), a.now())
	case a.ops.archived:
		return h.Archived(a.now(), a.currentSession())
	}
	g := h.Groups(a.now(), a.currentSession())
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

// chosenIn 按 vis 的顺序返回其中被选中的会话（vis 与侧栏行键一致，按 hub.Key 唯一）。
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

// clickRow 是点了会话 s 的那一行：Shift 从 anchor 范围选；多选态下点击或常态 Ctrl+点击切换勾选
// （常态头一回 Ctrl+点击时先把开着的会话算进去）；其余不带键点击则打开它。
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

// selectRange 选上侧栏列表里从 anchor（没有时是开着的那个，再没有时是第一个）到 key 的那一段，别的去掉。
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

// selectAll 选上侧栏眼前列着的全部会话（Ctrl+A、多选菜单与顶栏的「全选」）：搜索时是搜索结果，看归档时是归档的。
// 换掉原来的选择，不留眼前列表之外的，免得批量操作碰到看不见的。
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

// toggleSelectAll 全选或全不选当前可见列表，保持在多选态内。
func (a *App) toggleSelectAll(vis []hostlink.Session, all bool) {
	if all {
		a.ops.selected = map[string]bool{}
		return
	}
	a.selectAllIn(vis)
}

// allSelected：眼前列着的会话至少有一条有效会话且都选上了。
func (a *App) allSelected() bool {
	if len(a.ops.selected) == 0 {
		return false
	}
	total, chosen := a.selectionCounts(a.visible())
	return total > 0 && chosen == total
}

// selectionCounts 统计 vis 中有效会话总数与已被选中的数量（零分配）。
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

// dropFromSelection 在单条操作移除或归档会话后清理其选中键；若当前可见列表中已无剩余选中项，一并退出多选态。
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

// selectAllItem 是多选时右键菜单最上面的「全选」和一条分隔线；眼前列着的都选上了时灰着。
func (a *App) selectAllItem(m *ui.Menu) {
	if m.Item(locales.SessionSelectAll()).Shortcut(ui.Cmd, ui.KeyA).Disabled(a.allSelected()).Chosen() {
		a.selectAll()
	}
	m.Separator()
}

// batchMenu 是在选中的几行上右键的菜单，管选中的 chosen：全选，归档或取消归档（选中的全是归档的才是取消归档）、导出、
// 结束（其中还在运行的，有才列）、删除。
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

// selectionKeys 是多选态时的键：Delete 问删不删选中的，Esc 退出多选。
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

// selectionHeader 是多选态时列表顶部的操作条（同移动端 SelectionHeader）：左侧已选计数，右侧全选/全不选与关闭钮。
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
		ui.Text(c, title).FontSize(widget.SizeBodyM).FontWeight(widget.SemiBold).TextColor(k.Text).
			SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		allBtn := widget.ToggleIconButton(c, widget.IconTodo, allTip, all).Disabled(!canAll)
		if allBtn.Clicked() {
			a.toggleSelectAll(vis, all)
		}
		widget.IconButton(c, widget.IconClose, locales.SessionExitSelection()).OnClick(a.clearSelection)
	})
}

// selectionActions 是多选态时的底栏批量操作条（同移动端 SelectionActions）：归档/取消归档、导出、结束、删除。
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

// selectionActionButton 是多选底栏的一项等宽竖排操作钮（图标 + 短字）。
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
	widget.Surface{Shape: widget.ShapeRow}.PaintInteractive(c, b)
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

// selectionCheck 是多选态会话行尾的圆形勾选指示器（跟随整行点击切换）。
func selectionCheck(c *ui.Context, checked bool) {
	k := widget.Of(c)
	box := ui.Box(c).Size(18, 18).Radius(9).Shrink(0).Center()
	if checked {
		box.Background(k.Primary).Children(func() {
			ui.Icon(c, widget.IconOK).Size(12, 12).TextColor(k.OnPrimary)
		})
		return
	}
	box.Border(1.5, k.Quaternary)
}

// archiveToggle 是侧栏底部归档的入口（同手机版 ArchiveToggle）：看归档时是返回全部对话，有归档的会话时是进归档，都没有时不显示。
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

// archivedGroup 是看归档时的列表：一组「已归档 · N」，照常按手动顺序排。
func (a *App) archivedGroup(c *ui.Context, add addRow) {
	list := a.hub.Archived(a.now(), a.currentSession())
	if len(list) == 0 {
		a.ops.archived = false // 都取消归档了：当帧直接回到全部对话，不闪空提示
		a.sessionGroups(c, add)
		return
	}
	add("title", func() { sectionTitle(c, locales.SessionArchivedCount(len(list)), true) })
	for _, s := range list {
		add(hub.Key(s), func() { a.sessionRow(c, s, "", false) })
	}
}

// sessionDialogs 是这些操作的对话框：重命名、删除一个、删除几个。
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

// end 结束 list 里的对话（右键菜单的「结束对话」）：判定、确认文案与执行均由中枢统一处理。
func (a *App) end(list []hostlink.Session) {
	failed := a.failed(locales.SessionEndFailed())
	if cf := a.hub.RequestEndSessions(list, false, i18n.Locale(), failed); cf != nil {
		a.confirm(cf.Title, cf.Summary, cf.Button, func() {
			a.hub.RequestEndSessions(list, true, i18n.Locale(), failed)
		})
	}
}

// archiveList 归档或取消归档 list：确认判定、确认文案与归档前停进程编排均由中枢统一处理。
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

// confirm 打开先问再做的确认框，确认后做 action。
func (a *App) confirm(title, summary, button string, action func()) {
	p := &a.ops.confirming
	p.title, p.summary, p.button, p.action, p.open = title, summary, button, action, true
}

// deleteName 是删除确认框里这个对话的名字：标题或首句，最多 60 字。
func deleteName(s hostlink.Session) string {
	name := []rune(chatpage.RowTitle(s))
	return string(name[:min(60, len(name))])
}

// togglePin 置顶或取消置顶 s（右键菜单、Ctrl+Alt+P）。
func (a *App) togglePin(s hostlink.Session) {
	failed := locales.SessionPinFailed()
	if a.hub.Pinned(s) {
		failed = locales.SessionUnpinFailed()
	}
	a.hub.TogglePin(s, a.failed(failed))
}

// rename 弹出给 s 改名的对话框（右键菜单、Ctrl+Alt+R）：先填着现在的标题，没有标题时是第一句话的前 40 字。
func (a *App) rename(s hostlink.Session) {
	r := &a.ops.renaming
	r.target, r.draft, r.open = s, chatpage.RowTitle(s), true
	if s.Title == "" {
		first := []rune(hub.SessionLabel(s, i18n.Locale()))
		r.draft = string(first[:min(40, len(first))])
	}
}

// archive 归档或取消归档 s（右键菜单、Ctrl+Shift+A）。
func (a *App) archive(s hostlink.Session) {
	a.archiveList([]hostlink.Session{s}, !s.Archived)
}
