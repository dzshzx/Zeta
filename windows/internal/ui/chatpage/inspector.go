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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

const (
	// inspectorRailWidth 是右侧「会话详情轨」的固定宽度（DIP）。
	inspectorRailWidth float32 = 300
	// inspectorMainMinWidth 是展开右侧详情轨时左侧聊天主区至少保留的宽度（DIP）。
	inspectorMainMinWidth float32 = 420
)

// chatPageWidth 返回当前聊天页实际分得的宽度（DIP）：从窗口内容宽度中扣除展开的侧栏与 1 DIP 分隔线。
func (a *Page) chatPageWidth(c *ui.Context) float32 {
	if c == nil {
		return 0
	}
	winW, _ := c.Size()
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

// inspectorFits 报告聊天页当前可用宽度是否足以容纳左侧最小主区与右侧详情轨（>= 720 DIP）。
func (a *Page) inspectorFits(c *ui.Context) bool {
	return a.chatPageWidth(c) >= inspectorMainMinWidth+inspectorRailWidth
}

// chatStreamWidth 返回聊天流与查找栏所在左主区的可用宽度（DIP）。
func (a *Page) chatStreamWidth(c *ui.Context, p *chatPane) float32 {
	avail := a.chatPageWidth(c)
	if a.showInspectorRail(c, p) {
		avail = max(avail-inspectorRailWidth, 0)
	}
	return avail
}

// hasInspectorContent 报告当前对话有没有东西放进右侧详情轨：待办、在跑的工作流、还在的协同队伍、子代理与后台任务。
// 都没有时隐藏顶栏详情开关，不留空轨；结束了的工作流和队伍从聊天里的记录行或后台任务页进。
func hasInspectorContent(p *chatPane) bool {
	return len(p.state.Todos) > 0 || p.crews.any() || hasInspectorBackground(p.state)
}

// syncInspectorOpen 在用户未手动切换过开关时，有待办、活跃后台项或还在的协同队伍就默认展开右侧详情轨。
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

// inspectorToggleButton 是 chatHeader 右侧的紧凑开关胶囊，点击切换右侧会话详情轨的展开与收起。
func (a *Page) inspectorToggleButton(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	info := inspectorPillSummary(p.state)
	fits := a.inspectorFits(c)
	active := p.inspectorOpen && fits
	tip := locales.InspectorShow()
	if active {
		tip = locales.InspectorHide()
	}
	b := ui.ButtonBase(c.Key("inspector-toggle")).Label(tip).Tooltip(tip).
		Height(widget.ControlSM).Radius(widget.RadiusPill).Padding(0, 10).Gap(6).
		AlignItems(ui.Center).Justify(ui.Center).Shrink(0).
		Expanded(active).Disabled(!fits)
	if fits {
		b.Cursor(ui.CursorPointer)
	}
	fill, ink, edge := k.Card, k.Text, k.Divider
	if active {
		fill = k.Chip
	}
	if fits {
		switch {
		case b.Pressed():
			fill = fill.Mix(k.Text, 0.12)
		case b.Hovered():
			fill = fill.Mix(k.Text, 0.06)
		}
	}
	b.Background(fill).Border(1, edge)
	b.Children(func() {
		if info.hasDot {
			widget.StatusDot(c, info.tone, widget.StatusDotSM)
		} else {
			ui.Icon(c, widget.IconSidebar).Size(14, 14).TextColor(k.Secondary).Shrink(0)
		}
		ui.Text(c, info.text).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).FontFeatures("tnum").
			TextColor(ink).SingleLine()
	})
	b.OnClick(func() {
		p.inspectorOpen = !p.inspectorOpen
		p.inspectorTouched = true
	})
}

