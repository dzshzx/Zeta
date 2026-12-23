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
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// inspectorRailWidth 是右侧「会话详情轨」的默认宽度（DIP）。
	inspectorRailWidth float32 = 300
	// inspectorMainMinWidth 是展开右侧详情轨时左侧聊天主区至少保留的宽度（DIP）。
	inspectorMainMinWidth float32 = 420
	// 浮动摘要能常驻时，除摘要以外的最小可用宽度。由正文目标宽度和两侧留白推得。
	summaryMinRoom float32 = chatview.ContentWidth + 2*180 - inspectorRailWidth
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

type summaryMode uint8

const (
	summaryOverlay summaryMode = iota
	summaryShift
	summaryGutter
	summaryDocked
)

// 摘要依据聊天窗格剩下的宽度排布。只有停靠模式要求独占右栏，浮动摘要在大屏上能和标签并排。
func summaryPlacement(room, width float32, docked, workspaceOpen bool) summaryMode {
	if docked {
		if !workspaceOpen && room >= max(720, 2*width) {
			return summaryDocked
		}
		return summaryOverlay
	}
	if room < summaryMinRoom+width {
		return summaryOverlay
	}
	if room < chatview.ContentWidth+2*(width+8+92) {
		return summaryShift
	}
	return summaryGutter
}

func (a *Page) transcriptRoom(p *chatPane) float32 {
	room := a.chatPageWidth()
	if p.ws.visible() {
		room -= a.workspaceWidth(p) + 1
	}
	return max(0, room)
}

func (w *workspace) summaryTarget() float32 {
	if w.summary != nil {
		return w.summary.Get()
	}
	return w.summaryWidth()
}

func (a *Page) summaryMode(p *chatPane) summaryMode {
	return summaryPlacement(a.transcriptRoom(p), p.ws.summaryTarget(), p.ws.docked, p.ws.visible())
}

func (a *Page) showInspectorRail(p *chatPane) bool {
	return a.inspectorAvailable(p) && a.summaryMode(p) != summaryOverlay && a.hub.Settings().SummaryPinned()
}

// 分隔线占 1 DIP。让位时正文向左移半个摘要宽度再加 4，留白足够时左右留出相等的空间。
func (a *Page) summaryInsets(p *chatPane) (left, right float32) {
	switch a.summaryMode(p) {
	case summaryGutter:
		return p.ws.summaryTarget() + 1, 0
	case summaryShift:
		return 0, 7
	}
	return 0, 0
}

func (a *Page) chatStreamWidth(p *chatPane) float32 {
	avail := a.transcriptRoom(p)
	if a.showInspectorRail(p) {
		left, right := a.summaryInsets(p)
		avail -= min(p.ws.summaryTarget(), avail-inspectorMainMinWidth-1) + 1 + left + right
	}
	return avail
}

// hasInspectorContent 报告当前对话有没有东西放进右侧详情轨：待办、在跑的工作流、还在的协同队伍、子代理与后台任务。
// 已结束的工作流和队伍从聊天记录或后台任务页进入。
func hasInspectorContent(p *chatPane) bool {
	return len(p.state.Todos) > 0 || p.crews.any() || p.crews.boardProblem(p.state) || p.crews.agents.any() || len(p.crews.agents.other) > 0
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
		return inspectorPillInfo{}
	}
	tone := widget.StatusRunning
	if hasInspectorAlert(s) {
		tone = widget.StatusWarning
	} else if active == 0 && hasTodos && todoAt(s.Todos, sessionproto.TodoFailed) >= 0 {
		tone = widget.StatusError
	} else if active == 0 && hasTodos && todosAllTerminal(s.Todos) && todosDone(s.Todos) > 0 {
		tone = widget.StatusSuccess
	}
	return inspectorPillInfo{
		text:   strings.Join(parts, " · "),
		tone:   tone,
		hasDot: true,
	}
}

func (a *Page) pinSummary(on bool) {
	if err := a.hub.Settings().SetSummaryPinned(on); err != nil {
		a.toast = locales.WsSaveError()
	}
}

