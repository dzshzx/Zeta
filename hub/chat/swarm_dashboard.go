package chat

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

const (
	// SwarmDashboardCSP 是双端协同仪表盘沙箱 WebView 共用的无外网内容安全策略。
	SwarmDashboardCSP = "default-src 'none'; " +
		"script-src 'unsafe-inline'; " +
		"style-src 'unsafe-inline'; " +
		"img-src data:; " +
		"base-uri 'none'; " +
		"form-action 'none'; " +
		"frame-ancestors 'none'"

	// SwarmDashboardActionScheme / SwarmDashboardOpenMemberHost 定义仪表盘回跳原生子对话的动作链接契约。
	SwarmDashboardActionScheme   = "zeta-action"
	SwarmDashboardOpenMemberHost = "open-member"
)

var swarmDashJSReplacer = strings.NewReplacer(
	"\u2028", `\u2028`,
	"\u2029", `\u2029`,
	"</", `<\/`,
)

// ParseSwarmDashboardOpenMember 解析仪表盘回跳原生子对话的自定义动作链接 `zeta-action://open-member?id=<convID>`。
func ParseSwarmDashboardOpenMember(rawURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", false
	}
	if !strings.EqualFold(u.Scheme, SwarmDashboardActionScheme) ||
		!strings.EqualFold(u.Host, SwarmDashboardOpenMemberHost) ||
		u.User != nil || u.Port() != "" || (u.Path != "" && u.Path != "/") {
		return "", false
	}
	q, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, "+", "%2B"))
	if err != nil {
		return "", false
	}
	id := strings.TrimSpace(q.Get("id"))
	return id, id != ""
}

// BuildSwarmDashboardUpdateScript 构造向沙箱 WebView 推送协同仪表盘快照与深浅色主题的脚本。
func BuildSwarmDashboardUpdateScript(dash SwarmDashboard, dark bool) (string, error) {
	raw, err := json.Marshal(dash)
	if err != nil {
		return "", err
	}
	safe := swarmDashJSReplacer.Replace(string(raw))
	return fmt.Sprintf("window.__zetaSwarmUpdate && window.__zetaSwarmUpdate(%s, %t);", safe, dark), nil
}

// SwarmDashboardProgress 汇总协同队伍在仪表盘进度环上展示的数量与占比。
type SwarmDashboardProgress struct {
	Total   int `json:"total"`
	Working int `json:"working"`
	Waiting int `json:"waiting"`
	Blocked int `json:"blocked"`
	Ended   int `json:"ended"`
	Percent int `json:"percent"`
}

// SwarmDashboardAlert 是仪表盘告警与停滞横幅项。
type SwarmDashboardAlert struct {
	ID             string `json:"id,omitempty"`
	Kind           string `json:"kind"`
	Member         string `json:"member"`
	ConversationID string `json:"conversationId,omitempty"`
	Severity       string `json:"severity,omitempty"`
	Detail         string `json:"detail,omitempty"`
	Since          int64  `json:"since,omitempty"`
	Text           string `json:"text"`
}

// SwarmDashboardChannel 是仪表盘频道项（含已归档频道与消息计数）。
type SwarmDashboardChannel struct {
	Name         string `json:"name"`
	Topic        string `json:"topic,omitempty"`
	CreatedBy    string `json:"createdBy,omitempty"`
	Archived     bool   `json:"archived,omitempty"`
	MessageCount int    `json:"messageCount"`
}

