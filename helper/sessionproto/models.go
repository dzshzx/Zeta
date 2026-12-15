package sessionproto

import (
	"net/url"
	"slices"
	"strings"
)

// RelayModel 是中转或模型目录报的一个模型。
type RelayModel struct {
	DefaultEffort         string   `json:"defaultEffort,omitempty"`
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

// SpeedForModel 返回模型支持的速度档。继承的默认 Ultrafast 可以退到 Fast；没有可用的档位时用标准。
func SpeedForModel(want string, tiers []string, inherited bool) string {
	if slices.Contains(tiers, want) {
		return want
	}
	if inherited && want == SpeedUltrafast && slices.Contains(tiers, SpeedFast) {
		return SpeedFast
	}
	return SpeedStandard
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

// ModelCatalog 是当前来源的模型清单和继承值。ModelEfforts 按完整模型 ID 指定强度，优先于 Effort。
type ModelCatalog struct {
	Effort       string            `json:"effort,omitempty"`
	ModelEfforts map[string]string `json:"modelEfforts,omitempty"`
	Relay        string            `json:"relay"`
	Model        string            `json:"model"`
	Models       []RelayModel      `json:"models"`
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

// APIKeyAccountPrefix 标识官方 API Key（及指向官方地址的中转）的匿名归属键前缀，用于与未知费率的第三方中转区分。
const APIKeyAccountPrefix = "apikey:"

// APIKeyAccountID 为非空身份键幂等补齐 APIKeyAccountPrefix 前缀。
func APIKeyAccountID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" || strings.HasPrefix(id, APIKeyAccountPrefix) {
		return id
	}
	return APIKeyAccountPrefix + id
}

// IsAPIKeyAccountID 判断身份键是否携带官方 API Key 前缀。
func IsAPIKeyAccountID(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), APIKeyAccountPrefix)
}

// IsOfficialOpenAIBaseURL 判断上游地址是否指向 OpenAI 官方 HTTPS 默认端口接口（空串表示沿用官方默认地址）。
func IsOfficialOpenAIBaseURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil || u.Host == "" {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "api.openai.com" || host == "chatgpt.com"
}
