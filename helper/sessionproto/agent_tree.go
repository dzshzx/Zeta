package sessionproto

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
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

// 跨工具委派节点的访问模式与 worktree 生命周期状态取值。
const (
	DelegatedAccessReadOnly = "read-only"
	DelegatedAccessWrite    = "write"

	WorktreeStatusActive    = "active"
	WorktreeStatusPreserved = "preserved"
	WorktreeStatusCleaned   = "cleaned"
)

// AgentTreeWorktree 描述跨工具可写委派节点关联的 Git worktree 状态。
type AgentTreeWorktree struct {
	Path         string `json:"path,omitempty"`
	Branch       string `json:"branch,omitempty"`
	BaseCommit   string `json:"base_commit,omitempty"`
	Dirty        bool   `json:"dirty,omitempty"`
	ChangedFiles int    `json:"changed_files,omitempty"`
	AheadCommits int    `json:"ahead_commits,omitempty"`
	Status       string `json:"status,omitempty"` // "active" | "preserved" | "cleaned"
}

// Clone 返回 AgentTreeWorktree 的副本；接收者为 nil 时返回 nil。
func (w *AgentTreeWorktree) Clone() *AgentTreeWorktree {
	if w == nil {
		return nil
	}
	cp := *w
	return &cp
}

func (w *AgentTreeWorktree) present() bool {
	if w == nil {
		return false
	}
	return w.Path != "" || w.Branch != "" || w.BaseCommit != "" || w.Status != "" || w.Dirty || w.ChangedFiles > 0 || w.AheadCommits > 0
}

func (w *AgentTreeWorktree) isDirtyPreserved() bool {
	return w != nil && w.Status != WorktreeStatusCleaned && (w.Dirty || w.ChangedFiles > 0)
}

// AgentTypeWorkflow 是一次工作流（Workflow 工具）运行那个节点的 TypeName：它的子节点是派出的子代理，各带所在阶段 Phase。
const AgentTypeWorkflow = "workflow"

// AgentNodeSummaryMaxRunes 是执行树节点完成摘要的统一最大字符数。
const AgentNodeSummaryMaxRunes = 200

// AgentFailure 是执行树节点失败时的归类详情（与协同工作板一致，仅含 error / quota）。
// Msg 非空时带面向界面的本地化种类码与参数（Text 保留源语言兜底原文）。
type AgentFailure struct {
	Kind string       `json:"kind"` // "error" | "quota"
	Text string       `json:"text"`
	Msg  *locales.Msg `json:"msg,omitempty"`
}

// TextIn 返回失败原因在界面语言 lang 下的展示文案；无种类码时原样返回 Text。
func (f *AgentFailure) TextIn(lang string) string {
	if f == nil {
		return ""
	}
	if f.Msg == nil {
		return f.Text
	}
	return f.Msg.InOr(lang, f.Text)
}

// Equal 报告两份失败归类在类型、原文与本地化种类码上是否等价（无反射快路径）。
func (f *AgentFailure) Equal(other *AgentFailure) bool {
	if f == other {
		return true
	}
	if f == nil || other == nil {
		return false
	}
	return f.Kind == other.Kind && f.Text == other.Text && f.Msg.Equal(other.Msg)
}

// In 返回按界面语言 lang 渲染好并剥离内部 Msg 的副本；未带种类码时直接复用原指针，零额外分配。
func (f *AgentFailure) In(lang string) *AgentFailure {
	if f == nil || f.Msg == nil {
		return f
	}
	return &AgentFailure{Kind: f.Kind, Text: f.TextIn(lang)}
}

// AgentTreeAlert 是基于执行树节点状态与记录活跃时间推导的系统告警项。
type AgentTreeAlert struct {
	ID        string       `json:"id"`
	Kind      string       `json:"kind"` // "error" | "quota" | "stuck"
	NodeID    string       `json:"nodeId"`
	Label     string       `json:"label,omitempty"`
	Detail    string       `json:"detail,omitempty"`
	DetailMsg *locales.Msg `json:"detailMsg,omitempty"`
	Since     int64        `json:"since,omitempty"`
}

