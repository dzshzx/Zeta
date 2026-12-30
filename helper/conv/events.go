package conv

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

func (c *Conversation) receive(p *process, line []byte) {
	if p != c.proc {
		return
	}
	f, body, err := bridgeproto.DecodeLenientNoPayload(line)
	if err != nil {
		return
	}
	// 进程有了输出：交给它的消息已经送到了
	if m := c.pendingStart(); m != nil && m.phase == handed {
		m.phase = awaitingStart
	}
	now := c.deps.now()
	if f.Kind == bridgeproto.KindTurnResult {
		c.usage.SetLiveTurnID(c.latestUserTurnID())
	}
	if c.usage.ObserveBusFrame(f, body, now) {
		c.changed()
	}
	if c.tasks.ObserveBusFrame(f, body, now) {
		c.changed()
	}
	lf, _ := host.LifecycleFromFrame(f, body)
	c.subagents.observeBus(f, body)
	if c.handleBus(p, f, body, lf, line) {
		c.status = locales.Msg{}
		c.lastActivity = now
		c.changed()
	}
}

func (c *Conversation) handleBus(p *process, f bridgeproto.Frame, body bridgeproto.Body, lf host.LifecycleFrame, line []byte) bool {
	fromSubagent := f.ParentAgentID != ""
	now := c.deps.now()
	switch b := body.(type) {
	case bridgeproto.SessionInitBody:
		c.handleSessionInit(b, lf)
		return c.showHookContext(p)
	case bridgeproto.ConfigOptionsUpdatedBody:
		c.handleConfigOptionsUpdated(b)
	case bridgeproto.StatusUpdateBody:
		return c.handleStatusUpdate(b, lf)
	case bridgeproto.CommandLifecycleBody:
		return c.handleLifecycle(lf)
	case bridgeproto.TurnBoundBody:
		c.bindTurn(b.CommandUUID, b.TurnID)
	case bridgeproto.MessageStartBody:
		c.replyStarted(b.MessageID)
		if fromSubagent {
			return false
		}
		if b.MessageID != "" {
			c.delegatedMainReplyID = b.MessageID
		}
		c.delegatedLastErr = ""
		c.noteDelegatedProgress()
		flushed := c.flushNextSuggestStreams(now)
		c.suggestMsgID = b.MessageID
		return c.r.ApplyBusFrameForSession(f, b, now, c.file) || flushed
	case bridgeproto.ContentDeltaBody:
		if fromSubagent {
			return false
		}
		c.delegatedLastErr = ""
		c.noteDelegatedProgress()
		return c.handleSuggestContentDelta(f, b, now)
	case bridgeproto.ContentBlockStopBody:
		if fromSubagent {
			return false
		}
		flushed := false
		if c.isMainSession() {
			key := suggestStreamKey{msgID: c.resolveSuggestMsgID(b.MessageID), blockIndex: b.BlockIndex}
			flushed = c.flushSuggestStreamEntry(key, now)
		}
		return c.r.ApplyBusFrameForSession(f, b, now, c.file) || flushed
	case bridgeproto.AssistantMessageBody:
		c.replyStarted(b.MessageID)
		if fromSubagent {
			return false
		}
		if b.MessageID != "" {
			c.delegatedMainReplyID = b.MessageID
		}
		c.delegatedLastErr = ""
		c.noteDelegatedProgress()
		flushed := c.flushNextSuggestStreams(now)
		for _, blk := range b.Blocks {
			if blk.Type == "tool_use" {
				c.swarm.observeBusToolCall(blk.ToolID, blk.ToolName)
			}
		}
		b = c.stripAssistantBody(b)
		return c.r.ApplyBusFrameForSession(f, b, now, c.file) || flushed
	case bridgeproto.ToolCallBody:
		if fromSubagent {
			return false
		}
		c.delegatedLastErr = ""
		c.noteDelegatedProgress()
		c.swarm.observeBusToolCall(b.ToolCallID, b.Name)
		return c.r.ApplyBusFrameForSession(f, b, now, c.file)
	case bridgeproto.ToolUpdateBody:
		if fromSubagent {
			return false
		}
		c.noteDelegatedProgress()
		if b.Name != "" && !c.swarm.toolIDs[b.ToolCallID] {
			c.swarm.observeBusToolCall(b.ToolCallID, b.Name)
		}
		return c.r.ApplyBusFrameForSession(f, b, now, c.file)
	case bridgeproto.ToolResultBody:
		c.dropAnsweredPrompts(lf.ParentToolUseID, lf.ToolResultIDs)
		if fromSubagent {
			return false
		}
		c.swarm.observeBusToolResult(b.ToolCallID)
		file := c.file
		if file == "" {
			for _, cb := range b.Content {
				if cb.Type == "image" && cb.Ref != "" {
					file = c.deps.Store.sessionFile(c.session)
					break
				}
			}
		}
		return c.r.ApplyBusFrameForSession(f, b, now, file)
	case bridgeproto.UserReplayBody:
		return c.handleUserReplay(b, lf, fromSubagent)
	case bridgeproto.PlanUpdateBody:
		c.handlePlanUpdate(b)
	case bridgeproto.UsageUpdateBody:
		// UsageUpdateBody.ServiceTier 为单轮计价档位（含按模型降档或 model/rerouted 改道），不覆写会话级速度档。
	case bridgeproto.TurnResultBody:
		if b.LocalCommand == "effort" {
			c.querySettings(p)
		}
		return c.handleTurnResult(f, b, lf)
	case bridgeproto.PermissionRequestBody:
		if pr := prompt.ParseBusFrame(f, b); pr != nil {
			c.enqueuePrompt(pr)
		}
	case bridgeproto.ElicitationRequestBody:
		if pr := prompt.ParseBusFrame(f, b); pr != nil {
			c.enqueuePrompt(pr)
		}
	case bridgeproto.ElicitationCompleteBody:
		return c.handleElicitationComplete(b, lf)
	case bridgeproto.PromptCancelBody:
		if id := cmp.Or(b.RequestID, lf.DropsPromptID()); id != "" && c.dropPrompt(id) && cmp.Or(b.Reason, lf.CancelReason) == bridgeproto.CancelReasonNewMessage {
			c.r.AddNoticeMsg(locales.M("noticePromptCancelledByMessage"), false)
			return true
		}
	case bridgeproto.ControlResponseBody:
		p.answer(b)
	case bridgeproto.BackgroundTasksChangedBody:
		c.handleBackgroundTasksChanged(len(b.Tasks))
	case bridgeproto.ConversationResetBody:
		return c.handleConversationReset(p, b, lf)
	case bridgeproto.SessionTitleChangedBody:
		if strings.TrimSpace(b.Title) != "" && !c.userRenamed {
			c.applyProcessTitle(b.Title)
		}
	case bridgeproto.CommandsUpdatedBody:
		if len(b.Commands) > 0 {
			rawList := busCommandsToJSON(b.Commands)
			c.deps.Store.Commands.RememberFor(c.harness, c.cwd, rawList)
			c.setCommands(rawList)
			c.changed()
		}
	case bridgeproto.CompactBoundaryBody:
		if b.Trigger == "manual" {
			c.turnIsCompact = true
		}
		notice, meta := usage.CompactNoticeAndMeta(line)
		comp := compactionFromMeta(meta, c.turnsSinceLastCompaction(), b.Anchor)
		if comp.Anchor != "" || b.HasSummary {
			comp.HasSummary = true
		}
		c.r.AddCompactionNotice(notice, comp)
		c.hookContextCompacted(p)
		c.queryUsage(p)
		return true
	case bridgeproto.NoticeBody:
		return c.handleNotice(b)
	case bridgeproto.RateLimitBody:
		if q := c.quotaSink(); q != nil && !b.IsEmpty() {
			q.RateLimit(b)
		}
	}
	return false
}

