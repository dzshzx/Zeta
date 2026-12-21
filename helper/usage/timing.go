package usage

import "math"

// minDecodeMs 是单步端到端模型计时的最低门槛（毫秒）：低于此值通常是极短单包/非流式瞬间落盘，不计入 tok/s。
const minDecodeMs = 500

// StepTiming 是一次或多次主对话模型生成步的原始计时累计量。
// 跨步、跨轮一律合并原始量再求均：TTFT 按步数算术平均，tok/s 按总输出 token 除以总端到端模型步耗时（含 TTFT，不含工具等待）加权平均。
type StepTiming struct {
	TTFTMs       int64 `json:"ttft_ms,omitempty"`
	TTFTSteps    int   `json:"ttft_steps,omitempty"`
	DecodeMs     int64 `json:"decode_ms,omitempty"`
	DecodeTokens int64 `json:"decode_tokens,omitempty"`
}

// Add 合并两份计时累计量。
func (a StepTiming) Add(b StepTiming) StepTiming {
	return StepTiming{
		TTFTMs:       a.TTFTMs + b.TTFTMs,
		TTFTSteps:    a.TTFTSteps + b.TTFTSteps,
		DecodeMs:     a.DecodeMs + b.DecodeMs,
		DecodeTokens: a.DecodeTokens + b.DecodeTokens,
	}
}

// Empty 报告是否既无首字延迟样本也无有效解码样本。
func (a StepTiming) Empty() bool {
	return a.TTFTSteps <= 0 && (a.DecodeMs < minDecodeMs || a.DecodeTokens <= 0)
}

// AvgTTFTMsValue 返回平均首字延迟（毫秒，四舍五入）与是否有效。
func (a StepTiming) AvgTTFTMsValue() (int64, bool) {
	if a.TTFTSteps <= 0 || a.TTFTMs < 0 {
		return 0, false
	}
	return int64(math.Round(float64(a.TTFTMs) / float64(a.TTFTSteps))), true
}

// AvgTTFTMs 返回平均首字延迟（毫秒，四舍五入）；无记录时返回 nil。
func (a StepTiming) AvgTTFTMs() *int64 {
	if v, ok := a.AvgTTFTMsValue(); ok {
		return ptr(v)
	}
	return nil
}

// TokensPerSecondValue 返回纯解码输出速度（tok/s）与是否有效。
func (a StepTiming) TokensPerSecondValue() (float64, bool) {
	if a.DecodeMs < minDecodeMs || a.DecodeTokens <= 0 {
		return 0, false
	}
	return float64(a.DecodeTokens) * 1000 / float64(a.DecodeMs), true
}

// TokensPerSecond 返回纯解码输出速度（tok/s）；有效解码耗时不足门槛或无输出时返回 nil。
func (a StepTiming) TokensPerSecond() *float64 {
	if v, ok := a.TokensPerSecondValue(); ok {
		return ptr(v)
	}
	return nil
}

// NewTTFTStep 构造单步首字延迟样本；耗时为负时返回零值。
func NewTTFTStep(ttftMs int64) StepTiming {
	if ttftMs < 0 {
		return StepTiming{}
	}
	return StepTiming{TTFTMs: ttftMs, TTFTSteps: 1}
}

// NewDecodeStep 校验并构造单步纯解码样本；耗时不足门槛或输出非正时返回零值。
func NewDecodeStep(decodeMs, outputTokens int64) StepTiming {
	if decodeMs < minDecodeMs || outputTokens <= 0 {
		return StepTiming{}
	}
	return StepTiming{DecodeMs: decodeMs, DecodeTokens: outputTokens}
}

// StepClock 追踪单次主对话模型步的请求起点、首字时刻、末包时刻与锁尾时刻（Unix 毫秒）。
type StepClock struct {
	reqStartMs   int64
	stepStartMs  int64
	firstTokenMs int64
	lastTokenMs  int64
	streamEndMs  int64
}

// SetRequestStart 在当前步尚未吐字前记录或更新请求起点。
func (c *StepClock) SetRequestStart(now int64) {
	if now <= 0 || c.firstTokenMs > 0 {
		return
	}
	c.reqStartMs = now
	c.stepStartMs = now
}

// ClearRequestStart 清空待匹配首字的请求起点（如进入压缩期间），但保留已启动或已锁尾步骤的起点。
func (c *StepClock) ClearRequestStart() {
	c.reqStartMs = 0
	if !c.Active() && !c.Ended() {
		c.stepStartMs = 0
	}
}

// Active 报告当前步是否已收到首个输出分片。
func (c *StepClock) Active() bool { return c.firstTokenMs > 0 }

// Ended 报告当前步是否已锁定流式结束时刻。
func (c *StepClock) Ended() bool { return c.streamEndMs > 0 }

