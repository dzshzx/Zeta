// Package dirpicker 统一封装远程主机目录选择器的跨端纯状态与规则：
// 路径规整、上级/子目录拼接、快捷入口（默认/家/根 + 去重后的最近会话目录）、
// 隐藏文件夹过滤（默认关）、五种展示状态与确认按钮可用性、以及选定时核对（DirChecker）的三种结果处理。
// 桌面版直接持有 State，中枢（hub、hub/mobile）共用本包的类型与规则函数。
package dirpicker

import (
	"cmp"
	"path"
	"strings"

	"github.com/dzshzx/Zeta/hub/locales"
)

// MaxRecent 是快捷入口里最多列出的最近会话目录个数（不含固定的默认/家/根三项）。
const MaxRecent = 6

// ShortcutKind 区分快捷入口的种类，供界面按各自词表为固定三项渲染标签、为最近项画时钟图标。
type ShortcutKind string

const (
	ShortcutDefault ShortcutKind = "default"
	ShortcutHome    ShortcutKind = "home"
	ShortcutRoot    ShortcutKind = "root"
	ShortcutRecent  ShortcutKind = "recent"
)

// ProblemKind 标明目录进不去的具体原因（对应核心 files.ls 错误码及路径格式校验）。
type ProblemKind string

const (
	ProblemNone    ProblemKind = ""
	ProblemMissing ProblemKind = "missing"
	ProblemNotDir  ProblemKind = "not_dir"
	ProblemDenied  ProblemKind = "denied"
	ProblemInvalid ProblemKind = "invalid"
	ProblemError   ProblemKind = "error"
)

// Status 是目录选择器列表区和按钮当前所处的视觉状态。
type Status int

const (
	// StatusReady：正常浏览（Truncated 为真时表示文件夹超过 2000 个，列表末尾显示截断提示）。
	StatusReady Status = iota
	// StatusEditing：路径栏有尚未按「前往」提交的修改；原列表变淡，「使用此目录」置灰。
	StatusEditing
	// StatusProblem：目录不存在、不是目录、无权限或路径格式无效；只留「上级目录」与红字原因，「使用此目录」置灰。
	StatusProblem
	// StatusUnreachable：连不上设备或「连接」已关闭；显示原因、重试与「无法浏览时仍可直接输入路径」，「使用此目录」可用。
	StatusUnreachable
)

// Mode 决定选定目录时核对查不成（连不上或「连接」关着）的处理方式。
type Mode int

const (
	// ModeNewChat：新对话的工作目录。查不成时照常用该目录开新对话。
	ModeNewChat Mode = iota
	// ModeDefaultCwd：设备的默认工作目录。查不成或「连接」关着时询问「仍然保存」还是取消。
	ModeDefaultCwd
)

// ConfirmAction 是选定时核对（ApplyCheck）给出的下一步动作。
type ConfirmAction int

const (
	// ConfirmAccept：通过核对（或新对话模式下查不成仍放行），可以关闭选择器并使用该目录。
	ConfirmAccept ConfirmAction = iota
	// ConfirmBlocked：目录进不去，原因已写进状态的 Problem，选择器不关闭。
	ConfirmBlocked
	// ConfirmAskSave：默认工作目录模式下连不上或「连接」关着，由界面弹窗问「仍然保存」还是取消。
	ConfirmAskSave
)

// Entry 是列目录返回的一个子文件夹（含指向目录的符号链接）。
type Entry struct {
	Name   string `json:"name"`
	Target string `json:"target,omitempty"`
}

// Shortcut 是路径栏下方的一枚快捷入口芯片。
// 固定三项（default/home/root）的 Label 为空，由各端按 Kind 取各自多语言词表渲染；
// recent 的 Label 已按规则算好（最后一段，重名时取最后两段）。
type Shortcut struct {
	Kind  ShortcutKind `json:"kind"`
	Path  string       `json:"path"`
	Label string       `json:"label,omitempty"`
}

// ListResult 是一次按设备列文件夹的结果。
type ListResult struct {
	Path        string
	Entries     []Entry
	Total       int
	Truncated   bool
	ProblemKind ProblemKind
	Problem     string
	Unreachable string
	Off         bool
}

// CheckResult 是选定时调用 DirChecker 核对目录的结果。
type CheckResult struct {
	Path      string
	Problem   string
	Unchecked string
	Off       bool
}