func (c *Conversation) handleSessionInit(b bridgeproto.SessionInitBody, lf host.LifecycleFrame) {
	c.setSession(cmp.Or(b.SessionID, lf.SessionID))
	if b.Model != "" {
		c.reportedModel = b.Model
	}
	c.syncAppliedEffort(b.Model, b.Effort, b.ConfigOptions)
	if b.ConfigOptions != nil {
		c.configOptions = slices.Clone(b.ConfigOptions)
	}
	if b.Models != nil {
		c.models = busModelsToJSON(b.Models)
	}
	if len(b.Commands) > 0 {
		rawList := busCommandsToJSON(b.Commands)
		c.deps.Store.Commands.RememberFor(c.harness, c.cwd, rawList)
		c.setCommands(rawList)
	}
	c.applyModeState(b.Mode, true)
	if b.Capabilities != nil {
		if c.proc != nil {
			c.proc.subagentControl = slices.Contains(b.Capabilities, sessionproto.SubagentControlCapability)
		}
		c.stepInjectNonCancellable = slices.Contains(b.Capabilities, "step_inject_non_cancellable_v1")
	}
	if b.ServiceTier != "" && c.def().Caps().Speed {
		c.speed.setKnown(shownSpeed(b.ServiceTier))
	}
	c.inited = true
	if lf.StartsTurn(c.onlyContextNotes(lf.UserMessageUUIDs)) {
		c.startTurn()
		if m := c.pendingStart(); m != nil && !slices.Contains(lf.UserMessageUUIDs, m.sendUUID()) {
			m.phase = behindTurn
		}
	}
	c.changed()
}

func configOptionsOmitEffort(opts []bridgeproto.ConfigOption) bool {
	var sawModel, sawThought bool
	for _, opt := range opts {
		switch opt.ID {
		case "model":
			sawModel = true
		case "thought_level":
			sawThought = true
		}
	}
	return sawModel && !sawThought
}

func (c *Conversation) syncAppliedEffort(model, effort string, opts []bridgeproto.ConfigOption) {
	switch {
	case effort != "":
		c.usage.SetAppliedEffort(effort)
	case configOptionsOmitEffort(opts) || (model != "" && sessionproto.IsOrchestratorModel(model)):
		c.usage.ClearAppliedEffort()
	}
}

