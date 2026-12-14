package chatpage

import (
	"context"
	"slices"
	"strconv"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type workflowView struct {
	id          string
	watchFailed string
	// folds 是用户点过的阶段（按阶段标识）展开没有；没点过的照中枢给的。
	folds map[string]bool

	cachedKey  workflowPageKey
	cachedPage chat.WorkflowPage
}

type workflowPageKey struct {
	crews           crewsKey
	board           int
	models, devices uint64
}

func (v *workflowView) page(a *Page, p *chatPane, r chat.WorkflowRun, board chat.AgentTreeBoard, lang string) chat.WorkflowPage {
	key := workflowPageKey{crews: p.crews.key, board: board.Rev, models: p.revs.Composer}
	if a.hub != nil {
		key.devices = a.hub.StateRevs().Models
	}
	if board.Rev > 0 && v.cachedKey == key {
		return v.cachedPage
	}
	v.cachedKey, v.cachedPage = key, r.Page(board, lang, a.modelLists(p)...)
	return v.cachedPage
}

const workflowWideRow float32 = 640

func (a *Page) openWorkflow(p *chatPane, id string) {
	v := &workflowView{id: id, folds: map[string]bool{}}
	p.pages.stack = append(p.pages.stack, subpage{workflow: v})
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.AgentTreeTarget(), true)
	}, func(err error) { v.watchFailed = err.Error() })
}

func (a *Page) workflowPage(p *chatPane, v *workflowView) {
	c := ui.Current()
	back := func() { a.back(p) }
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(back))
	current := func() (chat.WorkflowPage, bool) {
		at := slices.IndexFunc(p.crews.runs, func(r chat.WorkflowRun) bool { return r.ID == v.id })
		if at < 0 {
			return chat.WorkflowPage{}, false
		}
		var board chat.AgentTreeBoard
		if p.src.Conv != nil {
			board = p.src.Conv.AgentTreeBoard()
		}
		return v.page(a, p, p.crews.runs[at], board, c.Locale()), true
	}
	ui.DynamicOn(viewstate.Changes(), func(uint64) {
		if page, ok := current(); ok {
			widget.HeaderSubtitle(page.Title, page.Name, back, a.workflowStop(p, page))
		} else {
			widget.Header(locales.WorkflowGroup(), back)
		}
	})
	widget.Body("workflow/"+v.id, func() {
		ui.DynamicOn(viewstate.Changes(), func(uint64) {
			page, ok := current()
			if !ok {
				widget.Group("", "", func(l *widget.List) { l.Message(locales.WorkflowGone()) })
				return
			}
			a.workflowSummary(page)
			if v.watchFailed != "" {
				boardNoticeBox(locales.WorkflowWatchFailed(v.watchFailed), widget.Failure)
			}
			loading := !page.Loaded && v.watchFailed == ""
			for _, g := range page.Groups {
				if loading {
					g.Agents = nil // 这时只知道排队的几个，等到齐了一起列
				}
				ui.Column().Key(g.Key).Style(s.Width(s.Fill)).Children(func() { a.workflowGroup(p, v, g) })
			}
			if loading {
				boardLoadingGroup()
			}
		})
	})
}

func (a *Page) workflowStop(p *chatPane, page chat.WorkflowPage) func() {
	t, ok := findTask(p.state, page.ID)
	if !ok || !page.Running() || !p.state.Process {
		return nil
	}
	return func() {
		label := locales.CommonStop()
		if page.Stopping {
			label = locales.TasksStateStopping()
		}
		widget.SmallButton(label).Disabled(page.Stopping).OnClick(viewstate.Action(func() {
			p.pages.stop.open, p.pages.stop.task = true, t
		}))
	}
}

func (a *Page) workflowSummary(page chat.WorkflowPage) {
	c := ui.Current()
	k := widget.Of()
	type part struct {
		text  string
		color s.Color
	}
	var parts []part
	add := func(text string, color s.Color) {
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
	if ms := a.runElapsed(page.WorkflowRun); ms > 0 {
		add(locales.WorkflowElapsed(tasks.FormatElapsedIn(c.Locale(), ms)), k.Secondary)
	}
	add(page.Tokens, k.Secondary)

	widget.CardSurface(k).Paint(ui.Column()).Style(s.Margin(4, 16, 8, 16), s.Padding(14, 16, 16, 16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(strconv.Itoa(page.Ended)+"/"+strconv.Itoa(page.Total)).Style(s.FontSize(widget.SizeHeadlineM), s.FontWeight(s.Weight(widget.WeightMetric)), s.FontFeatures("tnum"), s.TextColor(k.Text), s.SingleLine(true))
				ui.Text(locales.WorkflowEnded()).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary), s.SingleLine(true))
			})
			ui.Spacer()
			ui.RichText(func() {
				for i, pt := range parts {
					if i > 0 {
						ui.Text(" · ").Key("sep" + strconv.Itoa(i))
					}
					ui.Text(pt.text).Key(i).Style(s.TextColor(pt.color))
				}
			}).Style(s.FontSize(widget.SizeBodyS), s.FontFeatures("tnum"), s.TextColor(k.Secondary))
		})
		widget.CountBar(page.Ended, page.Failed, page.Total, 5)
	})
}

