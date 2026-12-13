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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const collapsedCards = 3

// workGroup 画一组连续的思考与工具调用：仅含 1 步时扁平化为单层卡片，消除父子复读；
// 含多步时默认折叠成一行摘要（折叠时露出改了哪些文件），展开后顶行整行吸顶。
func (ch *Chat) workGroup(c *ui.Context, it items.Item, row int) {
	ch.syncWorkExpandState(it)
	if len(it.Steps) == 1 {
		ch.singleStepCard(c, it.Steps[0], row)
		return
	}
	k := widget.Of(c)
	open := ch.flag("work:"+it.ID, ch.ExpandWork)
	running, tools := items.LastRunningStep(it.Steps)
	card := widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(ui.Column(c)).FillWidth().MarginY(4).Clip()
	card.Children(func() {
		p := ui.CollapsibleBase(c, open)
		if p.Trigger.Changed() {
			ch.holdOrScrollWork(card, *open, row)
		}
		const summaryHeight = 42
		trig := p.Trigger.FillWidth().MinHeight(summaryHeight).Padding(0, 14).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		if *open {
			trig.Sticky().Top(ch.Top).Background(ch.surface(c)).BorderWidth(0, 0, 1, 0).BorderColor(k.Divider)
		}
		trig.Children(func() {
			ic := iconDone
			if running != nil {
				ic = stepIcon(*running)
			}
			stepLeadIcon(c, ic, running != nil && !ch.WaitingPrompt)
			stepTitleText(c, workTitle(tools, running, c.Locale(), !*open)).Grow(1)
			ch.runningStepElapsed(c, running)
			widget.FoldChevronProgress(c, p.Progress(), 16)
		})
		if !*open {
			ch.workRunning[row] = trig.Bounds()
			if p.Progress() == 0 {
				ch.collapsedChanges(c, it.Steps, open)
			}
		}
		panel := p.Panel(func() {
			ch.workRow = row
			for _, s := range it.Steps {
				ui.Column(c.Key(s.ID)).FillWidth().Children(func() { ch.stepRow(c, s) })
			}
			ch.workRow = -1
		})
		if panel.Valid() {
			panel.FillWidth().Padding(4, 14, 8, 14)
		}
	})
	if *open {
		if _, ok := ch.workRunning[row]; !ok {
			ch.workRunning[row] = card.Bounds()
		}
	}
}

// Record 是聊天里的一行记录：工作流或协同队伍在这里发起，之后的进度在右侧栏和它自己的页面，这一行只说有过这回事。
type Record struct {
	Icon *ui.SVG
	// Title 是说明，End 是行尾的灰字（「进行中」，或结束后的结果）。
	Title, End string

	// Open 在点了这一行时调。
	Open func()
}

