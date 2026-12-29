package chatview

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const collapsedCards = 3

// stepPlace 是一步画在哪：整组只有这一步、时间轴上的一行、合并行展开后的一项（不画图标，标题只留文件名）。
type stepPlace int

const (
	stepStandalone stepPlace = iota
	stepTimeline
	stepNested
)

// 时间轴上一行的尺寸：行高、竖线的横向位置（图标宽 15 的中线），以及正文左缘（图标 15 加间距 10）。
const (
	timelineRow   = 34
	timelineRail  = 7
	timelineInset = 25
	mergedPreview = 3
)

type workTimelineEntry struct {
	stepCount int
	rows      []items.Row
}

type workSummaryEntry struct {
	stepCount int
	locale    string
	text      string
}

func workHasRunningStep(steps []items.Step) bool {
	for i := range steps {
		if steps[i].Running() {
			return true
		}
	}
	return false
}

func (ch *Chat) workTimeline(itemID string, steps []items.Step) []items.Row {
	if itemID != "" {
		if e, ok := ch.workTimelines[itemID]; ok && e.stepCount == len(steps) {
			return e.rows
		}
	}
	rows := items.Timeline(steps)
	if itemID != "" {
		if ch.workTimelines == nil {
			ch.workTimelines = map[string]workTimelineEntry{}
		}
		ch.workTimelines[itemID] = workTimelineEntry{stepCount: len(steps), rows: rows}
	}
	return rows
}

func (ch *Chat) workSummary(itemID string, steps []items.Step, locale string) string {
	if itemID != "" {
		if e, ok := ch.workSummaries[itemID]; ok && e.stepCount == len(steps) && e.locale == locale {
			return e.text
		}
	}
	text := items.Summary(steps, locale)
	if itemID != "" {
		if ch.workSummaries == nil {
			ch.workSummaries = map[string]workSummaryEntry{}
		}
		ch.workSummaries[itemID] = workSummaryEntry{stepCount: len(steps), locale: locale, text: text}
	}
	return text
}

// workGroup 画一组连续的思考与工具调用，不画外框：仅含 1 步时直接是那一步；含多步时默认折叠成左对齐的一行摘要
// （下面露出改了哪些文件），展开后是时间轴，摘要行整行吸顶。
func (ch *Chat) workGroup(it items.Item, row int) {
	c := ui.Current()
	k := widget.Of()
	card := ui.Column().Style(style.Width(style.Fill), style.Margin(4, 0, 8, 0), style.Overflow(style.Clip))
	if len(it.Steps) == 1 {
		card.Children(func() { ch.stepRow(it.Steps[0], row, stepStandalone, card) })
		return
	}
	open := ch.flag("work:"+it.ID, false)
	running, tools := items.LastRunningStep(it.Steps)
	card.Children(func() {
		p := ch.workFold(open, row, card)
		trig := p.Trigger.Style(style.Gap(10))
		trig.Children(func() {
			lead := iconChecklist
			if running != nil {
				lead = stepIcon(*running)
			} else if tools == 0 {
				lead = iconThinking
			}
			stepLeadIcon(lead, running != nil && !ch.WaitingPrompt, k.Tertiary)
			stepTitleText(func() string { return ch.workTitle(it.ID, it.Steps, tools, running, c.Locale(), !open.Get()) }).Style(style.TextColor(k.Tertiary))
			ch.runningStepElapsed(running)
			widget.FoldChevron(open.Get, 16)
		})
		ui.Show(func() bool { return !open.Get() }, func() {
			ch.workRunning[row] = trig
			ch.collapsedThinking(it.Steps, tools, running, open)
			ch.collapsedChanges(it.ID, it.Steps, open)
		})
		p.Panel(func(panel ui.Element) {
			panel.Style(style.Width(style.Fill), style.Padding(0, 0, 6, 0))
			rows := ch.workTimeline(it.ID, it.Steps)
			for i, r := range rows {
				ui.Column().Key(r.ID()).Style(style.Width(style.Fill), style.Position(style.Relative)).Children(func() {
					timelineRailLine(true, i < len(rows)-1)
					if r.Merged() {
						ch.mergedRow(r, row)
					} else {
						ch.stepRow(r.Steps[0], row, stepTimeline, ui.Element{})
					}
				})
			}
		})
	})
}

// timelineRailLine 画串起各步的竖线，在图标上下各断开一点。
func timelineRailLine(above, below bool) {
	line := func(attrs ...style.Attr) {
		ui.Box().Style(style.Position(style.Absolute), style.Left(timelineRail), style.Width(1), style.Background(widget.Of().Divider)).Style(attrs...)
	}
	const gap = 11
	if above {
		line(style.Top(0), style.Height(timelineRow/2-gap))
	}
	if below {
		line(style.Top(timelineRow/2+gap), style.Bottom(0))
	}
}