// Config 是建一个目录选择器状态所需的初始参数。
type Config struct {
	Mode       Mode
	Current    string   // 当前值（新对话的工作目录或已存的默认工作目录），空时退回默认目录或家目录
	DefaultCwd string   // 设备的默认工作目录
	Home       string   // 设备的家目录
	Recent     []string // 该设备最近会话的工作目录（已按最近更新从新到旧排好）
}

// State 是目录选择器的全部界面状态。每次打开须新建一份，ShowHidden 恒从 false 开始、不持久保存。
type State struct {
	Mode        Mode
	Home        string
	DefaultCwd  string
	Path        string
	Input       string
	Loading     bool
	Checking    bool
	Entries     []Entry
	Total       int
	Truncated   bool
	ProblemKind ProblemKind
	Problem     string
	Unreachable string
	ShowHidden  bool
	Shortcuts   []Shortcut

	dirty    bool
	listSeq  uint64
	checkSeq uint64

	visValid bool
	visShow  bool
	visSrc   []Entry
	visible  []Entry
}

// New 创建一份目录选择器状态。初始路径按「当前值 → 默认目录 → 家目录 → /」确定，显示隐藏文件夹默认关闭。
func New(cfg Config) *State {
	initial := InitialPath(cfg.Current, cfg.DefaultCwd, cfg.Home)
	return &State{
		Mode:       cfg.Mode,
		Home:       cfg.Home,
		DefaultCwd: cfg.DefaultCwd,
		Path:       initial,
		Input:      initial,
		Entries:    []Entry{},
		Shortcuts:  BuildShortcuts(cfg.DefaultCwd, cfg.Home, cfg.Recent),
	}
}

// NormalizePath 把输入的目录规整成 POSIX 绝对路径：~ 与 ~/ 展开为 home；不是绝对路径（或 home 无效）时返回 false。
func NormalizePath(text, home string) (string, bool) {
	p := strings.TrimSpace(text)
	switch {
	case p == "~":
		if !strings.HasPrefix(home, "/") {
			return "", false
		}
		p = home
	case strings.HasPrefix(p, "~/"):
		if !strings.HasPrefix(home, "/") {
			return "", false
		}
		p = strings.TrimRight(home, "/") + p[1:]
	case !strings.HasPrefix(p, "/"):
		return "", false
	}
	return path.Clean(p), true
}

// ParentPath 返回 p 的上级目录；已在 "/" 或空串时返回空串。
func ParentPath(p string) string {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") {
		return ""
	}
	clean := path.Clean(p)
	if clean == "/" {
		return ""
	}
	return path.Dir(clean)
}

// ChildPath 返回 parent 下名为 name 的子目录路径。
func ChildPath(parent, name string) string {
	if !strings.HasPrefix(parent, "/") {
		parent = "/"
	}
	return path.Clean(path.Join(parent, name))
}

// InitialPath 计算打开选择器时停在的初始目录：优先 current，空或无效时依次回落到 defaultCwd、home、"/"。
func InitialPath(current, defaultCwd, home string) string {
	for _, raw := range []string{current, defaultCwd, home} {
		if p, ok := NormalizePath(raw, home); ok {
			return p
		}
	}
	return "/"
}

// IsHidden 判断文件夹名是否为隐藏文件夹（以点开头）。
func IsHidden(name string) bool { return strings.HasPrefix(name, ".") }

// VisibleEntries 按 showHidden 过滤文件夹列表，返回新切片（不修改原切片）。
func VisibleEntries(entries []Entry, showHidden bool) []Entry {
	if len(entries) == 0 {
		return []Entry{}
	}
	if showHidden {
		out := make([]Entry, len(entries))
		copy(out, entries)
		return out
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if !IsHidden(e.Name) {
			out = append(out, e)
		}
	}
	return out
}

