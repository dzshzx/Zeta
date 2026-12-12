package agybridge

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

func (b *bridge) handleUserMessage(uuid string, shouldQuery *bool, rawContent json.RawMessage) {
	blocks, text := bridgekit.ParseInboundUserContent(rawContent)
	if b.HandleContextNote(uuid, shouldQuery, text) {
		return
	}
	if strings.TrimSpace(text) == "/clear" && len(blocks) <= 1 {
		b.enqueueClear(uuid)
		return
	}
	q := queuedPrompt{
		PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier()},
		blocks:     blocks,
		text:       text,
		notes:      b.TakeContextNotes(),
	}
	b.enqueuePrompt(q)
}

func (b *bridge) enqueuePrompt(q queuedPrompt) {
	if b.curStream != nil && b.curStream.outOfTurn {
		// 协调者自己醒来输出时用户发了新消息：新消息抢占这段输出，当时挂着的确认随之撤回，告诉界面是因为新消息
		b.cancelPendingPromptsFor(false, cancelReasonNewMessage)
		b.finishOutOfTurnLocked("end_turn")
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

// canStepInjectLocked 判断当前是否可以将新消息并发注入正在进行中的轮次（单步插话）：
// 要求已有活跃非 /clear、未结束且未被打断的轮次，会话已就绪、未排队 /clear、且不在 swarm 抢占交接期间。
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

// startStepInjectTurnLocked 将当前活跃轮次的归属交棒给单步插话 prompt：
// 立即并发发出 session/prompt 以便 agy acp 在当前步骤完成时接管，共享同一条 turnStream 以承接进行中的工具结果；
// 此时暂不发出 command_lifecycle/started，先记入 pendingStepSteers，等当前步骤完成后再推进消息号并对外宣布开始。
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

// flushPendingStepSteersLocked 在步骤完成边界将尚未宣布开始的单步插话冲刷出去：
// 先关闭开放块并推进消息号，再按到达顺序发出 command_lifecycle/started，使插话严格落在上一步结果与下一步输出之间。
func (b *bridge) flushPendingStepSteersLocked() {
	if len(b.pendingStepSteers) == 0 || b.curStream == nil {
		return
	}
	b.curStream.CloseOpenBlock()
	b.curStream.AdvanceMsg()
	// 插话之后的输出才属于整轮结束时挂锚点的那条用户消息，交棒前的消息号不能沿用
	b.curStream.lastMessageID = ""
	for _, q := range b.pendingStepSteers {
		if q.UUID != "" {
			b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": q.UUID, "state": "started"})
		}
	}
	b.pendingStepSteers = nil
	b.stepInjectHandedOff = false
}

func (b *bridge) cancelPendingStepSteersLocked() {
	for _, q := range b.pendingStepSteers {
		if q.UUID != "" {
			b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": q.UUID, "state": "cancelled"})
		}
	}
	b.pendingStepSteers = nil
	b.stepInjectHandedOff = false
}

func (b *bridge) enqueueClear(uuid string) {
	b.queue.ReplaceWithClear(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier(), Clear: true}}, b.Emit)
	b.cancelPendingStepSteersLocked()
	if b.activeTurn != nil {
		b.activeTurn.interrupted = true
	}
	wasOutOfTurn := b.curStream != nil && b.curStream.outOfTurn
	if wasOutOfTurn {
		b.finishOutOfTurnLocked("cancelled")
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
			b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": t.q.UUID, "state": "started"})
		}) {
			return
		}
	}
	if !b.WaitBarrier(t.q.WaitCh, b.acpDone()) {
		return
	}
	if err := b.ensureSession(); err != nil {
		b.PostToLoop(func() {
			b.Emit(map[string]any{
				"type":     "result",
				"subtype":  "error_during_execution",
				"is_error": true,
				"result":   err.Error(),
			})
		})
		return
	}

	var (
		sid       string
		sysPrompt string
		cancelled bool
	)
	if !b.RunOnLoop(func() {
		b.prompted = true
		sid = b.SessionID()
		t.sid = sid
		b.beginTurnToolMedia()
		model := b.currentModel
		sysPrompt = strings.TrimSpace(b.opts.SystemPrompt)
		if t.seq > 1 || b.supportsAppendSystemPrompt {
			sysPrompt = ""
		}
		b.emitSystemInitLocked(sid, model)
		if b.queue.HasClear() || t.interrupted {
			t.finished = true
			b.emitPromptResult(sid, acpPromptResult{StopReason: "cancelled"}, b.Now().Sub(t.start).Milliseconds())
			cancelled = true
			return
		}
		b.curStream = t.stream
	}) || cancelled {
		return
	}

	blocks := prependPromptContext(toACPPromptBlocks(t.q.blocks), t.q.notes, sysPrompt)
	b.savePromptImages(sid, t.q.blocks)
	b.callPrompt(t, map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})
}