// inspectorRail 是右侧可折叠的「会话详情轨」：宽 300 DIP、Sidebar 底色、左侧 1px 分隔线，从上到下是任务进度、在跑的工作流、协同队伍、
// 子代理与后台任务。
func (a *Page) inspectorRail(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	ui.Column(c.Key("inspector-rail")).Width(inspectorRailWidth).FillHeight().Shrink(0).
		Background(k.Sidebar).BorderWidth(0, 0, 0, 1).BorderColor(k.Divider).Children(func() {
		ui.Scroll(c.Key("inspector-scroll")).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(14, 14, 16, 14).Gap(12).Children(func() {
				if len(p.state.Todos) > 0 {
					inspectorTodoCard(c, p.state.Todos)
				}
				a.crewCards(c, p)
				if hasInspectorBackground(p.state) {
					a.inspectorBackgroundCard(c, p)
				}
			})
		})
	})
}

func inspectorTodoCard(c *ui.Context, todos []sessionproto.Todo) {
	k := widget.Of(c)
	countColor := widget.StatusTextColor(k, widget.StatusRunning)
	if todosDone(todos) == len(todos) {
		countColor = widget.StatusTextColor(k, widget.StatusSuccess)
	}
	card := widget.CardSurface(k).Paint(ui.Column(c)).FillWidth().Clip()
	card.Children(func() {
		ui.Row(c).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			inspectorTodoRing(c, todos)
			ui.Text(c, locales.InspectorTodoTitle()).FontSize(widget.SizeBodyS).FontWeight(widget.SemiBold).
				TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			ui.Text(c, todoPosition(todos)).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).
				FontFeatures("tnum").TextColor(countColor).SingleLine().Shrink(0)
		})
		ui.Box(c).FillWidth().Height(1).Background(k.Divider)
		ui.Column(c).FillWidth().Padding(8, 14, 12, 14).Gap(8).Children(func() {
			for _, t := range todos {
				inspectorTodoRow(c.Key("inspector-todo/"+t.Key), t)
			}
		})
	})
}

func inspectorTodoRing(c *ui.Context, todos []sessionproto.Todo) {
	if todosDone(todos) == len(todos) {
		inspectorTodoMark(c, sessionproto.TodoCompleted)
		return
	}
	widget.RingArc(c, 16, todoRingFraction(todos), widget.StatusColor(widget.Of(c), widget.StatusRunning)).Shrink(0)
}

func inspectorTodoRow(c *ui.Context, t sessionproto.Todo) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(16, 16).Margin(2, 0, 0, 0).Center().Shrink(0).Children(func() {
			inspectorTodoMark(c, t.Status)
		})
		shown := t.ContentIn(c.Locale())
		if t.Status == sessionproto.TodoInProgress {
			shown = t.ActiveFormIn(c.Locale())
		}
		text := ui.Text(c, shown).FontSize(widget.SizeBodyS).LineHeight(1.4).Grow(1).MinWidth(0)
		switch t.Status {
		case sessionproto.TodoCompleted:
			text.TextColor(k.Tertiary).Strikethrough()
		case sessionproto.TodoInProgress:
			text.TextColor(k.Text).FontWeight(widget.SemiBold)
		default:
			text.TextColor(k.Secondary)
		}
	})
}

func inspectorTodoMark(c *ui.Context, s string) {
	k := widget.Of(c)
	switch s {
	case sessionproto.TodoCompleted:
		ui.Box(c).Size(15, 15).Radius(7.5).Background(widget.StatusFill(k, widget.StatusSuccess)).
			Center().Label(locales.TodoDone()).Children(func() {
			ui.Icon(c, widget.IconOK).Size(10, 10).TextColor(widget.StatusColor(k, widget.StatusSuccess))
		})
	case sessionproto.TodoInProgress:
		running := widget.StatusColor(k, widget.StatusRunning)
		ui.Box(c).Size(15, 15).Radius(7.5).Border(1.5, running).Center().Label(locales.TodoInProgress()).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(running)
		})
	default:
		ui.Box(c).Size(15, 15).Radius(7.5).Border(1.2, k.Tertiary).Label(locales.TodoPending())
	}
}

// hasInspectorBackground 报告有没有普通子代理或后台任务；工作流和协同队伍另有自己的卡，不算在里面。
func hasInspectorBackground(s chat.State) bool {
	return hasAgentTreeEntry(s) || hasExtraBackgroundTasks(s)
}

