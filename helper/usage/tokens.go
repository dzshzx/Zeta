package usage

import (
	"encoding/json"
	"errors"
)

// Tokens 是一次或几次模型请求的 token 数。
type Tokens struct {
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
}

// Total 是四项之和。
func (t Tokens) Total() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

// totalInput 返回非负钳位后的总输入 token（输入 + 缓存读 + 缓存写）。
func (t Tokens) totalInput() int64 {
	return max(t.Input, 0) + max(t.CacheRead, 0) + max(t.CacheWrite, 0)
}

// CacheHitRate 返回缓存命中率百分比（0～100）：缓存读占总输入（输入 + 缓存读 + 缓存写）的比例；
// 各输入项先做非负钳位，仅当有缓存读且分母大于 0 时 ok 为 true。
func (t Tokens) CacheHitRate() (float64, bool) {
	cr := max(t.CacheRead, 0)
	denom := t.totalInput()
	if cr <= 0 || denom <= 0 {
		return 0, false
	}
	return float64(cr) * 100 / float64(denom), true
}

// Add 是两份逐项相加。
func (t Tokens) Add(o Tokens) Tokens {
	return Tokens{t.Input + o.Input, t.Output + o.Output, t.CacheRead + o.CacheRead, t.CacheWrite + o.CacheWrite}
}

// Covers：每一项都不小于 o。累计数只会涨，变小说明计数从头开始了。
func (t Tokens) Covers(o Tokens) bool {
	return t.Input >= o.Input && t.Output >= o.Output && t.CacheRead >= o.CacheRead && t.CacheWrite >= o.CacheWrite
}

// Sub 是逐项相减，小于 0 的算 0。
func (t Tokens) Sub(o Tokens) Tokens {
	return Tokens{max(t.Input-o.Input, 0), max(t.Output-o.Output, 0), max(t.CacheRead-o.CacheRead, 0),
		max(t.CacheWrite-o.CacheWrite, 0)}
}

// MarshalJSON 写出四项和它们的和 total。
func (t Tokens) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Input      int64 `json:"input"`
		Output     int64 `json:"output"`
		CacheRead  int64 `json:"cache_read"`
		CacheWrite int64 `json:"cache_write"`
		Total      int64 `json:"total"`
	}{t.Input, t.Output, t.CacheRead, t.CacheWrite, t.Total()})
}

// UnmarshalJSON 读 MarshalJSON 写出的（客户端读 conv.state 的 usage 用）；total 是算出来的，不读。
func (t *Tokens) UnmarshalJSON(data []byte) error {
	var v struct {
		Input      int64 `json:"input"`
		Output     int64 `json:"output"`
		CacheRead  int64 `json:"cache_read"`
		CacheWrite int64 `json:"cache_write"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*t = Tokens{v.Input, v.Output, v.CacheRead, v.CacheWrite}
	return nil
}

// CacheCreation 是缓存写入按存留时长的分档（5 分钟与 1 小时）。
type CacheCreation struct {
	Ephemeral5m int64 `json:"ephemeral_5m_input_tokens,omitempty"`
	Ephemeral1h int64 `json:"ephemeral_1h_input_tokens,omitempty"`
}

// APITokens 是 usage 里的 token 计数及计费分档，按 API 的键名读写（核心读历史时给的 subagent_usage 行就是这个格式）。
type APITokens struct {
	Input         int64          `json:"input_tokens"`
	Output        int64          `json:"output_tokens"`
	CacheRead     int64          `json:"cache_read_input_tokens"`
	CacheWrite    int64          `json:"cache_creation_input_tokens"`
	CacheCreation *CacheCreation `json:"cache_creation,omitempty"`
	Speed         string         `json:"speed,omitempty"`
}

// Tokens 返回四项基础 token 计数。
func (a APITokens) Tokens() Tokens {
	return Tokens{a.Input, a.Output, a.CacheRead, a.CacheWrite}
}

// Add 把另一份同速档的计数逐项相加。
func (a APITokens) Add(o APITokens) APITokens {
	out := APITokens{
		Input:      a.Input + o.Input,
		Output:     a.Output + o.Output,
		CacheRead:  a.CacheRead + o.CacheRead,
		CacheWrite: a.CacheWrite + o.CacheWrite,
		Speed:      a.Speed,
	}
	if out.Speed == "" {
		out.Speed = o.Speed
	}
	if a.CacheCreation != nil || o.CacheCreation != nil {
		cc := CacheCreation{}
		if a.CacheCreation != nil {
			cc.Ephemeral5m += a.CacheCreation.Ephemeral5m
			cc.Ephemeral1h += a.CacheCreation.Ephemeral1h
		}
		if o.CacheCreation != nil {
			cc.Ephemeral5m += o.CacheCreation.Ephemeral5m
			cc.Ephemeral1h += o.CacheCreation.Ephemeral1h
		}
		if cc.Ephemeral5m > 0 || cc.Ephemeral1h > 0 {
			out.CacheCreation = &cc
		}
	}
	return out
}

// apiUsage 是 API 的 usage 结构：assistant 消息、stream_event、result 行都是它。
type apiUsage struct {
	InputTokens              *int64 `json:"input_tokens"`
	OutputTokens             *int64 `json:"output_tokens"`
	ThoughtTokens            *int64 `json:"thought_tokens"`
	CacheReadInputTokens     *int64 `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int64 `json:"cache_creation_input_tokens"`
	CacheCreation            *struct {
		Ephemeral5m *int64 `json:"ephemeral_5m_input_tokens"`
	} `json:"cache_creation"`
	Speed string `json:"speed"`
}

func (u *apiUsage) thoughtTokens() int64 {
	if u == nil || u.ThoughtTokens == nil || *u.ThoughtTokens <= 0 {
		return 0
	}
	return *u.ThoughtTokens
}

func (u *apiUsage) tokens() (t Tokens, ok bool) {
	if u == nil {
		return Tokens{}, false
	}
	if u.InputTokens == nil && u.OutputTokens == nil && u.CacheReadInputTokens == nil && u.CacheCreationInputTokens == nil {
		return Tokens{}, false
	}
	return Tokens{orZero(u.InputTokens), orZero(u.OutputTokens), orZero(u.CacheReadInputTokens),
		orZero(u.CacheCreationInputTokens)}, true
}

// modelUsage 是 result 行 modelUsage 里一个模型的累计。
type modelUsage struct {
	InputTokens              int64  `json:"inputTokens"`
	OutputTokens             int64  `json:"outputTokens"`
	CacheReadInputTokens     int64  `json:"cacheReadInputTokens"`
	CacheCreationInputTokens int64  `json:"cacheCreationInputTokens"`
	ContextWindow            *int64 `json:"contextWindow"`
}

func sumModels(models map[string]modelUsage) (t Tokens, ok bool) {
	if len(models) == 0 {
		return Tokens{}, false
	}
	for _, m := range models {
		t = t.Add(Tokens{m.InputTokens, m.OutputTokens, m.CacheReadInputTokens, m.CacheCreationInputTokens})
	}
	return t, true
}

func orZero(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func ptr[T any](v T) *T { return &v }

func decode(data []byte, v any) bool {
	err := json.Unmarshal(data, v)
	var typeErr *json.UnmarshalTypeError
	return err == nil || errors.As(err, &typeErr)
}
