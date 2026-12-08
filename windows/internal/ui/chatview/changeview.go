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

// changeView 返回一步改文件的对比，不是改文件的步骤返回 nil。算过一次就留着，条目换掉时丢掉（见 Chat.forget）。
func (ch *Chat) changeView(s items.Step) *changeView {
	if s.Diff == nil {
		return nil
	}
	if v, ok := ch.changes[s.ID]; ok {
		return v
	}
	v := &changeView{change: s.Diff}
	v.added, v.removed, v.total = diffCounts(s.Diff)
	ch.changes[s.ID] = v
	return v
}

// long：改动长过预览，要「展开全部」。
func (v *changeView) long() bool { return v.total > previewLines }

// limit 是现在要画几行。
func (v *changeView) limit() int {
	switch {
	case !v.long():
		return v.total
	case v.expanded:
		return maxShownLines
	}
	return previewLines
}

// state 是给对比视图的状态，画的行数变了时照新的行数重建。
func (v *changeView) state() *editor.DiffState {
	if v.diff != nil && v.shown == v.limit() {
		return v.diff
	}
	shown := takeLines(v.change.Hunks, v.limit())
	numbered := v.change.Numbered
	d := &editor.DiffState{
		Layout:        editor.DiffUnified,
		Indicators:    editor.DiffClassic,
		FitContent:    true,
		Wrap:          true,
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

// startsAtTop 报告一段对比两边都从第 1 行起（没有某一边的行时那边不算）。
func startsAtTop(h items.Hunk) bool {
	p := toPatch([]items.Hunk{h}).Hunks[0]
	return p.OldStart <= 1 && p.NewStart <= 1
}

// sideText 是一段对比里一边的文字：去掉 skip 那种行（旧的一边去掉新加的，新的一边去掉删掉的）。
func sideText(h items.Hunk, skip items.LineKind) string {
	var lines []string
	for _, l := range h.Lines {
		if l.Kind != skip {
			lines = append(lines, displayLine(l.Text))
		}
	}
	return joinLines(lines)
}

// hunkGap 是对比里每段前面的分隔条：带行号的写从第几行起，不带的只是省略记号。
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

// editStepRow 是时间线里改文件的一步：标题行带增删行数，点标题行展开或收起下面的对比，默认收着。
// 和工作组折叠时露出的那张卡片（collapsedChanges）共用一个开关。
func (ch *Chat) editStepRow(c *ui.Context, s items.Step, v *changeView) {
	look := lookOf(s, c.Locale())
	p := ui.CollapsibleBase(c, ch.editOpen(s.ID))
	if p.Trigger.Changed() {
		ch.list.HoldPlace()
	}
	path := s.FilePath()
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
		if s.Running() {
			ch.runningStepElapsed(c, &s)
		} else if elapsed := ch.stepElapsedText(c, s); elapsed != "" {
			stepElapsedLabel(c, elapsed)
		}
		widget.FoldChevronProgress(c, p.Progress(), 16)
	})
	panel := p.Panel(func() { ch.changeCard(c, s.ID, v, false) })
	if panel.Valid() {
		panel.FillWidth().Padding(0, 0, 8, 25)
	}
}

// editOpen 是一步改文件的对比展开着没有，默认收成一行。
func (ch *Chat) editOpen(id string) *bool { return ch.flag("edit:"+id, false) }

// collapsedChanges 是工作组折叠时摘要下面露出的改动：最多 collapsedCards 处，多出来的点一下展开整组看。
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
			ui.Column(c.Key(s.ID)).FillWidth().Children(func() { ch.changeCard(c, s.ID, ch.changeView(s), true) })
		}
		if count > collapsedCards {
			widget.TextButton(c, locales.ChatMoreChanges(count-collapsedCards)).AlignSelf(ui.Start).OnClick(func() {
				*groupOpen = true
				ch.list.HoldPlace()
			})
		}
	})
}

// changeCounts 是「+3 −1」。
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
func (ch *Chat) changeCard(c *ui.Context, id string, v *changeView, header bool) {
	k := widget.Of(c)
	widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Column(c)).FillWidth().Clip().Children(func() {
		if !header {
			if bar := filePathBar(c, v.change.Path, diffLabel(v.change)); bar.Valid() {
				bar.Padding(4, 6, 2, 10)
			}
			changeBody(c, v)
			return
		}
		p := ui.CollapsibleBase(c, ch.editOpen(id))
		if p.Trigger.Changed() {
			ch.list.HoldPlace()
		}
		changeHeader(c, p.Trigger, v, p.Progress())
		panel := p.Panel(func() {
			ui.Box(c).FillWidth().Height(1).Background(k.Divider)
			if bar := filePathBar(c, v.change.Path, ""); bar.Valid() {
				bar.Padding(4, 6, 2, 10)
			}
			changeBody(c, v)
		})
		if panel.Valid() {
			panel.FillWidth()
		}
	})
}

// changeBody 是卡片里的对比本身，长的底下带展开全部的一行。
func changeBody(c *ui.Context, v *changeView) {
	k := widget.Of(c)
	d := v.change
	if v.total == 0 {
		note := locales.ChatNoChanges()
		if d.Created {
			note = locales.ChatEmptyFile()
		}
		ui.Text(c, note).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Padding(8, 10)
	} else {
		st := v.state()
		if st.Theme == nil || st.Theme.Background != k.NestedBlock {
			th := editor.DefaultTheme(c.Theme())
			th.Background = k.NestedBlock
			st.Theme = th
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

// changeHeader 是改动卡片顶上的一行（row 是折叠的触发区）：编辑图标（和步骤列表里写入、编辑那一步同一个；新建与否由改动方式说明）、文件名、改动方式、增删行数和展开箭头。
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
			ui.Text(c, baseName(d.Path)).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine().
				Ellipsis("…").Shrink(1)
			if label := diffLabel(d); label != "" {
				ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			}
		})
		changeCounts(c, v)
		widget.FoldChevronProgress(c, progress, 16)
	})
}

// expandToggle 是长改动底下展开、收起的一行；展开后还有太多没画的行时注明。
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
