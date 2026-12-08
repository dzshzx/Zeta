package chatpage

import (
	"cmp"
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

const (
	agentTreeTabOverview = iota
	agentTreeTabMessages
)

// expandedTreeMsg 记录单条截断消息的展开态、加载状态与按需拉取回来的全文结果。
type expandedTreeMsg struct {
	open      bool
	loading   bool
	loaded    bool
	content   string
	truncated bool
	err       error
}

// agentTreeView 是多代理执行树与 /boost 流水线看板页的界面状态（挂在聊天窗格页栈 subpage 上，Esc 返回）。
type agentTreeView struct {
	tab              int
	watchFailed      string
	filterNode       string
	followLatest     bool
	scrollPending    bool
	msgList          ui.ListState
	scope            *async.Scope
	expanded         map[string]*expandedTreeMsg
	cachedFilterRev  int
	cachedFilterNode string
	cachedFiltered   []chat.AgentTreeBoardMessage
}

func newAgentTreeView(sc *async.Scope) *agentTreeView {
	v := &agentTreeView{
		scope:        sc,
		followLatest: true,
		expanded:     map[string]*expandedTreeMsg{},
	}
	v.msgList.FollowEnd = true
	return v
}

// openAgentTree 压栈打开执行树看板，并开始订阅 conv.agent_tree 实时推送。
func (a *Page) openAgentTree(p *chatPane) {
	v := newAgentTreeView(a.scope.Child())
	p.pages.stack = append(p.pages.stack, subpage{agentTree: v})
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.AgentTreeTarget(), true)
	}, func(err error) { v.watchFailed = err.Error() })
}

// hasAgentTreeEntry 报告当前对话是否存在除纯 /swarm 成员之外的执行树节点（/boost 或普通多层子代理）。
func hasAgentTreeEntry(s chat.State) bool {
	return chat.HasNonSwarmAgentTree(s.AgentTree, s.Swarm)
}

// hasExtraBackgroundTasks 报告 s.Tasks 中是否存在不属于当前执行树根节点或协同工作板成员的额外任务（无论运行中或已结束）。
func hasExtraBackgroundTasks(s chat.State) bool {
	return s.HasExtraTasks()
}

func agentTreeStateTitle(s *coreapi.AgentTreeState, lang string) string {
	mode, boostKind := chat.AgentTreeModeFromState(s)
	return chat.AgentTreeTitle(mode, boostKind, "", lang)
}

func agentTreePrimaryRootTitle(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) string {
	for _, r := range chat.NonSwarmAgentTreeRoots(s, swarm) {
		if t := cmp.Or(strings.TrimSpace(r.Role), strings.TrimSpace(r.Label)); t != "" {
			return t
		}
	}
	return ""
}

func agentTreeNonSwarmNodeCount(s *coreapi.AgentTreeState, swarm *coreapi.SwarmState) int {
	if s == nil {
		return 0
	}
	if s.TotalNodes > 0 {
		return s.TotalNodes
	}
	return len(chat.NonSwarmAgentTreeRoots(s, swarm))
}

