package chatpage

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 聊天窗格里点进去的几页：后台任务列表、一个任务的详情、子代理的记录（同手机版 BackgroundTasksScreen.kt、SubagentScreen.kt）。
// 列表里点子代理直接是子代理页，任务详情页给后台命令和监视器用。
// 它们盖住聊天窗格，返回键一层层退回去；跟着窗格走，换了对话就都关掉。

// subpage 是盖着的一页：agent 是子代理页看着的子代理，task 是任务详情页，swarm 是协同工作板看板，
// agentTree 是多代理执行树与 /boost 流水线看板，workflow 是工作流页，artifacts 是对话产物页，doc 是点开的一份文档产物；都没有时是任务列表。
type subpage struct {
	task         *taskView
	agent        *subagentView
	swarm        *swarmView
	agentTree    *agentTreeView
	workflow     *workflowView
	artifacts    bool
	doc          *artifactDoc
	web          *webPreview
	archive      *archivePreview
	fileActivity *fileActivityView
	compaction   *compactionView
}

type taskView struct {
	id       string
	watching bool
	failed   string
}

type chatPages struct {
	stack []subpage
	stop  struct {
		open bool
		task tasks.Task
	}
}

func (p *chatPane) openTasks() {
	p.pages.stack = append(p.pages.stack, subpage{})
}

func (a *Page) openTask(p *chatPane, t tasks.Task) {
	v := &taskView{id: t.ID, watching: t.Readable()}
	p.pages.stack = append(p.pages.stack, subpage{task: v})
	if v.watching && !p.stepOutputWatches[t.ID] {
		a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Watch(ctx, chat.OutputTarget(t.ID), true)
		}, func(err error) { v.failed = err.Error() })
	}
}

func (a *Page) setStepOutputWatch(p *chatPane, stepID string, watch bool) {
	if p == nil || stepID == "" {
		return
	}
	if watch {
		if p.stepOutputWatches[stepID] {
			return
		}
		if p.stepOutputWatches == nil {
			p.stepOutputWatches = map[string]bool{}
		}
		already := p.pages.watches(chat.OutputTarget(stepID))
		p.stepOutputWatches[stepID] = true
		if already {
			return
		}
		a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Watch(ctx, chat.OutputTarget(stepID), true)
		}, nil)
		return
	}
	if !p.stepOutputWatches[stepID] {
		return
	}
	delete(p.stepOutputWatches, stepID)
	if p.pages.watches(chat.OutputTarget(stepID)) {
		return
	}
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.OutputTarget(stepID), false)
	}, nil)
}

func (a *Page) clearStepOutputWatches(p *chatPane) {
	if p == nil || len(p.stepOutputWatches) == 0 {
		return
	}
	ids := slices.Sorted(maps.Keys(p.stepOutputWatches))
	clear(p.stepOutputWatches)
	for _, id := range ids {
		if p.pages.watches(chat.OutputTarget(id)) {
			continue
		}
		a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Watch(ctx, chat.OutputTarget(id), false)
		}, nil)
	}
}

func (a *Page) rewatchStepOutputs(p *chatPane) {
	if p == nil || len(p.stepOutputWatches) == 0 {
		return
	}
	for _, id := range slices.Sorted(maps.Keys(p.stepOutputWatches)) {
		if p.pages.watches(chat.OutputTarget(id)) {
			continue
		}
		stepID := id
		a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Watch(ctx, chat.OutputTarget(stepID), true)
		}, nil)
	}
}

func (s subpage) watching() (chat.Target, bool) {
	switch {
	case s.agent != nil:
		return chat.SubagentTarget(s.agent.toolUseID), true
	case s.task != nil && s.task.watching:
		return chat.OutputTarget(s.task.id), true
	case s.swarm != nil:
		return chat.SwarmTarget(), true
	case s.agentTree != nil:
		return chat.AgentTreeTarget(), true
	case s.workflow != nil:
		return chat.WorkflowTarget(s.workflow.id), true
	}
	return chat.Target{}, false
}

func (s *chatPages) watches(target chat.Target) bool {
	return slices.ContainsFunc(s.stack, func(page subpage) bool { t, ok := page.watching(); return ok && t == target })
}