// runConcurrentPromptTurn 并发发出新的 session/prompt（用于运行中单步插话交棒或 swarm 等待期间抢占前轮）。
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
	blocks := prependPromptContext(toACPPromptBlocks(t.q.blocks), t.q.notes, "")
	b.savePromptImages(sid, t.q.blocks)
	b.callPrompt(t, map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})
}

// callPrompt 发出 session/prompt 并收尾本轮。应答由读 agy 输出的协程按到达顺序投进事件循环先行结算，
// 与它前后的 session/update 通知保持子进程原本的次序；等在 Call 上的协程醒得早晚不再影响交棒与插话宣布的先后。
func (b *bridge) callPrompt(t *turnState, params map[string]any) {
	settled := make(chan promptSettlement, 1)
	// 应答与错误只经 onReply 进结算，调用协程从 settled 取，免得两条路各拿一份
	_, _ = b.acp.CallOrdered("session/prompt", params, func(raw json.RawMessage, err error) {
		b.postPromptSettle(t, raw, err, settled)
	})
	b.completePromptTurn(t, settled)
}

// postPromptSettle 把应答的结算投进事件循环，结算结果写入 settled；队列已关闭时关闭 settled。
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

// promptSettlement 是事件循环结算 session/prompt 应答的结果，交给调用协程收尾。
type promptSettlement struct {
	pr               acpPromptResult
	err              error  // 应答出错（含进程退出、发送失败、超时）
	finished         bool   // 本轮已收尾，调用协程无需再发 result
	forkMsgID        string // 本轮最后一条消息号，作为逐轮分叉锚点
	canDiskFallback  bool   // 没拿到消息号时，可按磁盘记录里新增的最大步号补锚点
	prevReportedStep int
}

// completePromptTurn 在调用协程上等事件循环结算完应答，再做需要离开事件循环的收尾（核对子代理任务、补分叉锚点、发出整轮 result）。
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

// settlePromptReplyLocked 在事件循环上结算 session/prompt 应答：关闭本轮的流（仅在 curStream 仍指向本轮时置 nil，
// 绝不误关新轮的流）、冲刷或取消待宣布的插话，并取出分叉锚点。finished 为真表示本轮已收尾，调用协程无需再发 result。
func (b *bridge) settlePromptReplyLocked(t *turnState, pr acpPromptResult, err error) promptSettlement {
	if t.steered {
		// 本 prompt 已将活跃轮次交棒给后续单步插话：只累计用量并释放占位，
		// 不关闭共享流、不取消进行中的权限确认、也不提前发出整轮 result；
		// 若为正常交棒且未被打断，标记已交棒并在当前无运行中工具时立即冲刷待宣布的插话。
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
		// 防御性兜底：若新轮早于被抢占的前轮返回，先收尾前轮再激活本轮。
		b.forceFinishPreemptedLocked()
		b.activatePendingTurnLocked()
	}
	if t.interrupted || err != nil || pr.StopReason == "cancelled" {
		b.cancelPendingStepSteersLocked()
	} else if len(b.pendingStepSteers) > 0 {
		b.flushPendingStepSteersLocked()
	}
	t.stream.CloseOpenBlock()
	st := promptSettlement{pr: pr, err: err, forkMsgID: t.stream.lastMessageID, prevReportedStep: b.lastReportedStep}
	st.canDiskFallback = st.forkMsgID == "" && t.sid != "" && err == nil && pr.StopReason != "cancelled" && b.pendingTurn == nil && b.preemptedTurn == nil
	if b.curStream == t.stream {
		b.curStream = nil
	}
	cancelAll := err != nil || pr.StopReason == "cancelled"
	b.cancelPendingPrompts(cancelAll)
	return st
}

