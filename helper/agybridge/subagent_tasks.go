package agybridge

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	defaultAsyncPollInterval = 1500 * time.Millisecond
	acpProgressDeferInterval = 4500 * time.Millisecond
	asyncIdleConfirmPolls    = 2
	asyncFailConfirmPolls    = 2
	subagentReviveGrace      = 10 * time.Second
	maxUnresolvedPolls       = 20
)

type knownSubagent struct {
	toolUseID   string
	description string
	agentType   string
}

type unresolvedSubagent struct {
	callID string
	tr     *trackedTool
	polls  int
}

// splitSubagentToolCallID 解析 agy acp 透传的子代理工具调用标识（格式为 "<subagentUUID>:<callID>"）。
func splitSubagentToolCallID(toolCallID string) (subagentID, rawCallID string) {
	if prefix, rest, ok := strings.Cut(toolCallID, ":"); ok && rest != "" && agystore.IsSessionID(prefix) {
		return prefix, rest
	}
	return "", toolCallID
}

func (b *bridge) resolveSubagentLabel(agentID string) string {
	if t := b.activeTasks[agentID]; t != nil {
		if lbl := cmp.Or(strings.TrimSpace(t.description), strings.TrimSpace(t.agentType)); lbl != "" {
			return lbl
		}
	}
	if lbl := b.subagentLabels[agentID]; lbl != "" {
		return lbl
	}
	if b.agyDir == "" {
		return ""
	}
	if lbl := b.resolveSwarmMemberLabel(agentID); lbl != "" {
		b.cacheSubagentLabel(agentID, lbl)
		return lbl
	}
	roots := make([]string, 0, len(b.activeTasks)+1)
	if sid := b.SessionID(); sid != "" {
		roots = append(roots, sid)
	}
	for tid, t := range b.activeTasks {
		if activeTaskType(t) == "local_agent" {
			roots = append(roots, tid)
		}
	}
	lbl := b.getAgentTreeReader().FindLabel(b.agyDir, agentID, roots...)
	if lbl != "" {
		b.cacheSubagentLabel(agentID, lbl)
	}
	return lbl
}

func (b *bridge) cacheSubagentLabel(agentID, label string) {
	if b.subagentLabels == nil {
		b.subagentLabels = map[string]string{}
	}
	b.subagentLabels[agentID] = label
}

func (b *bridge) findActiveTaskIDForSubagent(subagentID string) string {
	if t := b.activeTasks[subagentID]; t != nil && activeTaskType(t) == "local_agent" {
		return subagentID
	}
	if cached := b.subagentTask[subagentID]; cached != "" {
		if t := b.activeTasks[cached]; t != nil && activeTaskType(t) == "local_agent" {
			return cached
		}
	}
	activeIDs := make([]string, 0, len(b.activeTasks))
	for id, t := range b.activeTasks {
		if activeTaskType(t) == "local_agent" {
			activeIDs = append(activeIDs, id)
		}
	}
	if len(activeIDs) == 0 {
		return ""
	}
	if len(activeIDs) == 1 {
		return activeIDs[0]
	}
	if b.agyDir == "" {
		return ""
	}
	tid := b.getAgentTreeReader().FindAncestorTask(b.agyDir, subagentID, activeIDs)
	if tid != "" {
		if b.subagentTask == nil {
			b.subagentTask = map[string]string{}
		}
		b.subagentTask[subagentID] = tid
	}
	return tid
}

