package usage

// CodexUsage 是同一次请求的会话累计和最近用量。历史记录和实时通知共用同一套分轮与计价逻辑。
type CodexUsage struct {
	TurnID string  `json:"turn_id"`
	Model  string  `json:"model"`
	Window int64   `json:"window,omitempty"`
	Last   *Tokens `json:"last,omitempty"`
	Total  *Tokens `json:"total,omitempty"`
}

// AwaitHistory 在异步加载历史前调用。读盘期间收到的会话累计要等历史基线到齐才能相减。
func (t *Tracker) AwaitHistory() {
	t.pendingCodex = []event{}
}

func (t *Tracker) observeCodexEvent(e event) bool {
	if e.Event != nil && e.Event.CodexUsage != nil {
		return t.ObserveCodex(*e.Event.CodexUsage)
	}
	// 用量已随请求逐笔记入，结束通知只补上耗时。
	if e.CodexTurnID != "" && e.CodexTurnID == t.codexTurn && e.DurationMs != nil {
		t.turns[len(t.turns)-1].DurationMs = e.DurationMs
		return t.changed()
	}
	return false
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
	if s.Window > 0 {
		t.modelWindow = ptr(s.Window)
	}
	// 上下文只看最近一次请求的输入，含缓存。
	last := delta
	if s.Last != nil {
		last = *s.Last
	}
	t.setContext(last.Total() - last.Output)
	t.addCodexTokens(s.TurnID, t.model, delta)
	return t.changed()
}

// AddCodexChild 把子代理用量记在发起调用的轮次，不改变主会话累计基线和上下文。
func (t *Tracker) AddCodexChild(turnID, model string, tokens Tokens) {
	if tokens.Total() > 0 {
		t.addCodexTokens(turnID, model, tokens)
		t.changed()
	}
}

func (t *Tracker) addCodexTokens(turnID, model string, tokens Tokens) {
	if len(t.turns) == 0 || t.codexTurn != turnID {
		t.turns = append(t.turns, Turn{CostUSD: ptr(0.0), CostEstimated: true})
		t.codexTurn = turnID
	}
	turn := &t.turns[len(t.turns)-1]
	turn.Tokens = turn.Tokens.Add(tokens)
	// 按每次请求实际使用的模型估算，沿用会话面板的 API 标价。
	if usd, ok := estimateTokensCost(model, tokens); ok && turn.CostUSD != nil {
		turn.CostUSD = ptr(*turn.CostUSD + usd)
	} else {
		turn.CostUSD, turn.CostEstimated = nil, false
	}
}
