package chatview

import (
	"strconv"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// maxShownLines 是对比展开后最多画的行数，再多的只报个数，比如整份重写的大文件。收着时的头尾预览见 items.Preview。
const maxShownLines = 1500

// changeView 是一步文件改动的对比：算好的改动，展开全部没有，以及给 mygo 对比视图的状态（换了显示的行数时重建）。
type changeView struct {
	change   *items.Diff
	added    int
	removed  int
	total    int
	expanded *ui.Signal[bool]
	diff     *editor.DiffState // 整份，或预览的头几行
	tail     *editor.DiffState // 预览的尾几行；没省掉行时为空
	full     bool              // diff 画的是整份
	copiedAt time.Time
}

func (ch *Chat) changeView(s items.Step) *changeView {
	diff := s.Diff
	if diff == nil && len(s.Diffs) > 0 {
		d := s.Diffs[0]
		diff = &d
	}
	if diff == nil {
		return nil
	}
	if v, ok := ch.changes[s.ID]; ok {
		return v
	}
	if diff.Deferred {
		if cached, ok := ch.toolDetails[s.ID].readyDiff(s.Running(), s.DetailVer); ok {
			diff = cached
		}
	}
	v := &changeView{change: diff, expanded: ui.NewSignal(false)}
	v.added, v.removed, v.total = diff.Counts()
	ch.changes[s.ID] = v
	return v
}

func (ch *Chat) extraChangeViews(s items.Step) []*changeView {
	if len(s.Diffs) == 0 {
		return nil
	}
	start := 1
	if s.Diff != nil && s.Diffs[0].Path != s.Diff.Path {
		start = 0
	}
	if len(s.Diffs) <= start {
		return nil
	}
	need := len(s.Diffs) - start
	cached := ch.extraChanges[s.ID]
	if cap(cached) < need {
		grown := make([]*changeView, len(cached), need)
		copy(grown, cached)
		cached = grown
	} else if len(cached) > need {
		clear(cached[need:])
		cached = cached[:need]
	}
	for i := range need {
		if i >= len(cached) {
			cached = append(cached, nil)
		}
		if cached[i] == nil {
			d := s.Diffs[start+i]
			v := &changeView{change: &d, expanded: ui.NewSignal(false)}
			v.added, v.removed, v.total = d.Counts()
			cached[i] = v
		}
	}
	ch.extraChanges[s.ID] = cached
	return cached
}

func (v *changeView) applyDiff(d *items.Diff) {
	if d == nil {
		return
	}
	v.change = d
	v.added, v.removed, v.total = d.Counts()
	v.diff, v.tail = nil, nil
}

func (v *changeView) long() bool { return v.total > items.PreviewMax }

// hidden 是展开后仍因过长没画的行数。
func (v *changeView) hidden() int { return max(v.total-maxShownLines, 0) }

// states 是要画的对比：整份时只有 head；收着的长对比是头、尾两截，tail 的第一条分隔条写省掉了多少行。
func (v *changeView) states(wrap bool) (head, tail *editor.DiffState) {
	full := !v.long() || v.expanded.Get()
	if v.diff == nil || v.full != full {
		v.full, v.tail = full, nil
		if full {
			v.diff = newDiffState(takeLines(v.change.Hunks, maxShownLines), v.change.Numbered)
		} else {
			top, rest, omitted := items.Preview(v.change.Hunks)
			v.diff, v.tail = newDiffState(top, v.change.Numbered), newTailState(rest, v.change.Numbered, omitted)
		}
	}
	v.diff.Wrap = wrap
	if v.tail != nil {
		v.tail.Wrap = wrap
	}
	return v.diff, v.tail
}

func emptyDiffState(numbered bool) *editor.DiffState {
	return &editor.DiffState{
		Font:          editor.Font{Family: widget.Mono},
		Layout:        editor.DiffUnified,
		Indicators:    editor.DiffClassic,
		FitContent:    true,
		NoLineNumbers: !numbered,
		LineHeight:    1.45,
	}
}

func newDiffState(shown []items.Hunk, numbered bool) *editor.DiffState {
	d := emptyDiffState(numbered)
	if len(shown) == 1 && (!numbered || startsAtTop(shown[0])) {
		// 只有一段、行号又从 1 起（或不显示行号）：直接给两边的文字，前面不用分隔条说明从哪行起
		d.RenderSeparator = func(sep ui.Element, s *editor.DiffSeparator) {
			HunkGap(sep, hunkGapText(s.Header, numbered))
		}
		d.Old, d.New = editor.NewBuffer(sideText(shown[0], items.Added)), editor.NewBuffer(sideText(shown[0], items.Removed))
	} else {
		setDiffPatch(d, shown, numbered, 0)
	}
	return d
}

func newTailState(shown []items.Hunk, numbered bool, omitted int) *editor.DiffState {
	if len(shown) == 0 {
		return nil
	}
	d := emptyDiffState(numbered)
	setDiffPatch(d, shown, numbered, omitted)
	return d
}

func setDiffPatch(d *editor.DiffState, shown []items.Hunk, numbered bool, firstOmitted int) {
	patch := toPatch(shown)
	for i := range patch.Hunks {
		patch.Hunks[i].Section = strconv.Itoa(i)
	}
	d.RenderSeparator = func(sep ui.Element, s *editor.DiffSeparator) {
		if idx, ok := hunkSectionIndex(s.Header); ok && idx >= 0 && idx < len(shown) {
			HunkGap(sep, hunkSeparatorText(shown, idx, numbered, firstOmitted))
			return
		}
		HunkGap(sep, hunkGapText(s.Header, numbered))
	}
	d.SetPatch(patch)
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

func hunkGapText(header string, numbered bool) string {
	if at, ok := hunkRange(header); ok && numbered {
		if at[2] > 0 {
			return locales.ChatHunkLine(at[2])
		}
		if at[0] > 0 {
			return locales.ChatHunkLine(at[0])
		}
	}
	return "⋯"
}

// HunkGap 在 Diff 片段分隔条里渲染浅底圆角标题条，并返回内部文字元素便于调用方补充等宽/省略样式。
func HunkGap(sep ui.Element, text string) ui.Element {
	k := widget.Of()
	var label ui.Element
	sep.Style(style.Padding(4, 8)).Children(func() {
		widget.Surface{Shape: widget.ShapeCompact, Fill: k.Tint}.Paint(ui.Row()).Style(style.Grow(1), style.AlignSelf(style.Stretch), style.Align(style.Center), style.Padding(0, 10)).Children(func() {
			label = ui.Text(text).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
		})
	})
	return label
}

func (ch *Chat) editOpen(id string) *ui.Signal[bool] { return ch.flag("edit:"+id, false) }

func (ch *Chat) collapsedChanges(itemID string, steps []items.Step, groupOpen *ui.Signal[bool]) {
	var shown []items.Step
	count := 0
	for _, s := range steps {
		if s.Diff == nil && len(s.Diffs) == 0 {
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
	ui.Column().Style(style.Width(style.Fill), style.Gap(0), style.Padding(2, 0, 6, 0)).Children(func() {
		for _, s := range shown {
			ui.Column().Key(s.ID).Style(style.Width(style.Fill)).Children(func() {
				ch.changeCard(s, ch.changeView(s), true)
			})
		}
		if count > collapsedCards {
			widget.MutedTextButton(locales.ChatMoreChanges(count - collapsedCards)).Style(style.AlignSelf(style.Start)).OnClick(func() {
				// 点它是要看其余的改动：把时间轴上合并的改文件行也一并点开。
				for _, r := range ch.workTimeline(itemID, steps) {
					if r.Merged() && (r.Steps[0].Diff != nil || len(r.Steps[0].Diffs) > 0) {
						ch.flag("rows:"+r.ID(), false).Set(true)
						ch.flag("more:"+r.ID(), false).Set(true)
					}
				}
				groupOpen.Set(true)
				ch.list.HoldPlace()
			})
		}
	})
}

func changeCounts(added, removed int) {
	k := widget.Of()
	ui.Row().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
		if added > 0 || removed == 0 {
			ui.Text("+"+strconv.Itoa(added)).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Success))
		}
		if removed > 0 {
			ui.Text("−"+strconv.Itoa(removed)).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Error))
		}
	})
}

