package phonehub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/fastgui"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	runGUITaskToolName = "run_gui_task"
	minImageMaxEdge    = 320
	maxImageMaxEdge    = 1568
)

type runGUITaskParams struct {
	task          string
	displayMode   fastgui.DisplayMode
	releaseGUI    bool
	maxTurns      int
	extraTools    []string
	allowAllTools bool
	imageMaxEdge  int
}

func parseRunGUITaskParams(raw json.RawMessage) (runGUITaskParams, error) {
	var in struct {
		Task          string   `json:"task"`
		Display       string   `json:"display"`
		ReleaseGUI    *bool    `json:"release_gui"`
		MaxTurns      int      `json:"max_turns"`
		ExtraTools    []string `json:"extra_tools"`
		AllowAllTools bool     `json:"allow_all_tools"`
		ImageMaxEdge  int      `json:"image_max_edge"`
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return runGUITaskParams{}, fmt.Errorf("invalid arguments for run_gui_task: %w", err)
		}
	}
	task := strings.TrimSpace(in.Task)
	if task == "" {
		return runGUITaskParams{}, errors.New("run_gui_task requires a non-empty \"task\" argument")
	}

	var mode fastgui.DisplayMode
	switch strings.ToLower(strings.TrimSpace(in.Display)) {
	case "", "auto":
		mode = fastgui.DisplayAuto
	case "main":
		mode = fastgui.DisplayMain
	default:
		return runGUITaskParams{}, fmt.Errorf("invalid display %q: expected \"auto\" or \"main\"", in.Display)
	}

	releaseGUI := true
	if in.ReleaseGUI != nil {
		releaseGUI = *in.ReleaseGUI
	}

	maxTurns := in.MaxTurns
	if maxTurns < 0 {
		maxTurns = 0
	} else if maxTurns > sessionproto.MaxFastGUIMaxTurns {
		maxTurns = sessionproto.MaxFastGUIMaxTurns
	}

	imgEdge := in.ImageMaxEdge
	if imgEdge <= 0 {
		imgEdge = fastgui.DefaultMaxImageEdge
	} else {
		if imgEdge < minImageMaxEdge {
			imgEdge = minImageMaxEdge
		}
		if imgEdge > maxImageMaxEdge {
			imgEdge = maxImageMaxEdge
		}
	}

	return runGUITaskParams{
		task:          task,
		displayMode:   mode,
		releaseGUI:    releaseGUI,
		maxTurns:      maxTurns,
		extraTools:    in.ExtraTools,
		allowAllTools: in.AllowAllTools,
		imageMaxEdge:  imgEdge,
	}, nil
}

// isGUIExclusiveTool 报告工具名是否属于需要与 run_gui_task 双向互斥的手机界面工具（GUIEngagingTools ∪ {"release_gui"}）。
func isGUIExclusiveTool(toolName string) bool {
	return fastgui.GUIEngagingTools[toolName] || toolName == "release_gui"
}

// deniedToolInCall 检查顶层工具名与 run_steps 一层 steps 的 op/action 是否命中对话禁用规则。
func deniedToolInCall(binding conv.PhoneBinding, toolName string, args map[string]any) (string, bool) {
	if toolName != "" && binding.IsDenied(toolName) {
		return toolName, true
	}
	if toolName != "run_steps" || args == nil {
		return "", false
	}
	rawSteps, ok := args["steps"].([]any)
	if !ok {
		return "", false
	}
	for _, item := range rawSteps {
		step, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if op := stepOpName(step); op != "" && binding.IsDenied(op) {
			return op, true
		}
	}
	return "", false
}

func stepOpName(step map[string]any) string {
	for _, key := range []string{"op", "action"} {
		if raw, ok := step[key].(string); ok {
			if op := strings.ToLower(strings.TrimSpace(raw)); op != "" {
				return op
			}
		}
	}
	return ""
}

func sessionSlotKey(hasBinding bool, binding conv.PhoneBinding, hostKey, clientKey string) string {
	if hasBinding && binding.ConvKey != "" {
		return "conv:" + binding.ConvKey
	}
	if hostKey != "" {
		return "host:" + hostKey
	}
	if clientKey != "" {
		return "client:" + clientKey
	}
	return "external"
}

