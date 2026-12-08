package claudecfg

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ClaudeHookEvents 是 Claude Code 在 settings.json 的 hooks 中支持的 25 种生命周期事件。
var ClaudeHookEvents = sessionproto.ClaudeHookEvents

// matcherHooksSpec 描述采用 `{hooks: {<Event>: [{matcher?, hooks: [{type, command, timeout?}]}]}}`
// JSON 格式的工具钩子读写参数，供 Claude Code 与 Codex 共用。
type matcherHooksSpec struct {
	events       []string
	mu           *sync.Mutex
	userPath     func(home string) string
	projectPath  func(cwd, home string) string
	useFileFlag  bool // true 时从各文件顶层 disableAllHooks 判定启用状态（Claude Code）
	readDisabled func(s *Store) bool
}

var claudeMatcherHooks = matcherHooksSpec{
	events:      ClaudeHookEvents,
	mu:          &settingsMu,
	userPath:    settingsPath,
	projectPath: claudeProjectSettingsPath,
	useFileFlag: true,
}

func claudeProjectSettingsPath(cwd, home string) string {
	return projectHooksFilePath(cwd, home, claudeWorkspaceRoot, "/.claude/settings.json")
}

func projectHooksFilePath(cwd, home string, wsRootFn func(cwd, home string) string, rel string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	wsRoot := wsRootFn(cwd, home)
	if wsRoot == "" || wsRoot == home {
		return ""
	}
	return wsRoot + rel
}

func (s *Store) claudeReadHooks(cwd string) (AgyHooksView, error) {
	return s.readMatcherHooks(claudeMatcherHooks, cwd, nil)
}

func (s *Store) claudeSaveHook(cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	return s.saveMatcherHook(claudeMatcherHooks, cwd, draft)
}

func (s *Store) claudeDeleteHook(cwd, scope, name string) (AgyHooksView, error) {
	return s.deleteMatcherHook(claudeMatcherHooks, cwd, scope, name)
}

