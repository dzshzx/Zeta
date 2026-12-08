package chatpage

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

const swarmHighlightDuration = 2 * time.Second

// swarmMessagesBody 是看板的「消息板」页：顶部成员/频道筛选与跟随最新开关，中间可虚拟滚动的帖子卡片流，
// 底部自然预留后续发帖输入区的挂载位。
func (a *Page) swarmMessagesBody(c *ui.Context, p *chatPane, v *swarmView, board chat.SwarmBoard) {
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Shrink(0).Children(func() {
			swarmBoardNotices(c, v, board)
			if v.earlierError != "" {
				ui.Column(c).FillWidth().Padding(0, 16, 6, 16).Children(func() {
					widget.Notice(c, locales.SwarmLoadEarlierFailed(v.earlierError), widget.Failure)
				})
			}
			if v.locateError != "" {
				ui.Column(c).FillWidth().Padding(0, 16, 6, 16).Children(func() {
					widget.Notice(c, v.locateError, widget.Info)
				})
			}
			if !board.RemoteUnsupported || len(board.Messages) > 0 {
				swarmFilterBar(c, v, board)
			}
		})

		if !board.Loaded && v.watchFailed == "" {
			widget.Body(c, "swarm/msg-loading", func() {
				widget.Group(c, "", "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
			})
			return
		}
		if board.RemoteUnsupported && len(board.Messages) == 0 {
			return
		}
		a.swarmMessagesStream(c, p, v, board)
	})
}

func swarmFilterBar(c *ui.Context, v *swarmView, board chat.SwarmBoard) {
	k := widget.Of(c)
	members, channels := v.filterMeta(board)

	ui.Column(c).FillWidth().Padding(10, 16, 6, 16).Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				swarmFilterChip(c, locales.SwarmFilterAll(), v.filterMember == "", func() { v.setFilter("", v.filterChannel) })
				for _, name := range members {
					selected := strings.EqualFold(v.filterMember, name)
					memberName := name
					swarmFilterChip(c, memberName, selected, func() { v.setFilter(memberName, v.filterChannel) })
				}
			})
			prevFollow := v.followLatest
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, locales.SwarmFollowLatest()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
				widget.Switch(c, &v.followLatest).Label(locales.SwarmFollowLatest())
			})
			if v.followLatest != prevFollow {
				v.setFollowLatest(v.followLatest)
			}
		})
		if len(channels) > 0 {
			swarmChannelFilterRow(c, v, channels)
		}
	})
}

func swarmChannelFilterRow(c *ui.Context, v *swarmView, channels []string) {
	ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
		swarmFilterChip(c, locales.SwarmChannelAll(), v.filterChannel == "", func() { v.setFilter(v.filterMember, "") })
		swarmFilterChip(c, "#main", strings.EqualFold(v.filterChannel, "main"), func() { v.setFilter(v.filterMember, "main") })
		for _, ch := range channels {
			chName := ch
			swarmFilterChip(c, "#"+chName, strings.EqualFold(v.filterChannel, chName), func() { v.setFilter(v.filterMember, chName) })
		}
	})
}

func swarmFilterChip(c *ui.Context, label string, selected bool, onClick func()) {
	widget.FilterChip(c.Key("chip/"+label), label, selected).OnClick(onClick)
}

// setFilter 换成员/频道筛选，同时清掉定位提示和待滚动的目标：目标可能已不在新列表里，留着的话之后哪次推送把它带回来，列表会突然跳过去。
func (v *swarmView) setFilter(member, channel string) {
	v.filterMember, v.filterChannel = member, channel
	v.locateError = ""
	v.pendingScrollSeq = 0
	v.locate.Cancel()
}

func (v *swarmView) setFollowLatest(on bool) {
	v.followLatest = on
	v.msgList.FollowEnd = on
	if on {
		// 跟随最新优先于尚未完成的 #序号 定位。
		v.pendingScrollSeq = 0
		v.locate.Cancel()
		v.scrollPending = true
		v.msgList.ScrollToEnd()
	} else {
		v.scrollPending = false
	}
}

