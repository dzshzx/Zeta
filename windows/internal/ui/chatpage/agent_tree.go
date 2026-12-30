package chatpage

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	agentTreeTabOverview = iota
	agentTreeTabMessages
)

type expandedTreeMsg struct {
	open      bool
	loading   bool
	loaded    bool
	content   string
	truncated bool
	err       error
}

type agentTreeView struct {
	tab               int
	watchFailed       string
	filterNode        string
	followLatest      bool
	msgList           *ui.ListElement[treeMessageRow, string]
	scope             *async.Scope
	expanded          map[string]*expandedTreeMsg
	cachedFilterRev   int
	cachedFilterNode  string
	cachedFiltered    []chat.AgentTreeBoardMessage
	cachedChoicesRev  int
	cachedChoicesLang string
	cachedChoices     []chat.AgentTreeFilterChoice
}

func newAgentTreeView(sc *async.Scope) *agentTreeView {
	v := &agentTreeView{
		scope:        sc,
		followLatest: true,
		expanded:     map[string]*expandedTreeMsg{},
	}
	return v
}

func (a *Page) openAgentTree(p *chatPane) {
	v := newAgentTreeView(a.scope.Child())
	p.pages.stack = append(p.pages.stack, subpage{agentTree: v})
	a.runOnPane(p, func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Watch(ctx, chat.AgentTreeTarget(), true)
	}, func(err error) { v.watchFailed = err.Error() })
}

func hasAgentTreeEntry(s chat.State) bool {
	return chat.HasNonSwarmAgentTree(s.AgentTree, s.Swarm)
}

func agentTreeStatusTone(raw string) widget.StatusTone {
	switch raw {
	case "error":
		return widget.StatusError
	case "warning":
		return widget.StatusWarning
	case "running":
		return widget.StatusRunning
	case "success":
		return widget.StatusSuccess
	case "disabled":
		return widget.StatusDisabled
	default:
		return widget.StatusNeutral
	}
}

func (a *Page) agentTreeEntryCard(p *chatPane, s chat.State) {
	c := ui.Current()
	entry := s.AgentTreeEntry(c.Locale())
	if entry == nil {
		return
	}
	// 行标题不与组标题（entry.Title）撞词：没有主根节点名时用对话名。
	rowTitle := cmp.Or(entry.PrimaryRootTitle, a.chatTitle(p))
	widget.Group(entry.Title, "", func(l *widget.List) {
		row := widget.Row{
			Key:     "agent-tree-entry",
			Title:   rowTitle,
			Summary: entry.EntrySummary,
			Arrow:   true,
			OnClick: func() { a.openAgentTree(p) },
		}
		if entry.EntryEndText != "" {
			tone := agentTreeStatusTone(entry.EntryEndTone)
			endText := entry.EntryEndText
			row.End = func() {
				widget.Badge(endText, tone)
			}
		}
		l.Row(row)
	})
}