// SwarmDashboardMember 是仪表盘成员页与阻塞归因的完整成员投影。
type SwarmDashboardMember struct {
	Name               string   `json:"name"`
	Role               string   `json:"role,omitempty"`
	Identity           string   `json:"identity,omitempty"`
	Kind               string   `json:"kind,omitempty"`
	Model              string   `json:"model,omitempty"`
	DesiredModel       string   `json:"desiredModel,omitempty"`
	AppliedModel       string   `json:"appliedModel,omitempty"`
	Status             string   `json:"status"`
	Phase              string   `json:"phase,omitempty"`
	DesiredState       string   `json:"desiredState,omitempty"`
	WorkspaceMode      string   `json:"workspaceMode,omitempty"`
	Workspace          string   `json:"workspace,omitempty"`
	WakeMode           string   `json:"wakeMode,omitempty"`
	Killed             bool     `json:"killed,omitempty"`
	IsRoleWorker       bool     `json:"isRoleWorker,omitempty"`
	Channels           []string `json:"channels"`
	Posts              int      `json:"posts"`
	LastPostSeq        int      `json:"lastPostSeq,omitempty"`
	LastPostTime       string   `json:"lastPostTime,omitempty"`
	Unread             int      `json:"unread,omitempty"`
	Steps              int      `json:"steps,omitempty"`
	WaitSince          int      `json:"waitSince,omitempty"`
	LastReadSeq        int      `json:"lastReadSeq,omitempty"`
	LastNudgedSeq      int      `json:"lastNudgedSeq,omitempty"`
	LastParkBlockedSeq int      `json:"lastParkBlockedSeq,omitempty"`
	ConversationID     string   `json:"conversationId,omitempty"`
	Activity           string   `json:"activity,omitempty"`
	ActivityKind       string   `json:"activityKind,omitempty"`
	Task               string   `json:"task,omitempty"`
	FailureKind        string   `json:"failureKind,omitempty"`
	FailureText        string   `json:"failureText,omitempty"`
	AlertSeverity      string   `json:"alertSeverity,omitempty"`
	AlertText          string   `json:"alertText,omitempty"`
	BlockKind          string   `json:"blockKind,omitempty"`
	BlockReason        string   `json:"blockReason,omitempty"`
}

// SwarmDashboardMessage 是仪表盘留言板的一条帖子（保留完整收发与控制元数据）。
type SwarmDashboardMessage struct {
	Seq             int                   `json:"seq"`
	Agent           string                `json:"agent"`
	Text            string                `json:"text"`
	Time            string                `json:"time,omitempty"`
	ShortTime       string                `json:"shortTime,omitempty"`
	Timestamp       int64                 `json:"timestamp,omitempty"`
	Kind            string                `json:"kind,omitempty"`
	Channel         string                `json:"channel,omitempty"`
	Mentions        []string              `json:"mentions,omitempty"`
	All             bool                  `json:"all,omitempty"`
	ChannelMentions []string              `json:"channelMentions,omitempty"`
	ViaChannel      []string              `json:"viaChannel,omitempty"`
	SeqRefs         []int                 `json:"seqRefs,omitempty"`
	Control         *coreapi.SwarmControl `json:"control,omitempty"`
}

// SwarmDashboard 是 Windows 与 Android 共用沙箱 WebView 仪表盘的统一只读投影。
type SwarmDashboard struct {
	Locale        string                  `json:"locale"`
	Loaded        bool                    `json:"loaded"`
	ID            string                  `json:"id,omitempty"`
	Title         string                  `json:"title,omitempty"`
	Subtitle      string                  `json:"subtitle,omitempty"`
	Backend       string                  `json:"backend,omitempty"`
	Head          int                     `json:"head"`
	Total         int                     `json:"total"`
	Omitted       int                     `json:"omitted"`
	WorkingCount  int                     `json:"workingCount"`
	AlertCount    int                     `json:"alertCount"`
	Stale         bool                    `json:"stale,omitempty"`
	ReadError     string                  `json:"readError,omitempty"`
	ReadNotice    string                  `json:"readNotice,omitempty"`
	LastPostTime  string                  `json:"lastPostTime,omitempty"`
	Plan          *coreapi.SwarmPlan      `json:"plan,omitempty"`
	Progress      SwarmDashboardProgress  `json:"progress"`
	StalledAlerts []SwarmDashboardAlert   `json:"stalledAlerts"`
	Alerts        []SwarmDashboardAlert   `json:"alerts"`
	Channels      []SwarmDashboardChannel `json:"channels"`
	Members       []SwarmDashboardMember  `json:"members"`
	Messages      []SwarmDashboardMessage `json:"messages"`
}

