package chat

import (
	"cmp"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/locales"
)

// TurnActivityKind 描述当前轮次被哪类活动占用（为什么处于 Busy、为什么新消息进入排队）。
type TurnActivityKind string

const (
	TurnIdle       TurnActivityKind = ""
	TurnPrompt     TurnActivityKind = "prompt"
	TurnSystem     TurnActivityKind = "system"
	TurnTool       TurnActivityKind = "tool"
	TurnThinking   TurnActivityKind = "thinking"
	TurnSubagent   TurnActivityKind = "subagent"
	TurnBackground TurnActivityKind = "background"
	TurnStreaming  TurnActivityKind = "streaming"
	TurnWaiting    TurnActivityKind = "waiting"
)

// TurnActivityTarget 是点击底部运行状态条时应跳转到的目标视图。
type TurnActivityTarget string

const (
	TurnTargetNone      TurnActivityTarget = ""
	TurnTargetWork      TurnActivityTarget = "work"
	TurnTargetAgentTree TurnActivityTarget = "agent_tree"
	TurnTargetSwarm     TurnActivityTarget = "swarm"
	TurnTargetTasks     TurnActivityTarget = "tasks"
)

// TurnActivity 是跨端共用的当前轮次占用原因摘要（桌面版直接读取，手机版经 hub/mobile 下发）。
type TurnActivity struct {
	Kind      TurnActivityKind   `json:"kind,omitempty"`
	Text      string             `json:"text,omitempty"`
	QueueNote string             `json:"queue_note,omitempty"`
	StartedAt int64              `json:"started_at,omitempty"`
	WorkRow   int                `json:"work_row"`
	Target    TurnActivityTarget `json:"target,omitempty"`
}

// Prominent 报告此状态是否需要以高亮条带强调（非普通流式出字或短暂等待首字）。
func (a TurnActivity) Prominent() bool {
	switch a.Kind {
	case TurnPrompt, TurnSystem, TurnTool, TurnThinking, TurnSubagent, TurnBackground:
		return true
	}
	return false
}

// TurnActivity 基于对话状态与条目列表，按优先级算出当前轮次正在被什么占用。
func (s State) TurnActivity(list []items.Item, locale string) TurnActivity {
	if !s.Busy {
		return TurnActivity{WorkRow: -1}
	}
	msgs := locales.In(locale)
	if len(s.Prompts) > 0 {
		text := cmp.Or(s.StatusIn(locale), msgs.TurnActivityWaitingPrompt())
		return TurnActivity{
			Kind:      TurnPrompt,
			Text:      text,
			QueueNote: msgs.TurnQueueWaitPrompt(),
			WorkRow:   -1,
		}
	}
	if status := strings.TrimSpace(s.StatusIn(locale)); status != "" {
		return TurnActivity{
			Kind:      TurnSystem,
			Text:      status,
			QueueNote: msgs.TurnQueueWaitSystem(),
			WorkRow:   -1,
		}
	}
	if act, ok := activeListTurnActivity(list, locale, msgs); ok {
		return act
	}
	if act, ok := waitingBackgroundTurnActivity(s, locale, msgs); ok {
		return act
	}
	return TurnActivity{
		Kind:      TurnWaiting,
		Text:      msgs.TurnActivityWaitingModel(),
		QueueNote: msgs.TurnQueueWaitReply(),
		WorkRow:   -1,
	}
}

func activeListTurnActivity(list []items.Item, locale string, msgs locales.Messages) (TurnActivity, bool) {
	if len(list) == 0 {
		return TurnActivity{}, false
	}
	last := list[len(list)-1]
	if (last.Kind == items.Answer || last.Kind == items.Thought) && last.Streaming && strings.TrimSpace(last.Text) != "" {
		return TurnActivity{
			Kind:      TurnStreaming,
			Text:      msgs.TurnActivityReplying(),
			QueueNote: msgs.TurnQueueWaitReply(),
			WorkRow:   -1,
		}, true
	}
	// 从末尾往前找当前仍在进行中的工作组：末尾可能是刚创建的空流式回答占位块。
	for i := len(list) - 1; i >= 0; i-- {
		it := list[i]
		if (it.Kind == items.Answer || it.Kind == items.Thought) && it.Streaming && strings.TrimSpace(it.Text) == "" {
			continue
		}
		if it.Kind != items.Work {
			return TurnActivity{}, false
		}
		running, tools := lastRunningStep(it.Steps)
		if running == nil {
			return TurnActivity{}, false
		}
		if running.Kind == items.Tool {
			title := cmp.Or(tasks.SingleLine(running.TitleSaid(locale)), running.Name)
			qNote := msgs.TurnQueueWaitStep()
			if running.Icon == "terminal" {
				qNote = msgs.TurnQueueWaitCommand()
			}
			return TurnActivity{
				Kind:      TurnTool,
				Text:      msgs.TurnActivityRunningStep(tools, title),
				QueueNote: qNote,
				StartedAt: running.StartedAt,
				WorkRow:   i,
				Target:    TurnTargetWork,
			}, true
		}
		return TurnActivity{
			Kind:      TurnThinking,
			Text:      msgs.TurnActivityThinking(),
			QueueNote: msgs.TurnQueueWaitThinking(),
			StartedAt: running.StartedAt,
			WorkRow:   i,
			Target:    TurnTargetWork,
		}, true
	}
	return TurnActivity{}, false
}

