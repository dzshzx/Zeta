package chatview

import (
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// collapsedCards：工作组折叠时，在摘要下面直接露出的改动最多几处。
const collapsedCards = 3

// workGroup 画一组连续的思考与工具调用：圆角细边框的卡片，默认折叠成一行摘要，点开是逐步的时间线；
// 折叠着也直接露出改了哪些文件。工具结果里的图（Read 打开的图片、截图）不收在卡片里，画在卡片下面（workImages）。
func (ch *Chat) workGroup(c *ui.Context, it items.Item, row int) {
	k := widget.Of(c)
	open := ch.flag("work:"+it.ID, ch.ExpandWork)
	running := lastRunning(it.Steps)
	widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(ui.Column(c)).FillWidth().MarginY(4).Clip().Children(func() {
		p := ui.CollapsibleBase(c, open)
		if p.Trigger.Changed() {
			// 点开最后一张卡时，点的那一行留在原处，不跟着底部往上跑
			ch.list.HoldPlace()
		}
		const summaryHeight = 42
		p.Trigger.MinHeight(summaryHeight).Padding(0, 14).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).FocusRingOffset(-2).Children(func() {
			ic := iconDone
			if running != nil {
				ic = stepIcon(*running)
			}
			stepLeadIcon(c, ic, running != nil && !ch.WaitingPrompt)
			stepTitleText(c, workTitle(it.Steps, running, c.Locale())).Grow(1)
			ch.runningStepElapsed(c, running)
			if *open {
				ui.Box(c).Size(16, 16).Shrink(0) // 给同一位置的整组收起按钮留空
			} else {
				widget.FoldChevronProgress(c, p.Progress(), 16)
			}
		})
		if *open {
			// 按钮与摘要共用一行，但直接属于整张卡：摘要滚走后它还能留在视野里，卡片滚走时一起离开。
			p.Trigger.Margin(0, 0, -summaryHeight, 0)
			b := widget.IconButton(c.Key("collapse-work"), widget.IconChevronUp, locales.ChatCollapse())
			b.AlignSelf(ui.End).Margin(5, 6, 5, 0).Sticky().Top(ch.Top)
			if !b.Hovered() && !b.Pressed() {
				b.Background(ch.surface(c)) // 卡片本身透明，按钮底色同卡片底下那一层，浮在步骤上时盖住底下的字
			}
			b.OnClick(func() {
				*open = false
				ch.list.ScrollTo(row, ui.Start)
			})
		}
		if !*open && p.Progress() == 0 {
			ch.collapsedChanges(c, it.Steps, open)
		}
		panel := p.Panel(func() {
			ui.Box(c).FillWidth().Height(1).Background(k.Divider).Margin(0, 0, 4, 0)
			for _, s := range it.Steps {
				ui.Column(c.Key(s.ID)).FillWidth().Children(func() { ch.stepRow(c, s) })
			}
		})
		if panel.Valid() {
			panel.FillWidth().Padding(0, 14, 8, 14)
		}
	})
	ch.workImages(c, it.Steps)
}

// workImages 画一组工具结果里的全部图：卡片下面一行（放不下折行），按步骤先后；点了看大图，左右翻的是这一组的全部图。
func (ch *Chat) workImages(c *ui.Context, steps []items.Step) {
	var all []items.Image
	for _, s := range steps {
		all = append(all, s.Images...)
	}
	if len(all) == 0 {
		return
	}
	ch.imageGroupRow(c, "work-images", 4, 6, all, all, 0)
}

// workTitle 是工作组标题行的字：在跑的是哪一步，或者做完了几步。
func workTitle(steps []items.Step, running *items.Step, locale string) string {
	tools := 0
	for _, s := range steps {
		if s.Kind == items.Tool {
			tools++
		}
	}
	switch {
	case running != nil && running.Kind == items.Tool:
		return locales.ChatWorkRunningStep(tools, lookOf(*running, locale).title)
	case running != nil:
		return locales.ChatThinking()
	case tools > 0:
		return locales.ChatStepsDone(tools)
	}
	return locales.ChatThinkingDone()
}

