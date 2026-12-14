package ui

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatpage"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func (a *App) searchDialog(c *ui.Context) {
	p := a.layout.panel
	if p == nil {
		return
	}
	open := true
	widget.WideDialog(c.Key("search-panel"), &open, 660, func() {
		if !open {
			return
		}
		k := widget.Of(c)
		w, h := c.Size()
		small := h < 390
		pad, footer := float32(12), float32(38)
		if small {
			pad = 5
			footer = 0
		}
		ui.Row(c).Padding(pad, 16, pad, 20).Gap(12).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, widget.IconSearch).Size(20, 20).TextColor(k.Secondary)
			in := ui.TextInputBase(c, &a.query).Placeholder(locales.SearchUnified()).Label(locales.ShortcutSearch()).
				Grow(1).MinWidth(0).FontSize(17).Height(32).FocusRing(false).
				OnTextKey(func(key ui.TextKey) bool { return a.panelKey(p, key) }).
				OnShortcut(ui.Cmd, ui.KeyK, func() { p.focus = true })
			if p.focus {
				in.Focus().SetTextSelection(0, utf8.RuneCountInString(a.query))
				p.focus = false
			}
			widget.IconButton(c, widget.IconClose, locales.CommonClose()).KeepFocus().OnClick(func() { a.cancelPanel(p) })
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 14, 8, 14).Shrink(0).Children(func() {
			for i, title := range []string{locales.SearchAll(), locales.SearchChats(), locales.SearchActions()} {
				scope := searchScope(i)
				widget.FilterChip(c, title, p.scope == scope).KeepFocus().OnClick(func() {
					p.scope = scope
					p.cursor = ""
				})
			}
			if p.scope != searchActions && strings.TrimSpace(a.query) != "" {
				ui.Spacer(c)
				if w < 375 {
					widget.IconButton(c, widget.IconSidebar, locales.SearchToSidebar()).KeepFocus().OnClick(func() { a.keepResults(p) })
				} else {
					widget.TextButton(c, locales.SearchToSidebar()).KeepFocus().OnClick(func() { a.keepResults(p) })
				}
			}
		})
		a.syncPanel(p)
		ui.Box(c).Height(1).Shrink(0).FillWidth().Background(k.Divider)
		maxH := min(430, h*.9-2*pad-32-44-footer)
		p.showResults(c, a, maxH, small)
		if !small {
			p.footer(c, a.hub.SearchProgress())
		}
	})
	if !open {
		a.cancelPanel(p)
	}
}

func (p *searchPanel) showResults(c *ui.Context, a *App, maxH float32, small bool) {
	k := widget.Of(c)
	if len(p.entries) == 0 {
		text := locales.SearchNoMatch()
		if progress := a.hub.SearchProgress(); progress == hub.SearchRunning {
			text = locales.SearchSearching()
		} else if p.scope == searchActions {
			text = locales.SearchNoActions()
		}
		ui.Column(c).Height(min(116, maxH)).Center().FillWidth().Children(func() {
			ui.Text(c, text).FontSize(widget.SizeBodyM).TextColor(k.Secondary)
		})
		return
	}
	rows := p.entries
	top, bottom := float32(6), float32(8)
	if small {
		top, bottom = 2, 4
	}
	var total float32
	for _, e := range rows {
		total += e.height(small)
		if !small && e.section != "" {
			total += 32
		}
		if total+top+bottom >= maxH {
			break
		}
	}
	p.list.Key = func(i int) any { return rows[i].key }
	ui.List(c.Key("results"), &p.list, len(rows), func(i int) {
		e := rows[i]
		ui.Column(c.Key(e.key)).FillWidth().Children(func() {
			if !small && e.section != "" {
				ui.Row(c).Height(32).Padding(0, 12).AlignItems(ui.Center).Children(func() { widget.SectionHeading(c, e.section) })
			}
			p.option(c, a, e, small)
		})
	}).Role(ui.RoleListBox).Label(locales.SearchResults()).Height(min(total+top+bottom, maxH)).FillWidth().Padding(top, 8, bottom, 8)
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

func (p *searchPanel) option(c *ui.Context, a *App, e searchEntry, small bool) {
	k := widget.Of(c)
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
	selected := p.cursor == e.key
	row := ui.ButtonBase(c).KeepFocus().Label(title).Description(detail).Role(ui.RoleOption).AccessSelected(selected).
		FillWidth().Height(e.height(small)).Padding(0, 12).Gap(12).AlignItems(ui.Center).
		OnClick(func() { a.runResult(p, e) })
	if s := e.session; s != nil && s.Cwd != "" {
		row.Tooltip(title + "\n" + s.Cwd)
	}
	if selected {
		widget.Surface{Shape: widget.ShapeRow, Fill: k.Chip}.Paint(row)
	} else {
		widget.Surface{Shape: widget.ShapeRow}.PaintInteractive(c, row)
	}
	row.Children(func() {
		if s := e.session; s != nil {
			harnessMark(c, s.Harness, chatpage.Harness(a.hub, s.Backend, s.Harness).Names.Title, s.Ended)
		} else {
			ui.Icon(c, e.action.icon).Size(18, 18).TextColor(k.Text).Shrink(0)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			weight := widget.WeightAction
			if selected {
				weight = widget.WeightSelected
			}
			highlighted(c, title, strings.TrimSpace(p.query), widget.SizeBodyM, weight, k.Text).SingleLine().Ellipsis("…").FillWidth()
			if detail != "" {
				highlighted(c, detail, strings.TrimSpace(p.query), widget.SizeBodyXS, widget.WeightBody, k.Secondary).SingleLine().Ellipsis("…").FillWidth()
			}
		})
		if hint != "" {
			ui.Text(c, hint).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine().Shrink(0)
		}
	})
}

func (p *searchPanel) footer(c *ui.Context, progress hub.SearchProgress) {
	k := widget.Of(c)
	ui.Row(c).Height(38).FillWidth().Shrink(0).BorderWidth(1, 0, 0, 0).BorderColor(k.Divider).Padding(0, 18).AlignItems(ui.Center).Gap(7).Children(func() {
		ui.Icon(c, widget.IconArrowUp).Size(13, 13).TextColor(k.Tertiary)
		ui.Icon(c, widget.IconArrowDown).Size(13, 13).TextColor(k.Tertiary)
		ui.Text(c, locales.SearchChoose()+"      Enter "+locales.SearchOpenResult()).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine()
		ui.Spacer(c)
		hint := searchFooter(progress)
		if hint == "" {
			hint = "Esc " + locales.CommonClose()
		}
		ui.Text(c, hint).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine().MinWidth(0).Ellipsis("…")
	})
}
