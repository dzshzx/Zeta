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
	// DevicesDegraded 为真表示启动读取设置文件失败（损坏或不可读），当前设备列表是降级空清单，客户端不应据此清理定时任务等远端附属配置。
	DevicesDegraded bool `json:"devices_degraded,omitempty"`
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
	ID                               string                         `json:"id"`
	Name                             string                         `json:"name"`
	CustomName                       string                         `json:"custom_name,omitempty"`
	Hostname                         string                         `json:"hostname,omitempty"`
	Target                           string                         `json:"target"`
	Home                             string                         `json:"home"`
	DefaultCwd                       string                         `json:"default_cwd,omitempty"`
	Off                              bool                           `json:"off"`
	HostKey                          string                         `json:"host_key,omitempty"`
	Fingerprint                      string                         `json:"fingerprint"`
	Key                              string                         `json:"key,omitempty"`
	DefaultHarness                   string                         `json:"default_harness,omitempty"`
	AutoTitle                        bool                           `json:"auto_title"`
	NextSuggestion                   bool                           `json:"next_suggestion"`
	IdleMinutes                      int                            `json:"idle_minutes"`
	ThinkingTranslateEnabled         bool                           `json:"thinking_translate_enabled,omitempty"`
	ThinkingTranslateBaseURL         string                         `json:"thinking_translate_base_url,omitempty"`
	ThinkingTranslateModel           string                         `json:"thinking_translate_model,omitempty"`
	ThinkingTranslateReasoningEffort string                         `json:"thinking_translate_reasoning_effort,omitempty"`
	ThinkingTranslateHasKey          bool                           `json:"thinking_translate_has_key,omitempty"`
	ThinkingTranslateKeyRev          uint64                         `json:"thinking_translate_key_rev,omitempty"`
	FastGUIEnabled                   bool                           `json:"fastgui_enabled,omitempty"`
	FastGUIActiveID                  string                         `json:"fastgui_active_id,omitempty"`
	FastGUIEndpoints                 []sessionproto.FastGUIEndpoint `json:"fastgui_endpoints,omitempty"`
	FastGUIMaxTurns                  int                            `json:"fastgui_max_turns,omitempty"`
	SettingsReady                    bool                           `json:"settings_ready,omitempty"`
	Unavailable                      string                         `json:"unavailable,omitempty"`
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
	CanEnd   bool   `json:"can_end"`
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
	Workflows          OptionalField[[]chat.WorkflowRun]        `json:"workflows,omitzero"`
	SwarmCrew          OptionalField[*chat.SwarmCrew]           `json:"swarm_crew,omitzero"`
	CrewRecords        OptionalField[map[string]chat.CrewGroup] `json:"crew_records,omitzero"`
	ActiveTasks        int                                      `json:"active_tasks,omitempty"`
	AgentControl       string                                   `json:"agent_control,omitempty"`
	StoppableSubagents []string                                 `json:"stoppable_subagents,omitempty"`
	Background         *chat.BackgroundStatus                   `json:"background,omitempty"`
	TaskOutputRev      uint64                                   `json:"task_output_rev,omitempty"`
	SubagentRev        uint64                                   `json:"subagent_rev,omitempty"`
	SwarmBoardRev      uint64                                   `json:"swarm_board_rev,omitempty"`
	AgentTreeBoardRev  uint64                                   `json:"agent_tree_board_rev,omitempty"`
	WorkflowRev        uint64                                   `json:"workflow_rev,omitempty"`
	Process            bool                                     `json:"process"`
	CanEnd             bool                                     `json:"can_end,omitempty"`
	Composer           OptionalField[*Composer]                 `json:"composer,omitzero"`
	ConfigOptions      OptionalField[[]chat.ConfigOption]       `json:"config_options,omitzero"`
	StopReason         string                                   `json:"stop_reason,omitempty"`
	NextSuggestion     string                                   `json:"next_suggestion"`
	EarlierLoading     bool                                     `json:"earlier_loading"`
	Occupant           *sessionproto.Occupancy                  `json:"occupant"`
	Handing            bool                                     `json:"handing"`
	HandoffProblem     string                                   `json:"handoff_problem"`
	Handoff            *chat.HandoffCard                        `json:"handoff,omitempty"`
	SessionLink        string                                   `json:"session_link,omitempty"`
	Key                string                                   `json:"key,omitempty"`
	LoadingHistory     bool                                     `json:"loading_history,omitempty"`
	ChosenModel        string                                   `json:"chosen_model,omitempty"`
	ConvMode           *chat.Mode                               `json:"conv_mode,omitempty"`
	Commands           OptionalField[[]chat.Command]            `json:"commands,omitzero"`
	LastActivity       int64                                    `json:"last_activity,omitempty"`
	RawQueued          OptionalField[[]coreapi.Message]         `json:"raw_queued,omitzero"`
	Recalled           *coreapi.Message                         `json:"recalled,omitempty"`
}

