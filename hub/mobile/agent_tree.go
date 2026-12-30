package mobile

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

const agentTreeMessageTimeout = 15 * time.Second

// 多代理执行树看板只读读取（agent_tree）与节点间消息全文按需拉取（agent_tree.message）：
// 界面先通过 watch {kind: "agent_tree", on: true} 订阅，推送到达时经 AgentTreeBoardRev 与 seq 通知 changed，
// 界面再调 agent_tree 取投影并本地化好的看板快照；展开截断汇报时按需调 agent_tree.message。

type (
	agentTreeParams struct {
		// NodeID 可选：非空时按节点 ID 筛选汇报流。
		NodeID string `json:"node_id,omitempty"`
	}
	agentTreeMessageParams struct {
		ConvID    string `json:"conv_id,omitempty"`
		NodeID    string `json:"node_id"`
		MessageID string `json:"message_id"`
	}
)

// ChatAgentTreeRoot 是对话慢变状态里的单个顶层子代理根节点摘要。
type ChatAgentTreeRoot struct {
	coreapi.AgentTreeRootSummary
	StatusText string `json:"statusText"`
	// GroupStatusText 是在面板分组里行尾的状态词（见 chat.AgentTreeBoardNode.GroupStatusText）。
	GroupStatusText string `json:"groupStatusText,omitempty"`
	Tone            string `json:"tone,omitempty"`
	StageKind       string `json:"stageKind,omitempty"`
	// PureSwarm：只是协同工作板的成员（见 chat.IsPureSwarmRoot），归工作板卡片；Ongoing：这一摊活还没完（见 chat.AgentTreeRootOngoing），
	// Waiting：其中在等的。普通子代理在面板里按 Ongoing 分组。
	PureSwarm bool `json:"pureSwarm,omitempty"`
	Ongoing   bool `json:"ongoing,omitempty"`
	Waiting   bool `json:"waiting,omitempty"`
}

// ChatAgentTree 是对话状态里的多代理执行树慢变摘要（Chat.AgentTree）。
type ChatAgentTree struct {
	Mode         string `json:"mode"` // "boost" | "tree"
	BoostKind    string `json:"boostKind,omitempty"`
	Title        string `json:"title,omitempty"`
	HasNonSwarm  bool   `json:"hasNonSwarm"`
	TotalNodes   int    `json:"totalNodes"`
	ActiveCount  int    `json:"activeCount,omitempty"`
	AlertCount   int    `json:"alertCount,omitempty"`
	ActiveLabel  string `json:"activeLabel,omitempty"`
	ActiveAction string `json:"activeAction,omitempty"`
	// Roots 新派出的在前（见 chat.AgentTreeRootsNewestFirst）。
	Roots    []ChatAgentTreeRoot         `json:"roots"`
	Entry    *chat.AgentTreeEntrySummary `json:"entry,omitempty"`
	Fallback *AgentTreePage              `json:"fallback,omitempty"`
}

func chatAgentTree(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState, harness string, processAlive bool, locale string) *ChatAgentTree {
	if s == nil {
		return nil
	}
	mode, boostKind := chat.AgentTreeModeFromState(s)
	newest := chat.AgentTreeRootsNewestFirst(s)
	roots := make([]ChatAgentTreeRoot, len(newest))
	for i, r := range newest {
		n := chat.AgentTreeRootNode(r, processAlive)
		ongoing := n.State.Ongoing()
		r.Activity = r.ActivityIn(locale)
		r.ActivityMsg = nil
		roots[i] = ChatAgentTreeRoot{
			AgentTreeRootSummary: r,
			StatusText:           n.DisplayStatusText(locale),
			GroupStatusText:      n.GroupStatusText(ongoing, locale),
			Tone:                 n.Tone(),
			StageKind:            n.StageKind,
			PureSwarm:            chat.IsPureSwarmRoot(r, swarm),
			Ongoing:              ongoing,
			Waiting:              n.State == chat.AgentStateWaiting,
		}
	}
	nonSwarmRoots := chat.NonSwarmAgentTreeRoots(s, swarm)
	hasNonSwarm := len(nonSwarmRoots) > 0
	var (
		entry    *chat.AgentTreeEntrySummary
		fallback *AgentTreePage
		title    string
	)
	if hasNonSwarm {
		entry = chat.AgentTreeEntryFromRoots(s, nonSwarmRoots, mode, boostKind, processAlive, locale)
		page := buildAgentTreePage(chat.AgentTreeBoardFromRoots(s, nonSwarmRoots, mode, boostKind, processAlive), harness, "", locale, time.Local)
		fallback = &page
		title = entry.Title
	} else {
		title = chat.AgentTreeTitle(mode, boostKind, "", locale)
	}
	activeCount := chat.EffectiveAgentTreeActiveCount(s, processAlive)
	return &ChatAgentTree{
		Mode:         mode,
		BoostKind:    boostKind,
		Title:        title,
		HasNonSwarm:  hasNonSwarm,
		TotalNodes:   s.TotalNodes,
		ActiveCount:  activeCount,
		AlertCount:   s.AlertCount,
		ActiveLabel:  s.ActiveLabel,
		ActiveAction: s.ActiveActionIn(locale),
		Roots:        roots,
		Entry:        entry,
		Fallback:     fallback,
	}
}

