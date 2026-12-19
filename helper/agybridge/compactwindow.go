package agybridge

import (
	"os"
	"regexp"
	"strconv"
	"strings"
)

// agy 在上下文涨到「自动压缩窗口」时压缩会话，这个数比模型本身的窗口小得多；ACP 不报它：usage_update 的 size
// 是模型本身的窗口（Gemini 是 1048576），按它画用量条会显得离压缩还很远。桥照 agy 的规则自己算出来，当作这个会话的上下文窗口。
//
// 规则：环境变量 AGY_CLI_AUTO_COMPACT_OVERRIDE 给了就用它，写法是 token 数（700000）、K 或 M 的简写（800K、0.5M，按 1000 进位）、
// 模型窗口的百分比（80%）；没给、写得不对或超过模型窗口（2M、150%）时是 agy 自己的默认 512000。
//
// 实测 agy 1.6.0：各种写法换算出的 token 数取自官方客户端发给 agy server 的 checkpointConfig.maxTokenLimit，
// 默认值取自 server 报的 contextWindowUsage.maxContextTokens（Gemini 4 的各个模型）；agy acp --process-per-session 下变量生效，
// 60K 时在 88K 压缩，没给时到 164K 仍不压缩，150% 时在 554K 压缩。1.5.32 的 agy acp 下 60K 与 +60K 的表现与 1.6.0 相同（+60K 不认）。
const (
	compactOverrideEnv   = "AGY_CLI_AUTO_COMPACT_OVERRIDE"
	defaultCompactWindow = 512_000
)

// compactOverridePattern 是 agy 认的写法：整数 token 数，或带一个后缀（%、K/k、M/m）的十进制数。
// 正负号、指数、省掉整数或小数部分（.5M、5.M）、不带后缀的小数、数字与后缀之间的空格它都不认。
var compactOverridePattern = regexp.MustCompile(`^(?:(\d+)|(\d+(?:\.\d+)?)([%KkMm]))$`)

// compactWindow 是模型窗口为 size 时 agy 的自动压缩窗口；override 是 AGY_CLI_AUTO_COMPACT_OVERRIDE 的值，
// agy 不认它时按默认。size 还不知道（不大于 0）时是 0。
func compactWindow(size int64, override string) int64 {
	if size <= 0 {
		return 0
	}
	if n := parseCompactOverride(override, size); n > 0 {
		return n
	}
	return min(defaultCompactWindow, size)
}

// parseCompactOverride 把 AGY_CLI_AUTO_COMPACT_OVERRIDE 的值换成 token 数；agy 不认的写法、不足 1 或超过模型窗口 size 时是 0。
func parseCompactOverride(text string, size int64) int64 {
	if size <= 0 {
		return 0
	}
	m := compactOverridePattern.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return 0
	}
	scale := 1.0
	switch m[3] {
	case "%":
		scale = float64(size) / 100
	case "K", "k":
		scale = 1e3
	case "M", "m":
		scale = 1e6
	}
	v, err := strconv.ParseFloat(m[1]+m[2], 64)
	if err != nil {
		return 0
	}
	if n := v * scale; n <= float64(size) {
		if n == float64(size) {
			return size
		}
		return int64(n)
	}
	return 0
}

// contextWindow 是这个会话实际能用到多大的上下文：agy 的自动压缩窗口（见 compactWindow）。变量从桥自己的环境里读，
// agy 进程的环境就是照它起的。模型窗口还没报来时是 0。
func (b *bridge) contextWindow() int64 {
	return compactWindow(b.windowSize, os.Getenv(compactOverrideEnv))
}