func (a *Page) agentTreePage(p *chatPane, v *agentTreeView) {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
	board := func() chat.AgentTreeBoard {
		if p.src.Conv != nil {
			return p.src.Conv.AgentTreeBoard()
		}
		return chat.AgentTreeBoard{}
	}
	type header struct {
		board, tab        int
		tree, swarm, core uint64
	}
	chatBranch(func() header { return header{board().Rev, v.tab, p.revs.AgentTree, p.revs.Swarm, p.revs.Core} }, func() {
		b := board()
		head := b
		if !head.Loaded && p.state.AgentTree != nil {
			head = chat.AgentTreeBoardFromState(p.state.AgentTree, p.state.Swarm, p.state.SessionAlive())
		}
		title := chat.AgentTreeTitle(head.Mode, head.BoostKind, head.Title, c.Locale())
		var badge string
		if head.Mode == chat.AgentTreeModeBoost {
			badge = locales.AgentTreeBoostCodingBadge()
			if head.BoostKind == chat.BoostKindInvestigate {
				badge = locales.AgentTreeBoostInvestigateBadge()
			}
		}
		var subtitle string
		if !head.Loaded || head.Mode == chat.AgentTreeModeBoost || head.HasSetback() {
			subtitle = head.Subtitle(c.Locale())
		}
		widget.HeaderSubtitleBadge(title, subtitle, badge, widget.StatusRunning, func() { a.back(p) }, nil)
		widget.PageColumn().Style(style.NoShrink(true)).Children(func() {
			widget.TabBar(v.tab, []widget.TabItem{
				{Key: "overview", Label: locales.AgentTreeTabOverview(max(head.TotalNodes, len(head.Nodes)))},
				{Key: "messages", Label: locales.AgentTreeTabMessages(max(b.TotalMessages, len(b.Messages)))},
			}, func(i int) { v.tab = i })
		})
	})
	ui.DynamicOn(viewstate.Bind(func() int { return v.tab }), func(tab int) {
		if tab == agentTreeTabMessages {
			a.agentTreeMessagesBody(p, v, board)
		} else {
			a.agentTreeOverviewBody(p, v, board)
		}
	})
}

func agentTreeBoardNotices(v *agentTreeView, board chat.AgentTreeBoard) {
	c := ui.Current()
	if v.watchFailed != "" {
		boardNoticeBox(locales.AgentTreeWatchFailed(v.watchFailed), widget.Failure)
	}
	if notice := board.ReadNotice(c.Locale()); notice != "" {
		boardNoticeBox(notice, widget.Failure)
	}
}

func (a *Page) agentTreeOverviewBody(p *chatPane, v *agentTreeView, current func() chat.AgentTreeBoard) {
	widget.Body("agent-tree/overview", func() {
		type overview struct {
			board   int
			models  uint64
			prompts uint64
			failed  string
		}
		chatBranch(func() overview { return overview{current().Rev, p.revs.Composer, p.revs.Prompts, v.watchFailed} }, func() {
			board := current()
			agentTreeBoardNotices(v, board)
			a.agentTreeApprovalsCard(p, board)
			if !board.Loaded && v.watchFailed == "" {
				boardLoadingGroup()
				return
			}
			a.agentTreeAlertsCard(p, board)
			if len(board.Pipelines) > 0 {
				extra, extraFirst := board.PartitionUnpipelined()
				if len(extra) > 0 && extraFirst {
					a.agentTreeNodesCard(p, extra, false)
					a.agentTreePipelines(p, board, true)
					return
				}
				a.agentTreePipelines(p, board, len(extra) == 0)
				if len(extra) > 0 {
					a.agentTreeNodesCard(p, extra, true)
				}
				return
			}
			a.agentTreeNodesCard(p, board.Nodes, false)
		})
	})
}

func (a *Page) agentTreeAlertsCard(p *chatPane, board chat.AgentTreeBoard) {
	c := ui.Current()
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
	boardAlertsCard("tree-alert/", items, func(nodeID string) { a.openSubagent(p, nodeID) })
}

func (a *Page) agentTreeApprovalsCard(p *chatPane, board chat.AgentTreeBoard) {
	prompts := boardRelevantPrompts(p.state.EffectivePrompts(), board)
	if len(prompts) == 0 {
		return
	}
	c := ui.Current()
	k := widget.Of()
	lang := c.Locale()
	nodeLabel := make(map[string]string, len(board.Nodes))
	for _, n := range board.Nodes {
		if n.ID != "" {
			nodeLabel[n.ID] = n.DisplayTitle()
		}
	}
	widget.Group(locales.AgentTreeApprovalsGroup(len(prompts)), "", func(l *widget.List) {
		for _, pr := range prompts {
			pr := pr
			agent := cmp.Or(nodeLabel[pr.AgentID], pr.DelegatedTitle, pr.AgentLabelIn(lang))
			title := cmp.Or(pr.TitleIn(lang), pr.ToolName, pr.NoticeIn(lang))
			if agent != "" && title != "" && !strings.HasPrefix(title, agent) {
				title = agent + " · " + title
			} else if title == "" {
				title = agent
			}
			summary := pr.NoticeIn(lang)
			if summary == title {
				summary = ""
			}
			l.CustomRow("approval/"+pr.RequestID, title, 0, nil, func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					ui.Text(title).Style(style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text))
					delegatedScopeRow(pr, [4]float32{0, 0, 0, 0})
					if summary != "" {
						ui.Text(summary).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
					}
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						a.agentTreeApprovalActions(p, pr)
					})
				})
			})
		}
	})
}

