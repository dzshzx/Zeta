package agybridge

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

func (b *bridge) handleUserPrompt(m bridgeproto.UserPromptBody) {
	var texts []string
	for _, blk := range m.Blocks {
		if blk.Type == "text" {
			texts = append(texts, blk.Text)
		}
	}
	text := strings.Join(texts, "\n")
	if b.handleContextNote(m.CommandUUID, m.ShouldQuery, text) {
		return
	}
	if m.IsClear || (strings.TrimSpace(text) == "/clear" && len(m.Blocks) <= 1) {
		b.enqueueClear(m.CommandUUID)
		return
	}
	q := queuedPrompt{
		PromptMeta: bridgekit.PromptMeta{UUID: m.CommandUUID, WaitCh: b.ConfigBarrier()},
		blocks:     slices.Clone(m.Blocks),
		text:       text,
		notes:      b.TakeContextNotes(),
	}
	b.enqueuePrompt(q)
}

func (b *bridge) enqueuePrompt(q queuedPrompt) {
	if b.curStream != nil && b.curStream.outOfTurn {
		b.cancelPendingPromptsFor(false, cancelReasonNewMessage)
		b.finishOutOfTurnLocked(bridgeproto.StopReasonEndTurn)
	}
	if b.canPreemptActiveTurn() {
		b.startPreemptingTurnLocked(q)
		return
	}
	if b.canStepInjectLocked() {
		b.startStepInjectTurnLocked(q)
		return
	}
	b.queue.Push(q)
	b.scheduleNextLocked()
}

func (b *bridge) canStepInjectLocked() bool {
	if b.activeTurn == nil || b.activeTurn.q.Clear || b.activeTurn.finished || b.activeTurn.interrupted {
		return false
	}
	if b.SessionID() == "" || b.queue.HasClear() {
		return false
	}
	if b.preemptedTurn != nil || b.pendingTurn != nil {
		return false
	}
	ts := b.curStream
	return ts != nil && !ts.outOfTurn && ts == b.activeTurn.stream
}

func (b *bridge) startStepInjectTurnLocked(q queuedPrompt) {
	prev := b.activeTurn
	prev.steered = true
	t := &turnState{
		seq:    prev.seq,
		q:      q,
		stream: prev.stream,
		start:  prev.start,
		sid:    b.SessionID(),
	}
	b.activeTurn = t
	b.inFlightTurns++
	b.pendingStepSteers = append(b.pendingStepSteers, q)
	go b.runConcurrentPromptTurn(t)
}

func (b *bridge) flushPendingStepSteersLocked() {
	if len(b.pendingStepSteers) == 0 || b.curStream == nil {
		return
	}
	b.curStream.CloseOpenBlock()
	b.curStream.AdvanceMsg()
	b.curStream.lastMessageID = ""
	for _, q := range b.pendingStepSteers {
		b.emitCommandLifecycle(q.UUID, bridgeproto.LifecycleStarted)
	}
	b.pendingStepSteers = nil
	b.stepInjectHandedOff = false
}

func (b *bridge) cancelPendingStepSteersLocked() {
	for _, q := range b.pendingStepSteers {
		b.emitCommandLifecycle(q.UUID, bridgeproto.LifecycleCancelled)
	}
	b.pendingStepSteers = nil
	b.stepInjectHandedOff = false
}

func (b *bridge) enqueueClear(uuid string) {
	b.replaceQueueWithClear(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier(), Clear: true}})
	b.cancelPendingStepSteersLocked()
	if b.activeTurn != nil {
		b.activeTurn.interrupted = true
	}
	wasOutOfTurn := b.curStream != nil && b.curStream.outOfTurn
	if wasOutOfTurn {
		b.finishOutOfTurnLocked(bridgeproto.StopReasonCancelled)
	}
	if b.activeTurn == nil && b.inFlightTurns == 0 {
		if wasOutOfTurn && b.SessionID() != "" {
			sid := b.SessionID()
			go func() { _ = b.acp.Notify("session/cancel", map[string]any{"sessionId": sid}) }()
		}
		b.scheduleNextLocked()
		return
	}
	b.cancelPendingPrompts(true)
	if sid := b.SessionID(); sid != "" {
		go func() {
			_ = b.acp.Notify("session/cancel", map[string]any{"sessionId": sid})
		}()
	}
}