func guiMutexKey(deviceSlot, sessSlot string) string {
	return deviceSlot + "\x00" + sessSlot
}

type activeGUITask struct {
	id         string
	caller     *core.Client
	replyID    json.RawMessage
	mcpID      json.RawMessage
	provider   *core.Client
	deviceSlot string
	guiSlotKey string
	usesMain   bool

	providerSnap ToolCache
	hostKey      string
	clientKey    string

	initialHasBinding bool
	initialConvKey    string
	initialBinding    conv.PhoneBinding

	params        runGUITaskParams
	effectiveMax  int
	extraWarnings []string

	taskCtx    context.Context
	taskCancel context.CancelFunc
	stopLink   func() bool

	mu           sync.Mutex
	callerGone   bool
	abortReason  string
	hostCancelEv *conv.PhoneHostEvent
}

func (t *activeGUITask) recordHostCancel(ev conv.PhoneHostEvent) {
	cp := ev
	if len(ev.Holders) > 0 {
		cp.Holders = maps.Clone(ev.Holders)
	} else {
		cp.Holders = nil
	}
	t.mu.Lock()
	t.hostCancelEv = &cp
	t.mu.Unlock()
}

func (t *activeGUITask) takeHostCancel() (conv.PhoneHostEvent, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hostCancelEv == nil {
		return conv.PhoneHostEvent{}, false
	}
	ev := *t.hostCancelEv
	t.hostCancelEv = nil
	return ev, true
}

func (t *activeGUITask) markCallerGone() {
	t.mu.Lock()
	t.callerGone = true
	t.mu.Unlock()
}

func (t *activeGUITask) isCallerGone() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.callerGone
}

func (t *activeGUITask) setAbortReason(reason string) {
	if reason == "" {
		return
	}
	t.mu.Lock()
	if t.abortReason == "" {
		t.abortReason = reason
	}
	t.mu.Unlock()
}

func (t *activeGUITask) getAbortReason() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.abortReason
}

func (t *activeGUITask) matchesCancelEvent(ev conv.PhoneHostEvent) bool {
	if ev.ConvKey != "" && t.initialConvKey != "" && ev.ConvKey == t.initialConvKey {
		return true
	}
	if ev.HostKey != "" && t.hostKey != "" && ev.HostKey == t.hostKey {
		return true
	}
	if ev.SessionID != "" && t.initialBinding.SessionID != "" && ev.SessionID == t.initialBinding.SessionID {
		return true
	}
	return false
}

func mcpTextToolReply(id json.RawMessage, text string, isError bool) map[string]any {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": isError,
			"content": []any{
				map[string]any{
					"type": "text",
					"text": text,
				},
			},
		},
	})
	return map[string]any{"response": json.RawMessage(b)}
}

