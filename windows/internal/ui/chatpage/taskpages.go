package chatpage

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// 聊天窗格里点进去的几页：后台任务列表、一个任务的详情、子代理的记录（同手机版 BackgroundTasksScreen.kt、SubagentScreen.kt）。
// 列表里点子代理直接是子代理页，任务详情页给后台命令和监视器用。
// 它们盖住聊天窗格，返回键一层层退回去；跟着窗格走，换了对话就都关掉。

// subpage 是盖着的一页：agent 是子代理页看着的子代理，task 是任务详情页，swarm 是协同工作板看板，
// agentTree 是多代理执行树与 /boost 流水线看板，artifacts 是对话产物页，doc 是点开的一份文档产物；都没有时是任务列表。
type subpage struct {
	task      *taskView
	agent     *subagentView
	swarm     *swarmView
	agentTree *agentTreeView
	artifacts bool
	doc       *artifactDoc
}

// taskView 是任务详情页：id 是任务；watching：看着它的输出（后台命令、监视器才有），failed 是没看上的原因。
type taskView struct {
	id       string
	watching bool
	failed   string
}

// chatPages 是盖在聊天窗格上的各页，后开的在上面；还有停止的确认框。
type chatPages struct {
	stack []subpage
	stop  struct {
		open bool
		task tasks.Task
	}
}

// openTasks 打开后台任务列表（状态行的「后台任务」点了）。
func (p *chatPane) openTasks() {
	p.pages.stack = append(p.pages.stack, subpage{})
}

// openTask 打开一个任务的详情；后台命令、监视器开始看着它的输出（核心变了就推，不定时拉）。
func (a *Page) openTask(p *chatPane, t tasks.Task) {
	v := &taskView{id: t.ID, watching: t.Readable()}
	p.pages.stack = append(p.pages.stack, subpage{task: v})
	if v.watching {
		a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
			return conv.Watch(ctx, chat.OutputTarget(t.ID), true)
		}, func(err error) { v.failed = err.Error() })
	}
}

// watching 是这一页看着的东西：子代理页看着子代理，后台命令、监视器的详情页看着输出，看板页看着协同工作板或执行树；别的页没有。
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
	}
	return chat.Target{}, false
}

// back 退回上一页；离开的那页看着的东西，下面的页里没有再看着同一个的，就不再看着它。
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

// closePages 退回聊天。
func (a *Page) closePages(p *chatPane) {
	for len(p.pages.stack) > 0 {
		a.back(p)
	}
}

// chatSubpage 在聊天窗格上盖着页时画最上面那页，返回 true；没有时什么也不画。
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
		case top.doc != nil:
			a.artifactDocPage(c, p, top.doc)
		case top.artifacts:
			a.artifactsPage(c, p)
		default:
			a.taskListPage(c, p)
		}
	})
	a.stopDialog(c, p)
	return true
}

// taskStrip 是附着托盘内的后台任务紧凑单行（34 DIP）：带完整悬停/按下态反馈，
// 单一来源时一步直达对应看板，多来源共存时点进后台任务列表页；elapsed 非空时在行尾透出当前轮次等待秒表。
func (a *Page) taskStrip(c *ui.Context, p *chatPane, info taskStripInfo, elapsed string) {
	k := widget.Of(c)
	b := ui.ButtonBase(c).Label(info.label).FillWidth().MinHeight(widget.DockRowHeight).
		Padding(0, 10, 0, stripContentX).Gap(8).AlignItems(ui.Center).FocusRingOffset(-2)
	paintDockRowInteractive(c, b)
	b.Children(func() {
		widget.StatusDot(c, info.tone, widget.StatusDotSM)
		ui.Text(c, info.headline).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).
			TextColor(k.Text).SingleLine().Shrink(0)
		if info.detail != "" {
			ui.Text(c, "·").FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine().Shrink(0)
			ui.Text(c, info.detail).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		} else {
			ui.Spacer(c)
		}
		if elapsed != "" {
			ui.Text(c, elapsed).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontFeatures("tnum").
				TextColor(k.Secondary).SingleLine().Shrink(0)
		}
		ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
	})
	switch info.direct {
	case stripDirectAgentTree:
		b.OnClick(func() { a.openAgentTree(p) })
	case stripDirectSwarm:
		b.OnClick(func() { a.openSwarm(p) })
	default:
		b.OnClick(p.openTasks)
	}
}

type stripDirect int

