package chatpage

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// subagentView 是子代理页的界面状态（同手机版 SubagentScreen.kt）：看着 Agent 调用 toolUseID 发起的子代理，
// 它的记录用聊天列表画（条目和聊天里的一样，它又派的子代理也能点进去）。
type subagentView struct {
	toolUseID string
	conv      *chat.Conversation
	list      *chatview.Chat
	// rev 是套给列表的那一版（chat.Subagent.Rev）；failed 是没看上的原因。
	rev    int
	failed string
	// promptOpen：交给它的指令展开了。
	promptOpen bool
}

func (a *Page) openSubagent(p *chatPane, toolUseID string) {
	v := &subagentView{toolUseID: toolUseID, conv: p.src.Conv, list: chatview.New()}
	v.list.Now = a.now
	v.list.LoadImage, v.list.LoadInlineImage = p.list.LoadImage, p.list.LoadInlineImage
	v.list.LoadMarkdownImage = a.hub.MarkdownImageLoader(p.src.Backend, p.src.Conv, toolUseID)
	v.list.LoadToolDetail = a.toolDetailLoader(p.src.Backend, p.src.Conv, toolUseID)
	v.list.OpenLink = p.list.OpenLink
	v.list.AutoLoadRemote = p.list.AutoLoadRemote
	v.list.WrapLines = p.list.WrapLines
	v.list.SetWrapLines = p.list.SetWrapLines
	v.list.OpenSubagent = func(id string) { a.openSubagent(p, id) }
	v.list.OpenConversation = p.list.OpenConversation
	v.list.OpenImages = func(list []items.Image, index int) { a.openImages(v.list, list, index) }
	v.list.OnOpenFile = p.list.OnOpenFile
	v.list.NewSVGWebView = p.list.NewSVGWebView
	v.list.Files = a.images
	a.wireStores(v.list, p.src.Backend, p.convID, toolUseID, paneSessionFn(p))
	v.list.ExpandWork = true
	// 内容最宽同设置页，步骤连成一张卡片
	v.list.Width, v.list.Framed = widget.PageWidth, true
	p.pages.stack = append(p.pages.stack, subpage{agent: v})
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.SubagentTarget(toolUseID), true)
	}, func(err error) { v.failed = err.Error() })
}

// follow 把列表跟到子代理 s 这一版：照协议层收到的增量一段段换（文件改动的对比只丢换掉的那几步），
// 整份推来过、差得太多或对不上时整份换。
func (v *subagentView) follow(s chat.Subagent) {
	changes, ok := s.ChangesSince(v.rev)
	for _, ch := range changes {
		if ch.Full {
			v.list.SetItems(ch.Items)
		} else if v.list.Splice(ch.At, ch.Remove, ch.Items) != nil {
			ok = false
			break
		}
	}
	if !ok {
		v.list.SetItems(s.Items)
	}
	v.rev = s.Rev
}

// subagentState 是概要卡片上的状态：核心给的结论（conv.subagent 的 state）换成文案，在跑和结局照任务的说法（taskState）。
// 还没推来时是正在读取。协同工作板的成员照看板的说法（工作中、等待、已终止）。
func subagentState(s chat.Subagent) (string, widget.StatusTone) {
	if s.SwarmStatus != "" {
		t := widget.StatusDisabled
		switch s.State {
		case sessionproto.SubagentRunning:
			t = widget.StatusRunning
		case sessionproto.SubagentFailed:
			t = widget.StatusError
		}
		return chat.SwarmStatusText(s.SwarmStatus, i18n.Locale()), t
	}
	switch s.State {
	case sessionproto.SubagentRunning:
		return taskState(tasks.StateRunning, false)
	case sessionproto.SubagentWaiting:
		return locales.SubagentStateWaiting(), widget.StatusNeutral
	case sessionproto.SubagentCompleted, sessionproto.SubagentFailed, sessionproto.SubagentStopped:
		return taskState(tasks.State(s.State), false)
	case sessionproto.AgentNodeKilled:
		return locales.SubagentStateKilled(), widget.StatusDisabled
	case sessionproto.SubagentReadFailed:
		return locales.SubagentStateReadFailed(), widget.StatusError
	case sessionproto.SubagentMissing:
		return locales.SubagentStateMissing(), widget.StatusDisabled
	case sessionproto.SubagentLoading, "":
		// 空串是第一次推送还没到
		return locales.SubagentStateLoading(), widget.StatusDisabled
	}
	// unfinished 和认不出的值（核心以后加的）
	return locales.SubagentStateUnfinished(), widget.StatusDisabled
}

