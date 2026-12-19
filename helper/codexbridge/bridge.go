package codexbridge

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	codexacct "github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

// RunOptions 是进程内启动 codex 桥接的完整配置，不依赖包级全局变量。
type RunOptions struct {
	bridgekit.Options
	// CodexBin 指定 codex 可执行文件路径；为空时取环境变量 ZETA_CODEX_BIN 或 PATH 中的 codex。
	CodexBin string
}

type queuedPrompt struct {
	bridgekit.PromptMeta
	blocks      []bridgekit.InboundBlock
	text        string
	notes       []string
	compact     bool
	review      bool
	asyncAnswer bool
}

type queuedSteer struct {
	q         queuedPrompt
	sent      bool
	cancelled bool
	consumed  bool
}

type turnState struct {
	turnID             string
	prevTurnID         string
	clearing           bool
	usage              usage.CodexUsage
	lastCompactID      string
	q                  queuedPrompt
	stream             *turnStream
	start              time.Time
	sid                string
	finished           bool
	interrupted        bool
	seenInitialUserMsg bool
	asyncItems         map[string]bool
	pendingSteers      []*queuedSteer
	steerInFlight      bool
}

type bridge struct {
	bridgekit.Runtime
	opts   RunOptions
	home   string
	rpc    *bridgekit.Client
	stderr io.Writer
	imgMu  sync.Mutex
	imgDir string
	imgSeq int

	sessMu sync.Mutex

	skillsReloadMu sync.Mutex
	skillsMu       sync.RWMutex
	skills         []codexSkill
	skillByName    map[string]codexSkill

	title            string
	currentModel     string
	defaultModel     string
	efforts          map[string]modelEffort
	defaultEffort    string
	configEffort     string
	sentEffort       string
	currentEffort    string
	effortOverridden bool
	effortReset      bool
	speed            speedState
	billing          string
	localAttrOnce    sync.Once
	localAttrAcctID  string
	localAttrTarget  bool
	localRelay       string
	userMode         string
	perms            atomic.Pointer[permissions] // 上次读到的配置
	autoAccept       atomic.Bool                 // 从不询问或完全访问：MCP 工具的确认替用户同意
	readOnly         atomic.Bool                 // 只读沙箱生效时禁止文件修改、提权与 MCP 自动放行
	configRead       bool
	models           json.RawMessage
	windowSize       int64
	contextTokens    int64
	lastTotalOut     int64
	lastTurnID       string
	deniedTools      []string

	ids         bridgekit.IDSource
	prompts     bridgekit.PromptRegistry[pendingPrompt]
	activeTasks map[string]*bgTask

	activeTurn   *turnState
	queue        bridgekit.PromptQueue[queuedPrompt]
	curStream    *turnStream
	onSteerReply func()
	noticed      map[string]bool
	titleThreads map[string]*titleThread
	titleCancel  context.CancelFunc
	titleGenSeq  uint64
	nameSetMu    sync.Mutex
}

var bridgeCapabilities = []string{"step_inject_non_cancellable_v1", sessionproto.SubagentControlCapability}

func (b *bridge) rpcDone() <-chan struct{} {
	return b.rpc.Done()
}

func (b *bridge) inboundHandler() bridgekit.InboundHandler {
	return bridgekit.InboundHandler{
		Cwd:              b.opts.Cwd,
		OnControlRequest: b.handleControlRequest,
		OnPromptResponse: b.handlePromptResponse,
		OnUserMessage:    b.handleUserMessage,
	}
}

func newBridge(ctx context.Context, opts RunOptions, stdout, stderr io.Writer) *bridge {
	userMode, ok := harnessdef.NormalizeCodexMode(opts.PermissionMode)
	if !ok {
		userMode = harnessdef.CodexModeAsk
		_, _ = io.WriteString(stderr, "codexbridge: unknown permission mode: "+opts.PermissionMode+"; using "+userMode+"\n")
	}
	return &bridge{
		Runtime:          bridgekit.NewRuntime(ctx, stdout),
		opts:             opts,
		home:             opts.Home,
		stderr:           stderr,
		userMode:         userMode,
		currentModel:     opts.Model,
		currentEffort:    opts.Effort,
		effortOverridden: strings.TrimSpace(opts.Effort) != "",
		title:            opts.Title,
	}
}

// RunWithOptions 以给定配置在当前进程内运行 codex 桥接，直到 stdin 关闭、ctx 取消或子进程退出，返回退出码。
func RunWithOptions(ctx context.Context, opts RunOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	if ctx == nil {
		ctx = context.Background()
	}
	opts.Options = opts.Options.WithDefaults()
	b := newBridge(ctx, opts, stdout, stderr)
	if err := b.start(); err != nil {
		_, _ = io.WriteString(stderr, "codexbridge: "+err.Error()+"\n")
		return 1
	}
	defer b.shutdown()

	go b.ReadStdin(stdin, b.inboundHandler())
	return b.WaitExit(b.rpcDone())
}

func (b *bridge) start() error {
	b.StartQueues()

	codexBin := cmp.Or(strings.TrimSpace(b.opts.CodexBin), strings.TrimSpace(os.Getenv("ZETA_CODEX_BIN")))
	client, err := startAppServer(codexBin, b.home, b.opts.Cwd, b.stderr,
		func(method string, params json.RawMessage) {
			b.PostToLoop(func() { b.handleServerNotify(method, params) })
		},
		func(id json.RawMessage, method string, params json.RawMessage) {
			b.PostToLoop(func() { b.handleServerRequest(id, method, params) })
		},
	)
	if err != nil {
		b.shutdown()
		return err
	}
	b.rpc = client
	if _, err := initializeAppServer(b.rpc, b.opts.ClientVersion); err != nil {
		b.shutdown()
		return fmt.Errorf("codex initialize: %w", err)
	}
	b.load()
	return nil
}

