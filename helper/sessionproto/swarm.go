package sessionproto

import (
	"slices"
	"strings"
	"unicode"

	"github.com/dzshzx/Zeta/helper/locales"
)

// SwarmKind* 是成员身份的归类，给头像用；按交办里写明的身份归，没写明的是普通成员。
const (
	SwarmKindCoordinator = "coordinator"
	SwarmKindMonitor     = "monitor"
	SwarmKindBuild       = "build"
	SwarmKindResearch    = "research"
	SwarmKindReview      = "review"
	SwarmKindOps         = "ops"
	SwarmKindMember      = "member"
)

// SwarmMember 是协同工作板（swarm）中的一位成员（慢变字段，随 conv.state.swarm 推送）。
type SwarmMember struct {
	Name  string `json:"name"`
	Model string `json:"model,omitempty"`
	Role  string `json:"role,omitempty"`
	// Identity 是协调者在交办里给它的身份原文，没写明时为空；Kind 是归类（SwarmKind*）。
	Identity       string `json:"identity,omitempty"`
	Kind           string `json:"kind,omitempty"`
	Status         string `json:"status"`              // "working" | "waiting" | "killed"
	AlertKind      string `json:"alertKind,omitempty"` // 它身上的告警（SwarmAlert.Kind），没有时为空
	ConversationID string `json:"conversationId,omitempty"`
}

// SwarmState 是当前对话的协同工作板慢变状态（随 conv.state.swarm 推送）。
type SwarmState struct {
	Title             string        `json:"title,omitempty"`
	Members           []SwarmMember `json:"members"`
	WorkingCount      int           `json:"workingCount,omitempty"`
	AlertCount        int           `json:"alertCount,omitempty"`
	RemoteUnsupported bool          `json:"remoteUnsupported,omitempty"`
	Backend           string        `json:"backend,omitempty"`
	ReadError         string        `json:"readError,omitempty"`
}

// CloneSwarm 深拷贝 SwarmState，避免对外发布时发生并发修改。
func CloneSwarm(s *SwarmState) *SwarmState {
	if s == nil {
		return nil
	}
	return &SwarmState{
		Title:             s.Title,
		Members:           slices.Clone(s.Members),
		WorkingCount:      s.WorkingCount,
		AlertCount:        s.AlertCount,
		RemoteUnsupported: s.RemoteUnsupported,
		Backend:           s.Backend,
		ReadError:         s.ReadError,
	}
}

// SwarmControl 是消息板中频道变更控制消息的结构。
type SwarmControl struct {
	Op      string               `json:"op,omitempty"`
	Channel string               `json:"channel,omitempty"`
	Topic   string               `json:"topic,omitempty"`
	Members []string             `json:"members,omitempty"`
	Prev    map[string]*[]string `json:"prev,omitempty"`
	Next    map[string]*[]string `json:"next,omitempty"`
}

// SwarmMessage 是共享消息板上的一条帖子，携带解析好的提及与序号引用。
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

// SwarmPlanGoal 是概览计划中的总体目标。
type SwarmPlanGoal struct {
	Title string `json:"title,omitempty"`
	Line  string `json:"line,omitempty"`
}

// SwarmPlanThread 是概览计划中的一条任务线。
type SwarmPlanThread struct {
	ID    string   `json:"id,omitempty"`
	Title string   `json:"title,omitempty"`
	Goal  string   `json:"goal,omitempty"`
	Tasks []string `json:"tasks,omitempty"`
}

// SwarmPlan 是协调者写入的概览计划。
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

