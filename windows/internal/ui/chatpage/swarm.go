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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	swarmTabOverview = iota
	swarmTabMessages
)

type swarmTokenCacheEntry struct {
	text    string
	seqRefs []int
	tokens  []swarmToken
}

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
	cachedFiltered      []coreapi.SwarmMessage
	tokenBoardID        string
	tokenBoardEpoch     int
	tokenCache          map[int]swarmTokenCacheEntry
}

func newSwarmView() *swarmView {
	v := &swarmView{followLatest: true}
	v.msgList.FollowEnd = true
	v.msgList.FollowAnimation = &ui.Smooth
	return v
}

// openSwarm 压栈打开协同工作板看板，并开始订阅 conv.swarm 实时推送。
func (a *Page) openSwarm(p *chatPane) {
	v := newSwarmView()
	p.pages.stack = append(p.pages.stack, subpage{swarm: v})
	a.hub.RunChat(func(ctx context.Context, conv *chat.Conversation) error {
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
		if !isSwarmEndedStatus(m.Status) {
			n++
		}
	}
	return n
}

func isSwarmEndedStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "killed", "stopped":
		return true
	}
	return false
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
	k := widget.Of(c)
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
				swarmPillBadge(c, locales.SwarmAlertCount(swarm.AlertCount), k.Warning, k.Warning.Alpha(0.12))
			}
		}
		l.Row(row)
	})
}

func swarmEntrySummary(s *coreapi.SwarmState, lang string) string {
	if s.RemoteUnsupported {
		return chat.SwarmRemoteNotice(s.Backend, lang)
	}
	working, waiting, ended := countSwarmStatuses(s.Members, func(m coreapi.SwarmMember) string { return m.Status }, s.WorkingCount)
	parts := swarmStatusCountParts(working, waiting, ended)
	if len(parts) == 0 && strings.TrimSpace(s.ReadError) != "" {
		return chat.SwarmReadNotice(s.ReadError, false, false, lang)
	}
	return strings.Join(parts, " · ")
}

func countSwarmStatuses[T any](members []T, statusOf func(T) string, workingFloor int) (working, waiting, ended int) {
	for _, m := range members {
		switch strings.ToLower(strings.TrimSpace(statusOf(m))) {
		case "working":
			working++
		case "killed", "stopped":
			ended++
		default:
			waiting++
		}
	}
	if workingFloor > working {
		working = workingFloor
	}
	return working, waiting, ended
}

func swarmStatusCountParts(working, waiting, ended int) []string {
	var parts []string
	if working > 0 {
		parts = append(parts, locales.SwarmCountWorking(working))
	}
	if waiting > 0 {
		parts = append(parts, locales.SwarmCountWaiting(waiting))
	}
	if ended > 0 {
		parts = append(parts, locales.SwarmCountEnded(ended))
	}
	return parts
}

func swarmPillBadge(c *ui.Context, text string, ink, fill ui.Color) {
	ui.Row(c).Radius(999).Padding(2, 8).Background(fill).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(ink).SingleLine()
	})
}

// swarmPage 是协同工作板看板页：顶栏 + 两页签（「总览与成员」与「消息板」），Esc 返回并停止订阅。
func (a *Page) swarmPage(c *ui.Context, p *chatPane, v *swarmView) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	var board chat.SwarmBoard
	if p.src.Conv != nil {
		board = p.src.Conv.SwarmBoard()
	}
	title := cmp.Or(strings.TrimSpace(board.Title), swarmStateTitle(p.state.Swarm), locales.TasksSwarmTitle())
	meta := swarmHeaderMeta(board, p.state.Swarm)
	swarmHeader(c, title, meta, func() { a.back(p) })

	memberCount := len(board.Members)
	if !board.Loaded && p.state.Swarm != nil {
		memberCount = len(p.state.Swarm.Members)
	}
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

func swarmHeaderMeta(board chat.SwarmBoard, fallback *coreapi.SwarmState) string {
	var working, waiting, ended int
	switch {
	case board.Loaded:
		working, waiting, ended = countSwarmStatuses(board.Members, func(m chat.SwarmBoardMember) string { return m.Status }, board.WorkingCount)
	case fallback != nil:
		working, waiting, ended = countSwarmStatuses(fallback.Members, func(m coreapi.SwarmMember) string { return m.Status }, fallback.WorkingCount)
	}
	parts := swarmStatusCountParts(working, waiting, ended)
	if t := strings.TrimSpace(board.LastPostTime); t != "" {
		parts = append(parts, locales.SwarmLastPost(t))
	}
	return strings.Join(parts, " · ")
}

