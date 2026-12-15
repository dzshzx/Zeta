package chatview

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const collapsedCards = 3

// workGroup 画一组连续的思考与工具调用：仅含 1 步时扁平化为单层卡片，消除父子复读；
// 含多步时默认折叠成一行摘要（折叠时露出改了哪些文件），展开后顶行整行吸顶。
func (ch *Chat) workGroup(it items.Item, row int) {
	c := ui.Current()
	if len(it.Steps) == 1 {
		ch.singleStepCard(it.Steps[0], row)
		return
	}
	k := widget.Of()
	open := ch.flag("work:"+it.ID, false)
	running, tools := items.LastRunningStep(it.Steps)
	// 已结束的步骤折成正文左边的一行，展开后才用边框划出整组范围。
	compact := func() bool { return running == nil && !open.Get() }
	card := widget.Surface{Shape: widget.ShapeRow}.PaintFocused(ui.Column(), func() bool { return !compact() }, k.Divider).Style(style.Width(style.Fill), style.Margin(4, 0, 4, 0), style.Overflow(style.Clip))
	card.Children(func() {
		p := ui.CollapsibleBase(open)
		p.Trigger.OnChange(func() { ch.holdOrScrollWork(card, open.Peek(), row) })
		const summaryHeight = 42
		trig := p.Trigger.Style(style.Width(style.Fill), style.MinHeight(summaryHeight), style.Padding(0, 14), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).FocusRingOffset(-2)
		trig.Style(style.When(compact, style.Padding(0), style.Gap(4)))
		trig.Style(style.When(open, style.Position(style.Sticky), style.Top(ch.Top), style.Background(k.Window), style.BorderColor(k.Divider), style.BorderWidth(0, 0, 1, 0)))
		trig.Children(func() {
			ui.Show(compact, func() {
				stepTitleText(workTitle(tools, nil, c.Locale(), true)).Style(style.TextColor(k.Tertiary))
			}, func() {
				ic := iconDone
				if running != nil {
					ic = stepIcon(*running)
				}
				stepLeadIcon(ic, running != nil && !ch.WaitingPrompt)
				stepTitleText(func() string { return workTitle(tools, running, c.Locale(), !open.Get()) }).Style(style.Grow(1))
				ch.runningStepElapsed(running)
			})
			widget.FoldChevron(open.Get, 16)
		})
		ui.Show(func() bool { return !open.Get() }, func() {
			ch.workRunning[row] = trig
			ch.collapsedChanges(it.Steps, open)
		})
		p.Panel(func(panel ui.Element) {
			panel.Style(style.Width(style.Fill), style.Padding(4, 14, 8, 14))
			ch.workRow = row
			for _, s := range it.Steps {
				ui.Column().Key(s.ID).Style(style.Width(style.Fill)).Children(func() { ch.stepRow(s) })
			}
			ch.workRow = -1
		})
	})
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
		b := ui.ButtonBase().Key("record/"+strconv.Itoa(i)).Label(r.Title).Description(r.End).Style(style.Width(style.Fill), style.MinHeight(42), style.Padding(0, 14), style.Gap(10), style.Align(style.Center), style.Margin(4, 0, 4, 0), style.Cursor(style.CursorPointer)).FocusRingOffset(-2).OnClick(r.Open)
		widget.Surface{Shape: widget.ShapeRow, Fill: k.Card, Edge: k.Divider}.PaintInteractive(b)
		b.Children(func() {
			ui.Icon(r.Icon).Style(style.Width(16), style.Height(16), style.TextColor(k.Secondary), style.NoShrink(true))
			ui.Text(r.Title).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			ui.Text(r.End).Style(style.FontSize(widget.SizeBodyS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.SingleLine(true), style.NoShrink(true))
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

func (ch *Chat) singleStepCard(s items.Step, row int) {
	c := ui.Current()
	k := widget.Of()
	const singleHeight = 42
	card := widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(ui.Column()).Style(style.Width(style.Fill), style.Margin(4, 0, 4, 0), style.Overflow(style.Clip))
	card.Children(func() {
		if v := ch.changeView(s); v != nil {
			ch.singleEditCard(card, s, v, row, singleHeight)
			return
		}
		locale := c.Locale()
		title, expandable := stepText(s, locale)
		path := s.Path
		styleHead := func(e ui.Element) ui.Element {
			e = e.Style(style.Width(style.Fill), style.MinHeight(singleHeight), style.Padding(0, 14), style.Gap(10), style.Align(style.Center)).FocusRingOffset(-2)
			if path != "" {
				e.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, path) })
			}
			return e
		}
		if ch.opensSubagentDirectly(&s) {
			open := ch.OpenSubagent
			b := styleHead(ui.ButtonBase()).Label(title).Description(locales.ChatViewSubagentSteps()).Style(style.Cursor(style.CursorPointer))
			widget.Surface{Shape: widget.ShapeRow}.PaintInteractive(b)
			b.Children(func() {
				stepLeadIcon(stepIcon(s), s.Running() && !ch.WaitingPrompt)
				stepTitleText(title).Style(style.Grow(1))
				ch.statusMark(s)
				ui.Icon(iconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.PrimaryText), style.NoShrink(true))
			})
			b.OnClick(viewstate.Action(func() { open(s.ID) }))
			ch.workRunning[row] = b
			return
		}
		if !expandable {
			r := styleHead(ui.Row())
			r.Children(func() {
				stepLeadIcon(stepIcon(s), s.Running() && !ch.WaitingPrompt)
				stepTitleText(title).Style(style.Grow(1))
				ch.statusMark(s)
			})
			ch.workRunning[row] = r
			return
		}
		open := ch.flag("step:"+s.ID, false)
		p := ui.CollapsibleBase(open)
		p.Trigger.OnChange(func() { ch.holdOrScrollWork(card, open.Peek(), row) })
		trig := styleHead(p.Trigger).Style(style.Cursor(style.CursorPointer))
		trig.Style(style.When(open, style.Position(style.Sticky), style.Top(ch.Top), style.Background(k.Window), style.BorderColor(k.Divider), style.BorderWidth(0, 0, 1, 0)))
		headerTitle := func() string {
			if s.Kind == items.Thinking && s.Thinking && !open.Get() {
				if preview := sessionproto.ThinkingPreviewLine(s.Text); preview != "" {
					return preview
				}
			}
			return title
		}
		trig.Children(func() {
			stepLeadIcon(stepIcon(s), s.Running() && !ch.WaitingPrompt)
			stepTitleText(headerTitle).Style(style.Grow(1))
			ch.statusMark(s)
			widget.FoldChevron(open.Get, 16)
		})
		ch.workRunning[row] = trig
		p.Panel(func(panel ui.Element) {
			// 单步卡片触发行左内边距 14 + 图标 15 + 间距 10 = 39 DIP，展开详情左缘与之对齐。
			panel.Style(style.Width(style.Fill), style.Gap(4), style.Padding(6, 14, 10, 39))
			ui.DynamicOn(func() string { return ch.stepBody(s, locale) }, func(text string) { ch.stepDetailView(s, text) })
		})
	})
}

