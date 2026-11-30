package coreapi

import "context"

// conv.swarm 与 conv.swarm_earlier 的方法名及推送事件名。
const (
	MethodConvSwarm        = "conv.swarm"
	MethodConvSwarmEarlier = "conv.swarm_earlier"
	EventConvSwarm         = "conv.swarm"
)

// SwarmControl 是 board.jsonl 中频道变更控制消息的结构。
type SwarmControl struct {
	Op      string               `json:"op,omitempty"`
	Channel string               `json:"channel,omitempty"`
	Topic   string               `json:"topic,omitempty"`
	Members []string             `json:"members,omitempty"`
	Prev    map[string]*[]string `json:"prev,omitempty"`
	Next    map[string]*[]string `json:"next,omitempty"`
}

// SwarmMessage 是共享消息板上的一条帖子，携带核心已解析好的提及与序号引用。
type SwarmMessage struct {
	Seq             int           `json:"seq"`
	Agent           string        `json:"agent"`
	Text            string        `json:"text"`
	Time            string        `json:"time,omitempty"`
	Timestamp       int64         `json:"timestamp,omitempty"`
	Kind            string        `json:"kind,omitempty"`
	RequestID       string        `json:"requestId,omitempty"`
	Channel         string        `json:"channel,omitempty"`
	Control         *SwarmControl `json:"control,omitempty"`
	Mentions        []string      `json:"mentions,omitempty"`
	All             bool          `json:"all,omitempty"`
	ChannelMentions []string      `json:"channelMentions,omitempty"`
	ViaChannel      []string      `json:"viaChannel,omitempty"`
	SeqRefs         []int         `json:"seqRefs,omitempty"`
}

// SwarmChannel 是共享消息板的频道元信息。
type SwarmChannel struct {
	Name      string `json:"name"`
	Topic     string `json:"topic,omitempty"`
	CreatedBy string `json:"createdBy,omitempty"`
	Archived  bool   `json:"archived,omitempty"`
}

// SwarmPlanGoal 是 plan.json 中的总体目标。
type SwarmPlanGoal struct {
	Title string `json:"title,omitempty"`
	Line  string `json:"line,omitempty"`
}

// SwarmPlanThread 是 plan.json 中的一条任务线。
type SwarmPlanThread struct {
	ID    string   `json:"id,omitempty"`
	Title string   `json:"title,omitempty"`
	Goal  string   `json:"goal,omitempty"`
	Tasks []string `json:"tasks,omitempty"`
}

// SwarmPlan 是协调者写入的 plan.json 概览计划。
type SwarmPlan struct {
	Goal    *SwarmPlanGoal    `json:"goal,omitempty"`
	Tasks   map[string]string `json:"tasks,omitempty"`
	Threads []SwarmPlanThread `json:"threads,omitempty"`
}

// SwarmFailure 是成员最后一步出错的归类结果。
type SwarmFailure struct {
	Kind string `json:"kind"` // "error" | "quota"
	Text string `json:"text"`
}

// SwarmAlert 是基于名册与成员 transcript 推导的系统告警项。
type SwarmAlert struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"` // "error" | "quota" | "stuck"
	Member         string `json:"member"`
	ConversationID string `json:"conversationId,omitempty"`
	Detail         string `json:"detail,omitempty"`
	Since          int64  `json:"since,omitempty"`
}

// SwarmBoardMember 是 conv.swarm 推送中单个成员的动态视图。
type SwarmBoardMember struct {
	Name           string        `json:"name"`
	Role           string        `json:"role,omitempty"`
	Model          string        `json:"model,omitempty"`
	Status         string        `json:"status"`
	WakeMode       string        `json:"wakeMode,omitempty"`
	ConversationID string        `json:"conversationId,omitempty"`
	Steps          int           `json:"steps,omitempty"`
	Activity       string        `json:"activity,omitempty"`
	ActivityKind   string        `json:"activityKind,omitempty"`
	Posts          int           `json:"posts,omitempty"`
	LastPostSeq    int           `json:"lastPostSeq,omitempty"`
	LastPostTime   string        `json:"lastPostTime,omitempty"`
	Unread         int           `json:"unread,omitempty"`
	Channels       []string      `json:"channels,omitempty"`
	Failure        *SwarmFailure `json:"failure,omitempty"`
	IsRoleWorker   bool          `json:"isRoleWorker,omitempty"`
}

