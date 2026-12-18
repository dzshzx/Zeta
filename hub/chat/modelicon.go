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
	// agyElements 是 Antigravity 的元素系列模型（键为小写元素名，值为展示名），图标映射与简名展示共用同一张表。
	agyElements     = map[string]string{"neon": "Neon", "helium": "Helium", "hydrogen": "Hydrogen", "carbon": "Carbon", "argon": "Argon"}
	codexIconSeries = map[string]bool{"astra": true, "sol": true, "terra": true, "luna": true}
)

func geminiElement(id string) (key, label string, ok bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	if norm == "" {
		return "", "", false
	}
	if base, _, split := sessionproto.SplitEffortVariant(norm); split {
		norm = base
	}
	norm = strings.TrimSuffix(norm, "-thinking")
	norm = strings.TrimSuffix(norm, "-tiered")
	if el, cut := strings.CutPrefix(norm, "gemini-"); cut {
		if label, exists := agyElements[el]; exists {
			return el, label, true
		}
	}
	series, _, matched := modelSeries(norm)
	if !matched {
		return "", "", false
	}
	family, variant, _ := strings.Cut(series, "-")
	if family == "gemini" {
		if label, exists := agyElements[variant]; exists {
			return variant, label, true
		}
	}
	return "", "", false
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
	if base, _, ok := sessionproto.SplitEffortVariant(id); ok {
		id = base
	}
	id = strings.TrimSuffix(id, "-thinking")
	// Antigravity 的分档变体（gemini-4-hydrogen-tiered、gemini-helium-tiered）与本体同一个图标。
	id = strings.TrimSuffix(id, "-tiered")
	if rest, ok := strings.CutPrefix(id, "gemini-pro-orchestrator"); ok {
		if el := strings.TrimPrefix(rest, "-"); agyElements[el] != "" {
			return "agy.orch." + el
		}
		if rest == "" {
			// Antigravity 的 Orchestrator (Carbon) 模型 ID 不带 -carbon 后缀。
			return "agy.orch.carbon"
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
	if el, _, ok := geminiElement(id); ok {
		return "agy." + el
	}
	series, _, ok := modelSeries(id)
	if !ok {
		return ModelIconGeneric
	}
	family, variant, _ := strings.Cut(series, "-")
	if family == "gpt" {
		if codexIconSeries[variant] {
			return "codex." + variant
		}
		return "codex.gpt"
	}
	return ModelIconGeneric
}

func claudeIconKey(series string) string {
	if claudeIconSeries[series] {
		return "claude." + series
	}
	return ModelIconGeneric
}

func modelIconKeyWithName(id, displayName string) string {
	norm := strings.ToLower(strings.TrimSpace(id))
	if strings.HasPrefix(norm, "gemini-pro-orchestrator") && displayName != "" {
		if preset := strings.ToLower(OrchestratorPresetLabel(displayName, id)); agyElements[preset] != "" {
			return "agy.orch." + preset
		}
	}
	return ModelIconKey(id)
}
