package codexbridge

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexacct"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// RunOptions 是进程内启动 codex 桥接的完整配置，不依赖包级全局变量。
type RunOptions struct {
	bridgekit.Options
	// CodexBin 指定 codex 可执行文件路径；为空时取环境变量 ZETA_CODEX_BIN 或 PATH 中的 codex。
	CodexBin string
}

type inboundBlock struct {
	kind      string // "text" | "image"
	text      string
	mediaType string
	data      string
}

type queuedPrompt struct {
	uuid    string
	blocks  []inboundBlock
	text    string
	clear   bool
	compact bool
	review  bool
	waitCh  <-chan struct{}
}

type turnState struct {
	turnID      string
	q           queuedPrompt
	stream      *turnStream
	start       time.Time
	sid         string
	finished    bool
	interrupted bool
}

// UsageQueryFunc 允许 CLI 入口（Run）注入额度查询逻辑；进程内调用优先使用 RunOptions.UsageQuery。
var UsageQueryFunc func(ctx context.Context, home string) (json.RawMessage, error)

type bridge struct {
	ctx      context.Context
	opts     RunOptions
	home     string
	rpc      *rpcClient
	mcp      *bridgekit.MCPRelay
	out      *bridgekit.Emitter
	stderr   io.Writer
	exitCh   chan int
	exitOnce sync.Once
	closing  atomic.Bool
	imgMu    sync.Mutex
	imgDir   string
	imgSeq   int

	events    *bridgekit.EventQueue
	configRPC *bridgekit.EventQueue
	sessMu    sync.Mutex

	sessionID     string
	title         string
	currentModel  string
	defaultModel  string
	currentEffort string
	userMode      string
	models        json.RawMessage
	windowSize    int64
	contextTokens int64
	lastUsage     *tokenBreakdown
	totalUsage    *tokenBreakdown
	contextNotes  []string
	deniedTools   []string

	promptSeq   int
	planSeq     int
	prompts     []*pendingPrompt
	activeTasks map[string]*bgTask

	turnSeq    int
	activeTurn *turnState
	queue      []queuedPrompt
	curStream  *turnStream

	nowFunc func() time.Time
}

func (b *bridge) now() time.Time {
	if b.nowFunc != nil {
		return b.nowFunc()
	}
	return time.Now()
}

func (b *bridge) runOnLoop(fn func()) bool {
	if b.events == nil {
		fn()
		return true
	}
	return b.events.Do(fn)
}

func (b *bridge) postToLoop(fn func()) bool {
	if b.events == nil {
		fn()
		return true
	}
	return b.events.Post(fn)
}

func (b *bridge) postConfigRPC(fn func()) {
	if b.configRPC == nil {
		fn()
		return
	}
	b.configRPC.Post(fn)
}

func (b *bridge) rpcDone() <-chan struct{} {
	if b.rpc == nil {
		return nil
	}
	return b.rpc.done
}

// Run 执行 `zeta-helper codex-bridge [flags]`，返回进程退出码。
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts := RunOptions{Options: bridgekit.ParseFlags(args)}
	opts.ClientVersion = cmp.Or(ClientVersion, opts.ClientVersion)
	opts.UsageQuery = UsageQueryFunc
	return RunWithOptions(context.Background(), opts, stdin, stdout, stderr)
}

// RunWithOptions 以给定配置在当前进程内运行 codex 桥接，直到 stdin 关闭、ctx 取消或子进程退出，返回退出码。
func RunWithOptions(ctx context.Context, opts RunOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	if ctx == nil {
		ctx = context.Background()
	}
	opts.Options = opts.Options.WithDefaults()
	if !validPermissionMode(opts.PermissionMode) {
		_, _ = io.WriteString(stderr, "codex-bridge: unknown permission mode: "+opts.PermissionMode+"; using default\n")
		opts.PermissionMode = ""
	}
	b := &bridge{
		ctx:           ctx,
		opts:          opts,
		home:          opts.Home,
		out:           bridgekit.NewEmitter(stdout),
		stderr:        stderr,
		exitCh:        make(chan int, 1),
		userMode:      normalizePermissionMode(opts.PermissionMode),
		currentModel:  opts.Model,
		currentEffort: opts.Effort,
		title:         opts.Title,
	}
	if err := b.start(); err != nil {
		_, _ = io.WriteString(stderr, "codex-bridge: "+err.Error()+"\n")
		return 1
	}
	defer b.shutdown()

	go b.readStdin(stdin)
	select {
	case code := <-b.exitCh:
		return code
	case <-ctx.Done():
		return 0
	case <-b.rpc.done:
		return 1
	}
}