func (c *Conversation) handleConfigOptionsUpdated(b bridgeproto.ConfigOptionsUpdatedBody) {
	if b.ConfigOptions != nil {
		c.configOptions = slices.Clone(b.ConfigOptions)
	}
	if b.Mode != nil {
		c.applyModeState(*b.Mode, false)
	}
	if b.CurrentModel != "" {
		c.reportedModel = b.CurrentModel
	}
	c.syncAppliedEffort(b.CurrentModel, b.CurrentEffort, b.ConfigOptions)
	if b.Models != nil {
		c.models = busModelsToJSON(b.Models)
	}
	c.changed()
}

func (c *Conversation) handleStatusUpdate(b bridgeproto.StatusUpdateBody, lf host.LifecycleFrame) bool {
	if b.Mode != nil {
		c.applyModeState(*b.Mode, false)
	}
	if b.CompactResult == "failed" || strings.TrimSpace(b.CompactError) != "" {
		c.status = locales.Msg{}
		c.addActionError(locales.M("noticeCompactFailed"), b.CompactError)
		return true
	}
	switch b.Status {
	case bridgeproto.StatusCompacting:
		c.status = locales.M("statusCompacting")
		c.lastActivity = c.deps.now()
		c.changed()
	case bridgeproto.StatusRunning:
		if lf.StartsTurn(c.onlyContextNotes(lf.UserMessageUUIDs)) {
			c.startTurn()
			return false
		}
		c.changed()
	case bridgeproto.StatusIdle, bridgeproto.StatusRequiresAction:
		if c.status.Key != "" {
			c.status = locales.Msg{}
		}
		c.changed()
	case "":
		if c.status.Key == "statusCompacting" {
			c.status = locales.Msg{}
		}
		c.changed()
	default:
		c.changed()
	}
	return false
}

func (c *Conversation) handleUserReplay(b bridgeproto.UserReplayBody, lf host.LifecycleFrame, fromSubagent bool) bool {
	c.dropAnsweredPrompts(lf.ParentToolUseID, lf.ToolResultIDs)
	if fromSubagent {
		return false
	}
	if b.IsReplay {
		if len(b.Blocks) > 0 || !c.r.ApplyShellAt(b.Content, c.deps.now()) {
			return false
		}
		c.shellIntoContext(b.Content)
		return true
	}
	if b.Content != "" {
		if c.handleLivePeerText(b.Content) {
			return true
		}
		if c.harness == sessionproto.HarnessCodex {
			c.r.AddUser(b.Content, nil, nil, "")
			return true
		}
	}
	return false
}

func (c *Conversation) handlePlanUpdate(b bridgeproto.PlanUpdateBody) {
	items := make([]sessionproto.Todo, 0, len(b.Entries))
	for _, entry := range b.Entries {
		items = append(items, sessionproto.Todo{
			Key:        entry.Key,
			Content:    entry.Content,
			ActiveForm: entry.ActiveForm,
			Status:     string(bridgeproto.NormalizePlanStatus(string(entry.Status))),
			Priority:   string(entry.Priority),
		})
	}
	if todos, ok := sessionproto.NormalizePlanTodos(items); ok {
		if c.setLivePlan(todos) {
			c.lastActivity = c.deps.now()
			c.changed()
		}
	}
}

func (c *Conversation) handleConversationReset(p *process, b bridgeproto.ConversationResetBody, lf host.LifecycleFrame) bool {
	if c.session != "" && c.mgr != nil {
		c.mgr.markSessionReset(c.session)
	}
	c.subagents.sessionCleared(c.session)
	newSession := cmp.Or(b.NewSessionID, lf.SessionID)
	if newSession == "" || newSession == c.session {
		c.clearPeerAlwaysOnReset()
	}
	c.stopLiveUsagePoll()
	for _, it := range c.r.Items {
		it.ForkAnchor = ""
	}
	c.turnEnd = 0
	c.turnOutcome = ""
	c.turnPreview = ""
	c.setSession(newSession)
	if len(c.delegatedPrompts) > 0 {
		c.delegatedPrompts = nil
		c.changedUrgent()
	}
	c.sendPeerDeliveryConfig(p)
	c.hookContextCleared(p)
	c.livePlan = livePlanState{}
	c.lastStopReason = ""
	c.title, c.preview = "", ""
	c.awaitingFirst = true
	c.userRenamed = false
	c.autoName = nil
	c.beginTurnSuggestState(false)
	c.lastTurnID = ""
	c.turnSuppressSuggest = true
	c.queryUsage(p)
	c.r.AddNoticeMsg(locales.M("noticeContextCleared"), false)
	return true
}

func (c *Conversation) handleBackgroundTasksChanged(n int) {
	if n == c.backgroundTasks {
		return
	}
	finished := n < c.backgroundTasks
	c.backgroundTasks = n
	if finished {
		c.refreshLiveUsage()
	} else {
		c.syncLiveUsagePoll()
	}
	c.changed()
}

func (c *Conversation) handleElicitationComplete(b bridgeproto.ElicitationCompleteBody, lf host.LifecycleFrame) bool {
	if id := cmp.Or(b.RequestID, lf.DropsPromptID()); id != "" {
		c.dropPrompt(id)
	}
	msg := locales.M("noticeMcpAuthDone")
	if srv := strings.TrimSpace(cmp.Or(b.ServerName, lf.MCPServerName)); srv != "" {
		msg = locales.M("noticeMcpServerAuthDone", "server", srv)
	}
	c.r.AddNoticeMsg(msg, false)
	return true
}

