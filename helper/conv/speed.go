package conv

import (
	"cmp"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// speed 是 Codex 对话的速度档（标准、Fast、Ultrafast，取值见 sessionproto.SpeedStandard 等）。只管这个对话；
// Codex 把它记在会话记录里，续接时自己恢复。
type speed struct {
	known     string
	picked    string
	pending   bool
	inherited bool // 分支继承自默认 Ultrafast 且用户未显式选过，允许按模型逐档退到 Fast
}

func (s speed) shown(hasProcess bool) string {
	if s.picked != "" && (s.pending || !hasProcess) {
		return s.picked
	}
	return s.known
}

func (c *Conversation) speedView() (value *string, inherited bool) {
	if !c.def().Caps().Speed {
		return nil, false
	}
	if c.speed.inherited && c.speed.picked == "" && c.speed.known == "" {
		v := sessionproto.SpeedUltrafast
		return &v, true
	}
	v := c.speed.shown(c.proc != nil)
	if f := c.tool().DefaultSpeed; v == "" && f != nil && !c.resumed() {
		v = f()
		inherited = v == sessionproto.SpeedUltrafast
	}
	v = cmp.Or(v, sessionproto.SpeedStandard)
	return &v, inherited
}

func speedControl(value string) bridgeproto.ControlRequestBody {
	v := value
	return bridgeproto.ControlRequestBody{
		Action:      bridgeproto.ControlApplyFlagSettings,
		ServiceTier: &v,
	}
}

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

func (c *Conversation) applySpeed(p *process) {
	if c.speed.picked != "" {
		c.speed.pending = true
		p.request(speedControl(c.speed.picked), nil)
	}
}

func (c *Conversation) restoreSpeed(recorded string) {
	if c.speed.known == "" {
		c.speed.known = cmp.Or(shownSpeed(recorded), sessionproto.SpeedStandard)
	}
}

// shownSpeed 是 Codex 报的、记的速度档 value 怎么显示：认不出的（如 flex）不比标准多扣额度，按标准。
func shownSpeed(value string) string {
	if v, ok := sessionproto.NormalizeSpeed(value); ok {
		return v
	}
	return sessionproto.SpeedStandard
}

// speedForFork 是分支带走的：Codex 分支出的会话不带原会话的速度档；若原对话是未显式覆写的默认 Ultrafast，
// 分支保留继承态（仍可按模型退到 Fast），否则原对话在用的算用户选的，起进程时下发。
func (c *Conversation) speedForFork() speed {
	if c.speed.picked == "" && c.def().Caps().Speed {
		if f := c.tool().DefaultSpeed; f != nil && f() == sessionproto.SpeedUltrafast &&
			(c.speed.known == "" || c.speed.known == sessionproto.SpeedUltrafast || c.speed.inherited) {
			return speed{inherited: true}
		}
	}
	return speed{picked: cmp.Or(c.speed.picked, c.speed.known)}
}

// speedAnswered 照 get_settings 的 bridgeproto v2 应答记下实际生效的速度档，返回有没有变化。
func (c *Conversation) speedAnswered(r bridgeproto.ControlResponseBody) bool {
	if !c.def().Caps().Speed || !r.OK || len(r.Result) == 0 {
		return false
	}
	var s bridgeproto.SettingsResult
	if bridgeproto.DecodeControlResult(r, &s) != nil {
		return false
	}
	prev := c.speed
	if s.ServiceTier == "" {
		c.speed = speed{known: prev.known}
		if prev.picked != "" {
			c.r.AddNoticeMsg(locales.M("noticeSpeedNeedsNewProcess"), true)
		}
		return c.speed != prev
	}
	c.speed.known, c.speed.pending, c.speed.inherited = shownSpeed(s.ServiceTier), false, false
	return c.speed != prev
}
