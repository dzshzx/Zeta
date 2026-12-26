package fastgui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Executor orchestrates multi-turn fast-GUI execution between a model Client and an Android MCPCaller.
type Executor struct {
	client *Client
	caller MCPCaller
	cfg    Config
}

// NewExecutor creates a reusable fast-GUI Executor with production-safe defaults.
func NewExecutor(client *Client, caller MCPCaller, cfg Config) *Executor {
	return &Executor{
		client: client,
		caller: caller,
		cfg:    cfg.withDefaults(),
	}
}

func (e *Executor) shouldKeepReasoning() bool {
	if e.cfg.KeepReasoning != nil {
		return *e.cfg.KeepReasoning
	}
	if e.client != nil {
		return DefaultKeepReasoning(e.client.ReasoningEffort())
	}
	return true
}

// Run executes a single task end-to-end and guarantees release_gui cleanup via a non-canceled
// trusted internal cleanup context whenever any GUI-engaging tool was attempted (skipping
// release_gui only when SkipReleaseOnSuccess is true and the task completes normally).
func (e *Executor) Run(ctx context.Context, task string) (RunResult, error) {
	res, err, _ := e.run(ctx, task)
	return res, err
}

func (e *Executor) run(ctx context.Context, task string) (res RunResult, retErr error, rawModelErr error) {
	res.EndpointName = e.cfg.EndpointName
	if e.client == nil || e.caller == nil {
		res.Status = StatusError
		res.Error = ErrEmptyConfig.Error()
		return res, ErrEmptyConfig, nil
	}

	wallStart := time.Now()
	guiTouched := false
	recordingActive := false
	releaseDone := false
	var lastSafeScreenshot *ContentBlock

	stopRecordingOnly := func() {
		if !recordingActive {
			return
		}
		stopCtx, stopCancel := context.WithTimeout(withInternalCleanup(context.WithoutCancel(ctx)), e.cfg.ReleaseTimeout)
		_, _ = e.caller.CallTool(stopCtx, "screen_record", map[string]any{"action": "stop"})
		stopCancel()
		recordingActive = false
	}

	releaseOnce := func() {
		if releaseDone {
			return
		}
		releaseDone = true
		stopRecordingOnly()
		if guiTouched && !res.ReleasedGUI {
			relCtx, relCancel := context.WithTimeout(withInternalCleanup(context.WithoutCancel(ctx)), e.cfg.ReleaseTimeout)
			if relRes, relErr := e.caller.CallTool(relCtx, "release_gui", map[string]any{"close_background": false}); relErr == nil && !relRes.IsError {
				res.ReleasedGUI = true
			}
			relCancel()
		}
	}

	defer func() {
		res.WallDuration = time.Since(wallStart)
		if res.Status == StatusNeedsUser {
			res.FinalScreenshot = nil
		} else if lastSafeScreenshot != nil && (e.cfg.ReturnFinalScreenshot || res.Status == StatusBlocked || res.Status == StatusMaxTurns) {
			cp := *lastSafeScreenshot
			res.FinalScreenshot = &cp
		}
		if res.Status == StatusCompleted && e.cfg.SkipReleaseOnSuccess {
			stopRecordingOnly()
			return
		}
		releaseOnce()
	}()

	listCtx, listCancel := context.WithTimeout(ctx, e.cfg.ToolTimeout)
	allTools, err := e.caller.ListTools(listCtx)
	listCancel()
	if err != nil {
		if ctx.Err() != nil {
			res.Status = StatusCancelled
			return res, ctx.Err(), nil
		}
		msg := sanitizeErrorSnippet(err.Error(), e.client.apiKey, maxErrorDetailRunes)
		res.Status = StatusError
		res.Error = msg
		return res, errors.New(msg), nil
	}

	filtered := FilterToolsWithOptions(allTools, FilterOptions{
		AllowAll:             e.cfg.AllowAllTools,
		AllowTools:           e.cfg.AllowTools,
		ExtraTools:           e.cfg.ExtraTools,
		SkipReleaseOnSuccess: e.cfg.SkipReleaseOnSuccess,
		DisplayMode:          e.cfg.DisplayMode,
	})
	allowedTools := make(map[string]bool, len(filtered)+1)
	for _, t := range filtered {
		allowedTools[t.Name] = true
	}
	delete(allowedTools, recursiveToolName)
	delete(allowedTools, "release_gui")
	tools := ToOpenAITools(filtered)
	if e.cfg.DisplayMode == DisplayMain {
		delete(allowedTools, "show_to_user")
		allowedTools[requestUserActionTool] = true
		tools = append(tools, requestUserActionToolDef())
	}

	sysPrompt := strings.TrimSpace(e.cfg.SystemPrompt)
	if sysPrompt == "" {
		sysPrompt = DefaultSystemPromptFor(e.cfg.DisplayMode, e.cfg.SkipReleaseOnSuccess)
	}
	msgs := []Message{
		{Role: RoleSystem, Content: sysPrompt},
		{Role: RoleUser, Content: task},
	}

	var guard *LoopGuard
	if !e.cfg.DisableLoopGuard {
		guard = NewLoopGuard()
	}

	keepReasoning := e.shouldKeepReasoning()
	consecutiveTimeouts := 0
	pruneCfg := PruneConfig{
		CompactTrigger:         e.cfg.CompactTrigger,
		KeepLastImages:         e.cfg.KeepLastImages,
		KeepLastReasoning:      e.cfg.KeepLastReasoning,
		MinReasoningPruneChars: e.cfg.MinReasoningPruneChars,
	}

	lastTurnContent := ""
	lastObservation := ""
	var exitStatus RunStatus

	setLastObs := func() {
		if lastObservation != "" {
			res.LastObservation = truncateRunes(lastObservation, maxLastObservationRunes)
		}
	}

	emitPhase := func(turn int, phase, detail string) {
		if e.cfg.OnPhase != nil {
			e.cfg.OnPhase(turn, e.cfg.MaxTurns, phase, detail)
		}
	}

	for turn := 1; turn <= e.cfg.MaxTurns; turn++ {
		if err := ctx.Err(); err != nil {
			res.Status = StatusCancelled
			setLastObs()
			return res, err, nil
		}

		pStats := PruneHistory(msgs, pruneCfg)
		if pStats.ArchivedImages > 0 {
			res.ImagePruneTurns = append(res.ImagePruneTurns, turn)
		}
		if pStats.ArchivedTrees > 0 {
			res.TreePruneTurns = append(res.TreePruneTurns, turn)
		}
		if pStats.PrunedReasoning > 0 {
			res.ReasoningPruneTurns = append(res.ReasoningPruneTurns, turn)
		}

		emitPhase(turn, "thinking", "")
		tModel := time.Now()
		resp, err := e.client.Chat(ctx, ChatRequest{
			Messages: msgs,
			Tools:    tools,
		})
		modelDur := time.Since(tModel)
		res.ModelDuration += modelDur
		res.Turns = turn
		if err != nil {
			if ctx.Err() != nil {
				res.Status = StatusCancelled
				setLastObs()
				return res, ctx.Err(), nil
			}
			formatted := FormatEndpointFailure(err, e.client.apiKey, e.cfg.EndpointName, e.cfg.StandbyCount)
			res.Status = StatusError
			res.Error = formatted
			setLastObs()
			return res, errors.New(formatted), err
		}
		res.Usage.Add(resp.Usage)

		if len(resp.ToolCalls) == 0 {
			trimmed := strings.TrimSpace(resp.Content)
			if resp.FinishReason == "length" && trimmed == "" {
				e.emitStep(&res, StepEvent{Turn: turn, ModelDuration: modelDur})
				if turn < e.cfg.MaxTurns {
					appendUserText(&msgs, "[系统提示] 上一轮回复因输出长度截断为空，请精简思考并直接给出结论或下一步工具调用。")
					continue
				}
				// Final turn truncated to empty: break into unified max_turns synthesis rather than returning empty success.
				break
			}
			if resp.FinishReason == "length" && trimmed != "" {
				res.Warnings = append(res.Warnings, "模型输出因长度上限截断，结果可能不完整。")
			}
			res.Status = StatusCompleted
			res.Reply = trimmed
			e.emitStep(&res, StepEvent{Turn: turn, ModelDuration: modelDur})
			return res, nil, nil
		}

		// Synthesize unique non-empty tool_call IDs to prevent next-turn HTTP 400 errors.
		toolCalls := make([]ToolCall, len(resp.ToolCalls))
		copy(toolCalls, resp.ToolCalls)
		for i := range toolCalls {
			if strings.TrimSpace(toolCalls[i].ID) == "" {
				toolCalls[i].ID = fmt.Sprintf("call_t%d_%d", turn, i)
			}
		}

		asst := Message{
			Role:      RoleAssistant,
			Content:   resp.Content,
			ToolCalls: toolCalls,
		}
		if keepReasoning {
			asst.ReasoningContent = resp.ReasoningContent
		}
		msgs = append(msgs, asst)

		type pendingImg struct {
			mime string
			b64  string
		}
		var turnImages []pendingImg
		var turnAlerts []GuardAlert
		guiMutatedThisTurn := false
		turnContent := strings.TrimSpace(resp.Content)
		if turnContent != "" {
			lastTurnContent = turnContent
		}

		// Strictly append all role:"tool" replies before any role:"user" multimodal image/reminder message.
		for idx, tc := range toolCalls {
			toolName := tc.Function.Name
			res.ToolCalls++
			appendToolError := func(msg string, toolDur time.Duration) {
				res.ToolErrors++
				msgs = append(msgs, Message{
					Role:       RoleTool,
					ToolCallID: tc.ID,
					Content:    msg,
				})
				e.emitStep(&res, StepEvent{
					Turn:          turn,
					ToolName:      toolName,
					ModelDuration: firstCallDur(idx, modelDur),
					ToolDuration:  toolDur,
					IsError:       true,
				})
			}

			if !allowedTools[toolName] {
				appendToolError(fmt.Sprintf("tool %q is not allowed", toolName), 0)
				continue
			}

			var args map[string]any
			var parseErr error
			if resp.FinishReason == "length" && strings.TrimSpace(tc.Function.Arguments) == "" {
				parseErr = errors.New("empty arguments truncated by max_tokens")
			} else {
				args, parseErr = parseToolArgs(tc.Function.Arguments)
			}
			if parseErr != nil {
				errMsg := fmt.Sprintf("invalid JSON arguments for %s: %v", toolName, parseErr)
				if resp.FinishReason == "length" {
					errMsg += " (output truncated by max_tokens; shorten arguments or wrap up)"
				}
				appendToolError(errMsg, 0)
				continue
			}

			// Pure host-side virtual tool in DisplayMain mode: immediately hand control back to user without RPC.
			if e.cfg.DisplayMode == DisplayMain && toolName == requestUserActionTool {
				e.emitStep(&res, StepEvent{
					Turn:          turn,
					ToolName:      toolName,
					ModelDuration: firstCallDur(idx, modelDur),
				})
				res.Status = StatusNeedsUser
				res.Reply = buildRequestUserActionReply(args, turnContent)
				setLastObs()
				releaseOnce()
				return res, nil, nil
			}

			if e.cfg.SkipReleaseOnSuccess && runStepsHasOp(toolName, args, "release_gui") {
				appendToolError(`tool "run_steps" cannot include "release_gui" when release_gui is disabled for this task`, 0)
				continue
			}

			// DisplayAuto hard enforcement: reject explicit display="main" on open_app/screen/run_steps(open_app).
			if e.cfg.DisplayMode != DisplayMain && hasDisplayMain(toolName, args) {
				appendToolError("当前为后台虚拟屏模式，禁止传 display=\"main\"；如需交回主屏请调用 show_to_user", 0)
				continue
			}

			if guiMutatedThisTurn && GUIEngagingTools[toolName] {
				appendToolError("前序工具调用已更新屏幕画面，请结合最新观测继续操作，或使用 run_steps 合并多步动作", 0)
				continue
			}

			if GUIEngagingTools[toolName] {
				guiTouched = true
				res.ReleasedGUI = false
			}

			patchedArgs := EnforceMaxImageEdge(toolName, args, e.cfg.MaxImageEdge)
			if e.cfg.DisplayMode == DisplayMain {
				patchedArgs = enforceDisplayMainArgs(toolName, patchedArgs)
			}
			callTimeout := ComputeToolTimeout(toolName, patchedArgs, e.cfg.ToolTimeout, e.cfg.MaxToolTimeout)
			callCtx, callCancel := context.WithTimeout(withTurn(ctx, turn), callTimeout)
			emitPhase(turn, "tool", toolName)
			tTool := time.Now()
			toolRes, callErr := e.caller.CallTool(callCtx, toolName, patchedArgs)
			toolDur := time.Since(tTool)
			callCancel()
			res.ToolDuration += toolDur

			if callErr != nil {
				if ctx.Err() != nil {
					res.ToolErrors++
					res.Status = StatusCancelled
					setLastObs()
					return res, ctx.Err(), nil
				}
				if errors.Is(callErr, context.DeadlineExceeded) {
					consecutiveTimeouts++
					if consecutiveTimeouts >= e.cfg.MaxConsecutiveTimeouts {
						res.ToolErrors++
						timeoutErr := fmt.Errorf("%w: %s timed out after %s", ErrBridgeTimeout, toolName, callTimeout)
						res.Status = StatusError
						res.Error = sanitizeErrorSnippet(timeoutErr.Error(), e.client.apiKey, maxErrorDetailRunes)
						setLastObs()
						return res, timeoutErr, nil
					}
				} else {
					consecutiveTimeouts = 0
				}
				appendToolError("tool call failed: "+callErr.Error(), toolDur)
				continue
			}

			consecutiveTimeouts = 0
			if toolRes.IsError {
				res.ToolErrors++
			} else if GUIEngagingTools[toolName] {
				guiMutatedThisTurn = true
			}
			if !toolRes.IsError && toolName == "screen_record" {
				if act, ok := patchedArgs["action"].(string); ok {
					switch strings.ToLower(strings.TrimSpace(act)) {
					case "start":
						recordingActive = true
					case "stop":
						recordingActive = false
					}
				}
			}
			if !toolRes.IsError && (toolName == "release_gui" || runStepsEndsWithRelease(toolName, patchedArgs)) {
				res.ReleasedGUI = true
			}

			var texts []string
			var latestImgBytes []byte
			var latestImgBlock *ContentBlock
			totalImgBytes := 0
			for _, blk := range toolRes.Blocks {
				switch blk.Type {
				case "text":
					if blk.Text != "" {
						texts = append(texts, blk.Text)
					}
				case "image":
					if blk.Data != "" {
						mime := blk.MimeType
						if mime == "" {
							mime = "image/jpeg"
						}
						turnImages = append(turnImages, pendingImg{mime: mime, b64: blk.Data})
						imgCopy := ContentBlock{Type: "image", MimeType: mime, Data: blk.Data}
						latestImgBlock = &imgCopy
						if raw, decErr := base64.StdEncoding.DecodeString(blk.Data); decErr == nil {
							latestImgBytes = raw
							totalImgBytes += len(raw)
						}
					}
				}
			}

			rawObsText := strings.Join(texts, "\n")
			if rawObsText != "" && (toolName != "release_gui" || lastObservation == "") {
				lastObservation = rawObsText
			}
			obsText := rawObsText
			if obsText == "" {
				obsText = "ok"
			}

			// Successful show_to_user (or fallback when phone reports already on main screen)
			// immediately hands control to the user: truncate remaining tool calls and release GUI.
			if toolName == "show_to_user" && (!toolRes.IsError || isAlreadyOnMainError(rawObsText)) {
				e.emitStep(&res, StepEvent{
					Turn:          turn,
					ToolName:      toolName,
					ModelDuration: firstCallDur(idx, modelDur),
					ToolDuration:  toolDur,
					ImageBytes:    totalImgBytes,
				})
				res.Status = StatusNeedsUser
				res.Reply = buildShowToUserReply(patchedArgs, turnContent, rawObsText)
				setLastObs()
				releaseOnce()
				return res, nil, nil
			}

			msgs = append(msgs, Message{
				Role:       RoleTool,
				ToolCallID: tc.ID,
				Content:    obsText,
			})

			hasValidTree := !toolRes.IsError && looksLikeControlTree(obsText)
			var obs ObserveResult
			var stepGuard *GuardAlert
			if guard != nil {
				obs = guard.ObserveDetail(TurnObservation{
					Turn:         turn,
					ToolName:     toolName,
					Args:         patchedArgs,
					ObsText:      obsText,
					ImageBytes:   latestImgBytes,
					HasValidTree: hasValidTree,
					IsError:      toolRes.IsError,
				})
				if obs.IsANR {
					res.ANRDialogTurns = append(res.ANRDialogTurns, turn)
				}
				if obs.IsBlack {
					res.BlackFrameTurns = append(res.BlackFrameTurns, turn)
				}
				if obs.Alert != nil {
					stepGuard = obs.Alert
					res.GuardTriggers = append(res.GuardTriggers, *obs.Alert)
					turnAlerts = append(turnAlerts, *obs.Alert)
				}
			}

			// Update last safe screenshot only when non-black/non-white and not on a password-sensitive screen.
			// Reuse ObserveDetail's blank check when available; fall back to decodeSafeCrop+classifyBlankImage
			// (skipping unused perceptual hashing) when LoopGuard is disabled or did not inspect the image.
			if latestImgBlock != nil && len(latestImgBytes) > 0 && !isSensitivePasswordObs(rawObsText) {
				isSafe := false
				if obs.ImageChecked {
					isSafe = !obs.IsRawBlank
				} else if img, crop, imgErr := decodeSafeCrop(latestImgBytes); imgErr == nil {
					b, w := classifyBlankImage(img, crop)
					isSafe = !b && !w
				}
				if isSafe {
					cp := *latestImgBlock
					lastSafeScreenshot = &cp
				}
			}

			e.emitStep(&res, StepEvent{
				Turn:          turn,
				ToolName:      toolName,
				ModelDuration: firstCallDur(idx, modelDur),
				ToolDuration:  toolDur,
				IsError:       toolRes.IsError,
				ImageBytes:    totalImgBytes,
				Guard:         stepGuard,
			})
		}

		// End-of-turn tiered hard early-stop evaluation (all tool_call_ids for this turn are closed).
		blockedReason := ""
		if guard != nil {
			blockedReason = guard.EndTurn()
		}

		remaining := e.cfg.MaxTurns - turn
		wrapNote := ""
		if blockedReason == "" {
			wrapNote = BudgetWrapUpNoteFor(remaining, e.cfg.MaxTurns)
		}

		if len(turnImages) > 0 || len(turnAlerts) > 0 || wrapNote != "" {
			var parts []ContentPart
			if len(turnImages) > 0 {
				parts = append(parts, ContentPart{Type: "text", Text: ImagePromptText})
				for _, im := range turnImages {
					parts = append(parts, ContentPart{
						Type:     "image_url",
						ImageURL: &ImageURL{URL: "data:" + im.mime + ";base64," + im.b64},
					})
				}
			}
			for _, al := range turnAlerts {
				parts = append(parts, ContentPart{Type: "text", Text: al.Message})
			}
			if wrapNote != "" {
				parts = append(parts, ContentPart{Type: "text", Text: wrapNote})
			}
			msgs = append(msgs, Message{Role: RoleUser, Parts: parts})
		}

		if blockedReason != "" {
			exitStatus = StatusBlocked
			res.Warnings = append(res.Warnings, blockedReason)
			break
		}
	}

	if exitStatus == "" {
		exitStatus = StatusMaxTurns
	}
	res.Status = exitStatus
	if exitStatus == StatusMaxTurns {
		res.HitMaxTurns = true
	}
	setLastObs()
	if lastTurnContent != "" {
		res.Reply = lastTurnContent
	}

	if err := ctx.Err(); err != nil {
		res.Status = StatusCancelled
		return res, err, nil
	}

	// Release screen control BEFORE running the final text-only synthesis turn so the device
	// is freed immediately; defer remains as the fallback for cancellation/errors/panics.
	releaseOnce()
	if err := ctx.Err(); err != nil {
		res.Status = StatusCancelled
		return res, err, nil
	}

	synthTurn := res.Turns + 1
	pStats := PruneHistory(msgs, pruneCfg)
	if pStats.ArchivedImages > 0 {
		res.ImagePruneTurns = append(res.ImagePruneTurns, synthTurn)
	}
	if pStats.ArchivedTrees > 0 {
		res.TreePruneTurns = append(res.TreePruneTurns, synthTurn)
	}
	if pStats.PrunedReasoning > 0 {
		res.ReasoningPruneTurns = append(res.ReasoningPruneTurns, synthTurn)
	}

	synthPrompt := SynthesisPrompt
	if exitStatus == StatusBlocked {
		synthPrompt = BlockedSynthesisPrompt
	}
	appendUserText(&msgs, synthPrompt)

	emitPhase(synthTurn, "thinking", "")
	tModel := time.Now()
	resp, err := e.client.Chat(ctx, ChatRequest{
		Messages:   msgs,
		Tools:      tools,
		ToolChoice: "none",
	})
	modelDur := time.Since(tModel)
	res.ModelDuration += modelDur
	res.Turns = synthTurn
	e.emitStep(&res, StepEvent{Turn: res.Turns, ModelDuration: modelDur, IsError: err != nil})
	if err != nil {
		if ctx.Err() != nil {
			res.Status = StatusCancelled
			return res, ctx.Err(), nil
		}
		res.Warnings = append(res.Warnings, "最终汇总生成失败（已降级返回已有信息）："+FormatAPIError(err, e.client.apiKey))
		return res, nil, nil
	}

	res.Usage.Add(resp.Usage)
	if synth := strings.TrimSpace(resp.Content); synth != "" {
		res.Reply = synth
	} else {
		res.Warnings = append(res.Warnings, "最终汇总返回空内容（已降级返回已有信息）")
	}
	return res, nil, nil
}

