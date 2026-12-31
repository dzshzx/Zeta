package agybridge

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

type acpUpdateEnvelope struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

type acpUpdateHeader struct {
	SessionUpdate string `json:"sessionUpdate"`
}

type acpChunkUpdate struct {
	MessageID string `json:"messageId"`
	Content   struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type acpToolLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

type acpToolUpdate struct {
	ToolCallID string            `json:"toolCallId"`
	Name       string            `json:"name"`
	Title      string            `json:"title"`
	Kind       string            `json:"kind"`
	Status     string            `json:"status"`
	RawInput   json.RawMessage   `json:"rawInput"`
	RawOutput  json.RawMessage   `json:"rawOutput"`
	Content    []acpToolBlock    `json:"content"`
	Locations  []acpToolLocation `json:"locations"`
	Meta       map[string]any    `json:"_meta"`
}

type acpToolBlock struct {
	Type       string  `json:"type"` // "content" | "diff" | "terminal"
	Path       string  `json:"path,omitempty"`
	OldText    *string `json:"oldText,omitempty"`
	NewText    string  `json:"newText,omitempty"`
	TerminalID string  `json:"terminalId,omitempty"`
	Command    string  `json:"command,omitempty"`
	Cwd        string  `json:"cwd,omitempty"`
	Output     string  `json:"output,omitempty"`
	Truncated  bool    `json:"truncated,omitempty"`
	ExitCode   *int    `json:"exitCode,omitempty"`
	Signal     string  `json:"signal,omitempty"`
	Content    struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
		URI      string `json:"uri,omitempty"`
	} `json:"content"`
}

type acpUsageUpdate struct {
	Meta struct {
		Antigravity struct {
			TurnUsage *acpUsage `json:"turnUsage"`
		} `json:"antigravity"`
	} `json:"_meta"`
	Used int64 `json:"used"`
	Size int64 `json:"size"`
}

type acpInfoUpdate struct {
	Title string `json:"title"`
}

type acpCommandsUpdate struct {
	AvailableCommands []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Input       *struct {
			Hint string `json:"hint"`
		} `json:"input"`
	} `json:"availableCommands"`
}

type acpConfigUpdate struct {
	ConfigOptions []acpConfigOption `json:"configOptions"`
}

type acpPlanEntry struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority,omitempty"`
}

type acpPlanUpdate struct {
	Entries []acpPlanEntry `json:"entries"`
}

// toolImage 是工具结果里的一张图：ACP 推来的带着数据（mediaType、data），agy 存到磁盘的只有位置 ref（见 fillToolImagesFromDisk）。
type toolImage struct {
	mediaType string
	data      string
	ref       string
}

type bgTask struct {
	id            string
	taskType      string
	noExitCode    bool
	oneShotTimer  bool
	description   string
	agentType     string
	async         bool
	idlePolls     int
	failPolls     int
	revivedAt     time.Time
	lastACPUpdate time.Time
	lastProgress  string
	lastToolUses  int
}

type trackedTool struct {
	backgroundID     string
	name             string
	lastRawName      string
	title            string
	kind             string
	status           bridgeproto.ToolStatus
	callSent         bool
	inputSent        bool
	inputSynthesized bool
	done             bool
	rawInput         json.RawMessage
	rawOutput        json.RawMessage
	meta             json.RawMessage
	locations        []bridgeproto.ToolLocation
	diffs            []bridgeproto.ToolDiff
	terminals        []bridgeproto.ToolTerminalBlock
	contentBlocks    []bridgeproto.ToolContentBlock
	texts            []string
	textsCleaned     bool
	failed           bool
	images           []toolImage
	subagentID       string
	subagentDesc     string
	subagentType     string
	subagentRole     string
	subagentPrompt   string
	subagentStarted  bool
}

type agyStepTimer struct {
	usage.StepTimer
	settledTurnOut int64
}

// Antigravity 上报累计用量。没有新增输出时只结算首字延迟。
func (st *agyStepTimer) settleOutput(now, totalOut int64) usage.StepTiming {
	stepOut := totalOut - st.settledTurnOut
	if stepOut <= 0 {
		return st.TakeTTFT()
	}
	st.settledTurnOut = totalOut
	return st.Settle(now, stepOut)
}

type turnStream struct {
	*bridgekit.StreamEmitter
	tools                 map[string]*trackedTool
	outOfTurn             bool
	turnUsage             *acpUsage
	startedAt             time.Time
	idleGen               int
	usedSwarm             bool
	waitingAfterSwarmWait bool
	waitingAfterText      bool
	lastMessageID         string
	timing                agyStepTimer
}

func (ts *turnStream) hasRunningTool() bool {
	for _, tr := range ts.tools {
		if !tr.done {
			return true
		}
	}
	return false
}

func (ts *turnStream) isCoordinatorWaiting() bool {
	return !ts.hasRunningTool() && (ts.waitingAfterSwarmWait || ts.waitingAfterText)
}

func (b *bridge) newTurnStream() *turnStream {
	return &turnStream{
		StreamEmitter: bridgekit.NewStreamEmitter(&b.bus, b.ids.Next("agy-turn-"), func() string { return b.currentModel }),
		tools:         map[string]*trackedTool{},
	}
}