func (c *Conversation) handleNotice(b bridgeproto.NoticeBody) bool {
	switch b.Subtype {
	case "api_retry":
		c.status = locales.M("statusRetrying", "attempt", max(b.Attempt, 0))
		c.lastActivity = c.deps.now()
		c.changed()
		return false
	case "session_writes_lost":
		c.r.AddNoticeMsg(sessionWritesLostNotice(b), true)
		return true
	case "model_fallback":
		if b.FallbackModel != "" {
			c.reportedModel = b.FallbackModel
		}
		c.addErrorNotice(modelFallbackNotice(b), strings.TrimSpace(b.Message))
		return true
	case "api_error":
		c.status = locales.Msg{}
		c.noteDelegatedProgress()
		msg, rawText := apiErrorFromNotice(b)
		if c.delegatedTaskID != "" {
			c.delegatedLastErr = cmp.Or(strings.TrimSpace(rawText), strings.TrimSpace(msg.In("en")))
		}
		c.addErrorNotice(msg, rawText)
		return true
	case "permission_denied":
		c.r.AddNoticeMsg(permissionDeniedNotice(b), true)
		return true
	case "instruction_size_warning":
		c.addErrorNotice(instructionSizeNotice(b), strings.TrimSpace(b.Message))
		return true
	default:
		if text := strings.TrimSpace(b.Message); text != "" {
			c.r.AddNotice(text, b.Level != "info")
			return true
		}
		return false
	}
}

func sessionWritesLostNotice(b bridgeproto.NoticeBody) locales.Msg {
	var reason any = locales.M("noticeWritesLostFailed")
	switch b.ErrorCode {
	case "ENOSPC":
		reason = locales.M("noticeWritesLostNoSpace")
	case "EDQUOT":
		reason = locales.M("noticeWritesLostQuota")
	default:
		if code := strings.TrimSpace(b.ErrorCode); code != "" {
			reason = code
		}
	}
	var targets []any
	for _, item := range b.Lost {
		switch item {
		case "transcript":
			targets = append(targets, locales.M("noticeWritesLostTranscript"))
		case "global_config":
			targets = append(targets, locales.M("noticeWritesLostGlobalConfig"))
		default:
			if item != "" {
				targets = append(targets, item)
			}
		}
	}
	if len(targets) > 0 {
		return locales.M("noticeWritesLostTargets", "reason", reason, "targets", locales.List(targets...))
	}
	return locales.M("noticeWritesLost", "reason", reason)
}

// addErrorNotice 加一条出错提示：raw 非空时原样显示，否则按 m 出字。
func (c *Conversation) addErrorNotice(m locales.Msg, rawText string) {
	if rawText != "" {
		c.r.AddNotice(rawText, true)
		return
	}
	c.r.AddNoticeMsg(m, true)
}

func modelFallbackNotice(b bridgeproto.NoticeBody) locales.Msg {
	var notice locales.Msg
	switch {
	case b.OriginalModel != "" && b.FallbackModel != "":
		notice = locales.M("noticeModelFallback", "from", b.OriginalModel, "to", b.FallbackModel)
	case b.FallbackModel != "":
		notice = locales.M("noticeModelFallbackTo", "to", b.FallbackModel)
	default:
		notice = locales.M("noticeModelFallbackUnknown")
	}
	if trigger := strings.TrimSpace(b.Trigger); trigger != "" {
		return locales.M("noticeModelFallbackTrigger", "notice", notice, "trigger", trigger)
	}
	return notice
}

func apiErrorFromNotice(b bridgeproto.NoticeBody) (locales.Msg, string) {
	detail := strings.TrimSpace(b.Message)
	var hints []any
	if b.IsNetworkDown {
		hints = append(hints, locales.M("noticeApiErrorNetworkDown"))
	}
	if b.IsSSLError {
		hints = append(hints, locales.M("noticeApiErrorSSL"))
	}
	if strings.TrimSpace(b.ResetsAt) != "" {
		hints = append(hints, locales.M("noticeApiErrorRateLimited", "resetsAt", strings.TrimSpace(b.ResetsAt)))
	}
	switch {
	case detail != "" && len(hints) > 0:
		return locales.M("noticeApiErrorHintsDetail", "hints", locales.List(hints...), "detail", detail), ""
	case detail != "":
		return locales.Msg{}, detail
	case len(hints) > 0:
		return locales.M("noticeApiErrorHints", "hints", locales.List(hints...)), ""
	default:
		return locales.M("noticeApiError"), ""
	}
}

func permissionDeniedNotice(b bridgeproto.NoticeBody) locales.Msg {
	reason := strings.TrimSpace(cmp.Or(b.DenialReason, b.ReasonCode))
	tool := strings.TrimSpace(b.ToolName)
	switch {
	case tool != "" && reason != "":
		return locales.M("noticeToolDeniedReason", "tool", tool, "reason", reason)
	case tool != "":
		return locales.M("noticeToolDenied", "tool", tool)
	case reason != "":
		return locales.M("noticeToolCallDeniedReason", "reason", reason)
	default:
		return locales.M("noticeToolCallDenied")
	}
}

