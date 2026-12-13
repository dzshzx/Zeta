// Package claudecfg 汇总客户端读写远端主机与工具配置的共享常量、默认值聚合与思考强度投影。
// 主机级设置（默认 CLI、自动标题、压缩时机、默认工作目录、闲置超时）与 CLI 原生配置均由目标主机上的 Zeta 核心持久化管理。
package claudecfg

import "time"

// 客户端调用远端配置与 CLI 慢操作时的共享超时，供移动端转发（hub/mobile）与桌面端配置页（windows/internal/ui/claudecfg）共用。
const (
	// SlowCallTimeout 是连 MCP 服务器、装卸插件等配置类慢请求的超时。
	SlowCallTimeout = 3 * time.Minute
	// CLIActionTimeout 是安装或更新 CLI（claude/agy/codex install、update）的超时（核心端自身上限 5 分钟）。
	CLIActionTimeout = 6 * time.Minute
)

// CompactPercents 是压缩时机可选的几档（有效窗口的百分比）。
var CompactPercents = []int{50, 60, 70, 80, 90}

// CompactWindows 是有效上下文窗口可选的几档（token 数）。
var CompactWindows = []int64{200_000, 300_000, 400_000, 500_000, 600_000, 800_000, 1_000_000}

// AutoCompactLimits 是自动压缩 token 上限可选的几档（token 数）。
var AutoCompactLimits = []int64{100_000, 150_000, 200_000, 300_000, 400_000, 500_000}

// IdleChoices 是闲置自动结束时长可选的几档（分钟，0 为不自动结束）。
var IdleChoices = []int{5, 10, 30, 60, 120, 0}
