package mobile

import (
	"context"
	"slices"
	"strings"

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

// SwarmMemberView 是移动端看板中的单个成员，在 coreapi.SwarmBoardMember 基础上附带已按当前界面语言填好的状态、展示状态、角色文案、模型显示名、已终止标记与告警严重度。
type SwarmMemberView struct {
	coreapi.SwarmBoardMember
	StatusText        string `json:"statusText"`
	DisplayStatusText string `json:"displayStatusText"`
	RoleText          string `json:"roleText,omitempty"`
	ModelName         string `json:"modelName,omitempty"`
	Terminated        bool   `json:"terminated,omitempty"`
	AlertSeverity     string `json:"alertSeverity,omitempty"`
}

// ChatSwarm 是对话状态里的协同工作板（Chat.Swarm）：核心的 conv.state.swarm，成员带按界面语言写好的状态文字。
type ChatSwarm struct {
	coreapi.SwarmState
	Members []ChatSwarmMember `json:"members"`
}

// ChatSwarmMember 是 ChatSwarm 的一个成员，StatusText 是状态按界面语言出好的字（同看板上的说法），ModelName 是解析好的模型显示名。
type ChatSwarmMember struct {
	coreapi.SwarmMember
	StatusText string `json:"statusText"`
	ModelName  string `json:"modelName,omitempty"`
}

// chatSwarm 把核心的协同工作板状态 s 按界面语言 locale 填好状态文字与模型显示名；members 至少是空数组（界面按数组解码）。
func chatSwarm(s *coreapi.SwarmState, locale string, modelLists ...[]chat.ModelOption) *ChatSwarm {
	if s == nil {
		return nil
	}
	out := &ChatSwarm{SwarmState: *s, Members: make([]ChatSwarmMember, len(s.Members))}
	for i, m := range s.Members {
		out.Members[i] = ChatSwarmMember{
			SwarmMember: m,
			StatusText:  chat.SwarmStatusText(m.Status, locale),
			ModelName:   chat.ModelName(m.Model, modelLists...),
		}
	}
	return out
}

// SwarmAlertView 是移动端看板中的一条告警，在 coreapi.SwarmAlert 基础上附带已按当前界面语言填好的展示文案与归并严重度（ConversationID 已补齐）。
type SwarmAlertView struct {
	coreapi.SwarmAlert
	Text     string `json:"text"`
	Severity string `json:"severity,omitempty"`
}

// SwarmPage 是 swarm 方法的结果：合并并整理好的协同工作板状态，所有展示文案、名册分组排序、顶栏副摘要与帖子词法切分已填好。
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
	Plan              *coreapi.SwarmPlan       `json:"plan,omitempty"`
	Channels          []coreapi.SwarmChannel   `json:"channels"`
	VisibleChannels   []coreapi.SwarmChannel   `json:"visibleChannels"`
	Alerts            []SwarmAlertView         `json:"alerts"`
	Members           []SwarmMemberView        `json:"members"`
	ActiveMembers     []SwarmMemberView        `json:"activeMembers"`
	TerminatedMembers []SwarmMemberView        `json:"terminatedMembers"`
	Messages          []chat.SwarmBoardMessage `json:"messages"`
}

// SwarmEarlierReply 是 swarm.earlier 方法的结果：
// 既带本次拉取的更早帖子区间（分页模式），也带 #序号 定位结果与合并后的最新看板快照。
type SwarmEarlierReply struct {
	Messages    []chat.SwarmBoardMessage `json:"messages"`
	Omitted     int                      `json:"omitted"`
	Total       int                      `json:"total"`
	BoardEpoch  int                      `json:"boardEpoch,omitempty"`
	Stale       bool                     `json:"stale,omitempty"`
	Located     bool                     `json:"located,omitempty"`
	Found       bool                     `json:"found,omitempty"`
	LocateSeq   int                      `json:"locateSeq,omitempty"`
	LocateIndex int                      `json:"locateIndex"`
	Board       SwarmPage                `json:"board"`
}

func init() {
	convReading("swarm", func(c *Core, conv *chat.Conversation, p swarmParams) (any, error) {
		return buildSwarmPage(conv.SwarmBoard(), p.Member, i18n.Locale(), c.convModelLists(conv)...), nil
	})
	blocking("swarm.earlier", func(c *Core, p swarmEarlierParams) (any, error) {
		return c.runConvBlocking(p.ConvID, chatOpTimeout, false, nil, func(ctx context.Context, conv *chat.Conversation) (any, error) {
			return handleSwarmEarlier(ctx, conv, p, c.convModelListsBlocking(conv)...)
		})
	})
}

func handleSwarmEarlier(ctx context.Context, conv *chat.Conversation, p swarmEarlierParams, modelLists ...[]chat.ModelOption) (any, error) {
	locale := i18n.Locale()
	if p.LocateSeq > 0 {
		loc, err := conv.LocateSwarmSeq(ctx, p.LocateSeq)
		if err != nil {
			return nil, err
		}
		page := buildSwarmPage(loc.Board, p.Member, locale, modelLists...)
		idx := loc.Index
		if strings.TrimSpace(p.Member) != "" {
			idx = chat.FindSwarmSeq(page.Messages, p.LocateSeq)
		}
		return SwarmEarlierReply{
			Messages:    []chat.SwarmBoardMessage{},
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
		Messages:    chat.ToSwarmBoardMessages(res.Messages),
		Omitted:     res.Omitted,
		Total:       res.Total,
		BoardEpoch:  res.BoardEpoch,
		Stale:       res.Stale,
		LocateIndex: -1,
		Board:       buildSwarmPage(conv.SwarmBoard(), p.Member, locale, modelLists...),
	}, nil
}

func projectSwarmMembers(src []chat.SwarmBoardMember, locale string, modelLists ...[]chat.ModelOption) []SwarmMemberView {
	out := make([]SwarmMemberView, len(src))
	for i, m := range src {
		out[i] = SwarmMemberView{
			SwarmBoardMember:  m.SwarmBoardMember,
			StatusText:        m.StatusText(locale),
			DisplayStatusText: m.DisplayStatusText(locale),
			RoleText:          m.RoleText(locale),
			ModelName:         chat.ModelName(m.Model, modelLists...),
			Terminated:        m.Terminated,
			AlertSeverity:     m.AlertSeverity,
		}
	}
	return out
}

func buildSwarmPage(b chat.SwarmBoard, member, locale string, modelLists ...[]chat.ModelOption) SwarmPage {
	active := projectSwarmMembers(b.ActiveMembers, locale, modelLists...)
	terminated := projectSwarmMembers(b.TerminatedMembers, locale, modelLists...)
	var members []SwarmMemberView
	if len(active) > 0 || len(terminated) > 0 || len(b.Members) == 0 {
		members = slices.Concat(active, terminated)
		if members == nil {
			members = []SwarmMemberView{}
		}
	} else {
		members = projectSwarmMembers(b.Members, locale, modelLists...)
	}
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
	msgs := b.FilterMessages(filter)
	return SwarmPage{
		Watched:           b.Watched,
		Loaded:            b.Loaded,
		Rev:               b.Rev,
		ID:                b.ID,
		Title:             b.Title,
		Subtitle:          b.Subtitle(locale),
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
		Plan:              b.Plan,
		Channels:          channels,
		VisibleChannels:   visibleChannels,
		Alerts:            alerts,
		Members:           members,
		ActiveMembers:     active,
		TerminatedMembers: terminated,
		Messages:          msgs,
	}
}