func instructionSizeNotice(b bridgeproto.NoticeBody) locales.Msg {
	file := strings.TrimSpace(b.FilePath)
	switch {
	case file != "" && b.Size > 0 && b.Limit > 0:
		return locales.M("noticeInstructionTooLargeSize", "file", file, "size", strconv.Itoa(b.Size), "limit", strconv.Itoa(b.Limit))
	case file != "":
		return locales.M("noticeInstructionTooLargeFile", "file", file)
	default:
		return locales.M("noticeInstructionTooLarge")
	}
}

func (c *Conversation) handleLifecycle(lf host.LifecycleFrame) bool {
	id := lf.CommandUUID
	pending := c.pendingStart()
	if id == "" || c.contextNotes[id] {
		return false
	}
	if c.shellCommands[id] {
		if lf.State == bridgeproto.LifecycleCompleted || lf.State == bridgeproto.LifecycleCancelled {
			delete(c.shellCommands, id)
			if c.interruptRequested && len(c.queued) > 0 {
				c.endWithdrawn(false)
			} else {
				c.finishShell()
			}
			return true
		}
		return false
	}
	switch {
	case lf.StartsTurn(false):
		c.startTurn()
		if pending != nil && pending.matchesStartUUID(id) {
			c.markStarted(pending)
		}
		i := slices.IndexFunc(c.queued, func(m *outgoing) bool { return m.matchesStartUUID(id) })
		if i < 0 {
			return false
		}
		m := c.queued[i]
		c.queued = slices.Delete(c.queued, i, i+1)
		c.clearSteeringIfDone(m.uuid)
		c.flushNextSuggestStreams(c.deps.now())
		c.beginTurnSuggestState(isCompactCommand(m.text, m.images, m.files))
		m.item = c.addUserItem(m)
		if c.session == "" {
			m.phase = started
			c.inFlight = append(c.inFlight, m)
		}
		return true
	case lf.State == bridgeproto.LifecycleCancelled && pending != nil && pending.sendUUID() == id:
		c.withdrawStarting(pending)
		return true
	case lf.State == bridgeproto.LifecycleCancelled:
		i := slices.IndexFunc(c.queued, func(m *outgoing) bool { return m.sendUUID() == id })
		if i < 0 {
			return false
		}
		m := c.queued[i]
		c.queued = slices.Delete(c.queued, i, i+1)
		if isPeerOutgoing(m) {
			detail := "cancelled_by_user"
			if c.interruptRequested {
				detail = "cancelled_by_interrupt"
			}
			c.markPeerRejected(m, detail)
		} else if m.phase == recalling || m.asyncAnswer {
			c.recalled = merge(c.recalled, m)
		}
		c.clearSteeringIfDone(m.uuid)
		c.endWithdrawn(false)
		c.changed()
	}
	return false
}

// withdrawStarting：开一轮的那条还没开始就被撤回了。这一轮不会有 turn_result，
// 消息移出列表放回输入框，后面排着的也处理完就结束。
func (c *Conversation) withdrawStarting(m *outgoing) {
	c.inFlight = slices.DeleteFunc(c.inFlight, func(u *outgoing) bool { return u == m })
	if m.item != nil {
		c.r.Remove(m.item)
		later := c.recalled
		c.recalled = nil
		c.recallOrDropPeer(m, "withdrawn")
		if later != nil {
			c.recalled = merge(c.recalled, later)
		}
	} else {
		c.markPeerRejected(m, "withdrawn")
	}
	if m.phase == behindTurn {
		return
	}
	c.status = locales.Msg{}
	c.turnActive = false
	c.endWithdrawn(true)
}

func (c *Conversation) endWithdrawn(turn bool) {
	if c.turnActive || len(c.shellCommands) > 0 || !c.busy || slices.ContainsFunc(c.queued, func(m *outgoing) bool { return m.phase != held }) {
		return
	}
	if !turn && !c.interruptRequested || len(c.queued) > 0 && (!c.interruptRequested || c.steeringUUID != "") {
		c.finishShell()
		return
	}
	for _, m := range c.queued {
		c.recallOrDropPeer(m, "cancelled_by_interrupt")
	}
	c.queued = nil
	c.interruptRequested = false
	c.steeringUUID = ""
	now := c.deps.now()
	c.finishReducerTurn(now)
	c.endTurn(outcomeStopped)
}

func (c *Conversation) clearSteeringIfDone(id string) {
	if len(c.queued) == 0 {
		c.steeringUUID = ""
		return
	}
	if id == c.steeringUUID {
		if c.interruptRequested {
			c.steeringUUID = c.queued[0].uuid
		} else {
			c.steeringUUID = ""
		}
	}
}

// shellIntoContext 把 ! 命令的两行交回给进程（bridgeproto v2 user_prompt）：命令那行 should_query=false，
// 只进上下文、不算一轮；输出那行是普通用户消息，模型照它回一轮。
func (c *Conversation) shellIntoContext(text string) {
	if strings.HasPrefix(strings.TrimSpace(text), "<bash-input>") {
		c.shellInput = text
		return
	}
	input := c.shellInput
	c.shellInput = ""
	if input == "" {
		return
	}
	id := newUUID()
	c.contextNotes[id] = true
	noQuery := false
	_ = c.proc.link.Send(userPromptLine(c.harness, id, input, &noQuery))
	if c.interruptRequested {
		outID := newUUID()
		c.contextNotes[outID] = true
		_ = c.proc.link.Send(userPromptLine(c.harness, outID, text, &noQuery))
		return
	}
	_ = c.proc.link.Send(userPromptLine(c.harness, newUUID(), text, nil))
}

