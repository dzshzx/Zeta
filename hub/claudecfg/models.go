package claudecfg

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// ModelSource* 标识配置页模型清单的来源（同 claudecfg.models 的 source）。
const (
	ModelSourceUnknown = "unknown"
	ModelSourceHarness = "harness"
	ModelSourceRelay   = "relay"
)

// EffortRow 是默认思考强度配置页（EffortFixed）中的一行，由 hub/claudecfg 统一按模型分档与行过滤规则计算后下发三端。
// Model 为空串表示顶层「其他模型」（未单独设置的旧版或其他模型共用的全局默认档位），此时 Title 为空，由各端按本地化文案展示。
type EffortRow struct {
	Model  string   `json:"model"`
	Title  string   `json:"title,omitempty"`
	Value  string   `json:"value"`
	Levels []string `json:"levels"`
}

// EffortConfig 是默认思考强度配置页（EffortFixed）与内联下拉（EffortPerModel）的跨端统一投影。
type EffortConfig struct {
	Mode          string      `json:"mode,omitempty"`
	Rows          []EffortRow `json:"rows"`
	InlineVisible bool        `json:"inlineVisible,omitempty"`
	InlineValue   string      `json:"inlineValue,omitempty"`
	InlineLevels  []string    `json:"inlineLevels,omitempty"`
	DefaultLevels []string    `json:"defaultLevels,omitempty"`
}

// BuildEffortConfig 统一计算某工具的新对话默认思考强度配置：
//   - EffortFixed：按模型清单顺序聚合重复 ID，过滤不支持且未配置的模型与未单独配置的旧版模型（均归入末尾「其他模型」全局默认），合并已下线配置并在末尾追加「其他模型」行；
//   - EffortPerModel：仅在非中转且默认模型明确支持可调思考强度时展示内联下拉（按精确匹配与变体后缀回落两轮匹配）。
func BuildEffortConfig(info sessionproto.HarnessInfo, source string, models []chat.ModelChoice, defaults coreapi.Defaults) EffortConfig {
	defaultLevels := normalizeEffortLevels(info.Caps.EffortLevels)
	if info.Caps.Effort == sessionproto.EffortFixed && len(defaultLevels) == 0 {
		defaultLevels = slices.Clone(sessionproto.KnownEffortLevels)
	}
	out := EffortConfig{
		Mode:          info.Caps.Effort,
		Rows:          []EffortRow{},
		DefaultLevels: defaultLevels,
	}
	switch info.Caps.Effort {
	case sessionproto.EffortFixed:
		out.Rows = buildFixedEffortRows(info, source, models, defaults, defaultLevels)
	case sessionproto.EffortPerModel:
		if source == ModelSourceHarness && defaults.Model != "" && defaults.Model != chat.DefaultModel && !chat.IsOrchestratorModel(defaults.Model) {
			if levels := matchPerModelEffortLevels(models, defaults.Model); len(levels) > 0 {
				out.InlineVisible = true
				out.InlineValue = defaults.Effort
				out.InlineLevels = levels
			}
		}
	}
	return out
}

type effortModelAgg struct {
	id         string
	title      string
	older      bool
	levels     []string
	hasSupport bool
	hasDeny    bool
}

