package chatpage

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type agentPanelState struct {
	showActive         bool
	extraDone          int
	dockOpen           bool
	scroll, planScroll *ui.ScrollState
	control            agentControlState
}

type agentPanelRow struct {
	id, name, preview, status, displayStatus string
	tone                                     widget.StatusTone
	started, ended                           int64
	active, waiting                          bool
	root                                     bool
	taskID                                   string
	role, model, effort                      string
	task                                     *tasks.Task // 没有发起调用 ID 时只能开任务详情。
}

type agentPanel struct {
	active, done []agentPanelRow
	waiting      int
	other        []tasks.Task
}

func (m *agentPanel) add(r agentPanelRow) {
	if r.active {
		if r.waiting {
			m.waiting++
		}
		r.preview = tasks.SingleLine(r.preview)
		if r.preview == r.name {
			r.preview = ""
		}
		m.active = append(m.active, r)
	} else {
		m.done = append(m.done, r)
	}
}

// 只在目标与标题不同的时候展示委派原文；原始指令在详情里仍能完整查看。
func agentObjective(t tasks.Task, name string) string {
	text := tasks.SingleLine(t.Command)
	if name == text {
		return ""
	}
	n := 0
	for i := range text {
		if n == 60 {
			return text[:i] + "…"
		}
		n++
	}
	return text
}

// 根节点与中枢去重后剩下的后台子代理合成一份列表。普通命令仍走后台任务页。
func buildAgentPanel(s chat.State) agentPanel {
	var m agentPanel
	lang := i18n.Locale()
	roots := chat.NonSwarmAgentTreeRoots(s.AgentTree, s.Swarm)
	for _, root := range roots {
		t, _ := s.AgentTask(root.ID)
		node := chat.AgentTreeRootNode(root, s.SessionAlive())
		active := node.State.Ongoing()
		status, tone := agentNodeStatusAndTone(node, lang)
		ended := int64(0)
		if !active {
			ended = root.EndedAt
			if ended == 0 && t.EndedAt != nil {
				ended = *t.EndedAt
			}
		}
		r := agentPanelRow{
			id: root.ID, root: true, role: root.TypeName, model: root.Model, effort: root.Effort, taskID: t.ID,
			name:          tasks.SingleLine(cmp.Or(root.Role, root.Label, t.Description, root.TypeName, locales.SubagentTitle())),
			status:        status,
			displayStatus: node.GroupStatusText(active, lang),
			tone:          tone,
			active:        active,
			waiting:       node.State == chat.AgentStateWaiting,
			started:       cmp.Or(root.StartedAt, t.StartedAt),
			ended:         ended,
		}
		if r.active {
			r.preview = cmp.Or(agentObjective(t, r.name), root.ActivityIn(lang), t.Progress)
			if len(roots) == 1 && r.preview == "" {
				r.preview = s.AgentTree.ActiveActionIn(lang)
			}
		}
		m.add(r)
	}
	for _, t := range s.ExtraTasks() {
		if t.Kind != tasks.KindAgent {
			m.other = append(m.other, t)
			continue
		}
		label, stateTone := taskState(t.State, t.Stopping)
		active := t.Running()
		ended := int64(0)
		if !active && t.EndedAt != nil {
			ended = *t.EndedAt
		}
		r := agentPanelRow{
			id: cmp.Or(t.ToolUseID, t.ID), taskID: t.ID, name: taskTitle(t), role: t.AgentType,
			status:        label,
			displayStatus: taskGroupStatus(t, stateTone, label),
			tone:          stateTone,
			started:       t.StartedAt,
			ended:         ended,
			active:        active,
		}
		if r.active && !t.Stopping {
			r.preview = cmp.Or(agentObjective(t, r.name), t.Progress)
		}
		if t.ToolUseID == "" {
			r.task = &t
		}
		m.add(r)
	}
	recent := func(a, b agentPanelRow) int {
		return cmp.Compare(cmp.Or(b.ended, b.started), cmp.Or(a.ended, a.started))
	}
	slices.SortStableFunc(m.active, recent)
	slices.SortStableFunc(m.done, recent)
	return m
}

func (m agentPanel) any() bool { return len(m.active)+len(m.done) > 0 }

func (a *Page) openPanelRow(p *chatPane, r agentPanelRow, side bool) {
	if r.task != nil {
		a.openTask(p, *r.task)
		return
	}
	if r.id == "" {
		a.openAgentTree(p)
		return
	}
	if side {
		a.workspaceAgent(p, r.id, false)
		return
	}
	a.openSubagent(p, r.id)
}

