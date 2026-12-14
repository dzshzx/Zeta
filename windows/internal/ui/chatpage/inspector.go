package chatpage

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// inspectorRailWidth 是右侧「会话详情轨」的固定宽度（DIP）。
	inspectorRailWidth float32 = 300
	// inspectorMainMinWidth 是展开右侧详情轨时左侧聊天主区至少保留的宽度（DIP）。
	inspectorMainMinWidth float32 = 420
)

func (a *Page) chatPageWidth() float32 {
	c := ui.Current()
	winW := c.Size().Get().Width
	if winW <= 0 {
		return 0
	}
	if a.shell != nil && !a.shell.SidebarHidden() {
		side := a.shell.SidebarWidth()
		if side > 0 {
			const minPane = 40 // 与 mygo ui.Split 两侧保留的最小窗格宽度一致
			const divider = 1
			if room := winW - divider; room > 2*minPane {
				side = min(max(side, minPane), room-minPane)
				return room - side
			}
			return max(winW-side-divider, 0)
		}
	}
	return winW
}

func (a *Page) inspectorFits() bool {
	return a.chatPageWidth() >= inspectorMainMinWidth+inspectorRailWidth
}

func (a *Page) chatStreamWidth(p *chatPane) float32 {
	avail := a.chatPageWidth()
	if a.showInspectorRail(p) {
		avail = max(avail-inspectorRailWidth, 0)
	}
	return avail
}

// hasInspectorContent 报告当前对话有没有东西放进右侧详情轨：待办、在跑的工作流、还在的协同队伍、子代理与后台任务。
// 都没有时隐藏顶栏详情开关，不留空轨；结束了的工作流和队伍从聊天里的记录行或后台任务页进。
func hasInspectorContent(p *chatPane) bool {
	return len(p.state.Todos) > 0 || p.crews.any() || p.crews.boardProblem(p.state) || hasInspectorBackground(p.state)
}

func syncInspectorOpen(p *chatPane) {
	if p == nil || p.inspectorTouched {
		return
	}
	p.inspectorOpen = len(p.state.Todos) > 0 || p.state.ActiveBackgroundCount() > 0 || p.crews.any()
}

type inspectorPillInfo struct {
	text   string
	tone   widget.StatusTone
	hasDot bool
}

func hasInspectorAlert(s chat.State) bool {
	return (s.AgentTree != nil && s.AgentTree.AlertCount > 0) ||
		(s.Swarm != nil && s.Swarm.AlertCount > 0)
}

func inspectorPillSummary(s chat.State) inspectorPillInfo {
	status := s.BackgroundStatus(s.Busy)
	active := status.Running
	hasTodos := len(s.Todos) > 0
	var parts []string
	if active > 0 {
		text := locales.InspectorPillAgents
		switch status.Kind {
		case chat.BackgroundKindWorkflow:
			text = locales.InspectorPillWorkflow
		case chat.BackgroundKindSwarm:
			text = locales.InspectorPillSwarm
		case chat.BackgroundKindMixed:
			text = locales.InspectorPillBackground
		}
		parts = append(parts, text(active))
	}
	if hasTodos {
		pos := todoPosition(s.Todos)
		if len(parts) > 0 {
			parts = append(parts, pos)
		} else {
			parts = append(parts, locales.InspectorPillTodos(pos))
		}
	}
	if len(parts) == 0 {
		return inspectorPillInfo{text: locales.InspectorToggle()}
	}
	tone := widget.StatusRunning
	if hasInspectorAlert(s) {
		tone = widget.StatusWarning
	} else if active == 0 && hasTodos && todosDone(s.Todos) == len(s.Todos) {
		tone = widget.StatusSuccess
	}
	return inspectorPillInfo{
		text:   strings.Join(parts, " · "),
		tone:   tone,
		hasDot: true,
	}
}

