package usage

import (
	"cmp"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// CacheDropReason 是相邻轮次 Prompt Cache 命中率骤降的归因种类码。
type CacheDropReason string

const (
	// CacheDropModelSwitch 表示切换了主对话模型导致前缀缓存重建。
	CacheDropModelSwitch CacheDropReason = "model_switch"
	// CacheDropCompactReset 表示两轮之间触发了上下文压缩，前缀已重建。
	CacheDropCompactReset CacheDropReason = "compact_reset"
	// CacheDropEffortSwitch 表示同模型切换了思考强度档位，服务端缓存池不互通。
	CacheDropEffortSwitch CacheDropReason = "effort_switch"
	// CacheDropErrorRetry 表示上轮或本轮异常后重试导致缓存未命中。
	CacheDropErrorRetry CacheDropReason = "error_retry"
	// CacheDropIdleTTL 表示两轮空闲间隔超过对应模型的服务端缓存保活窗口。
	CacheDropIdleTTL CacheDropReason = "idle_ttl"
	// CacheDropPrefixBreak 表示本轮仍有部分缓存命中，但后续历史前缀失效或被驱逐。
	CacheDropPrefixBreak CacheDropReason = "prefix_break"
	// CacheDropEvicted 表示活跃期内缓存归零，通常为服务端切换节点、KV 驱逐或前缀规则变更。
	CacheDropEvicted CacheDropReason = "cache_evict"
)

// CacheDrop 是某轮相对前序有效轮次发生缓存掉底的结构化归因结果。
type CacheDrop struct {
	Reason    CacheDropReason `json:"reason"`
	GapSec    int64           `json:"gap_sec,omitempty"`
	FromModel string          `json:"from_model,omitempty"`
	ToModel   string          `json:"to_model,omitempty"`
	FromValue string          `json:"from_value,omitempty"`
	ToValue   string          `json:"to_value,omitempty"`
}

const (
	cacheDropMinTotalInput int64   = 20_000
	cacheDropMinUncached   int64   = 15_000
	cacheDropPrevMinPct    float64 = 50
	cacheDropCurMaxPct     float64 = 25
	cacheDropMinDeltaPct   float64 = 50
)

// fillCacheDrops 按轮次顺序计算并回填每一轮的 Prompt Cache 掉底归因。
// 对未达门槛、进行中或未发生骤降的轮次清空 CacheDrop，保证重复调用幂等。
func fillCacheDrops(turns []Turn) {
	for i := range turns {
		turns[i].CacheDrop = nil
	}

	var prev *Turn
	var prevPct float64
	sawCompact := false
	sawError := false

	for i := range turns {
		cur := &turns[i]
		if cur.CompactedBefore {
			sawCompact = true
		}
		if cur.PrevError {
			sawError = true
		}
		if cur.InFlight {
			continue
		}

		curIn := cur.Tokens.totalInput()
		if curIn < cacheDropMinTotalInput {
			if cur.IsError {
				sawError = true
			}
			continue
		}

		curPct, _ := cur.Tokens.CacheHitRate()
		curUncached := turnUncachedInput(cur.Tokens)

		if prev != nil && curUncached >= cacheDropMinUncached && isSharpCacheDrop(prevPct, curPct) {
			cur.CacheDrop = classifyCacheDrop(*prev, *cur, sawCompact, sawError)
		}

		prev = cur
		prevPct = curPct
		sawCompact = false
		sawError = cur.IsError
	}
}

func turnUncachedInput(t Tokens) int64 {
	return max(t.Input, 0) + max(t.CacheWrite, 0)
}

func turnStartMs(startMs, endMs int64, dur *int64) int64 {
	if startMs > 0 {
		return startMs
	}
	if endMs <= 0 {
		return 0
	}
	start := endMs
	if dur != nil && *dur > 0 && *dur < start {
		start -= *dur
	}
	return start
}

func isSharpCacheDrop(prevPct, curPct float64) bool {
	return (prevPct >= cacheDropPrevMinPct && curPct <= cacheDropCurMaxPct) ||
		(prevPct-curPct >= cacheDropMinDeltaPct)
}

func splitModelEffort(raw string) (base, effort string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if b, lv, ok := sessionproto.SplitEffortVariant(strings.ToLower(raw)); ok {
		return b, lv
	}
	return raw, ""
}

func classifyCacheDrop(prev, cur Turn, sawCompact, sawError bool) *CacheDrop {
	prevModel := strings.TrimSpace(prev.Model)
	curModel := strings.TrimSpace(cur.Model)
	prevBase, prevVarEffort := splitModelEffort(prevModel)
	curBase, curVarEffort := splitModelEffort(curModel)
	if prevBase != "" && curBase != "" && !strings.EqualFold(prevBase, curBase) {
		return &CacheDrop{
			Reason:    CacheDropModelSwitch,
			FromModel: prevModel,
			ToModel:   curModel,
		}
	}
	if sawCompact {
		return &CacheDrop{Reason: CacheDropCompactReset}
	}
	prevEffort := cmp.Or(strings.TrimSpace(prev.Effort), prevVarEffort)
	curEffort := cmp.Or(strings.TrimSpace(cur.Effort), curVarEffort)
	if prevEffort != "" && curEffort != "" && !strings.EqualFold(prevEffort, curEffort) {
		return &CacheDrop{
			Reason:    CacheDropEffortSwitch,
			FromValue: prevEffort,
			ToValue:   curEffort,
		}
	}
	if sawError || cur.IsError {
		return &CacheDrop{Reason: CacheDropErrorRetry}
	}
	if gapMs := idleGapMs(prev, cur); gapMs > idleTTLThresholdMs(cmp.Or(curModel, prevModel)) {
		gapSec := max(int64(1), (gapMs+500)/1000)
		return &CacheDrop{
			Reason: CacheDropIdleTTL,
			GapSec: gapSec,
		}
	}
	if cur.Tokens.CacheRead > 0 {
		return &CacheDrop{Reason: CacheDropPrefixBreak}
	}
	return &CacheDrop{Reason: CacheDropEvicted}
}

func idleGapMs(prev, cur Turn) int64 {
	if prev.EndedAtMs <= 0 {
		return 0
	}
	start := turnStartMs(cur.StartedAtMs, cur.EndedAtMs, cur.DurationMs)
	if start <= prev.EndedAtMs {
		return 0
	}
	return start - prev.EndedAtMs
}

// idleTTLThresholdMs 按模型族返回服务端隐式缓存的保守保活窗口（毫秒）。
func idleTTLThresholdMs(model string) int64 {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(m, "flash"), strings.Contains(m, "helium"):
		return 120_000 // Gemini Flash / Helium 安全窗口约 2 分钟
	case strings.Contains(m, "gemini"), strings.Contains(m, "neon"),
		strings.Contains(m, "carbon"), strings.Contains(m, "hydrogen"):
		return 210_000 // Gemini Pro 系列安全窗口约 3.5 分钟
	default:
		return 300_000 // Claude / Codex / 其余模型默认 5 分钟
	}
}
