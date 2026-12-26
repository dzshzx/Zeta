package sessionproto

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	DefaultIdleMinutes = 10
	MaxIdleMinutes     = 1440

	DefaultFastGUIMaxTurns      = 45
	MinFastGUIMaxTurns          = 1
	MaxFastGUIMaxTurns          = 200
	MaxFastGUIEndpoints         = 16
	MaxFastGUIEndpointNameRunes = 80
)

// FastGUIEndpointIDPattern 匹配合法的 FastGUI 端点标识（1–64 位小写字母/数字/下划线/连字符，首字符须为小写字母或数字）。
var FastGUIEndpointIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidFastGUIEndpointID 判断 id 是否符合 FastGUI 端点标识格式。
func ValidFastGUIEndpointID(id string) bool {
	return FastGUIEndpointIDPattern.MatchString(id)
}

// ValidFastGUIEndpointName 判断 name（去除首尾空白后）是否非空、不含控制字符且不超过 MaxFastGUIEndpointNameRunes 个 runes。
func ValidFastGUIEndpointName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > MaxFastGUIEndpointNameRunes {
		return false
	}
	return !strings.ContainsFunc(trimmed, unicode.IsControl)
}

// ValidOpenAIReasoningEffort 判断思考强度是否为 OpenAI-compatible 协议允许的取值（"" | "none" | "low" | "medium" | "high" | "xhigh"，拒绝 "max"）。
func ValidOpenAIReasoningEffort(effort string) bool {
	switch effort {
	case "", "none", "low", "medium", "high", "xhigh":
		return true
	default:
		return false
	}
}

// ValidFastGUIReasoningEffort 判断思考强度是否为 FastGUI 协议允许的取值（同 ValidOpenAIReasoningEffort）。
func ValidFastGUIReasoningEffort(effort string) bool {
	return ValidOpenAIReasoningEffort(effort)
}

// ValidFastGUIMaxTurns 判断最大轮数是否合法（0 表示默认 45，或显式正数 1..200）。
func ValidFastGUIMaxTurns(n int) bool {
	return n == 0 || (n >= MinFastGUIMaxTurns && n <= MaxFastGUIMaxTurns)
}

// FastGUIEndpoint 是一台主机上保存的单套 FastGUI 视觉模型端点非敏感配置。
type FastGUIEndpoint struct {
	// ID 是端点的稳定标识（正则 ^[a-z0-9][a-z0-9_-]{0,63}$）；数组元素内 JSON 键为 id。
	ID string `json:"id"`
	// Name 是用户可见的端点名称（非空，<=80 runes）。
	Name string `json:"name"`
	// BaseURL 是 OpenAI-compatible 端点地址（不含 userinfo、query、fragment）。
	BaseURL string `json:"base_url"`
	// Model 是视觉模型名称。
	Model string `json:"model"`
	// ReasoningEffort 是思考强度（"" | "none" | "low" | "medium" | "high" | "xhigh"，拒绝 "max"）。
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// HasKey 仅标识主机是否已保存可读的独立版本密钥文件，绝不回传密文。
	HasKey bool `json:"has_key,omitempty"`
	// KeyRev 是无敏感单调密钥版本号（0 表示合法无密钥端点；>0 对应 fastgui-keys/<id>-v<key_rev>）。
	KeyRev uint64 `json:"key_rev,omitempty"`
	// AllowFailover 表示主用端点故障时是否允许自动降级到本端点，默认 false。
	AllowFailover bool `json:"allow_failover,omitempty"`
}