// singleEditCard 是单步文件改动工作组的单层卡片：触发行直接展示编辑标题、增删行数、耗时/状态与折叠箭头，展开直接渲染对比。
func (ch *Chat) singleEditCard(card ui.Element, s items.Step, v *changeView, row int, minH float32) {
	c := ui.Current()
	k := widget.Of()
	look := lookOf(s, c.Locale())
	open := ch.editOpen(s.ID)
	p := ui.CollapsibleBase(open)
	p.Trigger.OnChange(func() { ch.holdOrScrollWork(card, open.Peek(), row) })
	path := s.Path
	trig := p.Trigger.Style(style.Width(style.Fill), style.MinHeight(minH), style.Padding(0, 14), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).FocusRingOffset(-2)
	if path != "" {
		trig.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, path) })
	}
	trig.Style(style.When(open, style.Position(style.Sticky), style.Top(ch.Top), style.Background(k.Window), style.BorderColor(k.Divider), style.BorderWidth(0, 0, 1, 0)))
	trig.Children(func() {
		stepLeadIcon(look.icon, s.Running() && !ch.WaitingPrompt)
		ui.Row().Style(style.Grow(1), style.Gap(8), style.Align(style.Center)).Children(func() {
			stepTitleText(look.title)
			changeCounts(v)
		})
		ch.statusMark(s)
		widget.FoldChevron(open.Get, 16)
	})
	ch.workRunning[row] = trig
	p.Panel(func(panel ui.Element) {
		panel.Style(style.Width(style.Fill), style.Padding(6, 14, 10, 14))
		ch.changeCard(s, v, false)
	})
}

