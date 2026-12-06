package storage

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

var (
	uploadName = regexp.MustCompile(`^[0-9a-f]{8}$`)
	pipName    = regexp.MustCompile(`^pip[0-9.]*$`)
)

// PlanZetaFiles：应用送进来的附件。一小时内的、进行中的对话用到的不删。
func PlanZetaFiles(ctx *Ctx) *Plan {
	p := NewPlan(ctx)
	root := ctx.Paths.Uploads
	used := ctx.uploadsInUse()
	for _, name := range fsutil.Children(root) {
		u := p.Count(fsutil.JoinPath(root, name))
		if uploadName.MatchString(name) && !used[name] && ctx.Now-u.Newest >= UploadKeepSeconds {
			p.Add(root, name, true, u.Bytes, "")
		}
	}
	return p
}

// PlanZetaHosts：后台对话的输出目录，托管守护进程已不在的旧目录直接列为可清理。
func PlanZetaHosts(ctx *Ctx) *Plan {
	p := NewPlan(ctx)
	root := ctx.Paths.Hosts
	for _, name := range fsutil.Children(root) {
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := fsutil.JoinPath(root, name)
		u := p.Count(path)
		if ctx.Now-u.Newest >= FreshSeconds && !host.DirAlive(path) {
			p.Add(root, name, true, u.Bytes, "")
		}
	}
	return p
}

// PlanLogDir 扫描 root 下扩展名为 .log 的普通旧日志文件（跳过符号链接）。
func PlanLogDir(ctx *Ctx, root string) *Plan {
	p := NewPlan(ctx)
	for _, name := range fsutil.Children(root) {
		if !strings.HasSuffix(name, ".log") {
			continue
		}
		path := fsutil.JoinPath(root, name)
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		u := p.Count(path)
		if ctx.Now-u.Newest >= FreshSeconds {
			p.Add(root, name, false, u.Bytes, "")
		}
	}
	return p
}

func (ctx *Ctx) runningTool(match func([]string) bool, maxAge float64) bool {
	home := fsutil.RealPath(ctx.Paths.Tilde)
	for _, pid := range fsutil.ProcIDs() {
		argv, ok := fsutil.ProcArgv(pid)
		if !ok || len(argv) == 0 || len(argv[0]) == 0 {
			continue
		}
		var args []string
		for _, a := range argv {
			if len(a) > 0 {
				args = append(args, fsutil.DecodeString(a))
			}
		}
		if !match(args) {
			continue
		}
		if h, ok := fsutil.ProcHome(pid); !ok || h != home {
			continue
		}
		if maxAge <= 0 {
			return true
		}
		if started, ok := fsutil.ProcStarted(pid); ok && float64(time.Now().UnixNano())/1e9-started < maxAge {
			return true
		}
	}
	return false
}

func commandNames(argv []string) []string {
	var names []string
	for _, a := range argv[:min(len(argv), 2)] {
		first, _, _ := strings.Cut(a, " ")
		names = append(names, fsutil.BaseName(first))
	}
	return names
}

func isNpm(argv []string) bool {
	for _, n := range commandNames(argv) {
		switch n {
		case "npm", "npx", "npm-cli.js", "npx-cli.js":
			return true
		}
	}
	return false
}

func isPip(argv []string) bool {
	names := commandNames(argv)
	for _, n := range names {
		if pipName.MatchString(n) {
			return true
		}
	}
	if contains(window(argv, 1, 3), "-m") && contains(window(argv, 1, 4), "pip") {
		return true
	}
	return len(names) > 0 && names[0] == "uv" && contains(window(argv, 1, 3), "pip")
}