func (v *swarmView) filterMeta(board chat.SwarmBoard) (members, channels []string) {
	if board.Rev > 0 && v.cachedMetaRev == board.Rev {
		return v.cachedMembers, v.cachedChannels
	}
	members = swarmFilterMemberNames(board.Members)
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

func swarmFilterMemberNames(members []chat.SwarmBoardMember) []string {
	// 协调者排在最前，便于快速筛选；随后是其他未终止成员、已终止成员，按名字不区分大小写排序。
	ordered := slices.Clone(members)
	slices.SortStableFunc(ordered, func(a, b chat.SwarmBoardMember) int {
		aCoord := strings.EqualFold(strings.TrimSpace(a.Role), "coordinator")
		bCoord := strings.EqualFold(strings.TrimSpace(b.Role), "coordinator")
		if aCoord != bCoord {
			if aCoord {
				return -1
			}
			return 1
		}
		if a.Terminated != b.Terminated {
			if !a.Terminated {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	names := make([]string, 0, len(ordered))
	for _, m := range ordered {
		names = append(names, m.Name)
	}
	return names
}

func filterSwarmBoardMessages(board chat.SwarmBoard, member, channel string) []chat.SwarmBoardMessage {
	msgs := board.FilterMessages(member)
	return chat.FilterSwarmMessagesByChannel(msgs, channel)
}

func (a *Page) swarmMessagesStream(c *ui.Context, p *chatPane, v *swarmView, board chat.SwarmBoard) {
	msgs := v.filteredMessages(board)
	if v.pendingScrollSeq > 0 {
		if idx := chat.FindSwarmSeq(msgs, v.pendingScrollSeq); idx >= 0 {
			v.msgList.ScrollTo(idx, ui.Center)
			v.pendingScrollSeq = 0
		}
	}
	v.msgList.FollowEnd = v.followLatest
	v.msgList.Key = func(row int) any {
		if row >= 0 && row < len(msgs) {
			return msgs[row].Seq
		}
		return row
	}

	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		list := ui.List(c.Key("swarm/messages"), &v.msgList, len(msgs), func(row int) {
			ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Children(func() {
				if row == 0 && board.Omitted > 0 {
					a.swarmLoadEarlierButton(c, p, v, board.Omitted)
				}
				a.swarmMessageSegment(c, p, v, msgs[row], row == 0, row == len(msgs)-1)
			})
		})
		list.Children(func() {
			if len(msgs) == 0 {
				ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Children(func() {
					if board.Omitted > 0 {
						a.swarmLoadEarlierButton(c, p, v, board.Omitted)
					}
					emptyText := locales.SwarmMessagesEmpty()
					if v.filterMember != "" || v.filterChannel != "" {
						emptyText = locales.SwarmMessagesFilteredEmpty()
					}
					widget.Group(c, "", "", func(l *widget.List) { l.Message(emptyText) })
				})
			}
		})
		list.Grow(1).MinHeight(0).Padding(4, 0, 24, 0).Label(locales.SwarmMessagesListLabel())
		syncSwarmFollowState(v, len(msgs))
		swarmBackToLatestOverlay(c, v, len(msgs))
	})
}

func syncSwarmFollowState(v *swarmView, rows int) {
	if rows == 0 {
		return
	}
	first, last := v.msgList.Visible()
	if last < first {
		return
	}
	if v.msgList.AtEnd() {
		v.scrollPending = false
		return
	}
	if v.followLatest && !v.scrollPending {
		v.followLatest = false
		v.msgList.FollowEnd = false
	}
}

func swarmBackToLatestOverlay(c *ui.Context, v *swarmView, rows int) {
	if rows == 0 || v.followLatest {
		return
	}
	first, last := v.msgList.Visible()
	if last < first || v.msgList.AtEnd() {
		return
	}
	ui.Row(c.Key("swarm-back-to-latest")).Absolute().Left(0).Right(0).Bottom(12).Justify(ui.Center).PassThrough().
		Children(func() {
			widget.FloatingButton(c, widget.IconArrowDown, locales.SwarmBackToLatest()).OnClick(func() { v.setFollowLatest(true) })
		})
}

func (a *Page) swarmLoadEarlierButton(c *ui.Context, p *chatPane, v *swarmView, omitted int) {
	k := widget.Of(c)
	ui.Row(c.Key("swarm-earlier")).FillWidth().Padding(4, 16, 10, 16).Justify(ui.Center).Children(func() {
		if v.loadingEarlier {
			ui.Row(c).Padding(4, 10).Gap(6).AlignItems(ui.Center).Children(func() {
				widget.Spinner(c).Size(widget.SpinnerXS, widget.SpinnerXS)
				ui.Text(c, locales.SwarmLoadingEarlier()).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine()
			})
			return
		}
		widget.TextButton(c, locales.SwarmLoadEarlier(omitted)).OnClick(func() { a.loadSwarmEarlier(p, v) })
	})
}

func (a *Page) swarmMessageSegment(c *ui.Context, p *chatPane, v *swarmView, m chat.SwarmBoardMessage, first, last bool) {
	k := widget.Of(c)
	fill := k.Card
	if m.Seq > 0 && m.Seq == v.highlightSeq && a.now().Before(v.highlightUntil) {
		alpha := float32(0.12)
		if k.Dark {
			alpha = 0.20
		}
		fill = k.PrimaryText.Alpha(alpha)
	}
	var seg ui.Element
	switch {
	case first && last:
		seg = widget.Surface{Shape: widget.ShapeCard, Fill: fill, Edge: k.Divider}.
			Paint(ui.Column(c.Key(m.Seq))).Margin(0, 16).Clip()
	case first, last:
		var rTop, rBottom float32
		if first {
			rTop = widget.RadiusCard
		}
		if last {
			rBottom = widget.RadiusCard
		}
		seg = widget.Surface{
			Shape:      widget.Shape{Radii: [4]float32{rTop, rTop, rBottom, rBottom}},
			Fill:       fill,
			Edge:       k.Divider,
			OpenTop:    !first,
			OpenBottom: !last,
		}.Paint(ui.Column(c.Key(m.Seq))).Margin(0, 16).Clip()
	default:
		seg = ui.Column(c.Key(m.Seq)).Margin(0, 16).Background(fill).
			BorderWidth(0, 1, 0, 1).BorderColor(k.Divider).Clip()
	}
	seg.Children(func() {
		if !first {
			ui.Box(c).Height(1).Margin(0, 16).Background(k.Divider)
		}
		ui.Column(c).FillWidth().Padding(12, 16).Gap(6).Children(func() {
			swarmMessageHeader(c, m)
			a.swarmMessageBody(c, p, v, m)
		})
	})
}

func swarmMessageHeader(c *ui.Context, m chat.SwarmBoardMessage) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, m.Agent).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine()
			if to := swarmMessageRecipients(m); to != "" {
				ui.Text(c, "→ "+to).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			}
			if strings.EqualFold(strings.TrimSpace(m.Kind), "brief") {
				widget.Tag(c, locales.SwarmKindBrief(), widget.StatusNeutral)
			}
			if ch := strings.TrimSpace(m.Channel); ch != "" && !strings.EqualFold(ch, "main") {
				widget.Tag(c, "#"+ch, widget.StatusRunning)
			}
		})
		seqLabel := "#" + strconv.Itoa(m.Seq)
		if t := strings.TrimSpace(m.ShortTime); t != "" {
			seqLabel += " · " + t
		}
		ui.Text(c, seqLabel).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Tertiary).SingleLine().Shrink(0)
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