// onSubagentToolUpdate 把子代理前缀工具调用（<subagentUUID>:<callID>）按独立子代理标识路由：
// 既不污染主对话工作组，也不混入父级子代理的查看页，同时返回是否需要刷新所属后台任务的实时进展。
func (b *bridge) onSubagentToolUpdate(subagentID string, u acpToolUpdate) (toolName string, shouldBump bool) {
	if b.subTools == nil {
		b.subTools = map[string]*trackedTool{}
	}
	tr, exists := b.subTools[u.ToolCallID]
	if !exists {
		tr = &trackedTool{name: b.inferToolName(u), status: normalizeToolStatus(u.Status)}
		b.subTools[u.ToolCallID] = tr
	}
	dirty := b.absorbToolUpdate(tr, u)
	status := normalizeToolStatus(u.Status)
	if u.Status != "" {
		tr.status = status
	}
	finished := isTerminalToolStatus(status)

	if !tr.callSent {
		tr.callSent = true
		if len(tr.rawInput) > 0 {
			tr.inputSent = true
		}
		shouldBump = true
		initStatus := tr.status
		if finished {
			initStatus = bridgeproto.ToolInProgress
		}
		b.emitBus(bridgeproto.Header{ParentAgentID: subagentID}, bridgeproto.ToolCallBody{
			ToolCallID: u.ToolCallID,
			Name:       tr.name,
			Title:      tr.title,
			Kind:       tr.kind,
			Status:     initStatus,
			RawInput:   normalizeInputObj(tr.rawInput),
			Locations:  cloneLocations(tr.locations),
			Content:    buildToolContentBlocks(tr),
			Diffs:      cloneDiffs(tr.diffs),
			Terminals:  cloneTerminals(tr.terminals),
			Meta:       tr.meta,
		})
	} else if !finished && !tr.done {
		if !tr.inputSent && len(tr.rawInput) > 0 {
			tr.inputSent = true
			shouldBump = true
		}
		body := bridgeproto.ToolUpdateBody{
			ToolCallID: u.ToolCallID,
			Name:       tr.name,
			Title:      tr.title,
			Kind:       tr.kind,
			Status:     cmp.Or(tr.status, bridgeproto.ToolInProgress),
			RawInput:   normalizeInputObj(tr.rawInput),
			RawOutput:  tr.rawOutput,
			Meta:       tr.meta,
		}
		if dirty.locations {
			body.Locations = cloneLocations(tr.locations)
		}
		if dirty.content {
			body.Content = buildToolContentBlocks(tr)
		}
		if dirty.diffs {
			body.Diffs = cloneDiffs(tr.diffs)
		}
		if dirty.terminals {
			body.Terminals = cloneTerminals(tr.terminals)
		}
		b.emitBus(bridgeproto.Header{ParentAgentID: subagentID}, body)
	} else if exists && !tr.inputSent && len(tr.rawInput) > 0 {
		tr.inputSent = true
		shouldBump = true
		body := bridgeproto.ToolUpdateBody{
			ToolCallID: u.ToolCallID,
			Name:       tr.name,
			Title:      tr.title,
			Kind:       tr.kind,
			Status:     bridgeproto.ToolInProgress,
			RawInput:   normalizeInputObj(tr.rawInput),
			Meta:       tr.meta,
		}
		if dirty.locations {
			body.Locations = cloneLocations(tr.locations)
		}
		b.emitBus(bridgeproto.Header{ParentAgentID: subagentID}, body)
	}
	if !finished || tr.done {
		return tr.name, shouldBump
	}
	tr.done = true
	tr.texts = []string{toolResultText(tr, u.RawOutput)}
	tr.failed = status == bridgeproto.ToolFailed
	b.emitToolResult(subagentID, u.ToolCallID, tr)
	tr.rawInput, tr.rawOutput, tr.texts, tr.images, tr.diffs, tr.terminals, tr.locations, tr.contentBlocks, tr.meta = nil, nil, nil, nil, nil, nil, nil, nil, nil
	return tr.name, shouldBump
}

func (b *bridge) bumpAsyncProgressFromTool(subagentID, toolName string, u acpToolUpdate) {
	tid := b.findActiveTaskIDForSubagent(subagentID)
	if tid == "" {
		return
	}
	label := b.resolveSubagentLabel(subagentID)
	action := toolSummaryForProgress(toolName, u)
	progress := action
	if label != "" && action != "" && label != action {
		progress = label + " · " + action
	} else if label != "" {
		progress = label
	}
	if progress == "" {
		return
	}

	target := b.activeTasks[tid]
	if target == nil {
		return
	}
	target.idlePolls = 0
	target.lastACPUpdate = b.Now()
	target.lastToolUses++
	target.lastProgress = progress
	b.emitTaskProgress(tid, progress, target.lastToolUses)
}

func toolSummaryForProgress(toolName string, u acpToolUpdate) string {
	if toolName == "run_command" && len(u.RawInput) > 0 {
		var in struct {
			ToolSummary string `json:"toolSummary"`
		}
		if json.Unmarshal(u.RawInput, &in) == nil && strings.TrimSpace(in.ToolSummary) != "" {
			return strings.TrimSpace(in.ToolSummary)
		}
	}
	return cmp.Or(strings.TrimSpace(toolName), strings.TrimSpace(u.Title))
}

