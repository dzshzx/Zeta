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
	StripHeadline    string `json:"stripHeadline"`
	StripDetail      string `json:"stripDetail"`
	StripTone        string `json:"stripTone"`
	EntrySummary     string `json:"entrySummary"`
	EntryEndText     string `json:"entryEndText,omitempty"`
	EntryEndTone     string `json:"entryEndTone,omitempty"`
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

// NonSwarmAgentTreeRoots 返回 conv.state.agent_tree 中除纯 /swarm 成员外的顶层根节点（/boost 或普通多层子代理）。
func NonSwarmAgentTreeRoots(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) []coreapi.AgentTreeRootSummary {
	if s == nil || len(s.Roots) == 0 {
		return nil
	}
	var out []coreapi.AgentTreeRootSummary
	for _, r := range s.Roots {
		if !r.Swarm && !swarmHasConversationID(swarm, r.ID) {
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
		if !r.Swarm && !swarmHasConversationID(swarm, r.ID) {
			return true
		}
	}
	return false
}

// AgentTreeModeFromState 从慢变摘要无状态投影出执行树展示模式与最新的 /boost 类型。
func AgentTreeModeFromState(s *coreapi.AgentTreeState) (mode, boostKind string) {
	if s == nil || len(s.Roots) == 0 {
		return AgentTreeModeTree, ""
	}
	for i := len(s.Roots) - 1; i >= 0; i-- {
		if k := BoostKindOf(s.Roots[i].TypeName); k != "" {
			return AgentTreeModeBoost, k
		}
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
	type entry struct {
		id   string
		base string
		node AgentTreeBoardNode
		pos  int
	}
	entries := make([]entry, 0, len(ordered))
	byBase := make(map[string][]int, len(ordered))
	for _, n := range ordered {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			continue
		}
		stage := AgentTreeStageLabel(n.StageKind, b.BoostKind, lang)
		base := tasks.SingleLine(cmp.Or(stage, n.DisplayTitle()))
		idx := len(entries)
		entries = append(entries, entry{id: id, base: base, node: n, pos: idx})
		byBase[base] = append(byBase[base], idx)
	}
	suffix := make([]int, len(entries))
	for _, group := range byBase {
		if len(group) <= 1 {
			continue
		}
		ranked := slices.Clone(group)
		sortFilterChoiceChronAsc(ranked, func(i int) (AgentTreeBoardNode, int) {
			return entries[i].node, entries[i].pos
		})
		for rank, entryIdx := range ranked {
			suffix[entryIdx] = rank + 1
		}
	}
	out := make([]AgentTreeFilterChoice, len(entries))
	for i, e := range entries {
		label := e.base
		if suffix[i] > 0 {
			label = e.base + " #" + strconv.Itoa(suffix[i])
		}
		out[i] = AgentTreeFilterChoice{ID: e.id, Label: label}
	}
	return out
}

func (b AgentTreeBoard) filterChoiceNodes() []AgentTreeBoardNode {
	if b.Mode != AgentTreeModeBoost || len(b.Pipelines) == 0 {
		return b.Nodes
	}
	out := make([]AgentTreeBoardNode, 0, len(b.Nodes))
	seen := make(map[string]bool, len(b.Nodes))
	appendNode := func(n AgentTreeBoardNode) {
		id := strings.TrimSpace(n.ID)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, n)
	}
	for _, pl := range b.Pipelines {
		appendNode(pl.Coordinator)
		for _, r := range pl.Rounds {
			for _, st := range r.Stages {
				appendNode(st)
			}
		}
	}
	for _, n := range b.Nodes {
		appendNode(n)
	}
	return out
}

func sortFilterChoiceChronAsc(group []int, lookup func(int) (AgentTreeBoardNode, int)) {
	useSpawnStep, anyStarted, allChronOrder := filterChoiceOrderFlags(group, lookup)
	slices.SortFunc(group, func(aIdx, bIdx int) int {
		a, aPos := lookup(aIdx)
		b, bPos := lookup(bIdx)
		if useSpawnStep {
			if c := cmp.Compare(a.SpawnStepIndex, b.SpawnStepIndex); c != 0 {
				return c
			}
		}
		if anyStarted {
			if c := compareAgentNodeStartDesc(b, a); c != 0 {
				return c
			}
		}
		if allChronOrder {
			if c := cmp.Compare(a.chronOrder, b.chronOrder); c != 0 {
				return c
			}
		}
		return cmp.Compare(aPos, bPos)
	})
}

