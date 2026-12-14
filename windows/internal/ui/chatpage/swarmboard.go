package chatpage

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const swarmHighlightDuration = 2 * time.Second

func (a *Page) swarmMessagesBody(p *chatPane, v *swarmView, current func() chat.SwarmBoard, notices bool) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(widget.PageWidth), s.AlignSelf(s.Center), s.NoShrink(true)).Children(func() {
			ui.DynamicOn(viewstate.Changes(), func(uint64) {
				board := current()
				if notices {
					swarmBoardNotices(v, board)
				}
				if v.earlierError != "" {
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 6, 16)).Children(func() {
						widget.Notice(locales.SwarmLoadEarlierFailed(v.earlierError), widget.Failure)
					})
				}
				if v.locateError != "" {
					ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 6, 16)).Children(func() {
						widget.Notice(v.locateError, widget.Info)
					})
				}
				if !board.RemoteUnsupported || len(board.Messages) > 0 {
					swarmFilterBar(v, board)
				}
			})
		})

		ui.DynamicOn(viewstate.Bind(func() int {
			b := current()
			if !b.Loaded && v.watchFailed == "" {
				return 0
			}
			if b.RemoteUnsupported && len(b.Messages) == 0 {
				return 1
			}
			return 2
		}), func(mode int) {
			if mode == 0 {
				widget.Body("swarm/msg-loading", func() {
					boardLoadingGroup()
				})
				return
			}
			if mode == 1 {
				return
			}
			a.swarmMessagesStream(p, v, current)
		})
	})
}

func swarmFilterBar(v *swarmView, board chat.SwarmBoard) {
	members, channels := v.filterMeta(board)
	if board.Loaded {
		v.reconcileChannelFilter(channels)
	}

	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16, 6, 16), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			swarmFilterChip(locales.SwarmFilterAll(), v.filterMember == "", func() { v.setFilter("", v.filterChannel) })
			for _, name := range members {
				swarmFilterChip(name, strings.EqualFold(v.filterMember, name), func() { v.setFilter(name, v.filterChannel) })
			}
		})
		if len(channels) > 0 {
			swarmChannelFilterRow(v, channels)
		}
	})
}

func swarmChannelFilterRow(v *swarmView, channels []string) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
		swarmFilterChip(locales.SwarmChannelAll(), v.filterChannel == "", func() { v.setFilter(v.filterMember, "") })
		swarmFilterChip("#main", strings.EqualFold(v.filterChannel, "main"), func() { v.setFilter(v.filterMember, "main") })
		for _, ch := range channels {
			chName := ch
			swarmFilterChip("#"+chName, strings.EqualFold(v.filterChannel, chName), func() { v.setFilter(v.filterMember, chName) })
		}
	})
}

func swarmFilterChip(label string, selected bool, onClick func()) {
	widget.FilterChip(label, selected).Key("chip/" + label).OnClick(viewstate.Action(onClick))
}

func (v *swarmView) setFilter(member, channel string) {
	v.filterMember, v.filterChannel = member, channel
	v.locateError = ""
	v.pendingScrollSeq = 0
	v.locate.Cancel()
}

func (v *swarmView) lineup(board chat.SwarmBoard, lang string) chat.SwarmLineup {
	if board.Rev > 0 && v.cachedLineupRev == board.Rev && v.cachedLineupLang == lang {
		return v.cachedLineup
	}
	v.cachedLineupRev, v.cachedLineupLang, v.cachedLineup = board.Rev, lang, board.Lineup(lang)
	return v.cachedLineup
}

func (v *swarmView) filterMeta(board chat.SwarmBoard) (members, channels []string) {
	if board.Rev > 0 && v.cachedMetaRev == board.Rev {
		return v.cachedMembers, v.cachedChannels
	}
	members = board.FilterChoices()
	visible := board.VisibleChannels()
	channels = make([]string, 0, len(visible))
	for _, ch := range visible {
		channels = append(channels, strings.TrimSpace(ch.Name))
	}
	if board.Rev > 0 {
		v.cachedMetaRev = board.Rev
		v.cachedMembers = members
		v.cachedChannels = channels
	}
	return members, channels
}

