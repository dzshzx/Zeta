package agybridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/locales"
)

func (b *bridge) inboundHandler() bridgekit.InboundHandler {
	return bridgekit.InboundHandler{
		Cwd:               b.opts.Cwd,
		OnControlRequest:  b.handleControlRequest,
		OnPromptResponse:  b.handlePromptResponse,
		BeforeBashCommand: func() { b.prompted = true },
		OnUserMessage:     b.handleUserMessage,
	}
}

func (b *bridge) handleControlRequest(reqID string, rawReq json.RawMessage) {
	var req struct {
		Subtype     string          `json:"subtype"`
		Model       string          `json:"model"`
		Mode        string          `json:"mode"`
		Title       string          `json:"title"`
		TaskID      string          `json:"task_id"`
		MessageUUID string          `json:"message_uuid"`
		SendNow     bool            `json:"send_now"`
		Settings    json.RawMessage `json:"settings"`
		AllowAll    bool            `json:"allow_all"`
	}
	if json.Unmarshal(rawReq, &req) != nil {
		b.ReplyControlError(reqID, "invalid control request")
		return
	}
	switch req.Subtype {
	case "initialize":
		b.PostConfigRPC(func() { b.controlInitialize(reqID) })
	case "get_context_usage":
		b.AfterConfigOnLoop(func() {
			b.ReplyContextUsage(reqID, b.currentModel, b.contextWindow(), b.contextTokens)
		})
	case "get_settings":
		b.AfterConfigOnLoop(func() {
			b.ReplyControlSuccess(reqID, map[string]any{"applied": map[string]any{"effort": b.currentEffort}})
		})
	case "get_usage":
		if b.opts.UsageQuery == nil {
			b.ReplyControlError(reqID, "quota query unavailable")
			return
		}
		go b.controlGetUsage(reqID)
	case "set_model":
		b.PostConfigRPC(func() { b.controlSetModelRPC(reqID, req.Model) })
	case "set_permission_mode":
		b.PostConfigRPC(func() { b.controlSetPermissionModeRPC(reqID, req.Mode) })
	case "set_allow_all":
		b.controlSetAllowAll(reqID, req.AllowAll)
	case "apply_flag_settings":
		b.controlApplyFlagSettings(reqID, req.Settings)
	case "interrupt":
		b.controlInterrupt(reqID, req.SendNow, req.MessageUUID)
	case "cancel_async_message":
		b.queue.Cancel(req.MessageUUID, b.Emit)
		b.ReplyControlSuccess(reqID, map[string]any{})
	case "rename_session":
		b.controlRename(reqID, req.Title)
	case "stop_task":
		b.ReplyControlError(reqID, locales.M("errAgyStopTaskUnsupported").String())
	case "get_task_output":
		go b.controlGetTaskOutput(reqID, req.TaskID)
	case "end_session":
		b.controlEndSession(reqID)
	default:
		b.ReplyControlSuccess(reqID, map[string]any{})
	}
}

// controlSetAllowAll 开关「本对话全部放行」（set_allow_all）：只管这个对话，不写设置文件；锁定时关了也照样开着。
// 会话已就绪且前面没有排队中的开关时就在事件循环上立即生效，确保紧随其后的确认请求立即可见；
// 否则先在 configRPC 上建好会话再回到事件循环生效。
func (b *bridge) controlSetAllowAll(reqID string, on bool) {
	if b.sessionReady && b.pendingAllowAll == 0 {
		b.applyAllowAllAndReply(reqID, on)
		return
	}
	b.pendingAllowAll++
	b.PostConfigRPC(func() {
		_ = b.ensureSession()
		b.RunOnLoop(func() {
			b.pendingAllowAll--
			if b.Closing.Load() {
				return
			}
			b.applyAllowAllAndReply(reqID, on)
		})
	})
}

func (b *bridge) applyAllowAllAndReply(reqID string, on bool) {
	b.allowAll = on
	b.emitModeStatus()
	curOn, locked := b.allowAllState()
	b.ReplyControlSuccess(reqID, map[string]any{"allow_all": curOn, "allow_all_locked": locked})
}

