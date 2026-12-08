package claudecfg

import (
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// CodexHookEvents 是 Codex CLI 0.174.0 在 hooks.json 中支持的 14 种生命周期事件。
var CodexHookEvents = sessionproto.CodexHookEvents

var codexHooksMu sync.Mutex

var codexMatcherHooks = matcherHooksSpec{
	events:       CodexHookEvents,
	mu:           &codexHooksMu,
	userPath:     codexUserHooksPath,
	projectPath:  codexProjectHooksPath,
	readDisabled: (*Store).codexHooksDisabled,
}

func codexUserHooksPath(home string) string {
	return codexDir(home) + "/hooks.json"
}

func codexProjectHooksPath(cwd, home string) string {
	return projectHooksFilePath(cwd, home, agyWorkspaceRoot, "/.codex/hooks.json")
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
	return s.readMatcherHooks(codexMatcherHooks, cwd, nil)
}

func (s *Store) codexSaveHook(cwd string, draft AgyHookDraft) (AgyHooksView, error) {
	return s.saveMatcherHook(codexMatcherHooks, cwd, draft)
}

func (s *Store) codexDeleteHook(cwd, scope, name string) (AgyHooksView, error) {
	return s.deleteMatcherHook(codexMatcherHooks, cwd, scope, name)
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
	disabled := !enabled
	return s.readMatcherHooks(codexMatcherHooks, cwd, &disabled)
}
