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

// changeCard 是一处文件改动的红绿对比：放在步骤展开详情里，外层标题行已经管着收起展开；长的先只露头尾几行（items.Preview）。
func (ch *Chat) changeCard(s items.Step, v *changeView) {
	c := ui.Current()
	k := widget.Of()
	running := s.Running()
	label := diffLabel(v.change)
	body := func() {
		loading := false
		if v.change.Deferred && ch.LoadToolDetailFull != nil && s.ID != "" {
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
	widget.OutputSurface(k).Paint(ui.Column()).Style(style.Width(style.Fill), style.Overflow(style.Clip)).Children(func() {
		ui.Dynamic(body)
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
