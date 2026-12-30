package agybridge

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/tasks"
)

func (b *bridge) handleControlRequest(req bridgeproto.ControlRequestBody) {
	reqID := req.RequestID
	switch req.Action {
	case bridgeproto.ControlInitialize:
		b.PostConfigRPC(func() { b.controlInitialize(reqID) })
	case bridgeproto.ControlGetContextUsage:
		b.AfterConfigOnLoop(func() {
			b.replyContextUsage(reqID, b.currentModel, b.contextWindow(), b.contextTokens)
		})
	case bridgeproto.ControlGetSettings:
		b.AfterConfigOnLoop(func() {
			b.replyControlSuccess(reqID, bridgeproto.SettingsResult{
				Model:  b.currentModel,
				Effort: b.currentEffort,
			})
		})
	case bridgeproto.ControlGetUsage:
		if b.opts.UsageQuery == nil {
			b.replyControlError(reqID, "quota query unavailable")
			return
		}
		go b.controlGetUsage(reqID)
	case bridgeproto.ControlSetConfigOption:
		b.PostConfigRPC(func() { b.controlSetConfigOptionRPC(reqID, req.ConfigID, req.Value) })
	case bridgeproto.ControlSetModel:
		b.PostConfigRPC(func() { b.controlSetModelRPC(reqID, req.Model) })
	case bridgeproto.ControlSetPermissionMode:
		b.PostConfigRPC(func() { b.controlSetPermissionModeRPC(reqID, req.Mode, req.NativeMode) })
	case bridgeproto.ControlSetAllowAll:
		on := req.AllowAll != nil && *req.AllowAll
		b.controlSetAllowAll(reqID, on)
	case bridgeproto.ControlApplyFlagSettings:
		b.controlApplyFlagSettings(reqID, req)
	case bridgeproto.ControlInterrupt:
		b.controlInterrupt(reqID, req.CancelQueued)
	case bridgeproto.ControlCancelQueuedMessage:
		b.cancelQueueItem(req.CommandUUID)
		b.replyControlSuccess(reqID, nil)
	case bridgeproto.ControlRenameSession:
		b.controlRename(reqID, req.Title)
	case bridgeproto.ControlSubagentControl:
		b.controlSubagent(reqID, req.Subagent)
	case bridgeproto.ControlStopTask:
		b.replyControlError(reqID, locales.M("errAgyStopTaskUnsupported").String())
	case bridgeproto.ControlGetTaskOutput:
		go b.controlGetTaskOutput(reqID, req.TaskID)
	case bridgeproto.ControlEndSession:
		b.controlEndSession(reqID)
	default:
		b.replyControlSuccess(reqID, nil)
	}
}

func (b *bridge) controlSetConfigOptionRPC(reqID, configID, value string) {
	if strings.TrimSpace(configID) == "" {
		b.RunOnLoop(func() { b.replyControlError(reqID, "missing config_id") })
		return
	}
	if err := b.ensureSession(); err != nil {
		b.failControlRPC(reqID, err)
		return
	}
	var err error
	var modeChanged string
	switch {
	case configID == "model":
		err = b.controlSetModel(value)
	case configID == "thought_level" && strings.TrimSpace(value) == "":
		err = b.restoreDefaultEffort()
		if err == nil {
			b.RunOnLoop(func() { b.effortOverridden = false })
		}
	case configID == "mode":
		modeChanged, err = b.controlSetMode(bridgeproto.ACPModeToCanonical(value), "", value)
	default:
		err = b.setConfigOption(configID, value)
		if err == nil && configID == "thought_level" {
			b.RunOnLoop(func() { b.effortOverridden = true })
		}
	}
	if err != nil {
		b.failControlRPC(reqID, err)
		return
	}
	if b.Closing.Load() {
		return
	}
	b.RunOnLoop(func() {
		if modeChanged != "" {
			b.userMode = modeChanged
			b.emitModeStatus()
		}
		b.emitConfigOptionsUpdatedLocked()
		b.replyControlSuccess(reqID, bridgeproto.ConfigOptionsUpdatedBody{
			ConfigOptions: slices.Clone(b.configOptions),
			Mode:          ptrModeState(b.currentModeState()),
			CurrentModel:  b.currentModel,
			CurrentEffort: b.currentEffort,
			Models:        slices.Clone(b.models),
		})
	})
}

func ptrModeState(m bridgeproto.ModeState) *bridgeproto.ModeState { return &m }

