package usage

import "math"

// minDecodeMs 是单步纯解码计时的最低门槛（毫秒）：低于此值通常是单包/非流式瞬间落盘，不计入 tok/s。
const minDecodeMs = 50

// StepTiming 是一次或多次主对话模型生成步的原始计时累计量。
// 跨步、跨轮一律合并原始量再求均：TTFT 按步数算术平均，tok/s 按总输出 token 除以总解码耗时加权平均。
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

// AvgTTFTMs 返回平均首字延迟（毫秒，四舍五入）；无记录时返回 nil。
func (a StepTiming) AvgTTFTMs() *int64 {
	if a.TTFTSteps <= 0 || a.TTFTMs < 0 {
		return nil
	}
	return ptr(int64(math.Round(float64(a.TTFTMs) / float64(a.TTFTSteps))))
}

// TokensPerSecond 返回纯解码输出速度（tok/s）；有效解码耗时不足门槛或无输出时返回 nil。
func (a StepTiming) TokensPerSecond() *float64 {
	if a.DecodeMs < minDecodeMs || a.DecodeTokens <= 0 {
		return nil
	}
	return ptr(float64(a.DecodeTokens) * 1000 / float64(a.DecodeMs))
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
