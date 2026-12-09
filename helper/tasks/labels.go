package tasks

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// Labels 是一条后台任务在指定语言下用于列表和详情页的全部展示文字。
type Labels struct {
	Kind      string `json:"kind"`
	PageTitle string `json:"page_title"`
	Title     string `json:"title"`
	State     string `json:"state"`
	Elapsed   string `json:"elapsed"`
	Summary   string `json:"summary"`
	StopNote  string `json:"stop_note"`
	Progress  string `json:"progress,omitempty"`
	ToolUses  string `json:"tool_uses,omitempty"`
}

// ParseState 把事件或协议里的状态字符串归一化为 State；killed 映射为 StateStopped，未知值归为 StateEnded。
func ParseState(raw string) State {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "running", "pending", "paused":
		return StateRunning
	case "completed":
		return StateCompleted
	case "failed":
		return StateFailed
	case "stopped", "killed":
		return StateStopped
	default:
		return StateEnded
	}
}

// StateLabelIn 返回任务状态在语言 lang 下的文字；stopping 为真时优先返回「正在停止」。
func StateLabelIn(lang string, state State, stopping bool) string {
	if stopping {
		return locales.M("tasksStopping").In(lang)
	}
	switch ParseState(string(state)) {
	case StateRunning:
		return locales.M("tasksStateRunning").In(lang)
	case StateCompleted:
		return locales.M("tasksStateCompleted").In(lang)
	case StateFailed:
		return locales.M("tasksStateFailed").In(lang)
	case StateStopped:
		return locales.M("tasksStateStopped").In(lang)
	default:
		return locales.M("tasksStateEnded").In(lang)
	}
}

// KindLabelIn 返回任务种类在语言 lang 下的名称：后台命令、监视器、子代理（含类型）或原类型名/兜底。
func (t Task) KindLabelIn(lang string) string {
	switch t.Kind {
	case KindCommand:
		return locales.M("tasksKindCommand").In(lang)
	case KindMonitor:
		return locales.M("tasksKindMonitor").In(lang)
	case KindAgent:
		if strings.TrimSpace(t.AgentType) != "" {
			return locales.M("tasksKindAgentType", "type", t.AgentType).In(lang)
		}
		return locales.M("tasksKindAgent").In(lang)
	}
	if strings.TrimSpace(t.Type) != "" {
		return t.Type
	}
	return locales.M("tasksKindOther").In(lang)
}

// PageTitleIn 返回任务详情页大标题：子代理只显示「子代理」（类型另起一行展示，避免截断），其余同 KindLabelIn。
func (t Task) PageTitleIn(lang string) string {
	if t.Kind == KindAgent {
		return locales.M("tasksKindAgent").In(lang)
	}
	return t.KindLabelIn(lang)
}

// SingleLine 把连续空白和换行压成单个空格并去掉首尾空白，供列表标题、单行条和确认框展示。
func SingleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// TitleIn 返回任务的一行标题：优先压平后的 Description，其次 Command 第一行非空白文字，最后回退到种类名。
func (t Task) TitleIn(lang string) string {
	if s := SingleLine(t.Description); s != "" {
		return s
	}
	if line := SingleLine(firstNonBlankLine(t.Command)); line != "" {
		return line
	}
	return t.KindLabelIn(lang)
}

// DetailLineIn 返回任务的一行「标题 · 进度」摘要（无额外进度或与标题相同时只返回标题）。
func (t Task) DetailLineIn(lang string) string {
	title := t.TitleIn(lang)
	if prog := SingleLine(t.Progress); prog != "" && prog != title {
		return title + " · " + prog
	}
	return title
}

// StateLabelIn 返回任务当前状态在语言 lang 下的文字。
func (t Task) StateLabelIn(lang string) string {
	return StateLabelIn(lang, t.State, t.Stopping)
}

// ElapsedIn 返回任务在时刻 now（毫秒）的已运行/总耗时文字。
func (t Task) ElapsedIn(lang string, now int64) string {
	return FormatElapsedIn(lang, t.ElapsedMs(now))
}

