package conv

import (
	"cmp"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

// 各会话的忙闲（conv.activity）：会话列表的进行中、等确认、有新回答这些标记用它。只报这个核心里的对话：
// 别的 helper 版本的核心（比如手机和电脑装的版本不同）接着的进程，由那边的核心报。

// Activity 是会话列表里一个会话眼下的样子。
type Activity struct {
	// State：waiting（等用户回应）、answering（这一轮在回答）、background（这一轮答完了，后台任务还在跑）、idle（进程开着、没在干活）；
	// 进程没了时为空
	State string `json:"activity,omitempty"`
	Tasks int    `json:"tasks,omitempty"`
	// TurnEnd 是最后一轮结束的时刻（Unix 毫秒），客户端拿它算「不在眼前时答完了一轮、还没看」；这个核心里还没结束过一轮时为 0
	TurnEnd int64 `json:"turn_end,omitempty"`
	// TurnOutcome 是最后一轮结束的结局（done、stopped、failed、interrupted）；还没结束过一轮时为空
	TurnOutcome string `json:"turn_outcome,omitempty"`
	// TurnPreview 是最后一轮回答（或失败提示）的纯文本开头预览，用于后台完成通知
	TurnPreview string `json:"turn_preview,omitempty"`
	// PendingCount 是本对话及跨工具委派子会话累计待用户确认/回答的请求数。
	PendingCount int `json:"pending_count,omitempty"`
	// PendingSummary 是队首待审批/提问请求的简短单行摘要。
	PendingSummary string `json:"pending_summary,omitempty"`
	// SwarmAlertKind 是协同工作板最高优先级提醒种类（stuck / question / error / quota）。
	SwarmAlertKind string `json:"swarm_alert_kind,omitempty"`
	// SwarmAlertDetail 是协同工作板提醒的简短说明（成员与原因）。
	SwarmAlertDetail string `json:"swarm_alert_detail,omitempty"`
}

func (c *Conversation) activeBackgroundCount() int {
	nonAgent := 0
	boardRunning := 0
	activeAgents := map[string]bool{}

	treeActive := c.agentTree.activeAgentIDs()
	for _, id := range treeActive {
		activeAgents[id] = true
	}
	if c.agentTree.snap != nil && c.proc != nil {
		for _, n := range c.agentTree.snap.Nodes {
			if n.Delegated && n.Status == sessionproto.AgentNodeWaiting && !n.Killed {
				activeAgents[n.ID] = true
			}
		}
	}
	for _, id := range c.swarm.workingAgentIDs() {
		activeAgents[id] = true
	}

	for _, t := range c.tasks.Tasks() {
		if !t.Running() {
			continue
		}
		boardRunning++
		agentID, known := c.resolveKnownAgentID(t)
		if t.Kind == tasks.KindAgent || t.Type == "local_agent" || known {
			// 若该代理在执行树中处于 waiting（等待已计入 activeAgents 的在跑子节点），不重复叠加父协调者
			if len(treeActive) > 0 && c.agentTree.snap != nil {
				if n, ok := c.agentTree.snap.NodeByID(agentID); ok && n.Status == sessionproto.AgentNodeWaiting {
					continue
				}
			}
			if agentID == "" {
				agentID = t.ToolUseID
			}
			if agentID != "" {
				activeAgents[agentID] = true
			} else {
				nonAgent++
			}
		} else {
			nonAgent++
		}
	}
	if extra := c.backgroundTasks - boardRunning; extra > 0 {
		nonAgent += extra
	}
	return nonAgent + len(activeAgents)
}

func (c *Conversation) resolveKnownAgentID(t tasks.Task) (string, bool) {
	if c.isKnownAgentID(t.ID) {
		return t.ID, true
	}
	if t.ToolUseID != "" && c.isKnownAgentID(t.ToolUseID) {
		return t.ToolUseID, true
	}
	return t.ID, false
}

func (c *Conversation) isKnownAgentID(id string) bool {
	if id == "" {
		return false
	}
	if c.agentTree.snap != nil {
		if _, ok := c.agentTree.snap.NodeByID(id); ok {
			return true
		}
	}
	if c.swarm.state != nil {
		for _, m := range c.swarm.state.Members {
			if m.ConversationID == id {
				return true
			}
		}
	}
	return false
}

func (c *Conversation) activity() Activity {
	n := c.activeBackgroundCount()
	pendingCount := len(c.prompts) + len(c.delegatedPrompts)
	pendingSummary := ""
	if p := firstPendingPrompt(c.prompts, c.delegatedPrompts); p != nil {
		pendingSummary = summarizePendingPrompt(p)
	}
	swarmKind, swarmDetail := c.swarmAlertSummary()
	a := Activity{
		Tasks:            n,
		TurnEnd:          c.turnEnd,
		TurnOutcome:      c.turnOutcome,
		TurnPreview:      c.turnPreview,
		PendingCount:     pendingCount,
		PendingSummary:   pendingSummary,
		SwarmAlertKind:   swarmKind,
		SwarmAlertDetail: swarmDetail,
	}
	switch {
	case len(c.prompts) > 0:
		a.State = "waiting"
	case c.busy:
		a.State = "answering"
	case n > 0:
		a.State = "background"
	case c.proc != nil:
		a.State = "idle"
	}
	return a
}

func firstPendingPrompt(primary, delegated []*prompt.Prompt) *prompt.Prompt {
	if len(primary) > 0 {
		return primary[0]
	}
	if len(delegated) > 0 {
		return delegated[0]
	}
	return nil
}

func summarizePendingPrompt(p *prompt.Prompt) string {
	if p == nil {
		return ""
	}
	var body string
	if len(p.Questions) > 0 {
		body = strings.TrimSpace(p.Questions[0].Question)
	}
	if body == "" {
		body = cmp.Or(
			strings.TrimSpace(p.Notice),
			strings.TrimSpace(p.Title),
			strings.TrimSpace(p.ToolName),
			strings.TrimSpace(p.Message),
		)
	}
	prefix := cmp.Or(strings.TrimSpace(p.DelegatedTitle), strings.TrimSpace(p.AgentLabel))
	if prefix != "" && body != "" && !strings.HasPrefix(body, prefix) {
		body = prefix + ": " + body
	} else if body == "" {
		body = prefix
	}
	return clipActivityText(body, 80)
}

func (c *Conversation) swarmAlertSummary() (string, string) {
	priority := func(kind string) int {
		switch kind {
		case "stuck":
			return 3
		case "error":
			return 2
		case "quota":
			return 1
		default:
			return 0
		}
	}
	bestKind, bestDetail, bestPri := "", "", 0
	if c.swarm.snap != nil {
		for _, al := range c.swarm.snap.Alerts {
			if p := priority(al.Kind); p > bestPri {
				bestPri = p
				bestKind = al.Kind
				detail := strings.TrimSpace(al.Detail)
				member := strings.TrimSpace(al.Member)
				switch {
				case member != "" && detail != "":
					bestDetail = clipActivityText(member+": "+detail, 80)
				case detail != "":
					bestDetail = clipActivityText(detail, 80)
				default:
					bestDetail = clipActivityText(member, 80)
				}
			}
		}
	}
	if bestKind == "" && c.swarm.state != nil {
		for _, m := range c.swarm.state.Members {
			if p := priority(m.AlertKind); p > bestPri {
				bestPri = p
				bestKind = m.AlertKind
				bestDetail = clipActivityText(strings.TrimSpace(m.Name), 80)
			}
		}
	}
	if bestKind != "" {
		return bestKind, bestDetail
	}
	hasSwarm := c.swarm.state != nil && len(c.swarm.state.Members) > 0
	if !hasSwarm {
		return "", ""
	}
	for _, list := range [][]*prompt.Prompt{c.prompts, c.delegatedPrompts} {
		for _, p := range list {
			if p != nil && p.AsksInput {
				return "question", summarizePendingPrompt(p)
			}
		}
	}
	if c.swarm.snap != nil {
		for i := len(c.swarm.snap.Messages) - 1; i >= 0; i-- {
			m := c.swarm.snap.Messages[i]
			if m.Control != nil {
				continue
			}
			if m.Kind == "question" {
				text := strings.TrimSpace(m.Text)
				agent := strings.TrimSpace(m.Agent)
				if agent != "" && text != "" {
					return "question", clipActivityText(agent+": "+text, 80)
				}
				return "question", clipActivityText(cmp.Or(text, agent), 80)
			}
			break
		}
	}
	return "", ""
}

func clipActivityText(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes]) + "…"
}