func (b *bridge) emitTaskProgress(taskID, description string, toolUses int) {
	b.emitBus(bridgeproto.Header{}, bridgeproto.TaskProgressBody{
		TaskID:      taskID,
		Description: description,
		Progress:    description,
		ToolUses:    toolUses,
		Status:      "running",
	})
}

func (b *bridge) markAsyncSubagent(id string) {
	t := b.activeTasks[id]
	if t == nil {
		return
	}
	t.async = true
	b.ensureAsyncWatch()
}

func (b *bridge) ensureAsyncWatch() {
	if !b.asyncWatchRunning && b.Events != nil && b.acp != nil {
		b.asyncWatchRunning = true
		go b.watchAsyncSubagents()
	}
}

func recipientFromSendMessage(raw json.RawMessage) string {
	decoded := decodeRawToolArgs(raw)
	if decoded == nil {
		return ""
	}
	s, _ := decoded["Recipient"].(string)
	return strings.TrimSpace(s)
}

func (b *bridge) reviveSubagentOnSendMessage(callID string, tr *trackedTool) {
	id := recipientFromSendMessage(tr.rawInput)
	if !agystore.IsSessionID(id) || id == b.SessionID() {
		return
	}
	now := b.Now()
	if t := b.activeTasks[id]; t != nil {
		t.idlePolls = 0
		t.failPolls = 0
		t.revivedAt = now
		return
	}
	meta, known := b.knownSubagents[id]
	if !known {
		if b.agyDir == "" || !agystore.IsSessionID(b.SessionID()) {
			return
		}
		desc, agentType, ok := b.getAgentTreeReader().FindChildMeta(b.agyDir, b.SessionID(), id)
		if !ok {
			return
		}
		meta = knownSubagent{description: desc, agentType: agentType}
	}
	if lbl := cmp.Or(strings.TrimSpace(meta.description), strings.TrimSpace(meta.agentType)); lbl != "" {
		b.cacheSubagentLabel(id, lbl)
	}
	b.registerActiveTask(&bgTask{
		id:          id,
		taskType:    "local_agent",
		description: meta.description,
		agentType:   meta.agentType,
		async:       true,
		revivedAt:   now,
	}, cmp.Or(meta.toolUseID, callID), false)
	b.ensureAsyncWatch()
}

// deferSubagentCall 把完成时没认出子代理的 invoke_subagent 交给异步轮询接着找：
// ACP 报完成时 agy 不一定已把这次的结果写进父会话记录，并行派发几个时尤其如此。
func (b *bridge) deferSubagentCall(callID string, tr *trackedTool) {
	b.unresolvedSubagents = append(b.unresolvedSubagents, &unresolvedSubagent{callID: callID, tr: tr})
	b.ensureAsyncWatch()
}

func (b *bridge) resolveUnresolvedSubagents() {
	if b.agyDir == "" {
		return
	}
	var (
		us      []*unresolvedSubagent
		calls   []agystore.SubagentCallArgs
		parent  string
		claimed map[string]bool
	)
	if !b.RunOnLoop(func() {
		parent = b.SessionID()
		claimed = maps.Clone(b.claimedSubagents)
		us = slices.Clone(b.unresolvedSubagents)
		for _, u := range us {
			calls = append(calls, subagentCallArgs(u.tr))
		}
	}) || len(us) == 0 {
		return
	}
	found := map[*unresolvedSubagent]agystore.SubagentMatch{}
	for i, m := range agystore.FindSubagentsByCalls(b.agyDir, parent, calls, claimed) {
		if m.ChildID != "" {
			found[us[i]] = m
		}
	}
	b.RunOnLoop(func() {
		kept := b.unresolvedSubagents[:0]
		for _, u := range b.unresolvedSubagents {
			if m, ok := found[u]; ok && !b.claimedSubagents[m.ChildID] {
				b.startResolvedSubagent(u, m.ChildID, m.Output)
				continue
			}
			if u.polls++; u.polls < maxUnresolvedPolls {
				kept = append(kept, u)
			}
		}
		b.unresolvedSubagents = kept
	})
}