// lastRunning 是组里最后一个还在进行的步骤，没有时为 nil。
func lastRunning(steps []items.Step) *items.Step {
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].Running() {
			return &steps[i]
		}
	}
	return nil
}

func stepIcon(s items.Step) *ui.SVG {
	if s.Kind == items.Thinking {
		return iconThinking
	}
	return toolIcon(s.Icon)
}

// stepRow 画时间线里的一步：改文件的直接是红绿对比；发起子代理的点了进子代理查看页；别的点开看详情。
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
	path := s.FilePath()
	rowStyle := func(e ui.Element) ui.Element {
		e = widget.Surface{Shape: widget.ShapeControl}.Paint(e).FillWidth().MinHeight(34).Gap(10).AlignItems(ui.Center)
		if path != "" {
			e.Tooltip(path).ContextMenu(func(m *ui.Menu) { CopyFilePathItem(c, m, path) })
		}
		return e
	}
	if s.Subagent && ch.OpenSubagent != nil {
		open := ch.OpenSubagent
		b := rowStyle(ui.ButtonBase(c)).Label(title).Description(locales.ChatViewSubagentSteps()).Cursor(ui.CursorPointer)
		b.Children(func() {
			header(0, false)
			ui.Icon(c, iconForward).Size(16, 16).TextColor(k.PrimaryText)
		})
		b.OnClick(func() { open(s.ID) })
		return
	}
	if !expandable {
		rowStyle(ui.Row(c)).Children(func() { header(0, false) })
		return
	}
	open := ch.flag("step:"+s.ID, false)
	p := ui.CollapsibleBase(c, open)
	if p.Trigger.Changed() {
		ch.list.HoldPlace()
	}
	rowStyle(p.Trigger).Cursor(ui.CursorPointer).Children(func() { header(p.Progress(), true) })
	panel := p.Panel(func() {
		ch.stepDetailView(c, s, ch.stepBody(c, s, locale))
	})
	if panel.Valid() {
		panel.FillWidth().Gap(4).Padding(0, 0, 8, 25)
	}
}

// stepText 是一步的标题，和它有没有展开后的内容：思考有正文，工具调用有参数或结果（核心写的结果按界面语言 locale 出字）。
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
	return lookOf(s, locale).title, s.HasDetail || len(s.Input) > 0 || strings.TrimSpace(s.ResultSaid(locale)) != "" || s.FilePath() != ""
}

const toolDetailRetryDelay = 2 * time.Second

// detailText 是按界面语言 locale 算好的展开后的文字。
type detailText struct{ locale, text string }

// DetailEntry 是步骤或待确认请求按需拉取核心详情的异步缓存项（含按界面语言失效与失败退避重试）。
type DetailEntry struct {
	mu         sync.Mutex
	id         string
	locale     string
	text       string
	done       bool
	retryAt    time.Time
	wasRunning bool
	err        error
}

func (e *DetailEntry) staleWhenUpdated() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.done && (e.err != nil || (e.wasRunning && e.text == ""))
}

func (e *DetailEntry) reuse(c *ui.Context, id, locale string, running bool, now time.Time) (string, bool) {
	e.mu.Lock()
	eid, loc, text, done, retryAt, wasRunning, err := e.id, e.locale, e.text, e.done, e.retryAt, e.wasRunning, e.err
	e.mu.Unlock()
	if eid != id || loc != locale {
		return "", false
	}
	if !done {
		return "", true
	}
	if err != nil {
		if !now.Before(retryAt) {
			return "", false
		}
		c.After(retryAt.Sub(now))
		return "", true
	}
	if text == "" && wasRunning && !running {
		return "", false
	}
	return text, true
}