func (ch *Chat) stepImages(images []items.Image) {
	if len(images) > 0 {
		ch.imageGroupRow("step-images", 4, images, images, 0)
	}
}

func workTitle(tools int, running *items.Step, locale string, collapsed bool) string {
	switch {
	case running != nil && running.Kind == items.Tool:
		return locales.ChatWorkRunningStep(tools, lookOf(*running, locale).title)
	case running != nil && running.Kind == items.Thinking && collapsed:
		if preview := sessionproto.ThinkingPreviewLine(running.Text); preview != "" {
			return preview
		}
		return locales.ChatThinking()
	case running != nil:
		return locales.ChatThinking()
	case tools > 0:
		return locales.ChatStepsDone(tools)
	}
	return locales.ChatThinkingDone()
}

func stepIcon(s items.Step) *ui.SVG {
	if s.Kind == items.Thinking {
		return iconThinking
	}
	return toolIcon(s.Icon)
}

func (ch *Chat) stepRow(s items.Step) {
	c := ui.Current()
	if v := ch.changeView(s); v != nil {
		ch.editStepRow(s, v)
		return
	}
	k := widget.Of()
	locale := c.Locale()
	title, expandable := stepText(s, locale)
	header := func(open *ui.Signal[bool]) {
		stepLeadIcon(stepIcon(s), s.Running() && !ch.WaitingPrompt)
		stepTitleText(title).Style(style.Grow(1))
		ch.statusMark(s)
		if open != nil {
			widget.FoldChevron(open.Get, 16)
		}
	}
	path := s.Path
	rowStyle := func(e ui.Element) ui.Element {
		e = widget.Surface{Shape: widget.ShapeControl}.Paint(e).Style(style.Width(style.Fill), style.MinHeight(34), style.Gap(10), style.Align(style.Center))
		if path != "" {
			e.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, path) })
		}
		return e
	}
	if ch.opensSubagentDirectly(&s) {
		open := ch.OpenSubagent
		b := rowStyle(ui.ButtonBase()).Label(title).Description(locales.ChatViewSubagentSteps()).Style(style.Cursor(style.CursorPointer))
		b.Children(func() {
			header(nil)
			ui.Icon(iconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.PrimaryText))
		})
		b.OnClick(viewstate.Action(func() { open(s.ID) }))
		ch.recordRunningStep(s, b)
		return
	}
	if !expandable {
		r := rowStyle(ui.Row())
		r.Children(func() { header(nil) })
		ch.recordRunningStep(s, r)
		return
	}
	open := ch.flag("step:"+s.ID, false)
	p := ui.CollapsibleBase(open)
	p.Trigger.OnChange(ch.list.HoldPlace)
	trig := rowStyle(p.Trigger).Style(style.Cursor(style.CursorPointer))
	trig.Children(func() {
		header(open)
	})
	ch.recordRunningStep(s, trig)
	p.Panel(func(panel ui.Element) {
		panel.Style(style.Width(style.Fill), style.Gap(4), style.Padding(0, 0, 8, 25))
		ui.DynamicOn(func() string { return ch.stepBody(s, locale) }, func(text string) { ch.stepDetailView(s, text) })
	})
}

func stepText(s items.Step, locale string) (title string, expandable bool) {
	if s.Kind == items.Thinking {
		switch {
		case s.Thinking:
			title = locales.ChatThinking()
		case s.Seconds != nil:
			title = locales.ChatThinkingDoneIn(*s.Seconds)
		default:
			title = locales.ChatThinkingDone()
		}
		return title, s.Text != ""
	}
	return lookOf(s, locale).title, s.HasDetail || len(s.Input) > 0 || len(s.Images) > 0 || strings.TrimSpace(s.ResultSaid(locale)) != "" || s.Path != ""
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
	text           string
	diff           *items.Diff
	done           bool
	retryAt        time.Time
	wasRunning     bool
	err            error
}

func (e *DetailEntry) staleWhenUpdated() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.done && (e.err != nil || e.wasRunning)
}

func (e *DetailEntry) compatible(detailVer string, running bool) bool {
	return e.detailVer == detailVer && !(e.wasRunning && !running)
}

