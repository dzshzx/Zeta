package diag

import (
	"slices"
	"time"

	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 诊断页上 Zeta 自己的两组：运行日志（点进去看、按类别和轻重筛、清空，同手机版的 DiagLogPage）和环境（同手机版的 EnvironmentGroup）。

type logState struct {
	open     bool
	topic    int // 选的类别：0 是全部，之后是 runlog.Topics 的下标加一
	level    int // 选的轻重：levelChoices 的下标
	clearing bool
	clearErr error
}

var levelChoices = []struct {
	label func() string
	min   runlog.Level
}{{locales.DiagFilterAll, runlog.Info}, {locales.DiagFilterWarnings, runlog.Warn}, {locales.DiagFilterErrors, runlog.Error}}

const shownLimit = 300

func (p *Page) runLogGroup(entries []runlog.Entry) {
	warnings, errors := 0, 0
	for _, e := range entries {
		switch e.Level {
		case runlog.Warn:
			warnings++
		case runlog.Error:
			errors++
		}
	}
	footer := locales.DiagRunLogFooter(runlog.Capacity)
	widget.Group(locales.DiagRunLog(), footer, func(l *widget.List) {
		summary := locales.DiagNoEntries()
		switch {
		case warnings > 0:
			summary = locales.DiagEntryCountWarnings(len(entries), warnings)
		case len(entries) > 0:
			summary = locales.DiagEntryCount(len(entries))
		}
		row := widget.Row{Title: locales.DiagViewRunLog(), Summary: summary, Arrow: true, OnClick: func() { p.log.open = true }}
		if errors > 0 {
			row.End = func() {
				ui.Text(locales.DiagErrorCount(errors)).Style(style.FontSize(widget.SizeBodyM), style.TextColor(widget.Of().Error))
			}
		}
		l.Row(row)
	})
}

func (p *Page) envGroup(lines []Line) {
	widget.Group(locales.DiagEnv(), "", func(l *widget.List) {
		for _, line := range lines {
			row := widget.Row{Title: line.Name, Key: line.Name}
			if len([]rune(line.Value)) <= 24 {
				row.Value = line.Value
			} else {
				row.Summary = line.Value
			}
			l.Row(row)
		}
	})
}

func (p *Page) logView() {
	st := &p.log
	entries := ui.NewMemoFunc(viewstate.Bind(p.o.Log.Entries), slices.Equal)
	widget.HeaderWith(locales.DiagRunLog(), func() { st.open = false }, func() {
		widget.SmallDangerButton(locales.DiagClear()).Disabled(func() bool { return len(entries.Get()) == 0 }).
			OnClick(viewstate.Action(func() { st.clearing = true }))
	})
	widget.Body("runlog", func() {
		type filter struct{ topic, level int }
		ui.DynamicOn(viewstate.Bind(func() filter { return filter{st.topic, st.level} }), func(filter) { p.logFilters() })
		type contents struct {
			rows  []runlog.Entry
			empty bool
			err   error
		}
		changedGroup(func() contents {
			all := entries.Get()
			return contents{p.filtered(all), len(all) == 0, st.clearErr}
		}, func(c contents) { p.logEntries(c.rows, c.empty) }, func(a, b contents) bool {
			return a.empty == b.empty && sameProblem(a.err, b.err) && slices.Equal(a.rows, b.rows)
		})
	})
	widget.Alert(&st.clearing, locales.DiagClearTitle(), locales.DiagClearMessage(), widget.Action{Label: locales.CommonCancel()},
		widget.Action{Label: locales.DiagClear(), Style: widget.Destructive, Run: func() { st.clearErr = p.o.Log.Clear() }})
}

func (p *Page) filtered(entries []runlog.Entry) []runlog.Entry {
	st := &p.log
	topic := runlog.Topic("")
	if st.topic > 0 {
		topic = runlog.Topics[st.topic-1]
	}
	var shown []runlog.Entry
	for i := len(entries) - 1; i >= 0 && len(shown) < shownLimit; i-- {
		if entries[i].Matches(topic, levelChoices[st.level].min) {
			shown = append(shown, entries[i])
		}
	}
	return shown
}

func (p *Page) logFilters() {
	s := &p.log
	widget.Group("", "", func(l *widget.List) {
		topics := []string{locales.DiagFilterAll()}
		for _, t := range runlog.Topics {
			topics = append(topics, t.Name())
		}
		category := locales.DiagCategory()
		l.Row(widget.Row{Title: category, End: func() { widget.SelectMenu(category, category, topics, s.topic, false, func(i int) { s.topic = i }) }})
		var levels []string
		for _, lv := range levelChoices {
			levels = append(levels, lv.label())
		}
		severity := locales.DiagSeverity()
		l.Row(widget.Row{Title: severity, End: func() { widget.SelectMenu(severity, severity, levels, s.level, false, func(i int) { s.level = i }) }})
	})
}

func (p *Page) logEntries(shown []runlog.Entry, empty bool) {
	footer := ""
	if len(shown) == shownLimit {
		footer = locales.DiagShownLimit(shownLimit)
	}
	if p.log.clearErr != nil {
		footer = locales.DiagClearFailed(p.log.clearErr.Error())
	}
	widget.Group("", footer, func(l *widget.List) {
		if len(shown) == 0 {
			message := locales.DiagNoMatches()
			if empty {
				message = locales.DiagNoEntries()
			}
			l.Message(message)
		}
		for _, e := range shown {
			l.Custom(func() {
				entryRow(e, p.o.Now())
			})
		}
	})
}

func entryRow(e runlog.Entry, now time.Time) {
	k := widget.Of()
	tone := widget.StatusNeutral
	switch e.Level {
	case runlog.Warn:
		tone = widget.StatusWarning
	case runlog.Error:
		tone = widget.StatusError
	}
	color := widget.StatusTextColor(k, tone)
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.Padding(4, 0)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			ui.Text(clock(e.At, now)+" · "+e.Topic.Name()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Grow(1))
			ui.Text(e.Level.Name()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(color))
		})
		ui.Box().Style(style.Width(style.Fill)).Selectable().Children(func() {
			ui.Text(e.Message).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.45), style.TextColor(k.Text))
		})
	})
}

func clock(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04:05")
	}
	return t.Format("01-02 15:04:05")
}
