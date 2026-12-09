package sessionproto

import (
	"slices"

	"github.com/dzshzx/Zeta/helper/locales"
)

// EffortLevels 是 Claude Code 认的几档思考强度（--effort、settings 的 effortLevel、Subagent 前言的 effort），从低到高。
// 核心、中枢和桌面版共用这一份。
var EffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// KnownEffortLevels 是所有工具认得的全部思考强度档位（含 Antigravity CLI 的 none 与 Codex 的 ultra），从低到高：
// 认档位、按它排序和过滤工具声明的档位都用这份。工具没声明档位时给的菜单用 FallbackEffortLevels。
var KnownEffortLevels = []string{"none", "low", "medium", "high", "xhigh", "max", "ultra"}

// FallbackEffortLevels 是工具没声明档位时整张拿来当菜单的几档，从低到高：KnownEffortLevels 去掉 none。
// none（不思考）只有模型自己声明了才列出来，Claude Code、Codex 等不认它的工具不会冒出这一档。
var FallbackEffortLevels = slices.DeleteFunc(slices.Clone(KnownEffortLevels), func(lv string) bool { return lv == "none" })

// Todo 是 Claude 当前任务清单里的一项（conv.state 的 todos）。ActiveForm 是进行中时的说法（「正在运行测试」），没有时同 Content。
type Todo struct {
	Key        string `json:"key"`
	Content    string `json:"content"`
	ActiveForm string `json:"active_form"`
	// Status 是 TodoPending、TodoInProgress、TodoCompleted 之一
	Status string `json:"status"`
	// ContentCode：Claude 没给标题、Content 是核心起的兜底标题（「任务 #3」）时它的种类码（docs/i18n.md），参数 id 就是 Key；
	// 客户端按自己的语言出字（ContentIn），Content 是源语言，给不认这个码的旧客户端。不另带 args：Todo 要能用 == 比较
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
