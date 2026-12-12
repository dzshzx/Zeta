package tasks

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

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