func (ch *Chat) records(c *ui.Context, recs []Record) {
	k := widget.Of(c)
	for i, r := range recs {
		b := ui.ButtonBase(c.Key("record/"+strconv.Itoa(i))).Label(r.Title).Description(r.End).FillWidth().MinHeight(42).Padding(0, 14).Gap(10).
			AlignItems(ui.Center).MarginY(4).Cursor(ui.CursorPointer).FocusRingOffset(-2).OnClick(r.Open)
		widget.Surface{Shape: widget.ShapeRow, Fill: k.Card, Edge: k.Divider}.PaintInteractive(c, b)
		b.Children(func() {
			ui.Icon(c, r.Icon).Size(16, 16).TextColor(k.Secondary).Shrink(0)
			ui.Text(c, r.Title).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			ui.Text(c, r.End).FontSize(widget.SizeBodyS).FontFeatures("tnum").TextColor(k.Tertiary).SingleLine().Shrink(0)
			ui.Icon(c, iconForward).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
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
			*ch.flag("work:"+it.ID, true) = true
		}
	}
	ch.workLen[it.ID] = n
}

func (ch *Chat) isOpen(key string) bool {
	p, ok := ch.open[key]
	return ok && *p
}

func (ch *Chat) holdOrScrollWork(card ui.Element, nowOpen bool, row int) {
	if !nowOpen {
		if b := card.Bounds(); b.H > 0 && b.Y < ch.viewport.Y {
			ch.list.ScrollTo(row, ui.Start)
			return
		}
	}
	ch.list.HoldPlace()
}

// 带图的启动步骤要能原地展开，进入子代理的链接放在详情里。
func (ch *Chat) opensSubagentDirectly(s *items.Step) bool {
	return s.Subagent && ch.OpenSubagent != nil && len(s.Images) == 0
}

func (ch *Chat) singleStepCard(c *ui.Context, s items.Step, row int) {
	k := widget.Of(c)
	const singleHeight = 42
	card := widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(ui.Column(c)).FillWidth().MarginY(4).Clip()
	card.Children(func() {
		if v := ch.changeView(s); v != nil {
			ch.singleEditCard(c, card, s, v, row, singleHeight)
			return
		}
		locale := c.Locale()
		title, expandable := stepText(s, locale)
		path := s.Path
		styleHead := func(e ui.Element) ui.Element {
			e = e.FillWidth().MinHeight(singleHeight).Padding(0, 14).Gap(10).AlignItems(ui.Center).FocusRingOffset(-2)
			if path != "" {
				e.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(c, m, path) })
			}
			return e
		}
		if ch.opensSubagentDirectly(&s) {
			open := ch.OpenSubagent
			b := styleHead(ui.ButtonBase(c)).Label(title).Description(locales.ChatViewSubagentSteps()).Cursor(ui.CursorPointer)
			widget.Surface{Shape: widget.ShapeRow}.PaintInteractive(c, b)
			b.Children(func() {
				stepLeadIcon(c, stepIcon(s), s.Running() && !ch.WaitingPrompt)
				stepTitleText(c, title).Grow(1)
				ch.statusMark(c, s)
				ui.Icon(c, iconForward).Size(16, 16).TextColor(k.PrimaryText).Shrink(0)
			})
			b.OnClick(func() { open(s.ID) })
			ch.workRunning[row] = b.Bounds()
			return
		}
		if !expandable {
			r := styleHead(ui.Row(c))
			r.Children(func() {
				stepLeadIcon(c, stepIcon(s), s.Running() && !ch.WaitingPrompt)
				stepTitleText(c, title).Grow(1)
				ch.statusMark(c, s)
			})
			ch.workRunning[row] = r.Bounds()
			return
		}
		open := ch.flag("step:"+s.ID, false)
		p := ui.CollapsibleBase(c, open)
		if p.Trigger.Changed() {
			ch.holdOrScrollWork(card, *open, row)
		}
		trig := styleHead(p.Trigger).Cursor(ui.CursorPointer)
		if *open {
			trig.Sticky().Top(ch.Top).Background(ch.surface(c)).BorderWidth(0, 0, 1, 0).BorderColor(k.Divider)
		}
		headerTitle := title
		if s.Kind == items.Thinking && s.Thinking && !*open {
			if preview := sessionproto.ThinkingPreviewLine(s.Text); preview != "" {
				headerTitle = preview
			}
		}
		trig.Children(func() {
			stepLeadIcon(c, stepIcon(s), s.Running() && !ch.WaitingPrompt)
			stepTitleText(c, headerTitle).Grow(1)
			ch.statusMark(c, s)
			widget.FoldChevronProgress(c, p.Progress(), 16)
		})
		ch.workRunning[row] = trig.Bounds()
		panel := p.Panel(func() {
			ch.stepDetailView(c, s, ch.stepBody(c, s, locale))
		})
		if panel.Valid() {
			// 单步卡片触发行左内边距 14 + 图标 15 + 间距 10 = 39 DIP，展开详情左缘与之对齐。
			panel.FillWidth().Gap(4).Padding(6, 14, 10, 39)
		}
	})
}

