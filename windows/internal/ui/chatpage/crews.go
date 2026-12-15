package chatpage

import (
	"cmp"
	"fmt"
	"strconv"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 工作流与协同队伍在聊天页上的样子：在跑的常驻右侧栏（每次工作流、每支队伍一张卡），窗口放不下右侧栏时换成输入框上方
// 可展开收起的固定条；聊天流里发起的地方留一行记录。

type paneCrews struct {
	agents   agentPanel
	runs     []chat.WorkflowRun
	active   []chat.WorkflowRun // runs 里还在跑的，新的在前
	crew     *chat.SwarmCrew
	revision uint64 // 聊天里的工作记录按这一版更新。
	key      crewsKey
	groups   map[string]chat.CrewGroup
	// openRuns、openCrew：输入框上方的固定条展开着。
	openRuns, openCrew bool
}

type crewsKey struct {
	conv                    *chat.Conversation
	tasks, agentTree, swarm uint64
	lang                    string
	process                 bool
	turnStartedAt           int64
	canQuery                bool
	control                 string
}

func (w *paneCrews) sync(conv *chat.Conversation, u chat.Update, lang string) {
	w.groups = u.CrewRecords
	key := crewsKey{conv, u.Revs.Tasks, u.Revs.AgentTree, u.Revs.Swarm, lang, u.State.Process, u.State.TurnStartedAt, u.State.CanQuerySubagents(), u.State.AgentControl}
	if w.key == key {
		return
	}
	w.revision++
	w.agents = buildAgentPanel(u.State)
	w.key, w.runs, w.crew = key, u.State.WorkflowRuns(lang), u.State.SwarmCrew(lang)
	w.active = nil
	for _, r := range w.runs {
		if r.Running() {
			w.active = append(w.active, r)
		}
	}
}

func (w *paneCrews) live() *chat.SwarmCrew {
	if w.crew == nil || !w.crew.Live {
		return nil
	}
	return w.crew
}

func (w *paneCrews) any() bool { return w.live() != nil || len(w.active) > 0 }

func (w *paneCrews) boardProblem(s chat.State) bool {
	return w.crew == nil && chat.HasSwarmBoard(s.Swarm)
}

func (a *Page) records(p *chatPane, it items.Item) (items.Item, []chatview.Record) {
	g := p.crews.groups[it.ID]
	var out []chatview.Record
	for _, id := range g.Workflows {
		for _, r := range p.crews.runs {
			if r.ID == id {
				out = append(out, chatview.Record{Icon: widget.IconFlow, Title: r.Title, End: r.Record, Open: viewstate.Action(func() { a.openWorkflow(p, id) })})
				break
			}
		}
	}
	if crew := p.crews.crew; g.Swarm && crew != nil {
		out = append(out, chatview.Record{Icon: widget.IconTeam, Title: crew.Title, End: crew.Record, Open: viewstate.Action(func() { a.openSwarm(p) })})
	}
	return g.Visible(it), out
}

func (a *Page) crewCards(p *chatPane) {
	c := ui.Current()
	card := func(key string, fn func()) {
		widget.CardSurface(widget.Of()).Paint(ui.Column().Key(key)).Style(style.Width(style.Fill), style.Overflow(style.Clip)).Children(fn)
	}
	for _, r := range p.crews.active {
		card("workflow/"+r.ID, func() {
			crewHeader(widget.IconFlow, r.Title, a.runClock(r), nil)
			a.workflowProgress(p, r)
		})
	}
	if crew := p.crews.live(); crew != nil {
		card("swarm", func() {
			crewHeader(widget.IconTeam, crew.Title, "", nil)
			crewMembers(crew.Members, widget.Of().Card, false)
			a.swarmJump(p)
		})
	}
	if p.crews.boardProblem(p.state) {
		card("swarm", func() {
			crewHeader(widget.IconTeam, cmp.Or(swarmStateTitle(p.state.Swarm), locales.TasksSwarmTitle()), "", nil)
			ui.Text(swarmEntrySummary(p.state.Swarm, c.Locale())).Style(style.FontSize(widget.SizeBodyS), style.TextColor(widget.Of().Secondary), style.Padding(0, stripContentX, 8, stripContentX))
			a.swarmJump(p)
		})
	}
}

func (a *Page) crewDock(p *chatPane) []func() {
	var out []func()
	if runs := p.crews.active; len(runs) > 0 {
		out = append(out, func() {
			ui.Column().Key("dock-workflow").Style(style.Width(style.Fill)).Children(func() {
				type state struct {
					open   bool
					second int64
				}
				chatBranch(func() state { return state{p.crews.openRuns, a.now().Unix()} }, func() { a.workflowDock(p, runs) })
			})
		})
	}
	if crew := p.crews.live(); crew != nil {
		out = append(out, func() {
			ui.Column().Key("dock-swarm").Style(style.Width(style.Fill)).Children(func() { chatBranch(func() bool { return p.crews.openCrew }, func() { a.swarmDock(p, crew) }) })
		})
	}
	return out
}

func (a *Page) workflowDock(p *chatPane, runs []chat.WorkflowRun) {
	k := widget.Of()
	open := &p.crews.openRuns
	r := runs[0]
	if *open {
		for i, r := range runs {
			ui.Column().Key(r.ID).Style(style.Width(style.Fill)).Children(func() {
				fold := open
				if i > 0 {
					ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(k.Divider))
					fold = nil // 收起是整段一起的，箭头只在第一行
				}
				crewHeader(widget.IconFlow, r.Title, a.runClock(r), fold)
				a.workflowProgress(p, r)
			})
		}
		return
	}
	label := r.Title
	if len(runs) > 1 {
		label = locales.WorkflowRunningMany(len(runs))
	}
	dockRow(label, widget.IconFlow, open, func() {
		if len(runs) > 1 || r.Current < 0 || r.Current >= len(r.Phases) {
			ui.Text(label).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			return
		}
		phase := r.Phases[r.Current]
		ui.Text(phase.Title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(45)), style.Shrink(1), style.MinWidth(0))
		ui.Box().Style(style.Grow(1), style.MinWidth(40)).Children(func() { widget.CountBar(phase.Ended, phase.Failed, phase.Total, phaseBarHeight) })
		ui.Text(phase.Progress).Style(style.FontSize(widget.SizeBodyS), style.FontFeatures("tnum"), style.TextColor(k.Secondary), style.SingleLine(true), style.NoShrink(true))
	})
}

