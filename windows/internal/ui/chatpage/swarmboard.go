package chatpage

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/coreapi"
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
				widget.Group(c, "", "", func(l *widget.List) { l.Message(locales.CommonLoading()) })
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
	k := widget.Of(c)
	b := ui.ButtonBase(c.Key("chip/"+label)).Label(label).Radius(999).Padding(4, 12).Cursor(ui.CursorPointer)
	fill, ink := k.Chip, k.Secondary
	weight := 0
	if selected {
		fill, ink, weight = k.Primary, k.OnPrimary, widget.Medium
	} else if b.Hovered() {
		fill, ink = k.Hover, k.Text
	}
	b.Background(fill).Children(func() {
		ui.Text(c, label).FontSize(widget.SizeBodyXS).FontWeight(weight).TextColor(ink).SingleLine()
	})
	b.OnClick(onClick)
}

// setFilter 换成员/频道筛选，同时清掉定位提示和待滚动的目标：目标可能已不在新列表里，留着的话之后哪次推送把它带回来，列表会突然跳过去。
func (v *swarmView) setFilter(member, channel string) {
	v.filterMember, v.filterChannel = member, channel
	v.locateError = ""
	v.pendingScrollSeq = 0
}

func (v *swarmView) setFollowLatest(on bool) {
	v.followLatest = on
	v.msgList.FollowEnd = on
	if on {
		// 跟随最新优先于尚未完成的 #序号 定位。
		v.pendingScrollSeq = 0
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
	channels = swarmExtraChannels(board.Channels)
	if board.Rev > 0 {
		v.cachedMetaRev = board.Rev
		v.cachedMembers = members
		v.cachedChannels = channels
	}
	return members, channels
}

func (v *swarmView) filteredMessages(board chat.SwarmBoard) []coreapi.SwarmMessage {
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

const swarmTokenCacheLimit = 512

func (v *swarmView) tokensFor(board chat.SwarmBoard, seq int, text string, seqRefs []int) []swarmToken {
	if board.Rev <= 0 || seq <= 0 {
		return tokenizeSwarmText(text, seqRefs)
	}
	if v.tokenBoardID != board.ID || v.tokenBoardEpoch != board.BoardEpoch {
		clear(v.tokenCache)
		v.tokenBoardID = board.ID
		v.tokenBoardEpoch = board.BoardEpoch
	}
	if cached, ok := v.tokenCache[seq]; ok && cached.text == text && slices.Equal(cached.seqRefs, seqRefs) {
		return cached.tokens
	}
	tokens := tokenizeSwarmText(text, seqRefs)
	if v.tokenCache == nil {
		v.tokenCache = map[int]swarmTokenCacheEntry{}
	} else if len(v.tokenCache) >= swarmTokenCacheLimit {
		clear(v.tokenCache)
	}
	v.tokenCache[seq] = swarmTokenCacheEntry{text: text, seqRefs: seqRefs, tokens: tokens}
	return tokens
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
		aEnded := isSwarmEndedStatus(a.Status)
		bEnded := isSwarmEndedStatus(b.Status)
		if aEnded != bEnded {
			if !aEnded {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		if c := cmp.Compare(swarmStatusRank(a.Status), swarmStatusRank(b.Status)); c != 0 {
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

func swarmExtraChannels(channels []coreapi.SwarmChannel) []string {
	var out []string
	seen := map[string]bool{}
	for _, ch := range channels {
		name := strings.TrimSpace(ch.Name)
		if name == "" || strings.EqualFold(name, "main") {
			continue
		}
		low := strings.ToLower(name)
		if !seen[low] {
			seen[low] = true
			out = append(out, name)
		}
	}
	return out
}

func filterSwarmBoardMessages(board chat.SwarmBoard, member, channel string) []coreapi.SwarmMessage {
	memTarget := strings.TrimSpace(member)
	chTarget := strings.TrimSpace(channel)
	if memTarget == "" && chTarget == "" {
		return board.Messages
	}
	msgs := board.Messages
	if memTarget != "" {
		msgs = board.FilterMessages(memTarget)
	}
	if chTarget == "" {
		return msgs
	}
	out := make([]coreapi.SwarmMessage, 0, len(msgs))
	for _, m := range msgs {
		ch := strings.TrimSpace(m.Channel)
		if ch == "" {
			ch = "main"
		}
		if strings.EqualFold(ch, chTarget) {
			out = append(out, m)
		}
	}
	return out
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
				a.swarmMessageSegment(c, p, v, board, msgs[row], row == 0, row == len(msgs)-1)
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
	k := widget.Of(c)
	ui.Row(c.Key("swarm-back-to-latest")).Absolute().Left(0).Right(0).Bottom(12).Justify(ui.Center).PassThrough().
		Children(func() {
			b := widget.Surface{Shape: widget.Rounded(16, 2.5), Fill: k.Field, Edge: k.Edge}.
				Paint(ui.ButtonBase(c)).Height(32).Padding(0, 12).Gap(6).AlignItems(ui.Center).
				Label(locales.SwarmBackToLatest()).Cursor(ui.CursorPointer).Shadow(0, 2, 12, 0, composerShadow(k))
			b.Children(func() {
				ui.Icon(c, widget.IconArrowDown).Size(14, 14).TextColor(k.Text)
				ui.Text(c, locales.SwarmBackToLatest()).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine()
			})
			b.OnClick(func() { v.setFollowLatest(true) })
		})
}

func (a *Page) swarmLoadEarlierButton(c *ui.Context, p *chatPane, v *swarmView, omitted int) {
	k := widget.Of(c)
	ui.Row(c.Key("swarm-earlier")).FillWidth().Padding(4, 16, 10, 16).Justify(ui.Center).Children(func() {
		label := locales.SwarmLoadEarlier(omitted)
		if v.loadingEarlier {
			label = locales.SwarmLoadingEarlier()
		}
		b := ui.ButtonBase(c).Label(label).Radius(999).Padding(6, 16).Gap(6).AlignItems(ui.Center).
			Background(k.Card).Border(1, k.Divider).Cursor(ui.CursorPointer).Disabled(v.loadingEarlier)
		if !v.loadingEarlier && b.Hovered() {
			b.Background(k.Hover)
		}
		b.Children(func() {
			if v.loadingEarlier {
				widget.Spinner(c).Size(14, 14)
				ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
				return
			}
			ui.Text(c, label).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.PrimaryText).SingleLine()
		})
		b.OnClick(func() { a.loadSwarmEarlier(p, v) })
	})
}

func (a *Page) swarmMessageSegment(c *ui.Context, p *chatPane, v *swarmView, board chat.SwarmBoard, m coreapi.SwarmMessage, first, last bool) {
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
	if first && last {
		seg = widget.Surface{Shape: widget.ShapeCard, Fill: fill, Edge: k.Divider}.
			Paint(ui.Column(c.Key(m.Seq))).Margin(0, 16).Clip()
	} else {
		var topW, bottomW, rTop, rBottom float32
		if first {
			topW, rTop = 1, widget.ShapeCard.Radii[0]
		}
		if last {
			bottomW, rBottom = 1, widget.ShapeCard.Radii[2]
		}
		seg = ui.Column(c.Key(m.Seq)).Margin(0, 16).Background(fill).
			Radius(rTop, rTop, rBottom, rBottom).
			BorderWidth(topW, 1, bottomW, 1).BorderColor(k.Divider).Clip()
	}
	seg.Children(func() {
		if !first {
			ui.Box(c).Height(1).Margin(0, 16).Background(k.Divider)
		}
		ui.Column(c).FillWidth().Padding(12, 16).Gap(6).Children(func() {
			swarmMessageHeader(c, m)
			a.swarmMessageBody(c, p, v, board, m)
		})
	})
}

func swarmMessageHeader(c *ui.Context, m coreapi.SwarmMessage) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, m.Agent).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine()
			if to := swarmMessageRecipients(m); to != "" {
				ui.Text(c, "→ "+to).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			}
			if strings.EqualFold(strings.TrimSpace(m.Kind), "brief") {
				swarmTag(c, locales.SwarmKindBrief(), k.Secondary, k.Chip)
			}
			if ch := strings.TrimSpace(m.Channel); ch != "" && !strings.EqualFold(ch, "main") {
				swarmTag(c, "#"+ch, k.PrimaryText, k.PrimaryText.Alpha(0.10))
			}
		})
		seqLabel := "#" + strconv.Itoa(m.Seq)
		if t := strings.TrimSpace(m.Time); t != "" {
			seqLabel += " · " + t
		}
		ui.Text(c, seqLabel).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Tertiary).SingleLine().Shrink(0)
	})
}

