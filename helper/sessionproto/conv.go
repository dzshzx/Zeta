package sessionproto

import (
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// EffortLevels 是 Claude Code 认的几档思考强度（--effort、settings 的 effortLevel、Subagent 前言的 effort），从低到高。
// 核心、中枢和桌面版共用这一份。
var EffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// KnownEffortLevels 只给普通强度排序。Codex 两种模式和普通档位互斥，不占刻度。
var KnownEffortLevels = append([]string{"none"}, EffortLevels...)

const (
	CodexUltra      = "ultra"
	CodexPersistent = "persistent"
)

func IsCodexMode(value string) bool { return value == CodexUltra || value == CodexPersistent }

// KnownEffortValue 用于不区分工具的覆盖表。恢复到会话前还要按工具检查。
func KnownEffortValue(value string) bool {
	return slices.Contains(KnownEffortLevels, value) || IsCodexMode(value)
}

// ValidEffort 用于恢复记录。是否可供新选择还要看模型声明。
func ValidEffort(tool, value string) bool {
	return slices.Contains(KnownEffortLevels, value) || tool == HarnessCodex && IsCodexMode(value)
}

// ValidAgentEffort 校验子代理文件里的强度。Codex 接受模型自定义的非空档位，菜单按目录原值列出。
func ValidAgentEffort(tool, value string) bool {
	if tool == HarnessCodex {
		return strings.TrimSpace(value) != "" && !strings.ContainsAny(value, "\r\n\x00")
	}
	return tool == HarnessClaude && slices.Contains(EffortLevels, value)
}

// FallbackEffortLevels 是工具没声明档位时整张拿来当菜单的几档，从低到高：KnownEffortLevels 去掉 none。
// none（不思考）只有模型自己声明了才列出来，Claude Code、Codex 等不认它的工具不会冒出这一档。
var FallbackEffortLevels = EffortLevels

// Todo 是 Claude 当前任务清单里的一项（conv.state 的 todos）。ActiveForm 是进行中时的说法（「正在运行测试」），没有时同 Content。
type Todo struct {
	Key        string `json:"key"`
	Content    string `json:"content"`
	ActiveForm string `json:"active_form"`
	// Status 是 TodoPending、TodoInProgress、TodoCompleted 之一
	Status string `json:"status"`
	// ContentCode：Claude 没给标题、Content 是核心起的兜底标题（「任务 #3」）时它的种类码（docs/i18n.md），参数 id 就是 Key；
	// 客户端按自己的语言出字（ContentIn），Content 是源语言。不另带 args：Todo 要能用 == 比较
	ContentCode string `json:"content_code,omitempty"`
}

// ContentIn 是 Content 在语言 lang 里怎么说：兜底标题有种类码，Claude 给的标题没有，取字规则见 `locales.Msg.InOr`。
func (t Todo) ContentIn(lang string) string {
	return locales.Msg{Key: t.ContentCode, Args: map[string]any{"id": t.Key}}.InOr(lang, t.Content)
}

// ActiveFormIn 是 ActiveForm 在语言 lang 里怎么说：它就是兜底标题时跟着 ContentIn。
func (t Todo) ActiveFormIn(lang string) string {
	if t.ActiveForm == t.Content {
		return t.ContentIn(lang)
	}
	return t.ActiveForm
}

// 任务清单里一项的状态（Todo.Status）。
const (
	TodoPending    = "pending"
	TodoInProgress = "in_progress"
	TodoCompleted  = "completed"
)

// NormalizePlanTodos 规范化来自 ACP plan / system/plan_updated 的待办列表：
// 去除空白内容项，补齐缺省 Key（plan-<idx>）与 ActiveForm，并规范化 Status 为三态。
// 若原列表非空但全部条目内容为空白，返回 (nil, false) 以免误清空已有列表。
func NormalizePlanTodos(items []Todo) ([]Todo, bool) {
	out := make([]Todo, 0, len(items))
	for _, it := range items {
		content := strings.TrimSpace(it.Content)
		if content == "" {
			continue
		}
		key := strings.TrimSpace(it.Key)
		if key == "" {
			key = "plan-" + strconv.Itoa(len(out))
		}
		activeForm := strings.TrimSpace(it.ActiveForm)
		if activeForm == "" {
			activeForm = content
		}
		out = append(out, Todo{
			Key:         key,
			Content:     content,
			ActiveForm:  activeForm,
			Status:      NormalizeStepStatus(it.Status),
			ContentCode: it.ContentCode,
		})
	}
	if len(items) > 0 && len(out) == 0 {
		return nil, false
	}
	return out, true
}

// NormalizeStepStatus 将 Antigravity update_steps / ACP plan 的步骤状态规范映射为 Todo 三态。
// 清单状态只有 pending / in_progress / completed 三态，done / skipped / failed / cancelled 等终态统一记为 completed，
// 避免失败或取消步骤落入 pending 被误显示为未开始或下一待办。
func NormalizeStepStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "done", "skipped", "failed", "cancelled", "canceled", TodoCompleted:
		return TodoCompleted
	case TodoInProgress, "in-progress", "inprogress":
		return TodoInProgress
	}
	return TodoPending
}