func (a *Page) swarmDock(p *chatPane, crew *chat.SwarmCrew) {
	c := ui.Current()
	open := &p.crews.openCrew
	if *open {
		crewHeader(widget.IconTeam, crew.Title, "", open)
		// 名单最多占窗口的四成，再多在里面滚，上面总还看得见对话
		ui.ScrollView().Key("dock-crew-list").Style(style.Width(style.Fill), style.MaxHeight(func() style.Length { return style.Px(c.Size().Get().Height * 0.4) })).Children(func() { crewMembers(crew.Members, widget.Of().DockTray, true) })
		a.swarmJump(p)
		return
	}
	dockRow(crew.Title, widget.IconTeam, open, func() {
		k := widget.Of()
		const size, gap float32 = 24, 6
		// 输入栏一带左右各留 12、托盘再各缩 20、行内各留 14，去掉行首图标、行尾箭头和「+N」
		room := min(a.chatPageWidth(), chatWidth) - 2*(12+widget.DockTrayInset+stripContentX) - 16 - 16 - 2*10 - 30
		shown := min(len(crew.Members), max(int((room+gap)/(size+gap)), 1))
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(gap), style.Align(style.Center)).Children(func() {
			for _, m := range crew.Members[:shown] {
				crewAvatar(m, size, k.DockTray)
			}
			if rest := len(crew.Members) - shown; rest > 0 {
				ui.Text("+"+strconv.Itoa(rest)).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Secondary), style.SingleLine(true))
			}
		})
	})
}

func dockRow(label string, icon *ui.SVG, open *bool, fn func()) {
	k := widget.Of()
	b := foldButton(label, open).Style(style.MinHeight(widget.DockRowHeight+4), style.Gap(10))
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(16), style.Height(16), style.TextColor(k.Secondary), style.NoShrink(true))
		fn()
		ui.Icon(widget.IconChevronUp).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.NoShrink(true))
	})
}

