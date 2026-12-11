package conv

import (
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/locales"
)

// ultracode 是 Claude Code 的 Ultracode（每个任务都用 Workflow 工具编排多个子代理）在这个对话里的状态。
// Claude Code 只把它当本进程的开关（settings 的 ultracode，经 apply_flag_settings 改，不写进设置文件）；
// Zeta 的对话比进程活得长（闲置的进程会被收掉、下一条消息再起），所以用户在这个对话里选过的记在 chosen，每次起进程或接上进程时重新下发。
type ultracode struct {
	chosen *bool // 用户在这个对话里选的；nil 是没选过，跟着 Claude Code 自己的设置
	on     bool  // 实际开着没有：Claude Code 最近一次 get_settings 报的 applied.ultracode，选了还没报时先按选的
	// unavailable：Claude Code 报了这个进程用不了（applied.ultracodeAvailable 为假，如设了 CLAUDE_CODE_DISABLE_WORKFLOWS），
	// 或者报设置时根本没有这一项（还不认 Ultracode 的旧版本）。没报过时不算用不了。
	unavailable bool
}

// ultracodeView 是对话状态里的 ultracode：工具没有 Ultracode 时为 nil（不推这一项）。
type ultracodeView struct {
	On        bool `json:"on"`
	Available bool `json:"available"`
}

func (c *Conversation) ultracodeView() *ultracodeView {
	if !c.def().Caps().Ultracode {
		return nil
	}
	return &ultracodeView{On: c.ultracode.on, Available: !c.ultracode.unavailable}
}

func ultracodeControl(on bool) map[string]any {
	return control("apply_flag_settings", "settings", map[string]any{"ultracode": on})
}

// chooseUltracode：用户在输入栏开关 Ultracode，只管这个对话。进程已经起来就当场改，没起来时等起进程后下发（processStarted）。
func (c *Conversation) chooseUltracode(on bool) error {
	if !c.def().Caps().Ultracode {
		return errUltracodeUnsupported
	}
	prev := c.ultracode
	c.ultracode.chosen = &on
	c.ultracode.on = on
	c.changed()
	p := c.proc
	if p == nil {
		return nil
	}
	p.request(ultracodeControl(on), func(r controlResponse) {
		if r.ok() || p != c.proc {
			return
		}
		if ch := c.ultracode.chosen; ch != nil && *ch == on {
			c.ultracode = prev
		}
		c.addActionError(locales.M("noticeSetUltracodeFailed"), r.Error)
		c.changed()
	})
	// 应答 success 不等于开上了（这个进程用不了时照样回 success），以 get_settings 报的为准
	c.querySettings(p)
	return nil
}

// applyChosenUltracode：刚起或刚接上的进程，照这个对话选过的开关 Ultracode。排在 initialize 之后、get_settings 之前。
// 选过的只会在有 Ultracode 的工具里记下（chooseUltracode、handleApplyFlagSettings 守着，切工具时清掉）。
func (c *Conversation) applyChosenUltracode(p *process) {
	if ch := c.ultracode.chosen; ch != nil {
		p.request(ultracodeControl(*ch), nil)
	}
}

// ultracodeSettings 是 get_settings 应答里 Ultracode 的两项。
type ultracodeSettings struct {
	Response *struct {
		Applied *struct {
			Ultracode          bool  `json:"ultracode"`
			UltracodeAvailable *bool `json:"ultracodeAvailable"`
		} `json:"applied"`
	} `json:"response"`
}

// ultracodeAnswered 照 get_settings 的应答记下 Ultracode 实际开着没有、用不用得了。返回有没有变化。
func (c *Conversation) ultracodeAnswered(answer []byte) bool {
	if !c.def().Caps().Ultracode {
		return false
	}
	var s ultracodeSettings
	if json.Unmarshal(answer, &s) != nil || s.Response == nil || s.Response.Applied == nil {
		return false
	}
	a := s.Response.Applied
	next := c.ultracode
	next.on = a.Ultracode
	next.unavailable = a.UltracodeAvailable == nil || !*a.UltracodeAvailable
	if next == c.ultracode {
		return false
	}
	c.ultracode = next
	return true
}
