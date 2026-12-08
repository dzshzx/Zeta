package chatpage

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	swarmTabOverview = iota
	swarmTabMessages
)

// swarmView 是协同工作板看板页的界面状态（挂在聊天窗格页栈 subpage 上，Esc 返回）。
type swarmView struct {
	tab                 int
	watchFailed         string
	endedOpen           bool
	filterMember        string
	filterChannel       string
	followLatest        bool
	scrollPending       bool
	msgList             ui.ListState
	loadingEarlier      bool
	earlierError        string
	scope               *async.Scope
	locate              *async.Slot
	locateError         string
	pendingScrollSeq    int
	highlightSeq        int
	highlightUntil      time.Time
	cachedMetaRev       int
	cachedMembers       []string
	cachedChannels      []string
	cachedFilterRev     int
	cachedFilterMember  string
	cachedFilterChannel string
	cachedFiltered      []chat.SwarmBoardMessage
}

func newSwarmView(sc *async.Scope) *swarmView {
	v := &swarmView{scope: sc, locate: sc.Slot(), followLatest: true}
	v.msgList.FollowEnd = true
	return v
}

// openSwarm 压栈打开协同工作板看板，并开始订阅 conv.swarm 实时推送。
func (a *Page) openSwarm(p *chatPane) {
	v := newSwarmView(a.scope.Child())
	p.pages.stack = append(p.pages.stack, subpage{swarm: v})
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.SwarmTarget(), true)
	}, func(err error) { v.watchFailed = err.Error() })
}

// hasSwarmEntry 报告当前对话是否有可展示的协同工作板入口。
func hasSwarmEntry(s *coreapi.SwarmState) bool {
	if s == nil {
		return false
	}
	return len(s.Members) > 0 || s.RemoteUnsupported || strings.TrimSpace(s.ReadError) != ""
}

// swarmWorkingCount 返回当前协同工作板正在工作的成员数（直接采信核心算好的 WorkingCount，排除角色型成员）。
func swarmWorkingCount(s *coreapi.SwarmState) int {
	if s == nil || s.WorkingCount <= 0 {
		return 0
	}
	return s.WorkingCount
}

// swarmActiveCount 返回未终止的协同工作板成员数。
func swarmActiveCount(s *coreapi.SwarmState) int {
	if s == nil {
		return 0
	}
	n := 0
	for _, m := range s.Members {
		if !chat.IsSwarmTerminated(m.Status) {
			n++
		}
	}
	return n
}

func swarmStateTitle(s *coreapi.SwarmState) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(s.Title)
}

func swarmStripHeadline(s *coreapi.SwarmState) string {
	if w := swarmWorkingCount(s); w > 0 {
		return locales.SwarmStripWorking(w)
	}
	if active := swarmActiveCount(s); active > 0 {
		return locales.SwarmStripActive(active)
	}
	if len(s.Members) > 0 {
		return locales.SwarmStripMembers(len(s.Members))
	}
	return locales.TasksSwarmTitle()
}

func swarmStripDetail(s *coreapi.SwarmState) string {
	detail := swarmStateTitle(s)
	if detail == "" {
		switch {
		case s.RemoteUnsupported:
			detail = chat.SwarmRemoteNotice(s.Backend, i18n.Locale())
		case strings.TrimSpace(s.ReadError) != "":
			detail = chat.SwarmReadNotice(s.ReadError, false, false, i18n.Locale())
		case len(s.Members) > 0:
			detail = s.Members[0].Name
		default:
			detail = locales.TasksSwarmTitle()
		}
	}
	if s.AlertCount > 0 {
		detail += " · " + locales.SwarmAlertCount(s.AlertCount)
	}
	return detail
}

// swarmEntryCard 是后台任务页顶部的一行协同工作板入口：展示标题、状态计数与告警数，点击压栈进看板页。
func (a *Page) swarmEntryCard(c *ui.Context, p *chatPane, swarm *coreapi.SwarmState) {
	title := cmp.Or(swarmStateTitle(swarm), locales.TasksSwarmTitle())
	summary := swarmEntrySummary(swarm, c.Locale())
	widget.Group(c, locales.TasksSwarmTitle(), "", func(l *widget.List) {
		row := widget.Row{
			Key:     "swarm-entry",
			Title:   title,
			Summary: summary,
			Arrow:   true,
			OnClick: func() { a.openSwarm(p) },
		}
		if swarm.AlertCount > 0 {
			row.End = func() {
				widget.Badge(c, locales.SwarmAlertCount(swarm.AlertCount), widget.StatusWarning)
			}
		}
		l.Row(row)
	})
}

