package ui

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) searchDialog() {
	ui.DynamicOn(viewstate.Bind(func() *searchPanel { return a.layout.panel }), func(p *searchPanel) {
		if p == nil {
			return
		}
		open := true
		widget.WideDialog(&open, 660, func() {
			c := ui.Current()
			small := func() bool { return c.Size().Get().Height < 390 }
			p.input(a, small)
			p.tabs(a)
			ui.Divider().Style(s.NoShrink(true))
			ui.DynamicOn(small, func(short bool) {
				p.showResults(a, short)
				if !short {
					p.footer(a)
				}
			})
		}, func() { a.cancelPanel(p) })
	})
}

func (p *searchPanel) input(a *App, small func() bool) {
	k := widget.Of()
	ui.Row().Style(s.Padding(12, 16, 12, 20), s.When(small, s.Padding(5, 16, 5, 20)), s.Gap(12), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ui.Icon(widget.IconSearch).Style(s.Width(20), s.Height(20), s.TextColor(k.Secondary))
		query := ui.NewSignal(a.query)
		in := ui.TextInputBase(query).Placeholder(locales.SearchUnified()).OnChange(viewstate.Action(func() {
			a.query = query.Peek()
		})).OnTextKey(func(k ui.TextKey) bool {
			if !a.panelKey(p, k) {
				return false
			}
			if k.Key == ui.KeyEnter {
				viewstate.Refresh()
			}
			return true
		})
		in.Label(locales.ShortcutSearch()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(widget.SizeHeadlineXS), s.Height(32), s.TextColor(k.Text), s.PlaceholderColor(k.Tertiary), widget.TextCursor()).FocusRing(false)
		selectAll := func() { in.Focus(); in.SetTextSelection(0, utf8.RuneCountInString(query.Peek())) }
		ui.Shortcut(ui.Cmd, ui.KeyK, selectAll)
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyP, selectAll)
		selectAll()
		widget.IconButton(widget.IconClose, locales.CommonClose()).KeepFocus().OnClick(viewstate.Action(func() { a.cancelPanel(p) }))
	})
}

func (p *searchPanel) tabs(a *App) {
	c := ui.Current()
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 14, 8, 14), s.NoShrink(true)).Children(func() {
		ui.DynamicOn(viewstate.Bind(func() searchScope { return p.scope }), func(current searchScope) {
			for i, title := range []string{locales.SearchAll(), locales.SearchChats(), locales.SearchActions()} {
				scope := searchScope(i)
				widget.FilterChip(title, current == scope).KeepFocus().OnClick(viewstate.Action(func() {
					p.scope = scope
					p.index.Set(-1)
				}))
			}
		})
		ui.Show(viewstate.Bind(func() bool { return p.scope != searchActions && strings.TrimSpace(a.query) != "" }), func() {
			ui.Spacer()
			keep := viewstate.Action(func() { a.keepResults(p) })
			ui.Show(func() bool { return c.Size().Get().Width < 375 }, func() {
				widget.IconButton(widget.IconSidebar, locales.SearchToSidebar()).KeepFocus().OnClick(keep)
			}, func() {
				widget.TextButton(locales.SearchToSidebar()).KeepFocus().OnClick(keep)
			})
		})
	})
}

func (p *searchPanel) showResults(a *App, small bool) {
	k := widget.Of()
	ui.Show(viewstate.Bind(func() bool { return len(p.entries) == 0 }), func() {
		ui.Column().Style(widget.ScrollBounds(), s.Height(116), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(viewstate.Bind(func() string {
				if a.hub.SearchProgress() == hub.SearchRunning {
					return locales.SearchSearching()
				}
				if p.scope == searchActions {
					return locales.SearchNoActions()
				}
				return locales.SearchNoMatch()
			})).Style(s.FontSize(widget.SizeBodyM), s.TextColor(k.Secondary))
		})
	}, func() {
		top, bottom := float32(6), float32(8)
		if small {
			top, bottom = 2, 4
		}
		height := viewstate.Bind(func() s.Length {
			const limit = 430
			total := top + bottom
			for _, e := range p.entries {
				total += e.rowHeight(small)
				if total >= limit {
					return s.Px(limit)
				}
			}
			return s.Px(total)
		})
		list := ui.List(viewstate.Bind(func() []searchEntry { return p.entries }), func(e searchEntry) string { return e.key }, func(e searchEntry, row ui.ListRow) {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				if !small && e.section != "" {
					ui.Row().Style(s.Height(32), s.Padding(0, 12), s.Align(s.Center)).Children(func() { widget.SectionHeading(e.section) })
				}
				p.option(a, e, row, small)
			})
		})
		list.Role(ui.RoleListBox).Label(locales.SearchResults()).Style(widget.ScrollBounds(), s.Height(height), s.Padding(top, 8, bottom, 8))
		ui.Watch(p.index.Get, func(i, _ int) {
			if i >= 0 && i < len(p.entries) {
				list.Reveal(i, 0, p.entries[i].rowHeight(small))
			}
		})
		var lastQuery string
		var hasLastQuery bool
		ui.Watch(viewstate.Bind(func() string { return p.query }), func(q, _ string) {
			if !hasLastQuery {
				lastQuery, hasLastQuery = q, true
				return
			}
			if q != lastQuery {
				lastQuery = q
				list.ScrollTo(0, s.Start)
			}
		})
	})
}