// CoreSettings 是一台主机上 Zeta 核心统一持有的主机级设置快照（system.settings 应答与 system.settings 推送共用）。
type CoreSettings struct {
	// DefaultHarness 是生效的默认 CLI 工具（"agy" / "codex"）。
	DefaultHarness string `json:"default_harness"`
	// DefaultHarnessSet 表示用户是否显式设置过默认 CLI（false 时 DefaultHarness 为核心按已安装工具推荐的结果）。
	DefaultHarnessSet bool `json:"default_harness_set,omitempty"`
	// AutoTitle 表示是否自动为对话生成标题，默认 true。
	AutoTitle bool `json:"auto_title"`
	// AutoTitleSet 表示是否显式设置过自动标题。
	AutoTitleSet bool `json:"auto_title_set,omitempty"`
	// NextSuggestion 表示回合结束后是否在空输入框生成下一句建议，默认 true。
	NextSuggestion bool `json:"next_suggestion"`
	// NextSuggestionSet 表示是否显式设置过下一句建议开关。
	NextSuggestionSet bool `json:"next_suggestion_set,omitempty"`
	// DefaultCwd 是这台主机新对话的默认工作目录（POSIX 绝对路径，空串表示由主机自行回退家目录）。
	DefaultCwd string `json:"default_cwd,omitempty"`
	// IdleMinutes 是闲置自动结束托管进程的时长（分钟，0 为不自动结束，默认 10）。
	IdleMinutes int `json:"idle_minutes"`
	// IdleMinutesSet 表示是否显式设置过闲置时长。
	IdleMinutesSet bool `json:"idle_minutes_set,omitempty"`
	// ThinkingTranslateEnabled 表示是否启用思维链自动翻译，默认 false。
	ThinkingTranslateEnabled bool `json:"thinking_translate_enabled,omitempty"`
	// ThinkingTranslateBaseURL 是思维链翻译所用的 OpenAI-compatible 端点地址。
	ThinkingTranslateBaseURL string `json:"thinking_translate_base_url,omitempty"`
	// ThinkingTranslateModel 是思维链翻译所用的模型名。
	ThinkingTranslateModel string `json:"thinking_translate_model,omitempty"`
	// ThinkingTranslateReasoningEffort 是思维链翻译所用的思考强度（"" | "none" | "low" | "medium" | "high" | "xhigh"，拒绝 "max"）。
	ThinkingTranslateReasoningEffort string `json:"thinking_translate_reasoning_effort,omitempty"`
	// ThinkingTranslateHasKey 仅标识主机是否已保存独立密钥文件，绝不回传密文。
	ThinkingTranslateHasKey bool `json:"thinking_translate_has_key,omitempty"`
	// ThinkingTranslateKeyRev 是无敏感单调修订号，每次密钥文件实际新建、内容变化或删除时递增。
	ThinkingTranslateKeyRev uint64 `json:"thinking_translate_key_rev,omitempty"`
	// FastGUIEnabled 表示是否启用手机快速操作（FastGUI），默认 false。
	FastGUIEnabled bool `json:"fastgui_enabled,omitempty"`
	// FastGUIActiveID 是当前激活的 FastGUI 端点 ID（空串表示未激活任何端点）。
	FastGUIActiveID string `json:"fastgui_active_id,omitempty"`
	// FastGUIEndpoints 是主机保存的 FastGUI 端点配置列表（保留用户顺序，上限 16 套）。
	FastGUIEndpoints []FastGUIEndpoint `json:"fastgui_endpoints,omitempty"`
	// FastGUIMaxTurns 是 FastGUI 默认最大执行轮数（0 表示默认 45，显式正数范围为 1..200）。
	FastGUIMaxTurns int `json:"fastgui_max_turns,omitempty"`
}

// Equal 报告两份主机核心设置快照是否等价；FastGUIEndpoints 中 nil 与空切片视为等价。
func (s CoreSettings) Equal(other CoreSettings) bool {
	return s.DefaultHarness == other.DefaultHarness &&
		s.DefaultHarnessSet == other.DefaultHarnessSet &&
		s.AutoTitle == other.AutoTitle &&
		s.AutoTitleSet == other.AutoTitleSet &&
		s.NextSuggestion == other.NextSuggestion &&
		s.NextSuggestionSet == other.NextSuggestionSet &&
		s.DefaultCwd == other.DefaultCwd &&
		s.IdleMinutes == other.IdleMinutes &&
		s.IdleMinutesSet == other.IdleMinutesSet &&
		s.ThinkingTranslateEnabled == other.ThinkingTranslateEnabled &&
		s.ThinkingTranslateBaseURL == other.ThinkingTranslateBaseURL &&
		s.ThinkingTranslateModel == other.ThinkingTranslateModel &&
		s.ThinkingTranslateReasoningEffort == other.ThinkingTranslateReasoningEffort &&
		s.ThinkingTranslateHasKey == other.ThinkingTranslateHasKey &&
		s.ThinkingTranslateKeyRev == other.ThinkingTranslateKeyRev &&
		s.FastGUIEnabled == other.FastGUIEnabled &&
		s.FastGUIActiveID == other.FastGUIActiveID &&
		s.FastGUIMaxTurns == other.FastGUIMaxTurns &&
		slices.Equal(s.FastGUIEndpoints, other.FastGUIEndpoints)
}

