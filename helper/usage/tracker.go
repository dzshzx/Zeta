// Package usage 从 bridgeproto v2 总线帧、磁盘单一真相源账本以及强类型会话历史累计一个对话的上下文占用与花费，
// 算成 Usage 推给客户端（docs/core.md 的 conv.state 的 usage）。各台主机学到的上下文窗口记在 Windows 里。
//
// 用法：起进程时调 ProcessStarted；每帧总线事件交给 ObserveBusFrame（或由 Observe 解码）；
// get_context_usage、get_settings 的应答交给 ContextUsageAnsweredBus、SettingsAnsweredBus；
// 载入会话记录时另建一个 Tracker 调用 BeginHistoryTurn、RecordHistoryStep、RecordHistorySubagent、
// RecordHistoryCompact、RecordHistoryUsageCompact、RecordHistoryTurnDuration 与 FinishHistory，
// 再用 PrependHistory 接到实时的那个前面。Version 变了就推一份新的：先把 LearnedWindow 记进 Windows，再 Snapshot。
// Tracker 不加锁，只在对话自己的那个 goroutine 里用。
package usage

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

// Tracker 累计一个对话的用量。
//
//   - 上下文占用：主对话最近一次请求的实测占用（或压缩后的估算）；引擎上报的 get_context_usage 估算只在尚无实测时补位。
//   - 实时每轮用量：Codex 通过 UsageUpdateBody 的累计差额（ObserveCodex）与 TurnResultBody 结算；
//     Antigravity 在账本模式下以磁盘单一真相源 LedgerSnapshot 为准，非账本模式由 TurnResultBody 落账。
//   - 历史回放：按强类型历史步骤、子代理分桶、压缩边界与轮次耗时直接入账，不经伪造 JSON 字节往返。
type Tracker struct {
	contextTokens *int64
	// estimated：contextTokens 不是请求实测的（还没有、或是压缩后的数），引擎的估算到了就换上。
	estimated         bool
	reportedWindow    *int64
	modelWindow       *int64
	model             string
	turns             []Turn
	codexTotal        Tokens
	codexThoughtTotal int64
	codexTurn         string
	liveTurnID        string
	codexBilling      string
	compactions       int
	appliedEffort     string
	autoCompact       *bool
	reportedThreshold *int64
	compactPercent    int

	historyTurn        []historyMessage
	historyIndex       map[string]int
	historyDuration    *int64
	historyTiming      StepTiming
	historyTurnID      string
	historyTurnModel   string
	historyTurnEffort  string
	historyTurnStartMs int64
	historyTurnEndMs   int64

	pendingCompact  bool
	pendingError    bool
	liveTurnStartMs int64
	liveTiming      StepTiming

	// 磁盘单一真相源账本（Antigravity 主会话与全部后代子会话）：
	// ledgerMode 为真时，轮次与费用完全以磁盘投影 LedgerSnapshot 为准，与实时上下文仪表解耦；
	// 不再消费易因 steer / 重试漂移的 TurnResultBody 记账。
	incomplete        bool
	ledgerMode        bool
	ledger            *LedgerSnapshot
	ledgerBusy        bool
	ledgerSettledBase int

	version       int
	learnedModel  string
	learnedWindow int64
}

// LedgerSnapshot 是磁盘单一真相源投影出的完整会话账本（各轮与后台协同成员），与实时上下文仪表解耦。
type LedgerSnapshot struct {
	Model         string
	Turns         []Turn
	UserTurnIDs   []string
	Background    *BackgroundUsage
	Compactions   int
	ContextTokens *int64
}

// CompactMetadata 是 compact_boundary 事件的压缩元信息。
type CompactMetadata struct {
	Trigger    string `json:"trigger"`
	PreTokens  *int64 `json:"pre_tokens"`
	PostTokens *int64 `json:"post_tokens"`
}

// HistoryStep 描述历史记录中单条模型回答步骤的强类型用量、计时与元信息。
type HistoryStep struct {
	MessageID   string
	Model       string
	Effort      string
	TimestampMs int64
	Timing      StepTiming
	Usage       *APITokens
}

// SubagentUsageModel 是子代理历史用量里单个模型分桶的 token 计数。
type SubagentUsageModel struct {
	Model string    `json:"model"`
	Usage APITokens `json:"usage"`
}

type historyMessage struct {
	tokens  Tokens
	thought int64
	cost    *float64
}

