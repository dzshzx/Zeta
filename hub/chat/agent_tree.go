package chat

import (
	"cmp"
	"encoding/json"
	"log"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/locales"
)

// 执行树看板展示模式与 /boost 委托类型常量。
const (
	AgentTreeModeBoost = "boost"
	AgentTreeModeTree  = "tree"

	BoostKindCoding      = "coding"
	BoostKindInvestigate = "investigate"

	BoostStageCoordinator = "coordinator"
	BoostStageL0          = "l0"
	BoostStageImprove     = "improve"
	BoostStageWorker      = "worker"
)

// AgentTreeBoardAlert 是执行树看板中的单条告警，复用协同工作板严重度口径。
type AgentTreeBoardAlert struct {
	coreapi.AgentTreeAlert
	Severity string `json:"severity,omitempty"`
}

// AgentTreeBoardMessage 是执行树汇报流中的单条消息预览，附带短时间。
type AgentTreeBoardMessage struct {
	coreapi.AgentTreeMessage
	ShortTime string `json:"shortTime,omitempty"`
}

// AgentNodeState 是节点的展示态，由原始状态码、是否被结束和进程在不在归并而来。界面据此分组、计时和出字，不读原始状态码。
type AgentNodeState string

const (
	AgentStateRunning   AgentNodeState = sessionproto.AgentNodeRunning
	AgentStateWaiting   AgentNodeState = sessionproto.AgentNodeWaiting
	AgentStateCompleted AgentNodeState = sessionproto.AgentNodeCompleted
	AgentStateFailed    AgentNodeState = sessionproto.AgentNodeFailed
	AgentStateStopped   AgentNodeState = sessionproto.AgentNodeStopped
	AgentStateKilled    AgentNodeState = sessionproto.AgentNodeKilled
	// AgentStateEnded：记录停在运行或等待，但跑它的进程已经没了，结局不明。
	AgentStateEnded AgentNodeState = "ended"
	// AgentStateUnknown 是认不出的状态码（核心以后加的）：不算进行中，字照原样。
	AgentStateUnknown AgentNodeState = "unknown"
)

// Ongoing 报告节点自己还没完：在跑或在等（等子代理、等工作板）。
func (s AgentNodeState) Ongoing() bool { return s == AgentStateRunning || s == AgentStateWaiting }

// Interrupted 报告节点没做完就被停止或终止。
func (s AgentNodeState) Interrupted() bool { return s == AgentStateStopped || s == AgentStateKilled }

// agentNodeState 归并展示态：已完成或已失败的保留原结局，其余被结束的归入 AgentStateKilled；live 为假时没有在跑的节点。
func agentNodeState(status string, killed, live bool) AgentNodeState {
	s := AgentNodeState(strings.ToLower(strings.TrimSpace(status)))
	switch {
	case s == AgentStateCompleted || s == AgentStateFailed:
		return s
	case killed:
		return AgentStateKilled
	case s == AgentStateStopped || s == AgentStateKilled:
		return s
	case !s.Ongoing():
		return AgentStateUnknown
	case !live:
		return AgentStateEnded
	}
	return s
}

// AgentTreeBoardNode 是执行树看板中的单个节点视图，补充阶段种类、展示态与归并告警严重度。
type AgentTreeBoardNode struct {
	coreapi.AgentTreeNode
	StageKind string         `json:"stageKind,omitempty"` // coordinator | l0 | improve | worker
	State     AgentNodeState `json:"state"`
	// BranchActive 标记整棵根子树，父子始终同组；单个节点的状态读 State。
	BranchActive  bool   `json:"branchActive,omitempty"`
	AlertSeverity string `json:"alertSeverity,omitempty"`
	DurationMs    int64  `json:"durationMs,omitempty"`
	WorktreeLabel string `json:"worktreeLabel,omitempty"`
	chronOrder    int
}

// FormatWorktreeLabel 将执行树节点关联的 worktree 状态格式化为单行本地化摘要；无有效信息时返回空串。
func FormatWorktreeLabel(wt *sessionproto.AgentTreeWorktree, lang string) string {
	if wt == nil {
		return ""
	}
	msgs := corelocales.In(lang)
	var parts []string
	head := tasks.SingleLine(cmp.Or(wt.Branch, worktreeBaseName(wt.Path)))
	if head != "" {
		parts = append(parts, head)
	}
	if wt.Status == sessionproto.WorktreeStatusCleaned {
		parts = append(parts, msgs.AgentTreeWorktreeCleaned())
	} else {
		if wt.ChangedFiles > 0 {
			parts = append(parts, msgs.AgentTreeWorktreeChangedFiles(wt.ChangedFiles))
		} else if wt.Dirty {
			parts = append(parts, msgs.AgentTreeWorktreeDirty())
		}
		if wt.AheadCommits > 0 {
			parts = append(parts, msgs.AgentTreeWorktreeAheadCommits(wt.AheadCommits))
		}
		if wt.Status == sessionproto.WorktreeStatusPreserved {
			parts = append(parts, msgs.AgentTreeWorktreePreserved())
		}
	}
	return strings.Join(parts, " · ")
}

