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

// Run executes a single task end-to-end and guarantees release_gui cleanup via a non-canceled
// fallback context whenever any GUI-engaging tool was attempted.
func (e *Executor) Run(ctx context.Context, task string) (res RunResult, retErr error) {
	if e.client == nil || e.caller == nil {
		return RunResult{}, ErrEmptyConfig
	}

	wallStart := time.Now()
	defer func() {
		res.WallDuration = time.Since(wallStart)
	}()

	listCtx, listCancel := context.WithTimeout(ctx, e.cfg.ToolTimeout)
	allTools, err := e.caller.ListTools(listCtx)
	listCancel()
	if err != nil {
		return res, err
	}
	filtered := FilterTools(allTools, e.cfg.AllowAllTools, e.cfg.AllowTools)
	allowedTools := make(map[string]bool, len(filtered))
	for _, t := range filtered {
		allowedTools[t.Name] = true
	}
	tools := ToOpenAITools(filtered)

	sysPrompt := strings.TrimSpace(e.cfg.SystemPrompt)
	if sysPrompt == "" {
		sysPrompt = DefaultSystemPrompt(e.cfg.DisplayMode)
	}
	msgs := []Message{
		{Role: RoleSystem, Content: sysPrompt},
		{Role: RoleUser, Content: task},
	}

	var guard *LoopGuard
	if !e.cfg.DisableLoopGuard {
		guard = NewLoopGuard()
	}

	guiTouched := false
	recordingActive := false
	consecutiveTimeouts := 0

	defer func() {
		if recordingActive {
			stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(ctx), e.cfg.ReleaseTimeout)
			_, _ = e.caller.CallTool(stopCtx, "screen_record", map[string]any{"action": "stop"})
			stopCancel()
		}
		if guiTouched && !res.ReleasedGUI {
			relCtx, relCancel := context.WithTimeout(context.WithoutCancel(ctx), e.cfg.ReleaseTimeout)
			if relRes, relErr := e.caller.CallTool(relCtx, "release_gui", map[string]any{"close_background": false}); relErr == nil && !relRes.IsError {
				res.ReleasedGUI = true
			}
			relCancel()
		}
	}()

	pruneCfg := PruneConfig{
		CompactTrigger:         e.cfg.CompactTrigger,
		KeepLastImages:         e.cfg.KeepLastImages,
		KeepLastReasoning:      e.cfg.KeepLastReasoning,
		MinReasoningPruneChars: e.cfg.MinReasoningPruneChars,
	}

	lastTurnEndedWithRelease := false
	lastTurnContent := ""

	for turn := 1; turn <= e.cfg.MaxTurns; turn++ {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		pStats := PruneHistory(msgs, pruneCfg)
		if pStats.ArchivedImages > 0 {
			res.ImagePruneTurns = append(res.ImagePruneTurns, turn)
		}
		if pStats.PrunedReasoning > 0 {
			res.ReasoningPruneTurns = append(res.ReasoningPruneTurns, turn)
		}

		tModel := time.Now()
		resp, err := e.client.Chat(ctx, ChatRequest{
			Messages: msgs,
			Tools:    tools,
		})
		modelDur := time.Since(tModel)
		res.ModelDuration += modelDur
		res.Turns = turn
		if err != nil {
			return res, err
		}
		res.Usage.add(resp.Usage)

		if len(resp.ToolCalls) == 0 {
			trimmed := strings.TrimSpace(resp.Content)
			if resp.FinishReason == "length" && trimmed == "" && turn < e.cfg.MaxTurns {
				appendUserText(&msgs, "[系统提示] 上一轮回复因输出长度截断为空，请精简思考并直接给出结论或下一步工具调用。")
				e.emitStep(&res, StepEvent{Turn: turn, ModelDuration: modelDur})
				continue
			}
			res.Reply = trimmed
			e.emitStep(&res, StepEvent{Turn: turn, ModelDuration: modelDur})
			return res, nil
		}

		asst := Message{
			Role:      RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		}
		if e.cfg.KeepReasoning {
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
		lastTurnEndedWithRelease = false
		lastTurnContent = strings.TrimSpace(resp.Content)

		// Strictly append all role:"tool" replies before any role:"user" multimodal image/reminder message.
		for idx, tc := range resp.ToolCalls {
			toolName := tc.Function.Name
			res.ToolCalls++

			if !allowedTools[toolName] {
				res.ToolErrors++
				msgs = append(msgs, Message{
					Role:       RoleTool,
					ToolCallID: tc.ID,
					Content:    fmt.Sprintf("tool %q is not allowed", toolName),
				})
				e.emitStep(&res, StepEvent{
					Turn:          turn,
					ToolName:      toolName,
					ModelDuration: firstCallDur(idx, modelDur),
					IsError:       true,
				})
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
				res.ToolErrors++
				errMsg := fmt.Sprintf("invalid JSON arguments for %s: %v", toolName, parseErr)
				if resp.FinishReason == "length" {
					errMsg += " (output truncated by max_tokens; shorten arguments or wrap up)"
				}
				msgs = append(msgs, Message{
					Role:       RoleTool,
					ToolCallID: tc.ID,
					Content:    errMsg,
				})
				e.emitStep(&res, StepEvent{
					Turn:          turn,
					ToolName:      toolName,
					ModelDuration: firstCallDur(idx, modelDur),
					IsError:       true,
				})
				continue
			}

			if guiMutatedThisTurn && GUIEngagingTools[toolName] && toolName != "release_gui" {
				res.ToolErrors++
				msgs = append(msgs, Message{
					Role:       RoleTool,
					ToolCallID: tc.ID,
					Content:    "前序工具调用已更新屏幕画面，请结合最新观测继续操作，或使用 run_steps 合并多步动作",
				})
				e.emitStep(&res, StepEvent{
					Turn:          turn,
					ToolName:      toolName,
					ModelDuration: firstCallDur(idx, modelDur),
					IsError:       true,
				})
				continue
			}

			if GUIEngagingTools[toolName] {
				guiTouched = true
				res.ReleasedGUI = false
				lastTurnEndedWithRelease = false
			}

			patchedArgs := EnforceMaxImageEdge(toolName, args, e.cfg.MaxImageEdge)
			callTimeout := ComputeToolTimeout(toolName, patchedArgs, e.cfg.ToolTimeout, e.cfg.MaxToolTimeout)
			callCtx, callCancel := context.WithTimeout(ctx, callTimeout)
			tTool := time.Now()
			toolRes, callErr := e.caller.CallTool(callCtx, toolName, patchedArgs)
			toolDur := time.Since(tTool)
			callCancel()
			res.ToolDuration += toolDur

			if callErr != nil {
				res.ToolErrors++
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				if errors.Is(callErr, context.DeadlineExceeded) {
					consecutiveTimeouts++
					if consecutiveTimeouts >= e.cfg.MaxConsecutiveTimeouts {
						return res, fmt.Errorf("%w: %s timed out after %s", ErrBridgeTimeout, toolName, callTimeout)
					}
				} else {
					consecutiveTimeouts = 0
				}
				msgs = append(msgs, Message{
					Role:       RoleTool,
					ToolCallID: tc.ID,
					Content:    "tool call failed: " + callErr.Error(),
				})
				e.emitStep(&res, StepEvent{
					Turn:          turn,
					ToolName:      toolName,
					ModelDuration: firstCallDur(idx, modelDur),
					ToolDuration:  toolDur,
					IsError:       true,
				})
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
				lastTurnEndedWithRelease = true
			}

			var texts []string
			var latestImgBytes []byte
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
						if raw, decErr := base64.StdEncoding.DecodeString(blk.Data); decErr == nil {
							latestImgBytes = raw
							totalImgBytes += len(raw)
						}
					}
				}
			}

			obsText := strings.Join(texts, "\n")
			if obsText == "" {
				obsText = "ok"
			}
			msgs = append(msgs, Message{
				Role:       RoleTool,
				ToolCallID: tc.ID,
				Content:    obsText,
			})

			var stepGuard *GuardAlert
			if guard != nil {
				detail := guard.ObserveDetail(TurnObservation{
					Turn:         turn,
					ToolName:     toolName,
					Args:         patchedArgs,
					ObsText:      obsText,
					ImageBytes:   latestImgBytes,
					HasValidTree: !toolRes.IsError && looksLikeControlTree(obsText),
					IsError:      toolRes.IsError,
				})
				if detail.IsANR {
					res.ANRDialogTurns = append(res.ANRDialogTurns, turn)
				}
				if detail.IsBlack {
					res.BlackFrameTurns = append(res.BlackFrameTurns, turn)
				}
				if detail.Alert != nil {
					stepGuard = detail.Alert
					res.GuardTriggers = append(res.GuardTriggers, *detail.Alert)
					turnAlerts = append(turnAlerts, *detail.Alert)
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

		remaining := e.cfg.MaxTurns - turn
		wrapNote := BudgetWrapUpNote(remaining)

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
	}

	res.HitMaxTurns = true
	if lastTurnContent != "" {
		res.Reply = lastTurnContent
	}

	// If the final turn cleanly released GUI without a text answer, allow 1 tool-free synthesis turn
	// so collected evidence is returned instead of an empty reply.
	if lastTurnEndedWithRelease && ctx.Err() == nil {
		PruneHistory(msgs, pruneCfg)
		appendUserText(&msgs, SynthesisPrompt)
		tModel := time.Now()
		resp, err := e.client.Chat(ctx, ChatRequest{
			Messages:   msgs,
			Tools:      tools,
			ToolChoice: "none",
		})
		modelDur := time.Since(tModel)
		res.ModelDuration += modelDur
		res.Turns++
		e.emitStep(&res, StepEvent{Turn: res.Turns, ModelDuration: modelDur, IsError: err != nil})
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			if res.Reply == "" {
				return res, err
			}
		} else {
			res.Usage.add(resp.Usage)
			if synth := strings.TrimSpace(resp.Content); synth != "" {
				res.Reply = synth
			}
		}
	}

	return res, nil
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
	if toolName != "run_steps" {
		return false
	}
	rawSteps, ok := args["steps"].([]any)
	if !ok || len(rawSteps) == 0 {
		return false
	}
	last, ok := rawSteps[len(rawSteps)-1].(map[string]any)
	if !ok {
		return false
	}
	return stepOp(last) == "release_gui"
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