func (a *Page) agentTreeApprovalActions(p *chatPane, pr prompt.Prompt) {
	inlinePerm := pr.Kind == prompt.KindPermission && !pr.IsPlan && len(pr.Questions) == 0 && !pr.AsksInput
	if !inlinePerm {
		widget.SmallButton(locales.AgentTreeOpenApproval()).OnClick(viewstate.Action(func() {
			a.closePages(p)
		}))
		return
	}
	disabled := viewstate.Bind(func() bool { return p.isAnswering(pr.RequestID) })
	if len(pr.Options) == 0 {
		widget.SmallPrimaryButton(locales.PromptAllow()).Disabled(disabled).OnClick(viewstate.Action(func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyAllow})
		}))
		widget.SmallButton(locales.PromptDeny()).Disabled(disabled).OnClick(viewstate.Action(func() {
			a.answer(p, pr, prompt.Reply{Kind: prompt.ReplyDeny})
		}))
		return
	}
	var allowIdx, rejectIdx []int
	for i, opt := range pr.Options {
		kind := string(opt.Kind)
		if pr.IsDelegated() && prompt.IsAllowAlwaysOptionKind(kind) {
			continue
		}
		if prompt.IsRejectOptionKind(kind) {
			rejectIdx = append(rejectIdx, i)
		} else {
			allowIdx = append(allowIdx, i)
		}
	}
	var picked []int
	if len(rejectIdx) > 0 {
		allowMax := min(2, len(allowIdx))
		picked = append(picked, allowIdx[:allowMax]...)
		rejectMax := min(3-len(picked), len(rejectIdx))
		picked = append(picked, rejectIdx[:rejectMax]...)
	} else {
		picked = append(picked, allowIdx[:min(3, len(allowIdx))]...)
	}
	if len(picked) == 0 {
		widget.SmallButton(locales.AgentTreeOpenApproval()).OnClick(viewstate.Action(func() {
			a.closePages(p)
		}))
		return
	}
	for i, idx := range picked {
		opt := pr.Options[idx]
		kind := string(opt.Kind)
		isReject := prompt.IsRejectOptionKind(kind)
		optID := strings.TrimSpace(opt.OptionID)
		var reply prompt.Reply
		switch {
		case optID != "":
			reply = dynamicOptionReply(optID, kind, nil)
		case isReject:
			reply = prompt.Reply{Kind: prompt.ReplyDeny}
		case prompt.IsAllowAlwaysOptionKind(kind):
			reply = prompt.Reply{Kind: prompt.ReplyAllowAlways}
		default:
			reply = prompt.Reply{Kind: prompt.ReplyAllow}
		}
		label := cmp.Or(strings.TrimSpace(opt.Name), optID)
		run := viewstate.Action(func() {
			a.answer(p, pr, reply)
		})
		if i == 0 && !isReject {
			widget.SmallPrimaryButton(label).Disabled(disabled).OnClick(run)
		} else {
			widget.SmallButton(label).Disabled(disabled).OnClick(run)
		}
	}
}

