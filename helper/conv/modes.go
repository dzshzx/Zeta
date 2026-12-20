package conv

import (
	"cmp"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

// modes 是一个对话的权限模式，分两样记：
//   - user：用户在这个对话里的模式，用户自己的消息按它跑。用户选的、进程在它上面自己换的（计划获批后退出计划模式）
//     都记在这里。空是还没选过、也还没报过：起进程时不指定，用工具设置里的默认。
//   - process：进程现在用的模式（规范名）：起进程时带的、之后切到的，或进程报来的；起进程时没指定、还没报过时为空。
//   - native：进程报来的原生模式名（如 ACP 的 accept-edits 或未来新增模式），无损保留不丢。
//
// 每条消息发出前把进程切到发的人的模式（switchTo）：后台运行（定时任务、通知触发）的按它自己的，用户的按 forUser，
// 所以后台运行之后用户自己发下一条时自动切回，不用记上一条是谁发的。
//
// user 也记在托管进程上（meta.json 的 user_mode，经 Deps.Host.UpdateMeta）：核心重启后接回进程时照它恢复（Hosted.UserMode），
// 否则只知道进程现在的模式，分不出那是用户的还是后台运行的。
type modes struct {
	user    string
	process string
	native  string
	// retired：接回的进程是旧版本起的（报的是已换掉的模式名），不认现在的写法；要换模式只能重起（authorize、renewRetired）
	retired bool
	// wanted 是 retired 的进程忙着时要换成的模式，这一轮结束后重起时用
	wanted string
	// claudeDefault 是工具设置里的默认模式，不知道时为空
	claudeDefault func() string
	normalize     func(string) string
}

// modeView 是 conv.state 的 mode：用户的、进程现在用的、输入栏显示的（shown），以及无损保留的原生模式名（native）。
// 不知道的是空串。
type modeView struct {
	User    string `json:"user"`
	Process string `json:"process"`
	Shown   string `json:"shown"`
	Native  string `json:"native,omitempty"`
}

func (m *modes) view() modeView {
	shown := m.user
	if shown == "" {
		shown = m.defaultMode()
	}
	return modeView{User: m.user, Process: m.process, Shown: shown, Native: m.native}
}

// forUser 是用户的消息用的模式。这个对话没有时：进程没指定模式就不指定（用 Claude Code 的默认）；
// 进程在后台运行的模式上时切到 Claude Code 的默认，还不知道是什么就用逐项确认，宁可多问。
func (m *modes) forUser() string {
	if m.user != "" || m.process == "" {
		return m.user
	}
	if d := m.defaultMode(); d != "" {
		return d
	}
	return "default"
}

func (m *modes) defaultMode() string {
	if m.claudeDefault == nil {
		return ""
	}
	return m.claudeDefault()
}

func (m *modes) switchTo(mode string) bool {
	if m.retired && mode != "" {
		m.wanted = mode
		return false
	}
	if mode == "" || mode == m.process {
		return false
	}
	m.process = mode
	return true
}

// reported：进程报来现在的模式（status / config_options_updated 帧）。进程在用户的模式上时用户的跟着变，用户没选过的从此定下来。
func (m *modes) reported(mode string) {
	mode = m.normalize(mode)
	if m.process == m.forUser() {
		m.user = mode
	}
	m.process = mode
}

// reportedBus：消费 bridgeproto.ModeState，无损保留 Native 原生模式名并同步规范模式名。
func (m *modes) reportedBus(ms bridgeproto.ModeState) {
	if ms.Native != "" {
		m.native = ms.Native
	}
	if canonical := cmp.Or(ms.Canonical, bridgeproto.ACPModeToCanonical(ms.Native)); canonical != "" {
		m.reported(canonical)
	}
}

func (m *modes) reportedAtStartBus(ms bridgeproto.ModeState) {
	if ms.Native != "" && m.native == "" {
		m.native = ms.Native
	}
	if m.process == "" {
		if canonical := cmp.Or(ms.Canonical, bridgeproto.ACPModeToCanonical(ms.Native)); canonical != "" {
			m.reported(canonical)
		}
	}
}