// singleEditCard 是单步文件改动工作组的单层卡片：触发行直接展示编辑标题、增删行数、耗时/状态与折叠箭头，展开直接渲染对比。
func (ch *Chat) singleEditCard(c *ui.Context, card ui.Element, s items.Step, v *changeView, row int, minH float32) {
	k := widget.Of(c)
	look := lookOf(s, c.Locale())
	open := ch.editOpen(s.ID)
	p := ui.CollapsibleBase(c, open)
	if p.Trigger.Changed() {
		ch.holdOrScrollWork(card, *open, row)
	}
	path := s.Path
	trig := p.Trigger.FillWidth().MinHeight(minH).Padding(0, 14).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).FocusRingOffset(-2)
	if path != "" {
		trig.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(c, m, path) })
	}
	if *open {
		trig.Sticky().Top(ch.Top).Background(ch.surface(c)).BorderWidth(0, 0, 1, 0).BorderColor(k.Divider)
	}
	trig.Children(func() {
		stepLeadIcon(c, look.icon, s.Running() && !ch.WaitingPrompt)
		ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
			stepTitleText(c, look.title)
			changeCounts(c, v)
		})
		ch.statusMark(c, s)
		widget.FoldChevronProgress(c, p.Progress(), 16)
	})
	ch.workRunning[row] = trig.Bounds()
	panel := p.Panel(func() { ch.changeCard(c, s.ID, s.Status == items.ToolRunning, s.DetailVer, s.Images, v, false) })
	if panel.Valid() {
		panel.FillWidth().Padding(6, 14, 10, 14)
	}
}

func (ch *Chat) stepImages(c *ui.Context, images []items.Image) {
	if len(images) > 0 {
		ch.imageGroupRow(c, "step-images", 4, images, images, 0)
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

func (ch *Chat) stepRow(c *ui.Context, s items.Step) {
	if v := ch.changeView(s); v != nil {
		ch.editStepRow(c, s, v)
		return
	}
	k := widget.Of(c)
	locale := c.Locale()
	title, expandable := stepText(s, locale)
	header := func(progress float32, expandable bool) {
		stepLeadIcon(c, stepIcon(s), s.Running() && !ch.WaitingPrompt)
		stepTitleText(c, title).Grow(1)
		ch.statusMark(c, s)
		if expandable {
			widget.FoldChevronProgress(c, progress, 16)
		}
	}
	path := s.Path
	rowStyle := func(e ui.Element) ui.Element {
		e = widget.Surface{Shape: widget.ShapeControl}.Paint(e).FillWidth().MinHeight(34).Gap(10).AlignItems(ui.Center)
		if path != "" {
			e.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(c, m, path) })
		}
		return e
	}
	if ch.opensSubagentDirectly(&s) {
		open := ch.OpenSubagent
		b := rowStyle(ui.ButtonBase(c)).Label(title).Description(locales.ChatViewSubagentSteps()).Cursor(ui.CursorPointer)
		b.Children(func() {
			header(0, false)
			ui.Icon(c, iconForward).Size(16, 16).TextColor(k.PrimaryText)
		})
		b.OnClick(func() { open(s.ID) })
		ch.recordRunningStep(s, b)
		return
	}
	if !expandable {
		r := rowStyle(ui.Row(c))
		r.Children(func() { header(0, false) })
		ch.recordRunningStep(s, r)
		return
	}
	open := ch.flag("step:"+s.ID, false)
	p := ui.CollapsibleBase(c, open)
	if p.Trigger.Changed() {
		ch.list.HoldPlace()
	}
	trig := rowStyle(p.Trigger).Cursor(ui.CursorPointer)
	trig.Children(func() { header(p.Progress(), true) })
	ch.recordRunningStep(s, trig)
	panel := p.Panel(func() {
		ch.stepDetailView(c, s, ch.stepBody(c, s, locale))
	})
	if panel.Valid() {
		panel.FillWidth().Gap(4).Padding(0, 0, 8, 25)
	}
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

func (e *DetailEntry) readyDiff(running bool, detailVer string) (*items.Diff, bool) {
	if e == nil {
		return nil, false
	}
	e.mu.Lock()
	diff, ok := e.diff, e.done && e.err == nil && e.diff != nil && !e.diff.Deferred &&
		!(e.wasRunning && !running) && e.detailVer == detailVer
	e.mu.Unlock()
	return diff, ok
}

func (e *DetailEntry) reuse(c *ui.Context, id, locale, detailVer string, running bool, now time.Time) (string, *items.Diff, bool, bool) {
	e.mu.Lock()
	eid, loc, ver, text, diff, done, retryAt, wasRunning, err := e.id, e.locale, e.detailVer, e.text, e.diff, e.done, e.retryAt, e.wasRunning, e.err
	e.mu.Unlock()
	if eid != id || loc != locale || ver != detailVer {
		return "", nil, false, false
	}
	if wasRunning && !running {
		return "", nil, false, false
	}
	if !done {
		return "", nil, true, true
	}
	if err != nil {
		if !now.Before(retryAt) {
			return "", nil, false, false
		}
		c.After(retryAt.Sub(now))
		return "", nil, false, true
	}
	return text, diff, false, true
}

// Resolve 复用兼容当前请求与语言的文本缓存项（供待确认/计划请求卡片使用）。
func (e *DetailEntry) Resolve(
	c *ui.Context,
	id, locale string,
	running bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (string, error),
) (string, *DetailEntry) {
	var fullLoad func(id, locale string) (string, *items.Diff, error)
	if load != nil {
		fullLoad = func(id, locale string) (string, *items.Diff, error) {
			text, err := load(id, locale)
			return text, nil, err
		}
	}
	text, _, _, entry := e.resolveFull(c, id, locale, "", running, nowFn, wg, fullLoad)
	return text, entry
}

// ResolveFull 复用兼容当前步骤与语言的缓存项，或在未命中、退避到期、运行中步骤已结束时发起异步拉取，
// 返回当前正文、完整 Diff、是否仍在加载中以及应持有的缓存项。
func (e *DetailEntry) ResolveFull(
	c *ui.Context,
	id, locale string,
	running, _ bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (string, *items.Diff, error),
) (string, *items.Diff, bool, *DetailEntry) {
	return e.resolveFull(c, id, locale, "", running, nowFn, wg, load)
}

func (e *DetailEntry) resolveFull(
	c *ui.Context,
	id, locale, detailVer string,
	running bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (string, *items.Diff, error),
) (string, *items.Diff, bool, *DetailEntry) {
	if nowFn == nil {
		nowFn = time.Now
	}
	if e != nil {
		if text, diff, pending, ok := e.reuse(c, id, locale, detailVer, running, nowFn()); ok {
			return text, diff, pending, e
		}
	}
	next := &DetailEntry{id: id, locale: locale, detailVer: detailVer, wasRunning: running}
	services := c.Services()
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
		services.Invalidate()
	}()
	return "", nil, true, next
}