func (c *Conversation) reportActivity() {
	a := c.activity()
	if a == c.reported && c.session == c.reportedSession {
		return
	}
	c.reported, c.reportedSession = a, c.session
	if c.mgr != nil {
		c.mgr.activityChanged(c, c.session, a)
	}
}

type activityMsg struct {
	Type     string              `json:"type"`
	Sessions map[string]Activity `json:"sessions"`
}

func (m *Manager) activityChanged(c *Conversation, session string, a Activity) {
	m.mu.Lock()
	if session == "" || a == (Activity{}) {
		delete(m.activity, c)
	} else {
		m.activity[c] = sessionActivity{session, a}
	}
	m.pushActivityLocked()
	toFire := m.checkIdleWatchesLocked(session, a)
	m.mu.Unlock()
	if len(toFire) > 0 {
		m.fireIdleWatches(toFire)
	}
	// Codex 嵌套 collabAgentToolCall 子线程排水完毕且主轮空闲时，异步核验并触发延迟终态结算（避免 c.loop 内反向阻塞 c.do）
	if c != nil && a.State == "idle" && a.Tasks == 0 {
		m.runBg(func() { m.checkDelegatedBackgroundDrain(c) })
	}
}

type sessionActivity struct {
	session string
	Activity
}

func (m *Manager) pushActivityLocked() {
	if len(m.activityWatchers) == 0 {
		return
	}
	msg := m.activityMsg()
	for client := range m.activityWatchers {
		m.send(client, msg)
	}
}

func (m *Manager) activityMsg() *activityMsg {
	msg := &activityMsg{Type: "conv.activity", Sessions: map[string]Activity{}}
	for _, s := range m.activity {
		msg.Sessions[s.session] = s.Activity
	}
	return msg
}

func (m *Manager) watchActivity(client int, watch bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !watch {
		delete(m.activityWatchers, client)
		return
	}
	m.activityWatchers[client] = true
	m.send(client, m.activityMsg())
}