const (
	stripDirectTasks stripDirect = iota
	stripDirectSwarm
	stripDirectAgentTree
)

type taskStripInfo struct {
	headline string
	detail   string
	label    string
	direct   stripDirect
	tone     widget.StatusTone
}

func taskStripSummary(s chat.State) (taskStripInfo, bool) {
	active := s.ActiveBackgroundCount()
	hasSwarm := hasSwarmEntry(s.Swarm)
	hasTree := hasAgentTreeEntry(s)
	hasExtra := hasExtraBackgroundTasks(s)

	if hasTree && !hasSwarm && !hasExtra {
		return agentTreeStripInfo(s), true
	}
	if hasSwarm && !hasTree && !hasExtra {
		tone := widget.StatusNeutral
		if active > 0 {
			tone = widget.StatusRunning
		}
		if s.Swarm.AlertCount > 0 {
			tone = widget.StatusWarning
		}
		return taskStripInfo{
			headline: swarmStripHeadline(s.Swarm, s.Process),
			detail:   swarmStripDetail(s.Swarm),
			label:    locales.SwarmOpen(),
			direct:   stripDirectSwarm,
			tone:     tone,
		}, true
	}
	if !hasTree && !hasSwarm {
		if active <= 0 {
			return taskStripInfo{}, false
		}
		return taskStripInfo{
			headline: locales.TasksRunningStrip(active),
			detail:   runningTaskDetail(s.Tasks, nil),
			label:    locales.TasksView(),
			direct:   stripDirectTasks,
			tone:     widget.StatusRunning,
		}, true
	}

	lang := i18n.Locale()
	alerts := totalStripAlerts(s, hasTree, hasSwarm)
	if active > 0 {
		tone := widget.StatusRunning
		if alerts > 0 {
			tone = widget.StatusWarning
		}
		return taskStripInfo{
			headline: locales.TasksRunningStrip(active),
			detail:   coexistRunningDetail(s, hasTree, hasSwarm, alerts, lang),
			label:    locales.TasksView(),
			direct:   stripDirectTasks,
			tone:     tone,
		}, true
	}
	return taskStripInfo{
		headline: locales.TasksStripEnded(),
		detail:   coexistEndedDetail(s, hasTree, hasSwarm, alerts, lang),
		label:    locales.TasksView(),
		direct:   stripDirectTasks,
		tone:     widget.StatusNeutral,
	}, true
}

func runningTaskDetail(list []tasks.Task, skip map[string]bool) string {
	lang := i18n.Locale()
	for _, t := range list {
		if !t.Running() || (len(skip) > 0 && (skip[t.ID] || (t.ToolUseID != "" && skip[t.ToolUseID]))) {
			continue
		}
		return t.DetailLineIn(lang)
	}
	return ""
}

func totalStripAlerts(s chat.State, hasTree, hasSwarm bool) int {
	n := 0
	if hasTree && s.AgentTree != nil {
		n += s.AgentTree.AlertCount
	}
	if hasSwarm && s.Swarm != nil {
		n += s.Swarm.AlertCount
	}
	return n
}

func coexistRunningDetail(s chat.State, hasTree, hasSwarm bool, alerts int, lang string) string {
	var parts []string
	extra := runningTaskDetail(s.Tasks, s.CoveredTaskIDs())
	if extra != "" {
		parts = append(parts, extra)
	}
	if hasTree {
		treePart := chat.AgentTreeStateTitle(s.AgentTree, lang)
		if extra == "" {
			if act := chat.AgentTreeActiveDetail(s.AgentTree); act != "" {
				treePart += " · " + act
			}
		}
		parts = append(parts, treePart)
	}
	if hasSwarm {
		parts = append(parts, cmp.Or(tasks.SingleLine(swarmStateTitle(s.Swarm)), locales.TasksSwarmTitle()))
	}
	if alerts > 0 {
		parts = append(parts, locales.SwarmAlertCount(alerts))
	}
	return strings.Join(parts, " · ")
}

func coexistEndedDetail(s chat.State, hasTree, hasSwarm bool, alerts int, lang string) string {
	var parts []string
	if hasTree {
		parts = append(parts, chat.AgentTreeStateTitle(s.AgentTree, lang))
	}
	if hasSwarm {
		parts = append(parts, cmp.Or(tasks.SingleLine(swarmStateTitle(s.Swarm)), locales.TasksSwarmTitle()))
	}
	if alerts > 0 {
		parts = append(parts, locales.SwarmAlertCount(alerts))
	}
	parts = append(parts, locales.TasksStripViewRecords())
	return strings.Join(parts, " · ")
}

