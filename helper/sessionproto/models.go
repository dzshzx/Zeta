package sessionproto

import (
	"slices"
	"strings"
)

// RelayModel 是中转或模型目录报的一个模型。
type RelayModel struct {
	ID                    string   `json:"id"`
	DisplayName           string   `json:"displayName"`
	SupportsEffort        *bool    `json:"supportsEffort,omitempty"`
	SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
	// SpeedTiers 是标准以外能用的速度档（KnownSpeedTiers 里的，从慢到快）；服务端已按账号的套餐筛过
	SpeedTiers []string `json:"speedTiers,omitempty"`
}

// 速度档的取值，同 Codex 的 service_tier。
const (
	SpeedStandard  = "default"
	SpeedFast      = "priority"
	SpeedUltrafast = "ultrafast"
)

// KnownSpeedTiers 是标准以外认得的速度档，从慢到快。
var KnownSpeedTiers = []string{SpeedFast, SpeedUltrafast}

// NormalizeSpeed 把速度档的各种写法归一：空串还是空串，Codex 的旧写法 fast 是 SpeedFast；不认识的（如 flex）ok 为假。
func NormalizeSpeed(value string) (speed string, ok bool) {
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case "", SpeedStandard, SpeedFast, SpeedUltrafast:
		return v, true
	case "fast":
		return SpeedFast, true
	case "standard":
		return SpeedStandard, true
	}
	return "", false
}

// SpeedTiersOf 从模型声明的服务档位 ids 里挑出认得的速度档，照 KnownSpeedTiers 的顺序；没有时为 nil。
func SpeedTiersOf(ids []string) []string {
	var out []string
	for _, tier := range KnownSpeedTiers {
		if slices.Contains(ids, tier) {
			out = append(out, tier)
		}
	}
	return out
}

// ModelCatalog 是生效中转的名称、默认模型和可用模型列表。没有生效中转时三个字段都为空；中转没设默认模型时 Model 为空，
// 由调用方填上继承的用户级默认值。
type ModelCatalog struct {
	Relay  string       `json:"relay"`
	Model  string       `json:"model"`
	Models []RelayModel `json:"models"`
}

// ServiceTiers 是 Codex 模型声明的服务档位（model/list 的 serviceTiers、models_cache.json 的 service_tiers）。
type ServiceTiers []struct {
	ID string `json:"id"`
}

// Speeds 是其中的速度档，见 SpeedTiersOf。
func (ts ServiceTiers) Speeds() []string {
	ids := make([]string, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	return SpeedTiersOf(ids)
}