// RecordToken 记录一次内容分片到达；首个分片若匹配到 reqStartMs 则返回该步 TTFT 样本并清空待匹配起点（stepStartMs 保留供端到端步耗时计算）。
func (c *StepClock) RecordToken(now int64) StepTiming {
	if now <= 0 {
		return StepTiming{}
	}
	if c.firstTokenMs == 0 {
		c.firstTokenMs = now
		c.lastTokenMs = now
		c.streamEndMs = 0
		if c.reqStartMs > 0 && now >= c.reqStartMs {
			c.stepStartMs = c.reqStartMs
			ttft := NewTTFTStep(now - c.reqStartMs)
			c.reqStartMs = 0
			return ttft
		}
		if c.stepStartMs <= 0 {
			c.stepStartMs = now
		}
		return StepTiming{}
	}
	if now > c.lastTokenMs {
		c.lastTokenMs = now
	}
	return StepTiming{}
}

// LockEnd 锁定当前模型步的结束时刻（例如工具调用开始或 message_stop 时），防止后续工具等待混入耗时。
// 静默直调工具步（未收到流式文本/思考分片但已有 stepStartMs）同样允许锁定，并同步清空已消费的 reqStartMs。
func (c *StepClock) LockEnd(now int64) {
	if c.stepStartMs <= 0 && c.reqStartMs > 0 {
		c.stepStartMs = c.reqStartMs
	}
	if (c.firstTokenMs > 0 || c.stepStartMs > 0) && c.streamEndMs == 0 && now > 0 {
		c.streamEndMs = max(c.lastTokenMs, now)
		c.reqStartMs = 0
	}
}

// LockLastToken 以最后一次分片到达时刻锁定结束时刻（用于空闲超时收尾，避免把空闲等待计入耗时）。
func (c *StepClock) LockLastToken() {
	if c.firstTokenMs > 0 && c.streamEndMs == 0 && c.lastTokenMs > 0 {
		c.streamEndMs = c.lastTokenMs
	}
}

// DecodeMs 返回当前模型步截至 now（或已锁定的 streamEndMs）的端到端毫秒数（含 TTFT，不含工具等待）；
// 既无输出分片也未锁尾时返回 0，避免并发刷新请求起点时误算空等。
func (c *StepClock) DecodeMs(now int64) int64 {
	if c.firstTokenMs <= 0 && c.streamEndMs <= 0 {
		return 0
	}
	start := c.stepStartMs
	if start <= 0 {
		start = c.firstTokenMs
	}
	if start <= 0 {
		return 0
	}
	end := c.streamEndMs
	if end <= 0 {
		end = max(c.lastTokenMs, now)
	}
	return max(end-start, 0)
}

// ResetStream 重置当前步的流式时间戳与步起点，保留未消费的 reqStartMs。
func (c *StepClock) ResetStream() {
	c.stepStartMs = 0
	c.firstTokenMs = 0
	c.lastTokenMs = 0
	c.streamEndMs = 0
}

// Reset 清空请求起点与当前步流式时间戳。
func (c *StepClock) Reset() {
	c.reqStartMs = 0
	c.ResetStream()
}

// StepTimer 累计两次用量上报之间的多个输出片段。工具等待不计入解码耗时。
type StepTimer struct {
	clock       StepClock
	pendingTTFT StepTiming
	decodeMs    int64
}

// MarkRequestStart 在新的生成请求开始前暂存上一段解码耗时。
func (t *StepTimer) MarkRequestStart(now int64) {
	if now > 0 {
		t.finishStream(now)
		t.clock.SetRequestStart(now)
	}
}

func (t *StepTimer) ClearRequestStart() { t.clock.ClearRequestStart() }
func (t *StepTimer) LockEnd(now int64)  { t.clock.LockEnd(now) }
func (t *StepTimer) LockLastToken()     { t.clock.LockLastToken() }

func (t *StepTimer) finishStream(now int64) {
	t.decodeMs += t.clock.DecodeMs(now)
	t.clock.ResetStream()
}

// RecordToken 在上一段已结束时从当前分片重新计时。
func (t *StepTimer) RecordToken(now int64) {
	if now <= 0 {
		return
	}
	if t.clock.Ended() {
		t.finishStream(now)
	}
	t.pendingTTFT = t.pendingTTFT.Add(t.clock.RecordToken(now))
}

// TakeTTFT 只取走首字延迟样本，留待输出用量到达后再结算解码耗时。
func (t *StepTimer) TakeTTFT() StepTiming {
	out := t.pendingTTFT
	t.pendingTTFT = StepTiming{}
	return out
}

// Settle 结算本次上报覆盖的所有片段，包括输出为零的情况。
// 若模型静默产出输出 token 且期间未推任何流片或工具锁尾，回退用 now - stepStartMs 兜底端到端耗时。
func (t *StepTimer) Settle(now, outputTokens int64) StepTiming {
	start := t.clock.stepStartMs
	if start <= 0 {
		start = t.clock.reqStartMs
	}
	if outputTokens > 0 && t.decodeMs == 0 && !t.clock.Active() && !t.clock.Ended() && start > 0 && now > start {
		t.decodeMs += now - start
		t.clock.Reset()
	} else {
		t.finishStream(now)
	}
	out := t.TakeTTFT().Add(NewDecodeStep(t.decodeMs, outputTokens))
	t.decodeMs = 0
	return out
}
