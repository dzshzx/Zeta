package mobile

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/locales"
)

// OptionalField 表示增量补丁中的一个可省略字段：
//   - Set 为假（零值）：经 omitzero 在 JSON 中完全省略，表示未变化，客户端保留旧值；
//   - Set 为真：无论 Value 为空切片还是 nil，均显式写出到 JSON（[] 或 null），通知客户端替换或清空。
type OptionalField[T any] struct {
	Set   bool
	Value T
}

// SomeField 构造显式写出的 OptionalField。
func SomeField[T any](v T) OptionalField[T] {
	return OptionalField[T]{Set: true, Value: v}
}

// SomeSlice 构造显式写出的切片 OptionalField（nil 规范为空切片 []，保证 JSON 写出 [] 而非 null）。
func SomeSlice[T any](v []T) OptionalField[[]T] {
	if v == nil {
		v = []T{}
	}
	return OptionalField[[]T]{Set: true, Value: v}
}

// IsZero 供 encoding/json 的 omitzero 判定是否省略本字段。
func (o OptionalField[T]) IsZero() bool { return !o.Set }

// MarshalJSON 直接按 Value 编码（omitzero 仅在 Set 为真时调用）。
func (o OptionalField[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(o.Value)
}

// UnmarshalJSON 在 JSON 键出现时置 Set 为真并解码 Value（包括显式 [] 或 null）。
func (o *OptionalField[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	return json.Unmarshal(data, &o.Value)
}

// State 是全量状态快照（state.delta 在 full:true 时的 state 字段）：界面要画的全部，字都已按界面语言出好。
type State struct {
	// Seq 是单调递增的状态序号，供增量拉取（state.delta）与全量对齐使用。
	Seq     uint64   `json:"seq"`
	Devices []Device `json:"devices"`
	// LocalName 是本机的自定义设备名（无本机 Debian 环境、Devices 里不含 local 时也供 Android 端读取），空时省略。
	LocalName string `json:"local_name,omitempty"`
	// BusySendMode 是回复进行中发新消息的默认行为（after_step / interrupt / after_turn），零值省略。
	BusySendMode string `json:"busy_send_mode,omitempty"`
	// Listed 是会话列表列的哪台设备，空是全部设备；Backend 是新对话开在哪台。
	Listed  string `json:"listed"`
	Backend string `json:"backend"`
	// Sessions 按手动位置 Rank 降序排好（置顶的不提前），界面照这个先后画、按 Pinned 分「置顶 / 对话」两组，不自己排；Problem 是没读成会话列表的原因。
	Sessions []Session `json:"sessions"`
	Problem  string    `json:"problem"`
	// ForegroundConvID 是聊天窗格当前看着的对话编号，空表示没有前台对话。
	ForegroundConvID string `json:"foreground_conv_id"`
	// Conversations 是中枢当前全部活跃对话（前台与后台统一走同一通道，按 ConvID 排序）。
	Conversations []Chat `json:"conversations"`
	// Side 是侧栏的其余部分（sessions.go）：排序、搜索、后台对话、提醒。
	Side Side `json:"side"`
}

// ForegroundChat 返回当前前台对话指针；无前台对话或不在 Conversations 中时返回 nil。
func (s State) ForegroundChat() *Chat {
	if s.ForegroundConvID == "" {
		return nil
	}
	for i := range s.Conversations {
		if s.Conversations[i].ConvID == s.ForegroundConvID {
			return &s.Conversations[i]
		}
	}
	return nil
}

// ConvByID 按 convID 查找活跃对话；找不到时返回 nil。
func (s State) ConvByID(id string) *Chat {
	if id == "" {
		return nil
	}
	for i := range s.Conversations {
		if s.Conversations[i].ConvID == id {
			return &s.Conversations[i]
		}
	}
	return nil
}

// Device 是一台设备。
type Device struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	CustomName     string `json:"custom_name,omitempty"`
	Hostname       string `json:"hostname,omitempty"`
	Target         string `json:"target"`
	Home           string `json:"home"`
	DefaultCwd     string `json:"default_cwd,omitempty"`
	Off            bool   `json:"off"`
	HostKey        string `json:"host_key,omitempty"`
	Fingerprint    string `json:"fingerprint"`
	Via            string `json:"via,omitempty"`
	Key            string `json:"key,omitempty"`
	DefaultHarness string `json:"default_harness,omitempty"`
	Unavailable    string `json:"unavailable,omitempty"`
	// NeedsDebian 报告这台设备是否依赖手机本机 Debian 环境（local 本身或经 Debian 连接的远程主机）。
	NeedsDebian bool `json:"needs_debian"`
	// Harnesses 是这台的工具描述（连上过它的核心时是它下发的，否则是中枢编进去的），叫法已按界面语言说好（harnesses.go）。
	Harnesses *[]sessionproto.HarnessInfo `json:"harnesses"`
}

// Session 是会话列表的一行。
type Session struct {
	Backend  string `json:"backend"`
	ID       string `json:"id"`
	Harness  string `json:"harness"`
	Title    string `json:"title"`
	Place    string `json:"place"`
	Updated  int64  `json:"updated"`
	Pinned   bool   `json:"pinned"`
	External bool   `json:"external"`
	Ended    bool   `json:"ended"`
	Archived bool   `json:"archived"`
	// Activity、Tasks 是行尾的状态（hub.Status，见 sessions.go 的 activityName）；Snippet 是搜索时内容里命中处的片段。
	Activity string `json:"activity"`
	Tasks    int    `json:"tasks"`
	Snippet  string `json:"snippet"`
	// Draft 是这个会话存着的没发出的草稿的一行预览（输入栏正跟着的那个不算），没有时为空。
	Draft string `json:"draft"`
	// 以下可选字段供 Android 会话列表展示（零值省略）。
	File        string `json:"file,omitempty"`
	Cwd         string `json:"cwd,omitempty"`
	Preview     string `json:"preview,omitempty"`
	PreviewCode string `json:"preview_code,omitempty"`
	SessionLink string `json:"session_link,omitempty"`
}

// Chat 是一条活跃对话的投影（前台与后台共用）。Items 是按游标切片的条目增量：Full 时第一项是整份，界面依次套上。
// 可省略大字段（Prompts、Tasks、Todos、Artifacts、Swarm、AgentTree、Workflows、SwarmCrew、Composer、Commands、RawQueued）
// 统一使用 OptionalField + omitzero：全量快照与发生变更时显式写出（清空写出 [] 或 null），未变化时从 JSON 中省略。
type Chat struct {
	ConvID           string `json:"conv_id,omitempty"`
	Backend          string `json:"backend"`
	Session          string `json:"session"`
	Harness          string `json:"harness"`
	CanSwitchHarness bool   `json:"can_switch_harness"`
	Title            string `json:"title"`
	// Untitled：对话还没有标题，Title 是中枢补的占位字（「新对话」）；顶栏据此改写「工具 · 模型」。
	Untitled     bool                                  `json:"untitled,omitempty"`
	Cwd          string                                `json:"cwd"`
	Off          bool                                  `json:"off,omitempty"`
	Opening      bool                                  `json:"opening"`
	Parked       bool                                  `json:"parked,omitempty"`
	Problem      string                                `json:"problem"`
	LinkProblem  string                                `json:"link_problem"`
	Connected    bool                                  `json:"connected"`
	Busy         bool                                  `json:"busy"`
	Blocked      bool                                  `json:"blocked"`
	Status       string                                `json:"status"`
	TurnActivity *chat.TurnActivity                    `json:"turn_activity,omitempty"`
	Model        string                                `json:"model"`
	Earlier      int                                   `json:"earlier"`
	Prompts      OptionalField[[]prompt.Prompt]        `json:"prompts,omitzero"`
	Items        []chat.ItemsChange                    `json:"items"`
	Tasks        OptionalField[[]tasks.Task]           `json:"tasks,omitzero"`
	Todos        OptionalField[[]Todo]                 `json:"todos,omitzero"`
	Artifacts    OptionalField[[]coreapi.ArtifactInfo] `json:"artifacts,omitzero"`
	Swarm        OptionalField[*coreapi.SwarmState]    `json:"swarm,omitzero"`
	AgentTree    OptionalField[*ChatAgentTree]         `json:"agent_tree,omitzero"`
	// Workflows、SwarmCrew 是对话里的各次工作流和协同队伍（chat.WorkflowRun、chat.SwarmCrew），画输入框上方的进度条和聊天里的记录行。
	Workflows        OptionalField[[]chat.WorkflowRun]        `json:"workflows,omitzero"`
	SwarmCrew        OptionalField[*chat.SwarmCrew]           `json:"swarm_crew,omitzero"`
	CrewRecords      OptionalField[map[string]chat.CrewGroup] `json:"crew_records,omitzero"`
	ActiveTasks      int                                      `json:"active_tasks,omitempty"`
	Background       *chat.BackgroundStatus                   `json:"background,omitempty"`
	WatchedRev       uint64                                   `json:"watched_rev,omitempty"`
	Process          bool                                     `json:"process"`
	CanEnd           bool                                     `json:"can_end,omitempty"`
	Composer         OptionalField[*Composer]                 `json:"composer,omitzero"`
	CanRewind        bool                                     `json:"can_rewind"`
	Rewinding        bool                                     `json:"rewinding"`
	EarlierLoading   bool                                     `json:"earlier_loading"`
	Occupant         *sessionproto.Occupancy                  `json:"occupant"`
	Handing          bool                                     `json:"handing"`
	HandoffProblem   string                                   `json:"handoff_problem"`
	Handoff          *chat.HandoffCard                        `json:"handoff,omitempty"`
	SessionLink      string                                   `json:"session_link,omitempty"`
	Key              string                                   `json:"key,omitempty"`
	LoadingHistory   bool                                     `json:"loading_history,omitempty"`
	ChosenModel      string                                   `json:"chosen_model,omitempty"`
	ModelFromSession bool                                     `json:"model_from_session,omitempty"`
	ConvMode         *chat.Mode                               `json:"conv_mode,omitempty"`
	Commands         OptionalField[[]chat.Command]            `json:"commands,omitzero"`
	LastActivity     int64                                    `json:"last_activity,omitempty"`
	RawQueued        OptionalField[[]coreapi.Message]         `json:"raw_queued,omitzero"`
	Recalled         *coreapi.Message                         `json:"recalled,omitempty"`
}

// chatFieldMask 控制单次 Chat 投影中哪几个可省略大字段需要显式填充输出。
type chatFieldMask struct {
	commands  bool
	composer  bool
	tasks     bool
	todos     bool
	artifacts bool
	swarm     bool
	agentTree bool
	crews     bool // Workflows 和 SwarmCrew
	prompts   bool
	rawQueued bool
}

var allChatFields = chatFieldMask{
	commands: true, composer: true, tasks: true, todos: true,
	artifacts: true, swarm: true, agentTree: true, crews: true, prompts: true, rawQueued: true,
}

func (m chatFieldMask) any() bool {
	return m.commands || m.composer || m.tasks || m.todos ||
		m.artifacts || m.swarm || m.agentTree || m.crews || m.prompts || m.rawQueued
}

func (c *Core) device(x sshlink.Host) Device {
	h := c.hub
	return Device{
		ID:             x.ID,
		Name:           x.Name(),
		CustomName:     x.CustomName,
		Hostname:       x.Hostname,
		Target:         x.Target,
		Home:           x.Home,
		DefaultCwd:     x.DefaultCwd,
		Off:            x.Off,
		HostKey:        x.HostKey,
		Fingerprint:    x.Fingerprint(),
		Via:            x.Via,
		Key:            x.Key,
		DefaultHarness: h.DefaultHarness(x.ID),
		Unavailable:    h.Unavailable(x.ID),
		NeedsDebian:    h.NeedsDebian(x.ID),
		Harnesses:      c.harnesses(x.ID),
	}
}

func (c *Core) buildDevices() []Device {
	hosts := c.hub.Hosts()
	out := make([]Device, 0, len(hosts))
	for _, x := range hosts {
		out = append(out, c.device(x))
	}
	return out
}

func (c *Core) buildSessions(locale string) []Session {
	h := c.hub
	var current hostlink.Session
	var local hub.Local
	var activeDraftKey string
	if ch := h.Conv(h.ForegroundID()); ch != nil {
		current = ch.Session
		if ch.Conv != nil {
			s := ch.Conv.State()
			local = hub.LocalFromState(s)
			if c.draftBook != nil {
				activeDraftKey = draftKey(ch, s)
			}
		}
	}
	rows := h.SessionRows(c.Now(), current, local, locale, func(id string) string {
		return c.rowDraft(id, activeDraftKey)
	})
	out := make([]Session, 0, len(rows))
	for _, r := range rows {
		out = append(out, Session{
			Backend:     r.Backend,
			ID:          r.ID,
			Harness:     r.Harness,
			Title:       r.Title,
			Place:       r.Place,
			Updated:     r.Updated,
			Pinned:      r.Pinned,
			External:    r.External,
			Ended:       r.Ended,
			Archived:    r.Archived,
			Activity:    r.Activity,
			Tasks:       r.Tasks,
			Snippet:     r.Snippet,
			Draft:       r.Draft,
			File:        r.Session.File,
			Cwd:         r.Session.Cwd,
			Preview:     r.Session.Preview,
			PreviewCode: r.Session.PreviewCode,
			SessionLink: h.RowLink(r.Session),
		})
	}
	return out
}

func (c *Core) buildChat(ch *hub.Chat, isFG bool, u *chat.Update, mask chatFieldMask, fullItems bool, locale string) Chat {
	h := c.hub
	out := Chat{
		ConvID:         ch.ConvID,
		Backend:        ch.Backend,
		Session:        ch.Session.ID,
		Harness:        ch.Harness(),
		Title:          hub.SessionLabel(ch.Session, locale),
		Cwd:            ch.Session.Cwd,
		Off:            h.Off(ch.Backend),
		Opening:        ch.Opening,
		Parked:         ch.Parked,
		Problem:        cmp.Or(locales.ErrorText(ch.Problem), locales.ErrorText(ch.CwdProblem)),
		LinkProblem:    h.ConvLinkProblem(ch.ConvID),
		Handing:        ch.Handoff.Handing,
		HandoffProblem: locales.ErrorText(ch.Handoff.Problem),
		SessionLink:    h.ChatLink(ch),
		Items:          []chat.ItemsChange{},
	}
	if ch.Conv == nil || u == nil {
		// 对话处于停泊态（Parked）或增量重接（fullItems=false）时保持 Items 为空切片 []，绝不下发 [{Full:true, Items:[]}] 清空客户端本地缓存；
		// 仅首次新建/切入离线占位（!Parked && fullItems）下发空全量以清空上一对话。
		if fullItems && !ch.Parked {
			out.Items = []chat.ItemsChange{{Full: true, Items: []items.Item{}}}
		}
		fillEmptyChatFields(&out, mask)
		return out
	}

	s := u.State
	out.Process = s.Process
	out.CanEnd = s.CanEnd()
	out.Harness = sessionproto.NormalizeHarness(s.Harness)
	out.Session = cmp.Or(s.Session, out.Session)
	out.Title = cmp.Or(s.Title, out.Title)
	if out.Title == "" {
		out.Title = locales.ChatNewTitle()
		out.Untitled = true
	}
	out.Cwd = cmp.Or(s.Cwd, out.Cwd)
	out.Connected, out.Busy, out.Blocked, out.Earlier = u.Connected, u.Busy, s.Blocked, s.Earlier
	out.Status = s.StatusIn(locale)
	out.TurnActivity = u.TurnActivity
	out.Model = s.ReportedModel
	out.CanRewind, out.Rewinding, out.EarlierLoading, out.Occupant = s.CanRewind, s.Rewinding, s.EarlierLoading, s.Occupant
	if s.Blocked {
		card := chat.BuildHandoffCard(s.Occupant, out.Handing, out.HandoffProblem, h.Harnesses(ch.Backend), locale)
		out.Handoff = &card
	}
	out.CanSwitchHarness = ch.Session.ID == "" && u.CanSwitchHarness
	out.ActiveTasks = s.ActiveBackgroundCount()
	bg := u.Background
	out.Background = &bg
	out.WatchedRev = u.Revs.Watched

	fillAndroidScalarFields(&out, s)
	// fullItems 的调用方都用 ReadSince(0, 0, true) 读出 u，那份 Full 条目是锁内新克隆的，归这里独占
	appendChatDeltas(&out, u, fullItems, locale)
	c.fillChatLargeFields(&out, ch, isFG, u, mask, locale)
	return out
}

// appendChatDeltas 把 u 的条目变化按界面语言出字后追加到 out。owned 为真时 u.Items 的条目切片归调用方独占
// （ReadSince 的 forceFull 读取），就地出字；否则它们是对话变更日志里的原件，出字改在副本上。
func appendChatDeltas(out *Chat, u *chat.Update, owned bool, locale string) {
	for _, change := range u.Items {
		if len(change.Items) > 0 {
			if owned {
				saidInPlace(change.Items, locale)
			} else {
				change.Items = said(change.Items, locale)
			}
		}
		if change.StepPatch != nil {
			change.StepPatch = saidStepPatch(change.StepPatch, locale)
		}
		out.Items = append(out.Items, change)
	}
}

func fillEmptyChatFields(out *Chat, mask chatFieldMask) {
	if mask.prompts {
		out.Prompts = SomeSlice[prompt.Prompt](nil)
	}
	if mask.tasks {
		out.Tasks = SomeSlice[tasks.Task](nil)
	}
	if mask.todos {
		out.Todos = SomeSlice[Todo](nil)
	}
	if mask.artifacts {
		out.Artifacts = SomeSlice[coreapi.ArtifactInfo](nil)
	}
	if mask.swarm {
		out.Swarm = SomeField[*coreapi.SwarmState](nil)
	}
	if mask.agentTree {
		out.AgentTree = SomeField[*ChatAgentTree](nil)
	}
	if mask.crews {
		out.Workflows = SomeSlice[chat.WorkflowRun](nil)
		out.SwarmCrew = SomeField[*chat.SwarmCrew](nil)
		out.CrewRecords = SomeField[map[string]chat.CrewGroup](nil)
	}
	if mask.composer {
		out.Composer = SomeField[*Composer](nil)
	}
	if mask.commands {
		out.Commands = SomeSlice[chat.Command](nil)
	}
	if mask.rawQueued {
		out.RawQueued = SomeSlice[coreapi.Message](nil)
	}
}

func (c *Core) fillChatLargeFields(out *Chat, ch *hub.Chat, isFG bool, u *chat.Update, mask chatFieldMask, locale string) {
	s := u.State
	if mask.prompts {
		var list []prompt.Prompt
		if s.Prompts != nil {
			list = promptsSaid(s.Prompts, locale)
		}
		out.Prompts = SomeSlice(list)
	}
	if mask.tasks {
		out.Tasks = SomeSlice(s.Tasks)
	}
	if mask.todos {
		out.Todos = SomeSlice(projectTodos(s.Todos, locale))
	}
	if mask.artifacts {
		out.Artifacts = SomeSlice(s.Artifacts)
	}
	if mask.swarm {
		out.Swarm = SomeField(chatSwarm(s.Swarm))
	}
	if mask.agentTree {
		out.AgentTree = SomeField(chatAgentTree(s.AgentTree, s.Swarm, s.Process, locale))
	}
	if mask.crews {
		out.Workflows = SomeSlice(s.WorkflowRuns(locale))
		out.SwarmCrew = SomeField(s.SwarmCrew(locale))
	}
	if mask.crews || slices.ContainsFunc(u.Items, func(ch chat.ItemsChange) bool { return ch.Append == nil }) {
		out.CrewRecords = SomeField(u.CrewRecords)
	}
	if mask.commands {
		out.Commands = SomeSlice(s.Commands)
	}
	if mask.rawQueued {
		out.RawQueued = SomeSlice(s.Queued)
	}
	if mask.composer {
		var comp *Composer
		if isFG {
			comp = c.projectComposer(ch, s, u.CanSwitchHarness, locale)
		}
		out.Composer = SomeField(comp)
	}
}

func projectTodos(src []sessionproto.Todo, locale string) []Todo {
	todos := make([]Todo, 0, len(src))
	for _, t := range src {
		todos = append(todos, Todo{Key: t.Key, Content: t.ContentIn(locale), ActiveForm: t.ActiveFormIn(locale), Status: t.Status})
	}
	return todos
}

// chatSwarm 是对话状态里的协同工作板；还没有成员时 members 写成空数组，界面按数组解码。
func chatSwarm(s *coreapi.SwarmState) *coreapi.SwarmState {
	if s == nil || s.Members != nil {
		return s
	}
	out := *s
	out.Members = []coreapi.SwarmMember{}
	return &out
}

func fillAndroidScalarFields(out *Chat, s chat.State) {
	out.Key = s.Key
	out.LoadingHistory = s.LoadingHistory
	if s.Model != nil {
		out.ChosenModel = *s.Model
	} else if out.Session != "" {
		out.ModelFromSession = true
	}
	if s.Mode.User != "" || s.Mode.Process != "" {
		m := s.Mode
		out.ConvMode = &m
	}
	out.LastActivity = s.LastActivity
	out.Recalled = s.Recalled
}

// said 把条目里核心按种类码写的字（提示、工具结果、工具调用的标题）换成界面语言说的，界面只管显示 text、result、title。改的是副本。
func said(list []items.Item, locale string) []items.Item {
	out := slices.Clone(list)
	saidInPlace(out, locale)
	return out
}

// saidInPlace 同 said，但直接改 list 里的条目（list 须归调用方独占）。条目的 Steps 可能和对话里的那份共用底层数组，
// 只在确有一步的字要换时才克隆。
func saidInPlace(list []items.Item, locale string) {
	for i := range list {
		it := &list[i]
		it.Text = it.Said(locale)
		cloned := false
		for j := range it.Steps {
			s := it.Steps[j]
			result, title := s.ResultSaid(locale), s.TitleSaid(locale)
			if result == s.Result && title == s.Title {
				continue
			}
			if !cloned {
				it.Steps = slices.Clone(it.Steps)
				cloned = true
			}
			it.Steps[j].Result, it.Steps[j].Title = result, title
		}
	}
}

// saidStepPatch 按界面语言出字一份 StepPatch 副本，避免就地改写对话变更日志里的步骤原件。
func saidStepPatch(sp *items.StepPatch, locale string) *items.StepPatch {
	if sp == nil {
		return nil
	}
	out := *sp
	if len(sp.Updates) > 0 {
		out.Updates = slices.Clone(sp.Updates)
		for i := range out.Updates {
			out.Updates[i].Step = stepSaid(out.Updates[i].Step, locale)
		}
	}
	if len(sp.Append) > 0 {
		out.Append = slices.Clone(sp.Append)
		for i := range out.Append {
			out.Append[i] = stepSaid(out.Append[i], locale)
		}
	}
	return &out
}

func stepSaid(s items.Step, locale string) items.Step {
	s.Result = s.ResultSaid(locale)
	s.Title = s.TitleSaid(locale)
	return s
}