func swarmTag(c *ui.Context, text string, ink, fill ui.Color) {
	ui.Row(c).Radius(4).Padding(1, 6).Background(fill).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(widget.SizeBodyXS).TextColor(ink).SingleLine()
	})
}

func swarmMessageRecipients(m coreapi.SwarmMessage) string {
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

func (a *Page) swarmMessageBody(c *ui.Context, p *chatPane, v *swarmView, board chat.SwarmBoard, m coreapi.SwarmMessage) {
	k := widget.Of(c)
	text := m.Text
	if text == "" && m.Control != nil {
		text = strings.TrimSpace(m.Control.Op + " #" + m.Control.Channel)
	}
	tokens := v.tokensFor(board, m.Seq, text, m.SeqRefs)
	if len(tokens) == 1 && tokens[0].kind == swarmTokPlain {
		ui.Text(c, text).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Text).FillWidth().Selectable()
		return
	}
	ui.RichText(c).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Text).FillWidth().Children(func() {
		for i, tok := range tokens {
			switch tok.kind {
			case swarmTokMention:
				ui.Text(c.Key(i), tok.text).TextColor(k.PrimaryText).FontWeight(widget.Medium)
			case swarmTokSeqRef:
				seq := tok.seq
				ref := ui.Text(c.Key(i), tok.text).
					TextColor(k.PrimaryText).
					FontWeight(widget.Medium).
					Background(k.PrimaryText.Alpha(0.12)).
					Cursor(ui.CursorPointer).
					Role(ui.RoleButton).
					Label(locales.SwarmJumpToSeq(seq)).
					Tooltip(locales.SwarmJumpToSeq(seq))
				ref.OnClick(func() { a.locateSwarmSeq(p, v, seq) })
			default:
				ui.Text(c.Key(i), tok.text)
			}
		}
	})
}