func (b *bridge) start() error {
	b.events = bridgekit.NewEventQueue()
	b.configRPC = bridgekit.NewEventQueue()

	var mcpSock string
	if b.opts.PhoneMCP && b.opts.HelperBin != "" {
		relay, err := bridgekit.StartMCPRelay("codex-mcp-", func(v any) {
			b.postToLoop(func() { b.emit(v) })
		})
		if err != nil {
			b.shutdown()
			return fmt.Errorf("start mcp relay: %w", err)
		}
		b.mcp = relay
		mcpSock = relay.SockPath()
	}

	codexBin := cmp.Or(strings.TrimSpace(b.opts.CodexBin), strings.TrimSpace(os.Getenv("ZETA_CODEX_BIN")))
	client, err := startAppServer(codexBin, b.home, b.opts.Cwd, mcpSock, b.opts.HelperBin, b.stderr,
		func(method string, params json.RawMessage) {
			b.postToLoop(func() { b.handleServerNotify(method, params) })
		},
		func(id json.RawMessage, method string, params json.RawMessage) {
			b.postToLoop(func() { b.handleServerRequest(id, method, params) })
		},
	)
	if err != nil {
		b.shutdown()
		return err
	}
	b.rpc = client
	if _, err := b.rpc.initialize(b.opts.ClientVersion); err != nil {
		b.shutdown()
		return fmt.Errorf("codex initialize: %w", err)
	}
	b.loadModels()
	return nil
}

func (b *bridge) shutdown() {
	b.closing.Store(true)
	if b.rpc != nil {
		b.rpc.close()
	}
	if b.configRPC != nil {
		b.configRPC.Close()
	}
	if b.events != nil {
		b.events.Close()
	}
	if b.mcp != nil {
		b.mcp.Close()
		b.mcp = nil
	}
	b.imgMu.Lock()
	if b.imgDir != "" {
		_ = os.RemoveAll(b.imgDir)
		b.imgDir = ""
	}
	b.imgMu.Unlock()
}

func (b *bridge) loadModels() {
	raw, err := b.rpc.call("model/list", map[string]any{})
	var list []map[string]any
	var defModel string
	if err == nil {
		list, defModel = parseModelList(raw)
	}
	if len(list) == 0 {
		list, defModel = fallbackModels()
	}
	encoded, _ := json.Marshal(list)
	b.runOnLoop(func() {
		b.models = encoded
		if b.defaultModel == "" && defModel != "" {
			b.defaultModel = defModel
		}
		if b.currentModel == "" && defModel != "" {
			b.currentModel = defModel
		}
	})
}

