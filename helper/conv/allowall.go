package conv

import "github.com/dzshzx/Zeta/helper/locales"

var errAllowAllAgyOnly = locales.Err("errAllowAllAgyOnly")

// allowAll 是 Antigravity 对话的「本对话全部放行」：开着时桥对工具确认自动批准（提问类照常交给用户），和模式无关、能任意搭配。
// Claude Code 的对话没有它（完全放行是 Claude Code 的一种模式）。和 modes 一样分两样记：
//   - user：用户在这个对话里开没开，用户自己的消息按它跑。只管这个对话，不写设置文件；
//     也记在托管进程上（托管目录的 allow_all，经 Deps.KeepAllowAll），核心重启后接回进程时照它恢复。
//   - process：进程现在的：起进程时带的（--allow-all）、之后切到的（set_allow_all）。后台运行按它自己的开关定（conv.send 的 allow_all）。
//     接回的托管进程不知道它现在的开关（托管目录只记用户的，后台运行可能把它切成了别的），processUnknown 为真，
//     下一次 switchAllowAll 一定发 set_allow_all。之后进程的开关只经核心发的请求改变，核心记的就是进程实际的。
//
// 设置里的 toolPermission 已是 always-proceed 时开关开着、关不掉（锁定）：进程报的为准，没进程或还没报时看工具给的 Harness.AllowAllLocked。
type allowAll struct {
	user           bool
	process        bool
	processUnknown bool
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

func (c *Conversation) allowAllLocked() bool {
	if c.proc != nil && c.allow.reportedLocked != nil {
		return *c.allow.reportedLocked
	}
	locked := c.tool().AllowAllLocked
	return locked != nil && locked()
}

// allowAllView 是推出去的开关；工具没有全部放行时没有（null）。
func (c *Conversation) allowAllView() *allowAllView {
	if !c.def().Caps().AllowAll {
		return nil
	}
	locked := c.allowAllLocked()
	return &allowAllView{On: c.allow.user || locked, Locked: locked}
}

// chooseAllowAll：用户开关本对话全部放行（conv.set_allow_all），只管这个对话，之后按它跑（后台运行这一轮剩下的部分也是）。
// 锁定时关了也照样开着（桥那边当开着）。
func (c *Conversation) chooseAllowAll(on bool) error {
	if !c.def().Caps().AllowAll {
		return errAllowAllAgyOnly
	}
	c.allow.user = on
	if p := c.proc; p != nil {
		c.switchAllowAll(p, on)
	}
	c.changed()
	return nil
}

// switchAllowAll 把进程的全部放行切到 on，已经是了不发（进程的开关未知时照发）。只有工具有全部放行的对话有。
func (c *Conversation) switchAllowAll(p *process, on bool) {
	if !c.def().Caps().AllowAll || (on == c.allow.process && !c.allow.processUnknown) {
		return
	}
	c.allow.process, c.allow.processUnknown = on, false
	p.request(control("set_allow_all", "allow_all", on), nil)
}

// observeAllowAllLocked 记下进程报的锁定（init、status 行和 initialize 应答里的）。
func (c *Conversation) observeAllowAllLocked(locked *bool) {
	if locked == nil || !c.def().Caps().AllowAll {
		return
	}
	v := *locked
	c.allow.reportedLocked = &v
}

// keepAllowAll 把用户的开关记到接着的托管进程上，变了才写；同 keepUserMode。新进程关着时不写（没有这个文件就是关着）。
func (c *Conversation) keepAllowAll() {
	if c.proc == nil || !c.def().Caps().AllowAll || c.deps.KeepAllowAll == nil {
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