const (
	agentRowAvatar = 24
	agentRowGap    = 12
)

func agentGroupHeading(active bool, count, waiting int) {
	k := widget.Of()
	title := locales.TasksStateEnded()
	if active {
		title = locales.TodoInProgress()
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(0, 8, 8, 8), style.Gap(12)).Children(func() {
		widget.RowLabel(title+" · "+strconv.Itoa(count), widget.SizeBodyM, k.Secondary)
		if waiting > 0 {
			widget.NumericMeta(locales.SubagentsWaitingCount(waiting), k.Secondary)
		}
	})
}

// 同一组时间共用一个计时器。只使时间文字失效，避免每秒重建侧栏、主对话和输入框。
func (a *Page) agentClock(interval time.Duration) func() time.Time {
	return a.agentClockAfter(interval, interval)
}

func (a *Page) agentClockAfter(first, interval time.Duration) func() time.Time {
	c := ui.Current()
	clock := ui.NewSignal(a.now())
	var tick, cancel func()
	tick = func() {
		clock.Set(a.now())
		cancel = c.After(interval, tick)
	}
	cancel = c.After(first, tick)
	ui.OnCleanup(func() { cancel() })
	return clock.Get
}

func (a *Page) agentPanelList(p *chatPane, m agentPanel, side bool) {
	k := widget.Of()
	state := &p.agents
	if !side {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Padding(4, 8, 18, 8)).Children(func() {
			ui.Icon(widget.IconTeam).Style(style.Width(16), style.Height(16), style.TextColor(k.Text))
			ui.Text(locales.SubagentTitle()).Style(style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.Grow(1))
			if tree := p.state.AgentTree; tree != nil && tree.AlertCount > 0 {
				widget.Badge(locales.SwarmAlertCount(tree.AlertCount), widget.StatusWarning)
			}
		})
	}
	agentGroupHeading(true, len(m.active), m.waiting)
	if len(m.active) == 0 {
		agentEmptyActiveNote()
	}
	const activeLimit, doneLimit = 4, 10
	limit := activeLimit
	if state.showActive {
		limit = len(m.active)
	}
	a.agentPanelRows(p, m.active, limit, side)
	if len(m.active) > activeLimit {
		agentPanelMore(state.showActive, func() { state.showActive = !state.showActive })
	}
	if len(m.done) > 0 {
		ui.Box().Style(style.Height(24))
		agentGroupHeading(false, len(m.done), 0)
		a.agentPanelRows(p, m.done, doneLimit+state.extraDone, side)
		if len(m.done) > doneLimit {
			all := doneLimit+state.extraDone >= len(m.done)
			agentPanelMore(all, func() {
				if all {
					state.extraDone = 0
				} else {
					state.extraDone += 50
				}
			})
		}
	}
	if !side {
		return
	}
	if hasAgentTreeEntry(p.state) {
		ui.Box().Style(style.Height(12))
		inspectorJumpRow("inspector-agent-tree", locales.InspectorViewAgentTree(), func() { a.openAgentTree(p) })
	}
}

func agentPanelMore(all bool, onClick func()) {
	label := locales.SubagentsShowMore()
	if all {
		label = locales.SubagentCollapse()
	}
	widget.MutedTextButton(label).Style(style.Margin(8, 0, 0, agentRowAvatar+agentRowGap), style.AlignSelf(style.Start)).OnClick(viewstate.Action(onClick))
}

func agentEmptyActiveNote() {
	ui.Text(locales.SubagentsNoActive()).Style(style.Padding(4, 8), style.FontSize(widget.SizeBodyM), style.TextColor(widget.Of().Secondary))
}

// taskGroupStatus 是后台任务在「进行中 / 已结束」分组里的行尾状态，规则同 chat.AgentTreeBoardNode.GroupStatusText：
// 组名已经说了的「运行中」「已完成」留空，只写异常、中断和正在停止。
func taskGroupStatus(t tasks.Task, tone widget.StatusTone, label string) string {
	if tone == widget.StatusError || t.State == tasks.StateStopped || t.Running() && t.Stopping {
		return label
	}
	return ""
}

type agentGroupedTrailingSpec struct {
	status    string
	tone      widget.StatusTone
	liveTimer bool
	started   int64
	ended     int64
}

