package chat

import (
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

// State 是 conv.state 合并到现在的样子（字段见 docs/core.md「对话」）。核心没推来的字段是零值。
// 每次推送都解出一份新的，界面拿到的 State 不会被后来的推送改掉；界面只读它。
type State struct {
	Session string `json:"session"`
	Title   string `json:"title"`
	Cwd     string `json:"cwd"`
	Harness string `json:"harness"`
	// Process：接着 Claude Code 或 Antigravity 进程。
	Process bool `json:"process"`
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
	// Model、Effort 是这个对话指定的（nil 是用默认），ReportedModel 是 Claude Code 报的。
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
	// AllowAll 是 Antigravity 对话的「本对话全部放行」；Claude Code 的对话没有（nil）。
	AllowAll *AllowAll `json:"allow_all"`
	// Ultracode 是 Claude Code 对话的 Ultracode（每个任务都用 Workflow 工具编排多个子代理）；别的工具的对话没有（nil）。
	Ultracode *Ultracode `json:"ultracode"`
	// Speed 是 Codex 对话在用的速度档（sessionproto.SpeedStandard 等）；别的工具的对话没有（nil）。
	Speed *string `json:"speed"`
	// Prompts 是等用户回应的请求，按到达顺序，界面弹第一个。
	Prompts []prompt.Prompt `json:"prompts"`
	Tasks   []tasks.Task    `json:"tasks"`
	Usage   usage.Usage     `json:"usage"`
	// Models 是 Claude Code 报的可选模型，进程还没起过时为空。
	Models []ModelOption `json:"models"`
	// Commands 是斜杠命令：Claude Code 报的，还没起进程时是核心记着的这个工作目录（或这台主机）上次那份；内部命令已滤掉。
	Commands []Command `json:"commands"`
	// Todos 是 Claude 当前的任务清单（核心归并好的），没有时为空。
	Todos []sessionproto.Todo `json:"todos"`
	// Occupant 是会话被别处占着（Blocked）时那个进程的样子，核心盯着、变了才推；不占着或还没查到时为 nil。
	Occupant *sessionproto.Occupancy `json:"occupant"`
	// Key 是这个对话在核心里的标识：还没有会话号的分支断线重连时按它重新打开。
	Key string `json:"key"`
	// CanRewind：现在能编辑、重新生成、删除一轮、还原代码、分支。Rewinding：正在等 Claude Code 剪会话或还原代码。
	CanRewind bool `json:"can_rewind"`
	Rewinding bool `json:"rewinding"`
	// LastActivity 是核心记的最近一次有动静的时刻（主机的 Unix 毫秒，取整到秒）：发出消息、一轮开始、输出改了条目、重试、压缩时更新。
	// 界面只看它变没变（主机和这台电脑的钟可能对不上），算「已等待 N 秒」。
	LastActivity int64 `json:"last_activity"`
	// TurnStartedAt 是核心记的本轮开始时刻（主机的 Unix 毫秒）：在忙时才有，闲着或核心不知道（接回进程）时为 0。
	// 与执行树根节点的 StartedAt 同一台主机的时钟，用来数本轮派出的子代理（见 dispatchedThisTurn）。
	TurnStartedAt int64 `json:"turn_started_at"`

	hasItems bool `json:"-"`
}

// CanSwitchHarness 报告这个对话是否尚未开始（没有会话号、未起进程、无消息条目），仍可在输入栏切换 CLI 工具。
func (s State) CanSwitchHarness() bool {
	return s.Session == "" && !s.Process && !s.Busy && !s.LoadingHistory && s.Earlier == 0 && !s.hasItems
}

// Mode 是权限模式：User 是用户选的，Process 是进程此刻实际在用的（计划模式批准后等会变）。
type Mode struct {
	User    string `json:"user"`
	Process string `json:"process"`
}

// AllowAll 是 Antigravity 对话的「本对话全部放行」：On 是开着（用户开的，或设置锁定的），Locked 是设备设置里的默认工具放行
// 已是全部放行、关不掉。核心定好，界面照着画，切换只发 SetAllowAll。
type AllowAll struct {
	On     bool `json:"on"`
	Locked bool `json:"locked"`
}

// Ultracode：On 是实际开着没有；Available 为假是这个进程用不了（关了 Workflow 或 Claude Code 版本太旧），界面不给开关。
type Ultracode struct {
	On        bool `json:"on"`
	Available bool `json:"available"`
}

// stateFields 是 State 各字段的 json 名 → 字段下标（applyState 清掉增量里出现的字段用）。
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

// applyState 把一条 conv.state 推送 line 合到 s 上，返回新的一份与本行出现的 JSON 键集：full 时从零值解，
// 否则先把增量里出现的字段清成零值（切片、指针、结构体都换成新解出来的，不往旧的里面写：旧的那份界面可能还拿着），再只解这一行。
func applyState(s State, line []byte, full bool) (State, map[string]json.RawMessage, error) {
	var present map[string]json.RawMessage
	if err := json.Unmarshal(line, &present); err != nil {
		return State{}, nil, err
	}
	prevHarness, prevItems := s.Harness, s.hasItems
	if full {
		s = State{}
	} else {
		v := reflect.ValueOf(&s).Elem()
		for name := range present {
			if i, ok := stateFields[name]; ok {
				v.Field(i).SetZero()
			}
		}
	}
	err := json.Unmarshal(line, &s)
	s.hasItems = prevItems
	if _, has := present["harness"]; has || s.Harness != "" {
		s.Harness = sessionproto.NormalizeHarness(s.Harness)
	} else {
		s.Harness = sessionproto.NormalizeHarness(prevHarness)
	}
	return s, present, err
}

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

// RunningTasks 是还在跑的后台任务数。
func (s State) RunningTasks() int {
	n := 0
	for _, t := range s.Tasks {
		if t.Running() {
			n++
		}
	}
	return n
}

// CanEnd 报告当前是否存在可结束的存活进程或外部占用。
func (s State) CanEnd() bool {
	return s.Process || s.Blocked
}

// HasRunningWork 报告对话是否正在进行（回答中、等待确认/提问、存在运行中的后台任务、执行树节点或协同工作板工作中成员）。
func (s State) HasRunningWork() bool {
	return s.Busy || len(s.Prompts) > 0 || s.ActiveBackgroundCount() > 0 || (s.Swarm != nil && s.Swarm.WorkingCount > 0)
}

// EndNeedsConfirm 报告手动结束对话前是否需要二次确认：正在进行或被外部占用时需要确认，本端托管且空闲时直接结束。
func (s State) EndNeedsConfirm() bool {
	return s.Blocked || s.HasRunningWork()
}

// CoveredTaskIDs 返回已被工作流、执行树根节点或协同工作板成员覆盖的任务 ID 集合；两者均无有效 ID 时返回 nil。
func (s State) CoveredTaskIDs() map[string]bool {
	var n int
	if s.AgentTree != nil {
		n += len(s.AgentTree.Roots)
	}
	if s.Swarm != nil {
		n += len(s.Swarm.Members)
	}
	covered := make(map[string]bool, n)
	for _, t := range s.Tasks {
		if isWorkflowTask(t) {
			covered[t.ID] = true
		}
	}
	if s.AgentTree != nil {
		for _, r := range s.AgentTree.Roots {
			if r.ID != "" {
				covered[r.ID] = true
			}
		}
	}
	if s.Swarm != nil {
		for _, m := range s.Swarm.Members {
			if m.ConversationID != "" {
				covered[m.ConversationID] = true
			}
		}
	}
	if len(covered) == 0 {
		return nil
	}
	return covered
}

// HasExtraTasks 报告 s.Tasks 中是否存在未被工作流、执行树根节点或协同工作板成员覆盖的普通任务，无额外堆分配。
func (s State) HasExtraTasks() bool {
	if len(s.Tasks) == 0 {
		return false
	}
	for _, t := range s.Tasks {
		if !isTaskCovered(t, s.AgentTree, s.Swarm) {
			return true
		}
	}
	return false
}

// FinishedExtraTasksCount 统计 s.Tasks 中已结束且未被工作流、执行树根节点或协同工作板成员覆盖的普通任务数，无额外堆分配。
func (s State) FinishedExtraTasksCount() int {
	n := 0
	for _, t := range s.Tasks {
		if !t.Running() && !isTaskCovered(t, s.AgentTree, s.Swarm) {
			n++
		}
	}
	return n
}

func isTaskCovered(t tasks.Task, tree *coreapi.AgentTreeState, swarm *coreapi.SwarmState) bool {
	if isWorkflowTask(t) {
		return true
	}
	if tree != nil {
		for _, r := range tree.Roots {
			if r.ID != "" && (r.ID == t.ID || (t.ToolUseID != "" && r.ID == t.ToolUseID)) {
				return true
			}
		}
	}
	if swarm != nil {
		for _, m := range swarm.Members {
			if m.ConversationID != "" && (m.ConversationID == t.ID || (t.ToolUseID != "" && m.ConversationID == t.ToolUseID)) {
				return true
			}
		}
	}
	return false
}

// ExtraTasks 返回 s.Tasks 中未被工作流、执行树根节点或协同工作板成员覆盖的普通任务，保持原有顺序；无覆盖时直接返回原切片。
func (s State) ExtraTasks() []tasks.Task {
	if len(s.Tasks) == 0 {
		return s.Tasks
	}
	covered := s.CoveredTaskIDs()
	if len(covered) == 0 {
		return s.Tasks
	}
	var out []tasks.Task
	for i, t := range s.Tasks {
		if covered[t.ID] || (t.ToolUseID != "" && covered[t.ToolUseID]) {
			if out == nil {
				out = make([]tasks.Task, 0, len(s.Tasks)-1)
				out = append(out, s.Tasks[:i]...)
			}
			continue
		}
		if out != nil {
			out = append(out, t)
		}
	}
	if out == nil {
		return s.Tasks
	}
	return out
}

// ActiveBackgroundCount 返回按代理 ID 去重后的活跃后台计数（工作流里在跑的 + 非代理任务 + 去重后的在跑子代理/协同成员/执行树节点）。
func (s State) ActiveBackgroundCount() int {
	if !s.Process && len(s.Tasks) == 0 {
		return 0
	}
	workflows := s.workflowsActive()
	treeActive := 0
	if s.Process && s.AgentTree != nil {
		treeActive = s.AgentTree.ActiveCount
	}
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

// isSwarmNonWorkerMember 排除协调者与观察者角色（narrator/monitor 及 narrator-<数字>/monitor-<数字>），与 agystore.WorkingCount 口径对齐。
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

// ModelOption 是模型菜单里的一项：Claude Code 或 Antigravity 的 initialize 应答里 models 的一项，原样转来（键是它的驼峰写法）。
type ModelOption struct {
	Value       string `json:"value"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	// ResolvedModel 是这一项现在对应的完整模型 ID，没报时为空。
	ResolvedModel string `json:"resolvedModel"`
	// SupportsEffort 与 SupportedEffortLevels 是模型支持的思考强度档位（未报时按默认规则推断）。
	SupportsEffort        *bool    `json:"supportsEffort,omitempty"`
	SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
	// SupportsFastMode 表示模型是否支持 Fast Mode。
	SupportsFastMode *bool `json:"supportsFastMode,omitempty"`
	// SpeedTiers 是 Codex 模型标准以外能用的速度档，服务端已按账号的套餐筛过。
	SpeedTiers []string `json:"speedTiers,omitempty"`
}

// DefaultModel 是模型菜单里「默认」那一项的值（Claude Code 认的写法）。
const DefaultModel = "default"
