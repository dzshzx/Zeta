package usage

import (
	"cmp"
	"strings"
	"time"
)

// CodexUsage 是同一次请求的会话累计和最近用量。历史记录和实时通知共用同一套分轮与计价逻辑。
type CodexUsage struct {
	TurnID             string      `json:"turn_id"`
	Model              string      `json:"model"`
	Effort             string      `json:"effort,omitempty"`
	Tier               string      `json:"tier,omitempty"`
	Billing            string      `json:"billing,omitempty"`
	AtMs               int64       `json:"at_ms,omitempty"`
	AutoApproved       bool        `json:"auto_approved,omitempty"`
	Window             int64       `json:"window,omitempty"`
	Last               *Tokens     `json:"last,omitempty"`
	Total              *Tokens     `json:"total,omitempty"`
	ThoughtTokens      int64       `json:"thought_tokens,omitempty"`
	TotalThoughtTokens *int64      `json:"total_thought_tokens,omitempty"`
	Timing             *StepTiming `json:"timing,omitempty"`
}

// IsCodexRelayModel 判断 Codex 模型名是否带第三方 provider 前缀（含 "/"）。
func IsCodexRelayModel(model string) bool {
	return strings.Contains(model, "/")
}

// IsOfficialOpenAIProvider 判断 Codex model_provider 是否为官方默认（空串或 openai）。
func IsOfficialOpenAIProvider(provider string) bool {
	p := strings.TrimSpace(provider)
	return p == "" || strings.EqualFold(p, "openai")
}

// IsCodexRelay 判断 Codex 请求是否根据模型名或 model_provider 明确走第三方中转。
func IsCodexRelay(model, provider string) bool {
	return IsCodexRelayModel(model) || !IsOfficialOpenAIProvider(provider)
}

func (t *Tracker) lastTurn() *Turn {
	if len(t.turns) == 0 {
		return nil
	}
	return &t.turns[len(t.turns)-1]
}

func (t *Tracker) settleCodexTurn(id string, durationMs *int64, isError bool, endedAtMs int64, effort string) bool {
	turn := t.lastTurn()
	if turn == nil || (id != "" && id != t.codexTurn) {
		return false
	}
	changed := false
	if turn.InFlight {
		turn.InFlight = false
		changed = true
	}
	if durationMs != nil {
		turn.DurationMs = durationMs
		changed = true
	}
	if isError && !turn.IsError {
		turn.IsError = true
		changed = true
	}
	if endedAtMs > turn.EndedAtMs {
		turn.EndedAtMs = endedAtMs
		changed = true
	}
	if effort != "" && turn.Effort == "" {
		turn.Effort = effort
		changed = true
	}
	if !changed {
		return false
	}
	return t.changed()
}

// ResumeCodexTurn 标记记录末尾仍在运行的轮次。
func (t *Tracker) ResumeCodexTurn(id string) {
	if turn := t.lastTurn(); id != "" && turn != nil && turn.TurnID == id {
		turn.InFlight = true
	}
}

// FinishLiveTurn 在本轮结束或进程中断时收尾实时轮次状态，避免 Codex 或磁盘账本中断后残留 InFlight 标记。
func (t *Tracker) FinishLiveTurn() bool {
	changed := false
	if t.SetLedgerBusy(false) {
		changed = true
	}
	if turn := t.lastTurn(); turn != nil && turn.InFlight {
		turn.InFlight = false
		changed = t.changed()
	}
	return changed
}

