package agybridge

import (
	"math"
	"os"
	"strconv"
	"strings"
)

// agy 在上下文涨到「自动压缩窗口」时压缩会话，这个数比模型本身的窗口小得多；ACP 不报它：usage_update 的 size
// 是模型本身的窗口（Gemini 是 1048576），按它画用量条会显得离压缩还很远。桥照 agy 的规则自己算出来，当作这个会话的上下文窗口。
//
// 规则（agy 1.5.20）：环境变量 AGY_CLI_AUTO_COMPACT_OVERRIDE 给了就用它，写法是 token 数（700000）、K 或 M 的简写
// （800K、0.5M，按 1000 进位）、模型窗口的百分比（80%），不超过模型窗口；没给时是 agy 自己的默认。
// 实测（一台主机上 42 个会话的 49 次压缩，记录里 CHECKPOINT 那一步的输入 token 数）：变量设成 400K 的进程在 401K–406K 压缩，
// 没设的在 513K–552K 压缩（Gemini 的各个模型都是）。默认值 512000 是从后一组的下界推出来的，agy 没有地方报它。
const (
	compactOverrideEnv   = "AGY_CLI_AUTO_COMPACT_OVERRIDE"
	defaultCompactWindow = 512_000
)

// compactWindow 是模型窗口为 size 时 agy 的自动压缩窗口；override 是 AGY_CLI_AUTO_COMPACT_OVERRIDE 的值，
// 空着或写得不对时按默认。size 还不知道（不大于 0）时是 0。
func compactWindow(size int64, override string) int64 {
	if size <= 0 {
		return 0
	}
	if n := parseCompactOverride(override, size); n > 0 {
		return min(n, size)
	}
	return min(defaultCompactWindow, size)
}

// parseCompactOverride 把 AGY_CLI_AUTO_COMPACT_OVERRIDE 的值换成 token 数，超过模型窗口 size 时是 size；认不出时是 0。
// 数字后面最多一个后缀（%、K/k、M/m），数字须是有限的正数。
func parseCompactOverride(text string, size int64) int64 {
	s := strings.TrimSpace(text)
	scale := 1.0
	if s != "" {
		suffix := true
		switch s[len(s)-1] {
		case '%':
			scale = float64(size) / 100
		case 'K', 'k':
			scale = 1e3
		case 'M', 'm':
			scale = 1e6
		default:
			suffix = false
		}
		if suffix {
			s = s[:len(s)-1]
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	if n := v * scale; n < float64(size) {
		return int64(n)
	}
	return size
}

// contextWindow 是这个会话实际能用到多大的上下文：agy 的自动压缩窗口（见 compactWindow）。变量从桥自己的环境里读，
// agy 进程的环境就是照它起的。模型窗口还没报来时是 0。
func (b *bridge) contextWindow() int64 {
	return compactWindow(b.windowSize, os.Getenv(compactOverrideEnv))
}