func foldButton(label string, open *bool) ui.Element {
	k := widget.Of()
	b := ui.ButtonBase().Key("fold").Label(label).Style(style.Width(style.Fill), style.Padding(0, stripContentX), style.Align(style.Center), style.Cursor(style.CursorPointer)).Expanded(*open).FocusRingOffset(-2)
	paintRowState(k, b)
	b.OnClick(viewstate.Action(func() { *open = !*open }))
	return b
}

func crewHeader(icon *ui.SVG, title, end string, open *bool) {
	k := widget.Of()
	var row ui.Element
	if open != nil {
		row = foldButton(title, open)
	} else {
		row = ui.Row().Style(style.Width(style.Fill), style.Padding(0, stripContentX), style.Align(style.Center))
	}
	row.Style(style.MinHeight(38), style.Gap(8)).Children(func() {
		ui.Icon(icon).Style(style.Width(16), style.Height(16), style.TextColor(k.Secondary), style.NoShrink(true))
		ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.MaxLines(2), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		if end != "" {
			ui.Text(end).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Secondary), style.SingleLine(true), style.NoShrink(true))
		}
		if open != nil {
			ui.Icon(widget.IconChevronDown).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.NoShrink(true))
		}
	})
}

func (a *Page) runClock(r chat.WorkflowRun) string {
	ms := a.runElapsed(r)
	if ms <= 0 {
		return ""
	}
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (a *Page) runElapsed(r chat.WorkflowRun) int64 {
	switch {
	case r.StartedAt <= 0:
		return 0
	case r.EndedAt > 0:
		return max(r.EndedAt-r.StartedAt, 0)
	case !r.Running():
		return 0
	}
	return a.tickSince(r.StartedAt)
}

const (
	phaseRowHeight float32 = 24
	phaseBarHeight float32 = 4
)

func (a *Page) workflowProgress(p *chatPane, r chat.WorkflowRun) {
	if len(r.Phases) > 0 {
		phaseTable(r.Phases)
	}
	inspectorJumpRow("jump/"+r.ID, locales.WorkflowViewAgents(), func() { a.openWorkflow(p, r.ID) })
}

func phaseTable(phases []chat.WorkflowPhase) {
	k := widget.Of()
	column := func(key string, cell func(ph chat.WorkflowPhase)) ui.Element {
		return ui.Column().Key(key).Children(func() {
			for i, ph := range phases {
				ui.Row().Key(i).Style(style.Width(style.Fill), style.Height(phaseRowHeight), style.Align(style.Center)).Children(func() { cell(ph) })
			}
		})
	}
	ui.Row().Key("phases").Style(style.Width(style.Fill), style.Padding(0, stripContentX, 8, stripContentX), style.Gap(8)).Children(func() {
		column("mark", func(ph chat.WorkflowPhase) { widget.StatusMark(stepMark(ph.Mark), 16) }).Style(style.NoShrink(true))
		column("title", func(ph chat.WorkflowPhase) {
			ui.Text(ph.Title).Style(style.FontSize(widget.SizeBodyS), style.TextColor(phaseInk(k, ph, k.Text)), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
		}).Style(style.MaxWidth(style.Percent(45)), style.NoShrink(true))
		column("bar", func(ph chat.WorkflowPhase) {
			widget.CountBar(ph.Ended, ph.Failed, ph.Total, phaseBarHeight)
		}).Style(style.Grow(1), style.MinWidth(40))
		column("count", func(ph chat.WorkflowPhase) {
			ui.Spacer()
			ui.Text(ph.Progress).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(phaseInk(k, ph, k.Secondary)), style.SingleLine(true), style.NoShrink(true))
		}).Style(style.NoShrink(true))
	})
}

func phaseInk(k *widget.Colors, ph chat.WorkflowPhase, ink style.Color) style.Color {
	if ph.Mark == chat.WorkflowPending {
		return k.DisabledText
	}
	return ink
}

func stepMark(m chat.WorkflowMark) widget.StepMark {
	switch m {
	case chat.WorkflowRunning:
		return widget.MarkRunning
	case chat.WorkflowDone:
		return widget.MarkDone
	case chat.WorkflowFailed:
		return widget.MarkFailed
	case chat.WorkflowStopped:
		return widget.MarkStopped
	}
	return widget.MarkPending
}

func crewMembers(members []chat.SwarmCrewMember, behind style.Color, wide bool) {
	k := widget.Of()
	ui.Column().Style(style.Width(style.Fill), style.Padding(0, stripContentX, 10, stripContentX), style.Gap(10)).Children(func() {
		for _, m := range members {
			ui.Row().Key("crew/"+m.Name).Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
				crewAvatar(m, 30, behind)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					if wide {
						swarmNameLine(m, widget.SizeBodyS, k.Text)
					} else {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Text(m.Name).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
							crewAlert(m)
						})
						if m.Identity != "" {
							ui.Text(m.Identity).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
						}
					}
					crewActivity(m, widget.SizeBodyXS)
				})
			})
		}
	})
}