func agentTreeActiveDetail(s *coreapi.AgentTreeState) string {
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

func agentTreeStripInfo(s chat.State, active int) taskStripInfo {
	lang := i18n.Locale()
	title := agentTreeStateTitle(s.AgentTree, lang)
	alerts := 0
	if s.AgentTree != nil {
		alerts = s.AgentTree.AlertCount
	}
	if active > 0 {
		detail := agentTreeActiveDetail(s.AgentTree)
		if detail == "" {
			detail = cmp.Or(agentTreePrimaryRootTitle(s.AgentTree, s.Swarm), title)
		}
		if alerts > 0 {
			detail += " · " + locales.SwarmAlertCount(alerts)
		}
		tone := widget.StatusRunning
		if alerts > 0 {
			tone = widget.StatusWarning
		}
		return taskStripInfo{
			headline: locales.AgentTreeStripRunning(title, active),
			detail:   detail,
			label:    locales.AgentTreeOpen(),
			direct:   stripDirectAgentTree,
			tone:     tone,
		}
	}
	count := agentTreeNonSwarmNodeCount(s.AgentTree, s.Swarm)
	detail := locales.AgentTreeStripEndedDetail()
	if alerts > 0 {
		detail = locales.SwarmAlertCount(alerts) + " · " + detail
	}
	return taskStripInfo{
		headline: locales.AgentTreeStripNodes(title, count),
		detail:   detail,
		label:    locales.AgentTreeOpen(),
		direct:   stripDirectAgentTree,
		tone:     widget.StatusNeutral,
	}
}

// agentTreeEntryCard 是后台任务汇总页顶部的执行树入口卡片：展示模式标题、节点或活跃摘要与告警徽章，点击压栈进看板页。
func (a *Page) agentTreeEntryCard(c *ui.Context, p *chatPane, s chat.State) {
	lang := c.Locale()
	groupTitle := agentTreeStateTitle(s.AgentTree, lang)
	rowTitle := cmp.Or(agentTreePrimaryRootTitle(s.AgentTree, s.Swarm), groupTitle)
	summary := agentTreeEntrySummary(s)
	alerts := 0
	if s.AgentTree != nil {
		alerts = s.AgentTree.AlertCount
	}
	widget.Group(c, groupTitle, "", func(l *widget.List) {
		row := widget.Row{
			Key:     "agent-tree-entry",
			Title:   rowTitle,
			Summary: summary,
			Arrow:   true,
			OnClick: func() { a.openAgentTree(p) },
		}
		if alerts > 0 {
			row.End = func() {
				widget.Badge(c, locales.SwarmAlertCount(alerts), widget.StatusWarning)
			}
		}
		l.Row(row)
	})
}

func agentTreeEntrySummary(s chat.State) string {
	var parts []string
	if s.Process && s.AgentTree != nil && s.AgentTree.ActiveCount > 0 {
		parts = append(parts, locales.AgentTreeEntryRunning(s.AgentTree.ActiveCount))
		if detail := agentTreeActiveDetail(s.AgentTree); detail != "" {
			parts = append(parts, detail)
		} else if total := agentTreeNonSwarmNodeCount(s.AgentTree, s.Swarm); total > 0 {
			parts = append(parts, locales.AgentTreeEntryNodes(total))
		}
		return strings.Join(parts, " · ")
	}
	if total := agentTreeNonSwarmNodeCount(s.AgentTree, s.Swarm); total > 0 {
		parts = append(parts, locales.AgentTreeEntryNodes(total))
	}
	parts = append(parts, locales.AgentTreeStripEndedDetail())
	return strings.Join(parts, " · ")
}

// agentTreePage 是多代理执行树与 /boost 流水线看板页：顶栏 + 双页签（「总览与阶段」「汇报与交接」），Esc 返回并停止订阅。
func (a *Page) agentTreePage(c *ui.Context, p *chatPane, v *agentTreeView) {
	c.OnWindowShortcut(0, ui.KeyEscape, func() { a.back(p) })
	var board chat.AgentTreeBoard
	if p.src.Conv != nil {
		board = p.src.Conv.AgentTreeBoard()
	}
	headerBoard := board
	if !board.Loaded && p.state.AgentTree != nil {
		headerBoard = chat.AgentTreeBoardFromState(p.state.AgentTree)
	}
	lang := c.Locale()
	title := chat.AgentTreeTitle(headerBoard.Mode, headerBoard.BoostKind, headerBoard.Title, lang)
	meta := headerBoard.Subtitle(lang)
	var headerRight func()
	if headerBoard.Mode == chat.AgentTreeModeBoost {
		badge := locales.AgentTreeBoostCodingBadge()
		if headerBoard.BoostKind == chat.BoostKindInvestigate {
			badge = locales.AgentTreeBoostInvestigateBadge()
		}
		headerRight = func() {
			widget.Badge(c, badge, widget.StatusRunning)
		}
	}
	widget.HeaderSubtitle(c, title, meta, func() { a.back(p) }, headerRight)

	nodeCount := max(headerBoard.TotalNodes, len(headerBoard.Nodes))
	msgCount := max(board.TotalMessages, len(board.Messages))
	boardTabBar(c,
		boardTab{label: locales.AgentTreeTabOverview(nodeCount), active: v.tab == agentTreeTabOverview, click: func() { v.tab = agentTreeTabOverview }},
		boardTab{label: locales.AgentTreeTabMessages(msgCount), active: v.tab == agentTreeTabMessages, click: func() { v.tab = agentTreeTabMessages }},
	)

	if v.tab == agentTreeTabMessages {
		a.agentTreeMessagesBody(c, p, v, board)
		return
	}
	a.agentTreeOverviewBody(c, p, v, board)
}

func agentTreeBoardNotices(c *ui.Context, v *agentTreeView, board chat.AgentTreeBoard) {
	if v.watchFailed != "" {
		boardNoticeBox(c, locales.AgentTreeWatchFailed(v.watchFailed), widget.Failure)
	}
	if notice := board.ReadNotice(c.Locale()); notice != "" {
		boardNoticeBox(c, notice, widget.Failure)
	}
}

func (a *Page) agentTreeOverviewBody(c *ui.Context, p *chatPane, v *agentTreeView, board chat.AgentTreeBoard) {
	widget.Body(c, "agent-tree/overview", func() {
		agentTreeBoardNotices(c, v, board)
		if !board.Loaded && v.watchFailed == "" {
			widget.Group(c, "", "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
			return
		}
		a.agentTreeAlertsCard(c, p, board)
		if board.Mode == chat.AgentTreeModeBoost && len(board.Pipelines) > 0 {
			a.agentTreePipelines(c, p, board)
			return
		}
		a.agentTreeNodesCard(c, p, board)
	})
}

func (a *Page) agentTreeAlertsCard(c *ui.Context, p *chatPane, board chat.AgentTreeBoard) {
	if len(board.Alerts) == 0 {
		return
	}
	lang := c.Locale()
	items := make([]boardAlertItem, 0, len(board.Alerts))
	for _, alert := range board.Alerts {
		nodeID := strings.TrimSpace(alert.NodeID)
		items = append(items, boardAlertItem{
			key:      cmp.Or(alert.ID, nodeID+"-"+alert.Kind),
			text:     board.AlertText(alert.AgentTreeAlert, lang),
			severity: alert.Severity,
			targetID: nodeID,
		})
	}
	boardAlertsCard(c, "tree-alert/", items, func(nodeID string) { a.openSubagent(p, nodeID) })
}

func (a *Page) agentTreePipelines(c *ui.Context, p *chatPane, board chat.AgentTreeBoard) {
	lang := c.Locale()
	for pi, pl := range board.Pipelines {
		lastPipeline := pi == len(board.Pipelines)-1
		coordFooter := ""
		if lastPipeline && len(pl.Rounds) == 0 {
			coordFooter = locales.AgentTreeNodesFooter()
		}
		widget.Group(c, locales.AgentTreeCoordinatorGroup(), coordFooter, func(l *widget.List) {
			a.agentTreeNodeRow(c, l, p, pl.Coordinator, "", 0)
		})
		for ri, round := range pl.Rounds {
			footer := ""
			if lastPipeline && ri == len(pl.Rounds)-1 {
				footer = locales.AgentTreeNodesFooter()
			}
			widget.Group(c, locales.AgentTreeRoundGroup(round.Index), footer, func(l *widget.List) {
				for _, stage := range round.Stages {
					stageLabel := chat.AgentTreeStageLabel(stage.StageKind, pl.Kind, lang)
					a.agentTreeNodeRow(c, l, p, stage, stageLabel, 0)
				}
			})
		}
	}
}

func (a *Page) agentTreeNodesCard(c *ui.Context, p *chatPane, board chat.AgentTreeBoard) {
	footer := ""
	if len(board.Nodes) > 0 {
		footer = locales.AgentTreeNodesFooter()
	}
	widget.Group(c, locales.AgentTreeNodesGroup(), footer, func(l *widget.List) {
		if len(board.Nodes) == 0 {
			l.Message(locales.AgentTreeNodesEmpty())
			return
		}
		for _, node := range board.Nodes {
			indent := float32(min(max(node.Depth-1, 0), 4)) * 20
			a.agentTreeNodeRow(c, l, p, node, "", indent)
		}
	})
}

func (a *Page) agentTreeNodeRow(c *ui.Context, l *widget.List, p *chatPane, n chat.AgentTreeBoardNode, stageLabel string, indent float32) {
	k := widget.Of(c)
	nodeID := strings.TrimSpace(n.ID)
	primary, tag, secondary := agentTreeNodeTitles(n, stageLabel)
	btnLabel := primary
	if tag != "" && primary != "" && tag != primary {
		btnLabel = tag + " · " + primary
	}
	var onClick func()
	if nodeID != "" {
		onClick = func() { a.openSubagent(p, nodeID) }
	}
	key := "node/" + cmp.Or(nodeID, n.Label, n.Role, n.TypeName)
	l.CustomRow(key, btnLabel, 16, onClick, func() {
		if indent > 0 {
			ui.Row(c).Padding(0, 0, 0, indent).Gap(16).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				ui.Box(c).Width(2).Height(24).Radius(widget.RadiusPill).Background(k.Divider).Shrink(0)
				a.agentTreeNodeLeft(c, p, n, primary, tag, secondary)
			})
		} else {
			a.agentTreeNodeLeft(c, p, n, primary, tag, secondary)
		}
		agentTreeNodeRight(c, n, nodeID != "")
	})
}