func parseModelList(raw json.RawMessage) ([]map[string]any, string) {
	var res struct {
		Data []struct {
			ID                        string `json:"id"`
			Model                     string `json:"model"`
			DisplayName               string `json:"displayName"`
			Description               string `json:"description"`
			Hidden                    bool   `json:"hidden"`
			IsDefault                 bool   `json:"isDefault"`
			SupportedReasoningEfforts []struct {
				ReasoningEffort string `json:"reasoningEffort"`
			} `json:"supportedReasoningEfforts"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return nil, ""
	}
	out := make([]map[string]any, 0, len(res.Data))
	var defModel string
	for _, m := range res.Data {
		if m.Hidden {
			continue
		}
		val := cmp.Or(m.Model, m.ID)
		if val == "" {
			continue
		}
		if m.IsDefault && defModel == "" {
			defModel = val
		}
		levels := make([]string, 0, len(m.SupportedReasoningEfforts))
		for _, e := range m.SupportedReasoningEfforts {
			if e.ReasoningEffort != "" {
				levels = append(levels, e.ReasoningEffort)
			}
		}
		entry := map[string]any{
			"value":       val,
			"displayName": cmp.Or(m.DisplayName, val),
			"description": m.Description,
		}
		if len(levels) > 0 {
			entry["supportsEffort"] = true
			entry["supportedEffortLevels"] = levels
		}
		out = append(out, entry)
	}
	if defModel == "" && len(out) > 0 {
		defModel, _ = out[0]["value"].(string)
	}
	return out, defModel
}

func fallbackModels() ([]map[string]any, string) {
	info := harnessdef.Codex.Info()
	out := make([]map[string]any, 0, len(info.FallbackModels))
	var defModel string
	for _, m := range info.FallbackModels {
		if defModel == "" {
			defModel = m.Value
		}
		entry := map[string]any{
			"value":       m.Value,
			"displayName": cmp.Or(m.Label, m.Value),
		}
		levels := info.Caps.EffortLevels
		if len(levels) == 0 {
			lower := strings.ToLower(m.Value)
			for _, me := range info.ModelEfforts {
				if strings.Contains(lower, strings.ToLower(me.Match)) && len(me.Levels) > 0 {
					levels = me.Levels
					break
				}
			}
		}
		if len(levels) == 0 && info.Caps.Effort != "" {
			levels = sessionproto.KnownEffortLevels
		}
		if len(levels) > 0 {
			entry["supportsEffort"] = true
			entry["supportedEffortLevels"] = levels
		}
		out = append(out, entry)
	}
	return out, defModel
}

func (b *bridge) ensureThread() error {
	b.sessMu.Lock()
	defer b.sessMu.Unlock()

	var alreadyReady bool
	var resume string
	var fork bool
	var model, mode string
	if !b.runOnLoop(func() {
		if b.sessionID != "" {
			alreadyReady = true
			return
		}
		resume = b.opts.Resume
		fork = b.opts.ForkSession
		model = b.currentModel
		mode = b.userMode
	}) {
		return errors.New("codex bridge closed")
	}
	if alreadyReady {
		return nil
	}

	params := map[string]any{
		"cwd":            b.opts.Cwd,
		"approvalPolicy": threadApprovalPolicy(mode),
		"sandbox":        threadSandboxMode(mode, b.opts.Sandbox),
	}
	if model != "" && model != "default" {
		params["model"] = model
	}
	if sys := strings.TrimSpace(b.opts.SystemPrompt); sys != "" {
		params["developerInstructions"] = sys
	}

	method := "thread/start"
	switch {
	case resume != "" && fork:
		method = "thread/fork"
		params["threadId"] = resume
	case resume != "":
		method = "thread/resume"
		params["threadId"] = resume
	}

	resRaw, err := b.rpc.call(method, params)
	if err != nil {
		return err
	}
	var res struct {
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoningEffort"`
		Thread          struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(resRaw, &res) != nil || res.Thread.ID == "" {
		return errors.New("codex app-server returned empty thread.id")
	}
	var initTitle string
	b.runOnLoop(func() {
		b.sessionID = res.Thread.ID
		b.opts.Resume = ""
		b.opts.ForkSession = false
		initTitle = strings.TrimSpace(b.title)
		if res.Model != "" {
			if b.defaultModel == "" {
				b.defaultModel = res.Model
			}
			if b.currentModel == "" || b.currentModel == "default" {
				b.currentModel = res.Model
			}
		}
		if res.ReasoningEffort != "" && b.currentEffort == "" {
			b.currentEffort = res.ReasoningEffort
		}
	})
	if resume == "" && initTitle != "" {
		_, _ = b.rpc.call("thread/name/set", map[string]any{"threadId": res.Thread.ID, "name": initTitle})
	}
	return nil
}

func (b *bridge) readStdin(stdin io.Reader) {
	bridgekit.ReadLines(stdin,
		func(line []byte) {
			b.postToLoop(func() { b.handleInboundLine(line) })
		},
		func() {
			if !b.postToLoop(func() { b.requestExit(0) }) {
				b.requestExit(0)
			}
		},
	)
}

func (b *bridge) handleInboundLine(line []byte) {
	hdr, ok := bridgekit.ParseInboundFrame(line)
	if !ok {
		return
	}
	switch hdr.Type {
	case "control_request":
		b.handleControlRequest(hdr.RequestID, hdr.Request)
	case "control_response":
		b.handleControlResponse(hdr.Response)
	case "bash_command":
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": hdr.UUID, "state": "started"})
		go b.runBashCommand(hdr.UUID, hdr.Command)
	case "user":
		b.handleUserMessage(hdr.UUID, hdr.ShouldQuery, hdr.Message.Content)
	}
}

func (b *bridge) handleControlResponse(rawResp json.RawMessage) {
	reqID, resp, ok := bridgekit.ParseControlResponse(rawResp)
	if !ok {
		return
	}
	if b.mcp.HandleControlResponse(reqID, resp) {
		return
	}
	b.handlePromptResponse(reqID, resp)
}

func (b *bridge) handleControlRequest(reqID string, rawReq json.RawMessage) {
	var req struct {
		Subtype     string          `json:"subtype"`
		Model       string          `json:"model"`
		Mode        string          `json:"mode"`
		Title       string          `json:"title"`
		MessageUUID string          `json:"message_uuid"`
		Settings    json.RawMessage `json:"settings"`
	}
	if json.Unmarshal(rawReq, &req) != nil {
		b.replyControlError(reqID, "invalid control request")
		return
	}
	switch req.Subtype {
	case "initialize":
		b.postConfigRPC(func() { b.controlInitialize(reqID) })
	case "get_context_usage":
		b.controlContextUsage(reqID)
	case "get_settings":
		b.postConfigRPC(func() {
			_ = b.ensureThread()
			b.postToLoop(func() {
				b.replyControlSuccess(reqID, map[string]any{"applied": map[string]any{"effort": b.currentEffort}})
			})
		})
	case "get_usage":
		go b.controlGetUsage(reqID)
	case "set_model":
		if req.Model == "" || req.Model == "default" {
			b.currentModel = b.defaultModel
		} else {
			b.currentModel = req.Model
		}
		b.replyControlSuccess(reqID, map[string]any{})
	case "set_permission_mode":
		if !validPermissionMode(req.Mode) {
			b.replyControlError(reqID, "unknown permission mode: "+req.Mode)
			return
		}
		b.userMode = normalizePermissionMode(req.Mode)
		b.emitModeStatus()
		b.replyControlSuccess(reqID, map[string]any{})
	case "apply_flag_settings":
		b.controlApplyFlagSettings(reqID, req.Settings)
	case "interrupt":
		b.controlInterrupt(reqID)
	case "cancel_async_message":
		b.cancelQueuedMessage(req.MessageUUID)
		b.replyControlSuccess(reqID, map[string]any{})
	case "rename_session":
		b.controlRename(reqID, req.Title)
	case "end_session":
		b.controlEndSession(reqID)
	default:
		b.replyControlSuccess(reqID, map[string]any{})
	}
}

func (b *bridge) controlInitialize(reqID string) {
	if err := b.ensureThread(); err != nil {
		if !b.closing.Load() {
			b.postToLoop(func() { b.replyControlError(reqID, err.Error()) })
		}
		return
	}
	b.runOnLoop(func() {
		if b.closing.Load() {
			return
		}
		models := b.models
		if len(models) == 0 {
			models = json.RawMessage(`[]`)
		}
		cmds := []map[string]any{
			{"name": "compact", "description": "Compact conversation context"},
			{"name": "review", "description": "Run code review on current changes"},
		}
		resp := map[string]any{
			"models":                  models,
			"commands":                cmds,
			"current_permission_mode": normalizePermissionMode(b.userMode),
			"capabilities":            []string{},
		}
		b.emit(map[string]any{
			"type": "control_response",
			"response": map[string]any{
				"subtype":                     "success",
				"request_id":                  reqID,
				"response":                    resp,
				"pending_permission_requests": b.pendingPermissionSnapshot(),
			},
		})
	})
}

func (b *bridge) controlContextUsage(reqID string) {
	res := map[string]any{
		"maxTokens":            b.windowSize,
		"model":                b.currentModel,
		"isAutoCompactEnabled": b.windowSize > 0,
	}
	if b.windowSize > 0 {
		res["autoCompactThreshold"] = b.windowSize
	}
	if b.contextTokens > 0 {
		res["totalTokens"] = b.contextTokens
	}
	b.replyControlSuccess(reqID, res)
}

func (b *bridge) controlGetUsage(reqID string) {
	// 优先复用当前 app-server 连接查询额度并转换为 accounts.ParseUsage 兼容格式，避免多起子进程。
	if b.rpc != nil {
		acctRaw, _ := b.rpc.call("account/read", map[string]any{"refreshToken": false})
		if limitsRaw, err := b.rpc.call("account/rateLimits/read", map[string]any{}); err == nil {
			if formatted, ferr := codexacct.FormatUsageFromRaw(acctRaw, limitsRaw); ferr == nil {
				var acct struct {
					Account *struct {
						Email    string `json:"email"`
						PlanType string `json:"planType"`
					} `json:"account"`
				}
				if json.Unmarshal(acctRaw, &acct) == nil && acct.Account != nil && (acct.Account.Email != "" || acct.Account.PlanType != "") {
					codexacct.SaveCurrentMeta(b.home, acct.Account.Email, acct.Account.PlanType)
				}
				b.postToLoop(func() { b.replyControlSuccess(reqID, formatted) })
				return
			}
		}
	}
	if b.opts.UsageQuery != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		raw, err := b.opts.UsageQuery(ctx, b.home)
		if err != nil {
			b.postToLoop(func() { b.replyControlError(reqID, err.Error()) })
			return
		}
		b.postToLoop(func() { b.replyControlSuccess(reqID, raw) })
		return
	}
	b.postToLoop(func() { b.replyControlError(reqID, "quota query unavailable") })
}

func (b *bridge) controlApplyFlagSettings(reqID string, rawSettings json.RawMessage) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(rawSettings, &fields) == nil {
		if rawEffort, ok := fields["effortLevel"]; ok {
			var lv string
			_ = json.Unmarshal(rawEffort, &lv)
			b.currentEffort = strings.TrimSpace(lv)
		}
		if rawPerms, ok := fields["permissions"]; ok {
			var p struct {
				Deny []string `json:"deny"`
			}
			if json.Unmarshal(rawPerms, &p) == nil {
				b.mcp.SetDeniedTools(bridgekit.ExtractDeniedPhoneTools(p.Deny))
				b.deniedTools = extractDeniedNonPhoneTools(p.Deny)
			}
		}
	}
	b.replyControlSuccess(reqID, map[string]any{})
}