// mergedRow 是相邻的几步同类操作合成的一行：点开先列前几步，其余收在「另外 N 项」里。
func (ch *Chat) mergedRow(r items.Row, row int) {
	k := widget.Of()
	locale := ui.Current().Locale()
	key := "rows:" + r.ID()
	// 刚并进来的一步正展开着：这一行跟着展开，正在看的内容不消失。
	if !ch.isOpen(key) && slices.ContainsFunc(r.Steps, ch.stepOpen) {
		ch.open[key] = ui.NewSignal(true)
	}
	open := ch.flag(key, false)
	title := r.TitleSaid(locale)
	p := ui.CollapsibleBase(open)
	p.Trigger.Style(widget.PointerCursor()).OnChange(func() {
		if !open.Peek() {
			for _, s := range r.Steps {
				ch.closeStep(s)
			}
		}
		ch.list.HoldPlace()
	})
	running := r.Running()
	failed := r.FailedCount()
	timelineHeader(p.Trigger).Children(func() {
		iconColor := k.Tertiary
		if running == nil && failed > 0 {
			iconColor = k.Error
		}
		stepLeadIcon(stepIcon(r.Steps[0]), running != nil && !ch.WaitingPrompt, iconColor)
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			titleColor := k.Secondary
			if running != nil {
				titleColor = k.Text
			}
			stepTitleText(title).Style(style.TextColor(titleColor))
			if running != nil {
				if hint := lookOf(*running, locale).title; hint != "" {
					ui.Text(hint).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(50), style.MinWidth(0))
				}
			} else if failedText := r.FailedSaid(locale); failedText != "" {
				ui.Text(failedText).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Error), style.SingleLine(true))
			}
		})
		if added, removed, ok := r.Counts(); ok {
			changeCounts(added, removed)
		}
		if ms := r.ElapsedMs(ch.nowMs()); ms >= 1000 {
			widget.NumericMeta(tasks.FormatElapsedIn(locale, ms), k.Secondary)
		}
		widget.FoldChevron(open.Get, 16)
	})
	p.Panel(func(panel ui.Element) {
		panel.Style(style.Width(style.Fill), style.Padding(0, 0, 4, timelineInset))
		more := ch.flag("more:"+r.ID(), false)
		ui.Dynamic(func() {
			shown := r.Steps
			if rest := len(shown) - mergedPreview; rest > 1 && !more.Get() && !slices.ContainsFunc(shown[mergedPreview:], ch.stepOpen) {
				shown = shown[:mergedPreview]
			}
			for _, s := range shown {
				ui.Column().Key(s.ID).Style(style.Width(style.Fill)).Children(func() { ch.stepRow(s, row, stepNested, ui.Element{}) })
			}
			if rest := len(r.Steps) - len(shown); rest > 0 {
				widget.MutedTextButton(locales.ChatMoreSteps(rest)).Style(style.AlignSelf(style.Start)).OnClick(func() {
					more.Set(true)
					ch.list.HoldPlace()
				})
			}
		})
	})
}

func (ch *Chat) stepOpen(s items.Step) bool {
	return ch.isOpen("step:"+s.ID) || ch.isOpen("edit:"+s.ID)
}

func (ch *Chat) closeStep(s items.Step) {
	for _, key := range []string{"step:" + s.ID, "edit:" + s.ID} {
		if p := ch.open[key]; p != nil {
			p.Set(false)
		}
	}
	if s.Kind == items.Thinking {
		ch.pauseThinkingStep(s.ID)
	}
}

func timelineHeader(e ui.Element) ui.Element {
	return widget.Surface{Shape: widget.ShapeControl}.Paint(e).Style(style.Width(style.Fill), style.MinHeight(timelineRow), style.Gap(10), style.Align(style.Center))
}

// Record 是聊天里的一行记录：工作流或协同队伍在这里发起，之后的进度在右侧栏和它自己的页面，这一行只说有过这回事。
type Record struct {
	Icon *ui.SVG
	// Title 是说明，End 是行尾的灰字（「进行中」，或结束后的结果）。
	Title, End string

	// Open 在点了这一行时调。
	Open func()
}

func (ch *Chat) records(recs []Record) {
	k := widget.Of()
	for i, r := range recs {
		b := workHeader(ui.ButtonBase()).Key("record/"+strconv.Itoa(i)).Label(r.Title).Description(r.End).Style(style.Margin(4, 0), style.MinHeight(42), style.Padding(0, 14)).OnClick(r.Open)
		widget.Surface{Shape: widget.ShapeRow, Fill: k.Card, Edge: k.Divider}.PaintInteractive(b)
		b.Children(func() {
			ui.Icon(r.Icon).Style(style.Width(16), style.Height(16), style.TextColor(k.Secondary), style.NoShrink(true))
			widget.RowLabel(r.Title, widget.SizeBodyM, k.Text)
			widget.NumericValue(r.End, k.Tertiary)
			ui.Icon(iconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.NoShrink(true))
		})
	}
}

// syncWorkExpandState 在工作组从单步流式增长到多步（1 → 2+）时，将单步展开状态键同步迁移到整组，避免已展开卡片突然收起。
func (ch *Chat) syncWorkExpandState(it items.Item) {
	n := len(it.Steps)
	if n == 0 {
		return
	}
	prev := ch.workLen[it.ID]
	if prev == 1 && n > 1 {
		s0 := it.Steps[0]
		if ch.isOpen("step:"+s0.ID) || ch.isOpen("edit:"+s0.ID) {
			ch.open["work:"+it.ID] = ui.NewSignal(true)
		}
	}
	ch.workLen[it.ID] = n
}

func (ch *Chat) isOpen(key string) bool {
	p, ok := ch.open[key]
	return ok && p.Peek()
}

func (ch *Chat) holdOrScrollWork(card ui.Element, nowOpen bool, row int) {
	if !nowOpen {
		if b := card.Bounds(); b.H > 0 && b.Y < ch.viewportBounds().Y {
			ch.list.ScrollTo(row, style.Start)
			return
		}
	}
	ch.list.HoldPlace()
}

// 带图的启动步骤要能原地展开，进入子代理的链接放在详情里。
func (ch *Chat) opensSubagentDirectly(s *items.Step) bool {
	return s.Subagent && ch.OpenSubagent != nil && len(s.Images) == 0
}

func workHeader(e ui.Element) ui.Element {
	return e.Style(style.Width(style.Fill), style.MinHeight(timelineRow), style.Gap(10), style.Align(style.Center)).FocusRingOffset(-2)
}

// 工作组和独立步骤共用吸顶标题，组内各步只在原位展开。
func (ch *Chat) workFold(open *ui.Signal[bool], row int, card ui.Element) *ui.CollapsibleParts {
	p := ui.CollapsibleBase(open)
	p.Trigger.Style(widget.PointerCursor())
	if !card.Valid() {
		p.Trigger.OnChange(ch.list.HoldPlace)
		return p
	}
	k := widget.Of()
	p.Trigger.OnChange(func() { ch.holdOrScrollWork(card, open.Peek(), row) })
	workHeader(p.Trigger).Style(style.When(open, style.Position(style.Sticky), style.Top(ch.Top), style.Background(k.Window), style.BorderColor(k.Divider), style.BorderWidth(0, 0, 1, 0)))
	return p
}

