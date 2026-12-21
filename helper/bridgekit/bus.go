package bridgekit

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

// BusRuntime 封装 agybridge 与 codexbridge 共用的 bridgeproto v2 总线收发、
// 控制应答、上下文旁注、本地 bash 执行与入站读取逻辑。
type BusRuntime struct {
	harness string
	rt      *Runtime
	writer  *bridgeproto.StreamWriter
}

// Init 初始化指定工具标识的总线写出器。stdout 为空时丢弃输出。
func (r *BusRuntime) Init(harness string, rt *Runtime, stdout io.Writer) {
	if stdout == nil {
		stdout = io.Discard
	}
	w, err := bridgeproto.NewStreamWriter(stdout, harness, bridgeproto.DirOut)
	if err != nil {
		panic(err)
	}
	if rt != nil {
		w.SetNow(rt.Now)
	}
	r.harness = harness
	r.rt = rt
	r.writer = w
}

func (r *BusRuntime) sessionID() string {
	if r.rt == nil {
		return ""
	}
	return r.rt.SessionID()
}

func (r *BusRuntime) fillHeader(hdr bridgeproto.Header) bridgeproto.Header {
	if hdr.Harness == "" {
		hdr.Harness = r.harness
	}
	if hdr.Direction == "" {
		hdr.Direction = bridgeproto.DirOut
	}
	if hdr.SessionID == "" {
		hdr.SessionID = r.sessionID()
	}
	if hdr.TimestampMs == 0 && r.rt != nil {
		hdr.TimestampMs = r.rt.Now().UnixMilli()
	}
	return hdr
}

// Emit 补全帧头默认字段后写出一条总线帧。
func (r *BusRuntime) Emit(hdr bridgeproto.Header, body bridgeproto.Body) {
	if r.writer == nil {
		return
	}
	_, _ = r.writer.Write(r.fillHeader(hdr), body)
}

// EncodeFrame 补全帧头默认字段后编码单条总线帧，供重连快照缓存使用。
func (r *BusRuntime) EncodeFrame(hdr bridgeproto.Header, body bridgeproto.Body) json.RawMessage {
	raw, err := bridgeproto.EncodeFrame(r.fillHeader(hdr), body)
	if err != nil {
		return nil
	}
	return raw
}

// EmitCommandLifecycle 写出命令生命周期事件；uuid 为空时忽略。
func (r *BusRuntime) EmitCommandLifecycle(uuid, state string) {
	if uuid == "" {
		return
	}
	r.Emit(bridgeproto.Header{}, bridgeproto.CommandLifecycleBody{
		CommandUUID: uuid,
		State:       state,
	})
}

// EmitPromptCancel 收回已弹出的权限/征询请求。
func (r *BusRuntime) EmitPromptCancel(reqID, reason, agentID string) {
	r.Emit(bridgeproto.Header{}, bridgeproto.PromptCancelBody{
		RequestID: reqID,
		Reason:    reason,
		AgentID:   agentID,
	})
}

// ReplyControlSuccess 返回成功的控制应答。
func (r *BusRuntime) ReplyControlSuccess(reqID string, result any) {
	var raw json.RawMessage
	if result != nil {
		switch v := result.(type) {
		case json.RawMessage:
			raw = v
		default:
			raw, _ = json.Marshal(v)
		}
	}
	r.Emit(bridgeproto.Header{}, bridgeproto.ControlResponseBody{
		RequestID: reqID,
		OK:        true,
		Result:    raw,
	})
}

// ReplyControlError 返回失败的控制应答。
func (r *BusRuntime) ReplyControlError(reqID, errMsg string) {
	r.Emit(bridgeproto.Header{}, bridgeproto.ControlResponseBody{
		RequestID: reqID,
		OK:        false,
		Error:     errMsg,
	})
}

// ReplyInitializeSuccess 返回初始化成功应答及挂起提示快照。
func (r *BusRuntime) ReplyInitializeSuccess(reqID string, res bridgeproto.InitializeResult, pending []json.RawMessage) {
	if pending == nil {
		pending = []json.RawMessage{}
	}
	raw, _ := json.Marshal(res)
	r.Emit(bridgeproto.Header{}, bridgeproto.ControlResponseBody{
		RequestID:      reqID,
		OK:             true,
		PendingPrompts: pending,
		Result:         raw,
	})
}