func (s *Store) claudeSetHookEnabled(cwd, scope, name string, enabled bool) (AgyHooksView, error) {
	path, err := s.writableMatcherHooksPath(claudeMatcherHooks, cwd, scope)
	if err != nil {
		return AgyHooksView{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return AgyHooksView{}, locales.Err("cfgHookNameEmpty")
	}
	if name != "*" && name != "disableAllHooks" {
		return AgyHooksView{}, rawError("Claude Code 仅支持通过 name=\"*\" 开关全部钩子，不支持单独启停单条钩子")
	}
	_, err = updateJSONFile(path, path, &settingsMu, func(root *object) error {
		if enabled {
			root.del("disableAllHooks")
		} else {
			root.set("disableAllHooks", true)
		}
		return nil
	})
	if err != nil {
		return AgyHooksView{}, err
	}
	return s.claudeReadHooks(cwd)
}

func (s *Store) readMatcherHooks(spec matcherHooksSpec, cwd string, disabledOverride *bool) (AgyHooksView, error) {
	userPath := spec.userPath(s.Home())
	projectPath := spec.projectPath(cwd, s.Home())
	out := AgyHooksView{
		UserPath:    userPath,
		ProjectPath: projectPath,
		Hooks:       []AgyHookEntry{},
	}
	globalDisabled := false
	if disabledOverride != nil {
		globalDisabled = *disabledOverride
	} else if spec.readDisabled != nil {
		globalDisabled = spec.readDisabled(s)
	}
	out.Disabled = globalDisabled

	userHooks, userFileDisabled, err := s.loadMatcherHooksFile(userPath, "user", spec, !globalDisabled)
	if err != nil {
		return out, err
	}
	if spec.useFileFlag {
		out.Disabled = userFileDisabled
	}
	out.Hooks = append(out.Hooks, userHooks...)
	if projectPath != "" {
		projHooks, _, err := s.loadMatcherHooksFile(projectPath, "project", spec, !globalDisabled)
		if err != nil {
			return out, err
		}
		out.Hooks = append(out.Hooks, projHooks...)
	}
	return out, nil
}

func orderedHookEvents(hooksObj *object, standard []string) []string {
	seen := make(map[string]bool, len(standard))
	events := make([]string, 0, len(hooksObj.keys))
	for _, ev := range standard {
		if _, ok := hooksObj.get(ev); ok {
			events = append(events, ev)
			seen[ev] = true
		}
	}
	var extra []string
	for _, k := range hooksObj.keys {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	return append(events, extra...)
}

func (s *Store) loadMatcherHooksFile(path, scope string, spec matcherHooksSpec, defaultEnabled bool) ([]AgyHookEntry, bool, error) {
	doc, err := load(path, MaxText)
	if err != nil {
		return nil, false, err
	}
	if !doc.Exists || len(strings.TrimSpace(doc.Content)) == 0 {
		return nil, false, nil
	}
	root, err := parseSettingsFor([]byte(doc.Content), doc.Exists, path)
	if err != nil {
		return nil, false, err
	}
	fileDisabled := false
	enabled := defaultEnabled
	if spec.useFileFlag {
		fileDisabled, _ = root.vals["disableAllHooks"].(bool)
		enabled = !fileDisabled
	}
	hooksObj := root.obj("hooks")
	if hooksObj == nil {
		return nil, fileDisabled, nil
	}
	var out []AgyHookEntry
	for _, ev := range orderedHookEvents(hooksObj, spec.events) {
		rawList, ok := hooksObj.vals[ev].([]any)
		if !ok {
			continue
		}
		for i, item := range rawList {
			if entry, ok := parseClaudeHookItem(ev, i, scope, enabled, item); ok {
				out = append(out, entry)
			}
		}
	}
	return out, fileDisabled, nil
}

func parseClaudeHookItem(event string, idx int, scope string, enabled bool, item any) (AgyHookEntry, bool) {
	var matcher AgyHookMatcher
	if json.Unmarshal([]byte(compactJSON(item)), &matcher) != nil {
		return AgyHookEntry{}, false
	}
	entry := AgyHookEntry{
		Name:         fmt.Sprintf("%s#%d", event, idx+1),
		Scope:        scope,
		Enabled:      enabled,
		Event:        event,
		Matcher:      matcher.Matcher,
		Events:       []string{event},
		CommandCount: len(matcher.Hooks),
	}
	if len(matcher.Hooks) > 0 {
		entry.Command = matcher.Hooks[0].Command
		entry.Timeout = matcher.Hooks[0].Timeout
	}
	switch event {
	case "PreToolUse":
		entry.PreToolUse = []AgyHookMatcher{matcher}
	case "PostToolUse":
		entry.PostToolUse = []AgyHookMatcher{matcher}
	case "SessionStart":
		entry.SessionStart = matcher.Hooks
	case "Stop":
		entry.Stop = matcher.Hooks
	}
	return entry, true
}

func (s *Store) writableMatcherHooksPath(spec matcherHooksSpec, cwd, scope string) (string, error) {
	return writableHooksPathFor(scope, spec.userPath(s.Home()), spec.projectPath(cwd, s.Home()))
}

func parseClaudeHookRef(name string) (event string, idx int, ok bool) {
	ev, rawIdx, found := strings.Cut(strings.TrimSpace(name), "#")
	if !found || ev == "" || rawIdx == "" {
		return "", 0, false
	}
	n, err := strconv.Atoi(rawIdx)
	if err != nil || n < 1 {
		return "", 0, false
	}
	return ev, n - 1, true
}

func encodeClaudeHookMatcher(d AgyHookDraft, cmd string) *object {
	hc := newObject()
	hc.set("type", "command")
	hc.set("command", cmd)
	if d.Timeout > 0 {
		hc.set("timeout", json.Number(strconv.Itoa(d.Timeout)))
	}
	m := newObject()
	if matcher := strings.TrimSpace(d.Matcher); matcher != "" {
		m.set("matcher", matcher)
	}
	m.set("hooks", []any{hc})
	return m
}

func (s *Store) saveMatcherHook(spec matcherHooksSpec, cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	path, err := s.writableMatcherHooksPath(spec, cwd, draft.Scope)
	if err != nil {
		return AgyHooksView{}, err
	}
	event := strings.TrimSpace(draft.Event)
	cmd := strings.TrimSpace(draft.Command)
	if cmd == "" {
		return AgyHooksView{}, locales.Err("cfgHookNameCmdEmpty")
	}
	if !slices.Contains(spec.events, event) {
		return AgyHooksView{}, locales.Err("cfgHookUnsupportedEvent", "event", event)
	}
	item := encodeClaudeHookMatcher(draft, cmd)
	_, err = updateJSONFile(path, path, spec.mu, func(root *object) error {
		hooksObj, err := childObject(root, "hooks", invalidSettingsErr(path))
		if err != nil {
			return err
		}
		if origEv, origIdx, ok := parseClaudeHookRef(draft.OriginalName); ok {
			if origList, isList := hooksObj.vals[origEv].([]any); isList && origIdx < len(origList) {
				if origEv == event {
					origList[origIdx] = item
					hooksObj.set(event, origList)
					return nil
				}
				origList = slices.Delete(origList, origIdx, origIdx+1)
				if len(origList) == 0 {
					hooksObj.del(origEv)
				} else {
					hooksObj.set(origEv, origList)
				}
			}
		}
		var list []any
		if existing, has := hooksObj.get(event); has {
			l, isList := existing.([]any)
			if !isList {
				return invalidSettingsErr(path)
			}
			list = slices.Clone(l)
		}
		list = append(list, item)
		hooksObj.set(event, list)
		return nil
	})
	if err != nil {
		return AgyHooksView{}, err
	}
	return s.readMatcherHooks(spec, cwd, nil)
}

func (s *Store) deleteMatcherHook(spec matcherHooksSpec, cwd, scope, name string) (AgyHooksView, error) {
	path, err := s.writableMatcherHooksPath(spec, cwd, scope)
	if err != nil {
		return AgyHooksView{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return AgyHooksView{}, locales.Err("cfgHookNameEmpty")
	}
	ev, idx, ok := parseClaudeHookRef(name)
	if !ok {
		return AgyHooksView{}, locales.Err("cfgHookNotFound", "name", name)
	}
	_, err = updateJSONFile(path, path, spec.mu, func(root *object) error {
		hooksObj := root.obj("hooks")
		if hooksObj == nil {
			return locales.Err("cfgHookNotFound", "name", name)
		}
		list, isList := hooksObj.vals[ev].([]any)
		if !isList || idx >= len(list) {
			return locales.Err("cfgHookNotFound", "name", name)
		}
		list = slices.Delete(slices.Clone(list), idx, idx+1)
		if len(list) == 0 {
			hooksObj.del(ev)
		} else {
			hooksObj.set(ev, list)
		}
		if hooksObj.len() == 0 {
			root.del("hooks")
		}
		return nil
	})
	if err != nil {
		return AgyHooksView{}, err
	}
	return s.readMatcherHooks(spec, cwd, nil)
}