func (b *bridge) load() {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		b.loadConfig()
		b.loadModels()
	}()
	go func() {
		defer wg.Done()
		b.loadSkills()
	}()
	wg.Wait()
}

func (b *bridge) shutdown() {
	b.Closing.Store(true)
	b.rpc.Close()
	b.CloseQueues()
	b.imgMu.Lock()
	if b.imgDir != "" {
		_ = os.RemoveAll(b.imgDir)
		b.imgDir = ""
	}
	b.imgMu.Unlock()
}

// loadModels 读模型清单，配置没设默认模型时补上清单里的。没指定模型时 currentModel 留空、打开会话不带 model：
// 新会话由 Codex 照配置定，续接的由它照会话记录恢复，定下的随应答带回（applyThreadResultLocked）。
func (b *bridge) loadModels() {
	var list []map[string]any
	var defModel string
	tiers := map[string][]string{}
	efforts := map[string]modelEffort{}
	params := map[string]any{"includeHidden": true}
	for range maxModelPages {
		raw, err := b.rpc.Call("model/list", params)
		if err != nil {
			break
		}
		page := parseModelList(raw)
		list, defModel = append(list, page.models...), cmp.Or(defModel, page.defModel)
		maps.Copy(tiers, page.tiers)
		maps.Copy(efforts, page.efforts)
		if page.next == "" {
			break
		}
		params["cursor"] = page.next
	}
	if defModel == "" && len(list) > 0 {
		defModel, _ = list[0]["value"].(string)
	}
	if len(list) == 0 {
		list, defModel = fallbackModels()
	}
	encoded, _ := json.Marshal(list)
	b.RunOnLoop(func() {
		b.models = encoded
		b.speed.tiers = tiers
		b.efforts = efforts
		b.defaultModel = cmp.Or(b.defaultModel, defModel)
		if b.currentModel == "default" {
			b.currentModel = b.defaultModel
		}
	})
}

const maxModelPages = 20

type modelPage struct {
	efforts  map[string]modelEffort
	models   []map[string]any
	tiers    map[string][]string // 各模型标准以外能用的速度档；隐藏的模型不进 models，速度档照记（config.toml 可能正用着它）
	defModel string
	next     string
}

