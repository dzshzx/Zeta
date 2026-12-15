package chatpage

import (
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
	// inspectorRailWidth 是右侧「会话详情轨」的最小宽度（DIP）。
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
	p := a.pane
	if p == nil || p.ws.visible() {
		return false
	}
	// 常驻的进度也能在较小的分栏里工作。只有子代理时优先给聊天留出阅读宽度。
	if p.ws.pinned || len(p.state.Todos) > 0 || p.crews.any() || p.crews.boardProblem(p.state) || len(p.crews.agents.other) > 0 {
		return a.chatPageWidth() >= inspectorRailWidth+inspectorMainMinWidth
	}
	return a.chatPageWidth() >= 1096
}

func (a *Page) summaryInGutter(p *chatPane) bool {
	return a.chatPageWidth() >= 936+2*p.ws.summary.Get()
}

func (a *Page) chatStreamWidth(p *chatPane) float32 {
	avail := a.chatPageWidth()
	if p.ws.visible() {
		return max(0, avail-a.workspaceWidth(p)-1)
	}
	if a.showInspectorRail(p) && p.ws.summary != nil {
		width := min(p.ws.summary.Get(), avail-inspectorMainMinWidth-1) + 1
		avail -= width
		if a.summaryInGutter(p) {
			avail -= width
		}
	}
	return avail
}

// hasInspectorContent 报告当前对话有没有东西放进右侧详情轨：待办、在跑的工作流、还在的协同队伍、子代理与后台任务。
// 都没有时隐藏顶栏详情开关，不留空轨；结束了的工作流和队伍从聊天里的记录行或后台任务页进。
func hasInspectorContent(p *chatPane) bool {
	return len(p.state.Todos) > 0 || p.crews.any() || p.crews.boardProblem(p.state) || p.crews.agents.any() || len(p.crews.agents.other) > 0
}

func syncInspectorOpen(p *chatPane) {
	if p == nil || p.inspectorTouched {
		return
	}
	p.inspectorOpen = len(p.state.Todos) > 0 || p.state.ActiveBackgroundCount() > 0 || len(p.crews.agents.active) > 0 || p.crews.any()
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

func inspectorPillSummary(s chat.State, agents int) inspectorPillInfo {
	status := s.BackgroundStatus(s.Busy)
	active := status.Running
	if status.Kind == chat.BackgroundKindAgents && agents > 0 {
		active = agents
	}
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
		return buttonState{inspectorPillSummary(p.state, len(p.crews.agents.active)), a.inspectorFits(), a.showInspectorRail(p) || p.ws.popup}
	}), func(state buttonState) {
		k := widget.Of()
		info, fits := state.info, state.fits
		active := state.open
		tip := locales.InspectorShow()
		if active {
			tip = locales.InspectorHide()
		}
		b := ui.ButtonBase().Key("inspector-toggle").Label(tip).Tooltip(tip).
			Style(style.Height(widget.ControlSM), style.Radius(widget.RadiusPill), style.Padding(0, 10), style.Gap(6), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
			Expanded(active)
		b.Style(style.Cursor(style.CursorPointer))
		fill, ink, edge := k.Card, k.Text, k.Divider
		if active {
			fill = k.Chip
		}
		b.Style(style.Hover(style.Background(fill.Mix(k.Text, 0.06))), style.Pressed(style.Background(fill.Mix(k.Text, 0.12))))
		b.Style(style.Background(fill), style.BorderWidth(1), style.BorderColor(edge))
		b.Children(func() {
			if info.hasDot {
				widget.StatusDot(info.tone, widget.StatusDotSM)
			} else {
				ui.Icon(widget.IconTodo).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary), style.NoShrink(true))
			}
			ui.Text(info.text).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(ink), style.SingleLine(true))
		})
		b.OnClick(viewstate.Action(func() {
			if !fits || p.ws.popup {
				p.ws.popup = !p.ws.popup
				return
			}
			p.inspectorOpen = !p.inspectorOpen
			p.inspectorTouched = true
			a.workspaceSave(p)
		}))
	})
}