func (s agentGroupedTrailingSpec) dynamic() bool {
	return (s.liveTimer && s.started > 0) || s.ended > 0
}

func (r agentPanelRow) trailingSpec() agentGroupedTrailingSpec {
	return agentGroupedTrailingSpec{
		status:    r.displayStatus,
		tone:      r.tone,
		liveTimer: r.active,
		started:   r.started,
		ended:     r.ended,
	}
}

// agentGroupClock 给有动态时间的分组一个时钟：进行中按秒走，已结束按分钟走；没有动态时间时返回 nil。
func (a *Page) agentGroupClock(live bool, specs []agentGroupedTrailingSpec) func() time.Time {
	if !slices.ContainsFunc(specs, agentGroupedTrailingSpec.dynamic) {
		return nil
	}
	if live {
		return a.agentClock(time.Second)
	}
	return a.agentClock(time.Minute)
}

func agentGroupedEnd(spec agentGroupedTrailingSpec, now time.Time, lang string) string {
	var t string
	if spec.liveTimer && spec.started > 0 {
		t = tasks.FormatElapsedIn(lang, max(now.UnixMilli()-spec.started, 0))
	} else if spec.ended > 0 {
		t = accounts.AgeText(time.UnixMilli(spec.ended), now)
	}
	if spec.status == "" {
		return t
	}
	if t == "" {
		return spec.status
	}
	return spec.status + " · " + t
}

func agentGroupRow(key, label, desc, avatarID string, indent float32, onClick func(), configure func(ui.Element), body func()) {
	b := ui.ButtonBase().Key(key).Label(label).Description(desc).
		Style(style.Width(style.Fill), style.MinHeight(agentRowAvatar+2*8), style.Gap(agentRowGap), style.Padding(8, 8, 8, 8+indent), style.Align(style.Start)).
		Disabled(onClick == nil)
	if onClick != nil {
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b)
		b.OnClick(viewstate.Action(onClick))
	}
	if configure != nil {
		configure(b)
	}
	b.Children(func() {
		if indent > 0 {
			agentTreeIndentConnector(8, indent)
		}
		agentAvatar(avatarID, agentRowAvatar)
		body()
	})
}

func agentGroupedTrailing(spec agentGroupedTrailingSpec, now func() time.Time) {
	dynamic := spec.dynamic()
	if !dynamic && spec.status == "" {
		return
	}
	k := widget.Of()
	ink := k.Secondary
	if spec.tone == widget.StatusError || spec.tone == widget.StatusWarning {
		ink = widget.StatusTextColor(k, spec.tone)
	}
	if dynamic {
		lang := ui.Current().Locale()
		widget.NumericMeta(func() string { return agentGroupedEnd(spec, now(), lang) }, ink)
		return
	}
	widget.NumericMeta(spec.status, ink)
}

func (a *Page) agentPanelRows(p *chatPane, rows []agentPanelRow, limit int, side bool) {
	k := widget.Of()
	rows = rows[:min(len(rows), limit)]
	if len(rows) == 0 {
		return
	}
	specs := make([]agentGroupedTrailingSpec, len(rows))
	for i, r := range rows {
		specs[i] = r.trailingSpec()
	}
	now := a.agentGroupClock(rows[0].active, specs)
	tipCtx := a.agentTooltipContext(p)
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		for i, r := range rows {
			agentGroupRow("agent/"+r.id, r.name, r.status, r.id, 0, func() { a.openPanelRow(p, r, side) }, func(b ui.Element) {
				if side && r.id != "" && r.task == nil {
					b.ContextMenu(func(menu *ui.Menu) {
						menu.Item(locales.WsAgentOpenTab()).OnClick(viewstate.Action(func() { a.workspaceAgent(p, r.id, true) }))
					})
				}
				if tip := a.agentTooltipWith(p, r, tipCtx); tip != "" {
					b.Tooltip(tip)
				}
			}, func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.MinHeight(agentRowAvatar), style.Align(style.Center), style.Gap(8)).Children(func() {
						widget.RowLabel(r.name, widget.SizeBodyM, k.Text)
						agentGroupedTrailing(specs[i], now)
					})
					if r.preview != "" {
						ui.Text(r.preview).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary), style.LineHeight(1.43))
					}
				})
			})
		}
	})
}