func (a *Page) agentTreeNodeLeft(c *ui.Context, p *chatPane, n chat.AgentTreeBoardNode, primary, tag, secondary string) {
	k := widget.Of(c)
	lang := c.Locale()
	nameColor := k.Text
	if n.Terminated {
		nameColor = k.EndedText
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			agentTreeStatusDot(c, n)
			if tag != "" {
				widget.Tag(c, tag, agentTreeStageTagTone(n))
			}
			ui.Text(c, primary).FontSize(widget.SizeBodyM).FontWeight(widget.Medium).TextColor(nameColor).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			if secondary != "" {
				ui.Text(c, secondary).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1)
			}
		})
		if detail := agentTreeNodeDetail(n); detail != "" {
			ui.Text(c, detail).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…")
		}
		if meta := agentTreeNodeMeta(a.modelDisplayName(p, n.Model), n, lang); meta != "" {
			ui.Text(c, meta).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Secondary).SingleLine().Ellipsis("…")
		}
	})
}

func agentTreeNodeRight(c *ui.Context, n chat.AgentTreeBoardNode, clickable bool) {
	k := widget.Of(c)
	tone, _ := agentTreeNodeTone(n)
	statusText := n.DisplayStatusText(c.Locale())
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, statusText).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(widget.StatusTextColor(k, tone)).SingleLine()
		if clickable {
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
		}
	})
}