// handleRunGUITask 是 dispatchCallForWaiter 对 tools/call("run_gui_task") 的单一拦截入口：
// 实时复核 FastGUIReady()、按需单飞唤醒、固定 (resolvedDeviceSlot, providerConn)、
// 原子登记双向与主屏互斥，登记后立即返回 core.Later 并在独立 goroutine 中运行 fastgui.Service.Run。
func (h *Hub) handleRunGUITask(
	c *core.Client,
	replyID json.RawMessage,
	mcpID json.RawMessage,
	rawArgs json.RawMessage,
	hostEnv, hostKey, clientKey, wantDeviceID string,
	message json.RawMessage,
	allowWake bool,
	waiter *wakeWaiter,
	binding conv.PhoneBinding,
	hasBinding bool,
	provID int,
	offlineErr func() error,
) (any, error) {
	params, err := parseRunGUITaskParams(rawArgs)
	if err != nil {
		return mcpTextToolReply(mcpID, err.Error(), true), nil
	}

	// 实时复核 FastGUI 服务就绪状态（未就绪直接拒单，不触发唤醒离线手机）。
	if h.fastGUI == nil {
		return mcpTextToolReply(mcpID, "主机未开启手机快速操作（FastGUI），请前往主机设置 → 手机快速操作启用并配置视觉模型端点。", true), nil
	}
	svcCfg := h.fastGUI.Config()
	if svcCfg.ConfigError != "" {
		return mcpTextToolReply(mcpID, svcCfg.ConfigError, true), nil
	}
	if !h.fastGUI.Ready() {
		return mcpTextToolReply(mcpID, "主机未开启手机快速操作（FastGUI）或尚未配置有效的激活端点，请前往主机设置 → 手机快速操作检查配置。", true), nil
	}

	h.mu.Lock()
	if waiter != nil && waiter.canceled {
		delete(h.dispatchingWaiters, waiter)
		h.mu.Unlock()
		return core.Later, nil
	}
	if h.draining {
		if waiter != nil {
			delete(h.dispatchingWaiters, waiter)
		}
		h.mu.Unlock()
		return nil, errors.New("核心正在退出，已中止手机任务")
	}
	dp := h.resolveProviderLocked(wantDeviceID)
	if dp == nil || dp.client == nil {
		h.mu.Unlock()
		if !allowWake {
			return nil, offlineErr()
		}
		wakeCfg := h.loadWakeConfig()
		if wakeCfg.Command == "" {
			return nil, offlineErr()
		}
		if h.tryEnqueueWake(c, replyID, hostEnv, clientKey, wantDeviceID, message, wakeCfg) {
			return core.Later, nil
		}
		h.mu.Lock()
		if h.draining {
			h.mu.Unlock()
			return nil, errors.New("核心正在退出，已中止手机任务")
		}
		dp = h.resolveProviderLocked(wantDeviceID)
		if dp == nil || dp.client == nil {
			h.mu.Unlock()
			return nil, offlineErr()
		}
	}

	fixedProv := dp.client
	fixedSlot := h.clientDevice[fixedProv]
	providerSnap := dp.snapshot

	// 若 lookup 之后提供端发生切换，解锁按固定提供端刷新一次 binding，并重新校验对话归属、固定提供端与权限。
	if hasBinding && int(fixedProv.ID()) != provID && h.lookup != nil {
		prevConvKey := binding.ConvKey
		h.mu.Unlock()
		binding, hasBinding = h.lookup(hostKey, int(fixedProv.ID()))
		if !hasBinding || (prevConvKey != "" && binding.ConvKey != prevConvKey) {
			if waiter != nil {
				h.mu.Lock()
				delete(h.dispatchingWaiters, waiter)
				h.mu.Unlock()
			}
			return nil, errors.New("所属对话已结束或切换，已中止手机操作")
		}
		if binding.IsDenied(runGUITaskToolName) {
			if waiter != nil {
				h.mu.Lock()
				delete(h.dispatchingWaiters, waiter)
				h.mu.Unlock()
			}
			return map[string]any{
				"response": json.RawMessage(deniedToolCallReply(mcpID, runGUITaskToolName)),
			}, nil
		}
		h.mu.Lock()
		if waiter != nil && waiter.canceled {
			delete(h.dispatchingWaiters, waiter)
			h.mu.Unlock()
			return core.Later, nil
		}
		if h.draining {
			if waiter != nil {
				delete(h.dispatchingWaiters, waiter)
			}
			h.mu.Unlock()
			return nil, errors.New("核心正在退出，已中止手机任务")
		}
		if cur := h.providers[fixedSlot]; cur == nil || cur.client != fixedProv {
			if waiter != nil {
				delete(h.dispatchingWaiters, waiter)
			}
			h.mu.Unlock()
			return nil, offlineErr()
		}
		providerSnap = h.providers[fixedSlot].snapshot
	}

	// 原子登记主机进程内双向槽位互斥与物理主屏互斥。
	sessSlot := sessionSlotKey(hasBinding, binding, hostKey, clientKey)
	slotMutexKey := guiMutexKey(fixedSlot, sessSlot)
	if h.activeGUISlots[slotMutexKey] != "" || h.externalGUICalls[slotMutexKey] > 0 {
		if waiter != nil {
			delete(h.dispatchingWaiters, waiter)
		}
		h.mu.Unlock()
		return mcpTextToolReply(mcpID, "当前会话已有手机界面操作正在进行，请等待其完成后再调用 run_gui_task。", true), nil
	}
	if params.displayMode == fastgui.DisplayMain && h.mainDisplayTasks[fixedSlot] != "" {
		if waiter != nil {
			delete(h.dispatchingWaiters, waiter)
		}
		h.mu.Unlock()
		return mcpTextToolReply(mcpID, "该设备物理主屏正被另一项 run_gui_task 占用，请等待完成或改用 display: \"auto\" 在后台虚拟屏执行。", true), nil
	}
	if waiter != nil {
		canceled := waiter.canceled
		delete(h.dispatchingWaiters, waiter)
		if canceled {
			h.mu.Unlock()
			return core.Later, nil
		}
	}

	// 裁剪显式 extra_tools 中命中禁令或递归工具名并记告警。
	cleanExtra, extraWarnings := sanitizeExtraTools(params.extraTools, hasBinding, binding)
	params.extraTools = cleanExtra

	effectiveMax := params.maxTurns
	if effectiveMax <= 0 {
		if svcCfg.MaxTurns > 0 {
			effectiveMax = svcCfg.MaxTurns
		} else {
			effectiveMax = fastgui.DefaultMaxTurns
		}
	}

	h.taskSeq++
	taskID := fmt.Sprintf("%s-%d", h.instPrefix, h.taskSeq)
	taskCtx, taskCancel := context.WithCancel(context.Background())
	var stopLink func() bool
	if c != nil {
		stopLink = context.AfterFunc(c.Context(), taskCancel)
	}

	task := &activeGUITask{
		id:                taskID,
		caller:            c,
		replyID:           slices.Clone(replyID),
		mcpID:             slices.Clone(mcpID),
		provider:          fixedProv,
		deviceSlot:        fixedSlot,
		guiSlotKey:        slotMutexKey,
		usesMain:          params.displayMode == fastgui.DisplayMain,
		providerSnap:      providerSnap,
		hostKey:           hostKey,
		clientKey:         clientKey,
		initialHasBinding: hasBinding,
		initialConvKey:    binding.ConvKey,
		initialBinding:    binding,
		params:            params,
		effectiveMax:      effectiveMax,
		extraWarnings:     extraWarnings,
		taskCtx:           taskCtx,
		taskCancel:        taskCancel,
		stopLink:          stopLink,
	}

	h.activeGUISlots[slotMutexKey] = taskID
	if task.usesMain {
		h.mainDisplayTasks[fixedSlot] = taskID
	}
	h.guiTasks[taskID] = task
	h.guiWG.Add(1)
	h.mu.Unlock()

	go h.runGUITask(task)
	return core.Later, nil
}