func noStepsText(s chat.Subagent, failed string) string {
	switch {
	case failed != "":
		return locales.SubagentWatchFailed(failed)
	case s.State == sessionproto.SubagentMissing:
		return locales.SubagentMissing()
	case s.State == sessionproto.SubagentReadFailed:
		return s.Failure
	case s.State == sessionproto.SubagentLoading, s.State == "":
		return locales.CommonLoading()
	}
	return locales.SubagentNoSteps()
}

// subagentPage 是子代理页：顶上是概要（说明、状态、类型、模型、工具调用；它在后台任务清单里时另有用时、所属对话和停止）
// 和交给它的指令，下面是它的步骤，
// 和聊天里的条目一样画，装在一张白色卡片里，卡片跟着步骤的多少长；运行中最后一行在转。整页一起滚动（同手机版）：
// 概要和指令是聊天列表的头部（Header），还没有步骤时头部下面是说明卡片。
func (a *Page) subagentPage(p *chatPane, v *subagentView) {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
	current := func() chat.Subagent {
		if p.src.Conv != nil {
			s, _ := p.src.Conv.Subagent(v.toolUseID)
			return s
		}
		return chat.Subagent{}
	}
	syncList := func() {
		if p.src.Conv != v.conv {
			v.conv = p.src.Conv
			v.list.LoadInlineImage = p.list.LoadInlineImage
			v.list.LoadMarkdownImage = a.hub.MarkdownImageLoader(p.src.Backend, p.src.Conv, v.toolUseID)
			v.list.LoadToolDetail = a.toolDetailLoader(p.src.Backend, p.src.Conv, v.toolUseID)
		}
		s := current()
		if s.Rev != v.rev {
			v.follow(s)
		}
	}
	syncList()
	ui.Watch(viewstate.Changes(), func(uint64, uint64) { syncList() })
	widget.Header(locales.SubagentTitle(), func() { a.back(p) })
	l := v.list
	l.Header = func() {
		ui.DynamicOn(viewstate.Changes(), func(uint64) {
			s := current()
			var task *tasks.Task
			if t, listed := p.state.AgentTask(v.toolUseID); listed {
				task = &t
				if t.Running() {
					ui.OnCleanup(c.After(time.Second, viewstate.Refresh))
				}
			}
			a.subagentHead(p, v, s, task)
			if len(l.Items()) == 0 {
				noSteps(v, s)
			}
		})
	}
	l.Footer = func() {
		ui.Show(viewstate.Bind(func() bool { return current().State == sessionproto.SubagentRunning }), func() { working().Style(style.Padding(10, 0, 14, 0)) })
	}
	l.View().Style(style.Grow(1), style.MinHeight(0))
}

func (a *Page) subagentHead(p *chatPane, v *subagentView, s chat.Subagent, task *tasks.Task) {
	// 概要由核心给：记录旁的 meta 还没读到时它先用发起子代理的 Agent 调用的参数填上；核心的第一份还没推到时中枢用任务清单里的垫上
	var meta chat.SubagentMeta
	if s.Meta != nil {
		meta = *s.Meta
	}
	meta.Description = cmp.Or(meta.Description, locales.SubagentTitle())
	a.subagentSummary(p, s, meta, task)
	if s.Error != "" {
		textBlock(locales.TasksError(), s.Error, false, true)
	}
	if s.Prompt != "" {
		promptBlock(v, s.Prompt)
	}
	title := locales.SubagentSteps()
	if s.Skipped > 0 {
		title = locales.SubagentStepsSkipped(s.Skipped)
	}
	widget.SectionHeading(title).Style(style.Padding(8, 32, 8, 32))
}