func isDisplayMainValue(v any) bool {
	s, ok := v.(string)
	return ok && strings.EqualFold(strings.TrimSpace(s), "main")
}

func hasDisplayMain(toolName string, args map[string]any) bool {
	switch toolName {
	case "open_app", "screen":
		return isDisplayMainValue(args["display"])
	case "run_steps":
		rawSteps, ok := args["steps"].([]any)
		if !ok {
			return false
		}
		for _, item := range rawSteps {
			step, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if stepOp(step) == "open_app" && isDisplayMainValue(step["display"]) {
				return true
			}
		}
	}
	return false
}

func enforceDisplayMainArgs(toolName string, args map[string]any) map[string]any {
	switch toolName {
	case "open_app", "screen":
		out := make(map[string]any, len(args)+1)
		for k, v := range args {
			out[k] = v
		}
		out["display"] = "main"
		return out
	case "run_steps":
		rawSteps, ok := args["steps"].([]any)
		if !ok || len(rawSteps) == 0 {
			return args
		}
		out := make(map[string]any, len(args))
		for k, v := range args {
			out[k] = v
		}
		copiedSteps := make([]any, len(rawSteps))
		for i, item := range rawSteps {
			step, ok := item.(map[string]any)
			if !ok || stepOp(step) != "open_app" {
				copiedSteps[i] = item
				continue
			}
			sc := make(map[string]any, len(step)+1)
			for k, v := range step {
				sc[k] = v
			}
			sc["display"] = "main"
			copiedSteps[i] = sc
		}
		out["steps"] = copiedSteps
		return out
	default:
		return args
	}
}