// SetLiveTurnID 记录当前实时轮次对应的稳定轮次标识（用户消息条目 ID），供非 Codex 引擎在 result 落账时绑定。
func (t *Tracker) SetLiveTurnID(id string) {
	t.liveTurnID = id
}

// BeginHistoryTurn 在回放历史遇到一条用户轮次边界时调用：先结算上一轮，再记下新轮次的稳定标识。
func (t *Tracker) BeginHistoryTurn(id string) {
	t.flushHistoryTurn()
	t.historyTurnID = id
}

// New 建一个空的 Tracker。
func New() *Tracker {
	return &Tracker{
		estimated:    true,
		historyIndex: map[string]int{},
	}
}

// Version 每有一次变化加一，调用方据此决定要不要推送。
func (t *Tracker) Version() int { return t.version }

// LearnedWindow 是引擎最近告诉我们的模型和它的窗口，调用方记进 Windows，给还没起进程的旧会话用。
func (t *Tracker) LearnedWindow() (model string, window int64, ok bool) {
	return t.learnedModel, t.learnedWindow, t.learnedModel != ""
}

func (t *Tracker) changed() bool {
	t.version++
	return true
}

// ProcessStarted：起了一个新进程。compactPercent 是给这个进程的自动压缩百分比（0 是没给）。
func (t *Tracker) ProcessStarted(compactPercent int) {
	t.compactPercent = compactPercent
	// 新进程的开关和压缩点要等它自己报
	t.autoCompact = nil
	t.reportedThreshold = nil
	t.liveTiming = StepTiming{}
}

// Observe 解码并消费一行 bridgeproto v2 总线帧，返回用量有没有变化。
func (t *Tracker) Observe(line []byte) bool {
	f, body, err := bridgeproto.DecodeLenientNoPayload(line)
	if err != nil {
		return false
	}
	return t.ObserveBusFrame(f, body, 0)
}