func sanitizeExtraTools(raw []string, hasBinding bool, binding conv.PhoneBinding) (clean []string, warnings []string) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		name := strings.TrimSpace(item)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		if name == runGUITaskToolName {
			continue
		}
		if hasBinding && binding.IsDenied(name) {
			warnings = append(warnings, fmt.Sprintf("已跳过被当前对话规则禁用的扩展工具：%s", name))
			continue
		}
		clean = append(clean, name)
	}
	return clean, warnings
}

func (h *Hub) runGUITask(task *activeGUITask) {
	var (
		res    fastgui.RunResult
		runErr error
	)
	defer func() {
		if p := recover(); p != nil {
			log.Printf("phonehub: run_gui_task panic: %v\n%s", p, debug.Stack())
			res.Status = fastgui.StatusError
			res.Error = fmt.Sprintf("执行手机任务时发生内部错误：%v", p)
			runErr = errors.New(res.Error)
		}
		if task.stopLink != nil {
			task.stopLink()
		}
		task.taskCancel()

		// 释放所有主机进程内互斥标记与任务表项（defer 必释、零泄漏）。
		h.mu.Lock()
		if h.activeGUISlots[task.guiSlotKey] == task.id {
			delete(h.activeGUISlots, task.guiSlotKey)
		}
		if task.usesMain && h.mainDisplayTasks[task.deviceSlot] == task.id {
			delete(h.mainDisplayTasks, task.deviceSlot)
		}
		delete(h.guiTasks, task.id)
		provOnline := task.provider != nil && h.providers[task.deviceSlot] != nil && h.providers[task.deviceSlot].client == task.provider
		h.mu.Unlock()

		// 任务（含兜底 release_gui）结束后补发被 OnCancel 延后的会话级无 request_id phone.cancel，复位手机端闸门。
		if provOnline {
			if ev, ok := task.takeHostCancel(); ok {
				_ = task.provider.Send(buildSessionCancelMsg(ev, task.provider))
			}
		}

		if task.caller != nil && !task.isCallerGone() {
			text, isErr := formatGUITaskSummary(res, task.extraWarnings, task.getAbortReason(), runErr)
			task.caller.Reply(task.replyID, mcpTextToolReply(task.mcpID, text, isErr), nil)
		}
		h.guiWG.Done()
	}()

	caller := &internalMCPCaller{
		hub:  h,
		task: task,
	}

	var (
		progMu           sync.Mutex
		lastProgressTurn int
		totalTurns       = task.effectiveMax
	)
	onStep := func(ev fastgui.StepEvent) {
		if ev.Turn <= 0 || task.caller == nil || task.isCallerGone() {
			return
		}
		progMu.Lock()
		if ev.Turn <= lastProgressTurn {
			progMu.Unlock()
			return
		}
		lastProgressTurn = ev.Turn
		progMu.Unlock()

		progress := ev.Turn
		if progress > totalTurns {
			progress = totalTurns
		}
		msg := fmt.Sprintf("第 %d/%d 轮：整理结果", progress, totalTurns)
		if ev.ToolName != "" {
			msg = fmt.Sprintf("第 %d/%d 轮：%s", progress, totalTurns, ev.ToolName)
		}
		_ = task.caller.Send(map[string]any{
			"type":     "zeta_progress",
			"progress": progress,
			"total":    totalTurns,
			"message":  msg,
		})
	}

	opts := fastgui.Config{
		DisplayMode:          task.params.displayMode,
		MaxTurns:             task.effectiveMax,
		MaxImageEdge:         task.params.imageMaxEdge,
		ExtraTools:           task.params.extraTools,
		AllowAllTools:        task.params.allowAllTools,
		SkipReleaseOnSuccess: !task.params.releaseGUI,
		OnStep:               onStep,
	}
	res, runErr = h.fastGUI.Run(task.taskCtx, caller, task.params.task, opts)
}

