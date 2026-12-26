package chatpage

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"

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
	groupRev map[string]uint64
	groupSig map[string]string
	key      crewsKey
	groups   map[string]chat.CrewGroup
	// openRuns、openCrew：输入框上方的固定条展开着。
	openRuns, openCrew bool
}

type crewsKey struct {
	conv                    *chat.Conversation
	tasks, agentTree, swarm uint64
	lang, harness           string
	process                 bool
	turnStartedAt           int64
	canQuery                bool
	control                 string
}

func (w *paneCrews) sync(conv *chat.Conversation, u chat.Update, lang string) {
	w.groups = u.CrewRecords
	key := crewsKey{conv, u.Revs.Tasks, u.Revs.AgentTree, u.Revs.Swarm, lang, u.State.Harness, u.State.Process, u.State.TurnStartedAt, u.State.CanQuerySubagents(), u.State.AgentControl}
	if w.key != key {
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
	w.syncGroupRevs()
}

// syncGroupRevs 按工作组条目 ID 精细维护版本号，避免任意协同/工作流变化导致无关工作组整组重建。
func (w *paneCrews) syncGroupRevs() {
	if len(w.groups) == 0 && len(w.groupRev) == 0 {
		return
	}
	nextSig := make(map[string]string, len(w.groups))
	for id, g := range w.groups {
		sig := w.groupSignature(g)
		nextSig[id] = sig
		if w.groupSig[id] != sig || w.groupRev[id] == 0 {
			if w.groupRev == nil {
				w.groupRev = map[string]uint64{}
			}
			w.revision++
			w.groupRev[id] = w.revision
		}
	}
	for id := range w.groupRev {
		if _, ok := nextSig[id]; !ok {
			delete(w.groupRev, id)
		}
	}
	w.groupSig = nextSig
}

func (w *paneCrews) groupSignature(g chat.CrewGroup) string {
	var b []byte
	for _, id := range g.Workflows {
		b = append(b, 'w', ':')
		b = append(b, id...)
		for _, r := range w.runs {
			if r.ID == id {
				b = append(b, '=')
				b = append(b, r.Title...)
				b = append(b, '|')
				b = append(b, r.Record...)
				break
			}
		}
		b = append(b, ';')
	}
	if g.Swarm && w.crew != nil {
		b = append(b, 's', ':')
		b = append(b, w.crew.Title...)
		b = append(b, '|')
		b = append(b, w.crew.Record...)
		b = append(b, ';')
	}
	if len(g.Hidden) > 0 {
		sorted := slices.Clone(g.Hidden)
		slices.Sort(sorted)
		b = append(b, 'h', ':')
		for _, h := range sorted {
			b = append(b, h...)
			b = append(b, ',')
		}
	}
	return string(b)
}

func (w *paneCrews) recordVersion(itemID string) uint64 {
	if w.groupRev == nil {
		return 0
	}
	return w.groupRev[itemID]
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
	for _, r := range p.crews.active {
		dividerSection("workflow/"+r.ID, func() {
			crewHeaderClock(widget.IconFlow, r.Title, a.runClockFn(r), nil)
			a.workflowProgress(p, r)
		})
	}
	if crew := p.crews.live(); crew != nil {
		dividerSection("swarm", func() {
			crewHeader(widget.IconTeam, crew.Title, "", nil)
			crewMembers(crew.Members, widget.Of().Card, false, func(id string) { a.openSubagent(p, id) })
			a.swarmJump(p)
		})
	}
	if p.crews.boardProblem(p.state) {
		dividerSection("swarm", func() {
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
				chatBranch(func() bool { return p.crews.openRuns }, func() { a.workflowDock(p, runs) })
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
					ui.Divider()
					fold = nil // 收起是整段一起的，箭头只在第一行
				}
				crewHeaderClock(widget.IconFlow, r.Title, a.runClockFn(r), fold)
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
			widget.CompactTitle(label, widget.WeightItemTitle)
			return
		}
		phase := r.Phases[r.Current]
		ui.Text(phase.Title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(45)), style.Shrink(1), style.MinWidth(0))
		ui.Box().Style(style.Grow(1), style.MinWidth(40)).Children(func() { widget.CountBar(phase.Ended, phase.Failed, phase.Total, phaseBarHeight) })
		widget.NumericValue(phase.Progress, k.Secondary)
	})
}