func swarmHeader(c *ui.Context, title, meta string, back func()) {
	k := widget.Of(c)
	widget.TitleRow(c).Children(func() {
		widget.IconButton(c, widget.IconBack, locales.WidgetBack()).OnClick(back)
		ui.Text(c, title).FontSize(widget.SizeHeadlineS).FontWeight(widget.Medium).TextColor(k.Text).
			SingleLine().Ellipsis("…").Shrink(1)
		if meta != "" {
			ui.Text(c, meta).FontSize(widget.SizeBodyS).TextColor(k.Secondary).
				SingleLine().Ellipsis("…").Shrink(1).Margin(0, 0, 0, 6)
		}
	})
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
			widget.Group(c, "", "", func(l *widget.List) { l.Message(locales.CommonLoading()) })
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

func (a *Page) swarmAlertsCard(c *ui.Context, p *chatPane, board chat.SwarmBoard) {
	if len(board.Alerts) == 0 {
		return
	}
	k := widget.Of(c)
	fillAlpha := float32(0.10)
	if k.Dark {
		fillAlpha = 0.16
	}
	card := widget.Surface{Shape: widget.ShapeCard, Fill: k.Warning.Alpha(fillAlpha), Edge: k.Warning.Alpha(0.35)}.
		Paint(ui.Column(c)).Margin(4, 16, 12, 16).Clip()
	card.Children(func() {
		for i, alert := range board.Alerts {
			if i > 0 {
				ui.Box(c).Height(1).Margin(0, 16).Background(k.Warning.Alpha(0.22))
			}
			a.swarmAlertRow(c, p, board, alert)
		}
	})
}

func (a *Page) swarmAlertRow(c *ui.Context, p *chatPane, board chat.SwarmBoard, alert coreapi.SwarmAlert) {
	k := widget.Of(c)
	text := board.AlertText(alert, c.Locale())
	convID := swarmAlertConvID(alert, board.Members)
	key := "alert/" + cmp.Or(alert.ID, alert.Member+"-"+alert.Kind)
	var row ui.Element
	if convID != "" {
		row = ui.ButtonBase(c.Key(key)).Label(text).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		switch {
		case row.Pressed():
			row.Background(k.Warning.Alpha(0.18))
		case row.Hovered():
			row.Background(k.Warning.Alpha(0.08))
		}
		row.OnClick(func() { a.openSubagent(p, convID) })
	} else {
		row = ui.Row(c.Key(key))
	}
	row.FillWidth().MinHeight(40).Padding(8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, widget.IconWarning).Size(16, 16).TextColor(k.Warning).Shrink(0)
		ui.Text(c, text).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Warning).Grow(1).MinWidth(0)
		if convID != "" {
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Warning).Shrink(0)
		}
	})
}

func swarmAlertConvID(alert coreapi.SwarmAlert, members []chat.SwarmBoardMember) string {
	if id := strings.TrimSpace(alert.ConversationID); id != "" {
		return id
	}
	for _, m := range members {
		if strings.EqualFold(m.Name, alert.Member) {
			return strings.TrimSpace(m.ConversationID)
		}
	}
	return ""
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
	active, ended := sortSwarmMembers(board.Members)
	alerted := swarmAlertedMembers(board.Alerts)
	footer := ""
	if len(board.Members) > 0 {
		footer = locales.SwarmMembersFooter()
	}
	widget.Group(c, locales.SwarmMembersTitle(), footer, func(l *widget.List) {
		if len(active) == 0 && len(ended) == 0 {
			l.Message(locales.SwarmMembersEmpty())
			return
		}
		for _, m := range active {
			a.swarmMemberRow(c, l, p, m, alerted[strings.ToLower(m.Name)])
		}
		if len(ended) == 0 {
			return
		}
		swarmEndedToggleRow(c, l, len(ended), &v.endedOpen)
		if v.endedOpen {
			for _, m := range ended {
				a.swarmMemberRow(c, l, p, m, alerted[strings.ToLower(m.Name)])
			}
		}
	})
}

func swarmAlertedMembers(alerts []coreapi.SwarmAlert) map[string]bool {
	m := make(map[string]bool, len(alerts))
	for _, a := range alerts {
		m[strings.ToLower(strings.TrimSpace(a.Member))] = true
	}
	return m
}

func swarmEndedToggleRow(c *ui.Context, l *widget.List, count int, open *bool) {
	k := widget.Of(c)
	action := locales.SwarmExpand()
	icon := widget.IconChevronDown
	if *open {
		action = locales.SwarmCollapse()
		icon = widget.IconChevronUp
	}
	l.Row(widget.Row{
		Key:   "swarm-ended-toggle",
		Title: locales.SwarmEndedMembers(count),
		End: func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, action).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
				ui.Icon(c, icon).Size(14, 14).TextColor(k.Secondary)
			})
		},
		OnClick: func() { *open = !*open },
	})
}