func lastRunningStep(steps []items.Step) (running *items.Step, toolCount int) {
	for i := range steps {
		if steps[i].Kind == items.Tool {
			toolCount++
		}
		if steps[i].Running() {
			running = &steps[i]
		}
	}
	return running, toolCount
}

func waitingBackgroundTurnActivity(s State, locale string, msgs locales.Messages) (TurnActivity, bool) {
	if HasNonSwarmAgentTree(s.AgentTree, s.Swarm) && s.AgentTree.ActiveCount > 0 {
		detail := AgentTreeActiveDetail(s.AgentTree)
		text := msgs.TurnActivityWaitingSubagentPlain()
		if detail != "" {
			text = msgs.TurnActivityWaitingSubagent(detail)
		}
		return TurnActivity{
			Kind:      TurnSubagent,
			Text:      text,
			QueueNote: msgs.TurnQueueWaitSubagent(),
			StartedAt: runningTaskStart(s.Tasks, tasks.KindAgent),
			WorkRow:   -1,
			Target:    TurnTargetAgentTree,
		}, true
	}
	if s.Swarm != nil && s.Swarm.WorkingCount > 0 {
		detail := workingSwarmSummary(s.Swarm)
		text := msgs.TurnActivityWaitingSubagentPlain()
		if detail != "" {
			text = msgs.TurnActivityWaitingSwarm(detail)
		}
		return TurnActivity{
			Kind:      TurnSubagent,
			Text:      text,
			QueueNote: msgs.TurnQueueWaitSwarm(),
			StartedAt: runningTaskStart(s.Tasks, tasks.KindAgent),
			WorkRow:   -1,
			Target:    TurnTargetSwarm,
		}, true
	}
	if t, ok := firstRunningTask(s.Tasks, tasks.KindCommand, tasks.KindMonitor); ok {
		return TurnActivity{
			Kind:      TurnBackground,
			Text:      msgs.TurnActivityWaitingCommand(taskDetailLine(t)),
			QueueNote: msgs.TurnQueueWaitBackground(),
			StartedAt: t.StartedAt,
			WorkRow:   -1,
			Target:    TurnTargetTasks,
		}, true
	}
	if t, ok := firstRunningTask(s.Tasks, tasks.KindAgent); ok {
		detail := taskDetailLine(t)
		text := msgs.TurnActivityWaitingSubagentPlain()
		if detail != "" {
			text = msgs.TurnActivityWaitingSubagent(detail)
		}
		return TurnActivity{
			Kind:      TurnSubagent,
			Text:      text,
			QueueNote: msgs.TurnQueueWaitSubagent(),
			StartedAt: t.StartedAt,
			WorkRow:   -1,
			Target:    TurnTargetTasks,
		}, true
	}
	if t, ok := firstRunningTask(s.Tasks); ok {
		return TurnActivity{
			Kind:      TurnBackground,
			Text:      msgs.TurnActivityWaitingTask(taskDetailLine(t)),
			QueueNote: msgs.TurnQueueWaitTask(),
			StartedAt: t.StartedAt,
			WorkRow:   -1,
			Target:    TurnTargetTasks,
		}, true
	}
	return TurnActivity{}, false
}

func firstRunningTask(list []tasks.Task, kinds ...tasks.Kind) (tasks.Task, bool) {
	for _, t := range list {
		if !t.Running() {
			continue
		}
		if len(kinds) == 0 {
			return t, true
		}
		for _, k := range kinds {
			if t.Kind == k {
				return t, true
			}
		}
	}
	return tasks.Task{}, false
}

func runningTaskStart(list []tasks.Task, kind tasks.Kind) int64 {
	var earliest int64
	for _, t := range list {
		if !t.Running() || t.Kind != kind || t.StartedAt <= 0 {
			continue
		}
		if earliest == 0 || t.StartedAt < earliest {
			earliest = t.StartedAt
		}
	}
	return earliest
}

func taskDetailLine(t tasks.Task) string {
	title := tasks.SingleLine(cmp.Or(t.Description, t.Command, t.ID))
	if prog := tasks.SingleLine(t.Progress); prog != "" && prog != title {
		if title == "" {
			return prog
		}
		return title + " · " + prog
	}
	return title
}

func workingSwarmSummary(s *coreapi.SwarmState) string {
	if s == nil {
		return ""
	}
	var names []string
	for _, m := range s.Members {
		if strings.EqualFold(m.Status, "working") {
			if name := tasks.SingleLine(m.Name); name != "" {
				names = append(names, name)
			}
		}
	}
	if len(names) > 0 {
		return strings.Join(names[:min(len(names), 2)], "、")
	}
	return tasks.SingleLine(s.Title)
}
