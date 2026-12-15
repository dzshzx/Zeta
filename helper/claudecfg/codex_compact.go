package claudecfg

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const codexLimitKey = "model_auto_compact_token_limit"

var codexPercents = []int{50, 60, 70, 80, 85, 90}

// 注释与阈值原子写入同一文件。用户在外部改过整数时，以新值为准。
func compactHeader(percent int, tokens int64) string {
	return fmt.Sprintf("# Zeta auto-compact: %d%% = %d", percent, tokens)
}

func readCompactHeader(s *object, line string) {
	tokens := readPositiveInt64(s, codexLimitKey)
	if tokens == 0 {
		return
	}
	for _, p := range codexPercents {
		if strings.TrimSpace(line) == compactHeader(p, tokens) {
			s.compactPercent = p
			return
		}
	}
}

// Codex 先用显式窗口覆盖模型默认值，再按 max_context_window 截断。
// 未指定模型时按缓存优先级取首个可见模型。
func (st *Store) codexWindow(s *object) int64 {
	window := readPositiveInt64(s, "model_context_window")
	model := nonBlank(s, "model")
	for _, m := range codexModelEntries(st.Home()) {
		id := cmp.Or(strings.TrimSpace(m.Slug), strings.TrimSpace(m.ID))
		if id == "" || (model != "" && model != id) || (model == "" && m.Visibility != "" && m.Visibility != "list") {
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

func (st *Store) codexCompactChoices(s *object) []sessionproto.AutoCompactChoice {
	window := st.codexWindow(s)
	if window < 2 {
		return nil
	}
	choices := make([]sessionproto.AutoCompactChoice, 0, len(codexPercents))
	for _, p := range codexPercents {
		choices = append(choices, sessionproto.AutoCompactChoice{Percent: p, Tokens: compactTokens(window, p)})
	}
	return choices
}

func (st *Store) setCodexPercent(s *object, percent int) error {
	if !slices.Contains(codexPercents, percent) {
		return st.unsupportedConfigErr()
	}
	window := st.codexWindow(s)
	if window < 2 {
		return st.unsupportedConfigErr()
	}
	s.compactPercent = percent
	s.set(codexLimitKey, json.Number(strconv.FormatInt(compactTokens(window, percent), 10)))
	return nil
}

// 切到无法确定窗口的模型时恢复 CLI 默认值，避免套用上一个窗口的阈值。
func (st *Store) refreshCodexLimit(s *object) {
	if s.compactPercent != 0 && st.setCodexPercent(s, s.compactPercent) != nil {
		s.compactPercent = 0
		s.del(codexLimitKey)
		s.del("model_auto_compact_token_limit_scope")
	}
}