func swarmEntrySummary(s *coreapi.SwarmState, lang string) string {
	if s.RemoteUnsupported {
		return chat.SwarmRemoteNotice(s.Backend, lang)
	}
	if len(s.Members) == 0 {
		return chat.SwarmReadNotice(s.ReadError, false, false, lang)
	}
	return chat.SwarmBoardFromState(s).Subtitle(lang)
}

// swarmPage 是协同工作板看板页：顶栏 + 两页签（「总览与成员」与「消息板」），Esc 返回并停止订阅。
func (a *Page) swarmPage(c *ui.Context, p *chatPane, v *swarmView) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	var board chat.SwarmBoard
	if p.src.Conv != nil {
		board = p.src.Conv.SwarmBoard()
	}
	headerBoard := board
	if !board.Loaded && p.state.Swarm != nil {
		headerBoard = chat.SwarmBoardFromState(p.state.Swarm)
	}
	title := cmp.Or(strings.TrimSpace(board.Title), swarmStateTitle(p.state.Swarm), locales.TasksSwarmTitle())
	meta := headerBoard.Subtitle(c.Locale())
	widget.HeaderSubtitle(c, title, meta, func() { a.back(p) }, nil)

	memberCount := len(headerBoard.Members)
	msgCount := max(board.Total, len(board.Messages))
	swarmTabBar(c, v, memberCount, msgCount)

	if v.highlightSeq > 0 && a.now().Before(v.highlightUntil) {
		c.After(v.highlightUntil.Sub(a.now()))
	}
	if v.tab == swarmTabMessages {
		a.swarmMessagesBody(c, p, v, board)
		return
	}
	a.swarmOverviewBody(c, p, v, board)
}

func swarmTabBar(c *ui.Context, v *swarmView, memberCount, msgCount int) {
	k := widget.Of(c)
	ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Padding(0, 16).Shrink(0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(k.Divider).Children(func() {
			ui.Row(c).Gap(20).AlignItems(ui.Center).Children(func() {
				swarmTabButton(c, locales.SwarmTabOverview(memberCount), v.tab == swarmTabOverview, func() {
					v.tab = swarmTabOverview
				})
				swarmTabButton(c, locales.SwarmTabMessages(msgCount), v.tab == swarmTabMessages, func() {
					v.tab = swarmTabMessages
				})
			})
			ui.Spacer(c)
			ui.Text(c, locales.SwarmEscBack()).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).Shrink(0)
		})
	})
}

func swarmTabButton(c *ui.Context, label string, active bool, onClick func()) {
	k := widget.Of(c)
	b := ui.ButtonBase(c).Label(label).Padding(8, 2, 10, 2).Cursor(ui.CursorPointer)
	ink := k.Secondary
	weight := 0
	if active {
		ink = k.Text
		weight = widget.Medium
		b.BorderWidth(0, 0, 2, 0).BorderColor(k.Primary)
	} else {
		b.BorderWidth(0, 0, 2, 0).BorderColor(ui.Color{})
		if b.Hovered() {
			ink = k.Text
		}
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(widget.SizeBodyM).FontWeight(weight).TextColor(ink).SingleLine()
	})
	b.OnClick(onClick)
}

func swarmBoardNotices(c *ui.Context, v *swarmView, board chat.SwarmBoard) {
	lang := c.Locale()
	if v.watchFailed != "" {
		ui.Column(c).FillWidth().Padding(4, 16, 8, 16).Children(func() {
			widget.Notice(c, locales.SwarmWatchFailed(v.watchFailed), widget.Failure)
		})
	}
	if notice := board.RemoteNotice(lang); notice != "" {
		ui.Column(c).FillWidth().Padding(4, 16, 8, 16).Children(func() {
			widget.Notice(c, notice, widget.Caution)
		})
	}
	if notice := board.ReadNotice(lang); notice != "" {
		ui.Column(c).FillWidth().Padding(4, 16, 8, 16).Children(func() {
			widget.Notice(c, notice, widget.Failure)
		})
	}
}

