package chatpage

import (
	"context"
	"slices"
	"strconv"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// workflowView 是工作流页：一次工作流的总进度，和各阶段的每个子代理。
type workflowView struct {
	id          string
	watchFailed string
	// folds 是用户点过的阶段（按在脚本里的名字）展开没有；没点过的照中枢给的。
	folds map[string]bool

	cachedKey  workflowPageKey
	cachedPage chat.WorkflowPage
}

// workflowPageKey 是页面算自哪一版状态、执行树看板和模型清单（显示名从清单里查，清单可能晚到）。
type workflowPageKey struct {
	crews           crewsKey
	board           int
	models, devices uint64
}

// page 是工作流 r 的页面，算它的东西没变时不重算。
func (v *workflowView) page(a *Page, p *chatPane, r chat.WorkflowRun, board chat.AgentTreeBoard, lang string) chat.WorkflowPage {
	key := workflowPageKey{crews: p.crews.key, board: board.Rev, models: p.modelsRev}
	if a.hub != nil {
		key.devices = a.hub.StateRevs().Models
	}
	if board.Rev > 0 && v.cachedKey == key {
		return v.cachedPage
	}
	v.cachedKey, v.cachedPage = key, r.Page(board, lang, a.modelLists(p)...)
	return v.cachedPage
}

// workflowWideRow 是子代理一行放得下「模型 · 用时 · Token」的最窄页宽，再窄时它写到下面一行。
const workflowWideRow float32 = 640

// openWorkflow 打开工作流 id 的页面。各个子代理的明细在执行树看板里，所以看着执行树。
func (a *Page) openWorkflow(p *chatPane, id string) {
	v := &workflowView{id: id, folds: map[string]bool{}}
	p.pages.stack = append(p.pages.stack, subpage{workflow: v})
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.AgentTreeTarget(), true)
	}, func(err error) { v.watchFailed = err.Error() })
}

func (a *Page) workflowPage(c *ui.Context, p *chatPane, v *workflowView) {
	back := func() { a.back(p) }
	c.OnWindowShortcut(0, ui.KeyEscape, back)
	at := slices.IndexFunc(p.crews.runs, func(r chat.WorkflowRun) bool { return r.ID == v.id })
	if at < 0 {
		widget.Header(c, locales.WorkflowGroup(), back)
		widget.Body(c, "workflow-gone", func() {
			widget.Group(c, "", "", func(l *widget.List) { l.Message(locales.WorkflowGone()) })
		})
		return
	}
	var board chat.AgentTreeBoard
	if p.src.Conv != nil {
		board = p.src.Conv.AgentTreeBoard()
	}
	page := v.page(a, p, p.crews.runs[at], board, c.Locale())
	widget.HeaderSubtitle(c, page.Title, page.Name, back, a.workflowStop(c, p, page))
	widget.Body(c, "workflow/"+v.id, func() {
		a.workflowSummary(c, page)
		if v.watchFailed != "" {
			boardNoticeBox(c, locales.WorkflowWatchFailed(v.watchFailed), widget.Failure)
		}
		loading := !page.Loaded && v.watchFailed == ""
		for i, g := range page.Groups {
			if loading {
				g.Agents = nil // 这时只知道排队的几个，等到齐了一起列
			}
			ui.Column(c.Key(strconv.Itoa(i) + "/" + g.Title)).FillWidth().Children(func() { a.workflowGroup(c, p, v, g) })
		}
		if loading {
			boardLoadingGroup(c)
		}
	})
}

// workflowStop 是顶栏右边的「停止」，点了先确认；不在跑时没有。
func (a *Page) workflowStop(c *ui.Context, p *chatPane, page chat.WorkflowPage) func() {
	t, ok := findTask(p.state, page.ID)
	if !ok || !page.Running() || !p.state.Process {
		return nil
	}
	return func() {
		label := locales.CommonStop()
		if page.Stopping {
			label = locales.TasksStateStopping()
		}
		if widget.SmallButton(c, label).Disabled(page.Stopping).Clicked() {
			p.pages.stop.open, p.pages.stop.task = true, t
		}
	}
}

// workflowSummary 是最上面的汇总卡：已结束几个，右边是在跑和失败的个数、用时、Token，下面一条总进度。
func (a *Page) workflowSummary(c *ui.Context, page chat.WorkflowPage) {
	k := widget.Of(c)
	type part struct {
		text  string
		color ui.Color
	}
	var parts []part
	add := func(text string, color ui.Color) {
		if text != "" {
			parts = append(parts, part{text, color})
		}
	}
	switch page.Mark {
	case chat.WorkflowFailed:
		add(page.Mark.Text(c.Locale()), k.Error)
	case chat.WorkflowStopped:
		add(page.Mark.Text(c.Locale()), k.Secondary)
	}
	add(page.Summary, k.Secondary)
	add(page.Failures, k.Error)
	if ms := a.runElapsed(c, page.WorkflowRun); ms > 0 {
		add(locales.WorkflowElapsed(tasks.FormatElapsedIn(c.Locale(), ms)), k.Secondary)
	}
	add(page.Tokens, k.Secondary)

	widget.CardSurface(k).Paint(ui.Column(c)).Margin(4, 16, 8, 16).Padding(14, 16, 16, 16).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(12).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, strconv.Itoa(page.Ended)+"/"+strconv.Itoa(page.Total)).FontSize(widget.SizeHeadlineM).FontWeight(widget.SemiBold).
					FontFeatures("tnum").TextColor(k.Text).SingleLine()
				ui.Text(c, locales.WorkflowEnded()).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine()
			})
			ui.Spacer(c)
			ui.RichText(c).FontSize(widget.SizeBodyS).FontFeatures("tnum").TextColor(k.Secondary).Children(func() {
				for i, pt := range parts {
					if i > 0 {
						ui.Text(c.Key("sep"+strconv.Itoa(i)), " · ")
					}
					ui.Text(c.Key(i), pt.text).TextColor(pt.color)
				}
			})
		})
		widget.CountBar(c, page.Ended, page.Failed, page.Total, 5)
	})
}