func (c *Conversation) onlyContextNotes(ids []string) bool {
	return len(ids) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return !c.contextNotes[id] })
}

func (c *Conversation) finishShell() {
	if c.turnActive {
		return
	}
	if len(c.queued) > 0 {
		if c.queued[0].phase == held {
			if c.interruptRequested && c.steeringUUID != "" {
				c.r.AddNoticeMsg(locales.M("noticeSteered"), false)
			}
			c.interruptRequested = false
			c.steeringUUID = ""
			c.startNextQueuedTurn()
		}
		return
	}
	c.busy = false
	c.interruptRequested = false
	c.steeringUUID = ""
	now := c.deps.now()
	c.finishReducerTurn(now)
	c.resetTurnSuggestState(false)
	c.usage.FinishLiveTurn()
	c.changed()
}

// handleTurnResult：一轮结束，保留原生 stop_reason，收尾这一轮的列表。
func (c *Conversation) handleTurnResult(f bridgeproto.Frame, b bridgeproto.TurnResultBody, lf host.LifecycleFrame) bool {
	notes := c.onlyContextNotes(lf.UserMessageUUIDs)
	for _, id := range lf.UserMessageUUIDs {
		delete(c.contextNotes, id)
	}
	if b.ContextNote || !lf.EndsTurn(notes) {
		return false
	}
	if f.TurnID != "" {
		c.lastTurnID = f.TurnID
	}
	c.lastStopReason = b.StopReason
	if b.LocalCommand == "compact" {
		c.turnIsCompact = true
	}
	if b.Outcome == bridgeproto.OutcomeCancelled && c.usesBridgeSampleNextSuggestion() {
		c.turnSuppressSuggest = true
	}
	c.usage.FinishLiveTurn()
	if m := c.pendingStart(); m != nil {
		if m.phase == behindTurn {
			m.phase = awaitingStart
		} else {
			c.markStarted(m)
		}
	}
	c.dropMainPrompts()
	now := c.deps.now()
	c.finishReducerTurn(now)
	failed := b.IsError || b.Outcome == bridgeproto.OutcomeFailed
	maxTokens := b.Outcome == bridgeproto.OutcomeMaxTokens
	switch {
	case c.interruptRequested && c.steeringUUID != "":
		c.r.AddNoticeMsg(locales.M("noticeSteered"), false)
		c.consumeUnopened(false)
	case c.interruptRequested:
		c.r.AddNoticeMsg(locales.M("noticeStopped"), false)
		c.consumeUnopened(false)
	case failed:
		c.addTurnFailure(b)
		c.consumeUnopened(true)
	case maxTokens:
		c.r.AddNoticeMsg(locales.M("noticeTurnMaxTokens"), false)
		c.consumeUnopened(false)
	default:
		c.consumeUnopened(false)
	}
	stopped := c.interruptRequested
	steered := c.interruptRequested && c.steeringUUID != ""
	c.interruptRequested = false
	c.steeringUUID = ""
	if stopped && !steered && len(c.queued) > 0 {
		for _, m := range c.queued {
			if isPeerOutgoing(m) {
				if m.phase == held {
					c.markPeerRejected(m, "cancelled_by_interrupt")
				}
				continue
			}
			c.recalled = merge(c.recalled, m)
		}
		c.queued = nil
	} else if steered && len(c.queued) > 0 {
		c.queued = slices.DeleteFunc(c.queued, func(m *outgoing) bool {
			return isPeerOutgoing(m) && m.phase != held
		})
	}
	if b.ForkMessageID != "" && (!failed || stopped) {
		c.setLastUserForkAnchor(b.ForkMessageID)
	}
	if len(c.queued) == 0 {
		switch {
		case stopped:
			c.endTurn(outcomeStopped)
		case failed:
			c.endTurn(outcomeFailed)
		default:
			c.endTurn(outcomeDone)
		}
	} else if c.queued[0].phase == held {
		c.startNextQueuedTurn()
	} else {
		c.resetTurnSuggestState(false)
	}
	c.swarm.refresh()
	c.agentTree.refreshAsync()
	c.refreshLiveUsage()
	return true
}

func (c *Conversation) lastUserItem() *transcript.Item {
	for i := len(c.r.Items) - 1; i >= 0; i-- {
		if isUser(c.r.Items[i]) {
			return c.r.Items[i]
		}
	}
	return nil
}

func (c *Conversation) setLastUserForkAnchor(anchor string) {
	if it := c.lastUserItem(); it != nil {
		it.ForkAnchor = anchor
	}
}

func (c *Conversation) consumeUnopened(recall bool) {
	if c.session != "" || len(c.inFlight) == 0 || c.inFlight[0].phase != started {
		return
	}
	m := c.inFlight[0]
	c.inFlight = c.inFlight[1:]
	if !recall {
		return
	}
	if m.item != nil {
		c.r.Remove(m.item)
	}
	c.recalled = merge(c.recalled, m)
}