// ReplyContextUsage 返回上下文占用查询结果。
func (r *BusRuntime) ReplyContextUsage(reqID, model string, windowSize, contextTokens int64) {
	res := bridgeproto.ContextUsageResult{
		Model:                model,
		TotalTokens:          contextTokens,
		MaxTokens:            windowSize,
		IsAutoCompactEnabled: windowSize > 0,
	}
	if windowSize > 0 {
		res.AutoCompactThreshold = windowSize
	}
	r.ReplyControlSuccess(reqID, res)
}

// ReplyTaskOutput 返回后台任务输出读取结果。
func (r *BusRuntime) ReplyTaskOutput(reqID, text string, total int64, truncated bool) {
	r.ReplyControlSuccess(reqID, bridgeproto.TaskOutputResult{
		Output:     text,
		TotalBytes: total,
		Truncated:  truncated,
	})
}

// HandleContextNote 处理 should_query=false 的附加上下文旁注帧；已吞掉时返回 true。
func (r *BusRuntime) HandleContextNote(uuid string, shouldQuery *bool, text string) bool {
	if shouldQuery == nil || *shouldQuery {
		return false
	}
	if strings.TrimSpace(text) != "" && r.rt != nil {
		sid := r.sessionID()
		r.rt.AddContextNote(text)
		r.Emit(bridgeproto.Header{SessionID: sid}, bridgeproto.SessionInitBody{
			SessionID:        sid,
			UserMessageUUIDs: []string{uuid},
			ContextNote:      true,
		})
		r.Emit(bridgeproto.Header{SessionID: sid}, bridgeproto.TurnResultBody{
			Outcome:          bridgeproto.OutcomeCompleted,
			NumTurns:         0,
			UserMessageUUIDs: []string{uuid},
			ContextNote:      true,
		})
	}
	return true
}

// ReadStdin 复用 ReadLines 逐行读取入站总线输入，克隆后投递到事件循环；EOF 时请求正常退出。
func (r *BusRuntime) ReadStdin(stdin io.Reader, onLine func([]byte)) {
	if r == nil || r.rt == nil {
		return
	}
	ReadLines(stdin, func(trimmed []byte) {
		cp := slices.Clone(trimmed)
		r.rt.PostToLoop(func() {
			onLine(cp)
		})
	}, func() {
		if !r.rt.PostToLoop(func() { r.rt.RequestExit(0) }) {
			r.rt.RequestExit(0)
		}
	})
}

// InboundHandlers 指定各类入站总线帧的处理回调。
type InboundHandlers struct {
	OnControlRequest      func(bridgeproto.ControlRequestBody)
	OnPermissionResponse  func(bridgeproto.PermissionResponseBody)
	OnElicitationResponse func(bridgeproto.ElicitationResponseBody)
	OnBashCommand         func(bridgeproto.BashCommandBody)
	OnUserPrompt          func(bridgeproto.UserPromptBody)
}

// DispatchInbound 解码单行入站总线帧并分发到对应回调。
func (r *BusRuntime) DispatchInbound(line []byte, h InboundHandlers) {
	_, body, err := bridgeproto.Decode(line)
	if err != nil {
		return
	}
	switch m := body.(type) {
	case bridgeproto.ControlRequestBody:
		if h.OnControlRequest != nil {
			h.OnControlRequest(m)
		}
	case bridgeproto.PermissionResponseBody:
		if h.OnPermissionResponse != nil {
			h.OnPermissionResponse(m)
		}
	case bridgeproto.ElicitationResponseBody:
		if h.OnElicitationResponse != nil {
			h.OnElicitationResponse(m)
		}
	case bridgeproto.BashCommandBody:
		if h.OnBashCommand != nil {
			h.OnBashCommand(m)
		}
	case bridgeproto.UserPromptBody:
		if h.OnUserPrompt != nil {
			h.OnUserPrompt(m)
		}
	}
}

// RunLocalBash 在后台执行本地 bash 命令，并回到事件循环写出回放帧与完成生命周期。
func (r *BusRuntime) RunLocalBash(cwd, uuid, command string) {
	if r == nil || r.rt == nil {
		return
	}
	inText, outText := RunBashCommand(r.rt.Ctx, cwd, command)
	r.rt.RunOnLoop(func() {
		r.Emit(bridgeproto.Header{}, bridgeproto.UserReplayBody{Content: inText, IsReplay: true})
		r.Emit(bridgeproto.Header{}, bridgeproto.UserReplayBody{Content: outText, IsReplay: true})
		r.EmitCommandLifecycle(uuid, bridgeproto.LifecycleCompleted)
	})
}