// SwarmPush 是 conv.swarm 推送负载：Full 为真时整份替换帖子窗口与 Omitted；
// Full 为假时 Messages 仅带新增帖子（无新帖时省略），客户端保留本地 Omitted。
type SwarmPush struct {
	Type              string             `json:"type,omitempty"`
	Conv              string             `json:"conv,omitempty"`
	Full              bool               `json:"full,omitempty"`
	ID                string             `json:"id,omitempty"`
	Title             string             `json:"title,omitempty"`
	Backend           string             `json:"backend,omitempty"`
	RemoteUnsupported bool               `json:"remoteUnsupported,omitempty"`
	Head              int                `json:"head"`
	BoardEpoch        int                `json:"boardEpoch,omitempty"`
	WorkingCount      int                `json:"workingCount,omitempty"`
	AlertCount        int                `json:"alertCount,omitempty"`
	Omitted           int                `json:"omitted"`
	Total             int                `json:"total"`
	ReadError         string             `json:"readError,omitempty"`
	Stale             bool               `json:"stale,omitempty"`
	LastPostTime      string             `json:"lastPostTime,omitempty"`
	Plan              *SwarmPlan         `json:"plan,omitempty"`
	Channels          []SwarmChannel     `json:"channels,omitempty"`
	Alerts            []SwarmAlert       `json:"alerts,omitempty"`
	Members           []SwarmBoardMember `json:"members"`
	Messages          []SwarmMessage     `json:"messages,omitempty"`
}

// SwarmEarlierSpec 是 conv.swarm_earlier 的参数。
type SwarmEarlierSpec struct {
	// BeforeSeq 取严格早于该序号的帖子（必填，>0）。
	BeforeSeq int `json:"beforeSeq"`
	// Limit 单次拉取条数，<=0 时取默认 200，最大 500。
	Limit int `json:"limit,omitempty"`
	// FromSeq 可选：定位到省略区间内的 #序号 时，一次拉取 [FromSeq, BeforeSeq) 的全部帖子。
	FromSeq int `json:"fromSeq,omitempty"`
	// BoardEpoch 可选：客户端持有的 boardEpoch 基线；若落盘已重写导致不一致，返回的 Stale 为真。
	BoardEpoch int `json:"boardEpoch,omitempty"`
}

// SwarmEarlier 是 conv.swarm_earlier 的结果。
type SwarmEarlier struct {
	Messages   []SwarmMessage `json:"messages"`
	Omitted    int            `json:"omitted"`
	Total      int            `json:"total"`
	BoardEpoch int            `json:"boardEpoch,omitempty"`
	Stale      bool           `json:"stale,omitempty"`
}

// WatchSwarm 开始（watch 为真）或停止给这个客户端推协同工作板实时状态（conv.swarm）。
func (v Conv) WatchSwarm(ctx context.Context, watch bool) error {
	return call(ctx, v.c, "conv.swarm", v.p(params{"watch": watch}))
}

// SwarmEarlier 拉取协同工作板中严格早于 s.BeforeSeq 的更早帖子（conv.swarm_earlier）。
func (v Conv) SwarmEarlier(ctx context.Context, s SwarmEarlierSpec) (SwarmEarlier, error) {
	p := v.p(params{"beforeSeq": s.BeforeSeq})
	if s.Limit > 0 {
		p["limit"] = s.Limit
	}
	if s.FromSeq > 0 {
		p["fromSeq"] = s.FromSeq
	}
	if s.BoardEpoch > 0 {
		p["boardEpoch"] = s.BoardEpoch
	}
	return get[SwarmEarlier](ctx, v.c, "conv.swarm_earlier", p)
}