// SummaryIn 返回后台任务列表中的摘要行，如「后台命令 · 已运行 2 分 05 秒」「子代理 · general-purpose · 已完成 · 用时 6 秒」。
func (t Task) SummaryIn(lang string, now int64) string {
	timeText := t.ElapsedIn(lang, now)
	kind := t.KindLabelIn(lang)
	switch {
	case t.Stopping:
		return kind + " · " + locales.M("tasksSummaryStopping", "time", timeText).In(lang)
	case t.Running():
		return kind + " · " + locales.M("tasksSummaryRunning", "time", timeText).In(lang)
	default:
		return kind + " · " + locales.M("tasksSummaryEnded", "state", t.StateLabelIn(lang), "time", timeText).In(lang)
	}
}

// StopNoteIn 返回停止确认框的说明文字；子代理会补充说明停止后主对话会收到通知并继续处理。
func (t Task) StopNoteIn(lang string) string {
	title := t.TitleIn(lang)
	if t.Kind == KindAgent {
		return locales.M("tasksStopAgentNote", "title", title).In(lang)
	}
	return title
}

// ToolUsesLabelIn 返回子代理工具调用次数的格式化文字；未记录时返回空串。
func (t Task) ToolUsesLabelIn(lang string) string {
	if t.ToolUses == nil {
		return ""
	}
	return locales.M("tasksToolUsesCount", "count", *t.ToolUses).In(lang)
}

// LabelsIn 一次性计算任务在指定语言与时刻 now 下的全部展示文字。
func (t Task) LabelsIn(lang string, now int64) Labels {
	return Labels{
		Kind:      t.KindLabelIn(lang),
		PageTitle: t.PageTitleIn(lang),
		Title:     t.TitleIn(lang),
		State:     t.StateLabelIn(lang),
		Elapsed:   t.ElapsedIn(lang, now),
		Summary:   t.SummaryIn(lang, now),
		StopNote:  t.StopNoteIn(lang),
		Progress:  SingleLine(t.Progress),
		ToolUses:  t.ToolUsesLabelIn(lang),
	}
}

// ConversationStatusIn 返回后台对话一行的状态文字；schedule 非空时前缀定时任务名称。
func ConversationStatusIn(lang string, busy, waiting bool, runningTasks int, schedule string) string {
	var state string
	switch {
	case waiting:
		state = locales.M("tasksConvWaiting").In(lang)
	case busy:
		state = locales.M("tasksConvAnswering").In(lang)
	case runningTasks > 0:
		state = locales.M("tasksConvTasks", "count", runningTasks).In(lang)
	default:
		state = locales.M("tasksConvIdle").In(lang)
	}
	if schedule = SingleLine(schedule); schedule == "" {
		return state
	}
	return locales.M("tasksConvSchedule", "name", schedule, "state", state).In(lang)
}

// BackgroundSummaryIn 返回侧栏后台任务入口的汇总说明；无任何后台对话或任务时返回空串。
func BackgroundSummaryIn(lang string, conversations, running, finished int) string {
	var parts []string
	if conversations > 0 {
		parts = append(parts, locales.M("tasksEntryConversations", "count", conversations).In(lang))
	}
	if running > 0 {
		parts = append(parts, locales.M("tasksEntryRunning", "count", running).In(lang))
	}
	if finished > 0 && running == 0 {
		parts = append(parts, locales.M("tasksEntryFinished", "count", finished).In(lang))
	}
	return strings.Join(parts, " · ")
}

// OutputHeaderIn 返回后台任务输出区上方的标题：无字节数、未截断总大小、已截断只显示最后 8 KB。
func OutputHeaderIn(lang string, totalBytes int64, truncated bool) string {
	switch {
	case totalBytes <= 0:
		return locales.M("tasksOutput").In(lang)
	case truncated:
		return locales.M("tasksOutputTruncated", "size", FormatBytes(totalBytes)).In(lang)
	default:
		return locales.M("tasksOutputSize", "size", FormatBytes(totalBytes)).In(lang)
	}
}

func firstNonBlankLine(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for line := range strings.SplitSeq(text, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			return s
		}
	}
	return ""
}
