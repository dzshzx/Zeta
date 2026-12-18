package chatpage

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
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
	id, name, preview, status                    string
	tone                                         widget.StatusTone
	started, ended                               int64
	active, waiting, stopping, failed, completed bool
	interrupted                                  bool
	root                                         bool
	taskID                                       string
	role, model                                  string
	task                                         *tasks.Task // 没有发起调用 ID 时只能开任务详情。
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
	roots := chat.NonSwarmAgentTreeRoots(s.AgentTree, s.Swarm)
	for _, root := range roots {
		t, _ := s.AgentTask(root.ID)
		active := chat.AgentTreeRootOngoing(root, s.Process)
		failed := root.Status == sessionproto.AgentNodeFailed
		completed := root.Status == sessionproto.AgentNodeCompleted
		interrupted := root.Killed || root.Status == sessionproto.AgentNodeStopped || root.Status == sessionproto.AgentNodeKilled
		status := chat.AgentTreeStatusText(root.Status, i18n.Locale())
		tone := widget.StatusNeutral
		switch {
		case failed:
			tone = widget.StatusError
		case interrupted:
			tone = widget.StatusDisabled
			if root.Killed && root.Status != sessionproto.AgentNodeKilled {
				status = chat.AgentTreeStatusText(sessionproto.AgentNodeKilled, i18n.Locale())
			}
		case active:
			if root.Status != sessionproto.AgentNodeWaiting {
				tone = widget.StatusRunning
			}
		case !sessionproto.IsAgentNodeTerminal(root.Status):
			status = ""
		}
		r := agentPanelRow{
			id: root.ID, root: true, role: root.TypeName, model: root.Model, taskID: t.ID,
			name:        tasks.SingleLine(cmp.Or(root.Role, root.Label, t.Description, root.TypeName, locales.SubagentTitle())),
			status:      status,
			tone:        tone,
			active:      active,
			failed:      failed,
			completed:   completed,
			interrupted: interrupted,
			started:     cmp.Or(root.StartedAt, t.StartedAt),
			ended:       root.EndedAt,
		}
		if r.active {
			r.waiting = root.Status == sessionproto.AgentNodeWaiting
			r.preview = cmp.Or(agentObjective(t, r.name), root.Activity, t.Progress)
			if len(roots) == 1 && r.preview == "" {
				r.preview = s.AgentTree.ActiveAction
			}
		}
		if !r.active && r.ended == 0 && t.EndedAt != nil {
			r.ended = *t.EndedAt
		}
		m.add(r)
	}
	for _, t := range s.ExtraTasks() {
		if t.Kind != tasks.KindAgent {
			m.other = append(m.other, t)
			continue
		}
		label, stateTone := taskState(t.State, t.Stopping)
		r := agentPanelRow{
			id: cmp.Or(t.ToolUseID, t.ID), taskID: t.ID, name: taskTitle(t), role: t.AgentType, status: label, tone: stateTone, started: t.StartedAt,
			active: t.Running(), stopping: t.Stopping, failed: t.State == tasks.StateFailed, completed: t.State == tasks.StateCompleted,
			interrupted: t.State == tasks.StateStopped,
		}
		if r.active && !t.Stopping {
			r.preview = cmp.Or(agentObjective(t, r.name), t.Progress)
		}
		if !r.active && t.EndedAt != nil {
			r.ended = *t.EndedAt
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
		ui.Text(locales.SubagentsNoActive()).Style(style.Padding(4, 8), style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary))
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
	widget.TextButton(label).Style(style.Margin(8, 0, 0, agentRowAvatar+agentRowGap), style.AlignSelf(style.Start)).OnClick(viewstate.Action(onClick))
}

type agentTrailingSpec struct {
	grouped     bool
	activeGroup bool
	liveTimer   bool
	waiting     bool
	stopping    bool
	completed   bool
	failed      bool
	interrupted bool
	status      string
	tone        widget.StatusTone
	started     int64
	ended       int64
}

func (r agentPanelRow) trailingSpec() agentTrailingSpec {
	return agentTrailingSpec{
		grouped:     true,
		activeGroup: r.active,
		liveTimer:   r.active,
		waiting:     r.waiting,
		stopping:    r.stopping,
		completed:   r.completed,
		failed:      r.failed,
		interrupted: r.interrupted,
		status:      r.status,
		tone:        r.tone,
		started:     r.started,
		ended:       r.ended,
	}
}

func agentTrailingStatus(spec agentTrailingSpec) string {
	if !spec.grouped {
		return spec.status
	}
	if spec.activeGroup {
		// 进行中组去掉泛化「运行中」，仅保留等待中、停止中、告警/异常以及活跃子树下的完成/中断子节点状态。
		if spec.tone == widget.StatusError || spec.tone == widget.StatusWarning ||
			spec.waiting || spec.stopping || spec.completed || spec.interrupted {
			return spec.status
		}
		return ""
	}
	// 已结束组去掉泛化「已完成 / 已结束」，仅保留异常与中断态。
	if spec.tone == widget.StatusError || spec.tone == widget.StatusWarning ||
		spec.failed || spec.interrupted {
		return spec.status
	}
	return ""
}

