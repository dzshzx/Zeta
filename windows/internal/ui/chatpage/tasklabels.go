package chatpage

import (
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
)

// 后台任务页上的说法（同手机版 TaskLabels.kt）。

// taskKind 是任务的种类：后台命令、监视器、子代理（带类型），别的用工具报的类型。
func taskKind(t tasks.Task) string {
	switch t.Kind {
	case tasks.KindCommand:
		return locales.TasksKindCommand()
	case tasks.KindMonitor:
		return locales.TasksKindMonitor()
	case tasks.KindAgent:
		if t.AgentType != "" {
			return locales.TasksKindAgentType(t.AgentType)
		}
		return locales.TasksKindAgent()
	}
	if t.Type != "" {
		return t.Type
	}
	return locales.TasksKindOther()
}

func taskPageTitle(t tasks.Task) string {
	if t.Kind == tasks.KindAgent {
		return locales.TasksKindAgent()
	}
	return tasks.SingleLine(taskKind(t))
}

func taskTitle(t tasks.Task) string {
	if s := tasks.SingleLine(t.Description); s != "" {
		return s
	}
	for line := range strings.Lines(t.Command) {
		if s := tasks.SingleLine(line); s != "" {
			return s
		}
	}
	return tasks.SingleLine(taskKind(t))
}

func taskState(s tasks.State, stopping bool) (string, widget.StatusTone) {
	switch {
	case stopping:
		return locales.TasksStateStopping(), widget.StatusRunning
	case s == tasks.StateRunning:
		return locales.TasksStateRunning(), widget.StatusRunning
	case s == tasks.StateCompleted:
		return locales.TasksStateCompleted(), widget.StatusNeutral
	case s == tasks.StateFailed:
		return locales.TasksStateFailed(), widget.StatusError
	case s == tasks.StateStopped:
		return locales.TasksStateStopped(), widget.StatusDisabled
	}
	return locales.TasksStateEnded(), widget.StatusDisabled
}

func taskSummary(t tasks.Task, now int64) string {
	elapsed := tasks.FormatElapsedIn(i18n.Locale(), t.ElapsedMs(now))
	if t.Running() {
		return locales.TasksSummaryRunning(taskKind(t), elapsed)
	}
	return locales.TasksSummaryDone(taskKind(t), elapsed)
}

func outputHeader(o tasks.Output) string {
	return chatview.OutputHeader(o.TotalBytes, o.Truncated)
}

const maxStopSummaryTitleRunes = 80

// stopSummary 是停止确认框里的说明：是哪个任务；子代理停下后主对话会接着处理。
func stopSummary(t tasks.Task) string {
	title := clipRunes(taskTitle(t), maxStopSummaryTitleRunes)
	if t.Kind == tasks.KindAgent && t.Workflow == nil {
		return locales.TasksStopAgentNote(title)
	}
	return title
}

func clipRunes(s string, limit int) string {
	if len(s) <= limit || utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

func conversationState(waiting, busy bool, tasks int) string {
	switch {
	case waiting:
		if tasks > 0 {
			return locales.TasksChatWaiting() + " · " + locales.TasksChatTasks(tasks)
		}
		return locales.TasksChatWaiting()
	case busy:
		if tasks > 0 {
			return locales.TasksChatAnswering() + " · " + locales.TasksChatTasks(tasks)
		}
		return locales.TasksChatAnswering()
	case tasks > 0:
		return locales.TasksChatTasks(tasks)
	}
	return locales.TasksChatEnding()
}

// activeChatsSummary 是侧栏「进行中」入口的悬停说明：按对话状态拆成待确认、正在回答与运行后台任务三段。
func activeChatsSummary(waiting, answering, background int) string {
	var parts []string
	if waiting > 0 {
		parts = append(parts, locales.ActiveChatsSummaryWaiting(waiting))
	}
	if answering > 0 {
		parts = append(parts, locales.ActiveChatsSummaryAnswering(answering))
	}
	if background > 0 {
		parts = append(parts, locales.ActiveChatsSummaryBackground(background))
	}
	return strings.Join(parts, " · ")
}

func activeTodoSummary(waiting, swarmAlerts, answering, background, unreadFailed, unreadDone int) string {
	var parts []string
	if waiting > 0 {
		parts = append(parts, locales.ActiveChatsSummaryWaiting(waiting))
	}
	if swarmAlerts > 0 {
		parts = append(parts, locales.ActiveChatsSummarySwarm(swarmAlerts))
	}
	if answering > 0 {
		parts = append(parts, locales.ActiveChatsSummaryAnswering(answering))
	}
	if background > 0 {
		parts = append(parts, locales.ActiveChatsSummaryBackground(background))
	}
	if unreadFailed > 0 {
		parts = append(parts, locales.ActiveChatsSummaryUnreadFailed(unreadFailed))
	}
	if unreadDone > 0 {
		parts = append(parts, locales.ActiveChatsSummaryUnreadDone(unreadDone))
	}
	return strings.Join(parts, " · ")
}

func swarmAlertStateLabel(kind string) string {
	switch kind {
	case "stuck":
		return locales.ActiveChatsSwarmStuck()
	case "question":
		return locales.ActiveChatsSwarmQuestion()
	case "quota":
		return locales.ActiveChatsSwarmQuota()
	default:
		return locales.ActiveChatsSwarmError()
	}
}