// ObserveBusFrame 消费已解码的 bridgeproto v2 总线帧，避免调用方重复解析 JSON。
func (t *Tracker) ObserveBusFrame(f bridgeproto.Frame, body bridgeproto.Body, now int64) bool {
	if f.ParentAgentID != "" {
		return false
	}
	switch b := body.(type) {
	case bridgeproto.SessionInitBody:
		if b.Model != "" {
			t.model = b.Model
		}
		if b.Effort != "" && t.appliedEffort == "" {
			t.appliedEffort = b.Effort
		}
		return false
	case bridgeproto.UsageUpdateBody:
		changed := false
		atMs := cmp.Or(f.TimestampMs, now)
		if atMs > 0 && t.liveTurnStartMs == 0 {
			t.liveTurnStartMs = atMs
		}
		if b.Model != "" && b.Model != t.model {
			t.model = b.Model
			changed = t.changed()
		}
		effort := cmp.Or(b.Effort, t.appliedEffort)
		if b.ContextWindow > 0 && (t.modelWindow == nil || *t.modelWindow != b.ContextWindow) {
			t.modelWindow = ptr(b.ContextWindow)
			if t.model != "" {
				t.learnedModel, t.learnedWindow = t.model, b.ContextWindow
			}
			changed = t.changed()
		}
		if b.LastUsage != nil || b.TotalUsage != nil {
			cu := CodexUsage{
				TurnID: cmp.Or(f.TurnID, t.liveTurnID),
				Model:  cmp.Or(b.Model, t.model),
				Effort: effort,
				Tier:   b.ServiceTier,
				Window: b.ContextWindow,
				AtMs:   atMs,
			}
			if b.LastUsage != nil {
				cu.Last = busTokensPtr(b.LastUsage)
				if b.LastUsage.ThoughtTokens > 0 {
					cu.ThoughtTokens = b.LastUsage.ThoughtTokens
				}
			}
			if b.TotalUsage != nil {
				cu.Total = busTokensPtr(b.TotalUsage)
				if b.TotalUsage.ThoughtTokens > 0 {
					cu.TotalThoughtTokens = ptr(b.TotalUsage.ThoughtTokens)
				}
			}
			if b.Timing != nil {
				st := busStepTiming(*b.Timing)
				if !st.Empty() {
					cu.Timing = &st
				}
			}
			if t.ObserveCodex(cu) {
				if turn := t.lastTurn(); turn != nil && turn.TurnID == t.codexTurn {
					turn.InFlight = true
				}
				changed = true
			}
			if b.ContextUsed > 0 && t.setContext(b.ContextUsed) {
				changed = true
			}
			return changed
		}
		if b.Timing != nil && !t.ledgerMode && t.ledger == nil {
			if st := busStepTiming(*b.Timing); !st.Empty() {
				t.liveTiming = t.liveTiming.Add(st)
				changed = t.changed()
			}
		}
		if b.ContextUsed > 0 && t.setContext(b.ContextUsed) {
			changed = true
		}
		return changed
	case bridgeproto.TurnResultBody:
		if b.ContextNote {
			return false
		}
		if t.ledgerMode || t.ledger != nil {
			t.liveTiming = StepTiming{}
			t.liveTurnStartMs = 0
			changed := false
			if t.model == "" && len(b.ModelUsage) == 1 {
				if m := singleModelKey(b.ModelUsage); m != "" && m != "agy" {
					t.model = m
					changed = true
				}
			}
			if w := t.windowOf(b.ModelUsage); w != nil && (t.modelWindow == nil || *t.modelWindow != *w) {
				t.modelWindow = w
				if t.model != "" {
					t.learnedModel, t.learnedWindow = t.model, *w
				}
				changed = true
			}
			if changed {
				return t.changed()
			}
			return false
		}
		if b.Timing != nil {
			if st := busStepTiming(*b.Timing); !st.Empty() {
				t.liveTiming = t.liveTiming.Add(st)
			}
		}
		var own Tokens
		var thought int64
		if b.Usage != nil {
			own = busTokens(*b.Usage)
			thought = max(int64(0), b.Usage.ThoughtTokens)
		}
		if w := t.windowOf(b.ModelUsage); w != nil {
			t.modelWindow = w
		}
		if t.model == "" && len(b.ModelUsage) == 1 {
			t.model = singleModelKey(b.ModelUsage)
		}
		var dur *int64
		if b.DurationMs > 0 {
			dur = ptr(b.DurationMs)
		}
		endMs := cmp.Or(f.TimestampMs, now)
		effort := cmp.Or(b.Effort, t.appliedEffort)
		if f.Harness == bridgeproto.HarnessCodex && (t.codexTurn != "" || f.TurnID != "") {
			settled := t.settleCodexTurn(cmp.Or(f.TurnID, t.codexTurn), dur, b.IsError, endMs, effort)
			t.liveTurnStartMs = 0
			if !settled && b.IsError {
				t.pendingError = true
			}
			return settled
		}
		if own.Total() > 0 || thought > 0 {
			turnModel := cmp.Or(t.model, singleModelKey(b.ModelUsage))
			var cost *float64
			estimated := false
			if usd, ok := estimateTokensCost(turnModel, own); ok {
				cost, estimated = ptr(usd), true
			}
			turn := Turn{
				TurnID:        cmp.Or(t.liveTurnID, f.TurnID),
				Tokens:        own,
				ThoughtTokens: thought,
				CostUSD:       cost,
				DurationMs:    dur,
				CostEstimated: estimated,
				Model:         turnModel,
				Effort:        effort,
				StartedAtMs:   turnStartMs(t.liveTurnStartMs, endMs, dur),
				EndedAtMs:     endMs,
				IsError:       b.IsError,
			}
			turn.addTiming(t.liveTiming)
			t.appendTurn(turn)
			t.liveTiming = StepTiming{}
			t.liveTurnStartMs = 0
		} else if b.IsError || b.Outcome == bridgeproto.OutcomeCancelled {
			t.liveTiming = StepTiming{}
			t.liveTurnStartMs = 0
			if b.IsError {
				t.pendingError = true
			}
		}
		return t.changed()
	case bridgeproto.CompactBoundaryBody:
		if !t.ledgerMode && t.ledger == nil {
			t.compactions++
		}
		t.pendingCompact = true
		if b.PostTokens > 0 {
			t.contextTokens = ptr(b.PostTokens)
		} else {
			t.contextTokens = nil
		}
		t.estimated = true
		return t.changed()
	case bridgeproto.ConversationResetBody:
		return t.resetConversation()
	}
	return false
}

func busTokens(u bridgeproto.TokenUsage) Tokens {
	out := max(int64(0), u.OutputTokens)
	if out == 0 {
		out = max(int64(0), u.ThoughtTokens)
	}
	return Tokens{
		Input:      max(int64(0), u.InputTokens),
		Output:     out,
		CacheRead:  max(int64(0), u.CacheReadTokens),
		CacheWrite: max(int64(0), u.CacheWriteTokens),
	}
}