// BuildShortcuts 构造快捷入口：前三个固定为默认目录、家目录、根目录，
// 其后是去重后的最近会话目录（最多 MaxRecent 个，与前三个重复的不列；只显示最后一段，重名时显示最后两段）。
func BuildShortcuts(defaultCwd, home string, recent []string) []Shortcut {
	out := make([]Shortcut, 0, 3+MaxRecent)
	seen := map[string]bool{}
	if p, ok := NormalizePath(cmp.Or(defaultCwd, home), home); ok {
		out = append(out, Shortcut{Kind: ShortcutDefault, Path: p})
		seen[p] = true
	}
	if p, ok := NormalizePath(home, home); ok {
		out = append(out, Shortcut{Kind: ShortcutHome, Path: p})
		seen[p] = true
	}
	out = append(out, Shortcut{Kind: ShortcutRoot, Path: "/"})
	seen["/"] = true

	recentPaths := make([]string, 0, MaxRecent)
	for _, raw := range recent {
		if len(recentPaths) >= MaxRecent {
			break
		}
		p, ok := NormalizePath(raw, home)
		if !ok || seen[p] {
			continue
		}
		seen[p] = true
		recentPaths = append(recentPaths, p)
	}
	baseCount := map[string]int{}
	for _, p := range recentPaths {
		baseCount[path.Base(p)]++
	}
	for _, p := range recentPaths {
		base := path.Base(p)
		label := base
		if baseCount[base] > 1 {
			label = lastTwoSegments(p)
		}
		out = append(out, Shortcut{Kind: ShortcutRecent, Path: p, Label: label})
	}
	return out
}

func lastTwoSegments(p string) string {
	clean := path.Clean(p)
	dir := path.Dir(clean)
	if dir == "/" || dir == "." {
		return clean
	}
	return path.Base(dir) + "/" + path.Base(clean)
}

// Status 返回当前选择器应展示的视觉状态。
func (s *State) Status() Status {
	switch {
	case s.Unreachable != "":
		return StatusUnreachable
	case s.dirty:
		return StatusEditing
	case s.Problem != "":
		return StatusProblem
	default:
		return StatusReady
	}
}

// HasUncommittedInput 报告路径栏是否有尚未按「前往」提交的修改。
func (s *State) HasUncommittedInput() bool { return s.dirty }

// DimList 报告列表区域是否应变淡（路径栏有未提交修改且当前存在可浏览列表时）。
func (s *State) DimList() bool { return s.Status() == StatusEditing && s.Problem == "" }

// CanGoUp 报告是否显示「上级目录」（根目录 "/" 时不显示）。
func (s *State) CanGoUp() bool { return ParentPath(s.Path) != "" }

// Parent 返回当前目录的上级路径；在 "/" 时为空串。
func (s *State) Parent() string { return ParentPath(s.Path) }

// CanConfirm 报告「使用此目录」/「使用」按钮当前是否可点击。
func (s *State) CanConfirm() bool {
	if s.Loading || s.Checking {
		return false
	}
	_, ok := s.ConfirmPath()
	return ok
}

// ConfirmPath 返回当前点击「使用此目录」要选定的规整绝对路径。
func (s *State) ConfirmPath() (string, bool) {
	switch s.Status() {
	case StatusReady:
		if s.Path == "" {
			return "", false
		}
		return s.Path, true
	case StatusUnreachable:
		return NormalizePath(s.Input, s.Home)
	default:
		return "", false
	}
}

// VisibleEntries 返回按 ShowHidden 过滤后的当前文件夹列表（结果按源切片与开关缓存，供每帧渲染直接读取）。
func (s *State) VisibleEntries() []Entry {
	sameSrc := len(s.visSrc) == len(s.Entries) && (len(s.Entries) == 0 || &s.visSrc[0] == &s.Entries[0])
	if s.visValid && s.visShow == s.ShowHidden && sameSrc {
		return s.visible
	}
	s.visible = VisibleEntries(s.Entries, s.ShowHidden)
	s.visSrc = s.Entries
	s.visShow = s.ShowHidden
	s.visValid = true
	return s.visible
}

// SetShowHidden 切换「显示隐藏文件夹」开关（仅当次生效，不持久保存）。
func (s *State) SetShowHidden(show bool) { s.ShowHidden = show }

// SetInput 更新路径栏的当前文本，并同步未提交修改标记。
// 处于 ProblemInvalid（上一次提交非法路径，Path 仍留在旧路径）时，只要文本改动就标为未提交，
// 避免改回旧路径时仍停在 ProblemInvalid 且无法再次点「前往」。
func (s *State) SetInput(text string) {
	changed := text != s.Input
	s.Input = text
	if s.ProblemKind == ProblemInvalid {
		if changed {
			s.dirty = true
		}
		return
	}
	s.dirty = strings.TrimSpace(text) != s.Path
}

