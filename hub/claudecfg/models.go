package claudecfg

import (
	"cmp"
	"slices"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// AgentModel 是子代理可用的模型。固定项只补充档位，沿用工具描述中的名称和顺序。
// nil 档位沿用工具菜单，空列表表示模型不支持指定强度。
type AgentModel struct {
	Value         string   `json:"value"`
	Label         string   `json:"label"`
	EffortLevels  []string `json:"effortLevels"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	Fixed         bool     `json:"fixed,omitempty"`
}

// AgentModels 按设备菜单的顺序列出可写进子代理文件的模型。别名已在固定项里时，仍可用完整 ID 锁定版本。
func AgentModels(info sessionproto.HarnessInfo, models []chat.ModelChoice) []AgentModel {
	if !info.Caps.SubagentDeviceModels {
		return nil
	}
	fixed := make(map[string]bool)
	for _, m := range info.SubagentModels {
		fixed[m.Value] = true
	}
	var out []AgentModel
	seen := make(map[string]bool)
	for _, m := range models {
		id := cmp.Or(m.ID, m.Value)
		if id == "" || m.Orchestrator {
			continue
		}
		levels := m.EffortLevels
		if len(m.SupportedEffortLevels) > 0 {
			levels = slices.DeleteFunc(slices.Clone(m.SupportedEffortLevels), func(level string) bool {
				return !sessionproto.ValidAgentEffort(info.Name, level)
			})
		} else if levels == nil && info.Caps.Effort == sessionproto.EffortPerModel {
			levels = info.EffortLevelsFor(id)
		}
		if m.Value != "" && fixed[m.Value] && !seen[m.Value] && levels != nil {
			out = append(out, AgentModel{Value: m.Value, Fixed: true, EffortLevels: levels})
			seen[m.Value] = true
		}
		if seen[id] || fixed[id] {
			continue
		}
		seen[id] = true
		label := m.Label
		if id != m.Value {
			label = m.IDName
		}
		agent := AgentModel{Value: id, Label: cmp.Or(label, id), EffortLevels: levels}
		// 指定具体模型却省略强度时，Codex 会校验继承的主对话强度，可能拒绝派发。
		if info.Caps.Effort == sessionproto.EffortPerModel && len(levels) > 0 {
			if slices.Contains(levels, m.DefaultEffort) {
				agent.DefaultEffort = m.DefaultEffort
			} else if len(m.SupportedEffortLevels) > 0 {
				agent.DefaultEffort = levels[0]
			}
		}
		out = append(out, agent)
	}
	return out
}

// ModelSource* 标识配置页模型清单的来源（同 claudecfg.models 的 source）。
const (
	ModelSourceUnknown = "unknown"
	ModelSourceHarness = "harness"
	ModelSourceRelay   = "relay"
)

// EffortRow 是默认思考强度配置页（EffortFixed）中的一行，由 hub/claudecfg 统一按模型分档与行过滤规则计算后下发两端。
// Model 为空串表示顶层「其他模型」（未单独设置的旧版或其他模型共用的全局默认档位），此时 Title 为空，由各端按本地化文案展示。
type EffortRow struct {
	Model  string   `json:"model"`
	Title  string   `json:"title,omitempty"`
	Value  string   `json:"value"`
	Levels []string `json:"levels"`
}

// EffortConfig 是默认思考强度配置页（EffortFixed）与内联下拉（EffortPerModel）的跨端统一投影。
// InlineLevels 非空即表示内联思考强度下拉可见；InlineClearable 为真表示允许选空串清回工具内置默认。
type EffortConfig struct {
	Mode            string      `json:"mode,omitempty"`
	Rows            []EffortRow `json:"rows"`
	InlineValue     string      `json:"inlineValue,omitempty"`
	InlineLevels    []string    `json:"inlineLevels,omitempty"`
	InlineClearable bool        `json:"inlineClearable,omitempty"`
}

// BuildEffortConfig 统一计算某工具的新对话默认思考强度配置：
//   - EffortFixed：按模型清单顺序聚合重复 ID，过滤不支持且未配置的模型与未单独配置的旧版模型（均归入末尾「其他模型」全局默认），合并已下线配置并在末尾追加「其他模型」行；
//   - EffortPerModel：
//     1) Caps.EffortStandalone 为真（如 Codex，默认思考强度独立存储）：允许未选默认模型、走中转或仅回退清单时展示并可清回默认，命中具体模型声明时收窄至其档位；
//     2) 否则（如 Antigravity，思考强度编码在默认模型名中）：仅在非中转且默认模型明确支持可调思考强度时返回非空 InlineLevels（精确匹配与变体后缀回落两轮匹配）。
func BuildEffortConfig(info sessionproto.HarnessInfo, source string, models []chat.ModelChoice, defaults coreapi.Defaults) EffortConfig {
	out := EffortConfig{
		Mode: info.Caps.Effort,
		Rows: []EffortRow{},
	}
	switch info.Caps.Effort {
	case sessionproto.EffortFixed:
		out.Rows = buildFixedEffortRows(info, source, models, defaults)
	case sessionproto.EffortPerModel:
		if info.Caps.EffortStandalone {
			out.InlineLevels, out.InlineValue, out.InlineClearable = buildStandaloneEffort(info, models, defaults)
		} else if source == ModelSourceHarness && defaults.Model != "" && defaults.Model != chat.DefaultModel && !chat.IsOrchestratorModel(defaults.Model) {
			if m, ok := chat.MatchModelTarget(models, defaults.Model,
				func(c chat.ModelChoice) (string, string) { return c.Value, c.ID },
				func(c chat.ModelChoice) bool { return len(chat.NormalizeEffortLevels(c.EffortLevels)) > 0 },
			); ok {
				out.InlineValue = defaults.Effort
				out.InlineLevels = chat.NormalizeEffortLevels(m.EffortLevels)
			}
		}
	}
	return out
}

func buildStandaloneEffort(info sessionproto.HarnessInfo, models []chat.ModelChoice, defaults coreapi.Defaults) (levels []string, value string, clearable bool) {
	model := defaults.Model
	if model == chat.DefaultModel {
		model = ""
	}
	if chat.IsOrchestratorModel(model) {
		return nil, "", false
	}
	if m, ok := chat.MatchModelTarget(models, model,
		func(c chat.ModelChoice) (string, string) { return c.Value, c.ID },
		func(c chat.ModelChoice) bool { return c.EffortLevels != nil },
	); ok {
		levels = chat.NormalizeEffortLevels(m.EffortLevels)
	} else {
		levels = info.EffortLevelsFor(model)
	}
	if len(levels) == 0 {
		// 明确不支持思考强度的模型：未配置时隐藏，已配置旧值时仅展示该值并允许清回默认
		if defaults.Effort == "" {
			return nil, "", false
		}
		return []string{defaults.Effort}, defaults.Effort, true
	}
	return levels, defaults.Effort, true
}

type effortModelAgg struct {
	id         string
	title      string
	older      bool
	levels     []string
	hasSupport bool
	hasDeny    bool
}

func buildFixedEffortRows(info sessionproto.HarnessInfo, source string, models []chat.ModelChoice, defaults coreapi.Defaults) []EffortRow {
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
		levels := resolveAggEffortLevels(info, agg)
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
			Levels: info.EffortLevelsFor(e.Model),
		})
	}

	rows = append(rows, EffortRow{
		Model:  "",
		Value:  defaults.Effort,
		Levels: info.EffortLevelsFor(""),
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
			if norm := chat.NormalizeEffortLevels(m.EffortLevels); len(norm) > 0 {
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

func resolveAggEffortLevels(info sessionproto.HarnessInfo, agg effortModelAgg) []string {
	if agg.hasSupport {
		return agg.levels
	}
	if agg.hasDeny {
		return []string{}
	}
	return info.EffortLevelsFor(agg.id)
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
		levels := chat.NormalizeEffortLevels(m.EffortLevels)
		out = append(out, OrchestratorModel{
			Value:         m.Value,
			Label:         m.Label,
			ID:            m.ID,
			EffortLevels:  levels,
			DefaultEffort: sessionproto.DefaultOrchestratorEffort(levels),
		})
	}
	return out
}

// MatchOrchestratorModel 按两轮匹配可选基础模型（先精确匹配 Value 或非空 ID，未命中时再按 SplitEffortVariant 剥离变体后缀后的基础 ID 匹配）。
func MatchOrchestratorModel(models []OrchestratorModel, target string) *OrchestratorModel {
	if m, ok := chat.MatchModelTarget(models, target,
		func(m OrchestratorModel) (string, string) { return m.Value, m.ID },
		nil,
	); ok {
		return &m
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
