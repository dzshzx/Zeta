package usage

import "math"

// Turn 是一轮（用户发一次、到 result 为止）的用量。
type Turn struct {
	// Number 是本轮在完整对话中的 1-based 真实轮号；为 0 时展示层按数组下标补齐。
	Number int `json:"number,omitempty"`
	// TurnID 是本轮对应的稳定轮次标识（Codex 为原生 turn_id，Antigravity 为 step-<N>，其余工具为对应用户消息条目 ID），供中枢按标识映射统计。
	TurnID string `json:"turn_id,omitempty"`
	// InFlight 为真表示这一轮仍在生成中（如 Codex 流式增量已入账但尚未收到 result / 终态）；已结算轮次为 false。
	InFlight      bool   `json:"in_flight,omitempty"`
	Tokens        Tokens `json:"tokens"`
	ThoughtTokens int64  `json:"thought_tokens,omitempty"`
	// CostUSD 是实际费用或按价目表折算的费用，算不出来时没有。Codex 订阅号用订阅等值美元，官方 API Key 用 API 标价，第三方中转不估价。
	CostUSD    *float64 `json:"cost_usd,omitempty"`
	DurationMs *int64   `json:"duration_ms,omitempty"`
	// CostEstimated：费用不是引擎直接报的，是按 token 数和价目表估的。从会话记录恢复的含子代理（各按自己的模型估）；
	// 基线未知的实时一轮（接上的进程还一轮没跑完、/clear 之后，见 Tracker）只有主对话的，不含子代理。
	CostEstimated bool `json:"cost_estimated,omitempty"`

	// StepTiming 是本轮主对话模型步的原始计时累计量（历史旧记录无数据时为空）。
	StepTiming

	// 以下可选元信息用于计算相邻轮次的 Prompt Cache 掉底归因（omitempty 保持兼容）。
	Model           string     `json:"model,omitempty"`
	Effort          string     `json:"effort,omitempty"`
	StartedAtMs     int64      `json:"started_at_ms,omitempty"`
	EndedAtMs       int64      `json:"ended_at_ms,omitempty"`
	CompactedBefore bool       `json:"compacted_before,omitempty"`
	PrevError       bool       `json:"prev_error,omitempty"`
	IsError         bool       `json:"is_error,omitempty"`
	CacheDrop       *CacheDrop `json:"cache_drop,omitempty"`
}

func (t *Turn) addTiming(st StepTiming) {
	t.StepTiming = t.StepTiming.Add(st)
}

// BackgroundUsage 是不属于单一父轮的后台协同成员（如跨多轮常驻 /swarm 成员）累计用量。
type BackgroundUsage struct {
	Tokens        Tokens   `json:"tokens"`
	ThoughtTokens int64    `json:"thought_tokens,omitempty"`
	CostUSD       *float64 `json:"cost_usd,omitempty"`
	CostEstimated bool     `json:"cost_estimated,omitempty"`
}

// Level 是上下文快满时的提醒档位。
type Level string

const (
	LevelNormal   Level = "normal"
	LevelWarning  Level = "warning"
	LevelCritical Level = "critical"
)

// Usage 是一个对话的用量，整份推给客户端（conv.state 的 usage），客户端照着显示，不再计算。
type Usage struct {
	// ContextTokens 是主对话最近一次请求实测的上下文占用；还没有实测或刚压缩完时是引擎的估算（ContextEstimated）。
	ContextTokens    *int64 `json:"context_tokens,omitempty"`
	ContextEstimated bool   `json:"context_estimated,omitempty"`
	// ContextWindow 是上下文窗口：优先用引擎自己算的（会按 autoCompactWindow 设置缩小），
	// 其次是以前在这台主机上学到的，最后是模型本身的窗口。
	ContextWindow *int64 `json:"context_window,omitempty"`
	// Model 是主对话实际用的模型（如 claude-opus-5-5）。
	Model       string           `json:"model,omitempty"`
	Turns       []Turn           `json:"turns,omitempty"`
	Background  *BackgroundUsage `json:"background,omitempty"`
	Compactions int              `json:"compactions,omitempty"`
	// Incomplete 为真表示本用量统计尚未包含更早的历史轮次（与消息列表分页 earlier 解耦）。
	Incomplete bool `json:"incomplete,omitempty"`
	// AppliedEffort 是引擎报告的、当前实际生效的思考强度。
	AppliedEffort string `json:"applied_effort,omitempty"`
	// AutoCompact：这个进程开没开自动压缩（get_context_usage 的 isAutoCompactEnabled）；还没问到时没有。
	AutoCompact *bool `json:"auto_compact,omitempty"`
	// CompactAt 是自动压缩会在上下文到多少 token 时触发（已算上给进程的百分比，见 compactThreshold）；关着或还不知道时没有。
	CompactAt *int64 `json:"compact_at,omitempty"`

	// Total 是各轮 token 之和。
	Total Tokens `json:"total"`
	// TotalThoughtTokens 是各轮独立思考 token 之和（实时与磁盘一致）。
	TotalThoughtTokens int64 `json:"total_thought_tokens,omitempty"`
	// TotalCost 是已知费用之和；一轮都算不出来时没有。
	TotalCost *float64 `json:"total_cost,omitempty"`
	// CostPartial：有些轮次连估都估不出费用（模型不在价目表里）。
	CostPartial bool `json:"cost_partial,omitempty"`
	// CostEstimated：有些轮次（从会话记录恢复的、接上后台进程后的第一轮）的费用是估的。
	CostEstimated bool `json:"cost_estimated,omitempty"`
	// Fraction 是上下文占窗口的比例（0..1）；占用或窗口不知道时没有。
	Fraction *float32 `json:"fraction,omitempty"`
	// CompactFraction 是压缩点在窗口里的位置（0..1）；不知道压缩点时没有。
	CompactFraction *float32 `json:"compact_fraction,omitempty"`
	Level           Level    `json:"level"`
	// AvgTTFTMs 是本对话已记录首字延迟的模型步的算术平均（毫秒）；无记录时没有。
	AvgTTFTMs *int64 `json:"avg_ttft_ms,omitempty"`
	// TokensPerSecond 是本对话已结算解码步的加权平均输出速度（tok/s）；无有效记录时没有。
	TokensPerSecond *float64 `json:"tokens_per_second,omitempty"`
}

