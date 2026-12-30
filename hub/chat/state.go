package chat

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
)

// State 是 conv.state 合并到现在的样子。核心没推来的字段是零值。
// 每次推送都解出一份新的，界面拿到的 State 不会被后来的推送改掉；界面只读它。
type State struct {
	Session string `json:"session"`
	Title   string `json:"title"`
	Preview string `json:"preview"`
	Cwd     string `json:"cwd"`
	Harness string `json:"harness"`
	// Process：接着 CLI 对话进程。
	Process      bool   `json:"process"`
	AgentControl string `json:"agent_control"`
	// Busy：在回答。
	Busy bool `json:"busy"`
	// Status 是等待指示旁的一句，比如正在重试（源语言）；StatusCode、StatusArgs 是它的种类码和参数，按界面语言出字用 StatusIn。
	Status     string         `json:"status"`
	StatusCode string         `json:"status_code"`
	StatusArgs map[string]any `json:"status_args"`
	// Blocked：会话正被 Zeta 之外的进程占着。
	Blocked        bool `json:"blocked"`
	LoadingHistory bool `json:"loading_history"`
	// Earlier 是会话记录里还没载入的更早事件数，0 是全载入了。
	Earlier int `json:"earlier"`
	// EarlierLoading：正在载入更早的一页（conv.earlier）。
	EarlierLoading bool `json:"earlier_loading"`
	// Queued 是排队等发的消息，Recalled 是撤回放回输入框、还没取走的那条。
	Queued   []coreapi.Message `json:"queued"`
	Recalled *coreapi.Message  `json:"recalled"`
	// Steering：立即插话发出去了，还没有结果。
	Steering bool `json:"steering"`
	// Model、Effort 是这个对话指定的（nil 是用默认），ReportedModel 是进程上报的。
	Model         *string                 `json:"model"`
	Effort        *string                 `json:"effort"`
	Agent         *string                 `json:"agent"`
	ExtraDirs     []string                `json:"extra_dirs"`
	Sandbox       bool                    `json:"sandbox"`
	Artifacts     []coreapi.ArtifactInfo  `json:"artifacts"`
	Swarm         *coreapi.SwarmState     `json:"swarm"`
	AgentTree     *coreapi.AgentTreeState `json:"agent_tree"`
	ReportedModel string                  `json:"reported_model"`
	Mode          Mode                    `json:"mode"`
	// ConfigOptions 是 ACP 动态下发的会话配置项（model / thought_level / mode 等）。
	ConfigOptions []ConfigOption `json:"config_options,omitempty"`
	// AllowAll 是 Antigravity 对话的「本对话全部放行」；其余工具的对话没有（nil）。
	AllowAll *AllowAll `json:"allow_all"`
	// Speed 是 Codex 对话在用的速度档（sessionproto.SpeedStandard 等）；别的工具的对话没有（nil）。
	Speed *string `json:"speed"`
	// SpeedInherited 表示 Speed 是尚待按模型退档的默认 Ultrafast。
	SpeedInherited bool `json:"speed_inherited"`
	// StopReason 是最近一轮的原生停止原因（如 end_turn / max_tokens / refusal / cancelled）。
	StopReason string `json:"stop_reason,omitempty"`
	// NextSuggestion 是本轮结束后核心为输入框生成的下一句建议；清空时核心显式下发空串覆写。
	NextSuggestion string `json:"next_suggestion"`
	// Prompts 是等用户回应的请求，按到达顺序，界面弹第一个。
	Prompts []prompt.Prompt `json:"prompts"`
	// DelegatedPrompts 是经独立代理审批路由表随父会话推送的跨工具委派子会话待审批请求，与 Prompts 隔离。
	DelegatedPrompts []prompt.Prompt `json:"delegated_prompts"`
	Tasks            []tasks.Task    `json:"tasks"`
	Usage            usage.Usage     `json:"usage"`
	// Models 是工具报的可选模型，进程还没起过时为空。
	Models []ModelOption `json:"models"`
	// Commands 是斜杠命令：工具报的，还没起进程时是核心记着的这个工作目录（或这台主机）上次那份；内部命令已滤掉。
	Commands []Command `json:"commands"`
	// Todos 是当前的任务/计划清单（核心归并好的，保留 priority 与完整 6 态），没有时为空。
	Todos []sessionproto.Todo `json:"todos"`
	// Occupant 是会话被别处占着（Blocked）时那个进程的样子，核心盯着、变了才推；不占着或还没查到时为 nil。
	Occupant *sessionproto.Occupancy `json:"occupant"`
	// Key 是这个对话在核心里的标识：还没有会话号的分支断线重连时按它重新打开。
	Key string `json:"key"`
	// LastActivity 是核心记的最近一次有动静的时刻（主机的 Unix 毫秒，取整到秒）：发出消息、一轮开始、输出改了条目、重试、压缩时更新。
	// 界面只看它变没变（主机和这台电脑的钟可能对不上），算「已等待 N 秒」。
	LastActivity int64 `json:"last_activity"`
	// TurnStartedAt 是核心记的本轮开始时刻（主机的 Unix 毫秒）：在忙时才有，闲着或核心不知道（接回进程）时为 0。
	// 与执行树根节点的 StartedAt 同一台主机的时钟，用来数本轮派出的子代理（见 dispatchedThisTurn）。
	TurnStartedAt int64 `json:"turn_started_at"`
	// TurnEnd 是核心记的当前会话最近一次非停止完成回合的单调水位（对应 readstate 的 turn_end）。
	TurnEnd int64 `json:"turn_end"`

	hasItems bool `json:"-"`
}