func agentTrailingColor(k *widget.Colors, spec agentTrailingSpec) style.Color {
	if !spec.grouped {
		tone := spec.tone
		if tone == widget.StatusSuccess {
			tone = widget.StatusNeutral
		}
		return widget.StatusTextColor(k, tone)
	}
	if spec.tone == widget.StatusError || spec.tone == widget.StatusWarning {
		return widget.StatusTextColor(k, spec.tone)
	}
	return k.Secondary
}

func agentGroupedEnd(spec agentTrailingSpec, now time.Time, lang string) string {
	var parts []string
	if status := agentTrailingStatus(spec); status != "" {
		parts = append(parts, status)
	}
	if spec.liveTimer && spec.started > 0 {
		parts = append(parts, tasks.FormatElapsedIn(lang, max(now.UnixMilli()-spec.started, 0)))
	} else if spec.grouped && !spec.activeGroup && spec.ended > 0 {
		parts = append(parts, accounts.AgeText(time.UnixMilli(spec.ended), now))
	}
	return strings.Join(parts, " · ")
}

func agentTrailingDynamic(spec agentTrailingSpec) bool {
	if spec.liveTimer && spec.started > 0 {
		return true
	}
	return spec.grouped && !spec.activeGroup && spec.ended > 0
}

func agentGroupRow(key, label, desc, avatarID string, indent float32, clickable bool, onClick func(), configure func(ui.Element), body func()) {
	b := ui.ButtonBase().Key(key).Label(label).Description(desc).
		Style(style.Width(style.Fill), style.MinHeight(agentRowAvatar+2*8), style.Gap(agentRowGap), style.Padding(8, 8, 8, 8+indent), style.Align(style.Start)).
		Disabled(!clickable)
	if clickable && onClick != nil {
		widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b)
		b.Style(widget.PointerCursor()).OnClick(viewstate.Action(onClick))
	}
	if configure != nil {
		configure(b)
	}
	b.Children(func() {
		agentAvatar(avatarID, agentRowAvatar)
		body()
	})
}

func (a *Page) agentRowTrailing(spec agentTrailingSpec, now func() time.Time, clickable bool) {
	k := widget.Of()
	lang := ui.Current().Locale()
	ink := agentTrailingColor(k, spec)
	status := agentTrailingStatus(spec)
	dynamic := agentTrailingDynamic(spec)
	if !spec.grouped {
		if status == "" && !dynamic && !clickable {
			return
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if status != "" {
				widget.NumericMeta(status, ink)
			}
			if dynamic {
				if now == nil {
					now = a.agentClock(time.Second)
				}
				widget.NumericMeta(func() string {
					return tasks.FormatElapsedIn(lang, max(now().UnixMilli()-spec.started, 0))
				}, k.Secondary)
			}
			if clickable {
				ui.Icon(widget.IconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.NoShrink(true))
			}
		})
		return
	}
	if !dynamic && status == "" {
		return
	}
	if dynamic {
		if now == nil {
			interval := time.Minute
			if spec.liveTimer {
				interval = time.Second
			}
			now = a.agentClock(interval)
		}
		widget.NumericMeta(func() string { return agentGroupedEnd(spec, now(), lang) }, ink)
		return
	}
	widget.NumericMeta(status, ink)
}

func (a *Page) agentPanelRows(p *chatPane, rows []agentPanelRow, limit int, side bool) {
	k := widget.Of()
	rows = rows[:min(len(rows), limit)]
	if len(rows) == 0 {
		return
	}
	interval := time.Minute
	if rows[0].active {
		interval = time.Second
	}
	now := a.agentClock(interval)
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		for _, r := range rows {
			spec := r.trailingSpec()
			agentGroupRow("agent/"+r.id, r.name, r.status, r.id, 0, true, func() { a.openPanelRow(p, r, side) }, func(b ui.Element) {
				if side && r.id != "" && r.task == nil {
					b.ContextMenu(func(menu *ui.Menu) {
						menu.Item(locales.WsAgentOpenTab()).OnClick(viewstate.Action(func() { a.workspaceAgent(p, r.id, true) }))
					})
				}
				if tip := a.agentTooltip(p, r); tip != "" {
					b.Tooltip(tip)
				}
			}, func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.MinHeight(agentRowAvatar), style.Align(style.Center), style.Gap(8)).Children(func() {
						widget.RowLabel(r.name, widget.SizeBodyM, k.Text)
						a.agentRowTrailing(spec, now, false)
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
	tooltip := r.role
	if tooltip == r.name {
		tooltip = ""
	}
	if model := cmp.Or(r.model, p.agentControls(r.id).Model); model != "" {
		tooltip = strings.TrimSpace(tooltip + "\n" + a.modelDisplayName(p, model))
	}
	return tooltip
}

func (a *Page) agentShortcut(p *chatPane, r agentPanelRow, prefix string) {
	k := widget.Of()
	b := ui.ButtonBase().Key(prefix+"/agent/"+r.id).Label(r.name).Description(r.status).Style(style.Width(style.Fill), style.MinHeight(28), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), style.Padding(3, 6))
	widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
	title := a.agentTooltip(p, r)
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
		ui.Column().Style(style.Width(style.Fill), style.Padding(0, stripContentX, 6, stripContentX)).Children(func() {
			for _, r := range rows {
				a.agentShortcut(p, r, "dock")
			}
			widget.TextButton(locales.WsAgentList()).Style(style.AlignSelf(style.Start)).OnClick(viewstate.Action(func() { a.openWorkspace(p, wsAgents) }))
		})
	})
}