func (b *bridge) controlInterrupt(reqID string) {
	b.cancelPendingPrompts()
	sid := b.sessionID
	var turnID string
	if b.activeTurn != nil {
		b.activeTurn.interrupted = true
		turnID = b.activeTurn.turnID
	}
	if sid == "" || turnID == "" {
		b.replyControlSuccess(reqID, map[string]any{})
		return
	}
	go func() {
		_, _ = b.rpc.call("turn/interrupt", map[string]any{"threadId": sid, "turnId": turnID})
		b.postToLoop(func() { b.replyControlSuccess(reqID, map[string]any{}) })
	}()
}

func (b *bridge) controlRename(reqID, title string) {
	b.title = strings.TrimSpace(title)
	sid := b.sessionID
	if sid == "" || b.title == "" {
		b.replyControlSuccess(reqID, map[string]any{})
		return
	}
	name := b.title
	go func() {
		_, _ = b.rpc.call("thread/name/set", map[string]any{"threadId": sid, "name": name})
		b.postToLoop(func() { b.replyControlSuccess(reqID, map[string]any{}) })
	}()
}

func (b *bridge) controlEndSession(reqID string) {
	b.closing.Store(true)
	b.cancelPendingPrompts()
	sid := b.sessionID
	var turnID string
	if b.activeTurn != nil {
		turnID = b.activeTurn.turnID
	}
	go func() {
		if sid != "" && turnID != "" {
			_, _ = b.rpc.call("turn/interrupt", map[string]any{"threadId": sid, "turnId": turnID})
		}
		b.runOnLoop(func() { b.replyControlSuccess(reqID, map[string]any{}) })
		b.requestExit(0)
	}()
}