func (b *bridge) handleACPNotify(method string, params json.RawMessage) {
	if method != "session/update" {
		return
	}
	var env acpUpdateEnvelope
	if json.Unmarshal(params, &env) != nil || len(env.Update) == 0 {
		return
	}
	var hdr acpUpdateHeader
	if json.Unmarshal(env.Update, &hdr) != nil {
		return
	}
	switch hdr.SessionUpdate {
	case "agent_thought_chunk":
		if b.bufferIfPreempting(params) {
			return
		}
		b.onTextOrThoughtChunk(env.Update, "thinking")
	case "agent_message_chunk":
		if b.bufferIfPreempting(params) {
			return
		}
		b.onTextOrThoughtChunk(env.Update, "text")
	case "tool_call", "tool_call_update":
		if b.preemptedTurn != nil && b.pendingTurn != nil && !b.isSubagentToolUpdate(env.SessionID, env.Update) && b.bufferIfPreempting(params) {
			return
		}
		b.onToolUpdateInSession(env.SessionID, env.Update)
	case "plan":
		if b.bufferIfPreempting(params) {
			return
		}
		b.onPlanUpdate(env.Update)
	case "usage_update":
		if b.bufferIfPreempting(params) {
			return
		}
		b.onUsageUpdate(env.Update)
	case "session_info_update":
		b.onSessionInfoUpdate(env.Update)
	case "available_commands_update":
		b.onCommandsUpdate(env.Update)
	case "config_option_update":
		b.onConfigOptionUpdate(env.Update)
	}
}

func (b *bridge) onConfigOptionUpdate(raw json.RawMessage) {
	var cu acpConfigUpdate
	if json.Unmarshal(raw, &cu) != nil {
		return
	}
	prevMode, prevModel, prevEffort := b.effectiveMode(), b.currentModel, b.currentEffort
	b.applyConfigOptions(cu.ConfigOptions)
	b.emitConfigOptionsUpdatedLocked()
	if b.effectiveMode() != prevMode {
		b.emitModeStatus()
	}
	sid := b.SessionID()
	if sid == "" || (b.currentModel == prevModel && b.currentEffort == prevEffort) {
		return
	}
	b.PostConfigRPC(func() {
		var curSID, curModel, curEffort string
		if !b.RunOnLoop(func() {
			if b.Closing.Load() {
				return
			}
			curSID, curModel, curEffort = b.SessionID(), b.currentModel, b.currentEffort
		}) || curSID == "" || curSID != sid {
			return
		}
		b.saveModelEffortMeta(curSID, curModel, curEffort)
	})
}

func (b *bridge) bufferIfPreempting(params json.RawMessage) bool {
	if b.preemptedTurn == nil || b.pendingTurn == nil {
		return false
	}
	b.pendingUpdates = append(b.pendingUpdates, append(json.RawMessage(nil), params...))
	return true
}

func (b *bridge) ensureActiveStreamLocked() *turnStream {
	if b.curStream != nil {
		return b.curStream
	}
	if b.activeTurn != nil || b.inFlightTurns > 0 {
		return nil
	}
	return b.startOutOfTurnStreamLocked()
}

func (b *bridge) flushHandedOffStepSteersLocked(ts *turnStream) {
	if b.stepInjectHandedOff && !ts.hasRunningTool() {
		b.flushPendingStepSteersLocked()
	}
}

func (b *bridge) onTextOrThoughtChunk(raw json.RawMessage, kind string) {
	var u acpChunkUpdate
	if json.Unmarshal(raw, &u) != nil || u.Content.Text == "" {
		return
	}
	ts := b.ensureActiveStreamLocked()
	if ts == nil {
		return
	}
	if b.stepInjectHandedOff {
		b.flushPendingStepSteersLocked()
	}
	if u.MessageID != "" && !ts.outOfTurn {
		ts.lastMessageID = u.MessageID
	}
	if kind == "text" {
		ts.waitingAfterText = true
	} else {
		ts.waitingAfterText = false
		ts.waitingAfterSwarmWait = false
	}
	if ts.outOfTurn {
		b.touchOutOfTurnLocked()
	}
	ts.timing.RecordToken(b.Now().UnixMilli())
	ts.WriteDelta(kind, u.Content.Text)
}

func (b *bridge) isSubagentToolUpdate(sessionID string, raw json.RawMessage) bool {
	var u struct {
		ToolCallID string         `json:"toolCallId"`
		Meta       map[string]any `json:"_meta"`
	}
	if json.Unmarshal(raw, &u) != nil || strings.TrimSpace(u.ToolCallID) == "" {
		return false
	}
	return b.resolvePromptAgentID(sessionID, strings.TrimSpace(u.ToolCallID), u.Meta) != ""
}

