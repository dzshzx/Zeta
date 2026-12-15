package claudecfg

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const codexLimitKey = "model_auto_compact_token_limit"

var codexPercents = []int{50, 60, 70, 80, 85, 90}

// 注释与阈值原子写入同一文件。用户在外部改过整数时，以新值为准。
func compactHeader(percent int, tokens int64) string {
	return fmt.Sprintf("# Zeta auto-compact: %d%% = %d", percent, tokens)
}

func compactPercent(s *object) int {
	if s.header == "" {
		return 0
	}
	tokens := readPositiveInt64(s, codexLimitKey)
	if tokens > 0 {
		for _, p := range codexPercents {
			if s.header == compactHeader(p, tokens) {
				return p
			}
		}
	}
	return 0
}

// Codex 先用显式窗口覆盖模型默认值，再按 max_context_window 截断。
// 未指定模型时按缓存优先级取首个可见模型。
func codexWindow(s *object, entries []codexCachedModel) int64 {
	window := readPositiveInt64(s, "model_context_window")
	model := nonBlank(s, "model")
	for _, m := range entries {
		id := m.modelID()
		if id == "" || (model != "" && model != id) || (model == "" && !m.visible()) {
			continue
		}
		if window == 0 {
			return cmp.Or(m.ContextWindow, m.MaxContextWindow)
		}
		if m.MaxContextWindow > 0 {
			return min(window, m.MaxContextWindow)
		}
		break
	}
	return window
}

func compactTokens(window int64, percent int) int64 {
	p := int64(percent)
	return window/100*p + window%100*p/100
}

func codexCompactChoices(window int64) []sessionproto.AutoCompactChoice {
	if window < 2 {
		return nil
	}
	choices := make([]sessionproto.AutoCompactChoice, 0, len(codexPercents))
	for _, p := range codexPercents {
		choices = append(choices, sessionproto.AutoCompactChoice{Percent: p, Tokens: compactTokens(window, p)})
	}
	return choices
}

// 写入和回读共用一次模型快照，避免在设置锁内读模型缓存。
func (st *Store) editCodexCompact(edit func(*object, []codexCachedModel) error) (Defaults, error) {
	entries := codexModelEntries(st.Home())
	s, err := st.updateSettings(func(s *object) error { return edit(s, entries) })
	if err != nil {
		return Defaults{}, err
	}
	return codexDefaultsOf(s, entries), nil
}

func setCodexLimit(s *object, entries []codexCachedModel, percent int, tokens int64) bool {
	if percent != 0 {
		window := codexWindow(s, entries)
		if window < 2 || !slices.Contains(codexPercents, percent) {
			return false
		}
		tokens = compactTokens(window, percent)
		s.header = compactHeader(percent, tokens)
	} else {
		s.header = ""
	}
	setTokenCount(s, codexLimitKey, tokens)
	return true
}

func (st *Store) editCodexWindow(edit func(*object)) (Defaults, error) {
	return st.editCodexCompact(func(s *object, entries []codexCachedModel) error {
		edit(s)
		if p := compactPercent(s); p != 0 && !setCodexLimit(s, entries, p, 0) {
			// 无法确定新窗口时恢复默认，避免套用旧窗口的阈值。
			setCodexLimit(s, entries, 0, 0)
			s.del("model_auto_compact_token_limit_scope")
		}
		return nil
	})
}
