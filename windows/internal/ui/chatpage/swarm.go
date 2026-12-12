package chatpage

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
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
	endedOpen           bool // 「已结束」那组展开着
	filterMember        string
	filterChannel       string
	msgList             ui.ListState
	loadingEarlier      bool
	earlierError        string
	scope               *async.Scope
	locate              *async.Slot
	locateError         string
	pendingScrollSeq    int
	highlightSeq        int
	highlightUntil      time.Time
	cachedLineupRev     int
	cachedLineupLang    string
	cachedLineup        chat.SwarmLineup
	cachedMetaRev       int
	cachedMembers       []string
	cachedChannels      []string
	cachedFilterRev     int
	cachedFilterMember  string
	cachedFilterChannel string
	cachedFiltered      []chat.SwarmBoardMessage
}

func newSwarmView(sc *async.Scope) *swarmView {
	return &swarmView{scope: sc, locate: sc.Slot()}
}

// openSwarm 压栈打开协同工作板看板，并开始订阅 conv.swarm 实时推送。
func (a *Page) openSwarm(p *chatPane) {
	v := newSwarmView(a.scope.Child())
	p.pages.stack = append(p.pages.stack, subpage{swarm: v})
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.SwarmTarget(), true)
	}, func(err error) { v.watchFailed = err.Error() })
}

func swarmStateTitle(s *coreapi.SwarmState) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(s.Title)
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

const (
	// swarmSplitMinWidth 是成员和消息板能并排的最窄页宽，再窄时分成两个页签。
	swarmSplitMinWidth float32 = 780
	// swarmLineupMaxWidth 是并排时左边成员一栏最宽多少。
	swarmLineupMaxWidth float32 = 430
)

// swarmPage 是协同工作板看板页：宽窗口左边是成员与分工、右边是消息板，窄窗口分成两个页签；Esc 返回并停止订阅。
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
	widget.HeaderSubtitle(c, title, headerBoard.Subtitle(c.Locale()), func() { a.back(p) }, nil)
	if v.highlightSeq > 0 && a.now().Before(v.highlightUntil) {
		c.After(v.highlightUntil.Sub(a.now()))
	}

	k := widget.Of(c)
	if width := a.chatPageWidth(c); width >= swarmSplitMinWidth {
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(k.Divider)
		ui.Row(c.Key("swarm-split")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).Width(min(width*0.43, swarmLineupMaxWidth)).FillHeight().Shrink(0).
				BorderWidth(0, 1, 0, 0).BorderColor(k.Divider).Children(func() { a.swarmOverviewBody(c, p, v, board) })
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() { a.swarmMessagesBody(c, p, v, board, false) })
		})
		return
	}
	swarmTabBar(c, v, max(board.Total, len(board.Messages)))
	if v.tab == swarmTabMessages {
		a.swarmMessagesBody(c, p, v, board, true)
		return
	}
	a.swarmOverviewBody(c, p, v, board)
}