// Resolve 复用兼容当前请求与语言的缓存项，或在未命中、退避到期、运行中空结果已结束时发起异步拉取，返回当前正文与应持有的缓存项。
func (e *DetailEntry) Resolve(
	c *ui.Context,
	id, locale string,
	running bool,
	nowFn func() time.Time,
	wg *sync.WaitGroup,
	load func(id, locale string) (string, error),
) (string, *DetailEntry) {
	if nowFn == nil {
		nowFn = time.Now
	}
	if e != nil {
		if ready, ok := e.reuse(c, id, locale, running, nowFn()); ok {
			return ready, e
		}
	}
	next := &DetailEntry{id: id, locale: locale, wasRunning: running}
	services := c.Services()
	if wg != nil {
		wg.Add(1)
	}
	go func() {
		if wg != nil {
			defer wg.Done()
		}
		text, err := load(id, locale)
		next.mu.Lock()
		next.text, next.err, next.done = text, err, true
		if err != nil {
			next.retryAt = nowFn().Add(toolDetailRetryDelay)
		}
		next.mu.Unlock()
		services.Invalidate()
	}()
	return "", next
}

// stepBody 缓存单步展开文本：当存在 LoadToolDetail 且步骤标明 has_detail 时按需异步拉取并在会话内缓存；
// 离线或旧核心场景保留同步计算与 ch.details 缓存。
func (ch *Chat) stepBody(c *ui.Context, s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	if ch.LoadToolDetail != nil && s.ID != "" && s.HasDetail {
		return stepDetail(ch.asyncToolDetail(c, s, locale), s.ResultSaid(locale))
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

func (ch *Chat) asyncToolDetail(c *ui.Context, s items.Step, locale string) string {
	if ch.toolDetails == nil {
		ch.toolDetails = map[string]*DetailEntry{}
	}
	text, entry := ch.toolDetails[s.ID].Resolve(c, s.ID, locale, s.Status == items.ToolRunning, ch.Now, &ch.detailPending, ch.LoadToolDetail)
	ch.toolDetails[s.ID] = entry
	return text
}

// stepBody 是一步展开后的文字：思考的正文；工具调用的参数说明接结果，展开时才算。
func stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	return stepDetail(ToolDetail(s.Name, s.Input, locale), s.ResultSaid(locale))
}

// stepDetailView 是一步展开后的样子：思考按 Markdown 排成淡色字，工具调用是等宽字的灰底块（结果里的图在卡片下面，见 workImages）；
// 参数里没有可说明的、也没有结果时不画块。
func (ch *Chat) stepDetailView(c *ui.Context, s items.Step, detail string) {
	if s.Kind == items.Thinking {
		markdown.View(c, mathtex.Source(detail), &ch.thinking).FillWidth()
		return
	}
	if path := s.FilePath(); path != "" {
		filePathBar(c, path, "")
	}
	if detail == "" {
		return
	}
	k := widget.Of(c)
	widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Box(c)).FillWidth().Padding(8, 10).Selectable().Children(func() {
		ui.Text(c, detail).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.2).TextColor(k.Secondary).FillWidth()
	})
}

// statusMark 是工具调用标题行末尾的状态与耗时：还在跑的显示已执行时间（每秒刷新）；
// 完成是常态，不标状态，只在耗时满 1 秒时显示耗时；失败显示红点标签，耗时满 1 秒时附带总耗时；思考步骤没有。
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

// stepElapsedText 返回工具步骤的耗时文字（按界面语言）：进行中时始终返回已执行时间，
// 已完成时耗时满 1 秒才返回，其余情况返回空串。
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

func stepElapsedLabel(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(widget.SizeBodyXS).TextColor(widget.Of(c).Secondary).SingleLine().Shrink(0)
}

// stepLeadIcon 画工作组或步骤行首的图标：进行中时用强调色并在绘制层按 widget.StepTick 做轻度呼吸，只重画该图标而不重建整窗。
func stepLeadIcon(c *ui.Context, ic *ui.SVG, active bool) {
	k := widget.Of(c)
	if !active {
		ui.Icon(c, ic).Size(15, 15).TextColor(k.Tertiary).Shrink(0)
		return
	}
	color := k.Primary
	ui.Box(c).Size(15, 15).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		phase := widget.PaintStep(p, 16)
		p.Icon(ic, r, color.Alpha(0.35+0.65*triangle(phase)))
	})
}

// stepTitleText 是工作组或步骤的单行省略标题。
func stepTitleText(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Secondary).SingleLine().Ellipsis("…").Shrink(1)
}
