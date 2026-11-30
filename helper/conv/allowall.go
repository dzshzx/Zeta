package conv

import "github.com/dzshzx/Zeta/helper/locales"

var errAllowAllAgyOnly = locales.Err("errAllowAllAgyOnly")

// allowAll 是 Antigravity 对话的「本对话全部放行」：开着时桥对工具确认自动批准（提问类照常交给用户），和模式无关、能任意搭配。
// Claude Code 的对话没有它（完全放行是 Claude Code 的一种模式）。和 modes 一样分两样记：
//   - user：用户在这个对话里开没开，用户自己的消息按它跑。只管这个对话，不写设置文件；
//     也记在托管进程上（托管目录的 allow_all，经 Deps.KeepAllowAll），核心重启后接回进程时照它恢复。
//   - process：进程现在的：起进程时带的（--allow-all）、之后切到的（set_allow_all）。后台运行按它自己的模式定。
//
// 设置里的 toolPermission 已是 always-proceed 时开关开着、关不掉（锁定）：进程报的为准，没进程或还没报时看 Deps.AllowAllLocked。
type allowAll struct {
	user    bool
	process bool
	// reportedLocked 是接着的进程报的锁定（allowAllLocked、allow_all_locked），没报过时为 nil
	reportedLocked *bool
	// kept 是上次记到托管进程上的：哪个进程（托管标识）、开没开
	kept struct {
		key string
		on  bool
	}
}

// allowAllView 是 conv.state 的 allow_all：on 是开着（用户开的，或设置锁定的），locked 是设置里已是全部放行、关不掉。
type allowAllView struct {
	On     bool `json:"on"`
	Locked bool `json:"locked"`
}

// legacyBypassMode 是旧版本给 Antigravity 对话存下的「完全放行」模式：托管目录的 user_mode、客户端记着的对话模式（conv.open 的
// choices、conv.mode）、定时任务等后台运行带的模式，以及旧版本起的桥报的模式。现在拆成模式 auto 加本对话全部放行开着（splitAgyMode）。
// 三端的 Antigravity 权限菜单改成四种模式加开关、定时任务存的 Antigravity 模式里不再有它，且各主机上这一版之前起的托管进程都结束以后，
// 连同 splitAgyMode 的各处调用一起删。
const legacyBypassMode = "bypassPermissions"

// splitAgyMode 把 Antigravity 对话收到的模式拆成模式和要不要全部放行：旧值 bypassPermissions 是 auto 加开着，别的原样、不开。
func splitAgyMode(mode string) (string, bool) {
	if mode == legacyBypassMode {
		return "auto", true
	}
	return mode, false
}

// agyReportedMode：进程报来的模式。旧版本起的桥会报 bypassPermissions，照 splitAgyMode 拆开记。
func (c *Conversation) agyReportedMode(mode string) string {
	if !c.isAgy() {
		return mode
	}
	mode, legacy := splitAgyMode(mode)
	if legacy {
		if c.modes.process == c.modes.forUser() {
			c.allow.user = true
		}
		c.allow.process = true
	}
	return mode
}

func (c *Conversation) allowAllLocked() bool {
	if c.proc != nil && c.allow.reportedLocked != nil {
		return *c.allow.reportedLocked
	}
	return c.deps.AllowAllLocked != nil && c.deps.AllowAllLocked()
}

// allowAllView 是推出去的开关；Claude Code 的对话没有（null）。
func (c *Conversation) allowAllView() *allowAllView {
	if !c.isAgy() {
		return nil
	}
	locked := c.allowAllLocked()
	return &allowAllView{On: c.allow.user || locked, Locked: locked}
}

// chooseAllowAll：用户开关本对话全部放行（conv.set_allow_all），只管这个对话，之后按它跑（后台运行这一轮剩下的部分也是）。
// 锁定时关了也照样开着（桥那边当开着）。
func (c *Conversation) chooseAllowAll(on bool) error {
	if !c.isAgy() {
		return errAllowAllAgyOnly
	}
	c.allow.user = on
	if p := c.proc; p != nil {
		c.switchAllowAll(p, on)
	}
	c.changed()
	return nil
}

// switchAllowAll 把进程的全部放行切到 on，已经是了不发。只有 Antigravity 的对话有。
func (c *Conversation) switchAllowAll(p *process, on bool) {
	if !c.isAgy() || on == c.allow.process {
		return
	}
	c.allow.process = on
	p.request(control("set_allow_all", "allow_all", on), nil)
}

// observeAllowAllLocked 记下进程报的锁定（init、status 行和 initialize 应答里的）。
func (c *Conversation) observeAllowAllLocked(locked *bool) {
	if locked == nil || !c.isAgy() {
		return
	}
	v := *locked
	c.allow.reportedLocked = &v
}

// keepAllowAll 把用户的开关记到接着的托管进程上，变了才写；同 keepUserMode。新进程关着时不写（没有这个文件就是关着）。
func (c *Conversation) keepAllowAll() {
	if c.proc == nil || !c.isAgy() || c.deps.KeepAllowAll == nil {
		return
	}
	key := c.proc.link.Key()
	if c.allow.kept.key == key && c.allow.kept.on == c.allow.user {
		return
	}
	if c.allow.kept.key != key && !c.allow.user {
		c.allow.kept.key, c.allow.kept.on = key, false
		return
	}
	if c.deps.KeepAllowAll(key, c.allow.user) == nil {
		c.allow.kept.key, c.allow.kept.on = key, c.allow.user
	}
}