func (a *Page) summaryVisible(p *chatPane) bool {
	if a.summaryMode(p) == summaryOverlay {
		return p.ws.popup != nil && p.ws.popup.Get()
	}
	return a.hub.Settings().SummaryPinned()
}

func (a *Page) toggleSummary(p *chatPane) {
	if a.summaryMode(p) == summaryOverlay {
		if popup := p.ws.popup; popup != nil {
			popup.Set(!popup.Peek())
		}
		return
	}
	a.pinSummary(!a.hub.Settings().SummaryPinned())
}

func (a *Page) inspectorToggleButton(p *chatPane) {
	k := widget.Of()
	w := &p.ws
	popup := ui.NewSignal(false)
	w.popup = popup
	ui.OnCleanup(func() {
		if w.popup == popup {
			w.popup = nil
		}
	})
	overlay := viewstate.Bind(func() bool { return a.summaryMode(p) == summaryOverlay })
	active := viewstate.Bind(func() bool { return a.summaryVisible(p) })
	label := func() string {
		if active() {
			return locales.InspectorHide()
		}
		return locales.InspectorShow()
	}
	b := ui.ButtonBase().Key("inspector-toggle").Label(label).Tooltip(label).Expanded(active).KeepFocus().
		Style(style.Height(widget.ControlMD), style.MinWidth(widget.ControlMD), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))
	widget.Surface{Shape: widget.ShapeControl}.PaintToggle(b, active)
	b.Children(func() {
		ui.DynamicOn(viewstate.Bind(func() inspectorPillInfo {
			if a.chatPageWidth() < 560 {
				return inspectorPillInfo{}
			}
			return inspectorPillSummary(p.state, len(p.crews.agents.active))
		}), func(info inspectorPillInfo) {
			if !info.hasDot {
				return
			}
			ui.Row().Style(style.Align(style.Center), style.Padding(0, 0, 0, 9), style.Gap(6)).Children(func() {
				widget.StatusDot(info.tone, widget.StatusDotSM)
				ui.Text(info.text).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Text), style.SingleLine(true))
			})
		})
		ui.Icon(widget.IconSummary).Style(style.Width(19), style.Height(19), style.Margin(0, (widget.ControlMD-19)/2), style.TextColor(k.Text))
	})
	b.OnClick(viewstate.Action(func() { a.toggleSummary(p) })).ContextMenu(func(m *ui.Menu) {
		pinned := a.hub.Settings().SummaryPinned()
		text := locales.WsSummaryPin()
		if pinned {
			text = locales.WsSummaryUnpin()
		}
		m.Item(text).OnClick(viewstate.Action(func() { a.pinSummary(!pinned) }))
		m.Item(locales.WsSummaryDock()).Checked(w.docked).OnClick(viewstate.Action(func() { a.dockSummary(p) }))
	})
	ui.Watch(overlay, func(on, _ bool) {
		if !on {
			popup.Set(false)
		}
	})
	ui.Show(overlay, func() {
		ui.PopoverBase(b, popup, func(panel ui.Element) {
			widget.Shadow(widget.Surface{Shape: widget.ShapePopup, Fill: k.Card, Edge: k.Divider}.Paint(panel), k)
			a.inspectorRail(p, true)
		}, ui.Placement{Align: style.End, Offset: 8})
	})
}

func (a *Page) dockSummary(p *chatPane) {
	p.ws.docked = !p.ws.docked
	if p.ws.docked {
		a.pinSummary(true)
	}
	a.workspaceSave(p)
}

func (a *Page) inlineSummary(p *chatPane) {
	chatBranch(func() bool { return p.ws.docked }, func() {
		if p.ws.docked {
			a.inspectorRail(p, false)
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(4, 12, 14, 0)).Children(func() {
			a.inspectorRail(p, false)
		})
	})
}

type summaryKey struct {
	conv     *chat.Conversation
	revision uint64
	lang     string
}

func (p *chatPane) summaryKey(rev uint64) summaryKey {
	return summaryKey{p.conv, rev, p.crews.key.lang}
}

