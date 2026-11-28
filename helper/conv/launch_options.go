package conv

import (
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 新对话的启动项：--agent、可重复的 --add-dir（两种工具都有），--sandbox（只有 Antigravity）。只在对话还没开始时能改。

var (
	errLaunchLocked   = locales.Err("errLaunchLocked")
	errSandboxAgyOnly = locales.Err("errSandboxAgyOnly")
)

// editLaunch 在对话还没开始时照 set 改启动项。为斜杠命令、MCP 面板预先起好的进程（还没有会话号、没有条目、
// 没在回答）这时用的还是旧的启动项，先收掉，下次照新的起。
func (c *Conversation) editLaunch(set func()) error {
	if c.session != "" || len(c.r.Items) > 0 || c.busy || c.fork != nil {
		return errLaunchLocked
	}
	c.closeProcess(true)
	set()
	c.changed()
	return nil
}

func (c *Conversation) chooseAgent(name string) error {
	name = strings.TrimSpace(name)
	if name == c.agent {
		return nil
	}
	return c.editLaunch(func() { c.agent = name })
}

func (c *Conversation) chooseExtraDirs(dirs []string) error {
	var clean []string
	for _, raw := range dirs {
		d := strings.TrimSpace(raw)
		if d != "" && !slices.Contains(clean, d) {
			clean = append(clean, d)
		}
	}
	if slices.Equal(clean, c.extraDirs) {
		return nil
	}
	return c.editLaunch(func() { c.extraDirs = clean })
}

func (c *Conversation) chooseSandbox(on bool) error {
	if !c.isAgy() {
		return errSandboxAgyOnly
	}
	if on == c.sandbox {
		return nil
	}
	return c.editLaunch(func() { c.sandbox = on })
}

// launchChoiceArgs 是 --agent、--add-dir 两个启动项的参数。
func (c *Conversation) launchChoiceArgs() []string {
	var args []string
	if c.agent != "" {
		args = append(args, "--agent", c.agent)
	}
	for _, d := range c.extraDirs {
		args = append(args, "--add-dir", d)
	}
	return args
}