func boardRelevantPrompts(all []prompt.Prompt, board chat.AgentTreeBoard) []prompt.Prompt {
	if len(all) == 0 {
		return nil
	}
	if board.Mode == chat.AgentTreeModeBoost {
		return all
	}
	nodeIDs := make(map[string]bool, len(board.Nodes))
	for _, n := range board.Nodes {
		if n.ID != "" {
			nodeIDs[n.ID] = true
		}
		if n.SessionID != "" {
			nodeIDs[n.SessionID] = true
		}
	}
	var out []prompt.Prompt
	for _, pr := range all {
		if (pr.AgentID != "" && nodeIDs[pr.AgentID]) || (pr.DelegatedSession != "" && nodeIDs[pr.DelegatedSession]) {
			out = append(out, pr)
		}
	}
	return out
}

func (a *Page) agentTreePipelines(p *chatPane, board chat.AgentTreeBoard, showFooter bool) {
	c := ui.Current()
	lang := c.Locale()
	for pi, pl := range board.Pipelines {
		lastPipeline := showFooter && pi == len(board.Pipelines)-1
		coordFooter := ""
		if lastPipeline && len(pl.Rounds) == 0 {
			coordFooter = locales.AgentTreeNodesFooter()
		}
		coordTitle := locales.AgentTreeCoordinatorGroup()
		if len(board.Pipelines) > 1 && pl.Title != "" {
			coordTitle += " · " + pl.Title
		}
		if tok := chat.FormatAgentTokens(pl.Tokens, lang); tok != "" {
			coordTitle += " · " + tok
		}
		widget.Group(coordTitle, coordFooter, func(l *widget.List) {
			a.agentTreeNodeRow(l, p, pl.Coordinator, "", 0)
		})
		stageBaseDepth := pl.Coordinator.Depth + 1
		for ri, round := range pl.Rounds {
			footer := ""
			if lastPipeline && ri == len(pl.Rounds)-1 {
				footer = locales.AgentTreeNodesFooter()
			}
			roundTitle := clientlocales.In(lang).AgentTreeRoundLabel(round.Index)
			if tok := chat.FormatAgentTokens(round.Tokens, lang); tok != "" {
				roundTitle += " · " + tok
			}
			widget.Group(roundTitle, footer, func(l *widget.List) {
				for _, stage := range round.Stages {
					extraDepth := max(stage.Depth-stageBaseDepth, 0)
					stageLabel := ""
					if extraDepth == 0 {
						stageLabel = chat.AgentTreeStageLabel(stage.StageKind, pl.Kind, lang)
					}
					indent := float32(min(extraDepth, 4)) * 24
					a.agentTreeNodeRow(l, p, stage, stageLabel, indent)
				}
			})
		}
	}
}

func (a *Page) agentTreeNodesCard(p *chatPane, nodes []chat.AgentTreeBoardNode, showFooter bool) {
	if len(nodes) == 0 {
		widget.Group(locales.AgentTreeNodesGroup(), "", func(l *widget.List) { l.Message(locales.AgentTreeNodesEmpty()) })
		return
	}
	active, waiting, ended := 0, 0, 0
	for _, n := range nodes {
		if !n.BranchActive {
			ended++
			continue
		}
		if n.State.Ongoing() {
			active++
		}
		if n.State == chat.AgentStateWaiting {
			waiting++
		}
	}
	lang := ui.Current().Locale()
	ui.Column().Style(style.Width(style.Fill), style.Padding(12, 24, 16, 24)).Children(func() {
		for _, live := range []bool{true, false} {
			if live {
				if ended == len(nodes) {
					agentGroupHeading(true, 0, 0)
					agentEmptyActiveNote()
					continue
				}
				agentGroupHeading(true, max(1, active), waiting)
			} else {
				if ended == 0 {
					continue
				}
				ui.Box().Style(style.Height(20))
				agentGroupHeading(false, ended, 0)
			}
			var group []chat.AgentTreeBoardNode
			var specs []agentGroupedTrailingSpec
			var statuses []string
			for _, n := range nodes {
				if n.BranchActive == live {
					spec, status := agentNodeGroupedSpec(n, lang)
					group, specs, statuses = append(group, n), append(specs, spec), append(statuses, status)
				}
			}
			now := a.agentGroupClock(live, specs)
			ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				for i, n := range group {
					key := cmp.Or(n.ID, n.Label, n.Role, n.TypeName)
					primary, tag, secondary := n.TitleParts("")
					depth := min(max(n.Depth-1, 0), 4)
					var open func()
					if n.ID != "" {
						open = func() { a.openSubagent(p, n.ID) }
					}
					agentGroupRow("node/"+key, primary, statuses[i], key, float32(depth)*24, open, nil, func() {
						a.agentTreeNodeLeft(p, n, primary, tag, secondary)
						agentGroupedTrailing(specs[i], now)
					})
				}
			})
		}
		if showFooter {
			widget.Footnote(locales.AgentTreeNodesFooter()).Style(style.Padding(8))
		}
	})
}

