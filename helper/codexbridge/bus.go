package codexbridge

import (
	"cmp"
	"encoding/json"
	"io"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

func (b *bridge) initBus(stdout io.Writer) {
	b.bus.Init(bridgeproto.HarnessCodex, &b.Runtime, stdout)
}

func (b *bridge) emitBus(hdr bridgeproto.Header, body bridgeproto.Body) {
	b.bus.Emit(hdr, body)
}

func (b *bridge) encodeBusFrame(hdr bridgeproto.Header, body bridgeproto.Body) json.RawMessage {
	return b.bus.EncodeFrame(hdr, body)
}

func (b *bridge) emitCommandLifecycle(uuid, state string) {
	b.bus.EmitCommandLifecycle(uuid, state)
}

func (b *bridge) emitPromptCancel(reqID, reason, agentID string) {
	b.bus.EmitPromptCancel(reqID, reason, agentID)
}

func (b *bridge) replyControlSuccess(reqID string, result any) {
	b.bus.ReplyControlSuccess(reqID, result)
}

func (b *bridge) replyControlError(reqID, errMsg string) {
	b.bus.ReplyControlError(reqID, errMsg)
}

func (b *bridge) replyInitializeSuccess(reqID string, res bridgeproto.InitializeResult, pending []json.RawMessage) {
	b.bus.ReplyInitializeSuccess(reqID, res, pending)
}

func (b *bridge) replyContextUsage(reqID, model string, windowSize, contextTokens int64) {
	b.bus.ReplyContextUsage(reqID, model, windowSize, contextTokens)
}

func (b *bridge) replyTaskOutput(reqID, text string, total int64, truncated bool) {
	b.bus.ReplyTaskOutput(reqID, text, total, truncated)
}

func (b *bridge) handleContextNote(uuid string, shouldQuery *bool, text string) bool {
	return b.bus.HandleContextNote(uuid, shouldQuery, text)
}

func (b *bridge) readBusStdin(stdin io.Reader) {
	b.bus.ReadStdin(stdin, b.handleInboundBusLine)
}

func (b *bridge) handleInboundBusLine(line []byte) {
	b.bus.DispatchInbound(line, bridgekit.InboundHandlers{
		OnControlRequest:      b.handleControlRequest,
		OnPermissionResponse:  b.handlePermissionResponse,
		OnElicitationResponse: b.handleElicitationResponse,
		OnBashCommand: func(m bridgeproto.BashCommandBody) {
			b.emitCommandLifecycle(m.CommandUUID, bridgeproto.LifecycleStarted)
			cwd := cmp.Or(m.Cwd, b.opts.Cwd)
			go b.runLocalBash(cwd, m.CommandUUID, m.Command)
		},
		OnUserPrompt: b.handleUserPrompt,
	})
}

func (b *bridge) runLocalBash(cwd, uuid, command string) {
	b.bus.RunLocalBash(cwd, uuid, command)
}

func toBridgeTiming(st *usage.StepTiming) *bridgeproto.StepTiming {
	if st == nil {
		return nil
	}
	return bridgekit.ToBridgeTiming(*st)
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

func (b *bridge) cancelQueueItem(uuid string) {
	bridgekit.CancelQueueItem(&b.queue, &b.bus, uuid)
}

func (b *bridge) replaceQueueWithClear(clearItem queuedPrompt) {
	bridgekit.ReplaceQueueWithClear(&b.queue, &b.bus, clearItem)
}

func (b *bridge) cancelAllQueue() {
	bridgekit.CancelAllQueue(&b.queue, &b.bus)
}