func filterChoiceOrderFlags(group []int, lookup func(int) (AgentTreeBoardNode, int)) (useSpawnStep, anyStarted, allChronOrder bool) {
	firstNode, _ := lookup(group[0])
	firstParent := strings.TrimSpace(firstNode.ParentID)
	useSpawnStep = true
	allChronOrder = true
	for _, idx := range group {
		n, _ := lookup(idx)
		if strings.TrimSpace(n.ParentID) != firstParent || n.SpawnStepIndex <= 0 {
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
	mode, boostKind := AgentTreeModeFromState(s)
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
	stripHeadline, stripDetail, stripTone := agentTreeStripProjection(msgs, title, nodeCount, activeCount, s.AlertCount, running, activeDetail, idleDetail)
	entrySummary := agentTreeEntryCardSummary(msgs, nodeCount, running, activeDetail, rootNames)
	endText, endTone := agentTreeEntryEndStatus(msgs, activeCount, s.AlertCount, running)
	return &AgentTreeEntrySummary{
		Title:            title,
		PrimaryRootTitle: primaryRoot,
		Running:          running,
		ActiveDetail:     activeDetail,
		IdleDetail:       idleDetail,
		StripHeadline:    stripHeadline,
		StripDetail:      stripDetail,
		StripTone:        stripTone,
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
	for i := len(roots) - 1; i >= 0; i-- {
		r := roots[i]
		name := tasks.SingleLine(cmp.Or(r.Role, r.Label))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func agentTreeStripProjection(msgs locales.Messages, title string, nodeCount, activeCount, alertCount int, running bool, activeDetail, idleDetail string) (headline, detail, tone string) {
	if running {
		headline = msgs.AgentTreeStripRunning(title, activeCount)
		detail = cmp.Or(activeDetail, idleDetail)
		tone = "running"
		if alertCount > 0 {
			detail += " · " + msgs.AgentTreeEntryAlerts(alertCount)
			tone = "warning"
		}
		return headline, detail, tone
	}
	headline = msgs.AgentTreeStripNodes(title, nodeCount)
	detail = idleDetail
	if alertCount > 0 {
		detail = msgs.AgentTreeEntryAlerts(alertCount) + " · " + detail
	}
	return headline, detail, "neutral"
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
	mode, boostKind := AgentTreeModeFromState(s)
	return AgentTreeBoardFromRoots(s, NonSwarmAgentTreeRoots(s, swarm), mode, boostKind, processAlive)
}

// AgentTreeBoardFromRoots 基于已过滤的非 swarm 根节点与模式构造初始占位看板快照（新根节点在前）。
func AgentTreeBoardFromRoots(s *coreapi.AgentTreeState, roots []coreapi.AgentTreeRootSummary, mode, boostKind string, processAlive bool) AgentTreeBoard {
	if s == nil {
		return AgentTreeBoard{Mode: AgentTreeModeTree, Nodes: []AgentTreeBoardNode{}, Messages: []AgentTreeBoardMessage{}}
	}
	nodes := make([]AgentTreeBoardNode, 0, len(roots))
	for i := len(roots) - 1; i >= 0; i-- {
		r := roots[i]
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
			Terminated: r.Killed || r.Status == sessionproto.AgentNodeKilled || r.Status == sessionproto.AgentNodeStopped,
			chronOrder: i + 1,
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
// 自动识别 DeepCoder / DeepInvestigator 节点并按协调者与重入轮次分组产出流水线视图；非 /boost 树输出默认树视图。
func ProjectAgentTree(push coreapi.AgentTreePush, rev int) AgentTreeBoard {
	alerts, alertSevByNode := projectAgentTreeAlerts(push.Alerts)
	nodes, nodeMap := projectAgentTreeNodes(push.Nodes, alertSevByNode)
	msgs := projectAgentTreeMessages(push.Messages, nodeMap)
	pipelines := buildBoostPipelines(nodes)
	mode, boostKind, title := AgentTreeModeTree, "", ""
	if len(pipelines) > 0 {
		mode = AgentTreeModeBoost
		boostKind = pipelines[0].Kind
		title = pipelines[0].Title
	}
	activeCount := countActiveBoardNodes(nodes)
	filteredAlerts := filterBoardAlerts(alerts, nodeMap)

	return AgentTreeBoard{
		Watched:       true,
		Loaded:        true,
		Rev:           rev,
		SessionID:     push.SessionID,
		Mode:          mode,
		BoostKind:     boostKind,
		Title:         title,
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
			Terminated:    n.Killed || n.Status == sessionproto.AgentNodeKilled || n.Status == sessionproto.AgentNodeStopped,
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
	for i, n := range nodes {
		if id := strings.TrimSpace(n.ID); id != "" {
			if _, exists := idToIdx[id]; !exists {
				idToIdx[id] = i
			}
		}
	}
	children = make([][]int, len(nodes))
	for i, n := range nodes {
		pid := strings.TrimSpace(n.ParentID)
		if pIdx, ok := idToIdx[pid]; ok && pid != "" && pid != strings.TrimSpace(n.ID) && pIdx != i {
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
	allSpawnStep := true
	anyStarted := false
	for _, idx := range indices {
		n := nodes[idx]
		if n.SpawnStepIndex <= 0 {
			allSpawnStep = false
		}
		if n.StartedAt > 0 {
			anyStarted = true
		}
	}
	slices.SortFunc(indices, func(aIdx, bIdx int) int {
		a, b := nodes[aIdx], nodes[bIdx]
		if allSpawnStep {
			if c := cmp.Compare(b.SpawnStepIndex, a.SpawnStepIndex); c != 0 {
				return c
			}
		}
		if anyStarted {
			if c := compareAgentNodeStartDesc(a, b); c != 0 {
				return c
			}
		}
		return cmp.Compare(bIdx, aIdx)
	})
}

func agentNodeStartKey(n AgentTreeBoardNode) (tier int, ts int64) {
	if n.StartedAt > 0 {
		return 1, n.StartedAt
	}
	if n.Status == sessionproto.AgentNodeRunning {
		return 2, 0
	}
	return 0, cmp.Or(n.UpdatedAt, n.TranscriptMtime)
}

func compareAgentNodeStartDesc(a, b AgentTreeBoardNode) int {
	aTier, aTs := agentNodeStartKey(a)
	bTier, bTs := agentNodeStartKey(b)
	if c := cmp.Compare(bTier, aTier); c != 0 {
		return c
	}
	return cmp.Compare(bTs, aTs)
}

func projectAgentTreeMessages(raw []coreapi.AgentTreeMessage, nodeMap map[string]AgentTreeBoardNode) []AgentTreeBoardMessage {
	msgs := make([]AgentTreeBoardMessage, 0, len(raw))
	for _, m := range raw {
		if len(nodeMap) > 0 && m.Kind != "notice" && !messageHitsNodes(m, nodeMap) {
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
	if len(src) == 0 {
		return nil
	}
	hasNonSwarmChild := map[string]bool{}
	for i := len(src) - 1; i >= 0; i-- {
		n := src[i]
		if !n.SwarmMember || hasNonSwarmChild[n.ID] {
			hasNonSwarmChild[n.ParentID] = true
		}
	}
	out := make([]coreapi.AgentTreeNode, 0, len(src))
	for _, n := range src {
		if n.SwarmMember && !hasNonSwarmChild[n.ID] {
			continue
		}
		out = append(out, n)
	}
	return out
}

func buildBoostPipelines(nodes []AgentTreeBoardNode) []BoostPipeline {
	childrenByParent := map[string][]AgentTreeBoardNode{}
	var coords []AgentTreeBoardNode
	for _, n := range nodes {
		if IsBoostCoordinator(n.TypeName) {
			coords = append(coords, n)
		}
		if n.ParentID != "" {
			childrenByParent[n.ParentID] = append(childrenByParent[n.ParentID], n)
		}
	}
	if len(coords) == 0 {
		return nil
	}

	pipelines := make([]BoostPipeline, 0, len(coords))
	for _, coord := range coords {
		kind := BoostKindOf(coord.TypeName)
		children := slices.Clone(childrenByParent[coord.ID])
		slices.SortStableFunc(children, func(a, b AgentTreeBoardNode) int {
			if c := cmp.Compare(a.SpawnStepIndex, b.SpawnStepIndex); c != 0 {
				return c
			}
			if c := cmp.Compare(a.StartedAt, b.StartedAt); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})
		rounds := groupBoostRounds(children)
		pipelines = append(pipelines, BoostPipeline{
			Kind:        kind,
			Title:       cmp.Or(coord.Role, coord.Label),
			Coordinator: coord,
			Rounds:      rounds,
		})
	}
	return pipelines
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
