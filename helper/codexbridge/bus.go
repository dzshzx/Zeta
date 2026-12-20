package codexbridge

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

func (b *bridge) initBus(stdout io.Writer) {
	if stdout == nil {
		stdout = io.Discard
	}
	w, err := bridgeproto.NewStreamWriter(stdout, bridgeproto.HarnessCodex, bridgeproto.DirOut)
	if err != nil {
		panic(err)
	}
	w.SetNow(b.Now)
	b.bus = w
}

func (b *bridge) emitBus(hdr bridgeproto.Header, body bridgeproto.Body) {
	if b.bus == nil {
		return
	}
	if hdr.Harness == "" {
		hdr.Harness = bridgeproto.HarnessCodex
	}
	if hdr.Direction == "" {
		hdr.Direction = bridgeproto.DirOut
	}
	if hdr.SessionID == "" {
		hdr.SessionID = b.SessionID()
	}
	if hdr.TimestampMs == 0 {
		hdr.TimestampMs = b.Now().UnixMilli()
	}
	_, _ = b.bus.Write(hdr, body)
}

func (b *bridge) encodeBusFrame(hdr bridgeproto.Header, body bridgeproto.Body) json.RawMessage {
	if hdr.Harness == "" {
		hdr.Harness = bridgeproto.HarnessCodex
	}
	if hdr.Direction == "" {
		hdr.Direction = bridgeproto.DirOut
	}
	if hdr.SessionID == "" {
		hdr.SessionID = b.SessionID()
	}
	if hdr.TimestampMs == 0 {
		hdr.TimestampMs = b.Now().UnixMilli()
	}
	raw, err := bridgeproto.EncodeFrame(hdr, body)
	if err != nil {
		return nil
	}
	return raw
}

func (b *bridge) emitCommandLifecycle(uuid, state string) {
	if uuid == "" {
		return
	}
	b.emitBus(bridgeproto.Header{}, bridgeproto.CommandLifecycleBody{
		CommandUUID: uuid,
		State:       state,
	})
}

func (b *bridge) emitPromptCancel(reqID, reason, agentID string) {
	b.emitBus(bridgeproto.Header{}, bridgeproto.PromptCancelBody{
		RequestID: reqID,
		Reason:    reason,
		AgentID:   agentID,
	})
}

func (b *bridge) replyControlSuccess(reqID string, result any) {
	var raw json.RawMessage
	if result != nil {
		switch v := result.(type) {
		case json.RawMessage:
			raw = v
		default:
			raw, _ = json.Marshal(v)
		}
	}
	b.emitBus(bridgeproto.Header{}, bridgeproto.ControlResponseBody{
		RequestID: reqID,
		OK:        true,
		Result:    raw,
	})
}

func (b *bridge) replyControlError(reqID, errMsg string) {
	b.emitBus(bridgeproto.Header{}, bridgeproto.ControlResponseBody{
		RequestID: reqID,
		OK:        false,
		Error:     errMsg,
	})
}

func (b *bridge) replyInitializeSuccess(reqID string, res bridgeproto.InitializeResult, pending []json.RawMessage) {
	if pending == nil {
		pending = []json.RawMessage{}
	}
	raw, _ := json.Marshal(res)
	b.emitBus(bridgeproto.Header{}, bridgeproto.ControlResponseBody{
		RequestID:      reqID,
		OK:             true,
		PendingPrompts: pending,
		Result:         raw,
	})
}

func (b *bridge) replyContextUsage(reqID, model string, windowSize, contextTokens int64) {
	res := bridgeproto.ContextUsageResult{
		Model:                model,
		TotalTokens:          contextTokens,
		MaxTokens:            windowSize,
		IsAutoCompactEnabled: windowSize > 0,
	}
	if windowSize > 0 {
		res.AutoCompactThreshold = windowSize
	}
	b.replyControlSuccess(reqID, res)
}

func (b *bridge) replyTaskOutput(reqID, text string, total int64, truncated bool) {
	b.replyControlSuccess(reqID, bridgeproto.TaskOutputResult{
		Output:     text,
		TotalBytes: total,
		Truncated:  truncated,
	})
}