func (a *Page) agentTreeNodeRow(l *widget.List, p *chatPane, n chat.AgentTreeBoardNode, stageLabel string, indent float32) {
	nodeID := strings.TrimSpace(n.ID)
	primary, tag, secondary := n.TitleParts(stageLabel)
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
			leftOffset := float32(16)
			if onClick != nil {
				leftOffset = 12
			}
			agentTreeIndentConnector(leftOffset, indent)
			ui.Row().Style(style.Padding(0, 0, 0, indent), style.Gap(16), style.Align(style.Center), style.Grow(1), style.MinWidth(0)).Children(func() {
				agentAvatar(nodeID, 24)
				a.agentTreeNodeLeft(p, n, primary, tag, secondary)
			})
		} else {
			agentAvatar(nodeID, 24)
			a.agentTreeNodeLeft(p, n, primary, tag, secondary)
		}
		a.agentTreeNodeRight(n, nodeID != "")
	})
}

// agentTreeIndentConnector 在子代理缩进槽内绘制轻盈的 1px L 形树形连接线，直观呈现父子层级而不挤压行内布局。
func agentTreeIndentConnector(leftOffset, indent float32) {
	if indent <= 0 {
		return
	}
	k := widget.Of()
	ui.Box().Style(style.Position(style.Absolute), style.Left(leftOffset), style.Top(0), style.Bottom(0), style.Width(indent)).AccessHidden(true).
		Draw(func(p *ui.Painter, r ui.Rect) {
			x := r.X + r.W - 14
			midY := r.Y + min(r.H/2, 20)
			line := k.Divider
			p.Fill(ui.Rect{X: x, Y: r.Y, W: 1, H: max(0, midY-r.Y)}, line, 0)
			p.Fill(ui.Rect{X: x, Y: midY, W: max(0, r.X+r.W-x-4), H: 1}, line, 0)
		})
}

func worktreeTextColor(k *widget.Colors, wt *sessionproto.AgentTreeWorktree) style.Color {
	if wt == nil {
		return k.Secondary
	}
	if wt.Status == sessionproto.WorktreeStatusCleaned {
		return k.Tertiary
	}
	if wt.Status == sessionproto.WorktreeStatusPreserved || wt.Dirty || wt.ChangedFiles > 0 {
		return widget.StatusTextColor(k, widget.StatusWarning)
	}
	return k.Secondary
}

func worktreeSummaryRow(label string, wt *sessionproto.AgentTreeWorktree, fullPath string) {
	k := widget.Of()
	color := worktreeTextColor(k, wt)
	tip := label
	if fullPath != "" && !strings.Contains(label, fullPath) {
		tip = label + "\n" + fullPath
	}
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.MinWidth(0)).Tooltip(tip).Children(func() {
		ui.Icon(widget.IconBranch).Style(style.Width(12), style.Height(12), style.TextColor(color), style.NoShrink(true))
		ui.Text(label).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(color), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
	})
}

