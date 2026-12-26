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
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	swarmTabOverview = iota
	swarmTabMessages
)

type swarmView struct {
	tab                 int
	dashboard           bool
	dash                *swarmDashSession
	watchFailed         string
	endedOpen           bool // 「已结束」那组展开着
	filterMember        string
	filterChannel       string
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

func (v *swarmView) closeDashboard() {
	if v == nil || v.dash == nil {
		return
	}
	v.dash.close()
	v.dash = nil
}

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

func (a *Page) swarmEntryCard(p *chatPane, swarm *coreapi.SwarmState) {
	c := ui.Current()
	title := cmp.Or(swarmStateTitle(swarm), locales.TasksSwarmTitle())
	summary := swarmEntrySummary(swarm, c.Locale())
	widget.Group(locales.TasksSwarmTitle(), "", func(l *widget.List) {
		row := widget.Row{
			Key:     "swarm-entry",
			Title:   title,
			Summary: summary,
			Arrow:   true,
			OnClick: func() { a.openSwarm(p) },
		}
		if swarm.AlertCount > 0 {
			row.End = func() {
				widget.Badge(locales.SwarmAlertCount(swarm.AlertCount), widget.StatusWarning)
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

func (a *Page) swarmPage(p *chatPane, v *swarmView) {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
	board := func() chat.SwarmBoard {
		if p.src.Conv != nil {
			return p.src.Conv.SwarmBoard()
		}
		return chat.SwarmBoard{}
	}
	ui.DynamicOn(viewstate.Changes(), func(uint64) {
		b := board()
		head := b
		if !head.Loaded && p.state.Swarm != nil {
			head = chat.SwarmBoardFromState(p.state.Swarm)
		}
		title := cmp.Or(strings.TrimSpace(b.Title), swarmStateTitle(p.state.Swarm), locales.TasksSwarmTitle())
		var right func()
		if !head.RemoteUnsupported || v.dashboard {
			right = func() {
				label := locales.SwarmModeDashboard()
				if v.dashboard {
					label = locales.SwarmModeNative()
				}
				widget.SmallButton(label).OnClick(viewstate.Action(func() {
					v.dashboard = !v.dashboard
					if !v.dashboard {
						v.closeDashboard()
					}
				}))
			}
		}
		if !v.dashboard && a.chatPageWidth() >= swarmSplitMinWidth {
			widget.WideHeaderSubtitle(title, head.Subtitle(c.Locale()), func() { a.back(p) }, right)
		} else {
			widget.HeaderSubtitle(title, head.Subtitle(c.Locale()), func() { a.back(p) }, right)
		}
		if v.highlightSeq > 0 {
			seq := v.highlightSeq
			left := v.highlightUntil.Sub(a.now())
			if left <= 0 {
				v.highlightSeq = 0
			} else {
				ui.OnCleanup(c.After(left, viewstate.Action(func() {
					if v.highlightSeq == seq {
						v.highlightSeq = 0
					}
				})))
			}
		}
	})
	k := widget.Of()
	ui.DynamicOn(viewstate.Bind(func() bool { return v.dashboard }), func(showDash bool) {
		if showDash {
			a.swarmDashboardBody(p, v, board)
			return
		}
		ui.DynamicOn(viewstate.Bind(func() bool { return a.chatPageWidth() >= swarmSplitMinWidth }), func(split bool) {
			if split {
				ui.Divider().Style(style.NoShrink(true))
				ui.Row().Key("swarm-split").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
					ui.Column().Style(style.Width(viewstate.Bind(func() style.Length { return style.Px(min(a.chatPageWidth()*0.43, swarmLineupMaxWidth)) })), style.Height(style.Fill), style.NoShrink(true), style.BorderColor(k.Divider), style.BorderWidth(0, 1, 0, 0)).Children(func() { a.swarmOverviewBody(p, v, board) })
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() { a.swarmMessagesBody(p, v, board, false) })
				})
				return
			}
			type tabs struct{ active, count int }
			ui.DynamicOn(viewstate.Bind(func() tabs {
				b := board()
				return tabs{v.tab, max(b.Total, len(b.Messages))}
			}), func(t tabs) { swarmTabBar(v, t.count) })
			ui.DynamicOn(viewstate.Bind(func() int { return v.tab }), func(tab int) {
				if tab == swarmTabMessages {
					a.swarmMessagesBody(p, v, board, true)
				} else {
					a.swarmOverviewBody(p, v, board)
				}
			})
		})
	})
}

func swarmTabBar(v *swarmView, msgCount int) {
	widget.PageColumn().Style(style.NoShrink(true)).Children(func() {
		widget.TabBar(v.tab, []widget.TabItem{
			{Key: "overview", Label: locales.SwarmTabOverview()},
			{Key: "messages", Label: locales.SwarmTabMessages(), Count: msgCount},
		}, func(i int) { v.tab = i })
	})
}

func swarmBoardNotices(v *swarmView, board chat.SwarmBoard) {
	c := ui.Current()
	lang := c.Locale()
	if v.watchFailed != "" {
		boardNoticeBox(locales.SwarmWatchFailed(v.watchFailed), widget.Failure)
	}
	if notice := board.RemoteNotice(lang); notice != "" {
		boardNoticeBox(notice, widget.Caution)
	}
	if notice := board.ReadNotice(lang); notice != "" {
		boardNoticeBox(notice, widget.Failure)
	}
}

func (a *Page) swarmOverviewBody(p *chatPane, v *swarmView, current func() chat.SwarmBoard) {
	c := ui.Current()
	widget.Body("swarm/overview", func() {
		ui.DynamicOn(viewstate.Changes(), func(uint64) {
			board := current()
			swarmBoardNotices(v, board)
			if !board.Loaded && v.watchFailed == "" {
				boardLoadingGroup()
				return
			}
			if board.RemoteUnsupported && len(board.Members) == 0 {
				return
			}
			a.swarmAlertsCard(p, board)
			a.swarmLineup(p, v, v.lineup(board, c.Locale()))
		})
	})
}

func (a *Page) swarmAlertsCard(p *chatPane, board chat.SwarmBoard) {
	c := ui.Current()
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
	boardAlertsCard("alert/", items, func(convID string) { a.openSubagent(p, convID) })
}

func (a *Page) swarmLineup(p *chatPane, v *swarmView, lineup chat.SwarmLineup) {
	if lineup.Coordinator == nil && len(lineup.Groups) == 0 {
		widget.Group("", "", func(l *widget.List) { l.Message(locales.SwarmMembersEmpty()) })
		return
	}
	if lineup.Coordinator != nil || lineup.Goal != "" {
		swarmCoordinatorCard(lineup)
	}
	for i, g := range lineup.Groups {
		ui.Column().Key("group/" + strconv.Itoa(i)).Style(style.Width(style.Fill)).Children(func() { a.swarmGroup(p, v, g) })
	}
}

func (a *Page) swarmGroup(p *chatPane, v *swarmView, g chat.SwarmGroup) {
	if g.Collapsed {
		swarmGroupToggle(g.Title, &v.endedOpen)
		if !v.endedOpen {
			return
		}
	} else if g.Title != "" {
		ui.Row().Style(style.Width(style.Fill), style.Padding(8, 16, 8, 32)).Children(func() { widget.SectionHeading(g.Title) })
	}
	widget.Card(func(l *widget.List) {
		for _, m := range g.Members {
			a.swarmMemberRow(l, p, m, g.Collapsed)
		}
	}).Style(style.Margin(0, 16, 8, 16))
}

func swarmCoordinatorCard(lineup chat.SwarmLineup) {
	k := widget.Of()
	widget.CardSurface(k).Paint(ui.Column().Key("coordinator")).Style(style.Margin(4, 16, 8, 16), style.Padding(12, 16), style.Gap(10)).Children(func() {
		if m := lineup.Coordinator; m != nil {
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
				crewAvatar(m.SwarmCrewMember, 32, k.Card)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					swarmNameLine(m.SwarmCrewMember, widget.SizeBodyM, k.Text)
					if lineup.Assigned != "" {
						ui.Text(lineup.Assigned).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
					}
					crewActivity(m.SwarmCrewMember, widget.SizeBodyS)
				})
			})
		}
		if lineup.Goal != "" {
			ui.Text(lineup.Goal).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.45), style.TextColor(k.Text)).Selectable()
		}
	})
}