// Clone 返回隔离 FastGUIEndpoints 底层数组的浅深副本，供发布、缓存与 OnChange 边界防御使用。
func (s CoreSettings) Clone() CoreSettings {
	s.FastGUIEndpoints = slices.Clone(s.FastGUIEndpoints)
	return s
}

// ActiveFastGUIEndpoint 返回当前激活的 FastGUI 端点；未选择或不存在时 ok 为 false。
func (s CoreSettings) ActiveFastGUIEndpoint() (FastGUIEndpoint, bool) {
	activeID := strings.TrimSpace(s.FastGUIActiveID)
	if activeID == "" {
		return FastGUIEndpoint{}, false
	}
	for _, ep := range s.FastGUIEndpoints {
		if ep.ID == activeID {
			return ep, true
		}
	}
	return FastGUIEndpoint{}, false
}

// FastGUIReady 返回手机快速操作（FastGUI）是否已启用且当前激活端点具备非空 BaseURL 与 Model。
func (s CoreSettings) FastGUIReady() bool {
	if !s.FastGUIEnabled {
		return false
	}
	ep, ok := s.ActiveFastGUIEndpoint()
	if !ok {
		return false
	}
	return strings.TrimSpace(ep.BaseURL) != "" && strings.TrimSpace(ep.Model) != ""
}

// FastGUIStandbyCount 返回除当前激活端点之外的其他已配置 FastGUI 端点数量。
func (s CoreSettings) FastGUIStandbyCount() int {
	activeID := strings.TrimSpace(s.FastGUIActiveID)
	count := 0
	for _, ep := range s.FastGUIEndpoints {
		if ep.ID != "" && ep.ID != activeID {
			count++
		}
	}
	return count
}

// FastGUIFailoverEndpoints 按用户列表顺序返回除当前激活端点外、显式允许故障转移
// （AllowFailover == true）且 BaseURL 与 Model 均非空的完整端点列表。
func (s CoreSettings) FastGUIFailoverEndpoints() []FastGUIEndpoint {
	activeID := strings.TrimSpace(s.FastGUIActiveID)
	var out []FastGUIEndpoint
	for _, ep := range s.FastGUIEndpoints {
		if ep.ID == "" || ep.ID == activeID || !ep.AllowFailover {
			continue
		}
		if strings.TrimSpace(ep.BaseURL) == "" || strings.TrimSpace(ep.Model) == "" {
			continue
		}
		out = append(out, ep)
	}
	return out
}

// EffectiveFastGUIMaxTurns 返回生效的默认最大轮数（未设置或非法时回退 DefaultFastGUIMaxTurns）。
func (s CoreSettings) EffectiveFastGUIMaxTurns() int {
	if s.FastGUIMaxTurns >= MinFastGUIMaxTurns && s.FastGUIMaxTurns <= MaxFastGUIMaxTurns {
		return s.FastGUIMaxTurns
	}
	return DefaultFastGUIMaxTurns
}

// ThinkingTranslateReady 返回思维链自动翻译是否已启用且已配置必需的端点地址与模型（API Key 可为空以兼容本地无鉴权端点）。
func (s CoreSettings) ThinkingTranslateReady() bool {
	return s.ThinkingTranslateEnabled &&
		strings.TrimSpace(s.ThinkingTranslateBaseURL) != "" &&
		strings.TrimSpace(s.ThinkingTranslateModel) != ""
}

