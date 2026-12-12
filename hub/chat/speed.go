package chat

import (
	"slices"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

// SpeedSpec 是跨端共用的速度档选择器投影。Choices 为空时不给选：工具没有速度档、走中转，或当前模型、套餐只有标准。
type SpeedSpec struct {
	// Active 是实际生效的那一档；当前模型不支持对话选的那一档时是标准
	Active  string       `json:"active"`
	Choices []MenuChoice `json:"choices"`
}

// Faster 报告现在是不是比标准快。
func (s SpeedSpec) Faster() bool { return len(s.Choices) > 0 && s.Active != sessionproto.SpeedStandard }

// ActiveName 是在用的那一档的名字。
func (s SpeedSpec) ActiveName() string { return SpeedName(s.Active) }

// SpeedName 是速度档的名字；Fast、Ultrafast 是 OpenAI 的产品名，各语言都不翻译。
func SpeedName(value string) string {
	switch value {
	case sessionproto.SpeedFast:
		return "Fast"
	case sessionproto.SpeedUltrafast:
		return "Ultrafast"
	}
	return locales.SpeedStandard()
}

// BuildSpeedSpec 算对话 s 的速度档菜单：listed 是模型清单来自工具自己（没走中转），fallbackModel、lists 同 BuildEffortSpec。
// 能选哪几档看当前模型在清单里的声明，服务端已按账号的套餐筛过。
func BuildSpeedSpec(s State, listed bool, fallbackModel string, lists ...[]ModelOption) SpeedSpec {
	if s.Speed == nil || !listed {
		return SpeedSpec{}
	}
	model := s.activeModel(fallbackModel)
	tiers := speedTiersIn(model, append([][]ModelOption{s.Models}, lists...))
	if len(tiers) == 0 {
		return SpeedSpec{}
	}
	spec := SpeedSpec{Active: sessionproto.SpeedStandard, Choices: speedChoices(tiers)}
	if slices.Contains(tiers, *s.Speed) {
		spec.Active = *s.Speed
	}
	return spec
}

// speedChoices 是标准和 tiers 各档的选项；没有标准以外的档位时为 nil。
func speedChoices(tiers []string) []MenuChoice {
	if len(tiers) == 0 {
		return nil
	}
	out := make([]MenuChoice, 0, len(tiers)+1)
	for _, tier := range append([]string{sessionproto.SpeedStandard}, tiers...) {
		out = append(out, MenuChoice{Value: tier, Name: SpeedName(tier)})
	}
	return out
}

// speedTiersIn 是 model 在 lists 里第一份列了它的清单中声明的速度档；还不知道是哪个模型时是第一份有内容的清单里各模型的合集。
func speedTiersIn(model string, lists [][]ModelOption) []string {
	for _, list := range lists {
		if model == "" {
			if len(list) > 0 {
				return speedTiersUnion(list, func(o ModelOption) []string { return o.SpeedTiers })
			}
			continue
		}
		if o, ok := MatchModelTarget(list, model, func(o ModelOption) (string, string) { return o.Value, o.ResolvedModel }, nil); ok {
			return o.SpeedTiers
		}
	}
	return nil
}

// DefaultSpeedChoices 是设置页「默认速度」的选项：标准，和 models 里任一模型能用的各档（选的那档只对支持它的模型生效）。没有模型能用标准以外的档位时为 nil。
func DefaultSpeedChoices(models []ModelChoice) []MenuChoice {
	return speedChoices(speedTiersUnion(models, func(m ModelChoice) []string { return m.SpeedTiers }))
}

// speedTiersUnion 是 items 里各模型能用的速度档合在一起，从慢到快。
func speedTiersUnion[T any](items []T, tiers func(T) []string) []string {
	var all []string
	for _, it := range items {
		all = append(all, tiers(it)...)
	}
	return sessionproto.SpeedTiersOf(all)
}