// stepBody 缓存单步展开文本：当存在 LoadToolDetail 且步骤标明 has_detail 时按需异步拉取并在会话内缓存；
// 离线时保留同步计算与 ch.details 缓存。
func (ch *Chat) stepBody(c *ui.Context, s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	if ch.LoadToolDetail != nil && s.ID != "" && s.HasDetail {
		detail := ch.asyncToolDetail(c, s, locale)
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

func (ch *Chat) asyncStepDetailEntry(c *ui.Context, stepID, locale string, running, resultInDetail, needDiff bool, detailVer string) (string, *items.Diff, bool, *DetailEntry) {
	if ch.toolDetails == nil {
		ch.toolDetails = map[string]*DetailEntry{}
	}
	prev := ch.toolDetails[stepID]
	if prev != nil && (prev.resultInDetail != resultInDetail || prev.detailVer != detailVer || (prev.wasRunning && !running)) {
		prev = nil
	}
	scope := ch.toolDetailScope()
	if prev == nil && ch.ToolDetails != nil && !running && scope != "" {
		key := ToolDetailKey{
			Scope:          scope,
			StepID:         stepID,
			Locale:         locale,
			ResultInDetail: resultInDetail,
			WantDiff:       needDiff,
			DetailVer:      detailVer,
		}
		if cached, ok := ch.ToolDetails.Get(key); ok {
			entry := &DetailEntry{
				resultInDetail: resultInDetail,
				detailVer:      detailVer,
				id:             stepID,
				locale:         locale,
				text:           cached.Text,
				diff:           cached.Diff,
				done:           true,
			}
			ch.toolDetails[stepID] = entry
			return cached.Text, cached.Diff, false, entry
		}
	}
	load := ch.LoadToolDetail
	if ch.ToolDetails != nil && !running && scope != "" && load != nil {
		store := ch.ToolDetails
		base := load
		key := ToolDetailKey{
			Scope:          scope,
			StepID:         stepID,
			Locale:         locale,
			ResultInDetail: resultInDetail,
			WantDiff:       needDiff,
			DetailVer:      detailVer,
		}
		load = func(id, loc string) (string, *items.Diff, error) {
			text, diff, err := base(id, loc)
			if err == nil {
				store.Put(key, text, diff)
			}
			return text, diff, err
		}
	}
	text, diff, pending, entry := prev.resolveFull(c, stepID, locale, detailVer, running, ch.Now, &ch.detailPending, load)
	entry.resultInDetail = resultInDetail
	ch.toolDetails[stepID] = entry
	return text, diff, pending, entry
}

func (ch *Chat) asyncToolDetail(c *ui.Context, s items.Step, locale string) string {
	text, _, _, _ := ch.asyncStepDetailEntry(c, s.ID, locale, s.Status == items.ToolRunning, s.ResultInDetail, s.Diff != nil && s.Diff.Deferred, s.DetailVer)
	return text
}

func stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	tool := transcript.PresentToolMap(s.Name, s.Input, locale)
	return stepDetail(tool.StepDetail(s.Name), s.ResultSaid(locale))
}

func (ch *Chat) stepDetailView(c *ui.Context, s items.Step, detail string) {
	if s.Kind == items.Thinking {
		markdown.View(c, mathtex.Source(detail), &ch.thinking).FillWidth()
		return
	}
	if open := ch.OpenSubagent; s.Subagent && open != nil {
		id := s.ID
		widget.TextButton(c, locales.ChatViewSubagentSteps()).AlignSelf(ui.Start).OnClick(func() { open(id) })
	}
	if path := s.Path; path != "" {
		filePathBar(c, path, "")
	}
	if detail != "" {
		ch.stepDetailText(c, detail)
	}
	ch.stepImages(c, s.Images)
}

func (ch *Chat) stepDetailText(c *ui.Context, detail string) {
	k := widget.Of(c)
	if ch.wrapLines() {
		widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Box(c)).FillWidth().Padding(8, 10).Selectable().Children(func() {
			ui.Text(c, detail).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.2).TextColor(k.Secondary).FillWidth()
		})
		return
	}
	widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.ScrollHorizontal(c.Key("step-detail"))).FillWidth().Selectable().Children(func() {
		ui.Box(c).Padding(8, 10).Children(func() {
			ui.Text(c, detail).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.2).TextColor(k.Secondary).NoWrap()
		})
	})
}