func (a *Page) inspectorRail(p *chatPane, popup bool) {
	k := widget.Of()
	c := ui.Current()
	panel := ui.Column().Key("inspector-rail").Style(style.Width(style.Fill), style.Overflow(style.Clip))
	if popup {
		panel.Style(style.Width(func() style.Length { return style.Px(min(p.ws.summaryTarget(), max(0, c.Size().Get().Width-24))) }),
			style.MaxHeight(func() style.Length {
				return style.Px(max(0, c.Size().Get().Height-widget.DesktopBarHeight-headerHeight-28))
			}))
	} else if p.ws.docked {
		panel.Style(style.Height(style.Fill), style.Background(k.Card), style.BorderWidth(0, 0, 0, 1), style.BorderColor(k.Divider))
	} else {
		// 浮动摘要随内容收高，给正文留白，不在整条右边缘画分隔线。
		widget.Surface{Shape: widget.ShapeCard, Fill: k.Card, Edge: k.Divider}.Paint(panel)
		panel.Style(style.MaxHeight(style.Percent(100)))
	}
	panel.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(9, 14, 0, 18), style.Align(style.Center), style.Gap(5)).Children(func() {
			ui.Text(locales.WsSummary()).Style(style.Grow(1), style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text))
			chatBranch(func() bool { return p.ws.docked }, func() {
				label := locales.WsSummaryDock()
				if p.ws.docked {
					label = locales.WsSummaryUndock()
				}
				widget.FlatButton(widget.IconPin, label, widget.FlatPanel.WithIcon(14)).Checked(p.ws.docked).OnClick(viewstate.Action(func() { a.dockSummary(p) }))
			})
			if popup {
				widget.FlatButton(widget.IconClose, locales.CommonClose(), widget.FlatPanel.WithIcon(14)).OnClick(viewstate.Action(p.ws.dismissSummary))
			}
		})
		widget.ScrollBody().Key("inspector-scroll").Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(10, 12, 18, 12), style.Gap(12)).Children(func() {
				type fileKey struct {
					conv      *chat.Conversation
					seq       uint64
					cwd, lang string
					repo      workspaceRepo
				}
				chatBranch(func() fileKey { return fileKey{p.conv, p.itemSeq, a.workspaceRoot(p), p.crews.key.lang, p.ws.repo} }, func() { a.summaryFiles(p) })
				chatBranch(func() summaryKey { return p.summaryKey(p.revs.Artifacts) }, func() {
					if n := len(p.state.Artifacts); n > 0 {
						a.summaryLink(locales.ChatArtifactsTitle(), strconv.Itoa(n), widget.IconPuzzle, func() { a.openWorkspace(p, wsArtifacts) })
					}
				})
				chatBranch(func() summaryKey { return p.summaryKey(p.revs.Todos) }, func() {
					if len(p.state.Todos) > 0 {
						ui.Column().Style(style.Width(style.Fill)).Children(func() {
							inspectorTodoCard(p.state.Todos)
							inspectorJumpRow("open-plan", locales.WsTabPlan(), func() { a.openWorkspace(p, wsPlan) })
						})
					}
				})
				// 工作流与后台命令有运行计时，保持原来的刷新周期。
				ui.DynamicOn(viewstate.Changes(), func(uint64) { a.crewCards(p) })
				chatBranch(func() crewsKey { return p.crews.key }, func() { a.workspaceAgentSummary(p) })
				ui.DynamicOn(viewstate.Changes(), func(uint64) {
					if other := p.crews.agents.other; len(other) > 0 {
						a.inspectorBackgroundCard(p, other)
					}
				})
			})
		})
	})
}

// 本轮记录在没有 Git 或工作目录时也可读。
func (a *Page) summaryFiles(p *chatPane) {
	cwd := a.workspaceRoot(p)
	changes := p.lastTurnChanges()
	if cwd == "" && len(changes) == 0 {
		return
	}
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		if cwd != "" {
			a.summaryLink(locales.WsTabFiles(), cwd, widget.IconFolder, func() { a.openWorkspace(p, wsFiles) })
		}
		if len(changes) == 0 {
			if !p.ws.repo.unavailable {
				a.summaryLink(locales.WsTabReview(), p.ws.repo.branch, widget.IconBranch, func() { a.openWorkspace(p, wsReview) })
			}
			return
		}
		var plus, minus int
		for _, f := range changes {
			plus += f.Added
			minus += f.Deleted
		}
		text := locales.WsReviewLastTurn() + "  +" + strconv.Itoa(plus) + "  −" + strconv.Itoa(minus)
		a.summaryLink(locales.WsTabReview(), text, widget.IconBranch, func() { a.workspaceLastTurn(p) })
	})
}

