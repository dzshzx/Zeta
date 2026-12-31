package harnesscfg

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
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

// HookEntry 是 hooks.json 中的一个命名钩子条目。
type HookEntry struct {
	Name             string           `json:"name"`
	Scope            string           `json:"scope"` // "user" | "project" | "plugin"
	Plugin           string           `json:"plugin,omitempty"`
	ReadOnly         bool             `json:"readOnly,omitempty"`
	Enabled          bool             `json:"enabled"`
	Event            string           `json:"event"`
	Matcher          string           `json:"matcher,omitempty"`
	Command          string           `json:"command"`
	Timeout          int              `json:"timeout,omitempty"`
	Events           []string         `json:"events,omitempty"`
	CommandCount     int              `json:"commandCount"`
	Rev              string           `json:"rev"` // 这条内容的校验值，保存和删除时带回来，认出它被改过或挪了位置
	PreToolUse       []AgyHookMatcher `json:"preToolUse,omitempty"`
	PostToolUse      []AgyHookMatcher `json:"postToolUse,omitempty"`
	SessionStart     []AgyHookCommand `json:"sessionStart,omitempty"`
	UserPromptSubmit []AgyHookCommand `json:"userPromptSubmit,omitempty"`
	PreInvocation    []AgyHookCommand `json:"preInvocation,omitempty"`
	PostInvocation   []AgyHookCommand `json:"postInvocation,omitempty"`
	Stop             []AgyHookCommand `json:"stop,omitempty"`
}

// HookDraft 用于新建或修改 user/project 级钩子。
type HookDraft struct {
	OriginalName string `json:"originalName,omitempty"` // 空是新建
	OriginalRev  string `json:"originalRev,omitempty"`  // 打开编辑时的 Rev，改已有的必带
	Name         string `json:"name"`
	Scope        string `json:"scope"` // "user" | "project"
	Enabled      bool   `json:"enabled"`
	Event        string `json:"event"`
	Matcher      string `json:"matcher,omitempty"`
	Command      string `json:"command"`
	Timeout      int    `json:"timeout,omitempty"`
}