func (a *Page) swarmDock(p *chatPane, crew *chat.SwarmCrew) {
	c := ui.Current()
	open := &p.crews.openCrew
	if *open {
		crewHeader(widget.IconTeam, crew.Title, "", open)
		// 名单最多占窗口的四成，再多在里面滚，上面总还看得见对话
		widget.ScrollBody().Key("dock-crew-list").Style(style.MaxHeight(func() style.Length { return style.Px(c.Size().Get().Height * 0.4) })).Children(func() {
			crewMembers(crew.Members, widget.Of().DockTray, true, func(id string) { a.openSubagent(p, id) })
		})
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
				widget.NumericMeta("+"+strconv.Itoa(rest), k.Secondary)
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
	b := ui.ButtonBase().Key("fold").Label(label).Style(style.Width(style.Fill), style.Padding(0, stripContentX), style.Align(style.Center)).Expanded(*open).FocusRingOffset(-2)
	paintRowState(k, b)
	b.OnClick(viewstate.Action(func() { *open = !*open }))
	return b
}

func crewHeader(icon *ui.SVG, title, end string, open *bool) {
	var endFn func() string
	if end != "" {
		endFn = func() string { return end }
	}
	crewHeaderClock(icon, title, endFn, open)
}

func crewHeaderClock(icon *ui.SVG, title string, end func() string, open *bool) {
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
		if end != nil {
			widget.NumericMeta(end, k.Secondary)
		}
		if open != nil {
			ui.Icon(widget.IconChevronDown).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.NoShrink(true))
		}
	})
}

func formatRunClockMs(ms int64) string {
	if ms <= 0 {
		return ""
	}
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// runClockFn 对运行中的工作流以局部 ui.Signal 计时，不触发全窗 viewstate.Refresh。
func (a *Page) runClockFn(r chat.WorkflowRun) func() string {
	switch {
	case r.StartedAt <= 0:
		return nil
	case r.EndedAt > 0:
		text := formatRunClockMs(max(r.EndedAt-r.StartedAt, 0))
		if text == "" {
			return nil
		}
		return func() string { return text }
	case !r.Running():
		return nil
	}
	ms := max(a.now().UnixMilli()-r.StartedAt, 0)
	first := time.Second - time.Duration(ms%1000)*time.Millisecond
	clock := a.agentClockAfter(first, time.Second)
	return func() string {
		return formatRunClockMs(max(clock().UnixMilli()-r.StartedAt, 0))
	}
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
			widget.NumericMeta(ph.Progress, phaseInk(k, ph, k.Secondary))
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

func crewMembers(members []chat.SwarmCrewMember, behind style.Color, wide bool, onOpen func(id string)) {
	k := widget.Of()
	ui.Column().Style(style.Width(style.Fill), style.Padding(0, stripContentX, 10, stripContentX), style.Gap(4)).Children(func() {
		for _, m := range members {
			body := func() {
				crewAvatar(m, 30, behind)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					if wide {
						swarmNameLine(m, widget.SizeBodyS, k.Text)
					} else {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							widget.CompactTitle(m.Name, widget.WeightItemTitle)
							crewAlert(m)
						})
						if m.Identity != "" {
							ui.Text(m.Identity).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
						}
					}
					crewActivity(m, widget.SizeBodyXS)
				})
			}
			if m.ID != "" && onOpen != nil {
				id := m.ID
				b := ui.ButtonBase().Key("crew/"+m.Name).Label(m.Name).
					Style(style.Width(style.Fill), style.Padding(5, 6), style.Gap(10), style.Align(style.Center)).FocusRingOffset(-2)
				widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b)
				b.OnClick(viewstate.Action(func() { onOpen(id) })).Children(func() {
					body()
					ui.Icon(widget.IconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.NoShrink(true))
				})
				continue
			}
			ui.Row().Key("crew/"+m.Name).Style(style.Width(style.Fill), style.Padding(5, 6), style.Gap(10), style.Align(style.Center)).Children(body)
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

// crewAvatar 是成员的头像：图标按身份的类别；协调者黑底，巡检的最淡，其余统一浅灰圆底保证视觉体量一致。
// 工作中给头像外圈加柔和蓝环、右下角实心蓝点；等待中无外环配浅灰圆点；出错时用红/橙圆点。
func crewAvatar(m chat.SwarmCrewMember, size float32, behind style.Color) {
	k := widget.Of()
	icon, fill, ink, edge := widget.IconCircleUser, k.Press, k.Text, style.Color{}
	switch m.Kind {
	case sessionproto.SwarmKindCoordinator:
		icon, fill, ink = widget.IconNetwork, k.Primary, k.OnPrimary
	case sessionproto.SwarmKindMonitor:
		icon, fill, ink = widget.IconPulse, k.Chip, k.Tertiary
	case sessionproto.SwarmKindReview:
		icon = widget.IconReview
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
		edge = widget.StatusColor(k, widget.StatusRunning).Alpha(0.55)
	}
	disc := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(fill), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true))
	if edge.A > 0 {
		disc.Style(style.BorderWidth(1.5), style.BorderColor(edge))
	}
	disc.Children(func() {
		glyph := size * 0.54
		ui.Icon(icon).Style(style.Width(glyph), style.Height(glyph), style.TextColor(ink))
		dot := max(size*0.32, 9)
		off := -dot * 0.14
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