func worktreeBaseName(p string) string {
	p = strings.TrimRight(strings.TrimSpace(p), "/\\")
	if p == "" {
		return ""
	}
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// WorktreeLabelIn 返回按界面语言 lang 本地化的 worktree 摘要标签；无 worktree 信息时返回空串。
func (n AgentTreeBoardNode) WorktreeLabelIn(lang string) string {
	if lang == "" && n.WorktreeLabel != "" {
		return n.WorktreeLabel
	}
	return FormatWorktreeLabel(n.Worktree, lang)
}

// BoostRound 表示单个 /boost 协调者的一轮执行阶段（支持多轮重入分组）。
type BoostRound struct {
	Index  int                  `json:"index"`
	Tokens int64                `json:"tokens,omitempty"`
	Stages []AgentTreeBoardNode `json:"stages"`
}

// BoostPipeline 是按协调者投影出的 /boost 流水线视图。
type BoostPipeline struct {
	Kind        string             `json:"kind"` // coding | investigate
	Title       string             `json:"title,omitempty"`
	Tokens      int64              `json:"tokens,omitempty"`
	Coordinator AgentTreeBoardNode `json:"coordinator"`
	Rounds      []BoostRound       `json:"rounds"`
}

// FormatAgentTokens 将执行树节点或 /boost 轮次 Token 累计按界面语言格式化为简短读数；<=0 返回空串。
func FormatAgentTokens(tokens int64, locale string) string {
	if tokens <= 0 {
		return ""
	}
	return locales.In(locale).WorkflowAgentTokens(usage.FormatTokens(tokens))
}

// AgentTreeFilterChoice 是汇报流节点筛选芯片项，同角色重名节点已追加 "#1"/"#2" 消歧。
type AgentTreeFilterChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// AgentTreeEntrySummary 是供聊天底条（单来源/共存）与后台任务页入口卡片共用的多代理执行树摘要投影。
type AgentTreeEntrySummary struct {
	Title            string `json:"title"`
	PrimaryRootTitle string `json:"primaryRootTitle,omitempty"`
	Running          bool   `json:"running,omitempty"`
	ActiveDetail     string `json:"activeDetail,omitempty"`
	IdleDetail       string `json:"idleDetail,omitempty"`
	// CardSubtitle 是抽屉执行树卡片标题下那行计数（「共 N 个节点 · M 运行中」），不含根节点名，免得和下面的子项重复。
	CardSubtitle string `json:"cardSubtitle,omitempty"`
	EntrySummary string `json:"entrySummary"`
	EntryEndText string `json:"entryEndText,omitempty"`
	EntryEndTone string `json:"entryEndTone,omitempty"`
}

// AgentTreeBoard 是 conv.agent_tree 推送合并并无状态投影后的多代理执行树看板快照，
// 供桌面端直接读取，也供移动端中枢序列化下发。
type AgentTreeBoard struct {
	Watched       bool                    `json:"watched"`
	Loaded        bool                    `json:"loaded"`
	Rev           int                     `json:"rev"`
	SessionID     string                  `json:"sessionId,omitempty"`
	Mode          string                  `json:"mode"` // "boost" | "tree"
	BoostKind     string                  `json:"boostKind,omitempty"`
	Title         string                  `json:"title,omitempty"`
	Nodes         []AgentTreeBoardNode    `json:"nodes"`
	Pipelines     []BoostPipeline         `json:"pipelines,omitempty"`
	Messages      []AgentTreeBoardMessage `json:"messages"`
	Alerts        []AgentTreeBoardAlert   `json:"alerts,omitempty"`
	TotalNodes    int                     `json:"totalNodes"`
	ActiveCount   int                     `json:"activeCount,omitempty"`
	AlertCount    int                     `json:"alertCount,omitempty"`
	TotalMessages int                     `json:"totalMessages,omitempty"`
	ReadError     string                  `json:"readError,omitempty"`
	Stale         bool                    `json:"stale,omitempty"`
	source        agentTreeSource
}

// BoostKindOf 根据节点 TypeName 识别其归属的 /boost 委托类型；非 /boost 节点返回空串。
func BoostKindOf(typeName string) string {
	switch strings.TrimSpace(typeName) {
	case "DeepCoder", "DeepCoderWorkerL0", "DeepCoderImprovementWorker":
		return BoostKindCoding
	case "DeepInvestigator", "DeepInvestigatorWorkerL0", "DeepInvestigatorImprovementWorker":
		return BoostKindInvestigate
	default:
		return ""
	}
}

func IsBoostCoordinator(typeName string) bool {
	t := strings.TrimSpace(typeName)
	return t == "DeepCoder" || t == "DeepInvestigator"
}

func BoostStageKindOf(typeName string) string {
	switch strings.TrimSpace(typeName) {
	case "DeepCoder", "DeepInvestigator":
		return BoostStageCoordinator
	case "DeepCoderWorkerL0", "DeepInvestigatorWorkerL0":
		return BoostStageL0
	case "DeepCoderImprovementWorker", "DeepInvestigatorImprovementWorker":
		return BoostStageImprove
	default:
		return BoostStageWorker
	}
}

// IsPureSwarmRoot 报告根节点只是协同工作板的成员（带 swarm 标记或会话 ID 是工作板成员，且没有非 swarm 的后代）：
// 它归工作板，不在执行树里列出。
func IsPureSwarmRoot(r coreapi.AgentTreeRootSummary, swarm *coreapi.SwarmState) bool {
	if r.HasNonSwarmChild {
		return false
	}
	return r.Swarm || swarmHasConversationID(swarm, r.ID)
}

func agentTreeLatestStarts(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) (tree, swarmAt int64) {
	if s == nil {
		return 0, 0
	}
	for _, r := range s.Roots {
		if IsPureSwarmRoot(r, swarm) {
			swarmAt = max(swarmAt, r.StartedAt)
		} else {
			tree = max(tree, r.StartedAt)
		}
	}
	return tree, swarmAt
}

// AgentTreeRootsNewestFirst 按新派出的在前列出 conv.state.agent_tree 的顶层根节点（核心按 sessionproto.AgentSpawnOrder 旧的在前给，这里倒过来）；
// 执行树看板的同级顺序也是新的在前。
func AgentTreeRootsNewestFirst(s *coreapi.AgentTreeState) []coreapi.AgentTreeRootSummary {
	if s == nil || len(s.Roots) == 0 {
		return nil
	}
	out := slices.Clone(s.Roots)
	slices.Reverse(out)
	return out
}

// AgentTreeRootOngoing 报告根节点这一摊活还没完：进程在、没被结束、根节点在跑或在等（等子代理、等工作板）。
// 面板按此分为进行中和已结束两组。
func AgentTreeRootOngoing(r coreapi.AgentTreeRootSummary, processAlive bool) bool {
	return agentNodeState(r.Status, r.Killed, processAlive || r.Delegated).Ongoing()
}

// AgentTreeRootNode 把根节点摘要投影成看板节点，根节点列表与看板共用同一套状态、色码和文字。
func AgentTreeRootNode(r coreapi.AgentTreeRootSummary, processAlive bool) AgentTreeBoardNode {
	live := processAlive || r.Delegated
	state := agentNodeState(r.Status, r.Killed, live)
	return AgentTreeBoardNode{
		AgentTreeNode: coreapi.AgentTreeNode{
			ID:          r.ID,
			Depth:       1,
			TypeName:    r.TypeName,
			Role:        r.Role,
			Label:       r.Label,
			Harness:     r.Harness,
			Delegated:   r.Delegated,
			Model:       r.Model,
			Effort:      r.Effort,
			Status:      r.Status,
			Killed:      r.Killed,
			SwarmMember: r.Swarm,
			StartedAt:   r.StartedAt,
			UpdatedAt:   r.EndedAt,
			Activity:    r.Activity,
			ActivityMsg: r.ActivityMsg,
		},
		StageKind:    BoostStageKindOf(r.TypeName),
		State:        state,
		BranchActive: state.Ongoing() || (live && r.ActiveCount > 0),
	}
}

// NonSwarmAgentTreeRoots 返回 conv.state.agent_tree 中除纯 /swarm 成员外的顶层根节点（新节点在前，旧节点在后）。
func NonSwarmAgentTreeRoots(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) []coreapi.AgentTreeRootSummary {
	if s == nil {
		return nil
	}
	var out []coreapi.AgentTreeRootSummary
	for _, r := range slices.Backward(s.Roots) {
		if !IsPureSwarmRoot(r, swarm) {
			out = append(out, r)
		}
	}
	return out
}

// HasNonSwarmAgentTree 判断 conv.state.agent_tree 中是否存在除纯 /swarm 成员外的节点（/boost 或普通多层子代理）。
func HasNonSwarmAgentTree(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) bool {
	if s == nil || len(s.Roots) == 0 {
		return false
	}
	for _, r := range s.Roots {
		if !IsPureSwarmRoot(r, swarm) {
			return true
		}
	}
	return false
}

// AgentTreeModeFromState 从慢变摘要无状态投影出执行树展示模式与最新的 /boost 类型：
// 仅当最新非 swarm 顶层根属于 /boost 时返回 boost 模式，避免用过 /boost 后发起的普通子代理仍沿用 /boost 标题。
func AgentTreeModeFromState(s *coreapi.AgentTreeState) (mode, boostKind string) {
	return agentTreeModeFromState(s, nil)
}

func agentTreeModeFromState(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) (mode, boostKind string) {
	if s == nil || len(s.Roots) == 0 {
		return AgentTreeModeTree, ""
	}
	for i := len(s.Roots) - 1; i >= 0; i-- {
		if IsPureSwarmRoot(s.Roots[i], swarm) {
			continue
		}
		if k := BoostKindOf(s.Roots[i].TypeName); k != "" {
			return AgentTreeModeBoost, k
		}
		return AgentTreeModeTree, ""
	}
	return AgentTreeModeTree, ""
}

// Text 是展示态在界面语言 lang 里的说法；AgentStateUnknown 没有，用原始状态码。
func (s AgentNodeState) Text(lang string) string {
	msgs := locales.In(lang)
	coreMsgs := corelocales.In(lang)
	switch s {
	case AgentStateRunning:
		return msgs.AgentTreeStatusRunning()
	case AgentStateWaiting:
		return coreMsgs.AgentTreeStatusWaiting()
	case AgentStateCompleted:
		return msgs.AgentTreeStatusCompleted()
	case AgentStateFailed:
		return msgs.AgentTreeStatusFailed()
	case AgentStateStopped:
		return msgs.AgentTreeStatusStopped()
	case AgentStateKilled:
		return coreMsgs.AgentTreeStatusKilled()
	case AgentStateEnded:
		return msgs.AgentTreeStatusEnded()
	}
	return ""
}

// AgentTreeStageLabel 返回 /boost 阶段种类按界面语言 lang 本地化的短标题。
func AgentTreeStageLabel(stageKind, boostKind, lang string) string {
	msgs := locales.In(lang)
	switch stageKind {
	case BoostStageCoordinator:
		return msgs.AgentTreeStageCoordinator()
	case BoostStageL0:
		if boostKind == BoostKindInvestigate {
			return msgs.AgentTreeStageL0Investigate()
		}
		return msgs.AgentTreeStageL0Coding()
	case BoostStageImprove:
		return msgs.AgentTreeStageImprove()
	default:
		return ""
	}
}

// AgentTreeMessageKindText 返回执行树消息类型按界面语言 lang 本地化的标签。
func AgentTreeMessageKindText(kind, lang string) string {
	msgs := locales.In(lang)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "delegate":
		return msgs.AgentTreeMsgDelegate()
	case "report":
		return msgs.AgentTreeMsgReport()
	case "error":
		return msgs.AgentTreeMsgError()
	case "notice":
		return msgs.AgentTreeMsgNotice()
	default:
		return msgs.AgentTreeMsgMessage()
	}
}