// ToBridgeTiming 将 usage.StepTiming 转为总线协议 StepTiming；空计时返回 nil。
func ToBridgeTiming(st usage.StepTiming) *bridgeproto.StepTiming {
	if st.Empty() {
		return nil
	}
	out := &bridgeproto.StepTiming{
		TTFTMs:       st.TTFTMs,
		DurationMs:   st.DecodeMs,
		OutputTokens: st.DecodeTokens,
	}
	if st.DecodeMs > 0 && st.DecodeTokens > 0 {
		out.TokensPerSec = float64(st.DecodeTokens) * 1000 / float64(st.DecodeMs)
	}
	return out
}

// StreamEmitter 是面向 bridgeproto v2 的流式正文与思考块写出器。
type StreamEmitter struct {
	bus        *BusRuntime
	msgPrefix  string
	modelFn    func() string
	msgSeq     int
	started    bool
	openKind   string // "" | "text" | "thinking"
	blockIndex int
	accum      strings.Builder
}

// NewStreamEmitter 创建绑定到总线写出器的流式块写出器。
func NewStreamEmitter(bus *BusRuntime, prefix string, modelFn func() string) *StreamEmitter {
	return &StreamEmitter{bus: bus, msgPrefix: prefix, modelFn: modelFn}
}

func (s *StreamEmitter) currentMsgID() string {
	return s.msgPrefix + "-" + strconv.Itoa(s.msgSeq)
}

func (s *StreamEmitter) ensureStarted() {
	if s.started {
		return
	}
	s.started = true
	s.blockIndex = 0
	model := ""
	if s.modelFn != nil {
		model = s.modelFn()
	}
	s.bus.Emit(bridgeproto.Header{}, bridgeproto.MessageStartBody{
		MessageID: s.currentMsgID(),
		Model:     model,
		Role:      "assistant",
	})
}

// WriteDelta 追加一段正文或思考增量；切换块类型时先关闭上一块。
func (s *StreamEmitter) WriteDelta(kind, delta string) {
	if delta == "" {
		return
	}
	s.ensureStarted()
	if s.openKind != "" && s.openKind != kind {
		s.CloseOpenBlock()
	}
	s.openKind = kind
	s.accum.WriteString(delta)
	s.bus.Emit(bridgeproto.Header{}, bridgeproto.ContentDeltaBody{
		MessageID:  s.currentMsgID(),
		BlockIndex: s.blockIndex,
		BlockKind:  kind,
		Delta:      delta,
	})
}

// CloseOpenBlock 结束当前未关闭的流式块并推进块序号。
func (s *StreamEmitter) CloseOpenBlock() {
	if s.openKind == "" {
		return
	}
	s.bus.Emit(bridgeproto.Header{}, bridgeproto.ContentBlockStopBody{
		MessageID:  s.currentMsgID(),
		BlockIndex: s.blockIndex,
		BlockKind:  s.openKind,
		Text:       s.accum.String(),
	})
	s.openKind = ""
	s.accum.Reset()
	s.blockIndex++
}

// AdvanceMsg 结束当前消息块并准备下一条助手消息。
func (s *StreamEmitter) AdvanceMsg() {
	s.CloseOpenBlock()
	if s.started {
		s.msgSeq++
		s.started = false
		s.blockIndex = 0
	}
}

// PromptEntry 是 PromptStore 中挂起的一条权限/征询请求及其完整 bridgeproto v2 线帧。
type PromptEntry[T any] struct {
	ReqID    string
	WireLine json.RawMessage
	Data     T
}

// PromptStore 在事件循环上保存挂起的权限/征询请求及其重连快照线帧。
type PromptStore[T any] struct {
	items []PromptEntry[T]
}

// Pending 返回当前挂起条目的浅副本。
func (s *PromptStore[T]) Pending() []PromptEntry[T] { return slices.Clone(s.items) }

// Register 登记或原位更新同号请求。
func (s *PromptStore[T]) Register(reqID string, wire json.RawMessage, data T) {
	p := PromptEntry[T]{ReqID: reqID, WireLine: wire, Data: data}
	if i := slices.IndexFunc(s.items, func(old PromptEntry[T]) bool { return old.ReqID == reqID }); i >= 0 {
		s.items[i] = p
		return
	}
	s.items = append(s.items, p)
}