func (e *DetailEntry) readyDiff(running bool, detailVer string) (*items.Diff, bool) {
	if e == nil {
		return nil, false
	}
	e.mu.Lock()
	diff, ok := e.diff, e.done && e.err == nil && e.diff != nil && !e.diff.Deferred && e.compatible(detailVer, running)
	e.mu.Unlock()
	return diff, ok
}

func (e *DetailEntry) reuse(id, locale, detailVer string, running bool, nowFn func() time.Time) (string, *items.Diff, bool, bool) {
	if e == nil {
		return "", nil, false, false
	}
	if e.changed != nil {
		e.changed.Get()
	}
	e.mu.Lock()
	compat := e.id == id && e.locale == locale && e.compatible(detailVer, running)
	text, diff, done, retryAt, err := e.text, e.diff, e.done, e.retryAt, e.err
	e.mu.Unlock()
	if !compat {
		return "", nil, false, false
	}
	if !done {
		return "", nil, true, true
	}
	if err != nil {
		if nowFn == nil {
			nowFn = time.Now
		}
		now := nowFn()
		if !now.Before(retryAt) {
			return "", nil, false, false
		}
		ui.OnCleanup(ui.Current().After(retryAt.Sub(now), func() { e.changed.Update(func(v uint64) uint64 { return v + 1 }); viewstate.Refresh() }))
		return "", nil, false, true
	}
	return text, diff, false, true
}

// Resolve 复用兼容当前请求与语言的文本缓存项（供待确认/计划请求卡片使用）。
func (e *DetailEntry) Resolve(
	id, locale string,
	running bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (string, error),
) (string, *DetailEntry) {
	if text, _, _, ok := e.reuse(id, locale, "", running, nowFn); ok {
		return text, e
	}
	if load == nil {
		return "", nil
	}
	fullLoad := func(id, locale string) (string, *items.Diff, error) {
		text, err := load(id, locale)
		return text, nil, err
	}
	return "", startDetail(id, locale, "", running, nowFn, wg, fullLoad)
}

func startDetail(
	id, locale, detailVer string,
	running bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (string, *items.Diff, error),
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
		text, diff, err := load(id, locale)
		next.mu.Lock()
		next.text, next.diff, next.err, next.done = text, diff, err, true
		if err != nil {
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

// stepBody 缓存单步展开文本：当存在 LoadToolDetail 且步骤标明 has_detail 时按需异步拉取并在会话内缓存；
// 离线时保留同步计算与 ch.details 缓存。
func (ch *Chat) stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	if ch.LoadToolDetail != nil && s.ID != "" && s.HasDetail {
		detail := ch.asyncToolDetail(s, locale)
		if s.ResultInDetail && detail != "" {
			return detail
		}
		return stepDetail(detail, s.ResultSaid(locale))
	}
	if !s.HasDetail && len(s.Input) == 0 {
		return stepDetail("", s.ResultSaid(locale))
	}
	if d, ok := ch.details[s.ID]; ok && d.locale == locale {
		return d.text
	}
	text := stepBody(s, locale)
	ch.details[s.ID] = detailText{locale, text}
	return text
}

func (ch *Chat) toolDetailScope() string {
	if ch.ToolDetailScope == nil {
		return ""
	}
	return ch.ToolDetailScope()
}

func (ch *Chat) asyncStepDetailEntry(stepID, locale string, running, resultInDetail, needDiff bool, detailVer string) (string, *items.Diff, bool) {
	if ch.toolDetails == nil {
		ch.toolDetails = map[string]*DetailEntry{}
	}
	prev := ch.toolDetails[stepID]
	if prev != nil && (prev.resultInDetail != resultInDetail || !prev.compatible(detailVer, running)) {
		prev = nil
	}
	if text, diff, pending, ok := prev.reuse(stepID, locale, detailVer, running, ch.Now); ok {
		return text, diff, pending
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
		}
	}
	if prev == nil && useStore {
		if cached, ok := ch.ToolDetails.Get(key); ok {
			ch.toolDetails[stepID] = &DetailEntry{
				resultInDetail: resultInDetail,
				detailVer:      detailVer,
				id:             stepID,
				locale:         locale,
				text:           cached.Text,
				diff:           cached.Diff,
				done:           true,
			}
			return cached.Text, cached.Diff, false
		}
	}
	load := ch.LoadToolDetail
	if useStore && load != nil {
		store := ch.ToolDetails
		base := load
		load = func(id, loc string) (string, *items.Diff, error) {
			text, diff, err := base(id, loc)
			if err == nil {
				store.Put(key, text, diff)
			}
			return text, diff, err
		}
	}
	entry := startDetail(stepID, locale, detailVer, running, ch.Now, &ch.detailPending, load)
	entry.resultInDetail = resultInDetail
	ch.toolDetails[stepID] = entry
	return "", nil, true
}