func (u *Usage) fill() {
	u.fillWithTiming(StepTiming{})
}

func (u *Usage) fillWithTiming(extra StepTiming) {
	u.Total = Tokens{}
	u.TotalThoughtTokens = 0
	u.TotalCost = nil
	u.CostPartial = false
	u.CostEstimated = false
	timing := extra
	for _, t := range u.Turns {
		u.addTokensCost(t.Tokens, t.CostUSD, t.CostEstimated)
		u.TotalThoughtTokens += t.ThoughtTokens
		timing = timing.Add(t.StepTiming)
	}
	if u.Background != nil {
		u.addTokensCost(u.Background.Tokens, u.Background.CostUSD, u.Background.CostEstimated)
		u.TotalThoughtTokens += u.Background.ThoughtTokens
	}
	fillCacheDrops(u.Turns)
	u.AvgTTFTMs = timing.AvgTTFTMs()
	u.TokensPerSecond = timing.TokensPerSecond()
	u.Fraction = ratio(u.ContextTokens, u.ContextWindow)
	if u.CompactAt != nil && *u.CompactAt > 0 {
		u.CompactFraction = ratio(u.CompactAt, u.ContextWindow)
	}
	u.Level = u.level()
}

func (u *Usage) addTokensCost(tok Tokens, cost *float64, estimated bool) {
	u.Total = u.Total.Add(tok)
	if cost == nil {
		u.CostPartial = true
	} else {
		u.TotalCost = ptr(orZeroF(u.TotalCost) + *cost)
	}
	if estimated {
		u.CostEstimated = true
	}
}

func orZeroF(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func ratio(part, whole *int64) *float32 {
	if part == nil || whole == nil || *whole <= 0 {
		return nil
	}
	f := float32(float64(*part) / float64(*whole))
	return ptr(min(max(f, 0), 1))
}

// level：快满时提醒。知道压缩点时按离压缩点多近算（到 95% 就是马上要压缩了）；不知道时按窗口算：
// 默认在窗口减去约 3.3 万处压缩，92% 左右就到了；自动压缩关着时窗口满了就发不出去。
func (u *Usage) level() Level {
	if u.ContextTokens == nil {
		return LevelNormal
	}
	critical, warning := float32(0.92), float32(0.75)
	var f float32
	switch {
	case u.CompactAt != nil && *u.CompactAt > 0:
		f = float32(float64(*u.ContextTokens) / float64(*u.CompactAt))
		critical, warning = 0.95, 0.80
	case u.Fraction != nil:
		f = *u.Fraction
	default:
		return LevelNormal
	}
	switch {
	case f >= critical:
		return LevelCritical
	case f >= warning:
		return LevelWarning
	}
	return LevelNormal
}

// summaryBuffer 是在有效窗口里留给压缩摘要的余量。
const summaryBuffer = 13_000

// compactThreshold 是实际的压缩点。reported 是 get_context_usage 的 autoCompactThreshold（不含百分比），
// percent 是起进程时给的自动压缩百分比覆盖值（1..100 以外当作没给）。
//
// 算法：有效窗口 E = 压缩窗口 − min(模型最大输出, 20000)，默认在 E − 13000 处压缩，
// 也就是它报的 autoCompactThreshold；给了百分比 p 时压到 min(⌊E × p/100⌋, E − 13000)，只会更早、不会更晚。
// 用双精度算（与 JS 的 Math.floor(e * (p / 100)) 一致），整数算法在个别数上会差 1（比如 10 万的 29%）。
func compactThreshold(reported *int64, percent int) *int64 {
	if reported == nil {
		return nil
	}
	if percent < 1 || percent > 100 {
		return ptr(*reported)
	}
	effective := *reported + summaryBuffer
	return ptr(min(int64(math.Floor(float64(effective)*(float64(percent)/100))), *reported))
}