func (a *Page) agentTreeNodeLeft(p *chatPane, n chat.AgentTreeBoardNode, primary, tag, secondary string) {
	c := ui.Current()
	k := widget.Of()
	lang := c.Locale()
	nameColor := k.Text
	if n.State.Interrupted() {
		nameColor = k.EndedText
	}
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			if tag != "" {
				widget.Tag(tag, agentTreeStageTagTone(n))
			}
			ui.Text(primary).Style(style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(nameColor), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			if secondary != "" {
				ui.Text(secondary).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1))
			}
		})
		if detail := tasks.SingleLine(n.DetailTextIn(lang)); detail != "" {
			ui.Text(detail).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
		}
		var wtPath string
		if n.Worktree != nil {
			wtPath = strings.TrimSpace(n.Worktree.Path)
		}
		if wtLabel := n.WorktreeLabelIn(lang); wtLabel != "" {
			worktreeSummaryRow(wtLabel, n.Worktree, wtPath)
		} else if wtPath != "" {
			worktreeSummaryRow(wtPath, n.Worktree, wtPath)
		}
		if meta := n.MetaLine(a.subagentModelText(p, n.Harness, n.Model, n.Effort, lang), lang); meta != "" {
			ui.Text(meta).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"))
		}
	})
}

func agentNodeStatusAndTone(n chat.AgentTreeBoardNode, lang string) (status string, tone widget.StatusTone) {
	return n.DisplayStatusText(lang), agentTreeStatusTone(n.Tone())
}

func agentNodeGroupedSpec(n chat.AgentTreeBoardNode, lang string) (agentGroupedTrailingSpec, string) {
	status, tone := agentNodeStatusAndTone(n, lang)
	ended := int64(0)
	if !n.BranchActive {
		ended = cmp.Or(n.UpdatedAt, n.TranscriptMtime)
	}
	return agentGroupedTrailingSpec{
		status:    n.GroupStatusText(n.BranchActive, lang),
		tone:      tone,
		liveTimer: n.State.Ongoing(),
		started:   n.StartedAt,
		ended:     ended,
	}, status
}

func (a *Page) agentTreeNodeRight(n chat.AgentTreeBoardNode, clickable bool) {
	k := widget.Of()
	lang := ui.Current().Locale()
	status, tone := agentNodeStatusAndTone(n, lang)
	live := n.State.Ongoing() && n.StartedAt > 0
	if status == "" && !live && !clickable {
		return
	}
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		if status != "" {
			widget.NumericMeta(status, widget.StatusTextColor(k, tone))
		}
		if live {
			now := a.agentClock(time.Second)
			widget.NumericMeta(func() string {
				return tasks.FormatElapsedIn(lang, max(now().UnixMilli()-n.StartedAt, 0))
			}, k.Secondary)
		}
		if clickable {
			ui.Icon(widget.IconForward).Style(style.Width(16), style.Height(16), style.TextColor(k.Tertiary), style.NoShrink(true))
		}
	})
}

func agentTreeStageTagTone(n chat.AgentTreeBoardNode) widget.StatusTone {
	if n.State == chat.AgentStateRunning {
		return widget.StatusRunning
	}
	return widget.StatusNeutral
}

func (a *Page) agentTreeMessagesBody(p *chatPane, v *agentTreeView, board func() chat.AgentTreeBoard) {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		widget.PageColumn().Style(style.NoShrink(true)).Children(func() {
			type filters struct {
				board        int
				node, failed string
				follow       bool
			}
			chatBranch(func() filters { return filters{board().Rev, v.filterNode, v.watchFailed, v.followLatest} }, func() {
				b := board()
				agentTreeBoardNotices(v, b)
				agentTreeFilterBar(v, b)
			})
		})
		ui.DynamicOn(viewstate.Bind(func() bool { return board().Loaded || v.watchFailed != "" }), func(ready bool) {
			if ready {
				a.agentTreeMessagesStream(p, v, board)
			} else {
				widget.Body("agent-tree/msg-loading", boardLoadingGroup)
			}
		})
	})
}

