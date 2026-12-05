package claudecfg

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// ClaudeHookEvents 是 Claude Code 2.1.337 在 settings.json 的 hooks 中支持的 25 种生命周期事件。
var ClaudeHookEvents = []string{
	"PreToolUse",
	"PostToolUse",
	"PostToolUseFailure",
	"PermissionRequest",
	"Notification",
	"UserPromptSubmit",
	"Stop",
	"StopFailure",
	"SubagentStart",
	"SubagentStop",
	"PreCompact",
	"PostCompact",
	"SessionStart",
	"SessionEnd",
	"Setup",
	"TeammateIdle",
	"TaskCompleted",
	"ConfigChange",
	"InstructionsLoaded",
	"WorktreeCreate",
	"WorktreeRemove",
	"Elicitation",
	"ElicitationResult",
	"CwdChanged",
	"FileChanged",
}

func claudeProjectSettingsPath(cwd, home string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	wsRoot := claudeWorkspaceRoot(cwd, home)
	if wsRoot == "" || wsRoot == home {
		return ""
	}
	return wsRoot + "/.claude/settings.json"
}

func (s *Store) claudeReadHooks(cwd string) (AgyHooksView, error) {
	userPath := settingsPath(s.Home())
	projectPath := claudeProjectSettingsPath(cwd, s.Home())
	out := AgyHooksView{
		UserPath:    userPath,
		ProjectPath: projectPath,
		Hooks:       []AgyHookEntry{},
	}
	userHooks, err := s.loadClaudeHooksFile(userPath, "user")
	if err != nil {
		return out, err
	}
	out.Hooks = append(out.Hooks, userHooks...)
	if projectPath != "" {
		projHooks, err := s.loadClaudeHooksFile(projectPath, "project")
		if err != nil {
			return out, err
		}
		out.Hooks = append(out.Hooks, projHooks...)
	}
	return out, nil
}

func (s *Store) loadClaudeHooksFile(path, scope string) ([]AgyHookEntry, error) {
	doc, err := load(path, MaxText)
	if err != nil {
		return nil, err
	}
	if !doc.Exists || len(strings.TrimSpace(doc.Content)) == 0 {
		return nil, nil
	}
	root, err := parseSettingsFor([]byte(doc.Content), doc.Exists, path)
	if err != nil {
		return nil, err
	}
	disableAll, _ := root.vals["disableAllHooks"].(bool)
	hooksObj := root.obj("hooks")
	if hooksObj == nil {
		return nil, nil
	}
	// 先按标准事件顺序遍历，再补充未知事件名（按字典序）。
	seen := make(map[string]bool, len(ClaudeHookEvents))
	events := make([]string, 0, len(hooksObj.keys))
	for _, ev := range ClaudeHookEvents {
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
	events = append(events, extra...)

	var out []AgyHookEntry
	for _, ev := range events {
		rawList, ok := hooksObj.vals[ev].([]any)
		if !ok {
			continue
		}
		for i, item := range rawList {
			entry, ok := parseClaudeHookItem(ev, i, scope, !disableAll, item)
			if ok {
				out = append(out, entry)
			}
		}
	}
	return out, nil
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

func (s *Store) claudeWritableHooksPath(cwd, scope string) (string, error) {
	switch strings.TrimSpace(scope) {
	case "", "user":
		return settingsPath(s.Home()), nil
	case "project":
		p := claudeProjectSettingsPath(cwd, s.Home())
		if p == "" {
			return "", locales.Err("cfgHookNoCwd")
		}
		return p, nil
	default:
		return "", locales.Err("cfgHookPluginReadOnly")
	}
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

func (s *Store) claudeSaveHook(cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	path, err := s.claudeWritableHooksPath(cwd, draft.Scope)
	if err != nil {
		return AgyHooksView{}, err
	}
	event := strings.TrimSpace(draft.Event)
	cmd := strings.TrimSpace(draft.Command)
	if cmd == "" {
		return AgyHooksView{}, locales.Err("cfgHookNameCmdEmpty")
	}
	if !slices.Contains(ClaudeHookEvents, event) {
		return AgyHooksView{}, locales.Err("cfgHookUnsupportedEvent", "event", event)
	}
	item := encodeClaudeHookMatcher(draft, cmd)
	_, err = updateJSONFile(path, path, &settingsMu, func(root *object) error {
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
	return s.claudeReadHooks(cwd)
}

func (s *Store) claudeDeleteHook(cwd, scope, name string) (AgyHooksView, error) {
	path, err := s.claudeWritableHooksPath(cwd, scope)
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
	_, err = updateJSONFile(path, path, &settingsMu, func(root *object) error {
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
	return s.claudeReadHooks(cwd)
}

func (s *Store) claudeSetHookEnabled(cwd, scope, name string, enabled bool) (AgyHooksView, error) {
	path, err := s.claudeWritableHooksPath(cwd, scope)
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
