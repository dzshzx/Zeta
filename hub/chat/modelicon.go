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
	lower = strings.TrimSuffix(lower, "-thinking")
	// Antigravity 的分档变体（gemini-4-hydrogen-tiered、gemini-helium-tiered）与本体共用图标与元素名。
	return strings.TrimSuffix(lower, "-tiered")
}

func geminiElementNorm(norm string) (sessionproto.AgyElement, bool) {
	rest, cut := strings.CutPrefix(norm, "gemini-")
	if !cut {
		return sessionproto.AgyElement{}, false
	}
	if el, exists := sessionproto.LookupAgyElement(rest); exists {
		return el, true
	}
	if m := dottedModelID.FindStringSubmatch(norm); m != nil && m[3] != "" {
		if el, exists := sessionproto.LookupAgyElement(strings.TrimSuffix(m[3], "-tiered")); exists {
			return el, true
		}
	}
	return sessionproto.AgyElement{}, false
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
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" || id == DefaultModel {
		return ModelIconDefault
	}
	id = stripModelIconSuffixes(id)
	if IsOrchestratorModel(id) {
		if el, ok := sessionproto.OrchestratorPresetElement(id, ""); ok {
			return "agy.orch." + el.Key
		}
		return ModelIconGeneric
	}
	if alias := strings.TrimSuffix(id, "[1m]"); claudeIconSeries[alias] {
		return "claude." + alias
	}
	if m := fullModelID.FindStringSubmatch(id); m != nil {
		return claudeIconKey(m[1])
	}
	if m := legacyModelID.FindStringSubmatch(id); m != nil {
		return claudeIconKey(m[2])
	}
	if el, ok := geminiElementNorm(id); ok {
		return "agy." + el.Key
	}
	if m := dottedModelID.FindStringSubmatch(id); m != nil && m[1] == "gpt" {
		if codexIconSeries[m[3]] {
			return "codex." + m[3]
		}
		return "codex.gpt"
	}
	return ModelIconGeneric
}

// ModelIconSymbol 返回图标键对应的 Antigravity 元素化学符号（如 agy.neon / agy.orch.neon → "Ne"），非元素图标返回空串。
func ModelIconSymbol(key string) string {
	if rest, ok := strings.CutPrefix(key, "agy.orch."); ok {
		if el, found := sessionproto.LookupAgyElement(rest); found {
			return el.Symbol
		}
		return ""
	}
	if rest, ok := strings.CutPrefix(key, "agy."); ok {
		if el, found := sessionproto.LookupAgyElement(rest); found {
			return el.Symbol
		}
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
	if IsOrchestratorModel(norm) {
		if el, ok := sessionproto.OrchestratorPresetElement(norm, displayName); ok {
			return "agy.orch." + el.Key, el.Symbol
		}
		return ModelIconGeneric, ""
	}
	key = ModelIconKey(id)
	return key, ModelIconSymbol(key)
}