// Take 按 reqID 取出并移除对应请求。
func (s *PromptStore[T]) Take(reqID string) (PromptEntry[T], bool) {
	i := slices.IndexFunc(s.items, func(p PromptEntry[T]) bool { return p.ReqID == reqID })
	if i < 0 {
		var zero PromptEntry[T]
		return zero, false
	}
	p := s.items[i]
	s.items = slices.Delete(s.items, i, i+1)
	return p, true
}

// TakeWhere 移除并返回满足 pred 的全部请求。
func (s *PromptStore[T]) TakeWhere(pred func(T) bool) []PromptEntry[T] {
	var kept, removed []PromptEntry[T]
	for _, p := range s.items {
		if pred(p.Data) {
			removed = append(removed, p)
		} else {
			kept = append(kept, p)
		}
	}
	s.items = kept
	return removed
}

// Any 报告是否存在满足 pred 的挂起请求。
func (s *PromptStore[T]) Any(pred func(T) bool) bool {
	for _, p := range s.items {
		if pred(p.Data) {
			return true
		}
	}
	return false
}

// DrainAll 取出并清空全部挂起请求。
func (s *PromptStore[T]) DrainAll() []PromptEntry[T] {
	if len(s.items) == 0 {
		return nil
	}
	all := s.items
	s.items = nil
	return all
}

// Snapshot 返回全部挂起请求的原始线帧快照。
func (s *PromptStore[T]) Snapshot() []json.RawMessage {
	out := make([]json.RawMessage, 0, len(s.items))
	for _, p := range s.items {
		if len(p.WireLine) > 0 {
			out = append(out, p.WireLine)
		}
	}
	return out
}

func emitQueueCancelled(bus *BusRuntime, ev any) {
	if m, ok := ev.(map[string]any); ok {
		if id, _ := m["command_uuid"].(string); id != "" {
			bus.EmitCommandLifecycle(id, bridgeproto.LifecycleCancelled)
		}
	}
}

// ReplyElicitationResponse 从 PromptStore 取出挂起的征询请求，发出 prompt_cancel 消单，
// 可选执行 onTaken 回调，再向 RPC 客户端回写 action（默认 cancel）与非 null 的 content。
func ReplyElicitationResponse[T any](
	prompts *PromptStore[T],
	bus *BusRuntime,
	client *Client,
	metaOf func(*T) (rpcID json.RawMessage, agentID string),
	resp bridgeproto.ElicitationResponseBody,
	onTaken func(*T),
) {
	reg, ok := prompts.Take(resp.RequestID)
	if !ok {
		return
	}
	item := &reg.Data
	rpcID, agentID := metaOf(item)
	if bus != nil {
		bus.EmitPromptCancel(resp.RequestID, "", agentID)
	}
	if onTaken != nil {
		onTaken(item)
	}
	res := map[string]any{"action": cmp.Or(resp.Action, "cancel")}
	if trimmed := bytes.TrimSpace(resp.Content); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		res["content"] = json.RawMessage(trimmed)
	}
	_ = client.Reply(rpcID, res)
}

// CancelQueueItem 取消队列中指定 uuid 的项并发出 cancelled 生命周期。
func CancelQueueItem[T QueueEntry](q *PromptQueue[T], bus *BusRuntime, uuid string) {
	q.Cancel(uuid, func(any) {
		bus.EmitCommandLifecycle(uuid, bridgeproto.LifecycleCancelled)
	})
}

// ReplaceQueueWithClear 用 clearItem 替换队列，并对被丢弃的非 clear 项发出 cancelled 生命周期。
func ReplaceQueueWithClear[T QueueEntry](q *PromptQueue[T], bus *BusRuntime, clearItem T) {
	q.ReplaceWithClear(clearItem, func(ev any) {
		emitQueueCancelled(bus, ev)
	})
}

// CancelAllQueue 清空队列并对所有带 uuid 的项发出 cancelled 生命周期。
func CancelAllQueue[T QueueEntry](q *PromptQueue[T], bus *BusRuntime) {
	q.CancelAll(func(ev any) {
		emitQueueCancelled(bus, ev)
	})
}