// HooksView 是 `config.hooks.read` 返回的聚合视图。
type HooksView struct {
	UserPath    string      `json:"userPath"`
	ProjectPath string      `json:"projectPath,omitempty"`
	Disabled    bool        `json:"disabled,omitempty"` // 仅支持全局开关的工具（如 Codex）当前是否已全局禁用钩子
	Hooks       []HookEntry `json:"hooks"`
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
func (s *Store) ReadHooks(cwd string) (HooksView, error) {
	if s.spec.hooks == nil {
		return HooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.read(s, cwd)
}

func (s *Store) agyReadHooks(cwd string) (HooksView, error) {
	return s.agyReadHooksForRoot(agyHooksWorkspaceRoot(cwd, s.Home()))
}

func (s *Store) agyReadHooksForRoot(wsRoot string) (HooksView, error) {
	userPath := agyUserHooksPath(s.home)
	projectPath := agyProjectHooksPathForRoot(wsRoot)
	out := HooksView{
		UserPath:    userPath,
		ProjectPath: projectPath,
		Hooks:       []HookEntry{},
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
func (s *Store) SetHookEnabled(cwd, scope, name string, enabled bool) (HooksView, error) {
	if s.spec.hooks == nil {
		return HooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.setEnabled(s, cwd, scope, name, enabled)
}

func (s *Store) mutateAgyHooks(cwd, scope string, validate func() error, fn func(map[string]any) error) (HooksView, error) {
	wsRoot := agyHooksWorkspaceRoot(cwd, s.Home())
	path, err := s.writableHooksPath(wsRoot, scope)
	if err != nil {
		return HooksView{}, err
	}
	if err := validate(); err != nil {
		return HooksView{}, err
	}
	if err := s.mutateJSONMap(s.fileEditor(path), func(m map[string]any) error {
		if err := validateHooksMapManifestKeys(m, displayConfigPath(s.home, path)); err != nil {
			return err
		}
		return fn(m)
	}); err != nil {
		return HooksView{}, err
	}
	return s.agyReadHooksForRoot(wsRoot)
}

func (s *Store) agySetHookEnabled(cwd, scope, name string, enabled bool) (HooksView, error) {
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
func (s *Store) SaveHook(cwd string, draft HookDraft) (HooksView, error) {
	if s.spec.hooks == nil {
		return HooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.save(s, cwd, draft)
}

func (s *Store) agySaveHook(cwd string, draft HookDraft) (HooksView, error) {
	name := strings.TrimSpace(draft.Name)
	event := strings.TrimSpace(draft.Event)
	cmd := strings.TrimSpace(draft.Command)
	return s.mutateAgyHooks(cwd, draft.Scope, func() error {
		if name == "" || cmd == "" {
			return locales.Err("cfgHookNameCmdEmpty")
		}
		if slices.Contains(agyHooksDisallowedManifestKeys, name) {
			return locales.Err("cfgHookReservedName", "name", name)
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
			if hookRev(existing) != draft.OriginalRev {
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

// DeleteHook 按 harnessSpec 删除 user 或 project 级钩子；rev 是列出时的 HookEntry.Rev。
func (s *Store) DeleteHook(cwd, scope, name, rev string) (HooksView, error) {
	if s.spec.hooks == nil {
		return HooksView{}, locales.Err("errAgyConfigUnsupported")
	}
	return s.spec.hooks.delete(s, cwd, scope, name, rev)
}

func (s *Store) agyDeleteHook(cwd, scope, name, rev string) (HooksView, error) {
	name = strings.TrimSpace(name)
	return s.mutateAgyHooks(cwd, scope, func() error {
		if name == "" {
			return locales.Err("cfgHookNameEmpty")
		}
		return nil
	}, func(m map[string]any) error {
		if existing := subMap(m, name); existing != nil && hookRev(existing) != rev {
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

func (s *Store) loadPluginHooks(wsRoot string) []HookEntry {
	var out []HookEntry
	out = append(out, s.loadPluginHooksDir(filepath.Join(agyConfigDir(s.Home()), "plugins"), s.agyDisabledPlugins())...)
	if wsRoot != "" {
		out = append(out, s.loadPluginHooksDir(filepath.Join(wsRoot, ".agents", "plugins"), nil)...)
	}
	return out
}

const agentPluginsSchemaPrefix = "https://agent-plugins.org/schemas/"

// agentPluginsHookEvents 是 Agent Plugins 1.1 hooks.schema.json 支持的 5 种事件顺序（agy 1.6.2 实测）。
var agentPluginsHookEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop"}

// wrappedPluginHookEvents 是未声明 Agent Plugins $schema 的顶层 {"hooks": {...}} 插件文件支持的事件顺序。
var wrappedPluginHookEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreInvocation", "PreToolUse", "PostToolUse", "PostInvocation", "Stop",
}

func (s *Store) loadPluginHooksDir(dir string, disabled map[string]bool) []HookEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []HookEntry
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".") || disabled[name] {
			continue
		}
		pluginDir := filepath.Join(dir, name)
		if st, err := os.Stat(pluginDir); err != nil || !st.IsDir() {
			continue
		}
		out = append(out, s.loadPluginHooksFromDir(pluginDir, name)...)
	}
	return out
}

// loadPluginHooksFromDir 按 agy 1.6.2 优先级依次查找 <pluginDir>/hooks.json 与 <pluginDir>/hooks/hooks.json，
// 剥离前置 UTF-8 BOM，并兼容原生 agy 命名表与 Agent Plugins 1.1 包装格式（{"$schema": ..., "hooks": {...}}）。
func (s *Store) loadPluginHooksFromDir(pluginDir, plugin string) []HookEntry {
	candidates := []string{
		filepath.Join(pluginDir, "hooks.json"),
		filepath.Join(pluginDir, "hooks", "hooks.json"),
	}
	for _, path := range candidates {
		data, _, ok := readHead(path, int64(MaxText)+1)
		if !ok {
			continue
		}
		if len(data) > MaxText {
			return nil
		}
		m, err := parseJSONMap(agyparse.StripUTF8BOM(data), displayConfigPath(s.home, path))
		if err != nil {
			return nil
		}
		if hooksMap, isSpec, wrapped := unwrapPluginHooksMap(m); wrapped {
			return parseWrappedPluginHooks(plugin, hooksMap, isSpec)
		}
		if len(hooksManifestKeys(m)) > 0 {
			return nil
		}
		return parseHooksMap(m, "plugin", plugin, true)
	}
	return nil
}

func unwrapPluginHooksMap(m map[string]any) (hooksMap map[string]any, isSpec, wrapped bool) {
	schema := mapString(m, "$schema")
	if strings.HasPrefix(schema, agentPluginsSchemaPrefix) {
		return subMap(m, "hooks"), true, true
	}
	hooksMap = subMap(m, "hooks")
	if hooksMap == nil {
		return nil, false, false
	}
	// 顶层若存在除 "hooks" 以外的对象键，或 hooks 内部含原生条目字段 enabled，则按原生命名表解析。
	for k, v := range m {
		if k == "hooks" {
			continue
		}
		if _, isObj := v.(map[string]any); isObj {
			return nil, false, false
		}
	}
	if _, hasEnabled := hooksMap["enabled"].(bool); hasEnabled {
		return nil, false, false
	}
	for _, ev := range wrappedPluginHookEvents {
		if _, isList := hooksMap[ev].([]any); isList {
			return hooksMap, false, true
		}
	}
	return nil, false, false
}

func parseWrappedPluginHooks(plugin string, hooksMap map[string]any, isSpec bool) []HookEntry {
	if hooksMap == nil {
		return nil
	}
	events := wrappedPluginHookEvents
	if isSpec {
		events = agentPluginsHookEvents
	}
	var out []HookEntry
	for _, ev := range events {
		rawList, ok := hooksMap[ev].([]any)
		if !ok {
			continue
		}
		idx := 0
		for _, rawItem := range rawList {
			item, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			entry, ok := parseWrappedPluginHookItem(plugin, ev, idx+1, item)
			if !ok {
				continue
			}
			idx++
			out = append(out, entry)
		}
	}
	return out
}

func parseWrappedPluginHookItem(plugin, ev string, idx int, item map[string]any) (HookEntry, bool) {
	var cmds []AgyHookCommand
	if nested, ok := item["hooks"].([]any); ok {
		for _, raw := range nested {
			if m, ok := raw.(map[string]any); ok {
				if cmd, ok := parseWrappedHookCommand(m); ok {
					cmds = append(cmds, cmd)
				}
			}
		}
	} else if cmd, ok := parseWrappedHookCommand(item); ok {
		cmds = []AgyHookCommand{cmd}
	}
	if len(cmds) == 0 {
		return HookEntry{}, false
	}
	matcher := mapString(item, "matcher")
	entry := HookEntry{
		Name:         fmt.Sprintf("%s#%d", ev, idx),
		Scope:        "plugin",
		Plugin:       plugin,
		ReadOnly:     true,
		Enabled:      true,
		Event:        ev,
		Matcher:      matcher,
		Command:      cmds[0].Command,
		Timeout:      cmds[0].Timeout,
		Events:       []string{ev},
		CommandCount: len(cmds),
		Rev:          hookRev(item),
	}
	assignWrappedHookEvent(&entry, ev, matcher, cmds)
	return entry, true
}

func parseWrappedHookCommand(item map[string]any) (AgyHookCommand, bool) {
	cmd := mapString(item, "command")
	if cmd == "" {
		return AgyHookCommand{}, false
	}
	args := rawStringSlice(item, "args")
	timeout := mapPositiveInt(item, "timeout_seconds")
	if timeout == 0 {
		timeout = mapPositiveInt(item, "timeout")
	}
	typ := mapString(item, "type")
	if typ == "" {
		typ = "command"
	}
	return AgyHookCommand{
		Type:    typ,
		Command: formatSpecHookCommand(cmd, args),
		Timeout: timeout,
	}, true
}

func assignCommandHookEvent(entry *HookEntry, ev string, cmds []AgyHookCommand) {
	switch ev {
	case "SessionStart":
		entry.SessionStart = cmds
	case "UserPromptSubmit":
		entry.UserPromptSubmit = cmds
	case "PreInvocation":
		entry.PreInvocation = cmds
	case "PostInvocation":
		entry.PostInvocation = cmds
	case "Stop":
		entry.Stop = cmds
	}
}

func assignWrappedHookEvent(entry *HookEntry, ev, matcher string, cmds []AgyHookCommand) {
	switch ev {
	case "PreToolUse":
		entry.PreToolUse = []AgyHookMatcher{{Matcher: matcher, Hooks: cmds}}
	case "PostToolUse":
		entry.PostToolUse = []AgyHookMatcher{{Matcher: matcher, Hooks: cmds}}
	default:
		assignCommandHookEvent(entry, ev, cmds)
	}
}

func rawStringSlice(m map[string]any, key string) []string {
	arr, ok := m[key].([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func mapPositiveInt(m map[string]any, key string) int {
	if v, ok := m[key].(float64); ok && v > 0 && v <= float64(math.MaxInt32) {
		return int(v)
	}
	return 0
}

func formatSpecHookCommand(cmd string, args []string) string {
	if len(args) == 0 {
		return cmd
	}
	parts := make([]string, 0, 1+len(args))
	parts = append(parts, cmd)
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\r\n\"'") {
			parts = append(parts, strconv.Quote(a))
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

// agyHooksDisallowedManifestKeys 是 Antigravity 1.6.7 起明确禁止作为 hooks.json 顶层路径清单键的保留名。
var agyHooksDisallowedManifestKeys = []string{"entries", "exclude", "inherits"}

func hooksManifestKeys(m map[string]any) []string {
	var found []string
	for _, k := range agyHooksDisallowedManifestKeys {
		if _, ok := m[k]; ok {
			found = append(found, k)
		}
	}
	return found
}

func validateHooksMapManifestKeys(m map[string]any, displayPath string) error {
	if bad := hooksManifestKeys(m); len(bad) > 0 {
		return locales.Err("cfgHookManifestUnsupported", "path", displayPath, "keys", strings.Join(bad, ", "))
	}
	return nil
}

func (s *Store) loadHooksFile(path, scope, plugin string, readOnly bool) ([]HookEntry, error) {
	m, err := s.readJSONMap(path)
	if err != nil {
		return nil, err
	}
	if err := validateHooksMapManifestKeys(m, displayConfigPath(s.home, path)); err != nil {
		return nil, err
	}
	return parseHooksMap(m, scope, plugin, readOnly), nil
}

func parseHooksMap(m map[string]any, scope, plugin string, readOnly bool) []HookEntry {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]HookEntry, 0, len(names))
	for _, name := range names {
		raw := subMap(m, name)
		if raw == nil {
			continue
		}
		out = append(out, parseHookEntry(name, scope, plugin, readOnly, raw))
	}
	return out
}

func parseHookEntry(name, scope, plugin string, readOnly bool, raw map[string]any) HookEntry {
	enabled := true
	if v, ok := raw["enabled"].(bool); ok {
		enabled = v
	}
	entry := HookEntry{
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

func populateHookEvent(entry *HookEntry, ev string, buf []byte) {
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
	assignCommandHookEvent(entry, ev, cmds)
	entry.CommandCount += len(cmds)
	if entry.Event == "" && len(cmds) > 0 {
		entry.Event = ev
		entry.Command = cmds[0].Command
		entry.Timeout = cmds[0].Timeout
	}
}

func mergeHookDraft(existing map[string]any, d HookDraft, event, cmd string) map[string]any {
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