func swarmGroupToggle(title string, open *bool) {
	boardFoldHeader(title, *open, func() { *open = !*open }).Style(style.MinHeight(32), style.Align(style.Center)).Children(func() {
		widget.SectionHeading(title).Style(style.Grow(1))
		widget.FoldChevron(viewstate.Bind(func() bool { return *open }), 16)
	})
}

func swarmNameLine(m chat.SwarmCrewMember, size float32, ink style.Color) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text(m.Name).Style(style.FontSize(size), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(ink), style.SingleLine(true), style.Ellipsis("…"), style.MaxWidth(style.Percent(60)), style.NoShrink(true))
		widget.RowLabel(m.Identity, widget.SizeBodyXS, widget.Of().Tertiary)
		crewAlert(m)
	})
}

func (a *Page) swarmMemberRow(l *widget.List, p *chatPane, m chat.SwarmLineupMember, ended bool) {
	k := widget.Of()
	var onClick func()
	if m.ID != "" {
		onClick = func() { a.openSubagent(p, m.ID) }
	}
	ink := k.Text
	if ended {
		ink = k.EndedText
	}
	l.CustomRow("member/"+m.Name, m.Name, 12, onClick, func() {
		crewAvatar(m.SwarmCrewMember, 32, k.Card)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			swarmNameLine(m.SwarmCrewMember, widget.SizeBodyM, ink)
			if m.Task != "" {
				ui.Text(m.Task).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary), style.MaxLines(2), style.Ellipsis("…"))
			}
			crewActivity(m.SwarmCrewMember, widget.SizeBodyS)
		})
		if m.ID != "" {
			ui.Icon(widget.IconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.Margin(0, -4, 0, -4), style.NoShrink(true))
		}
	})
}