func (b *bridge) controlGetTaskOutput(reqID, taskID string) {
	const maxOut = 8192
	if _, ok := agystore.BgCommandLogPath(b.agyDir, taskID); ok {
		b.controlGetBgCommandOutput(reqID, taskID, maxOut)
		return
	}
	if !agystore.IsSessionID(taskID) {
		b.PostToLoop(func() { b.ReplyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
		return
	}
	path := agystore.TranscriptPath(b.agyDir, taskID)
	text, err := agystore.ReadAssistantText(path)
	if err != nil {
		b.PostToLoop(func() { b.ReplyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
		return
	}
	total := len(text)
	truncated := false
	if len(text) > maxOut {
		text = text[len(text)-maxOut:]
		truncated = true
	}
	b.PostToLoop(func() {
		b.ReplyControlSuccess(reqID, map[string]any{
			"output":      text,
			"total_bytes": total,
			"truncated":   truncated,
		})
	})
}

func (b *bridge) controlGetBgCommandOutput(reqID, taskID string, maxOut int) {
	text, total, truncated, err := agystore.ReadBgCommandLogTail(b.agyDir, taskID, maxOut)
	if err == nil {
		b.PostToLoop(func() {
			b.ReplyControlSuccess(reqID, map[string]any{
				"output":      text,
				"total_bytes": total,
				"truncated":   truncated,
			})
		})
		return
	}
	if errors.Is(err, os.ErrNotExist) {
		var active bool
		if !b.RunOnLoop(func() { active = b.activeTasks[taskID] != nil }) {
			return
		}
		if active {
			b.PostToLoop(func() {
				b.ReplyControlSuccess(reqID, map[string]any{
					"output":      "",
					"total_bytes": 0,
					"truncated":   false,
				})
			})
			return
		}
	}
	b.PostToLoop(func() { b.ReplyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
}

func (b *bridge) controlInitialize(reqID string) {
	if err := b.ensureSession(); err != nil {
		if !b.Closing.Load() {
			b.PostToLoop(func() { b.ReplyControlError(reqID, err.Error()) })
		}
		return
	}
	var hasCmds bool
	if !b.RunOnLoop(func() { hasCmds = len(b.commands) > 0 }) {
		return
	}
	if !hasCmds {
		select {
		case <-b.commandsReady:
		case <-b.acpDone():
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
	b.RunOnLoop(func() {
		if b.Closing.Load() {
			return
		}
		models := b.models
		cmds := b.commands
		if len(models) == 0 {
			models = json.RawMessage(`[]`)
		}
		if len(cmds) == 0 {
			cmds = json.RawMessage(`[]`)
		}
		allowAll, allowAllLocked := b.allowAllState()
		resp := map[string]any{
			"models":                  models,
			"commands":                cmds,
			"current_permission_mode": b.effectiveMode(),
			"allow_all":               allowAll,
			"allow_all_locked":        allowAllLocked,
			"capabilities":            bridgeCapabilities,
		}
		if b.currentModel != "" {
			resp["current_model"] = b.currentModel
		}
		b.ReplyInitializeSuccess(reqID, resp, b.prompts.Snapshot())
	})
}

func (b *bridge) controlGetUsage(reqID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	raw, err := b.opts.UsageQuery(ctx, b.home)
	if err != nil {
		b.PostToLoop(func() { b.ReplyControlError(reqID, err.Error()) })
		return
	}
	b.PostToLoop(func() { b.ReplyControlSuccess(reqID, raw) })
}

func (b *bridge) controlSetModelRPC(reqID, model string) {
	if err := b.ensureSession(); err == nil {
		b.controlSetModel(model)
	}
	if b.Closing.Load() {
		return
	}
	b.RunOnLoop(func() { b.ReplyControlSuccess(reqID, map[string]any{}) })
}

func (b *bridge) controlSetPermissionModeRPC(reqID, mode string) {
	if _, ok := zetaModeToACP(mode); !ok {
		b.RunOnLoop(func() { b.ReplyControlError(reqID, "unknown permission mode: "+mode) })
		return
	}
	applied := b.ensureSession() == nil
	if applied {
		b.applyPermissionModeRPC(mode)
	}
	if b.Closing.Load() {
		return
	}
	b.RunOnLoop(func() {
		if applied {
			b.emitModeStatus()
		}
		b.ReplyControlSuccess(reqID, map[string]any{})
	})
}

func (b *bridge) controlSetModel(model string) {
	isDefault := model == "" || model == "default"
	val := model
	var defEffort string
	if isDefault {
		if !b.RunOnLoop(func() {
			val = b.defaultModel
			defEffort = b.defaultEffort
		}) {
			return
		}
	}
	if val == "" {
		return
	}
	b.setConfigOption("model", val)
	if isDefault && defEffort != "" {
		var curEffort string
		b.RunOnLoop(func() { curEffort = b.currentEffort })
		if curEffort != defEffort {
			b.setConfigOption("thought_level", defEffort)
		}
	}
}

func (b *bridge) controlApplyFlagSettings(reqID string, rawSettings json.RawMessage) {
	var fields map[string]json.RawMessage
	var rawEffort json.RawMessage
	var hasEffort bool
	if json.Unmarshal(rawSettings, &fields) == nil {
		rawEffort, hasEffort = fields["effortLevel"]
		if rawPerms, ok := fields["permissions"]; ok {
			var p struct {
				Allow []string `json:"allow"`
				Deny  []string `json:"deny"`
			}
			if json.Unmarshal(rawPerms, &p) == nil {
				b.deniedTools = parsePermRules(p.Deny)
				b.allowedTools = parsePermRules(p.Allow)
			}
		}
	}
	if hasEffort {
		b.PostConfigRPC(func() {
			b.applyEffortFlag(rawEffort)
			if b.Closing.Load() {
				return
			}
			b.RunOnLoop(func() { b.ReplyControlSuccess(reqID, map[string]any{}) })
		})
		return
	}
	b.ReplyControlSuccess(reqID, map[string]any{})
}

func (b *bridge) applyEffortFlag(rawEffort json.RawMessage) {
	if err := b.ensureSession(); err != nil {
		return
	}
	var lv string
	_ = json.Unmarshal(rawEffort, &lv)
	lv = strings.TrimSpace(lv)
	if lv != "" {
		b.setConfigOption("thought_level", lv)
		return
	}
	b.restoreDefaultEffort()
}

func (b *bridge) restoreDefaultEffort() {
	var curModel, curEffort, defModel, defEffort string
	var cat agystore.ModelCatalog
	if !b.RunOnLoop(func() {
		curModel, curEffort = b.currentModel, b.currentEffort
		defModel, defEffort = b.defaultModel, b.defaultEffort
		cat = b.catalog
	}) {
		return
	}
	target := ""
	if curModel == defModel && defEffort != "" {
		target = defEffort
	} else if m, ok := cat.FindBase(curModel); ok {
		target = m.DefaultEffort
	}
	if target != "" && target != curEffort {
		b.setConfigOption("thought_level", target)
	}
}

func (b *bridge) controlInterrupt(reqID string, sendNow bool, msgUUID string) {
	if sendNow {
		b.controlSteer(reqID, msgUUID)
		return
	}
	b.cancelPendingPrompts(true)
	if b.curStream != nil && b.curStream.outOfTurn {
		b.finishOutOfTurnLocked("cancelled")
	}
	sid := b.SessionID()
	if sid == "" {
		b.ReplyControlSuccess(reqID, map[string]any{})
		return
	}
	go func() {
		_ = b.acp.Notify("session/cancel", map[string]any{"sessionId": sid})
		b.PostToLoop(func() { b.ReplyControlSuccess(reqID, map[string]any{}) })
	}()
}

func (b *bridge) controlSteer(reqID, msgUUID string) {
	if !b.canSteerActiveTurnLocked() {
		b.ReplyControlSuccess(reqID, map[string]any{"send_now": "nothing_waiting"})
		return
	}
	q, ok := b.queue.TakeMatch(func(item queuedPrompt) bool {
		if item.Clear {
			return false
		}
		return msgUUID == "" || item.UUID == msgUUID
	})
	if !ok {
		b.ReplyControlSuccess(reqID, map[string]any{"send_now": "nothing_waiting"})
		return
	}
	b.startSteeringTurnLocked(reqID, q)
}

// canSteerActiveTurnLocked 判断当前是否可以向进行中的轮次并发发送 steering prompt：
// 要求已有活跃非 /clear 轮次、会话已就绪、未排队 /clear、且不在 swarm 抢占交接期间。
func (b *bridge) canSteerActiveTurnLocked() bool {
	if b.activeTurn == nil || b.activeTurn.q.Clear || b.activeTurn.finished {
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

// startSteeringTurnLocked 将当前活跃轮次的归属交棒给 steering prompt：
// 原 prompt 继续在后台等到 ACP 返回 end_turn（不收尾整轮），共享同一条 turnStream 以承接进行中的工具结果，
// 先关闭当前文字/思考块并推进消息号，使插话后的模型输出排在插话用户消息之后。
func (b *bridge) startSteeringTurnLocked(reqID string, q queuedPrompt) {
	prev := b.activeTurn
	prev.steered = true
	prev.stream.CloseOpenBlock()
	prev.stream.AdvanceMsg()
	b.ReplyControlSuccess(reqID, map[string]any{"send_now": "delivering"})
	if q.UUID != "" {
		b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": q.UUID, "state": "started"})
	}
	t := &turnState{
		seq:    prev.seq,
		q:      q,
		stream: prev.stream,
		start:  prev.start,
		sid:    b.SessionID(),
	}
	b.activeTurn = t
	b.inFlightTurns++
	go b.runConcurrentPromptTurn(t)
}

func (b *bridge) controlRename(reqID, title string) {
	sid := b.SessionID()
	b.title = title
	if sid != "" && strings.TrimSpace(title) != "" {
		_ = agystore.Rename(b.agyDir, sid, strings.TrimSpace(title))
	}
	b.ReplyControlSuccess(reqID, map[string]any{})
}

func (b *bridge) controlEndSession(reqID string) {
	b.Closing.Store(true)
	b.stopOutOfTurnTimerLocked()
	b.cancelPendingPrompts(true)
	go func() {
		b.cleanupSession(true)
		b.RunOnLoop(func() { b.ReplyControlSuccess(reqID, map[string]any{}) })
		b.RequestExit(0)
	}()
}