func (a *Page) workflowGroup(p *chatPane, v *workflowView, g chat.WorkflowPageGroup) {
	k := widget.Of()
	open, touched := v.folds[g.Key]
	if !touched {
		open = g.Expanded
	}
	foldable := len(g.Agents) > 0
	var row ui.Element
	if foldable {
		row = boardFoldHeader(g.Title, open, func() { v.folds[g.Key] = !open })
	} else {
		row = ui.Row().Key("phase").Style(s.Margin(4, 20), s.Padding(0, 8, 0, 12))
	}
	// 图标、标题、箭头和下面卡片里各行的对齐
	row.Style(s.MinHeight(36), s.Gap(12), s.Align(s.Center)).Children(func() {
		widget.StatusMark(stepMark(g.Mark), 16)
		ui.Text(g.Title).Style(s.FontSize(widget.SizeBodyM), s.FontWeight(s.Weight(widget.WeightSectionTitle)), s.TextColor(phaseInk(k, g.WorkflowPhase, k.Text)), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
		progress := g.Progress
		if g.Elapsed != "" {
			progress += " · " + g.Elapsed
		}
		ui.Text(progress).Style(s.FontSize(widget.SizeBodyS), s.FontFeatures("tnum"), s.TextColor(phaseInk(k, g.WorkflowPhase, k.Secondary)), s.SingleLine(true), s.NoShrink(true))
		if foldable {
			ui.Spacer()
			widget.FoldChevron(viewstate.Bind(func() bool {
				if b, ok := v.folds[g.Key]; ok {
					return b
				}
				return g.Expanded
			}), 16)
		}
	})
	if !open || !foldable {
		return
	}
	wide := a.chatPageWidth() >= workflowWideRow
	widget.Card(func(l *widget.List) {
		for i, agent := range g.Agents {
			a.workflowAgentRow(l, p, strconv.Itoa(i)+"/"+agent.ID, agent, wide)
		}
	}).Style(s.Margin(0, 16, 8, 16))
}

func (a *Page) workflowAgentRow(l *widget.List, p *chatPane, key string, agent chat.WorkflowAgent, wide bool) {
	k := widget.Of()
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
		return ui.Text(agent.Meta).Style(s.FontSize(widget.SizeBodyXS), s.FontFeatures("tnum"), s.TextColor(k.Tertiary), s.SingleLine(true), s.Ellipsis("…"))
	}
	l.CustomRow(key, agent.Label, 12, onClick, func() {
		widget.StatusMark(stepMark(agent.Mark), 16)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(agent.Label).Style(s.FontSize(widget.SizeBodyM), s.TextColor(titleInk), s.SingleLine(true), s.Ellipsis("…"))
			if agent.Detail != "" {
				ui.Text(agent.Detail).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary), s.MaxLines(2), s.Ellipsis("…"))
			}
			if !wide && agent.Meta != "" {
				meta()
			}
		})
		if wide && agent.Meta != "" {
			meta().Style(s.NoShrink(true))
		}
		ui.Text(agent.Status).Style(s.FontSize(widget.SizeBodyS), s.TextColor(statusInk), s.SingleLine(true), s.MinWidth(44), s.TextAlign(s.End), s.NoShrink(true))
		// 点不了的也留出箭头的位置，状态才对得齐
		arrow := ui.Box().Style(s.Width(16), s.Height(16), s.Margin(0, -4, 0, -4), s.NoShrink(true))
		if agent.ID != "" {
			arrow.Children(func() {
				ui.Icon(widget.IconForward).Style(s.Width(16), s.Height(16), s.TextColor(k.Tertiary))
			})
		}
	})
}

func (a *Page) workflowRows(p *chatPane, runs []chat.WorkflowRun) {
	c := ui.Current()
	if len(runs) == 0 {
		return
	}
	k := widget.Of()
	widget.Group(locales.WorkflowGroup(), "", func(l *widget.List) {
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
					ui.Text(r.Mark.Text(c.Locale())).Style(s.FontSize(widget.SizeBodyS), s.TextColor(widget.StatusTextColor(k, tone)), s.SingleLine(true), s.NoShrink(true))
				},
				OnClick: func() { a.openWorkflow(p, r.ID) },
			})
		}
	})
}