func (c *Conversation) recallAllUnopened() {
	if c.session != "" || len(c.inFlight) == 0 {
		c.inFlight = nil
		return
	}
	for _, m := range c.inFlight {
		if m.item != nil {
			c.r.Remove(m.item)
			c.recallOrRequeueOutgoing(m)
		}
	}
	c.inFlight = nil
}

func (c *Conversation) addTurnFailure(b bridgeproto.TurnResultBody) {
	rawText := turnFailureText(b)
	m := locales.M("noticeTurnAbnormal", "subtype", cmp.Or(b.Outcome, b.StopReason, "error"))
	if c.delegatedTaskID != "" {
		if ft := strings.TrimSpace(rawText); ft != "" {
			c.delegatedLastErr = ft
		} else if c.delegatedLastErr == "" {
			c.delegatedLastErr = strings.TrimSpace(m.In("en"))
		}
	}
	c.addErrorNotice(m, rawText)
}

func turnFailureText(b bridgeproto.TurnResultBody) string {
	if s := strings.TrimSpace(b.ErrorMessage); s != "" {
		return s
	}
	if joined := strings.TrimSpace(strings.Join(b.Errors, "\n")); joined != "" {
		return joined
	}
	return ""
}

const (
	outcomeDone        = sessionproto.TurnOutcomeDone
	outcomeStopped     = sessionproto.TurnOutcomeStopped
	outcomeFailed      = sessionproto.TurnOutcomeFailed
	outcomeInterrupted = sessionproto.TurnOutcomeInterrupted
)

type turnMsg struct {
	Type       string `json:"type"`
	Conv       string `json:"conv"`
	Phase      string `json:"phase"`
	Outcome    string `json:"outcome,omitempty"`
	StopReason string `json:"stop_reason,omitempty"`
	TurnEnd    int64  `json:"turn_end,omitempty"`
	// Text 是结局那一句的源语言；Code 是它的种类码，客户端按自己的语言出字
	Text string `json:"text,omitempty"`
	Code string `json:"code,omitempty"`
	// Preview 是本轮回答（或失败提示）的纯文本开头预览，用于完成通知正文
	Preview string `json:"preview,omitempty"`
	// Answer 是本轮最终回答正文，供息屏静默未拉取 conv.items 的客户端朗读或后台消费
	Answer string `json:"answer,omitempty"`
}

func (c *Conversation) startTurn() {
	c.turnActive = true
	c.turnStartedAt = c.deps.now()
	c.lastStopReason = ""
	c.delegatedLastErr = ""
	if c.tool().LiveUsage != nil {
		c.usage.BeginLedgerTurn()
	}
	c.setBusy()
}

func (c *Conversation) setBusy() {
	if c.busy {
		return
	}
	c.busy = true
	c.turnOutcome = ""
	c.turnPreview = ""
	c.beginTurnSuggestState(false)
	c.lastActivity = c.deps.now()
	c.turnStartedAt = c.lastActivity
	c.swarm.syncPoll()
	c.agentTree.syncPoll()
	c.syncLiveUsagePoll()
	c.flush()
	for client, name := range c.holders {
		if c.isClientSilent(client) {
			continue
		}
		c.send(client, &turnMsg{Type: "conv.turn", Conv: name, Phase: "started"})
	}
}

func (c *Conversation) endTurn(outcome string) {
	c.flushNextSuggestStreams(c.deps.now())
	c.turnActive = false
	c.busy = false
	c.usage.FinishLiveTurn()
	if outcome == outcomeDone {
		c.requestTitle()
	}
	c.turnFinished(outcome)
}

func (c *Conversation) latestUserTurnID() string {
	if it := c.lastUserItem(); it != nil {
		return cmp.Or(it.TurnID, it.ID)
	}
	return ""
}

func (c *Conversation) bindTurn(uuid, turnID string) {
	if turnID == "" {
		return
	}
	c.lastTurnID = turnID
	var target *transcript.Item
	for _, it := range c.r.Items {
		if uuid != "" && isUser(it) && it.UUID == uuid {
			target = it
		}
	}
	if target == nil {
		last := c.lastUserItem()
		if last == nil || last.TurnID != "" {
			return
		}
		target = last
	}
	for _, it := range c.r.Items {
		if it != target && isUser(it) && it.TurnID == turnID {
			it.SetTurnID("")
		}
	}
	target.SetTurnID(turnID)
	c.changed()
}

func (c *Conversation) hasSilentHolder() bool {
	for client := range c.holders {
		if c.options[client].Silent {
			return true
		}
	}
	return false
}

