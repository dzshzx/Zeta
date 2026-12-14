package chatpage

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 聊天窗格里点进去的几页：后台任务列表、一个任务的详情、子代理的记录（同手机版 BackgroundTasksScreen.kt、SubagentScreen.kt）。
// 列表里点子代理直接是子代理页，任务详情页给后台命令和监视器用。
// 它们盖住聊天窗格，返回键一层层退回去；跟着窗格走，换了对话就都关掉。

// subpage 是盖着的一页：agent 是子代理页看着的子代理，task 是任务详情页，swarm 是协同工作板看板，
// agentTree 是多代理执行树与 /boost 流水线看板，workflow 是工作流页，artifacts 是对话产物页，doc 是点开的一份文档产物；都没有时是任务列表。
type subpage struct {
	task      *taskView
	agent     *subagentView
	swarm     *swarmView
	agentTree *agentTreeView
	workflow  *workflowView
	artifacts bool
	doc       *artifactDoc
	web       *webPreview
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
	if v.watching {
		a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Watch(ctx, chat.OutputTarget(t.ID), true)
		}, func(err error) { v.failed = err.Error() })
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
	case s.agentTree != nil, s.workflow != nil:
		return chat.AgentTreeTarget(), true
	}
	return chat.Target{}, false
}

func (a *Page) back(p *chatPane) {
	s := p.pages.stack
	if len(s) == 0 {
		return
	}
	top := s[len(s)-1]
	p.pages.stack = s[:len(s)-1]
	if top.swarm != nil {
		top.swarm.scope.Close()
	}
	if top.agentTree != nil {
		top.agentTree.scope.Close()
	}
	if top.web != nil {
		top.web.close()
	}
	target, ok := top.watching()
	if !ok || slices.ContainsFunc(p.pages.stack, func(below subpage) bool {
		t, ok := below.watching()
		return ok && t == target
	}) {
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

// SubpageOpen 表示当前显示的是带独立返回按钮的详情页。
func (a *Page) SubpageOpen() bool {
	return a.pane != nil && len(a.pane.pages.stack) > 0
}

func (a *Page) chatSubpage(c *ui.Context, p *chatPane) bool {
	s := p.pages.stack
	if len(s) == 0 {
		return false
	}
	top := s[len(s)-1]
	k := widget.Of(c)
	ui.Column(c.Key(len(s))).Fill().Background(k.Page).Children(func() {
		switch {
		case top.agent != nil:
			a.subagentPage(c, p, top.agent)
		case top.task != nil:
			a.taskPage(c, p, top.task)
		case top.swarm != nil:
			a.swarmPage(c, p, top.swarm)
		case top.agentTree != nil:
			a.agentTreePage(c, p, top.agentTree)
		case top.workflow != nil:
			a.workflowPage(c, p, top.workflow)
		case top.doc != nil:
			a.artifactDocPage(c, p, top.doc)
		case top.web != nil:
			a.webPreviewPage(c, p, top.web)
		case top.artifacts:
			a.artifactsPage(c, p)
		default:
			a.taskListPage(c, p)
		}
	})
	a.stopDialog(c, p)
	a.downloadDialog(c, p)
	return true
}

// 任务列表下面的说明是 locales.TasksListFooter。桌面版的列表不留清除已结束的按钮：结束了的由核心留最近 20 个。

func (a *Page) taskListPage(c *ui.Context, p *chatPane) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	widget.Header(c, locales.TasksTitle(), func() { a.back(p) })
	running := false
	widget.Body(c, "tasks", func() {
		running = a.chatTasksBody(c, p, a.chatTitle(p))
	})
	if running {
		c.After(time.Second) // 已运行的时间每秒走一次
	}
}

func (a *Page) chatTasksBody(c *ui.Context, p *chatPane, groupTitle string) (running bool) {
	if p == nil {
		noTasks(c)
		return false
	}
	hasTree := hasAgentTreeEntry(p.state)
	hasSwarm := chat.HasSwarmBoard(p.state.Swarm)
	a.workflowRows(c, p, p.crews.runs)
	if hasTree {
		a.agentTreeEntryCard(c, p, p.state)
	}
	if hasSwarm {
		a.swarmEntryCard(c, p, p.state.Swarm)
	}
	list := p.state.ExtraTasks() // 核心给的顺序：在跑的在前，各自按开始时间新的在前；工作流和已归并到执行树或协同工作板的代理任务不再重复列出
	if len(list) == 0 {
		if !hasTree && !hasSwarm && len(p.crews.runs) == 0 {
			noTasks(c)
		}
		return false
	}
	widget.Group(c, groupTitle, locales.TasksListFooter(), func(l *widget.List) {
		running = a.taskRows(c, l, p, list)
	})
	return running
}

// taskRows 是一个对话的后台任务，一行一个，点一个看详情（这个对话的列表页和后台任务面板共用）；返回有没有在跑的。
// 子代理点了直接进子代理页；还不知道是哪一步发起的（task_started 没到）才看任务详情。
func (a *Page) taskRows(c *ui.Context, l *widget.List, p *chatPane, list []tasks.Task) (running bool) {
	k := widget.Of(c)
	now := a.now().UnixMilli()
	for _, t := range list {
		running = running || t.Running()
		state, stateTone := taskState(t.State, t.Stopping)
		row := widget.Row{
			Key:             t.ID,
			Title:           taskTitle(t),
			Summary:         taskSummary(t, now),
			SummaryMaxLines: 2,
			Arrow:           true,
			End: func() {
				ui.Text(c, state).FontSize(widget.SizeBodyS).TextColor(widget.StatusTextColor(k, stateTone)).SingleLine().Shrink(0)
			},
			OnClick: func() {
				if t.Kind == tasks.KindAgent && t.ToolUseID != "" {
					a.openSubagent(p, t.ToolUseID)
					return
				}
				a.openTask(p, t)
			},
		}
		l.Row(row)
	}
	return running
}

func findTask(s chat.State, id string) (tasks.Task, bool) {
	for _, t := range s.Tasks {
		if t.ID == id {
			return t, true
		}
	}
	return tasks.Task{}, false
}

func (a *Page) taskPage(c *ui.Context, p *chatPane, v *taskView) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	t, ok := findTask(p.state, v.id)
	if !ok {
		widget.Header(c, locales.TasksTitle(), func() { a.back(p) })
		widget.Body(c, "task-gone", func() {
			widget.Group(c, "", "", func(l *widget.List) { l.Row(widget.Row{Title: locales.TasksGone()}) })
		})
		return
	}
	widget.Header(c, taskPageTitle(t), func() { a.back(p) })
	widget.Body(c, "task/"+t.ID, func() {
		a.taskInfo(c, p, t)
		agent := t.Kind == tasks.KindAgent
		wrapLines := a.wrapLines()
		if t.Error != "" {
			textBlock(c, locales.TasksError(), t.Error, false, wrapLines)
		}
		if t.Command != "" {
			title := locales.TasksCommand()
			if agent {
				title = locales.CommonPrompt()
			}
			textBlock(c, title, t.Command, !agent, wrapLines)
		}
		if t.Summary != "" {
			title := locales.TasksResult()
			if agent {
				title = locales.TasksReport()
			}
			textBlock(c, title, t.Summary, false, wrapLines)
		}
		if v.watching {
			a.outputBlock(c, p, v)
		}
	})
	if t.Running() {
		c.After(time.Second)
	}
}