type chatFieldMask struct {
	commands      bool
	composer      bool
	configOptions bool
	tasks         bool
	todos         bool
	artifacts     bool
	swarm         bool
	agentTree     bool
	crews         bool
	recordSteps   bool
	prompts       bool
	rawQueued     bool
}

var allChatFields = chatFieldMask{
	commands: true, composer: true, configOptions: true, tasks: true, todos: true,
	artifacts: true, swarm: true, agentTree: true, crews: true, prompts: true, rawQueued: true,
}

func (m chatFieldMask) any() bool {
	return m.commands || m.composer || m.configOptions || m.tasks || m.todos ||
		m.artifacts || m.swarm || m.agentTree || m.crews || m.recordSteps || m.prompts || m.rawQueued
}

func (c *Core) device(x sshlink.Host) Device {
	h := c.hub
	cs, ready := h.CoreSettings(x.ID)
	return Device{
		ID:                               x.ID,
		Name:                             x.Name(),
		CustomName:                       x.CustomName,
		Hostname:                         x.Hostname,
		Target:                           x.Target,
		Home:                             x.Home,
		DefaultCwd:                       x.DefaultCwd,
		Off:                              x.Off,
		HostKey:                          x.HostKey,
		Fingerprint:                      x.Fingerprint(),
		Key:                              x.Key,
		DefaultHarness:                   cs.DefaultHarness,
		AutoTitle:                        cs.AutoTitle,
		NextSuggestion:                   cs.NextSuggestion,
		IdleMinutes:                      cs.IdleMinutes,
		ThinkingTranslateEnabled:         cs.ThinkingTranslateEnabled,
		ThinkingTranslateBaseURL:         cs.ThinkingTranslateBaseURL,
		ThinkingTranslateModel:           cs.ThinkingTranslateModel,
		ThinkingTranslateReasoningEffort: cs.ThinkingTranslateReasoningEffort,
		ThinkingTranslateHasKey:          cs.ThinkingTranslateHasKey,
		ThinkingTranslateKeyRev:          cs.ThinkingTranslateKeyRev,
		FastGUIEnabled:                   cs.FastGUIEnabled,
		FastGUIActiveID:                  cs.FastGUIActiveID,
		FastGUIEndpoints:                 cs.FastGUIEndpoints,
		FastGUIMaxTurns:                  cs.FastGUIMaxTurns,
		SettingsReady:                    ready,
		Unavailable:                      h.Unavailable(x.ID),
		Harnesses:                        c.harnesses(x.ID),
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
		s := mobileSessionFromHostlink(r.Session)
		s.Backend = r.Backend
		s.ID = r.ID
		s.Harness = r.Harness
		s.Title = r.Title
		s.Place = r.Place
		s.Updated = r.Updated
		s.Pinned = r.Pinned
		s.External = r.External
		s.CanEnd = r.CanEnd
		s.Ended = r.Ended
		s.Archived = r.Archived
		s.Activity = r.Activity
		s.Tasks = r.Tasks
		s.Snippet = r.Snippet
		s.Draft = r.Draft
		s.SessionLink = h.RowLink(r.Session)
		out = append(out, s)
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
		Title:          hub.SessionTitle(ch.Session, locale, ""),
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
		if fullItems && !ch.Parked {
			out.Items = []chat.ItemsChange{{Full: true, Items: []items.Item{}}}
		}
		fillEmptyChatFields(&out, mask)
		return out
	}

	s := u.State
	out.Process = s.Process
	out.CanEnd = s.CanEnd()
	if parsed, err := sessionproto.ParseHarness(s.Harness); err == nil {
		out.Harness = parsed
	}
	out.Session = cmp.Or(s.Session, out.Session)
	out.Title = cmp.Or(s.DisplayTitle(), out.Title)
	if out.Title == "" {
		out.Title = locales.ChatNewTitle()
		out.Untitled = true
	}
	out.Cwd = cmp.Or(s.Cwd, out.Cwd)
	out.Connected, out.Busy, out.Blocked, out.Earlier = u.Connected, u.Busy, s.Blocked, s.Earlier
	out.Status = s.StatusIn(locale)
	out.TurnActivity = u.TurnActivity
	out.Model = s.ReportedModel
	out.StopReason, out.NextSuggestion, out.EarlierLoading, out.Occupant = s.StopReason, s.NextSuggestion, s.EarlierLoading, s.Occupant
	if s.Blocked {
		card := chat.BuildHandoffCard(s.Occupant, out.Handing, out.HandoffProblem, h.Harnesses(ch.Backend), locale)
		out.Handoff = &card
	}
	out.CanSwitchHarness = ch.Session.ID == "" && u.CanSwitchHarness
	out.ActiveTasks = s.ActiveBackgroundCount()
	out.AgentControl = s.AgentControl
	out.StoppableSubagents = s.StoppableSubagents()
	bg := u.Background
	out.Background = &bg
	out.TaskOutputRev = u.Revs.TaskOutput
	out.SubagentRev = u.Revs.Subagent
	out.SwarmBoardRev = u.Revs.SwarmBoard
	out.AgentTreeBoardRev = u.Revs.AgentTreeBoard
	out.WorkflowRev = u.Revs.Workflow

	fillAndroidScalarFields(&out, s)
	appendChatDeltas(&out, u, fullItems, locale)
	c.fillChatLargeFields(&out, ch, isFG, u, mask, locale)
	return out
}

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
	if mask.configOptions {
		out.ConfigOptions = SomeSlice[chat.ConfigOption](nil)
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
		if eff := s.EffectivePrompts(); eff != nil {
			list = promptsSaid(eff, locale)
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
		out.AgentTree = SomeField(chatAgentTree(s.AgentTree, s.Swarm, s.Harness, s.SessionAlive(), locale))
	}
	if mask.crews {
		out.Workflows = SomeSlice(s.WorkflowRuns(locale))
		out.SwarmCrew = SomeField(s.SwarmCrew(locale))
	}
	if mask.crews || mask.recordSteps {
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
	if mask.configOptions {
		out.ConfigOptions = SomeSlice(s.ConfigOptions)
	}
}

func projectTodos(src []sessionproto.Todo, locale string) []Todo {
	todos := make([]Todo, 0, len(src))
	for _, t := range src {
		todos = append(todos, Todo{Key: t.Key, Content: t.ContentIn(locale), ActiveForm: t.ActiveFormIn(locale), Status: t.Status, Priority: t.Priority})
	}
	return todos
}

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

	}
	if s.Mode.User != "" || s.Mode.Process != "" || s.Mode.Shown != "" || s.Mode.Native != "" {
		m := s.Mode
		out.ConvMode = &m
	}
	out.LastActivity = s.LastActivity
	out.Recalled = s.Recalled
}

func said(list []items.Item, locale string) []items.Item {
	out := slices.Clone(list)
	saidInPlace(out, locale)
	return out
}

func saidInPlace(list []items.Item, locale string) {
	for i := range list {
		it := &list[i]
		it.Text = it.Said(locale)
		cloned := false
		for j := range it.Steps {
			s := it.Steps[j]
			said := stepSaid(s, locale)
			if said.Result == s.Result && said.Title == s.Title && said.Preview == s.Preview {
				continue
			}
			if !cloned {
				it.Steps = slices.Clone(it.Steps)
				cloned = true
			}
			it.Steps[j] = said
		}
	}
}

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
	s.Preview = s.LivePreview()
	return s
}
