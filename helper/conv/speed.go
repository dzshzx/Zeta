package conv

import (
	"cmp"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// speed 是 Codex 对话的速度档（标准、Fast、Ultrafast，取值见 sessionproto.SpeedStandard 等）。只管这个对话；
// Codex 把它记在会话记录里，续接时自己恢复。
type speed struct {
	// known 是进程最近一次 get_settings 报的，还没报过时是会话记录里最后的；还不知道时为空
	known string
	// picked 是用户选的，没选过为空：每次起进程照它下发。模型不支持这一档时进程报来的是标准，picked 不变，换回支持的模型又生效
	picked string
	// pending：picked 已经下发、进程还没报来实际生效的
	pending bool
}

// shown 是显示的：用户选了、还没有进程报来结果时（包括没接着进程）是选的，其余是 known。模型不支持选的那一档时中枢按标准显示。
func (s speed) shown(hasProcess bool) string {
	if s.picked != "" && (s.pending || !hasProcess) {
		return s.picked
	}
	return s.known
}

// speedView 是对话状态里的 speed：工具没有速度档时为 nil；还不知道时是工具设置里的默认，没设就是标准。
func (c *Conversation) speedView() *string {
	if !c.def().Caps().Speed {
		return nil
	}
	v := c.speed.shown(c.proc != nil)
	if f := c.tool().DefaultSpeed; v == "" && f != nil {
		v = f()
	}
	v = cmp.Or(v, sessionproto.SpeedStandard)
	return &v
}

func speedControl(value string) map[string]any {
	return control("apply_flag_settings", "settings", map[string]any{"serviceTier": value})
}

// chooseSpeed：用户在输入栏选了速度档，下一轮起生效。进程已经起来就当场告诉它，没起来时等起进程后下发（processStarted）。
func (c *Conversation) chooseSpeed(value string) error {
	next, ok := sessionproto.NormalizeSpeed(value)
	if !c.def().Caps().Speed || !ok || next == "" {
		return errSpeedUnsupported
	}
	prev := c.speed
	c.speed = speed{known: prev.known, picked: next, pending: true}
	c.changed()
	c.pushSetting(speedControl(next), locales.M("noticeSetSpeedFailed"), func() {
		if c.speed.picked == next {
			c.speed = prev
		}
	})
	return nil
}

// applySpeed：刚起或刚接上的进程，照用户选的下发；没选过时不发，以 get_settings 报的为准。
func (c *Conversation) applySpeed(p *process) {
	if c.speed.picked != "" {
		c.speed.pending = true
		p.request(speedControl(c.speed.picked), nil)
	}
}

// restoreSpeed：载入历史后先显示会话记录里最后的速度档 recorded；进程已报过的不动。
func (c *Conversation) restoreSpeed(recorded string) {
	if c.speed.known == "" {
		c.speed.known = shownSpeed(recorded)
	}
}

// shownSpeed 是 Codex 报的、记的速度档 value 怎么显示：认不出的（如 flex）不比标准多扣额度，按标准。
func shownSpeed(value string) string {
	if v, ok := sessionproto.NormalizeSpeed(value); ok {
		return v
	}
	return sessionproto.SpeedStandard
}

// forFork 是分支带走的：Codex 分支出的会话不带原会话的速度档，原对话在用的算用户选的，起进程时下发。
func (s speed) forFork() speed {
	return speed{picked: cmp.Or(s.picked, s.known)}
}

// speedAnswered 照 get_settings 的应答记下实际生效的速度档，返回有没有变化。
// 应答里没有这一项的是核心更新前启动、还在跑的进程：它不认速度档，下发时照样回成功，所以在这里撤销用户选的并说明。
func (c *Conversation) speedAnswered(r controlResponse) bool {
	if !c.def().Caps().Speed {
		return false
	}
	var s struct {
		Applied *struct {
			ServiceTier *string `json:"serviceTier"`
		} `json:"applied"`
	}
	if !decodeAnswer(r, &s) || s.Applied == nil {
		return false
	}
	prev := c.speed
	if s.Applied.ServiceTier == nil {
		c.speed = speed{known: prev.known}
		if prev.picked != "" {
			c.r.AddNoticeMsg(locales.M("noticeSpeedNeedsNewProcess"), true)
		}
		return c.speed != prev
	}
	c.speed.known, c.speed.pending = shownSpeed(*s.Applied.ServiceTier), false
	return c.speed != prev
}