func (a *Page) taskInfo(c *ui.Context, p *chatPane, t tasks.Task) {
	k := widget.Of(c)
	widget.Group(c, "", "", func(l *widget.List) {
		title := taskTitle(t)
		row := widget.Row{Title: title}
		if t.Description != "" && t.Description != title {
			row.Summary = t.Description
		}
		l.Row(row)
		state, stateTone := taskState(t.State, t.Stopping)
		l.Row(widget.Row{Title: locales.TasksState(), End: func() { ui.Text(c, state).FontSize(widget.SizeBodyM).TextColor(widget.StatusTextColor(k, stateTone)) }})
		a.elapsedRow(c, l, t)
		if t.Kind == tasks.KindAgent {
			agentRows(l, t)
		}
		a.ownerAndStopRows(l, p, t)
	})
}

func (a *Page) elapsedRow(c *ui.Context, l *widget.List, t tasks.Task) {
	elapsed := locales.TasksElapsedDone()
	if t.Running() {
		elapsed = locales.TasksElapsedRunning()
	}
	l.Row(widget.Row{Title: elapsed, Value: tasks.FormatElapsedIn(c.Locale(), t.ElapsedMs(a.now().UnixMilli()))})
}

func (a *Page) ownerAndStopRows(l *widget.List, p *chatPane, t tasks.Task) {
	l.Row(widget.Row{Title: locales.TasksOwner(), Value: a.chatTitle(p), Arrow: true, OnClick: func() { a.closePages(p); a.shell.ShowTasks(false) }})
	if !t.Running() {
		return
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

func (a *Page) stopDialog(c *ui.Context, p *chatPane) {
	s := &p.pages.stop
	if !s.open {
		return
	}
	t := s.task
	if widget.Alert(c, &s.open, locales.TasksStopTitle(), stopSummary(t),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonStop(), Style: widget.Destructive}) == 1 {
		a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.StopTask(ctx, t.ID) })
	}
}

func (a *Page) outputBlock(c *ui.Context, p *chatPane, v *taskView) {
	var out tasks.Output
	got := false
	if p.src.Conv != nil {
		out, got = p.src.Conv.TaskOutput(v.id)
	}
	text := strings.TrimRight(out.Text, " \t\r\n")
	if v.failed == "" && got && out.Error == "" && text != "" {
		textBlock(c, outputHeader(out), text, true, a.wrapLines())
		return
	}
	title := locales.TasksOutput()
	if v.failed == "" && got && out.Error == "" {
		title = outputHeader(out)
	}
	widget.Group(c, title, "", func(l *widget.List) {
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

func textBlock(c *ui.Context, title, text string, mono, wrapLines bool) {
	k := widget.Of(c)
	if !mono {
		widget.Group(c, title, "", func(l *widget.List) {
			ui.Box(c).FillWidth().Padding(12, 16).Selectable().Children(func() {
				ui.Text(c, text).FontSize(widget.SizeBodyM).LineHeight(1.5).TextColor(k.Text).FillWidth()
			})
		})
		return
	}
	ui.Column(c).FillWidth().Children(func() {
		if title != "" {
			ui.Row(c).FillWidth().Padding(8, 16, 8, 32).Gap(8).AlignItems(ui.Center).Children(func() {
				widget.SectionHeading(c, title).Grow(1)
			})
		}
		if wrapLines {
			widget.Surface{Shape: widget.ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}.
				Paint(ui.Box(c)).Margin(0, 16).Clip().Padding(12, 16).Selectable().Children(func() {
				ui.Text(c, text).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.35).TextColor(k.Text).FillWidth()
			})
		} else {
			widget.Surface{Shape: widget.ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}.
				Paint(ui.ScrollHorizontal(c.Key("mono-nowrap"))).Margin(0, 16).Clip().Selectable().Children(func() {
				ui.Box(c).Padding(12, 16).Children(func() {
					ui.Text(c, text).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.35).TextColor(k.Text).NoWrap()
				})
			})
		}
		ui.Box(c).Height(16)
	})
}