// AgentTreeMessageTone 返回执行树消息类型的统一语义色码（"running" | "success" | "error" | "warning" | "neutral"）。
func AgentTreeMessageTone(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "delegate":
		return "running"
	case "report":
		return "success"
	case "error":
		return "error"
	case "notice":
		return "warning"
	default:
		return "neutral"
	}
}

// AgentTreeTitle 返回执行树看板默认标题（按模式与 /boost 委托类型本地化）。
func AgentTreeTitle(mode, boostKind, fallbackTitle, lang string) string {
	if t := strings.TrimSpace(fallbackTitle); t != "" {
		return t
	}
	msgs := locales.In(lang)
	if mode == AgentTreeModeBoost {
		if boostKind == BoostKindInvestigate {
			return msgs.AgentTreeBoostInvestigateTitle()
		}
		return msgs.AgentTreeBoostCodingTitle()
	}
	return msgs.AgentTreeDefaultTitle()
}

// DisplayStatusText 返回节点在卡片上展示的状态词：额度耗尽或无进展时优先展示对应告警词，否则按展示态出字，认不出的状态码照原样。
func (n AgentTreeBoardNode) DisplayStatusText(lang string) string {
	switch n.AlertSeverity {
	case SwarmAlertSeverityWarning:
		return locales.In(lang).SwarmMemberOutOfQuota()
	case SwarmAlertSeverityStuck:
		return locales.In(lang).SwarmMemberStuck()
	}
	return cmp.Or(n.State.Text(lang), strings.TrimSpace(n.Status))
}

// GroupStatusText 返回节点列在「进行中 / 已结束」分组里时行尾的状态词，组名已经说了的留空：
// 告警、出错与中断始终写明；进行中的组（activeGroup）里另写等待中的，以及夹在子树里已经完成的和认不出的。
func (n AgentTreeBoardNode) GroupStatusText(activeGroup bool, lang string) string {
	tone := n.Tone()
	switch {
	case tone == "error" || tone == "warning" || n.State.Interrupted():
	case n.State == AgentStateRunning || n.State == AgentStateEnded || !activeGroup:
		return ""
	}
	return n.DisplayStatusText(lang)
}

// DisplayTitle 返回执行树节点展示的主名称（单行化）：优先角色，其次标签、类型名、节点 ID。
func (n AgentTreeBoardNode) DisplayTitle() string {
	return tasks.SingleLine(cmp.Or(n.Role, n.Label, n.TypeName, n.ID))
}

// TitleParts 把节点的阶段标签、角色名与标签消重后拆成主标题、阶段标签与副标题，供双端一致渲染。
func (n AgentTreeBoardNode) TitleParts(stageLabel string) (primary, tag, secondary string) {
	role := strings.TrimSpace(n.Role)
	label := strings.TrimSpace(n.Label)
	stageLabel = strings.TrimSpace(stageLabel)
	if stageLabel != "" {
		switch {
		case role != "" && role != stageLabel:
			primary = role
			tag = stageLabel
			if label != "" && label != role && label != stageLabel {
				secondary = label
			}
		case label != "" && label != stageLabel:
			primary = label
			tag = stageLabel
		default:
			primary = stageLabel
		}
		return primary, tag, secondary
	}
	primary = n.DisplayTitle()
	if role != "" && label != "" && label != role {
		secondary = label
	}
	return primary, "", secondary
}