// BuildSwarmDashboard 将协同工作板状态投影为双端 WebView 仪表盘共用的结构化数据。
func BuildSwarmDashboard(b SwarmBoard, locale string, zone *time.Location) SwarmDashboard {
	if zone == nil {
		zone = time.Local
	}
	msgsLoc := locales.In(locale)

	alerts := make([]SwarmDashboardAlert, 0, len(b.Alerts))
	stalled := make([]SwarmDashboardAlert, 0)
	alertByMember := make(map[string]SwarmDashboardAlert, len(b.Alerts))
	for _, a := range b.Alerts {
		item := SwarmDashboardAlert{
			ID:             a.ID,
			Kind:           a.Kind,
			Member:         a.Member,
			ConversationID: a.ConversationID,
			Severity:       a.Severity,
			Detail:         a.Detail,
			Since:          a.Since,
			Text:           b.AlertText(a.SwarmAlert, locale),
		}
		alerts = append(alerts, item)
		if a.Kind == "stuck" {
			stalled = append(stalled, item)
		}
		key := strings.ToLower(strings.TrimSpace(a.Member))
		if key != "" {
			if prev, exists := alertByMember[key]; !exists || sessionproto.SwarmAlertPriority(a.Kind) > sessionproto.SwarmAlertPriority(prev.Kind) {
				alertByMember[key] = item
			}
		}
	}

	taskByMember := map[string]string{}
	if b.Plan != nil {
		for k, v := range b.Plan.Tasks {
			taskByMember[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}

	msgCountByChannel := map[string]int{}
	msgs := make([]SwarmDashboardMessage, len(b.Messages))
	var latestPostTs int64
	for i, m := range b.Messages {
		if m.Timestamp > latestPostTs {
			latestPostTs = m.Timestamp
		}
		ch := strings.TrimSpace(m.Channel)
		if ch == "" {
			ch = "main"
		}
		msgCountByChannel[strings.ToLower(ch)]++
		shortTime := m.ShortTime
		if shortTime == "" || zone != time.Local {
			shortTime = BoardShortTime(m.Timestamp, m.Time, zone)
		}
		msgs[i] = SwarmDashboardMessage{
			Seq:             m.Seq,
			Agent:           m.Agent,
			Text:            m.Text,
			Time:            m.Time,
			ShortTime:       shortTime,
			Timestamp:       m.Timestamp,
			Kind:            m.Kind,
			Channel:         ch,
			Mentions:        slices.Clone(m.Mentions),
			All:             m.All,
			ChannelMentions: slices.Clone(m.ChannelMentions),
			ViaChannel:      slices.Clone(m.ViaChannel),
			SeqRefs:         slices.Clone(m.SeqRefs),
			Control:         m.Control,
		}
	}

	channels := make([]SwarmDashboardChannel, 0, len(b.Channels)+1)
	seenChan := map[string]bool{}
	for _, ch := range b.Channels {
		name := strings.TrimSpace(ch.Name)
		if name == "" {
			continue
		}
		lk := strings.ToLower(name)
		seenChan[lk] = true
		channels = append(channels, SwarmDashboardChannel{
			Name:         name,
			Topic:        ch.Topic,
			CreatedBy:    ch.CreatedBy,
			Archived:     ch.Archived,
			MessageCount: msgCountByChannel[lk],
		})
	}
	if !seenChan["main"] && msgCountByChannel["main"] > 0 {
		channels = append([]SwarmDashboardChannel{{
			Name:         "main",
			MessageCount: msgCountByChannel["main"],
		}}, channels...)
	}

	members := make([]SwarmDashboardMember, 0, len(b.Members))
	var prog SwarmDashboardProgress
	for _, m := range b.Members {
		lk := strings.ToLower(strings.TrimSpace(m.Name))
		killed := m.Killed || m.Terminated
		al, hasAlert := alertByMember[lk]
		blockKind, blockReason, alertText := "", "", ""
		if !killed && !m.IsRoleWorker {
			blockKind, blockReason = swarmBlockAttribution(m, al, hasAlert, msgsLoc)
			alertText = al.Text
		}
		chList := slices.Clone(m.Channels)
		if chList == nil {
			chList = []string{}
		}
		failureKind, failureText := "", ""
		if m.Failure != nil {
			failureKind, failureText = m.Failure.Kind, m.Failure.Text
		}
		dm := SwarmDashboardMember{
			Name:               m.Name,
			Role:               m.Role,
			Identity:           m.Identity,
			Kind:               m.Kind,
			Model:              cmp.Or(m.Model, m.AppliedModel, m.DesiredModel),
			DesiredModel:       m.DesiredModel,
			AppliedModel:       m.AppliedModel,
			Status:             m.Status,
			Phase:              m.Phase,
			DesiredState:       m.DesiredState,
			WorkspaceMode:      m.WorkspaceMode,
			Workspace:          m.Workspace,
			WakeMode:           m.WakeMode,
			Killed:             killed,
			IsRoleWorker:       m.IsRoleWorker,
			Channels:           chList,
			Posts:              m.Posts,
			LastPostSeq:        m.LastPostSeq,
			LastPostTime:       BoardShortTime(m.LastPostTs, m.LastPostTime, zone),
			Unread:             m.Unread,
			Steps:              m.Steps,
			WaitSince:          m.WaitSince,
			LastReadSeq:        m.LastReadSeq,
			LastNudgedSeq:      m.LastNudgedSeq,
			LastParkBlockedSeq: m.LastParkBlockedSeq,
			ConversationID:     m.ConversationID,
			Activity:           m.ActivityIn(locale),
			ActivityKind:       m.ActivityKind,
			Task:               taskByMember[lk],
			FailureKind:        failureKind,
			FailureText:        failureText,
			AlertSeverity:      m.AlertSeverity,
			AlertText:          alertText,
			BlockKind:          blockKind,
			BlockReason:        blockReason,
		}
		members = append(members, dm)

		if m.Kind == "coordinator" || m.Role == "coordinator" || m.IsRoleWorker {
			continue
		}
		prog.Total++
		switch {
		case dm.Killed:
			prog.Ended++
		case blockKind != "":
			prog.Blocked++
		case dm.Status == "working":
			prog.Working++
		default:
			prog.Waiting++
		}
	}
	if prog.Total > 0 {
		// 进度环展示「已推进（已结束 + 正在推进）占总成员数比例」，已结束成员全计、活跃推进计半步以区分完工与进行中。
		prog.Percent = min(100, (prog.Ended*100+prog.Working*50)/prog.Total)
	}

	return SwarmDashboard{
		Locale:        locale,
		Loaded:        b.Loaded,
		ID:            b.ID,
		Title:         b.Title,
		Subtitle:      b.SubtitleIn(locale, zone),
		Backend:       b.Backend,
		Head:          b.Head,
		Total:         b.Total,
		Omitted:       b.Omitted,
		WorkingCount:  b.WorkingCount,
		AlertCount:    b.AlertCount,
		Stale:         b.Stale,
		ReadError:     b.ReadError,
		ReadNotice:    b.ReadNotice(locale),
		LastPostTime:  BoardShortTime(latestPostTs, b.LastPostTime, zone),
		Plan:          b.Plan,
		Progress:      prog,
		StalledAlerts: stalled,
		Alerts:        alerts,
		Channels:      channels,
		Members:       members,
		Messages:      msgs,
	}
}

func swarmBlockAttribution(m SwarmBoardMember, al SwarmDashboardAlert, hasAlert bool, msgs locales.Messages) (kind, reason string) {
	if m.Killed || m.Terminated || m.IsRoleWorker {
		return "", ""
	}
	if m.Failure != nil {
		if m.Failure.Kind == "quota" {
			return "quota", cmp.Or(strings.TrimSpace(m.Failure.Text), msgs.SwarmBlockQuota())
		}
		return "error", cmp.Or(strings.TrimSpace(m.Failure.Text), msgs.SwarmBlockError())
	}
	if hasAlert {
		switch al.Kind {
		case "stuck":
			return "stuck", cmp.Or(al.Text, al.Detail)
		case "quota":
			return "quota", cmp.Or(al.Text, al.Detail, msgs.SwarmBlockQuota())
		case "error":
			return "error", cmp.Or(al.Text, al.Detail, msgs.SwarmBlockError())
		}
	}
	if m.Status == "waiting" && m.LastParkBlockedSeq > 0 {
		return "park_blocked", msgs.SwarmBlockPark(m.LastParkBlockedSeq)
	}
	if m.Status == "waiting" && m.Unread > 0 {
		return "unread_wait", msgs.SwarmBlockUnread(m.Unread, m.LastReadSeq)
	}
	if m.Status == "waiting" && m.LastNudgedSeq > m.LastReadSeq && m.LastNudgedSeq > 0 {
		return "nudge_wait", msgs.SwarmBlockNudged(m.LastNudgedSeq)
	}
	return "", ""
}