func (b *bridge) emitTurnErrorAndFinishLocked(t *turnState, err error) {
	if !t.finished {
		t.finished = true
		b.Emit(map[string]any{
			"type":       "result",
			"subtype":    "error_during_execution",
			"is_error":   true,
			"session_id": t.sid,
			"result":     err.Error(),
		})
	}
	b.finishPreemptionHandoffLocked(t)
	b.releaseTurnLocked(t)
}

func (b *bridge) emitTurnSuccessAndFinishLocked(t *turnState, pr acpPromptResult, forkMsgID string) {
	if !t.finished {
		t.finished = true
		if isCompactPrompt(t.q.text) && pr.StopReason != "cancelled" {
			b.Emit(map[string]any{
				"type":       "system",
				"subtype":    "compact_boundary",
				"session_id": t.sid,
			})
		}
		b.emitPromptResultWithForkID(t.sid, pr, max(int64(0), b.Now().Sub(t.start).Milliseconds()), forkMsgID)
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
		b.curStream = nil
	}
	b.cancelPendingPrompts(false)
	b.emitPromptResultWithForkID(prev.sid, acpPromptResult{StopReason: "end_turn"}, max(int64(0), b.Now().Sub(prev.start).Milliseconds()), prev.stream.lastMessageID)
}

func (b *bridge) activatePendingTurnLocked() {
	next := b.pendingTurn
	if next == nil {
		return
	}
	b.pendingTurn = nil
	if next.q.UUID != "" {
		b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": next.q.UUID, "state": "started"})
	}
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

func toACPPromptBlocks(blocks []bridgekit.InboundBlock) []map[string]any {
	out := make([]map[string]any, 0, len(blocks))
	for _, blk := range blocks {
		switch blk.Kind {
		case "text":
			out = append(out, map[string]any{"type": "text", "text": blk.Text})
		case "image":
			out = append(out, map[string]any{"type": "image", "mimeType": blk.MediaType, "data": blk.Data})
		}
	}
	return out
}

func (b *bridge) savePromptImages(sid string, blocks []bridgekit.InboundBlock) {
	var imgs []agystore.ImageInput
	for _, blk := range blocks {
		if blk.Kind == "image" && blk.Data != "" {
			imgs = append(imgs, agystore.ImageInput{MediaType: blk.MediaType, Data: blk.Data})
		}
	}
	if len(imgs) == 0 {
		return
	}
	turn := 0
	if tl, err := agystore.ReadTimeline(agystore.TranscriptPath(b.agyDir, sid)); err == nil {
		for _, ev := range tl.Events {
			if ev.Type == "user" && ev.UUID != "" {
				turn++
			}
		}
	}
	agystore.SaveUserImages(b.agyDir, sid, turn, imgs)
}

func prependPromptContext(blocks []map[string]any, notes []string, sysPrompt string) []map[string]any {
	var extra []map[string]any
	if sysPrompt != "" {
		extra = append(extra, map[string]any{"type": "text", "text": sysPrompt})
	}
	for _, n := range notes {
		extra = append(extra, map[string]any{"type": "text", "text": n})
	}
	if len(extra) == 0 {
		return blocks
	}
	return append(extra, blocks...)
}

func (b *bridge) accumulateUsageLocked(pr acpPromptResult) (inTok, outTok, cacheRead, cacheWrite int64) {
	if pr.Usage == nil {
		return 0, 0, 0, 0
	}
	inTok, outTok, cacheRead, cacheWrite = agystore.NormalizeUsage(
		pr.Usage.InputTokens, pr.Usage.OutputTokens, pr.Usage.CachedReadTokens, pr.Usage.CachedWriteTokens, pr.Usage.ThoughtTokens,
	)
	b.cumInput += inTok
	b.cumOutput += outTok
	b.cumCacheRead += cacheRead
	b.cumCacheWrite += cacheWrite
	return inTok, outTok, cacheRead, cacheWrite
}

func (b *bridge) emitPromptResult(sid string, pr acpPromptResult, durationMs int64) {
	b.emitPromptResultWithForkID(sid, pr, durationMs, "")
}

func (b *bridge) emitPromptResultWithForkID(sid string, pr acpPromptResult, durationMs int64, forkMsgID string) {
	// 已报过的步号在每个带锚点的 result 处推进（含被抢占后提前收尾的那一轮），磁盘兜底只认比它新的步号
	if n, ok := agystore.ParseStepID(forkMsgID); ok && n > b.lastReportedStep {
		b.lastReportedStep = n
	}
	b.settleToolMedia()
	b.settleSwarmOutputs()
	model := cmp.Or(b.currentModel, "agy")
	win := b.contextWindow()
	inTok, outTok, cacheRead, cacheWrite := b.accumulateUsageLocked(pr)
	cumIn, cumOut, cumCache, cumWrite := b.cumInput, b.cumOutput, b.cumCacheRead, b.cumCacheWrite
	used := b.contextTokens

	subtype := "success"
	isErr := false
	switch pr.StopReason {
	case "max_tokens":
		subtype = "error_max_turns"
	case "refusal":
		subtype = "error_during_execution"
		isErr = true
	}
	res := map[string]any{
		"type":        "result",
		"subtype":     subtype,
		"is_error":    isErr,
		"session_id":  sid,
		"duration_ms": durationMs,
	}
	if pr.StopReason != "" {
		res["stop_reason"] = pr.StopReason
	}
	if forkMsgID != "" {
		res["fork_message_id"] = forkMsgID
	}
	if pr.Usage != nil {
		usageMap := map[string]any{
			"input_tokens":                inTok,
			"output_tokens":               outTok,
			"cache_read_input_tokens":     cacheRead,
			"cache_creation_input_tokens": cacheWrite,
		}
		res["usage"] = usageMap
		// pr.Usage 是整轮多次请求的累计用量，缓存读取会重复计入，只用于计费；
		// 上下文占用只认 usage_update 报的 used。
		msg := map[string]any{"model": model}
		if used > 0 {
			msg["usage"] = map[string]any{"input_tokens": used}
		}
		b.Emit(map[string]any{"type": "assistant", "message": msg})
		mu := map[string]any{
			"inputTokens":              cumIn,
			"outputTokens":             cumOut,
			"cacheReadInputTokens":     cumCache,
			"cacheCreationInputTokens": cumWrite,
		}
		if win > 0 {
			mu["contextWindow"] = win
		}
		res["modelUsage"] = map[string]any{model: mu}
	}
	b.Emit(res)
}

func (b *bridge) runClear(uuid string) {
	var model, effort, mode, oldSID string
	if !b.RunOnLoop(func() {
		b.stopOutOfTurnTimerLocked()
		b.stopAllActiveTasks()
		oldSID = b.SessionID()
		model = b.currentModel
		effort = b.currentEffort
		mode = b.userMode
		b.windowSize = 0
		b.contextTokens = 0
		b.cumInput, b.cumOutput, b.cumCacheRead, b.cumCacheWrite = 0, 0, 0, 0
		b.ResetContextNotes()
		b.subagentTask = nil
		b.subagentLabels = nil
		b.knownSubagents = nil
		b.claimedSubagents = nil
		b.unresolvedSubagents = nil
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
		b.opts.Resume = ""
		b.opts.ForkSession = false
		b.opts.ForkMessageID = ""
		b.opts.Model = model
		b.opts.Effort = effort
		b.userMode = mode
		if uuid != "" {
			b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "started"})
		}
	}) {
		return
	}
	if err := b.ensureSession(); err != nil {
		b.PostToLoop(func() {
			b.Emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error()})
		})
		return
	}
	b.RunOnLoop(func() {
		newID := b.SessionID()
		curModel := cmp.Or(b.currentModel, model)
		b.Emit(map[string]any{"type": "conversation_reset", "new_conversation_id": newID})
		b.emitSystemInitLocked(newID, curModel)
		b.Emit(map[string]any{"type": "result", "subtype": "success", "session_id": newID})
	})
}

func (b *bridge) emitSystemInitLocked(sid, model string) {
	b.Emit(b.withModeFields(map[string]any{
		"type":         "system",
		"subtype":      "init",
		"session_id":   sid,
		"model":        model,
		"capabilities": bridgeCapabilities,
	}))
}