// Tone 返回执行树节点的语义色码（"error" | "warning" | "running" | "disabled" | "neutral"）；正常完成不单独着色。
func (n AgentTreeBoardNode) Tone() string {
	switch {
	case n.AlertSeverity == SwarmAlertSeverityError:
		return "error"
	case n.AlertSeverity == SwarmAlertSeverityWarning, n.AlertSeverity == SwarmAlertSeverityStuck:
		return "warning"
	case n.State == AgentStateFailed:
		return "error"
	case n.State == AgentStateRunning:
		return "running"
	case n.State.Interrupted():
		return "disabled"
	}
	return "neutral"
}

// DetailTextIn 返回按界面语言 lang 本地化的节点详情行：运行中优先当前动作，其次阶段摘要、失败原因与最后动作。
func (n AgentTreeBoardNode) DetailTextIn(lang string) string {
	if n.State == AgentStateRunning {
		if act := strings.TrimSpace(n.ActivityIn(lang)); act != "" {
			return act
		}
	}
	if sum := strings.TrimSpace(n.Summary); sum != "" {
		return sum
	}
	if txt := strings.TrimSpace(n.Failure.TextIn(lang)); txt != "" {
		return txt
	}
	return strings.TrimSpace(n.ActivityIn(lang))
}

// MetaLine 返回节点行底部的本地化元信息：「模型 · N 步 · 耗时」，全空且有工具调用时回退「N 次工具」。
func (n AgentTreeBoardNode) MetaLine(modelName, lang string) string {
	msgs := locales.In(lang)
	var parts []string
	if model := strings.TrimSpace(cmp.Or(modelName, SubagentModelText(n.Harness, n.Model, n.Effort, lang))); model != "" {
		parts = append(parts, model)
	}
	if n.Steps > 0 {
		parts = append(parts, msgs.AgentTreeNodeSteps(n.Steps))
	}
	// 进行中的行尾有实时计时，最近一次更新时的静态用时会与它冲突。
	if n.DurationMs > 0 && !n.State.Ongoing() {
		parts = append(parts, tasks.FormatElapsedIn(lang, n.DurationMs))
	}
	if len(parts) == 0 && n.ToolUses > 0 {
		parts = append(parts, msgs.AgentTreeNodeTools(n.ToolUses))
	}
	return strings.Join(parts, " · ")
}

// FilterChoices 返回汇报流节点筛选芯片列表（与总览页签的展示顺序一致）；
// 同角色/同阶段重名节点按产生先后追加 " #1"、" #2" 消歧，避免新节点加入时既有编号漂移。
func (b AgentTreeBoard) FilterChoices(lang string) []AgentTreeFilterChoice {
	ordered := b.filterChoiceNodes()
	nodes := make([]*AgentTreeBoardNode, 0, len(ordered))
	out := make([]AgentTreeFilterChoice, 0, len(ordered))
	firstIdx := make(map[string]int, len(ordered))
	var dups map[string][]int
	for _, n := range ordered {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			continue
		}
		stage := AgentTreeStageLabel(n.StageKind, cmp.Or(BoostKindOf(n.TypeName), b.BoostKind), lang)
		base := tasks.SingleLine(cmp.Or(stage, n.DisplayTitle()))
		idx := len(out)
		nodes = append(nodes, n)
		out = append(out, AgentTreeFilterChoice{ID: id, Label: base})
		if prev, seen := firstIdx[base]; !seen {
			firstIdx[base] = idx
		} else {
			if dups == nil {
				dups = map[string][]int{}
			}
			if len(dups[base]) == 0 {
				dups[base] = []int{prev, idx}
			} else {
				dups[base] = append(dups[base], idx)
			}
		}
	}
	for base, group := range dups {
		sortAgentNodesOldestFirst(group, func(i int) *AgentTreeBoardNode { return nodes[i] })
		for rank, idx := range group {
			out[idx].Label = base + " #" + strconv.Itoa(rank+1)
		}
	}
	return out
}

// PipelineNodeIDs 返回已归入任意 /boost 流水线的节点 ID 集合。
func (b AgentTreeBoard) PipelineNodeIDs() map[string]bool {
	if len(b.Pipelines) == 0 {
		return nil
	}
	ids := make(map[string]bool, len(b.Nodes))
	for pi := range b.Pipelines {
		pl := &b.Pipelines[pi]
		if id := strings.TrimSpace(pl.Coordinator.ID); id != "" {
			ids[id] = true
		}
		for ri := range pl.Rounds {
			for si := range pl.Rounds[ri].Stages {
				if id := strings.TrimSpace(pl.Rounds[ri].Stages[si].ID); id != "" {
					ids[id] = true
				}
			}
		}
	}
	return ids
}

// PartitionUnpipelined 单次扫描返回未归入任何 /boost 流水线的其余节点，以及最新顶层节点是否位于该集合中。
func (b AgentTreeBoard) PartitionUnpipelined() (extra []AgentTreeBoardNode, extraFirst bool) {
	if len(b.Pipelines) == 0 {
		return b.Nodes, len(b.Nodes) > 0
	}
	covered := b.PipelineNodeIDs()
	for _, n := range b.Nodes {
		if !covered[strings.TrimSpace(n.ID)] {
			extra = append(extra, n)
		}
	}
	if len(b.Nodes) > 0 && !covered[strings.TrimSpace(b.Nodes[0].ID)] {
		extraFirst = true
	}
	return extra, extraFirst
}

// UnpipelinedFirst 报告最新顶层节点是否属于未归入 /boost 流水线的普通子代理（零分配短路判断）；
// 为真时，混合总览页应把普通子代理分组排在旧 /boost 流水线上方。
func (b AgentTreeBoard) UnpipelinedFirst() bool {
	if len(b.Pipelines) == 0 || len(b.Nodes) == 0 {
		return false
	}
	target := strings.TrimSpace(b.Nodes[0].ID)
	if target == "" {
		return true
	}
	for pi := range b.Pipelines {
		pl := &b.Pipelines[pi]
		if strings.TrimSpace(pl.Coordinator.ID) == target {
			return false
		}
		for ri := range pl.Rounds {
			for si := range pl.Rounds[ri].Stages {
				if strings.TrimSpace(pl.Rounds[ri].Stages[si].ID) == target {
					return false
				}
			}
		}
	}
	return true
}

func (b AgentTreeBoard) filterChoiceNodes() []*AgentTreeBoardNode {
	if len(b.Pipelines) == 0 {
		out := make([]*AgentTreeBoardNode, len(b.Nodes))
		for i := range b.Nodes {
			out[i] = &b.Nodes[i]
		}
		return out
	}
	out := make([]*AgentTreeBoardNode, 0, len(b.Nodes))
	seen := make(map[string]bool, len(b.Nodes))
	appendNode := func(n *AgentTreeBoardNode) {
		id := strings.TrimSpace(n.ID)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, n)
	}
	if len(b.Nodes) > 0 {
		covered := b.PipelineNodeIDs()
		if !covered[strings.TrimSpace(b.Nodes[0].ID)] {
			for i := range b.Nodes {
				if !covered[strings.TrimSpace(b.Nodes[i].ID)] {
					appendNode(&b.Nodes[i])
				}
			}
		}
	}
	for pi := range b.Pipelines {
		pl := &b.Pipelines[pi]
		appendNode(&pl.Coordinator)
		for ri := range pl.Rounds {
			stages := pl.Rounds[ri].Stages
			for si := range stages {
				appendNode(&stages[si])
			}
		}
	}
	for i := range b.Nodes {
		appendNode(&b.Nodes[i])
	}
	return out
}