func (ch *Chat) stepImages(images []items.Image) {
	if len(images) > 0 {
		ch.imageGroupRow("step-images", 4, images, images, 0)
	}
}

func (ch *Chat) workTitle(itemID string, steps []items.Step, tools int, running *items.Step, locale string, collapsed bool) string {
	switch {
	case running != nil && running.Kind == items.Tool:
		return locales.ChatWorkRunningStep(tools, lookOf(*running, locale).title)
	case running != nil && running.Kind == items.Thinking && collapsed:
		if preview := running.LivePreview(); preview != "" {
			return preview
		}
		return locales.ChatThinking()
	case running != nil:
		return locales.ChatThinking()
	case tools > 0:
		return ch.workSummary(itemID, steps, locale)
	}
	return locales.ChatThinkingDone()
}

func stepIcon(s items.Step) *ui.SVG {
	if s.Kind == items.Thinking {
		return iconThinking
	}
	return toolIcon(s.Icon)
}

// stepRow 画思考、工具或文件编辑这一步。整组只有这一步时传入 card，标题行吸顶。
func (ch *Chat) stepRow(s items.Step, row int, place stepPlace, card ui.Element) {
	locale := ui.Current().Locale()
	standalone := place == stepStandalone
	change := ch.changeView(s)
	title, expandable := stepText(s, locale)
	if place == stepNested && s.Path != "" {
		title = items.BaseName(s.Path)
	}
	jump := change == nil && ch.opensSubagentDirectly(&s)
	var header ui.Element
	var fold *ui.CollapsibleParts
	var open *ui.Signal[bool]
	var thinkingView thinkingStepView
	if s.Kind == items.Thinking && expandable && !jump && change == nil {
		k := widget.Of()
		open = ch.flag("step:"+s.ID, false)
		thinkingView = ch.bindThinkingStep(s, open)
		headerRow := ui.Row().Style(style.Width(style.Fill), style.MinHeight(timelineRow), style.Align(style.Center), style.Gap(2))
		if card.Valid() {
			headerRow.Style(style.When(open, style.Position(style.Sticky), style.Top(ch.Top), style.Background(k.Window)))
		}
		headerRow.Children(func() {
			fold = ui.CollapsibleBase(open)
			trig := fold.Trigger.Style(
				widget.PointerCursor(),
				style.MinHeight(timelineRow),
				style.Gap(10),
				style.Align(style.Center),
				style.Shrink(1),
				style.MinWidth(0),
				style.Dynamic(func() style.Attr {
					if thinkingView.hasControl() {
						return style.Attr{}
					}
					return style.Grow(1)
				}),
			).FocusRingOffset(-2)
			if !standalone {
				widget.Surface{Shape: widget.ShapeControl}.Paint(trig)
			}
			trig.OnChange(func() {
				if !open.Peek() {
					ch.pauseThinkingStep(s.ID)
				}
				if card.Valid() {
					ch.holdOrScrollWork(card, open.Peek(), row)
				} else {
					ch.list.HoldPlace()
				}
			})
			trig.Children(func() {
				if place != stepNested {
					stepLeadIcon(iconThinking, s.Running() && !ch.WaitingPrompt, k.Tertiary)
				}
				stepLabel(s, title, nil, place, open)
				ch.statusMark(s)
				widget.FoldChevron(open.Get, 16)
			})
			ch.thinkingTranslateHeaderControl(thinkingView)
		})
		header = headerRow
	} else {
		switch {
		case jump:
			visit := ch.OpenSubagent
			header = ui.ButtonBase().Label(title).Description(locales.ChatViewSubagentSteps()).Style(widget.PointerCursor())
			header.OnClick(viewstate.Action(func() { visit(s.ID) }))
		case expandable:
			if change != nil {
				open = ch.editOpen(s.ID)
			} else {
				open = ch.flag("step:"+s.ID, false)
			}
			fold = ch.workFold(open, row, card)
			header = fold.Trigger
		default:
			header = ui.Row()
		}
		if !standalone {
			timelineHeader(header)
		} else if fold == nil {
			workHeader(header)
		}
		if path := s.Path; path != "" {
			header.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathAndNameItems(m, path) })
		}
		header.Children(func() {
			k := widget.Of()
			if place != stepNested {
				color := k.Tertiary
				if s.Status == items.ToolFailed {
					color = k.Error
				}
				stepLeadIcon(stepIcon(s), s.Running() && !ch.WaitingPrompt, color)
			}
			stepLabel(s, title, change, place, open)
			ch.statusMark(s)
			if jump {
				ui.Icon(iconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.PrimaryText), style.NoShrink(true))
			} else if open != nil {
				widget.FoldChevron(open.Get, 16)
			}
		})
	}
	if standalone || s.Running() {
		ch.workRunning[row] = header
	}
	if s.Status == items.ToolFailed && ch.SwitchFastGUIAndRetry != nil && isRunGUITaskStep(s) {
		if standby, ok := guiTaskStandby(s); ok {
			left := float32(timelineInset)
			if place == stepNested {
				left = 0
			}
			switchFn := ch.SwitchFastGUIAndRetry
			ui.Row().Style(style.Width(style.Fill), style.Padding(2, 0, 4, left), style.Align(style.Center)).Children(func() {
				widget.SmallButton(locales.ChatFastGUISwitchAndRetry(standby.Name)).
					Key("fastgui-retry:" + s.ID).
					OnClick(viewstate.Action(func() { switchFn(standby.ID, standby.Name) }))
			})
		}
	}
	if fold == nil {
		return
	}
	if standalone && s.Kind == items.Thinking && !s.Thinking {
		if excerpt := sessionproto.ThinkingPreviewExcerpt(s.Text, sessionproto.MaxThinkingExcerptRunes); excerpt != "" {
			ui.Show(func() bool { return !open.Get() }, func() {
				ch.collapsedThinkingPreview(excerpt, 3, false, 0, 0, 6, timelineInset, func() {
					open.Set(true)
					ch.list.HoldPlace()
				})
			})
		}
	}
	fold.Panel(func(panel ui.Element) {
		// 详情与标题左缘对齐；合并行里的一项没有图标，不再缩进。
		left := float32(timelineInset)
		if place == stepNested {
			left = 0
		}
		panel.Style(style.Width(style.Fill), style.Padding(2, 0, 8, left))
		if change != nil {
			panel.Style(style.Gap(6))
			ch.changeCard(s, change, false)
			for _, extra := range ch.extraChangeViews(s) {
				ch.changeCard(s, extra, false)
			}
			ch.stepLocations(s)
			ch.stepTerminals(s)
		} else if s.FileActivity != nil && s.Kind == items.Tool {
			panel.Style(style.Gap(4))
			ch.fileActivityCard(s, locale)
			ch.stepLocations(s)
			ch.stepTerminals(s)
			if s.ID != "" && s.LiveOutput && ch.StepOutput != nil {
				ch.liveStepOutputView(s)
			}
		} else if s.Kind == items.Thinking {
			panel.Style(style.Gap(4))
			ch.thinkingStepBody(s, thinkingView)
		} else {
			panel.Style(style.Gap(4))
			ui.DynamicOn(func() string { return ch.stepBody(s, locale) }, func(text string) { ch.stepDetailView(s, text) })
			if s.Kind == items.Tool && s.ID != "" && s.LiveOutput && ch.StepOutput != nil {
				ch.liveStepOutputView(s)
			}
		}
	})
}