// EffectivePrompts 返回主对话自身待确认请求与跨工具委派子会话代理审批请求的合集（不修改原切片）。
// 下游展示与轮次状态统一读此入口，避免散落漏看 DelegatedPrompts。
func (s State) EffectivePrompts() []prompt.Prompt {
	if len(s.DelegatedPrompts) == 0 {
		return s.Prompts
	}
	if len(s.Prompts) == 0 {
		return s.DelegatedPrompts
	}
	out := make([]prompt.Prompt, 0, len(s.Prompts)+len(s.DelegatedPrompts))
	out = append(out, s.Prompts...)
	out = append(out, s.DelegatedPrompts...)
	return out
}

// HasPendingPrompt 报告是否存在任意待回应请求（含主对话自身与跨工具委派子会话代理审批）。
func (s State) HasPendingPrompt() bool {
	return len(s.Prompts) > 0 || len(s.DelegatedPrompts) > 0
}

// PrimaryBlockingPrompt 返回主对话自身首个阻断输入栏的待确认请求（排除异步提问与委派代理审批）；无则返回 nil。
func (s State) PrimaryBlockingPrompt() *prompt.Prompt {
	for i := range s.Prompts {
		if !s.Prompts[i].AsyncQuestion {
			p := s.Prompts[i]
			return &p
		}
	}
	return nil
}

// CanSwitchHarness 报告这个对话是否尚未开始（没有会话号、未起进程、无消息条目），仍可在输入栏切换 CLI 工具。
func (s State) CanSwitchHarness() bool {
	return s.Session == "" && !s.Process && !s.Busy && !s.LoadingHistory && s.Earlier == 0 && !s.hasItems
}

// Mode 是权限模式：User 是用户选的，Process 是进程此刻实际在用的（计划模式批准后等会变），Shown 是用户的消息会用的
// （用户没选过时是设置里的默认），Native 无损保留 ACP 原生模式名。
type Mode struct {
	User    string `json:"user"`
	Process string `json:"process"`
	Shown   string `json:"shown"`
	Native  string `json:"native,omitempty"`
}

