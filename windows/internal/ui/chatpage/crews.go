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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 工作流与协同队伍在聊天页上的样子：在跑的常驻右侧栏（每次工作流、每支队伍一张卡），窗口放不下右侧栏时换成输入框上方
// 可展开收起的固定条；聊天流里发起的地方留一行记录。

// paneCrews 是对话里的工作流和协同队伍，对话状态变了才重算，界面各处只读它。
type paneCrews struct {
	runs   []chat.WorkflowRun
	active []chat.WorkflowRun // runs 里还在跑的，新的在前
	crew   *chat.SwarmCrew
	key    crewsKey
	// swarmItem 是聊天里第一个给队伍加成员的条目，队伍的记录行画在它后面。
	swarmItem string
	// openRuns、openCrew：输入框上方的固定条展开着。
	openRuns, openCrew bool
}

// crewsKey 是 runs 和 crew 算自哪个对话的哪一版状态、哪种语言。
type crewsKey struct {
	conv                    *chat.Conversation
	tasks, agentTree, swarm uint64
	lang                    string
}

func (w *paneCrews) sync(conv *chat.Conversation, u chat.Update, lang string) {
	key := crewsKey{conv, u.Revs.Tasks, u.Revs.AgentTree, u.Revs.Swarm, lang}
	if w.key == key {
		return
	}
	w.key, w.runs, w.crew = key, u.State.WorkflowRuns(lang), u.State.SwarmCrew(lang)
	w.active = nil
	for _, r := range w.runs {
		if r.Running() {
			w.active = append(w.active, r)
		}
	}
}

// findSwarmItem 在条目变了以后重新找 swarmItem。
func (w *paneCrews) findSwarmItem(list []items.Item) {
	w.swarmItem = ""
	for _, it := range list {
		for _, s := range it.Steps {
			if s.Swarm {
				w.swarmItem = it.ID
				return
			}
		}
	}
}

// live 是还在的协同队伍，没有时为 nil。
func (w *paneCrews) live() *chat.SwarmCrew {
	if w.crew == nil || !w.crew.Live {
		return nil
	}
	return w.crew
}

func (w *paneCrews) any() bool { return w.live() != nil || len(w.active) > 0 }

// boardProblem：协同工作板在，但没有成员可画（读盘出错，或在别的机器上）；右侧栏留一张卡说明原因。
func (w *paneCrews) boardProblem(s chat.State) bool {
	return w.crew == nil && chat.HasSwarmBoard(s.Swarm)
}

// records 是条目 it 后面的记录行：它发起的各次工作流，和它组建的协同队伍。
func (a *Page) records(p *chatPane, it items.Item) []chatview.Record {
	var out []chatview.Record
	for _, s := range it.Steps {
		for _, r := range p.crews.runs {
			if r.ToolUseID != "" && r.ToolUseID == s.ID {
				out = append(out, chatview.Record{Icon: widget.IconFlow, Title: r.Title, End: r.Record, Step: s.ID, Open: func() { a.openWorkflow(p, r.ID) }})
			}
		}
	}
	if crew := p.crews.crew; crew != nil && it.ID == p.crews.swarmItem {
		out = append(out, chatview.Record{Icon: widget.IconTeam, Title: crew.Title, End: crew.Record, Open: func() { a.openSwarm(p) }})
	}
	return out
}

// crewCards 是右侧栏上的各张卡：一次在跑的工作流一张，协同队伍一张。
func (a *Page) crewCards(c *ui.Context, p *chatPane) {
	card := func(key string, fn func()) {
		widget.CardSurface(widget.Of(c)).Paint(ui.Column(c.Key(key))).FillWidth().Clip().Children(fn)
	}
	for _, r := range p.crews.active {
		card("workflow/"+r.ID, func() {
			crewHeader(c, widget.IconFlow, r.Title, a.runClock(c, r), nil)
			a.workflowProgress(c, p, r)
		})
	}
	if crew := p.crews.live(); crew != nil {
		card("swarm", func() {
			crewHeader(c, widget.IconTeam, crew.Title, "", nil)
			crewMembers(c, crew.Members, widget.Of(c).Card, false)
			a.swarmJump(c, p)
		})
	}
	if p.crews.boardProblem(p.state) {
		card("swarm", func() {
			crewHeader(c, widget.IconTeam, cmp.Or(swarmStateTitle(p.state.Swarm), locales.TasksSwarmTitle()), "", nil)
			ui.Text(c, swarmEntrySummary(p.state.Swarm, c.Locale())).FontSize(widget.SizeBodyS).TextColor(widget.Of(c).Secondary).Padding(0, stripContentX, 8, stripContentX)
			a.swarmJump(c, p)
		})
	}
}