func stepLabel(s items.Step, title string, change *changeView, place stepPlace, open *ui.Signal[bool]) {
	k := widget.Of()
	if s.Kind == items.Thinking {
		if place == stepStandalone && s.Thinking && open != nil {
			stepTitleText(func() string {
				if !open.Get() {
					if preview := s.LivePreview(); preview != "" {
						return preview
					}
				}
				return title
			}).Style(style.MinWidth(0))
			return
		}
		color := k.Secondary
		if s.Running() {
			color = k.Text
		}
		stepTitleText(title).Style(style.TextColor(color), style.MinWidth(0))
		return
	}
	color := k.Secondary
	if s.Running() {
		color = k.Text
	}
	hint := s.Hint
	if s.Path != "" {
		hint = items.DirName(s.Path)
	}
	hintColor := k.Tertiary
	if said := s.OutcomeSaid(ui.Current().Locale()); said != "" {
		hint = said
		if s.Status == items.ToolFailed {
			hintColor = k.Error
		}
	}
	ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
		stepTitleText(title).Style(style.TextColor(color))
		if hint != "" {
			ui.Text(hint).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(hintColor), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(50), style.MinWidth(0)).TruncateMiddle()
		}
	})
	if change != nil {
		changeCounts(change.added, change.removed)
	} else if s.FileActivity != nil {
		FileActivityCountBadge(FileActivityBadge(s.FileActivity, s.Status))
	}
}

func stepText(s items.Step, locale string) (title string, expandable bool) {
	if s.Diff != nil || len(s.Diffs) > 0 {
		return lookOf(s, locale).title, true
	}
	if s.Kind == items.Thinking {
		msg := locales.In(locale)
		switch {
		case s.Thinking:
			title = msg.ChatThinking()
		case s.Seconds != nil:
			title = msg.ChatThinkingDoneIn(*s.Seconds)
		default:
			title = msg.ChatThinkingDone()
		}
		if !s.Thinking && s.ThoughtTokens > 0 {
			title += " · " + msg.ChatThoughtTokens(formatCompactTokens(s.ThoughtTokens))
		}
		return title, strings.TrimSpace(s.Text) != ""
	}
	return lookOf(s, locale).title, s.HasDetail || s.HasInput() || len(s.Images) > 0 || len(s.Locations) > 0 || len(s.Terminals) > 0 || strings.TrimSpace(s.ResultSaid(locale)) != "" || s.Path != "" || s.LiveOutput || (s.FileActivity != nil && !s.Running())
}

func (ch *Chat) liveStepOutputView(s items.Step) {
	ch.trackStepOutputWatch(s.ID)
	type outKey struct {
		text      string
		total     int64
		truncated bool
		wrap      bool
	}
	wrap := viewstate.Bind(ch.wrapLines)
	ui.DynamicOn(func() outKey {
		if ch.StepOutputRevision != nil {
			ch.StepOutputRevision()
		}
		out, ok := ch.StepOutput(s.ID)
		if !ok || out.Error != "" {
			return outKey{wrap: wrap()}
		}
		text := strings.TrimRight(out.Text, " \t\r\n")
		return outKey{text: text, total: out.TotalBytes, truncated: out.Truncated, wrap: wrap()}
	}, func(v outKey) {
		if v.text == "" {
			return
		}
		ch.liveStepOutputBlock(v.text, v.total, v.truncated, v.wrap)
	})
}

func (ch *Chat) stepWatchable(stepID string) bool {
	for _, it := range ch.items {
		if it.Kind != items.Work {
			continue
		}
		for _, s := range it.Steps {
			if s.Kind == items.Tool && s.ID == stepID && s.LiveOutput {
				return true
			}
		}
	}
	return false
}

func (ch *Chat) trackStepOutputWatch(stepID string) {
	if ch.WatchStepOutput == nil || stepID == "" {
		return
	}
	c := ui.Current()
	ch.outputWatchRefs[stepID]++
	if !ch.outputWatchActive[stepID] {
		ch.outputWatchActive[stepID] = true
		ch.WatchStepOutput(stepID, true)
	}
	ui.OnCleanup(func() {
		if ch.outputWatchRefs[stepID] <= 1 {
			delete(ch.outputWatchRefs, stepID)
		} else {
			ch.outputWatchRefs[stepID]--
		}
		// 步骤已结束、后台任务已结束或卡片已收起时立即退订；仅当仍展开且仍在跑（如行重建）时延后到 Post 消抖。
		if ch.outputWatchRefs[stepID] <= 0 && (!ch.stepWatchable(stepID) || !ch.isOpen("step:"+stepID)) {
			if ch.outputWatchActive[stepID] {
				delete(ch.outputWatchActive, stepID)
				ch.WatchStepOutput(stepID, false)
			}
			return
		}
		if !ch.outputWatchQueued {
			ch.outputWatchQueued = true
			c.Post(ch.flushStepOutputWatches)
		}
	})
}

