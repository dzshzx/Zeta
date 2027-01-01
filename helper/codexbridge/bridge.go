package codexbridge

import (
	"cmp"
	"context"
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
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/harnessdef"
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
	blocks      []bridgeproto.ContentBlock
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
	lastBusUsage       *bridgeproto.TokenUsage
	totalBusUsage      *bridgeproto.TokenUsage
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
	bus    bridgekit.BusRuntime
	opts   RunOptions
	home   string
	rpc    *bridgekit.Client
	stderr io.Writer

	sessMu sync.Mutex

	skillsReloadMu sync.Mutex
	skillsMu       sync.RWMutex
	skills         []codexSkill
	skillByName    map[string]codexSkill

	title                     string
	currentModel              string
	modelOverridden           bool
	defaultModel              string
	listDefaultModel          string
	threadModel               string
	threadEffort              string
	efforts                   map[string]modelEffort
	defaultEffort             string
	configEffort              string
	sentEffort                string
	currentEffort             string
	effortOverridden          bool
	effortReset               bool
	speed                     speedState
	billing                   string
	localAttrOnce             sync.Once
	localAttrAcctID           string
	localAttrTarget           bool
	localRelay                string
	userMode                  string
	perms                     atomic.Pointer[permissions]
	threadReviewer            atomic.Value // string：服务端 thread/start|resume|fork 返回的生效 approvalsReviewer
	implicitAutoReviewAllowed atomic.Bool
	implicitAutoReviewBlocked atomic.Bool
	autoAccept                atomic.Bool
	readOnly                  atomic.Bool
	configRead                bool
	models                    []bridgeproto.ModelOption
	windowSize                int64
	contextTokens             int64
	lastTotalOut              int64
	lastTurnID                string
	lastCompletedTurnID       string
	lastTurnModel             string
	deniedTools               []bridgekit.PermRule

	ids         bridgekit.IDSource
	prompts     bridgekit.PromptStore[pendingPrompt]
	activeTasks map[string]*bgTask

	activeTurn    *turnState
	queue         bridgekit.PromptQueue[queuedPrompt]
	curStream     *turnStream
	onSteerReply  func()
	noticed       map[string]bool
	titleThreads  map[string]*titleThread
	titleCancel   context.CancelFunc
	titleGenSeq   uint64
	suggestCancel context.CancelFunc
	suggestGenSeq uint64
	nameSetMu     sync.Mutex
}

var bridgeCapabilities = []string{"step_inject_non_cancellable_v1", sessionproto.SubagentControlCapability}

func (b *bridge) rpcDone() <-chan struct{} {
	return b.rpc.Done()
}

func newBridge(ctx context.Context, opts RunOptions, stdout, stderr io.Writer) *bridge {
	userMode, ok := harnessdef.NormalizeCodexMode(opts.PermissionMode)
	if !ok {
		userMode = harnessdef.CodexModeAsk
		_, _ = io.WriteString(stderr, "codexbridge: unknown permission mode: "+opts.PermissionMode+"; using "+userMode+"\n")
	}
	b := &bridge{
		Runtime:          bridgekit.NewRuntime(ctx, stdout),
		opts:             opts,
		home:             opts.Home,
		stderr:           stderr,
		userMode:         userMode,
		currentModel:     opts.Model,
		modelOverridden:  strings.TrimSpace(opts.Model) != "" && strings.TrimSpace(opts.Model) != "default",
		currentEffort:    opts.Effort,
		effortOverridden: strings.TrimSpace(opts.Effort) != "",
		title:            opts.Title,
	}
	b.initBus(stdout)
	return b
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

	go b.readBusStdin(stdin)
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
}

func (b *bridge) loadModels() {
	var list []bridgeproto.ModelOption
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
		defModel = list[0].Value
	}
	if len(list) == 0 {
		list, defModel = fallbackModels()
	}
	b.RunOnLoop(func() {
		b.models = list
		b.speed.tiers = tiers
		b.efforts = efforts
		b.listDefaultModel = defModel
		b.defaultModel = cmp.Or(b.defaultModel, defModel)
		if b.currentModel == "default" {
			b.currentModel = b.defaultModel
		}
	})
}

const maxModelPages = 20

