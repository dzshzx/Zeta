package usage

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// price 是一个模型每百万 token 的美元数；writeFactor 是 usage 未分档时缓存写入相对输入价的倍率（0 表示默认 2 倍，即 1 小时档）。
type price struct {
	input, output, cacheRead float64
	writeFactor              float64
}

// prices 是 Anthropic 与 Gemini 4 API 的公开标价，用来给没有费用数据的轮次估个数（会话记录里只有 token，Antigravity 不上报美元；Claude Code 实时报的费用以它报的为准）。
// 键是不带日期、思考档位与窗口标记的模型号。照官方价目表手工维护：出了新模型或调了价要改这张表，表里没有的模型算不出来。
//
// Anthropic 缓存写入按存多久分两档：5 分钟的是输入价的 1.25 倍，1 小时的是 2 倍；usage 里没分档时按 1 小时算（Claude Code 写的是这一档）。
// Gemini 4 采用隐式缓存（当前无单独缓存写入计数，带 TTL 的缓存写入默认 1.25 倍），输出价含思考 token。
// 快速模式（usage.speed 为 fast）整体按 2 倍。Haiku 5.5 提示词超过 100K 时的加价不算。
var prices = map[string]price{
	"claude-fable-5-2":  {input: 8.0, output: 40.0, cacheRead: 0.20},
	"claude-mythos-5-2": {input: 8.0, output: 40.0, cacheRead: 0.20},
	"claude-fable-5-1":  {input: 10.0, output: 50.0, cacheRead: 0.25},
	"claude-mythos-5-1": {input: 10.0, output: 50.0, cacheRead: 0.25},
	"claude-fable-5":    {input: 10.0, output: 50.0, cacheRead: 1.0},
	"claude-mythos-5":   {input: 10.0, output: 50.0, cacheRead: 1.0},
	"claude-opus-5-5":   {input: 4.0, output: 20.0, cacheRead: 0.20},
	"claude-opus-5":     {input: 5.0, output: 25.0, cacheRead: 0.5},
	"claude-opus-4-8":   {input: 5.0, output: 25.0, cacheRead: 0.5},
	"claude-opus-4-7":   {input: 5.0, output: 25.0, cacheRead: 0.5},
	"claude-opus-4-6":   {input: 5.0, output: 25.0, cacheRead: 0.5},
	"claude-sonnet-5-5": {input: 2.0, output: 10.0, cacheRead: 0.10},
	"claude-sonnet-5":   {input: 2.0, output: 10.0, cacheRead: 0.2},
	"claude-sonnet-4-6": {input: 3.0, output: 15.0, cacheRead: 0.3},
	"claude-haiku-5-5":  {input: 0.1, output: 0.5, cacheRead: 0.01},
	"claude-haiku-4-5":  {input: 1.0, output: 5.0, cacheRead: 0.1},

	"gemini-4-carbon":               {input: 4.0, output: 20.0, cacheRead: 0.20, writeFactor: 1.25},
	"gemini-4-argon":                {input: 4.0, output: 20.0, cacheRead: 0.20, writeFactor: 1.25},
	"gemini-4-neon":                 {input: 3.0, output: 15.0, cacheRead: 0.15, writeFactor: 1.25},
	"gemini-4-hydrogen":             {input: 1.5, output: 7.5, cacheRead: 0.075, writeFactor: 1.25},
	"gemini-4-hydrogen-tiered":      {input: 1.5, output: 7.5, cacheRead: 0.075, writeFactor: 1.25},
	"gemini-flash-worker-agy":       {input: 1.5, output: 7.5, cacheRead: 0.075, writeFactor: 1.25},
	"gemini-3.5-flash-lite":         {input: 0.30, output: 2.50, cacheRead: 0.03, writeFactor: 1.25},
	"gemini-pro-orchestrator":       {input: 4.0, output: 20.0, cacheRead: 0.20, writeFactor: 1.25},
	"gemini-pro-orchestrator-argon": {input: 4.0, output: 20.0, cacheRead: 0.20, writeFactor: 1.25},
	"gemini-pro-orchestrator-neon":  {input: 3.0, output: 15.0, cacheRead: 0.15, writeFactor: 1.25},
}

// priceOf 查模型号的价格：模型号后面可能带方括号里的窗口标记（[1m]）、思考档位后缀（-low/-medium/-high/-xhigh/-max）或 8 位日期（-20261001）。
func priceOf(model string) (price, bool) {
	name, _, _ := strings.Cut(model, "[")
	if p, ok := prices[name]; ok {
		return p, true
	}
	for _, lv := range sessionproto.EffortLevels {
		if trimmed, ok := strings.CutSuffix(name, "-"+lv); ok && trimmed != "" {
			name = trimmed
			break
		}
	}
	if n := len(name); n > 9 && name[n-9] == '-' && allDigits(name[n-8:]) {
		name = name[:n-9]
	}
	p, ok := prices[name]
	return p, ok
}

func allDigits(s string) bool {
	for _, c := range []byte(s) {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// estimateCost 是模型 model 的一次请求按标价要多少美元。模型不在表里、usage 是空的时 ok 为 false。
func estimateCost(model string, u *apiUsage) (usd float64, ok bool) {
	p, ok := priceOf(model)
	if !ok {
		return 0, false
	}
	t, ok := u.tokens()
	if !ok {
		return 0, false
	}
	var shortLived int64
	if u.CacheCreation != nil {
		shortLived = orZero(u.CacheCreation.Ephemeral5m)
	}
	return costOfTokens(p, t, shortLived, u.Speed == "fast"), true
}

// estimateTokensCost 按模型标价估算一组四项 token 的美元数（无缓存分档、非快速模式）。
func estimateTokensCost(model string, t Tokens) (float64, bool) {
	p, ok := priceOf(model)
	if !ok || t.Total() <= 0 {
		return 0, false
	}
	return costOfTokens(p, t, 0, false), true
}

func costOfTokens(p price, t Tokens, shortLived int64, fast bool) float64 {
	write5m := min(max(shortLived, 0), t.CacheWrite)
	writeRest := t.CacheWrite - write5m
	writeFactor := p.writeFactor
	if writeFactor == 0 {
		writeFactor = 2
	}
	standard := float64(t.Input)*p.input +
		float64(t.Output)*p.output +
		float64(t.CacheRead)*p.cacheRead +
		float64(write5m)*p.input*1.25 +
		float64(writeRest)*p.input*writeFactor
	if fast {
		standard *= 2
	}
	return standard / 1_000_000
}
