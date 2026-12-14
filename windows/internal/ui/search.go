package ui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) searchField() {
	l := &a.layout
	ui.Show(viewstate.Bind(func() bool { return l.panel == nil && (l.searchOpen || a.query != "") }), func() {
		ui.Row().Style(style.Width(style.Fill)).Children(func() {
			in := widget.SearchField(&a.query, locales.ShortcutSearch(), a.syncSidebarQuery)
			ui.Watch(viewstate.Changes(), func(_, _ uint64) {
				if l.searchFocus {
					l.searchFocus = false
					in.Focus()
					in.SetTextSelection(0, utf8.RuneCountInString(a.query))
				}
			})
			in.OnFocus(func(focused bool) {
				l.searchActive = focused
				if !focused {
					l.searchCursor = ""
					if a.query == "" && l.panel == nil {
						l.searchOpen = false
						l.searchReturn = nil
					}
				}
				viewstate.Refresh()
			})
			in.OnTextKey(func(key ui.TextKey) bool {
				if a.searchKey(key) {
					viewstate.Refresh()
					return true
				}
				return false
			})
			in.OnShortcut(0, ui.KeyEscape, viewstate.Action(func() {
				back := l.searchReturn
				a.clearSearch()
				a.clearSelection()
				if back != nil {
					back()
				}
			}))
		})
	}, func() {
		widget.NavItem(widget.IconSearch, locales.ShortcutSearch(), "Ctrl+K", false).KeepFocus().OnClick(viewstate.Action(a.focusSearch))
	})
}

// 侧栏开始构建时和输入框编辑后都要同步，独立面板只借用中枢搜索。
func (a *App) syncSidebarQuery() {
	if a.layout.panel != nil || a.query == a.hub.Query() {
		return
	}
	a.layout.searchCursor = ""
	a.hub.SetQuery(a.query)
	a.clearSelection()
}

func (a *App) clearSearch() {
	// 只有退出侧栏筛选才回到列表顶部。面板中临时输入的词不改变滚动位置。
	if strings.TrimSpace(a.query) != "" && a.sideList != nil {
		a.sideList.ScrollTo(0, style.Start)
	}
	a.query = ""
	a.layout.searchCursor = ""
	a.layout.searchOpen, a.layout.searchActive = false, false
	a.layout.searchReturn = nil
	a.layout.searchFocus = false
	a.hub.SetQuery("")
}

// 方向键只在搜索框内移动候选项。输入法组字期间的按键由文本框处理。
func (a *App) searchKey(key ui.TextKey) bool {
	if key.Mods != 0 || (key.Key != ui.KeyUp && key.Key != ui.KeyDown && key.Key != ui.KeyEnter) {
		return false
	}
	if key.Text() != a.hub.Query() || !a.hub.Searching() || a.ops.selecting() {
		return false
	}
	results := a.visible()
	if len(results) == 0 {
		a.layout.searchCursor = ""
		return true
	}
	i := slices.IndexFunc(results, func(s hostlink.Session) bool { return hub.Key(s) == a.layout.searchCursor })
	if key.Key == ui.KeyEnter {
		if i >= 0 {
			key.SetText("")
			a.openSession(results[i])
		}
		return true
	}
	if key.Key == ui.KeyDown {
		i = (i + 1) % len(results)
	} else {
		i = (max(i, 0) + len(results) - 1) % len(results)
	}
	a.layout.searchCursor = hub.Key(results[i])
	return true
}

func (a *App) searchResults(add addRow) {
	h := a.hub
	results := h.Results(a.currentSession(), a.now())
	progress := h.SearchProgress()
	if len(results) == 0 {
		a.layout.searchCursor = ""
		text := locales.SearchNoMatch()
		if progress == hub.SearchRunning {
			text = locales.SearchSearching()
		}
		add(sideRow{key: "message", text: text})
		return
	}
	if l := &a.layout; l.searchActive && !a.ops.selecting() {
		i := slices.IndexFunc(results, func(s hostlink.Session) bool { return hub.Key(s) == l.searchCursor })
		if i < 0 {
			i = 0
			l.searchCursor = hub.Key(results[i])
			if a.sideList != nil {
				a.sideList.ScrollTo(0, style.Start)
			}
		} else if i != l.searchIndex && a.sideList != nil {
			a.sideList.Reveal(i+1, 0, 54) // 第 0 行是搜索结果标题
		}
		l.searchIndex = i
	}
	add(sideRow{key: "title", text: locales.SearchResults()})
	for _, s := range results {
		add(sideRow{key: hub.Key(s), session: s, text: h.Snippet(s)})
	}
	if text := searchFooter(progress); text != "" {
		add(sideRow{key: "footer", text: text})
	}
}

