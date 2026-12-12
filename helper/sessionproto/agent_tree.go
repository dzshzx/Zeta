package sessionproto

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

var agentQuotaErrRe = regexp.MustCompile(`(?i)quota|rate.?limit|resource_exhausted|exhausted your capacity|\b429\b|overloaded`)

// 执行树节点的一维状态取值（跨引擎通用）。
const (
	AgentNodeRunning   = "running"
	AgentNodeWaiting   = "waiting"
	AgentNodeCompleted = "completed"
	AgentNodeFailed    = "failed"
	AgentNodeStopped   = "stopped"
	AgentNodeKilled    = "killed"
)

// AgentTypeWorkflow 是一次工作流（Claude Code 的 Workflow 工具）运行那个节点的 TypeName：它的子节点是派出的子代理，各带所在阶段 Phase。
const AgentTypeWorkflow = "workflow"

// AgentNodeSummaryMaxRunes 是执行树节点完成摘要的统一最大字符数。
const AgentNodeSummaryMaxRunes = 200

// AgentFailure 是执行树节点失败时的归类详情（与协同工作板一致，仅含 error / quota）。
type AgentFailure struct {
	Kind string `json:"kind"` // "error" | "quota"
	Text string `json:"text"`
}

// AgentTreeAlert 是基于执行树节点状态与记录活跃时间推导的系统告警项。
type AgentTreeAlert struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // "error" | "quota" | "stuck"
	NodeID string `json:"nodeId"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	Since  int64  `json:"since,omitempty"`
}

// AgentTreeNode 是多代理执行树中的单个子代理节点（不含顶层主会话本身）。
type AgentTreeNode struct {
	ID              string        `json:"id"`
	ParentID        string        `json:"parentId,omitempty"`
	Depth           int           `json:"depth"`
	TypeName        string        `json:"typeName,omitempty"`
	Role            string        `json:"role,omitempty"`
	Label           string        `json:"label,omitempty"`
	Phase           string        `json:"phase,omitempty"` // 工作流子代理所在的阶段
	Model           string        `json:"model,omitempty"`
	Status          string        `json:"status"` // running | waiting | completed | failed | stopped | killed
	WaitReason      string        `json:"waitReason,omitempty"`
	Killed          bool          `json:"killed,omitempty"`
	SwarmMember     bool          `json:"swarmMember,omitempty"`
	Steps           int           `json:"steps,omitempty"`
	ToolUses        int           `json:"toolUses,omitempty"`
	Activity        string        `json:"activity,omitempty"`
	ActivityKind    string        `json:"activityKind,omitempty"`
	Summary         string        `json:"summary,omitempty"`
	Failure         *AgentFailure `json:"failure,omitempty"`
	SpawnStepIndex  int           `json:"spawnStepIndex,omitempty"`
	StartedAt       int64         `json:"startedAt,omitempty"`
	UpdatedAt       int64         `json:"updatedAt,omitempty"`
	TranscriptMtime int64         `json:"transcriptMtime,omitempty"`
}

// FailureAlert 是节点失败对应的告警；没失败时 ok 为 false。
func (n AgentTreeNode) FailureAlert() (a AgentTreeAlert, ok bool) {
	if n.Failure == nil {
		return a, false
	}
	return AgentTreeAlert{
		ID:     "sys-" + n.ID + "-" + n.Failure.Kind,
		Kind:   n.Failure.Kind,
		NodeID: n.ID,
		Label:  n.Label,
		Detail: n.Failure.Text,
	}, true
}

// AgentTreeMessage 是执行树内节点间的消息、阶段汇报或系统报错/停止通知（仅带截断预览）。
type AgentTreeMessage struct {
	ID        string `json:"id"`
	NodeID    string `json:"nodeId"` // 落盘消息所在收件节点会话号，用于按需取全文
	FromID    string `json:"fromId,omitempty"`
	FromLabel string `json:"fromLabel,omitempty"`
	ToID      string `json:"toId,omitempty"`
	ToLabel   string `json:"toLabel,omitempty"`
	Kind      string `json:"kind,omitempty"` // "delegate" | "report" | "message" | "error" | "notice"
	Title     string `json:"title,omitempty"`
	Preview   string `json:"preview,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Read      bool   `json:"read,omitempty"`
	Timestamp int64  `json:"timestamp,omitempty"`
	Time      string `json:"time,omitempty"`
}