func (a *Page) swarmOverviewBody(c *ui.Context, p *chatPane, v *swarmView, board chat.SwarmBoard) {
	widget.Body(c, "swarm/overview", func() {
		swarmBoardNotices(c, v, board)
		if !board.Loaded && v.watchFailed == "" {
			widget.Group(c, "", "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
			return
		}
		if board.RemoteUnsupported && len(board.Members) == 0 {
			return
		}
		a.swarmAlertsCard(c, p, board)
		swarmPlanCard(c, board.Plan)
		a.swarmMembersCard(c, p, v, board)
	})
}

func swarmAlertTone(severity string) widget.StatusTone {
	if severity == chat.SwarmAlertSeverityError {
		return widget.StatusError
	}
	return widget.StatusWarning
}

func (a *Page) swarmAlertsCard(c *ui.Context, p *chatPane, board chat.SwarmBoard) {
	if len(board.Alerts) == 0 {
		return
	}
	k := widget.Of(c)
	cardTone := widget.StatusWarning
	for _, alert := range board.Alerts {
		if alert.Severity == chat.SwarmAlertSeverityError {
			cardTone = widget.StatusError
			break
		}
	}
	card := widget.Surface{
		Shape: widget.ShapeCard,
		Fill:  widget.StatusFill(k, cardTone),
		Edge:  widget.StatusEdge(k, cardTone),
	}.Paint(ui.Column(c)).Margin(4, 16, 12, 16).Clip()
	card.Children(func() {
		for i, alert := range board.Alerts {
			if i > 0 {
				ui.Box(c).Height(1).Margin(0, 16).Background(widget.StatusEdge(k, cardTone))
			}
			a.swarmAlertRow(c, p, board, alert)
		}
	})
}

func (a *Page) swarmAlertRow(c *ui.Context, p *chatPane, board chat.SwarmBoard, alert chat.SwarmBoardAlert) {
	k := widget.Of(c)
	text := board.AlertText(alert.SwarmAlert, c.Locale())
	convID := strings.TrimSpace(alert.ConversationID)
	key := "alert/" + cmp.Or(alert.ID, alert.Member+"-"+alert.Kind)
	var row ui.Element
	if convID != "" {
		row = ui.ButtonBase(c.Key(key)).Label(text).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		switch {
		case row.Pressed():
			row.Background(k.Press)
		case row.Hovered():
			row.Background(k.Hover)
		}
		row.OnClick(func() { a.openSubagent(p, convID) })
	} else {
		row = ui.Row(c.Key(key))
	}
	row.FillWidth().MinHeight(40).Padding(8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, widget.IconWarning).Size(16, 16).TextColor(widget.StatusColor(k, swarmAlertTone(alert.Severity))).Shrink(0)
		ui.Text(c, text).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).Grow(1).MinWidth(0)
		if convID != "" {
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
		}
	})
}

func swarmPlanHasContent(plan *coreapi.SwarmPlan) bool {
	if plan == nil {
		return false
	}
	if plan.Goal != nil && (strings.TrimSpace(plan.Goal.Title) != "" || strings.TrimSpace(plan.Goal.Line) != "") {
		return true
	}
	return len(plan.Threads) > 0 || len(plan.Tasks) > 0
}

