package mobile

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/egoist/mygo/i18n"
)

// 协同工作板看板的只读读取（swarm）与更早帖子分页 / #序号 定位（swarm.earlier）：
// 界面先通过 watch {kind: "swarm", on: true} 订阅，推送到达时经统一序号通知 changed，
// 界面再调 swarm 取合并并本地化好的快照；翻更早帖子或点 #序号 时调 swarm.earlier。

type (
	swarmParams struct {
		// Member 可选：非空时按成员筛选帖子（由 hub/chat.FilterSwarmMessages 统一计算）。
		Member string `json:"member,omitempty"`
	}
	swarmEarlierParams struct {
		ConvID string `json:"conv_id,omitempty"`
		// BeforeSeq 取严格早于该序号的帖子；<=0 时自动取当前已加载最早帖子的序号。
		BeforeSeq int `json:"before_seq,omitempty"`
		// Limit 单次拉取条数，<=0 时取核心默认 200（上限 500）。
		Limit int `json:"limit,omitempty"`
		// LocateSeq 可选：>0 时定位 #序号（已在已加载帖子中不发请求；落在省略区间自动拉取并合并）。
		LocateSeq int `json:"locate_seq,omitempty"`
		// Member 可选：返回 Board 时按该成员筛选帖子；空串返回全部。
		Member string `json:"member,omitempty"`
	}
)

// SwarmAlertView 是移动端看板中的一条告警，在 coreapi.SwarmAlert 基础上附带已按当前界面语言填好的展示文案与归并严重度（ConversationID 已补齐）。
type SwarmAlertView struct {
	coreapi.SwarmAlert
	Text     string `json:"text"`
	Severity string `json:"severity,omitempty"`
}

// SwarmPage 是 swarm 方法的结果：合并并整理好的协同工作板状态，展示文案、成员分组、顶栏副摘要与帖子词法切分已填好。
type SwarmPage struct {
	Watched           bool                     `json:"watched"`
	Loaded            bool                     `json:"loaded"`
	Rev               int                      `json:"rev"`
	ID                string                   `json:"id,omitempty"`
	Title             string                   `json:"title,omitempty"`
	Subtitle          string                   `json:"subtitle,omitempty"`
	Backend           string                   `json:"backend,omitempty"`
	RemoteUnsupported bool                     `json:"remoteUnsupported,omitempty"`
	RemoteNotice      string                   `json:"remoteNotice,omitempty"`
	Head              int                      `json:"head"`
	BoardEpoch        int                      `json:"boardEpoch,omitempty"`
	WorkingCount      int                      `json:"workingCount,omitempty"`
	AlertCount        int                      `json:"alertCount,omitempty"`
	Omitted           int                      `json:"omitted"`
	Total             int                      `json:"total"`
	ReadError         string                   `json:"readError,omitempty"`
	ReadNotice        string                   `json:"readNotice,omitempty"`
	Stale             bool                     `json:"stale,omitempty"`
	LastPostTime      string                   `json:"lastPostTime,omitempty"`
	MemberFilter      string                   `json:"memberFilter,omitempty"`
	FilterChoices     []string                 `json:"filterChoices"`
	Channels          []coreapi.SwarmChannel   `json:"channels"`
	VisibleChannels   []coreapi.SwarmChannel   `json:"visibleChannels"`
	Alerts            []SwarmAlertView         `json:"alerts"`
	Messages          []chat.SwarmBoardMessage `json:"messages"`
	// Lineup 是总览：协调者和按计划分好组的成员。
	Lineup chat.SwarmLineup `json:"lineup"`
	// Members 保留含模型、工作区、频道与发帖数在内的完整成员元数据。
	Members []chat.SwarmBoardMember `json:"members,omitempty"`
	// Plan 保留协同计划目标与线程分工原结构。
	Plan *coreapi.SwarmPlan `json:"plan,omitempty"`
	// Dashboard 是双端共用 WebView 仪表盘的结构化快照。
	Dashboard *chat.SwarmDashboard `json:"dashboard,omitempty"`
}

// SwarmEarlierReply 是 swarm.earlier 方法的结果：
// #序号 定位结果，和合并了这次拉取的最新看板快照。
type SwarmEarlierReply struct {
	Omitted     int       `json:"omitted"`
	Total       int       `json:"total"`
	BoardEpoch  int       `json:"boardEpoch,omitempty"`
	Stale       bool      `json:"stale,omitempty"`
	Located     bool      `json:"located,omitempty"`
	Found       bool      `json:"found,omitempty"`
	LocateSeq   int       `json:"locateSeq,omitempty"`
	LocateIndex int       `json:"locateIndex"`
	Board       SwarmPage `json:"board"`
}