// AgentTreeRootSummary 是顶层子代理根节点的轻量摘要（随 conv.state.agent_tree 推送）。
type AgentTreeRootSummary struct {
	ID               string `json:"id"`
	TypeName         string `json:"typeName,omitempty"`
	Role             string `json:"role,omitempty"`
	Label            string `json:"label,omitempty"`
	Status           string `json:"status"`
	Killed           bool   `json:"killed,omitempty"`
	Swarm            bool   `json:"swarm,omitempty"`
	HasNonSwarmChild bool   `json:"hasNonSwarmChild,omitempty"`
	// Activity 是该根子树里最深一层运行中节点的当前动作（同 AgentTreeState.ActiveAction 的取法，限本子树），无运行节点时为空。
	Activity string `json:"activity,omitempty"`
	// ActiveCount 是该根子树（含根本身）里运行中且未被结束的节点数。
	ActiveCount int `json:"activeCount,omitempty"`
	// StartedAt 是根节点的开始时刻（主机 Unix 毫秒，取自工具记录），未知时为 0。
	StartedAt int64 `json:"startedAt,omitempty"`
}

// AgentTreeState 是随 conv.state.agent_tree 推送的引擎无关慢变摘要。
type AgentTreeState struct {
	Roots        []AgentTreeRootSummary `json:"roots"`
	TotalNodes   int                    `json:"totalNodes"`
	ActiveCount  int                    `json:"activeCount,omitempty"`
	AlertCount   int                    `json:"alertCount,omitempty"`
	ActiveLabel  string                 `json:"activeLabel,omitempty"`
	ActiveAction string                 `json:"activeAction,omitempty"`
}

// CloneAgentTreeState 深拷贝 AgentTreeState，避免对外发布时发生并发修改。
func CloneAgentTreeState(s *AgentTreeState) *AgentTreeState {
	if s == nil {
		return nil
	}
	return &AgentTreeState{
		Roots:        slices.Clone(s.Roots),
		TotalNodes:   s.TotalNodes,
		ActiveCount:  s.ActiveCount,
		AlertCount:   s.AlertCount,
		ActiveLabel:  s.ActiveLabel,
		ActiveAction: s.ActiveAction,
	}
}

// AgentTreeSnapshot 是单个会话的多代理执行树完整只读快照。
// 快照及其内部切片、指针均为只读不可变数据，调用方不得就地修改。
type AgentTreeSnapshot struct {
	SessionID     string             `json:"sessionId"`
	Nodes         []AgentTreeNode    `json:"nodes"`
	Messages      []AgentTreeMessage `json:"messages,omitempty"`
	Alerts        []AgentTreeAlert   `json:"alerts,omitempty"`
	TotalNodes    int                `json:"totalNodes"`
	ActiveCount   int                `json:"activeCount,omitempty"`
	AlertCount    int                `json:"alertCount,omitempty"`
	TotalMessages int                `json:"totalMessages,omitempty"`
	ActiveLabel   string             `json:"activeLabel,omitempty"`
	ActiveAction  string             `json:"activeAction,omitempty"`
	ReadError     string             `json:"readError,omitempty"`
	Stale         bool               `json:"stale,omitempty"`
}

func summarizeActiveAgentNodes(nodes []AgentTreeNode) (activeCount int, activeLabel, activeAction string) {
	activeDepth := 0
	for _, n := range nodes {
		if n.Status != AgentNodeRunning || n.Killed {
			continue
		}
		activeCount++
		if (activeAction == "" && n.Activity != "") || (n.Depth >= activeDepth && (n.Activity != "" || activeAction == "")) {
			activeLabel = n.Label
			activeAction = n.Activity
			activeDepth = n.Depth
		}
	}
	return activeCount, activeLabel, activeAction
}

// NewAgentTreeSnapshot 汇总节点、消息与告警，构造统一的只读执行树快照。
func NewAgentTreeSnapshot(
	sessionID string,
	nodes []AgentTreeNode,
	msgs []AgentTreeMessage,
	alerts []AgentTreeAlert,
	totalMsgs int,
) *AgentTreeSnapshot {
	activeCount, activeLabel, activeAction := summarizeActiveAgentNodes(nodes)
	if totalMsgs < len(msgs) {
		totalMsgs = len(msgs)
	}
	return &AgentTreeSnapshot{
		SessionID:     sessionID,
		Nodes:         nodes,
		Messages:      msgs,
		Alerts:        alerts,
		TotalNodes:    len(nodes),
		ActiveCount:   activeCount,
		AlertCount:    len(alerts),
		TotalMessages: totalMsgs,
		ActiveLabel:   activeLabel,
		ActiveAction:  activeAction,
	}
}