// AgentTreeNodeView 是移动端看板中的单个节点视图，所有状态、阶段、标题消重、语义色、模型显示名与摘要行均已按界面语言填好。
type AgentTreeNodeView struct {
	coreapi.AgentTreeNode
	StageKind      string `json:"stageKind,omitempty"`
	StageLabel     string `json:"stageLabel,omitempty"`
	StageTag       string `json:"stageTag,omitempty"`
	PrimaryTitle   string `json:"primaryTitle,omitempty"`
	SecondaryTitle string `json:"secondaryTitle,omitempty"`
	DisplayTitle   string `json:"displayTitle,omitempty"`
	DetailText     string `json:"detailText,omitempty"`
	MetaLine       string `json:"metaLine,omitempty"`
	// DisplayStatusText 是单独成行时的状态词，GroupStatusText 是在「进行中 / 已结束」分组里的。
	DisplayStatusText string `json:"displayStatusText"`
	GroupStatusText   string `json:"groupStatusText,omitempty"`
	Tone              string `json:"tone,omitempty"`
	ModelName         string `json:"modelName,omitempty"`
	// BranchActive 是整棵根子树还有没完的（分组用），Ongoing 是节点自己还没完（计时用），Waiting 是其中在等的。
	BranchActive  bool   `json:"branchActive,omitempty"`
	Ongoing       bool   `json:"ongoing,omitempty"`
	Waiting       bool   `json:"waiting,omitempty"`
	DurationMs    int64  `json:"durationMs,omitempty"`
	TokensText    string `json:"tokensText,omitempty"`
	WorktreeLabel string `json:"worktreeLabel,omitempty"`
}

// BoostRoundView 是移动端 /boost 流水线的单个执行轮次视图。
type BoostRoundView struct {
	Index      int                 `json:"index"`
	Label      string              `json:"label"`
	Tokens     int64               `json:"tokens,omitempty"`
	TokensText string              `json:"tokensText,omitempty"`
	Stages     []AgentTreeNodeView `json:"stages"`
}

// BoostPipelineView 是移动端按协调者投影出的 /boost 流水线视图。
type BoostPipelineView struct {
	Kind        string            `json:"kind"`
	Title       string            `json:"title,omitempty"`
	Tokens      int64             `json:"tokens,omitempty"`
	TokensText  string            `json:"tokensText,omitempty"`
	Coordinator AgentTreeNodeView `json:"coordinator"`
	Rounds      []BoostRoundView  `json:"rounds"`
}

// AgentTreeMessageView 是移动端看板汇报流中的单条预览消息。
type AgentTreeMessageView struct {
	coreapi.AgentTreeMessage
	ShortTime string `json:"shortTime,omitempty"`
	KindText  string `json:"kindText,omitempty"`
	KindTone  string `json:"kindTone,omitempty"`
}

// AgentTreeAlertView 是移动端看板告警视图。
type AgentTreeAlertView struct {
	coreapi.AgentTreeAlert
	Text     string `json:"text"`
	Severity string `json:"severity,omitempty"`
}