func (a *Page) summaryLink(label, detail string, icon *ui.SVG, open func()) {
	k := widget.Of()
	b := ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.MinHeight(34), style.Padding(3, 6), style.Gap(8), style.Align(style.Center))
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

func dividerSection(key string, body func()) {
	col := ui.Column().Style(style.Width(style.Fill))
	if key != "" {
		col.Key(key)
	}
	col.Children(func() {
		ui.Divider()
		body()
	})
}

func inspectorSection(lead func(), title, count string, countColor style.Color, bodyGap float32, body func()) {
	ui.Row().Style(style.Width(style.Fill), style.Padding(12, 14, 6, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
		if lead != nil {
			lead()
		}
		widget.CompactTitle(title, widget.WeightSectionTitle)
		widget.NumericMeta(count, countColor)
	})
	ui.Column().Style(style.Width(style.Fill), style.Padding(4, 14, 10, 14), style.Gap(bodyGap)).Children(body)
}

func todoProgressTone(todos []sessionproto.Todo) widget.StatusTone {
	switch {
	case todoAt(todos, sessionproto.TodoFailed) >= 0:
		return widget.StatusError
	case todosAllTerminal(todos) && todosDone(todos) > 0:
		return widget.StatusSuccess
	default:
		return widget.StatusRunning
	}
}

func inspectorTodoCard(todos []sessionproto.Todo) {
	k := widget.Of()
	countColor := widget.StatusTextColor(k, todoProgressTone(todos))
	dividerSection("", func() {
		inspectorSection(func() { inspectorTodoRing(todos) }, locales.InspectorTodoTitle(), todoPosition(todos), countColor, 8, func() {
			for _, t := range todos {
				inspectorTodoRow(t)
			}
		})
	})
}

func inspectorTodoRing(todos []sessionproto.Todo) {
	if todoAt(todos, sessionproto.TodoFailed) >= 0 && todosAllTerminal(todos) {
		inspectorTodoMark(sessionproto.TodoFailed)
		return
	}
	if todosDone(todos) == len(todos) {
		inspectorTodoMark(sessionproto.TodoCompleted)
		return
	}
	widget.RingArc(16, todoRingFraction(todos), widget.StatusColor(widget.Of(), widget.StatusRunning)).Style(style.NoShrink(true))
}