func (ch *Chat) flushStepOutputWatches() {
	ch.outputWatchQueued = false
	if ch.WatchStepOutput == nil {
		clear(ch.outputWatchActive)
		return
	}
	var drop []string
	for id := range ch.outputWatchActive {
		if ch.outputWatchRefs[id] <= 0 {
			drop = append(drop, id)
		}
	}
	slices.Sort(drop)
	for _, id := range drop {
		delete(ch.outputWatchActive, id)
		ch.WatchStepOutput(id, false)
	}
}

// OutputHeader 格式化任务/步骤尾日志块的标题（无总字节数时只显示「输出」，截断时标明仅展示末尾 8 KB）。
func OutputHeader(total int64, truncated bool) string {
	switch {
	case total <= 0:
		return locales.TasksOutput()
	case truncated:
		return locales.TasksOutputTail(attach.FormatBytes(total))
	}
	return locales.TasksOutputSize(attach.FormatBytes(total))
}

func (ch *Chat) outputBlockWrap(key string, wrapped bool, render func() ui.Element) {
	k := widget.Of()
	if wrapped {
		ch.SelectableContent(func() ui.Element {
			return widget.OutputSurface(k).Paint(ui.Box()).Style(style.Width(style.Fill), style.Overflow(style.Clip), style.Padding(8, 10)).Selectable().Children(func() {
				render().Style(style.Width(style.Fill))
			})
		})
		return
	}
	widget.OutputSurface(k).Paint(widget.ScrollRow().Key(key)).Style(style.Width(style.Fill)).Selectable().Children(func() {
		ui.Box().Style(style.Padding(8, 10)).Children(func() {
			render().Style(style.NoWrap(true))
		})
	})
}

func (ch *Chat) liveStepOutputBlock(text string, total int64, truncated, wrapped bool) {
	k := widget.Of()
	ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Margin(2, 0, 0, 0)).Children(func() {
		ui.Text(OutputHeader(total, truncated)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true))
		ch.outputBlockWrap("step-live-output", wrapped, func() ui.Element {
			return widget.OutputText(text)
		})
	})
}

func (ch *Chat) collapsedThinking(steps []items.Step, tools int, running *items.Step, groupOpen *ui.Signal[bool]) {
	if running != nil && running.Kind == items.Thinking {
		return
	}
	pure := tools == 0
	preview := latestThinkingStepPreview
	if pure {
		preview = pureThinkingStepsExcerpt
	}
	stepID, text := preview(steps)
	if text == "" {
		return
	}
	maxLines := 1
	withIcon := true
	if pure {
		maxLines = 3
		withIcon = false
	}
	ch.collapsedThinkingPreview(text, maxLines, withIcon, 0, 0, 6, 0, func() {
		if stepID != "" {
			ch.flag("step:"+stepID, false).Set(true)
		}
		groupOpen.Set(true)
		ch.list.HoldPlace()
	})
}

func (ch *Chat) collapsedThinkingPreview(text string, maxLines int, withIcon bool, top, right, bottom, left float32, onClick func()) {
	k := widget.Of()
	b := ui.ButtonBase().Label(text).Description(locales.ChatToggleFullText()).
		Style(
			style.Width(style.Fill),
			style.Padding(top, right, bottom, left),
			widget.PointerCursor(),
		).FocusRingOffset(-2).OnClick(onClick)
	if withIcon {
		b.Style(style.Gap(10), style.Align(style.Center))
	} else {
		b.Style(style.Align(style.Start))
	}
	b.Children(func() {
		if withIcon {
			ui.Icon(iconThinking).Style(style.Width(15), style.Height(15), style.TextColor(k.Tertiary), style.NoShrink(true))
		}
		t := ui.Text(text).Style(
			style.FontSize(widget.SizeBodyS),
			style.TextColor(k.Secondary),
			style.Ellipsis("…"),
			style.Grow(1),
			style.MinWidth(0),
		)
		if maxLines <= 1 {
			t.Style(style.SingleLine(true))
		} else {
			t.Style(style.LineHeight(1.45), style.MaxLines(maxLines))
		}
	})
}

func pureThinkingStepsExcerpt(steps []items.Step) (firstStepID, excerpt string) {
	texts := make([]string, 0, len(steps))
	for _, s := range steps {
		if s.Kind != items.Thinking || strings.TrimSpace(s.Text) == "" {
			continue
		}
		if firstStepID == "" {
			firstStepID = s.ID
		}
		texts = append(texts, s.Text)
	}
	if len(texts) == 0 {
		return "", ""
	}
	return firstStepID, sessionproto.ThinkingStepsExcerpt(texts, sessionproto.MaxThinkingExcerptRunes)
}

func latestThinkingStepPreview(steps []items.Step) (stepID, preview string) {
	for i := len(steps) - 1; i >= 0; i-- {
		s := steps[i]
		if s.Kind != items.Thinking {
			continue
		}
		if p := sessionproto.ThinkingPreviewLine(s.Text); p != "" {
			return s.ID, p
		}
	}
	return "", ""
}

const toolDetailRetryDelay = 2 * time.Second

type detailText struct{ locale, text string }

// DetailEntry 是步骤或待确认请求按需拉取核心详情的异步缓存项（含按界面语言失效与失败退避重试）。
type DetailEntry struct {
	changed        *ui.Signal[uint64]
	resultInDetail bool
	detailVer      string
	mu             sync.Mutex
	id             string
	locale         string
	val            ToolDetailValue
	done           bool
	retryAt        time.Time
	wasRunning     bool
	err            error
}

func (e *DetailEntry) staleWhenUpdated() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.done && (e.err != nil || e.val.Degraded || e.wasRunning)
}

func (e *DetailEntry) compatible(detailVer string, running bool) bool {
	return e.detailVer == detailVer && !(e.wasRunning && !running)
}

