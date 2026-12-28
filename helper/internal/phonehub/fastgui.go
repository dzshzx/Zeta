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
	maxLiveLogBytes    = 64 << 10
	trimLiveLogBytes   = 48 << 10
)

const userSupplementNote = "用户发送了补充指令，已暂停当前手机快速操作并保留已完成步骤摘要，请立即结合用户最新消息决定继续或调整"

type runGUITaskParams struct {
	task                  string
	displayMode           fastgui.DisplayMode
	releaseGUI            bool
	maxTurns              int
	extraTools            []string
	allowAllTools         bool
	imageMaxEdge          int
	returnFinalScreenshot bool
}

func parseRunGUITaskParams(raw json.RawMessage) (runGUITaskParams, error) {
	var in struct {
		Task                  string   `json:"task"`
		Display               string   `json:"display"`
		ReleaseGUI            *bool    `json:"release_gui"`
		MaxTurns              int      `json:"max_turns"`
		ExtraTools            []string `json:"extra_tools"`
		AllowAllTools         bool     `json:"allow_all_tools"`
		ImageMaxEdge          int      `json:"image_max_edge"`
		ReturnFinalScreenshot bool     `json:"return_final_screenshot"`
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
		task:                  task,
		displayMode:           mode,
		releaseGUI:            releaseGUI,
		maxTurns:              maxTurns,
		extraTools:            in.ExtraTools,
		allowAllTools:         in.AllowAllTools,
		imageMaxEdge:          imgEdge,
		returnFinalScreenshot: in.ReturnFinalScreenshot,
	}, nil
}

var mainScreenGlobalKeys = map[string]bool{
	"wake":           true,
	"notifications":  true,
	"quick_settings": true,
}

func isDisplayMain(args map[string]any) bool {
	s, ok := args["display"].(string)
	return ok && strings.EqualFold(strings.TrimSpace(s), "main")
}

func isGlobalMainKey(args map[string]any) bool {
	s, ok := args["key"].(string)
	return ok && mainScreenGlobalKeys[strings.ToLower(strings.TrimSpace(s))]
}

func singleToolTouchesMain(op string, args map[string]any) bool {
	switch op {
	case "show_to_user":
		return true
	case "open_app", "screen":
		return isDisplayMain(args)
	case "press_key":
		return isGlobalMainKey(args)
	}
	return false
}

// touchesMainDisplay 报告外部原子手机工具调用是否显式触及物理主屏（绝不误伤后台虚拟屏操作）。
func touchesMainDisplay(toolName string, args map[string]any) bool {
	if toolName != "run_steps" {
		return singleToolTouchesMain(toolName, args)
	}
	rawSteps, ok := args["steps"].([]any)
	if !ok {
		return false
	}
	for _, item := range rawSteps {
		step, ok := item.(map[string]any)
		if !ok {
			continue
		}
		op := ""
		for _, k := range []string{"op", "action"} {
			if v, ok := step[k].(string); ok {
				if norm := strings.ToLower(strings.TrimSpace(v)); norm != "" {
					op = norm
					break
				}
			}
		}
		if singleToolTouchesMain(op, step) {
			return true
		}
	}
	return false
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
	for _, op := range fastgui.RunStepsOps(toolName, args) {
		if op != "" && binding.IsDenied(op) {
			return op, true
		}
	}
	return "", false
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
	supplemented bool
	finished     bool
	hostCancelEv *conv.PhoneHostEvent
	liveHint     string
	liveLog      strings.Builder
	liveDone     bool
}

func (t *activeGUITask) tryMarkSupplemented() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hostCancelEv != nil || t.taskCtx.Err() != nil || t.finished {
		return false
	}
	t.supplemented = true
	return true
}

func (t *activeGUITask) markFinished() {
	t.mu.Lock()
	t.finished = true
	t.mu.Unlock()
}

func (t *activeGUITask) isSupplemented() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.supplemented
}