func formatGUITaskSummary(res fastgui.RunResult, extraWarnings []string, abortReason string, runErr error) (string, bool) {
	status := res.Status
	errText := strings.TrimSpace(res.Error)
	if abortReason != "" {
		status = fastgui.StatusError
		errText = abortReason
	} else if status == "" {
		if runErr != nil {
			if errors.Is(runErr, context.Canceled) {
				status = fastgui.StatusCancelled
			} else {
				status = fastgui.StatusError
			}
		} else {
			status = fastgui.StatusCompleted
		}
	}

	isError := status == fastgui.StatusError || status == fastgui.StatusCancelled || runErr != nil
	if status == fastgui.StatusCancelled && errText == "" {
		errText = "任务已取消"
	} else if errText == "" && runErr != nil {
		errText = fastgui.FormatAPIError(runErr, "")
	}

	var b strings.Builder
	b.WriteString("status: ")
	b.WriteString(string(status))
	if ep := strings.TrimSpace(res.EndpointName); ep != "" {
		b.WriteString("\nendpoint: ")
		b.WriteString(ep)
	}
	b.WriteString("\nturns: ")
	b.WriteString(strconv.Itoa(res.Turns))
	b.WriteString("\nreleased_gui: ")
	b.WriteString(strconv.FormatBool(res.ReleasedGUI))

	if reply := strings.TrimSpace(res.Reply); reply != "" {
		b.WriteString("\nreply:\n")
		b.WriteString(reply)
	}
	if errText != "" {
		b.WriteString("\nerror: ")
		b.WriteString(errText)
	}
	if obs := strings.TrimSpace(res.LastObservation); obs != "" {
		b.WriteString("\nlast_observation:\n")
		b.WriteString(obs)
	}

	warnings := make([]string, 0, len(extraWarnings)+len(res.Warnings))
	for _, w := range extraWarnings {
		if s := strings.TrimSpace(w); s != "" {
			warnings = append(warnings, s)
		}
	}
	for _, w := range res.Warnings {
		if s := strings.TrimSpace(w); s != "" {
			warnings = append(warnings, s)
		}
	}
	if len(warnings) > 0 {
		b.WriteString("\nwarnings:")
		for _, w := range warnings {
			b.WriteString("\n- ")
			b.WriteString(w)
		}
	}
	return b.String(), isError
}