func isAlreadyOnMainError(obs string) bool {
	return strings.Contains(obs, "现在没有后台屏幕") ||
		strings.Contains(strings.ToLower(obs), "already on the main")
}

func isSensitivePasswordObs(obs string) bool {
	if obs == "" {
		return false
	}
	lower := strings.ToLower(obs)
	return strings.Contains(lower, "password") ||
		strings.Contains(lower, "passcode") ||
		strings.Contains(obs, "密码") ||
		strings.Contains(lower, "pin码")
}

func buildRequestUserActionReply(args map[string]any, assistantText string) string {
	reason, _ := args["reason"].(string)
	reason = strings.TrimSpace(reason)
	assistantText = strings.TrimSpace(assistantText)

	var b strings.Builder
	b.WriteString("需要用户在主屏手动操作")
	if reason != "" {
		b.WriteString("：")
		b.WriteString(reason)
	} else if assistantText != "" {
		b.WriteString("：")
		b.WriteString(assistantText)
	} else {
		b.WriteString("。")
	}
	if reason != "" && assistantText != "" && !strings.Contains(reason, assistantText) {
		b.WriteString("\n说明：")
		b.WriteString(assistantText)
	}
	return b.String()
}

func buildShowToUserReply(args map[string]any, assistantText, toolObs string) string {
	reason, _ := args["reason"].(string)
	reason = strings.TrimSpace(reason)
	assistantText = strings.TrimSpace(assistantText)
	toolObs = strings.TrimSpace(toolObs)

	var b strings.Builder
	b.WriteString("已将应用切到主屏等待用户手动操作")
	if reason != "" {
		b.WriteString("：")
		b.WriteString(reason)
	} else if assistantText != "" {
		b.WriteString("：")
		b.WriteString(assistantText)
	} else {
		b.WriteString("。")
	}
	if reason != "" && assistantText != "" && !strings.Contains(reason, assistantText) {
		b.WriteString("\n说明：")
		b.WriteString(assistantText)
	}
	if toolObs != "" && toolObs != "ok" && !strings.Contains(b.String(), toolObs) {
		b.WriteString("\n")
		b.WriteString(truncateRunes(toolObs, 400))
	}
	return b.String()
}