func busTokensPtr(u *bridgeproto.TokenUsage) *Tokens {
	if u == nil {
		return nil
	}
	t := busTokens(*u)
	return &t
}

func busStepTiming(st bridgeproto.StepTiming) StepTiming {
	var out StepTiming
	if st.TTFTMs > 0 {
		out = out.Add(NewTTFTStep(st.TTFTMs))
	}
	if st.DurationMs > 0 && st.OutputTokens > 0 {
		out = out.Add(NewDecodeStep(st.DurationMs, st.OutputTokens))
	}
	return out
}

func (t *Tracker) setContext(tokens int64) bool {
	if tokens <= 0 {
		return false
	}
	t.estimated = false
	if t.contextTokens != nil && *t.contextTokens == tokens {
		return false
	}
	t.contextTokens = ptr(tokens)
	return t.changed()
}

func singleModelKey(models map[string]bridgeproto.ModelUsageEntry) string {
	if len(models) != 1 {
		return ""
	}
	for k := range models {
		return k
	}
	return ""
}

func (t *Tracker) windowOf(models map[string]bridgeproto.ModelUsageEntry) *int64 {
	if m, ok := models[t.model]; ok && t.model != "" && m.ContextWindow > 0 {
		return ptr(m.ContextWindow)
	}
	var widest *int64
	for _, m := range models {
		if m.ContextWindow > 0 && (widest == nil || m.ContextWindow > *widest) {
			widest = ptr(m.ContextWindow)
		}
	}
	return widest
}

// ContextUsageAnsweredBus 处理 bridgeproto v2 的 get_context_usage 应答，返回用量有没有变化。
func (t *Tracker) ContextUsageAnsweredBus(resp bridgeproto.ControlResponseBody) bool {
	if !resp.OK || len(resp.Result) == 0 {
		return false
	}
	var r bridgeproto.ContextUsageResult
	if err := bridgeproto.DecodeControlResult(resp, &r); err != nil || r.MaxTokens <= 0 {
		return false
	}
	t.reportedWindow = ptr(r.MaxTokens)
	if r.Model != "" {
		t.model = r.Model
		t.learnedModel, t.learnedWindow = r.Model, r.MaxTokens
	}
	if t.estimated && r.TotalTokens > 0 {
		t.contextTokens = ptr(r.TotalTokens)
	}
	if r.IsAutoCompactEnabled || r.AutoCompactThreshold > 0 {
		t.autoCompact = ptr(r.IsAutoCompactEnabled)
		t.reportedThreshold = nil
		if r.IsAutoCompactEnabled && r.AutoCompactThreshold > 0 {
			t.reportedThreshold = ptr(r.AutoCompactThreshold)
		}
	}
	return t.changed()
}

// SettingsAnsweredBus 处理 bridgeproto v2 的 get_settings 应答：同步实际生效的思考强度，返回有没有变化。
func (t *Tracker) SettingsAnsweredBus(resp bridgeproto.ControlResponseBody) bool {
	if !resp.OK || len(resp.Result) == 0 {
		return false
	}
	var r bridgeproto.SettingsResult
	if err := bridgeproto.DecodeControlResult(resp, &r); err != nil {
		return false
	}
	if r.Effort == t.appliedEffort {
		return false
	}
	t.appliedEffort = r.Effort
	return t.changed()
}

// AppliedEffort 返回当前记录的实际生效思考强度（来自进程 get_settings 或历史记录）。
func (t *Tracker) AppliedEffort() string { return t.appliedEffort }

// SeedAppliedEffort 在尚未收到实时进程回报前，用历史记录中的实际思考强度占位，不覆盖已有实时值。
func (t *Tracker) SeedAppliedEffort(effort string) bool {
	if t.appliedEffort != "" || effort == "" {
		return false
	}
	t.appliedEffort = effort
	return t.changed()
}

// SetAppliedEffort 用进程实时回报的最新生效思考强度更新记录（空串表示清空，如切到不可调模型）。
func (t *Tracker) SetAppliedEffort(effort string) bool {
	if effort == t.appliedEffort {
		return false
	}
	t.appliedEffort = effort
	return t.changed()
}