func (c *Conversation) turnFinished(outcome string) {
	c.flushNextSuggestStreams(c.deps.now())
	c.settleNextSuggestion(outcome)
	c.syncRichItems()
	now := c.deps.now()
	c.turnOutcome = outcome
	c.turnPreview = turnPreviewOf(c.r.Items, outcome, c.cwd, c.deps.Store.Home)
	var msgTurnEnd int64
	if outcome != outcomeStopped {
		if c.session != "" && c.delegatedTaskID == "" && c.deps.ReadState.RecordTurnFinish != nil {
			if entry, ok := c.deps.ReadState.RecordTurnFinish(c.session, now, outcome, c.turnPreview); ok {
				c.turnEnd = entry.TurnEnd
			} else {
				c.turnEnd = max(c.turnEnd, now)
			}
		} else {
			c.turnEnd = max(c.turnEnd, now)
		}
		msgTurnEnd = c.turnEnd
	}
	var answer string
	if c.hasSilentHolder() {
		answer = turnAnswerOf(c.r.Items, outcome)
	}
	c.urgentFlush = true
	c.flushSynced()
	said := sessionproto.TurnOutcomeMsg(outcome)
	for client, name := range c.holders {
		msg := &turnMsg{
			Type:       "conv.turn",
			Conv:       name,
			Phase:      "finished",
			Outcome:    outcome,
			StopReason: c.lastStopReason,
			TurnEnd:    msgTurnEnd,
			Text:       said.String(),
			Code:       said.Key,
			Preview:    c.turnPreview,
		}
		if c.options[client].Silent {
			msg.Answer = answer
		}
		c.send(client, msg)
	}
	if c.delegatedTaskID != "" && !c.exitingProcess && c.mgr != nil {
		round, gen := c.currentDelegatedRound()
		lastErr := c.delegatedLastErr
		c.delegatedLastErr = ""
		var text string
		if outcome == outcomeFailed {
			text = cmp.Or(lastErr, strings.TrimSpace(c.turnPreview), c.delegatedLastAnswerText())
		} else {
			text = c.delegatedLastAnswerText()
		}
		c.mgr.onDelegatedChildTurnFinished(c, c.delegatedTaskID, round, gen, outcome, text)
	}
}

func lastTurnAnswerItem(items []*transcript.Item, outcome string) *transcript.Item {
	if outcome == outcomeStopped || outcome == outcomeInterrupted || outcome == outcomeFailed {
		return nil
	}
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Kind == transcript.KindUser {
			return nil
		}
		if it.Kind == transcript.KindAnswer && (strings.TrimSpace(it.Text) != "" || strings.TrimSpace(it.DisplayText()) != "") {
			return it
		}
	}
	return nil
}

func turnAnswerOf(items []*transcript.Item, outcome string) string {
	it := lastTurnAnswerItem(items, outcome)
	if it == nil {
		return ""
	}
	return strings.TrimSpace(it.DisplayText())
}

func turnPreviewOf(items []*transcript.Item, outcome, cwd, home string) string {
	if outcome == outcomeStopped || outcome == outcomeInterrupted {
		return ""
	}
	if outcome == outcomeFailed {
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			switch {
			case it.Kind == transcript.KindUser:
				return ""
			case it.Kind == transcript.KindAnswer && (strings.TrimSpace(it.Text) != "" || strings.TrimSpace(it.DisplayText()) != ""):
				return ""
			case it.Kind == transcript.KindNotice && it.Error:
				if src := noticePreviewSource(it); src != "" {
					return sessionproto.TurnPreviewText(src, sessionproto.MaxTurnPreviewRunes)
				}
			}
		}
		return ""
	}
	it := lastTurnAnswerItem(items, outcome)
	if it == nil {
		return ""
	}
	return sessionproto.TurnPreviewText(answerPreviewSource(it, cwd, home), sessionproto.MaxTurnPreviewRunes)
}

func answerPreviewSource(it *transcript.Item, cwd, home string) string {
	base := it.DisplayText()
	if it.AnswerImages == nil {
		if parsed := sessionproto.SplitMarkdownImages(base, cwd, home); parsed != nil {
			base = parsed.Text
		}
	}
	if it.RenderedText == "" {
		base, _ = sessionproto.RewriteConversationLinks(base, func(string) bool { return true })
	}
	return base
}

func noticePreviewSource(it *transcript.Item) string {
	if s := strings.TrimSpace(it.Text); s != "" {
		return s
	}
	if it.Code != "" {
		return strings.TrimSpace(locales.Msg{Key: it.Code, Args: it.Args}.String())
	}
	return ""
}

func (c *Conversation) replyStarted(id string) {
	if id == "" || id == c.lastReply {
		return
	}
	c.lastReply = id
}

func (c *Conversation) setSession(id string) {
	if id == "" || id == c.session {
		return
	}
	before := c.session
	c.session = id
	if (before != "" && before != id) || c.turnEnd == 0 {
		c.turnEnd = c.deps.readStateTurnEnd(id)
	}
	if before != "" {
		c.allowPeerAlways = false
		if err := c.deps.Store.PeerLedger.ClearAlwaysDeliver(before); err != nil {
			c.surfaceLedgerError(err)
		}
	}
	c.inFlight = slices.DeleteFunc(c.inFlight, func(m *outgoing) bool { return m.phase == started })
	if c.effort != "" {
		c.saveSessionEffort()
	}
	if c.mgr != nil {
		c.mgr.sessionChanged(c, before, id)
	}
	c.stopLiveUsagePoll()
	c.swarm.refresh()
	c.agentTree.sessionChanged()
	c.refreshLiveUsage()
	c.changed()
}

func (c *Conversation) attached(p *process, _ host.Attached) {
	if p != c.proc {
		return
	}
}