func (a *Page) swarmMessageBody(c *ui.Context, p *chatPane, v *swarmView, m chat.SwarmBoardMessage) {
	k := widget.Of(c)
	tokens := m.Tokens
	if len(tokens) == 0 {
		text := m.Text
		if text == "" && m.Control != nil {
			text = strings.TrimSpace(m.Control.Op + " #" + m.Control.Channel)
		}
		ui.Text(c, text).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Text).FillWidth().Selectable()
		return
	}
	if len(tokens) == 1 && tokens[0].Kind == chat.SwarmTokenPlain {
		ui.Text(c, tokens[0].Text).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Text).FillWidth().Selectable()
		return
	}
	ui.RichText(c).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Text).FillWidth().Children(func() {
		for i, tok := range tokens {
			switch tok.Kind {
			case chat.SwarmTokenInlineCode:
				ui.Text(c.Key(i), tok.Text).Font(widget.Mono).FontSize(widget.SizeBodyXS).Background(k.CodeEdge)
			case chat.SwarmTokenMention:
				ui.Text(c.Key(i), tok.Text).TextColor(k.PrimaryText).FontWeight(widget.Medium)
			case chat.SwarmTokenSeqRef:
				seq := tok.Seq
				ref := ui.Text(c.Key(i), tok.Text).
					TextColor(k.PrimaryText).
					FontWeight(widget.Medium).
					Background(k.PrimaryText.Alpha(0.12)).
					Cursor(ui.CursorPointer).
					Role(ui.RoleButton).
					Label(locales.SwarmJumpToSeq(seq)).
					Tooltip(locales.SwarmJumpToSeq(seq))
				ref.OnClick(func() { a.locateSwarmSeq(p, v, seq) })
			default:
				ui.Text(c.Key(i), tok.Text)
			}
		}
	})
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
			v.setFollowLatest(false)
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