// Summary 返回去除消息流与总消息数的轻量只读快照；已无消息时直接复用原快照。
func (s *AgentTreeSnapshot) Summary() *AgentTreeSnapshot {
	if s == nil {
		return nil
	}
	if len(s.Messages) == 0 && s.TotalMessages == 0 {
		return s
	}
	cp := *s
	cp.Messages = nil
	cp.TotalMessages = 0
	return &cp
}

// FilterNonSwarmAgentTreeNodes 过滤掉纯 /swarm 成员，保留所有非 swarm 节点及挂有非 swarm 后代的 swarm 祖先链。
func FilterNonSwarmAgentTreeNodes(src []AgentTreeNode) (filtered []AgentTreeNode, hasNonSwarmChild map[string]bool) {
	if len(src) == 0 {
		return nil, nil
	}
	parentByID := make(map[string]string, len(src))
	for _, n := range src {
		if id := strings.TrimSpace(n.ID); id != "" {
			parentByID[id] = strings.TrimSpace(n.ParentID)
		}
	}
	hasNonSwarmChild = map[string]bool{}
	for _, n := range src {
		if n.SwarmMember {
			continue
		}
		pid := strings.TrimSpace(n.ParentID)
		for pid != "" && !hasNonSwarmChild[pid] {
			hasNonSwarmChild[pid] = true
			pid = parentByID[pid]
		}
	}
	filtered = make([]AgentTreeNode, 0, len(src))
	for _, n := range src {
		if n.SwarmMember && !hasNonSwarmChild[strings.TrimSpace(n.ID)] {
			continue
		}
		filtered = append(filtered, n)
	}
	return filtered, hasNonSwarmChild
}

// State 投影出适合随 conv.state.agent_tree 推送的慢变摘要；无节点时返回 nil。
// 汇总计数、告警与活跃动作仅统计非 swarm 子树（与看板 FilterNonSwarmAgentTreeNodes 同口径），
// 同时在 Roots 中标记拥有非 swarm 后代的 swarm 根节点。
func (s *AgentTreeSnapshot) State() *AgentTreeState {
	if s == nil || len(s.Nodes) == 0 {
		return nil
	}
	nonSwarmNodes, hasNonSwarmChild := FilterNonSwarmAgentTreeNodes(s.Nodes)
	activeCount, activeLabel, activeAction := summarizeActiveAgentNodes(nonSwarmNodes)
	alertCount := 0
	if len(s.Alerts) > 0 {
		nonSwarmIDs := make(map[string]bool, len(nonSwarmNodes))
		for _, n := range nonSwarmNodes {
			nonSwarmIDs[n.ID] = true
		}
		for _, a := range s.Alerts {
			if nonSwarmIDs[a.NodeID] {
				alertCount++
			}
		}
	}
	roots := []AgentTreeRootSummary{}
	rootIDs := map[string]bool{}
	for _, n := range s.Nodes {
		if s.isRootNode(n) {
			rootIDs[strings.TrimSpace(n.ID)] = true
		}
	}
	subtrees := groupNodesByRoot(s.Nodes, rootIDs)
	for _, n := range s.Nodes {
		if s.isRootNode(n) {
			id := strings.TrimSpace(n.ID)
			count, _, action := summarizeActiveAgentNodes(subtrees[id])
			roots = append(roots, AgentTreeRootSummary{
				ID:               n.ID,
				TypeName:         n.TypeName,
				Role:             n.Role,
				Label:            n.Label,
				Status:           n.Status,
				Killed:           n.Killed,
				Swarm:            n.SwarmMember,
				HasNonSwarmChild: hasNonSwarmChild[id],
				Activity:         action,
				ActiveCount:      count,
				StartedAt:        n.StartedAt,
			})
		}
	}
	return &AgentTreeState{
		Roots:        roots,
		TotalNodes:   len(nonSwarmNodes),
		ActiveCount:  activeCount,
		AlertCount:   alertCount,
		ActiveLabel:  activeLabel,
		ActiveAction: activeAction,
	}
}

func (s *AgentTreeSnapshot) isRootNode(n AgentTreeNode) bool {
	return n.Depth == 1 || n.ParentID == s.SessionID
}

