package claudecfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// AgyHookEvents 是 Antigravity hooks.json 支持的生命周期事件顺序。
var AgyHookEvents = sessionproto.AgyHookEvents

// AgyHookCommand 是一条钩子命令。
type AgyHookCommand struct {
	Type    string `json:"type,omitempty"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

// AgyHookMatcher 是一条按工具名/模式匹配的规则组（PreToolUse/PostToolUse）。
type AgyHookMatcher struct {
	Matcher string           `json:"matcher,omitempty"`
	Hooks   []AgyHookCommand `json:"hooks"`
}

// AgyHookEntry 是 hooks.json 中的一个命名钩子条目。
type AgyHookEntry struct {
	Name           string           `json:"name"`
	Scope          string           `json:"scope"` // "user" | "project" | "plugin"
	Plugin         string           `json:"plugin,omitempty"`
	ReadOnly       bool             `json:"readOnly,omitempty"`
	Enabled        bool             `json:"enabled"`
	Event          string           `json:"event"`
	Matcher        string           `json:"matcher,omitempty"`
	Command        string           `json:"command"`
	Timeout        int              `json:"timeout,omitempty"`
	Events         []string         `json:"events,omitempty"`
	CommandCount   int              `json:"commandCount"`
	Rev            string           `json:"rev"` // 这条内容的校验值，保存和删除时带回来，认出它被改过或挪了位置
	PreToolUse     []AgyHookMatcher `json:"preToolUse,omitempty"`
	PostToolUse    []AgyHookMatcher `json:"postToolUse,omitempty"`
	SessionStart   []AgyHookCommand `json:"sessionStart,omitempty"`
	PreInvocation  []AgyHookCommand `json:"preInvocation,omitempty"`
	PostInvocation []AgyHookCommand `json:"postInvocation,omitempty"`
	Stop           []AgyHookCommand `json:"stop,omitempty"`
}

// AgyHookDraft 用于新建或修改 user/project 级钩子。
type AgyHookDraft struct {
	OriginalName string `json:"originalName,omitempty"` // 空是新建
	OriginalRev  string `json:"originalRev,omitempty"`  // 打开编辑时的 Rev；空时只按名字找
	Name         string `json:"name"`
	Scope        string `json:"scope"` // "user" | "project"
	Enabled      bool   `json:"enabled"`
	Event        string `json:"event"`
	Matcher      string `json:"matcher,omitempty"`
	Command      string `json:"command"`
	Timeout      int    `json:"timeout,omitempty"`
}

// AgyHooksView 是 `config.hooks.read` 返回的聚合视图。
type AgyHooksView struct {
	UserPath    string         `json:"userPath"`
	ProjectPath string         `json:"projectPath,omitempty"`
	Disabled    bool           `json:"disabled,omitempty"` // 仅支持全局开关的工具（Claude Code、Codex）当前是否已全局禁用钩子
	Hooks       []AgyHookEntry `json:"hooks"`
}

func agyUserHooksPath(home string) string {
	return agyConfigDir(home) + "/hooks.json"
}

func agyProjectHooksPathForRoot(wsRoot string) string {
	if wsRoot == "" {
		return ""
	}
	return agyWorkspaceConfigPath(wsRoot, "hooks.json", false)
}

func agyHooksWorkspaceRoot(cwd, home string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	return agyWorkspaceRoot(cwd, home)
}

// ReadHooks 按 harnessSpec 读取钩子视图。
func (s *Store) ReadHooks(cwd string) (AgyHooksView, error) {
	if s.spec.hooks == nil {
		return AgyHooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.read(s, cwd)
}

func (s *Store) agyReadHooks(cwd string) (AgyHooksView, error) {
	return s.agyReadHooksForRoot(agyHooksWorkspaceRoot(cwd, s.Home()))
}

func (s *Store) agyReadHooksForRoot(wsRoot string) (AgyHooksView, error) {
	userPath := agyUserHooksPath(s.home)
	projectPath := agyProjectHooksPathForRoot(wsRoot)
	out := AgyHooksView{
		UserPath:    userPath,
		ProjectPath: projectPath,
		Hooks:       []AgyHookEntry{},
	}
	userHooks, err := s.loadHooksFile(userPath, "user", "", false)
	if err != nil {
		return out, err
	}
	out.Hooks = append(out.Hooks, userHooks...)
	if projectPath != "" {
		projHooks, err := s.loadHooksFile(projectPath, "project", "", false)
		if err != nil {
			return out, err
		}
		out.Hooks = append(out.Hooks, projHooks...)
	}
	out.Hooks = append(out.Hooks, s.loadPluginHooks(wsRoot)...)
	return out, nil
}

// SetHookEnabled 按 harnessSpec 切换钩子的启用状态。
func (s *Store) SetHookEnabled(cwd, scope, name string, enabled bool) (AgyHooksView, error) {
	if s.spec.hooks == nil {
		return AgyHooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.setEnabled(s, cwd, scope, name, enabled)
}

func (s *Store) mutateAgyHooks(cwd, scope string, validate func() error, fn func(map[string]any) error) (AgyHooksView, error) {
	wsRoot := agyHooksWorkspaceRoot(cwd, s.Home())
	path, err := s.writableHooksPath(wsRoot, scope)
	if err != nil {
		return AgyHooksView{}, err
	}
	if err := validate(); err != nil {
		return AgyHooksView{}, err
	}
	if err := s.mutateJSONMap(s.fileEditor(path), path, fn); err != nil {
		return AgyHooksView{}, err
	}
	return s.agyReadHooksForRoot(wsRoot)
}

func (s *Store) agySetHookEnabled(cwd, scope, name string, enabled bool) (AgyHooksView, error) {
	name = strings.TrimSpace(name)
	return s.mutateAgyHooks(cwd, scope, func() error {
		if name == "" {
			return locales.Err("cfgHookNameEmpty")
		}
		return nil
	}, func(m map[string]any) error {
		entry := subMap(m, name)
		if entry == nil {
			return locales.Err("cfgHookNotFound", "name", name)
		}
		entry["enabled"] = enabled
		return nil
	})
}

// SaveHook 按 harnessSpec 新建或更新 user 或 project 级钩子。
func (s *Store) SaveHook(cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	if s.spec.hooks == nil {
		return AgyHooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.save(s, cwd, draft)
}

func (s *Store) agySaveHook(cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	name := strings.TrimSpace(draft.Name)
	event := strings.TrimSpace(draft.Event)
	cmd := strings.TrimSpace(draft.Command)
	return s.mutateAgyHooks(cwd, draft.Scope, func() error {
		if name == "" || cmd == "" {
			return locales.Err("cfgHookNameCmdEmpty")
		}
		if !slices.Contains(AgyHookEvents, event) {
			return locales.Err("cfgHookUnsupportedEvent", "event", event)
		}
		return nil
	}, func(m map[string]any) error {
		orig := strings.TrimSpace(draft.OriginalName)
		var existing map[string]any
		if orig != "" {
			if existing = subMap(m, orig); existing == nil {
				return locales.Err("cfgHookNotFound", "name", orig)
			}
			if draft.OriginalRev != "" && hookRev(existing) != draft.OriginalRev {
				return locales.Err("cfgHookChanged", "name", orig)
			}
		}
		if _, taken := m[name]; taken && name != orig {
			return locales.Err("cfgHookNameTaken", "name", name)
		}
		if orig != "" {
			delete(m, orig)
		}
		m[name] = mergeHookDraft(existing, draft, event, cmd)
		return nil
	})
}

// DeleteHook 按 harnessSpec 删除 user 或 project 级钩子；rev 是列出时的 AgyHookEntry.Rev，空时只按名字找。
func (s *Store) DeleteHook(cwd, scope, name, rev string) (AgyHooksView, error) {
	if s.spec.hooks == nil {
		return AgyHooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.delete(s, cwd, scope, name, rev)
}

func (s *Store) agyDeleteHook(cwd, scope, name, rev string) (AgyHooksView, error) {
	name = strings.TrimSpace(name)
	return s.mutateAgyHooks(cwd, scope, func() error {
		if name == "" {
			return locales.Err("cfgHookNameEmpty")
		}
		return nil
	}, func(m map[string]any) error {
		if existing := subMap(m, name); existing != nil && rev != "" && hookRev(existing) != rev {
			return locales.Err("cfgHookChanged", "name", name)
		}
		delete(m, name)
		return nil
	})
}

func writableHooksPathFor(scope, userPath, projectPath string) (string, error) {
	switch strings.TrimSpace(scope) {
	case "", "user":
		return userPath, nil
	case "project":
		if projectPath == "" {
			return "", locales.Err("cfgHookNoCwd")
		}
		return projectPath, nil
	default:
		return "", locales.Err("cfgHookPluginReadOnly")
	}
}

func (s *Store) writableHooksPath(wsRoot, scope string) (string, error) {
	return writableHooksPathFor(scope, agyUserHooksPath(s.home), agyProjectHooksPathForRoot(wsRoot))
}

func (s *Store) loadPluginHooks(wsRoot string) []AgyHookEntry {
	var out []AgyHookEntry
	out = append(out, s.loadPluginHooksDir(filepath.Join(agyConfigDir(s.Home()), "plugins"), s.agyDisabledPlugins())...)
	if wsRoot != "" {
		out = append(out, s.loadPluginHooksDir(filepath.Join(wsRoot, ".agents", "plugins"), nil)...)
	}
	return out
}

func (s *Store) loadPluginHooksDir(dir string, disabled map[string]bool) []AgyHookEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []AgyHookEntry
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".") || disabled[name] {
			continue
		}
		pluginDir := filepath.Join(dir, name)
		if st, err := os.Stat(pluginDir); err != nil || !st.IsDir() {
			continue
		}
		hooks, err := s.loadHooksFile(filepath.Join(pluginDir, "hooks.json"), "plugin", name, true)
		if err == nil {
			out = append(out, hooks...)
		}
	}
	return out
}

func (s *Store) loadHooksFile(path, scope, plugin string, readOnly bool) ([]AgyHookEntry, error) {
	m, err := s.readJSONMap(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]AgyHookEntry, 0, len(names))
	for _, name := range names {
		raw := subMap(m, name)
		if raw == nil {
			continue
		}
		out = append(out, parseHookEntry(name, scope, plugin, readOnly, raw))
	}
	return out, nil
}

func parseHookEntry(name, scope, plugin string, readOnly bool, raw map[string]any) AgyHookEntry {
	enabled := true
	if v, ok := raw["enabled"].(bool); ok {
		enabled = v
	}
	entry := AgyHookEntry{
		Name:     name,
		Scope:    scope,
		Plugin:   plugin,
		ReadOnly: readOnly,
		Enabled:  enabled,
		Rev:      hookRev(raw),
	}
	for _, ev := range AgyHookEvents {
		v, ok := raw[ev]
		if !ok {
			continue
		}
		buf, err := json.Marshal(v)
		if err != nil {
			continue
		}
		entry.Events = append(entry.Events, ev)
		populateHookEvent(&entry, ev, buf)
	}
	return entry
}

func isAgyMatcherEvent(event string) bool { return event == "PreToolUse" || event == "PostToolUse" }

// hookRev 是一条钩子内容的校验值（键的顺序不影响）。
func hookRev(raw map[string]any) string {
	data, err := json.Marshal(raw)
	if err != nil {
		return ""
	}
	return sha256Hex(data)[:16]
}

func populateHookEvent(entry *AgyHookEntry, ev string, buf []byte) {
	if isAgyMatcherEvent(ev) {
		var matchers []AgyHookMatcher
		if json.Unmarshal(buf, &matchers) != nil {
			return
		}
		if ev == "PreToolUse" {
			entry.PreToolUse = matchers
		} else {
			entry.PostToolUse = matchers
		}
		for _, m := range matchers {
			entry.CommandCount += len(m.Hooks)
			if entry.Event == "" && len(m.Hooks) > 0 {
				entry.Event = ev
				entry.Matcher = m.Matcher
				entry.Command = m.Hooks[0].Command
				entry.Timeout = m.Hooks[0].Timeout
			}
		}
		return
	}
	var cmds []AgyHookCommand
	if json.Unmarshal(buf, &cmds) != nil {
		return
	}
	switch ev {
	case "SessionStart":
		entry.SessionStart = cmds
	case "PreInvocation":
		entry.PreInvocation = cmds
	case "PostInvocation":
		entry.PostInvocation = cmds
	case "Stop":
		entry.Stop = cmds
	}
	entry.CommandCount += len(cmds)
	if entry.Event == "" && len(cmds) > 0 {
		entry.Event = ev
		entry.Command = cmds[0].Command
		entry.Timeout = cmds[0].Timeout
	}
}

func mergeHookDraft(existing map[string]any, d AgyHookDraft, event, cmd string) map[string]any {
	entry := existing
	if entry == nil {
		entry = map[string]any{}
	}
	entry["enabled"] = d.Enabled
	// 只有一条命令的改了事件，是把它挪过去；有多条的只改新事件里的，别的事件原样留着。
	if cur := parseHookEntry("", "", "", false, entry); cur.CommandCount == 1 && cur.Event != event {
		moved := entry[cur.Event]
		delete(entry, cur.Event)
		if isAgyMatcherEvent(cur.Event) == isAgyMatcherEvent(event) {
			entry[event] = moved
		}
	}
	if isAgyMatcherEvent(event) {
		entry[event] = mergeMatcherEvent(entry[event], strings.TrimSpace(d.Matcher), cmd, d.Timeout)
	} else {
		entry[event] = mergeCommandEvent(entry[event], cmd, d.Timeout)
	}
	return entry
}

func mergeMatcherEvent(raw any, matcher, cmd string, timeout int) []any {
	list, _ := raw.([]any)
	// 优先定位第一个含 hooks 的 matcher（与 populateHookEvent 展示口径一致），否则定位第一个 map 项。
	targetIdx := -1
	firstMapIdx := -1
	for i, item := range list {
		mm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if firstMapIdx < 0 {
			firstMapIdx = i
		}
		if hooks, _ := mm["hooks"].([]any); len(hooks) > 0 {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		targetIdx = firstMapIdx
	}
	if targetIdx < 0 {
		mm := map[string]any{"hooks": []any{mergeHookCommand(nil, cmd, timeout)}}
		if matcher != "" {
			mm["matcher"] = matcher
		}
		return []any{mm}
	}
	mm := list[targetIdx].(map[string]any)
	if matcher != "" {
		mm["matcher"] = matcher
	} else {
		delete(mm, "matcher")
	}
	mm["hooks"] = mergeCommandEvent(mm["hooks"], cmd, timeout)
	list[targetIdx] = mm
	return list
}

func mergeCommandEvent(raw any, cmd string, timeout int) []any {
	list, _ := raw.([]any)
	if len(list) == 0 {
		return []any{mergeHookCommand(nil, cmd, timeout)}
	}
	first, _ := list[0].(map[string]any)
	list[0] = mergeHookCommand(first, cmd, timeout)
	return list
}

func mergeHookCommand(existing map[string]any, cmd string, timeout int) map[string]any {
	hc := existing
	if hc == nil {
		hc = map[string]any{}
	}
	if t, _ := hc["type"].(string); strings.TrimSpace(t) == "" {
		hc["type"] = "command"
	}
	hc["command"] = cmd
	if timeout > 0 {
		hc["timeout"] = timeout
	} else {
		delete(hc, "timeout")
	}
	return hc
}