func (a *Page) back(p *chatPane) {
	s := p.pages.stack
	if len(s) == 0 {
		return
	}
	top := s[len(s)-1]
	p.pages.stack = s[:len(s)-1]
	if top.swarm != nil {
		top.swarm.closeDashboard()
		top.swarm.scope.Close()
	}
	if top.agentTree != nil {
		top.agentTree.scope.Close()
	}
	if top.web != nil {
		top.web.close()
	}
	if top.agent != nil {
		if top.agent.list != nil {
			top.agent.list.CancelThinkingTranslations()
		}
		a.syncAgentWatch(p)
		return
	}
	target, ok := top.watching()
	if !ok || p.pages.watches(target) || (top.task != nil && p.stepOutputWatches[top.task.id]) {
		return
	}
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, target, false)
	}, nil)
}

func (a *Page) closePages(p *chatPane) {
	for len(p.pages.stack) > 0 {
		a.back(p)
	}
}

// chatLocation 按对话和页栈标识当前显示内容。顶层任务列表的 subpage 是零值，depth 用来区分聊天主界面。
type chatLocation struct {
	pane  *chatPane
	depth int
	top   subpage
}

func (a *Page) location() chatLocation {
	p := a.pane
	if p == nil || !a.showSubpage(p) {
		return chatLocation{pane: p}
	}
	s := p.pages.stack
	return chatLocation{p, len(s), s[len(s)-1]}
}

func (a *Page) showSubpage(p *chatPane) bool {
	return len(p.pages.stack) > 0
}

// SubpageOpen 报告子页是否盖住了主对话。
func (a *Page) SubpageOpen() bool { return a.location().depth > 0 }

func (a *Page) chatSubpage(p *chatPane) bool {
	s := p.pages.stack
	if !a.showSubpage(p) {
		return false
	}
	top := s[len(s)-1]
	k := widget.Of()
	ui.Column().Key(len(s)).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(k.Page)).Children(func() {
		switch {
		case top.agent != nil:
			a.subagentPage(p, top.agent, false)
		case top.task != nil:
			a.taskPage(p, top.task)
		case top.swarm != nil:
			a.swarmPage(p, top.swarm)
		case top.agentTree != nil:
			a.agentTreePage(p, top.agentTree)
		case top.workflow != nil:
			a.workflowPage(p, top.workflow)
		case top.doc != nil || top.web != nil || top.archive != nil:
			a.fileSubpageBody(p, func() subpage { return top })
		case top.fileActivity != nil:
			a.fileActivityPage(p, top.fileActivity, false)
		case top.compaction != nil:
			a.compactionPage(p, top.compaction, false)
		case top.artifacts:
			a.artifactsPage(p)
		default:
			a.taskListPage(p)
		}
	})
	ui.Show(viewstate.Bind(func() bool { return p.pages.stop.open }), func() { a.stopDialog(p) })
	ui.DynamicOn(viewstate.Bind(p.dialog.downloadState), func(dc *downloadConfirm) {
		if dc != nil {
			a.downloadDialog(p)
		}
	})
	return true
}

// 任务列表下面的说明是 locales.TasksListFooter。桌面版的列表不留清除已结束的按钮：结束了的由核心留最近 20 个。

func (a *Page) taskListPage(p *chatPane) {
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
	widget.Header(locales.TasksTitle(), func() { a.back(p) })
	widget.Body("tasks", func() {
		ui.DynamicOn(viewstate.Changes(), func(uint64) {
			a.chatTasksBody(p, a.chatTitle(p))
		})
	})
}

func (a *Page) chatTasksBody(p *chatPane, groupTitle string) {
	if p == nil {
		noTasks()
		return
	}
	hasTree := hasAgentTreeEntry(p.state)
	hasSwarm := chat.HasSwarmBoard(p.state.Swarm)
	a.workflowRows(p, p.crews.runs)
	if hasTree {
		a.agentTreeEntryCard(p, p.state)
	}
	if hasSwarm {
		a.swarmEntryCard(p, p.state.Swarm)
	}
	agents := p.crews.agents
	if agents.any() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 24, 20, 24)).Children(func() { a.agentPanelList(p, agents, false) })
	}
	list := agents.other
	if len(list) == 0 {
		if !agents.any() && !hasTree && !hasSwarm && len(p.crews.runs) == 0 {
			noTasks()
		}
		return
	}
	widget.Group(groupTitle, locales.TasksListFooter(), func(l *widget.List) {
		a.taskRows(l, p, list)
	})
}