func (a *Page) inspectorRail(p *chatPane, popup bool) {
	k := widget.Of()
	panel := ui.Column().Key("inspector-rail").Style(style.Width(inspectorRailWidth), style.NoShrink(true), style.Overflow(style.Clip))
	if popup {
		panel.Style(style.Position(style.Absolute), style.Right(12), style.Top(4), style.MaxHeight(style.Percent(94)), style.MaxWidth(style.Percent(96)))
		widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.Card, Edge: k.Divider}.Paint(panel), k)
	} else {
		panel.Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(k.Card))
	}
	panel.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(9, 14, 0, 18), style.Align(style.Center), style.Gap(5)).Children(func() {
			ui.Text(locales.WsSummary()).Style(style.Grow(1), style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text))
			chatBranch(func() bool { return p.ws.pinned }, func() {
				label := locales.WsSummaryPin()
				if p.ws.pinned {
					label = locales.WsSummaryUnpin()
				}
				widget.FlatButton(widget.IconPin, label, 26, 14).Checked(p.ws.pinned).OnClick(viewstate.Action(func() {
					p.ws.pinned = !p.ws.pinned
					p.inspectorOpen, p.inspectorTouched = p.ws.pinned, true
					if p.ws.pinned && a.chatPageWidth() >= 720 {
						p.ws.popup = false
						if p.ws.visible() {
							a.workspaceToggle(p)
						}
					}
					a.workspaceSave(p)
				}))
			})
			if popup {
				widget.FlatButton(widget.IconClose, locales.CommonClose(), 26, 14).OnClick(viewstate.Action(func() { p.ws.popup = false }))
			}
		})
		ui.ScrollView().Key("inspector-scroll").Style(style.Width(style.Fill), style.MinHeight(0), style.Shrink(1)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(10, 12, 18, 12), style.Gap(12)).Children(func() {
				ui.DynamicOn(viewstate.Changes(), func(uint64) {
					if cwd := a.workspaceRoot(p); cwd != "" {
						ui.Column().Style(style.Width(style.Fill)).Children(func() {
							a.summaryLink(locales.WsTabFiles(), cwd, widget.IconFolder, func() { a.openWorkspace(p, wsFiles) })
							var plus, minus int
							changes := chat.LastTurnChanges(p.list.Items())
							for _, f := range changes {
								plus += f.Added
								minus += f.Deleted
							}
							text := ""
							if len(changes) > 0 {
								text = locales.WsReviewLastTurn() + "  +" + strconv.Itoa(plus) + "  −" + strconv.Itoa(minus)
							}
							a.summaryLink(locales.WsTabReview(), text, widget.IconBranch, func() {
								if len(changes) > 0 {
									a.workspaceLastTurn(p)
								} else {
									a.openWorkspace(p, wsReview)
								}
							})
						})
					}
					if n := len(p.state.Artifacts); n > 0 {
						a.summaryLink(locales.ChatArtifactsTitle(), strconv.Itoa(n), widget.IconPuzzle, func() { a.openWorkspace(p, wsArtifacts) })
					}
					if len(p.state.Todos) > 0 {
						ui.Column().Style(style.Width(style.Fill)).Children(func() {
							inspectorTodoCard(p.state.Todos)
							inspectorJumpRow("open-plan", locales.WsTabPlan(), func() { a.openWorkspace(p, wsPlan) })
						})
					}
					a.crewCards(p)
					a.workspaceAgentSummary(p)
					if other := p.crews.agents.other; len(other) > 0 {
						a.inspectorBackgroundCard(p, other)
					}
				})
			})
		})
	})
}

func (a *Page) summaryLink(label, detail string, icon *ui.SVG, open func()) {
	k := widget.Of()
	b := ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.MinHeight(34), style.Padding(3, 6), style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer))
	widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b)
	b.OnClick(viewstate.Action(open)).Children(func() {
		ui.Icon(icon).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(k.Secondary))
		ui.Text(label).Style(style.FontSize(widget.SizeBodyS), style.NoShrink(true), style.TextColor(k.Text))
		ui.Spacer()
		if detail != "" {
			ui.Text(detail).Style(style.FontSize(widget.SizeBodyXS), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…"), style.TextColor(k.Secondary)).TruncateMiddle().Tooltip(detail)
		}
		ui.Icon(widget.IconForward).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(k.Tertiary))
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

func (a *Page) inspectorBackgroundCard(p *chatPane, list []tasks.Task) {
	k := widget.Of()
	active := 0
	for _, t := range list {
		if t.Running() {
			active++
		}
	}
	tone := widget.StatusNeutral
	if active > 0 {
		tone = widget.StatusRunning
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
			for _, t := range list {
				if t.Running() {
					a.inspectorTaskItem(p, t)
				}
			}
			if active == 0 {
				ui.Text(locales.TasksSummaryFinishedTasks(len(list))).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Width(style.Fill))
			}
		})
		inspectorJumpRow("inspector-all-tasks", locales.TasksView(), func() { a.openWorkspace(p, wsTasks) })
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