// SwarmAlert 是基于名册与成员记录推导的系统告警项。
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
	Name               string        `json:"name"`
	Role               string        `json:"role,omitempty"`
	Identity           string        `json:"identity,omitempty"`
	Kind               string        `json:"kind,omitempty"`
	Model              string        `json:"model,omitempty"`
	DesiredModel       string        `json:"desiredModel,omitempty"`
	AppliedModel       string        `json:"appliedModel,omitempty"`
	Phase              string        `json:"phase,omitempty"`
	DesiredState       string        `json:"desiredState,omitempty"`
	WorkspaceMode      string        `json:"workspaceMode,omitempty"`
	Workspace          string        `json:"workspace,omitempty"`
	WakeMode           string        `json:"wakeMode,omitempty"`
	Status             string        `json:"status"`
	Killed             bool          `json:"killed,omitempty"`
	IsRoleWorker       bool          `json:"isRoleWorker,omitempty"`
	WaitSince          int           `json:"waitSince,omitempty"`
	LastReadSeq        int           `json:"lastReadSeq,omitempty"`
	LastNudgedSeq      int           `json:"lastNudgedSeq,omitempty"`
	LastParkBlockedSeq int           `json:"lastParkBlockedSeq,omitempty"`
	Channels           []string      `json:"channels,omitempty"`
	Steps              int           `json:"steps,omitempty"`
	ConversationID     string        `json:"conversationId,omitempty"`
	Activity           string        `json:"activity,omitempty"`
	ActivityKind       string        `json:"activityKind,omitempty"`
	ActivityMsg        *locales.Msg  `json:"activityMsg,omitempty"`
	Posts              int           `json:"posts,omitempty"`
	LastPostSeq        int           `json:"lastPostSeq,omitempty"`
	LastPostTime       string        `json:"lastPostTime,omitempty"`
	LastPostTs         int64         `json:"lastPostTs,omitempty"`
	Unread             int           `json:"unread,omitempty"`
	Failure            *SwarmFailure `json:"failure,omitempty"`
	TranscriptMtime    int64         `json:"transcriptMtime,omitempty"`
}