func (t *activeGUITask) setLiveHint(hint string) (string, bool) {
	t.mu.Lock()
	t.liveHint = hint
	done := t.liveDone
	t.mu.Unlock()
	return hint, done
}

func (t *activeGUITask) appendLiveLog(line string) (string, string, bool) {
	t.mu.Lock()
	t.liveLog.WriteString(line)
	if t.liveLog.Len() > maxLiveLogBytes {
		cur := t.liveLog.String()
		cut := len(cur) - trimLiveLogBytes
		if nl := strings.IndexByte(cur[cut:], '\n'); nl >= 0 {
			cut += nl + 1
		}
		t.liveLog.Reset()
		t.liveLog.WriteString(cur[cut:])
	}
	hint := t.liveHint
	out := t.liveLog.String()
	done := t.liveDone
	t.mu.Unlock()
	return hint, out, done
}

func (t *activeGUITask) markLiveDone(summaryLine string) string {
	t.mu.Lock()
	if summaryLine != "" {
		t.liveLog.WriteString(summaryLine)
	}
	t.liveDone = true
	out := t.liveLog.String()
	t.mu.Unlock()
	return out
}

func (t *activeGUITask) liveOutput() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.liveLog.String()
}

func (t *activeGUITask) recordHostCancel(ev conv.PhoneHostEvent) {
	cp := ev
	if len(ev.Holders) > 0 {
		cp.Holders = maps.Clone(ev.Holders)
	} else {
		cp.Holders = nil
	}
	t.mu.Lock()
	t.supplemented = false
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
	return cancelEventMatches(ev, t.initialConvKey, t.hostKey, t.initialBinding.SessionID)
}

func mcpGUITaskResultJSON(id json.RawMessage, text string, isError bool, status fastgui.RunStatus, finalShot *fastgui.ContentBlock) json.RawMessage {
	content := []any{
		map[string]any{
			"type": "text",
			"text": text,
		},
	}
	// 严禁对登录/验证码/支付类 needs_user 附带截图。
	if finalShot != nil && status != fastgui.StatusNeedsUser && finalShot.Data != "" {
		mime := strings.TrimSpace(finalShot.MimeType)
		if mime == "" {
			mime = "image/png"
		}
		content = append(content, map[string]any{
			"type":     "image",
			"mimeType": mime,
			"data":     finalShot.Data,
		})
	}
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": isError,
			"content": content,
		},
	})
	return json.RawMessage(b)
}

func mcpGUITaskToolReply(id json.RawMessage, text string, isError bool, status fastgui.RunStatus, finalShot *fastgui.ContentBlock) map[string]any {
	return map[string]any{"response": mcpGUITaskResultJSON(id, text, isError, status, finalShot)}
}

func mcpTextResultJSON(id json.RawMessage, text string, isError bool) json.RawMessage {
	return mcpGUITaskResultJSON(id, text, isError, "", nil)
}

func (h *Hub) collectMatchingGUITasksLocked(ev conv.PhoneHostEvent, mark func(*activeGUITask) bool) (taskCancels []context.CancelFunc, internalCancels []*pendingCall) {
	var matchedTaskIDs map[string]struct{}
	for id, task := range h.guiTasks {
		if !task.matchesCancelEvent(ev) {
			continue
		}
		if mark != nil && !mark(task) {
			continue
		}
		taskCancels = append(taskCancels, task.taskCancel)
		if matchedTaskIDs == nil {
			matchedTaskIDs = map[string]struct{}{}
		}
		matchedTaskIDs[id] = struct{}{}
	}
	if len(matchedTaskIDs) > 0 {
		internalCancels = h.collectTaskInternalCancelsLocked(func(taskID string) bool {
			_, ok := matchedTaskIDs[taskID]
			return ok
		})
	}
	return taskCancels, internalCancels
}

func cancelGUITasks(taskCancels []context.CancelFunc, internalCancels []*pendingCall) {
	for _, cancel := range taskCancels {
		cancel()
	}
	for _, p := range internalCancels {
		p.cancelIfSent()
	}
}