// AgentTreePage 是 agent_tree 方法的结果：完整投影并本地化好的执行树看板快照。
type AgentTreePage struct {
	Watched       bool                         `json:"watched"`
	Loaded        bool                         `json:"loaded"`
	Rev           int                          `json:"rev"`
	SessionID     string                       `json:"sessionId,omitempty"`
	Mode          string                       `json:"mode"`
	BoostKind     string                       `json:"boostKind,omitempty"`
	Title         string                       `json:"title,omitempty"`
	Subtitle      string                       `json:"subtitle,omitempty"`
	TotalNodes    int                          `json:"totalNodes"`
	ActiveCount   int                          `json:"activeCount,omitempty"`
	TotalMessages int                          `json:"totalMessages,omitempty"`
	ReadError     string                       `json:"readError,omitempty"`
	ReadNotice    string                       `json:"readNotice,omitempty"`
	Stale         bool                         `json:"stale,omitempty"`
	Setback       bool                         `json:"setback,omitempty"` // 有节点出错或被中断
	NodeFilter    string                       `json:"nodeFilter,omitempty"`
	FilterChoices []chat.AgentTreeFilterChoice `json:"filterChoices"`
	Nodes         []AgentTreeNodeView          `json:"nodes"`
	Pipelines     []BoostPipelineView          `json:"pipelines"`
	Messages      []AgentTreeMessageView       `json:"messages"`
	Alerts        []AgentTreeAlertView         `json:"alerts"`
}

func init() {
	convReading("workflow", func(c *Core, conv *chat.Conversation, p taskParams) (any, error) {
		page, ok := conv.State().WorkflowPage(conv.WorkflowBoard(p.Task), p.Task, i18n.Locale(), c.convModelLists(conv)...)
		if !ok {
			return nil, locales.Err(locales.MobileWorkflowGone)
		}
		return page, nil
	})
	convReading("agent_tree", func(c *Core, conv *chat.Conversation, p agentTreeParams) (any, error) {
		st := conv.State()
		return buildAgentTreePageWithModels(conv.AgentTreeBoard(), st.Harness, p.NodeID, i18n.Locale(), c.Now().Location(), func(targetHarness string) [][]chat.ModelOption {
			return c.convModelListsForHarness(conv, st, targetHarness)
		}), nil
	})
	blocking("agent_tree.message", func(c *Core, p agentTreeMessageParams) (any, error) {
		rawCaller, err := c.chatConvLoader(p.ConvID, func(ch *hub.Chat) any {
			if ch.Conv == nil {
				return nil
			}
			return c.hub.AgentTreeMessageCaller(ch.Backend, ch.Conv)
		})
		if err != nil {
			return nil, err
		}
		caller, _ := rawCaller.(hub.AgentTreeMessageCaller)
		if caller == nil {
			return nil, locales.Err(locales.MobileChatNotOpen)
		}
		ctx, cancel := context.WithTimeout(context.Background(), agentTreeMessageTimeout)
		defer cancel()
		return caller(ctx, p.NodeID, p.MessageID)
	})
}

func projectAgentTreeNode(n chat.AgentTreeBoardNode, harness, boostKind, locale string, modelLists ...[]chat.ModelOption) AgentTreeNodeView {
	modelName := chat.SubagentModelText(cmp.Or(n.Harness, harness), n.Model, n.Effort, locale, modelLists...)
	stageLabel := chat.AgentTreeStageLabel(n.StageKind, cmp.Or(chat.BoostKindOf(n.TypeName), boostKind), locale)
	primary, tag, secondary := n.TitleParts(stageLabel)
	worktreeLabel := n.WorktreeLabelIn(locale)
	n.AgentTreeNode = n.AgentTreeNode.In(locale)
	n.AgentTreeNode.Worktree = n.AgentTreeNode.Worktree.Clone()
	return AgentTreeNodeView{
		AgentTreeNode:     n.AgentTreeNode,
		StageKind:         n.StageKind,
		StageLabel:        stageLabel,
		StageTag:          tag,
		PrimaryTitle:      primary,
		SecondaryTitle:    secondary,
		DisplayTitle:      n.DisplayTitle(),
		DetailText:        n.DetailTextIn(locale),
		MetaLine:          n.MetaLine(modelName, locale),
		DisplayStatusText: n.DisplayStatusText(locale),
		GroupStatusText:   n.GroupStatusText(n.BranchActive, locale),
		Tone:              n.Tone(),
		ModelName:         modelName,
		BranchActive:      n.BranchActive,
		Ongoing:           n.State.Ongoing(),
		Waiting:           n.State == chat.AgentStateWaiting,
		DurationMs:        n.DurationMs,
		TokensText:        chat.FormatAgentTokens(n.Tokens, locale),
		WorktreeLabel:     worktreeLabel,
	}
}

func buildAgentTreePage(b chat.AgentTreeBoard, harness, nodeID, locale string, zone *time.Location, modelLists ...[]chat.ModelOption) AgentTreePage {
	return buildAgentTreePageWithModels(b, harness, nodeID, locale, zone, func(string) [][]chat.ModelOption {
		return modelLists
	})
}