func window(s []string, from, to int) []string {
	return s[min(from, len(s)):min(to, len(s))]
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func planHomeCache(ctx *Ctx, directory string, names []string, busy func() bool, busyName string) *Plan {
	p := NewPlan(ctx)
	for _, name := range fsutil.Children(directory) {
		u := p.Count(fsutil.JoinPath(directory, name))
		if names == nil || contains(names, name) {
			p.Add(directory, name, fsutil.IsRealDir(fsutil.JoinPath(directory, name)), u.Bytes, "")
		}
	}
	if len(p.Items) > 0 && busy() {
		p.Busy = busyName
	}
	return p
}

func PlanNpm(ctx *Ctx) *Plan {
	return planHomeCache(ctx, ctx.Paths.Home+"/.npm", []string{"_cacache", "_logs"},
		func() bool { return ctx.runningTool(isNpm, ToolBusySeconds) }, "npm")
}

func PlanPip(ctx *Ctx) *Plan {
	return planHomeCache(ctx, ctx.Paths.Home+"/.cache/pip", nil, func() bool { return ctx.runningTool(isPip, 0) }, "pip")
}

func PlanApt(ctx *Ctx) *Plan {
	p := NewPlan(ctx)
	root := ctx.Paths.AptRoot
	for _, name := range fsutil.Children(root) {
		u := p.Count(fsutil.JoinPath(root, name))
		if _, ok := fsutil.SafeChild(root, name, false); ok && strings.HasSuffix(name, ".bin") {
			p.Items = append(p.Items, Candidate{root, name, false, u.Bytes})
		}
	}
	archives := fsutil.JoinPath(root, "archives")
	for _, name := range fsutil.Children(archives) {
		if _, ok := fsutil.SafeChild(archives, name, false); ok && strings.HasSuffix(name, ".deb") {
			p.Items = append(p.Items, Candidate{archives, name, false, Measure(fsutil.JoinPath(archives, name), map[Inode]bool{}).Bytes})
		}
	}
	return p
}

func openPaths(root string) map[string]bool {
	prefix := strings.TrimRight(fsutil.RealPath(root), "/") + "/"
	paths := map[string]bool{}
	for _, pid := range fsutil.ProcIDs() {
		base := "/proc/" + strconv.Itoa(pid)
		fds, err := fsutil.ReadNames(base + "/fd")
		if err != nil {
			continue
		}
		links := []string{base + "/cwd"}
		for _, fd := range fds {
			links = append(links, base+"/fd/"+fd)
		}
		for _, link := range links {
			if target, err := os.Readlink(link); err == nil && strings.HasPrefix(target, prefix) {
				paths[target] = true
			}
		}
		mappedPaths(base+"/maps", prefix, paths)
	}
	return paths
}

func mappedPaths(maps, prefix string, paths map[string]bool) {
	data, err := os.ReadFile(maps)
	if err != nil {
		return
	}
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if name, ok := mappedName(fsutil.DecodeString(line)); ok && strings.HasPrefix(name, prefix) {
			paths[name] = true
		}
	}
}

func mappedName(line string) (string, bool) {
	rest := line
	for i := 0; i < 5; i++ {
		rest = strings.TrimLeft(rest, " \t\v\f\r")
		end := strings.IndexAny(rest, " \t\v\f\r")
		if end < 0 {
			return "", false
		}
		rest = rest[end:]
	}
	rest = strings.TrimLeft(rest, " \t\v\f\r")
	return rest, rest != ""
}

var tmpServicePrefixes = []string{".", "tmux-", "ssh-", "runtime-", "systemd-", "hsperfdata_"}

type tmpPlanner struct {
	*Plan
	inUse map[string]bool
	uid   int
}

func PlanTmp(ctx *Ctx) *Plan {
	root := ctx.Paths.TmpDir
	if root == "" {
		root = "/tmp"
	}
	t := &tmpPlanner{Plan: NewPlan(ctx), inUse: openPaths(root), uid: os.Getuid()}
	mine := fmt.Sprintf("claude-%d", t.uid)
	for _, name := range fsutil.Children(root) {
		path := fsutil.JoinPath(root, name)
		switch {
		case name == mine && fsutil.IsRealDir(path):
			t.claudeDir(path)
		case hasAnyPrefix(name, tmpServicePrefixes):
			t.Count(path)
		default:
			t.removable(root, name, "other")
		}
	}
	if fsutil.IsLink(root) || fsutil.RealPath(root) == "/" {
		t.Items, t.Prune = nil, nil
	}
	return t.Plan
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func (t *tmpPlanner) claudeDir(claude string) {
	for _, project := range fsutil.Children(claude) {
		parent := fsutil.JoinPath(claude, project)
		if !fsutil.IsRealDir(parent) {
			t.Count(parent)
			continue
		}
		entries := fsutil.Children(parent)
		before := len(t.Items)
		for _, entry := range entries {
			if t.Ctx.Keep[entry] {
				t.Count(fsutil.JoinPath(parent, entry))
			} else {
				t.removable(parent, entry, "claude")
			}
		}
		fi, err := os.Lstat(parent)
		if err != nil {
			continue
		}
		if ownerOf(fi) == t.uid && t.Ctx.Now-fsutil.MtimeOf(fi) >= TmpIdleSeconds && len(t.Items)-before == len(entries) {
			t.Prune = append(t.Prune, [2]string{claude, project})
		}
	}
}

func (t *tmpPlanner) removable(parent, name, part string) {
	path := fsutil.JoinPath(parent, name)
	fi, err := os.Lstat(path)
	if err != nil {
		return
	}
	u := t.Count(path)
	if ownerOf(fi) != t.uid || u.Special || t.Ctx.Now-u.Newest < TmpIdleSeconds {
		return
	}
	real := fsutil.JoinPath(fsutil.RealPath(parent), name)
	for p := range t.inUse {
		if p == real || strings.HasPrefix(p, real+"/") {
			return
		}
	}
	t.Add(parent, name, fi.IsDir(), u.Bytes, part)
}

func ownerOf(fi os.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Uid)
	}
	return -1
}