// groupNodesByRoot 沿 ParentID 把每个节点归到它所在的顶层根节点下（含根本身，保持原顺序）；找不到根的节点不归入任何组。
func groupNodesByRoot(nodes []AgentTreeNode, rootIDs map[string]bool) map[string][]AgentTreeNode {
	parentByID := make(map[string]string, len(nodes))
	for _, n := range nodes {
		if id := strings.TrimSpace(n.ID); id != "" {
			parentByID[id] = strings.TrimSpace(n.ParentID)
		}
	}
	out := make(map[string][]AgentTreeNode, len(rootIDs))
	for _, n := range nodes {
		id := strings.TrimSpace(n.ID)
		for hops := 0; id != "" && hops <= len(nodes); hops++ {
			if rootIDs[id] {
				out[id] = append(out[id], n)
				break
			}
			id = parentByID[id]
		}
	}
	return out
}

// NodeByID 按节点 ID 查找执行树中的节点。
func (s *AgentTreeSnapshot) NodeByID(id string) (AgentTreeNode, bool) {
	if s == nil || id == "" {
		return AgentTreeNode{}, false
	}
	for _, n := range s.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return AgentTreeNode{}, false
}

// ActiveNodeIDs 返回执行树中正在运行（Status == "running"）的节点 ID 列表。
func (s *AgentTreeSnapshot) ActiveNodeIDs() []string {
	if s == nil || len(s.Nodes) == 0 {
		return nil
	}
	var ids []string
	for _, n := range s.Nodes {
		if n.Status == AgentNodeRunning && !n.Killed {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// AgentTreePush 是 conv.agent_tree 推送负载。
type AgentTreePush struct {
	Type          string             `json:"type,omitempty"`
	Conv          string             `json:"conv,omitempty"`
	SessionID     string             `json:"sessionId,omitempty"`
	Nodes         []AgentTreeNode    `json:"nodes"`
	Messages      []AgentTreeMessage `json:"messages,omitempty"`
	Alerts        []AgentTreeAlert   `json:"alerts,omitempty"`
	TotalNodes    int                `json:"totalNodes"`
	ActiveCount   int                `json:"activeCount,omitempty"`
	AlertCount    int                `json:"alertCount,omitempty"`
	TotalMessages int                `json:"totalMessages,omitempty"`
	ReadError     string             `json:"readError,omitempty"`
	Stale         bool               `json:"stale,omitempty"`
}

// AgentTreeMessageContent 是 conv.agent_tree_message 按需取单条消息全文的应答结果。
type AgentTreeMessageContent struct {
	ID        string `json:"id"`
	NodeID    string `json:"nodeId"`
	FromID    string `json:"fromId,omitempty"`
	FromLabel string `json:"fromLabel,omitempty"`
	ToID      string `json:"toId,omitempty"`
	ToLabel   string `json:"toLabel,omitempty"`
	Title     string `json:"title,omitempty"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
	Timestamp int64  `json:"timestamp,omitempty"`
	Time      string `json:"time,omitempty"`
}

// IsAgentNodeTerminal 判断节点状态是否已终结（completed / failed / stopped / killed）。
func IsAgentNodeTerminal(status string) bool {
	switch strings.TrimSpace(status) {
	case AgentNodeCompleted, AgentNodeFailed, AgentNodeStopped, AgentNodeKilled:
		return true
	default:
		return false
	}
}

// SortAgentTreeMessages 按时间戳升序、同时间戳按消息 ID 升序排序执行树消息。
func SortAgentTreeMessages(msgs []AgentTreeMessage) {
	slices.SortFunc(msgs, func(a, b AgentTreeMessage) int {
		if c := cmp.Compare(a.Timestamp, b.Timestamp); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
}

// AgentMessageKindByDepth 按发送方与接收方在执行树中的深度归类消息类型。
func AgentMessageKindByDepth(fromDepth, toDepth int) string {
	if fromDepth < 0 || toDepth < 0 || fromDepth == toDepth {
		return "message"
	}
	if fromDepth < toDepth {
		return "delegate"
	}
	return "report"
}

// ClassifyAgentFailure 将失败文本归类为 quota 或 error；去除前后空白后为空时返回 nil。
func ClassifyAgentFailure(text string) *AgentFailure {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	kind := "error"
	if agentQuotaErrRe.MatchString(text) {
		kind = "quota"
	}
	return &AgentFailure{Kind: kind, Text: text}
}