func (v *swarmView) reconcileChannelFilter(channels []string) {
	cur := strings.TrimSpace(v.filterChannel)
	if cur == "" {
		return
	}
	if len(channels) == 0 {
		v.setFilter(v.filterMember, "")
		return
	}
	if strings.EqualFold(cur, "main") {
		return
	}
	for _, ch := range channels {
		if strings.EqualFold(cur, ch) {
			return
		}
	}
	v.setFilter(v.filterMember, "")
}

func (v *swarmView) filteredMessages(board chat.SwarmBoard) []chat.SwarmBoardMessage {
	if board.Rev > 0 && v.cachedFilterRev == board.Rev &&
		v.cachedFilterMember == v.filterMember &&
		v.cachedFilterChannel == v.filterChannel {
		return v.cachedFiltered
	}
	msgs := filterSwarmBoardMessages(board, v.filterMember, v.filterChannel)
	if board.Rev > 0 {
		v.cachedFilterRev = board.Rev
		v.cachedFilterMember = v.filterMember
		v.cachedFilterChannel = v.filterChannel
		v.cachedFiltered = msgs
	}
	return msgs
}

func filterSwarmBoardMessages(board chat.SwarmBoard, member, channel string) []chat.SwarmBoardMessage {
	msgs := board.FilterMessages(member)
	return chat.FilterSwarmMessagesByChannel(msgs, channel)
}

type swarmMessageRow struct {
	msg     chat.SwarmBoardMessage
	key     string
	index   int
	omitted int
}

func (a *Page) swarmMessagesStream(p *chatPane, v *swarmView, board func() chat.SwarmBoard) {
	// 同一版的消息共用当前筛选结果。列表由新到旧，序号就是可滚回的稳定标识。
	input := ui.NewMemo(viewstate.Bind(func() struct {
		rev             int
		member, channel string
	} {
		return struct {
			rev             int
			member, channel string
		}{board().Rev, v.filterMember, v.filterChannel}
	}))
	rows := ui.NewMemoFunc(func() []swarmMessageRow {
		input.Get()
		b := board()
		msgs := v.filteredMessages(b)
		out := make([]swarmMessageRow, len(msgs))
		for i, m := range msgs {
			key := strconv.Itoa(m.Seq)
			if m.Seq <= 0 {
				key = "unseq/" + strconv.Itoa(i)
			}
			row := swarmMessageRow{msg: m, key: key, index: i}
			if i == 0 {
				row.omitted = b.Omitted
			}
			out[len(msgs)-1-i] = row
		}
		return out
	}, nil)
	scroll := ui.NewScrollState()
	list := ui.List(rows, func(r swarmMessageRow) string { return r.key }, func(r swarmMessageRow, _ ui.ListRow) {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(widget.PageWidth), s.AlignSelf(s.Center)).Children(func() {
			ui.DynamicOn(viewstate.Bind(func() bool { return r.msg.Seq > 0 && r.msg.Seq == v.highlightSeq && a.now().Before(v.highlightUntil) }), func(bool) {
				a.swarmMessageCard(p, v, r.msg, r.index)
			})
			if r.omitted > 0 {
				ui.DynamicOn(viewstate.Bind(func() bool { return v.loadingEarlier }), func(bool) { a.swarmLoadEarlierButton(p, v, r.omitted) })
			}
		})
	})
	list.Key("swarm/messages")
	list.TrackScroll(scroll)
	list.KeepOffset(func() bool { return scroll.Y() == 0 })
	list.Style(s.Grow(1), s.MinHeight(0), s.Padding(4, 0, 24, 0)).Label(locales.SwarmMessagesListLabel())
	locate := func() {
		if v.pendingScrollSeq <= 0 {
			return
		}
		for i, r := range rows.Peek() {
			if r.msg.Seq == v.pendingScrollSeq {
				list.ScrollTo(i, s.Center)
				v.pendingScrollSeq = 0
				return
			}
		}
	}
	locate()
	ui.Watch(viewstate.Changes(), func(uint64, uint64) { locate() })
	list.Children(func() {
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(widget.PageWidth), s.AlignSelf(s.Center)).Children(func() {
				ui.DynamicOn(viewstate.Changes(), func(uint64) {
					emptyText := locales.SwarmMessagesEmpty()
					if v.filterMember != "" || v.filterChannel != "" {
						emptyText = locales.SwarmMessagesFilteredEmpty()
					}
					widget.Group("", "", func(l *widget.List) { l.Message(emptyText) })
					if omitted := board().Omitted; omitted > 0 {
						a.swarmLoadEarlierButton(p, v, omitted)
					}
				})
			})
		})
	})
}