// workflowGroup 是一个阶段：标题行点了展开收起，展开时下面一张卡列出它的子代理；还没有子代理的没有可展开的。
func (a *Page) workflowGroup(c *ui.Context, p *chatPane, v *workflowView, g chat.WorkflowPageGroup) {
	k := widget.Of(c)
	open, touched := v.folds[g.Title]
	if !touched {
		open = g.Expanded
	}
	foldable := len(g.Agents) > 0
	var row ui.Element
	if foldable {
		row = boardFoldHeader(c.Key("phase"), g.Title, open, func() { v.folds[g.Title] = !open })
	} else {
		row = ui.Row(c.Key("phase")).Margin(4, 20).Padding(0, 8, 0, 12)
	}
	// 图标、标题、箭头和下面卡片里各行的对齐
	row.MinHeight(36).Gap(12).AlignItems(ui.Center).Children(func() {
		widget.StatusMark(c, stepMark(g.Mark), 16)
		ui.Text(c, g.Title).FontSize(widget.SizeBodyM).FontWeight(widget.SemiBold).TextColor(phaseInk(k, g.WorkflowPhase, k.Text)).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		progress := g.Progress
		if g.Elapsed != "" {
			progress += " · " + g.Elapsed
		}
		ui.Text(c, progress).FontSize(widget.SizeBodyS).FontFeatures("tnum").TextColor(phaseInk(k, g.WorkflowPhase, k.Secondary)).SingleLine().Shrink(0)
		if foldable {
			ui.Spacer(c)
			widget.FoldChevron(c, open, 16)
		}
	})
	if !open || !foldable {
		return
	}
	wide := a.chatPageWidth(c) >= workflowWideRow
	widget.Card(c, func(l *widget.List) {
		for i, agent := range g.Agents {
			a.workflowAgentRow(l, p, strconv.Itoa(i)+"/"+agent.ID, agent, wide)
		}
	}).Margin(0, 16, 8, 16)
}

// workflowAgentRow 是一个子代理，点了看它的完整步骤；还没开始的没有步骤，点不了。
func (a *Page) workflowAgentRow(l *widget.List, p *chatPane, key string, agent chat.WorkflowAgent, wide bool) {
	c := l.Context()
	k := widget.Of(c)
	var onClick func()
	if agent.ID != "" {
		onClick = func() { a.openSubagent(p, agent.ID) }
	}
	titleInk, statusInk := k.Text, k.Secondary
	switch agent.Mark {
	case chat.WorkflowRunning:
		statusInk = widget.StatusTextColor(k, widget.StatusRunning)
	case chat.WorkflowFailed:
		statusInk = k.Error
	case chat.WorkflowPending:
		titleInk = k.Tertiary
	}
	meta := func() ui.Element {
		return ui.Text(c, agent.Meta).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Tertiary).SingleLine().Ellipsis("…")
	}
	l.CustomRow(key, agent.Label, 12, onClick, func() {
		widget.StatusMark(c, stepMark(agent.Mark), 16)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, agent.Label).FontSize(widget.SizeBodyM).TextColor(titleInk).SingleLine().Ellipsis("…")
			if agent.Detail != "" {
				ui.Text(c, agent.Detail).FontSize(widget.SizeBodyS).TextColor(k.Secondary).MaxLines(2).Ellipsis("…")
			}
			if !wide && agent.Meta != "" {
				meta()
			}
		})
		if wide && agent.Meta != "" {
			meta().Shrink(0)
		}
		ui.Text(c, agent.Status).FontSize(widget.SizeBodyS).TextColor(statusInk).SingleLine().MinWidth(44).TextAlign(ui.End).Shrink(0)
		// 点不了的也留出箭头的位置，状态才对得齐
		arrow := ui.Box(c).Size(16, 16).Margin(0, -4, 0, -4).Shrink(0)
		if agent.ID != "" {
			arrow.Children(func() { ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary) })
		}
	})
}

// workflowRows 是后台任务页里的各次工作流，一行一次，结束了的也在。
func (a *Page) workflowRows(c *ui.Context, p *chatPane, runs []chat.WorkflowRun) {
	if len(runs) == 0 {
		return
	}
	k := widget.Of(c)
	widget.Group(c, locales.WorkflowGroup(), "", func(l *widget.List) {
		for _, r := range runs {
			summary, tone := r.Now, widget.StatusNeutral
			switch r.Mark {
			case chat.WorkflowRunning:
				tone = widget.StatusRunning
				if r.Failures != "" {
					summary += " · " + r.Failures
				}
			case chat.WorkflowFailed:
				tone = widget.StatusError
			case chat.WorkflowStopped:
				tone = widget.StatusDisabled
			}
			l.Row(widget.Row{
				Key: "workflow/" + r.ID, Title: r.Title, Summary: summary, SummaryMaxLines: 2, Arrow: true,
				End: func() {
					ui.Text(c, r.Mark.Text(c.Locale())).FontSize(widget.SizeBodyS).TextColor(widget.StatusTextColor(k, tone)).SingleLine().Shrink(0)
				},
				OnClick: func() { a.openWorkflow(p, r.ID) },
			})
		}
	})
}
