package chatpage

import (
	"strconv"
	"unicode/utf8"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 对话内查找的查找栏（同手机版的 ChatFindBar）：Ctrl+F 在对话区右上角打开。搜索胶囊后面是「第几个/共几个」和上一个、
// 下一个、关闭；下面一行说明查的范围。查的是整个对话：打开时把还没载入的更早记录一次载完（conv.earlier 带 rest），
// 载不下去时只查载入了的，说明原因。回车跳到下一个，Shift+回车上一个，Esc 关掉。命中的高亮和跳转在 chatview（find.go）。

type findBar struct {
	open  bool
	input string
	// focus：下一帧把焦点放进输入框（刚打开、又按了 Ctrl+F）。
	focus     bool
	fromDraft bool
	caret     inputCaret
	// asked：已经要过一次载完更早的记录（核心读完才回话，那时更早的已经推来了）。在载、没载成的原因记在 chatPane.earlier。
	asked bool
}

func (a *Page) findShortcuts(c *ui.Context, p *chatPane) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyF, p.openFind)
	if p.find.open {
		c.OnWindowShortcut(0, ui.KeyEscape, p.closeFind)
	}
}

// HasOutline 报告当前页面是否有多轮可以跳转的问题。
func (a *Page) HasOutline() bool {
	return a.pane != nil && a.pane.list.HasOutline() && !a.pane.editorExpanded
}

// OpenOutline 打开当前对话的提纲。
func (a *Page) OpenOutline() {
	if a.HasOutline() {
		a.pane.list.OpenOutline()
	}
}

// OpenFind 把焦点交给当前对话内的查找框。
func (a *Page) OpenFind() {
	if p := a.pane; p != nil {
		p.openFind()
	}
}

func (p *chatPane) openFind() { p.find.open, p.find.focus = true, true }

func (p *chatPane) closeFind() {
	if p.find.fromDraft {
		p.caret.restore()
	}
	p.find = findBar{}
	p.list.SetFind("")
}

func (a *Page) findBar(c *ui.Context, p *chatPane) {
	f := &p.find
	p.list.SetFind(f.input)
	// 还有没载入的更早记录时一次载完（同 ChatScreen.kt 的 LoadEarlierWhileFinding）
	if !f.asked && p.state.Earlier > 0 && p.src.Conv != nil {
		f.asked = a.loadEarlier(p, true)
	}
	k := widget.Of(c)
	index, count := p.list.FindCount()
	left := p.state.Earlier
	w := float32(400)
	if availW := a.chatStreamWidth(c, p); availW > 40 {
		w = min(w, availW-40)
	}
	box := ui.Column(c.Key("find")).Absolute().Top(4).Right(20).Width(w).Gap(4).Padding(6, 6, 6, 6).Clip()
	widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(box), k)
	box.Children(func() {
		ui.Row(c).FillWidth().Gap(2).AlignItems(ui.Center).Children(func() {
			in := widget.SearchField(c, &f.input, locales.FindPlaceholder()).OnTextKey(func(tk ui.TextKey) bool {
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
				return true
			})
			if f.focus {
				f.fromDraft = f.fromDraft || p.caret.focused
				in.Focus().SetTextSelection(0, utf8.RuneCountInString(f.input))
				f.focus = false
			}
			f.caret.track(in)
			if p.list.FindQuery() != "" {
				color := k.Secondary
				if count == 0 {
					color = k.Tertiary
				}
				ui.Text(c, matchCount(index, count, left, clientlocales.ErrorText(p.earlier.failed))).FontSize(widget.SizeBodyS).TextColor(color).SingleLine().
					Margin(0, 2, 0, 8).Shrink(0)
			}
			widget.FlatButtonTip(c, widget.IconChevronUp, locales.FindPrevious(), widget.FlatMD, widget.FlatIconMD, 7).Disabled(count == 0).OnClick(func() { p.list.FindStep(-1) })
			widget.FlatButtonTip(c, widget.IconChevronDown, locales.FindNext(), widget.FlatMD, widget.FlatIconMD, 7).Disabled(count == 0).OnClick(func() { p.list.FindStep(1) })
			widget.FlatButtonTip(c, widget.IconClose, locales.FindClose(), widget.FlatMD, widget.FlatIconMD, 7).OnClick(p.closeFind)
		})
		ui.Text(c, findScope(left, clientlocales.ErrorText(p.earlier.failed))).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(0, 10)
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
