package chatview

import (
	"strconv"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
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
	expanded bool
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
	v := &changeView{change: diff}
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
	case v.expanded:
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
		Font:          ui.Font{Family: widget.Mono},
		Layout:        editor.DiffUnified,
		Indicators:    editor.DiffClassic,
		FitContent:    true,
		Wrap:          wrap,
		NoLineNumbers: !numbered,
		LineHeight:    1.45,
	}
	d.RenderSeparator = func(c *ui.Context, sep ui.Element, s *editor.DiffSeparator) {
		hunkGap(c, sep, s, numbered)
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

func hunkGap(c *ui.Context, sep ui.Element, s *editor.DiffSeparator, numbered bool) {
	k := widget.Of(c)
	text := "⋯"
	if n := hunkStart(s.Header); numbered && n > 0 {
		text = locales.ChatHunkLine(n)
	}
	sep.Padding(4, 8).Children(func() {
		widget.Surface{Shape: widget.ShapeCompact, Fill: k.Tint}.Paint(ui.Row(c)).Grow(1).AlignSelf(ui.Stretch).AlignItems(ui.Center).Padding(0, 10).Children(func() {
			ui.Text(c, text).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
		})
	})
}

func (ch *Chat) editStepRow(c *ui.Context, s items.Step, v *changeView) {
	look := lookOf(s, c.Locale())
	p := ui.CollapsibleBase(c, ch.editOpen(s.ID))
	if p.Trigger.Changed() {
		ch.list.HoldPlace()
	}
	path := s.Path
	trigger := widget.Surface{Shape: widget.ShapeControl}.Paint(p.Trigger).FillWidth().MinHeight(34).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if path != "" {
		trigger.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(c, m, path) })
	}
	trigger.Children(func() {
		stepLeadIcon(c, look.icon, s.Running() && !ch.WaitingPrompt)
		ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
			stepTitleText(c, look.title)
			changeCounts(c, v)
		})
		ch.statusMark(c, s)
		widget.FoldChevronProgress(c, p.Progress(), 16)
	})
	ch.recordRunningStep(s, trigger)
	panel := p.Panel(func() { ch.changeCard(c, s.ID, s.Status == items.ToolRunning, s.DetailVer, s.Images, v, false) })
	if panel.Valid() {
		panel.FillWidth().Padding(0, 0, 8, 25)
	}
}

func (ch *Chat) editOpen(id string) *bool { return ch.flag("edit:"+id, false) }

func (ch *Chat) collapsedChanges(c *ui.Context, steps []items.Step, groupOpen *bool) {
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
	ui.Column(c).FillWidth().Gap(8).Padding(0, 14, 10, 14).Children(func() {
		for _, s := range shown {
			ui.Column(c.Key(s.ID)).FillWidth().Children(func() {
				ch.changeCard(c, s.ID, s.Status == items.ToolRunning, s.DetailVer, s.Images, ch.changeView(s), true)
			})
		}
		if count > collapsedCards {
			widget.TextButton(c, locales.ChatMoreChanges(count-collapsedCards)).AlignSelf(ui.Start).OnClick(func() {
				*groupOpen = true
				ch.list.HoldPlace()
			})
		}
	})
}

func changeCounts(c *ui.Context, v *changeView) {
	k := widget.Of(c)
	ui.Row(c).Gap(5).Shrink(0).Children(func() {
		if v.added > 0 || v.removed == 0 {
			ui.Text(c, "+"+strconv.Itoa(v.added)).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.Success)
		}
		if v.removed > 0 {
			ui.Text(c, "−"+strconv.Itoa(v.removed)).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.Error)
		}
	})
}