func normalizeToolStatus(raw string) bridgeproto.ToolStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pending":
		return bridgeproto.ToolPending
	case "in_progress", "in-progress", "running":
		return bridgeproto.ToolInProgress
	case "completed", "done":
		return bridgeproto.ToolCompleted
	case "failed", "error":
		return bridgeproto.ToolFailed
	case "cancelled", "canceled":
		return bridgeproto.ToolCancelled
	default:
		return bridgeproto.ToolPending
	}
}

func isTerminalToolStatus(s bridgeproto.ToolStatus) bool {
	return s == bridgeproto.ToolCompleted || s == bridgeproto.ToolFailed || s == bridgeproto.ToolCancelled
}

func (b *bridge) onToolUpdate(raw json.RawMessage) {
	b.onToolUpdateInSession("", raw)
}

func (b *bridge) onToolUpdateInSession(sessionID string, raw json.RawMessage) {
	var u acpToolUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	u.ToolCallID = strings.TrimSpace(u.ToolCallID)
	if u.ToolCallID == "" {
		return
	}
	if subagentID := b.resolvePromptAgentID(sessionID, u.ToolCallID, u.Meta); subagentID != "" {
		toolName, shouldBump, countTool := b.onSubagentToolUpdate(subagentID, u)
		if shouldBump {
			b.bumpAsyncProgressFromTool(subagentID, toolName, u, countTool)
		}
		return
	}
	ts := b.ensureActiveStreamLocked()
	if ts == nil {
		return
	}
	tr, exists := ts.tools[u.ToolCallID]
	if !exists && b.stepInjectHandedOff {
		b.flushPendingStepSteersLocked()
	} else {
		b.flushHandedOffStepSteersLocked(ts)
	}
	ts.waitingAfterText = false
	ts.waitingAfterSwarmWait = false
	if ts.outOfTurn {
		b.touchOutOfTurnLocked()
	}

	if !exists {
		ts.timing.LockEnd(b.Now().UnixMilli())
		ts.CloseOpenBlock()
		tr = &trackedTool{status: normalizeToolStatus(u.Status)}
		ts.tools[u.ToolCallID] = tr
	} else {
		ts.CloseOpenBlock()
	}
	b.mergeToolFields(ts, u.ToolCallID, tr, u, exists)
}