func (e searchEntry) rowHeight(small bool) float32 {
	h := e.height(small)
	if !small && e.section != "" {
		h += 32
	}
	return h
}

func (e searchEntry) height(small bool) float32 {
	if e.session == nil {
		return 40
	}
	if small {
		return 42
	}
	return 57
}

func (p *searchPanel) option(a *App, e searchEntry, row ui.ListRow, small bool) {
	k := widget.Of()
	selected := func() bool { return p.index.Get() == row.Index() }
	type result struct{ title, hint, detail, needle string }
	ui.DynamicOn(viewstate.Bind(func() result {
		title, hint, detail := e.action.title, e.action.hint, ""
		if s := e.session; s != nil {
			title = chatpage.RowTitle(*s)
			detail = a.hub.Snippet(*s)
			if detail == "" {
				detail = a.place(*s, true)
				if !a.hub.AllHosts() {
					detail += "  ·  " + a.hub.Name(s.Backend)
				}
			}
			if s.Updated > 0 {
				hint = ago(time.UnixMilli(s.Updated), a.now())
			}
		}

		return result{title, hint, detail, strings.TrimSpace(p.query)}
	}), func(r result) {
		row := ui.ButtonBase().KeepFocus().Label(r.title).Description(r.detail).
			Style(s.Width(s.Fill), s.Height(e.height(small)), s.Padding(0, 12), s.Gap(12), s.Align(s.Center)).
			OnClick(viewstate.Action(func() { a.runResult(p, e) }))
		if item := e.session; item != nil && item.Cwd != "" {
			row.Tooltip(r.title + "\n" + item.Cwd)
		}
		widget.OptionRow(row, selected).Children(func() {
			if item := e.session; item != nil {
				harnessMark(item.Harness, chatpage.Harness(a.hub, item.Backend, item.Harness).Names.Title, item.Ended)
			} else {
				ui.Icon(e.action.icon).Style(s.Width(18), s.Height(18), s.NoShrink(true), s.TextColor(k.Text))
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				highlighted(r.title, r.needle, widget.SizeBodyM, widget.WeightAction, k.Text).Style(s.When(selected, s.FontWeight(s.Weight(widget.WeightSelected))), s.SingleLine(true), s.Ellipsis("…"), s.Width(s.Fill))
				if r.detail != "" {
					highlighted(r.detail, r.needle, widget.SizeBodyXS, widget.WeightBody, k.Secondary).Style(s.SingleLine(true), s.Ellipsis("…"), s.Width(s.Fill))
				}
			})
			if r.hint != "" {
				ui.Text(r.hint).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Tertiary), s.SingleLine(true), s.NoShrink(true))
			}
		})
	})
}

func (p *searchPanel) footer(a *App) {
	k := widget.Of()
	ui.Row().Style(s.Height(38), s.Width(s.Fill), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(k.Divider), s.Padding(0, 18), s.Align(s.Center), s.Gap(7)).Children(func() {
		searchKeys()
		ui.Text(locales.SearchChoose()+"      Enter "+locales.SearchOpenResult()).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Tertiary), s.SingleLine(true))
		ui.Spacer()
		ui.Text(viewstate.Bind(func() string {
			if hint := searchFooter(a.hub.SearchProgress()); hint != "" {
				return hint
			}
			return "Esc " + locales.CommonClose()
		})).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Tertiary), s.SingleLine(true), s.MinWidth(0), s.Ellipsis("…"))
	})
}

func searchKeys() {
	for _, icon := range []*ui.SVG{widget.IconArrowUp, widget.IconArrowDown} {
		ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(widget.Of().Tertiary))
	}
}