func (b *bridge) controlSubagent(reqID string, req *bridgeproto.SubagentControlRequest) {
	if req == nil {
		b.replyControlError(reqID, "missing subagent control request")
		return
	}
	list := b.activeTaskSummariesLocked()
	switch req.Operation {
	case bridgeproto.SubagentOpList:
		b.replyControlSuccess(reqID, bridgeproto.SubagentControls{
			Model:  b.currentModel,
			Effort: b.currentEffort,
			Tasks:  list,
		})
	case bridgeproto.SubagentOpQuery:
		id := cmp.Or(req.SubagentID, req.SessionID)
		t := b.activeTasks[id]
		status := "idle"
		if t != nil {
			status = "running"
		}
		b.replyControlSuccess(reqID, bridgeproto.SubagentControls{
			CanSend: false,
			CanStop: false,
			CanKill: false,
			Model:   b.currentModel,
			Effort:  b.currentEffort,
			Status:  status,
			Tasks:   list,
		})
	default:
		b.replyControlError(reqID, locales.M("errAgyStopTaskUnsupported").String())
	}
}

func (b *bridge) activeTaskSummariesLocked() []bridgeproto.BackgroundTaskSummary {
	list := make([]bridgeproto.BackgroundTaskSummary, 0, len(b.activeTasks))
	for _, t := range b.activeTasks {
		list = append(list, bridgeproto.BackgroundTaskSummary{
			TaskID:       t.id,
			TaskType:     bridgeproto.TaskType(activeTaskType(t)),
			Description:  t.description,
			SubagentType: t.agentType,
			Status:       "running",
		})
	}
	slices.SortFunc(list, func(a, b bridgeproto.BackgroundTaskSummary) int {
		return cmp.Compare(a.TaskID, b.TaskID)
	})
	return list
}