func buildFixedEffortRows(info sessionproto.HarnessInfo, source string, models []chat.ModelChoice, defaults coreapi.Defaults, defaultLevels []string) []EffortRow {
	configured := make(map[string]string, len(defaults.Efforts))
	for _, e := range defaults.Efforts {
		if e.Model != "" {
			configured[e.Model] = e.Level
		}
	}
	aggs := aggregateEffortModels(models, source)
	rows := make([]EffortRow, 0, len(aggs)+len(defaults.Efforts)+1)
	listed := make(map[string]bool, len(aggs)+len(defaults.Efforts))

	for _, agg := range aggs {
		levels := resolveAggEffortLevels(info, agg, defaultLevels)
		val := configured[agg.id]
		if (len(levels) == 0 || agg.older) && val == "" {
			continue
		}
		rows = append(rows, EffortRow{
			Model:  agg.id,
			Title:  agg.title,
			Value:  val,
			Levels: nonNilStrings(levels),
		})
		listed[agg.id] = true
	}

	for _, e := range defaults.Efforts {
		if e.Model == "" || listed[e.Model] {
			continue
		}
		listed[e.Model] = true
		rows = append(rows, EffortRow{
			Model:  e.Model,
			Title:  cmp.Or(chat.ReadableModel(e.Model), e.Model),
			Value:  e.Level,
			Levels: nonNilStrings(fallbackEffortLevels(info, e.Model, defaultLevels)),
		})
	}

	rows = append(rows, EffortRow{
		Model:  "",
		Value:  defaults.Effort,
		Levels: nonNilStrings(slices.Clone(defaultLevels)),
	})
	return rows
}

func aggregateEffortModels(models []chat.ModelChoice, source string) []effortModelAgg {
	out := make([]effortModelAgg, 0, len(models))
	idxByID := make(map[string]int, len(models))
	for _, m := range models {
		if m.ID == "" {
			continue
		}
		idx, exists := idxByID[m.ID]
		if !exists {
			idx = len(out)
			idxByID[m.ID] = idx
			out = append(out, effortModelAgg{
				id:    m.ID,
				title: effortModelTitle(m, source),
				older: m.Older,
			})
		} else if !m.Older {
			out[idx].older = false
		}
		if m.EffortLevels != nil {
			if norm := normalizeEffortLevels(m.EffortLevels); len(norm) > 0 {
				if !out[idx].hasSupport {
					out[idx].levels = norm
					out[idx].hasSupport = true
				}
			} else {
				out[idx].hasDeny = true
			}
		}
	}
	return out
}

func resolveAggEffortLevels(info sessionproto.HarnessInfo, agg effortModelAgg, defaultLevels []string) []string {
	if agg.hasSupport {
		return agg.levels
	}
	if agg.hasDeny {
		return []string{}
	}
	return fallbackEffortLevels(info, agg.id, defaultLevels)
}

func effortModelTitle(m chat.ModelChoice, source string) string {
	if source == ModelSourceRelay {
		return cmp.Or(m.Label, m.ID)
	}
	if readable := chat.ReadableModel(m.ID); readable != "" && readable != m.ID {
		return readable
	}
	if m.IDName != "" && m.IDName != m.ID {
		return m.IDName
	}
	return cmp.Or(m.Label, m.ID)
}

func fallbackEffortLevels(info sessionproto.HarnessInfo, modelID string, defaultLevels []string) []string {
	if chat.IsOrchestratorModel(modelID) {
		return []string{}
	}
	lower := strings.ToLower(strings.TrimSpace(modelID))
	for _, rule := range info.ModelEfforts {
		if rule.Match == "" || strings.Contains(lower, strings.ToLower(rule.Match)) {
			return nonNilStrings(normalizeEffortLevels(rule.Levels))
		}
	}
	return nonNilStrings(slices.Clone(defaultLevels))
}

func matchPerModelEffortLevels(models []chat.ModelChoice, target string) []string {
	if levels, matched := matchExactEffortLevels(models, target); matched {
		return levels
	}
	if base, _, ok := sessionproto.SplitEffortVariant(target); ok {
		levels, _ := matchExactEffortLevels(models, base)
		return levels
	}
	return nil
}

func matchExactEffortLevels(models []chat.ModelChoice, target string) (levels []string, matched bool) {
	for _, m := range models {
		if m.Value != target && (m.ID == "" || m.ID != target) {
			continue
		}
		matched = true
		if m.EffortLevels != nil {
			if norm := normalizeEffortLevels(m.EffortLevels); len(norm) > 0 {
				return norm, true
			}
		}
	}
	return nil, matched
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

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
	for _, lv := range sessionproto.KnownEffortLevels {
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