// DefaultCoreSettings 返回默认的主机核心设置快照（未显式设置时的通用基准值）；空串使用 DefaultNewHarness()。
func DefaultCoreSettings(defaultHarness string) CoreSettings {
	h := DefaultNewHarness()
	if parsed, err := ParseHarness(defaultHarness); err == nil {
		h = parsed
	}
	return CoreSettings{
		DefaultHarness: h,
		AutoTitle:      true,
		NextSuggestion: true,
		IdleMinutes:    DefaultIdleMinutes,
	}
}

// CoreSettingsPatch 是更新主机核心设置的局部补丁；nil 字段保持不变。
type CoreSettingsPatch struct {
	DefaultHarness                   *string `json:"default_harness,omitempty"`
	AutoTitle                        *bool   `json:"auto_title,omitempty"`
	NextSuggestion                   *bool   `json:"next_suggestion,omitempty"`
	DefaultCwd                       *string `json:"default_cwd,omitempty"`
	IdleMinutes                      *int    `json:"idle_minutes,omitempty"`
	ThinkingTranslateEnabled         *bool   `json:"thinking_translate_enabled,omitempty"`
	ThinkingTranslateBaseURL         *string `json:"thinking_translate_base_url,omitempty"`
	ThinkingTranslateModel           *string `json:"thinking_translate_model,omitempty"`
	ThinkingTranslateReasoningEffort *string `json:"thinking_translate_reasoning_effort,omitempty"`
	// ThinkingTranslateAPIKey 为只写字段：nil 保持不变，"" 清空并删除已存密钥，非空原子写入独立 0o600 密钥文件。
	ThinkingTranslateAPIKey *string `json:"thinking_translate_api_key,omitempty"`
	// FastGUIEnabled 开关主机级 FastGUI 手机快速操作。
	FastGUIEnabled *bool `json:"fastgui_enabled,omitempty"`
	// FastGUIActiveID 切换当前激活的 FastGUI 端点 ID（空串表示清空激活态，非空须已存在）。
	FastGUIActiveID *string `json:"fastgui_active_id,omitempty"`
	// FastGUIMaxTurns 设置默认最大执行轮数（0 表示恢复默认 45，显式正数 1..200）。
	FastGUIMaxTurns *int `json:"fastgui_max_turns,omitempty"`
	// IfUnset 为 true 时，仅写入核心里尚未显式设置的字段（用于初始探测推荐，不覆盖已设值）。
	IfUnset bool `json:"if_unset,omitempty"`
}

// CoreSettingsPush 是核心向订阅 system.settings_watch 的客户端推送的设置变更消息。
type CoreSettingsPush struct {
	Type     string       `json:"type"`
	Settings CoreSettings `json:"settings"`
}

// ParseCoreSettings 解析核心推送的一条 system.settings 消息；缺失或非法的 default_harness 直接报错。
func ParseCoreSettings(line []byte) (CoreSettings, error) {
	var msg CoreSettingsPush
	if err := json.Unmarshal(line, &msg); err != nil {
		return CoreSettings{}, err
	}
	h, err := ParseHarness(msg.Settings.DefaultHarness)
	if err != nil {
		return CoreSettings{}, err
	}
	msg.Settings.DefaultHarness = h
	return msg.Settings, nil
}

// ValidHarness 判断 name 是否是已知的正式工具名（仅认 "agy" / "codex"，不含空串或未知值）。
func ValidHarness(name string) bool {
	return name == HarnessAgy || name == HarnessCodex
}

// NormalizeDefaultCwd 规整主机默认工作目录：空串合法（表示清除并回退主机默认）；非空须为以 / 开头的 POSIX 绝对路径。
func NormalizeDefaultCwd(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", true
	}
	if !strings.HasPrefix(s, "/") || strings.ContainsAny(s, "\x00\r\n") {
		return "", false
	}
	return path.Clean(s), true
}