// AgentTreeActiveDetail 返回单行化并去重后的当前活跃标签与动作（无则返回空串）。
func AgentTreeActiveDetail(s *coreapi.AgentTreeState) string {
	return AgentTreeActiveDetailIn(s, "")
}

// AgentTreeActiveDetailIn 返回按界面语言 lang 本地化、单行化并去重后的当前活跃标签与动作（无则返回空串）。
func AgentTreeActiveDetailIn(s *coreapi.AgentTreeState, lang string) string {
	if s == nil {
		return ""
	}
	label := tasks.SingleLine(s.ActiveLabel)
	action := tasks.SingleLine(s.ActiveActionIn(lang))
	var parts []string
	if label != "" {
		parts = append(parts, label)
	}
	if action != "" && action != label {
		parts = append(parts, action)
	}
	return strings.Join(parts, " · ")
}

// AgentTreeEntry 返回多代理执行树的入口摘要投影（供聊天条与后台任务页入口卡片共用）；无非 swarm 节点时返回 nil。
func AgentTreeEntry(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState, processAlive bool, lang string) *AgentTreeEntrySummary {
	roots := NonSwarmAgentTreeRoots(s, swarm)
	if len(roots) == 0 {
		return nil
	}
	mode, boostKind := agentTreeModeFromState(s, swarm)
	return AgentTreeEntryFromRoots(s, roots, mode, boostKind, processAlive, lang)
}

// EffectiveAgentTreeActiveCount 返回考虑父进程存活与独立托管跨工具委派节点后的活跃节点数。
func EffectiveAgentTreeActiveCount(s *coreapi.AgentTreeState, processAlive bool) int {
	if s == nil {
		return 0
	}
	if processAlive {
		return s.ActiveCount
	}
	n := 0
	for _, r := range s.Roots {
		if r.Delegated && !r.Killed && agentNodeState(r.Status, r.Killed, true) == AgentStateRunning {
			n += max(r.ActiveCount, 1)
		}
	}
	return n
}

// AgentTreeEntryFromRoots 基于已过滤的非 swarm 根节点与模式构造入口摘要，供调用方避免重复扫描 roots。
func AgentTreeEntryFromRoots(s *coreapi.AgentTreeState, roots []coreapi.AgentTreeRootSummary, mode, boostKind string, processAlive bool, lang string) *AgentTreeEntrySummary {
	if s == nil || len(roots) == 0 {
		return nil
	}
	msgs := locales.In(lang)
	title := AgentTreeTitle(mode, boostKind, "", lang)
	nodeCount := max(s.TotalNodes, len(roots))
	rootNames := agentTreeDistinctRootNames(roots)
	primaryRoot := ""
	if len(rootNames) > 0 {
		primaryRoot = rootNames[0]
	}
	activeDetail := AgentTreeActiveDetailIn(s, lang)
	idleDetail := strings.Join(rootNames, " · ")
	if idleDetail == "" {
		idleDetail = msgs.AgentTreeHistoryHint()
	}
	activeCount := EffectiveAgentTreeActiveCount(s, processAlive)
	running := activeCount > 0
	entrySummary := agentTreeEntryCardSummary(msgs, nodeCount, running, activeDetail, rootNames)
	endText, endTone := agentTreeEntryEndStatus(msgs, activeCount, s.AlertCount, running)
	cardSubtitle := msgs.AgentTreeEntryNodes(nodeCount)
	if activeCount > 0 {
		cardSubtitle += " · " + msgs.AgentTreeEntryRunning(activeCount)
	}
	return &AgentTreeEntrySummary{
		Title:            title,
		PrimaryRootTitle: primaryRoot,
		Running:          running,
		ActiveDetail:     activeDetail,
		IdleDetail:       idleDetail,
		CardSubtitle:     cardSubtitle,
		EntrySummary:     entrySummary,
		EntryEndText:     endText,
		EntryEndTone:     endTone,
	}
}

// AgentTreeEntry 返回当前对话状态的多代理执行树入口摘要；不存在非 swarm 节点时返回 nil。
func (s State) AgentTreeEntry(lang string) *AgentTreeEntrySummary {
	return AgentTreeEntry(s.AgentTree, s.Swarm, s.SessionAlive(), lang)
}