func noTasks() {
	widget.Group("", locales.TasksListFooter(), func(l *widget.List) {
		l.Row(widget.Row{Title: locales.TasksNone(), Summary: locales.TasksNoneSummary()})
	})
}

// taskRows 是一个对话的后台任务，一行一个，点一个看详情（这个对话的列表页与工作区任务页共用）。
// 运行中任务共用同一个局部时钟驱动耗时文案，不触发全窗 viewstate.Refresh。
func (a *Page) taskRows(l *widget.List, p *chatPane, list []tasks.Task) {
	var clock func() time.Time
	for _, t := range list {
		if t.Running() {
			clock = a.agentClock(time.Second)
			break
		}
	}
	now := a.now().UnixMilli()
	for _, t := range list {
		state, stateTone := taskState(t.State, t.Stopping)
		row := widget.Row{
			Key:             t.ID,
			Title:           taskTitle(t),
			SummaryMaxLines: 2,
			Arrow:           true,
			End: func() {
				widget.StatusText(state, stateTone)
			},
			OnClick: func() { a.openTask(p, t) },
		}
		if t.Running() && clock != nil {
			task := t
			row.SummaryFn = func() string { return taskSummary(task, clock().UnixMilli()) }
		} else {
			row.Summary = taskSummary(t, now)
		}
		l.Row(row)
	}
}

func findTask(s chat.State, id string) (tasks.Task, bool) {
	for _, t := range s.Tasks {
		if t.ID == id {
			return t, true
		}
	}
	return tasks.Task{}, false
}

func (a *Page) taskPage(p *chatPane, v *taskView) {
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
	title := func() string {
		if t, ok := findTask(p.state, v.id); ok {
			return taskPageTitle(t)
		}
		return locales.TasksTitle()
	}
	ui.DynamicOn(viewstate.Bind(title), func(s string) { widget.Header(s, func() { a.back(p) }) })
	widget.Body("task/"+v.id, func() {
		ui.DynamicOn(viewstate.Changes(), func(uint64) {
			t, ok := findTask(p.state, v.id)
			if !ok {
				widget.Group("", "", func(l *widget.List) { l.Row(widget.Row{Title: locales.TasksGone()}) })
				return
			}
			a.taskInfo(p, t)
			agent := t.Kind == tasks.KindAgent
			wrapLines := a.wrapLines()
			if t.Error != "" {
				textBlock(locales.TasksError(), t.Error, false, wrapLines)
			}
			if t.Command != "" {
				title := locales.TasksCommand()
				if agent {
					title = locales.CommonPrompt()
				}
				textBlock(title, t.Command, !agent, wrapLines)
			}
			if t.Summary != "" {
				title := locales.TasksResult()
				if agent {
					title = locales.TasksReport()
				}
				textBlock(title, t.Summary, false, wrapLines)
			}
			if v.watching {
				a.outputBlock(p, v)
			}
		})
	})
}

func (a *Page) taskInfo(p *chatPane, t tasks.Task) {
	k := widget.Of()
	widget.Group("", "", func(l *widget.List) {
		title := taskTitle(t)
		row := widget.Row{Title: title}
		if t.Description != "" && t.Description != title {
			row.Summary = t.Description
		}
		l.Row(row)
		state, stateTone := taskState(t.State, t.Stopping)
		l.Row(widget.Row{Title: locales.TasksState(), End: func() {
			ui.Text(state).Style(style.FontSize(widget.SizeBodyM), style.TextColor(widget.StatusTextColor(k, stateTone)))
		}})
		a.elapsedRow(l, t)
		if t.Kind == tasks.KindAgent {
			agentRows(l, t)
		}
		a.ownerAndStopRows(l, p, t)
	})
}

func (a *Page) elapsedRow(l *widget.List, t tasks.Task) {
	locale := ui.Current().Locale()
	if t.Running() {
		clock := a.agentClock(time.Second)
		task := t
		l.Row(widget.Row{
			Title:   locales.TasksElapsedRunning(),
			ValueFn: func() string { return tasks.FormatElapsedIn(locale, task.ElapsedMs(clock().UnixMilli())) },
		})
		return
	}
	l.Row(widget.Row{Title: locales.TasksElapsedDone(), Value: tasks.FormatElapsedIn(locale, t.ElapsedMs(a.now().UnixMilli()))})
}