// OnUserSupplement 在用户发送补充指令（胶囊「补充一句」或聊天框非打断发送）时，
// 优雅中止同会话的活跃 run_gui_task：允许 defer release_gui 正常收尾，并以 isError=false 回交主 Agent。
func (h *Hub) OnUserSupplement(ev conv.PhoneHostEvent) bool {
	h.mu.Lock()
	taskCancels, internalCancels := h.collectMatchingGUITasksLocked(ev, (*activeGUITask).tryMarkSupplemented)
	h.mu.Unlock()

	cancelGUITasks(taskCancels, internalCancels)
	return len(taskCancels) > 0
}

// TaskOutput 返回指定对话当前活跃 run_gui_task 的托管步进日志；无活跃任务时 ok 为 false。
func (h *Hub) TaskOutput(convKey string) (string, bool) {
	if convKey == "" {
		return "", false
	}
	h.mu.Lock()
	var target *activeGUITask
	for _, task := range h.guiTasks {
		if task.initialConvKey == convKey {
			target = task
			break
		}
	}
	h.mu.Unlock()
	if target == nil {
		return "", false
	}
	return target.liveOutput(), true
}

func mcpTextToolReply(id json.RawMessage, text string, isError bool) map[string]any {
	return map[string]any{"response": mcpTextResultJSON(id, text, isError)}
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
		h.clearWaiter(waiter)
		return mcpTextToolReply(mcpID, err.Error(), true), nil
	}

	// 实时复核 FastGUI 服务就绪状态（未就绪直接拒单，不触发唤醒离线手机）。
	if h.fastGUI == nil {
		h.clearWaiter(waiter)
		return mcpTextToolReply(mcpID, "主机未开启手机快速操作（FastGUI），请前往主机设置 → 手机快速操作启用并配置视觉模型端点。", true), nil
	}
	svcCfg := h.fastGUI.Config()
	if svcCfg.ConfigError != "" {
		h.clearWaiter(waiter)
		return mcpTextToolReply(mcpID, svcCfg.ConfigError, true), nil
	}
	if !h.fastGUI.Ready() {
		h.clearWaiter(waiter)
		return mcpTextToolReply(mcpID, "主机未开启手机快速操作（FastGUI）或尚未配置有效的激活端点，请前往主机设置 → 手机快速操作检查配置。", true), nil
	}

	target, reply, err, locked := h.resolveDispatchTarget(
		c, replyID, mcpID, runGUITaskToolName, nil,
		hostEnv, hostKey, clientKey, wantDeviceID,
		message, allowWake, waiter, binding, hasBinding, provID,
		"核心正在退出，已中止手机任务", offlineErr,
	)
	if !locked {
		return reply, err
	}

	// 原子登记主机进程内双向槽位互斥与物理主屏互斥。
	sessSlot := sessionSlotKey(target.hasBinding, target.binding, hostKey, clientKey)
	slotMutexKey := guiMutexKey(target.slot, sessSlot)
	if h.activeGUISlots[slotMutexKey] != "" || h.externalGUICalls[slotMutexKey] > 0 {
		h.clearWaiterLocked(waiter)
		h.mu.Unlock()
		return mcpTextToolReply(mcpID, "当前会话已有手机界面操作正在进行，请等待其完成后再调用 run_gui_task。", true), nil
	}
	if params.displayMode == fastgui.DisplayMain && h.mainDisplayTasks[target.slot] != "" {
		h.clearWaiterLocked(waiter)
		h.mu.Unlock()
		return mcpTextToolReply(mcpID, "该设备物理主屏正被另一项 run_gui_task 占用，请等待完成或改用 display: \"auto\" 在后台虚拟屏执行。", true), nil
	}
	h.clearWaiterLocked(waiter)

	// 裁剪显式 extra_tools 中命中禁令、递归或未知工具名并记告警。
	cleanExtra, extraWarnings := sanitizeExtraTools(params.extraTools, target.hasBinding, target.binding, target.providerSnap.Tools)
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
		provider:          target.provider,
		deviceSlot:        target.slot,
		guiSlotKey:        slotMutexKey,
		usesMain:          params.displayMode == fastgui.DisplayMain,
		providerSnap:      target.providerSnap,
		hostKey:           hostKey,
		clientKey:         clientKey,
		initialHasBinding: target.hasBinding,
		initialConvKey:    target.binding.ConvKey,
		initialBinding:    target.binding,
		params:            params,
		effectiveMax:      effectiveMax,
		extraWarnings:     extraWarnings,
		taskCtx:           taskCtx,
		taskCancel:        taskCancel,
		stopLink:          stopLink,
	}

	h.activeGUISlots[slotMutexKey] = taskID
	if task.usesMain {
		h.mainDisplayTasks[target.slot] = taskID
	}
	h.guiTasks[taskID] = task
	h.guiWG.Add(1)
	h.finishDispatchLocked(waiter)
	h.mu.Unlock()

	go h.runGUITask(task)
	return core.Later, nil
}