// inspectorBackgroundCard 是「后台运行」卡：普通子代理的执行树和后台任务。
func (a *Page) inspectorBackgroundCard(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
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
	card := widget.CardSurface(k).Paint(ui.Column(c)).FillWidth().Clip()
	card.Children(func() {
		ui.Row(c).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			widget.StatusDot(c, tone, widget.StatusDotSM)
			ui.Text(c, locales.InspectorBackgroundTitle()).FontSize(widget.SizeBodyS).FontWeight(widget.SemiBold).
				TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if active > 0 {
				widget.Badge(c, locales.InspectorRunningCount(active), tone)
			} else {
				ui.Text(c, locales.InspectorEnded()).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).SingleLine().Shrink(0)
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(k.Divider)
		ui.Column(c).FillWidth().Padding(10, 14, 12, 14).Gap(10).Children(func() {
			// 执行树与在跑的后台任务按中枢的顺序，新开始的在上
			for _, kind := range s.BackgroundOrder(hasTree, false, running) {
				switch kind {
				case chat.BackgroundEntryTree:
					a.inspectorAgentTreeItem(c, s)
				case chat.BackgroundEntryTasks:
					for _, t := range running {
						a.inspectorTaskItem(c, p, t)
					}
				}
			}
			if !hasTree && len(running) == 0 {
				if finished := s.FinishedExtraTasksCount(); finished > 0 {
					ui.Text(c, locales.TasksSummaryFinishedTasks(finished)).FontSize(widget.SizeBodyXS).
						TextColor(k.Secondary).SingleLine().Ellipsis("…").FillWidth()
				}
			}
		})
		if hasTree {
			inspectorJumpRow(c, "inspector-agent-tree", locales.InspectorViewAgentTree(), func() { a.openAgentTree(p) })
		}
		if !hasTree || hasExtraBackgroundTasks(s) {
			inspectorJumpRow(c, "inspector-all-tasks", locales.TasksView(), p.openTasks)
		}
	})
}

func (a *Page) inspectorAgentTreeItem(c *ui.Context, s chat.State) {
	k := widget.Of(c)
	entry := s.AgentTreeEntry(c.Locale())
	if entry == nil {
		return
	}
	tree := s.AgentTree
	if s.Process && tree != nil && tree.ActiveCount > 0 {
		name := cmp.Or(tasks.SingleLine(tree.ActiveLabel), entry.PrimaryRootTitle, entry.Title)
		action := tasks.SingleLine(tree.ActiveAction)
		elapsed := a.formatElapsedSince(c, agentTreeRunningStartedAt(s))
		ui.Column(c.Key("inspector-tree-active")).FillWidth().Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				widget.SpinnerColored(c, widget.StatusColor(k, widget.StatusRunning)).Size(widget.SpinnerXS, widget.SpinnerXS)
				ui.Text(c, name).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).
					TextColor(k.Text).MaxLines(2).Ellipsis("…").Grow(1).MinWidth(0)
				if elapsed != "" {
					ui.Text(c, elapsed).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontFeatures("tnum").
						TextColor(k.Secondary).SingleLine().Shrink(0)
				}
			})
			if action != "" {
				ui.Text(c, locales.InspectorRecentAction(action)).FontSize(widget.SizeBodyXS).
					TextColor(k.Secondary).SingleLine().Ellipsis("…").Padding(0, 0, 0, 20)
			}
			if tree.AlertCount > 0 {
				ui.Text(c, locales.SwarmAlertCount(tree.AlertCount)).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).
					TextColor(widget.StatusTextColor(k, widget.StatusWarning)).Padding(0, 0, 0, 20)
			}
		})
		return
	}
	ui.Column(c.Key("inspector-tree-idle")).FillWidth().Gap(2).Children(func() {
		ui.Text(c, cmp.Or(entry.PrimaryRootTitle, entry.Title)).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).
			TextColor(k.Text).SingleLine().Ellipsis("…").FillWidth()
		if entry.EntrySummary != "" {
			ui.Text(c, entry.EntrySummary).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).
				SingleLine().Ellipsis("…").FillWidth()
		}
	})
}