// 快捷行随本轮派出记录收放。较早轮次仍在工作的代理计入总数，完整名单里随时可查。
func (m agentPanel) shortcuts(s chat.State) (rows []agentPanelRow, count int) {
	start := s.TurnStartedAt
	for _, r := range m.active {
		if start == 0 || r.started == 0 || r.started >= start || r.started == start-start%1000 {
			rows = append(rows, r)
		}
	}
	if s.Busy && start > 0 {
		for _, r := range m.done {
			if r.started >= start || r.started > 0 && r.started == start-start%1000 {
				rows = append(rows, r)
			}
		}
	}
	return rows, max(len(rows), len(m.active))
}

func (a *Page) agentTooltip(p *chatPane, r agentPanelRow) string {
	return a.agentTooltipWith(p, r, a.agentTooltipContext(p))
}

func (a *Page) agentTooltipWith(p *chatPane, r agentPanelRow, ctx agentTooltipCtx) string {
	tooltip := r.role
	if tooltip == r.name {
		tooltip = ""
	}
	controls := p.agentControls(r.id)
	model, effort := cmp.Or(r.model, controls.Model), cmp.Or(r.effort, controls.Effort)
	if strings.TrimSpace(model) == "" && strings.TrimSpace(effort) == "" {
		return tooltip
	}
	harness := cmp.Or(ctx.harnesses[r.id], ctx.harness)
	if text := chat.SubagentModelText(harness, model, effort, ctx.lang, ctx.listsFor(harness)...); text != "" {
		tooltip = strings.TrimSpace(tooltip + "\n" + text)
	}
	return tooltip
}

func (a *Page) agentShortcut(p *chatPane, r agentPanelRow, prefix string, tipCtx agentTooltipCtx) {
	k := widget.Of()
	b := ui.ButtonBase().Key(prefix+"/agent/"+r.id).Label(r.name).Description(r.status).Style(style.Width(style.Fill), style.MinHeight(28), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), style.Padding(3, 6))
	widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
	title := a.agentTooltipWith(p, r, tipCtx)
	if title != "" {
		b.Tooltip(title)
	}
	b.OnClick(viewstate.Action(func() { a.openPanelRow(p, r, false) }))
	b.Children(func() {
		agentAvatar(r.id, 16)
		ui.Text(r.name).Style(style.Shrink(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(k.Text), style.FontSize(widget.SizeBodyS))
		ui.Text(r.status).Style(style.NoShrink(true), style.SingleLine(true), style.TextColor(k.Secondary), style.FontSize(widget.SizeBodyS))
	})
}

func (a *Page) agentDock(p *chatPane, rows []agentPanelRow, count int) {
	c := ui.Current()
	k := widget.Of()
	state := &p.agents
	title := locales.SubagentsBackground(count)
	icon := widget.IconChevronUp
	if state.dockOpen {
		icon = widget.IconChevronDown
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(0, 8, 0, 0)).Children(func() {
		b := foldButton(title, &state.dockOpen).Style(style.Width(style.Auto), style.Grow(1), style.MinWidth(0), style.MinHeight(widget.DockRowHeight), style.Gap(8))
		b.Children(func() {
			ui.Icon(widget.IconTeam).Style(style.Width(16), style.Height(16), style.TextColor(k.Secondary), style.NoShrink(true))
			ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			if state.dockOpen && p.state.CanQuerySubagents() {
				ui.Text(locales.WsAgentMention()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			}
			ui.Spacer()
			ui.Icon(icon).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary), style.NoShrink(true))
		})
		if len(p.state.StoppableSubagents()) > 0 {
			widget.FlatButton(widget.IconStop, locales.WsAgentStopAll(), widget.FlatSM).Disabled(viewstate.Bind(func() bool { return state.control.stopping })).OnClick(viewstate.Action(func() { p.confirmAgentStop("") }))
		}
	})
	if !state.dockOpen {
		return
	}
	widget.ScrollBody().Key("dock-agent-list").Style(style.MaxHeight(func() style.Length { return style.Px(c.Size().Get().Height * 0.3) })).Children(func() {
		tipCtx := a.agentTooltipContext(p)
		ui.Column().Style(style.Width(style.Fill), style.Padding(0, stripContentX, 6, stripContentX)).Children(func() {
			for _, r := range rows {
				a.agentShortcut(p, r, "dock", tipCtx)
			}
			widget.TextButton(locales.WsAgentList()).Style(style.AlignSelf(style.Start)).OnClick(viewstate.Action(func() { a.openWorkspace(p, wsAgents) }))
		})
	})
}