func (b *bridge) handleUserMessage(uuid string, shouldQuery *bool, rawContent json.RawMessage) {
	blocks, text := parseInboundUserContent(rawContent)
	if shouldQuery != nil && !*shouldQuery {
		if strings.TrimSpace(text) != "" {
			b.contextNotes = append(b.contextNotes, text)
			b.emit(map[string]any{"type": "system", "subtype": "init", "session_id": b.sessionID, "user_message_uuids": []string{uuid}})
			b.emit(map[string]any{"type": "result", "subtype": "success", "session_id": b.sessionID, "num_turns": 0, "user_message_uuids": []string{uuid}})
		}
		return
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "/clear" && len(blocks) <= 1 {
		b.enqueueClear(uuid)
		return
	}
	if (trimmed == "/compact" || strings.HasPrefix(trimmed, "/compact ")) && len(blocks) <= 1 {
		q := queuedPrompt{uuid: uuid, text: trimmed, compact: true}
		b.queue = append(b.queue, q)
		b.scheduleNextLocked()
		return
	}
	if (trimmed == "/review" || strings.HasPrefix(trimmed, "/review ")) && len(blocks) <= 1 {
		q := queuedPrompt{uuid: uuid, text: trimmed, review: true}
		b.queue = append(b.queue, q)
		b.scheduleNextLocked()
		return
	}

	// 若当前已有进行中的 turn 且拿到了 turnID，优先走 turn/steer 原生插话。
	if b.activeTurn != nil && !b.activeTurn.finished && b.activeTurn.turnID != "" && b.sessionID != "" {
		sid, tid := b.sessionID, b.activeTurn.turnID
		if uuid != "" {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "started"})
		}
		go func() {
			inputs := b.buildUserInputs(blocks, nil)
			_, err := b.rpc.call("turn/steer", map[string]any{
				"threadId":       sid,
				"expectedTurnId": tid,
				"input":          inputs,
			})
			if err != nil {
				// 若旧 turn 恰好刚结束导致 steer 失败，回退为正常排队发新 turn。
				b.postToLoop(func() {
					b.queue = append(b.queue, queuedPrompt{uuid: uuid, blocks: blocks, text: text})
					b.scheduleNextLocked()
				})
			}
		}()
		return
	}

	q := queuedPrompt{uuid: uuid, blocks: blocks, text: text}
	if b.configRPC != nil {
		q.waitCh = b.configRPC.Barrier()
	}
	b.queue = append(b.queue, q)
	b.scheduleNextLocked()
}

