package claudecfg

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ClaudeHookEvents 是 Claude Code 在 settings.json 的 hooks 中支持的 25 种生命周期事件。
var ClaudeHookEvents = sessionproto.ClaudeHookEvents

// matcherHooksSpec 描述采用 `{hooks: {<Event>: [{matcher?, hooks: [{type, command, timeout?}]}]}}`
// JSON 格式的工具钩子读写参数，供 Claude Code 与 Codex 共用。
type matcherHooksSpec struct {
	events       []string
	userPath     func(home string) string
	projectPath  func(cwd, home string) string
	useFileFlag  bool // true 时从各文件顶层 disableAllHooks 判定启用状态（Claude Code）
	readDisabled func(s *Store) bool
}

var claudeMatcherHooks = matcherHooksSpec{
	events:      ClaudeHookEvents,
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

func (s *Store) claudeDeleteHook(cwd, scope, name, rev string) (AgyHooksView, error) {
	return s.deleteMatcherHook(claudeMatcherHooks, cwd, scope, name, rev)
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
	_, err = s.updateJSONFile(path, path, func(root *object) error {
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
		Rev:          matcherItemRev(item),
	}
	if i := slices.IndexFunc(matcher.Hooks, func(h AgyHookCommand) bool { return isCommandHook(h.Type) }); i >= 0 {
		entry.Command = matcher.Hooks[i].Command
		entry.Timeout = matcher.Hooks[i].Timeout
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

func isCommandHook(typ string) bool { return typ == "" || typ == "command" }

func matcherItemRev(item any) string { return sha256Hex([]byte(compactJSON(item)))[:16] }

// locateMatcherItem 在一个事件的条目里找打开页面时的第 idx 条。条目没有名字，只能按位置认；带了 rev 时以内容为准：
// 位置被别的改动挪过的照内容找回来，内容对不上的报 cfgHookChanged，不去动占了这个位置的别的条目。
func locateMatcherItem(list []any, idx int, name, rev string) (int, error) {
	if rev == "" {
		if idx >= len(list) {
			return 0, locales.Err("cfgHookNotFound", "name", name)
		}
		return idx, nil
	}
	if idx < len(list) && matcherItemRev(list[idx]) == rev {
		return idx, nil
	}
	if i := slices.IndexFunc(list, func(item any) bool { return matcherItemRev(item) == rev }); i >= 0 {
		return i, nil
	}
	return 0, locales.Err("cfgHookChanged", "name", name)
}

func setOrDeleteList(o *object, key string, list []any) {
	if len(list) == 0 {
		o.del(key)
		return
	}
	o.set(key, list)
}

// mergeMatcherItem 把草稿写进条目 item：改匹配条件和编辑框里显示的那条命令（第一条 command 类型的），
// 同一条目下的其他命令和不认识的字段原样留着。
func mergeMatcherItem(item *object, d AgyHookDraft, cmd string) {
	if matcher := strings.TrimSpace(d.Matcher); matcher != "" {
		item.set("matcher", matcher)
	} else {
		item.del("matcher")
	}
	hooks, _ := item.vals["hooks"].([]any)
	var target *object
	for _, raw := range hooks {
		if h, ok := raw.(*object); ok {
			if typ, _ := h.str("type"); isCommandHook(typ) {
				target = h
				break
			}
		}
	}
	if target == nil {
		target = newObject()
		hooks = append(hooks, target)
	}
	target.set("type", "command")
	target.set("command", cmd)
	if d.Timeout > 0 {
		target.set("timeout", json.Number(strconv.Itoa(d.Timeout)))
	} else {
		target.del("timeout")
	}
	item.set("hooks", hooks)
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
	orig := strings.TrimSpace(draft.OriginalName)
	origEvent, origIdx, refOK := parseClaudeHookRef(orig)
	if orig != "" && !refOK {
		return AgyHooksView{}, locales.Err("cfgHookNotFound", "name", orig)
	}
	_, err = s.updateJSONFile(path, path, func(root *object) error {
		hooksObj, err := childObject(root, "hooks", invalidSettingsErr(path))
		if err != nil {
			return err
		}
		if existing, has := hooksObj.get(event); has {
			if _, isList := existing.([]any); !isList {
				return invalidSettingsErr(path)
			}
		}
		item := newObject()
		if orig != "" {
			list, _ := hooksObj.vals[origEvent].([]any)
			i, err := locateMatcherItem(list, origIdx, orig, draft.OriginalRev)
			if err != nil {
				return err
			}
			old, ok := list[i].(*object)
			if !ok {
				return locales.Err("cfgHookNotFound", "name", orig)
			}
			item = old
			if origEvent != event {
				setOrDeleteList(hooksObj, origEvent, slices.Delete(list, i, i+1))
			}
		}
		mergeMatcherItem(item, draft, cmd)
		if orig == "" || origEvent != event {
			list, _ := hooksObj.vals[event].([]any)
			hooksObj.set(event, append(list, item))
		}
		return nil
	})
	if err != nil {
		return AgyHooksView{}, err
	}
	return s.readMatcherHooks(spec, cwd, nil)
}

func (s *Store) deleteMatcherHook(spec matcherHooksSpec, cwd, scope, name, rev string) (AgyHooksView, error) {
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
	_, err = s.updateJSONFile(path, path, func(root *object) error {
		hooksObj := root.obj("hooks")
		if hooksObj == nil {
			return locales.Err("cfgHookNotFound", "name", name)
		}
		list, _ := hooksObj.vals[ev].([]any)
		i, err := locateMatcherItem(list, idx, name, rev)
		if err != nil {
			return err
		}
		setOrDeleteList(hooksObj, ev, slices.Delete(list, i, i+1))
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