func sanitizeExtraTools(raw []string, hasBinding bool, binding conv.PhoneBinding, providerTools []json.RawMessage) (clean []string, warnings []string) {
	if len(raw) == 0 {
		return nil, nil
	}
	var known map[string]bool
	if len(providerTools) > 0 {
		known = make(map[string]bool, len(providerTools))
		for _, rt := range providerTools {
			var head struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(rt, &head) == nil && head.Name != "" {
				known[head.Name] = true
			}
		}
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
		if len(known) > 0 && !known[name] {
			warnings = append(warnings, fmt.Sprintf("未在手机工具清单中找到扩展工具：%s（可能拼写有误或当前版本不支持）", name))
			continue
		}
		clean = append(clean, name)
	}
	return clean, warnings
}

func phoneToolLabel(name string) string {
	switch name {
	case "screen":
		return "观察屏幕"
	case "tap":
		return "点按"
	case "long_press":
		return "长按"
	case "swipe":
		return "滑动"
	case "scroll":
		return "滚动"
	case "type_text":
		return "输入文本"
	case "press_key":
		return "按键"
	case "wait":
		return "等待"
	case "open_app":
		return "打开应用"
	case "run_steps":
		return "批量操作"
	case "show_to_user":
		return "交给用户"
	case "screen_record":
		return "录屏"
	case "release_gui":
		return "释放控制"
	case "clipboard":
		return "剪贴板"
	case "browser":
		return "浏览器"
	case "":
		return "整理结果"
	default:
		return name
	}
}

func formatPhaseHint(turn, maxTurns int, phase, detail string) string {
	if turn <= 0 {
		turn = 1
	}
	if maxTurns > 0 && turn > maxTurns {
		turn = maxTurns
	}
	switch phase {
	case "thinking":
		return fmt.Sprintf("第 %d/%d 轮 · 视觉模型思考中", turn, maxTurns)
	case "tool":
		return fmt.Sprintf("第 %d/%d 轮 · %s", turn, maxTurns, phoneToolLabel(detail))
	default:
		if detail != "" {
			return fmt.Sprintf("第 %d/%d 轮 · %s", turn, maxTurns, phoneToolLabel(detail))
		}
		return fmt.Sprintf("第 %d/%d 轮 · 执行中", turn, maxTurns)
	}
}

func formatStepLogLine(ev fastgui.StepEvent, totalTurns int) string {
	label := phoneToolLabel(ev.ToolName)
	var b strings.Builder
	fmt.Fprintf(&b, "[第 %d/%d 轮] %s（模型 %.1fs，工具 %.1fs", ev.Turn, totalTurns, label, ev.ModelDuration.Seconds(), ev.ToolDuration.Seconds())
	if ev.IsError {
		b.WriteString("，报错")
	}
	if ev.Guard != nil {
		b.WriteString("，防卡死：")
		b.WriteString(string(ev.Guard.Kind))
	}
	b.WriteString("）\n")
	return b.String()
}

func logToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	var b strings.Builder
	for _, r := range s {
		if r <= ' ' || r == '=' {
			b.WriteByte('_')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func logFastGUIDone(status fastgui.RunStatus, res fastgui.RunResult, failover bool) {
	ep := res.EndpointID
	if ep == "" {
		ep = res.EndpointName
	}
	log.Printf(
		"phonehub: fastgui_done status=%s endpoint=%s turns=%d wall_ms=%d model_ms=%d tool_ms=%d prompt_tok=%d cached_tok=%d comp_tok=%d reason_tok=%d tool_errors=%d guards=%d failover=%v",
		logToken(string(status)),
		logToken(ep),
		res.Turns,
		res.WallDuration.Milliseconds(),
		res.ModelDuration.Milliseconds(),
		res.ToolDuration.Milliseconds(),
		res.Usage.PromptTokens,
		res.Usage.CachedTokens,
		res.Usage.CompletionTokens,
		res.Usage.ReasoningTokens,
		res.ToolErrors,
		len(res.GuardTriggers),
		failover,
	)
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

		// 先摘除任务表项并取出被延后的会话级取消事件；若需补发，暂保留槽位至锁外 Send 完成后再释放，
		// 消除新调用插队超越旧取消的窗口（绝不持 h.mu 调 Send）。
		releaseSlotsLocked := func() {
			if h.activeGUISlots[task.guiSlotKey] == task.id {
				delete(h.activeGUISlots, task.guiSlotKey)
			}
			if task.usesMain && h.mainDisplayTasks[task.deviceSlot] == task.id {
				delete(h.mainDisplayTasks, task.deviceSlot)
			}
		}
		h.mu.Lock()
		delete(h.guiTasks, task.id)
		provOnline := task.provider != nil && h.providers[task.deviceSlot] != nil && h.providers[task.deviceSlot].client == task.provider
		ev, hasCancel := task.takeHostCancel()
		deferSend := provOnline && hasCancel
		if !deferSend {
			releaseSlotsLocked()
		}
		h.mu.Unlock()

		// 任务（含兜底 release_gui）结束后补发被 OnCancel 延后的会话级无 request_id phone.cancel，复位手机端闸门后再释放槽位。
		if deferSend {
			_ = task.provider.Send(buildSessionCancelMsg(ev, task.provider))
			h.mu.Lock()
			releaseSlotsLocked()
			h.mu.Unlock()
		}

		abortReason := task.getAbortReason()
		supplemented := task.isSupplemented()
		finalStatus := resolveGUITaskStatus(res.Status, abortReason, supplemented, runErr)
		logFastGUIDone(finalStatus, res, res.FailoverFrom != "")

		if h.onGUIProgress != nil && task.initialConvKey != "" {
			doneLine := fmt.Sprintf("[结束] %s（共 %d 轮，耗时 %.1fs）\n", finalStatus, res.Turns, res.WallDuration.Seconds())
			finalLog := task.markLiveDone(doneLine)
			h.onGUIProgress(GUIProgressEvent{
				ConvKey: task.initialConvKey,
				HostKey: task.hostKey,
				Output:  finalLog,
				Done:    true,
			})
		}

		var standbyID, standbyName string
		if finalStatus == fastgui.StatusError && abortReason == "" && !errors.Is(runErr, fastgui.ErrBridgeTimeout) && h.standbyEndpoint != nil {
			standbyID, standbyName = h.standbyEndpoint(res.EndpointID)
		}

		if task.caller != nil && !task.isCallerGone() {
			text, isErr := formatGUITaskSummary(res, task.extraWarnings, abortReason, supplemented, standbyID, standbyName, runErr)
			task.caller.Reply(task.replyID, mcpGUITaskToolReply(task.mcpID, text, isErr, finalStatus, res.FinalScreenshot), nil)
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
	onPhase := func(turn, maxTurns int, phase, detail string) {
		if maxTurns <= 0 {
			maxTurns = totalTurns
		}
		hint, done := task.setLiveHint(formatPhaseHint(turn, maxTurns, phase, detail))
		if h.onGUIProgress != nil && task.initialConvKey != "" && !done {
			h.onGUIProgress(GUIProgressEvent{
				ConvKey: task.initialConvKey,
				HostKey: task.hostKey,
				Hint:    hint,
				Done:    false,
			})
		}
	}
	onStep := func(ev fastgui.StepEvent) {
		if ev.Turn <= 0 {
			return
		}
		hint, out, done := task.appendLiveLog(formatStepLogLine(ev, totalTurns))
		if h.onGUIProgress != nil && task.initialConvKey != "" && !done {
			h.onGUIProgress(GUIProgressEvent{
				ConvKey: task.initialConvKey,
				HostKey: task.hostKey,
				Hint:    hint,
				Output:  out,
				Done:    false,
			})
		}
		if task.caller == nil || task.isCallerGone() {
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
		msg := fmt.Sprintf("第 %d/%d 轮：%s", progress, totalTurns, phoneToolLabel(ev.ToolName))
		_ = task.caller.Send(map[string]any{
			"type":     "zeta_progress",
			"progress": progress,
			"total":    totalTurns,
			"message":  msg,
		})
	}

	opts := fastgui.Config{
		DisplayMode:           task.params.displayMode,
		MaxTurns:              task.effectiveMax,
		MaxImageEdge:          task.params.imageMaxEdge,
		ExtraTools:            task.params.extraTools,
		AllowAllTools:         task.params.allowAllTools,
		SkipReleaseOnSuccess:  !task.params.releaseGUI,
		ReturnFinalScreenshot: task.params.returnFinalScreenshot,
		OnPhase:               onPhase,
		OnStep:                onStep,
	}
	res, runErr = h.fastGUI.Run(task.taskCtx, caller, task.params.task, opts)
	task.markFinished()
}

const statusInterruptedByUser fastgui.RunStatus = "interrupted_by_user"

func resolveGUITaskStatus(status fastgui.RunStatus, abortReason string, supplemented bool, runErr error) fastgui.RunStatus {
	if abortReason != "" {
		return fastgui.StatusError
	}
	if supplemented && (status == fastgui.StatusCancelled || (status == "" && errors.Is(runErr, context.Canceled))) {
		return statusInterruptedByUser
	}
	if status != "" {
		return status
	}
	if runErr != nil {
		if errors.Is(runErr, context.Canceled) {
			return fastgui.StatusCancelled
		}
		return fastgui.StatusError
	}
	return fastgui.StatusCompleted
}

func joinInts(nums []int) string {
	parts := make([]string, len(nums))
	for i, n := range nums {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

func formatGUITaskSummary(res fastgui.RunResult, extraWarnings []string, abortReason string, supplemented bool, standbyID, standbyName string, runErr error) (string, bool) {
	status := resolveGUITaskStatus(res.Status, abortReason, supplemented, runErr)
	isInterrupted := status == statusInterruptedByUser
	errText := strings.TrimSpace(res.Error)
	if abortReason != "" {
		errText = abortReason
	} else if isInterrupted {
		errText = ""
	}

	isError := status == fastgui.StatusError || status == fastgui.StatusCancelled || (runErr != nil && !isInterrupted)
	if status == fastgui.StatusCancelled && errText == "" {
		errText = "任务已取消"
	} else if !isInterrupted && errText == "" && runErr != nil {
		errText = fastgui.FormatAPIError(runErr, "")
	}

	var b strings.Builder
	b.WriteString("status: ")
	b.WriteString(string(status))
	if ep := strings.TrimSpace(res.EndpointName); ep != "" {
		b.WriteString("\nendpoint: ")
		b.WriteString(ep)
	}
	if from := strings.TrimSpace(res.FailoverFrom); from != "" {
		b.WriteString("\nfailover_from: ")
		b.WriteString(from)
	}
	if sid := strings.TrimSpace(standbyID); sid != "" {
		b.WriteString("\nstandby_endpoint_id: ")
		b.WriteString(sid)
		if sname := strings.TrimSpace(standbyName); sname != "" {
			b.WriteString("\nstandby_endpoint_name: ")
			b.WriteString(sname)
		}
	}
	b.WriteString("\nturns: ")
	b.WriteString(strconv.Itoa(res.Turns))
	b.WriteString("\nwall_ms: ")
	b.WriteString(strconv.FormatInt(res.WallDuration.Milliseconds(), 10))
	b.WriteString("\nmodel_ms: ")
	b.WriteString(strconv.FormatInt(res.ModelDuration.Milliseconds(), 10))
	b.WriteString("\ntool_ms: ")
	b.WriteString(strconv.FormatInt(res.ToolDuration.Milliseconds(), 10))
	b.WriteString("\nreleased_gui: ")
	b.WriteString(strconv.FormatBool(res.ReleasedGUI))

	if from := strings.TrimSpace(res.FailoverFrom); from != "" {
		b.WriteString("\nfailover_note: 主端点「")
		b.WriteString(from)
		b.WriteString("」故障，已自动降级")
		if ep := strings.TrimSpace(res.EndpointName); ep != "" {
			b.WriteString("至「")
			b.WriteString(ep)
			b.WriteString("」")
		}
		if reason := strings.TrimSpace(res.FailoverReason); reason != "" {
			b.WriteString("（")
			b.WriteString(reason)
			b.WriteString("）")
		}
	}
	if isInterrupted {
		b.WriteString("\nnote: ")
		b.WriteString(userSupplementNote)
	}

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

	if res.Usage.PromptTokens > 0 || res.Usage.CachedTokens > 0 || res.Usage.CompletionTokens > 0 || res.Usage.ReasoningTokens > 0 {
		fmt.Fprintf(&b, "\nusage: prompt=%d cached=%d completion=%d reasoning=%d",
			res.Usage.PromptTokens, res.Usage.CachedTokens, res.Usage.CompletionTokens, res.Usage.ReasoningTokens)
	}
	if len(res.Steps) > 0 {
		b.WriteString("\nsteps:")
		for _, st := range res.Steps {
			tool := st.ToolName
			if tool == "" {
				tool = "reply"
			}
			fmt.Fprintf(&b, "\n- t%d %s model=%dms tool=%dms",
				st.Turn, tool, st.ModelDuration.Milliseconds(), st.ToolDuration.Milliseconds())
			if st.IsError {
				b.WriteString(" error")
			}
			if st.Guard != nil {
				b.WriteString(" guard=")
				b.WriteString(string(st.Guard.Kind))
			}
		}
	}
	if len(res.GuardTriggers) > 0 {
		b.WriteString("\nguard_triggers:")
		for _, g := range res.GuardTriggers {
			fmt.Fprintf(&b, "\n- t%d %s: %s", g.Turn, g.Kind, strings.TrimSpace(g.Message))
		}
	}
	if len(res.BlackFrameTurns) > 0 {
		b.WriteString("\nblack_frame_turns: ")
		b.WriteString(joinInts(res.BlackFrameTurns))
	}
	if len(res.ANRDialogTurns) > 0 {
		b.WriteString("\nanr_dialog_turns: ")
		b.WriteString(joinInts(res.ANRDialogTurns))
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
		Result *fastgui.ToolResult `json:"result"`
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
	if rpcResp.Result == nil {
		return fastgui.ToolResult{}, errors.New("phone returned empty MCP result")
	}
	return *rpcResp.Result, nil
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

	canceled, sendErr := call.sendOnProvider(ctx, push)
	if canceled {
		h.mu.Lock()
		h.deletePendingLocked(reqID)
		h.mu.Unlock()
		call.complete(nil, context.Canceled)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, context.Canceled
	}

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