func (a *Page) swarmMemberRow(c *ui.Context, l *widget.List, p *chatPane, m chat.SwarmBoardMember, hasAlert bool) {
	k := widget.Of(c)
	ended := isSwarmEndedStatus(m.Status)
	convID := strings.TrimSpace(m.ConversationID)
	l.Custom(func() {
		var row ui.Element
		if convID != "" {
			row = ui.ButtonBase(c.Key("member/" + m.Name)).Label(m.Name).Cursor(ui.CursorPointer).FocusRingOffset(-2)
			switch {
			case row.Pressed():
				row.Background(k.Press)
			case row.Hovered():
				row.Background(k.Hover)
			}
			row.OnClick(func() { a.openSubagent(p, convID) })
		} else {
			row = ui.Row(c.Key("member/" + m.Name))
		}
		row.FillWidth().Padding(6, 4).Gap(16).AlignItems(ui.Center).Radius(8).Children(func() {
			swarmMemberLeft(c, m, ended, hasAlert)
			swarmMemberRight(c, m, convID != "")
		})
	})
}

func swarmMemberLeft(c *ui.Context, m chat.SwarmBoardMember, ended, hasAlert bool) {
	k := widget.Of(c)
	nameColor := k.Text
	if ended {
		nameColor = k.EndedText
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			swarmStatusDot(c, m, hasAlert)
			ui.Text(c, m.Name).FontSize(widget.SizeBodyM).FontWeight(widget.Medium).TextColor(nameColor).SingleLine()
			if meta := swarmMemberMeta(m, c.Locale()); meta != "" {
				ui.Text(c, meta).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1)
			}
		})
		if strings.EqualFold(m.Status, "working") && strings.TrimSpace(m.Activity) != "" {
			ui.Text(c, strings.TrimSpace(m.Activity)).FontSize(widget.SizeBodyS).TextColor(k.PrimaryText).SingleLine().Ellipsis("…")
		}
		statsColor := k.Secondary
		if m.Failure != nil || hasAlert {
			statsColor = k.Warning
		}
		ui.Text(c, locales.SwarmMemberStats(m.Steps, m.Posts, m.Unread)).
			FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(statsColor).SingleLine()
	})
}

func swarmMemberRight(c *ui.Context, m chat.SwarmBoardMember, clickable bool) {
	k := widget.Of(c)
	statusText, statusColor := swarmMemberStatusDisplay(m, c.Locale(), k)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, statusText).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(statusColor).SingleLine()
		if clickable {
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
		}
	})
}

func swarmStatusDot(c *ui.Context, m chat.SwarmBoardMember, hasAlert bool) {
	k := widget.Of(c)
	status := strings.ToLower(strings.TrimSpace(m.Status))
	dot := ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0)
	switch {
	case m.Failure != nil || hasAlert:
		dot.Background(k.Error)
	case status == "working":
		dot.Background(k.Success)
	case status == "killed", status == "stopped":
		dot.Background(k.Quaternary)
	default:
		dot.Border(1.5, k.Tertiary)
	}
}

func swarmMemberMeta(m chat.SwarmBoardMember, lang string) string {
	var parts []string
	if role := strings.TrimSpace(m.RoleText(lang)); role != "" {
		parts = append(parts, role)
	}
	if model := strings.TrimSpace(m.Model); model != "" {
		parts = append(parts, model)
	}
	return strings.Join(parts, " · ")
}

func swarmMemberStatusDisplay(m chat.SwarmBoardMember, lang string, k *widget.Colors) (string, ui.Color) {
	base := m.StatusText(lang)
	if m.Failure != nil {
		fail := locales.SwarmFailureError()
		if strings.EqualFold(m.Failure.Kind, "quota") {
			fail = locales.SwarmFailureQuota()
		}
		return locales.SwarmStatusFailure(base, fail), k.Warning
	}
	switch strings.ToLower(strings.TrimSpace(m.Status)) {
	case "working":
		return base, k.Success
	case "killed", "stopped":
		return base, k.EndedText
	default:
		return base, k.Tertiary
	}
}

// sortSwarmMembers 按 工作中 → 等待 → 已终止 排序（同组内协调者在前，其余按名字排），拆为活跃与已终止两组。
func sortSwarmMembers(members []chat.SwarmBoardMember) (active, ended []chat.SwarmBoardMember) {
	for _, m := range members {
		if isSwarmEndedStatus(m.Status) {
			ended = append(ended, m)
		} else {
			active = append(active, m)
		}
	}
	cmpMember := func(a, b chat.SwarmBoardMember) int {
		if c := cmp.Compare(swarmStatusRank(a.Status), swarmStatusRank(b.Status)); c != 0 {
			return c
		}
		aCoord := strings.EqualFold(strings.TrimSpace(a.Role), "coordinator")
		bCoord := strings.EqualFold(strings.TrimSpace(b.Role), "coordinator")
		if aCoord != bCoord {
			if aCoord {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	}
	slices.SortStableFunc(active, cmpMember)
	slices.SortStableFunc(ended, cmpMember)
	return active, ended
}

func swarmStatusRank(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "working":
		return 0
	case "killed", "stopped":
		return 2
	default:
		return 1
	}
}
