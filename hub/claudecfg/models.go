package claudecfg

import (
	"slices"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// knownEffortOrder 是思考强度档位的规范排序（从低到高），用于过滤并排序模型支持档位。
var knownEffortOrder = []string{"low", "medium", "high", "xhigh", "max", "ultra"}

// OrchestratorModel 是双模型编排（Orchestrator）角色的可选基础模型及其支持的思考强度档位。
type OrchestratorModel struct {
	Value         string   `json:"value"`
	Label         string   `json:"label"`
	ID            string   `json:"id,omitempty"`
	EffortLevels  []string `json:"effortLevels,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
}

// OrchestratorModels 基于模型清单派生双模型编排可选基础模型（排除默认占位与 Orchestrator 预设自身），
// 并为每个模型规范化排序其思考强度档位与默认回退档位。
func OrchestratorModels(models []chat.ModelChoice) []OrchestratorModel {
	out := make([]OrchestratorModel, 0, len(models))
	for _, m := range models {
		if m.Value == "" || m.Value == "default" || m.Orchestrator || chat.IsOrchestratorModel(m.Value) {
			continue
		}
		levels := normalizeEffortLevels(m.EffortLevels)
		out = append(out, OrchestratorModel{
			Value:         m.Value,
			Label:         m.Label,
			ID:            m.ID,
			EffortLevels:  levels,
			DefaultEffort: defaultOrchestratorEffort(levels),
		})
	}
	return out
}

// MatchOrchestratorModel 按两轮匹配可选基础模型（先精确匹配 Value 或非空 ID，未命中时再按 SplitEffortVariant 剥离变体后缀后的基础 ID 匹配）。
func MatchOrchestratorModel(models []OrchestratorModel, target string) *OrchestratorModel {
	if target == "" {
		return nil
	}
	match := func(want string) *OrchestratorModel {
		for i := range models {
			m := &models[i]
			if m.Value == want || (m.ID != "" && m.ID == want) {
				return m
			}
		}
		return nil
	}
	if m := match(target); m != nil {
		return m
	}
	if base, _, ok := sessionproto.SplitEffortVariant(target); ok {
		return match(base)
	}
	return nil
}

// ResolveOrchestratorEffort 计算切换到 pickedModel 后的思考强度：若当前档位仍受支持则保留，否则回退该模型默认档位。
func ResolveOrchestratorEffort(models []OrchestratorModel, pickedModel, curEffort string) string {
	if pickedModel == "" {
		return ""
	}
	matched := MatchOrchestratorModel(models, pickedModel)
	if matched == nil || len(matched.EffortLevels) == 0 {
		return ""
	}
	if curEffort != "" && slices.Contains(matched.EffortLevels, curEffort) {
		return curEffort
	}
	return matched.DefaultEffort
}

func normalizeEffortLevels(allowed []string) []string {
	if len(allowed) == 0 {
		return nil
	}
	out := make([]string, 0, len(allowed))
	for _, lv := range knownEffortOrder {
		if slices.Contains(allowed, lv) {
			out = append(out, lv)
		}
	}
	return out
}

func defaultOrchestratorEffort(levels []string) string {
	if len(levels) == 0 {
		return ""
	}
	if slices.Contains(levels, "high") {
		return "high"
	}
	return levels[0]
}