func parseModelList(raw json.RawMessage) modelPage {
	var res struct {
		Data []struct {
			ID                        string `json:"id"`
			Model                     string `json:"model"`
			DisplayName               string `json:"displayName"`
			Description               string `json:"description"`
			Hidden                    bool   `json:"hidden"`
			IsDefault                 bool   `json:"isDefault"`
			DefaultReasoningEffort    string `json:"defaultReasoningEffort"`
			SupportedReasoningEfforts []struct {
				ReasoningEffort string `json:"reasoningEffort"`
			} `json:"supportedReasoningEfforts"`
			ServiceTiers sessionproto.ServiceTiers `json:"serviceTiers"`
		} `json:"data"`
		NextCursor string `json:"nextCursor"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return modelPage{}
	}
	page := modelPage{efforts: map[string]modelEffort{}, models: make([]map[string]any, 0, len(res.Data)), tiers: make(map[string][]string, len(res.Data)), next: res.NextCursor}
	for _, m := range res.Data {
		val := cmp.Or(m.Model, m.ID)
		if val == "" {
			continue
		}
		page.tiers[val] = m.ServiceTiers.Speeds()
		levels := make([]string, 0, len(m.SupportedReasoningEfforts))
		for _, e := range m.SupportedReasoningEfforts {
			if e.ReasoningEffort != "" {
				levels = append(levels, e.ReasoningEffort)
			}
		}
		page.efforts[val] = modelEffort{m.DefaultReasoningEffort, levels}
		if m.Hidden {
			continue
		}
		if m.IsDefault && page.defModel == "" {
			page.defModel = val
		}
		entry := map[string]any{
			"value":          val,
			"defaultEffort":  m.DefaultReasoningEffort,
			"supportsEffort": len(levels) > 0,
			"displayName":    cmp.Or(m.DisplayName, val),
			"description":    m.Description,
		}
		if len(levels) > 0 {
			entry["supportedEffortLevels"] = levels
		}
		if len(page.tiers[val]) > 0 {
			entry["speedTiers"] = page.tiers[val]
		}
		page.models = append(page.models, entry)
	}
	return page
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
		if levels := info.EffortLevelsFor(m.Value); len(levels) > 0 {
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

	var alreadyReady, configRead bool
	if !b.RunOnLoop(func() { alreadyReady, configRead = b.SessionID() != "", b.configRead }) {
		return errors.New("codex bridge closed")
	}
	if alreadyReady {
		return nil
	}
	if !configRead {
		b.loadConfig()
	}

	var resume string
	var fork bool
	var model, mode string
	if !b.RunOnLoop(func() {
		resume = b.opts.Resume
		fork = b.opts.ForkSession
		model = b.currentModel
		mode = b.userMode
	}) {
		return errors.New("codex bridge closed")
	}

	method, params := b.threadOpenRequest(resume, fork, model, b.readPermissions(mode))
	resRaw, err := b.rpc.Call(method, params)
	if err != nil {
		return err
	}
	var res struct {
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoningEffort"`
		ServiceTier     string `json:"serviceTier"`
		Thread          struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"thread"`
	}
	if json.Unmarshal(resRaw, &res) != nil || res.Thread.ID == "" {
		return errors.New("codex app-server returned empty thread.id")
	}
	var initTitle string
	b.RunOnLoop(func() {
		initTitle = b.applyThreadResultLocked(res.Thread.ID, res.Model, res.ReasoningEffort, resume == "")
		if b.title == "" && !fork {
			b.updateThreadName(res.Thread.Name)
		}
		b.speed.openThread(res.ServiceTier, resume == "")
	})
	if (resume == "" || fork && res.Thread.ID != resume) && initTitle != "" {
		_, _ = b.rpc.Call("thread/name/set", map[string]any{"threadId": res.Thread.ID, "name": initTitle})
	}
	return nil
}

func (b *bridge) threadOpenRequest(resume string, fork bool, model string, perms permissions) (string, map[string]any) {
	params := map[string]any{
		"cwd": b.opts.Cwd,
	}
	perms.fill(params, "sandbox", perms.sandbox)
	if roots := b.workspaceRoots(); roots != nil {
		params["runtimeWorkspaceRoots"] = roots
	}
	if model != "" {
		params["model"] = model
	}
	if sys := strings.TrimSpace(b.opts.SystemPrompt); sys != "" {
		params["developerInstructions"] = sys
	}
	switch {
	case resume != "" && fork:
		params["threadId"] = resume
		return "thread/fork", params
	case resume != "":
		params["threadId"] = resume
		return "thread/resume", params
	default:
		return "thread/start", params
	}
}

func (b *bridge) applyThreadResultLocked(threadID, model, reasoningEffort string, isFresh bool) string {
	b.SetSessionID(threadID)
	b.opts.Resume = ""
	b.opts.ForkSession = false
	b.currentModel = cmp.Or(b.currentModel, model, b.defaultModel)
	// 新建线程（含 /clear）的应答反映配置/模型默认；续接或分支的应答是原会话历史强度，不能当作重置默认时的回退值。
	if isFresh {
		b.defaultEffort = reasoningEffort
	} else {
		b.defaultEffort = ""
	}
	b.sentEffort = reasoningEffort
	b.effortReset = false
	if !b.effortOverridden {
		b.currentEffort = reasoningEffort
	}
	return strings.TrimSpace(b.title)
}

func (b *bridge) handleControlRequest(reqID string, rawReq json.RawMessage) {
	var req struct {
		Subtype      string          `json:"subtype"`
		Model        string          `json:"model"`
		Mode         string          `json:"mode"`
		Title        string          `json:"title"`
		TaskID       string          `json:"task_id"`
		SessionID    string          `json:"session_id"`
		Description  string          `json:"description"`
		Persist      bool            `json:"persist"`
		MessageUUID  string          `json:"message_uuid"`
		CancelQueued bool            `json:"cancel_queued"`
		Settings     json.RawMessage `json:"settings"`
	}
	if json.Unmarshal(rawReq, &req) != nil {
		b.ReplyControlError(reqID, "invalid control request")
		return
	}
	switch req.Subtype {
	case "initialize":
		b.PostConfigRPC(func() { b.controlInitialize(reqID) })
	case "subagent_control":
		b.controlSubagent(reqID, rawReq)
	case "get_context_usage":
		b.AfterConfigOnLoop(func() {
			b.ReplyContextUsage(reqID, b.currentModel, b.windowSize, b.contextTokens)
		})
	case "get_settings":
		b.AfterConfigOnLoop(func() {
			b.ReplyControlSuccess(reqID, map[string]any{"applied": map[string]any{
				"effort": b.effectiveEffort(), "serviceTier": b.speed.wanted(b.currentModel),
			}})
		})
	case "get_usage":
		go b.controlGetUsage(reqID)
	case "set_model":
		b.AfterConfigOnLoop(func() {
			if req.Model == "" || req.Model == "default" {
				b.currentModel = b.defaultModel
			} else {
				b.currentModel = req.Model
			}
			b.ReplyControlSuccess(reqID, map[string]any{})
		})
	case "set_permission_mode":
		mode, ok := harnessdef.NormalizeCodexMode(req.Mode)
		if !ok {
			b.ReplyControlError(reqID, "unknown permission mode: "+req.Mode)
			return
		}
		b.userMode = mode
		b.emitModeStatus()
		b.ReplyControlSuccess(reqID, map[string]any{})
	case "apply_flag_settings":
		b.controlApplyFlagSettings(reqID, req.Settings)
	case "interrupt":
		b.controlInterrupt(reqID, req.CancelQueued)
	case "cancel_async_message":
		b.queue.Cancel(req.MessageUUID, b.Emit)
		b.ReplyControlSuccess(reqID, map[string]any{})
	case "rename_session":
		b.AfterConfigOnLoop(func() { b.controlRename(reqID, req.Title, req.SessionID) })
	case "generate_session_title":
		b.controlGenerateSessionTitle(reqID, req.Description, req.Persist)
	case "get_task_output":
		b.controlGetTaskOutput(reqID, req.TaskID)
	case "end_session":
		b.controlEndSession(reqID)
	default:
		b.ReplyControlSuccess(reqID, map[string]any{})
	}
}

func (b *bridge) controlInitialize(reqID string) {
	if err := b.ensureThread(); err != nil {
		if !b.Closing.Load() {
			b.PostToLoop(func() { b.ReplyControlError(reqID, err.Error()) })
		}
		return
	}
	b.RunOnLoop(func() {
		if b.Closing.Load() {
			return
		}
		models := b.models
		if len(models) == 0 {
			models = json.RawMessage(`[]`)
		}
		cmds := b.buildCommandsList()
		resp := map[string]any{
			"models":                  models,
			"commands":                cmds,
			"current_permission_mode": b.userMode,
			"capabilities":            bridgeCapabilities,
		}
		if b.currentModel != "" {
			resp["current_model"] = b.currentModel
		}
		b.ReplyInitializeSuccess(reqID, b.withConfigPermissions(resp), b.prompts.Snapshot())
	})
}

func (b *bridge) controlGetUsage(reqID string) {
	// 优先复用当前 app-server 连接查询额度并转换为 accounts.ParseUsage 兼容格式，避免多起子进程。
	if stamp := codexacct.NewQuotaStore(b.home).LoginStamp(); b.rpc != nil && stamp != "" {
		acctRaw, _ := b.rpc.Call("account/read", map[string]any{"refreshToken": false})
		if limitsRaw, err := b.rpc.Call("account/rateLimits/read", map[string]any{"excludeResetCreditDetails": true}); err == nil {
			if formatted, email, plan, ferr := codexacct.FormatUsageAndMetaFromRaw(stamp, acctRaw, limitsRaw); ferr == nil {
				if email != "" || plan != "" {
					codexacct.SaveCurrentMeta(b.home, stamp, email, plan)
				}
				b.PostToLoop(func() { b.ReplyControlSuccess(reqID, formatted) })
				return
			}
		}
	}
	if b.opts.UsageQuery != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		raw, err := b.opts.UsageQuery(ctx, b.home)
		if err != nil {
			b.PostToLoop(func() { b.ReplyControlError(reqID, err.Error()) })
			return
		}
		b.PostToLoop(func() { b.ReplyControlSuccess(reqID, raw) })
		return
	}
	b.PostToLoop(func() { b.ReplyControlError(reqID, "quota query unavailable") })
}

func (b *bridge) controlApplyFlagSettings(reqID string, rawSettings json.RawMessage) {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(rawSettings, &fields)
	text := func(key string) (value string, ok bool) {
		raw, ok := fields[key]
		_ = json.Unmarshal(raw, &value)
		return strings.TrimSpace(value), ok
	}
	effort, hasEffort := text("effortLevel")
	tier, hasTier := text("serviceTier")
	speed, known := sessionproto.NormalizeSpeed(tier)
	if hasTier && !known {
		b.ReplyControlError(reqID, "unknown service tier: "+tier)
		return
	}
	if rawPerms, ok := fields["permissions"]; ok {
		var p struct {
			Deny []string `json:"deny"`
		}
		if json.Unmarshal(rawPerms, &p) == nil {
			b.deniedTools = normalizeDeniedTools(p.Deny)
		}
	}
	if !hasEffort && !hasTier {
		b.ReplyControlSuccess(reqID, map[string]any{})
		return
	}
	b.PostConfigRPC(func() {
		var cfgEffort string
		var ok bool
		if hasEffort && effort == "" {
			cfgEffort, ok = b.readConfigEffort()
		}
		b.RunOnLoop(func() {
			if b.Closing.Load() {
				return
			}
			if hasEffort {
				if effort == "" {
					if ok {
						b.configEffort = cfgEffort
					}
					b.currentEffort, b.effortOverridden, b.effortReset = b.configEffort, false, true
				} else {
					b.currentEffort, b.effortOverridden, b.effortReset = effort, true, false
				}
			}
			if hasTier {
				b.speed.chosen = speed
			}
			b.ReplyControlSuccess(reqID, map[string]any{})
		})
	})
}

func (b *bridge) controlInterrupt(reqID string, cancelQueued bool) {
	b.cancelAgentPrompts("", "")
	if cancelQueued {
		b.queue.CancelAll(b.Emit)
		b.cancelPendingSteersLocked(b.activeTurn)
	}
	sid := b.SessionID()
	var turnID string
	t := b.activeTurn
	if t != nil {
		t.interrupted = true
		turnID = t.turnID
	}
	if sid == "" || turnID == "" {
		b.ReplyControlSuccess(reqID, map[string]any{})
		return
	}
	go func() {
		_, err := b.rpc.Call("turn/interrupt", map[string]any{"threadId": sid, "turnId": turnID})
		b.PostToLoop(func() {
			if err != nil && !t.finished {
				if !t.clearing {
					t.interrupted = false
					b.pumpSteersLocked(t)
				}
				b.ReplyControlError(reqID, err.Error())
				return
			}
			b.ReplyControlSuccess(reqID, map[string]any{})
		})
	}()
}

func (b *bridge) cancelPendingSteersLocked(t *turnState) {
	if t == nil || len(t.pendingSteers) == 0 {
		return
	}
	steers := t.pendingSteers
	t.pendingSteers = nil
	for _, st := range steers {
		if st.cancelled || st.consumed {
			continue
		}
		st.cancelled = true
		if st.q.UUID != "" {
			b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": st.q.UUID, "state": "cancelled"})
		}
	}
}

func (b *bridge) fallbackSteersFromLocked(t *turnState, target *queuedSteer) {
	if t == nil || target == nil {
		return
	}
	idx := slices.Index(t.pendingSteers, target)
	if idx < 0 {
		return
	}
	tail := t.pendingSteers[idx:]
	t.pendingSteers = t.pendingSteers[:idx]
	for i := len(tail) - 1; i >= 0; i-- {
		st := tail[i]
		if !st.cancelled && !st.consumed {
			if st.q.asyncAnswer {
				st.cancelled = true
				b.cancelAnswer(st.q.UUID)
				continue
			}
			b.queue.PushFront(st.q)
		}
	}
}

func (b *bridge) canSteerActiveTurnLocked() bool {
	t := b.activeTurn
	if t == nil || t.finished || t.interrupted || t.q.Clear || t.q.compact {
		return false
	}
	return b.queue.Len() == 0
}

func nextPendingSteerLocked(t *turnState) *queuedSteer {
	for _, st := range t.pendingSteers {
		if !st.cancelled && !st.consumed && !st.sent {
			return st
		}
	}
	return nil
}

// pumpSteersLocked 按顺序每次向活跃轮次发送一条 turn/steer RPC，确保插话顺序不乱。
// turnID 尚未就绪时等待 turn/started 或 turn/start 应答回填后再调用本方法；
// command_lifecycle/started 延后至收到 item/started(userMessage) 时再发出。
func (b *bridge) pumpSteersLocked(t *turnState) {
	if t == nil || b.activeTurn != t || t.finished || t.interrupted || t.turnID == "" || t.steerInFlight {
		return
	}
	sid := cmp.Or(t.sid, b.SessionID())
	next := nextPendingSteerLocked(t)
	if sid == "" || next == nil {
		return
	}
	next.sent = true
	t.steerInFlight = true
	tid := t.turnID
	go func() {
		inputs, err := b.buildUserInputs(next.q.blocks, next.q.notes)
		if err != nil {
			b.PostToLoop(func() { b.handleSteerReplyLocked(t, next, tid, err) })
			return
		}
		// 应答按到达顺序投进事件循环，不会落到紧随其后的 item/started、turn/completed 通知之后。
		_, _ = b.rpc.CallOrdered("turn/steer", map[string]any{
			"threadId":       sid,
			"expectedTurnId": tid,
			"input":          inputs,
		}, func(_ json.RawMessage, err error) {
			b.PostToLoop(func() { b.handleSteerReplyLocked(t, next, tid, err) })
		})
	}()
}

func (b *bridge) handleSteerReplyLocked(t *turnState, next *queuedSteer, tid string, err error) {
	t.steerInFlight = false
	if b.onSteerReply != nil {
		defer b.onSteerReply()
	}
	if next.cancelled || next.consumed {
		b.pumpSteersLocked(t)
		return
	}
	if t.interrupted {
		next.sent = err == nil
		return
	}
	turnEnded := b.activeTurn != t || t.finished || t.turnID != tid
	if err != nil || turnEnded {
		b.fallbackSteersFromLocked(t, next)
		b.scheduleNextLocked()
		return
	}
	b.pumpSteersLocked(t)
}

func (b *bridge) controlRename(reqID, title, reqSessionID string) {
	b.titleGenSeq++
	b.cancelTitleGenLocked()
	name := strings.TrimSpace(title)
	if name == "" {
		b.ReplyControlError(reqID, "empty title")
		return
	}
	sid := b.SessionID()
	if sid == "" || (reqSessionID != "" && reqSessionID != sid) {
		b.ReplyControlError(reqID, "session unavailable for rename")
		return
	}
	go func() {
		b.nameSetMu.Lock()
		_, err := b.rpc.Call("thread/name/set", map[string]any{"threadId": sid, "name": name})
		b.nameSetMu.Unlock()
		b.PostToLoop(func() {
			if err != nil {
				b.ReplyControlError(reqID, err.Error())
				return
			}
			if b.SessionID() == sid {
				b.title = name
			}
			b.ReplyControlSuccess(reqID, map[string]any{})
		})
	}()
}

func (b *bridge) controlGetTaskOutput(reqID, taskID string) {
	if taskID == "" || b.curStream == nil {
		b.ReplyControlError(reqID, "no running command with that task_id")
		return
	}
	tr := b.curStream.tools[taskID]
	if tr == nil {
		b.ReplyControlError(reqID, "no running command with that task_id")
		return
	}
	text, total, truncated := tr.tailOutput(maxTaskOutputBytes)
	b.ReplyTaskOutput(reqID, text, total, truncated)
}

func (b *bridge) controlEndSession(reqID string) {
	b.cancelTitleGenLocked()
	b.Closing.Store(true)
	b.cancelPendingPrompts()
	sid := b.SessionID()
	var turnID string
	if b.activeTurn != nil {
		turnID = b.activeTurn.turnID
	}
	go func() {
		if sid != "" && turnID != "" {
			_, _ = b.rpc.Call("turn/interrupt", map[string]any{"threadId": sid, "turnId": turnID})
		}
		b.RunOnLoop(func() { b.ReplyControlSuccess(reqID, map[string]any{}) })
		b.RequestExit(0)
	}()
}

func (b *bridge) handleUserMessage(uuid string, shouldQuery *bool, rawContent json.RawMessage) {
	blocks, text := bridgekit.ParseInboundUserContent(rawContent)
	if b.HandleContextNote(uuid, shouldQuery, text) {
		return
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "/clear" && len(blocks) <= 1 {
		b.enqueueClear(uuid)
		return
	}
	if (trimmed == "/compact" || strings.HasPrefix(trimmed, "/compact ")) && len(blocks) <= 1 {
		b.queue.Push(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier()}, text: trimmed, compact: true})
		b.scheduleNextLocked()
		return
	}
	if (trimmed == "/review" || strings.HasPrefix(trimmed, "/review ")) && len(blocks) <= 1 {
		b.queue.Push(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier()}, text: trimmed, review: true})
		b.scheduleNextLocked()
		return
	}

	q := queuedPrompt{
		PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier()},
		blocks:     blocks,
		text:       text,
		notes:      b.TakeContextNotes(),
	}
	if b.canSteerActiveTurnLocked() {
		st := &queuedSteer{q: q}
		b.activeTurn.pendingSteers = append(b.activeTurn.pendingSteers, st)
		b.pumpSteersLocked(b.activeTurn)
		return
	}
	b.queue.Push(q)
	b.scheduleNextLocked()
}

func (b *bridge) enqueueClear(uuid string) {
	b.cancelPendingSteersLocked(b.activeTurn)
	b.queue.ReplaceWithClear(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier(), Clear: true}}, b.Emit)
	if b.activeTurn == nil {
		b.scheduleNextLocked()
		return
	}
	b.cancelPendingPrompts()
	b.activeTurn.interrupted, b.activeTurn.clearing = true, true
	if b.SessionID() != "" && b.activeTurn.turnID != "" {
		b.interruptAsync(b.SessionID(), b.activeTurn.turnID)
	}
}

func (b *bridge) scheduleNextLocked() {
	if b.activeTurn != nil {
		return
	}
	q, ok := b.queue.Pop()
	if !ok {
		return
	}
	t := &turnState{q: q, start: b.Now(), prevTurnID: b.lastTurnID}
	b.activeTurn = t
	switch {
	case q.Clear:
		go b.runClearTurn(t)
	case q.compact:
		t.stream = b.newTurnStream()
		go b.runCompactTurn(t)
	case q.review:
		t.stream = b.newTurnStream()
		go b.runReviewTurn(t)
	default:
		t.stream = b.newTurnStream()
		go b.runPromptTurn(t)
	}
}

func (b *bridge) settlePendingSteersLocked(t *turnState) {
	if t.interrupted {
		b.cancelPendingSteersLocked(t)
	} else if len(t.pendingSteers) > 0 {
		b.fallbackSteersFromLocked(t, t.pendingSteers[0])
	}
}

func (b *bridge) releaseTurnLocked(t *turnState) {
	if b.activeTurn != t {
		return
	}
	b.settlePendingSteersLocked(t)
	b.activeTurn = nil
	b.scheduleNextLocked()
}

type modelEffort struct {
	fallback string
	levels   []string
}

// Codex 会沿用上一轮的强度，即使新模型没声明该模式。切换时必须显式覆盖。
// 未指定过强度的线程让 Codex 继承配置，界面按 model/list 的默认值显示。
func (b *bridge) effectiveEffort() string {
	m, ok := b.efforts[b.currentModel]
	if b.currentEffort == "" {
		if ok && len(m.levels) == 0 && m.fallback == "" {
			return ""
		}
		return cmp.Or(m.fallback, b.defaultEffort)
	}
	if ok && !slices.Contains(m.levels, b.currentEffort) && (len(m.levels) > 0 || sessionproto.IsCodexMode(b.currentEffort)) {
		return m.fallback
	}
	return b.currentEffort
}

// turnChoices 是开轮时用的会话号、模型、思考强度、速度档和权限模式。model、effort、speed 为空时不发，由 Codex 照会话的来。
type turnChoices struct {
	sid, model, effort, speed, mode string
}

func (b *bridge) turnChoicesLocked() turnChoices {
	c := turnChoices{sid: b.SessionID(), model: b.currentModel, speed: b.speed.override(b.currentModel), mode: b.userMode}
	if active := b.effectiveEffort(); b.effortOverridden || b.effortReset || (b.sentEffort != "" && b.sentEffort != active) {
		c.effort = active
	}
	return c
}

func (c turnChoices) params() map[string]any {
	p := map[string]any{"threadId": c.sid}
	for key, value := range map[string]string{"model": c.model, "effort": c.effort, "serviceTier": c.speed} {
		if value != "" {
			p[key] = value
		}
	}
	return p
}

// turnParams 是 turn/start 与 thread/settings/update 共有的那几项。权限每次现读配置，要在事件循环外调。
func (b *bridge) turnParams(c turnChoices) map[string]any {
	p := c.params()
	perms := b.readPermissions(c.mode)
	perms.fill(p, "sandboxPolicy", perms.sandboxPolicy(b.workspaceRoots()))
	return p
}

// callWithSettings 发请求里带不了模型、思考强度、速度档和权限的开轮请求（review/start、thread/compact/start）：先把这几项写进会话设置。
func (b *bridge) callWithSettings(c turnChoices, method string, params map[string]any, onReply func(json.RawMessage, error)) {
	if _, err := b.rpc.Call("thread/settings/update", b.turnParams(c)); err != nil {
		onReply(nil, err)
		return
	}
	b.RunOnLoop(func() { b.rememberEffort(c) })
	_, _ = b.rpc.CallOrdered(method, params, onReply)
}

func (b *bridge) rememberEffort(c turnChoices) {
	if c.sid == b.SessionID() {
		b.effortReset = false
		if c.effort != "" {
			b.sentEffort = c.effort
		}
	}
}

// runStreamTurn 发出开轮请求（普通、审查或压缩）。call 须用 CallOrdered 并把 onReply 原样传入：
// 应答由读 app-server 输出的协程按到达顺序投进事件循环，不会落到紧随其后的 turn/completed 等通知之后。
func (b *bridge) runStreamTurn(t *turnState, call func(c turnChoices, onReply func(json.RawMessage, error))) {
	if t.q.UUID != "" {
		if !b.RunOnLoop(func() {
			b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": t.q.UUID, "state": "started"})
		}) {
			return
		}
	}
	if !b.WaitBarrier(t.q.WaitCh, b.rpcDone()) {
		return
	}
	if err := b.ensureThread(); err != nil {
		b.PostToLoop(func() {
			b.Emit(map[string]any{
				"type":     "result",
				"subtype":  "error_during_execution",
				"is_error": true,
				"result":   err.Error(),
			})
			b.releaseTurnLocked(t)
		})
		return
	}

	var c turnChoices
	if !b.RunOnLoop(func() {
		c = b.turnChoicesLocked()
		t.sid = c.sid
		t.usage.Model = c.model
		t.usage.Tier = b.speed.wanted(c.model)
		t.usage.Billing = b.billing
		b.emitInit(c.sid, c.model, c.mode)
		b.curStream = t.stream
		if !t.q.compact {
			t.stream.timing.MarkRequestStart(b.Now().UnixMilli())
		}
	}) {
		return
	}

	call(c, func(resRaw json.RawMessage, err error) {
		b.PostToLoop(func() { b.handleTurnStartReplyLocked(t, resRaw, err) })
	})
}

func (b *bridge) handleTurnStartReplyLocked(t *turnState, resRaw json.RawMessage, err error) {
	if b.activeTurn != t || t.finished {
		return
	}
	if err != nil {
		dur := max(int64(0), b.Now().Sub(t.start).Milliseconds())
		b.finishActiveTurnLocked("failed", err.Error(), dur)
		return
	}
	var res turnStartResult
	if json.Unmarshal(resRaw, &res) == nil {
		b.applyTurnStartResultLocked(t, res)
	}
}

type turnStartResult struct {
	Turn struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"turn"`
}

func (b *bridge) applyTurnStartResultLocked(t *turnState, res turnStartResult) {
	running := res.Turn.Status == "" || res.Turn.Status == "inProgress"
	if res.Turn.ID != "" && t.turnID != res.Turn.ID && running {
		b.setTurnIDLocked(t, res.Turn.ID)
	}
	// 若服务端同步返回了终态（极少见），兜底收尾；正常流程由 turn/completed 通知收尾。
	if !running && !t.finished {
		errMsg := ""
		if res.Turn.Error != nil {
			errMsg = res.Turn.Error.Message
		}
		dur := max(int64(0), b.Now().Sub(t.start).Milliseconds())
		b.finishActiveTurnLocked(res.Turn.Status, errMsg, dur)
	}
}

func (b *bridge) runPromptTurn(t *turnState) {
	b.runStreamTurn(t, func(c turnChoices, onReply func(json.RawMessage, error)) {
		inputs, err := b.buildUserInputs(t.q.blocks, t.q.notes)
		if err != nil {
			onReply(nil, err)
			return
		}
		params := b.turnParams(c)
		params["input"] = inputs
		_, _ = b.rpc.CallOrdered("turn/start", params, func(raw json.RawMessage, err error) {
			if err == nil {
				b.PostToLoop(func() { b.rememberEffort(c) })
			}
			onReply(raw, err)
		})
	})
}

func (b *bridge) finishActiveTurnLocked(status, errMsg string, durationMs int64) {
	t := b.activeTurn
	if t == nil || t.finished {
		return
	}
	t.finished = true
	b.lastTurnID = t.turnID
	if t.stream != nil {
		t.stream.CloseOpenBlock()
		if b.curStream == t.stream {
			b.curStream = nil
		}
	}
	if status == "failed" || status == "interrupted" {
		b.cancelAgentPrompts("", "")
	} else {
		b.clearAsyncQuestions(nil)
	}
	b.settlePendingSteersLocked(t)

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
		"type":          "result",
		"codex_turn_id": t.usage.TurnID,
		"subtype":       subtype,
		"is_error":      isErr,
		"session_id":    cmp.Or(t.sid, b.SessionID()),
		"duration_ms":   durationMs,
		"stop_reason":   stopReason,
	}
	if isErr && errMsg != "" {
		res["result"] = errMsg
	}
	model := cmp.Or(t.usage.Model, "codex")
	if last := t.usage.Last; last != nil {
		res["usage"] = usage.APITokens{
			Input: last.Input, Output: last.Output, CacheRead: last.CacheRead, CacheWrite: last.CacheWrite,
		}
	}
	if total := t.usage.Total; total != nil {
		mu := map[string]any{
			"inputTokens":              total.Input,
			"outputTokens":             total.Output,
			"cacheReadInputTokens":     total.CacheRead,
			"cacheCreationInputTokens": total.CacheWrite,
		}
		if b.windowSize > 0 {
			mu["contextWindow"] = b.windowSize
		}
		res["modelUsage"] = map[string]any{model: mu}
	}
	b.Emit(res)
	b.releaseTurnLocked(t)
}