func swarmPlanCard(c *ui.Context, plan *coreapi.SwarmPlan) {
	if !swarmPlanHasContent(plan) {
		return
	}
	k := widget.Of(c)
	widget.Group(c, locales.SwarmPlanTitle(), "", func(l *widget.List) {
		if plan.Goal != nil && (strings.TrimSpace(plan.Goal.Title) != "" || strings.TrimSpace(plan.Goal.Line) != "") {
			l.Custom(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Padding(4, 0).Children(func() {
					if t := strings.TrimSpace(plan.Goal.Title); t != "" {
						ui.Text(c, t).FontSize(widget.SizeBodyL).FontWeight(widget.Medium).TextColor(k.Text)
					}
					if line := strings.TrimSpace(plan.Goal.Line); line != "" {
						ui.Text(c, line).FontSize(widget.SizeBodyS).LineHeight(1.45).TextColor(k.Secondary)
					}
				})
			})
		}
		shown := map[string]bool{}
		for i, th := range plan.Threads {
			swarmPlanThreadRow(c.Key(i), l, th, plan.Tasks, shown)
		}
		swarmPlanOrphanTasks(c, l, plan.Tasks, shown)
	})
}

func swarmPlanThreadRow(c *ui.Context, l *widget.List, th coreapi.SwarmPlanThread, tasks map[string]string, shown map[string]bool) {
	k := widget.Of(c)
	title := cmp.Or(strings.TrimSpace(th.Title), strings.TrimSpace(th.ID))
	goal := strings.TrimSpace(th.Goal)
	l.Custom(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Padding(4, 0).Children(func() {
			if title != "" {
				ui.Text(c, title).FontSize(widget.SizeBodyM).FontWeight(widget.Medium).TextColor(k.Text)
			}
			if goal != "" && goal != title {
				ui.Text(c, goal).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
			}
			for _, key := range th.Tasks {
				shown[key] = true
				swarmPlanTaskLine(c, key, tasks[key])
			}
		})
	})
}

func swarmPlanOrphanTasks(c *ui.Context, l *widget.List, tasks map[string]string, shown map[string]bool) {
	var keys []string
	for k := range tasks {
		if !shown[k] {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return
	}
	slices.Sort(keys)
	l.Custom(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Padding(4, 0).Children(func() {
			for _, key := range keys {
				swarmPlanTaskLine(c, key, tasks[key])
			}
		})
	})
}

func swarmPlanTaskLine(c *ui.Context, name, desc string) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
		if desc != "" {
			ui.Text(c, name).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).MinWidth(76).Shrink(0)
			ui.Text(c, desc).FontSize(widget.SizeBodyS).LineHeight(1.4).TextColor(k.Secondary).Grow(1).MinWidth(0)
			return
		}
		ui.Text(c, name).FontSize(widget.SizeBodyS).LineHeight(1.4).TextColor(k.Secondary).Grow(1).MinWidth(0)
	})
}

func (a *Page) swarmMembersCard(c *ui.Context, p *chatPane, v *swarmView, board chat.SwarmBoard) {
	k := widget.Of(c)
	active, ended := board.ActiveMembers, board.TerminatedMembers
	footer := ""
	if len(active)+len(ended) > 0 {
		footer = locales.SwarmMembersFooter()
	}
	widget.Group(c, locales.SwarmMembersTitle(), footer, func(l *widget.List) {
		if len(active) == 0 && len(ended) == 0 {
			l.Message(locales.SwarmMembersEmpty())
			return
		}
		for i, m := range active {
			if i > 0 {
				ui.Box(c).Height(1).Margin(0, 16).Background(k.Divider)
			}
			a.swarmMemberRow(c, p, m)
		}
		if len(ended) == 0 {
			return
		}
		if len(active) > 0 {
			ui.Box(c).Height(1).Margin(0, 16).Background(k.Divider)
		}
		swarmEndedToggleRow(c, l, len(ended), &v.endedOpen)
		if v.endedOpen {
			for _, m := range ended {
				ui.Box(c).Height(1).Margin(0, 16).Background(k.Divider)
				a.swarmMemberRow(c, p, m)
			}
		}
	})
}

func swarmEndedToggleRow(c *ui.Context, l *widget.List, count int, open *bool) {
	k := widget.Of(c)
	action := locales.SwarmExpand()
	if *open {
		action = locales.SwarmCollapse()
	}
	l.Row(widget.Row{
		Key:   "swarm-ended-toggle",
		Title: locales.SwarmEndedMembers(count),
		End: func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, action).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
				widget.FoldChevron(c, *open, 14)
			})
		},
		OnClick: func() { *open = !*open },
	})
}