func buildAgentTreePageWithModels(b chat.AgentTreeBoard, harness, nodeID, locale string, zone *time.Location, listsFor func(string) [][]chat.ModelOption) AgentTreePage {
	msgs := locales.In(locale)
	nodes := make([]AgentTreeNodeView, len(b.Nodes))
	nodeIdxByID := make(map[string]int, len(b.Nodes))
	for i, n := range b.Nodes {
		nodes[i] = projectAgentTreeNode(n, harness, b.BoostKind, locale, listsFor(cmp.Or(n.Harness, harness))...)
		if n.ID != "" {
			nodeIdxByID[n.ID] = i
		}
	}
	resolvePipelineNode := func(n chat.AgentTreeBoardNode, plKind string) AgentTreeNodeView {
		if idx, ok := nodeIdxByID[n.ID]; ok && (plKind == b.BoostKind || chat.BoostKindOf(n.TypeName) != "") {
			return nodes[idx]
		}
		return projectAgentTreeNode(n, harness, plKind, locale, listsFor(cmp.Or(n.Harness, harness))...)
	}

	pipelines := make([]BoostPipelineView, len(b.Pipelines))
	for i, pl := range b.Pipelines {
		rounds := make([]BoostRoundView, len(pl.Rounds))
		for j, r := range pl.Rounds {
			stages := make([]AgentTreeNodeView, len(r.Stages))
			for k, st := range r.Stages {
				stages[k] = resolvePipelineNode(st, pl.Kind)
			}
			rounds[j] = BoostRoundView{
				Index:      r.Index,
				Label:      msgs.AgentTreeRoundLabel(r.Index),
				Tokens:     r.Tokens,
				TokensText: chat.FormatAgentTokens(r.Tokens, locale),
				Stages:     stages,
			}
		}
		pipelines[i] = BoostPipelineView{
			Kind:        pl.Kind,
			Title:       chat.AgentTreeTitle(chat.AgentTreeModeBoost, pl.Kind, pl.Title, locale),
			Tokens:      pl.Tokens,
			TokensText:  chat.FormatAgentTokens(pl.Tokens, locale),
			Coordinator: resolvePipelineNode(pl.Coordinator, pl.Kind),
			Rounds:      rounds,
		}
	}

	filter := strings.TrimSpace(nodeID)
	rawMsgs := b.FilterMessages(filter)
	messages := make([]AgentTreeMessageView, len(rawMsgs))
	for i, m := range rawMsgs {
		msg := m.AgentTreeMessage
		msg.FromLabel = cmp.Or(msg.FromLabel, msg.FromID)
		msg.ToLabel = cmp.Or(msg.ToLabel, msg.ToID)
		messages[i] = AgentTreeMessageView{
			AgentTreeMessage: msg,
			ShortTime:        chat.BoardShortTime(msg.Timestamp, msg.Time, zone),
			KindText:         chat.AgentTreeMessageKindText(m.Kind, locale),
			KindTone:         chat.AgentTreeMessageTone(m.Kind),
		}
	}

	alerts := make([]AgentTreeAlertView, len(b.Alerts))
	for i, a := range b.Alerts {
		localized := a.AgentTreeAlert.In(locale)
		alerts[i] = AgentTreeAlertView{
			AgentTreeAlert: localized,
			Text:           b.AlertText(localized, locale),
			Severity:       a.Severity,
		}
	}

	return AgentTreePage{
		Watched:       b.Watched,
		Loaded:        b.Loaded,
		Rev:           b.Rev,
		SessionID:     b.SessionID,
		Mode:          b.Mode,
		BoostKind:     b.BoostKind,
		Title:         chat.AgentTreeTitle(b.Mode, b.BoostKind, b.Title, locale),
		Subtitle:      b.Subtitle(locale),
		TotalNodes:    b.TotalNodes,
		ActiveCount:   b.ActiveCount,
		TotalMessages: b.TotalMessages,
		ReadError:     b.ReadError,
		ReadNotice:    b.ReadNotice(locale),
		Stale:         b.Stale,
		Setback:       b.HasSetback(),
		NodeFilter:    filter,
		FilterChoices: b.FilterChoices(locale),
		Nodes:         nodes,
		Pipelines:     pipelines,
		Messages:      messages,
		Alerts:        alerts,
	}
}