func (b *bridge) cancelQueuedMessage(uuid string) {
	if uuid == "" {
		return
	}
	if idx := slices.IndexFunc(b.queue, func(q queuedPrompt) bool { return q.uuid == uuid }); idx >= 0 {
		b.queue = slices.Delete(b.queue, idx, idx+1)
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "cancelled"})
	}
}

func (b *bridge) enqueueClear(uuid string) {
	dropped := b.queue
	b.queue = []queuedPrompt{{uuid: uuid, clear: true}}
	for _, q := range dropped {
		if !q.clear && q.uuid != "" {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": q.uuid, "state": "cancelled"})
		}
	}
	if b.activeTurn == nil {
		b.scheduleNextLocked()
		return
	}
	b.cancelPendingPrompts()
	if b.activeTurn != nil {
		b.activeTurn.interrupted = true
	}
	if b.sessionID != "" && b.activeTurn != nil && b.activeTurn.turnID != "" {
		sid, tid := b.sessionID, b.activeTurn.turnID
		go func() {
			_, _ = b.rpc.call("turn/interrupt", map[string]any{"threadId": sid, "turnId": tid})
		}()
	}
}

func (b *bridge) scheduleNextLocked() {
	if b.activeTurn != nil || len(b.queue) == 0 {
		return
	}
	q := b.queue[0]
	b.queue = b.queue[1:]
	t := &turnState{q: q, start: b.now()}
	b.activeTurn = t
	switch {
	case q.clear:
		b.turnSeq = 0
		go b.runClearTurn(t)
	case q.compact:
		go b.runCompactTurn(t)
	case q.review:
		b.turnSeq++
		t.stream = newTurnStream(b.turnSeq)
		go b.runReviewTurn(t)
	default:
		b.turnSeq++
		t.stream = newTurnStream(b.turnSeq)
		go b.runPromptTurn(t)
	}
}

func (b *bridge) releaseTurnLocked(t *turnState) {
	if b.activeTurn != t {
		return
	}
	b.activeTurn = nil
	b.scheduleNextLocked()
}

func (b *bridge) runStreamTurn(t *turnState, call func(sid, model, effort, mode string, notes []string) (json.RawMessage, error)) {
	if t.q.uuid != "" {
		if !b.runOnLoop(func() {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": t.q.uuid, "state": "started"})
		}) {
			return
		}
	}
	if t.q.waitCh != nil {
		select {
		case <-t.q.waitCh:
		case <-b.rpcDone():
			return
		}
	}
	if err := b.ensureThread(); err != nil {
		b.postToLoop(func() {
			b.emit(map[string]any{
				"type":     "result",
				"subtype":  "error_during_execution",
				"is_error": true,
				"result":   err.Error(),
			})
			b.releaseTurnLocked(t)
		})
		return
	}

	var (
		sid, model, effort, mode string
		notes                    []string
	)
	if !b.runOnLoop(func() {
		sid = b.sessionID
		t.sid = sid
		model = b.currentModel
		effort = b.currentEffort
		mode = b.userMode
		if !t.q.review {
			notes = b.contextNotes
			b.contextNotes = nil
		}
		b.emit(map[string]any{
			"type":           "system",
			"subtype":        "init",
			"session_id":     sid,
			"model":          model,
			"permissionMode": normalizePermissionMode(mode),
		})
		b.curStream = t.stream
	}) {
		return
	}

	resRaw, err := call(sid, model, effort, mode, notes)
	if err != nil {
		b.postToLoop(func() {
			dur := max(int64(0), b.now().Sub(t.start).Milliseconds())
			b.finishActiveTurnLocked("failed", err.Error(), dur)
		})
		return
	}
	var res struct {
		Turn struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	}
	if json.Unmarshal(resRaw, &res) == nil {
		b.postToLoop(func() {
			if res.Turn.ID != "" && t.turnID == "" {
				t.turnID = res.Turn.ID
				if t.interrupted && b.sessionID != "" && !t.finished {
					sid, tid := b.sessionID, t.turnID
					go func() { _, _ = b.rpc.call("turn/interrupt", map[string]any{"threadId": sid, "turnId": tid}) }()
				}
			}
			// 若服务端同步返回了终态（极少见），兜底收尾；正常流程由 turn/completed 通知收尾。
			if res.Turn.Status != "" && res.Turn.Status != "inProgress" && !t.finished {
				errMsg := ""
				if res.Turn.Error != nil {
					errMsg = res.Turn.Error.Message
				}
				dur := max(int64(0), b.now().Sub(t.start).Milliseconds())
				b.finishActiveTurnLocked(res.Turn.Status, errMsg, dur)
			}
		})
	}
}