func (ch *Chat) statusMark(c *ui.Context, s items.Step) {
	if s.Running() {
		ch.runningStepElapsed(c, &s)
		return
	}
	if s.Kind != items.Tool {
		return
	}
	switch s.Status {
	case items.ToolSuccess:
		if elapsed := ch.stepElapsedText(c, s); elapsed != "" {
			stepElapsedLabel(c, elapsed)
		}
	case items.ToolFailed:
		label := locales.ChatStepFailed()
		if elapsed := ch.stepElapsedText(c, s); elapsed != "" {
			label += " · " + elapsed
		}
		k := widget.Of(c)
		ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
			widget.StatusDot(c, widget.StatusError, widget.StatusDotSM)
			ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
		})
	}
}

func (ch *Chat) runningStepElapsed(c *ui.Context, running *items.Step) {
	if running == nil || running.StartedAt <= 0 {
		return
	}
	ms, ok := running.ElapsedMs(ch.nowMs())
	if !ok {
		return
	}
	if !ch.WaitingPrompt {
		c.After(time.Second - time.Duration(ms%1000)*time.Millisecond)
	}
	stepElapsedLabel(c, tasks.FormatElapsedIn(c.Locale(), ms))
}

func (ch *Chat) nowMs() int64 {
	if ch.Now != nil {
		return ch.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func (ch *Chat) stepElapsedText(c *ui.Context, s items.Step) string {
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
		ch.workRunning[ch.workRow] = el.Bounds()
	}
}

func stepElapsedLabel(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(widget.Of(c).Secondary).SingleLine().Shrink(0)
}

func stepLeadIcon(c *ui.Context, ic *ui.SVG, active bool) {
	k := widget.Of(c)
	if !active {
		ui.Icon(c, ic).Size(15, 15).TextColor(k.Tertiary).Shrink(0)
		return
	}
	color := widget.StatusColor(k, widget.StatusRunning)
	ui.Box(c).Size(15, 15).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		phase := widget.PaintStep(p, 16)
		p.Icon(ic, r, color.Alpha(0.35+0.65*triangle(phase)))
	})
}

func stepTitleText(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Secondary).SingleLine().Ellipsis("…").Shrink(1)
}