func (b *bridge) scheduleNextLocked() {
	if b.activeTurn != nil || b.inFlightTurns > 0 {
		return
	}
	q, ok := b.queue.Pop()
	if !ok {
		return
	}
	b.stepInjectHandedOff = false
	if q.Clear {
		b.turnSeq = 0
		t := &turnState{q: q, start: b.Now()}
		b.activeTurn = t
		b.inFlightTurns++
		go b.runClearTurn(t)
		return
	}
	b.turnSeq++
	t := &turnState{seq: b.turnSeq, q: q, stream: b.newTurnStream(), start: b.Now()}
	b.activeTurn = t
	b.inFlightTurns++
	go b.runPromptTurn(t)
}

func (b *bridge) startPreemptingTurnLocked(q queuedPrompt) {
	b.preemptedTurn = b.activeTurn
	b.turnSeq++
	t := &turnState{
		seq:    b.turnSeq,
		q:      q,
		stream: b.newTurnStream(),
		start:  b.Now(),
		sid:    b.SessionID(),
	}
	b.activeTurn = t
	b.pendingTurn = t
	b.inFlightTurns++
	go b.runConcurrentPromptTurn(t)
}

func (b *bridge) releaseTurnLocked(t *turnState) {
	if t.released {
		return
	}
	t.released = true
	b.inFlightTurns--
	if b.activeTurn == t {
		b.activeTurn = nil
	}
	if b.onTurnReleased != nil {
		b.onTurnReleased(t)
	}
	b.scheduleNextLocked()
}