type modelPage struct {
	efforts  map[string]modelEffort
	models   []bridgeproto.ModelOption
	tiers    map[string][]string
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
	page := modelPage{
		efforts: map[string]modelEffort{},
		models:  make([]bridgeproto.ModelOption, 0, len(res.Data)),
		tiers:   make(map[string][]string, len(res.Data)),
		next:    res.NextCursor,
	}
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
		page.models = append(page.models, bridgeproto.ModelOption{
			Value:                 val,
			DisplayName:           cmp.Or(m.DisplayName, val),
			Description:           m.Description,
			DefaultEffort:         m.DefaultReasoningEffort,
			SupportsEffort:        len(levels) > 0,
			SupportedEffortLevels: levels,
			SpeedTiers:            page.tiers[val],
		})
	}
	return page
}

func fallbackModels() ([]bridgeproto.ModelOption, string) {
	info := harnessdef.Codex.Info()
	out := make([]bridgeproto.ModelOption, 0, len(info.FallbackModels))
	var defModel string
	for _, m := range info.FallbackModels {
		if defModel == "" {
			defModel = m.Value
		}
		levels := info.EffortLevelsFor(m.Value)
		out = append(out, bridgeproto.ModelOption{
			Value:                 m.Value,
			DisplayName:           cmp.Or(m.Label, m.Value),
			SupportsEffort:        len(levels) > 0,
			SupportedEffortLevels: levels,
		})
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

	openPerms := b.readPermissions(mode)
	method, params := b.threadOpenRequest(resume, fork, model, openPerms)
	resRaw, err := b.rpc.Call(method, params)
	if err != nil {
		return err
	}
	var res struct {
		Model             string `json:"model"`
		ReasoningEffort   string `json:"reasoningEffort"`
		ServiceTier       string `json:"serviceTier"`
		ApprovalsReviewer string `json:"approvalsReviewer"`
		Thread            struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"thread"`
	}
	if json.Unmarshal(resRaw, &res) != nil || res.Thread.ID == "" {
		return errors.New("codex app-server returned empty thread.id")
	}
	resolvedReviewer := harnessdef.NormalizeCodexReviewer(res.ApprovalsReviewer)
	b.threadReviewer.Store(resolvedReviewer)
	if resolvedReviewer == harnessdef.CodexReviewerAuto {
		b.implicitAutoReviewAllowed.Store(true)
	}
	var updatedFields map[string]string
	var updatedMeta *bridgeproto.ConfigPermissionsMeta
	if method != "thread/resume" && !openPerms.reviewerExplicit && openPerms.reviewer == harnessdef.CodexReviewerAuto && resolvedReviewer != harnessdef.CodexReviewerAuto {
		// 新建/分叉线程时服务端受管策略（requirements.toml）或旧版 Codex 未放行默认 auto_review：
		// 锁定回落 user 并同步对外状态；thread/resume 沿用历史持久化 user 时不得误锁。
		updatedFields, updatedMeta = b.blockImplicitAutoReview()
	}
	var initTitle string
	b.RunOnLoop(func() {
		initTitle = b.applyThreadResultLocked(res.Thread.ID, res.Model, res.ReasoningEffort, resume == "")
		if b.title == "" && !fork {
			b.updateThreadName(res.Thread.Name)
		}
		b.speed.openThread(res.ServiceTier, resume == "" || (fork && res.ServiceTier == ""))
		if updatedFields != nil && !b.Closing.Load() {
			b.emitConfigPermissionsStatus(updatedFields, updatedMeta)
		}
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
	perms.fill(params, "sandbox", perms.sandbox, true)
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
	b.threadModel = cmp.Or(model, b.currentModel)
	b.threadEffort = reasoningEffort
	if isFresh {
		b.defaultEffort = reasoningEffort
	} else {
		b.defaultEffort = ""
	}
	b.sentEffort = reasoningEffort
	b.effortReset = false
	if !b.effortOverridden {
		b.currentEffort = ""
	}
	return strings.TrimSpace(b.title)
}

func (b *bridge) handleControlRequest(req bridgeproto.ControlRequestBody) {
	reqID := req.RequestID
	switch req.Action {
	case bridgeproto.ControlInitialize:
		b.PostConfigRPC(func() { b.controlInitialize(reqID) })
	case bridgeproto.ControlSubagentControl:
		b.controlSubagent(reqID, req.Subagent)
	case bridgeproto.ControlGetContextUsage:
		b.AfterConfigOnLoop(func() {
			b.replyContextUsage(reqID, b.currentModel, b.windowSize, b.contextTokens)
		})
	case bridgeproto.ControlGetSettings:
		b.AfterConfigOnLoop(func() {
			b.replyControlSuccess(reqID, bridgeproto.SettingsResult{
				Model:       b.currentModel,
				Effort:      b.effectiveEffort(),
				ServiceTier: b.speed.wanted(b.currentModel),
			})
		})
	case bridgeproto.ControlGetUsage:
		go b.controlGetUsage(reqID)
	case bridgeproto.ControlSetModel:
		b.AfterConfigOnLoop(func() {
			if req.Model == "" || req.Model == "default" {
				b.modelOverridden = false
				b.currentModel = b.defaultModel
			} else {
				b.modelOverridden = true
				b.currentModel = req.Model
			}
			b.replyControlSuccess(reqID, nil)
		})
	case bridgeproto.ControlSetPermissionMode:
		mode, ok := harnessdef.NormalizeCodexMode(req.Mode)
		if !ok {
			b.replyControlError(reqID, "unknown permission mode: "+req.Mode)
			return
		}
		b.userMode = mode
		b.emitModeStatus()
		b.replyControlSuccess(reqID, nil)
	case bridgeproto.ControlApplyFlagSettings:
		b.controlApplyFlagSettings(reqID, req)
	case bridgeproto.ControlInterrupt:
		b.controlInterrupt(reqID, req.CancelQueued)
	case bridgeproto.ControlCancelQueuedMessage:
		b.cancelQueueItem(req.CommandUUID)
		b.replyControlSuccess(reqID, nil)
	case bridgeproto.ControlRenameSession:
		b.AfterConfigOnLoop(func() { b.controlRename(reqID, req.Title, req.TargetSessionID) })
	case bridgeproto.ControlGenerateSessionTitle:
		b.controlGenerateSessionTitle(reqID, req.Description, req.Persist)
	case bridgeproto.ControlGenerateNextSuggestion:
		b.controlGenerateNextSuggestion(reqID, req.TurnID)
	case bridgeproto.ControlCancelNextSuggestion:
		b.controlCancelNextSuggestion(reqID)
	case bridgeproto.ControlGetTaskOutput:
		b.controlGetTaskOutput(reqID, req.TaskID)
	case bridgeproto.ControlEndSession:
		b.controlEndSession(reqID)
	default:
		b.replyControlSuccess(reqID, nil)
	}
}

func (b *bridge) controlInitialize(reqID string) {
	if err := b.ensureThread(); err != nil {
		if !b.Closing.Load() {
			b.PostToLoop(func() { b.replyControlError(reqID, err.Error()) })
		}
		return
	}
	b.RunOnLoop(func() {
		if b.Closing.Load() {
			return
		}
		models := b.models
		if models == nil {
			models = []bridgeproto.ModelOption{}
		}
		res := bridgeproto.InitializeResult{
			SessionID:     b.SessionID(),
			CurrentModel:  b.currentModel,
			CurrentEffort: b.effectiveEffort(),
			Mode:          b.currentModeState(),
			Models:        models,
			Commands:      b.buildCommandsList(),
			Capabilities:  slices.Clone(bridgeCapabilities),
			ServiceTier:   b.speed.wanted(b.currentModel),
		}
		b.replyInitializeSuccess(reqID, res, b.prompts.Snapshot())
	})
}

func (b *bridge) controlGetUsage(reqID string) {
	qs := codexacct.NewQuotaStore(b.home)
	if stamp, beforeFP := qs.ActiveCredStamp(); b.rpc != nil && stamp != "" {
		acctRaw, acctErr := b.rpc.Call("account/read", map[string]any{"refreshToken": false})
		limitsRaw, err := b.rpc.Call("account/rateLimits/read", map[string]any{"excludeResetCreditDetails": true})
		if err != nil && (codexacct.IsAuthError(err) || codexacct.IsAuthError(acctErr)) {
			if refreshedRaw, refErr := b.rpc.Call("account/read", map[string]any{"refreshToken": true}); refErr == nil {
				acctRaw = refreshedRaw
			}
			limitsRaw, err = b.rpc.Call("account/rateLimits/read", map[string]any{"excludeResetCreditDetails": true})
		}
		if err == nil {
			if snap, email, plan, ferr := codexacct.UsageAndMetaFromRaw(stamp, acctRaw, limitsRaw); ferr == nil {
				afterStamp, afterFP := qs.ActiveCredStamp()
				if afterStamp == stamp && beforeFP != "" && afterFP != "" && afterFP != beforeFP {
					qs.SyncActiveCred()
				}
				qs.ClearLoginEnded(stamp)
				if email != "" || plan != "" {
					codexacct.SaveCurrentMeta(b.home, stamp, email, plan)
				}
				b.PostToLoop(func() { b.replyControlSuccess(reqID, snap) })
				return
			}
		}
	}
	if b.opts.UsageQuery != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		snap, err := b.opts.UsageQuery(ctx, b.home)
		if err != nil {
			b.PostToLoop(func() { b.replyControlError(reqID, err.Error()) })
			return
		}
		b.PostToLoop(func() { b.replyControlSuccess(reqID, snap) })
		return
	}
	b.PostToLoop(func() { b.replyControlError(reqID, "quota query unavailable") })
}

func (b *bridge) controlApplyFlagSettings(reqID string, req bridgeproto.ControlRequestBody) {
	var effort, tier string
	hasEffort := false
	hasTier := false

	if req.EffortLevel != nil {
		hasEffort = true
		effort = strings.TrimSpace(*req.EffortLevel)
	}
	if req.ServiceTier != nil {
		hasTier = true
		tier = strings.TrimSpace(*req.ServiceTier)
	}
	if req.DenyRules != nil {
		b.deniedTools = bridgekit.ParsePermRules(req.DenyRules)
	}
	if len(req.RawSettings) > 0 {
		var fields map[string]json.RawMessage
		if json.Unmarshal(req.RawSettings, &fields) == nil {
			text := func(key string) (value string, ok bool) {
				raw, ok := fields[key]
				_ = json.Unmarshal(raw, &value)
				return strings.TrimSpace(value), ok
			}
			if v, ok := text("effortLevel"); ok && !hasEffort {
				hasEffort, effort = true, v
			}
			if v, ok := text("serviceTier"); ok && !hasTier {
				hasTier, tier = true, v
			}
			if rawPerms, ok := fields["permissions"]; ok && req.DenyRules == nil {
				var p struct {
					Deny []string `json:"deny"`
				}
				if json.Unmarshal(rawPerms, &p) == nil {
					b.deniedTools = bridgekit.ParsePermRules(p.Deny)
				}
			}
		}
	}

	speed, known := sessionproto.NormalizeSpeed(tier)
	if hasTier && !known {
		b.replyControlError(reqID, "unknown service tier: "+tier)
		return
	}
	if !hasEffort && !hasTier {
		b.replyControlSuccess(reqID, nil)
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
					b.currentEffort, b.threadEffort, b.effortOverridden, b.effortReset = "", "", false, true
				} else {
					b.currentEffort, b.effortOverridden, b.effortReset = effort, true, false
				}
			}
			if hasTier {
				b.speed.chosen = speed
			}
			b.replyControlSuccess(reqID, nil)
		})
	})
}

func (b *bridge) controlInterrupt(reqID string, cancelQueued bool) {
	b.suggestGenSeq++
	b.cancelNextSuggestLocked()
	b.cancelAgentPrompts("", "")
	if cancelQueued {
		b.cancelAllQueue()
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
		b.replyControlSuccess(reqID, nil)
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
				b.replyControlError(reqID, err.Error())
				return
			}
			b.replyControlSuccess(reqID, nil)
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
		b.emitCommandLifecycle(st.q.UUID, bridgeproto.LifecycleCancelled)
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
		inputs := b.buildUserInputs(next.q.blocks, next.q.notes)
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
		b.replyControlError(reqID, "empty title")
		return
	}
	sid := b.SessionID()
	if sid == "" || (reqSessionID != "" && reqSessionID != sid) {
		b.replyControlError(reqID, "session unavailable for rename")
		return
	}
	go func() {
		b.nameSetMu.Lock()
		_, err := b.rpc.Call("thread/name/set", map[string]any{"threadId": sid, "name": name})
		b.nameSetMu.Unlock()
		b.PostToLoop(func() {
			if err != nil {
				b.replyControlError(reqID, err.Error())
				return
			}
			if b.SessionID() == sid {
				b.title = name
			}
			b.replyControlSuccess(reqID, nil)
		})
	}()
}

func (b *bridge) controlGetTaskOutput(reqID, taskID string) {
	if taskID == "" {
		b.replyControlError(reqID, "no running command with that task_id")
		return
	}
	tr := b.lookupTool(b.curStream, taskID)
	if tr == nil {
		b.replyControlError(reqID, "no running command with that task_id")
		return
	}
	text, total, truncated := tr.tailOutput(maxTaskOutputBytes)
	b.replyTaskOutput(reqID, text, total, truncated)
}

func (b *bridge) controlEndSession(reqID string) {
	b.cancelTitleGenLocked()
	b.suggestGenSeq++
	b.cancelNextSuggestLocked()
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
		b.RunOnLoop(func() { b.replyControlSuccess(reqID, nil) })
		b.RequestExit(0)
	}()
}

func (b *bridge) handleUserPrompt(m bridgeproto.UserPromptBody) {
	var texts []string
	for _, blk := range m.Blocks {
		if blk.Type == "text" {
			texts = append(texts, blk.Text)
		}
	}
	text := strings.Join(texts, "\n")
	if b.handleContextNote(m.CommandUUID, m.ShouldQuery, text) {
		return
	}
	b.suggestGenSeq++
	b.cancelNextSuggestLocked()
	trimmed := strings.TrimSpace(text)
	if m.IsClear || (trimmed == "/clear" && len(m.Blocks) <= 1) {
		b.enqueueClear(m.CommandUUID)
		return
	}
	if m.IsCompact || ((trimmed == "/compact" || strings.HasPrefix(trimmed, "/compact ")) && len(m.Blocks) <= 1) {
		b.queue.Push(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: m.CommandUUID, WaitCh: b.ConfigBarrier()}, text: trimmed, compact: true})
		b.scheduleNextLocked()
		return
	}
	if m.IsReview || ((trimmed == "/review" || strings.HasPrefix(trimmed, "/review ")) && len(m.Blocks) <= 1) {
		b.queue.Push(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: m.CommandUUID, WaitCh: b.ConfigBarrier()}, text: trimmed, review: true})
		b.scheduleNextLocked()
		return
	}

	q := queuedPrompt{
		PromptMeta: bridgekit.PromptMeta{UUID: m.CommandUUID, WaitCh: b.ConfigBarrier()},
		blocks:     slices.Clone(m.Blocks),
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
	b.suggestGenSeq++
	b.cancelNextSuggestLocked()
	b.cancelPendingSteersLocked(b.activeTurn)
	b.replaceQueueWithClear(queuedPrompt{PromptMeta: bridgekit.PromptMeta{UUID: uuid, WaitCh: b.ConfigBarrier(), Clear: true}})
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

func (b *bridge) effectiveEffort() string {
	m, ok := b.efforts[b.currentModel]
	fallback := func() string {
		if ok && len(m.levels) == 0 && m.fallback == "" {
			return ""
		}
		return cmp.Or(m.fallback, b.defaultEffort)
	}
	pick := func(lv string) string {
		if ok && !slices.Contains(m.levels, lv) && (len(m.levels) > 0 || sessionproto.IsCodexMode(lv)) {
			return m.fallback
		}
		return lv
	}
	if b.currentEffort != "" {
		return pick(b.currentEffort)
	}
	if b.effortOverridden {
		return fallback()
	}
	// 未显式覆盖时：切换到与开线程不同的模型或刚重置默认，优先采用 config.toml 默认思考强度（目标模型支持时），
	// 否则回退目标模型自身默认档 m.fallback，避免把首模型被降档/自带的 reasoningEffort 误带到其他模型。
	switched := b.threadModel != "" && b.currentModel != b.threadModel
	if !b.effortReset && !switched && b.threadEffort != "" {
		return b.threadEffort
	}
	if b.configEffort != "" {
		return pick(b.configEffort)
	}
	if switched && ok {
		return m.fallback
	}
	return fallback()
}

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

func (b *bridge) blockImplicitAutoReview() (map[string]string, *bridgeproto.ConfigPermissionsMeta) {
	b.implicitAutoReviewBlocked.Store(true)
	b.implicitAutoReviewAllowed.Store(false)
	cur := b.perms.Load()
	if cur == nil {
		return nil, nil
	}
	cp := *cur
	cp.autoReviewEligible = false
	if !cp.reviewerExplicit {
		cp.reviewer = harnessdef.CodexReviewerUser
	}
	b.perms.Store(&cp)
	return cp.fields(), cp.meta()
}

func (b *bridge) onImplicitAutoReviewRejected() {
	fields, meta := b.blockImplicitAutoReview()
	if fields != nil {
		b.PostToLoop(func() {
			if !b.Closing.Load() && b.SessionID() != "" {
				b.emitConfigPermissionsStatus(fields, meta)
			}
		})
	}
}

func (b *bridge) rememberReviewer(sid, reviewer string) {
	if sid != "" && sid == b.SessionID() && reviewer != "" {
		b.threadReviewer.Store(reviewer)
	}
}

func (b *bridge) turnParams(c turnChoices) (params map[string]any, sentReviewer string, implicitAuto bool) {
	p := c.params()
	perms := b.readPermissions(c.mode)
	threadRev, _ := b.threadReviewer.Load().(string)
	perms.fill(p, "sandboxPolicy", perms.sandboxPolicy(b.workspaceRoots()), threadRev == harnessdef.CodexReviewerAuto)
	sentReviewer, _ = p["approvalsReviewer"].(string)
	implicitAuto = !perms.reviewerExplicit && sentReviewer == harnessdef.CodexReviewerAuto
	return p, sentReviewer, implicitAuto
}

func (b *bridge) callWithSettings(c turnChoices, method string, params map[string]any, onReply func(json.RawMessage, error)) {
	tp, sentReviewer, implicitAuto := b.turnParams(c)
	_, err := b.rpc.Call("thread/settings/update", tp)
	if err != nil && implicitAuto && !b.implicitAutoReviewAllowed.Load() {
		retryParams := maps.Clone(tp)
		retryParams["approvalsReviewer"] = harnessdef.CodexReviewerUser
		if _, retryErr := b.rpc.Call("thread/settings/update", retryParams); retryErr == nil {
			err = nil
			sentReviewer = harnessdef.CodexReviewerUser
			b.onImplicitAutoReviewRejected()
		}
	}
	if err != nil {
		onReply(nil, err)
		return
	}
	if sentReviewer == harnessdef.CodexReviewerAuto {
		b.implicitAutoReviewAllowed.Store(true)
	}
	b.RunOnLoop(func() {
		b.rememberEffort(c)
		b.rememberReviewer(c.sid, sentReviewer)
	})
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

func (b *bridge) runStreamTurn(t *turnState, call func(c turnChoices, onReply func(json.RawMessage, error))) {
	if t.q.UUID != "" {
		if !b.RunOnLoop(func() {
			b.emitCommandLifecycle(t.q.UUID, bridgeproto.LifecycleStarted)
		}) {
			return
		}
	}
	if !b.WaitBarrier(t.q.WaitCh, b.rpcDone()) {
		return
	}
	if err := b.ensureThread(); err != nil {
		b.PostToLoop(func() {
			b.emitBus(bridgeproto.Header{}, bridgeproto.TurnResultBody{
				Outcome:      bridgeproto.OutcomeFailed,
				IsError:      true,
				ErrorMessage: err.Error(),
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
		inputs := b.buildUserInputs(t.q.blocks, t.q.notes)
		params, sentReviewer, implicitAuto := b.turnParams(c)
		params["input"] = inputs
		allowFallback := implicitAuto && !b.implicitAutoReviewAllowed.Load()
		var delivered atomic.Bool
		raw, err := b.rpc.CallOrdered("turn/start", params, func(raw json.RawMessage, err error) {
			if err != nil && allowFallback {
				return
			}
			delivered.Store(true)
			if err == nil {
				if sentReviewer == harnessdef.CodexReviewerAuto {
					b.implicitAutoReviewAllowed.Store(true)
				}
				b.PostToLoop(func() {
					b.rememberEffort(c)
					b.rememberReviewer(c.sid, sentReviewer)
				})
			}
			onReply(raw, err)
		})
		if err != nil && allowFallback && !delivered.Load() {
			retryParams := maps.Clone(params)
			retryParams["approvalsReviewer"] = harnessdef.CodexReviewerUser
			_, _ = b.rpc.CallOrdered("turn/start", retryParams, func(retryRaw json.RawMessage, retryErr error) {
				if retryErr == nil {
					b.onImplicitAutoReviewRejected()
					b.PostToLoop(func() {
						b.rememberEffort(c)
						b.rememberReviewer(c.sid, harnessdef.CodexReviewerUser)
					})
					onReply(retryRaw, nil)
					return
				}
				onReply(raw, err)
			})
		}
	})
}

func (b *bridge) finishActiveTurnLocked(status, errMsg string, durationMs int64) {
	t := b.activeTurn
	if t == nil || t.finished {
		return
	}
	t.finished = true
	b.lastTurnID = t.turnID
	if status == "completed" {
		b.lastCompletedTurnID = t.turnID
		b.lastTurnModel = t.usage.Model
	} else {
		b.lastCompletedTurnID = ""
		b.lastTurnModel = ""
	}
	if t.stream != nil {
		if status == "completed" {
			b.promoteRunningCommandsLocked(t.stream, t.turnID)
		}
		b.clearPendingProgressLocked(t.stream, status)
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

	outcome := bridgeproto.OutcomeCompleted
	isErr := false
	stopReason := bridgeproto.StopReasonEndTurn
	switch status {
	case "interrupted":
		outcome = bridgeproto.OutcomeCancelled
		stopReason = bridgeproto.StopReasonCancelled
	case "failed":
		outcome = bridgeproto.OutcomeFailed
		isErr = true
		stopReason = "error"
	}

	res := bridgeproto.TurnResultBody{
		Outcome:    outcome,
		StopReason: stopReason,
		IsError:    isErr,
		DurationMs: durationMs,
		Effort:     b.effectiveEffort(),
	}
	if isErr && errMsg != "" {
		res.ErrorMessage = errMsg
	}
	model := cmp.Or(t.usage.Model, "codex")
	if t.lastBusUsage != nil {
		cp := *t.lastBusUsage
		res.Usage = &cp
	} else if last := t.usage.Last; last != nil {
		res.Usage = &bridgeproto.TokenUsage{
			InputTokens:      last.Input,
			OutputTokens:     last.Output,
			CacheReadTokens:  last.CacheRead,
			CacheWriteTokens: last.CacheWrite,
		}
	}
	if t.totalBusUsage != nil {
		res.ModelUsage = map[string]bridgeproto.ModelUsageEntry{
			model: {
				InputTokens:           t.totalBusUsage.InputTokens,
				OutputTokens:          t.totalBusUsage.OutputTokens,
				ThoughtTokens:         t.totalBusUsage.ThoughtTokens,
				CacheReadTokens:       t.totalBusUsage.CacheReadTokens,
				CacheWriteTokens:      t.totalBusUsage.CacheWriteTokens,
				ContextWindow:         b.windowSize,
				OutputIncludesThought: t.totalBusUsage.OutputIncludesThought,
			},
		}
	} else if total := t.usage.Total; total != nil {
		res.ModelUsage = map[string]bridgeproto.ModelUsageEntry{
			model: {
				InputTokens:      total.Input,
				OutputTokens:     total.Output,
				CacheReadTokens:  total.CacheRead,
				CacheWriteTokens: total.CacheWrite,
				ContextWindow:    b.windowSize,
			},
		}
	}
	b.emitBus(bridgeproto.Header{
		SessionID: cmp.Or(t.sid, b.SessionID()),
		TurnID:    cmp.Or(t.usage.TurnID, t.turnID),
	}, res)
	b.releaseTurnLocked(t)
}

func (b *bridge) runClearTurn(t *turnState) {
	defer func() {
		b.PostToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if !b.WaitBarrier(t.q.WaitCh, b.rpcDone()) {
		return
	}
	var oldSID string
	if !b.RunOnLoop(func() {
		oldSID = b.SessionID()
		b.stopAllActiveTasks()
		b.cancelTitleGenLocked()
		b.suggestGenSeq++
		b.cancelNextSuggestLocked()
		b.lastTurnID = ""
		b.lastCompletedTurnID = ""
		b.lastTurnModel = ""
		b.SetSessionID("")
		b.configRead = false
		b.threadReviewer.Store("")
		b.implicitAutoReviewAllowed.Store(false)
		b.implicitAutoReviewBlocked.Store(false)
		if !b.modelOverridden {
			b.currentModel = ""
		}
		b.title = ""
		b.contextTokens = 0
		b.lastTotalOut = 0
		b.ResetContextNotes()
		b.emitCommandLifecycle(t.q.UUID, bridgeproto.LifecycleStarted)
	}) {
		return
	}
	if err := b.ensureThread(); err != nil {
		b.PostToLoop(func() {
			b.emitBus(bridgeproto.Header{}, bridgeproto.TurnResultBody{
				Outcome:      bridgeproto.OutcomeFailed,
				IsError:      true,
				ErrorMessage: err.Error(),
			})
		})
		return
	}
	b.RunOnLoop(func() {
		newID := b.SessionID()
		b.emitBus(bridgeproto.Header{SessionID: newID}, bridgeproto.ConversationResetBody{
			NewSessionID:      newID,
			PreviousSessionID: oldSID,
		})
		b.emitInit(newID, b.currentModel, b.userMode)
		b.emitBus(bridgeproto.Header{SessionID: newID}, bridgeproto.TurnResultBody{
			Outcome: bridgeproto.OutcomeCompleted,
		})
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

const maxCodexImageBytes = 20 << 20

func codexSupportsLocalImage(path string) bool {
	if path == "" {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
	default:
		return false
	}
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0 && fi.Size() <= maxCodexImageBytes
}

func (b *bridge) buildUserInputs(blocks []bridgeproto.ContentBlock, notes []string) []map[string]any {
	out := make([]map[string]any, 0, len(notes)+len(blocks))
	for _, n := range notes {
		out = append(out, map[string]any{"type": "text", "text": n})
	}
	seenSkills := map[string]bool{}
	var attachedSkills []codexSkill
	for _, blk := range blocks {
		switch blk.Type {
		case "text":
			out = append(out, map[string]any{"type": "text", "text": blk.Text})
			if len(codexitem.ParseQuestionReply(blk.Text)) == 0 {
				attachedSkills = b.appendMatchedSkills(attachedSkills, seenSkills, blk.Text)
			}
		case "image":
			if codexSupportsLocalImage(blk.Ref) {
				out = append(out, map[string]any{"type": "localImage", "path": blk.Ref})
			}
		}
	}
	for _, sk := range attachedSkills {
		out = append(out, map[string]any{
			"type": "skill",
			"name": sk.Name,
			"path": sk.Path,
		})
	}
	return out
}

func (b *bridge) currentModeState() bridgeproto.ModeState {
	ms := bridgeproto.ModeState{
		Native:    b.userMode,
		Canonical: b.userMode,
	}
	if p := b.perms.Load(); p != nil {
		ms.ConfigPermissions = p.fields()
		ms.ConfigPermissionsMeta = p.meta()
	}
	return ms
}

func (b *bridge) emitInit(sid, model, mode string) {
	ms := b.currentModeState()
	ms.Native = mode
	ms.Canonical = mode
	b.emitBus(bridgeproto.Header{SessionID: sid}, bridgeproto.SessionInitBody{
		SessionID:    sid,
		Model:        model,
		Effort:       b.effectiveEffort(),
		Mode:         ms,
		Models:       slices.Clone(b.models),
		Commands:     b.buildCommandsList(),
		Capabilities: slices.Clone(bridgeCapabilities),
		ServiceTier:  b.speed.wanted(model),
	})
}

func (b *bridge) emitModeStatus() {
	ms := b.currentModeState()
	b.emitBus(bridgeproto.Header{}, bridgeproto.StatusUpdateBody{
		Mode: &ms,
	})
}

func (b *bridge) emitConfigPermissionsStatus(fields map[string]string, meta *bridgeproto.ConfigPermissionsMeta) {
	ms := b.currentModeState()
	ms.ConfigPermissions = fields
	ms.ConfigPermissionsMeta = meta
	b.emitBus(bridgeproto.Header{}, bridgeproto.StatusUpdateBody{
		Mode: &ms,
	})
}
