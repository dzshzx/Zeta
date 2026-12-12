package chatpage

import (
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
)

// 后台任务页上的说法（同手机版 TaskLabels.kt）。

// taskKind 是任务的种类：后台命令、监视器、子代理（带类型），别的用 Claude Code 报的类型。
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

// taskPageTitle 是详情页的标题：只说种类，子代理的类型另起一行，免得被截断。
func taskPageTitle(t tasks.Task) string {
	if t.Kind == tasks.KindAgent {
		return locales.TasksKindAgent()
	}
	return tasks.SingleLine(taskKind(t))
}

// taskTitle 是一行标题：优先压平后的任务说明，没有说明就取命令首行非空白文字，都没有时说种类。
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

// taskState 是任务状态的说法和颜色档位（子代理页照它说，见 subagentState）。stopping：正在停止。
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

// taskSummary 是列表里的说明行：「后台命令 · 已运行 2 分 05 秒」「子代理 · 已完成 · 用时 6 秒」。now 是毫秒。
func taskSummary(t tasks.Task, now int64) string {
	elapsed := tasks.FormatElapsedIn(i18n.Locale(), t.ElapsedMs(now))
	switch {
	case t.Stopping:
		return locales.TasksSummaryStopping(taskKind(t), elapsed)
	case t.Running():
		return locales.TasksSummaryRunning(taskKind(t), elapsed)
	}
	state, _ := taskState(t.State, false)
	return locales.TasksSummaryDone(taskKind(t), state, elapsed)
}

// outputHeader 是输出上方的一句：读到多少、是不是只显示了最后一段。
func outputHeader(o tasks.Output) string {
	switch {
	case o.TotalBytes <= 0:
		return locales.TasksOutput()
	case o.Truncated:
		return locales.TasksOutputTail(attach.FormatBytes(o.TotalBytes))
	}
	return locales.TasksOutputSize(attach.FormatBytes(o.TotalBytes))
}

const maxStopSummaryTitleRunes = 80

// stopSummary 是停止确认框里的说明：是哪个任务；子代理停下后 Claude 会接着处理。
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

// conversationState 是后台对话一行的状态（同手机版 TaskLabels.conversation，桌面版没有定时任务，不带它的名字）：
// 等确认、在回答、后台任务在跑，都没有时是快要收起了。
func conversationState(waiting, busy bool, tasks int) string {
	switch {
	case waiting:
		return locales.TasksChatWaiting()
	case busy:
		return locales.TasksChatAnswering()
	case tasks > 0:
		return locales.TasksChatTasks(tasks)
	}
	return locales.TasksChatEnding()
}

// backgroundSummary 是侧栏「后台任务」入口的说明（同手机版 BackgroundTasksEntry 那一行字）：几个后台对话、几个任务在运行，
// 没有在运行的任务时说有几个结束了的；都没有时是空。
func backgroundSummary(conversations, running, finished int) string {
	var parts []string
	if conversations > 0 {
		parts = append(parts, locales.TasksSummaryChats(conversations))
	}
	if running > 0 {
		parts = append(parts, locales.TasksSummaryRunningTasks(running))
	}
	if finished > 0 && running == 0 {
		parts = append(parts, locales.TasksSummaryFinishedTasks(finished))
	}
	return strings.Join(parts, " · ")
}
