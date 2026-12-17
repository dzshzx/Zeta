package chatview

import (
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
	k := widget.Of()
	if len(it.Steps) == 1 {
		card := widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(ui.Column()).Style(style.Width(style.Fill), style.Margin(4, 0, 4, 0), style.Overflow(style.Clip))
		card.Children(func() { ch.stepRow(it.Steps[0], row, card) })
		return
	}
	open := ch.flag("work:"+it.ID, false)
	running, tools := items.LastRunningStep(it.Steps)
	// 已结束的步骤折成正文左边的一行，展开后才用边框划出整组范围。
	compact := func() bool { return running == nil && !open.Get() }
	card := widget.Surface{Shape: widget.ShapeRow}.PaintFocused(ui.Column(), func() bool { return !compact() }, k.Divider).Style(style.Width(style.Fill), style.Margin(4, 0, 4, 0), style.Overflow(style.Clip))
	card.Children(func() {
		p := ch.workFold(open, row, card)
		trig := p.Trigger.Style(style.When(compact, style.Padding(0), style.Gap(4)))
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
			ch.collapsedThinking(it.ID, it.Steps, tools, running, running == nil, open)
			ch.collapsedChanges(it.Steps, open)
		})
		p.Panel(func(panel ui.Element) {
			panel.Style(style.Width(style.Fill), style.Padding(4, 14, 8, 14))
			for _, s := range it.Steps {
				ui.Column().Key(s.ID).Style(style.Width(style.Fill)).Children(func() { ch.stepRow(s, row, ui.Element{}) })
			}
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
		b := workHeader(ui.ButtonBase()).Key("record/"+strconv.Itoa(i)).Label(r.Title).Description(r.End).Style(style.Margin(4, 0), style.Cursor(style.CursorPointer)).OnClick(r.Open)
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
	return e.Style(style.Width(style.Fill), style.MinHeight(42), style.Padding(0, 14), style.Gap(10), style.Align(style.Center)).FocusRingOffset(-2)
}

// 工作组和独立步骤共用吸顶标题，组内各步只在原位展开。
func (ch *Chat) workFold(open *ui.Signal[bool], row int, card ui.Element) *ui.CollapsibleParts {
	p := ui.CollapsibleBase(open)
	p.Trigger.Style(style.Cursor(style.CursorPointer))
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

// stepRow 画思考、工具或文件编辑这一步。单步卡片传入 card，组内行传空元素。
func (ch *Chat) stepRow(s items.Step, row int, card ui.Element) {
	locale := ui.Current().Locale()
	standalone := card.Valid()
	change := ch.changeView(s)
	title, expandable := stepText(s, locale)
	jump := change == nil && ch.opensSubagentDirectly(&s)
	var header ui.Element
	var fold *ui.CollapsibleParts
	var open *ui.Signal[bool]
	switch {
	case jump:
		visit := ch.OpenSubagent
		header = ui.ButtonBase().Label(title).Description(locales.ChatViewSubagentSteps()).Style(style.Cursor(style.CursorPointer))
		header.OnClick(viewstate.Action(func() { visit(s.ID) }))
		if standalone {
			widget.Surface{Shape: widget.ShapeRow}.PaintInteractive(header)
		}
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
		widget.Surface{Shape: widget.ShapeControl}.Paint(header).Style(style.Width(style.Fill), style.MinHeight(34), style.Gap(10), style.Align(style.Center))
	} else if fold == nil {
		workHeader(header)
	}
	if path := s.Path; path != "" {
		header.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(m, path) })
	}
	header.Children(func() {
		stepLeadIcon(stepIcon(s), s.Running() && !ch.WaitingPrompt)
		stepLabel(s, title, change, standalone, open)
		ch.statusMark(s)
		if jump {
			ui.Icon(iconForward).Style(style.Width(16), style.Height(16), style.TextColor(widget.Of().PrimaryText), style.NoShrink(standalone))
		} else if open != nil {
			widget.FoldChevron(open.Get, 16)
		}
	})
	if standalone || s.Running() {
		ch.workRunning[row] = header
	}
	if fold == nil {
		return
	}
	if standalone && s.Kind == items.Thinking && !s.Thinking {
		if excerpt := sessionproto.ThinkingPreviewExcerpt(s.Text, sessionproto.MaxThinkingExcerptRunes); excerpt != "" {
			ui.Show(func() bool { return !open.Get() }, func() {
				// 左内边距 39 DIP 与标题文本和展开后思考正文左缘对齐。
				ch.collapsedThinkingPreview(excerpt, 3, false, 0, 14, 10, 39, func() {
					open.Set(true)
					ch.list.HoldPlace()
				})
			})
		}
	}
	fold.Panel(func(panel ui.Element) {
		panel.Style(style.Width(style.Fill))
		if !standalone {
			panel.Style(style.Padding(0, 0, 8, 25))
		} else if change != nil {
			panel.Style(style.Padding(6, 14, 10, 14))
		} else {
			// 左内边距 14 + 图标 15 + 间距 10 = 39 DIP，详情与标题左缘对齐。
			panel.Style(style.Padding(6, 14, 10, 39))
		}
		if change != nil {
			ch.changeCard(s, change, false)
		} else {
			panel.Style(style.Gap(4))
			ui.DynamicOn(func() string { return ch.stepBody(s, locale) }, func(text string) { ch.stepDetailView(s, text) })
			if s.Kind == items.Tool && s.ID != "" && ch.StepOutput != nil {
				ch.liveStepOutputView(s)
			}
		}
	})
}

func stepLabel(s items.Step, title string, change *changeView, standalone bool, open *ui.Signal[bool]) {
	switch {
	case change != nil:
		ui.Row().Style(style.Grow(1), style.Gap(8), style.Align(style.Center)).Children(func() {
			stepTitleText(title)
			changeCounts(change)
		})
	case standalone && s.Kind == items.Thinking && s.Thinking && open != nil:
		stepTitleText(func() string {
			if !open.Get() {
				if preview := sessionproto.ThinkingPreviewLine(s.Text); preview != "" {
					return preview
				}
			}
			return title
		}).Style(style.Grow(1))
	default:
		stepTitleText(title).Style(style.Grow(1))
	}
}

func stepText(s items.Step, locale string) (title string, expandable bool) {
	if s.Diff != nil {
		return lookOf(s, locale).title, true
	}
	if s.Kind == items.Thinking {
		switch {
		case s.Thinking:
			title = locales.ChatThinking()
		case s.Seconds != nil:
			title = locales.ChatThinkingDoneIn(*s.Seconds)
		default:
			title = locales.ChatThinkingDone()
		}
		return title, strings.TrimSpace(s.Text) != ""
	}
	return lookOf(s, locale).title, s.HasDetail || len(s.Input) > 0 || len(s.Images) > 0 || strings.TrimSpace(s.ResultSaid(locale)) != "" || s.Path != "" || (s.Running() && isLiveCommandStep(s))
}

func isLiveCommandStep(s items.Step) bool {
	return s.Kind == items.Tool && s.ID != "" && s.Icon == string(transcript.IconTerminal) && s.PhoneTool == ""
}

func (ch *Chat) liveStepOutputView(s items.Step) {
	wantWatch := func() bool {
		if ch.StepOutputRevision != nil {
			ch.StepOutputRevision()
		}
		if s.Running() && isLiveCommandStep(s) {
			return true
		}
		return ch.HasRunningBgTask != nil && ch.HasRunningBgTask(s.ID)
	}
	ui.Show(wantWatch, func() {
		ch.trackStepOutputWatch(s.ID)
		type outKey struct {
			text      string
			total     int64
			truncated bool
			wrap      bool
		}
		ui.DynamicOn(func() outKey {
			if ch.StepOutputRevision != nil {
				ch.StepOutputRevision()
			}
			out, ok := ch.StepOutput(s.ID)
			if !ok || out.Error != "" {
				return outKey{wrap: ch.wrapLines()}
			}
			text := strings.TrimRight(out.Text, " \t\r\n")
			return outKey{text: text, total: out.TotalBytes, truncated: out.Truncated, wrap: ch.wrapLines()}
		}, func(v outKey) {
			if v.text == "" {
				return
			}
			ch.liveStepOutputBlock(v.text, v.total, v.truncated)
		})
	})
}

func (ch *Chat) stepWatchable(stepID string) bool {
	if ch.HasRunningBgTask != nil && ch.HasRunningBgTask(stepID) {
		return true
	}
	for _, it := range ch.items {
		if it.Kind != items.Work {
			continue
		}
		for _, s := range it.Steps {
			if s.ID == stepID && s.Running() && isLiveCommandStep(s) {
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

func (ch *Chat) liveStepOutputBlock(text string, total int64, truncated bool) {
	k := widget.Of()
	ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Margin(2, 0, 0, 0)).Children(func() {
		ui.Text(OutputHeader(total, truncated)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true))
		if ch.wrapLines() {
			ch.SelectableContent(func() ui.Element {
				return widget.OutputSurface(k).Paint(ui.Box()).Style(style.Width(style.Fill), style.Overflow(style.Clip), style.Padding(8, 10)).Selectable().Children(func() {
					widget.OutputText(text).Style(style.Width(style.Fill))
				})
			})
			return
		}
		widget.OutputSurface(k).Paint(widget.ScrollRow().Key("step-live-output")).Style(style.Width(style.Fill)).Selectable().Children(func() {
			ui.Box().Style(style.Padding(8, 10)).Children(func() {
				widget.OutputText(text).Style(style.NoWrap(true))
			})
		})
	})
}

type thinkingPreviewKey struct {
	pure          bool
	thinkingCount int
	lastID        string
	lastText      string
	totalLen      int
	multiHash     uint64
}

type thinkingPreviewEntry struct {
	key    thinkingPreviewKey
	stepID string
	text   string
}

func fnv1aAddString(h uint64, s string) uint64 {
	const prime = 1099511628211
	for i := range len(s) {
		h ^= uint64(s[i])
		h *= prime
	}
	h ^= 0
	return h * prime
}

func thinkingPreviewSig(steps []items.Step, pure bool) thinkingPreviewKey {
	key := thinkingPreviewKey{pure: pure}
	for _, s := range steps {
		if s.Kind != items.Thinking || s.Text == "" {
			continue
		}
		key.thinkingCount++
		key.totalLen += len(s.Text)
		key.lastID = s.ID
		key.lastText = s.Text
	}
	if key.thinkingCount > 1 {
		const offset64 = 14695981039346656037
		h := uint64(offset64)
		for _, s := range steps {
			if s.Kind != items.Thinking || s.Text == "" {
				continue
			}
			h = fnv1aAddString(h, s.ID)
			h = fnv1aAddString(h, s.Text)
		}
		key.multiHash = h
	}
	return key
}

func (ch *Chat) collapsedThinking(itemID string, steps []items.Step, tools int, running *items.Step, compact bool, groupOpen *ui.Signal[bool]) {
	if running != nil && running.Kind == items.Thinking {
		return
	}
	pure := tools == 0
	sig := thinkingPreviewSig(steps, pure)
	if sig.thinkingCount == 0 {
		return
	}
	var stepID, text string
	if itemID != "" {
		if cached, ok := ch.thinkingPreviews[itemID]; ok && cached.key == sig {
			stepID, text = cached.stepID, cached.text
		} else {
			if pure {
				stepID, text = pureThinkingStepsExcerpt(steps)
			} else {
				stepID, text = latestThinkingStepPreview(steps)
			}
			ch.thinkingPreviews[itemID] = thinkingPreviewEntry{key: sig, stepID: stepID, text: text}
		}
	} else if pure {
		stepID, text = pureThinkingStepsExcerpt(steps)
	} else {
		stepID, text = latestThinkingStepPreview(steps)
	}
	if text == "" {
		return
	}
	top, right, bottom, left := float32(0), float32(14), float32(8), float32(14)
	if compact {
		top, right, bottom, left = 2, 0, 6, 0
	}
	maxLines := 1
	withIcon := true
	if pure {
		maxLines = 3
		withIcon = false
	}
	ch.collapsedThinkingPreview(text, maxLines, withIcon, top, right, bottom, left, func() {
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
			style.Cursor(style.CursorPointer),
		).FocusRingOffset(-2).OnClick(onClick)
	if withIcon {
		b.Style(style.Gap(6), style.Align(style.Center))
	} else {
		b.Style(style.Align(style.Start))
	}
	b.Children(func() {
		if withIcon {
			ui.Icon(iconThinking).Style(style.Width(13), style.Height(13), style.TextColor(k.Tertiary), style.NoShrink(true))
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
		ch.SelectableContent(func() ui.Element {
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
	output := func() ui.Element {
		return widget.OutputText(detail).Style(style.LineHeight(1.2), style.TextColor(k.Secondary))
	}
	if ch.wrapLines() {
		ch.SelectableContent(func() ui.Element {
			return widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Box()).Style(style.Width(style.Fill), style.Padding(8, 10)).Selectable().Children(func() {
				output().Style(style.Width(style.Fill))
			})
		})
		return
	}
	widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(widget.ScrollRow().Key("step-detail")).Style(style.Width(style.Fill)).Selectable().Children(func() {
		ui.Box().Style(style.Padding(8, 10)).Children(func() {
			output().Style(style.NoWrap(true))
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
	widget.NumericMeta(func() string { return tasks.FormatElapsedIn(c.Locale(), elapsed.Get()) }, widget.Of().Secondary)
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
