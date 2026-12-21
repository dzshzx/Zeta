package storage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/occupancy"
)

const (
	FreshSeconds      = 600
	UploadKeepSeconds = 3600
	TmpIdleSeconds    = 86400
	ToolBusySeconds   = 600
	UUIDText          = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`
)

var UUIDName = regexp.MustCompile(`^` + UUIDText + `$`)

// Inode 认硬链接：同一个文件只算一次。
type Inode struct{ Dev, Ino uint64 }

// Usage 是 path 占的磁盘空间（不跟符号链接），按块计，硬链接只算一次。
type Usage struct {
	Bytes, Files int64
	Newest       float64
	Special      bool
}

// Measure 统计 path 的磁盘占用（不跟符号链接）。
func Measure(path string, seen map[Inode]bool) Usage {
	var u Usage
	stack := []string{path}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		fi, err := os.Lstat(current)
		if err != nil {
			continue
		}
		st, _ := fi.Sys().(*syscall.Stat_t)
		mode := fi.Mode()
		if st != nil && uint64(st.Nlink) > 1 && !mode.IsDir() {
			key := Inode{uint64(st.Dev), st.Ino}
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		if st != nil {
			u.Bytes += st.Blocks * 512
		}
		u.Newest = max(u.Newest, fsutil.MtimeOf(fi))
		switch {
		case mode.IsDir():
			names, _ := fsutil.ReadNames(current)
			for _, n := range names {
				stack = append(stack, fsutil.JoinPath(current, n))
			}
		case mode.IsRegular():
			u.Files++
		case mode&fs.ModeSymlink == 0:
			u.Special = true
		}
	}
	return u
}

// HostPaths 是存储扫描与清理所需的主机目录和查询回调。
type HostPaths struct {
	Home              string
	Tilde             string
	Name              string
	Agy               string
	Hosts             string
	Uploads           string
	AptRoot           string
	TmpDir            string
	SessionIDs        func() map[string]bool
	SessionFilesNamed func(id string) []string
	OccupancyHolders  func() []occupancy.Holder
}

// Ctx 是一次统计或清理共用的信息。
type Ctx struct {
	Paths       HostPaths
	Now         float64
	Seen        map[Inode]bool
	Keep        map[string]bool
	Oldest      float64
	HasOldest   bool
	Transcripts map[string]bool
}

func NewCtx(paths HostPaths, keep []string) *Ctx {
	ctx := &Ctx{
		Paths:       paths,
		Now:         float64(time.Now().UnixNano()) / 1e9,
		Seen:        map[Inode]bool{},
		Keep:        map[string]bool{},
		Transcripts: paths.SessionIDs(),
	}
	for _, id := range keep {
		ctx.Keep[id] = true
	}
	for _, h := range paths.OccupancyHolders() {
		if h.Shared {
			// 共享服务（agy 共享 server、Codex app-server）一跑好几天，按它的启动时刻划线会让这几天建的都清不掉；只留它占着的会话
			if h.Session != "" {
				ctx.Keep[h.Session] = true
			}
			continue
		}
		ctx.live(h.PID, h.Session)
	}
	for _, hp := range (&occupancy.HostSocketBackend{Home: paths.Home}).ListHosts() {
		ctx.live(hp.PID, hp.Session)
	}
	return ctx
}

func (ctx *Ctx) live(pid int, session any) {
	if s, ok := session.(string); ok && s != "" {
		ctx.Keep[s] = true
	}
	if started, ok := fsutil.ProcStarted(pid); ok && (!ctx.HasOldest || started < ctx.Oldest) {
		ctx.Oldest, ctx.HasOldest = started, true
	}
}

// MaybeLive：moment 时刻建的东西可能属于还活着的进程，或者是刚写的。
func (ctx *Ctx) MaybeLive(moment float64) bool {
	if ctx.Now-moment < FreshSeconds {
		return true
	}
	return ctx.HasOldest && moment >= ctx.Oldest-60
}

func (ctx *Ctx) uploadsInUse() map[string]bool {
	pattern := regexp.MustCompile(`/\.cache/` + regexp.QuoteMeta(ctx.Paths.Name) + `/files/([0-9a-f]{8})/`)
	used := map[string]bool{}
	for session := range ctx.Keep {
		if !UUIDName.MatchString(session) {
			continue
		}
		for _, path := range ctx.Paths.SessionFilesNamed(session) {
			scanChunks(path, pattern, used)
		}
	}
	return used
}

func scanChunks(path string, pattern *regexp.Regexp, found map[string]bool) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return
	}
	defer f.Close()
	var tail []byte
	buf := make([]byte, 1<<20)
	for {
		n, err := io.ReadFull(f, buf)
		if n == 0 {
			return
		}
		data := append(tail, buf[:n]...)
		for _, m := range pattern.FindAllSubmatch(data, -1) {
			found[string(m[1])] = true
		}
		tail = append([]byte(nil), data[max(0, len(data)-256):]...)
		if err != nil {
			return
		}
	}
}

// Candidate 是一个能删的候选。
type Candidate struct {
	Root, Name string
	Dir        bool
	Size       int64
}

// Plan 是一类清理计划的统计结果。
type Plan struct {
	Ctx          *Ctx
	Bytes, Files int64
	Items        []Candidate
	Parts        map[string][2]int64
	Busy         string
	Prune        [][2]string
}

func NewPlan(ctx *Ctx) *Plan { return &Plan{Ctx: ctx, Parts: map[string][2]int64{}} }

func (p *Plan) Count(path string) Usage {
	u := Measure(path, p.Ctx.Seen)
	p.Bytes += u.Bytes
	p.Files += u.Files
	return u
}

func (p *Plan) Add(root, name string, dir bool, size int64, part string) {
	if _, ok := fsutil.SafeChild(root, name, dir); !ok {
		return
	}
	p.Items = append(p.Items, Candidate{root, name, dir, size})
	if part != "" {
		total := p.Parts[part]
		p.Parts[part] = [2]int64{total[0] + size, total[1] + 1}
	}
}

// Kind 是存储页的一类。
type Kind struct {
	Key      string  `json:"key"`
	Bytes    int64   `json:"bytes"`
	Files    int64   `json:"files"`
	Freeable int64   `json:"freeable"`
	Items    int     `json:"items"`
	Busy     *string `json:"busy"`
	Parts    []Part  `json:"parts"`
	Error    bool    `json:"error,omitempty"`
}

// Part 是一类里按来源的小计。
type Part struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Items int64  `json:"items"`
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (p *Plan) Report(key string) Kind {
	var freeable int64
	for _, c := range p.Items {
		freeable += c.Size
	}
	names := make([]string, 0, len(p.Parts))
	for name := range p.Parts {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := []Part{}
	for _, name := range names {
		parts = append(parts, Part{Name: name, Bytes: p.Parts[name][0], Items: p.Parts[name][1]})
	}
	return Kind{Key: key, Bytes: p.Bytes, Files: p.Files, Freeable: freeable, Items: len(p.Items), Busy: nonEmpty(p.Busy), Parts: parts}
}

func removeCandidate(c Candidate) (int64, bool) {
	real, ok := fsutil.SafeChild(c.Root, c.Name, c.Dir)
	if !ok {
		return 0, false
	}
	if c.Dir {
		fsutil.RemoveTree(real)
	} else {
		_ = fsutil.UnlinkFile(real)
	}
	if !fsutil.Lexists(real) {
		return c.Size, true
	}
	return max(0, c.Size-Measure(real, map[Inode]bool{}).Bytes), true
}

// PlanDef 是一类存储占用统计/清理计划的登记项。
type PlanDef struct {
	Key  string
	Plan func(*Ctx) *Plan
}

// Provider 是一种引擎向存储页提供的清理计划、项目列表与会话占用接口。
type Provider interface {
	StoragePlans() []PlanDef
	StorageProjects(ctx *Ctx) []Project
	StorageSessions(ctx *Ctx, project string) (ProjectUsage, bool, error)
}

// AllPlans 按固定顺序汇总 Zeta 公共项、各工具注册项与系统缓存项。
func AllPlans(providers []Provider) []PlanDef {
	plans := []PlanDef{
		{"zeta-files", PlanZetaFiles},
		{"zeta-hosts", PlanZetaHosts},
	}
	for _, p := range providers {
		plans = append(plans, p.StoragePlans()...)
	}
	return append(plans,
		PlanDef{"apt", PlanApt},
		PlanDef{"npm", PlanNpm},
		PlanDef{"pip", PlanPip},
		PlanDef{"tmp", PlanTmp},
	)
}

func FindPlan(providers []Provider, key string) func(*Ctx) *Plan {
	for _, p := range AllPlans(providers) {
		if p.Key == key {
			return p.Plan
		}
	}
	return nil
}

// Cleanable：能清的类别（apt 要 root 删，这里只统计）。
func Cleanable(providers []Provider, key string) bool {
	return key != "apt" && FindPlan(providers, key) != nil
}

// Report 是存储页的统计（storage.scan）。
type Report struct {
	Kinds    []Kind    `json:"kinds"`
	Projects []Project `json:"projects"`
}

// Project 是存储页的一个项目条目。
type Project struct {
	Dir      string `json:"dir"`
	Bytes    int64  `json:"bytes"`
	Files    int64  `json:"files"`
	Sessions int    `json:"sessions"`
	Cwd      string `json:"cwd"`
}

// SessionUsage 是项目里的一个会话占用。
type SessionUsage struct {
	ID      string `json:"id"`
	File    string `json:"file"`
	Bytes   int64  `json:"bytes"`
	Updated int64  `json:"updated"`
	Live    bool   `json:"live"`
}

// ProjectUsage 是一个项目里各会话的占用（storage.sessions）。
type ProjectUsage struct {
	Sessions []SessionUsage `json:"sessions"`
	Rest     int64          `json:"rest"`
}

// Cleaned 是清理一类的结果（storage.clean）。
type Cleaned struct {
	Key     string  `json:"key"`
	Freed   int64   `json:"freed"`
	Removed int64   `json:"removed"`
	Failed  int64   `json:"failed"`
	Busy    *string `json:"busy"`
}

// Scan 统计各类和各工具的项目。
func Scan(paths HostPaths, providers []Provider, keep []string) Report {
	r, _ := ScanContext(context.Background(), paths, providers, keep)
	return r
}

// ScanContext 同 Scan，在各分类与工具间响应 ctx 取消。
func ScanContext(ctx context.Context, paths HostPaths, providers []Provider, keep []string) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	sctx := NewCtx(paths, keep)
	r := Report{Kinds: []Kind{}, Projects: []Project{}}
	for _, p := range AllPlans(providers) {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		r.Kinds = append(r.Kinds, safeReport(sctx, p.Key, p.Plan))
	}
	for _, pr := range providers {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		r.Projects = append(r.Projects, pr.StorageProjects(sctx)...)
	}
	return r, nil
}

func safeReport(ctx *Ctx, key string, planOf func(*Ctx) *Plan) (report Kind) {
	defer func() {
		if recover() != nil {
			report = Kind{Key: key, Parts: []Part{}, Error: true}
		}
	}()
	return planOf(ctx).Report(key)
}

// Sessions 遍历各工具的 Provider，量对应项目 project 里每个会话的占用。
func Sessions(paths HostPaths, providers []Provider, project string, keep []string) (ProjectUsage, error) {
	return SessionsContext(context.Background(), paths, providers, project, keep)
}

// SessionsContext 同 Sessions，在遍历各工具 Provider 时响应 ctx 取消。
func SessionsContext(ctx context.Context, paths HostPaths, providers []Provider, project string, keep []string) (ProjectUsage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ProjectUsage{}, err
	}
	sctx := NewCtx(paths, keep)
	for _, pr := range providers {
		if err := ctx.Err(); err != nil {
			return ProjectUsage{}, err
		}
		u, ok, err := pr.StorageSessions(sctx, project)
		if err != nil {
			return ProjectUsage{}, err
		}
		if ok {
			return u, nil
		}
	}
	return ProjectUsage{}, errors.New("no such project")
}

// Clean 清掉一类（key 要是 Cleanable 的）里能安全删的。
func Clean(paths HostPaths, providers []Provider, key string, keep []string) Cleaned {
	r, _ := CleanContext(context.Background(), paths, providers, key, keep)
	return r
}

// CleanContext 同 Clean，在逐项清理前响应 ctx 取消。
func CleanContext(ctx context.Context, paths HostPaths, providers []Provider, key string, keep []string) (Cleaned, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Cleaned{}, err
	}
	p := FindPlan(providers, key)(NewCtx(paths, keep))
	r := Cleaned{Key: key, Busy: nonEmpty(p.Busy)}
	if p.Busy != "" {
		return r, nil
	}
	for _, c := range p.Items {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if done, ok := removeCandidate(c); ok {
			r.Freed += done
			r.Removed++
		} else {
			r.Failed++
		}
	}
	for _, pr := range p.Prune {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if _, ok := fsutil.SafeChild(pr[0], pr[1], true); ok && len(fsutil.Children(fsutil.JoinPath(pr[0], pr[1]))) == 0 {
			_ = syscall.Rmdir(fsutil.JoinPath(pr[0], pr[1]))
		}
	}
	return r, nil
}
