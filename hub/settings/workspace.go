package settings

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 摘要的拖动范围与落盘校验使用同一组 DIP 限制。
const (
	MinSummaryWidth = 240
	MaxSummaryWidth = 480
)

const (
	keyWorkspaces     = "desktopWorkspaces"
	keySummaryPinned  = "desktopSummaryPinned"
	maxWorkspaces     = 128
	maxWorkspaceTabs  = 40
	maxWorkspaceBytes = 2 << 20
)

// Workspace 只记右栏布局。Width 是分栏时右侧宽度的比例，0 由界面按窗口大小选取。
// Collapsed 是手动收起工作区。Docked 记录这个会话是否让摘要独占一栏。
type Workspace struct {
	SummaryWidth float32        `json:"summaryWidth,omitempty"`
	Width        float32        `json:"width,omitempty"`
	Open         bool           `json:"open,omitempty"`
	Collapsed    bool           `json:"collapsed,omitempty"`
	Full         bool           `json:"full,omitempty"`
	Docked       bool           `json:"docked,omitempty"`
	Active       string         `json:"active,omitempty"`
	Tabs         []WorkspaceTab `json:"tabs,omitempty"`
}

// SummaryPinned 是桌面端所有普通对话共用的偏好。临时弹出或收起摘要不改这个值。
func (s *Settings) SummaryPinned() bool { return s.store.BoolOr(keySummaryPinned, true) }

func (s *Settings) SetSummaryPinned(on bool) error { return s.store.SetBool(keySummaryPinned, on) }

// WorkspaceTab 按显示顺序保存重开标签所需的标识。预览不写盘，标题、内容和运行状态由界面重新读取。
type WorkspaceTab struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Path    string `json:"path,omitempty"`
	Opener  string `json:"opener,omitempty"`
	AgentID string `json:"agentID,omitempty"`
	Scope   string `json:"scope,omitempty"`
	Base    string `json:"base,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Preview bool   `json:"preview,omitempty"`
}

type workspaceKey struct {
	Backend string `json:"backend"`
	Harness string `json:"harness"`
	Session string `json:"session"`
}

type workspaceRecord struct {
	workspaceKey
	Workspace
}

func (k workspaceKey) valid() bool {
	return workspaceText(k.Backend, 256) && sessionproto.ValidHarness(k.Harness) && workspaceText(k.Session, 512)
}

func workspaceText(s string, limit int) bool {
	return len(s) <= limit && strings.TrimSpace(s) != "" && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Workspace 找到对应设备、工具和会话的右栏。未分配会话号的新对话没有持久化布局。
func (s *Settings) Workspace(backend, harness, sessionID string) (Workspace, bool) {
	key := workspaceKey{backend, harness, sessionID}
	if key.valid() {
		remaining := maxWorkspaceBytes
		for i, line := range s.store.StringsOr(keyWorkspaces, nil) {
			if i >= maxWorkspaces {
				break
			}
			if len(line) > remaining {
				continue
			}
			remaining -= len(line)
			var r workspaceRecord
			if json.Unmarshal([]byte(line), &r) == nil && r.workspaceKey == key {
				return r.Workspace.clean(), true
			}
		}
	}
	return Workspace{}, false
}

// SetWorkspace 以最近保存顺序保留布局。每个会话各占字符串集合中的一项，坏掉的一项不影响其余会话。
func (s *Settings) SetWorkspace(backend, harness, sessionID string, w Workspace) error {
	key := workspaceKey{backend, harness, sessionID}
	if !key.valid() {
		return nil
	}
	raw, err := marshal(workspaceRecord{key, w.clean()})
	if err != nil {
		return err
	}
	return s.store.UpdateStrings(keyWorkspaces, func(rows []string) []string {
		return keepWorkspaces(rows, []string{string(raw)}, func(k workspaceKey) bool { return k != key })
	})
}

// DeleteWorkspace 只删除指定工具的这条会话。
func (s *Settings) DeleteWorkspace(backend, harness, sessionID string) error {
	key := workspaceKey{backend, harness, sessionID}
	return s.filterWorkspaces(func(k workspaceKey) bool { return k != key })
}

// DeleteWorkspaces 在核心确认删除后批量清理，只写一次设置文件。
func (s *Settings) DeleteWorkspaces(deleted []hostlink.Session) error {
	if len(deleted) == 0 {
		return nil
	}
	gone := make(map[workspaceKey]bool, len(deleted))
	for _, session := range deleted {
		h, err := sessionproto.ParseHarness(session.Harness)
		if err != nil {
			continue
		}
		gone[workspaceKey{session.Backend, h, session.ID}] = true
	}
	if len(gone) == 0 {
		return nil
	}
	return s.filterWorkspaces(func(k workspaceKey) bool { return !gone[k] })
}

func (s *Settings) filterWorkspaces(keep func(workspaceKey) bool) error {
	// 尚未使用桌面工作区（含手机端）时，删设备或会话不创建新设置项。
	if len(s.store.StringsOr(keyWorkspaces, nil)) == 0 {
		return nil
	}
	return s.store.UpdateStrings(keyWorkspaces, func(rows []string) []string { return keepWorkspaces(rows, nil, keep) })
}

func keepWorkspaces(rows, out []string, keep func(workspaceKey) bool) []string {
	size := 0
	if len(out) > 0 {
		size = len(out[0])
	}
	seen := make(map[workspaceKey]bool)
	for _, line := range rows {
		if len(out) == maxWorkspaces {
			break
		}
		var key workspaceKey
		if size+len(line) > maxWorkspaceBytes || json.Unmarshal([]byte(line), &key) != nil || !key.valid() || seen[key] || !keep(key) {
			continue
		}
		out = append(out, line)
		seen[key] = true
		size += len(line)
	}
	return out
}

func (w Workspace) clean() Workspace {
	if !(w.SummaryWidth >= MinSummaryWidth && w.SummaryWidth <= MaxSummaryWidth) {
		w.SummaryWidth = 0
	}
	if !(w.Width > 0 && w.Width < 1) {
		w.Width = 0
	}
	tabs := w.Tabs
	w.Tabs = nil
	seen := map[string]bool{}
	for _, t := range tabs {
		tab, ok := t.clean()
		if !ok || seen[tab.ID] {
			continue
		}
		if len(w.Tabs) == maxWorkspaceTabs {
			if seen[w.Active] {
				break
			}
			if tab.ID != w.Active {
				continue
			}
			delete(seen, w.Tabs[maxWorkspaceTabs-1].ID)
			w.Tabs = w.Tabs[:maxWorkspaceTabs-1]
		}
		seen[tab.ID] = true
		w.Tabs = append(w.Tabs, tab)
	}
	for i := range w.Tabs {
		t := &w.Tabs[i]
		if t.Opener == t.ID || !seen[t.Opener] {
			t.Opener = ""
		}
	}
	if !seen[w.Active] {
		w.Active = ""
		if len(w.Tabs) > 0 {
			w.Active = w.Tabs[0].ID
		}
	}
	return w
}

var (
	workspaceAgentID = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.:-]{0,255}$`)
	workspaceCommit  = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)
)