// DetailIn 返回告警详情在界面语言 lang 下的展示文案；无种类码时原样返回 Detail。
func (a AgentTreeAlert) DetailIn(lang string) string {
	if a.DetailMsg == nil {
		return a.Detail
	}
	return a.DetailMsg.InOr(lang, a.Detail)
}

// In 返回告警详情按语言 lang 说好并剥离内部 DetailMsg 的一份（不改 a）。
func (a AgentTreeAlert) In(lang string) AgentTreeAlert {
	if a.DetailMsg != nil {
		a.Detail = a.DetailIn(lang)
		a.DetailMsg = nil
	}
	return a
}

// AgentTreeNode 是多代理执行树中的单个子代理节点（不含顶层主会话本身）。
type AgentTreeNode struct {
	ID         string             `json:"id"`
	ParentID   string             `json:"parentId,omitempty"`
	Depth      int                `json:"depth"`
	TypeName   string             `json:"typeName,omitempty"`
	Role       string             `json:"role,omitempty"`
	Label      string             `json:"label,omitempty"`
	Harness    string             `json:"harness,omitempty"`
	SessionID  string             `json:"sessionId,omitempty"`
	Delegated  bool               `json:"delegated,omitempty"`
	Round      int                `json:"round,omitempty"`
	AccessMode string             `json:"access_mode,omitempty"`
	Worktree   *AgentTreeWorktree `json:"worktree,omitempty"`
	Phase      string             `json:"phase,omitempty"` // 工作流子代理所在的阶段
	// ToolUseID 是发起这次工作流的工具调用，Workflow 是它各阶段的进度；只有工作流节点有。
	ToolUseID    string    `json:"toolUseId,omitempty"`
	Workflow     *Workflow `json:"workflow,omitempty"`
	Tokens       int64     `json:"tokens,omitempty"` // 工作流子代理的用量（口径见 Workflow.Tokens）
	Model        string    `json:"model,omitempty"`
	Effort       string    `json:"effort,omitempty"`
	Status       string    `json:"status"` // running | waiting | completed | failed | stopped | killed
	WaitReason   string    `json:"waitReason,omitempty"`
	Killed       bool      `json:"killed,omitempty"`
	SwarmMember  bool      `json:"swarmMember,omitempty"`
	Steps        int       `json:"steps,omitempty"`
	ToolUses     int       `json:"toolUses,omitempty"`
	Activity     string    `json:"activity,omitempty"`
	ActivityKind string    `json:"activityKind,omitempty"`
	// ActivityMsg 是 Activity 那次工具调用的标题（「读取 main.go」），界面按自己的语言出字；只有工作流的子代理带，标题是原文时为空。
	ActivityMsg     *locales.Msg  `json:"activityMsg,omitempty"`
	Summary         string        `json:"summary,omitempty"`
	Failure         *AgentFailure `json:"failure,omitempty"`
	SpawnStepIndex  int           `json:"spawnStepIndex,omitempty"`
	StartedAt       int64         `json:"startedAt,omitempty"`
	UpdatedAt       int64         `json:"updatedAt,omitempty"`
	TranscriptMtime int64         `json:"transcriptMtime,omitempty"`
}

// ActivityIn 是此刻在做的事按语言 lang 出的字。
func (n AgentTreeNode) ActivityIn(lang string) string {
	if n.ActivityMsg == nil {
		return n.Activity
	}
	return n.ActivityMsg.InOr(lang, n.Activity)
}

// In 返回节点中携带种类码的文本（Activity、Failure）都按语言 lang 说好并剥离内部 Msg 的一份（不改 n）。
func (n AgentTreeNode) In(lang string) AgentTreeNode {
	if n.ActivityMsg != nil {
		n.Activity = n.ActivityIn(lang)
		n.ActivityMsg = nil
	}
	n.Failure = n.Failure.In(lang)
	return n
}

