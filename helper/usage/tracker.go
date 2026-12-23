// Package usage 从 stream-json 事件（以及会话记录）累计一个对话的上下文占用与花费，
// 算成 Usage 推给客户端（docs/core.md 的 conv.state 的 usage）。各台主机学到的上下文窗口记在 Windows 里。
//
// 用法：起进程时调 ProcessStarted；每行输出事件交给 Observe；get_context_usage、get_settings 的应答交给
// ContextUsageAnswered、SettingsAnswered；载入会话记录时另建一个 Tracker 逐行 ObserveHistory、FinishHistory，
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
//   - 上下文占用：主对话最近一次请求的 usage 四项之和（提示词含缓存读写，加上输出）。这正是判断自动压缩用的数，
//     压缩前的 pre_tokens 与它一致。压缩后的 post_tokens 只算消息、不含系统提示和工具定义（实测压缩后下一次请求比它多两万多），
//     所以压缩后先显示它，再用 get_context_usage 的估算（含这些固定开销）替换，下一次请求的实测数到了再以实测为准。
//   - 每轮用量：result 行的 modelUsage 和 total_cost_usd 是累计（含子代理和压缩请求），相邻两个 result 相减就是这一轮。
//     全新会话的进程从零开始累计；续上已有会话（含分支）时，从那份会话记录里最后一行 cost-state
//     接着累计，起进程前读同一行就知道第一轮的基线；接上已在跑的进程时，基线是它输出日志里接上之前最后一个 result
//     的累计（Carried、Rebase）。还是不知道时（接上的进程还一轮没跑完、/clear 之后）第一轮的基线未知：token 改用
//     result.usage（只含主对话这一轮），费用只在累计与这一轮完全对得上时才算。
//   - 会话记录里没有费用，从记录恢复的轮次按各条消息的模型和 token 数估（prices）；实时的一轮算不出来时也这样估。
//     子代理的消息不在主记录里：核心读历史时在发起子代理的回答后面跟一行 subagent_usage（它和它又派的子代理各模型的
//     token 数），算进那一轮。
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
	legacyResumeTurn  string
	pendingCodex      []event
	compactions       int
	appliedEffort     string
	autoCompact       *bool
	reportedThreshold *int64
	compactPercent    int
	baseTokens        *Tokens
	baseCost          *float64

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

	liveMsgs map[string]liveMessage

	// externalTiming 为真时，步级计时由桥接（Codex / Antigravity）显式上报，不启用原生流式计时。
	externalTiming bool
	liveTiming     StepTiming
	streamStep     streamStepState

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

type historyMessage struct {
	tokens  Tokens
	thought int64
	cost    *float64
}

type liveMessage struct {
	historyMessage
	main bool
}

type streamStepState struct {
	clock      StepClock
	msgID      string
	settled    bool
	settledIDs map[string]bool
}

// SetExternalTiming 声明本对话的步级计时是否由外部桥接显式上报（非原生流式计时时设为真）。
func (t *Tracker) SetExternalTiming(on bool) {
	t.externalTiming = on
}

// SetLiveTurnID 记录当前实时轮次对应的稳定轮次标识（用户消息条目 ID），供非 Codex 引擎在 result 落账时绑定。
func (t *Tracker) SetLiveTurnID(id string) {
	t.liveTurnID = id
}

// BeginHistoryTurn 在回放历史遇到一条生成用户消息条目的 user 事件时调用：先结算上一轮，再记下新轮次的稳定标识。
func (t *Tracker) BeginHistoryTurn(id string) {
	t.flushHistoryTurn()
	t.historyTurnID = id
}

// MarkRequestStart 记录主对话发起模型请求的时刻（Unix 毫秒），供原生流式计算首字延迟。
// 尚未收到当前步首字前再次调用会更新为更准确的起点（如剔除冷启动开销）。
func (t *Tracker) MarkRequestStart(now int64) {
	if t.externalTiming {
		return
	}
	t.streamStep.clock.SetRequestStart(now)
}