func (b *bridge) runClearTurn(t *turnState) {
	defer func() {
		b.PostToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if !b.WaitBarrier(t.q.WaitCh, b.rpcDone()) {
		return
	}
	if !b.RunOnLoop(func() {
		b.stopAllActiveTasks()
		b.cancelTitleGenLocked()
		b.SetSessionID("")
		b.title = ""
		b.contextTokens = 0
		b.lastTotalOut = 0
		b.ResetContextNotes()
		if t.q.UUID != "" {
			b.Emit(map[string]any{"type": "command_lifecycle", "command_uuid": t.q.UUID, "state": "started"})
		}
	}) {
		return
	}
	if err := b.ensureThread(); err != nil {
		b.PostToLoop(func() {
			b.Emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error()})
		})
		return
	}
	b.RunOnLoop(func() {
		newID := b.SessionID()
		b.Emit(map[string]any{"type": "conversation_reset", "new_conversation_id": newID})
		b.emitInit(newID, b.currentModel, b.userMode)
		b.Emit(map[string]any{"type": "result", "subtype": "success", "session_id": newID})
	})
}

func (b *bridge) stopAllActiveTasks() {
	if len(b.activeTasks) == 0 {
		return
	}
	ids := make([]string, 0, len(b.activeTasks))
	for id := range b.activeTasks {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		b.finishSubagentTask(id, "stopped")
	}
}