// changeCard 是一处文件改动的红绿对比。header 时是工作组折叠时露出的卡片：顶上一行文件名和增删行数，点它展开或收起
// 下面的对比，默认收成这一行；不带 header 的在时间线里，标题行已经管着收起展开。长的先只露头尾几行（items.Preview）。
func (ch *Chat) changeCard(s items.Step, v *changeView, header bool) {
	c := ui.Current()
	k := widget.Of()
	running := s.Running()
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
		var copyContent func() string
		if hasDiffLines(v.change) {
			d := v.change
			copyContent = func() string { return diffCopyText(d) }
		}
		if bar := fileChangePathBar(v.change.Path, label, ch.OnOpenFile, copyContent, &v.copiedAt); bar.Valid() {
			bar.Style(style.Padding(4, 6, 2, 10))
		}
		if v.change.Deferred {
			note := locales.ChatNoChanges()
			if loading {
				note = locales.CommonLoading()
			}
			ui.Text(note).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(8, 10))
		} else {
			ui.DynamicOn(viewstate.Bind(ch.wrapLines), func(wrap bool) {
				changeBody(v, wrap)
			})
		}
		ch.stepImages(s.Images)
	}
	paintBody := func(label string) {
		widget.OutputSurface(k).Paint(ui.Column()).Style(style.Width(style.Fill), style.Overflow(style.Clip)).Children(func() {
			ui.Dynamic(func() { body(label) })
		})
	}
	if !header {
		paintBody(diffLabel(v.change))
		return
	}
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		open := ch.editOpen(s.ID)
		p := ui.CollapsibleBase(open)
		p.Trigger.OnChange(ch.list.HoldPlace)
		changeHeader(p.Trigger, v, open)
		p.Panel(func(panel ui.Element) {
			panel.Style(style.Width(style.Fill), style.Padding(2, 0, 8, timelineInset))
			paintBody("")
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
		ui.Dynamic(func() {
			head, tail := v.states(wrap)
			for _, st := range []*editor.DiffState{head, tail} {
				if st != nil && (st.Theme == nil || st.Theme.Background != k.CodeBody) {
					st.Theme = widget.EditorTheme(k.CodeBody)
				}
			}
			editor.DiffView(head).Key("diff").Style(style.Width(style.Fill))
			if tail != nil {
				editor.DiffView(tail).Key("diff-tail").Style(style.Width(style.Fill))
			}
		})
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
	widget.Surface{Shape: widget.ShapeControl}.Paint(row).Style(style.Width(style.Fill), style.MinHeight(timelineRow), style.Gap(10), style.Align(style.Center), widget.PointerCursor()).FocusRingOffset(-2).Tooltip(d.Path)
	if d.Path != "" {
		row.ContextMenu(func(m *ui.Menu) { CopyFilePathAndNameItems(m, d.Path) })
	}
	row.Children(func() {
		ui.Icon(iconEdit).Style(style.Width(15), style.Height(15), style.TextColor(k.Tertiary), style.NoShrink(true))
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(items.BaseName(d.Path)).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary), style.MaxLines(1), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).TruncateMiddle().Tooltip(d.Path)
			if label := diffLabel(d); label != "" {
				ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true))
			}
		})
		changeCounts(v.added, v.removed)
		widget.FoldChevron(open.Get, 16)
	})
}

func expandToggle(v *changeView) {
	k := widget.Of()
	label := func() string {
		if !v.expanded.Get() {
			return locales.ChatShowAllChanges(v.total)
		}
		if hidden := v.hidden(); hidden > 0 {
			return locales.ChatCollapseHidden(hidden)
		}
		return locales.ChatCollapse()
	}
	b := ui.ButtonBase().Style(style.Width(style.Fill), style.Padding(7, 10), style.Gap(6), style.Align(style.Center), style.TextColor(k.Secondary), style.Hover(style.TextColor(k.Text)), widget.PointerCursor()).Label(label).FocusRingOffset(-2)
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.FontWeight(style.Weight(widget.WeightAction)), style.Grow(1))
		widget.VerticalChevron(v.expanded.Get, 16)
	})
	b.OnClick(func() {
		v.expanded.Set(!v.expanded.Peek())
	})
}