func (a *Page) swarmLoadEarlierButton(p *chatPane, v *swarmView, omitted int) {
	k := widget.Of()
	ui.Row().Key("swarm-earlier").Style(s.Width(s.Fill), s.Padding(4, 16, 10, 16), s.Justify(s.Center)).Children(func() {
		if v.loadingEarlier {
			ui.Row().Style(s.Padding(4, 10), s.Gap(6), s.Align(s.Center)).Children(func() {
				widget.Spinner().Style(s.Width(widget.SpinnerXS), s.Height(widget.SpinnerXS))
				ui.Text(locales.SwarmLoadingEarlier()).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary), s.SingleLine(true))
			})
			return
		}
		widget.TextButton(locales.SwarmLoadEarlier(omitted)).OnClick(viewstate.Action(func() { a.loadSwarmEarlier(p, v) }))
	})
}

func (a *Page) swarmMessageCard(p *chatPane, v *swarmView, m chat.SwarmBoardMessage, i int) {
	k := widget.Of()
	surface := widget.CardSurface(k)
	if m.Seq > 0 && m.Seq == v.highlightSeq && a.now().Before(v.highlightUntil) {
		surface.Fill = widget.StatusFill(k, widget.StatusRunning)
	}
	key := strconv.Itoa(m.Seq)
	if m.Seq <= 0 {
		key = "unseq/" + strconv.Itoa(i)
	}
	surface.Paint(ui.Column().Key(key)).Style(s.Margin(0, 16, 8, 16), s.Padding(10, 14, 12, 14), s.Gap(4)).Children(func() {
		swarmMessageHeader(m)
		a.swarmMessageBody(p, v, m)
	})
}

func swarmMessageHeader(m chat.SwarmBoardMessage) {
	k := widget.Of()
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(m.Agent).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightItemTitle)), s.TextColor(k.Text), s.SingleLine(true))
			if to := swarmMessageRecipients(m); to != "" {
				ui.Text("→ "+to).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true))
			}
			if strings.EqualFold(strings.TrimSpace(m.Kind), "brief") {
				widget.Tag(locales.SwarmKindBrief(), widget.StatusNeutral)
			}
			if ch := strings.TrimSpace(m.Channel); ch != "" && !strings.EqualFold(ch, "main") {
				widget.Tag("#"+ch, widget.StatusRunning)
			}
		})
		seqLabel := "#" + strconv.Itoa(m.Seq)
		if t := strings.TrimSpace(m.ShortTime); t != "" {
			seqLabel += " · " + t
		}
		ui.Text(seqLabel).Style(s.FontSize(widget.SizeBodyXS), s.FontFeatures("tnum"), s.TextColor(k.Tertiary), s.SingleLine(true), s.NoShrink(true))
	})
}

func swarmMessageRecipients(m chat.SwarmBoardMessage) string {
	var parts []string
	if m.All {
		parts = append(parts, "@all")
	}
	for _, ch := range m.ChannelMentions {
		if ch != "" {
			parts = append(parts, "@#"+ch)
		}
	}
	for _, u := range m.Mentions {
		if u != "" {
			parts = append(parts, "@"+u)
		}
	}
	return strings.Join(parts, " ")
}