// changeCard 是一处文件改动的红绿对比。header 时是工作组折叠时露出的卡片：顶上一行文件名和增删行数，点它展开或收起
// 下面的对比，默认收成这一行；不带 header 的在时间线里，标题行已经管着收起展开。长的先只露前 previewLines 行。
func (ch *Chat) changeCard(c *ui.Context, id string, running bool, detailVer string, images []items.Image, v *changeView, header bool) {
	k := widget.Of(c)
	body := func(label string) {
		loading := false
		if v.change.Deferred && ch.LoadToolDetail != nil && id != "" {
			_, diff, pending, _ := ch.asyncStepDetailEntry(c, id, c.Locale(), running, false, true, detailVer)
			if diff != nil && !diff.Deferred {
				v.applyDiff(diff)
			} else {
				loading = pending
			}
		}
		if bar := filePathBar(c, v.change.Path, label); bar.Valid() {
			bar.Padding(4, 6, 2, 10)
		}
		if v.change.Deferred {
			note := locales.ChatNoChanges()
			if loading {
				note = locales.CommonLoading()
			}
			ui.Text(c, note).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(8, 10)
		} else {
			changeBody(c, v, ch.wrapLines())
		}
		ch.stepImages(c, images)
	}
	widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Column(c)).FillWidth().Clip().Children(func() {
		if !header {
			body(diffLabel(v.change))
			return
		}
		p := ui.CollapsibleBase(c, ch.editOpen(id))
		if p.Trigger.Changed() {
			ch.list.HoldPlace()
		}
		changeHeader(c, p.Trigger, v, p.Progress())
		panel := p.Panel(func() {
			ui.Box(c).FillWidth().Height(1).Background(k.Divider)
			body("")
		})
		if panel.Valid() {
			panel.FillWidth()
		}
	})
}

func changeBody(c *ui.Context, v *changeView, wrap bool) {
	k := widget.Of(c)
	d := v.change
	if v.total == 0 {
		note := locales.ChatNoChanges()
		if d.Created {
			note = locales.ChatEmptyFile()
		}
		ui.Text(c, note).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(8, 10)
	} else {
		st := v.state(wrap)
		if st.Theme == nil || st.Theme.Background != k.NestedBlock {
			st.Theme = widget.EditorTheme(c, k.NestedBlock)
		}
		editor.DiffView(c.Key("diff"), st).FillWidth()
	}
	if v.long() {
		expandToggle(c, v)
	}
	if d.Truncated {
		top := float32(6)
		if v.long() {
			top = 0
		}
		ui.Text(c, locales.ChatDiffClipped()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(top, 10, 7, 10)
	}
}

func changeHeader(c *ui.Context, row ui.Element, v *changeView, progress float32) {
	k := widget.Of(c)
	d := v.change
	row.FillWidth().Gap(7).AlignItems(ui.Center).Padding(7, 10).Cursor(ui.CursorPointer).FocusRingOffset(-2).Tooltip(d.Path)
	if d.Path != "" {
		row.ContextMenu(func(m *ui.Menu) { CopyFilePathItem(c, m, d.Path) })
	}
	row.Children(func() {
		ui.Icon(c, iconEdit).Size(14, 14).TextColor(k.Tertiary)
		ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, baseName(d.Path)).FontSize(widget.SizeBodyS).FontWeight(widget.Emphasis).TextColor(k.Text).SingleLine().
				Ellipsis("…").Shrink(1)
			if label := diffLabel(d); label != "" {
				ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			}
		})
		changeCounts(c, v)
		widget.FoldChevronProgress(c, progress, 16)
	})
}

func expandToggle(c *ui.Context, v *changeView) {
	k := widget.Of(c)
	text := locales.ChatShowAllChanges(v.total)
	if v.expanded {
		text = locales.ChatCollapse()
		if hidden := v.total - v.limit(); hidden > 0 {
			text = locales.ChatCollapseHidden(hidden)
		}
	}
	progress := float32(0)
	if v.expanded {
		progress = 1
	}
	b := ui.ButtonBase(c).FillWidth().Padding(7, 10).Gap(6).AlignItems(ui.Center).Label(text).Cursor(ui.CursorPointer).FocusRingOffset(-2)
	b.Children(func() {
		ui.Text(c, text).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.PrimaryText).Grow(1)
		widget.FoldChevronProgress(c, progress, 16)
	})
	if b.Clicked() {
		v.expanded = !v.expanded
	}
}