func (a *Page) loadSwarmEarlier(p *chatPane, v *swarmView) {
	if v.loadingEarlier || p.src.Conv == nil {
		return
	}
	v.loadingEarlier, v.earlierError = true, ""
	a.hub.RunChatThen(func(ctx context.Context, conv *chat.Conversation) func() {
		_, err := conv.LoadSwarmEarlier(ctx, 0, 0, 0)
		return func() {
			v.loadingEarlier = false
			if err != nil {
				v.earlierError = err.Error()
			}
		}
	})
}

func (a *Page) locateSwarmSeq(p *chatPane, v *swarmView, seq int) {
	if seq <= 0 || p.src.Conv == nil {
		return
	}
	v.locateError = ""
	a.hub.RunChatThen(func(ctx context.Context, conv *chat.Conversation) func() {
		res, err := conv.LocateSwarmSeq(ctx, seq)
		return func() {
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
	})
}

type swarmTokenKind int

const (
	swarmTokPlain swarmTokenKind = iota
	swarmTokMention
	swarmTokSeqRef
)

type swarmToken struct {
	kind swarmTokenKind
	text string
	seq  int
}

// tokenizeSwarmText 把帖子正文拆成普通文本、@提及（@名字/@all/@#频道）和核心解析出的 #序号 引用。
func tokenizeSwarmText(text string, seqRefs []int) []swarmToken {
	if text == "" {
		return []swarmToken{{kind: swarmTokPlain, text: ""}}
	}
	hasAt := strings.IndexByte(text, '@') >= 0
	hasHash := len(seqRefs) > 0 && strings.IndexByte(text, '#') >= 0
	if !hasAt && !hasHash {
		return []swarmToken{{kind: swarmTokPlain, text: text}}
	}
	var refSet map[int]bool
	if hasHash {
		refSet = make(map[int]bool, len(seqRefs))
		for _, s := range seqRefs {
			if s > 0 {
				refSet[s] = true
			}
		}
	}
	var out []swarmToken
	plainStart := 0
	flush := func(end int) {
		if end > plainStart {
			out = append(out, swarmToken{kind: swarmTokPlain, text: text[plainStart:end]})
		}
	}
	for i := 0; i < len(text); {
		if text[i] == '@' {
			if end := scanSwarmMention(text, i); end > i {
				flush(i)
				out = append(out, swarmToken{kind: swarmTokMention, text: text[i:end]})
				i, plainStart = end, end
				continue
			}
		}
		if text[i] == '#' && len(refSet) > 0 {
			if end, seq := scanSwarmSeqRef(text, i, refSet); end > i {
				flush(i)
				out = append(out, swarmToken{kind: swarmTokSeqRef, text: text[i:end], seq: seq})
				i, plainStart = end, end
				continue
			}
		}
		i++
	}
	flush(len(text))
	return out
}

func scanSwarmMention(text string, at int) int {
	if at > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:at])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '-' || prev == '.' {
			return at
		}
	}
	j := at + 1
	if j < len(text) && text[j] == '#' {
		j++
	}
	if j >= len(text) || !isSwarmIdentStart(text[j]) {
		return at
	}
	for j < len(text) && isSwarmIdentCont(text[j]) {
		j++
	}
	for j > at+1 && (text[j-1] == '.' || text[j-1] == '-') {
		j--
	}
	if j == at+1 || (j == at+2 && text[at+1] == '#') {
		return at
	}
	return j
}

func isSwarmIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isSwarmIdentCont(b byte) bool {
	return isSwarmIdentStart(b) || b == '-' || b == '.'
}

func scanSwarmSeqRef(text string, hash int, allowed map[int]bool) (int, int) {
	if hash > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:hash])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '@' || prev == '/' || prev == '#' {
			return hash, 0
		}
	}
	start := hash + 1
	if start >= len(text) || text[start] < '1' || text[start] > '9' {
		return hash, 0
	}
	end := start + 1
	for end < len(text) && end-start < 9 && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	if end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' {
			return hash, 0
		}
	}
	seq, err := strconv.Atoi(text[start:end])
	if err != nil || !allowed[seq] {
		return hash, 0
	}
	return end, seq
}