// 任务列表下面的说明是 locales.TasksListFooter。桌面版的列表不留清除已结束的按钮：结束了的由核心留最近 20 个。

// taskListPage 是这个对话的后台任务，点一个看详情。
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

// chatTasksBody 渲染单个对话的看板入口卡片与普通后台任务分组（taskListPage 与 TasksPanel 共用）；返回是否有在跑任务。
func (a *Page) chatTasksBody(c *ui.Context, p *chatPane, groupTitle string) (running bool) {
	if p == nil {
		noTasks(c)
		return false
	}
	hasTree := hasAgentTreeEntry(p.state)
	hasSwarm := hasSwarmEntry(p.state.Swarm)
	if hasTree {
		a.agentTreeEntryCard(c, p, p.state)
	}
	if hasSwarm {
		a.swarmEntryCard(c, p, p.state.Swarm)
	}
	list := p.state.ExtraTasks() // 核心给的顺序：在跑的在前，各自按开始时间新的在前；已归并到执行树或协同工作板的代理任务不再重复列出
	if len(list) == 0 {
		if !hasTree && !hasSwarm {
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

// findTask 是这个对话里 id 那个任务。
func findTask(s chat.State, id string) (tasks.Task, bool) {
	for _, t := range s.Tasks {
		if t.ID == id {
			return t, true
		}
	}
	return tasks.Task{}, false
}

// taskPage 是一个任务：说明、状态、用时（子代理还有类型、工具调用、在做什么）、所属对话、停止，
// 下面是出错的原因、命令（子代理是交给它的指令）、结果（子代理是报告）和后台命令的输出。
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
		if t.Error != "" {
			textBlock(c, locales.TasksError(), t.Error, false)
		}
		if t.Command != "" {
			title := locales.TasksCommand()
			if agent {
				title = locales.CommonPrompt()
			}
			textBlock(c, title, t.Command, !agent)
		}
		if t.Summary != "" {
			title := locales.TasksResult()
			if agent {
				title = locales.TasksReport()
			}
			textBlock(c, title, t.Summary, false)
		}
		if v.watching {
			a.outputBlock(c, p, v)
		}
	})
	if t.Running() {
		c.After(time.Second)
	}
}

// taskInfo 是任务的概要。运行中最后是停止：输出在下面一直变长，按钮放在最后会被挤着走，所以放在这组里。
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

// elapsedRow 是「已运行」或「用时」一行（任务详情页和子代理页共用）。
func (a *Page) elapsedRow(c *ui.Context, l *widget.List, t tasks.Task) {
	elapsed := locales.TasksElapsedDone()
	if t.Running() {
		elapsed = locales.TasksElapsedRunning()
	}
	l.Row(widget.Row{Title: elapsed, Value: tasks.FormatElapsedIn(c.Locale(), t.ElapsedMs(a.now().UnixMilli()))})
}

// ownerAndStopRows 是所属对话（点了回到聊天）和运行中的停止两行（任务详情页和子代理页共用）。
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

// agentRows 是子代理才有的几行：类型、工具调用次数、（运行中）在做什么。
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

// stopDialog 是停止任务前的确认。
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

// outputBlock 是后台命令、监视器的输出（最多 8 KiB，核心推来的最近一份）；还没推来、读不到或还没有输出时说明。
func (a *Page) outputBlock(c *ui.Context, p *chatPane, v *taskView) {
	var out tasks.Output
	got := false
	if p.src.Conv != nil {
		out, got = p.src.Conv.TaskOutput(v.id)
	}
	text := strings.TrimRight(out.Text, " \t\r\n")
	if v.failed == "" && got && out.Error == "" && text != "" {
		textBlock(c, outputHeader(out), text, true)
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

// textBlock 是一段可以选中的文字：命令、输出、报告。mono 时用等宽字与代码块表面。
func textBlock(c *ui.Context, title, text string, mono bool) {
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
		widget.Surface{Shape: widget.ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}.
			Paint(ui.Box(c)).Margin(0, 16).Clip().Padding(12, 16).Selectable().Children(func() {
			ui.Text(c, text).Font(widget.Mono).FontSize(widget.SizeBodyXS).LineHeight(1.35).TextColor(k.Text).FillWidth()
		})
		ui.Box(c).Height(16)
	})
}