// ActivityIn 返回成员当前动作在界面语言 lang 下的展示文案；无种类码时原样返回 Activity。
func (m SwarmBoardMember) ActivityIn(lang string) string {
	if m.ActivityMsg == nil {
		return m.Activity
	}
	return m.ActivityMsg.InOr(lang, m.Activity)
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

// SwarmEarlier 是 conv.swarm_earlier 的应答结果。
type SwarmEarlier struct {
	Messages   []SwarmMessage `json:"messages"`
	Omitted    int            `json:"omitted"`
	Total      int            `json:"total"`
	BoardEpoch int            `json:"boardEpoch,omitempty"`
	Stale      bool           `json:"stale,omitempty"`
}

// SwarmMemberDetail 是单个 swarm 成员的完整动态视图（供核心侧看板投影与成员查看页使用）。
type SwarmMemberDetail struct {
	Name               string        `json:"name"`
	ConversationID     string        `json:"conversationId,omitempty"`
	Role               string        `json:"role,omitempty"`
	Identity           string        `json:"identity,omitempty"`
	Kind               string        `json:"kind,omitempty"`
	Model              string        `json:"model,omitempty"`
	DesiredModel       string        `json:"desiredModel,omitempty"`
	AppliedModel       string        `json:"appliedModel,omitempty"`
	Phase              string        `json:"phase,omitempty"`
	DesiredState       string        `json:"desiredState,omitempty"`
	WorkspaceMode      string        `json:"workspaceMode,omitempty"`
	Workspace          string        `json:"workspace,omitempty"`
	WakeMode           string        `json:"wakeMode,omitempty"`
	Status             string        `json:"status"` // "working" | "waiting" | "killed"
	Killed             bool          `json:"killed,omitempty"`
	IsRoleWorker       bool          `json:"isRoleWorker,omitempty"`
	WaitSince          int           `json:"waitSince,omitempty"`
	LastReadSeq        int           `json:"lastReadSeq,omitempty"`
	LastNudgedSeq      int           `json:"lastNudgedSeq,omitempty"`
	LastParkBlockedSeq int           `json:"lastParkBlockedSeq,omitempty"`
	Channels           []string      `json:"channels,omitempty"`
	Steps              int           `json:"steps,omitempty"`
	Activity           string        `json:"activity,omitempty"`
	ActivityKind       string        `json:"activityKind,omitempty"`
	ActivityMsg        *locales.Msg  `json:"activityMsg,omitempty"`
	Posts              int           `json:"posts,omitempty"`
	LastPostSeq        int           `json:"lastPostSeq,omitempty"`
	LastPostTime       string        `json:"lastPostTime,omitempty"`
	LastPostTs         int64         `json:"lastPostTs,omitempty"`
	Unread             int           `json:"unread,omitempty"`
	Failure            *SwarmFailure `json:"failure,omitempty"`
	TranscriptMtime    int64         `json:"transcriptMtime,omitempty"`
}

// ActivityIn 返回成员当前动作在界面语言 lang 下的展示文案；无种类码时原样返回 Activity。
func (m SwarmMemberDetail) ActivityIn(lang string) string {
	if m.ActivityMsg == nil {
		return m.Activity
	}
	return m.ActivityMsg.InOr(lang, m.Activity)
}

// SwarmSnapshot 是单个 swarm 从磁盘读取的完整快照（供看板订阅与慢变状态投影复用）。
// 快照及其内部切片、映射与指针均为只读不可变数据，调用方不得就地修改。
type SwarmSnapshot struct {
	SessionID         string              `json:"sessionId"`
	SwarmID           string              `json:"swarmId,omitempty"`
	Title             string              `json:"title,omitempty"`
	Backend           string              `json:"backend,omitempty"`
	RemoteUnsupported bool                `json:"remoteUnsupported,omitempty"`
	Head              int                 `json:"head"`
	BoardEpoch        int                 `json:"boardEpoch,omitempty"`
	Members           []SwarmMemberDetail `json:"members"`
	Messages          []SwarmMessage      `json:"messages"`
	Channels          []SwarmChannel      `json:"channels,omitempty"`
	Plan              *SwarmPlan          `json:"plan,omitempty"`
	Alerts            []SwarmAlert        `json:"alerts,omitempty"`
	WorkingCount      int                 `json:"workingCount,omitempty"`
	AlertCount        int                 `json:"alertCount,omitempty"`
	ReadError         string              `json:"readError,omitempty"`
	Stale             bool                `json:"stale,omitempty"`
}

// State 投影出适合随 conv.state.swarm 推送的慢变摘要。
func (s *SwarmSnapshot) State() *SwarmState {
	if s == nil {
		return nil
	}
	members := make([]SwarmMember, len(s.Members))
	for i, m := range s.Members {
		members[i] = SwarmMember{
			Name:           m.Name,
			Model:          m.Model,
			Role:           m.Role,
			Identity:       m.Identity,
			Kind:           m.Kind,
			Status:         m.Status,
			ConversationID: m.ConversationID,
		}
	}
	for _, a := range s.Alerts {
		if i := slices.IndexFunc(members, func(m SwarmMember) bool { return m.Name == a.Member }); i >= 0 {
			members[i].AlertKind = a.Kind
		}
	}
	return &SwarmState{
		Title:             s.Title,
		Members:           members,
		WorkingCount:      s.WorkingCount,
		AlertCount:        s.AlertCount,
		RemoteUnsupported: s.RemoteUnsupported,
		Backend:           s.Backend,
		ReadError:         s.ReadError,
	}
}

// MemberByConversationID 按成员会话号在名册中查找成员。
func (s *SwarmSnapshot) MemberByConversationID(convID string) (SwarmMemberDetail, bool) {
	if s == nil || convID == "" {
		return SwarmMemberDetail{}, false
	}
	for _, m := range s.Members {
		if m.ConversationID == convID {
			return m, true
		}
	}
	return SwarmMemberDetail{}, false
}

// MemberBrief 是消息板上交给成员 name 的最近一帖交办的正文；没有时为空。
// 交办帖是 kind 为 brief、以「@成员名 」开头的帖子（正文里顺带 @ 别人的不算交给别人）。
func (s *SwarmSnapshot) MemberBrief(name string) string {
	if s == nil || name == "" {
		return ""
	}
	for _, m := range slices.Backward(s.Messages) {
		if m.Kind != "brief" {
			continue
		}
		if rest, ok := cutMentionPrefix(strings.TrimSpace(m.Text), name); ok {
			return rest
		}
	}
	return ""
}

func cutMentionPrefix(text, name string) (string, bool) {
	tag := "@" + name
	if len(text) < len(tag) || !strings.EqualFold(text[:len(tag)], tag) {
		return text, false
	}
	rest := text[len(tag):]
	if rest != "" && !unicode.IsSpace(rune(rest[0])) {
		return text, false
	}
	return strings.TrimSpace(rest), true
}