func (a *Page) inspectorToggleButton(p *chatPane) {
	type buttonState struct {
		info       inspectorPillInfo
		fits, open bool
	}
	ui.DynamicOn(viewstate.Bind(func() buttonState {
		return buttonState{inspectorPillSummary(p.state), a.inspectorFits(), p.inspectorOpen}
	}), func(state buttonState) {
		k := widget.Of()
		info, fits := state.info, state.fits
		active := state.open && fits
		tip := locales.InspectorShow()
		if active {
			tip = locales.InspectorHide()
		}
		b := ui.ButtonBase().Key("inspector-toggle").Label(tip).Tooltip(tip).
			Style(style.Height(widget.ControlSM), style.Radius(widget.RadiusPill), style.Padding(0, 10), style.Gap(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
			Expanded(active).Disabled(!fits)
		if fits {
			b.Style(style.Cursor(style.CursorPointer))
		}
		fill, ink, edge := k.Card, k.Text, k.Divider
		if active {
			fill = k.Chip
		}
		if fits {
			b.Style(style.Hover(style.Background(fill.Mix(k.Text, 0.06))), style.Pressed(style.Background(fill.Mix(k.Text, 0.12))))
		}
		b.Style(style.Background(fill), style.BorderWidth(1), style.BorderColor(edge))
		b.Children(func() {
			if info.hasDot {
				widget.StatusDot(info.tone, widget.StatusDotSM)
			} else {
				ui.Icon(widget.IconSidebar).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary), style.NoShrink(true))
			}
			ui.Text(info.text).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(ink), style.SingleLine(true))
		})
		b.OnClick(viewstate.Action(func() {
			p.inspectorOpen = !p.inspectorOpen
			p.inspectorTouched = true
		}))
	})
}

func (a *Page) inspectorRail(p *chatPane) {
	k := widget.Of()
	ui.Column().Key("inspector-rail").Style(style.Width(inspectorRailWidth), style.Height(style.Fill), style.NoShrink(true), style.Background(k.Sidebar), style.BorderColor(k.Divider), style.BorderWidth(0, 0, 0, 1)).Children(func() {
		ui.ScrollView().Key("inspector-scroll").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(14, 14, 16, 14), style.Gap(12)).Children(func() {
				ui.DynamicOn(viewstate.Changes(), func(uint64) {
					if len(p.state.Todos) > 0 {
						inspectorTodoCard(p.state.Todos)
					}
					a.crewCards(p)
					if hasInspectorBackground(p.state) {
						a.inspectorBackgroundCard(p)
					}
				})
			})
		})
	})
}

func inspectorTodoCard(todos []sessionproto.Todo) {
	k := widget.Of()
	countColor := widget.StatusTextColor(k, widget.StatusRunning)
	if todosDone(todos) == len(todos) {
		countColor = widget.StatusTextColor(k, widget.StatusSuccess)
	}
	card := widget.CardSurface(k).Paint(ui.Column()).Style(style.Width(style.Fill), style.Overflow(style.Clip))
	card.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
			inspectorTodoRing(todos)
			ui.Text(locales.InspectorTodoTitle()).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			ui.Text(todoPosition(todos)).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(countColor), style.SingleLine(true), style.NoShrink(true))
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(k.Divider))
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 14, 12, 14), style.Gap(8)).Children(func() {
			for _, t := range todos {
				inspectorTodoRow(t)
			}
		})
	})
}

func inspectorTodoRing(todos []sessionproto.Todo) {
	if todosDone(todos) == len(todos) {
		inspectorTodoMark(sessionproto.TodoCompleted)
		return
	}
	widget.RingArc(16, todoRingFraction(todos), widget.StatusColor(widget.Of(), widget.StatusRunning)).Style(style.NoShrink(true))
}

func inspectorTodoRow(t sessionproto.Todo) {
	c := ui.Current()
	k := widget.Of()
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start)).Children(func() {
		ui.Box().Style(style.Width(16), style.Height(16), style.Margin(2, 0, 0, 0), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			inspectorTodoMark(t.Status)
		})
		shown := t.ContentIn(c.Locale())
		if t.Status == sessionproto.TodoInProgress {
			shown = t.ActiveFormIn(c.Locale())
		}
		text := ui.Text(shown).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.4), style.Grow(1), style.MinWidth(0))
		switch t.Status {
		case sessionproto.TodoCompleted:
			text.Style(style.TextColor(k.Tertiary), style.Strikethrough(true))
		case sessionproto.TodoInProgress:
			text.Style(style.TextColor(k.Text), style.FontWeight(style.Weight(widget.WeightSelected)))
		default:
			text.Style(style.TextColor(k.Secondary))
		}
	})
}

