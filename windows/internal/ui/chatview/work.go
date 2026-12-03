package chatview

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/mathtex"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// ink 是时间线里弱化的颜色：边框、标题字、图标，由主文字色调淡（数值同手机版 ChatItems.kt 的工作组卡片）。
type ink struct {
	border, muted, icon ui.Color
}

func inkOf(t *ui.Theme) ink {
	if t.Dark {
		return ink{ui.RGBA(255, 255, 255, 0.10), ui.RGBA(255, 255, 255, 0.56), ui.RGBA(255, 255, 255, 0.50)}
	}
	return ink{ui.RGBA(0, 0, 0, 0.065), ui.RGBA(0, 0, 0, 0.52), ui.RGBA(0, 0, 0, 0.45)}
}

// collapsedCards：工作组折叠时，在摘要下面直接露出的改动最多几处。
const collapsedCards = 3

// workGroup 画一组连续的思考与工具调用：圆角细边框的卡片，默认折叠成一行摘要，点开是逐步的时间线；
// 折叠着也直接露出改了哪些文件。工具结果里的图（Read 打开的图片、截图）不收在卡片里，画在卡片下面（workImages）。
func (ch *Chat) workGroup(c *ui.Context, it items.Item, row int) {
	t := c.Theme()
	k := inkOf(t)
	open := ch.flag("work:"+it.ID, ch.ExpandWork)
	running := lastRunning(it.Steps)
	widget.Surface{Shape: widget.ShapeRow, Edge: k.border}.Paint(ui.Column(c)).FillWidth().MarginY(4).Clip().Children(func() {
		p := ui.CollapsibleBase(c, open)
		if p.Trigger.Changed() {
			// 点开最后一张卡时，点的那一行留在原处，不跟着底部往上跑
			ch.list.HoldPlace()
		}
		const summaryHeight = 42
		p.Trigger.MinHeight(summaryHeight).Padding(0, 14).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).Children(func() {
			ic := iconDone
			if running != nil {
				ic = stepIcon(*running)
			}
			stepLeadIcon(c, ic, running != nil && !ch.WaitingPrompt)
			stepTitleText(c, workTitle(it.Steps, running)).Grow(1)
			ch.runningStepElapsed(c, running)
			if *open {
				ui.Box(c).Size(17, 17).Shrink(0) // 给同一位置的整组收起按钮留空
			} else {
				chevron(c, p.Progress())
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
			ui.Box(c).FillWidth().Height(1).Background(k.border).Margin(0, 0, 4, 0)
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
	ui.Row(c.Key("work-images")).Wrap().Gap(8).Margin(4, 0, 6, 0).MaxWidthPercent(100).Children(func() {
		for at, im := range all {
			if ch.waitsForTap(im) {
				ui.Box(c.Key(at)).Children(func() { ch.remotePrompt(c, im) })
			} else {
				ch.opensImage(c, ui.Box(c.Key(at)), all, at).Children(func() { ch.picture(c, im) })
			}
		}
	})
}

// workTitle 是工作组标题行的字：在跑的是哪一步，或者做完了几步。
func workTitle(steps []items.Step, running *items.Step) string {
	tools := 0
	for _, s := range steps {
		if s.Kind == items.Tool {
			tools++
		}
	}
	switch {
	case running != nil && running.Kind == items.Tool:
		return locales.ChatWorkRunningStep(tools, lookOf(*running).title)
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
	return lookOf(s).icon
}

// stepRow 画时间线里的一步：改文件的直接是红绿对比；发起子代理的点了进子代理查看页；别的点开看详情。
func (ch *Chat) stepRow(c *ui.Context, s items.Step) {
	if v := ch.changeView(s); v != nil {
		ch.editStepRow(c, s, v)
		return
	}
	t := c.Theme()
	locale := c.Locale()
	title, expandable := stepText(s, locale)
	header := func(progress float32, expandable bool) {
		stepLeadIcon(c, stepIcon(s), s.Running() && !ch.WaitingPrompt)
		stepTitleText(c, title).Grow(1)
		ch.statusMark(c, s)
		if expandable {
			chevron(c, progress)
		}
	}
	path := s.FilePath()
	rowStyle := func(e ui.Element) ui.Element {
		e = e.FillWidth().MinHeight(34).Gap(10).AlignItems(ui.Center).Radius(8)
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
			ui.Icon(c, iconForward).FontSize(16).TextColor(t.Accent)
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
		ch.stepDetailView(c, s, ch.stepBody(s, locale))
	})
	if panel.Valid() {
		panel.FillWidth().Gap(8).Padding(0, 0, 8, 25)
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
	return lookOf(s).title, len(s.Input) > 0 || strings.TrimSpace(s.ResultSaid(locale)) != "" || s.FilePath() != ""
}

// detailText 是按界面语言 locale 算好的展开后的文字。
type detailText struct{ locale, text string }

// stepBody 是留着结果的 stepBody：工具调用展开后的文字要整理整份参数（Write 是整个文件），展开着时每帧都画，
// 所以算过一次就留着，条目换掉时丢掉（见 Chat.forget）。
func (ch *Chat) stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	if d, ok := ch.details[s.ID]; ok && d.locale == locale {
		return d.text
	}
	text := stepBody(s, locale)
	ch.details[s.ID] = detailText{locale, text}
	return text
}

// stepBody 是一步展开后的文字：思考的正文；工具调用的参数说明接结果，展开时才算。
func stepBody(s items.Step, locale string) string {
	if s.Kind == items.Thinking {
		return s.Text
	}
	return stepDetail(ToolDetail(s.Name, s.Input), s.ResultSaid(locale))
}

// stepDetailView 是一步展开后的样子：思考按 Markdown 排成淡色字，工具调用是等宽字的灰底块（结果里的图在卡片下面，见 workImages）；
// 参数里没有可说明的、也没有结果时不画块。
func (ch *Chat) stepDetailView(c *ui.Context, s items.Step, detail string) {
	t := c.Theme()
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
	bg := t.Text.Alpha(0.035)
	if t.Dark {
		bg = t.Text.Alpha(0.06)
	}
	ui.Text(c, detail).Selectable().Font(widget.Mono).FontSize(11.5).LineHeight(1.2).TextColor(t.Text.Alpha(0.78)).
		FillWidth().Padding(8, 10).Radius(10).Background(bg)
}

// statusMark 是工具调用标题行末尾的状态与耗时：还在跑的显示已执行时间（每秒刷新）；
// 已完成或失败的显示绿点/红点标签，耗时满 1 秒时附带总耗时；思考步骤没有。
func (ch *Chat) statusMark(c *ui.Context, s items.Step) {
	if s.Kind != items.Tool {
		return
	}
	if s.Running() {
		ch.runningStepElapsed(c, &s)
		return
	}
	t := c.Theme()
	var dot ui.Color
	var label string
	switch s.Status {
	case items.ToolSuccess:
		dot, label = t.Success, locales.ChatStepDone()
	case items.ToolFailed:
		dot, label = t.Danger, locales.ChatStepFailed()
	default:
		return
	}
	if elapsed := ch.stepElapsedText(c, s); elapsed != "" {
		label += " · " + elapsed
	}
	ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, label).FontSize(12).TextColor(t.Text.Alpha(0.7)).SingleLine()
	})
}

func (ch *Chat) runningStepElapsed(c *ui.Context, running *items.Step) {
	if running == nil || running.Kind != items.Tool || running.StartedAt <= 0 {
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
	ui.Text(c, text).FontSize(12).TextColor(inkOf(c.Theme()).muted).SingleLine().Shrink(0)
}

// chevron 是展开箭头：收着朝右，展开时转到朝下；progress 是展开到了哪（0 到 1）。
func chevron(c *ui.Context, progress float32) {
	ui.Icon(c, iconChevron).FontSize(17).TextColor(c.Theme().TextMuted.Alpha(0.7)).Rotate(-90 + 90*progress).Shrink(0)
}

// stepLeadIcon 画工作组或步骤行首的图标：进行中时用强调色并在绘制层按 widget.StepTick 做轻度呼吸，只重画该图标而不重建整窗。
func stepLeadIcon(c *ui.Context, ic *ui.SVG, active bool) {
	t := c.Theme()
	if !active {
		ui.Icon(c, ic).FontSize(15).TextColor(inkOf(t).icon).Shrink(0)
		return
	}
	color := t.Accent
	ui.Box(c).Size(15, 15).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		phase := widget.PaintStep(p, 16)
		p.Icon(ic, r, color.Alpha(0.35+0.65*triangle(phase)))
	})
}

// stepTitleText 是工作组或步骤的单行省略标题。
func stepTitleText(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(13.5).TextColor(inkOf(c.Theme()).muted).SingleLine().Ellipsis("…").Shrink(1)
}