func subagentCallArgs(tr *trackedTool) agystore.SubagentCallArgs {
	return agystore.SubagentCallArgs{Role: tr.subagentRole, TypeName: tr.subagentType, Prompt: tr.subagentPrompt}
}

func (b *bridge) startResolvedSubagent(u *unresolvedSubagent, childID, output string) {
	u.tr.subagentID = childID
	if output != "" && strings.Join(u.tr.texts, "") == "" {
		u.tr.texts = []string{output}
	}
	b.emitSubagentStarted(u.callID, u.tr)
	b.emitToolResult("", u.callID, u.tr)
	b.settleSubagentCall(u.tr, strings.Join(u.tr.texts, "\n"))
}

func (b *bridge) watchAsyncSubagents() {
	interval := b.asyncPollInterval
	if interval <= 0 {
		interval = defaultAsyncPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-b.acpDone():
			b.RunOnLoop(func() { b.asyncWatchRunning = false })
			return
		case <-ticker.C:
			if b.Closing.Load() {
				b.RunOnLoop(func() { b.asyncWatchRunning = false })
				return
			}
			b.resolveUnresolvedSubagents()
			b.pollAsyncTasks()
			if b.finishWatcherIfIdle() {
				return
			}
		}
	}
}

func (b *bridge) finishWatcherIfIdle() bool {
	idle := true
	if !b.RunOnLoop(func() {
		if !b.Closing.Load() {
			if len(b.unresolvedSubagents) > 0 {
				idle = false
				return
			}
			for range b.pendingCommands {
				idle = false
				return
			}
			for _, t := range b.activeTasks {
				if t.async {
					idle = false
					return
				}
			}
		}
		b.asyncWatchRunning = false
	}) {
		return true
	}
	return idle
}

func (b *bridge) pollAsyncTasks() {
	if b.agyDir == "" {
		return
	}
	b.discoverBackgroundCommands()
	parent, agentIDs, bashIDs := b.collectAsyncTaskIDs()
	b.pollAsyncAgentIDs(parent, agentIDs)
	b.pollAsyncBgCommandIDs(parent, bashIDs)
}

func (b *bridge) collectAsyncTaskIDs() (parent string, agentIDs, bashIDs []string) {
	b.RunOnLoop(func() {
		parent = b.SessionID()
		for id, t := range b.activeTasks {
			if !t.async {
				continue
			}
			if activeTaskType(t) == "local_bash" {
				bashIDs = append(bashIDs, id)
			} else {
				agentIDs = append(agentIDs, id)
			}
		}
	})
	return parent, agentIDs, bashIDs
}

func (b *bridge) pollAsyncAgentIDs(parent string, agentIDs []string) {
	if len(agentIDs) == 0 {
		return
	}
	reader := b.getAgentTreeReader()
	treeSnap := reader.ReadSummary(b.agyDir, parent)
	for _, id := range agentIDs {
		prog, ok := reader.ProgressFromSnapshot(b.agyDir, parent, id, treeSnap)
		if !ok {
			prog = reader.InspectProgress(b.agyDir, parent, id)
		}
		if !prog.Known {
			continue
		}
		b.RunOnLoop(func() {
			b.applyPolledProgress(id, prog)
		})
	}
}

func (b *bridge) pollAsyncBgCommandIDs(parent string, bashIDs []string) {
	if len(bashIDs) == 0 {
		return
	}
	outcomes := agystore.ParentBgCommandEnds(b.agyDir, parent, bashIDs)
	if len(outcomes) == 0 {
		return
	}
	b.RunOnLoop(func() {
		for id, status := range outcomes {
			b.finishActiveTask(id, status, "")
		}
	})
}

func inReviveGrace(now, revivedAt time.Time, prog agystore.SubagentProgress) bool {
	if revivedAt.IsZero() || now.Sub(revivedAt) >= subagentReviveGrace {
		return false
	}
	// 如果报错时间戳明显晚于唤醒时刻，说明唤醒后又新报了一次错，直接退出宽限按新错计数。
	return prog.Stopped == "" ||
		prog.Stopped == agystore.SubagentStopped ||
		(prog.Stopped == agystore.SubagentFailed && !prog.ErrorAt.After(revivedAt.Add(time.Second)))
}

