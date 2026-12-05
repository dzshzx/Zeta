package hub

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/locales"
)

// dirListTimeout 是一次列远程文件夹最多等多久（与 dirCheckTimeout 一致）。
const dirListTimeout = 20 * time.Second

// NormalizeCwd 把输入的目录规整为绝对路径：~ 与 ~/ 展开为 home；不是绝对路径（或 home 无效）时返回 false。
func NormalizeCwd(text, home string) (string, bool) {
	return dirpicker.NormalizePath(text, home)
}

// RecentDirs 返回中枢内存里设备 id 最近会话的工作目录（按最近更新时间从新到旧排，未去重）。主线程上调用。
// 侧栏未列着该设备时内存里没有它的会话，返回空切片。
func (h *Hub) RecentDirs(id string) []string {
	var matching []hostlink.Session
	for _, s := range h.sessions {
		if s.Backend == id && strings.TrimSpace(s.Cwd) != "" {
			matching = append(matching, s)
		}
	}
	slices.SortFunc(matching, func(a, b hostlink.Session) int {
		if c := cmp.Compare(b.Updated, a.Updated); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Created, a.Created); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	out := make([]string, len(matching))
	for i, s := range matching {
		out[i] = s.Cwd
	}
	return out
}

// DirShortcuts 返回设备 id 目录选择器的快捷入口（默认/家/根 + 去重后的最近会话目录最多 6 个）。主线程上调用。
func (h *Hub) DirShortcuts(id string) []dirpicker.Shortcut {
	x, ok := h.Host(id)
	if !ok {
		return dirpicker.BuildShortcuts("", "", nil)
	}
	return dirpicker.BuildShortcuts(x.DefaultCwd, x.Home, h.RecentDirs(id))
}

// DirLister 取设备 id 的按路径列文件夹函数：在主线程上获取，返回的函数在后台 goroutine 上调用。
// 复用 h.Remote(id).Core（内部经 chatConn 与 remoteCaller，不依赖侧栏是否列着该设备；首次连接失败后由 dropDeadConn 清理，
// 下次重试再调 DirLister 即新建连接）。设备已删、「连接」关着或依赖的本机 Debian 未就绪时直接返回 Unreachable。
func (h *Hub) DirLister(id string) func(ctx context.Context, rawPath string) dirpicker.ListResult {
	x, found := h.Host(id)
	hostName := h.Name(id)
	r := h.Remote(id)
	unavail := h.Unavailable(id)
	return func(ctx context.Context, rawPath string) dirpicker.ListResult {
		if !found {
			return dirpicker.ListResult{Unreachable: locales.HubDeletedDevice()}
		}
		norm, ok := dirpicker.NormalizePath(rawPath, x.Home)
		if !ok {
			return dirpicker.ListResult{
				ProblemKind: dirpicker.ProblemInvalid,
				Problem:     locales.MobileCwdNotAbsolute(),
			}
		}
		if r == nil {
			return dirpicker.ListResult{
				Path:        norm,
				Unreachable: cmp.Or(unavail, locales.HubOffline(hostName)),
				Off:         x.Off,
			}
		}
		listing, err := r.Core.ListDir(ctx, norm, true)
		if err != nil {
			return listDirError(hostName, norm, err)
		}
		entries := make([]dirpicker.Entry, 0, len(listing.Entries))
		for _, e := range listing.Entries {
			if e.Dir {
				entries = append(entries, dirpicker.Entry{Name: e.Name, Target: e.Target})
			}
		}
		return dirpicker.ListResult{
			Path:      cmp.Or(listing.Path, norm),
			Entries:   entries,
			Total:     listing.Total,
			Truncated: listing.Truncated,
		}
	}
}

func listDirError(hostName, norm string, err error) dirpicker.ListResult {
	if code, replied := hostlink.ReplyCode(err); replied {
		kind, msg := dirProblemFromCode(code, hostName, norm, err)
		return dirpicker.ListResult{
			Path:        norm,
			ProblemKind: kind,
			Problem:     msg,
		}
	}
	why := sshlink.Describe(err)
	if errors.Is(err, context.DeadlineExceeded) {
		why = locales.HostNoResponse(hostName)
	}
	return dirpicker.ListResult{
		Path:        norm,
		Unreachable: why,
	}
}

func dirProblemFromCode(code, hostName, path string, err error) (dirpicker.ProblemKind, string) {
	switch code {
	case coreapi.FileMissing:
		return dirpicker.ProblemMissing, locales.HostDirMissing(hostName, path)
	case coreapi.FileNotDir:
		return dirpicker.ProblemNotDir, locales.HostDirIsFile(path)
	case coreapi.FileDenied:
		return dirpicker.ProblemDenied, locales.HostDirDenied(hostName, path)
	default:
		return dirpicker.ProblemError, locales.ErrorText(err)
	}
}

// ListDirs 在后台列设备 id 上 rawPath 里的文件夹，完成后在主线程把结果交给 done。
func (h *Hub) ListDirs(id, rawPath string, done func(dirpicker.ListResult)) {
	lister := h.DirLister(id)
	h.background(dirListTimeout, func(ctx context.Context) func() {
		res := lister(ctx, rawPath)
		return func() {
			if done != nil {
				done(res)
			}
		}
	})
}

// DirCheck 取设备 id 的目录核对函数（与 DirLister 对称）：在主线程上获取，返回的函数在后台 goroutine 上调用，
// 统一处理设备已删、路径规整、「连接」关着与 DirChecker 错误描述，产出 dirpicker.CheckResult。
func (h *Hub) DirCheck(id string) func(rawPath string) dirpicker.CheckResult {
	x, found := h.Host(id)
	hostName := h.Name(id)
	check := h.DirChecker(id)
	return func(rawPath string) dirpicker.CheckResult {
		if !found {
			return dirpicker.CheckResult{Path: rawPath, Unchecked: locales.HubDeletedDevice()}
		}
		cwd, ok := dirpicker.NormalizePath(rawPath, x.Home)
		if !ok {
			return dirpicker.CheckResult{Path: rawPath, Problem: locales.MobileCwdNotAbsolute()}
		}
		if x.Off {
			return dirpicker.CheckResult{Path: cwd, Off: true, Unchecked: locales.HubOffline(hostName)}
		}
		problem, err := check(cwd)
		res := dirpicker.CheckResult{Path: cwd, Problem: locales.ErrorText(problem)}
		if err != nil {
			res.Unchecked = sshlink.Describe(err)
		}
		return res
	}
}