// runCompactTurn 压缩上下文。Codex 把压缩当成一轮来跑：应答立即返回且不带轮次编号，编号从 turn/started 来，
// 压缩标记跟 contextCompaction 步骤走，这一轮由 turn/completed 收尾。
func (b *bridge) runCompactTurn(t *turnState) {
	b.runStreamTurn(t, func(c turnChoices, onReply func(json.RawMessage, error)) {
		b.callWithSettings(c, "thread/compact/start", map[string]any{"threadId": c.sid}, onReply)
	})
}

func (b *bridge) runReviewTurn(t *turnState) {
	b.runStreamTurn(t, func(c turnChoices, onReply func(json.RawMessage, error)) {
		b.callWithSettings(c, "review/start", map[string]any{
			"threadId": c.sid,
			"delivery": "inline",
			"target":   reviewTarget(strings.TrimSpace(strings.TrimPrefix(t.q.text, "/review"))),
		}, onReply)
	})
}

func reviewTarget(args string) map[string]any {
	words := strings.Fields(args)
	switch {
	case len(words) == 0:
		return map[string]any{"type": "uncommittedChanges"}
	case len(words) == 2 && words[0] == "--base":
		return map[string]any{"type": "baseBranch", "branch": words[1]}
	case len(words) == 2 && words[0] == "--commit":
		return map[string]any{"type": "commit", "sha": words[1]}
	}
	return map[string]any{"type": "custom", "instructions": args}
}