// BeginLoad 准备前往 rawPath：先规整路径，无效时直接在列表区报路径格式错误；
// 有效时更新 Path/Input、标记加载中并返回递增的请求序号 seq（供 ApplyList 忽略过时回包）。
func (s *State) BeginLoad(rawPath string) (string, uint64, bool) {
	s.Checking = false
	s.checkSeq++
	s.listSeq++
	norm, ok := NormalizePath(rawPath, s.Home)
	if !ok {
		s.dirty = false
		s.Loading = false
		s.Entries = []Entry{}
		s.Total = 0
		s.Truncated = false
		s.Unreachable = ""
		s.ProblemKind = ProblemInvalid
		s.Problem = locales.MobileCwdNotAbsolute()
		return "", 0, false
	}
	s.Path = norm
	s.Input = norm
	s.dirty = false
	s.Loading = true
	s.ProblemKind = ProblemNone
	s.Problem = ""
	s.Unreachable = ""
	return norm, s.listSeq, true
}

// SubmitInput 提交路径栏里的当前输入（「前往」/回车）。
func (s *State) SubmitInput() (string, uint64, bool) { return s.BeginLoad(s.Input) }

// Enter 进入当前目录下的子文件夹 name。
func (s *State) Enter(name string) (string, uint64, bool) {
	return s.BeginLoad(ChildPath(s.Path, name))
}

// GoUp 回到上级目录；已在 "/" 时什么也不做。
func (s *State) GoUp() (string, uint64, bool) {
	p := s.Parent()
	if p == "" {
		return "", 0, false
	}
	return s.BeginLoad(p)
}

// Reload 刷新当前目录（连不上且路径栏改成了有效路径时，按修改后的路径重试）。
func (s *State) Reload() (string, uint64, bool) {
	target := s.Path
	if s.Status() == StatusUnreachable && s.dirty {
		if norm, ok := NormalizePath(s.Input, s.Home); ok {
			target = norm
		}
	}
	return s.BeginLoad(target)
}

// ApplyList 应用一次列目录回包。若 seq 已过时则忽略并返回 false。
func (s *State) ApplyList(seq uint64, res ListResult) bool {
	if seq != s.listSeq {
		return false
	}
	s.Loading = false
	if res.Path != "" {
		s.Path = res.Path
		if !s.dirty {
			s.Input = res.Path
		}
	}
	s.ProblemKind = res.ProblemKind
	s.Problem = res.Problem
	s.Unreachable = res.Unreachable
	if res.Problem != "" || res.Unreachable != "" {
		s.Entries = []Entry{}
		s.Total = 0
		s.Truncated = false
		return true
	}
	if res.Entries == nil {
		s.Entries = []Entry{}
	} else {
		s.Entries = res.Entries
	}
	s.Total = res.Total
	s.Truncated = res.Truncated
	return true
}

// BeginCheck 开始选定目录前的 DirChecker 核对，返回待核对路径和请求序号。
func (s *State) BeginCheck() (string, uint64, bool) {
	if s.Loading || s.Checking {
		return "", 0, false
	}
	p, ok := s.ConfirmPath()
	if !ok {
		return "", 0, false
	}
	s.Checking = true
	s.checkSeq++
	return p, s.checkSeq, true
}

// ApplyCheck 应用一次选定核对结果。seq 过时时返回 ok=false。
// 返回 ConfirmBlocked 时已把原因写入 Problem 并切到 StatusProblem，调用方保持选择器打开；
// 返回 ConfirmAskSave 时由调用方弹窗询问「仍然保存」；返回 ConfirmAccept 时直接采纳该路径。
func (s *State) ApplyCheck(seq uint64, res CheckResult) (ConfirmAction, bool) {
	if seq != s.checkSeq {
		return 0, false
	}
	s.Checking = false
	if res.Problem != "" {
		if res.Path != "" {
			s.Path = res.Path
			s.Input = res.Path
		}
		s.dirty = false
		s.Entries = []Entry{}
		s.Total = 0
		s.Truncated = false
		s.Unreachable = ""
		s.ProblemKind = ProblemDenied
		s.Problem = res.Problem
		return ConfirmBlocked, true
	}
	if res.Off || res.Unchecked != "" {
		if s.Mode == ModeDefaultCwd {
			return ConfirmAskSave, true
		}
		return ConfirmAccept, true
	}
	return ConfirmAccept, true
}
