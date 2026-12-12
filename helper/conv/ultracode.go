package conv

import "github.com/dzshzx/Zeta/helper/locales"

// ultracode 是 Claude Code 的 Ultracode（每个任务都用 Workflow 工具编排多个子代理）在这个对话里的状态。
// 它只管本次会话进程（settings 的 ultracode，经 apply_flag_settings 改，不写进设置文件）：进程结束就关，--resume 接上也不恢复。
// 这里照做，显示的就是进程实际的；没接着进程时先记着用户选的，起进程时下发。
type ultracode struct {
	on     bool // 开着没有：Claude Code 最近一次 get_settings 报的 applied.ultracode；改了还没报、还没起进程时是选的
	picked bool // 用户选过：起进程时照 on 下发，关着也发（设置文件里可能默认开着）；看到的、没选过的不发；分支时原对话开着也算选过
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

// chooseUltracode：用户在输入栏开关 Ultracode。进程已经起来就当场改，没起来时等起进程后下发（processStarted）。
func (c *Conversation) chooseUltracode(on bool) error {
	if !c.def().Caps().Ultracode {
		return errUltracodeUnsupported
	}
	prev := c.ultracode.on
	c.ultracode.on, c.ultracode.picked = on, true
	c.changed()
	p := c.proc
	if p == nil {
		return nil
	}
	p.request(ultracodeControl(on), func(r controlResponse) {
		if r.ok() || p != c.proc {
			return
		}
		if c.ultracode.on == on {
			c.ultracode.on = prev
		}
		c.addActionError(locales.M("noticeSetUltracodeFailed"), r.Error)
		c.changed()
	})
	// 应答 success 不等于开上了（这个进程用不了时照样回 success），以 get_settings 报的为准
	c.querySettings(p)
	return nil
}

// applyUltracode：刚起或刚接上的进程，照用户选的开关 Ultracode；没选过时不发，以 get_settings 报的为准。
// 排在 initialize 之后、get_settings 之前。
func (c *Conversation) applyUltracode(p *process) {
	if c.ultracode.picked {
		p.request(ultracodeControl(c.ultracode.on), nil)
	}
}

// ultracodeProcessEnded：会话开始过的，Ultracode 随进程结束；还没开始的（进程是为斜杠命令、MCP 面板预先起的）留着用户选的，起会话时下发。
func (c *Conversation) ultracodeProcessEnded() {
	if c.session != "" {
		c.ultracode.on, c.ultracode.picked = false, false
	}
}

// ultracodeSettings 是 get_settings 应答里 Ultracode 的两项。
type ultracodeSettings struct {
	Applied *struct {
		Ultracode          bool  `json:"ultracode"`
		UltracodeAvailable *bool `json:"ultracodeAvailable"`
	} `json:"applied"`
}

// ultracodeAnswered 照 get_settings 的应答记下 Ultracode 实际开着没有、用不用得了。返回有没有变化。
func (c *Conversation) ultracodeAnswered(r controlResponse) bool {
	if !c.def().Caps().Ultracode {
		return false
	}
	var s ultracodeSettings
	if !decodeAnswer(r, &s) || s.Applied == nil {
		return false
	}
	a := s.Applied
	next := c.ultracode
	next.on = a.Ultracode
	next.unavailable = a.UltracodeAvailable == nil || !*a.UltracodeAvailable
	if next == c.ultracode {
		return false
	}
	c.ultracode = next
	return true
}