func (b *bridge) handleContextNote(uuid string, shouldQuery *bool, text string) bool {
	if shouldQuery == nil || *shouldQuery {
		return false
	}
	if strings.TrimSpace(text) != "" {
		b.AddContextNote(text)
		b.emitBus(bridgeproto.Header{SessionID: b.SessionID()}, bridgeproto.SessionInitBody{
			SessionID:        b.SessionID(),
			UserMessageUUIDs: []string{uuid},
			ContextNote:      true,
		})
		b.emitBus(bridgeproto.Header{SessionID: b.SessionID()}, bridgeproto.TurnResultBody{
			Outcome:          bridgeproto.OutcomeCompleted,
			NumTurns:         0,
			UserMessageUUIDs: []string{uuid},
			ContextNote:      true,
		})
	}
	return true
}

func (b *bridge) readBusStdin(stdin io.Reader) {
	br := bufio.NewReaderSize(stdin, 256*1024)
	for {
		line, err := br.ReadBytes('\n')
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			cp := slices.Clone(trimmed)
			b.PostToLoop(func() {
				b.handleInboundBusLine(cp)
			})
		}
		if err != nil {
			if !b.PostToLoop(func() { b.RequestExit(0) }) {
				b.RequestExit(0)
			}
			return
		}
	}
}

func (b *bridge) handleInboundBusLine(line []byte) {
	_, body, err := bridgeproto.Decode(line)
	if err != nil {
		return
	}
	switch m := body.(type) {
	case bridgeproto.ControlRequestBody:
		b.handleControlRequest(m)
	case bridgeproto.PermissionResponseBody:
		b.handlePermissionResponse(m)
	case bridgeproto.ElicitationResponseBody:
		b.handleElicitationResponse(m)
	case bridgeproto.BashCommandBody:
		b.emitCommandLifecycle(m.CommandUUID, bridgeproto.LifecycleStarted)
		cwd := cmp.Or(m.Cwd, b.opts.Cwd)
		go b.runLocalBash(cwd, m.CommandUUID, m.Command)
	case bridgeproto.UserPromptBody:
		b.handleUserPrompt(m)
	}
}

func (b *bridge) runLocalBash(cwd, uuid, command string) {
	inText, outText := bridgekit.RunBashCommand(b.Ctx, cwd, command)
	b.RunOnLoop(func() {
		b.emitBus(bridgeproto.Header{}, bridgeproto.UserReplayBody{Content: inText, IsReplay: true})
		b.emitBus(bridgeproto.Header{}, bridgeproto.UserReplayBody{Content: outText, IsReplay: true})
		b.emitCommandLifecycle(uuid, bridgeproto.LifecycleCompleted)
	})
}