func (e *DetailEntry) readyDiff(running bool, detailVer string) (*items.Diff, bool) {
	if e == nil {
		return nil, false
	}
	e.mu.Lock()
	diff, ok := e.val.Diff, e.done && e.err == nil && e.val.Diff != nil && !e.val.Diff.Deferred && e.compatible(detailVer, running)
	e.mu.Unlock()
	return diff, ok
}

func (e *DetailEntry) reuseValue(id, locale, detailVer string, running bool, nowFn func() time.Time) (ToolDetailValue, bool, bool) {
	if e == nil {
		return ToolDetailValue{}, false, false
	}
	if e.changed != nil {
		e.changed.Get()
	}
	e.mu.Lock()
	compat := e.id == id && e.locale == locale && e.compatible(detailVer, running)
	val := e.val
	done, retryAt, err := e.done, e.retryAt, e.err
	e.mu.Unlock()
	if !compat {
		return ToolDetailValue{}, false, false
	}
	if !done {
		return ToolDetailValue{}, true, true
	}
	if err != nil || val.Degraded {
		if nowFn == nil {
			nowFn = time.Now
		}
		now := nowFn()
		if !now.Before(retryAt) {
			return ToolDetailValue{}, false, false
		}
		ui.OnCleanup(ui.Current().After(retryAt.Sub(now), func() { e.changed.Update(func(v uint64) uint64 { return v + 1 }); viewstate.Refresh() }))
		return val, false, true
	}
	return val, false, true
}

// Resolve 复用兼容当前请求与语言的文本缓存项（供待确认/计划请求卡片使用）。
func (e *DetailEntry) Resolve(
	id, locale string,
	running bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (string, error),
) (string, *DetailEntry) {
	if val, _, ok := e.reuseValue(id, locale, "", running, nowFn); ok {
		return val.Text, e
	}
	if load == nil {
		return "", nil
	}
	fullLoad := func(id, locale string) (ToolDetailValue, error) {
		text, err := load(id, locale)
		return ToolDetailValue{Text: text}, err
	}
	return "", startDetailValue(id, locale, "", running, nowFn, wg, fullLoad)
}

func startDetailValue(
	id, locale, detailVer string,
	running bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (ToolDetailValue, error),
) *DetailEntry {
	c := ui.Current()
	if nowFn == nil {
		nowFn = time.Now
	}
	next := &DetailEntry{changed: ui.NewSignal(uint64(0)), id: id, locale: locale, detailVer: detailVer, wasRunning: running}
	next.changed.Get()
	if wg != nil {
		wg.Add(1)
	}
	go func() {
		if wg != nil {
			defer wg.Done()
		}
		val, err := load(id, locale)
		next.mu.Lock()
		next.val = val
		next.err, next.done = err, true
		if err != nil || val.Degraded {
			next.retryAt = nowFn().Add(toolDetailRetryDelay)
		}
		next.mu.Unlock()
		c.Post(func() {
			next.changed.Update(func(v uint64) uint64 { return v + 1 })
			viewstate.Refresh()
		})
	}()
	return next
}

// stepBody 缓存单步展开文本：当存在 LoadToolDetail / LoadToolDetailFull 且步骤标明 has_detail 时按需异步拉取并在会话内缓存；
// 离线时保留同步计算与 ch.details 缓存。
func (ch *Chat) stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	if ch.hasToolDetailLoader() && s.ID != "" && s.HasDetail {
		detail := ch.asyncToolDetail(s, locale)
		if s.ResultInDetail && detail != "" {
			return detail
		}
		return stepDetail(detail, s.ResultSaid(locale))
	}
	if !s.HasDetail && !s.HasInput() {
		return stepDetail("", s.ResultSaid(locale))
	}
	if d, ok := ch.details[s.ID]; ok && d.locale == locale {
		return d.text
	}
	text := stepBody(s, locale)
	ch.details[s.ID] = detailText{locale, text}
	return text
}

func (ch *Chat) hasToolDetailLoader() bool {
	return ch.LoadToolDetailFull != nil || ch.LoadToolDetail != nil
}

func (ch *Chat) toolDetailScope() string {
	if ch.ToolDetailScope == nil {
		return ""
	}
	return ch.ToolDetailScope()
}

func (ch *Chat) asyncStepDetailValue(stepID, locale string, running, resultInDetail, needDiff bool, detailVer string) (ToolDetailValue, bool) {
	return ch.asyncStepDetailValueWithFull(stepID, locale, running, resultInDetail, needDiff, false, detailVer)
}

func (ch *Chat) detailEntryMap(full bool) map[string]*DetailEntry {
	if full {
		if ch.toolDetailsFull == nil {
			ch.toolDetailsFull = map[string]*DetailEntry{}
		}
		return ch.toolDetailsFull
	}
	if ch.toolDetails == nil {
		ch.toolDetails = map[string]*DetailEntry{}
	}
	return ch.toolDetails
}

func (ch *Chat) asyncStepDetailValueWithFull(stepID, locale string, running, resultInDetail, needDiff, full bool, detailVer string) (ToolDetailValue, bool) {
	entries := ch.detailEntryMap(full)
	prev := entries[stepID]
	if prev != nil && (prev.resultInDetail != resultInDetail || !prev.compatible(detailVer, running)) {
		prev = nil
	}
	if val, pending, ok := prev.reuseValue(stepID, locale, detailVer, running, ch.Now); ok {
		return val, pending
	}
	var scope string
	if ch.ToolDetails != nil && !running {
		scope = ch.toolDetailScope()
	}
	useStore := scope != ""
	var key ToolDetailKey
	if useStore {
		key = ToolDetailKey{
			Scope:          scope,
			StepID:         stepID,
			Locale:         locale,
			ResultInDetail: resultInDetail,
			WantDiff:       needDiff,
			DetailVer:      detailVer,
			Full:           full,
		}
	}
	if prev == nil && useStore {
		if cached, ok := ch.ToolDetails.Get(key); ok {
			entries[stepID] = &DetailEntry{
				resultInDetail: resultInDetail,
				detailVer:      detailVer,
				id:             stepID,
				locale:         locale,
				val:            cached,
				done:           true,
			}
			return cached, false
		}
	}
	var load func(id, loc string) (ToolDetailValue, error)
	if ch.LoadToolDetailFull != nil {
		base := ch.LoadToolDetailFull
		load = func(id, loc string) (ToolDetailValue, error) {
			return base(id, loc, full)
		}
	} else if ch.LoadToolDetail != nil {
		base := ch.LoadToolDetail
		load = func(id, loc string) (ToolDetailValue, error) {
			text, diff, err := base(id, loc)
			return ToolDetailValue{Text: text, Diff: diff, Degraded: full}, err
		}
	}
	if load == nil {
		return ToolDetailValue{}, false
	}
	if useStore {
		store := ch.ToolDetails
		base := load
		load = func(id, loc string) (ToolDetailValue, error) {
			val, err := base(id, loc)
			if err == nil && !val.Degraded && !(needDiff && val.Diff == nil) {
				store.PutDetail(key, val)
			}
			return val, err
		}
	}
	entry := startDetailValue(stepID, locale, detailVer, running, ch.Now, &ch.detailPending, load)
	entry.resultInDetail = resultInDetail
	entries[stepID] = entry
	return ToolDetailValue{}, true
}