type internalMCPCaller struct {
	hub   *Hub
	task  *activeGUITask
	rpcID atomic.Int64
}

func (c *internalMCPCaller) ListTools(ctx context.Context) ([]fastgui.ToolDef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var all []fastgui.ToolDef
	if len(c.task.providerSnap.Tools) > 0 {
		all = make([]fastgui.ToolDef, 0, len(c.task.providerSnap.Tools))
		for _, raw := range c.task.providerSnap.Tools {
			var td fastgui.ToolDef
			if json.Unmarshal(raw, &td) == nil && td.Name != "" {
				all = append(all, td)
			}
		}
	} else {
		rawResp, err := c.sendInternalRPC(ctx, "tools/list", map[string]any{}, "", c.task.initialBinding, c.task.initialHasBinding, false)
		if err != nil {
			return nil, err
		}
		var rpcResp struct {
			Result struct {
				Tools []fastgui.ToolDef `json:"tools"`
			} `json:"result"`
			Error *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rawResp, &rpcResp); err != nil {
			return nil, fmt.Errorf("decode tools/list: %w", err)
		}
		if rpcResp.Error != nil {
			return nil, fmt.Errorf("phone MCP error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
		}
		all = rpcResp.Result.Tools
	}

	// 永久硬排除 run_gui_task；带初始对话绑定时预过滤当前已禁工具。
	filtered := make([]fastgui.ToolDef, 0, len(all))
	for _, td := range all {
		if td.Name == "" || td.Name == runGUITaskToolName {
			continue
		}
		if c.task.initialHasBinding && c.task.initialBinding.IsDenied(td.Name) {
			continue
		}
		filtered = append(filtered, td)
	}
	return filtered, nil
}

func (c *internalMCPCaller) CallTool(ctx context.Context, name string, args map[string]any) (fastgui.ToolResult, error) {
	if name == runGUITaskToolName {
		return fastgui.ToolResult{
			IsError: true,
			Blocks:  []fastgui.ContentBlock{{Type: "text", Text: "run_gui_task cannot be called recursively."}},
		}, nil
	}

	isCleanup := fastgui.IsInternalCleanup(ctx)
	curBinding := c.task.initialBinding
	curHasBinding := c.task.initialHasBinding

	// 仅当入口 initialHasBinding == true 且非内部清理调用时，子步前实时复核最新对话绑定与一层 run_steps 权限。
	if c.task.initialHasBinding && !isCleanup {
		if c.hub.lookup == nil {
			c.task.setAbortReason("所属对话已结束或切换，已中止手机操作")
			c.task.taskCancel()
			return fastgui.ToolResult{}, context.Canceled
		}
		latest, ok := c.hub.lookup(c.task.hostKey, int(c.task.provider.ID()))
		if !ok || latest.ConvKey != c.task.initialConvKey {
			c.task.setAbortReason("所属对话已结束或切换，已中止手机操作")
			c.task.taskCancel()
			return fastgui.ToolResult{}, context.Canceled
		}
		if deniedName, denied := deniedToolInCall(latest, name, args); denied {
			return fastgui.ToolResult{
				IsError: true,
				Blocks:  []fastgui.ContentBlock{{Type: "text", Text: "Tool " + deniedName + " is disabled during unattended runs."}},
			}, nil
		}
		curBinding = latest
		curHasBinding = true
	}

	if args == nil {
		args = map[string]any{}
	}
	turn := fastgui.TurnFromContext(ctx)
	msgID := ""
	if turn > 0 {
		msgID = fmt.Sprintf("fg-%s-t%d", c.task.id, turn)
	} else if isCleanup {
		msgID = fmt.Sprintf("fg-%s-cleanup", c.task.id)
	}

	rawResp, err := c.sendInternalRPC(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	}, msgID, curBinding, curHasBinding, isCleanup)
	if err != nil {
		return fastgui.ToolResult{}, err
	}
	return decodeMCPToolResult(rawResp)
}