func (b *bridge) mergeToolFields(ts *turnStream, callID string, tr *trackedTool, u acpToolUpdate, existed bool) {
	dirty := b.absorbToolUpdate(tr, u)
	if agystore.IsSwarmTool(tr.name) {
		ts.usedSwarm = true
	}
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
		initStatus := tr.status
		if finished {
			initStatus = bridgeproto.ToolInProgress
		}
		b.emitBus(bridgeproto.Header{}, bridgeproto.ToolCallBody{
			ToolCallID: callID,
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
		}
		body := bridgeproto.ToolUpdateBody{
			ToolCallID:       callID,
			Name:             tr.name,
			Title:            tr.title,
			Kind:             tr.kind,
			Status:           cmp.Or(tr.status, bridgeproto.ToolInProgress),
			RawInput:         normalizeInputObj(tr.rawInput),
			RawOutput:        tr.rawOutput,
			SubagentID:       tr.subagentID,
			BackgroundTaskID: tr.backgroundID,
			Meta:             tr.meta,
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
		b.emitBus(bridgeproto.Header{}, body)
	} else if existed && !tr.done && (!tr.inputSent || dirty.input || dirty.locations) && len(tr.rawInput) > 0 {
		b.emitToolUpdate("", callID, tr, bridgeproto.ToolInProgress, dirty.locations)
	}

	if tr.name == "invoke_subagent" && finished && !tr.done {
		b.fillSubagentFromTranscript(tr, u)
	} else if (agystore.IsSwarmTool(tr.name) || tr.name == "manage_task" || tr.name == "run_workflow") && finished && !tr.done {
		b.fillSwarmToolFromTranscript(callID, tr, u)
	}
	if finished && !tr.done {
		b.fillToolImagesFromDisk(callID, tr, u.RawOutput)
		b.claimSwarmOutputs(false)
	}
	if tr.name == "invoke_subagent" && tr.subagentID != "" && !tr.subagentStarted {
		b.emitSubagentStarted(callID, tr)
	}
	if !finished && isBackgroundableTaskTool(tr.name) && len(tr.rawInput) > 0 && b.agyDir != "" {
		b.invalidateBgDiscoverLocked()
		b.ensureAsyncWatch()
	}
	if !finished || tr.done {
		return
	}
	tr.done = true
	if base, ok := harnessdef.SwarmBaseName(tr.name); ok && base == "swarm_wait" {
		ts.waitingAfterSwarmWait = true
	}
	b.emitFinishedToolResult(callID, tr, u)
	b.applySubagentKill(tr, u)
	if tr.name == "send_message" && !tr.failed {
		b.reviveSubagentOnSendMessage(callID, tr)
	}
	ts.AdvanceMsg()
	if !ts.hasRunningTool() {
		if base, ok := harnessdef.SwarmBaseName(tr.name); !ok || base != "swarm_wait" {
			ts.timing.MarkRequestStart(b.Now().UnixMilli())
		}
	}
	b.flushHandedOffStepSteersLocked(ts)
}

func (b *bridge) emitToolUpdate(parentID, callID string, tr *trackedTool, status bridgeproto.ToolStatus, includeLocations bool) {
	body := bridgeproto.ToolUpdateBody{
		ToolCallID:       callID,
		Name:             tr.name,
		Title:            tr.title,
		Kind:             tr.kind,
		Status:           status,
		SubagentID:       tr.subagentID,
		BackgroundTaskID: tr.backgroundID,
		Meta:             tr.meta,
	}
	if len(tr.rawInput) > 0 {
		tr.inputSent = true
		body.RawInput = normalizeInputObj(tr.rawInput)
	}
	if includeLocations {
		body.Locations = cloneLocations(tr.locations)
	}
	b.emitBus(bridgeproto.Header{ParentAgentID: parentID}, body)
}

func (b *bridge) emitBackgroundTasksChanged() {
	b.emitBus(bridgeproto.Header{}, bridgeproto.BackgroundTasksChangedBody{
		Tasks: b.activeTaskSummariesLocked(),
	})
}

func (b *bridge) emitSubagentStarted(callID string, tr *trackedTool) {
	tr.subagentStarted = true
	if b.claimedSubagents == nil {
		b.claimedSubagents = map[string]bool{}
	}
	b.claimedSubagents[tr.subagentID] = true
	if b.knownSubagents == nil {
		b.knownSubagents = map[string]knownSubagent{}
	}
	b.knownSubagents[tr.subagentID] = knownSubagent{
		toolUseID:   callID,
		description: tr.subagentDesc,
		agentType:   tr.subagentType,
	}
	b.registerActiveTask(&bgTask{
		id:          tr.subagentID,
		taskType:    "local_agent",
		description: tr.subagentDesc,
		agentType:   tr.subagentType,
	}, callID, false)
}

type toolUpdateDirty struct {
	input     bool
	locations bool
	content   bool
	diffs     bool
	terminals bool
}

func hasToolImage(imgs []toolImage, ref, mediaType, data string) bool {
	for _, img := range imgs {
		if ref != "" {
			if img.ref == ref {
				return true
			}
			continue
		}
		if img.ref == "" && img.mediaType == mediaType && img.data == data {
			return true
		}
	}
	return false
}

func (b *bridge) absorbToolUpdate(tr *trackedTool, u acpToolUpdate) toolUpdateDirty {
	var dirty toolUpdateDirty
	if t := strings.TrimSpace(u.Title); t != "" {
		tr.title = t
	}
	if k := strings.TrimSpace(u.Kind); k != "" {
		tr.kind = k
	}
	if len(u.RawOutput) > 0 && string(u.RawOutput) != "null" {
		tr.rawOutput = slices.Clone(u.RawOutput)
	}
	if len(u.Meta) > 0 {
		if rawMeta, err := json.Marshal(u.Meta); err == nil {
			tr.meta = rawMeta
		}
	}
	if len(u.Locations) > 0 && replaceToolLocations(&tr.locations, u.Locations) {
		dirty.locations = true
	}
	if hasNonEmptyJSONObject(u.RawInput) {
		if len(tr.rawInput) == 0 || !jsonValueEqual(tr.rawInput, u.RawInput) {
			dirty.input = true
			tr.rawInput = slices.Clone(u.RawInput)
		}
		tr.inputSynthesized = false
	} else if len(tr.rawInput) == 0 || (tr.inputSynthesized && dirty.locations) {
		if raw := synthesizePathInput(u.Locations); len(raw) > 0 {
			if !bytes.Equal(tr.rawInput, raw) {
				dirty.input = true
				tr.rawInput = raw
			}
			tr.inputSynthesized = true
		}
	}
	b.refreshToolName(tr, u, dirty.input)

	var blockTexts []string
	var newContent []bridgeproto.ToolContentBlock
	for _, blk := range u.Content {
		switch blk.Type {
		case "diff":
			td := buildToolDiff(blk.Path, blk.OldText, blk.NewText)
			upsertToolDiff(&tr.diffs, td)
			dirty.diffs = true
			tdCopy := td
			newContent = append(newContent, bridgeproto.ToolContentBlock{
				Type: "diff",
				Diff: &tdCopy,
			})
		case "terminal":
			tb := bridgeproto.ToolTerminalBlock{
				TerminalID: blk.TerminalID,
				Command:    blk.Command,
				Cwd:        blk.Cwd,
				Output:     blk.Output,
				Truncated:  blk.Truncated,
				ExitCode:   cloneIntPtr(blk.ExitCode),
				Signal:     blk.Signal,
				Running:    blk.ExitCode == nil && blk.Signal == "" && !isTerminalToolStatus(normalizeToolStatus(u.Status)),
			}
			upsertToolTerminal(&tr.terminals, tb)
			dirty.terminals = true
			tbCopy := tb
			newContent = append(newContent, bridgeproto.ToolContentBlock{
				Type:     "terminal",
				Terminal: &tbCopy,
			})
		case "content":
			switch blk.Content.Type {
			case "image":
				if blk.Content.Data != "" {
					mt := cmp.Or(blk.Content.MimeType, "image/png")
					if !hasToolImage(tr.images, "", mt, blk.Content.Data) {
						tr.images = append(tr.images, toolImage{
							mediaType: mt,
							data:      blk.Content.Data,
						})
					}
					newContent = append(newContent, bridgeproto.ToolContentBlock{
						Type:      "image",
						MediaType: mt,
						Data:      blk.Content.Data,
					})
				}
			case "resource", "resource_link":
				newContent = append(newContent, bridgeproto.ToolContentBlock{
					Type:      blk.Content.Type,
					URI:       blk.Content.URI,
					MediaType: blk.Content.MimeType,
					Text:      blk.Content.Text,
				})
				if blk.Content.Text != "" {
					blockTexts = append(blockTexts, blk.Content.Text)
				}
			default:
				if blk.Content.Text != "" {
					blockTexts = append(blockTexts, blk.Content.Text)
					newContent = append(newContent, bridgeproto.ToolContentBlock{
						Type: "text",
						Text: blk.Content.Text,
					})
				}
			}
		}
	}
	if len(blockTexts) > 0 {
		tr.texts = blockTexts
	}
	if len(newContent) > 0 {
		tr.contentBlocks = newContent
		dirty.content = true
	}
	if tr.name == "invoke_subagent" {
		absorbSubagentInfo(tr, u)
	}
	return dirty
}

func explicitToolName(u acpToolUpdate) string {
	if s := strings.TrimSpace(u.Name); s != "" {
		return s
	}
	return firstMetaString(u.Meta, "toolName", "name", "tool_name")
}

func synthesizePathInput(locs []acpToolLocation) json.RawMessage {
	for _, l := range locs {
		if p := strings.TrimSpace(l.Path); p != "" {
			raw, err := json.Marshal(map[string]string{"Path": p})
			if err == nil {
				return raw
			}
			return nil
		}
	}
	return nil
}

func (b *bridge) refreshToolName(tr *trackedTool, u acpToolUpdate, dirtyInput bool) {
	rawName := explicitToolName(u)
	if tr.name == "" {
		tr.name = b.inferToolName(u)
		tr.lastRawName = rawName
		return
	}
	isMCP := tr.lastRawName == "call_mcp_tool" || tr.name == "call_mcp_tool" || strings.HasPrefix(tr.name, "mcp__")
	rawChanged := rawName != "" && rawName != tr.lastRawName
	inputNeedsInfer := dirtyInput && (tr.name == "tool" || rawName == "call_mcp_tool" || isMCP)
	if !rawChanged && !inputNeedsInfer {
		return
	}
	if rawName == "" && isMCP {
		if tr.inputSynthesized {
			return
		}
		var in map[string]any
		if json.Unmarshal(tr.rawInput, &in) != nil {
			return
		}
		if in["ServerName"] != nil && in["ToolName"] != nil {
			if name := agystore.NormalizeToolNameFor("call_mcp_tool", in, b.home, b.opts.Cwd); strings.HasPrefix(name, "mcp__") {
				tr.name = name
			}
		}
		return
	}
	if rawChanged {
		tr.lastRawName = rawName
	}
	uForName := u
	if !hasNonEmptyJSONObject(uForName.RawInput) && len(tr.rawInput) > 0 {
		uForName.RawInput = tr.rawInput
	}
	name := b.inferToolName(uForName)
	if name == "" || name == "tool" {
		return
	}
	if strings.HasPrefix(tr.name, "mcp__") && name == "call_mcp_tool" && (rawName == "" || rawName == "call_mcp_tool") {
		return
	}
	tr.name = name
}

func replaceToolLocations(dst *[]bridgeproto.ToolLocation, incoming []acpToolLocation) bool {
	next := toBridgeLocations(incoming)
	if len(next) == 0 || slices.EqualFunc(*dst, next, sameToolLocation) {
		return false
	}
	*dst = next
	return true
}

func upsertToolDiff(dst *[]bridgeproto.ToolDiff, td bridgeproto.ToolDiff) {
	if td.Path != "" {
		for i := range *dst {
			if (*dst)[i].Path == td.Path {
				(*dst)[i] = td
				return
			}
		}
	}
	*dst = append(*dst, td)
}

func upsertToolTerminal(dst *[]bridgeproto.ToolTerminalBlock, tb bridgeproto.ToolTerminalBlock) {
	if tb.TerminalID != "" {
		for i := range *dst {
			if (*dst)[i].TerminalID == tb.TerminalID {
				prev := (*dst)[i]
				if tb.Command == "" {
					tb.Command = prev.Command
				}
				if tb.Cwd == "" {
					tb.Cwd = prev.Cwd
				}
				(*dst)[i] = tb
				return
			}
		}
	}
	*dst = append(*dst, tb)
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func sameIntPtr(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func cloneLocations(src []bridgeproto.ToolLocation) []bridgeproto.ToolLocation {
	if len(src) == 0 {
		return nil
	}
	out := make([]bridgeproto.ToolLocation, len(src))
	for i, l := range src {
		out[i] = bridgeproto.ToolLocation{Path: l.Path, Line: cloneIntPtr(l.Line)}
	}
	return out
}

func cloneDiffs(src []bridgeproto.ToolDiff) []bridgeproto.ToolDiff {
	if len(src) == 0 {
		return nil
	}
	out := make([]bridgeproto.ToolDiff, len(src))
	for i, d := range src {
		cp := d
		if d.OldText != nil {
			s := *d.OldText
			cp.OldText = &s
		}
		if len(d.Hunks) > 0 {
			cp.Hunks = slices.Clone(d.Hunks)
		}
		out[i] = cp
	}
	return out
}

func cloneTerminals(src []bridgeproto.ToolTerminalBlock) []bridgeproto.ToolTerminalBlock {
	if len(src) == 0 {
		return nil
	}
	out := make([]bridgeproto.ToolTerminalBlock, len(src))
	for i, t := range src {
		cp := t
		cp.ExitCode = cloneIntPtr(t.ExitCode)
		out[i] = cp
	}
	return out
}

func buildToolContentBlocks(tr *trackedTool) []bridgeproto.ToolContentBlock {
	out := slices.Clone(tr.contentBlocks)
	seenRef := map[string]bool{}
	seenData := map[string]bool{}
	for _, blk := range out {
		if blk.Type == "image" {
			if blk.Ref != "" {
				seenRef[blk.Ref] = true
			}
			if blk.Data != "" {
				seenData[blk.Data] = true
			}
		}
	}
	for _, img := range tr.images {
		if img.ref != "" && !seenRef[img.ref] {
			seenRef[img.ref] = true
			out = append(out, bridgeproto.ToolContentBlock{Type: "image", Ref: img.ref})
		} else if img.data != "" && !seenData[img.data] {
			seenData[img.data] = true
			out = append(out, bridgeproto.ToolContentBlock{Type: "image", MediaType: img.mediaType, Data: img.data})
		}
	}
	return out
}

func absorbSubagentInfo(tr *trackedTool, u acpToolUpdate) {
	if tr.subagentDesc == "" && len(tr.rawInput) > 0 {
		var in struct {
			Role     string `json:"Role"`
			TypeName string `json:"TypeName"`
			Prompt   string `json:"Prompt"`
		}
		if json.Unmarshal(tr.rawInput, &in) == nil {
			tr.subagentRole = strings.TrimSpace(in.Role)
			tr.subagentType = strings.TrimSpace(in.TypeName)
			tr.subagentPrompt = strings.TrimSpace(in.Prompt)
			tr.subagentDesc = cmp.Or(tr.subagentRole, tr.subagentType)
		}
	}
	if tr.subagentID != "" {
		return
	}
	tr.subagentID = findSubagentUUID(u, tr.texts)
}

func findSubagentUUID(u acpToolUpdate, texts []string) string {
	for _, k := range []string{"conversationId", "conversation_id", "sessionId", "session_id", "agentId"} {
		if s, ok := u.Meta[k].(string); ok && agystore.IsSessionID(s) {
			return s
		}
	}
	for _, txt := range texts {
		if id := agystore.FindUUID(txt); id != "" {
			return id
		}
	}
	if len(u.RawOutput) > 0 {
		if id := agystore.FindUUID(string(u.RawOutput)); id != "" {
			return id
		}
	}
	return findUUIDInAny(u.Meta)
}

func findUUIDInAny(v any) string {
	switch x := v.(type) {
	case string:
		return agystore.FindUUID(x)
	case map[string]any:
		for _, val := range x {
			if id := findUUIDInAny(val); id != "" {
				return id
			}
		}
	case []any:
		for _, val := range x {
			if id := findUUIDInAny(val); id != "" {
				return id
			}
		}
	}
	return ""
}

func (b *bridge) emitFinishedToolResult(callID string, tr *trackedTool, u acpToolUpdate) {
	resText := strings.Join(tr.texts, "\n")
	if !tr.textsCleaned {
		resText = toolResultText(tr, u.RawOutput)
	}
	tr.texts = []string{resText}
	tr.failed = tr.status == bridgeproto.ToolFailed || u.Status == "failed"
	if isBackgroundableTaskTool(tr.name) {
		b.emitBackgroundableToolResult(callID, tr, resText)
		return
	}
	b.emitToolResult("", callID, tr)
	switch tr.name {
	case "manage_task":
		b.applyManageTaskUpdate(tr, resText)
		return
	case "invoke_subagent":
	default:
		return
	}
	if tr.subagentID == "" {
		if !tr.failed {
			b.deferSubagentCall(callID, tr)
		}
		return
	}
	b.settleSubagentCall(tr, resText)
}

// settleSubagentCall 按 invoke_subagent 的结果文字定已登记的子代理任务：后台派发的交给异步轮询，同步的就此结束。
func (b *bridge) settleSubagentCall(tr *trackedTool, resText string) {
	if tr.failed {
		b.finishActiveTask(tr.subagentID, "failed", "")
		return
	}
	if isAsyncSubagentLaunch(resText) {
		b.markAsyncSubagent(tr.subagentID)
		return
	}
	b.finishActiveTask(tr.subagentID, "completed", "")
}

func (b *bridge) emitToolResult(parentID, callID string, tr *trackedTool) {
	status := tr.status
	if !isTerminalToolStatus(status) {
		if tr.failed {
			status = bridgeproto.ToolFailed
		} else {
			status = bridgeproto.ToolCompleted
		}
	}
	var exitCode *int
	for _, tb := range tr.terminals {
		if tb.ExitCode != nil {
			exitCode = cloneIntPtr(tb.ExitCode)
			break
		}
	}
	b.emitBus(bridgeproto.Header{ParentAgentID: parentID}, bridgeproto.ToolResultBody{
		ToolCallID:       callID,
		Name:             tr.name,
		Title:            tr.title,
		Kind:             tr.kind,
		Status:           status,
		IsError:          tr.failed || status == bridgeproto.ToolFailed,
		ExitCode:         exitCode,
		Text:             strings.Join(tr.texts, "\n"),
		RawOutput:        tr.rawOutput,
		Locations:        cloneLocations(tr.locations),
		Content:          buildToolContentBlocks(tr),
		Diffs:            cloneDiffs(tr.diffs),
		Terminals:        cloneTerminals(tr.terminals),
		SubagentID:       tr.subagentID,
		BackgroundTaskID: tr.backgroundID,
		Meta:             tr.meta,
	})
}

func isAsyncSubagentLaunch(out string) bool {
	return strings.Contains(out, "Created the following subagent:") ||
		strings.Contains(out, `"conversationId"`)
}

func (b *bridge) onPlanUpdate(raw json.RawMessage) {
	var u acpPlanUpdate
	if json.Unmarshal(raw, &u) != nil || u.Entries == nil {
		return
	}
	entries := make([]bridgeproto.PlanEntry, 0, len(u.Entries))
	for _, entry := range u.Entries {
		content := strings.TrimSpace(entry.Content)
		if content == "" {
			continue
		}
		entries = append(entries, bridgeproto.PlanEntry{
			Content:  content,
			Status:   bridgeproto.NormalizePlanStatus(entry.Status),
			Priority: bridgeproto.PlanPriority(strings.ToLower(strings.TrimSpace(entry.Priority))),
		})
	}
	if len(u.Entries) > 0 && len(entries) == 0 {
		return
	}
	b.emitBus(bridgeproto.Header{}, bridgeproto.PlanUpdateBody{
		Entries: entries,
	})
}

func (b *bridge) onUsageUpdate(raw json.RawMessage) {
	var u acpUsageUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	var stepTiming usage.StepTiming
	var turnUsage *bridgeproto.TokenUsage
	if tu := u.Meta.Antigravity.TurnUsage; tu != nil {
		inTok, outTok, cacheRead, cacheWrite := agystore.NormalizeUsage(
			tu.InputTokens, tu.OutputTokens, tu.CachedReadTokens, tu.CachedWriteTokens, tu.ThoughtTokens,
		)
		turnUsage = &bridgeproto.TokenUsage{
			InputTokens:           inTok,
			OutputTokens:          outTok,
			ThoughtTokens:         tu.ThoughtTokens,
			CacheReadTokens:       cacheRead,
			CacheWriteTokens:      cacheWrite,
			OutputIncludesThought: true,
		}
		if ts := b.curStream; ts != nil {
			if ts.outOfTurn {
				ts.turnUsage = tu
			}
			stepTiming = ts.timing.settleOutput(b.Now().UnixMilli(), outTok)
		}
	}
	if u.Size > 0 {
		b.windowSize = u.Size
	}
	if u.Used > 0 {
		b.contextTokens = u.Used
	}
	used := b.contextTokens

	if used > 0 || turnUsage != nil || !stepTiming.Empty() {
		b.emitBus(bridgeproto.Header{}, bridgeproto.UsageUpdateBody{
			ContextUsed:   used,
			ContextWindow: b.contextWindow(),
			TurnUsage:     turnUsage,
			Model:         b.currentModel,
			Effort:        b.currentEffort,
			Timing:        toBridgeTiming(stepTiming),
		})
	}
}

func (b *bridge) onSessionInfoUpdate(raw json.RawMessage) {
	if b.userRenamed || b.Closing.Load() {
		return
	}
	var u acpInfoUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	title := sessionproto.CleanTitle(u.Title)
	if title == "" {
		return
	}
	sid := b.SessionID()
	b.title = title
	if sid != "" {
		agystore.WriteZetaMeta(b.agyDir, sid, agystore.ZetaMeta{Title: title})
	}
	b.emitBus(bridgeproto.Header{}, bridgeproto.SessionTitleChangedBody{Title: title})
}

func (b *bridge) onCommandsUpdate(raw json.RawMessage) {
	var u acpCommandsUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	cmds := make([]bridgeproto.SlashCommand, 0, len(u.AvailableCommands))
	for _, c := range u.AvailableCommands {
		if c.Name == "" || strings.HasPrefix(c.Name, "__") {
			continue
		}
		hint := ""
		if c.Input != nil && c.Input.Hint != "" {
			hint = c.Input.Hint
		} else if c.Name == "boost" {
			hint = "<task>"
		}
		cmds = append(cmds, bridgeproto.SlashCommand{
			Name:         c.Name,
			Description:  c.Description,
			ArgumentHint: hint,
			Kind:         "command",
		})
	}
	b.commands = cmds
	select {
	case b.commandsReady <- struct{}{}:
	default:
	}
	b.emitBus(bridgeproto.Header{}, bridgeproto.CommandsUpdatedBody{Commands: slices.Clone(cmds)})
}

func toolResultText(tr *trackedTool, rawOutput json.RawMessage) string {
	resText := strings.Join(tr.texts, "\n")
	if resText == "" && len(rawOutput) > 0 && string(rawOutput) != "null" {
		resText = stringifyOutput(rawOutput)
	}
	return resText
}

func (b *bridge) inferToolName(u acpToolUpdate) string {
	return inferToolNameFor(u, b.home, b.opts.Cwd)
}

func inferToolName(u acpToolUpdate) string {
	return inferToolNameFor(u, "", "")
}

func inferToolNameFor(u acpToolUpdate, home, cwd string) string {
	var (
		in       map[string]any
		inParsed bool
	)
	parseIn := func() map[string]any {
		if !inParsed {
			inParsed = true
			_ = json.Unmarshal(u.RawInput, &in)
		}
		return in
	}
	normalize := func(raw string) string {
		var args map[string]any
		if raw == "call_mcp_tool" {
			args = parseIn()
		}
		return agystore.NormalizeToolNameFor(raw, args, home, cwd)
	}
	if s := explicitToolName(u); s != "" {
		return normalize(s)
	}
	if n := inferFromInputKeysFor(parseIn(), u.Kind, home, cwd); n != "" {
		return n
	}
	t := strings.TrimSpace(u.Title)
	if t != "" && !strings.ContainsAny(t, " \t\n/") {
		return normalize(t)
	}
	switch u.Kind {
	case "execute":
		return "run_command"
	case "read":
		return "read_file"
	case "edit":
		return "edit_file"
	case "search":
		return "grep_search"
	case "fetch":
		return "search_web"
	}
	return cmp.Or(t, "tool")
}

func inferFromInputKeysFor(in map[string]any, kind, home, cwd string) string {
	if len(in) == 0 {
		return ""
	}
	switch {
	case in["questions"] != nil:
		return "AskUserQuestion"
	case in["steps"] != nil:
		return "update_steps"
	case in["plan"] != nil && kind == "other":
		return "exit_plan_mode"
	case in["TypeName"] != nil && in["Prompt"] != nil:
		return "invoke_subagent"
	case in["Recipient"] != nil && in["Message"] != nil:
		return "send_message"
	case in["TaskId"] == nil && isManageSubagentsAction(in["Action"]):
		return "manage_subagents"
	case in["TaskId"] != nil && in["Action"] != nil:
		return "manage_task"
	case in["CommandLine"] != nil:
		return "run_command"
	case in["Script"] != nil || in["ScriptPath"] != nil:
		return "run_workflow"
	case in["DurationSeconds"] != nil || in["CronExpression"] != nil:
		return "schedule"
	case (in["Target"] != nil && in["Replacement"] != nil) || (in["Path"] != nil && in["Edits"] != nil):
		return "edit_file"
	case in["Content"] != nil && in["Path"] != nil:
		return "write_file"
	case in["SearchPath"] != nil && in["Query"] != nil:
		return "grep_search"
	case in["SearchDirectory"] != nil && in["Pattern"] != nil:
		return "find_by_name"
	case in["ServerName"] != nil && in["ToolName"] != nil:
		if n := agystore.NormalizeToolNameFor("call_mcp_tool", in, home, cwd); n != "call_mcp_tool" {
			return n
		}
	case in["Path"] != nil && kind == "read":
		return "read_file"
	case in["query"] != nil || in["Query"] != nil:
		return "search_web"
	}
	return ""
}

func isManageSubagentsAction(v any) bool {
	s, _ := v.(string)
	switch strings.Trim(s, `"`) {
	case "list", "kill", "kill_all":
		return true
	}
	return false
}

func hasNonEmptyJSONObject(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return strings.HasPrefix(s, "{") && s != "{}"
}

func stringifyOutput(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		for _, k := range []string{"output", "content", "text", "result"} {
			if v, ok := m[k].(string); ok && v != "" {
				return v
			}
		}
	}
	return string(raw)
}

func (b *bridge) fillSubagentFromTranscript(tr *trackedTool, u acpToolUpdate) {
	missingText := toolResultText(tr, u.RawOutput) == ""
	if tr.subagentID != "" && !missingText {
		return
	}
	m := agystore.FindSubagentsByCalls(b.agyDir, b.SessionID(), []agystore.SubagentCallArgs{subagentCallArgs(tr)}, b.claimedSubagents)[0]
	if m.ChildID == "" || tr.subagentID != "" && tr.subagentID != m.ChildID {
		return
	}
	tr.subagentID = m.ChildID
	if missingText && m.Output != "" {
		tr.texts = []string{m.Output}
	}
}