func searchFooter(p hub.SearchProgress) string {
	switch p {
	case hub.SearchRunning:
		return locales.SearchContentRunning()
	case hub.SearchPartial:
		return locales.SearchPartial()
	case hub.SearchFailed:
		return locales.SearchContentFailed()
	}
	return ""
}

func highlighted(text, needle string, size float32, weight int, color style.Color) ui.Element {
	k := widget.Of()
	var spans []ui.Span
	for _, part := range matches(text, needle) {
		ink, w := color, weight
		if part.hit {
			ink, w = k.PrimaryText, widget.WeightLabel
		}
		spans = append(spans, ui.Span{Text: part.text, Style: style.Of(style.FontSize(size), style.FontWeight(style.Weight(w)), style.TextColor(ink))})
	}
	return ui.Spans(spans).Label(text)
}

type textPart struct {
	text string
	hit  bool
}

func matches(text, needle string) []textPart {
	if needle == "" {
		return []textPart{{text: text}}
	}
	lower, low := []rune(strings.ToLower(text)), []rune(strings.ToLower(needle))
	runes := []rune(text)
	if len(lower) != len(runes) { // 大小写换了字数的（极少见）：不标
		return []textPart{{text: text}}
	}
	var parts []textPart
	from := 0
	for i := 0; i+len(low) <= len(lower); {
		if string(lower[i:i+len(low)]) != string(low) {
			i++
			continue
		}
		if i > from {
			parts = append(parts, textPart{text: string(runes[from:i])})
		}
		parts = append(parts, textPart{text: string(runes[i : i+len(low)]), hit: true})
		i += len(low)
		from = i
	}
	if from < len(runes) {
		parts = append(parts, textPart{text: string(runes[from:])})
	}
	return parts
}

func statusText(st hub.Status) string {
	switch st.Activity {
	case hub.Waiting:
		return locales.SearchStatusWaiting()
	case hub.Answering:
		return locales.SearchStatusAnswering()
	case hub.Background:
		return locales.SearchStatusBackground(st.Tasks)
	case hub.Unread:
		return locales.SearchStatusUnread()
	case hub.Idle:
		return locales.SearchStatusIdle()
	}
	return ""
}

func statusColor(k *widget.Colors, a hub.Activity) style.Color {
	switch a {
	case hub.Waiting:
		return widget.StatusColor(k, widget.StatusWarning)
	case hub.Answering, hub.Background:
		return widget.StatusColor(k, widget.StatusRunning)
	case hub.Unread:
		return widget.StatusColor(k, widget.StatusSuccess)
	}
	return widget.StatusColor(k, widget.StatusNeutral)
}

func statusLabel(st hub.Status) {
	statusMark(st, widget.SpinnerSM)
}

func statusMark(st hub.Status, size float32) {
	k := widget.Of()
	color := statusColor(k, st.Activity)
	label := statusText(st)
	if st.Activity == hub.Answering {
		widget.SpinnerColored(color).Style(style.Width(size), style.Height(size)).Label(label)
		return
	}
	checkInk := k.OnPrimary
	ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Label(label).
		Draw(func(p *ui.Painter, r ui.Rect) { drawMark(p, r, st.Activity, color, checkInk) })
}

const (
	markGrid   = 12
	markStroke = 1.4
)

func drawMark(p *ui.Painter, r ui.Rect, a hub.Activity, color, checkInk style.Color) {
	dim := min(r.W, r.H)
	unit := dim / markGrid
	stroke := markStroke * unit
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	radius := (dim - stroke) / 2
	ring := func() { p.StrokePath(new(ui.Path).Circle(cx, cy, radius), stroke, color) }
	bar := func(x1, y1, x2, y2 float32) {
		p.StrokePath(new(ui.Path).MoveTo(cx+x1*unit, cy+y1*unit).LineTo(cx+x2*unit, cy+y2*unit), stroke, color)
	}
	switch a {
	case hub.Unread:
		p.FillPath(new(ui.Path).Circle(cx, cy, dim/2), color)
		check := new(ui.Path).
			MoveTo(cx-2.5*unit, cy+0.1*unit).
			LineTo(cx-0.8*unit, cy+1.8*unit).
			LineTo(cx+2.6*unit, cy-1.6*unit)
		p.StrokePath(check, stroke, checkInk)
	case hub.Waiting:
		ring()
		bar(0, -2.6, 0, 0.4)
		p.FillPath(new(ui.Path).Circle(cx, cy+2.6*unit, stroke/2), color)
	case hub.Background:
		ring()
		bar(0, -2.8, 0, 0)
		bar(0, 0, 2.2, 0)
	case hub.Idle:
		ring()
	}
}