func (b *bridge) runClearTurn(t *turnState) {
	defer func() {
		b.PostToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if !b.WaitBarrier(t.q.WaitCh, b.acpDone()) {
		return
	}
	b.runClear(t.q.UUID)
}

func (b *bridge) runPromptTurn(t *turnState) {
	defer func() {
		b.PostToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if t.q.UUID != "" {
		if !b.RunOnLoop(func() {
			b.emitCommandLifecycle(t.q.UUID, bridgeproto.LifecycleStarted)
		}) {
			return
		}
	}
	if !b.WaitBarrier(t.q.WaitCh, b.acpDone()) {
		return
	}
	if err := b.ensureSession(); err != nil {
		b.PostToLoop(func() {
			b.emitBus(bridgeproto.Header{}, bridgeproto.TurnResultBody{
				Outcome:      bridgeproto.OutcomeFailed,
				IsError:      true,
				ErrorMessage: err.Error(),
			})
		})
		return
	}

	var (
		sid       string
		cancelled bool
	)
	if !b.RunOnLoop(func() {
		b.prompted = true
		sid = b.SessionID()
		t.sid = sid
		b.beginTurnToolMedia()
		model := b.currentModel
		b.emitSystemInitLocked(sid, model)
		if b.queue.HasClear() || t.interrupted {
			t.finished = true
			b.emitPromptResult(sid, acpPromptResult{StopReason: bridgeproto.StopReasonCancelled}, b.Now().Sub(t.start).Milliseconds())
			cancelled = true
			return
		}
		b.curStream = t.stream
		if !isCompactPrompt(t.q.text) {
			t.stream.timing.MarkRequestStart(b.Now().UnixMilli())
		}
	}) || cancelled {
		return
	}

	blocks := prependPromptContext(toACPPromptBlocks(t.q.blocks), t.q.notes)
	b.callPrompt(t, map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})
}

func (b *bridge) runConcurrentPromptTurn(t *turnState) {
	defer func() {
		b.PostToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if !b.WaitBarrier(t.q.WaitCh, b.acpDone()) {
		return
	}
	var (
		sid       string
		cancelled bool
	)
	if !b.RunOnLoop(func() {
		b.prompted = true
		sid = b.SessionID()
		t.sid = sid
		if b.queue.HasClear() || t.interrupted {
			cancelled = true
		} else if b.pendingTurn == t && !isCompactPrompt(t.q.text) {
			t.stream.timing.MarkRequestStart(b.Now().UnixMilli())
		}
	}) {
		return
	}
	if cancelled {
		settled := make(chan promptSettlement, 1)
		b.postPromptSettle(t, json.RawMessage(`{"stopReason":"cancelled"}`), nil, settled)
		b.completePromptTurn(t, settled)
		return
	}
	blocks := prependPromptContext(toACPPromptBlocks(t.q.blocks), t.q.notes)
	b.callPrompt(t, map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})
}

func (b *bridge) callPrompt(t *turnState, params map[string]any) {
	settled := make(chan promptSettlement, 1)
	_, _ = b.acp.CallOrdered("session/prompt", params, func(raw json.RawMessage, err error) {
		b.postPromptSettle(t, raw, err, settled)
	})
	b.completePromptTurn(t, settled)
}

func (b *bridge) postPromptSettle(t *turnState, resRaw json.RawMessage, err error, settled chan<- promptSettlement) {
	if !b.PostToLoop(func() { settled <- b.settlePromptReplyLocked(t, promptResultOf(resRaw, err), err) }) {
		close(settled)
	}
}

func promptResultOf(resRaw json.RawMessage, err error) acpPromptResult {
	var pr acpPromptResult
	if err == nil {
		_ = json.Unmarshal(resRaw, &pr)
	}
	return pr
}

type promptSettlement struct {
	pr               acpPromptResult
	err              error
	finished         bool
	forkMsgID        string
	canDiskFallback  bool
	prevReportedStep int
}

func (b *bridge) completePromptTurn(t *turnState, settled <-chan promptSettlement) {
	if b.afterPromptReply != nil {
		b.afterPromptReply(t)
	}
	st, ok := <-settled
	if !ok || st.finished {
		return
	}
	pr, err := st.pr, st.err
	if err != nil {
		b.reconcileActiveTasksAfterTurn("", err)
		b.RunOnLoop(func() {
			b.emitTurnErrorAndFinishLocked(t, err)
		})
		return
	}

	if pr.StopReason != "cancelled" {
		b.discoverBackgroundCommandsWithPoll(false)
	}
	b.reconcileActiveTasksAfterTurn(pr.StopReason, nil)
	forkMsgID := st.forkMsgID
	if st.canDiskFallback {
		if maxStep := agystore.MaxTranscriptStepIndex(b.agyDir, t.sid); maxStep > st.prevReportedStep {
			forkMsgID = agystore.FormatStepID(maxStep)
		}
	}
	b.RunOnLoop(func() {
		b.emitTurnSuccessAndFinishLocked(t, pr, forkMsgID)
	})
}

func (b *bridge) settlePromptReplyLocked(t *turnState, pr acpPromptResult, err error) promptSettlement {
	if t.steered {
		t.finished = true
		b.accumulateUsageLocked(pr)
		if err == nil && pr.StopReason != "cancelled" && !t.interrupted && (b.activeTurn == nil || !b.activeTurn.interrupted) && len(b.pendingStepSteers) > 0 {
			b.stepInjectHandedOff = true
			if b.curStream != nil && (!b.curStream.hasRunningTool() || b.curStream.waitingAfterText) {
				b.flushPendingStepSteersLocked()
			}
		}
		b.releaseTurnLocked(t)
		return promptSettlement{finished: true}
	}
	if t.finished {
		b.accumulateUsageLocked(pr)
		b.releaseTurnLocked(t)
		return promptSettlement{finished: true}
	}
	if b.pendingTurn == t {
		b.forceFinishPreemptedLocked()
		b.activatePendingTurnLocked()
	}
	if t.interrupted || err != nil || pr.StopReason == "cancelled" || pr.StopReason == bridgeproto.StopReasonRefusal {
		b.cancelPendingStepSteersLocked()
	} else if len(b.pendingStepSteers) > 0 {
		b.flushPendingStepSteersLocked()
	}
	t.stream.CloseOpenBlock()
	st := promptSettlement{pr: pr, err: err, forkMsgID: t.stream.lastMessageID, prevReportedStep: b.lastReportedStep}
	st.canDiskFallback = st.forkMsgID == "" && t.sid != "" && err == nil && pr.StopReason != "cancelled" && b.pendingTurn == nil && b.preemptedTurn == nil
	if b.curStream == t.stream {
		if err == nil && pr.StopReason != "cancelled" {
			b.deferPendingCommandsLocked(t.stream)
		}
		b.curStream = nil
	}
	cancelAll := err != nil || pr.StopReason == "cancelled"
	b.cancelPendingPrompts(cancelAll)
	return st
}

func (b *bridge) emitTurnErrorAndFinishLocked(t *turnState, err error) {
	if !t.finished {
		t.finished = true
		b.media.stopWaiting()
		b.emitBus(bridgeproto.Header{SessionID: t.sid}, bridgeproto.TurnResultBody{
			Outcome:      bridgeproto.OutcomeFailed,
			IsError:      true,
			ErrorMessage: err.Error(),
		})
	}
	b.finishPreemptionHandoffLocked(t)
	b.releaseTurnLocked(t)
}

func (b *bridge) emitTurnSuccessAndFinishLocked(t *turnState, pr acpPromptResult, forkMsgID string) {
	if !t.finished {
		t.finished = true
		if isCompactPrompt(t.q.text) && pr.StopReason != "cancelled" {
			b.emitBus(bridgeproto.Header{SessionID: t.sid}, bridgeproto.CompactBoundaryBody{
				Trigger: "manual",
			})
		}
		b.emitPromptResultWithTiming(t.sid, pr, max(int64(0), b.Now().Sub(t.start).Milliseconds()), forkMsgID, t.stream)
	}
	b.finishPreemptionHandoffLocked(t)
	b.releaseTurnLocked(t)
}

func (b *bridge) finishPreemptionHandoffLocked(t *turnState) {
	if b.preemptedTurn != t {
		return
	}
	b.preemptedTurn = nil
	if b.pendingTurn != nil {
		b.activatePendingTurnLocked()
	}
}

func (b *bridge) forceFinishPreemptedLocked() {
	prev := b.preemptedTurn
	if prev == nil {
		return
	}
	b.preemptedTurn = nil
	if prev.finished {
		return
	}
	prev.finished = true
	prev.stream.CloseOpenBlock()
	if b.curStream == prev.stream {
		b.deferPendingCommandsLocked(prev.stream)
		b.curStream = nil
		b.discoverBackgroundCommandsOnLoop()
	}
	b.cancelPendingPrompts(false)
	b.emitPromptResultWithTiming(prev.sid, acpPromptResult{StopReason: bridgeproto.StopReasonEndTurn}, max(int64(0), b.Now().Sub(prev.start).Milliseconds()), prev.stream.lastMessageID, nil)
}

func (b *bridge) activatePendingTurnLocked() {
	next := b.pendingTurn
	if next == nil {
		return
	}
	b.pendingTurn = nil
	b.emitCommandLifecycle(next.q.UUID, bridgeproto.LifecycleStarted)
	b.emitSystemInitLocked(cmp.Or(next.sid, b.SessionID()), b.currentModel)
	b.curStream = next.stream
	updates := b.pendingUpdates
	b.pendingUpdates = nil
	for _, raw := range updates {
		b.handleACPNotify("session/update", raw)
	}
}

func isCompactPrompt(text string) bool {
	trimmed := strings.TrimSpace(text)
	return trimmed == "/compact" || strings.HasPrefix(trimmed, "/compact ")
}

const (
	maxACPImageBytes      = 20 << 20
	maxACPTotalMediaBytes = 30 << 20
)

func toACPPromptBlocks(blocks []bridgeproto.ContentBlock) []map[string]any {
	out := make([]map[string]any, 0, len(blocks))
	var totalMediaBytes int64
	for _, blk := range blocks {
		switch blk.Type {
		case "text":
			out = append(out, map[string]any{"type": "text", "text": blk.Text})
		case "image":
			if blk.Data != "" {
				est := int64(base64.StdEncoding.DecodedLen(len(blk.Data)))
				if est > maxACPImageBytes || totalMediaBytes+est > maxACPTotalMediaBytes {
					continue
				}
				totalMediaBytes += est
				out = append(out, map[string]any{"type": "image", "mimeType": cmp.Or(blk.MediaType, "image/png"), "data": blk.Data})
				continue
			}
			if blk.Ref == "" {
				continue
			}
			fi, err := os.Stat(blk.Ref)
			if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > maxACPImageBytes || totalMediaBytes+fi.Size() > maxACPTotalMediaBytes {
				continue
			}
			raw, err := os.ReadFile(blk.Ref)
			if err != nil || len(raw) == 0 || int64(len(raw)) > maxACPImageBytes || totalMediaBytes+int64(len(raw)) > maxACPTotalMediaBytes {
				continue
			}
			totalMediaBytes += int64(len(raw))
			mime := cmp.Or(blk.MediaType, sessionproto.ImageMimeByExt(blk.Ref), "image/png")
			out = append(out, map[string]any{
				"type":     "image",
				"mimeType": mime,
				"data":     base64.StdEncoding.EncodeToString(raw),
			})
		}
	}
	return out
}

func prependPromptContext(blocks []map[string]any, notes []string) []map[string]any {
	if len(notes) == 0 {
		return blocks
	}
	extra := make([]map[string]any, 0, len(notes))
	for _, n := range notes {
		extra = append(extra, map[string]any{"type": "text", "text": n})
	}
	return append(extra, blocks...)
}

func (b *bridge) accumulateUsageLocked(pr acpPromptResult) (inTok, outTok, thoughtTok, cacheRead, cacheWrite int64) {
	if pr.Usage == nil {
		return 0, 0, 0, 0, 0
	}
	inTok, outTok, cacheRead, cacheWrite = agystore.NormalizeUsage(
		pr.Usage.InputTokens, pr.Usage.OutputTokens, pr.Usage.CachedReadTokens, pr.Usage.CachedWriteTokens, pr.Usage.ThoughtTokens,
	)
	thoughtTok = pr.Usage.ThoughtTokens
	b.cumInput += inTok
	b.cumOutput += outTok
	b.cumThought += thoughtTok
	b.cumCacheRead += cacheRead
	b.cumCacheWrite += cacheWrite
	return inTok, outTok, thoughtTok, cacheRead, cacheWrite
}

func (b *bridge) emitPromptResult(sid string, pr acpPromptResult, durationMs int64) {
	b.emitPromptResultWithTiming(sid, pr, durationMs, "", nil)
}

func (b *bridge) emitPromptResultWithTiming(sid string, pr acpPromptResult, durationMs int64, forkMsgID string, ts *turnStream) {
	if n, ok := agystore.ParseStepID(forkMsgID); ok && n > b.lastReportedStep {
		b.lastReportedStep = n
	}
	b.settleToolMedia()
	b.settleSwarmOutputs()
	model := cmp.Or(b.currentModel, "agy")
	win := b.contextWindow()
	inTok, outTok, thoughtTok, cacheRead, cacheWrite := b.accumulateUsageLocked(pr)
	cumIn, cumOut, cumThought, cumCache, cumWrite := b.cumInput, b.cumOutput, b.cumThought, b.cumCacheRead, b.cumCacheWrite
	used := b.contextTokens

	var remTiming usage.StepTiming
	if ts != nil && pr.Usage != nil {
		remTiming = ts.timing.settleOutput(b.Now().UnixMilli(), outTok)
	}

	outcome := bridgeproto.OutcomeCompleted
	isErr := false
	switch pr.StopReason {
	case bridgeproto.StopReasonMaxTokens:
		outcome = bridgeproto.OutcomeMaxTokens
	case bridgeproto.StopReasonRefusal:
		outcome = bridgeproto.OutcomeRefusal
		isErr = true
	case bridgeproto.StopReasonCancelled:
		outcome = bridgeproto.OutcomeCancelled
	}

	res := bridgeproto.TurnResultBody{
		Outcome:       outcome,
		StopReason:    pr.StopReason,
		IsError:       isErr,
		DurationMs:    durationMs,
		Effort:        b.currentEffort,
		Timing:        toBridgeTiming(remTiming),
		ForkMessageID: forkMsgID,
	}
	if pr.Usage != nil {
		res.Usage = &bridgeproto.TokenUsage{
			InputTokens:           inTok,
			OutputTokens:          outTok,
			ThoughtTokens:         thoughtTok,
			CacheReadTokens:       cacheRead,
			CacheWriteTokens:      cacheWrite,
			OutputIncludesThought: true,
		}
		if used > 0 {
			b.emitBus(bridgeproto.Header{SessionID: sid}, bridgeproto.UsageUpdateBody{
				ContextUsed:   used,
				ContextWindow: win,
				Model:         model,
				Effort:        b.currentEffort,
			})
		}
		res.ModelUsage = map[string]bridgeproto.ModelUsageEntry{
			model: {
				InputTokens:           cumIn,
				OutputTokens:          cumOut,
				ThoughtTokens:         cumThought,
				CacheReadTokens:       cumCache,
				CacheWriteTokens:      cumWrite,
				ContextWindow:         win,
				OutputIncludesThought: true,
			},
		}
	}
	b.emitBus(bridgeproto.Header{SessionID: sid}, res)
}

func (b *bridge) runClear(uuid string) {
	var model, oldSID string
	if !b.RunOnLoop(func() {
		b.stopOutOfTurnTimerLocked()
		b.stopAllActiveTasks()
		oldSID = b.SessionID()
		model = b.currentModel
		effort := b.currentEffort
		effortOverridden := b.effortOverridden
		b.opts.Resume = ""
		b.opts.ForkSession = false
		b.opts.ForkMessageID = ""
		b.opts.Model = model
		if effortOverridden {
			b.opts.Effort = effort
		} else {
			b.opts.Effort = ""
		}
		b.effortOverridden = false
		b.windowSize = 0
		b.contextTokens = 0
		b.cumInput, b.cumOutput, b.cumThought, b.cumCacheRead, b.cumCacheWrite = 0, 0, 0, 0, 0
		b.ResetContextNotes()
		b.subagentTask = nil
		b.subagentLabels = nil
		b.knownSubagents = nil
		b.claimedSubagents = nil
		b.unresolvedSubagents = nil
		b.unresolvedCommands = nil
		b.invalidateBgDiscoverLocked()
		b.subTools = nil
		b.pendingStepSteers = nil
		b.stepInjectHandedOff = false
		b.lastReportedStep = -1
		b.turnSeq = 0
		if b.swarmReader != nil && oldSID != "" {
			b.swarmReader.Forget(b.agyDir, oldSID)
		}
	}) {
		return
	}

	b.cleanupSession(true)
	if !b.RunOnLoop(func() {
		b.resumed = false
		b.prompted = false
		b.title = ""
		b.userRenamed = false
		b.emitCommandLifecycle(uuid, bridgeproto.LifecycleStarted)
	}) {
		return
	}
	if err := b.ensureSession(); err != nil {
		b.PostToLoop(func() {
			b.emitBus(bridgeproto.Header{}, bridgeproto.TurnResultBody{
				Outcome:      bridgeproto.OutcomeFailed,
				IsError:      true,
				ErrorMessage: err.Error(),
			})
		})
		return
	}
	b.RunOnLoop(func() {
		newID := b.SessionID()
		curModel := cmp.Or(b.currentModel, model)
		b.emitBus(bridgeproto.Header{SessionID: newID}, bridgeproto.ConversationResetBody{
			NewSessionID:      newID,
			PreviousSessionID: oldSID,
		})
		b.emitSystemInitLocked(newID, curModel)
		b.emitBus(bridgeproto.Header{SessionID: newID}, bridgeproto.TurnResultBody{
			Outcome: bridgeproto.OutcomeCompleted,
		})
	})
}

func (b *bridge) emitSystemInitLocked(sid, model string) {
	b.emitBus(bridgeproto.Header{SessionID: sid}, bridgeproto.SessionInitBody{
		SessionID:     sid,
		Model:         model,
		Effort:        b.currentEffort,
		Mode:          b.currentModeState(),
		ConfigOptions: slices.Clone(b.configOptions),
		Models:        slices.Clone(b.models),
		Commands:      slices.Clone(b.commands),
		Capabilities:  slices.Clone(bridgeCapabilities),
		TierName:      b.tierName,
	})
}