// ClearAppliedEffort 清除当前记录的实际生效思考强度（例如进程尚未启动时切换了模型或重置了覆盖）。
func (t *Tracker) ClearAppliedEffort() bool {
	if t.appliedEffort == "" {
		return false
	}
	t.appliedEffort = ""
	return t.changed()
}

// RecordHistoryStep 记录历史回放中单条模型回答步骤的用量、计时与元信息。
func (t *Tracker) RecordHistoryStep(step HistoryStep) {
	if step.Model != "" {
		t.historyTurnModel = step.Model
		t.model = step.Model
	}
	if step.Effort != "" {
		t.historyTurnEffort = step.Effort
	}
	if step.TimestampMs > 0 {
		if t.historyTurnStartMs == 0 || step.TimestampMs < t.historyTurnStartMs {
			t.historyTurnStartMs = step.TimestampMs
		}
		endMs := step.TimestampMs
		if step.Timing.DecodeMs > 0 {
			endMs += step.Timing.DecodeMs
		}
		if endMs > t.historyTurnEndMs {
			t.historyTurnEndMs = endMs
		}
	}
	if !step.Timing.Empty() {
		t.historyTiming = t.historyTiming.Add(step.Timing)
	}
	if step.Usage == nil {
		return
	}
	tokens := step.Usage.Tokens()
	thought := max(int64(0), step.Usage.Thought)
	if tokens.Total() <= 0 && thought <= 0 {
		return
	}
	var cost *float64
	if usd, ok := estimateAPITokensCost(step.Model, *step.Usage); ok {
		cost = ptr(usd)
	}
	id := step.MessageID
	if id == "" {
		id = "m" + strconv.Itoa(len(t.historyTurn))
	}
	t.addHistoryMessage(id, historyMessage{tokens: tokens, thought: thought, cost: cost})
	if tokens.Total() > 0 {
		t.contextTokens = ptr(tokens.Total())
		t.estimated = false
	}
}

// RecordHistorySubagent 记录历史回放中某个工具调用产生的子代理各模型分桶用量，归入当前轮次。
func (t *Tracker) RecordHistorySubagent(toolUseID string, models []SubagentUsageModel) {
	for _, m := range models {
		tokens := m.Usage.Tokens()
		thought := max(int64(0), m.Usage.Thought)
		if tokens.Total() <= 0 && thought <= 0 {
			continue
		}
		var cost *float64
		if usd, ok := estimateAPITokensCost(m.Model, m.Usage); ok {
			cost = ptr(usd)
		}
		key := "subagent:" + toolUseID + ":" + m.Model
		if m.Usage.Speed != "" {
			key += ":" + m.Usage.Speed
		}
		t.addHistoryMessage(key, historyMessage{tokens: tokens, thought: thought, cost: cost})
	}
}

// RecordHistoryCompact 记录历史回放中的显式压缩边界（计数 + 重置估算上下文 + 标记下一轮前置压缩）。
func (t *Tracker) RecordHistoryCompact(postTokens *int64) {
	t.flushHistoryTurn()
	t.compactions++
	t.pendingCompact = true
	t.contextTokens = copyPtr(postTokens)
	t.estimated = true
}

// RecordHistoryUsageCompact 记录仅用于缓存掉底归因的历史压缩边界（如 Antigravity CHECKPOINT），不计入压缩次数。
func (t *Tracker) RecordHistoryUsageCompact() {
	t.flushHistoryTurn()
	t.pendingCompact = true
}

// RecordHistoryTurnDuration 记录历史回放中的单轮总耗时（毫秒）。
func (t *Tracker) RecordHistoryTurnDuration(durationMs int64) {
	if durationMs > 0 {
		t.observeHistoryDuration(durationMs)
	}
}

func (t *Tracker) addHistoryMessage(id string, msg historyMessage) {
	if i, seen := t.historyIndex[id]; seen {
		t.historyTurn[i] = msg
	} else {
		t.historyIndex[id] = len(t.historyTurn)
		t.historyTurn = append(t.historyTurn, msg)
	}
}

// FinishHistory 结束会话记录的读取：最后一轮也算上。
func (t *Tracker) FinishHistory() {
	t.flushHistoryTurn()
	t.changed()
}

func (t *Tracker) observeHistoryDuration(ms int64) {
	if len(t.historyTurn) > 0 {
		if t.historyDuration == nil {
			t.historyDuration = ptr(ms)
		} else {
			*t.historyDuration += ms
		}
		return
	}
	if n := len(t.turns); n > 0 && t.turns[n-1].DurationMs == nil {
		t.turns[n-1].DurationMs = ptr(ms)
	}
}