// crewDock 是窗口放不下右侧栏时输入框上方的固定条：工作流一段、协同队伍一段，各自收起时一行，点了展开成右侧栏那样。
func (a *Page) crewDock(c *ui.Context, p *chatPane) []func() {
	var out []func()
	if runs := p.crews.active; len(runs) > 0 {
		out = append(out, func() {
			ui.Column(c.Key("dock-workflow")).FillWidth().Children(func() { a.workflowDock(c, p, runs) })
		})
	}
	if crew := p.crews.live(); crew != nil {
		out = append(out, func() {
			ui.Column(c.Key("dock-swarm")).FillWidth().Children(func() { a.swarmDock(c, p, crew) })
		})
	}
	return out
}

func (a *Page) workflowDock(c *ui.Context, p *chatPane, runs []chat.WorkflowRun) {
	k := widget.Of(c)
	open := &p.crews.openRuns
	r := runs[0]
	if *open {
		for i, r := range runs {
			ui.Column(c.Key(r.ID)).FillWidth().Children(func() {
				fold := open
				if i > 0 {
					ui.Box(c).FillWidth().Height(1).Background(k.Divider)
					fold = nil // 收起是整段一起的，箭头只在第一行
				}
				crewHeader(c, widget.IconFlow, r.Title, a.runClock(c, r), fold)
				a.workflowProgress(c, p, r)
			})
		}
		return
	}
	label := r.Title
	if len(runs) > 1 {
		label = locales.WorkflowRunningMany(len(runs))
	}
	dockRow(c, label, widget.IconFlow, open, func() {
		if len(runs) > 1 || r.Current < 0 || r.Current >= len(r.Phases) {
			ui.Text(c, label).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			return
		}
		phase := r.Phases[r.Current]
		ui.Text(c, phase.Title).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine().Ellipsis("…").MaxWidthPercent(45).Shrink(1).MinWidth(0)
		ui.Box(c).Grow(1).MinWidth(40).Children(func() { widget.CountBar(c, phase.Ended, phase.Failed, phase.Total, phaseBarHeight) })
		ui.Text(c, phase.Progress).FontSize(widget.SizeBodyS).FontFeatures("tnum").TextColor(k.Secondary).SingleLine().Shrink(0)
	})
}

func (a *Page) swarmDock(c *ui.Context, p *chatPane, crew *chat.SwarmCrew) {
	open := &p.crews.openCrew
	if *open {
		crewHeader(c, widget.IconTeam, crew.Title, "", open)
		_, h := c.Size()
		// 名单最多占窗口的四成，再多在里面滚，上面总还看得见对话
		ui.Scroll(c.Key("dock-crew-list")).FillWidth().MaxHeight(h * 0.4).Children(func() { crewMembers(c, crew.Members, widget.Of(c).DockTray, true) })
		a.swarmJump(c, p)
		return
	}
	dockRow(c, crew.Title, widget.IconTeam, open, func() {
		k := widget.Of(c)
		const size, gap float32 = 24, 6
		// 输入栏一带左右各留 12、托盘再各缩 20、行内各留 14，去掉行首图标、行尾箭头和「+N」
		room := min(a.chatPageWidth(c), chatWidth) - 2*(12+widget.DockTrayInset+stripContentX) - 16 - 16 - 2*10 - 30
		shown := min(len(crew.Members), max(int((room+gap)/(size+gap)), 1))
		ui.Row(c).Grow(1).MinWidth(0).Gap(gap).AlignItems(ui.Center).Children(func() {
			for _, m := range crew.Members[:shown] {
				crewAvatar(c.Key(m.Name), m, size, k.DockTray)
			}
			if rest := len(crew.Members) - shown; rest > 0 {
				ui.Text(c, "+"+strconv.Itoa(rest)).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Secondary).SingleLine()
			}
		})
	})
}

