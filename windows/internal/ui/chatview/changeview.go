package chatview

import (
	"strconv"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// 对比的行数上限：折叠时先露出的行数，和展开后最多画的行数（再多的只报个数，比如整份重写的大文件）。
const (
	previewLines  = 12
	maxShownLines = 1500
)

// changeView 是一步文件改动的对比：算好的改动，展开全部没有，以及给 mygo 对比视图的状态（换了显示的行数时重建）。
type changeView struct {
	change   *items.Diff
	added    int
	removed  int
	total    int
	expanded *ui.Signal[bool]
	diff     *editor.DiffState
	shown    int // diff 里画了几行
}

func (ch *Chat) changeView(s items.Step) *changeView {
	if s.Diff == nil {
		return nil
	}
	if v, ok := ch.changes[s.ID]; ok {
		return v
	}
	diff := s.Diff
	if diff.Deferred {
		if cached, ok := ch.toolDetails[s.ID].readyDiff(s.Status == items.ToolRunning, s.DetailVer); ok {
			diff = cached
		}
	}
	v := &changeView{change: diff, expanded: ui.NewSignal(false)}
	v.added, v.removed, v.total = diffCounts(diff)
	ch.changes[s.ID] = v
	return v
}

func (v *changeView) applyDiff(d *items.Diff) {
	if d == nil {
		return
	}
	v.change = d
	v.added, v.removed, v.total = diffCounts(d)
	v.diff = nil
	v.shown = 0
}

func (v *changeView) long() bool { return v.total > previewLines }

func (v *changeView) limit() int {
	switch {
	case !v.long():
		return v.total
	case v.expanded.Get():
		return maxShownLines
	}
	return previewLines
}

func (v *changeView) state(wrap bool) *editor.DiffState {
	if v.diff != nil && v.shown == v.limit() {
		v.diff.Wrap = wrap
		return v.diff
	}
	shown := takeLines(v.change.Hunks, v.limit())
	numbered := v.change.Numbered
	d := &editor.DiffState{
		Font:          editor.Font{Family: widget.Mono},
		Layout:        editor.DiffUnified,
		Indicators:    editor.DiffClassic,
		FitContent:    true,
		Wrap:          wrap,
		NoLineNumbers: !numbered,
		LineHeight:    1.45,
	}
	d.RenderSeparator = func(sep ui.Element, s *editor.DiffSeparator) {
		hunkGap(sep, s, numbered)
	}
	if len(shown) == 1 && (!numbered || startsAtTop(shown[0])) {
		// 只有一段、行号又从 1 起（或不显示行号）：直接给两边的文字，前面不用分隔条说明从哪行起
		d.Old, d.New = editor.NewBuffer(sideText(shown[0], items.Added)), editor.NewBuffer(sideText(shown[0], items.Removed))
	} else {
		d.SetPatch(toPatch(shown))
	}
	v.diff, v.shown = d, v.limit()
	return d
}

func startsAtTop(h items.Hunk) bool {
	p := toPatch([]items.Hunk{h}).Hunks[0]
	return p.OldStart <= 1 && p.NewStart <= 1
}

func sideText(h items.Hunk, skip items.LineKind) string {
	var lines []string
	for _, l := range h.Lines {
		if l.Kind != skip {
			lines = append(lines, displayLine(l.Text))
		}
	}
	return joinLines(lines)
}

func hunkGap(sep ui.Element, s *editor.DiffSeparator, numbered bool) {
	k := widget.Of()
	text := "⋯"
	if n := hunkStart(s.Header); numbered && n > 0 {
		text = locales.ChatHunkLine(n)
	}
	sep.Style(style.Padding(4, 8)).Children(func() {
		widget.Surface{Shape: widget.ShapeCompact, Fill: k.Tint}.Paint(ui.Row()).Style(style.Grow(1), style.AlignSelf(style.Stretch), style.Align(style.Center), style.Padding(0, 10)).Children(func() {
			ui.Text(text).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
		})
	})
}

func (ch *Chat) editStepRow(s items.Step, v *changeView) {
	c := ui.Current()
	look := lookOf(s, c.Locale())
	open := ch.editOpen(s.ID)
	p := ui.CollapsibleBase(open)
	p.Trigger.OnChange(ch.list.HoldPlace)
	path := s.Path
	trigger := widget.Surface{Shape: widget.ShapeControl}.Paint(p.Trigger).Style(style.Width(style.Fill), style.MinHeight(34), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer))
	if path != "" {
		trigger.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, path) })
	}
	trigger.Children(func() {
		stepLeadIcon(look.icon, s.Running() && !ch.WaitingPrompt)
		ui.Row().Style(style.Grow(1), style.Gap(8), style.Align(style.Center)).Children(func() {
			stepTitleText(look.title)
			changeCounts(v)
		})
		ch.statusMark(s)
		widget.FoldChevron(open.Get, 16)
	})
	ch.recordRunningStep(s, trigger)
	p.Panel(func(panel ui.Element) {
		panel.Style(style.Width(style.Fill), style.Padding(0, 0, 8, 25))
		ch.changeCard(s, v, false)
	})
}

func (ch *Chat) editOpen(id string) *ui.Signal[bool] { return ch.flag("edit:"+id, false) }

