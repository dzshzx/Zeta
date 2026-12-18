package usage

import (
	"cmp"
	"strconv"
	"strings"
	"time"
)

// CodexUsage 是同一次请求的会话累计和最近用量。历史记录和实时通知共用同一套分轮与计价逻辑。
type CodexUsage struct {
	TurnID       string      `json:"turn_id"`
	Model        string      `json:"model"`
	Tier         string      `json:"tier,omitempty"`
	Billing      string      `json:"billing,omitempty"`
	AtMs         int64       `json:"at_ms,omitempty"`
	AutoApproved bool        `json:"auto_approved,omitempty"`
	Window       int64       `json:"window,omitempty"`
	Last         *Tokens     `json:"last,omitempty"`
	Total        *Tokens     `json:"total,omitempty"`
	Timing       *StepTiming `json:"timing,omitempty"`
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

// AwaitHistory 在异步加载历史前调用。读盘期间收到的会话累计要等历史基线到齐才能相减。
func (t *Tracker) AwaitHistory() {
	t.pendingCodex = []event{}
}

func (t *Tracker) lastTurn() *Turn {
	if len(t.turns) == 0 {
		return nil
	}
	return &t.turns[len(t.turns)-1]
}

func (t *Tracker) settleCodexTurn(id string, durationMs *int64) bool {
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
	if !changed {
		return false
	}
	return t.changed()
}

func (t *Tracker) observeCodexEvent(e event) bool {
	if e.Event != nil && e.Event.CodexUsage != nil {
		s := *e.Event.CodexUsage
		if !t.ObserveCodex(s) {
			return false
		}
		if s.TurnID != "" {
			t.observedCodexTurn = s.TurnID
		}
		if turn := t.lastTurn(); turn != nil && turn.TurnID == t.codexTurn {
			turn.InFlight = true
		}
		return true
	}
	if e.CodexTurnID == "" && e.Type != "result" {
		return false
	}
	if e.CodexTurnID != "" {
		t.observedCodexTurn = e.CodexTurnID
	}
	return t.settleCodexTurn(e.CodexTurnID, e.DurationMs)
}

// ResumeCodexTurn 标记记录末尾仍在运行的轮次。可能已经开轮，但还没收到第一笔用量。
func (t *Tracker) ResumeCodexTurn(id string) {
	t.legacyResumeTurn = id
	if turn := t.lastTurn(); id != "" && turn != nil && turn.TurnID == id {
		turn.InFlight = true
	}
}

// TakeObservedCodexTurnID 读出并清空最近一次实时事件流确认观测到的非空 Codex 轮次标识（单次消费，不含历史预填）。
func (t *Tracker) TakeObservedCodexTurnID() string {
	id := t.observedCodexTurn
	t.observedCodexTurn = ""
	return id
}

// FinishLiveTurn 在本轮结束或进程中断时收尾实时轮次状态，避免 Codex 中断后残留 InFlight 标记与待绑定轮次标识。
func (t *Tracker) FinishLiveTurn() bool {
	t.observedCodexTurn = ""
	if turn := t.lastTurn(); turn != nil && turn.InFlight {
		turn.InFlight = false
		return t.changed()
	}
	return false
}

// 核心升级时旧桥仍可能在运行。它只在 result 里给出会话累计和最后一次请求。
func (t *Tracker) observeLegacyCodexResult(e event) bool {
	total, _ := sumModels(e.ModelUsage)
	id := t.legacyResumeTurn
	if id == "" {
		id = "legacy-result-" + strconv.Itoa(len(t.turns))
	}
	s := CodexUsage{TurnID: id, Model: singleModelKey(e.ModelUsage), Total: &total, Window: orZero(t.windowOf(e.ModelUsage))}
	if last, ok := e.Usage.tokens(); ok {
		s.Last = &last
	}
	changed := t.ObserveCodex(s)
	t.observedCodexTurn = id
	if t.settleCodexTurn(id, e.DurationMs) {
		changed = true
	}
	t.legacyResumeTurn = ""
	return changed
}

// ObserveCodex 按累计差额入账。中断和恢复时 Codex 会重复发送上一次请求的读数。
func (t *Tracker) ObserveCodex(s CodexUsage) bool {
	var delta Tokens
	if s.Total != nil {
		if !s.Total.Covers(t.codexTotal) || *s.Total == t.codexTotal {
			return false
		}
		delta = s.Total.Sub(t.codexTotal)
		t.codexTotal = *s.Total
	} else if s.Last != nil {
		delta = *s.Last
		t.codexTotal = t.codexTotal.Add(delta)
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
	t.addCodexTokens(s, delta)
	if s.Timing != nil && !s.Timing.Empty() {
		if turn := t.lastTurn(); turn != nil {
			turn.addTiming(*s.Timing)
		}
	}
	t.legacyResumeTurn = s.TurnID
	return t.changed()
}

// AddCodexChild 把子代理用量记在发起调用的轮次，不改变主会话累计基线和上下文。
func (t *Tracker) AddCodexChild(s CodexUsage, tokens Tokens) {
	if tokens.Total() > 0 {
		t.addCodexTokens(s, tokens)
		t.changed()
	}
}

func (t *Tracker) addCodexTokens(s CodexUsage, tokens Tokens) {
	turn := t.lastTurn()
	if turn == nil || t.codexTurn != s.TurnID {
		if turn != nil {
			turn.InFlight = false
		}
		t.turns = append(t.turns, Turn{TurnID: s.TurnID, CostUSD: ptr(0.0), CostEstimated: true})
		t.codexTurn = s.TurnID
		turn = &t.turns[len(t.turns)-1]
	}
	turn.Tokens = turn.Tokens.Add(tokens)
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