func crewActivity(m chat.SwarmCrewMember, size float32) {
	if m.Activity != "" {
		ui.Text(m.Activity).Style(style.FontSize(size), style.TextColor(widget.Of().PrimaryText), style.SingleLine(true), style.Ellipsis("…"))
	}
}

func crewAlert(m chat.SwarmCrewMember) {
	if m.Alert != "" {
		ui.Text(m.Alert).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.StatusTextColor(widget.Of(), boardAlertTone(m.AlertSeverity))), style.SingleLine(true), style.NoShrink(true))
	}
}

func (a *Page) swarmJump(p *chatPane) {
	inspectorJumpRow("jump/swarm", locales.SwarmOpenBoard(), func() { a.openSwarm(p) })
}

// crewAvatar 是成员的头像：图标按身份的类别；协调者黑底，审查的白底一圈边，巡检的最淡，其余浅灰。右下角的圆点蓝色是
// 正在工作，灰色是在等，出了错是红色或橙色；behind 是头像背后的底色，圆点外面留一圈。
func crewAvatar(m chat.SwarmCrewMember, size float32, behind style.Color) {
	k := widget.Of()
	icon, fill, ink, edge := widget.IconCircleUser, k.Press, k.Text, style.Color{}
	switch m.Kind {
	case sessionproto.SwarmKindCoordinator:
		icon, fill, ink = widget.IconNetwork, k.Primary, k.OnPrimary
	case sessionproto.SwarmKindMonitor:
		icon, fill, ink = widget.IconPulse, k.Chip, k.Tertiary
	case sessionproto.SwarmKindReview:
		icon, fill, edge = widget.IconReview, k.Card, widget.DoneInk(k)
	case sessionproto.SwarmKindBuild:
		icon = widget.IconBuild
	case sessionproto.SwarmKindResearch:
		icon = widget.IconResearch
	case sessionproto.SwarmKindOps:
		icon = widget.IconOps
	}
	tone := widget.StatusNeutral
	switch {
	case m.AlertSeverity != "":
		tone = boardAlertTone(m.AlertSeverity)
	case m.Working:
		tone = widget.StatusRunning
	}
	disc := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(fill), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))
	if edge.A > 0 {
		disc.Style(style.BorderWidth(1.5), style.BorderColor(edge))
	}
	disc.Children(func() {
		glyph := size * 0.54
		ui.Icon(icon).Style(style.Width(glyph), style.Height(glyph), style.TextColor(ink))
		dot := max(size*0.3, 8)
		off := -dot * 0.15
		if edge.A > 0 {
			off -= 1.5 // 绝对定位从边框里面算起
		}
		ui.Box().Style(style.Position(style.Absolute), style.Right(off), style.Bottom(off), style.Width(dot), style.Height(dot), style.Radius(widget.RadiusPill), style.Background(crewDotColor(k, tone)), style.BorderWidth(1.5), style.BorderColor(behind))
	})
}

func crewDotColor(k *widget.Colors, tone widget.StatusTone) style.Color {
	if tone == widget.StatusNeutral {
		return k.Track.Mix(k.Tertiary, 0.4)
	}
	return widget.StatusColor(k, tone)
}
