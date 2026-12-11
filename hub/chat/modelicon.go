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
	agyIconElements  = map[string]bool{"neon": true, "hydrogen": true, "carbon": true, "argon": true}
	codexIconSeries  = map[string]bool{"astra": true, "sol": true, "terra": true, "luna": true}
)

// ModelIconKey 按模型 ID 或别名给出图标键（沿用 modelSeries 的分系列规则），例如：
//   - claude-opus-5-5、opus、opus[1m] → claude.opus
//   - gemini-4-neon-high → agy.neon；gemini-4-hydrogen-tiered-high → agy.hydrogen；gemini-pro-orchestrator-neon → agy.orch.neon；gemini-pro-orchestrator → agy.orch.carbon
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
	// Antigravity 的分档变体（gemini-4-hydrogen-tiered）与本体同一个图标。
	id = strings.TrimSuffix(id, "-tiered")
	if rest, ok := strings.CutPrefix(id, "gemini-pro-orchestrator"); ok {
		if el := strings.TrimPrefix(rest, "-"); agyIconElements[el] {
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
	series, _, ok := modelSeries(id)
	if !ok {
		return ModelIconGeneric
	}
	family, variant, _ := strings.Cut(series, "-")
	switch family {
	case "gemini":
		if agyIconElements[variant] {
			return "agy." + variant
		}
	case "gpt":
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

// modelIconKeyWithName 在 ID 未写明 Orchestrator 元素（如无后缀或自定义显示名）时，优先按目录显示名里的预设元素解析。
func modelIconKeyWithName(id, displayName string) string {
	norm := strings.ToLower(strings.TrimSpace(id))
	if strings.HasPrefix(norm, "gemini-pro-orchestrator") && displayName != "" {
		if preset := strings.ToLower(OrchestratorPresetLabel(displayName, id)); agyIconElements[preset] {
			return "agy.orch." + preset
		}
	}
	return ModelIconKey(id)
}

// menuIconModel 是模型按钮该画哪个模型：选了就是选的，没选时是在用的，都没有时是「默认」现在指向的。
func menuIconModel(spec ModelMenuSpec, reported string, own []ModelOption) string {
	if spec.Chosen != "" {
		return spec.Chosen
	}
	if reported != "" {
		return reported
	}
	for _, o := range own {
		if o.Value == DefaultModel {
			return o.ResolvedModel
		}
	}
	return ""
}