func toBridgeTiming(st *usage.StepTiming) *bridgeproto.StepTiming {
	if st == nil || st.Empty() {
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

func (u *tokenBreakdown) bridgeTokens() *bridgeproto.TokenUsage {
	if u == nil {
		return nil
	}
	return &bridgeproto.TokenUsage{
		InputTokens:           max(u.InputTokens-u.CachedInputTokens, 0),
		OutputTokens:          u.OutputTokens,
		ThoughtTokens:         u.ReasoningOutputTokens,
		CacheReadTokens:       u.CachedInputTokens,
		CacheWriteTokens:      u.CacheWriteInputTokens,
		TotalTokens:           u.TotalTokens,
		OutputIncludesThought: u.ReasoningOutputTokens > 0,
	}
}

// codexStreamEmitter 是面向 bridgeproto v2 的流式正文与思考块写出器。
type codexStreamEmitter struct {
	b          *bridge
	msgPrefix  string
	modelFn    func() string
	msgSeq     int
	started    bool
	openKind   string
	blockIndex int
	accum      strings.Builder
}

func newCodexStreamEmitter(b *bridge, prefix string, modelFn func() string) *codexStreamEmitter {
	return &codexStreamEmitter{b: b, msgPrefix: prefix, modelFn: modelFn}
}

func (s *codexStreamEmitter) currentMsgID() string {
	return s.msgPrefix + "-" + itoa(s.msgSeq)
}

func (s *codexStreamEmitter) ensureStarted() {
	if s.started {
		return
	}
	s.started = true
	s.blockIndex = 0
	model := ""
	if s.modelFn != nil {
		model = s.modelFn()
	}
	s.b.emitBus(bridgeproto.Header{}, bridgeproto.MessageStartBody{
		MessageID: s.currentMsgID(),
		Model:     model,
		Role:      "assistant",
	})
}

func (s *codexStreamEmitter) WriteDelta(kind, delta string) {
	if delta == "" {
		return
	}
	s.ensureStarted()
	if s.openKind != "" && s.openKind != kind {
		s.CloseOpenBlock()
	}
	s.openKind = kind
	s.accum.WriteString(delta)
	s.b.emitBus(bridgeproto.Header{}, bridgeproto.ContentDeltaBody{
		MessageID:  s.currentMsgID(),
		BlockIndex: s.blockIndex,
		BlockKind:  kind,
		Delta:      delta,
	})
}

func (s *codexStreamEmitter) CloseOpenBlock() {
	if s.openKind == "" {
		return
	}
	s.b.emitBus(bridgeproto.Header{}, bridgeproto.ContentBlockStopBody{
		MessageID:  s.currentMsgID(),
		BlockIndex: s.blockIndex,
		BlockKind:  s.openKind,
		Text:       s.accum.String(),
	})
	s.openKind = ""
	s.accum.Reset()
	s.blockIndex++
}

func (s *codexStreamEmitter) AdvanceMsg() {
	s.CloseOpenBlock()
	if s.started {
		s.msgSeq++
		s.started = false
		s.blockIndex = 0
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

type codexPromptEntry struct {
	ReqID    string
	WireLine json.RawMessage
	Data     pendingPrompt
}

type codexPromptStore struct {
	items []codexPromptEntry
}

func (s *codexPromptStore) Pending() []codexPromptEntry { return slices.Clone(s.items) }

func (s *codexPromptStore) Register(reqID string, wire json.RawMessage, data pendingPrompt) {
	p := codexPromptEntry{ReqID: reqID, WireLine: wire, Data: data}
	if i := slices.IndexFunc(s.items, func(old codexPromptEntry) bool { return old.ReqID == reqID }); i >= 0 {
		s.items[i] = p
		return
	}
	s.items = append(s.items, p)
}

func (s *codexPromptStore) Take(reqID string) (codexPromptEntry, bool) {
	i := slices.IndexFunc(s.items, func(p codexPromptEntry) bool { return p.ReqID == reqID })
	if i < 0 {
		return codexPromptEntry{}, false
	}
	p := s.items[i]
	s.items = slices.Delete(s.items, i, i+1)
	return p, true
}

func (s *codexPromptStore) TakeWhere(pred func(pendingPrompt) bool) []codexPromptEntry {
	var kept, removed []codexPromptEntry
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

func (s *codexPromptStore) DrainAll() []codexPromptEntry {
	if len(s.items) == 0 {
		return nil
	}
	all := s.items
	s.items = nil
	return all
}

func (s *codexPromptStore) Snapshot() []json.RawMessage {
	out := make([]json.RawMessage, 0, len(s.items))
	for _, p := range s.items {
		if len(p.WireLine) > 0 {
			out = append(out, p.WireLine)
		}
	}
	return out
}

func (b *bridge) cancelQueueItem(uuid string) {
	b.queue.Cancel(uuid, func(any) {
		b.emitCommandLifecycle(uuid, bridgeproto.LifecycleCancelled)
	})
}

func (b *bridge) replaceQueueWithClear(clearItem queuedPrompt) {
	b.queue.ReplaceWithClear(clearItem, func(ev any) {
		if m, ok := ev.(map[string]any); ok {
			if id, _ := m["command_uuid"].(string); id != "" {
				b.emitCommandLifecycle(id, bridgeproto.LifecycleCancelled)
			}
		}
	})
}

func (b *bridge) cancelAllQueue() {
	b.queue.CancelAll(func(ev any) {
		if m, ok := ev.(map[string]any); ok {
			if id, _ := m["command_uuid"].(string); id != "" {
				b.emitCommandLifecycle(id, bridgeproto.LifecycleCancelled)
			}
		}
	})
}