func (b *bridge) buildUserInputs(blocks []bridgekit.InboundBlock, notes []string) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(notes)+len(blocks))
	for _, n := range notes {
		out = append(out, map[string]any{"type": "text", "text": n})
	}
	seenSkills := map[string]bool{}
	var attachedSkills []codexSkill
	for _, blk := range blocks {
		switch blk.Kind {
		case "text":
			out = append(out, map[string]any{"type": "text", "text": blk.Text})
			// 回答里含有模型写的题干，不能把其中的技能名当作用户主动选择。
			if len(codexitem.ParseQuestionReply(blk.Text)) == 0 {
				attachedSkills = b.appendMatchedSkills(attachedSkills, seenSkills, blk.Text)
			}
		case "image":
			p, err := b.writeTempImage(blk.MediaType, blk.Data)
			if err != nil {
				return nil, locales.Err("errCodexImage", "reason", locales.ErrArg(err))
			}
			out = append(out, map[string]any{"type": "localImage", "path": p})
		}
	}
	for _, sk := range attachedSkills {
		out = append(out, map[string]any{
			"type": "skill",
			"name": sk.Name,
			"path": sk.Path,
		})
	}
	return out, nil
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

func normalizeDeniedTools(rules []string) []string {
	var denied []string
	for _, r := range rules {
		r = strings.TrimSpace(r)
		if r != "" {
			denied = append(denied, r)
		}
	}
	return denied
}

func (b *bridge) withConfigPermissions(m map[string]any) map[string]any {
	if p := b.perms.Load(); p != nil {
		m["config_permissions"] = p.fields()
	}
	return m
}

func (b *bridge) emitInit(sid, model, mode string) {
	b.Emit(b.withConfigPermissions(map[string]any{
		"type":           "system",
		"subtype":        "init",
		"session_id":     sid,
		"model":          model,
		"permissionMode": mode,
		"capabilities":   bridgeCapabilities,
	}))
}

func (b *bridge) emitModeStatus() {
	b.Emit(b.withConfigPermissions(map[string]any{
		"type":           "system",
		"subtype":        "status",
		"permissionMode": b.userMode,
	}))
}

func (b *bridge) emitConfigPermissionsStatus(fields map[string]string) {
	b.Emit(map[string]any{
		"type":               "system",
		"subtype":            "status",
		"config_permissions": fields,
	})
}