// controlSetAllowAll 开关「本对话全部放行」（set_allow_all）：只管这个对话，不写设置文件；锁定时关了也照样开着。
func (b *bridge) controlSetAllowAll(reqID string, on bool) {
	if b.sessionReady && b.pendingAllowAll == 0 {
		b.applyAllowAllAndReply(reqID, on)
		return
	}
	b.pendingAllowAll++
	b.PostConfigRPC(func() {
		err := b.ensureSession()
		b.RunOnLoop(func() {
			b.pendingAllowAll--
			if b.Closing.Load() {
				return
			}
			if err != nil {
				b.replyControlError(reqID, err.Error())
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
	b.replyControlSuccess(reqID, map[string]any{"allow_all": curOn, "allow_all_locked": locked})
}

func (b *bridge) controlGetTaskOutput(reqID, taskID string) {
	const maxOut = tasks.MaxOutputBytes
	if _, ok := agystore.BgCommandLogPath(b.agyDir, taskID); ok {
		b.controlGetBgCommandOutput(reqID, taskID, maxOut)
		return
	}
	if !agystore.IsSessionID(taskID) {
		b.PostToLoop(func() { b.replyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
		return
	}
	path := agystore.TranscriptPath(b.agyDir, taskID)
	text, err := agystore.ReadAssistantText(path)
	if err != nil {
		b.PostToLoop(func() { b.replyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
		return
	}
	tail, total, truncated := tasks.TailUTF8(text, int64(len(text)), maxOut)
	b.PostToLoop(func() {
		b.replyTaskOutput(reqID, tail, total, truncated)
	})
}

func (b *bridge) controlGetBgCommandOutput(reqID, taskID string, maxOut int) {
	text, total, truncated, err := agystore.ReadBgCommandLogTail(b.agyDir, taskID, maxOut)
	if err == nil {
		b.PostToLoop(func() {
			b.replyTaskOutput(reqID, text, int64(total), truncated)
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
				b.replyTaskOutput(reqID, "", 0, false)
			})
			return
		}
	}
	b.PostToLoop(func() { b.replyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
}

func (b *bridge) controlInitialize(reqID string) {
	if err := b.ensureSession(); err != nil {
		if !b.Closing.Load() {
			b.PostToLoop(func() { b.replyControlError(reqID, err.Error()) })
		}
		return
	}
	var hasCmds bool
	if !b.RunOnLoop(func() { hasCmds = len(b.commands) > 0 }) {
		return
	}
	if !hasCmds {
		wait := b.commandsWait
		if wait <= 0 {
			wait = 250 * time.Millisecond
		}
		select {
		case <-b.commandsReady:
		case <-b.acpDone():
			return
		case <-time.After(wait):
		}
	}
	b.RunOnLoop(func() {
		if b.Closing.Load() {
			return
		}
		models := b.models
		if models == nil {
			models = []bridgeproto.ModelOption{}
		}
		cmds := b.commands
		if cmds == nil {
			cmds = []bridgeproto.SlashCommand{}
		}
		res := bridgeproto.InitializeResult{
			SessionID:     b.SessionID(),
			CurrentModel:  b.currentModel,
			CurrentEffort: b.currentEffort,
			Mode:          b.currentModeState(),
			ConfigOptions: slices.Clone(b.configOptions),
			Models:        models,
			Commands:      cmds,
			Capabilities:  slices.Clone(bridgeCapabilities),
			TierName:      b.tierName,
		}
		b.replyInitializeSuccess(reqID, res, b.prompts.Snapshot())
	})
}

func (b *bridge) controlGetUsage(reqID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	snap, err := b.opts.UsageQuery(ctx, b.home)
	if err != nil {
		b.PostToLoop(func() { b.replyControlError(reqID, err.Error()) })
		return
	}
	b.PostToLoop(func() { b.replyControlSuccess(reqID, snap) })
}

func (b *bridge) failControlRPC(reqID string, err error) {
	if b.Closing.Load() {
		return
	}
	b.RunOnLoop(func() { b.replyControlError(reqID, err.Error()) })
}

func (b *bridge) controlSetModelRPC(reqID, model string) {
	if err := b.ensureSession(); err != nil {
		b.failControlRPC(reqID, err)
		return
	}
	if err := b.controlSetModel(model); err != nil {
		b.failControlRPC(reqID, err)
		return
	}
	if b.Closing.Load() {
		return
	}
	b.RunOnLoop(func() {
		b.emitConfigOptionsUpdatedLocked()
		b.replyControlSuccess(reqID, nil)
	})
}

func (b *bridge) controlSetPermissionModeRPC(reqID, mode, nativeMode string) {
	if err := b.ensureSession(); err != nil {
		b.failControlRPC(reqID, err)
		return
	}
	canon, err := b.controlSetMode(mode, nativeMode, mode)
	if err != nil {
		b.failControlRPC(reqID, err)
		return
	}
	if b.Closing.Load() || canon == "" {
		return
	}
	b.RunOnLoop(func() {
		b.userMode = canon
		b.emitModeStatus()
		b.emitConfigOptionsUpdatedLocked()
		b.replyControlSuccess(reqID, nil)
	})
}

func (b *bridge) controlSetMode(mode, nativeMode, rawLabel string) (string, error) {
	var acp string
	var ok bool
	if !b.RunOnLoop(func() {
		acp, ok = b.resolveModeForACP(mode, nativeMode)
	}) {
		return "", nil
	}
	if !ok {
		return "", errors.New("unknown permission mode: " + rawLabel)
	}
	if err := b.setConfigOption("mode", acp); err != nil {
		return "", err
	}
	return bridgeproto.ACPModeToCanonical(acp), nil
}

func (b *bridge) controlSetModel(model string) error {
	isDefault := model == "" || model == "default"
	val := model
	var effortOverridden bool
	if !b.RunOnLoop(func() {
		effortOverridden = b.effortOverridden
		if isDefault {
			val = b.defaultModel
		}
	}) {
		return nil
	}
	if val == "" {
		return nil
	}
	if err := b.setConfigOption("model", val); err != nil {
		return err
	}
	if isDefault {
		if !b.RunOnLoop(func() { b.effortOverridden = false }) {
			return nil
		}
		effortOverridden = false
	}
	if !effortOverridden {
		// 模型切换已提交且无法原子回滚，默认思考强度同步按尽力而为处理，避免上层误回滚已提交的模型变更。
		_ = b.restoreDefaultEffort()
	}
	return nil
}

func (b *bridge) controlApplyFlagSettings(reqID string, req bridgeproto.ControlRequestBody) {
	var rawEffort string
	hasEffort := false

	if req.EffortLevel != nil {
		hasEffort = true
		rawEffort = strings.TrimSpace(*req.EffortLevel)
	}
	var rawPermsObj struct {
		Allow []string `json:"allow"`
		Ask   []string `json:"ask"`
		Deny  []string `json:"deny"`
	}
	hasRawPerms := false
	rawPermsNull := false
	if len(req.RawSettings) > 0 {
		var fields map[string]json.RawMessage
		if json.Unmarshal(req.RawSettings, &fields) == nil {
			if re, ok := fields["effortLevel"]; ok && !hasEffort {
				hasEffort = true
				var lv string
				_ = json.Unmarshal(re, &lv)
				rawEffort = strings.TrimSpace(lv)
			}
			if rawPerms, ok := fields["permissions"]; ok {
				rawPermsNull = bytes.Equal(bytes.TrimSpace(rawPerms), []byte("null"))
				if json.Unmarshal(rawPerms, &rawPermsObj) == nil {
					hasRawPerms = true
				}
			}
		}
	}

	reuseDefaultSettings := bridgekit.CleanCliDirName(b.opts.CliDirName) == ""
	if req.AllowRules != nil || req.DenyRules != nil {
		deny := bridgekit.ParsePermRules(req.DenyRules)
		if req.DenyRules != nil && req.AllowRules == nil && !hasRawPerms && reuseDefaultSettings {
			deny = bridgekit.MergePermRules(b.readLocalDenyRules(), deny)
		}
		b.deniedTools = deny
		b.askTools = nil
		b.allowedTools = bridgekit.ParsePermRules(req.AllowRules)
	}
	if hasRawPerms {
		if req.AllowRules == nil && req.DenyRules == nil {
			deny := bridgekit.ParsePermRules(rawPermsObj.Deny)
			if !rawPermsNull && rawPermsObj.Deny != nil && rawPermsObj.Allow == nil && rawPermsObj.Ask == nil && reuseDefaultSettings {
				deny = bridgekit.MergePermRules(b.readLocalDenyRules(), deny)
			}
			b.deniedTools = deny
			b.allowedTools = bridgekit.ParsePermRules(rawPermsObj.Allow)
		}
		b.askTools = bridgekit.ParsePermRules(rawPermsObj.Ask)
	}

	if hasEffort {
		b.PostConfigRPC(func() {
			if err := b.applyEffortValue(rawEffort); err != nil {
				b.failControlRPC(reqID, err)
				return
			}
			if b.Closing.Load() {
				return
			}
			b.RunOnLoop(func() {
				b.emitConfigOptionsUpdatedLocked()
				b.replyControlSuccess(reqID, nil)
			})
		})
		return
	}
	b.replyControlSuccess(reqID, nil)
}

func (b *bridge) applyEffortValue(lv string) error {
	if err := b.ensureSession(); err != nil {
		return err
	}
	if lv != "" {
		if err := b.setConfigOption("thought_level", lv); err != nil {
			return err
		}
		b.RunOnLoop(func() { b.effortOverridden = true })
		return nil
	}
	if err := b.restoreDefaultEffort(); err != nil {
		return err
	}
	b.RunOnLoop(func() { b.effortOverridden = false })
	return nil
}

func (b *bridge) restoreDefaultEffort() error {
	var curEffort, target string
	if !b.RunOnLoop(func() {
		curEffort = b.currentEffort
		target = b.defaultEffortForModelLocked(b.currentModel)
	}) {
		return nil
	}
	if target != "" && target != curEffort {
		return b.setConfigOption("thought_level", target)
	}
	return nil
}

func (b *bridge) controlInterrupt(reqID string, cancelQueued bool) {
	if cancelQueued {
		b.cancelAllQueue()
		b.cancelPendingStepSteersLocked()
	}
	if b.activeTurn != nil {
		b.activeTurn.interrupted = true
	}
	b.cancelPendingPrompts(true)
	if b.curStream != nil && b.curStream.outOfTurn {
		b.finishOutOfTurnLocked(bridgeproto.StopReasonCancelled)
	}
	sid := b.SessionID()
	if sid == "" {
		b.replyControlSuccess(reqID, nil)
		return
	}
	go func() {
		_ = b.acp.Notify("session/cancel", map[string]any{"sessionId": sid})
		b.PostToLoop(func() { b.replyControlSuccess(reqID, nil) })
	}()
}

// controlRename 同步改名到桥接内存态（agy acp 无重命名 RPC）。
func (b *bridge) controlRename(reqID, title string) {
	b.title = strings.TrimSpace(title)
	b.userRenamed = b.title != ""
	b.replyControlSuccess(reqID, nil)
}

func (b *bridge) controlEndSession(reqID string) {
	b.Closing.Store(true)
	b.stopOutOfTurnTimerLocked()
	b.cancelPendingPrompts(true)
	go func() {
		b.cleanupSession(true)
		b.RunOnLoop(func() { b.replyControlSuccess(reqID, nil) })
		b.RequestExit(0)
	}()
}