func todoPriorityBadge(priority string) (string, widget.StatusTone, bool) {
	switch strings.ToLower(strings.TrimSpace(priority)) {
	case "high":
		return locales.TodoPriorityHigh(), widget.StatusError, true
	case "medium":
		return locales.TodoPriorityMedium(), widget.StatusWarning, true
	case "low":
		return locales.TodoPriorityLow(), widget.StatusNeutral, true
	default:
		return "", widget.StatusNeutral, false
	}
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
		case sessionproto.TodoFailed:
			text.Style(style.TextColor(k.Text))
		case sessionproto.TodoCancelled:
			text.Style(style.TextColor(k.Tertiary), style.Strikethrough(true))
		case sessionproto.TodoSkipped:
			text.Style(style.TextColor(k.Tertiary))
		default:
			text.Style(style.TextColor(k.Secondary))
		}
		if label, tone, ok := todoPriorityBadge(t.Priority); ok {
			switch t.Status {
			case sessionproto.TodoCompleted, sessionproto.TodoCancelled, sessionproto.TodoSkipped:
				tone = widget.StatusNeutral
			}
			widget.Tag(label, tone).Style(style.Margin(1, 0, 0, 0), style.NoShrink(true))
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
	case sessionproto.TodoFailed:
		ui.Box().Style(style.Width(15), style.Height(15), style.Radius(7.5), style.Background(widget.StatusFill(k, widget.StatusError)), style.Align(style.Center), style.Justify(style.Center)).Label(locales.TodoFailed()).Children(func() {
			ui.Icon(widget.IconClose).Style(style.Width(10), style.Height(10), style.TextColor(widget.StatusColor(k, widget.StatusError)))
		})
	case sessionproto.TodoCancelled:
		ui.Box().Style(style.Width(15), style.Height(15), style.Radius(7.5), style.Background(widget.StatusFill(k, widget.StatusDisabled)), style.Align(style.Center), style.Justify(style.Center)).Label(locales.TodoCancelled()).Children(func() {
			ui.Icon(widget.IconClose).Style(style.Width(10), style.Height(10), style.TextColor(k.Tertiary))
		})
	case sessionproto.TodoSkipped:
		ui.Box().Style(style.Width(15), style.Height(15), style.Radius(7.5), style.BorderWidth(1.2), style.BorderColor(k.Tertiary), style.Align(style.Center), style.Justify(style.Center)).Label(locales.TodoSkipped()).Children(func() {
			ui.Icon(widget.IconForward).Style(style.Width(10), style.Height(10), style.TextColor(k.Tertiary))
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
	if active == 0 {
		failed := 0
		for _, t := range list {
			if t.State == tasks.StateFailed {
				failed++
			}
		}
		dividerSection("", func() {
			inspectorForwardRow("inspector-all-tasks", locales.InspectorBackgroundTitle(), 40, 8, 8, true, func() { a.openWorkspace(p, wsTasks) }, func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(locales.InspectorBackgroundTitle()).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					ui.Text(locales.TasksSummaryFinishedTasks(len(list))).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				})
				if failed > 0 {
					widget.StatusText(locales.TasksFailedCount(failed), widget.StatusError)
				}
			})
		})
		return
	}
	tone := widget.StatusRunning
	dividerSection("", func() {
		inspectorSection(func() { widget.StatusDot(tone, widget.StatusDotSM) }, locales.InspectorBackgroundTitle(), locales.InspectorRunningCount(active), widget.StatusTextColor(k, tone), 10, func() {
			for _, t := range list {
				if t.Running() {
					a.inspectorTaskItem(p, t)
				}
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
	b := ui.ButtonBase().Key("inspector-task/"+t.ID).Label(title).Style(style.Width(style.Fill), style.Padding(4, 6), style.Margin(-4, -6)).FocusRingOffset(-2)
	widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
	b.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				widget.SpinnerColored(widget.StatusColor(k, widget.StatusRunning)).Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
				widget.CompactTitle(title, widget.WeightItemTitle)
				if elapsed != "" {
					widget.NumericMeta(elapsed, k.Secondary).Style(style.Font(widget.Mono))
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

func inspectorForwardRow(key, label string, minHeight, padY, gap float32, surface bool, onClick func(), body func()) {
	k := widget.Of()
	b := ui.ButtonBase().Key(key).Label(label).
		Style(style.Width(style.Fill), style.MinHeight(minHeight), style.Padding(padY, 14), style.Gap(gap), style.Align(style.Center)).FocusRingOffset(-2)
	if surface {
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b)
	} else {
		paintRowState(k, b)
	}
	b.OnClick(viewstate.Action(onClick)).Children(func() {
		body()
		ui.Icon(widget.IconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.Margin(0, -3, 0, 0), style.NoShrink(true))
	})
}

func inspectorJumpRow(key, label string, onClick func()) {
	ui.Divider()
	inspectorForwardRow(key, label, 36, 6, 6, false, onClick, func() {
		widget.RowLabel(label, widget.SizeBodyS, widget.Of().Text)
	})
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

func todosAllTerminal(l []sessionproto.Todo) bool {
	if len(l) == 0 {
		return false
	}
	for _, t := range l {
		switch t.Status {
		case sessionproto.TodoCompleted, sessionproto.TodoFailed, sessionproto.TodoCancelled, sessionproto.TodoSkipped:
		default:
			return false
		}
	}
	return true
}

func todoAt(l []sessionproto.Todo, status string) int {
	return slices.IndexFunc(l, func(t sessionproto.Todo) bool { return t.Status == status })
}