func (b *bridge) applyPolledProgress(id string, prog agystore.SubagentProgress) {
	t := b.activeTasks[id]
	if t == nil {
		return
	}
	if !prog.Running {
		if prog.Stopped == agystore.SubagentKilled {
			b.finishActiveTask(id, "stopped", prog.Summary)
			return
		}
		if inReviveGrace(b.Now(), t.revivedAt, prog) {
			t.idlePolls = 0
			t.failPolls = 0
			return
		}
		if prog.Stopped == agystore.SubagentStopped {
			b.finishActiveTask(id, "stopped", prog.Summary)
			return
		}
		if prog.Stopped == agystore.SubagentFailed {
			t.idlePolls = 0
			t.failPolls++
			if t.failPolls >= asyncFailConfirmPolls {
				b.finishActiveTask(id, "failed", stoppedTaskSummary(prog))
			}
			return
		}
		t.failPolls = 0
		t.idlePolls++
		if t.idlePolls >= asyncIdleConfirmPolls {
			b.finishActiveTask(id, "completed", prog.Summary)
		}
		return
	}
	t.idlePolls = 0
	t.failPolls = 0
	t.revivedAt = time.Time{}
	changed := false
	deferProgress := !t.lastACPUpdate.IsZero() && b.Now().Sub(t.lastACPUpdate) < acpProgressDeferInterval
	if !deferProgress && prog.Progress != "" && prog.Progress != t.lastProgress {
		t.lastProgress = prog.Progress
		changed = true
	}
	if prog.ToolUses > t.lastToolUses {
		t.lastToolUses = prog.ToolUses
		changed = true
	}
	if changed {
		b.emitTaskProgress(id, t.lastProgress, t.lastToolUses)
	}
}

func (b *bridge) finishActiveTask(id, status, summary string) {
	if _, ok := b.activeTasks[id]; !ok {
		return
	}
	delete(b.activeTasks, id)
	delete(b.subagentLabels, id)
	for subID, tid := range b.subagentTask {
		if tid == id {
			delete(b.subagentTask, subID)
			delete(b.subagentLabels, subID)
		}
	}

	b.emitBus(bridgeproto.Header{}, bridgeproto.TaskCompletedBody{
		TaskID:    id,
		Status:    status,
		Summary:   strings.TrimSpace(summary),
		EndTimeMs: b.Now().UnixMilli(),
	})
	b.emitBackgroundTasksChanged()
}

type activeTaskSnap struct {
	id        string
	taskType  string
	async     bool
	revivedAt time.Time
}

type reconciledTask struct {
	id      string
	status  string
	summary string
}

func (b *bridge) reconcileActiveTasksAfterTurn(stopReason string, turnErr error) {
	var (
		snaps  []activeTaskSnap
		parent string
		now    time.Time
	)
	if !b.RunOnLoop(func() {
		parent = b.SessionID()
		now = b.Now()
		snaps = make([]activeTaskSnap, 0, len(b.activeTasks))
		for id, t := range b.activeTasks {
			snaps = append(snaps, activeTaskSnap{id: id, taskType: activeTaskType(t), async: t.async, revivedAt: t.revivedAt})
		}
	}) || len(snaps) == 0 {
		return
	}

	fallbackStatus := reconcileFallbackStatus(stopReason, turnErr)
	var (
		reader   *agystore.AgentTreeReader
		treeSnap *sessionproto.AgentTreeSnapshot
	)
	if stopReason != "cancelled" && b.agyDir != "" {
		reader = b.getAgentTreeReader()
		treeSnap = reader.ReadSummary(b.agyDir, parent)
	}
	var bashIDs []string
	for _, snap := range snaps {
		if snap.taskType == "local_bash" {
			bashIDs = append(bashIDs, snap.id)
		}
	}
	var bashOutcomes map[string]string
	if b.agyDir != "" && len(bashIDs) > 0 {
		bashOutcomes = agystore.ParentBgCommandEnds(b.agyDir, parent, bashIDs)
	}
	var toFinish []reconciledTask
	for _, snap := range snaps {
		if snap.taskType == "local_bash" {
			if st := bashOutcomes[snap.id]; st != "" {
				toFinish = append(toFinish, reconciledTask{id: snap.id, status: st})
			} else if stopReason == "cancelled" || b.agyDir == "" {
				toFinish = append(toFinish, reconciledTask{id: snap.id, status: fallbackStatus})
			}
			continue
		}
		if item, done := b.reconcileTaskSnap(reader, treeSnap, parent, now, snap, fallbackStatus); done {
			toFinish = append(toFinish, item)
		}
	}
	if len(toFinish) == 0 {
		return
	}
	b.RunOnLoop(func() {
		for _, item := range toFinish {
			b.finishActiveTask(item.id, item.status, item.summary)
		}
	})
}