// dockRow 是固定条收起时的一行：图标、fn 画的内容、向上的箭头，整行点了展开。
func dockRow(c *ui.Context, label string, icon *ui.SVG, open *bool, fn func()) {
	k := widget.Of(c)
	b := foldButton(c, label, open).MinHeight(widget.DockRowHeight + 4).Gap(10)
	b.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(k.Secondary).Shrink(0)
		fn()
		ui.Icon(c, widget.IconChevronUp).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
	})
}

// foldButton 是固定条上点了展开、收起的整行。
func foldButton(c *ui.Context, label string, open *bool) ui.Element {
	k := widget.Of(c)
	b := ui.ButtonBase(c.Key("fold")).Label(label).FillWidth().Padding(0, stripContentX).AlignItems(ui.Center).
		Expanded(*open).Cursor(ui.CursorPointer).FocusRingOffset(-2)
	paintRowState(k, b)
	b.OnClick(func() { *open = !*open })
	return b
}

// crewHeader 是一张卡的标题行：图标、标题、行尾的用时。open 不为空时（固定条展开着）行尾还有向下的箭头，整行点了收起。
func crewHeader(c *ui.Context, icon *ui.SVG, title, end string, open *bool) {
	k := widget.Of(c)
	var row ui.Element
	if open != nil {
		row = foldButton(c, title, open)
	} else {
		row = ui.Row(c).FillWidth().Padding(0, stripContentX).AlignItems(ui.Center)
	}
	row.MinHeight(38).Gap(8).Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(k.Secondary).Shrink(0)
		ui.Text(c, title).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).
			MaxLines(2).Ellipsis("…").Grow(1).MinWidth(0)
		if end != "" {
			ui.Text(c, end).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Secondary).SingleLine().Shrink(0)
		}
		if open != nil {
			ui.Icon(c, widget.IconChevronDown).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
		}
	})
}

// runClock 是工作流 r 的用时「3:46」，在跑时每秒走一次。
func (a *Page) runClock(c *ui.Context, r chat.WorkflowRun) string {
	ms := a.runElapsed(c, r)
	if ms <= 0 {
		return ""
	}
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// runElapsed 是工作流 r 用了多少毫秒，不知道时为 0；在跑时安排下一秒重画。
func (a *Page) runElapsed(c *ui.Context, r chat.WorkflowRun) int64 {
	switch {
	case r.StartedAt <= 0:
		return 0
	case r.EndedAt > 0:
		return max(r.EndedAt-r.StartedAt, 0)
	case !r.Running():
		return 0
	}
	return a.tickSince(c, r.StartedAt)
}

const (
	phaseRowHeight float32 = 24
	phaseBarHeight float32 = 4
)

// workflowProgress 是工作流卡标题下面的部分：一个阶段一行，和打开工作流页的一行。
func (a *Page) workflowProgress(c *ui.Context, p *chatPane, r chat.WorkflowRun) {
	if len(r.Phases) > 0 {
		phaseTable(c, r.Phases)
	}
	inspectorJumpRow(c, "jump/"+r.ID, locales.WorkflowViewAgents(), func() { a.openWorkflow(p, r.ID) })
}

// phaseTable 画各阶段的进度：状态图标、名字、进度条、「3/6」。按列排，名字长短不一时进度条照样对齐。
func phaseTable(c *ui.Context, phases []chat.WorkflowPhase) {
	k := widget.Of(c)
	column := func(key string, cell func(ph chat.WorkflowPhase)) ui.Element {
		return ui.Column(c.Key(key)).Children(func() {
			for i, ph := range phases {
				ui.Row(c.Key(i)).FillWidth().Height(phaseRowHeight).AlignItems(ui.Center).Children(func() { cell(ph) })
			}
		})
	}
	ui.Row(c.Key("phases")).FillWidth().Padding(0, stripContentX, 8, stripContentX).Gap(8).Children(func() {
		column("mark", func(ph chat.WorkflowPhase) { widget.StatusMark(c, stepMark(ph.Mark), 16) }).Shrink(0)
		column("title", func(ph chat.WorkflowPhase) {
			ui.Text(c, ph.Title).FontSize(widget.SizeBodyS).TextColor(phaseInk(k, ph, k.Text)).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
		}).MaxWidthPercent(45).Shrink(0)
		column("bar", func(ph chat.WorkflowPhase) {
			widget.CountBar(c, ph.Ended, ph.Failed, ph.Total, phaseBarHeight)
		}).Grow(1).MinWidth(40)
		column("count", func(ph chat.WorkflowPhase) {
			ui.Spacer(c)
			ui.Text(c, ph.Progress).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(phaseInk(k, ph, k.Secondary)).SingleLine().Shrink(0)
		}).Shrink(0)
	})
}

// phaseInk：没开始的阶段字写淡一点，其余用 ink。
func phaseInk(k *widget.Colors, ph chat.WorkflowPhase, ink ui.Color) ui.Color {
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

// crewMembers 是整支队伍的名单：头像、名字、身份、蓝字的正在做，出错的写在名字行尾。behind 是名单的底色；
// 右侧栏窄，身份另起一行，固定条够宽（wide）时写在名字旁。
func crewMembers(c *ui.Context, members []chat.SwarmCrewMember, behind ui.Color, wide bool) {
	k := widget.Of(c)
	ui.Column(c).FillWidth().Padding(0, stripContentX, 10, stripContentX).Gap(10).Children(func() {
		for _, m := range members {
			ui.Row(c.Key("crew/" + m.Name)).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				crewAvatar(c, m, 30, behind)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					if wide {
						swarmNameLine(c, m, widget.SizeBodyS, k.Text)
					} else {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, m.Name).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							crewAlert(c, m)
						})
						if m.Identity != "" {
							ui.Text(c, m.Identity).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Ellipsis("…")
						}
					}
					crewActivity(c, m, widget.SizeBodyXS)
				})
			})
		}
	})
}