func (e *Executor) emitStep(res *RunResult, ev StepEvent) {
	res.Steps = append(res.Steps, ev)
	if e.cfg.OnStep != nil {
		e.cfg.OnStep(ev)
	}
}

func firstCallDur(idx int, d time.Duration) time.Duration {
	if idx == 0 {
		return d
	}
	return 0
}

func appendUserText(msgs *[]Message, text string) {
	if n := len(*msgs); n > 0 && (*msgs)[n-1].Role == RoleUser {
		last := &(*msgs)[n-1]
		if len(last.Parts) > 0 {
			last.Parts = append(last.Parts, ContentPart{Type: "text", Text: text})
		} else if last.Content != "" {
			last.Content += "\n\n" + text
		} else {
			last.Content = text
		}
		return
	}
	*msgs = append(*msgs, Message{Role: RoleUser, Content: text})
}

func parseToolArgs(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]any{}, nil
	}
	if trimmed[0] != '{' {
		return nil, errors.New("tool arguments must be a JSON object")
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected trailing JSON data in tool arguments")
		}
		return nil, err
	}
	if out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func runStepsEndsWithRelease(toolName string, args map[string]any) bool {
	ops := RunStepsOps(toolName, args)
	return len(ops) > 0 && ops[len(ops)-1] == "release_gui"
}

func looksLikeControlTree(obs string) bool {
	for _, line := range strings.Split(obs, "\n") {
		s := strings.TrimLeft(line, " \t\r")
		if s == "[0]" || s == "[1]" || strings.HasPrefix(s, "[0] ") || strings.HasPrefix(s, "[1] ") {
			return true
		}
	}
	return false
}