func agentTreeNodeTitles(n chat.AgentTreeBoardNode, stageLabel string) (primary, tag, secondary string) {
	role := strings.TrimSpace(n.Role)
	label := strings.TrimSpace(n.Label)
	typeName := strings.TrimSpace(n.TypeName)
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
	primary = cmp.Or(role, label, typeName, n.ID)
	if role != "" && label != "" && label != role {
		secondary = label
	}
	return primary, "", secondary
}

func agentTreeNodeDetail(n chat.AgentTreeBoardNode) string {
	if n.Status == sessionproto.AgentNodeRunning {
		if act := tasks.SingleLine(n.Activity); act != "" {
			return act
		}
	}
	if sum := tasks.SingleLine(n.Summary); sum != "" {
		return sum
	}
	if n.Failure != nil {
		if txt := tasks.SingleLine(n.Failure.Text); txt != "" {
			return txt
		}
	}
	return tasks.SingleLine(n.Activity)
}

func agentTreeNodeMeta(modelLabel string, n chat.AgentTreeBoardNode, lang string) string {
	var parts []string
	model := strings.TrimSpace(modelLabel)
	if model == "" {
		model = strings.TrimSpace(chat.ModelName(n.Model))
	}
	if model != "" {
		parts = append(parts, model)
	}
	if n.Steps > 0 {
		parts = append(parts, locales.AgentTreeStepCount(n.Steps))
	}
	if n.DurationMs > 0 {
		parts = append(parts, tasks.FormatElapsedIn(lang, n.DurationMs))
	}
	return strings.Join(parts, " · ")
}

func agentTreeNodeTone(n chat.AgentTreeBoardNode) (tone widget.StatusTone, hollow bool) {
	if n.AlertSeverity == chat.SwarmAlertSeverityError || n.Status == sessionproto.AgentNodeFailed {
		return widget.StatusError, false
	}
	if n.AlertSeverity == chat.SwarmAlertSeverityWarning {
		return widget.StatusWarning, false
	}
	switch n.Status {
	case sessionproto.AgentNodeRunning:
		return widget.StatusRunning, false
	case sessionproto.AgentNodeWaiting:
		return widget.StatusNeutral, true
	case sessionproto.AgentNodeCompleted:
		return widget.StatusSuccess, false
	case sessionproto.AgentNodeStopped, sessionproto.AgentNodeKilled:
		return widget.StatusDisabled, false
	default:
		return widget.StatusNeutral, false
	}
}

func agentTreeStageTagTone(n chat.AgentTreeBoardNode) widget.StatusTone {
	if n.Status == sessionproto.AgentNodeRunning {
		return widget.StatusRunning
	}
	return widget.StatusNeutral
}

func agentTreeStatusDot(c *ui.Context, n chat.AgentTreeBoardNode) {
	tone, hollow := agentTreeNodeTone(n)
	if hollow {
		widget.StatusDotHollow(c, tone, widget.StatusDotMD)
		return
	}
	widget.StatusDot(c, tone, widget.StatusDotMD)
}