func (t *Tracker) resetConversation() bool {
	t.contextTokens = nil
	t.estimated = true
	if t.codexTotal.Total() > 0 {
		t.modelWindow = nil
	}
	t.codexTotal, t.codexThoughtTotal, t.codexTurn = Tokens{}, 0, ""
	t.liveTurnID = ""
	t.pendingCompact = false
	t.pendingError = false
	t.liveTurnStartMs = 0
	t.liveTiming = StepTiming{}
	t.incomplete = false
	t.ledger = nil
	t.ledgerBusy = false
	t.ledgerSettledBase = 0
	return t.changed()
}

func (t *Tracker) appendTurn(turn Turn) *Turn {
	if t.pendingCompact {
		turn.CompactedBefore = true
		t.pendingCompact = false
	}
	if t.pendingError {
		turn.PrevError = true
		t.pendingError = false
	}
	t.turns = append(t.turns, turn)
	return &t.turns[len(t.turns)-1]
}

func (t *Tracker) resetHistoryTurn() {
	t.historyTurn = t.historyTurn[:0]
	t.historyDuration = nil
	t.historyTiming = StepTiming{}
	t.historyTurnModel = ""
	t.historyTurnEffort = ""
	t.historyTurnStartMs = 0
	t.historyTurnEndMs = 0
	clear(t.historyIndex)
}

func (t *Tracker) flushHistoryTurn() {
	if len(t.historyTurn) == 0 {
		t.resetHistoryTurn()
		return
	}
	var tokens Tokens
	var thought int64
	cost := ptr(0.0)
	for _, m := range t.historyTurn {
		tokens = tokens.Add(m.tokens)
		thought += m.thought
		if m.cost == nil || cost == nil {
			cost = nil
		} else {
			*cost += *m.cost
		}
	}
	dur := t.historyDuration
	timing := t.historyTiming
	turnID := t.historyTurnID
	model := cmp.Or(t.historyTurnModel, t.model)
	effort := t.historyTurnEffort
	startMs := t.historyTurnStartMs
	endMs := t.historyTurnEndMs
	t.resetHistoryTurn()
	if tokens.Total() > 0 || thought > 0 {
		turn := Turn{
			TurnID:        turnID,
			Tokens:        tokens,
			ThoughtTokens: thought,
			CostUSD:       cost,
			DurationMs:    dur,
			CostEstimated: cost != nil,
			Model:         model,
			Effort:        effort,
			StartedAtMs:   startMs,
			EndedAtMs:     endMs,
		}
		turn.addTiming(timing)
		t.appendTurn(turn)
	}
}

// PrependHistory 把载入的历史接到前面：历史的轮次在前；上下文占用、模型以已经收到的实时数据为准。
func (t *Tracker) PrependHistory(history *Tracker) {
	if history == nil {
		return
	}
	if history.ledger != nil {
		t.ledgerMode = true
		if t.ledger == nil {
			cloned := cloneLedgerSnapshot(*history.ledger)
			t.ledger = &cloned
		}
		t.incomplete = false
		if t.model == "" {
			t.model = cmp.Or(history.model, history.ledger.Model)
		}
		if t.contextTokens == nil {
			if history.contextTokens != nil {
				t.contextTokens = copyPtr(history.contextTokens)
				t.estimated = history.estimated
			} else if history.ledger.ContextTokens != nil {
				t.contextTokens = copyPtr(history.ledger.ContextTokens)
				t.estimated = false
			}
		}
		if t.modelWindow == nil {
			t.modelWindow = copyPtr(history.modelWindow)
		}
		t.changed()
		return
	}
	if t.codexTurn == "" && history.codexTotal.Total() > 0 {
		t.codexTotal, t.codexThoughtTotal, t.codexTurn = history.codexTotal, history.codexThoughtTotal, history.codexTurn
	}
	if t.modelWindow == nil {
		t.modelWindow = history.modelWindow
	}
	if history.pendingCompact {
		if len(t.turns) > 0 {
			t.turns[0].CompactedBefore = true
		} else {
			t.pendingCompact = true
		}
	}
	if history.pendingError {
		if len(t.turns) > 0 {
			t.turns[0].PrevError = true
		} else {
			t.pendingError = true
		}
	}
	t.turns = append(append([]Turn(nil), history.turns...), t.turns...)
	if t.contextTokens == nil {
		t.contextTokens = history.contextTokens
		t.estimated = history.estimated
	}
	if t.model == "" {
		t.model = history.model
	}
	if t.codexBilling == "" {
		t.codexBilling = history.codexBilling
	}
	t.compactions += history.compactions
	t.changed()
}