func agentTreeFilterBar(v *agentTreeView, board chat.AgentTreeBoard) {
	c := ui.Current()
	ui.Column().Style(style.Width(style.Fill), style.Padding(10, 16, 6, 16), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				widget.FilterChip(locales.SwarmFilterAll(), v.filterNode == "").Key("tree-chip/all").
					OnClick(viewstate.Action(func() { v.filterNode = "" }))
				for _, ch := range v.filterChoices(board, c.Locale()) {
					nodeID := ch.ID
					widget.FilterChip(ch.Label, v.filterNode == nodeID).Key("tree-chip/" + nodeID).
						OnClick(viewstate.Action(func() { v.filterNode = nodeID }))
				}
			})
			boardFollowLatestSwitch(&v.followLatest, v.setFollowLatest)
		})
	})
}

func (v *agentTreeView) setFollowLatest(on bool) {
	v.followLatest = on
	if v.msgList != nil && on {
		v.msgList.ScrollToEnd()
	}
}

func (v *agentTreeView) filterChoices(board chat.AgentTreeBoard, lang string) []chat.AgentTreeFilterChoice {
	if board.Rev > 0 && v.cachedChoicesRev == board.Rev && v.cachedChoicesLang == lang {
		return v.cachedChoices
	}
	choices := board.FilterChoices(lang)
	if board.Rev > 0 {
		v.cachedChoicesRev = board.Rev
		v.cachedChoicesLang = lang
		v.cachedChoices = choices
	}
	return choices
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

type treeMessageRow struct {
	msg  chat.AgentTreeBoardMessage
	key  string
	last bool
}

func (a *Page) agentTreeMessagesStream(p *chatPane, v *agentTreeView, board func() chat.AgentTreeBoard) {
	type filter struct {
		rev  int
		node string
	}
	input := ui.NewMemo(viewstate.Bind(func() filter { return filter{board().Rev, v.filterNode} }))
	rows := ui.NewMemoFunc(func() []treeMessageRow {
		input.Get()
		msgs := v.filteredMessages(board())
		out := make([]treeMessageRow, len(msgs))
		for i, m := range msgs {
			out[i] = treeMessageRow{msg: m, key: agentTreeMsgKey(m, i), last: i == len(msgs)-1}
		}
		return out
	}, nil)
	list := ui.List(rows, func(r treeMessageRow) string { return r.key }, func(r treeMessageRow, place ui.ListRow) {
		widget.PageColumn().Children(func() {
			ui.DynamicOn(viewstate.Bind(func() expandedTreeMsg {
				if x := v.expanded[r.key]; x != nil {
					return *x
				}
				return expandedTreeMsg{}
			}), func(expandedTreeMsg) {
				i := place.Index()
				a.agentTreeMessageSegment(p, v, r.msg, i, i == 0, r.last)
			})
		})
	})
	list.Key("agent-tree/messages")
	list.Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 0, 24, 0)).Label(locales.AgentTreeMessagesListLabel())
	v.msgList = list
	ui.OnCleanup(func() {
		if v.msgList == list {
			v.msgList = nil
		}
	})
	// 最新消息可能挤掉窗口中最早的一条，行数不变也要跟到新末尾。
	ui.WatchFunc(rows.Get, func(_, _ []treeMessageRow) {
		if v.followLatest {
			list.ScrollToEnd()
		}
	}, nil)
	ui.Watch(list.AtEnd, func(end, was bool) {
		if was && !end && v.followLatest {
			v.followLatest = false
			viewstate.Refresh()
		}
	})
	list.Children(func() {
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			widget.PageColumn().Children(func() {
				emptyText := locales.AgentTreeMessagesEmpty()
				if v.filterNode != "" {
					emptyText = locales.AgentTreeMessagesFilteredEmpty()
				}
				widget.Group("", "", func(l *widget.List) { l.Message(emptyText) })
			})
		})
	})
	ui.Show(viewstate.Bind(func() bool { return len(rows.Get()) > 0 && !v.followLatest && !list.AtEnd() }), func() {
		boardBackToLatestOverlay(locales.BoardBackToLatest(), func() { v.setFollowLatest(true) })
	})
}