// --- Tab 2: 汇报与交接 ---

func (a *Page) agentTreeMessagesBody(c *ui.Context, p *chatPane, v *agentTreeView, board chat.AgentTreeBoard) {
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Shrink(0).Children(func() {
			agentTreeBoardNotices(c, v, board)
			agentTreeFilterBar(c, v, board)
		})

		if !board.Loaded && v.watchFailed == "" {
			widget.Body(c, "agent-tree/msg-loading", func() {
				widget.Group(c, "", "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
			})
			return
		}
		a.agentTreeMessagesStream(c, p, v, board)
	})
}

func agentTreeFilterBar(c *ui.Context, v *agentTreeView, board chat.AgentTreeBoard) {
	ui.Column(c).FillWidth().Padding(10, 16, 6, 16).Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				widget.FilterChip(c.Key("tree-chip/all"), locales.SwarmFilterAll(), v.filterNode == "").
					OnClick(func() { v.filterNode = "" })
				for _, node := range board.Nodes {
					id := strings.TrimSpace(node.ID)
					if id == "" {
						continue
					}
					label := cmp.Or(strings.TrimSpace(node.Label), strings.TrimSpace(node.Role), strings.TrimSpace(node.TypeName), id)
					nodeID := id
					widget.FilterChip(c.Key("tree-chip/"+nodeID), label, v.filterNode == nodeID).
						OnClick(func() { v.filterNode = nodeID })
				}
			})
			boardFollowLatestSwitch(c, &v.followLatest, v.setFollowLatest)
		})
	})
}

func (v *agentTreeView) setFollowLatest(on bool) {
	v.followLatest = on
	v.msgList.FollowEnd = on
	if on {
		v.scrollPending = true
		v.msgList.ScrollToEnd()
	} else {
		v.scrollPending = false
	}
}

func (v *agentTreeView) filteredMessages(board chat.AgentTreeBoard) []chat.AgentTreeBoardMessage {
	if board.Rev > 0 && v.cachedFilterRev == board.Rev && v.cachedFilterNode == v.filterNode {
		return v.cachedFiltered
	}
	msgs := board.FilterMessages(v.filterNode)
	if board.Rev > 0 {
		v.cachedFilterRev = board.Rev
		v.cachedFilterNode = v.filterNode
		v.cachedFiltered = msgs
	}
	return msgs
}

func (a *Page) agentTreeMessagesStream(c *ui.Context, p *chatPane, v *agentTreeView, board chat.AgentTreeBoard) {
	msgs := v.filteredMessages(board)
	v.msgList.FollowEnd = v.followLatest
	v.msgList.Key = func(row int) any {
		if row >= 0 && row < len(msgs) {
			return agentTreeMsgKey(msgs[row], row)
		}
		return row
	}

	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		list := ui.List(c.Key("agent-tree/messages"), &v.msgList, len(msgs), func(row int) {
			ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Children(func() {
				a.agentTreeMessageSegment(c, p, v, msgs[row], row, row == 0, row == len(msgs)-1)
			})
		})
		list.Children(func() {
			if len(msgs) == 0 {
				ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Children(func() {
					emptyText := locales.AgentTreeMessagesEmpty()
					if v.filterNode != "" {
						emptyText = locales.AgentTreeMessagesFilteredEmpty()
					}
					widget.Group(c, "", "", func(l *widget.List) { l.Message(emptyText) })
				})
			}
		})
		list.Grow(1).MinHeight(0).Padding(4, 0, 24, 0).Label(locales.AgentTreeMessagesListLabel())
		if len(msgs) > 0 {
			syncBoardFollowState(&v.msgList, &v.followLatest, &v.scrollPending)
		}
		boardBackToLatestOverlay(c, boardShowBackToLatest(&v.msgList, len(msgs), v.followLatest), locales.SwarmBackToLatest(), func() {
			v.setFollowLatest(true)
		})
	})
}

func agentTreeMsgKey(m chat.AgentTreeBoardMessage, row int) string {
	if id := strings.TrimSpace(m.ID); id != "" {
		return id
	}
	return m.NodeID + ":" + m.Time + ":" + m.FromID + ":" + m.ToID + ":" + string(rune('0'+row%10))
}

func agentTreeMsgKindTone(kind string) widget.StatusTone {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "delegate":
		return widget.StatusRunning
	case "report":
		return widget.StatusSuccess
	case "error":
		return widget.StatusError
	case "notice":
		return widget.StatusWarning
	default:
		return widget.StatusNeutral
	}
}

