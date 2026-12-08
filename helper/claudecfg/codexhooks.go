package claudecfg

import (
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// CodexHookEvents 是 Codex CLI 0.174.0 在 hooks.json 中支持的 14 种生命周期事件。
var CodexHookEvents = sessionproto.CodexHookEvents

var codexHooksMu sync.Mutex

func codexUserHooksPath(home string) string {
	return codexDir(home) + "/hooks.json"
}

func codexProjectHooksPath(cwd, home string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	wsRoot := agyWorkspaceRoot(cwd, home)
	if wsRoot == "" || wsRoot == home {
		return ""
	}
	return wsRoot + "/.codex/hooks.json"
}

func (s *Store) codexHooksDisabled() bool {
	cfg := s.lenientSettings()
	if cfg == nil {
		return false
	}
	features := cfg.obj("features")
	if features == nil {
		return false
	}
	v, ok := features.vals["hooks"].(bool)
	return ok && !v
}

func (s *Store) codexReadHooks(cwd string) (AgyHooksView, error) {
	userPath := codexUserHooksPath(s.Home())
	projectPath := codexProjectHooksPath(cwd, s.Home())
	disabled := s.codexHooksDisabled()
	out := AgyHooksView{
		UserPath:    userPath,
		ProjectPath: projectPath,
		Disabled:    disabled,
		Hooks:       []AgyHookEntry{},
	}
	userHooks, err := s.loadCodexHooksFile(userPath, "user", !disabled)
	if err != nil {
		return out, err
	}
	out.Hooks = append(out.Hooks, userHooks...)
	if projectPath != "" {
		projHooks, err := s.loadCodexHooksFile(projectPath, "project", !disabled)
		if err != nil {
			return out, err
		}
		out.Hooks = append(out.Hooks, projHooks...)
	}
	return out, nil
}

func (s *Store) loadCodexHooksFile(path, scope string, enabled bool) ([]AgyHookEntry, error) {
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
	hooksObj := root.obj("hooks")
	if hooksObj == nil {
		return nil, nil
	}
	seen := make(map[string]bool, len(CodexHookEvents))
	events := make([]string, 0, len(hooksObj.keys))
	for _, ev := range CodexHookEvents {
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
			entry, ok := parseClaudeHookItem(ev, i, scope, enabled, item)
			if ok {
				out = append(out, entry)
			}
		}
	}
	return out, nil
}

func (s *Store) codexWritableHooksPath(cwd, scope string) (string, error) {
	return writableHooksPathFor(scope, codexUserHooksPath(s.Home()), codexProjectHooksPath(cwd, s.Home()))
}

func (s *Store) codexSaveHook(cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	path, err := s.codexWritableHooksPath(cwd, draft.Scope)
	if err != nil {
		return AgyHooksView{}, err
	}
	event := strings.TrimSpace(draft.Event)
	cmd := strings.TrimSpace(draft.Command)
	if cmd == "" {
		return AgyHooksView{}, locales.Err("cfgHookNameCmdEmpty")
	}
	if !slices.Contains(CodexHookEvents, event) {
		return AgyHooksView{}, locales.Err("cfgHookUnsupportedEvent", "event", event)
	}
	item := encodeClaudeHookMatcher(draft, cmd)
	_, err = updateJSONFile(path, path, &codexHooksMu, func(root *object) error {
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
	return s.codexReadHooks(cwd)
}

func (s *Store) codexDeleteHook(cwd, scope, name string) (AgyHooksView, error) {
	path, err := s.codexWritableHooksPath(cwd, scope)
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
	_, err = updateJSONFile(path, path, &codexHooksMu, func(root *object) error {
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
	return s.codexReadHooks(cwd)
}

func (s *Store) codexSetHookEnabled(cwd, name string, enabled bool) (AgyHooksView, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return AgyHooksView{}, locales.Err("cfgHookNameEmpty")
	}
	if name != "*" && name != "hooks" {
		return AgyHooksView{}, rawError("Codex 仅支持通过 name=\"*\" 开关全部钩子，不支持单独启停单条钩子")
	}
	_, err := s.updateSettings(func(cfg *object) error {
		features := cfg.obj("features")
		if enabled {
			if features != nil {
				features.del("hooks")
				if features.len() == 0 {
					cfg.del("features")
				}
			}
			return nil
		}
		if features == nil {
			features = newObject()
			cfg.set("features", features)
		}
		features.set("hooks", false)
		return nil
	})
	if err != nil {
		return AgyHooksView{}, err
	}
	return s.codexReadHooks(cwd)
}