func (b *bridge) runPromptTurn(t *turnState) {
	b.runStreamTurn(t, func(sid, model, effort, mode string, notes []string) (json.RawMessage, error) {
		inputs := b.buildUserInputs(t.q.blocks, notes)
		pol := buildTurnPolicy(mode, b.opts.Cwd, b.opts.ExtraDirs, model, effort, b.opts.SystemPrompt, b.opts.Sandbox)
		params := map[string]any{
			"threadId":       sid,
			"input":          inputs,
			"approvalPolicy": pol.approvalPolicy,
			"sandboxPolicy":  pol.sandboxPolicy,
		}
		if model != "" && model != "default" {
			params["model"] = model
		}
		if effort != "" {
			params["effort"] = effort
		}
		if pol.collaborationMode != nil {
			params["collaborationMode"] = pol.collaborationMode
		}
		return b.rpc.call("turn/start", params)
	})
}

func (b *bridge) finishActiveTurnLocked(status, errMsg string, durationMs int64) {
	t := b.activeTurn
	if t == nil || t.finished {
		return
	}
	t.finished = true
	if t.stream != nil {
		b.closeOpenBlock(t.stream)
		if b.curStream == t.stream {
			b.curStream = nil
		}
	}
	if status == "failed" || status == "interrupted" {
		b.cancelPendingPrompts()
	}

	subtype := "success"
	isErr := false
	stopReason := "end_turn"
	switch status {
	case "interrupted":
		stopReason = "cancelled"
	case "failed":
		subtype = "error_during_execution"
		isErr = true
		stopReason = "error"
	}

	res := map[string]any{
		"type":        "result",
		"subtype":     subtype,
		"is_error":    isErr,
		"session_id":  cmp.Or(t.sid, b.sessionID),
		"duration_ms": durationMs,
		"stop_reason": stopReason,
	}
	if isErr && errMsg != "" {
		res["result"] = errMsg
	}
	model := cmp.Or(b.currentModel, "codex")
	if b.lastUsage != nil {
		res["usage"] = map[string]any{
			"input_tokens":                b.lastUsage.InputTokens,
			"output_tokens":               b.lastUsage.OutputTokens,
			"cache_read_input_tokens":     b.lastUsage.CachedInputTokens,
			"cache_creation_input_tokens": b.lastUsage.CacheWriteInputTokens,
		}
	}
	if b.totalUsage != nil {
		mu := map[string]any{
			"inputTokens":              b.totalUsage.InputTokens,
			"outputTokens":             b.totalUsage.OutputTokens,
			"cacheReadInputTokens":     b.totalUsage.CachedInputTokens,
			"cacheCreationInputTokens": b.totalUsage.CacheWriteInputTokens,
		}
		if b.windowSize > 0 {
			mu["contextWindow"] = b.windowSize
		}
		res["modelUsage"] = map[string]any{model: mu}
	}
	b.emit(res)
	b.releaseTurnLocked(t)
}

func (b *bridge) runClearTurn(t *turnState) {
	defer func() {
		b.postToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if !b.runOnLoop(func() {
		b.sessionID = ""
		b.contextTokens = 0
		b.lastUsage = nil
		b.totalUsage = nil
		b.contextNotes = nil
		if t.q.uuid != "" {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": t.q.uuid, "state": "started"})
		}
	}) {
		return
	}
	if err := b.ensureThread(); err != nil {
		b.postToLoop(func() {
			b.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error()})
		})
		return
	}
	b.runOnLoop(func() {
		newID := b.sessionID
		b.emit(map[string]any{"type": "conversation_reset", "new_conversation_id": newID})
		b.emit(map[string]any{
			"type":           "system",
			"subtype":        "init",
			"session_id":     newID,
			"model":          b.currentModel,
			"permissionMode": normalizePermissionMode(b.userMode),
		})
		b.emit(map[string]any{"type": "result", "subtype": "success", "session_id": newID})
	})
}