func (a *Page) agentTreeMessageSegment(c *ui.Context, p *chatPane, v *agentTreeView, m chat.AgentTreeBoardMessage, row int, first, last bool) {
	k := widget.Of(c)
	key := agentTreeMsgKey(m, row)
	boardMessageSegment(c, key, k.Card, first, last, func() {
		agentTreeMessageHeader(c, m)
		if title := strings.TrimSpace(m.Title); title != "" {
			ui.Text(c, title).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).FillWidth()
		}
		a.agentTreeMessageBody(c, p, v, m, key)
	})
}

func agentTreeMessageHeader(c *ui.Context, m chat.AgentTreeBoardMessage) {
	k := widget.Of(c)
	lang := c.Locale()
	kindText := chat.AgentTreeMessageKindText(m.Kind, lang)
	from := cmp.Or(strings.TrimSpace(m.FromLabel), strings.TrimSpace(m.FromID))
	to := cmp.Or(strings.TrimSpace(m.ToLabel), strings.TrimSpace(m.ToID))
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			widget.Tag(c, kindText, agentTreeMsgKindTone(m.Kind))
			switch {
			case from != "" && to != "":
				ui.Text(c, from).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine()
				ui.Text(c, "→ "+to).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			case from != "":
				ui.Text(c, from).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine()
			case to != "":
				ui.Text(c, "→ "+to).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			}
		})
		if t := strings.TrimSpace(m.ShortTime); t != "" {
			ui.Text(c, t).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Tertiary).SingleLine().Shrink(0)
		}
	})
}

func (a *Page) agentTreeMessageBody(c *ui.Context, p *chatPane, v *agentTreeView, m chat.AgentTreeBoardMessage, key string) {
	k := widget.Of(c)
	exp := v.expanded[key]
	body := m.Preview
	if exp != nil && exp.open && exp.loaded {
		body = exp.content
	}
	if body != "" {
		ui.Text(c, body).FontSize(widget.SizeBodyS).LineHeight(1.5).TextColor(k.Text).FillWidth().Selectable()
	}
	if exp != nil && exp.open && exp.loaded && exp.truncated {
		ui.Text(c, locales.AgentTreeTruncatedNote()).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).FillWidth()
	}
	if exp != nil && exp.open && exp.err != nil {
		widget.Notice(c, locales.AgentTreeLoadFullFailed(clientlocales.ErrorText(exp.err)), widget.Failure)
	}
	if !m.Truncated {
		return
	}
	ui.Row(c).FillWidth().Padding(2, 0, 0, 0).AlignItems(ui.Center).Children(func() {
		switch {
		case exp != nil && exp.open && exp.loading:
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				widget.Spinner(c).Size(widget.SpinnerXS, widget.SpinnerXS)
				ui.Text(c, locales.AgentTreeLoadingFull()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
			})
		case exp != nil && exp.open && exp.loaded:
			widget.SmallButton(c.Key("collapse/"+key), locales.AgentTreeCollapseFull()).OnClick(func() {
				exp.open = false
			})
		default:
			widget.SmallButton(c.Key("expand/"+key), locales.AgentTreeExpandFull()).OnClick(func() {
				a.toggleExpandTreeMessage(p, v, m, key)
			})
		}
	})
}

func (a *Page) toggleExpandTreeMessage(p *chatPane, v *agentTreeView, m chat.AgentTreeBoardMessage, key string) {
	if v.expanded == nil {
		v.expanded = map[string]*expandedTreeMsg{}
	}
	exp, ok := v.expanded[key]
	if !ok {
		exp = &expandedTreeMsg{}
		v.expanded[key] = exp
	}
	if exp.open && exp.loaded {
		exp.open = false
		return
	}
	exp.open = true
	if exp.loaded || exp.loading {
		return
	}
	loader := a.hub.AgentTreeMessageLoader(p.src.Backend, p.src.Conv)
	if loader == nil {
		exp.err = clientlocales.Err(clientlocales.MobileChatNotOpen)
		return
	}
	exp.loading = true
	exp.err = nil
	nodeID, msgID := m.NodeID, m.ID
	v.scope.Go(func(ctx context.Context) func() {
		got, err := loader(nodeID, msgID)
		return func() {
			exp.loading = false
			if err != nil {
				exp.err = err
				return
			}
			exp.loaded = true
			exp.content = got.Content
			exp.truncated = got.Truncated
		}
	})
}