// ObserveCodex 按累计差额入账。中断和恢复时 Codex 会重复发送上一次请求的读数。
func (t *Tracker) ObserveCodex(s CodexUsage) bool {
	var delta Tokens
	var thoughtDelta int64
	if s.Total != nil {
		if !s.Total.Covers(t.codexTotal) || *s.Total == t.codexTotal {
			return false
		}
		delta = s.Total.Sub(t.codexTotal)
		t.codexTotal = *s.Total
		if s.TotalThoughtTokens != nil {
			if *s.TotalThoughtTokens >= t.codexThoughtTotal {
				thoughtDelta = *s.TotalThoughtTokens - t.codexThoughtTotal
				t.codexThoughtTotal = *s.TotalThoughtTokens
			}
		} else if s.ThoughtTokens > 0 {
			thoughtDelta = s.ThoughtTokens
			t.codexThoughtTotal += thoughtDelta
		}
	} else if s.Last != nil {
		delta = *s.Last
		t.codexTotal = t.codexTotal.Add(delta)
		if s.ThoughtTokens > 0 {
			thoughtDelta = s.ThoughtTokens
			t.codexThoughtTotal += thoughtDelta
		}
	}
	if delta.Total() <= 0 {
		return false
	}
	if s.Model != "" {
		t.model = s.Model
	}
	if s.Billing != "" {
		t.codexBilling = s.Billing
	}
	if s.Window > 0 {
		t.modelWindow = ptr(s.Window)
	}
	// 上下文只看最近一次请求的输入，含缓存。
	last := delta
	if s.Last != nil {
		last = *s.Last
	}
	t.setContext(last.Total() - last.Output)
	s.Model = t.model
	t.addCodexTokens(s, delta, thoughtDelta, false)
	if s.Timing != nil && !s.Timing.Empty() {
		if turn := t.lastTurn(); turn != nil {
			turn.addTiming(*s.Timing)
		}
	}
	return t.changed()
}

// AddCodexChild 把子代理用量记在发起调用的轮次，不改变主会话累计基线、上下文与主轮次元数据。
func (t *Tracker) AddCodexChild(s CodexUsage, tokens Tokens) {
	if tokens.Total() > 0 {
		t.addCodexTokens(s, tokens, max(int64(0), s.ThoughtTokens), true)
		t.changed()
	}
}

func (t *Tracker) addCodexTokens(s CodexUsage, tokens Tokens, thought int64, isChild bool) {
	turn := t.lastTurn()
	effort := cmp.Or(s.Effort, t.appliedEffort)
	if turn == nil || t.codexTurn != s.TurnID {
		if turn != nil {
			turn.InFlight = false
		}
		newTurn := Turn{
			TurnID:        s.TurnID,
			CostUSD:       ptr(0.0),
			CostEstimated: true,
		}
		if !isChild {
			newTurn.Model = s.Model
			newTurn.Effort = effort
			newTurn.StartedAtMs = s.AtMs
			newTurn.EndedAtMs = s.AtMs
		}
		turn = t.appendTurn(newTurn)
		t.codexTurn = s.TurnID
	} else if !isChild {
		if s.Model != "" {
			turn.Model = s.Model
		}
		if effort != "" {
			turn.Effort = effort
		}
		if s.AtMs > 0 {
			if turn.StartedAtMs == 0 || s.AtMs < turn.StartedAtMs {
				turn.StartedAtMs = s.AtMs
			}
			if s.AtMs > turn.EndedAtMs {
				turn.EndedAtMs = s.AtMs
			}
		}
	}
	turn.Tokens = turn.Tokens.Add(tokens)
	if thought > 0 {
		turn.ThoughtTokens += thought
	}
	at := time.Time{}
	if s.AtMs != 0 {
		at = time.UnixMilli(s.AtMs)
	}
	counts := TokenCounts{FreshInput: tokens.Input, CachedInput: tokens.CacheRead, CacheWrite1h: tokens.CacheWrite, Output: tokens.Output}
	autoApproved := s.AutoApproved || strings.EqualFold(strings.TrimSpace(s.Model), "codex-auto-review")
	billing := cmp.Or(s.Billing, t.codexBilling)
	if usd, ok := EstimateCodexCost(billing, s.Model, s.Tier, counts, at, autoApproved); ok && turn.CostUSD != nil {
		turn.CostUSD = ptr(*turn.CostUSD + usd)
	} else {
		turn.CostUSD, turn.CostEstimated = nil, false
	}
}