func (b *bridge) runCompactTurn(t *turnState) {
	defer func() {
		b.postToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if t.q.uuid != "" {
		b.runOnLoop(func() {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": t.q.uuid, "state": "started"})
		})
	}
	if err := b.ensureThread(); err != nil {
		b.postToLoop(func() {
			b.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error()})
		})
		return
	}
	var sid string
	b.runOnLoop(func() { sid = b.sessionID })
	_, err := b.rpc.call("thread/compact/start", map[string]any{"threadId": sid})
	b.postToLoop(func() {
		if err != nil {
			b.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": sid, "result": err.Error()})
			return
		}
		b.emit(map[string]any{"type": "system", "subtype": "compact_boundary", "session_id": sid})
		b.emit(map[string]any{"type": "result", "subtype": "success", "session_id": sid})
	})
}

func (b *bridge) runReviewTurn(t *turnState) {
	b.runStreamTurn(t, func(sid, _, _, _ string, _ []string) (json.RawMessage, error) {
		return b.rpc.call("review/start", map[string]any{
			"threadId": sid,
			"delivery": "inline",
			"target":   map[string]any{"type": "uncommittedChanges"},
		})
	})
}

func (b *bridge) runBashCommand(uuid, command string) {
	inText, outText := bridgekit.RunBashCommand(b.ctx, b.opts.Cwd, command)
	b.runOnLoop(func() {
		b.emit(map[string]any{"type": "user", "isReplay": true, "message": map[string]any{"content": inText}})
		b.emit(map[string]any{"type": "user", "isReplay": true, "message": map[string]any{"content": outText}})
		b.contextNotes = append(b.contextNotes, inText+"\n"+outText)
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "completed"})
	})
}

func parseInboundUserContent(raw json.RawMessage) ([]inboundBlock, string) {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return []inboundBlock{{kind: "text", text: plain}}, plain
	}
	var list []struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Source struct {
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	_ = json.Unmarshal(raw, &list)
	var out []inboundBlock
	var texts []string
	for _, blk := range list {
		switch blk.Type {
		case "text":
			out = append(out, inboundBlock{kind: "text", text: blk.Text})
			texts = append(texts, blk.Text)
		case "image":
			if blk.Source.Data != "" {
				out = append(out, inboundBlock{
					kind:      "image",
					mediaType: cmp.Or(blk.Source.MediaType, "image/png"),
					data:      blk.Source.Data,
				})
			}
		}
	}
	return out, strings.Join(texts, "\n")
}

// buildUserInputs 把 Zeta 入站文本与 base64 图片转为 codex app-server 的 UserInput 数组（text / localImage）。
func (b *bridge) buildUserInputs(blocks []inboundBlock, notes []string) []map[string]any {
	out := make([]map[string]any, 0, len(notes)+len(blocks))
	for _, n := range notes {
		out = append(out, map[string]any{"type": "text", "text": n})
	}
	for _, blk := range blocks {
		switch blk.kind {
		case "text":
			out = append(out, map[string]any{"type": "text", "text": blk.text})
		case "image":
			if p, err := b.writeTempImage(blk.mediaType, blk.data); err == nil {
				out = append(out, map[string]any{"type": "localImage", "path": p})
			}
		}
	}
	return out
}

func (b *bridge) writeTempImage(mediaType, b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", err
	}
	ext := ".png"
	switch strings.ToLower(mediaType) {
	case "image/jpeg", "image/jpg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	case "image/gif":
		ext = ".gif"
	}
	b.imgMu.Lock()
	if b.imgDir == "" {
		dir, err := os.MkdirTemp("", "zeta-codex-img-*")
		if err != nil {
			b.imgMu.Unlock()
			return "", err
		}
		b.imgDir = dir
	}
	b.imgSeq++
	path := filepath.Join(b.imgDir, fmt.Sprintf("img-%d%s", b.imgSeq, ext))
	b.imgMu.Unlock()
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func extractDeniedNonPhoneTools(rules []string) []string {
	var denied []string
	for _, r := range rules {
		r = strings.TrimSpace(r)
		if r != "" && !strings.HasPrefix(r, "mcp__phone__") {
			denied = append(denied, r)
		}
	}
	return denied
}

func (b *bridge) emitModeStatus() {
	b.emit(map[string]any{
		"type":           "system",
		"subtype":        "status",
		"permissionMode": normalizePermissionMode(b.userMode),
	})
}

func (b *bridge) replyControlSuccess(reqID string, resp any) {
	b.out.ReplyControlSuccess(b.sessionID, reqID, resp)
}

func (b *bridge) replyControlError(reqID, errMsg string) {
	b.out.ReplyControlError(b.sessionID, reqID, errMsg)
}

func (b *bridge) emit(v any) {
	b.out.Emit(b.sessionID, v)
}

func (b *bridge) emitRaw(data []byte) {
	b.out.EmitRaw(data)
}

func (b *bridge) requestExit(code int) {
	b.exitOnce.Do(func() {
		b.exitCh <- code
	})
}
