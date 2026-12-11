package conv

import "github.com/dzshzx/Zeta/helper/locales"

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
	prevChosen, prevOn := c.ultracode.chosen, c.ultracode.on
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
		// 只退回选的和开没开：用不用得了以进程报的为准，中间报来的不能被旧值盖掉
		if ch := c.ultracode.chosen; ch != nil && *ch == on {
			c.ultracode.chosen, c.ultracode.on = prevChosen, prevOn
		}
		c.addActionError(locales.M("noticeSetUltracodeFailed"), r.Error)
		c.changed()
	})
	// 应答 success 不等于开上了（这个进程用不了时照样回 success），以 get_settings 报的为准
	c.querySettings(p)
	return nil
}

// slashEffortDone：输入框里的 /effort 跑完了。它改了思考强度或 Ultracode（/effort ultracode on|off）都不另发事件，问一次实际生效的；
// Ultracode 因此变了就当作这个对话选的（同输入栏里开关），闲置进程收掉再起时照样下发。只改思考强度时 Ultracode 不变，不记。
func (c *Conversation) slashEffortDone(p *process) {
	before := c.ultracode.on
	c.querySettingsThen(p, func() {
		if u := c.ultracode; c.def().Caps().Ultracode && !u.unavailable && u.on != before {
			on := u.on
			c.ultracode.chosen = &on
		}
	})
}

// meta 是记进托管目录 meta.json 的 user_ultracode：选过的 "on"、"off"，没选过为空。
func (u ultracode) meta() string {
	switch {
	case u.chosen == nil:
		return ""
	case *u.chosen:
		return "on"
	}
	return "off"
}

// restoreUltracodeMeta：核心重启后接管还在跑的进程，照托管目录记的恢复这个对话选过的（闲置进程收掉再起时照它下发）。
func (c *Conversation) restoreUltracodeMeta(v string) {
	if !c.def().Caps().Ultracode || (v != "on" && v != "off") {
		return
	}
	on := v == "on"
	c.ultracode.chosen = &on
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