// FailureAlert 是节点失败对应的告警；没失败时 ok 为 false。
func (n AgentTreeNode) FailureAlert() (a AgentTreeAlert, ok bool) {
	if n.Failure == nil {
		return a, false
	}
	return AgentTreeAlert{
		ID:        "sys-" + n.ID + "-" + n.Failure.Kind,
		Kind:      n.Failure.Kind,
		NodeID:    n.ID,
		Label:     n.Label,
		Detail:    n.Failure.Text,
		DetailMsg: n.Failure.Msg,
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
	ID                  string `json:"id"`
	TypeName            string `json:"typeName,omitempty"`
	Role                string `json:"role,omitempty"`
	Label               string `json:"label,omitempty"`
	Harness             string `json:"harness,omitempty"`
	Delegated           bool   `json:"delegated,omitempty"`
	Model               string `json:"model,omitempty"`
	Effort              string `json:"effort,omitempty"`
	Status              string `json:"status"`
	Killed              bool   `json:"killed,omitempty"`
	Swarm               bool   `json:"swarm,omitempty"`
	HasNonSwarmChild    bool   `json:"hasNonSwarmChild,omitempty"`
	HasWritableWorktree bool   `json:"hasWritableWorktree,omitempty"`
	DirtyWorktrees      int    `json:"dirtyWorktrees,omitempty"`
	// Activity 是该根子树里最深一层运行中节点的当前动作（同 AgentTreeState.ActiveAction 的取法，限本子树），无运行节点时为空。
	Activity    string       `json:"activity,omitempty"`
	ActivityMsg *locales.Msg `json:"activityMsg,omitempty"`
	// ActiveCount 是该根子树（含根本身）里运行中且未被结束的节点数。
	ActiveCount int `json:"activeCount,omitempty"`
	// StartedAt 是根节点的开始时刻（主机 Unix 毫秒，取自工具记录），未知时为 0。
	StartedAt int64 `json:"startedAt,omitempty"`
	// 仅在终态下报告最后活动时刻，避免运行中每一步都更新摘要。
	EndedAt int64 `json:"endedAt,omitempty"`
}

// ActivityIn 返回根子树当前动作在界面语言 lang 下的展示文案；无种类码时原样返回 Activity。
func (r AgentTreeRootSummary) ActivityIn(lang string) string {
	if r.ActivityMsg == nil {
		return r.Activity
	}
	return r.ActivityMsg.InOr(lang, r.Activity)
}

// Same 报告两份根节点摘要在全部字段（含 ActivityMsg 内容）上是否一致。
func (r AgentTreeRootSummary) Same(o AgentTreeRootSummary) bool {
	if !r.ActivityMsg.Equal(o.ActivityMsg) {
		return false
	}
	r.ActivityMsg, o.ActivityMsg = nil, nil
	return r == o
}

// WorkflowRunSummary 是执行树里一次工作流的摘要：它单列，不算在 AgentTreeState 的根节点和计数里。
type WorkflowRunSummary struct {
	ID string `json:"id"` // 和后台任务同一个 id
	// ToolUseID 是发起它的那次工具调用。
	ToolUseID string    `json:"toolUseId,omitempty"`
	Title     string    `json:"title,omitempty"` // 发起时写的说明
	Status    string    `json:"status"`
	StartedAt int64     `json:"startedAt,omitempty"`
	EndedAt   int64     `json:"endedAt,omitempty"` // 还没结束时为 0
	Workflow  *Workflow `json:"workflow,omitempty"`
}

// Same：两份摘要一样（Workflow 比内容）。
func (r WorkflowRunSummary) Same(o WorkflowRunSummary) bool {
	if !SameWorkflow(r.Workflow, o.Workflow) {
		return false
	}
	r.Workflow, o.Workflow = nil, nil
	return r == o
}

// AgentTreeState 是随 conv.state.agent_tree 推送的引擎无关慢变摘要。
type AgentTreeState struct {
	Roots           []AgentTreeRootSummary `json:"roots"` // 按产生先后，旧的在前（见 AgentSpawnOrder）
	TotalNodes      int                    `json:"totalNodes"`
	ActiveCount     int                    `json:"activeCount,omitempty"`
	AlertCount      int                    `json:"alertCount,omitempty"`
	ActiveLabel     string                 `json:"activeLabel,omitempty"`
	ActiveAction    string                 `json:"activeAction,omitempty"`
	ActiveActionMsg *locales.Msg           `json:"activeActionMsg,omitempty"`
	Workflows       []WorkflowRunSummary   `json:"workflows,omitempty"`
}

// ActiveActionIn 返回活跃动作在界面语言 lang 下的展示文案；无种类码时原样返回 ActiveAction。
func (s *AgentTreeState) ActiveActionIn(lang string) string {
	if s == nil {
		return ""
	}
	if s.ActiveActionMsg == nil {
		return s.ActiveAction
	}
	return s.ActiveActionMsg.InOr(lang, s.ActiveAction)
}

// CloneAgentTreeState 深拷贝 AgentTreeState，避免对外发布时发生并发修改。
func CloneAgentTreeState(s *AgentTreeState) *AgentTreeState {
	if s == nil {
		return nil
	}
	roots := slices.Clone(s.Roots)
	for i := range roots {
		roots[i].ActivityMsg = roots[i].ActivityMsg.Clone()
	}
	return &AgentTreeState{
		Roots:           roots,
		TotalNodes:      s.TotalNodes,
		ActiveCount:     s.ActiveCount,
		AlertCount:      s.AlertCount,
		ActiveLabel:     s.ActiveLabel,
		ActiveAction:    s.ActiveAction,
		ActiveActionMsg: s.ActiveActionMsg.Clone(),
		Workflows:       slices.Clone(s.Workflows),
	}
}

// AgentTreeSnapshot 是单个会话的多代理执行树完整只读快照。
// 快照及其内部切片、指针均为只读不可变数据，调用方不得就地修改。
type AgentTreeSnapshot struct {
	SessionID       string             `json:"sessionId"`
	Nodes           []AgentTreeNode    `json:"nodes"`
	Messages        []AgentTreeMessage `json:"messages,omitempty"`
	Alerts          []AgentTreeAlert   `json:"alerts,omitempty"`
	TotalNodes      int                `json:"totalNodes"`
	ActiveCount     int                `json:"activeCount,omitempty"`
	AlertCount      int                `json:"alertCount,omitempty"`
	TotalMessages   int                `json:"totalMessages,omitempty"`
	ActiveLabel     string             `json:"activeLabel,omitempty"`
	ActiveAction    string             `json:"activeAction,omitempty"`
	ActiveActionMsg *locales.Msg       `json:"activeActionMsg,omitempty"`
	ReadError       string             `json:"readError,omitempty"`
	Stale           bool               `json:"stale,omitempty"`
}

// ActiveActionIn 返回活跃动作在界面语言 lang 下的展示文案；无种类码时原样返回 ActiveAction。
func (s *AgentTreeSnapshot) ActiveActionIn(lang string) string {
	if s == nil {
		return ""
	}
	if s.ActiveActionMsg == nil {
		return s.ActiveAction
	}
	return s.ActiveActionMsg.InOr(lang, s.ActiveAction)
}

func summarizeActiveAgentNodes(nodes []AgentTreeNode) (activeCount int, activeLabel, activeAction string, activeActionMsg *locales.Msg) {
	activeDepth := 0
	for _, n := range nodes {
		if n.Status != AgentNodeRunning || n.Killed {
			continue
		}
		activeCount++
		if (activeAction == "" && n.Activity != "") || (n.Depth >= activeDepth && (n.Activity != "" || activeAction == "")) {
			activeLabel = n.Label
			activeAction = n.Activity
			activeActionMsg = n.ActivityMsg.Clone()
			activeDepth = n.Depth
		}
	}
	return activeCount, activeLabel, activeAction, activeActionMsg
}

// NewAgentTreeSnapshot 汇总节点、消息与告警，构造统一的只读执行树快照。
func NewAgentTreeSnapshot(
	sessionID string,
	nodes []AgentTreeNode,
	msgs []AgentTreeMessage,
	alerts []AgentTreeAlert,
	totalMsgs int,
) *AgentTreeSnapshot {
	activeCount, activeLabel, activeAction, activeActionMsg := summarizeActiveAgentNodes(nodes)
	if totalMsgs < len(msgs) {
		totalMsgs = len(msgs)
	}
	return &AgentTreeSnapshot{
		SessionID:       sessionID,
		Nodes:           nodes,
		Messages:        msgs,
		Alerts:          alerts,
		TotalNodes:      len(nodes),
		ActiveCount:     activeCount,
		AlertCount:      len(alerts),
		TotalMessages:   totalMsgs,
		ActiveLabel:     activeLabel,
		ActiveAction:    activeAction,
		ActiveActionMsg: activeActionMsg,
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

// AgentSpawnOrder 是一组节点按产生先后（旧在前）比较的口径，由 NewAgentSpawnOrder 按整组节点定下；
// conv.state.agent_tree 的根节点与看板的同级节点都用它，两处顺序才一致。
type AgentSpawnOrder struct {
	spawnStep bool
	started   bool
}

// NewAgentSpawnOrder 按整组节点有哪些信息定下比较口径。
func NewAgentSpawnOrder(group []*AgentTreeNode) AgentSpawnOrder {
	o := AgentSpawnOrder{spawnStep: true}
	for _, n := range group {
		if n.SpawnStepIndex <= 0 || strings.TrimSpace(n.ParentID) != strings.TrimSpace(group[0].ParentID) {
			o.spawnStep = false
		}
		if n.StartedAt > 0 {
			o.started = true
		}
	}
	return o
}

// Compare 比较两个节点的产生先后；分不出先后时为 0，由调用方按原有次序定。
func (o AgentSpawnOrder) Compare(a, b *AgentTreeNode) int {
	if o.spawnStep {
		if c := cmp.Compare(a.SpawnStepIndex, b.SpawnStepIndex); c != 0 {
			return c
		}
	}
	if !o.started {
		return 0
	}
	aTier, aTs := a.startKey()
	bTier, bTs := b.startKey()
	return cmp.Or(cmp.Compare(aTier, bTier), cmp.Compare(aTs, bTs))
}

func (n *AgentTreeNode) startKey() (tier int, ts int64) {
	if n.StartedAt > 0 {
		return 1, n.StartedAt
	}
	if n.Status == AgentNodeRunning {
		return 2, 0
	}
	return 0, cmp.Or(n.UpdatedAt, n.TranscriptMtime)
}

func (s *AgentTreeSnapshot) rootsInSpawnOrder(all, nonSwarm []AgentTreeNode) []*AgentTreeNode {
	rootsOf := func(list []AgentTreeNode) []*AgentTreeNode {
		var out []*AgentTreeNode
		for i := range list {
			if s.isRootNode(list[i]) {
				out = append(out, &list[i])
			}
		}
		return out
	}
	roots := rootsOf(all)
	slices.SortStableFunc(roots, NewAgentSpawnOrder(rootsOf(nonSwarm)).Compare)
	return roots
}

// WorkflowNodes 是执行树里的一次工作流：Run 是它自己的节点，Agents 是它派出的子代理。
type WorkflowNodes struct {
	Run    AgentTreeNode
	Agents []AgentTreeNode
}

// SplitWorkflowNodes 把工作流和它派出的子代理从执行树里分出来，rest 是其余节点，次序都不变。
func SplitWorkflowNodes(src []AgentTreeNode) (rest []AgentTreeNode, runs []WorkflowNodes) {
	at := map[string]int{}
	for _, n := range src {
		if n.TypeName == AgentTypeWorkflow {
			at[n.ID] = len(runs)
			runs = append(runs, WorkflowNodes{Run: n})
		}
	}
	if len(runs) == 0 {
		return src, nil
	}
	for _, n := range src {
		if i, ok := at[n.ParentID]; ok {
			runs[i].Agents = append(runs[i].Agents, n)
		} else if n.TypeName != AgentTypeWorkflow {
			rest = append(rest, n)
		}
	}
	return rest, runs
}

func (w WorkflowNodes) summary() WorkflowRunSummary {
	out := WorkflowRunSummary{ID: w.Run.ID, ToolUseID: w.Run.ToolUseID, Title: w.Run.Role, Status: w.Run.Status,
		StartedAt: w.Run.StartedAt, Workflow: w.Run.Workflow}
	if IsAgentNodeTerminal(w.Run.Status) {
		out.EndedAt = w.Run.UpdatedAt
	}
	return out
}

// State 投影出适合随 conv.state.agent_tree 推送的慢变摘要；无节点时返回 nil。工作流单列在 Workflows，不进根节点和计数。
// 汇总计数、告警与活跃动作仅统计非 swarm 子树（与看板 FilterNonSwarmAgentTreeNodes 同口径），
// 同时在 Roots 中标记拥有非 swarm 后代的 swarm 根节点。
func (s *AgentTreeSnapshot) State() *AgentTreeState {
	if s == nil || len(s.Nodes) == 0 {
		return nil
	}
	nodes, workflows := SplitWorkflowNodes(s.Nodes)
	nonSwarmNodes, hasNonSwarmChild := FilterNonSwarmAgentTreeNodes(nodes)
	activeCount, activeLabel, activeAction, activeActionMsg := summarizeActiveAgentNodes(nonSwarmNodes)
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
	ordered := s.rootsInSpawnOrder(nodes, nonSwarmNodes)
	roots := make([]AgentTreeRootSummary, 0, len(ordered))
	rootIDs := make(map[string]bool, len(ordered))
	for _, n := range ordered {
		rootIDs[strings.TrimSpace(n.ID)] = true
	}
	subtrees := groupNodesByRoot(nodes, rootIDs)
	for _, n := range ordered {
		id := strings.TrimSpace(n.ID)
		count, _, action, actionMsg := summarizeActiveAgentNodes(subtrees[id])
		var endedAt int64
		if IsAgentNodeTerminal(n.Status) {
			endedAt = n.UpdatedAt
		}
		var hasWritableWorktree bool
		var dirtyWorktrees int
		for _, sn := range subtrees[id] {
			if sn.AccessMode == DelegatedAccessWrite || sn.Worktree.present() {
				hasWritableWorktree = true
			}
			if sn.Worktree.isDirtyPreserved() {
				dirtyWorktrees++
			}
		}
		roots = append(roots, AgentTreeRootSummary{
			EndedAt:             endedAt,
			ID:                  n.ID,
			TypeName:            n.TypeName,
			Role:                n.Role,
			Label:               n.Label,
			Harness:             n.Harness,
			Delegated:           n.Delegated,
			Model:               n.Model,
			Effort:              n.Effort,
			Status:              n.Status,
			Killed:              n.Killed,
			Swarm:               n.SwarmMember,
			HasNonSwarmChild:    hasNonSwarmChild[id],
			HasWritableWorktree: hasWritableWorktree,
			DirtyWorktrees:      dirtyWorktrees,
			Activity:            action,
			ActivityMsg:         actionMsg,
			ActiveCount:         count,
			StartedAt:           n.StartedAt,
		})
	}
	runs := make([]WorkflowRunSummary, len(workflows))
	for i, w := range workflows {
		runs[i] = w.summary()
	}
	return &AgentTreeState{
		Roots:           roots,
		TotalNodes:      len(nonSwarmNodes),
		ActiveCount:     activeCount,
		AlertCount:      alertCount,
		ActiveLabel:     activeLabel,
		ActiveAction:    activeAction,
		ActiveActionMsg: activeActionMsg,
		Workflows:       runs,
	}
}

func (s *AgentTreeSnapshot) isRootNode(n AgentTreeNode) bool {
	return n.Depth == 1 || n.ParentID == s.SessionID
}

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

// ClassifyAgentFailureMsg 从本地化种类码构造执行树失败详情（固定归类为 error，避免用户反馈文本误触发额度正则；
// Text 取源语言兜底原文，Msg 供各端按界面语言渲染）；msg 为空时回退按 fallbackText 归类。
func ClassifyAgentFailureMsg(msg *locales.Msg, fallbackText string) *AgentFailure {
	if msg == nil || msg.Key == "" {
		return ClassifyAgentFailure(fallbackText)
	}
	text := strings.TrimSpace(msg.InOr("", fallbackText))
	if text == "" {
		return nil
	}
	return &AgentFailure{
		Kind: "error",
		Text: text,
		Msg:  msg.Clone(),
	}
}
