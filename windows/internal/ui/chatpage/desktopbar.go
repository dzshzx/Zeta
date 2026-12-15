package chatpage

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// DesktopBack 让窗口的后退键先逐层离开当前对话的子页。
func (a *Page) DesktopBack() {
	if p := a.pane; p != nil {
		a.back(p)
	}
}

// DesktopDraftMenu 与输入框的快捷键共用草稿、选区、剪贴板格式和撤销历史。
// 在子代理、搜索等其他输入框里编辑时，不把操作送给主对话。
func (a *Page) DesktopDraftMenu(m *widget.Menu) bool {
	p := a.pane
	if p == nil || p.src.Conv == nil || p.src.CwdProblem != nil || !p.input.field.Valid() || !p.input.field.Focused() {
		return false
	}
	d := &p.input.doc
	start, end := selected(d)
	item := func(label, keys string, enabled bool, run func()) {
		m.Add(widget.Entry{Label: label, Shortcut: keys, Disabled: !enabled}).OnClick(viewstate.Action(func() {
			if a.pane != p || !p.input.field.Valid() {
				return
			}
			p.focusInput()
			run()
			p.syncDraft()
		}))
	}
	item(locales.DesktopUndo(), "Ctrl+Z", d.CanUndo(), d.Undo)
	item(locales.DesktopRedo(), "Ctrl+Y", d.CanRedo(), d.Redo)
	m.Separator()
	clipboard := ui.Current().Clipboard()
	item(locales.DesktopCut(), "Ctrl+X", start != end, func() { a.draftCommand(p, clipboard, "cut") })
	item(locales.CommonCopy(), "Ctrl+C", start != end, func() { a.draftCommand(p, clipboard, "copy") })
	item(locales.DesktopPaste(), "Ctrl+V", true, func() { a.draftCommand(p, clipboard, "paste") })
	item(locales.SessionSelectAll(), "Ctrl+A", d.Text().Len() > 0, func() { d.SetSelection(0, d.Text().Len()) })
	return true
}

func (a *Page) DesktopViewMenu(m *widget.Menu) {
	p := a.pane
	if p == nil || p.src.Conv == nil || a.hub.Off(p.src.Backend) {
		return
	}
	if a.inspectorAvailable(p) {
		w := &p.ws
		visible := a.showInspectorRail(p) || w.popup != nil && w.popup.Peek()
		m.Add(widget.Entry{Label: locales.WsSummary(), On: visible}).OnClick(viewstate.Action(func() {
			if a.summaryMode(p) == summaryOverlay {
				if w.popup != nil {
					w.popup.Set(!w.popup.Peek())
				}
			} else {
				a.pinSummary(!a.hub.Settings().SummaryPinned())
			}
		}))
	}
	m.Add(widget.Entry{Label: locales.WsTabToggle(), On: p.ws.visible(), Shortcut: "Ctrl+Alt+B"}).OnClick(viewstate.Action(func() { a.workspaceLaunch(p) }))
}