// subagentSummary 是概要卡片：第一行说明和状态，第二行类型、模型、思考强度、工具调用次数（知道的才列）。手机版一项一行，
// 桌面版宽，压成两行。它在后台任务清单里（task 不为 nil）时下面另有用时、所属对话，运行中最后是停止。
func (a *Page) subagentSummary(p *chatPane, s chat.Subagent, meta chat.SubagentMeta, task *tasks.Task) {
	k := widget.Of()
	description := meta.Description
	var facts []string
	if meta.AgentType != "" {
		facts = append(facts, locales.SubagentKind(meta.AgentType))
	}
	if meta.Model != "" {
		facts = append(facts, locales.SubagentModel(a.modelDisplayName(p, meta.Model)))
	}
	if meta.Effort != "" {
		facts = append(facts, locales.SubagentEffort(claudecfg.EffortLabel(meta.Effort)))
	}
	if s.ToolUses > 0 {
		facts = append(facts, locales.SubagentToolUses(s.ToolUses))
	}
	widget.Group("", "", func(l *widget.List) {
		l.Custom(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2), style.Padding(4, 0)).Children(func() {
				ui.Text(description).Style(style.FontSize(widget.SizeHeadlineXS), style.TextColor(k.Text), style.MaxLines(2), style.Ellipsis("…")).Selectable()
				if len(facts) > 0 {
					ui.Text(strings.Join(facts, " · ")).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
				}
			})
			state, stateTone := subagentState(s)
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if stateTone == widget.StatusRunning {
					widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
				}
				ui.Text(state).Style(style.FontSize(widget.SizeBodyM), style.TextColor(widget.StatusTextColor(k, stateTone)), style.SingleLine(true), style.NoShrink(true))
			})
		})
		if task != nil {
			a.elapsedRow(l, *task)
			a.ownerAndStopRows(l, p, *task)
		}
	})
}

func promptBlock(v *subagentView, prompt string) {
	k := widget.Of()
	long := len([]rune(prompt)) > 160 || strings.Count(prompt, "\n") > 2
	widget.Group(locales.CommonPrompt(), "", func(*widget.List) {
		text := func() ui.Element {
			return ui.Text(prompt).Style(style.FontSize(widget.SizeBodyM), style.LineHeight(1.5), style.TextColor(k.Text), style.Width(style.Fill), style.Padding(12, 16))
		}
		switch {
		case !long:
			ui.Box().Style(style.Width(style.Fill)).Selectable().Children(func() { text() })
		case !v.promptOpen:
			text().Style(style.MaxLines(3), style.Ellipsis("…"), style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Label(locales.SubagentExpandPrompt()).
				OnClick(viewstate.Action(func() { v.promptOpen = true }))
		default:
			ui.ScrollView().Key("subagent/prompt").Style(style.Width(style.Fill), style.MaxHeight(240)).Selectable().Children(func() { text() })
			widget.SmallButton(locales.SubagentCollapse()).OnClick(viewstate.Action(func() { v.promptOpen = false })).Style(style.Margin(0, 16, 10, 16), style.AlignSelf(style.Start))
		}
	})
}

func noSteps(v *subagentView, s chat.Subagent) {
	widget.Group("", "", func(l *widget.List) {
		switch {
		case s.State == sessionproto.SubagentRunning:
			widget.LoadingRow(l, locales.SubagentWorking())
		case v.failed != "", s.State == sessionproto.SubagentReadFailed:
			widget.ErrorRow(l, noStepsText(s, v.failed), "", nil)
		case s.State == sessionproto.SubagentLoading, s.State == "":
			widget.LoadingRow(l, locales.CommonLoading())
		default:
			widget.EmptyRow(l, noStepsText(s, v.failed))
		}
	})
}

func working() ui.Element {
	return ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
		widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
		ui.Text(locales.SubagentWorking()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(widget.Of().Secondary))
	})
}
