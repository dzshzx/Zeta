package mobile

import (
	"context"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/locales"
)

// 远程主机目录选择器用的三个方法：
//   - device.listdir：列一台设备上的文件夹（含符号链接 target、truncated、problem_kind/problem、unreachable/off 及快捷入口）
//   - device.dirshortcuts：只读、即时取该设备的快捷入口（默认/家/根 + 最近会话目录最多 6 个），不连设备
//   - device.checkdir：只读核对目录能否进入（走 DirChecker，不改默认工作目录，给新对话选目录用）
// 默认工作目录保存继续走既有的 device.checkcwd 与 device.setcwd。

const dirListRPCTimeout = 20 * time.Second

// DirListReply 是 device.listdir 的应答。
// Entries 与 Shortcuts 始终是非 nil 数组（编码为 []）；即使进不去或连不上设备，Shortcuts 也照常返回。
type DirListReply struct {
	Path        string               `json:"path"`
	Parent      string               `json:"parent"`
	Entries     []dirpicker.Entry    `json:"entries"`
	Total       int                  `json:"total"`
	Truncated   bool                 `json:"truncated"`
	ProblemKind string               `json:"problem_kind,omitempty"`
	Problem     string               `json:"problem,omitempty"`
	Unreachable string               `json:"unreachable,omitempty"`
	Off         bool                 `json:"off,omitempty"`
	Shortcuts   []dirpicker.Shortcut `json:"shortcuts"`
}

// DirShortcutsReply 是 device.dirshortcuts 的应答。
type DirShortcutsReply struct {
	DefaultCwd string               `json:"default_cwd"`
	Home       string               `json:"home"`
	Shortcuts  []dirpicker.Shortcut `json:"shortcuts"`
}

type listDirParams struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

func init() {
	blocking("device.listdir", func(c *Core, p listDirParams) (any, error) { return c.listDir(p) })
	reading("device.dirshortcuts", func(c *Core, p idParams) (any, error) { return c.dirShortcuts(p.ID) })
	blocking("device.checkdir", func(c *Core, p cwdParams) (any, error) { return c.checkDir(p) })
}

func (c *Core) dirShortcuts(id string) (DirShortcutsReply, error) {
	x, found := c.hub.Host(id)
	if !found {
		return DirShortcutsReply{}, locales.Err(locales.MobileDeviceGone)
	}
	shortcuts := c.hub.DirShortcuts(id)
	if shortcuts == nil {
		shortcuts = []dirpicker.Shortcut{}
	}
	return DirShortcutsReply{
		DefaultCwd: x.DefaultCwd,
		Home:       x.Home,
		Shortcuts:  shortcuts,
	}, nil
}

func (c *Core) listDir(p listDirParams) (DirListReply, error) {
	var (
		x         sshlink.Host
		found     bool
		lister    func(context.Context, string) dirpicker.ListResult
		shortcuts []dirpicker.Shortcut
	)
	c.Do(func() {
		x, found = c.hub.Host(p.ID)
		if !found {
			return
		}
		lister = c.hub.DirLister(p.ID)
		shortcuts = c.hub.DirShortcuts(p.ID)
	})
	if !found {
		return DirListReply{}, locales.Err(locales.MobileDeviceGone)
	}
	if shortcuts == nil {
		shortcuts = []dirpicker.Shortcut{}
	}
	rawPath := strings.TrimSpace(p.Path)
	if rawPath == "" {
		rawPath = dirpicker.InitialPath("", x.DefaultCwd, x.Home)
	}
	ctx, cancel := context.WithTimeout(context.Background(), dirListRPCTimeout)
	defer cancel()
	res := lister(ctx, rawPath)
	entries := res.Entries
	if entries == nil {
		entries = []dirpicker.Entry{}
	}
	return DirListReply{
		Path:        res.Path,
		Parent:      dirpicker.ParentPath(res.Path),
		Entries:     entries,
		Total:       res.Total,
		Truncated:   res.Truncated,
		ProblemKind: string(res.ProblemKind),
		Problem:     res.Problem,
		Unreachable: res.Unreachable,
		Off:         res.Off,
		Shortcuts:   shortcuts,
	}, nil
}

// checkDir 只读核对目录 p.Path 在设备 p.ID 上进不进得去（走 DirChecker，不写 DefaultCwd），供新对话选目录时调用。
func (c *Core) checkDir(p cwdParams) (CwdCheck, error) {
	var (
		x     sshlink.Host
		found bool
		check func(string) (string, error)
	)
	c.Do(func() {
		x, found = c.hub.Host(p.ID)
		if found {
			check = c.hub.DirChecker(p.ID)
		}
	})
	if !found {
		return CwdCheck{}, locales.Err(locales.MobileDeviceGone)
	}
	cwd, valid := hub.NormalizeCwd(p.Path, x.Home)
	if !valid {
		return CwdCheck{}, locales.Err(locales.MobileCwdNotAbsolute)
	}
	out := CwdCheck{Path: cwd}
	if x.Off {
		out.Off = true
		return out, nil
	}
	problem, err := check(cwd)
	switch {
	case err != nil:
		out.Unchecked = sshlink.Describe(err)
	case problem != "":
		out.Problem = problem
	}
	return out, nil
}