func (ch *Chat) collapsedChanges(steps []items.Step, groupOpen *ui.Signal[bool]) {
	var shown []items.Step
	count := 0
	for _, s := range steps {
		if ch.changeView(s) == nil {
			continue
		}
		count++
		if len(shown) < collapsedCards {
			shown = append(shown, s)
		}
	}
	if count == 0 {
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.Padding(0, 14, 10, 14)).Children(func() {
		for _, s := range shown {
			ui.Column().Key(s.ID).Style(style.Width(style.Fill)).Children(func() {
				ch.changeCard(s, ch.changeView(s), true)
			})
		}
		if count > collapsedCards {
			widget.TextButton(locales.ChatMoreChanges(count - collapsedCards)).Style(style.AlignSelf(style.Start)).OnClick(func() {
				groupOpen.Set(true)
				ch.list.HoldPlace()
			})
		}
	})
}

func changeCounts(v *changeView) {
	k := widget.Of()
	ui.Row().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
		if v.added > 0 || v.removed == 0 {
			ui.Text("+"+strconv.Itoa(v.added)).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Success))
		}
		if v.removed > 0 {
			ui.Text("−"+strconv.Itoa(v.removed)).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Error))
		}
	})
}

// changeCard 是一处文件改动的红绿对比。header 时是工作组折叠时露出的卡片：顶上一行文件名和增删行数，点它展开或收起
// 下面的对比，默认收成这一行；不带 header 的在时间线里，标题行已经管着收起展开。长的先只露前 previewLines 行。
func (ch *Chat) changeCard(s items.Step, v *changeView, header bool) {
	c := ui.Current()
	k := widget.Of()
	running := s.Status == items.ToolRunning
	body := func(label string) {
		loading := false
		if v.change.Deferred && ch.LoadToolDetail != nil && s.ID != "" {
			_, diff, pending := ch.asyncStepDetailEntry(s.ID, c.Locale(), running, false, true, s.DetailVer)
			if diff != nil && !diff.Deferred {
				v.applyDiff(diff)
			} else {
				loading = pending
			}
		}
		if bar := filePathBar(v.change.Path, label); bar.Valid() {
			bar.Style(style.Padding(4, 6, 2, 10))
		}
		if v.change.Deferred {
			note := locales.ChatNoChanges()
			if loading {
				note = locales.CommonLoading()
			}
			ui.Text(note).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(8, 10))
		} else {
			changeBody(v, ch.wrapLines())
		}
		ch.stepImages(s.Images)
	}
	widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Column()).Style(style.Width(style.Fill), style.Overflow(style.Clip)).Children(func() {
		if !header {
			ui.Dynamic(func() { body(diffLabel(v.change)) })
			return
		}
		open := ch.editOpen(s.ID)
		p := ui.CollapsibleBase(open)
		p.Trigger.OnChange(ch.list.HoldPlace)
		changeHeader(p.Trigger, v, open)
		p.Panel(func(panel ui.Element) {
			panel.Style(style.Width(style.Fill))
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(k.Divider))
			ui.Dynamic(func() { body("") })
		})
	})
}

func changeBody(v *changeView, wrap bool) {
	k := widget.Of()
	d := v.change
	if v.total == 0 {
		note := locales.ChatNoChanges()
		if d.Created {
			note = locales.ChatEmptyFile()
		}
		ui.Text(note).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(8, 10))
	} else {
		st := v.state(wrap)
		if st.Theme == nil || st.Theme.Background != k.NestedBlock {
			st.Theme = widget.EditorTheme(k.NestedBlock)
		}
		editor.DiffView(st).Key("diff").Style(style.Width(style.Fill))
	}
	if v.long() {
		expandToggle(v)
	}
	if d.Truncated {
		top := float32(6)
		if v.long() {
			top = 0
		}
		ui.Text(locales.ChatDiffClipped()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(top, 10, 7, 10))
	}
}

func changeHeader(row ui.Element, v *changeView, open *ui.Signal[bool]) {
	k := widget.Of()
	d := v.change
	row.Style(style.Width(style.Fill), style.Gap(7), style.Align(style.Center), style.Padding(7, 10), style.Cursor(style.CursorPointer)).FocusRingOffset(-2).Tooltip(d.Path)
	if d.Path != "" {
		row.ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, d.Path) })
	}
	row.Children(func() {
		ui.Icon(iconEdit).Style(style.Width(14), style.Height(14), style.TextColor(k.Tertiary))
		ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(baseName(d.Path)).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).TruncateMiddle().Tooltip(d.Path)
			if label := diffLabel(d); label != "" {
				ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
			}
		})
		changeCounts(v)
		widget.FoldChevron(open.Get, 16)
	})
}

func expandToggle(v *changeView) {
	k := widget.Of()
	text := locales.ChatShowAllChanges(v.total)
	if v.expanded.Get() {
		text = locales.ChatCollapse()
		if hidden := v.total - v.limit(); hidden > 0 {
			text = locales.ChatCollapseHidden(hidden)
		}
	}
	b := ui.ButtonBase().Style(style.Width(style.Fill), style.Padding(7, 10), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label(text).FocusRingOffset(-2)
	b.Children(func() {
		ui.Text(text).Style(style.FontSize(widget.SizeBodyXS), style.FontWeight(style.Weight(widget.WeightAction)), style.TextColor(k.PrimaryText), style.Grow(1))
		widget.FoldChevron(v.expanded.Get, 16)
	})
	b.OnClick(func() {
		v.expanded.Set(!v.expanded.Peek())
	})
}