func init() {
	convReading("swarm", func(c *Core, conv *chat.Conversation, p swarmParams) (any, error) {
		board := conv.SwarmBoard()
		if !board.Loaded {
			watched := board.Watched
			board = chat.SwarmBoardFromState(conv.State().Swarm)
			board.Watched = watched
		}
		return buildSwarmPage(board, p.Member, i18n.Locale(), c.Now().Location()), nil
	})
	blocking("swarm.earlier", func(c *Core, p swarmEarlierParams) (any, error) {
		return c.runConvBlocking(p.ConvID, chatOpTimeout, false, nil, func(ctx context.Context, conv *chat.Conversation) (any, error) {
			return c.handleSwarmEarlier(ctx, conv, p)
		})
	})
}

func (c *Core) handleSwarmEarlier(ctx context.Context, conv *chat.Conversation, p swarmEarlierParams) (any, error) {
	locale := i18n.Locale()
	if p.LocateSeq > 0 {
		loc, err := conv.LocateSwarmSeq(ctx, p.LocateSeq)
		if err != nil {
			return nil, err
		}
		page := buildSwarmPage(loc.Board, p.Member, locale, c.Now().Location())
		idx := loc.Index
		if strings.TrimSpace(p.Member) != "" {
			idx = chat.FindSwarmSeq(page.Messages, p.LocateSeq)
		}
		return SwarmEarlierReply{
			Omitted:     loc.Board.Omitted,
			Total:       loc.Board.Total,
			BoardEpoch:  loc.Board.BoardEpoch,
			Stale:       loc.Board.Stale,
			Located:     true,
			Found:       loc.Found,
			LocateSeq:   p.LocateSeq,
			LocateIndex: idx,
			Board:       page,
		}, nil
	}
	res, err := conv.LoadSwarmEarlier(ctx, p.BeforeSeq, p.Limit, 0)
	if err != nil {
		return nil, err
	}
	return SwarmEarlierReply{
		Omitted:     res.Omitted,
		Total:       res.Total,
		BoardEpoch:  res.BoardEpoch,
		Stale:       res.Stale,
		LocateIndex: -1,
		Board:       buildSwarmPage(conv.SwarmBoard(), p.Member, locale, c.Now().Location()),
	}, nil
}

func buildSwarmPage(b chat.SwarmBoard, member, locale string, zone *time.Location) SwarmPage {
	alerts := make([]SwarmAlertView, len(b.Alerts))
	for i, a := range b.Alerts {
		alerts[i] = SwarmAlertView{
			SwarmAlert: a.SwarmAlert,
			Text:       b.AlertText(a.SwarmAlert, locale),
			Severity:   a.Severity,
		}
	}
	channels := slices.Clone(b.Channels)
	if channels == nil {
		channels = []coreapi.SwarmChannel{}
	}
	visibleChannels := b.VisibleChannels()
	if visibleChannels == nil {
		visibleChannels = []coreapi.SwarmChannel{}
	}
	filter := strings.TrimSpace(member)
	filterChoices := b.FilterChoices()
	if filterChoices == nil {
		filterChoices = []string{}
	}
	// 无筛选时 FilterMessages 可能直接返回会话缓存，不在原切片上写设备时间。
	msgs := b.FilterMessages(filter)
	if zone != time.Local {
		if filter == "" {
			msgs = slices.Clone(msgs)
		}
		for i, m := range msgs {
			msgs[i].ShortTime = chat.BoardShortTime(m.Timestamp, m.Time, zone)
		}
	}
	dash := chat.BuildSwarmDashboard(b, locale, zone)
	members := slices.Clone(b.Members)
	return SwarmPage{
		Watched:           b.Watched,
		Loaded:            b.Loaded,
		Rev:               b.Rev,
		ID:                b.ID,
		Title:             b.Title,
		Subtitle:          b.SubtitleIn(locale, zone),
		Backend:           b.Backend,
		RemoteUnsupported: b.RemoteUnsupported,
		RemoteNotice:      b.RemoteNotice(locale),
		Head:              b.Head,
		BoardEpoch:        b.BoardEpoch,
		WorkingCount:      b.WorkingCount,
		AlertCount:        b.AlertCount,
		Omitted:           b.Omitted,
		Total:             b.Total,
		ReadError:         b.ReadError,
		ReadNotice:        b.ReadNotice(locale),
		Stale:             b.Stale,
		LastPostTime:      b.LastPostTime,
		MemberFilter:      filter,
		FilterChoices:     filterChoices,
		Channels:          channels,
		VisibleChannels:   visibleChannels,
		Alerts:            alerts,
		Messages:          msgs,
		Lineup:            b.Lineup(locale),
		Members:           members,
		Plan:              b.Plan,
		Dashboard:         &dash,
	}
}
