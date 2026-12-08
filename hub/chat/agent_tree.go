package chat

import (
	"cmp"
	"encoding/json"
	"log"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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
	swarmIDs := swarmConversationIDs(swarm)
	var out []coreapi.AgentTreeRootSummary
	for _, r := range s.Roots {
		if !r.Swarm && !swarmIDs[r.ID] {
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
	swarmIDs := swarmConversationIDs(swarm)
	for _, r := range s.Roots {
		if !r.Swarm && !swarmIDs[r.ID] {
			return true
		}
	}
	return false
}

// AgentTreeModeFromState 从慢变摘要无状态投影出执行树展示模式、/boost 类型与非 swarm 根节点数。
func AgentTreeModeFromState(s *coreapi.AgentTreeState) (mode, boostKind string) {
	if s == nil || len(s.Roots) == 0 {
		return AgentTreeModeTree, ""
	}
	for _, r := range s.Roots {
		if k := BoostKindOf(r.TypeName); k != "" {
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
	if !b.Loaded && len(b.Nodes) == 0 {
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
func AgentTreeBoardFromState(s *coreapi.AgentTreeState) AgentTreeBoard {
	if s == nil {
		return AgentTreeBoard{Mode: AgentTreeModeTree, Nodes: []AgentTreeBoardNode{}, Messages: []AgentTreeBoardMessage{}}
	}
	mode, boostKind := AgentTreeModeFromState(s)
	nodes := make([]AgentTreeBoardNode, 0, len(s.Roots))
	for _, r := range s.Roots {
		if r.Swarm {
			continue
		}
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
		})
	}
	return AgentTreeBoard{
		Mode:        mode,
		BoostKind:   boostKind,
		Nodes:       nodes,
		Messages:    []AgentTreeBoardMessage{},
		TotalNodes:  s.TotalNodes,
		ActiveCount: s.ActiveCount,
		AlertCount:  s.AlertCount,
	}
}

// AgentTreeBoard 返回当前对话合并并投影好的多代理执行树看板快照；未订阅或尚未收到推送时用 conv.state.agent_tree 兜底。
func (c *Conversation) AgentTreeBoard() AgentTreeBoard {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := watchedAs[AgentTreeBoard](c, AgentTreeTarget())
	if !ok {
		return AgentTreeBoardFromState(c.state.AgentTree)
	}
	if p == nil {
		b := AgentTreeBoardFromState(c.state.AgentTree)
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
	for _, n := range nonSwarmNodes {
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
		}
		nodes = append(nodes, bn)
		nodeMap[bn.ID] = bn
	}
	return nodes, nodeMap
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