func inspectorTodoMark(s string) {
	k := widget.Of()
	switch s {
	case sessionproto.TodoCompleted:
		ui.Box().Style(style.Width(15), style.Height(15), style.Radius(7.5), style.Background(widget.StatusFill(k, widget.StatusSuccess)), style.Align(style.Center), style.Justify(style.Center)).Label(locales.TodoDone()).Children(func() {
			ui.Icon(widget.IconOK).Style(style.Width(10), style.Height(10), style.TextColor(widget.StatusColor(k, widget.StatusSuccess)))
		})
	case sessionproto.TodoInProgress:
		running := widget.StatusColor(k, widget.StatusRunning)
		ui.Box().Style(style.Width(15), style.Height(15), style.Radius(7.5), style.BorderWidth(1.5), style.BorderColor(running), style.Align(style.Center), style.Justify(style.Center)).Label(locales.TodoInProgress()).Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(running))
		})
	default:
		ui.Box().Style(style.Width(15), style.Height(15), style.Radius(7.5), style.BorderWidth(1.2), style.BorderColor(k.Tertiary)).Label(locales.TodoPending())
	}
}

func hasInspectorBackground(s chat.State) bool {
	return hasAgentTreeEntry(s) || hasExtraBackgroundTasks(s)
}

func (a *Page) inspectorBackgroundCard(p *chatPane) {
	k := widget.Of()
	s := p.state
	hasTree := hasAgentTreeEntry(s)
	// 详情轨只画在跑的后台任务，排位也只按在跑的算，免得刚结束的任务把这一组顶上去
	var running []tasks.Task
	for _, t := range s.ExtraTasks() {
		if t.Running() {
			running = append(running, t)
		}
	}
	active := s.RestActive()
	tone := widget.StatusNeutral
	if active > 0 {
		tone = widget.StatusRunning
	}
	if hasTree && s.AgentTree.AlertCount > 0 {
		tone = widget.StatusWarning
	}
	card := widget.CardSurface(k).Paint(ui.Column()).Style(style.Width(style.Fill), style.Overflow(style.Clip))
	card.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
			widget.StatusDot(tone, widget.StatusDotSM)
			ui.Text(locales.InspectorBackgroundTitle()).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			if active > 0 {
				widget.Badge(locales.InspectorRunningCount(active), tone)
			} else {
				ui.Text(locales.InspectorEnded()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.NoShrink(true))
			}
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(k.Divider))
		ui.Column().Style(style.Width(style.Fill), style.Padding(10, 14, 12, 14), style.Gap(10)).Children(func() {
			// 执行树与在跑的后台任务按中枢的顺序，新开始的在上
			for _, kind := range s.BackgroundOrder(hasTree, false, running) {
				switch kind {
				case chat.BackgroundEntryTree:
					a.inspectorAgentTreeItem(s)
				case chat.BackgroundEntryTasks:
					for _, t := range running {
						a.inspectorTaskItem(p, t)
					}
				}
			}
			if !hasTree && len(running) == 0 {
				if finished := s.FinishedExtraTasksCount(); finished > 0 {
					ui.Text(locales.TasksSummaryFinishedTasks(finished)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Width(style.Fill))
				}
			}
		})
		if hasTree {
			inspectorJumpRow("inspector-agent-tree", locales.InspectorViewAgentTree(), func() { a.openAgentTree(p) })
		}
		if !hasTree || hasExtraBackgroundTasks(s) {
			inspectorJumpRow("inspector-all-tasks", locales.TasksView(), p.openTasks)
		}
	})
}

func (a *Page) inspectorAgentTreeItem(s chat.State) {
	c := ui.Current()
	k := widget.Of()
	entry := s.AgentTreeEntry(c.Locale())
	if entry == nil {
		return
	}
	tree := s.AgentTree
	if s.Process && tree != nil && tree.ActiveCount > 0 {
		name := cmp.Or(tasks.SingleLine(tree.ActiveLabel), entry.PrimaryRootTitle, entry.Title)
		action := tasks.SingleLine(tree.ActiveAction)
		elapsed := a.formatElapsedSince(agentTreeRunningStartedAt(s))
		ui.Column().Key("inspector-tree-active").Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				widget.SpinnerColored(widget.StatusColor(k, widget.StatusRunning)).Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
				ui.Text(name).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.MaxLines(2), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				if elapsed != "" {
					ui.Text(elapsed).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Secondary), style.SingleLine(true), style.NoShrink(true))
				}
			})
			if action != "" {
				ui.Text(locales.InspectorRecentAction(action)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Padding(0, 0, 0, 20))
			}
			if tree.AlertCount > 0 {
				ui.Text(locales.SwarmAlertCount(tree.AlertCount)).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.StatusTextColor(k, widget.StatusWarning)), style.Padding(0, 0, 0, 20))
			}
		})
		return
	}
	ui.Column().Key("inspector-tree-idle").Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		ui.Text(cmp.Or(entry.PrimaryRootTitle, entry.Title)).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Width(style.Fill))
		if entry.EntrySummary != "" {
			ui.Text(entry.EntrySummary).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Width(style.Fill))
		}
	})
}