func (a *Page) swarmMemberRow(c *ui.Context, p *chatPane, m chat.SwarmBoardMember) {
	k := widget.Of(c)
	convID := strings.TrimSpace(m.ConversationID)
	var row ui.Element
	if convID != "" {
		// 左右 4 DIP 外框缩进 + 12 DIP 内边距（内容左缘 16 DIP）与 8 DIP 圆角，对齐同卡 l.Row 折叠行与分隔线。
		row = ui.ButtonBase(c.Key("member/"+m.Name)).Label(m.Name).Margin(0, 4).Padding(8, 12).FocusRingOffset(0).Cursor(ui.CursorPointer)
		var fill ui.Color
		switch {
		case row.Pressed():
			fill = k.Press
		case row.Hovered():
			fill = k.Hover
		}
		widget.Surface{Shape: widget.ShapeCard.Inner(4), Fill: fill}.Paint(row)
		row.OnClick(func() { a.openSubagent(p, convID) })
	} else {
		row = ui.Row(c.Key("member/"+m.Name)).Padding(8, 16)
	}
	row.FillWidth().MinHeight(44).Gap(16).AlignItems(ui.Center).Children(func() {
		a.swarmMemberLeft(c, p, m)
		swarmMemberRight(c, m, convID != "")
	})
}

func (a *Page) swarmMemberLeft(c *ui.Context, p *chatPane, m chat.SwarmBoardMember) {
	k := widget.Of(c)
	nameColor := k.Text
	if m.Terminated {
		nameColor = k.EndedText
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			swarmStatusDot(c, m)
			ui.Text(c, m.Name).FontSize(widget.SizeBodyM).FontWeight(widget.Medium).TextColor(nameColor).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			if meta := swarmMemberMeta(m, c.Locale(), a.modelDisplayName(p, m.Model)); meta != "" {
				ui.Text(c, meta).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			}
		})
		if strings.EqualFold(m.Status, "working") && strings.TrimSpace(m.Activity) != "" {
			ui.Text(c, strings.TrimSpace(m.Activity)).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…")
		}
		ui.Text(c, locales.SwarmMemberStats(m.Steps, m.Posts, m.Unread)).
			FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Secondary).SingleLine().Ellipsis("…")
	})
}

func swarmMemberRight(c *ui.Context, m chat.SwarmBoardMember, clickable bool) {
	k := widget.Of(c)
	statusText, statusColor := swarmMemberStatusDisplay(m, c.Locale(), k)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, statusText).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(statusColor).SingleLine()
		if clickable {
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Margin(0, -4, 0, -4).Shrink(0)
		}
	})
}

func swarmMemberTone(m chat.SwarmBoardMember) (tone widget.StatusTone, hollow bool) {
	if m.Terminated {
		return widget.StatusDisabled, false
	}
	switch m.AlertSeverity {
	case chat.SwarmAlertSeverityError:
		return widget.StatusError, false
	case chat.SwarmAlertSeverityWarning:
		return widget.StatusWarning, false
	}
	if strings.EqualFold(strings.TrimSpace(m.Status), "working") {
		return widget.StatusRunning, false
	}
	return widget.StatusNeutral, true
}

func swarmStatusDot(c *ui.Context, m chat.SwarmBoardMember) {
	tone, hollow := swarmMemberTone(m)
	if hollow {
		widget.StatusDotHollow(c, tone, widget.StatusDotMD)
		return
	}
	widget.StatusDot(c, tone, widget.StatusDotMD)
}

func swarmMemberMeta(m chat.SwarmBoardMember, lang, modelLabel string) string {
	var parts []string
	if role := strings.TrimSpace(m.RoleText(lang)); role != "" {
		parts = append(parts, role)
	}
	model := strings.TrimSpace(modelLabel)
	if model == "" {
		model = strings.TrimSpace(chat.ModelName(m.Model))
	}
	if model != "" {
		parts = append(parts, model)
	}
	return strings.Join(parts, " · ")
}

func swarmMemberStatusDisplay(m chat.SwarmBoardMember, lang string, k *widget.Colors) (string, ui.Color) {
	tone, _ := swarmMemberTone(m)
	return m.DisplayStatusText(lang), widget.StatusTextColor(k, tone)
}