func swarmTabBar(c *ui.Context, v *swarmView, msgCount int) {
	ui.Box(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Shrink(0).Children(func() {
		widget.TabBar(c, v.tab, []widget.TabItem{
			{Key: "overview", Label: locales.SwarmTabOverview()},
			{Key: "messages", Label: locales.SwarmTabMessages(), Count: msgCount},
		}, func(i int) { v.tab = i })
	})
}

func swarmBoardNotices(c *ui.Context, v *swarmView, board chat.SwarmBoard) {
	lang := c.Locale()
	if v.watchFailed != "" {
		boardNoticeBox(c, locales.SwarmWatchFailed(v.watchFailed), widget.Failure)
	}
	if notice := board.RemoteNotice(lang); notice != "" {
		boardNoticeBox(c, notice, widget.Caution)
	}
	if notice := board.ReadNotice(lang); notice != "" {
		boardNoticeBox(c, notice, widget.Failure)
	}
}

func (a *Page) swarmOverviewBody(c *ui.Context, p *chatPane, v *swarmView, board chat.SwarmBoard) {
	widget.Body(c, "swarm/overview", func() {
		swarmBoardNotices(c, v, board)
		if !board.Loaded && v.watchFailed == "" {
			boardLoadingGroup(c)
			return
		}
		if board.RemoteUnsupported && len(board.Members) == 0 {
			return
		}
		a.swarmAlertsCard(c, p, board)
		a.swarmLineup(c, p, v, v.lineup(board, c.Locale()))
	})
}

func (a *Page) swarmAlertsCard(c *ui.Context, p *chatPane, board chat.SwarmBoard) {
	if len(board.Alerts) == 0 {
		return
	}
	lang := c.Locale()
	items := make([]boardAlertItem, 0, len(board.Alerts))
	for _, alert := range board.Alerts {
		items = append(items, boardAlertItem{
			key:      cmp.Or(alert.ID, alert.Member+"-"+alert.Kind),
			text:     board.AlertText(alert.SwarmAlert, lang),
			severity: alert.Severity,
			targetID: alert.ConversationID,
		})
	}
	boardAlertsCard(c, "alert/", items, func(convID string) { a.openSubagent(p, convID) })
}

// swarmLineup 是成员与分工：协调者和整队的目标在最上面，其余按计划里的分组一组一张卡，已结束的收在最后。
func (a *Page) swarmLineup(c *ui.Context, p *chatPane, v *swarmView, lineup chat.SwarmLineup) {
	if lineup.Coordinator == nil && len(lineup.Groups) == 0 {
		widget.Group(c, "", "", func(l *widget.List) { l.Message(locales.SwarmMembersEmpty()) })
		return
	}
	if lineup.Coordinator != nil || lineup.Goal != "" {
		swarmCoordinatorCard(c, lineup)
	}
	for i, g := range lineup.Groups {
		ui.Column(c.Key("group/" + strconv.Itoa(i))).FillWidth().Children(func() { a.swarmGroup(c, p, v, g) })
	}
}

func (a *Page) swarmGroup(c *ui.Context, p *chatPane, v *swarmView, g chat.SwarmGroup) {
	if g.Collapsed {
		swarmGroupToggle(c, g.Title, &v.endedOpen)
		if !v.endedOpen {
			return
		}
	} else if g.Title != "" {
		ui.Row(c).FillWidth().Padding(8, 16, 8, 32).Children(func() { widget.SectionHeading(c, g.Title) })
	}
	widget.Card(c, func(l *widget.List) {
		for _, m := range g.Members {
			a.swarmMemberRow(l, p, m, g.Collapsed)
		}
	}).Margin(0, 16, 8, 16)
}

func swarmCoordinatorCard(c *ui.Context, lineup chat.SwarmLineup) {
	k := widget.Of(c)
	widget.CardSurface(k).Paint(ui.Column(c.Key("coordinator"))).Margin(4, 16, 8, 16).Padding(12, 16).Gap(10).Children(func() {
		if m := lineup.Coordinator; m != nil {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				crewAvatar(c, m.SwarmCrewMember, 32, k.Card)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					swarmNameLine(c, m.SwarmCrewMember, widget.SizeBodyM, k.Text)
					if lineup.Assigned != "" {
						ui.Text(c, lineup.Assigned).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…")
					}
					crewActivity(c, m.SwarmCrewMember, widget.SizeBodyS)
				})
			})
		}
		if lineup.Goal != "" {
			ui.Text(c, lineup.Goal).FontSize(widget.SizeBodyS).LineHeight(1.45).TextColor(k.Text).Selectable()
		}
	})
}

// swarmGroupToggle 是收着的一组的标题，点了展开收起。
func swarmGroupToggle(c *ui.Context, title string, open *bool) {
	b := widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(c, ui.ButtonBase(c.Key("toggle")).Label(title).Expanded(*open).Cursor(ui.CursorPointer))
	b.Margin(4, 20).Padding(0, 8, 0, 12).MinHeight(32).AlignItems(ui.Center).Children(func() {
		widget.SectionHeading(c, title).Grow(1)
		widget.FoldChevron(c, *open, 16)
	})
	b.OnClick(func() { *open = !*open })
}

// swarmNameLine 是名字和它旁边的身份，出错的写在行尾。
func swarmNameLine(c *ui.Context, m chat.SwarmCrewMember, size float32, ink ui.Color) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, m.Name).FontSize(size).FontWeight(widget.Medium).TextColor(ink).SingleLine().Ellipsis("…").MaxWidthPercent(60).Shrink(0)
		ui.Text(c, m.Identity).FontSize(widget.SizeBodyXS).TextColor(widget.Of(c).Tertiary).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		crewAlert(c, m)
	})
}

// swarmMemberRow 是一个成员：头像、名字和身份、计划里给它的任务、正在做的；点了看它的完整步骤。
func (a *Page) swarmMemberRow(l *widget.List, p *chatPane, m chat.SwarmLineupMember, ended bool) {
	c := l.Context()
	k := widget.Of(c)
	var onClick func()
	if m.ID != "" {
		onClick = func() { a.openSubagent(p, m.ID) }
	}
	ink := k.Text
	if ended {
		ink = k.EndedText
	}
	l.CustomRow("member/"+m.Name, m.Name, 12, onClick, func() {
		crewAvatar(c, m.SwarmCrewMember, 32, k.Card)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			swarmNameLine(c, m.SwarmCrewMember, widget.SizeBodyM, ink)
			if m.Task != "" {
				ui.Text(c, m.Task).FontSize(widget.SizeBodyS).TextColor(k.Secondary).MaxLines(2).Ellipsis("…")
			}
			crewActivity(c, m.SwarmCrewMember, widget.SizeBodyS)
		})
		if m.ID != "" {
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Margin(0, -4, 0, -4).Shrink(0)
		}
	})
}
