package chatpage

import (
	"strconv"
	"unicode/utf8"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 对话内查找的查找栏（同手机版的 ChatFindBar）：Ctrl+F 打开，查找时顶替输入栏。搜索胶囊后面是「第几个/共几个」和上一个、
// 下一个、关闭；下面一行说明查的范围。查的是整个对话：打开时把还没载入的更早记录一次载完（conv.earlier 带 rest），
// 载不下去时只查载入了的，说明原因。回车跳到下一个，Shift+回车上一个，Esc 关掉。命中的高亮和跳转在 chatview（find.go）。

type findBar struct {
	open      bool
	input     string
	field     *ui.TextInputElement
	fromDraft bool
	// asked：已经要过一次载完更早的记录（核心读完才回话，那时更早的已经推来了）。在载、没载成的原因记在 chatPane.earlier。
	asked bool
}

func (a *Page) findShortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyF, viewstate.Action(a.OpenFind))
}

// HasOutline 报告当前页面是否有多轮可以跳转的问题。
func (a *Page) HasOutline() bool {
	return a.pane != nil && a.pane.list.HasOutline() && !a.pane.editorExpanded
}

// OpenOutline 打开当前对话的提纲。
func (a *Page) OpenOutline() {
	if a.HasOutline() {
		a.revealTranscript(a.pane)
		a.pane.list.OpenOutline()
	}
}

// OpenFind 把焦点交给当前对话内的查找框。
func (a *Page) OpenFind() {
	if p := a.pane; p != nil {
		a.revealTranscript(p)
		p.openFind()
	}
}

func (a *Page) revealTranscript(p *chatPane) {
	p.ws.dismissSummary()
	if !a.workspaceFull(p) {
		return
	}
	if a.canSplitWorkspace() {
		a.workspaceExpand(p)
	} else {
		a.workspaceToggle(p)
	}
}

func (p *chatPane) openFind() {
	if !p.find.open {
		p.find.fromDraft = p.input.field.Valid() && p.input.field.Focused() || p.editorExpanded
	}
	p.editorExpanded = false
	p.find.open = true
	if f := p.find.field; f != nil && f.Valid() {
		f.Focus()
		f.SetTextSelection(0, utf8.RuneCountInString(p.find.input))
	}
}

func (p *chatPane) closeFind() {
	if p.find.fromDraft {
		p.focusInput()
	}
	p.find = findBar{}
	p.list.SetFind("")
}

func (a *Page) findBar(p *chatPane) {
	f := &p.find
	syncFind := func() {
		p.list.SetFind(f.input)
		if !f.asked && p.state.Earlier > 0 && p.src.Conv != nil {
			f.asked = a.loadEarlier(p, true)
		}
	}
	ui.Watch(viewstate.Bind(func() int { return p.state.Earlier }), func(int, int) { syncFind() })
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(p.closeFind))
	k := widget.Of()
	width := viewstate.Bind(func() s.Length {
		if w := a.chatStreamWidth(p); w > 40 {
			return s.Px(min(400, w-40))
		}
		return s.Px(400)
	})
	box := ui.Column().Key("find").Style(s.Position(s.Absolute), s.Top(10), s.Right(20), s.Width(width), s.Gap(6), s.Padding(6, 6, 8, 6), s.Overflow(s.Clip))
	widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(box), k)
	box.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(2), s.Align(s.Center)).Children(func() {
			in := widget.SearchField(&f.input, locales.FindPlaceholder(), syncFind).OnTextKey(func(tk ui.TextKey) bool {
				switch {
				case tk.Key == ui.KeyEnter && tk.Mods == 0:
					p.list.FindStep(1)
				case tk.Key == ui.KeyEnter && tk.Mods == ui.Shift:
					p.list.FindStep(-1)
				case tk.Key == ui.KeyEscape:
					p.closeFind()
				default:
					return false
				}
				viewstate.Refresh()
				return true
			})
			in.AutoFocus()
			f.field = in
			ui.Show(viewstate.Bind(func() bool { return p.list.FindQuery() != "" }), func() {
				ui.Text(viewstate.Bind(func() string {
					i, n := p.list.FindCount()
					return matchCount(i, n, p.state.Earlier, clientlocales.ErrorText(p.earlier.failed))
				})).Style(s.FontSize(widget.SizeBodyS), s.TextColor(viewstate.Bind(func() s.Color {
					if _, n := p.list.FindCount(); n == 0 {
						return k.Tertiary
					}
					return k.Secondary
				})), s.SingleLine(true), s.Margin(0, 2, 0, 8), s.NoShrink(true))
			})
			none := viewstate.Bind(func() bool { _, n := p.list.FindCount(); return n == 0 })
			widget.FlatButtonTip(widget.IconChevronUp, locales.FindPrevious(), widget.FlatMD, 7).Disabled(none).OnClick(viewstate.Action(func() { p.list.FindStep(-1) }))
			widget.FlatButtonTip(widget.IconChevronDown, locales.FindNext(), widget.FlatMD, 7).Disabled(none).OnClick(viewstate.Action(func() { p.list.FindStep(1) }))
			widget.FlatButtonTip(widget.IconClose, locales.FindClose(), widget.FlatMD, 7).OnClick(viewstate.Action(p.closeFind))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(k.Divider))
		ui.Text(viewstate.Bind(func() string { return findScope(p.state.Earlier, clientlocales.ErrorText(p.earlier.failed)) })).Style(s.FontSize(widget.SizeBodyXS), s.LineHeight(1.35), s.TextColor(k.Secondary), s.Padding(0, 8))
	})
}

func matchCount(index, count, left int, failed string) string {
	switch {
	case count > 0:
		return strconv.Itoa(index+1) + "/" + strconv.Itoa(count)
	case left > 0 && failed == "":
		return locales.FindSearching()
	}
	return locales.FindNoResults()
}

func findScope(left int, failed string) string {
	switch {
	case failed != "" && left > 0:
		return locales.FindScopeFailed(failed, left)
	case left > 0:
		return locales.FindScopeLoading(left)
	}
	return locales.FindScope()
}