func (a *Page) swarmMessageBody(p *chatPane, v *swarmView, m chat.SwarmBoardMessage) {
	k := widget.Of()
	tokens := m.Tokens
	plain, isPlain := "", false
	switch {
	case len(tokens) == 0:
		plain = m.Text
		isPlain = true
	case len(tokens) == 1 && tokens[0].Kind == chat.SwarmTokenPlain:
		plain, isPlain = tokens[0].Text, true
	}
	if isPlain {
		ui.Box().Style(s.Width(s.Fill)).Selectable().Children(func() {
			ui.Text(plain).Style(s.FontSize(widget.SizeBodyS), s.LineHeight(1.5), s.TextColor(k.Text), s.Width(s.Fill))
		})
		return
	}
	ui.RichText(func() {
		for i, tok := range tokens {
			switch tok.Kind {
			case chat.SwarmTokenInlineCode:
				ui.Text(tok.Text).Key(i).Style(s.Font(widget.Mono), s.FontSize(widget.SizeBodyXS), widget.InlineBadge(k.CodeEdge))
			case chat.SwarmTokenMention:
				ui.Text(tok.Text).Key(i).Style(s.TextColor(k.PrimaryText), s.FontWeight(s.Weight(widget.WeightLabel)))
			case chat.SwarmTokenSeqRef:
				seq := tok.Seq
				jumpTip := locales.SwarmJumpToSeq(seq)
				ref := ui.Text(tok.Text).Key(i).Style(s.TextColor(k.PrimaryText), s.FontWeight(s.Weight(widget.WeightLabel)), widget.InlineBadge(widget.StatusFill(k, widget.StatusRunning)), s.Cursor(s.CursorPointer)).
					Role(ui.RoleButton).
					Label(jumpTip).
					Tooltip(jumpTip)
				ref.OnClick(viewstate.Action(func() { a.locateSwarmSeq(p, v, seq) }))
			default:
				ui.Text(tok.Text).Key(i)
			}
		}
	}).Style(s.FontSize(widget.SizeBodyS), s.LineHeight(1.5), s.TextColor(k.Text), s.Width(s.Fill))
}

func (a *Page) loadSwarmEarlier(p *chatPane, v *swarmView) {
	if v.loadingEarlier || p.src.Conv == nil {
		return
	}
	v.loadingEarlier, v.earlierError = true, ""
	done := func(err error) {
		v.loadingEarlier = false
		if err != nil {
			v.earlierError = err.Error()
		}
	}
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		_, err := conv.LoadSwarmEarlier(ctx, 0, 0, 0)
		return func() { done(err) }
	}, done)
}

func (a *Page) locateSwarmSeq(p *chatPane, v *swarmView, seq int) {
	if seq <= 0 || p.src.Conv == nil {
		return
	}
	ctx, current, release := v.locate.Begin()
	v.locateError = ""
	a.hub.RunOnConvThen(p.convID, func(hubCtx context.Context, conv *chat.Conversation) func() {
		defer release()
		callCtx, cancel := context.WithCancel(hubCtx)
		defer cancel()
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		res, err := conv.LocateSwarmSeq(callCtx, seq)
		return func() {
			if !current() {
				return
			}
			if err != nil {
				v.locateError = locales.SwarmLocateFailed(seq, err.Error())
				return
			}
			if !res.Found {
				v.locateError = locales.SwarmSeqNotFound(seq)
				return
			}
			// 若当前筛选条件把目标帖子藏起来了，先清掉筛选再定位，确保用户看得到目标帖子。
			shown := filterSwarmBoardMessages(res.Board, v.filterMember, v.filterChannel)
			if chat.FindSwarmSeq(shown, seq) < 0 {
				v.filterMember = ""
				v.filterChannel = ""
			}
			v.pendingScrollSeq = seq
			v.highlightSeq = seq
			v.highlightUntil = a.now().Add(swarmHighlightDuration)
		}
	}, func(err error) {
		release()
		if current() {
			v.locateError = locales.SwarmLocateFailed(seq, err.Error())
		}
	})
}