func (ch *Chat) asyncToolDetail(s items.Step, locale string) string {
	text, _, _ := ch.asyncStepDetailEntry(s.ID, locale, s.Status == items.ToolRunning, s.ResultInDetail, s.Diff != nil && s.Diff.Deferred, s.DetailVer)
	return text
}

func stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	tool := transcript.PresentToolMap(s.Name, s.Input, locale)
	return stepDetail(tool.StepDetail(s.Name), s.ResultSaid(locale))
}

func (ch *Chat) stepDetailView(s items.Step, detail string) {
	if s.Kind == items.Thinking {
		ch.selectableContent(func() ui.Element {
			return markdown.View(mathtex.Source(detail), &ch.thinking).Style(style.Width(style.Fill))
		})
		return
	}
	if open := ch.OpenSubagent; s.Subagent && open != nil {
		id := s.ID
		widget.TextButton(locales.ChatViewSubagentSteps()).Style(style.AlignSelf(style.Start)).OnClick(func() { open(id) })
	}
	if path := s.Path; path != "" {
		filePathBar(path, "")
	}
	if detail != "" {
		ch.stepDetailText(detail)
	}
	ch.stepImages(s.Images)
}

func (ch *Chat) stepDetailText(detail string) {
	k := widget.Of()
	if ch.wrapLines() {
		ch.selectableContent(func() ui.Element {
			return widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Box()).Style(style.Width(style.Fill), style.Padding(8, 10)).Selectable().Children(func() {
				ui.Text(detail).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.2), style.TextColor(k.Secondary), style.Width(style.Fill))
			})
		})
		return
	}
	widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Key("step-detail")).Style(style.Width(style.Fill)).Selectable().Children(func() {
		ui.Box().Style(style.Padding(8, 10)).Children(func() {
			ui.Text(detail).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.2), style.TextColor(k.Secondary), style.NoWrap(true))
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
			stepElapsedLabel(elapsed)
		}
	case items.ToolFailed:
		label := locales.ChatStepFailed()
		if elapsed := ch.stepElapsedText(s); elapsed != "" {
			label += " · " + elapsed
		}
		k := widget.Of()
		ui.Row().Style(style.Gap(5), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			widget.StatusDot(widget.StatusError, widget.StatusDotSM)
			ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
		})
	}
}

func (ch *Chat) runningStepElapsed(running *items.Step) {
	c := ui.Current()
	if running == nil || running.StartedAt <= 0 {
		return
	}
	ms, ok := running.ElapsedMs(ch.nowMs())
	if !ok {
		return
	}
	elapsed := ui.NewSignal(ms)
	if !ch.WaitingPrompt {
		var cancel func()
		var tick func()
		tick = func() {
			value, _ := running.ElapsedMs(ch.nowMs())
			elapsed.Set(value)
			cancel = c.After(time.Second-time.Duration(value%1000)*time.Millisecond, tick)
		}
		cancel = c.After(time.Second-time.Duration(ms%1000)*time.Millisecond, tick)
		ui.OnCleanup(func() { cancel() })
	}
	stepElapsedLabel(func() string { return tasks.FormatElapsedIn(c.Locale(), elapsed.Get()) })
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

func (ch *Chat) recordRunningStep(s items.Step, el ui.Element) {
	if ch.workRow >= 0 && s.Running() {
		ch.workRunning[ch.workRow] = el
	}
}

func stepElapsedLabel[V ui.StringValue](text V) {
	ui.Text(text).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(widget.Of().Secondary), style.SingleLine(true), style.NoShrink(true))
}

func stepLeadIcon(ic *ui.SVG, active bool) {
	k := widget.Of()
	if !active {
		ui.Icon(ic).Style(style.Width(15), style.Height(15), style.TextColor(k.Tertiary), style.NoShrink(true))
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