// SetIncomplete 声明当前用量统计是否缺少更早的历史轮次（与消息分页 earlier 解耦）。
func (t *Tracker) SetIncomplete(on bool) bool {
	if t.ledgerMode || t.ledger != nil {
		on = false
	}
	if t.incomplete == on {
		return false
	}
	t.incomplete = on
	return t.changed()
}

// SetLedgerMode 启用或关闭磁盘单一真相源账本模式。开启后轮次与费用以 SetLedger 投影为准，忽略实时 TurnResultBody 记账。
func (t *Tracker) SetLedgerMode(on bool) {
	t.ledgerMode = on
	if on {
		t.liveTiming = StepTiming{}
		t.incomplete = false
	} else {
		t.ledger = nil
		t.ledgerBusy = false
		t.ledgerSettledBase = 0
	}
}

// BeginLedgerTurn 在发起新一轮对话时记录当前已结算的账本轮数，避免新轮尚未落盘前把上一轮误标为进行中；
// 若已处于忙碌态（如接管运行中进程或同轮收到重复开始确认/steer 注入），保持原有基线不重复抬升。
func (t *Tracker) BeginLedgerTurn() {
	t.ledgerMode = true
	if t.ledgerBusy {
		return
	}
	t.ledgerBusy = true
	if t.ledger != nil {
		t.ledgerSettledBase = len(t.ledger.Turns)
	} else {
		t.ledgerSettledBase = 0
	}
}

// SetLedgerBusy 同步账本模式的运行态（如接管运行中进程时设为 true，保持 ledgerSettledBase=0 以便最新落盘轮标 InFlight）。
func (t *Tracker) SetLedgerBusy(busy bool) bool {
	prevInFlight := t.ledgerHasInFlight()
	t.ledgerBusy = busy
	if !busy && t.ledger != nil {
		t.ledgerSettledBase = len(t.ledger.Turns)
	}
	if prevInFlight == t.ledgerHasInFlight() {
		return false
	}
	return t.changed()
}

func (t *Tracker) ledgerHasInFlight() bool {
	return t.ledgerBusy && t.ledger != nil && len(t.ledger.Turns) > t.ledgerSettledBase
}

// SetLedger 更新磁盘单一真相源投影出的完整会话账本；内容未变时返回 false。
func (t *Tracker) SetLedger(snap LedgerSnapshot) bool {
	t.ledgerMode = true
	if sameLedgerSnapshot(t.ledger, &snap) {
		return false
	}
	cloned := cloneLedgerSnapshot(snap)
	t.ledger = &cloned
	t.incomplete = false
	if t.model == "" && cloned.Model != "" {
		t.model = cloned.Model
	}
	if !t.ledgerBusy {
		t.ledgerSettledBase = len(cloned.Turns)
	} else if t.ledgerSettledBase > len(cloned.Turns) {
		t.ledgerSettledBase = len(cloned.Turns)
	}
	return t.changed()
}

// Snapshot 是现在的用量。known 是这台主机上以前学到的各模型窗口，这个对话自己还没拿到窗口时用；可以是 nil。
func (t *Tracker) Snapshot(known *Windows) Usage {
	return t.SnapshotFor(known, "")
}

