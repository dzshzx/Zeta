package sessionproto

import (
	"encoding/json"
	"path"
	"strings"
)

const (
	DefaultIdleMinutes = 10
	MaxIdleMinutes     = 1440
)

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
	// ThinkingTranslateHasKey 仅标识主机是否已保存独立密钥文件，绝不回传密文。
	ThinkingTranslateHasKey bool `json:"thinking_translate_has_key,omitempty"`
	// ThinkingTranslateKeyRev 是无敏感单调修订号，每次密钥文件实际新建、内容变化或删除时递增。
	ThinkingTranslateKeyRev uint64 `json:"thinking_translate_key_rev,omitempty"`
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
	DefaultHarness           *string `json:"default_harness,omitempty"`
	AutoTitle                *bool   `json:"auto_title,omitempty"`
	NextSuggestion           *bool   `json:"next_suggestion,omitempty"`
	DefaultCwd               *string `json:"default_cwd,omitempty"`
	IdleMinutes              *int    `json:"idle_minutes,omitempty"`
	ThinkingTranslateEnabled *bool   `json:"thinking_translate_enabled,omitempty"`
	ThinkingTranslateBaseURL *string `json:"thinking_translate_base_url,omitempty"`
	ThinkingTranslateModel   *string `json:"thinking_translate_model,omitempty"`
	// ThinkingTranslateAPIKey 为只写字段：nil 保持不变，"" 清空并删除已存密钥，非空原子写入独立 0o600 密钥文件。
	ThinkingTranslateAPIKey *string `json:"thinking_translate_api_key,omitempty"`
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