func agentTreeMsgKey(m chat.AgentTreeBoardMessage, row int) string {
	if id := strings.TrimSpace(m.ID); id != "" {
		return id
	}
	return m.NodeID + ":" + m.Time + ":" + m.FromID + ":" + m.ToID + ":" + strconv.Itoa(row)
}

func agentTreeMsgKindTone(kind string) widget.StatusTone {
	return agentTreeStatusTone(chat.AgentTreeMessageTone(kind))
}

func (a *Page) agentTreeMessageSegment(p *chatPane, v *agentTreeView, m chat.AgentTreeBoardMessage, row int, first, last bool) {
	k := widget.Of()
	key := agentTreeMsgKey(m, row)
	boardMessageSegment(key, k.Card, first, last, func() {
		agentTreeMessageHeader(m)
		if title := strings.TrimSpace(m.Title); title != "" {
			ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.Width(style.Fill))
		}
		a.agentTreeMessageBody(p, v, m, key)
	})
}

func agentTreeMessageHeader(m chat.AgentTreeBoardMessage) {
	c := ui.Current()
	k := widget.Of()
	lang := c.Locale()
	kindText := chat.AgentTreeMessageKindText(m.Kind, lang)
	from := cmp.Or(strings.TrimSpace(m.FromLabel), strings.TrimSpace(m.FromID))
	to := cmp.Or(strings.TrimSpace(m.ToLabel), strings.TrimSpace(m.ToID))
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			widget.Tag(kindText, agentTreeMsgKindTone(m.Kind))
			if from != "" {
				ui.Text(from).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true))
			}
			if to != "" {
				ui.Text("→ "+to).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
			}
		})
		if t := strings.TrimSpace(m.ShortTime); t != "" {
			widget.NumericMeta(t, k.Tertiary)
		}
	})
}

func (a *Page) agentTreeMessageBody(p *chatPane, v *agentTreeView, m chat.AgentTreeBoardMessage, key string) {
	k := widget.Of()
	exp := v.expanded[key]
	body := m.Preview
	if exp != nil && exp.open && exp.loaded {
		body = exp.content
	}
	if body != "" {
		ui.Box().Style(style.Width(style.Fill)).Selectable().Children(func() {
			ui.Text(body).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.5), style.TextColor(k.Text), style.Width(style.Fill))
		})
	}
	if exp != nil && exp.open && exp.loaded && exp.truncated {
		ui.Text(locales.AgentTreeTruncatedNote()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.Width(style.Fill))
	}
	if exp != nil && exp.open && exp.err != nil {
		widget.Notice(locales.AgentTreeLoadFullFailed(clientlocales.ErrorText(exp.err)), widget.Failure)
	}
	if !m.Truncated {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Padding(2, 0, 0, 0), style.Align(style.Center)).Children(func() {
		switch {
		case exp != nil && exp.open && exp.loading:
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
				ui.Text(locales.AgentTreeLoadingFull()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
			})
		case exp != nil && exp.open && exp.loaded:
			widget.SmallButton(locales.AgentTreeCollapseFull()).Key("collapse/" + key).OnClick(viewstate.Action(func() {
				exp.open = false
			}))
		default:
			widget.SmallButton(locales.AgentTreeExpandFull()).Key("expand/" + key).OnClick(viewstate.Action(func() {
				a.toggleExpandTreeMessage(p, v, m, key)
			}))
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