func (t WorkspaceTab) clean() (WorkspaceTab, bool) {
	if t.Preview {
		return WorkspaceTab{}, false
	}
	tab := WorkspaceTab{Kind: t.Kind, ID: t.Kind, Opener: t.Opener}
	switch t.Kind {
	case "tasks", "plan", "files", "artifacts":
	case "agents", "agent":
		if workspaceAgentID.MatchString(t.AgentID) {
			tab.AgentID = t.AgentID
		}
		if t.Kind == "agent" {
			if tab.AgentID == "" {
				return WorkspaceTab{}, false
			}
			tab.ID = "agent:" + tab.AgentID
		}
	case "doc", "web":
		// 主机文件入口接受绝对路径和主目录下的路径，不允许 URL 和未规整的相对路径。
		if !workspaceText(t.Path, 4096) || !(path.IsAbs(t.Path) || strings.HasPrefix(t.Path, "~/")) || path.Clean(t.Path) != t.Path || t.Path == "/" {
			return WorkspaceTab{}, false
		}
		tab.Path = t.Path
		tab.ID = "doc:" + tab.Path
	case "review":
		switch t.Scope {
		case "last-turn", "uncommitted", "staged", "unstaged", "branch", "commit":
			tab.Scope = t.Scope
		}
		if validWorkspaceBase(t.Base) {
			tab.Base = t.Base
		}
		if workspaceCommit.MatchString(t.Commit) {
			tab.Commit = t.Commit
		}
		// 空引用由核心选当前提交或默认基线。非法的非空引用则不恢复对应范围。
		if (tab.Scope == "commit" && t.Commit != "" && tab.Commit == "") || (tab.Scope == "branch" && t.Base != "" && tab.Base == "") {
			tab.Scope = ""
		}
	default:
		return WorkspaceTab{}, false
	}
	return tab, t.ID == "" || t.ID == tab.ID
}

func validWorkspaceBase(ref string) bool {
	if !workspaceText(ref, 512) || strings.HasPrefix(ref, "-") || ref == "@" || strings.ContainsAny(ref, " ~^:?*[\\") ||
		strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, ".") {
		return false
	}
	for part := range strings.SplitSeq(ref, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