func (ch *Chat) asyncStepDetailEntry(stepID, locale string, running, resultInDetail, needDiff bool, detailVer string) (string, *items.Diff, bool) {
	val, pending := ch.asyncStepDetailValue(stepID, locale, running, resultInDetail, needDiff, detailVer)
	return val.Text, val.Diff, pending
}

func (ch *Chat) asyncToolDetail(s items.Step, locale string) string {
	text, _, _ := ch.asyncStepDetailEntry(s.ID, locale, s.Running(), s.ResultInDetail, s.Diff != nil && s.Diff.Deferred, s.DetailVer)
	return text
}

func stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	tool := transcript.PresentTool(s.Name, s.Input, locale)
	return stepDetail(tool.StepDetail(s.Name), s.ResultSaid(locale))
}

func (ch *Chat) stepDetailView(s items.Step, detail string) {
	if s.Kind == items.Thinking {
		ch.SelectableContent(func() ui.Element {
			return markdown.View(ch.preparedMarkdownFor(s.ID, detail, false), &ch.thinking).Style(style.Width(style.Fill))
		})
		return
	}
	if open := ch.OpenSubagent; s.Subagent && open != nil {
		id := s.ID
		widget.TextButton(locales.ChatViewSubagentSteps()).Style(style.AlignSelf(style.Start)).OnClick(func() { open(id) })
	}
	if path := s.Path; path != "" {
		filePathBar(path, "", ch.OnOpenFile)
	}
	ch.stepLocations(s)
	if detail != "" {
		ch.stepDetailText(detail)
	}
	ch.stepTerminals(s)
	ch.stepImages(s.Images)
}

// FormatLocationLabel 格式化工具文件位置标签（带正行号时显示 path:line）。
func FormatLocationLabel(path string, line *int) string {
	if line != nil && *line > 0 {
		return path + ":" + strconv.Itoa(*line)
	}
	return path
}

// TerminalBlockText 提取终端块的显示标题、元数据片段、失败态与去除尾随空白的输出文本。
func TerminalBlockText(tb items.ToolTerminalBlock) (title string, meta []string, failed bool, output string) {
	if tb.Cwd != "" {
		meta = append(meta, tb.Cwd)
	}
	if tb.Running {
		meta = append(meta, locales.TasksStateRunning())
	} else if tb.ExitCode != nil && *tb.ExitCode != 0 {
		meta = append(meta, locales.ChatStepExitCode(*tb.ExitCode))
		failed = true
	} else if tb.Signal != "" {
		meta = append(meta, tb.Signal)
	}
	if tb.Truncated {
		meta = append(meta, locales.DiagTailTruncated())
	}
	title = strings.TrimSpace(tb.Command)
	output = strings.TrimRight(cmp.Or(tb.Output, tb.OutputDelta), " \t\r\n")
	return title, meta, failed, output
}

func (ch *Chat) stepLocations(s items.Step) {
	for _, loc := range s.Locations {
		p := strings.TrimSpace(loc.Path)
		if p == "" {
			continue
		}
		if loc.Line == nil && p == s.Path && len(s.Locations) == 1 {
			continue
		}
		display := FormatLocationLabel(p, loc.Line)
		var open func(string)
		if loc.Line != nil && *loc.Line > 0 {
			line := *loc.Line
			if ch.OnOpenFileAt != nil {
				open = func(string) { ch.OnOpenFileAt(p, line, line) }
			} else if ch.OnOpenFile != nil {
				open = func(string) { ch.OnOpenFile(p) }
			}
		} else {
			open = ch.OnOpenFile
		}
		filePathBar(display, "", open)
	}
}

func (ch *Chat) stepTerminals(s items.Step) {
	if len(s.Terminals) == 0 {
		return
	}
	k := widget.Of()
	for i, tb := range s.Terminals {
		title, meta, failed, out := TerminalBlockText(tb)
		if title == "" {
			title = locales.TasksOutput()
		}
		ui.Column().Key("step-term/"+strconv.Itoa(i)).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(title).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				if len(meta) > 0 {
					metaColor := k.Tertiary
					if failed {
						metaColor = k.Error
					}
					ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(metaColor), style.SingleLine(true), style.NoShrink(true))
				}
			})
			if out != "" {
				ch.stepDetailText(out)
			}
		})
	}
}

func formatCompactTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return strconv.FormatInt(n, 10)
	}
}

func (ch *Chat) stepDetailText(detail string) {
	k := widget.Of()
	ui.DynamicOn(viewstate.Bind(ch.wrapLines), func(wrapped bool) {
		ch.outputBlockWrap("step-detail", wrapped, func() ui.Element {
			return widget.OutputText(detail).Style(style.LineHeight(1.2), style.TextColor(k.Secondary))
		})
	})
}

