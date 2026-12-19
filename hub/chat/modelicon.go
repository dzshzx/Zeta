package chat

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 模型图标键：两端按键绘制输入栏底栏模型按钮的图标。认不出的模型一律用 ModelIconGeneric，不取首字母。
const (
	ModelIconGeneric = "generic"
	// ModelIconDefault 是没选模型、也说不出「默认」指向谁时的图标键。
	ModelIconDefault = "default"
)

var (
	claudeIconSeries = map[string]bool{"fable": true, "opus": true, "sonnet": true, "haiku": true, "mythos": true}
	codexIconSeries  = map[string]bool{"astra": true, "sol": true, "terra": true, "luna": true}
)

func stripModelIconSuffixes(lower string) string {
	if base, _, split := sessionproto.SplitEffortVariant(lower); split {
		lower = base
	}
	return strings.TrimSuffix(lower, "-thinking")
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func stripModelDateSuffix(s string) string {
	n := len(s)
	if n > 9 && s[n-9] == '-' && allDigits(s[n-8:]) {
		return s[:n-9]
	}
	if n > 11 && s[n-11] == '-' && s[n-6] == '-' && s[n-3] == '-' &&
		allDigits(s[n-10:n-6]) && allDigits(s[n-5:n-3]) && allDigits(s[n-2:]) {
		return s[:n-11]
	}
	return s
}

// geminiElementNorm 复用 sessionproto.ParseGeminiElement 解析 Gemini 元素模型 ID（支持可选版本号、-tiered 与尾部日期后缀）。
func geminiElementNorm(norm string) (sessionproto.AgyElement, bool) {
	el, _, _, ok := sessionproto.ParseGeminiElement(stripModelDateSuffix(norm))
	return el, ok
}

func geminiElementLower(lower string) (sessionproto.AgyElement, bool) {
	if !strings.HasPrefix(lower, "gemini-") {
		return sessionproto.AgyElement{}, false
	}
	return geminiElementNorm(stripModelIconSuffixes(lower))
}

// ModelIconKey 按模型 ID 或别名给出图标键（沿用 modelSeries 的分系列规则），例如：
//   - claude-opus-5-5、opus、opus[1m] → claude.opus
//   - gemini-4-neon-high → agy.neon；gemini-helium-tiered-xhigh → agy.helium；gemini-4-hydrogen-tiered-high → agy.hydrogen；gemini-pro-orchestrator-neon → agy.orch.neon；gemini-pro-orchestrator → agy.orch.carbon
//   - gpt-6.2-astra → codex.astra；gpt-5.4、gpt-5.3-codex → codex.gpt
//
// 空串与 DefaultModel 返回 ModelIconDefault；其余认不出的返回 ModelIconGeneric。
func ModelIconKey(id string) string {
	key, _ := modelIconWithName(id, "")
	return key
}

// ModelIconSymbol 返回图标键对应的 Antigravity 元素化学符号（如 agy.neon / agy.orch.neon → "Ne"），非元素图标返回空串。
func ModelIconSymbol(key string) string {
	rest, ok := strings.CutPrefix(key, "agy.")
	if !ok {
		return ""
	}
	if el, found := sessionproto.LookupAgyElement(strings.TrimPrefix(rest, "orch.")); found {
		return el.Symbol
	}
	return ""
}

func claudeIconKey(series string) string {
	if claudeIconSeries[series] {
		return "claude." + series
	}
	return ModelIconGeneric
}

func modelIconWithName(id, displayName string) (key, symbol string) {
	norm := strings.ToLower(strings.TrimSpace(id))
	if norm == "" || norm == DefaultModel {
		return ModelIconDefault, ""
	}
	norm = stripModelIconSuffixes(norm)
	if IsOrchestratorModel(norm) {
		if el, ok := sessionproto.OrchestratorPresetElement(norm, displayName); ok {
			return "agy.orch." + el.Key, el.Symbol
		}
		return ModelIconGeneric, ""
	}
	if alias := strings.TrimSuffix(norm, "[1m]"); claudeIconSeries[alias] {
		return "claude." + alias, ""
	}
	if m := fullModelID.FindStringSubmatch(norm); m != nil {
		return claudeIconKey(m[1]), ""
	}
	if m := legacyModelID.FindStringSubmatch(norm); m != nil {
		return claudeIconKey(m[2]), ""
	}
	if el, ok := geminiElementNorm(norm); ok {
		return "agy." + el.Key, el.Symbol
	}
	if m := dottedModelID.FindStringSubmatch(norm); m != nil && m[1] == "gpt" {
		if codexIconSeries[m[3]] {
			return "codex." + m[3], ""
		}
		return "codex.gpt", ""
	}
	return ModelIconGeneric, ""
}