func (a *Page) inspectorTaskItem(c *ui.Context, p *chatPane, t tasks.Task) {
	k := widget.Of(c)
	title := taskTitle(t)
	detail := tasks.SingleLine(t.Progress)
	if detail == "" {
		detail = taskKind(t)
	}
	elapsed := a.formatElapsedSince(c, t.StartedAt)
	b := ui.ButtonBase(c.Key("inspector-task/"+t.ID)).Label(title).FillWidth().Padding(4, 6).Margin(-4, -6).
		Cursor(ui.CursorPointer).FocusRingOffset(-2)
	widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(c, b)
	b.Children(func() {
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				widget.SpinnerColored(c, widget.StatusColor(k, widget.StatusRunning)).Size(widget.SpinnerXS, widget.SpinnerXS)
				ui.Text(c, title).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).
					TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if elapsed != "" {
					ui.Text(c, elapsed).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontFeatures("tnum").
						TextColor(k.Secondary).SingleLine().Shrink(0)
				}
			})
			if detail != "" {
				ui.Text(c, detail).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).
					SingleLine().Ellipsis("…").Padding(0, 0, 0, 20)
			}
		})
	})
	b.OnClick(func() {
		if t.Kind == tasks.KindAgent && t.ToolUseID != "" {
			a.openSubagent(p, t.ToolUseID)
			return
		}
		a.openTask(p, t)
	})
}

// inspectorJumpRow 是一张卡底部的一行，点了打开它的整页。
func inspectorJumpRow(c *ui.Context, key, label string, onClick func()) {
	k := widget.Of(c)
	ui.Box(c).FillWidth().Height(1).Background(k.Divider)
	b := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().MinHeight(36).
		Padding(6, 14).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).FocusRingOffset(-2)
	switch {
	case b.Pressed():
		b.Background(k.Press)
	case b.Hovered():
		b.Background(k.Hover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(widget.SizeBodyS).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Margin(0, -3, 0, 0).Shrink(0)
	})
	b.OnClick(onClick)
}

func (a *Page) formatElapsedSince(c *ui.Context, startedAt int64) string {
	if startedAt <= 0 {
		return ""
	}
	return tasks.FormatElapsedIn(c.Locale(), a.tickSince(c, startedAt))
}

// tickSince 是从 startedAt 到现在的毫秒数，并安排在它满下一秒时重画。
func (a *Page) tickSince(c *ui.Context, startedAt int64) int64 {
	ms := max(a.now().UnixMilli()-startedAt, 0)
	c.After(time.Second - time.Duration(ms%1000)*time.Millisecond)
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

// todoPositionCount 是当前做到第几项：做完的加上正在做的那一项。
func todoPositionCount(l []sessionproto.Todo) int {
	n := todosDone(l)
	if todoAt(l, sessionproto.TodoInProgress) >= 0 {
		n++
	}
	return min(n, len(l))
}

// todoPosition 是「第几项/共几项」：做完的加上正在做的那一项。
func todoPosition(l []sessionproto.Todo) string {
	return strconv.Itoa(todoPositionCount(l)) + "/" + strconv.Itoa(len(l))
}

// todoRingFraction 是进度环比例，与 todoPosition 的当前项口径一致。
func todoRingFraction(l []sessionproto.Todo) float32 {
	if len(l) == 0 {
		return 0
	}
	return float32(todoPositionCount(l)) / float32(len(l))
}

// todosDone 是清单里做完了几项。
func todosDone(l []sessionproto.Todo) int {
	n := 0
	for _, t := range l {
		if t.Status == sessionproto.TodoCompleted {
			n++
		}
	}
	return n
}

// todoAt 是清单里第一项状态是 status 的下标，没有时为 -1。
func todoAt(l []sessionproto.Todo, status string) int {
	return slices.IndexFunc(l, func(t sessionproto.Todo) bool { return t.Status == status })
}