// New 建一个空的 Tracker。
func New() *Tracker {
	return &Tracker{
		estimated:    true,
		historyIndex: map[string]int{},
		liveMsgs:     map[string]liveMessage{},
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
	t.baseTokens, t.baseCost = ptr(Tokens{}), ptr(0.0)
	t.compactPercent = compactPercent
	// 新进程的开关和压缩点要等它自己报
	t.autoCompact = nil
	t.reportedThreshold = nil
	t.liveTiming = StepTiming{}
	t.resetStreamTurn()
}

// message 是 assistant 事件和 message_start 里的消息。
type message struct {
	ID      string    `json:"id"`
	Model   string    `json:"model"`
	Usage   *apiUsage `json:"usage"`
	Content []struct {
		Type string `json:"type"`
	} `json:"content"`
}

// CompactMetadata 是 compact_boundary 事件的压缩元信息。
type CompactMetadata struct {
	Trigger    string `json:"trigger"`
	PreTokens  *int64 `json:"pre_tokens"`
	PostTokens *int64 `json:"post_tokens"`
}

// nonEmptyJSON 零拷贝判断 JSON 字段是否为非空字符串，避免在高频流式 delta 路径上拷贝文本载荷。
type nonEmptyJSON bool

func (n *nonEmptyJSON) UnmarshalJSON(b []byte) error {
	*n = len(b) > 2 && b[0] == '"'
	return nil
}

type streamEventPayload struct {
	CodexUsage   *CodexUsage `json:"codex_usage"`
	StepTiming   *StepTiming `json:"step_timing"`
	Type         string      `json:"type"`
	Message      *message    `json:"message"` // message_start
	Usage        *apiUsage   `json:"usage"`   // message_delta
	ContentBlock struct {
		Type     string       `json:"type"`
		Text     nonEmptyJSON `json:"text"`
		Thinking nonEmptyJSON `json:"thinking"`
	} `json:"content_block"` // content_block_start
	Delta struct {
		Type        string       `json:"type"`
		Text        nonEmptyJSON `json:"text"`
		Thinking    nonEmptyJSON `json:"thinking"`
		PartialJSON nonEmptyJSON `json:"partial_json"`
	} `json:"delta"` // content_block_delta
}

type event struct {
	CodexTurnID     string              `json:"codex_turn_id"`
	Type            string              `json:"type"`
	Subtype         string              `json:"subtype"`
	Status          *string             `json:"status"`
	ParentToolUseID *string             `json:"parent_tool_use_id"`
	Event           *streamEventPayload `json:"event"` // stream_event
	Message         *message            `json:"message"`
	CompactMetadata *CompactMetadata    `json:"compact_metadata"`
	// result 行
	IsError      bool                  `json:"is_error"`
	ModelUsage   map[string]modelUsage `json:"modelUsage"`
	TotalCostUSD *float64              `json:"total_cost_usd"`
	Usage        *apiUsage             `json:"usage"`
	DurationMs   *int64                `json:"duration_ms"`
	Timing       *StepTiming           `json:"timing"`
	TimestampMs  int64                 `json:"timestamp_ms"`
	Effort       string                `json:"effort"`
	// subagent_usage 行（核心读历史时跟在发起子代理的回答后面的，见 helper/subagent_usage.go）
	ToolUseID string          `json:"tool_use_id"`
	Models    []subagentModel `json:"models"`
}

// Observe 处理一行实时输出事件（不含主机时钟，不推算原生流式计时），返回用量有没有变化。
func (t *Tracker) Observe(line []byte) bool {
	return t.ObserveAt(line, 0)
}

// ObserveAt 处理一行实时输出事件，now 为宿主机收到该行的 Unix 毫秒时刻，返回用量有没有变化。
func (t *Tracker) ObserveAt(line []byte, now int64) bool {
	if f, body, err := bridgeproto.DecodeLenientNoPayload(line); err == nil {
		return t.ObserveBusFrame(f, body, now)
	}
	var e event
	if !decode(line, &e) {
		return false
	}
	main := e.ParentToolUseID == nil
	if main && t.pendingCodex != nil && (e.Type == "result" || e.Type == "conversation_reset" ||
		e.Type == "system" && (e.Subtype == "compact_boundary" || e.Subtype == "init") ||
		e.Event != nil && e.Event.CodexUsage != nil) {
		t.pendingCodex = append(t.pendingCodex, e)
		return false
	}
	return t.observeEvent(e, now)
}

// ObserveBusFrame 消费已解码的 bridgeproto v2 总线帧，避免调用方重复解析 JSON。
func (t *Tracker) ObserveBusFrame(f bridgeproto.Frame, body bridgeproto.Body, now int64) bool {
	if f.ParentAgentID != "" {
		return false
	}
	switch b := body.(type) {
	case bridgeproto.SessionInitBody:
		t.legacyResumeTurn = ""
		if b.Model != "" {
			t.model = b.Model
		}
		if b.Effort != "" && t.appliedEffort == "" {
			t.appliedEffort = b.Effort
		}
		return false
	case bridgeproto.UsageUpdateBody:
		t.externalTiming = true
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
		models := make(map[string]modelUsage, len(b.ModelUsage))
		for k, v := range b.ModelUsage {
			var cw *int64
			if v.ContextWindow > 0 {
				cw = ptr(v.ContextWindow)
			}
			models[k] = modelUsage{
				InputTokens:              v.InputTokens,
				OutputTokens:             v.OutputTokens,
				CacheReadInputTokens:     v.CacheReadTokens,
				CacheCreationInputTokens: v.CacheWriteTokens,
				ContextWindow:            cw,
			}
		}
		if t.ledgerMode || t.ledger != nil {
			t.liveTiming = StepTiming{}
			t.liveTurnStartMs = 0
			changed := false
			if t.model == "" && len(models) == 1 {
				if m := singleModelKey(models); m != "" && m != "agy" {
					t.model = m
					changed = true
				}
			}
			if w := t.windowOf(models); w != nil && (t.modelWindow == nil || *t.modelWindow != *w) {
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
		t.externalTiming = true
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
		if w := t.windowOf(models); w != nil {
			t.modelWindow = w
		}
		if t.model == "" && len(models) == 1 {
			t.model = singleModelKey(models)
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
			turnModel := cmp.Or(t.model, singleModelKey(models))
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

func (t *Tracker) observeEvent(e event, now int64) bool {
	main := e.ParentToolUseID == nil
	if main && (e.CodexTurnID != "" || (e.Event != nil && e.Event.CodexUsage != nil)) {
		t.externalTiming = true
		return t.observeCodexEvent(e)
	}
	switch e.Type {
	case "stream_event":
		if !main || e.Event == nil {
			return false
		}
		changed := false
		if e.Event.StepTiming != nil && !e.Event.StepTiming.Empty() {
			t.externalTiming = true
			t.liveTiming = t.liveTiming.Add(*e.Event.StepTiming)
			changed = t.changed()
		}
		if t.observeStream(e.Event.Type, e.Event.Message, e.Event.Usage) {
			changed = true
		}
		if !t.externalTiming && now > 0 && t.observeStreamTiming(e.Event, now) {
			changed = true
		}
		return changed
	case "assistant":
		changed := main && t.observeMessage(e.Message)
		if t.observeLiveMessage(e.Message, main) {
			changed = true
		}
		if main && !t.externalTiming && now > 0 && t.observeAssistantTiming(e.Message, now) {
			changed = true
		}
		return changed
	case "user":
		if main && !t.externalTiming && now > 0 && e.Message != nil && hasToolResult(e.Message) {
			t.resetStreamActiveStep()
			t.streamStep.clock.SetRequestStart(now)
		}
		return false
	case "result":
		if t.codexTotal.Total() > 0 && len(e.ModelUsage) > 0 && e.TotalCostUSD == nil {
			return t.observeLegacyCodexResult(e)
		}
		return t.observeResult(&e)
	case "system":
		if e.Subtype == "init" {
			t.legacyResumeTurn = ""
		}
		if e.Subtype == "status" && e.Status != nil && *e.Status == "compacting" {
			t.streamStep.clock.ClearRequestStart()
			return false
		}
		if e.Subtype != "compact_boundary" {
			return false
		}
		t.streamStep.clock.ClearRequestStart()
		t.compactions++
		t.pendingCompact = true
		t.contextTokens = postTokens(e.CompactMetadata)
		t.estimated = true
		return t.changed()
	case "conversation_reset":
		// /clear 换了新会话，之前的上下文都不在了；引擎累计也可能跟着清零，下一轮的基线算未知
		return t.resetConversation()
	}
	return false
}

func (t *Tracker) observeLiveMessage(m *message, main bool) bool {
	if m == nil || m.ID == "" {
		return false
	}
	tokens, ok := m.Usage.tokens()
	if !ok || tokens.Total() <= 0 {
		return false
	}
	model := m.Model
	if model == "" && main {
		model = t.model
	}
	var cost *float64
	if usd, ok := estimateCost(model, m.Usage); ok {
		cost = ptr(usd)
	}
	next := liveMessage{historyMessage: historyMessage{tokens: tokens, cost: cost}, main: main}
	if prev, ok := t.liveMsgs[m.ID]; ok && prev.main == next.main && sameHistoryMessage(prev.historyMessage, next.historyMessage) {
		return false
	}
	t.liveMsgs[m.ID] = next
	return t.changed()
}

func sameHistoryMessage(a, b historyMessage) bool {
	if a.tokens != b.tokens {
		return false
	}
	if a.cost == nil || b.cost == nil {
		return a.cost == b.cost
	}
	return *a.cost == *b.cost
}

func postTokens(m *CompactMetadata) *int64 {
	if m == nil {
		return nil
	}
	return m.PostTokens
}

func (t *Tracker) observeStream(kind string, m *message, u *apiUsage) bool {
	switch kind {
	case "message_start":
		return t.observeMessage(m)
	case "message_delta":
		// 消息结束时的 usage 是最终数（含完整的输出）
		if tokens, ok := u.tokens(); ok {
			return t.setContext(tokens.Total())
		}
	}
	return false
}

func hasToolResult(m *message) bool {
	for _, b := range m.Content {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

func (t *Tracker) resetStreamActiveStep() {
	t.streamStep.msgID = ""
	t.streamStep.clock.ResetStream()
	t.streamStep.settled = false
}

func (t *Tracker) resetStreamTurn() {
	t.streamStep.clock.Reset()
	t.streamStep.msgID = ""
	t.streamStep.settled = false
	clear(t.streamStep.settledIDs)
}

func (t *Tracker) observeStreamTiming(ev *streamEventPayload, now int64) bool {
	switch ev.Type {
	case "message_start":
		t.resetStreamActiveStep()
		if ev.Message != nil {
			t.streamStep.msgID = ev.Message.ID
		}
	case "content_block_start":
		// 仅在块头已直接携带正文/思考文本时记首字；空的 tool_use 块头不含生成参数，
		// 等后续首个非空 input_json_delta / text_delta / thinking_delta 到达再记首字。
		b := &ev.ContentBlock
		if b.Text || b.Thinking {
			return t.recordStreamToken(now)
		}
	case "content_block_delta":
		d := &ev.Delta
		if (d.Type == "text_delta" && d.Text) ||
			(d.Type == "thinking_delta" && d.Thinking) ||
			(d.Type == "input_json_delta" && d.PartialJSON) {
			return t.recordStreamToken(now)
		}
	case "message_delta":
		if ev.Usage != nil {
			if tokens, ok := ev.Usage.tokens(); ok && tokens.Output > 0 {
				return t.settleStreamDecode(now, tokens.Output)
			}
		}
	case "message_stop":
		t.streamStep.clock.LockEnd(now)
	}
	return false
}

func (t *Tracker) observeAssistantTiming(m *message, now int64) bool {
	// 仅在收到 message_stop 后（message_delta 未带 output_tokens 导致尚未结算）才由 assistant 兜底，
	// 避免多内容块消息中首块的 assistant 事件抢先锁死 settled 并丢弃后续完整 message_delta。
	if m == nil || m.Usage == nil || t.streamStep.settled || !t.streamStep.clock.Active() || !t.streamStep.clock.Ended() {
		return false
	}
	if t.streamStep.msgID != "" && m.ID != "" && m.ID != t.streamStep.msgID {
		return false
	}
	tokens, ok := m.Usage.tokens()
	if !ok || tokens.Output <= 0 {
		return false
	}
	return t.settleStreamDecode(now, tokens.Output)
}

func (t *Tracker) recordStreamToken(now int64) bool {
	if st := t.streamStep.clock.RecordToken(now); !st.Empty() {
		t.liveTiming = t.liveTiming.Add(st)
		return t.changed()
	}
	return false
}

func (t *Tracker) settleStreamDecode(now, outputTokens int64) bool {
	if t.streamStep.settled || !t.streamStep.clock.Active() || outputTokens <= 0 {
		return false
	}
	if id := t.streamStep.msgID; id != "" {
		if t.streamStep.settledIDs[id] {
			t.streamStep.settled = true
			return false
		}
		if t.streamStep.settledIDs == nil {
			t.streamStep.settledIDs = map[string]bool{}
		}
		t.streamStep.settledIDs[id] = true
	}
	t.streamStep.settled = true
	st := NewDecodeStep(t.streamStep.clock.DecodeMs(now), outputTokens)
	if st.Empty() {
		return false
	}
	t.liveTiming = t.liveTiming.Add(st)
	return t.changed()
}

func (t *Tracker) observeMessage(m *message) bool {
	if m == nil {
		return false
	}
	if m.Model != "" {
		t.model = m.Model
	}
	if tokens, ok := m.Usage.tokens(); ok {
		return t.setContext(tokens.Total())
	}
	return false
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

func (t *Tracker) observeResult(e *event) bool {
	cumulative, hasCumulative := sumModels(e.ModelUsage)
	own, _ := e.Usage.tokens()
	baseKnown := t.baseTokens != nil && hasCumulative && cumulative.Covers(*t.baseTokens)
	tokens := own
	if baseKnown {
		tokens = cumulative.Sub(*t.baseTokens)
	}
	var turnCost *float64
	switch cost := e.TotalCostUSD; {
	case cost == nil:
	case baseKnown:
		if t.baseCost != nil && *cost >= *t.baseCost {
			turnCost = ptr(*cost - *t.baseCost)
		}
	case hasCumulative && cumulative == own:
		turnCost = ptr(*cost)
	}
	if hasCumulative {
		t.baseTokens = ptr(cumulative)
	}
	if e.TotalCostUSD != nil {
		t.baseCost = ptr(*e.TotalCostUSD)
	}
	if w := t.windowOf(e.ModelUsage); w != nil {
		t.modelWindow = w
	}
	t.seedModelFromResult(e)
	estimated := false
	if turnCost == nil {
		if usd, ok := t.estimateResultCost(e, tokens, own, baseKnown); ok {
			turnCost, estimated = ptr(usd), true
		}
	}
	if e.Timing != nil && !e.Timing.Empty() {
		t.externalTiming = true
		t.liveTiming = t.liveTiming.Add(*e.Timing)
	}
	// 斜杠命令（/context 之类）也会出一个 result，但没有请求模型
	if tokens.Total() > 0 || (turnCost != nil && *turnCost > 0) {
		turn := Turn{
			TurnID:        t.liveTurnID,
			Tokens:        tokens,
			CostUSD:       turnCost,
			DurationMs:    e.DurationMs,
			CostEstimated: estimated,
			Model:         cmp.Or(t.model, singleModelKey(e.ModelUsage)),
			Effort:        cmp.Or(e.Effort, t.appliedEffort),
			StartedAtMs:   t.liveTurnStartMs,
			EndedAtMs:     e.TimestampMs,
			IsError:       e.IsError,
		}
		turn.addTiming(t.liveTiming)
		t.appendTurn(turn)
		t.clearSettledLiveMsgs(baseKnown)
		t.liveTiming = StepTiming{}
		t.liveTurnStartMs = 0
	} else if !t.externalTiming || e.IsError {
		// 外部桥接抢占提前收尾时会发出无用量的空 result，其实际 token 随下一轮累计入账，保留 liveTiming 不清零；
		// 错误结束或本地命令则清空本轮未落账计时。
		t.liveTiming = StepTiming{}
		if e.IsError {
			t.pendingError = true
			t.liveTurnStartMs = 0
		}
	}
	t.resetStreamTurn()
	return t.changed()
}

func (t *Tracker) seedModelFromResult(e *event) {
	if e.TotalCostUSD == nil && t.model == "" {
		t.model = singleModelKey(e.ModelUsage)
	}
}

func (t *Tracker) clearSettledLiveMsgs(baseKnown bool) {
	if baseKnown {
		clear(t.liveMsgs)
		return
	}
	for id, m := range t.liveMsgs {
		if m.main {
			delete(t.liveMsgs, id)
		}
	}
}

// estimateResultCost 在 result 没带实际费用时按标价估算：基线未知或单轮未混入额外增量时照 e.Usage 估；
// 引擎不上报费用且单模型累计增量大于 own（如抢占后迟到轮次并入累计）时按增量 tokens 估。
func (t *Tracker) estimateResultCost(e *event, tokens, own Tokens, baseKnown bool) (float64, bool) {
	if !baseKnown || (e.TotalCostUSD == nil && tokens == own) {
		return estimateCost(t.model, e.Usage)
	}
	if e.TotalCostUSD == nil && len(e.ModelUsage) == 1 && tokens.Total() > 0 {
		return estimateTokensCost(cmp.Or(singleModelKey(e.ModelUsage), t.model), tokens)
	}
	return 0, false
}

func singleModelKey(models map[string]modelUsage) string {
	if len(models) != 1 {
		return ""
	}
	for k := range models {
		return k
	}
	return ""
}

func (t *Tracker) windowOf(models map[string]modelUsage) *int64 {
	if m, ok := models[t.model]; ok && t.model != "" && m.ContextWindow != nil {
		return ptr(*m.ContextWindow)
	}
	var widest *int64
	for _, m := range models {
		if m.ContextWindow != nil && (widest == nil || *m.ContextWindow > *widest) {
			widest = ptr(*m.ContextWindow)
		}
	}
	return widest
}

type controlAnswer[T any] struct {
	Response *T `json:"response"`
}

type contextUsage struct {
	TotalTokens          *int64 `json:"totalTokens"`
	MaxTokens            *int64 `json:"maxTokens"`
	Model                string `json:"model"`
	IsAutoCompactEnabled *bool  `json:"isAutoCompactEnabled"`
	AutoCompactThreshold *int64 `json:"autoCompactThreshold"`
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

// ContextUsageAnswered 处理 get_context_usage 的应答（control_response 里的 response 一项），返回用量有没有变化。
func (t *Tracker) ContextUsageAnswered(answer []byte) bool {
	var a controlAnswer[contextUsage]
	if !decode(answer, &a) || a.Response == nil {
		return false
	}
	r := a.Response
	if r.MaxTokens == nil || *r.MaxTokens <= 0 {
		return false
	}
	t.reportedWindow = ptr(*r.MaxTokens)
	if r.Model != "" {
		t.model = r.Model
		t.learnedModel, t.learnedWindow = r.Model, *r.MaxTokens
	}
	// 还没有实测数时（刚起的新会话、刚压缩完）用引擎的估算，它含系统提示、工具定义这些固定开销
	if t.estimated && r.TotalTokens != nil && *r.TotalTokens > 0 {
		t.contextTokens = ptr(*r.TotalTokens)
	}
	// 自动压缩关着时没有 autoCompactThreshold
	if r.IsAutoCompactEnabled != nil {
		t.autoCompact = ptr(*r.IsAutoCompactEnabled)
		t.reportedThreshold = nil
		if *r.IsAutoCompactEnabled && r.AutoCompactThreshold != nil && *r.AutoCompactThreshold > 0 {
			t.reportedThreshold = ptr(*r.AutoCompactThreshold)
		}
	}
	return t.changed()
}

type settings struct {
	Applied *struct {
		Effort string `json:"effort"`
	} `json:"applied"`
}

// SettingsAnswered 处理 get_settings 的应答：实际生效的思考强度。返回有没有变化。
func (t *Tracker) SettingsAnswered(answer []byte) bool {
	var a controlAnswer[settings]
	if !decode(answer, &a) || a.Response == nil || a.Response.Applied == nil {
		return false
	}
	if a.Response.Applied.Effort == t.appliedEffort {
		return false
	}
	t.appliedEffort = a.Response.Applied.Effort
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

// ObserveHistory 处理会话记录里的一行（格式同 stream-json）。读完后调 FinishHistory。
func (t *Tracker) ObserveHistory(line []byte) {
	var e event
	if !decode(line, &e) {
		return
	}
	switch e.Type {
	case "user":
		if e.Message != nil && typedByUser(e.Message) {
			t.flushHistoryTurn()
			t.historyTurnID = ""
		}
	case "assistant":
		if e.Message != nil && e.Message.Model != "" {
			t.historyTurnModel = e.Message.Model
		}
		if e.Effort != "" {
			t.historyTurnEffort = e.Effort
		}
		if e.TimestampMs > 0 {
			if t.historyTurnStartMs == 0 || e.TimestampMs < t.historyTurnStartMs {
				t.historyTurnStartMs = e.TimestampMs
			}
			endMs := e.TimestampMs
			if e.Timing != nil && e.Timing.DecodeMs > 0 {
				endMs += e.Timing.DecodeMs
			}
			if endMs > t.historyTurnEndMs {
				t.historyTurnEndMs = endMs
			}
		}
		if e.Timing != nil && !e.Timing.Empty() {
			t.historyTiming = t.historyTiming.Add(*e.Timing)
		}
		t.historyMessage(e.Message)
	case "subagent_usage":
		t.historySubagent(e.ToolUseID, e.Models)
	case "system":
		switch e.Subtype {
		case "compact_boundary":
			t.flushHistoryTurn()
			t.compactions++
			t.pendingCompact = true
			t.contextTokens = postTokens(e.CompactMetadata)
			t.estimated = true
		case "usage_compact_boundary":
			t.flushHistoryTurn()
			t.pendingCompact = true
		case "turn_duration":
			if e.DurationMs != nil && *e.DurationMs > 0 {
				t.observeHistoryDuration(*e.DurationMs)
			}
		}
	}
}

func typedByUser(m *message) bool {
	for _, b := range m.Content {
		if b.Type == "text" || b.Type == "image" {
			return true
		}
	}
	return false
}

func (t *Tracker) historyMessage(m *message) {
	if m == nil {
		return
	}
	if m.Model != "" {
		t.model = m.Model
	}
	tokens, ok := m.Usage.tokens()
	if !ok {
		return
	}
	var cost *float64
	if usd, ok := estimateCost(m.Model, m.Usage); ok {
		cost = ptr(usd)
	}
	id := m.ID
	if id == "" {
		id = "m" + strconv.Itoa(len(t.historyTurn))
	}
	t.addHistoryMessage(id, historyMessage{tokens: tokens, thought: m.Usage.thoughtTokens(), cost: cost})
	if tokens.Total() > 0 {
		t.contextTokens = ptr(tokens.Total())
		t.estimated = false
	}
}

type subagentModel struct {
	Model string    `json:"model"`
	Usage *apiUsage `json:"usage"`
}

func (t *Tracker) historySubagent(toolUseID string, models []subagentModel) {
	for _, m := range models {
		tokens, ok := m.Usage.tokens()
		if !ok {
			continue
		}
		var cost *float64
		if usd, ok := estimateCost(m.Model, m.Usage); ok {
			cost = ptr(usd)
		}
		key := "subagent:" + toolUseID + ":" + m.Model
		if m.Usage != nil && m.Usage.Speed != "" {
			key += ":" + m.Usage.Speed
		}
		t.addHistoryMessage(key, historyMessage{tokens: tokens, thought: m.Usage.thoughtTokens(), cost: cost})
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
	t.baseTokens, t.baseCost = nil, nil
	if t.codexTotal.Total() > 0 {
		t.modelWindow = nil
	}
	t.codexTotal, t.codexThoughtTotal, t.codexTurn, t.legacyResumeTurn = Tokens{}, 0, "", ""
	t.liveTurnID = ""
	t.pendingCompact = false
	t.pendingError = false
	t.liveTurnStartMs = 0
	clear(t.liveMsgs)
	t.liveTiming = StepTiming{}
	t.resetStreamTurn()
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
		t.legacyResumeTurn = history.legacyResumeTurn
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
	for _, e := range t.pendingCodex {
		t.observeEvent(e, 0)
	}
	t.pendingCodex = nil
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
	for _, m := range t.liveMsgs {
		u.addTokensCost(m.tokens, m.cost, m.cost != nil)
	}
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
