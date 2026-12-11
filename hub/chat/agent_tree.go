package chat

import (
	"cmp"
	"encoding/json"
	"log"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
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

// AgentTreeBoardNode 是执行树看板中的单个节点视图，补充阶段种类、已终止标记与归并告警严重度。
type AgentTreeBoardNode struct {
	coreapi.AgentTreeNode
	StageKind     string `json:"stageKind,omitempty"` // coordinator | l0 | improve | worker
	Terminated    bool   `json:"terminated,omitempty"`
	AlertSeverity string `json:"alertSeverity,omitempty"`
	DurationMs    int64  `json:"durationMs,omitempty"`
	chronOrder    int    // 投影前按发现先后记录的 1-based 序号，仅用于重名筛选芯片稳定编号
}

// BoostRound 表示单个 /boost 协调者的一轮执行阶段（支持多轮重入分组）。
type BoostRound struct {
	Index  int                  `json:"index"`
	Stages []AgentTreeBoardNode `json:"stages"`
}

// BoostPipeline 是按协调者投影出的 /boost 流水线视图。
type BoostPipeline struct {
	Kind        string             `json:"kind"` // coding | investigate
	Title       string             `json:"title,omitempty"`
	Coordinator AgentTreeBoardNode `json:"coordinator"`
	Rounds      []BoostRound       `json:"rounds"`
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

// IsBoostCoordinator 判断 TypeName 是否为 /boost 协调者节点。
func IsBoostCoordinator(typeName string) bool {
	t := strings.TrimSpace(typeName)
	return t == "DeepCoder" || t == "DeepInvestigator"
}

// BoostStageKindOf 识别 /boost 节点所属阶段种类。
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

// agentTreeLatestStarts 返回执行树（非纯 swarm 根节点）与协同工作板（纯 swarm 根节点）各自最近一个根节点的开始时刻（主机 Unix 毫秒），
// 没有或不知道时为 0。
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

// AgentTreeRootsNewestFirst 按新开始的在前列出 conv.state.agent_tree 的顶层根节点（核心按开始先后给，这里倒过来）；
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
// 已完成、出错、被结束的根节点在「后台与多代理」里不逐行列出。
func AgentTreeRootOngoing(r coreapi.AgentTreeRootSummary, processAlive bool) bool {
	return processAlive && !r.Killed &&
		(r.Status == sessionproto.AgentNodeRunning || r.Status == sessionproto.AgentNodeWaiting)
}

// NonSwarmAgentTreeRoots 返回 conv.state.agent_tree 中除纯 /swarm 成员外的顶层根节点（新节点在前，旧节点在后）。
func NonSwarmAgentTreeRoots(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) []coreapi.AgentTreeRootSummary {
	if s == nil {
		return nil
	}
	var out []coreapi.AgentTreeRootSummary
	// 倒着走就是新的在前（同 AgentTreeRootsNewestFirst），不必先复制一份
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

// AgentTreeStatusText 把执行树节点一维状态码转为界面语言 lang 的展示词。
func AgentTreeStatusText(status, lang string) string {
	msgs := locales.In(lang)
	switch strings.ToLower(strings.TrimSpace(status)) {
	case sessionproto.AgentNodeRunning:
		return msgs.AgentTreeStatusRunning()
	case sessionproto.AgentNodeWaiting:
		return msgs.AgentTreeStatusWaiting()
	case sessionproto.AgentNodeCompleted:
		return msgs.AgentTreeStatusCompleted()
	case sessionproto.AgentNodeFailed:
		return msgs.AgentTreeStatusFailed()
	case sessionproto.AgentNodeStopped:
		return msgs.AgentTreeStatusStopped()
	case sessionproto.AgentNodeKilled:
		return msgs.AgentTreeStatusKilled()
	default:
		return status
	}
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

// DisplayStatusText 返回节点在卡片上展示的状态词：额度耗尽时优先说「额度用完」，否则按节点一维状态出字。
func (n AgentTreeBoardNode) DisplayStatusText(lang string) string {
	if n.AlertSeverity == SwarmAlertSeverityWarning {
		return locales.In(lang).SwarmMemberOutOfQuota()
	}
	return AgentTreeStatusText(n.Status, lang)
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

// Tone 返回执行树节点的统一语义色码（"error" | "warning" | "running" | "success" | "disabled" | "neutral"）及是否空心圆点。
func (n AgentTreeBoardNode) Tone() (tone string, hollow bool) {
	if n.AlertSeverity == SwarmAlertSeverityError {
		return "error", false
	}
	if n.AlertSeverity == SwarmAlertSeverityWarning {
		return "warning", false
	}
	switch n.Status {
	case sessionproto.AgentNodeFailed:
		return "error", false
	case sessionproto.AgentNodeRunning:
		return "running", false
	case sessionproto.AgentNodeWaiting:
		return "neutral", true
	case sessionproto.AgentNodeCompleted:
		return "success", false
	case sessionproto.AgentNodeStopped, sessionproto.AgentNodeKilled:
		return "disabled", false
	default:
		return "neutral", false
	}
}

// DetailText 返回节点详情行：运行中优先当前动作，其次阶段摘要、失败原因与最后动作。
func (n AgentTreeBoardNode) DetailText() string {
	if strings.EqualFold(strings.TrimSpace(n.Status), sessionproto.AgentNodeRunning) {
		if act := strings.TrimSpace(n.Activity); act != "" {
			return act
		}
	}
	if sum := strings.TrimSpace(n.Summary); sum != "" {
		return sum
	}
	if n.Failure != nil {
		if txt := strings.TrimSpace(n.Failure.Text); txt != "" {
			return txt
		}
	}
	return strings.TrimSpace(n.Activity)
}

// MetaLine 返回节点行底部的本地化元信息：「模型 · N 步 · 耗时」，全空且有工具调用时回退「N 次工具」。
func (n AgentTreeBoardNode) MetaLine(modelName, lang string) string {
	msgs := locales.In(lang)
	var parts []string
	if model := strings.TrimSpace(cmp.Or(modelName, ModelName(n.Model))); model != "" {
		parts = append(parts, model)
	}
	if n.Steps > 0 {
		parts = append(parts, msgs.AgentTreeNodeSteps(n.Steps))
	}
	if n.DurationMs > 0 {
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
		sortFilterChoiceChronAsc(group, nodes)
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

// UnpipelinedNodes 返回看板节点中未归入任何 /boost 流水线的其余节点（保持原有先序与新在前顺序）。
func (b AgentTreeBoard) UnpipelinedNodes() []AgentTreeBoardNode {
	extra, _ := b.PartitionUnpipelined()
	return extra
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

func sortFilterChoiceChronAsc(group []int, nodes []*AgentTreeBoardNode) {
	useSpawnStep, anyStarted, allChronOrder := agentNodeOrderFlags(group, func(i int) *AgentTreeBoardNode { return nodes[i] }, true)
	slices.SortFunc(group, func(aIdx, bIdx int) int {
		a, b := nodes[aIdx], nodes[bIdx]
		if c := compareAgentNodeChronAsc(a, b, useSpawnStep, anyStarted); c != 0 {
			return c
		}
		if allChronOrder {
			if c := cmp.Compare(a.chronOrder, b.chronOrder); c != 0 {
				return c
			}
		}
		return cmp.Compare(aIdx, bIdx)
	})
}

// AgentTreeStateTitle 返回 conv.state.agent_tree 对应的模式本地化标题。
func AgentTreeStateTitle(s *coreapi.AgentTreeState, lang string) string {
	mode, boostKind := AgentTreeModeFromState(s)
	return AgentTreeTitle(mode, boostKind, "", lang)
}

// AgentTreeActiveDetail 返回单行化并去重后的当前活跃标签与动作（无则返回空串）。
func AgentTreeActiveDetail(s *coreapi.AgentTreeState) string {
	if s == nil {
		return ""
	}
	label := tasks.SingleLine(s.ActiveLabel)
	action := tasks.SingleLine(s.ActiveAction)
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
	activeDetail := AgentTreeActiveDetail(s)
	idleDetail := strings.Join(rootNames, " · ")
	if idleDetail == "" {
		idleDetail = msgs.AgentTreeHistoryHint()
	}
	running := processAlive && s.ActiveCount > 0
	activeCount := 0
	if running {
		activeCount = s.ActiveCount
	}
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
	return AgentTreeEntry(s.AgentTree, s.Swarm, s.Process, lang)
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
		Detail:         a.Detail,
		Since:          a.Since,
	}, lang)
}

// Subtitle 返回执行树看板顶栏副摘要行（按 lang 出字）。
func (b AgentTreeBoard) Subtitle(lang string) string {
	msgs := locales.In(lang)
	if !b.Loaded {
		return msgs.AgentTreeLoading()
	}
	var running, completed, failed, stopped int
	for _, n := range b.Nodes {
		switch n.Status {
		case sessionproto.AgentNodeRunning:
			running++
		case sessionproto.AgentNodeCompleted:
			completed++
		case sessionproto.AgentNodeFailed:
			failed++
		case sessionproto.AgentNodeStopped, sessionproto.AgentNodeKilled:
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
		nodes = append(nodes, AgentTreeBoardNode{
			AgentTreeNode: coreapi.AgentTreeNode{
				ID:          r.ID,
				Depth:       1,
				TypeName:    r.TypeName,
				Role:        r.Role,
				Label:       r.Label,
				Status:      r.Status,
				Killed:      r.Killed,
				SwarmMember: r.Swarm,
			},
			StageKind:  BoostStageKindOf(r.TypeName),
			Terminated: isAgentNodeTerminated(r.Status, r.Killed),
			chronOrder: len(roots) - i,
		})
	}
	activeCount := 0
	if processAlive {
		activeCount = s.ActiveCount
	}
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
		return AgentTreeBoardFromState(c.state.AgentTree, c.state.Swarm, c.state.Process)
	}
	if p == nil {
		b := AgentTreeBoardFromState(c.state.AgentTree, c.state.Swarm, c.state.Process)
		b.Watched = true
		return b
	}
	return *p
}

// applyAgentTree 合并一条 conv.agent_tree 推送，有变化时返回 true。未订阅时忽略。
func (c *Conversation) applyAgentTree(line []byte) bool {
	var push coreapi.AgentTreePush
	if err := json.Unmarshal(line, &push); err != nil {
		log.Printf("chat: %s decode conv.agent_tree: %v", c.name, err)
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	target := AgentTreeTarget()
	cur, ok := watchedAs[AgentTreeBoard](c, target)
	if !ok {
		return false
	}
	rev := 1
	if cur != nil {
		rev = cur.Rev + 1
	}
	next := ProjectAgentTree(push, rev)
	c.watched[target] = &next
	c.revs.Watched++
	return true
}

// ProjectAgentTree 无状态地将核心下发的通用 AgentTreePush 投影为看板视图：
// 自动识别 DeepCoder / DeepInvestigator 节点并按协调者与重入轮次分组产出流水线视图；
// 仅当最新顶层节点属于 /boost 流水线时顶栏采用 boost 模式，其余普通子代理仍保留在 Nodes 中供混合展示。
func ProjectAgentTree(push coreapi.AgentTreePush, rev int) AgentTreeBoard {
	alerts, alertSevByNode := projectAgentTreeAlerts(push.Alerts)
	nodes, nodeMap := projectAgentTreeNodes(push.Nodes, alertSevByNode)
	msgs := projectAgentTreeMessages(push.Messages, nodeMap, len(push.Nodes) > 0)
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
	}
	if len(pipelines) > 0 && !board.UnpipelinedFirst() {
		board.Mode = AgentTreeModeBoost
		board.BoostKind = pipelines[0].Kind
		board.Title = pipelines[0].Title
	}
	return board
}

func isAgentNodeTerminated(status string, killed bool) bool {
	if status == sessionproto.AgentNodeCompleted {
		return false
	}
	return killed || status == sessionproto.AgentNodeKilled || status == sessionproto.AgentNodeStopped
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
		if a.NodeID != "" && sev != "" && sevByNode[a.NodeID] != SwarmAlertSeverityError {
			sevByNode[a.NodeID] = sev
		}
	}
	return alerts, sevByNode
}

func projectAgentTreeNodes(raw []coreapi.AgentTreeNode, alertSevByNode map[string]string) ([]AgentTreeBoardNode, map[string]AgentTreeBoardNode) {
	// 过滤掉纯 swarm 成员（不含非 swarm 后代的顶层 swarm worker），使看板聚焦于 /boost 与普通多层子代理树
	nonSwarmNodes := filterBoardNodes(raw)
	nodes := make([]AgentTreeBoardNode, 0, len(nonSwarmNodes))
	nodeMap := make(map[string]AgentTreeBoardNode, len(nonSwarmNodes))
	for i, n := range nonSwarmNodes {
		var dur int64
		if n.StartedAt > 0 && n.UpdatedAt >= n.StartedAt {
			dur = n.UpdatedAt - n.StartedAt
		}
		sev := alertSevByNode[n.ID]
		if sev == "" && n.Failure != nil {
			sev = SwarmAlertSeverity(n.Failure.Kind)
		}
		bn := AgentTreeBoardNode{
			AgentTreeNode: n,
			StageKind:     BoostStageKindOf(n.TypeName),
			Terminated:    isAgentNodeTerminated(n.Status, n.Killed),
			AlertSeverity: sev,
			DurationMs:    dur,
			chronOrder:    i + 1,
		}
		nodes = append(nodes, bn)
		nodeMap[bn.ID] = bn
	}
	return orderAgentTreeNodes(nodes), nodeMap
}

// orderAgentTreeNodes 按先序深度优先重组节点列表，使子节点紧跟所属父节点，
// 同父兄弟节点按从新到旧排序（新子代理在上，旧子代理在下）。
func orderAgentTreeNodes(nodes []AgentTreeBoardNode) []AgentTreeBoardNode {
	if len(nodes) <= 1 {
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
	for _, r := range roots {
		visit(r)
	}
	if len(out) < len(nodes) {
		visitUnvisitedAgentNodes(nodes, visited, visit)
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
	if len(indices) <= 1 {
		return
	}
	useSpawnStep, anyStarted, _ := agentNodeOrderFlags(indices, func(i int) *AgentTreeBoardNode { return &nodes[i] }, false)
	slices.SortFunc(indices, func(aIdx, bIdx int) int {
		if c := compareAgentNodeChronAsc(&nodes[aIdx], &nodes[bIdx], useSpawnStep, anyStarted); c != 0 {
			return -c
		}
		return cmp.Compare(bIdx, aIdx)
	})
}

func agentNodeOrderFlags(indices []int, nodeAt func(int) *AgentTreeBoardNode, checkSameParent bool) (useSpawnStep, anyStarted, allChronOrder bool) {
	firstParent := strings.TrimSpace(nodeAt(indices[0]).ParentID)
	useSpawnStep = true
	allChronOrder = true
	for _, idx := range indices {
		n := nodeAt(idx)
		if n.SpawnStepIndex <= 0 || (checkSameParent && strings.TrimSpace(n.ParentID) != firstParent) {
			useSpawnStep = false
		}
		if n.StartedAt > 0 {
			anyStarted = true
		}
		if n.chronOrder <= 0 {
			allChronOrder = false
		}
	}
	return useSpawnStep, anyStarted, allChronOrder
}

func agentNodeStartKey(n *AgentTreeBoardNode) (tier int, ts int64) {
	if n.StartedAt > 0 {
		return 1, n.StartedAt
	}
	if n.Status == sessionproto.AgentNodeRunning {
		return 2, 0
	}
	return 0, cmp.Or(n.UpdatedAt, n.TranscriptMtime)
}

// compareAgentNodeChronAsc 按产生先后升序比较两个节点（旧在前、新在后）；仅在给定开关为真时启用对应维度。
func compareAgentNodeChronAsc(a, b *AgentTreeBoardNode, useSpawnStep, anyStarted bool) int {
	if useSpawnStep {
		if c := cmp.Compare(a.SpawnStepIndex, b.SpawnStepIndex); c != 0 {
			return c
		}
	}
	if anyStarted {
		aTier, aTs := agentNodeStartKey(a)
		bTier, bTs := agentNodeStartKey(b)
		if c := cmp.Compare(aTier, bTier); c != 0 {
			return c
		}
		if c := cmp.Compare(aTs, bTs); c != 0 {
			return c
		}
	}
	return 0
}

func projectAgentTreeMessages(raw []coreapi.AgentTreeMessage, nodeMap map[string]AgentTreeBoardNode, hadRawNodes bool) []AgentTreeBoardMessage {
	msgs := make([]AgentTreeBoardMessage, 0, len(raw))
	for _, m := range raw {
		if hadRawNodes && m.Kind != "notice" && !messageHitsNodes(m, nodeMap) {
			continue
		}
		msgs = append(msgs, AgentTreeBoardMessage{
			AgentTreeMessage: m,
			ShortTime:        SwarmShortTime(m.Time),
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
		if node.Status == sessionproto.AgentNodeRunning && !node.Killed {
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
		for ri := range rounds {
			rounds[ri].Stages = expandStageDescendants(rounds[ri].Stages, childrenByParent)
		}
		pipelines = append(pipelines, BoostPipeline{
			Kind:        kind,
			Title:       cmp.Or(coord.Role, coord.Label),
			Coordinator: coord,
			Rounds:      rounds,
		})
	}
	return pipelines
}

// expandStageDescendants 把每个阶段节点下派生的深层后代（Depth >= 3）按 DFS 顺序紧跟在其父节点下方展开，避免孙子节点丢失。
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
	useSpawnStep, anyStarted, allChronOrder := agentNodeOrderFlags(indices, func(i int) *AgentTreeBoardNode { return &src[i] }, false)
	slices.SortStableFunc(indices, func(aIdx, bIdx int) int {
		a, b := &src[aIdx], &src[bIdx]
		if c := compareAgentNodeChronAsc(a, b, useSpawnStep, anyStarted); c != 0 {
			return c
		}
		if allChronOrder {
			if c := cmp.Compare(a.chronOrder, b.chronOrder); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.ID, b.ID)
	})
	out := make([]AgentTreeBoardNode, len(src))
	for i, idx := range indices {
		out[i] = src[idx]
	}
	return out
}

// groupBoostRounds 按阶段流转与多轮重入边界把协调者的子 worker 分成多个顺序轮次：
// 同一轮通常包含 L0 -> Improvement；若本轮已出现 Improvement 或上一 L0 已终结且出现新的 L0 重入，则切入下一轮。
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
