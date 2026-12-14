package ui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func (a *App) searchField(c *ui.Context) {
	if a.layout.panel != nil || !a.layout.searchOpen && a.query == "" {
		widget.NavItem(c, widget.IconSearch, locales.ShortcutSearch(), "Ctrl+K", false).KeepFocus().OnClick(a.focusSearch)
		return
	}
	var in ui.Element
	ui.Row(c.Key("search")).FillWidth().Children(func() {
		in = widget.SearchField(c, &a.query, locales.ShortcutSearch())
	})
	if a.layout.searchFocus {
		if !in.Focused() && a.layout.searchReturn == nil && a.chatVisible() {
			a.layout.searchReturn = a.chat.InputReturn()
		}
		in.Focus().SetTextSelection(0, utf8.RuneCountInString(a.query))
		a.layout.searchFocus = false
	} else if !in.Focused() && a.query == "" {
		a.layout.searchOpen = false
		a.layout.searchReturn = nil
	}
	if !in.Focused() || a.ops.selecting() || a.query == "" {
		a.layout.searchCursor = ""
	} else {
		a.layout.searchActive = true
		in.OnTextKey(a.searchKey)
	}
	in.OnShortcut(0, ui.KeyEscape, func() {
		if back := a.layout.searchReturn; back != nil {
			back()
		}
		a.clearSearch()
		a.clearSelection()
	})
	a.syncSidebarQuery()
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
	if strings.TrimSpace(a.query) != "" {
		a.sideList.ScrollTo(0, ui.Start)
	}
	a.query = ""
	a.layout.searchCursor = ""
	a.layout.searchOpen = false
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

func (a *App) searchResults(c *ui.Context, add addRow) {
	h := a.hub
	results := h.Results(a.currentSession(), a.now())
	progress := h.SearchProgress()
	if len(results) == 0 {
		a.layout.searchCursor = ""
		text := locales.SearchNoMatch()
		if progress == hub.SearchRunning {
			text = locales.SearchSearching()
		}
		add("message", func() { paneMessage(c, text) })
		return
	}
	if l := &a.layout; l.searchActive {
		i := slices.IndexFunc(results, func(s hostlink.Session) bool { return hub.Key(s) == l.searchCursor })
		if i < 0 {
			i = 0
			l.searchCursor = hub.Key(results[i])
			a.sideList.ScrollTo(0, ui.Start)
		} else if i != l.searchIndex {
			a.sideList.ScrollIntoView(i + 1) // 第 0 行是搜索结果标题
		}
		l.searchIndex = i
	}
	add("title", func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(sectionTopPadding(true), 20, 4, 20).Children(func() {
			widget.SectionHeading(c, locales.SearchResults())
			ui.Spacer(c)
			if a.layout.searchCursor != "" {
				k := widget.Of(c)
				ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
					ui.Icon(c, widget.IconArrowUp).Size(13, 13).TextColor(k.Tertiary)
					ui.Icon(c, widget.IconArrowDown).Size(13, 13).TextColor(k.Tertiary)
					ui.Text(c, "Enter").FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine()
				})
			}
		})
	})
	for _, s := range results {
		add(hub.Key(s), func() { a.sessionRow(c, s, h.Snippet(s), false, false) })
	}
	if text := searchFooter(progress); text != "" {
		add("footer", func() {
			ui.Text(c, text).FontSize(widget.SizeBodyXS).TextColor(widget.Of(c).Secondary).FillWidth().Padding(12, 20)
		})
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

func highlighted(c *ui.Context, text, needle string, size float32, weight int, color ui.Color) ui.Element {
	k := widget.Of(c)
	var spans []ui.Span
	for _, part := range matches(text, needle) {
		span := ui.Span{Text: part.text, Size: size, Weight: weight, Color: color}
		if part.hit {
			span.Color, span.Weight = k.PrimaryText, widget.WeightLabel
		}
		spans = append(spans, span)
	}
	return ui.RichText(c, spans...).Label(text)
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

func statusColor(k *widget.Colors, a hub.Activity) ui.Color {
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

func statusLabel(c *ui.Context, st hub.Status) {
	statusMark(c, st, widget.SpinnerSM)
}

func statusMark(c *ui.Context, st hub.Status, size float32) {
	k := widget.Of(c)
	color := statusColor(k, st.Activity)
	label := statusText(st)
	if st.Activity == hub.Answering {
		widget.SpinnerColored(c, color).Size(size, size).Label(label)
		return
	}
	checkInk := k.OnPrimary
	ui.Box(c).Size(size, size).Shrink(0).Label(label).
		Draw(func(p *ui.Painter, r ui.Rect) { drawMark(p, r, st.Activity, color, checkInk) })
}

const (
	markGrid   = 12
	markStroke = 1.4
)

func drawMark(p *ui.Painter, r ui.Rect, a hub.Activity, color, checkInk ui.Color) {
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