// 子代理查看页的状态（conv.subagent 的 state），核心按下面的先后定，客户端只把它换成文案：
// 在跑优先；还没读到记录时是正在读取，读失败的是 read_failed；记录文件没有时是 missing；
// 再看结局；Antigravity 协同工作板的成员在看板上等着被唤醒的是 waiting；
// 其余不在跑又不知道结局的，是进程没等它做完就没了（unfinished）。
const (
	SubagentRunning    = "running"
	SubagentLoading    = "loading"
	SubagentReadFailed = "read_failed"
	SubagentMissing    = "missing"
	SubagentCompleted  = "completed"
	SubagentFailed     = "failed"
	SubagentStopped    = "stopped"
	SubagentWaiting    = "waiting"
	SubagentUnfinished = "unfinished"
)

// EffortLevelsFor 是工具 h 下的模型 model 没声明档位时的几档，从低到高，从 FallbackEffortLevels 里挑（不给 none），没有时是非 nil 空切片：
// 不能设思考强度（Caps.Effort 为空）时为空；ModelEfforts 里第一条 Match 被 model 包含（不分大小写）的限定只有那几档，空 Match 是这种工具的兜底；
// 都对不上时固定分档（EffortFixed）的只认 Caps.EffortLevels，别的给整张 FallbackEffortLevels。model 为空时就是工具级的菜单（EffortMenu）。
// Orchestrator 预设不能调思考强度，也为空。
func (h HarnessInfo) EffortLevelsFor(model string) []string {
	out := []string{}
	if h.Caps.Effort == "" || IsOrchestratorModel(model) {
		return out
	}
	allowed := FallbackEffortLevels
	m := strings.ToLower(strings.TrimSpace(model))
	if i := slices.IndexFunc(h.ModelEfforts, func(e HarnessModelEffort) bool { return strings.Contains(m, strings.ToLower(e.Match)) }); i >= 0 {
		allowed = h.ModelEfforts[i].Levels
	} else if h.Caps.Effort == EffortFixed && len(h.Caps.EffortLevels) > 0 {
		allowed = h.Caps.EffortLevels
	}
	for _, lv := range FallbackEffortLevels {
		if slices.Contains(allowed, lv) {
			out = append(out, lv)
		}
	}
	return out
}

// 一轮结束的结局种类（conv.turn 的 outcome 与 conv.activity 的 turn_outcome），核心与中枢共用。
const (
	TurnOutcomeDone        = "done"
	TurnOutcomeStopped     = "stopped"
	TurnOutcomeFailed      = "failed"
	TurnOutcomeInterrupted = "interrupted" // 进程意外没了
)

var turnOutcomeMsg = map[string]locales.Msg{
	TurnOutcomeDone:        locales.M("turnDone"),
	TurnOutcomeStopped:     locales.M("turnStopped"),
	TurnOutcomeFailed:      locales.M("turnFailed"),
	TurnOutcomeInterrupted: locales.M("turnInterrupted"),
}

// TurnOutcomeMsg 返回结局对应的本地化消息条目；未知结局返回零值。
func TurnOutcomeMsg(outcome string) locales.Msg { return turnOutcomeMsg[outcome] }

// TurnOutcomeSaid 按界面语言 locale 返回结局短语；未知结局返回空串。
func TurnOutcomeSaid(outcome, locale string) string {
	return turnOutcomeMsg[outcome].InOr(locale, "")
}