func reconcileFallbackStatus(stopReason string, turnErr error) string {
	if stopReason == "cancelled" {
		return "stopped"
	}
	if turnErr != nil {
		return "failed"
	}
	return "completed"
}

func (b *bridge) reconcileTaskSnap(
	reader *agystore.AgentTreeReader,
	treeSnap *sessionproto.AgentTreeSnapshot,
	parent string,
	now time.Time,
	snap activeTaskSnap,
	fallbackStatus string,
) (reconciledTask, bool) {
	item := reconciledTask{id: snap.id, status: fallbackStatus}
	if reader == nil {
		return item, true
	}
	prog, ok := reader.ProgressFromSnapshot(b.agyDir, parent, snap.id, treeSnap)
	if !ok {
		prog = reader.InspectProgress(b.agyDir, parent, snap.id)
	}
	if prog.Running || (snap.async && !prog.Known) {
		return reconciledTask{}, false
	}
	if snap.async && inReviveGrace(now, snap.revivedAt, prog) {
		return reconciledTask{}, false
	}
	if !prog.Known {
		return item, true
	}
	item.status = "completed"
	item.summary = prog.Summary
	if prog.Stopped != "" {
		item.status, item.summary = stoppedTaskStatus(prog.Stopped), stoppedTaskSummary(prog)
	}
	return item, true
}

func stoppedTaskStatus(stopped string) string {
	switch stopped {
	case agystore.SubagentKilled, agystore.SubagentStopped:
		return "stopped"
	default:
		return "failed"
	}
}

func stoppedTaskSummary(prog agystore.SubagentProgress) string {
	if prog.Stopped == agystore.SubagentFailed && prog.Error != "" {
		return prog.Error
	}
	return prog.Summary
}

// applySubagentKill 在本会话的 manage_subagents kill / kill_all 成功后结束被终止的后台任务（kill 连同后代一起终止）。
// 被终止的子代理不会写下终态回复，不在这里标记结束的话只能等轮询从父会话记录里读到终止结果。
// 成没成和读父会话记录的那边（agystore 的 parentSubagentEnds）认同一句：结果文字带来了就看 agystore.KillSucceeded，
// 没带来时（ACP 不一定带结果文字）按没报失败算，说没成的留给轮询按记录定。
func (b *bridge) applySubagentKill(tr *trackedTool, u acpToolUpdate) {
	if u.Status == "failed" || len(b.activeTasks) == 0 {
		return
	}
	if out := toolResultText(tr, u.RawOutput); out != "" && !agystore.KillSucceeded(out) {
		return
	}
	// 按参数认是不是 manage_subagents（见 inferFromInputKeysFor）；ACP 给的名字是 manage_task 的不算，它的参数也有 Action
	var args map[string]any
	if json.Unmarshal(tr.rawInput, &args) != nil || tr.name == "manage_task" ||
		inferFromInputKeysFor(args, "", b.home, b.opts.Cwd) != "manage_subagents" {
		return
	}
	ids, all, ok := agystore.ParseKillCall(args)
	if !ok {
		return
	}
	if all {
		b.stopAllSubagentTasks()
		return
	}
	for _, id := range ids {
		b.finishActiveTask(id, "stopped", "")
	}
}

func (b *bridge) stopAllActiveTasks() {
	b.stopActiveTasks(false)
}

func (b *bridge) stopAllSubagentTasks() {
	b.stopActiveTasks(true)
}

func (b *bridge) stopActiveTasks(onlyAgents bool) {
	ids := make([]string, 0, len(b.activeTasks))
	for id, t := range b.activeTasks {
		if onlyAgents && activeTaskType(t) != "local_agent" {
			continue
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		b.finishActiveTask(id, "stopped", "")
	}
}
