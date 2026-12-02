package hub

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// String 返回活动状态跨端共用的协议名称。
func (a Activity) String() string {
	switch a {
	case Waiting:
		return "waiting"
	case Answering:
		return "answering"
	case Background:
		return "background"
	case Unread:
		return "unread"
	case Idle:
		return "idle"
	default:
		return ""
	}
}

// String 返回搜索进度的跨端共用名称。
func (p SearchProgress) String() string {
	switch p {
	case SearchRunning:
		return "running"
	case SearchDone:
		return "done"
	case SearchPartial:
		return "partial"
	case SearchFailed:
		return "failed"
	default:
		return ""
	}
}

// String 返回会话提醒种类的跨端共用名称。
func (k AlertKind) String() string {
	switch k {
	case AlertFinished:
		return "finished"
	case AlertWaiting:
		return "waiting"
	case AlertSettled:
		return "settled"
	default:
		return ""
	}
}

// IsSameSession 判断 a 与 b 是否指向同一台设备的同一个非空会话。
func IsSameSession(a, b hostlink.Session) bool {
	return a.ID != "" && sameSession(a, b)
}

// LocalFromState 从对话实时状态提取会话行角标所需的本地运行信息。
func LocalFromState(st chat.State) Local {
	return Local{
		Waiting: len(st.Prompts) > 0,
		Busy:    st.Busy,
		Tasks:   st.RunningTasks(),
	}
}

// MergeCurrentSession 合并聊天页上的会话与实时对话状态（新对话拿到会话号、标题、工作目录或工具后立即体现到侧栏）。
func MergeCurrentSession(ch *Chat, st *chat.State) hostlink.Session {
	if ch == nil {
		return hostlink.Session{}
	}
	s := ch.Session
	if st == nil {
		s.Harness = sessionproto.NormalizeHarness(s.Harness)
		return s
	}
	if st.Session != "" {
		s.ID = st.Session
	}
	if s.Title == "" {
		s.Title = st.Title
	}
	if st.Cwd != "" {
		s.Cwd = st.Cwd
	}
	if st.Harness != "" {
		s.Harness = st.Harness
	}
	s.Harness = sessionproto.NormalizeHarness(s.Harness)
	return s
}

// SessionTitle 返回会话行标题：优先用 SessionLabel，空白时回退到 untitled。
func SessionTitle(s hostlink.Session, locale, untitled string) string {
	if t := strings.TrimSpace(SessionLabel(s, locale)); t != "" {
		return t
	}
	return untitled
}

// RowStatus 统一计算会话 s 在侧栏行尾的状态角标：
// 正在查看的当前会话确认框就在眼前，等确认（Waiting）统一降为回答中（Answering），两端保持一致。
func (h *Hub) RowStatus(s hostlink.Session, isCurrent bool, local Local) Status {
	if !isCurrent {
		local = Local{}
	}
	st := h.Status(s, local)
	if isCurrent && st.Activity == Waiting {
		st.Activity = Answering
	}
	return st
}

// SessionRow 是一行会话的跨端共用投影（标题、位置、设备名、时间、置顶、角标状态、搜索片段、草稿预览）。
type SessionRow struct {
	Session  hostlink.Session
	Backend  string
	ID       string
	Harness  string
	Title    string
	Place    string
	Device   string
	Updated  int64
	Pinned   bool
	Current  bool
	External bool
	Ended    bool
	Archived bool
	Status   Status
	Activity string
	Tasks    int
	Snippet  string
	Draft    string
	// Today：按时间排序时它归「今天」那组（置顶了也照算）；只有 SessionRows 填，手动排序时为假。
	Today bool
}

// SessionRow 计算单行会话的展示状态，供 Windows 与 iOS/Android 核心桥共用。
func (h *Hub) SessionRow(s, current hostlink.Session, local Local, locale, draft string) SessionRow {
	s.Harness = sessionproto.NormalizeHarness(s.Harness)
	isCurrent := IsSameSession(s, current)
	status := h.RowStatus(s, isCurrent, local)
	return SessionRow{
		Session:  s,
		Backend:  s.Backend,
		ID:       s.ID,
		Harness:  s.Harness,
		Title:    SessionLabel(s, locale),
		Place:    s.Place(),
		Device:   h.Name(s.Backend),
		Updated:  s.Updated,
		Pinned:   h.Pinned(s),
		Current:  isCurrent,
		External: s.External,
		Ended:    s.Ended,
		Archived: s.Archived,
		Status:   status,
		Activity: status.Activity.String(),
		Tasks:    status.Tasks,
		Snippet:  h.Snippet(s),
		Draft:    draft,
	}
}

// SessionRows 按当前搜索或排序状态一次性生成所有可见会话行的展示状态。列表已照所选的排序排好，各端照这个先后画。
func (h *Hub) SessionRows(now time.Time, current hostlink.Session, local Local, locale string, draftOf func(sessionID string) string) []SessionRow {
	var list []hostlink.Session
	if h.Searching() {
		list = h.Results(current, now)
	} else {
		list = h.Ordered(now, current)
	}
	mode, today := h.Sort(), startOfDay(now)
	rows := make([]SessionRow, 0, len(list))
	for _, s := range list {
		draft := ""
		if draftOf != nil {
			draft = draftOf(s.ID)
		}
		row := h.SessionRow(s, current, local, locale, draft)
		row.Today = inToday(mode, s, today)
		rows = append(rows, row)
	}
	return rows
}

// SessionGroupKind 是侧栏分组种类。
type SessionGroupKind string

const (
	GroupPinned  SessionGroupKind = "pinned"
	GroupToday   SessionGroupKind = "today"
	GroupEarlier SessionGroupKind = "earlier"
	GroupChats   SessionGroupKind = "chats"
)

// SessionGroup 是侧栏的一个非空会话分组。
type SessionGroup struct {
	Kind     SessionGroupKind
	Sessions []hostlink.Session
}

// VisibleGroups 返回按统一展示顺序排列的所有非空会话分组（置顶 → 今天 → 更早 → 对话）。
func (h *Hub) VisibleGroups(now time.Time, current hostlink.Session) []SessionGroup {
	g := h.Groups(now, current)
	all := []SessionGroup{
		{Kind: GroupPinned, Sessions: g.Pinned},
		{Kind: GroupToday, Sessions: g.Today},
		{Kind: GroupEarlier, Sessions: g.Earlier},
		{Kind: GroupChats, Sessions: g.Chats},
	}
	out := make([]SessionGroup, 0, len(all))
	for _, item := range all {
		if len(item.Sessions) > 0 {
			out = append(out, item)
		}
	}
	return out
}
