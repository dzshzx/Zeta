package sessionproto

import (
	"strings"
	"time"
)

// 核心端与中枢端共享的 config.* / CLI 远程调用超时常量。
const (
	// DefaultCoreCallTimeout 是常规核心 RPC 的默认超时。
	DefaultCoreCallTimeout = 60 * time.Second
	// SlowConfigCallTimeout 是连 MCP 服务器、装卸插件、模型探测等配置类慢请求的超时。
	SlowConfigCallTimeout = 3 * time.Minute
	// CLIActionTimeout 是安装或更新 CLI（agy/codex install、update）的超时（核心端自身上限 5 分钟）。
	CLIActionTimeout = 6 * time.Minute
	// ThinkingTranslateTimeout 是思维链翻译与端点连通性测试（serve[bulk]）的单次请求超时。
	ThinkingTranslateTimeout = 30 * time.Second
	// FastGUITestTimeout 是 FastGUI 端点连通性测试（system.test_fastgui，经 serve[bulk]）的单次请求超时。
	FastGUITestTimeout = 45 * time.Second
)

// IsSlowConfigMethod 报告一个 config.* RPC 方法是否可能触发外部 CLI、网络或模型探测而需要慢超时。
func IsSlowConfigMethod(method string) bool {
	switch {
	case strings.HasPrefix(method, "config.plugins."),
		strings.HasPrefix(method, "config.mcp."),
		method == "config.skills.import",
		strings.HasPrefix(method, "config.phone_mcp."),
		strings.HasPrefix(method, "config.peer_mcp."),
		method == "config.models.read",
		strings.HasPrefix(method, "config.agy.settings."):
		return true
	default:
		return false
	}
}