// SnapshotFor 是指定引擎下现在的用量，查询学到的上下文窗口时按引擎隔离。
func (t *Tracker) SnapshotFor(known *Windows, harness string) Usage {
	if t.ledger != nil {
		turns := cloneTurns(t.ledger.Turns)
		if t.ledgerHasInFlight() {
			turns[len(turns)-1].InFlight = true
		}
		model := cmp.Or(t.model, t.ledger.Model)
		ctxTok := copyPtr(t.contextTokens)
		ctxEst := t.estimated && t.contextTokens != nil
		if ctxTok == nil && t.ledger.ContextTokens != nil {
			ctxTok = copyPtr(t.ledger.ContextTokens)
			ctxEst = false
		}
		u := Usage{
			ContextTokens:    ctxTok,
			ContextEstimated: ctxEst,
			Model:            model,
			Turns:            turns,
			Background:       cloneBackground(t.ledger.Background),
			Compactions:      t.ledger.Compactions,
			Incomplete:       false,
			AppliedEffort:    t.appliedEffort,
			AutoCompact:      copyPtr(t.autoCompact),
			CompactAt:        compactThreshold(t.reportedThreshold, t.compactPercent),
		}
		u.ContextWindow = t.resolveContextWindow(known, harness, model)
		u.fillWithTiming(StepTiming{})
		return u
	}

	u := Usage{
		ContextTokens:    copyPtr(t.contextTokens),
		ContextEstimated: t.estimated && t.contextTokens != nil,
		Model:            t.model,
		Turns:            append([]Turn(nil), t.turns...),
		Compactions:      t.compactions,
		Incomplete:       t.incomplete,
		AppliedEffort:    t.appliedEffort,
		AutoCompact:      copyPtr(t.autoCompact),
		CompactAt:        compactThreshold(t.reportedThreshold, t.compactPercent),
	}
	u.ContextWindow = t.resolveContextWindow(known, harness, t.model)
	u.fillWithTiming(t.liveTiming)
	return u
}

func (t *Tracker) resolveContextWindow(known *Windows, harness, model string) *int64 {
	switch w, ok := known.WindowFor(harness, model); {
	case t.codexTotal.Total() > 0 && t.modelWindow != nil:
		return ptr(*t.modelWindow)
	case t.reportedWindow != nil:
		return ptr(*t.reportedWindow)
	case model != "" && ok:
		return ptr(w)
	default:
		return copyPtr(t.modelWindow)
	}
}

func cloneLedgerSnapshot(s LedgerSnapshot) LedgerSnapshot {
	return LedgerSnapshot{
		Model:         s.Model,
		Turns:         cloneTurns(s.Turns),
		UserTurnIDs:   slices.Clone(s.UserTurnIDs),
		Background:    cloneBackground(s.Background),
		Compactions:   s.Compactions,
		ContextTokens: copyPtr(s.ContextTokens),
	}
}

func cloneTurns(in []Turn) []Turn {
	if len(in) == 0 {
		return nil
	}
	out := make([]Turn, len(in))
	for i, tr := range in {
		tr.CostUSD = copyPtr(tr.CostUSD)
		tr.DurationMs = copyPtr(tr.DurationMs)
		if tr.CacheDrop != nil {
			cd := *tr.CacheDrop
			tr.CacheDrop = &cd
		}
		out[i] = tr
	}
	return out
}

func cloneBackground(b *BackgroundUsage) *BackgroundUsage {
	if b == nil {
		return nil
	}
	cp := *b
	cp.CostUSD = copyPtr(b.CostUSD)
	return &cp
}

func sameLedgerSnapshot(a, b *LedgerSnapshot) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Model != b.Model || a.Compactions != b.Compactions || !samePtr(a.ContextTokens, b.ContextTokens) {
		return false
	}
	if !sameBackground(a.Background, b.Background) || len(a.Turns) != len(b.Turns) || !slices.Equal(a.UserTurnIDs, b.UserTurnIDs) {
		return false
	}
	for i := range a.Turns {
		if !sameTurn(a.Turns[i], b.Turns[i]) {
			return false
		}
	}
	return true
}

func sameBackground(a, b *BackgroundUsage) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Tokens == b.Tokens && a.ThoughtTokens == b.ThoughtTokens &&
		a.CostEstimated == b.CostEstimated && samePtr(a.CostUSD, b.CostUSD)
}

func sameTurn(a, b Turn) bool {
	return a.Number == b.Number &&
		a.TurnID == b.TurnID &&
		a.InFlight == b.InFlight &&
		a.Tokens == b.Tokens &&
		a.ThoughtTokens == b.ThoughtTokens &&
		a.CostEstimated == b.CostEstimated &&
		a.StepTiming == b.StepTiming &&
		a.Model == b.Model &&
		a.Effort == b.Effort &&
		a.StartedAtMs == b.StartedAtMs &&
		a.EndedAtMs == b.EndedAtMs &&
		a.CompactedBefore == b.CompactedBefore &&
		a.PrevError == b.PrevError &&
		a.IsError == b.IsError &&
		samePtr(a.CostUSD, b.CostUSD) &&
		samePtr(a.DurationMs, b.DurationMs)
}

func samePtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func copyPtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	return ptr(*p)
}
