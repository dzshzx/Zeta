package claudecfg

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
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

// Codex CLI 0.177.4 的回退模型窗口。缓存明确给出默认窗口时优先用模型自己的值。
const fallbackCodexWindow = 272_000

type codexWindowInfo struct{ minimum, configured, effective int64 }

func cachedWindow(raw json.RawMessage) int64 {
	var n int64
	if json.Unmarshal(raw, &n) != nil || n <= 0 {
		return 0
	}
	return n
}

func codexWindow(s *object, entries []codexCachedModel, relay string) codexWindowInfo {
	model := cmp.Or(relay, nonBlank(s, "model"))
	var base, limit int64
	for _, m := range entries {
		id := m.modelID()
		if id == "" || (model != "" && model != id) || (model == "" && !m.visible()) {
			continue
		}
		limit = cachedWindow(m.MaxContextWindow)
		base = cmp.Or(cachedWindow(m.ContextWindow), limit)
		break
	}
	w := codexWindowInfo{minimum: cmp.Or(base, int64(fallbackCodexWindow)), configured: readCompactWindow(s, "model_context_window")}
	w.effective = cmp.Or(w.configured, base)
	if limit > 0 {
		w.effective = min(w.effective, limit)
	}
	return w
}

func validCompactPercent(s *object, window int64) int {
	p := compactPercent(s)
	if p != 0 && compactTokens(window, p) == readPositiveInt64(s, codexLimitKey) {
		return p
	}
	return 0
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
	return codexDefaultsOf(s, entries, st.relayModel), nil
}

func setCodexLimit(s *object, window int64, percent int) bool {
	var tokens int64
	if percent != 0 {

		if window < 2 || !slices.Contains(codexPercents, percent) {
			return false
		}
		tokens = compactTokens(window, percent)
		s.header = compactHeader(percent, tokens)
	} else {
		s.header = ""
		s.del("model_auto_compact_token_limit_scope")
	}
	setTokenCount(s, codexLimitKey, tokens)
	return true
}

func (st *Store) setCodexWindow(tokens int64) (Defaults, error) {
	return st.editCodexWindow(st.relayModel, func(s *object, minimum int64) error {
		if tokens != 0 && tokens < minimum {
			return locales.Err("cfgCompactWindowMin", "min", usage.FormatTokens(minimum))
		}
		setTokenCount(s, "model_context_window", tokens)
		return nil
	})
}

func (st *Store) editCodexWindow(previousRelay string, edit func(*object, int64) error) (Defaults, error) {
	return st.editCodexCompact(func(s *object, entries []codexCachedModel) error {
		old := codexWindow(s, entries, previousRelay)
		p := validCompactPercent(s, old.effective)
		if edit != nil {
			if err := edit(s, old.minimum); err != nil {
				return err
			}
		}
		next := codexWindow(s, entries, st.relayModel)
		// 切换模型后，旧窗口可能低于新模型默认值。
		if n := readPositiveInt64(s, "model_context_window"); n > 0 && n < next.minimum {
			s.del("model_context_window")
			next = codexWindow(s, entries, st.relayModel)
		}
		if p == 0 {
			s.header = ""
			return nil
		}
		if !setCodexLimit(s, next.effective, p) {
			setCodexLimit(s, 0, 0)
		}
		return nil
	})
}