func agentTreeDistinctRootNames(roots []coreapi.AgentTreeRootSummary) []string {
	seen := make(map[string]bool, len(roots))
	var out []string
	for _, r := range roots {
		name := tasks.SingleLine(cmp.Or(r.Role, r.Label))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func agentTreeEntryCardSummary(msgs locales.Messages, nodeCount int, running bool, activeDetail string, rootNames []string) string {
	var parts []string
	if nodeCount > 0 {
		parts = append(parts, msgs.AgentTreeEntryNodes(nodeCount))
	}
	if running && activeDetail != "" {
		parts = append(parts, activeDetail)
	} else if !running {
		limit := min(len(rootNames), 2)
		if limit > 0 {
			parts = append(parts, strings.Join(rootNames[:limit], " · "))
		} else {
			parts = append(parts, msgs.AgentTreeHistoryHint())
		}
	}
	return strings.Join(parts, " · ")
}

func agentTreeEntryEndStatus(msgs locales.Messages, activeCount, alertCount int, running bool) (text, tone string) {
	if alertCount > 0 {
		return msgs.AgentTreeEntryAlerts(alertCount), "warning"
	}
	if running && activeCount > 0 {
		return msgs.AgentTreeEntryRunning(activeCount), "running"
	}
	return "", ""
}

// ReadNotice 返回读取落盘出错时的本地化提示；无错时为空串。
func (b AgentTreeBoard) ReadNotice(lang string) string {
	return SwarmReadNotice(b.ReadError, b.Stale, len(b.Nodes) > 0 || len(b.Messages) > 0, lang)
}

// AlertText 返回一条执行树告警按 lang 本地化的展示文案（复用协同工作板告警文案规则）。
func (b AgentTreeBoard) AlertText(a coreapi.AgentTreeAlert, lang string) string {
	return SwarmAlertText(coreapi.SwarmAlert{
		ID:             a.ID,
		Kind:           a.Kind,
		Member:         cmp.Or(a.Label, a.NodeID),
		ConversationID: a.NodeID,
		Detail:         a.DetailIn(lang),
		Since:          a.Since,
	}, lang)
}

// HasSetback 报告有没有节点出错或被中断，这时要把副摘要行亮出来。
func (b AgentTreeBoard) HasSetback() bool {
	return b.AlertCount > 0 || slices.ContainsFunc(b.Nodes, func(n AgentTreeBoardNode) bool {
		return n.State == AgentStateFailed || n.State.Interrupted()
	})
}

// Subtitle 返回执行树看板顶栏副摘要行（按 lang 出字）。
func (b AgentTreeBoard) Subtitle(lang string) string {
	msgs := locales.In(lang)
	if !b.Loaded {
		return corelocales.In(lang).AgentTreeLoading()
	}
	var running, completed, failed, stopped int
	for _, n := range b.Nodes {
		switch n.State {
		case AgentStateRunning:
			running++
		case AgentStateCompleted:
			completed++
		case AgentStateFailed:
			failed++
		case AgentStateStopped, AgentStateKilled:
			stopped++
		}
	}
	var parts []string
	if running > 0 {
		parts = append(parts, msgs.AgentTreeSummaryRunning(running))
	}
	if failed > 0 {
		parts = append(parts, msgs.AgentTreeSummaryFailed(failed))
	}
	if completed > 0 {
		parts = append(parts, msgs.AgentTreeSummaryCompleted(completed))
	}
	if stopped > 0 {
		parts = append(parts, msgs.AgentTreeSummaryStopped(stopped))
	}
	if len(parts) == 0 && len(b.Nodes) > 0 {
		parts = append(parts, msgs.AgentTreeSummaryNodes(len(b.Nodes)))
	}
	return strings.Join(parts, " · ")
}

// FilterMessages 按节点 ID 筛选汇报流（命中发送方、接收方或落盘节点）；nodeID 为空返回全部。
func (b AgentTreeBoard) FilterMessages(nodeID string) []AgentTreeBoardMessage {
	id := strings.TrimSpace(nodeID)
	if id == "" {
		if b.Messages == nil {
			return []AgentTreeBoardMessage{}
		}
		return b.Messages
	}
	out := make([]AgentTreeBoardMessage, 0, len(b.Messages))
	for _, m := range b.Messages {
		if m.FromID == id || m.ToID == id || m.NodeID == id {
			out = append(out, m)
		}
	}
	return out
}

// AgentTreeBoardFromState 在首次 conv.agent_tree 推送到达前，用 conv.state.agent_tree 构造初始占位看板快照。
func AgentTreeBoardFromState(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState, processAlive bool) AgentTreeBoard {
	if s == nil {
		return AgentTreeBoard{Mode: AgentTreeModeTree, Nodes: []AgentTreeBoardNode{}, Messages: []AgentTreeBoardMessage{}}
	}
	mode, boostKind := agentTreeModeFromState(s, swarm)
	return AgentTreeBoardFromRoots(s, NonSwarmAgentTreeRoots(s, swarm), mode, boostKind, processAlive)
}

// AgentTreeBoardFromRoots 基于已按新在前过滤好的非 swarm 根节点与模式构造初始占位看板快照。
func AgentTreeBoardFromRoots(s *coreapi.AgentTreeState, roots []coreapi.AgentTreeRootSummary, mode, boostKind string, processAlive bool) AgentTreeBoard {
	if s == nil {
		return AgentTreeBoard{Mode: AgentTreeModeTree, Nodes: []AgentTreeBoardNode{}, Messages: []AgentTreeBoardMessage{}}
	}
	nodes := make([]AgentTreeBoardNode, 0, len(roots))
	for i, r := range roots {
		n := AgentTreeRootNode(r, processAlive)
		n.chronOrder = len(roots) - i
		nodes = append(nodes, n)
	}
	activeCount := EffectiveAgentTreeActiveCount(s, processAlive)
	return AgentTreeBoard{
		Mode:        mode,
		BoostKind:   boostKind,
		Nodes:       nodes,
		Messages:    []AgentTreeBoardMessage{},
		TotalNodes:  max(s.TotalNodes, len(nodes)),
		ActiveCount: activeCount,
		AlertCount:  s.AlertCount,
	}
}

// AgentTreeBoard 返回当前对话合并并投影好的多代理执行树看板快照；未订阅或尚未收到推送时用 conv.state.agent_tree 兜底。
func (c *Conversation) AgentTreeBoard() AgentTreeBoard {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := watchedAs[AgentTreeBoard](c, AgentTreeTarget())
	if !ok {
		return AgentTreeBoardFromState(c.state.AgentTree, c.state.Swarm, c.state.SessionAlive())
	}
	if p == nil {
		b := AgentTreeBoardFromState(c.state.AgentTree, c.state.Swarm, c.state.SessionAlive())
		b.Watched = true
		return b
	}
	return *p
}

func (c *Conversation) applyAgentTree(line []byte) bool {
	var push coreapi.AgentTreePush
	if err := json.Unmarshal(line, &push); err != nil {
		log.Printf("chat: %s decode conv.agent_tree: %v", c.name, err)
		return false
	}
	source, workflows := splitAgentTreePush(push)
	c.mu.Lock()
	defer c.mu.Unlock()
	source.live = c.state.SessionAlive()
	tree := c.followAgentTreeLocked(source)
	workflow := c.followWorkflowsLocked(workflows)
	return tree || workflow
}

// followAgentTreeLocked 把看着的执行树看板换成 source 这一版；工作流的进展不在 source 里，只有它变时看板不动。
func (c *Conversation) followAgentTreeLocked(source agentTreeSource) bool {
	target := AgentTreeTarget()
	cur, ok := watchedAs[AgentTreeBoard](c, target)
	if !ok || cur != nil && reflect.DeepEqual(cur.source, source) {
		return false
	}
	rev := 1
	if cur != nil {
		rev = cur.Rev + 1
	}
	next := source.board(rev)
	c.watched[target] = &next
	c.revs.AgentTreeBoard++
	return true
}

// agentTreeSource 是执行树看板用到的那部分 conv.agent_tree 推送。
type agentTreeSource struct {
	push coreapi.AgentTreePush // Nodes 里已去掉工作流和它派出的子代理
	// hadNodes：推送里原来有节点，这时只留和看板节点有关的消息。
	hadNodes bool
	// live：会话有进程在跑（见 State.SessionAlive），没有时停在运行或等待的节点都算已结束。
	live bool
}

func splitAgentTreePush(push coreapi.AgentTreePush) (agentTreeSource, []sessionproto.WorkflowNodes) {
	hadNodes := len(push.Nodes) > 0
	rest, workflows := sessionproto.SplitWorkflowNodes(push.Nodes)
	push.Nodes = rest
	// 这几个总数看板自己算；连同工作流子代理的告警，留着会让看板跟着工作流刷新。
	push.TotalNodes, push.ActiveCount, push.AlertCount = 0, 0, 0
	if len(workflows) > 0 {
		push.Alerts = slices.DeleteFunc(slices.Clone(push.Alerts), func(a coreapi.AgentTreeAlert) bool {
			return slices.ContainsFunc(workflows, func(w sessionproto.WorkflowNodes) bool {
				return a.NodeID == w.Run.ID || slices.ContainsFunc(w.Agents, func(n coreapi.AgentTreeNode) bool { return n.ID == a.NodeID })
			})
		})
	}
	return agentTreeSource{push: push, hadNodes: hadNodes}, workflows
}

// board 无状态地把推送投影为看板视图：
// 自动识别 DeepCoder / DeepInvestigator 节点并按协调者与重入轮次分组产出流水线视图；
// 仅当最新顶层节点属于 /boost 流水线时顶栏采用 boost 模式，其余普通子代理仍保留在 Nodes 中供混合展示。
func (s agentTreeSource) board(rev int) AgentTreeBoard {
	push := s.push
	alerts, alertSevByNode := projectAgentTreeAlerts(push.Alerts)
	nodes, nodeMap := projectAgentTreeNodes(push.Nodes, alertSevByNode, s.live)
	msgs := projectAgentTreeMessages(push.Messages, nodeMap, s.hadNodes)
	pipelines := buildBoostPipelines(nodes)
	activeCount := countActiveBoardNodes(nodes)
	filteredAlerts := filterBoardAlerts(alerts, nodeMap)

	board := AgentTreeBoard{
		Watched:       true,
		Loaded:        true,
		Rev:           rev,
		SessionID:     push.SessionID,
		Mode:          AgentTreeModeTree,
		Nodes:         nodes,
		Pipelines:     pipelines,
		Messages:      msgs,
		Alerts:        filteredAlerts,
		TotalNodes:    len(nodes),
		ActiveCount:   activeCount,
		AlertCount:    len(filteredAlerts),
		TotalMessages: max(push.TotalMessages, len(msgs)),
		ReadError:     push.ReadError,
		Stale:         push.Stale,
		source:        s,
	}
	if len(pipelines) > 0 && !board.UnpipelinedFirst() {
		board.Mode = AgentTreeModeBoost
		board.BoostKind = pipelines[0].Kind
		board.Title = pipelines[0].Title
	}
	return board
}

func projectAgentTreeAlerts(raw []coreapi.AgentTreeAlert) ([]AgentTreeBoardAlert, map[string]string) {
	sevByNode := map[string]string{}
	alerts := make([]AgentTreeBoardAlert, 0, len(raw))
	for _, a := range raw {
		sev := SwarmAlertSeverity(a.Kind)
		alerts = append(alerts, AgentTreeBoardAlert{
			AgentTreeAlert: a,
			Severity:       sev,
		})
		if a.NodeID != "" && sev != "" {
			sevByNode[a.NodeID] = mergeSwarmSeverity(sevByNode[a.NodeID], sev)
		}
	}
	return alerts, sevByNode
}

func projectAgentTreeNodes(raw []coreapi.AgentTreeNode, alertSevByNode map[string]string, live bool) ([]AgentTreeBoardNode, map[string]AgentTreeBoardNode) {
	nonSwarmNodes := filterBoardNodes(raw)
	nodes := make([]AgentTreeBoardNode, 0, len(nonSwarmNodes))
	nodeMap := make(map[string]AgentTreeBoardNode, len(nonSwarmNodes))
	for i, n := range nonSwarmNodes {
		var dur int64
		if n.StartedAt > 0 && n.UpdatedAt >= n.StartedAt {
			dur = n.UpdatedAt - n.StartedAt
		}
		sev := alertSevByNode[n.ID]
		if n.Failure != nil {
			sev = mergeSwarmSeverity(sev, SwarmAlertSeverity(n.Failure.Kind))
		}
		n.Worktree = n.Worktree.Clone()
		bn := AgentTreeBoardNode{
			AgentTreeNode: n,
			StageKind:     BoostStageKindOf(n.TypeName),
			State:         agentNodeState(n.Status, n.Killed, live || n.Delegated),
			AlertSeverity: sev,
			DurationMs:    dur,
			WorktreeLabel: FormatWorktreeLabel(n.Worktree, ""),
			chronOrder:    i + 1,
		}
		nodes = append(nodes, bn)
		nodeMap[bn.ID] = bn
	}
	return orderAgentTreeNodes(nodes), nodeMap
}

func orderAgentTreeNodes(nodes []AgentTreeBoardNode) []AgentTreeBoardNode {
	if len(nodes) <= 1 {
		if len(nodes) == 1 {
			nodes[0].BranchActive = nodes[0].State.Ongoing()
		}
		return nodes
	}
	roots, children := buildAgentTreeAdj(nodes)
	out := make([]AgentTreeBoardNode, 0, len(nodes))
	visited := make([]bool, len(nodes))
	var visit func(idx int)
	visit = func(idx int) {
		if visited[idx] {
			return
		}
		visited[idx] = true
		out = append(out, nodes[idx])
		for _, ch := range children[idx] {
			visit(ch)
		}
	}
	visitBranch := func(root int) {
		start := len(out)
		visit(root)
		branch := out[start:]
		if slices.ContainsFunc(branch, func(n AgentTreeBoardNode) bool {
			return n.State.Ongoing()
		}) {
			for i := range branch {
				branch[i].BranchActive = true
			}
		}
	}
	for _, r := range roots {
		visitBranch(r)
	}
	if len(out) < len(nodes) {
		visitUnvisitedAgentNodes(nodes, visited, visitBranch)
	}
	return out
}

func buildAgentTreeAdj(nodes []AgentTreeBoardNode) (roots []int, children [][]int) {
	idToIdx := make(map[string]int, len(nodes))
	for i := range nodes {
		if id := strings.TrimSpace(nodes[i].ID); id != "" {
			if _, exists := idToIdx[id]; !exists {
				idToIdx[id] = i
			}
		}
	}
	children = make([][]int, len(nodes))
	for i := range nodes {
		pid := strings.TrimSpace(nodes[i].ParentID)
		if pIdx, ok := idToIdx[pid]; ok && pid != "" && pid != strings.TrimSpace(nodes[i].ID) && pIdx != i {
			children[pIdx] = append(children[pIdx], i)
			continue
		}
		roots = append(roots, i)
	}
	sortAgentTreeSiblingIndices(roots, nodes)
	for p := range children {
		sortAgentTreeSiblingIndices(children[p], nodes)
	}
	return roots, children
}

func visitUnvisitedAgentNodes(nodes []AgentTreeBoardNode, visited []bool, visit func(int)) {
	var rest []int
	for i := range nodes {
		if !visited[i] {
			rest = append(rest, i)
		}
	}
	sortAgentTreeSiblingIndices(rest, nodes)
	for _, idx := range rest {
		visit(idx)
	}
}

func sortAgentTreeSiblingIndices(indices []int, nodes []AgentTreeBoardNode) {
	sortAgentNodesOldestFirst(indices, func(i int) *AgentTreeBoardNode { return &nodes[i] })
	slices.Reverse(indices)
}

func sortAgentNodesOldestFirst(indices []int, nodeAt func(int) *AgentTreeBoardNode) {
	if len(indices) <= 1 {
		return
	}
	group := make([]*sessionproto.AgentTreeNode, len(indices))
	for i, idx := range indices {
		group[i] = &nodeAt(idx).AgentTreeNode
	}
	order := sessionproto.NewAgentSpawnOrder(group)
	slices.SortStableFunc(indices, func(aIdx, bIdx int) int {
		a, b := nodeAt(aIdx), nodeAt(bIdx)
		return cmp.Or(order.Compare(&a.AgentTreeNode, &b.AgentTreeNode), cmp.Compare(a.chronOrder, b.chronOrder))
	})
}

func projectAgentTreeMessages(raw []coreapi.AgentTreeMessage, nodeMap map[string]AgentTreeBoardNode, hadRawNodes bool) []AgentTreeBoardMessage {
	msgs := make([]AgentTreeBoardMessage, 0, len(raw))
	for _, m := range raw {
		if hadRawNodes && m.Kind != "notice" && !messageHitsNodes(m, nodeMap) {
			continue
		}
		msgs = append(msgs, AgentTreeBoardMessage{
			AgentTreeMessage: m,
			ShortTime:        BoardShortTime(m.Timestamp, m.Time, time.Local),
		})
	}
	return msgs
}

func messageHitsNodes(m coreapi.AgentTreeMessage, nodeMap map[string]AgentTreeBoardNode) bool {
	if _, ok := nodeMap[m.NodeID]; ok {
		return true
	}
	if _, ok := nodeMap[m.FromID]; ok {
		return true
	}
	_, ok := nodeMap[m.ToID]
	return ok
}

func countActiveBoardNodes(nodes []AgentTreeBoardNode) int {
	n := 0
	for _, node := range nodes {
		if node.State == AgentStateRunning {
			n++
		}
	}
	return n
}

func filterBoardAlerts(alerts []AgentTreeBoardAlert, nodeMap map[string]AgentTreeBoardNode) []AgentTreeBoardAlert {
	out := make([]AgentTreeBoardAlert, 0, len(alerts))
	for _, a := range alerts {
		if _, ok := nodeMap[a.NodeID]; ok {
			out = append(out, a)
		}
	}
	return out
}

func filterBoardNodes(src []coreapi.AgentTreeNode) []coreapi.AgentTreeNode {
	filtered, _ := sessionproto.FilterNonSwarmAgentTreeNodes(src)
	return filtered
}

func buildBoostPipelines(nodes []AgentTreeBoardNode) []BoostPipeline {
	childrenByParent := map[string][]AgentTreeBoardNode{}
	var coords []AgentTreeBoardNode
	for _, n := range nodes {
		if IsBoostCoordinator(n.TypeName) {
			coords = append(coords, n)
		}
		if n.ParentID != "" && !IsBoostCoordinator(n.TypeName) {
			childrenByParent[n.ParentID] = append(childrenByParent[n.ParentID], n)
		}
	}
	if len(coords) == 0 {
		return nil
	}

	pipelines := make([]BoostPipeline, 0, len(coords))
	for _, coord := range coords {
		kind := BoostKindOf(coord.TypeName)
		children := sortBoostChildrenAsc(childrenByParent[coord.ID])
		rounds := groupBoostRounds(children)
		var pipelineTokens int64 = coord.Tokens
		for ri := range rounds {
			rounds[ri].Stages = expandStageDescendants(rounds[ri].Stages, childrenByParent)
			var roundTokens int64
			for _, st := range rounds[ri].Stages {
				roundTokens += st.Tokens
			}
			rounds[ri].Tokens = roundTokens
			pipelineTokens += roundTokens
		}
		pipelines = append(pipelines, BoostPipeline{
			Kind:        kind,
			Title:       cmp.Or(coord.Role, coord.Label),
			Tokens:      pipelineTokens,
			Coordinator: coord,
			Rounds:      rounds,
		})
	}
	return pipelines
}

func expandStageDescendants(stages []AgentTreeBoardNode, childrenByParent map[string][]AgentTreeBoardNode) []AgentTreeBoardNode {
	hasDesc := false
	for _, st := range stages {
		if len(childrenByParent[st.ID]) > 0 {
			hasDesc = true
			break
		}
	}
	if !hasDesc {
		return stages
	}
	out := make([]AgentTreeBoardNode, 0, len(stages))
	visited := make(map[string]bool, len(stages))
	var appendSubtree func(n AgentTreeBoardNode)
	appendSubtree = func(n AgentTreeBoardNode) {
		if n.ID != "" {
			if visited[n.ID] {
				return
			}
			visited[n.ID] = true
		}
		out = append(out, n)
		for _, ch := range childrenByParent[n.ID] {
			if IsBoostCoordinator(ch.TypeName) {
				continue
			}
			appendSubtree(ch)
		}
	}
	for _, st := range stages {
		appendSubtree(st)
	}
	return out
}

func sortBoostChildrenAsc(src []AgentTreeBoardNode) []AgentTreeBoardNode {
	if len(src) <= 1 {
		return slices.Clone(src)
	}
	indices := make([]int, len(src))
	for i := range indices {
		indices[i] = i
	}
	sortAgentNodesOldestFirst(indices, func(i int) *AgentTreeBoardNode { return &src[i] })
	out := make([]AgentTreeBoardNode, len(src))
	for i, idx := range indices {
		out[i] = src[idx]
	}
	return out
}

func groupBoostRounds(children []AgentTreeBoardNode) []BoostRound {
	if len(children) == 0 {
		return nil
	}
	var rounds []BoostRound
	cur := BoostRound{Index: 1}
	hasImprove := false
	hasTerminalL0 := false
	lastL0Step := -1

	flush := func() {
		if len(cur.Stages) > 0 {
			rounds = append(rounds, cur)
			cur = BoostRound{Index: len(rounds) + 1}
			hasImprove = false
			hasTerminalL0 = false
			lastL0Step = -1
		}
	}

	for _, ch := range children {
		startNew := false
		if hasImprove && ch.StageKind != BoostStageImprove {
			startNew = true
		} else if ch.StageKind == BoostStageL0 && hasTerminalL0 && (ch.SpawnStepIndex > lastL0Step+1 || lastL0Step == 0) {
			startNew = true
		}
		if startNew {
			flush()
		}
		cur.Stages = append(cur.Stages, ch)
		if ch.StageKind == BoostStageImprove {
			hasImprove = true
		}
		if ch.StageKind == BoostStageL0 {
			if sessionproto.IsAgentNodeTerminal(ch.Status) {
				hasTerminalL0 = true
			}
			lastL0Step = ch.SpawnStepIndex
		}
	}
	flush()
	return rounds
}