func (a *Page) ownerAndStopRows(l *widget.List, p *chatPane, t tasks.Task) {
	l.Row(widget.Row{Title: locales.TasksOwner(), Value: a.chatTitle(p), Arrow: true, OnClick: func() { a.closePages(p); a.shell.ShowTasks(false) }})
	if !t.Running() {
		return
	}
	if t.Kind == tasks.KindAgent && !t.Stopping {
		stoppable := p.state.StoppableSubagents()
		if !slices.Contains(stoppable, t.ID) && (t.ToolUseID == "" || !slices.Contains(stoppable, t.ToolUseID)) {
			return
		}
	}
	label := locales.TasksStop()
	if t.Stopping {
		label = locales.TasksStopping()
	}
	stop := widget.Row{Title: label, Danger: true}
	if !t.Stopping && p.state.Process {
		stop.OnClick = func() { p.pages.stop.open, p.pages.stop.task = true, t }
	}
	l.Row(stop)
}

func agentRows(l *widget.List, t tasks.Task) {
	if t.AgentType != "" {
		l.Row(widget.Row{Title: locales.TasksAgentType(), Value: t.AgentType})
	}
	if t.ToolUses != nil {
		l.Row(widget.Row{Title: locales.TasksToolUses(), Value: locales.TasksToolUsesValue(*t.ToolUses)})
	}
	if t.Running() && t.Progress != "" {
		l.Row(widget.Row{Title: locales.TasksProgress(), Summary: t.Progress})
	}
}

func (a *Page) stopDialog(p *chatPane) {
	s := &p.pages.stop
	if !s.open {
		return
	}
	t := s.task
	widget.Confirm(&s.open, locales.TasksStopTitle(), stopSummary(t),
		widget.Action{Label: locales.CommonStop(), Style: widget.Destructive, Run: func() {
			a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.StopTask(ctx, t.ID) })
		}})
}

func (a *Page) outputBlock(p *chatPane, v *taskView) {
	c := ui.Current()
	var out tasks.Output
	got := false
	if p.src.Conv != nil {
		out, got = p.src.Conv.TaskOutput(v.id)
	}
	text := strings.TrimRight(out.Text, " \t\r\n")
	if v.failed == "" && got && out.Error == "" && text != "" {
		textBlock(outputHeader(out), text, true, a.wrapLines())
		return
	}
	title := locales.TasksOutput()
	if v.failed == "" && got && out.Error == "" {
		title = outputHeader(out)
	}
	widget.Group(title, "", func(l *widget.List) {
		switch {
		case v.failed != "":
			widget.ErrorRow(l, locales.TasksOutputFailed(v.failed), "", nil)
		case !got && !p.state.Process:
			widget.EmptyRow(l, locales.TasksOutputGone())
		case !got:
			widget.LoadingRow(l, locales.CommonLoading())
		case out.Error != "":
			widget.ErrorRow(l, locales.TasksOutputFailed(out.ErrorIn(c.Locale())), "", nil)
		default:
			widget.EmptyRow(l, locales.TasksOutputEmpty())
		}
	})
}

func textBlock(title, text string, mono, wrapLines bool) {
	k := widget.Of()
	if !mono {
		widget.Group(title, "", func(l *widget.List) {
			ui.Box().Style(style.Width(style.Fill), style.Padding(12, 16)).Selectable().Children(func() {
				ui.Text(text).Style(style.FontSize(widget.SizeBodyM), style.LineHeight(1.5), style.TextColor(k.Text), style.Width(style.Fill))
			})
		})
		return
	}
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		if title != "" {
			ui.Row().Style(style.Width(style.Fill), style.Padding(8, 16, 8, 32), style.Gap(8), style.Align(style.Center)).Children(func() {
				widget.SectionHeading(title).Style(style.Grow(1))
			})
		}
		if wrapLines {
			widget.OutputSurface(k).
				Paint(ui.Box()).Style(style.Margin(0, 16), style.Overflow(style.Clip), style.Padding(12, 16)).Selectable().Children(func() {
				widget.OutputText(text).Style(style.Width(style.Fill))
			})
		} else {
			widget.OutputSurface(k).
				Paint(widget.ScrollRow().Key("mono-nowrap")).Style(style.Margin(0, 16)).Selectable().Children(func() {
				ui.Box().Style(style.Padding(12, 16)).Children(func() {
					widget.OutputText(text).Style(style.NoWrap(true))
				})
			})
		}
		ui.Box().Style(style.Height(16))
	})
}