// ConfigOptionChoice 表示 ACP 动态会话配置项的可选取值。
type ConfigOptionChoice struct {
	Value       string `json:"value"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

// ConfigOption 表示 ACP 动态下发的会话配置项（如 model / thought_level / mode 及扩展项）。
type ConfigOption struct {
	ID           string               `json:"id"`
	Category     string               `json:"category,omitempty"`
	Name         string               `json:"name,omitempty"`
	Description  string               `json:"description,omitempty"`
	Type         string               `json:"type,omitempty"`
	CurrentValue string               `json:"current_value"`
	Options      []ConfigOptionChoice `json:"options,omitempty"`
}

// Effective 是用户的消息会用的权限模式。进程现在的可能是后台运行的，只在别的都不知道时用。
func (m Mode) Effective() string { return cmp.Or(m.User, m.Shown, m.Process) }

// AllowAll 是 Antigravity 对话的「本对话全部放行」：On 是开着（用户开的，或设置锁定的），Locked 是设备设置里的默认工具放行
// 已是全部放行、关不掉。核心定好，界面照着画，切换只发 SetAllowAll。
type AllowAll struct {
	On     bool `json:"on"`
	Locked bool `json:"locked"`
}

var stateFields = func() map[string]int {
	t := reflect.TypeFor[State]()
	m := make(map[string]int, t.NumField())
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			m[name] = i
		}
	}
	return m
}()

type statePush struct {
	State
	Full            bool   `json:"full"`
	ItemsSync       string `json:"items_sync"`
	ItemsEpoch      string `json:"items_epoch"`
	ItemsDigest     string `json:"items_digest"`
	ItemsPrevDigest string `json:"items_prev_digest"`
	present         map[string]json.RawMessage
}

// 先独立解码整条推送，再在会话锁内替换实际下发的字段。零值和 null 都是有效更新。
func (msg *statePush) decode(line []byte, refs *stateRefCache) error {
	if err := json.Unmarshal(line, msg); err != nil {
		return err
	}
	if err := json.Unmarshal(line, &msg.present); err != nil {
		return err
	}
	if refs == nil {
		return nil
	}
	hydrate := func(field string, dst any) error {
		rawDigest, ok := msg.present[field+"_digest"]
		if !ok {
			return nil
		}
		var digest string
		if json.Unmarshal(rawDigest, &digest) != nil || digest == "" {
			return nil
		}
		if cached, ok := refs.resolve(field, digest, msg.present[field]); ok {
			msg.present[field] = cached
			return json.Unmarshal(cached, dst)
		}
		return nil
	}
	if err := hydrate("commands", &msg.Commands); err != nil {
		return err
	}
	return hydrate("models", &msg.Models)
}

func (msg *statePush) applyTo(s *State) {
	prevHarness, prevItems := s.Harness, s.hasItems
	if msg.Full {
		*s = msg.State
	} else {
		dst, src := reflect.ValueOf(s).Elem(), reflect.ValueOf(&msg.State).Elem()
		for name := range msg.present {
			if i, ok := stateFields[strings.ToLower(name)]; ok {
				dst.Field(i).Set(src.Field(i))
			}
		}
	}
	s.hasItems = prevItems
	if _, has := msg.present["harness"]; has || s.Harness != "" {
		if parsed, err := sessionproto.ParseHarness(s.Harness); err == nil {
			s.Harness = parsed
		}
	} else if parsed, err := sessionproto.ParseHarness(prevHarness); err == nil {
		s.Harness = parsed
	} else {
		s.Harness = prevHarness
	}
}

// DisplayTitle 只在显示时用首句补空标题，重新打开会话时两者分开传递。
func (s State) DisplayTitle() string { return cmp.Or(s.Title, s.Preview) }

// StatusIn 是等待指示旁的那句用界面语言 locale 说出来的文字，取字规则见 `locales.Msg.InOr`。
func (s State) StatusIn(locale string) string {
	return locales.Msg{Key: s.StatusCode, Args: s.StatusArgs}.InOr(locale, s.Status)
}

// AgentTask 是后台任务清单里 Agent 调用 toolUseID（或任务 ID）对应的子代理；不在清单里时 ok 为假。
func (s State) AgentTask(toolUseID string) (t tasks.Task, ok bool) {
	for _, t := range s.Tasks {
		if t.Kind == tasks.KindAgent && (t.ToolUseID == toolUseID || (toolUseID != "" && t.ID == toolUseID)) {
			return t, true
		}
	}
	return tasks.Task{}, false
}

// CanEnd 报告当前是否存在可结束的存活进程或外部占用。被共享服务（agy 共享 server、Codex app-server）占着的不算：
// 那个进程托管着别的会话，Zeta 不能结束它。
func (s State) CanEnd() bool {
	shared := s.Occupant != nil && s.Occupant.Shared
	return s.Process || (s.Blocked && !shared)
}

// SessionAlive 报告会话有没有进程在跑，不论是 Zeta 的还是别处的（终端、共享服务）。执行树、工作流据此认停在运行或等待的节点是不是还在动；
// 能不能从 Zeta 停掉它们另看 Process。
func (s State) SessionAlive() bool { return s.Process || s.Blocked }

// HasRunningWork 报告对话是否正在进行（回答中、等待确认/提问、存在待审批的委派请求、运行中的后台任务、执行树节点或协同工作板工作中成员）。
func (s State) HasRunningWork() bool {
	return s.Busy || s.HasPendingPrompt() || s.ActiveBackgroundCount() > 0 || (s.Swarm != nil && s.Swarm.WorkingCount > 0)
}

// EndNeedsConfirm 报告手动结束对话前是否需要二次确认：正在进行或被外部占用时需要确认，本端托管且空闲时直接结束。
func (s State) EndNeedsConfirm() bool {
	return s.Blocked || s.HasRunningWork()
}

// HasExtraTasks 报告 s.Tasks 中是否存在未被工作流、执行树根节点或协同工作板成员覆盖的普通任务，无额外堆分配。
func (s State) HasExtraTasks() bool {
	return slices.ContainsFunc(s.Tasks, func(t tasks.Task) bool { return !s.taskCovered(t) })
}

func (s State) taskCovered(t tasks.Task) bool {
	if isWorkflowTask(t) {
		return true
	}
	same := func(id string) bool { return id != "" && (id == t.ID || id == t.ToolUseID) }
	if s.AgentTree != nil && slices.ContainsFunc(s.AgentTree.Roots, func(r coreapi.AgentTreeRootSummary) bool { return same(r.ID) }) {
		return true
	}
	return s.Swarm != nil && slices.ContainsFunc(s.Swarm.Members, func(m coreapi.SwarmMember) bool { return same(m.ConversationID) })
}

// ExtraTasks 返回 s.Tasks 中未被工作流、执行树根节点或协同工作板成员覆盖的普通任务，保持原有顺序；无覆盖时直接返回原切片。
func (s State) ExtraTasks() []tasks.Task {
	if !slices.ContainsFunc(s.Tasks, s.taskCovered) {
		return s.Tasks
	}
	return slices.DeleteFunc(slices.Clone(s.Tasks), s.taskCovered)
}

// ActiveBackgroundCount 返回按代理 ID 去重后的活跃后台计数（工作流里在跑的 + 非代理任务 + 去重后的在跑子代理/协同成员/执行树节点）。
func (s State) ActiveBackgroundCount() int {
	if !s.Process && len(s.Tasks) == 0 && EffectiveAgentTreeActiveCount(s.AgentTree, false) == 0 {
		return 0
	}
	return s.activeBackgroundCount(s.workflowStats().running)
}

func (s State) activeBackgroundCount(workflows int) int {
	treeActive := EffectiveAgentTreeActiveCount(s.AgentTree, s.Process)
	if len(s.Tasks) == 0 && (s.Swarm == nil || s.Swarm.WorkingCount <= 0) {
		return workflows + treeActive
	}
	var activeAgents []string
	nonAgent := countRunningTasks(s.Tasks, s.Process, treeActive, s.AgentTree, s.Swarm, &activeAgents)
	nonAgent += countWorkingSwarm(s.Process, s.Swarm, treeActive, s.AgentTree, &activeAgents)
	return workflows + nonAgent + treeActive + len(activeAgents)
}

func swarmHasConversationID(swarm *coreapi.SwarmState, id string) bool {
	if swarm == nil || id == "" {
		return false
	}
	for _, m := range swarm.Members {
		if m.ConversationID == id {
			return true
		}
	}
	return false
}

func activeTreeRootStatusOf(process bool, tree *coreapi.AgentTreeState, id string) (string, bool) {
	if !process || tree == nil || id == "" {
		return "", false
	}
	for _, r := range tree.Roots {
		if r.ID == id && (!r.Swarm || r.HasNonSwarmChild) {
			return r.Status, true
		}
	}
	return "", false
}

func addUniqueAgent(activeAgents *[]string, id string) {
	if !slices.Contains(*activeAgents, id) {
		*activeAgents = append(*activeAgents, id)
	}
}

func resolveTaskAgentID(t tasks.Task, process bool, tree *coreapi.AgentTreeState, swarm *coreapi.SwarmState) (agentID, treeStatus string, inTree, inSwarm bool) {
	if st, ok := activeTreeRootStatusOf(process, tree, t.ID); ok {
		return t.ID, st, true, swarmHasConversationID(swarm, t.ID)
	}
	if t.ToolUseID != "" {
		if st, ok := activeTreeRootStatusOf(process, tree, t.ToolUseID); ok {
			return t.ToolUseID, st, true, swarmHasConversationID(swarm, t.ToolUseID)
		}
	}
	if swarmHasConversationID(swarm, t.ID) {
		return t.ID, "", false, true
	}
	if t.ToolUseID != "" && swarmHasConversationID(swarm, t.ToolUseID) {
		return t.ToolUseID, "", false, true
	}
	return t.ID, "", false, false
}

func countRunningTasks(list []tasks.Task, process bool, treeActive int, tree *coreapi.AgentTreeState, swarm *coreapi.SwarmState, activeAgents *[]string) int {
	nonAgent := 0
	for _, t := range list {
		if !t.Running() || isWorkflowTask(t) {
			continue
		}
		agentID, st, inTree, inSwarm := resolveTaskAgentID(t, process, tree, swarm)
		isAgent := t.Kind == tasks.KindAgent || t.Type == "local_agent" || inTree || inSwarm
		if !isAgent {
			nonAgent++
			continue
		}
		if treeActive > 0 && inTree && (st == sessionproto.AgentNodeRunning || st == sessionproto.AgentNodeWaiting) {
			continue
		}
		if agentID == "" {
			agentID = t.ToolUseID
		}
		if agentID != "" {
			addUniqueAgent(activeAgents, agentID)
		} else {
			nonAgent++
		}
	}
	return nonAgent
}

func countWorkingSwarm(process bool, swarm *coreapi.SwarmState, treeActive int, tree *coreapi.AgentTreeState, activeAgents *[]string) int {
	if !process || swarm == nil || swarm.WorkingCount <= 0 {
		return 0
	}
	if len(swarm.Members) == 0 {
		if treeActive == 0 {
			return swarm.WorkingCount
		}
		return 0
	}
	for _, m := range swarm.Members {
		if isSwarmNonWorkerMember(m.Name, m.Role) || m.Status != "working" {
			continue
		}
		id := m.ConversationID
		if id == "" {
			id = "swarm:" + m.Name
		}
		if st, ok := activeTreeRootStatusOf(process, tree, id); treeActive > 0 && ok && st == sessionproto.AgentNodeRunning {
			continue
		}
		addUniqueAgent(activeAgents, id)
	}
	return 0
}

func isSwarmNonWorkerMember(name, role string) bool {
	if role != "" && role != "worker" {
		return true
	}
	for _, prefix := range []string{"narrator", "monitor"} {
		if name == prefix {
			return true
		}
		if rest, ok := strings.CutPrefix(name, prefix+"-"); ok && isAllASCIIDigits(rest) {
			return true
		}
	}
	return false
}

func isAllASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ModelOption 是模型菜单里的一项：CLI 的 initialize 应答里 models 的一项，原样转来（键是它的驼峰写法）。
type ModelOption struct {
	Value       string `json:"value"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	// ResolvedModel 是这一项现在对应的完整模型 ID，没报时为空。
	ResolvedModel string `json:"resolvedModel"`
	// SupportsEffort 与 SupportedEffortLevels 是模型支持的思考强度档位（未报时按默认规则推断）。
	SupportsEffort        *bool    `json:"supportsEffort,omitempty"`
	DefaultEffort         string   `json:"defaultEffort,omitempty"`
	SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
	// SupportsFastMode 表示模型是否支持 Fast Mode。
	SupportsFastMode *bool `json:"supportsFastMode,omitempty"`
	// SpeedTiers 是 Codex 模型标准以外能用的速度档，服务端已按账号的套餐筛过。
	SpeedTiers []string `json:"speedTiers,omitempty"`
}

// DefaultModel 是模型菜单里「默认」那一项的值。
const DefaultModel = "default"