func (ch *Chat) statusMark(s items.Step) {
	if s.Running() {
		ch.runningStepElapsed(&s)
		return
	}
	if s.Kind != items.Tool {
		return
	}
	switch s.Status {
	case items.ToolSuccess:
		if elapsed := ch.stepElapsedText(s); elapsed != "" {
			widget.NumericMeta(elapsed, widget.Of().Secondary)
		}
	case items.ToolFailed:
		label := locales.ChatStepFailed()
		if s.ExitCode != nil && *s.ExitCode != 0 {
			label = locales.ChatStepExitCode(*s.ExitCode)
		}
		if elapsed := ch.stepElapsedText(s); elapsed != "" {
			label += " · " + elapsed
		}
		k := widget.Of()
		ui.Row().Style(style.Gap(5), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Error), style.SingleLine(true))
		})
	}
}

const thinkingStallMs = 20_000

func clampStalledSeconds(stalledMs int64) int {
	if stalledMs <= 0 {
		return 0
	}
	sec := stalledMs / 1000
	if sec > math.MaxInt {
		return math.MaxInt
	}
	return int(sec)
}

func (ch *Chat) findStep(stepID string) (items.Step, bool) {
	for _, it := range ch.items {
		if it.Kind != items.Work {
			continue
		}
		for _, s := range it.Steps {
			if s.ID == stepID {
				return s, true
			}
		}
	}
	return items.Step{}, false
}

func (ch *Chat) trackThinkingProgress(step *items.Step, nowMs int64) (stalledMs int64, empty bool) {
	if step == nil || step.Kind != items.Thinking || !step.Running() {
		return 0, false
	}
	if ch.thinkingProgress == nil {
		ch.thinkingProgress = map[string]thinkingProgressState{}
	}
	curLen := len(strings.TrimSpace(step.Text))
	st, ok := ch.thinkingProgress[step.ID]
	if !ok || ch.WaitingPrompt || curLen != st.lastLen {
		st = thinkingProgressState{lastLen: curLen, lastAdvanceMs: nowMs}
		ch.thinkingProgress[step.ID] = st
	} else if nowMs < st.lastAdvanceMs {
		st.lastAdvanceMs = nowMs
		ch.thinkingProgress[step.ID] = st
	}
	return max(nowMs-st.lastAdvanceMs, 0), curLen == 0
}

func (ch *Chat) thinkingStalledMs(stepID string, nowMs int64) int64 {
	st, ok := ch.thinkingProgress[stepID]
	if !ok || ch.WaitingPrompt {
		return 0
	}
	if nowMs < st.lastAdvanceMs {
		st.lastAdvanceMs = nowMs
		ch.thinkingProgress[stepID] = st
	}
	return max(nowMs-st.lastAdvanceMs, 0)
}

func (ch *Chat) runningStepElapsedText(locale string, isThinking bool, elapsedMs, stalledMs int64, empty bool) string {
	if isThinking && !ch.WaitingPrompt && stalledMs >= thinkingStallMs {
		sec := clampStalledSeconds(stalledMs)
		if empty {
			// 与 Android thinkingStalledLabel 同口径：0 字等待与有字等待均按停顿时长计时。
			return locales.In(locale).ChatWaitingReply(tasks.FormatElapsedIn(locale, int64(sec)*1000))
		}
		return locales.In(locale).ChatThinkingWaited(sec)
	}
	return tasks.FormatElapsedIn(locale, elapsedMs)
}

func (ch *Chat) runningStepElapsed(running *items.Step) {
	c := ui.Current()
	if running == nil || running.StartedAt <= 0 {
		return
	}
	now := ch.nowMs()
	ms, ok := running.ElapsedMs(now)
	if !ok {
		return
	}
	isThinking := running.Kind == items.Thinking
	stepID := running.ID
	stalled, empty := ch.trackThinkingProgress(running, now)
	elapsed := ui.NewSignal(ms)
	stalledSig := ui.NewSignal(stalled)
	emptySig := ui.NewSignal(empty)
	if !ch.WaitingPrompt {
		var cancel func()
		var tick func()
		tick = func() {
			curNow := ch.nowMs()
			step := *running
			if found, ok := ch.findStep(stepID); ok {
				step = found
			}
			value, _ := step.ElapsedMs(curNow)
			elapsed.Set(value)
			if isThinking {
				curStalled, curEmpty := ch.trackThinkingProgress(&step, curNow)
				stalledSig.Set(curStalled)
				emptySig.Set(curEmpty)
			}
			cancel = c.After(time.Second-time.Duration(max(value, 0)%1000)*time.Millisecond, tick)
		}
		cancel = c.After(time.Second-time.Duration(max(ms, 0)%1000)*time.Millisecond, tick)
		ui.OnCleanup(func() { cancel() })
	}
	widget.NumericMeta(func() string {
		return ch.runningStepElapsedText(c.Locale(), isThinking, elapsed.Get(), stalledSig.Get(), emptySig.Get())
	}, widget.Of().Secondary)
}

func (ch *Chat) nowMs() int64 {
	if ch.Now != nil {
		return ch.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func (ch *Chat) stepElapsedText(s items.Step) string {
	c := ui.Current()
	ms, ok := s.ElapsedMs(ch.nowMs())
	if !ok {
		return ""
	}
	if !s.Running() && ms < 1000 {
		return ""
	}
	return tasks.FormatElapsedIn(c.Locale(), ms)
}

func stepLeadIcon(ic *ui.SVG, active bool, idle style.Color) {
	k := widget.Of()
	if !active {
		ui.Icon(ic).Style(style.Width(15), style.Height(15), style.TextColor(idle), style.NoShrink(true))
		return
	}
	color := widget.StatusColor(k, widget.StatusRunning)
	widget.AnimateSteps(ui.Box().Style(style.Width(15), style.Height(15), style.NoShrink(true))).Draw(func(p *ui.Painter, r ui.Rect) {
		phase := widget.PaintStep(p, 16)
		p.Icon(ic, r, color.Alpha(0.35+0.65*triangle(phase)))
	})
}

func stepTitleText[V ui.StringValue](text V) ui.Element {
	return ui.Text(text).Style(style.FontSize(widget.SizeBodyM), style.TextColor(widget.Of().Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
}