func (a *Page) inspectorTaskItem(p *chatPane, t tasks.Task) {
	k := widget.Of()
	title := taskTitle(t)
	detail := tasks.SingleLine(t.Progress)
	if detail == "" {
		detail = taskKind(t)
	}
	elapsed := a.formatElapsedSince(t.StartedAt)
	b := ui.ButtonBase().Key("inspector-task/"+t.ID).Label(title).Style(style.Width(style.Fill), style.Padding(4, 6), style.Margin(-4, -6), style.Cursor(style.CursorPointer)).FocusRingOffset(-2)
	widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
	b.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				widget.SpinnerColored(widget.StatusColor(k, widget.StatusRunning)).Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
				ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				if elapsed != "" {
					ui.Text(elapsed).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Secondary), style.SingleLine(true), style.NoShrink(true))
				}
			})
			if detail != "" {
				ui.Text(detail).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Padding(0, 0, 0, 20))
			}
		})
	})
	b.OnClick(viewstate.Action(func() {
		if t.Kind == tasks.KindAgent && t.ToolUseID != "" {
			a.openSubagent(p, t.ToolUseID)
			return
		}
		a.openTask(p, t)
	}))
}

func inspectorJumpRow(key, label string, onClick func()) {
	k := widget.Of()
	ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(k.Divider))
	b := ui.ButtonBase().Key(key).Label(label).Style(style.Width(style.Fill), style.MinHeight(36), style.Padding(6, 14), style.Gap(6), style.Align(style.Center), style.Cursor(style.CursorPointer)).FocusRingOffset(-2)
	paintRowState(k, b)
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		ui.Icon(widget.IconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.Margin(0, -3, 0, 0), style.NoShrink(true))
	})
	b.OnClick(viewstate.Action(onClick))
}

func (a *Page) formatElapsedSince(startedAt int64) string {
	c := ui.Current()
	if startedAt <= 0 {
		return ""
	}
	return tasks.FormatElapsedIn(c.Locale(), a.tickSince(startedAt))
}

func (a *Page) tickSince(startedAt int64) int64 {
	c := ui.Current()
	ms := max(a.now().UnixMilli()-startedAt, 0)
	ui.OnCleanup(c.After(time.Second-time.Duration(ms%1000)*time.Millisecond, viewstate.Refresh))
	return ms
}

func agentTreeRunningStartedAt(s chat.State) int64 {
	if !s.Process || s.AgentTree == nil || s.AgentTree.ActiveCount <= 0 {
		return 0
	}
	roots := make(map[string]bool, len(s.AgentTree.Roots))
	for _, r := range s.AgentTree.Roots {
		if r.ID != "" && (r.Status == sessionproto.AgentNodeRunning || r.Status == sessionproto.AgentNodeWaiting) {
			roots[r.ID] = true
		}
	}
	var matched, fallback int64
	for _, t := range s.Tasks {
		if !t.Running() || t.StartedAt <= 0 {
			continue
		}
		if roots[t.ID] || (t.ToolUseID != "" && roots[t.ToolUseID]) {
			if matched == 0 || t.StartedAt < matched {
				matched = t.StartedAt
			}
		}
		if t.Kind == tasks.KindAgent && (fallback == 0 || t.StartedAt < fallback) {
			fallback = t.StartedAt
		}
	}
	if matched > 0 {
		return matched
	}
	return fallback
}

func todoPositionCount(l []sessionproto.Todo) int {
	n := todosDone(l)
	if todoAt(l, sessionproto.TodoInProgress) >= 0 {
		n++
	}
	return min(n, len(l))
}

func todoPosition(l []sessionproto.Todo) string {
	return strconv.Itoa(todoPositionCount(l)) + "/" + strconv.Itoa(len(l))
}

func todoRingFraction(l []sessionproto.Todo) float32 {
	if len(l) == 0 {
		return 0
	}
	return float32(todoPositionCount(l)) / float32(len(l))
}

func todosDone(l []sessionproto.Todo) int {
	n := 0
	for _, t := range l {
		if t.Status == sessionproto.TodoCompleted {
			n++
		}
	}
	return n
}

func todoAt(l []sessionproto.Todo, status string) int {
	return slices.IndexFunc(l, func(t sessionproto.Todo) bool { return t.Status == status })
}