// crewActivity 是成员正在做的事，没在工作时不画。
func crewActivity(c *ui.Context, m chat.SwarmCrewMember, size float32) {
	if m.Activity != "" {
		ui.Text(c, m.Activity).FontSize(size).TextColor(widget.Of(c).PrimaryText).SingleLine().Ellipsis("…")
	}
}

// crewAlert 是成员出了什么错（「出错」「额度用完」），没有时不画。
func crewAlert(c *ui.Context, m chat.SwarmCrewMember) {
	if m.Alert != "" {
		ui.Text(c, m.Alert).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).
			TextColor(widget.StatusTextColor(widget.Of(c), boardAlertTone(m.AlertSeverity))).SingleLine().Shrink(0)
	}
}

func (a *Page) swarmJump(c *ui.Context, p *chatPane) {
	inspectorJumpRow(c, "jump/swarm", locales.SwarmOpenBoard(), func() { a.openSwarm(p) })
}

// crewAvatar 是成员的头像：图标按身份的类别；协调者黑底，审查的白底一圈边，巡检的最淡，其余浅灰。右下角的圆点蓝色是
// 正在工作，灰色是在等，出了错是红色或橙色；behind 是头像背后的底色，圆点外面留一圈。
func crewAvatar(c *ui.Context, m chat.SwarmCrewMember, size float32, behind ui.Color) {
	k := widget.Of(c)
	icon, fill, ink, edge := widget.IconCircleUser, k.Press, k.Text, ui.Color{}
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
	disc := ui.Box(c).Size(size, size).Radius(size / 2).Background(fill).Center().Shrink(0)
	if edge.A > 0 {
		disc.Border(1.5, edge)
	}
	disc.Children(func() {
		glyph := size * 0.54
		ui.Icon(c, icon).Size(glyph, glyph).TextColor(ink)
		dot := max(size*0.3, 8)
		off := -dot * 0.15
		if edge.A > 0 {
			off -= 1.5 // 绝对定位从边框里面算起
		}
		ui.Box(c).Absolute().Right(off).Bottom(off).Size(dot, dot).Radius(widget.RadiusPill).
			Background(crewDotColor(k, tone)).Border(1.5, behind)
	})
}

func crewDotColor(k *widget.Colors, tone widget.StatusTone) ui.Color {
	if tone == widget.StatusNeutral {
		return k.Track.Mix(k.Tertiary, 0.4)
	}
	return widget.StatusColor(k, tone)
}