func decodeMCPToolResult(rawResp json.RawMessage) (fastgui.ToolResult, error) {
	var rpcResp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rawResp, &rpcResp); err != nil {
		return fastgui.ToolResult{}, fmt.Errorf("decode phone MCP response: %w", err)
	}
	if rpcResp.Error != nil {
		return fastgui.ToolResult{}, fmt.Errorf("phone MCP error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if len(bytes.TrimSpace(rpcResp.Result)) == 0 {
		return fastgui.ToolResult{}, errors.New("phone returned empty MCP result")
	}
	var out fastgui.ToolResult
	if err := json.Unmarshal(rpcResp.Result, &out); err != nil {
		return fastgui.ToolResult{}, fmt.Errorf("decode phone tool result: %w", err)
	}
	return out, nil
}

// sendInternalRPC 向固定提供端发送一条内部 MCP 请求并经一次性完成通道等待回包：
// - 绝不漂移到其他提供端连接；
// - caller 始终为 nil，通过 pendingCall.complete 收口断连/替换/注销/回包/取消；
// - 绝不持 Hub.mu 调用 prov.Send，由单条 call.sendMu 串行化 send 与 cancel。
func (c *internalMCPCaller) sendInternalRPC(
	ctx context.Context,
	method string,
	params map[string]any,
	messageID string,
	binding conv.PhoneBinding,
	hasBinding bool,
	isCleanup bool,
) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rpcID := c.rpcID.Add(1)
	msgBytes, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      rpcID,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}

	h := c.hub
	fixedProv := c.task.provider
	fixedSlot := c.task.deviceSlot

	h.mu.Lock()
	if h.draining && !isCleanup {
		h.mu.Unlock()
		return nil, context.Canceled
	}
	cur := h.providers[fixedSlot]
	if cur == nil || cur.client != fixedProv || h.clientDevice[fixedProv] != fixedSlot {
		h.mu.Unlock()
		return nil, errors.New("手机端连接已断开，手机工具调用中止")
	}
	reqID := h.nextReqIDLocked()
	call := &pendingCall{
		reqID:     reqID,
		caller:    nil, // 内部子步必须 caller == nil，绝不误调外层 caller.Reply
		provider:  fixedProv,
		hostKey:   c.task.hostKey,
		clientKey: c.task.clientKey,
		messageID: messageID,
		taskID:    c.task.id,
		isCleanup: isCleanup,
		doneCh:    make(chan internalCallOutcome, 1),
	}
	if hasBinding {
		call.conv = binding.Conv
		call.convKey = binding.ConvKey
		call.sessionID = binding.SessionID
		call.harness = binding.Harness
	}
	h.pending[reqID] = call
	h.mu.Unlock()

	push := call.pushBase("phone.call")
	push["request_id"] = reqID
	push["message"] = json.RawMessage(msgBytes)

	// 在单条调用的小锁 sendMu 内发送，绝不持 Hub.mu 调 prov.Send。
	call.sendMu.Lock()
	if call.canceled || ctx.Err() != nil {
		call.canceled = true
		call.sendMu.Unlock()
		h.mu.Lock()
		h.deletePendingLocked(reqID)
		h.mu.Unlock()
		call.complete(nil, context.Canceled)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, context.Canceled
	}
	sendErr := fixedProv.Send(push)
	if sendErr == nil {
		call.sent = true
	}
	call.sendMu.Unlock()

	if sendErr != nil {
		h.mu.Lock()
		_, existed := h.deletePendingLocked(reqID)
		h.mu.Unlock()
		if !existed {
			select {
			case out := <-call.doneCh:
				return out.resp, out.err
			default:
			}
		}
		errDisconnected := errors.New("手机端连接已断开，无法发送手机工具调用")
		call.complete(nil, errDisconnected)
		return nil, errDisconnected
	}

	select {
	case out := <-call.doneCh:
		return out.resp, out.err
	case <-ctx.Done():
		h.mu.Lock()
		_, stillPending := h.deletePendingLocked(reqID)
		provOnline := h.clientDevice[fixedProv] != ""
		h.mu.Unlock()

		if !stillPending {
			// 在我们抢到锁之前已经由回包或断连完成。
			select {
			case out := <-call.doneCh:
				return out.resp, out.err
			default:
			}
		}
		call.complete(nil, ctx.Err())
		if stillPending && provOnline {
			call.cancelIfSent()
		}
		return nil, ctx.Err()
	}
}
