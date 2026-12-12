package agybridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// RunOptions 是进程内启动 agy 桥接的完整配置，不依赖包级全局变量。
type RunOptions struct {
	bridgekit.Options
	// AgyBin 指定 agy 可执行文件路径；为空时取环境变量 ZETA_AGY_BIN 或 PATH 中的 agy。
	AgyBin string
	// TierReporter 在 ACP session/new 返回 _meta.antigravity.tier.name 时回调，持久化真实套餐展示名。
	TierReporter func(home, tierName string)
}

type acpConfigOption struct {
	ID           string `json:"id"`
	Category     string `json:"category"`
	CurrentValue string `json:"currentValue"`
	Options      []struct {
		Value       string `json:"value"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"options"`
}

type acpModelItem struct {
	ModelID string `json:"modelId"`
	Name    string `json:"name"`
}

type acpSessionResult struct {
	SessionID     string            `json:"sessionId"`
	ConfigOptions []acpConfigOption `json:"configOptions"`
	Models        *struct {
		CurrentModelID  string         `json:"currentModelId"`
		AvailableModels []acpModelItem `json:"availableModels"`
	} `json:"models"`
	Meta *struct {
		Antigravity *struct {
			Tier *struct {
				Name string `json:"name"`
			} `json:"tier"`
		} `json:"antigravity"`
	} `json:"_meta"`
}

// tierName 是 _meta.antigravity.tier.name：agy 报的当前账号套餐展示名，没报时为空。
func (r acpSessionResult) tierName() string {
	if r.Meta == nil || r.Meta.Antigravity == nil || r.Meta.Antigravity.Tier == nil {
		return ""
	}
	return strings.TrimSpace(r.Meta.Antigravity.Tier.Name)
}

type acpUsage struct {
	InputTokens       int64 `json:"inputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	CachedReadTokens  int64 `json:"cachedReadTokens"`
	CachedWriteTokens int64 `json:"cachedWriteTokens"`
	ThoughtTokens     int64 `json:"thoughtTokens"`
}

type acpPromptResult struct {
	StopReason string    `json:"stopReason"`
	Usage      *acpUsage `json:"usage"`
}

type queuedPrompt struct {
	bridgekit.PromptMeta
	blocks []bridgekit.InboundBlock
	text   string
	notes  []string
}

type turnState struct {
	seq         int
	q           queuedPrompt
	stream      *turnStream
	start       time.Time
	sid         string
	steered     bool // 已被后续单步插话（step-inject）接管，本 prompt 返回时不收尾整轮
	interrupted bool // 整轮已被打断或 /clear 取消，不再触发后续单步插话或迟到开始事件
	finished    bool
	released    bool
}

// bridgeCapabilities 是桥向 helper/conv 声明的能力列表（出现在 initialize 应答与每轮 system/init 中）。
var bridgeCapabilities = []string{"step_inject_non_cancellable_v1"}

type sessionOpenCall struct {
	done chan struct{}
	err  error
}

type bridge struct {
	bridgekit.Runtime
	opts   RunOptions
	home   string
	agyDir string
	acp    *bridgekit.Client
	stderr io.Writer

	openMu       sync.Mutex
	openInFlight *sessionOpenCall

	media                      toolMedia
	sessionReady               bool
	resumed                    bool
	prompted                   bool
	supportsAppendSystemPrompt bool
	title                      string
	currentModel               string
	defaultModel               string
	defaultEffort              string
	currentEffort              string
	userMode                   string
	acpMode                    string
	windowSize                 int64
	contextTokens              int64
	catalog                    agystore.ModelCatalog
	models                     json.RawMessage
	commands                   json.RawMessage
	commandsReady              chan struct{}

	// allowAll 是这个对话的「本对话全部放行」开关：开着时工具确认自动批准（提问类除外），和模式无关。
	// allowAllLocked：会话开始时设置里的 toolPermission 已是 always-proceed，开关当开着、关不掉。
	// pendingAllowAll：会话未建好前排在 configRPC 里的 set_allow_all 个数，用来保证连续切换不乱序。
	allowAll        bool
	allowAllLocked  bool
	pendingAllowAll int

	cumInput      int64
	cumOutput     int64
	cumCacheRead  int64
	cumCacheWrite int64

	activeTasks map[string]*bgTask
	// knownSubagents：本会话派发过（或登记过）的子代理元信息，正常/报错结束后仍保留以便 send_message 唤醒时恢复跟踪。
	knownSubagents map[string]knownSubagent
	// claimedSubagents：本会话里已认给某次 invoke_subagent 的子代理会话号，按参数反查时不再认给别的调用。
	claimedSubagents map[string]bool
	// unresolvedSubagents：完成时还没认出子代理的 invoke_subagent（结果还没写进父会话记录），由异步轮询接着找。
	unresolvedSubagents []*unresolvedSubagent
	subagentTask        map[string]string
	subagentLabels      map[string]string
	asyncWatchRunning   bool
	asyncPollInterval   time.Duration
	deniedTools         []permRule
	allowedTools        []permRule

	prompts bridgekit.PromptRegistry[pendingPrompt]
	ids     bridgekit.IDSource // 本桥接进程发给核心的全部编号（见 bridgekit.IDSource）

	turnSeq             int
	activeTurn          *turnState
	inFlightTurns       int
	preemptedTurn       *turnState
	pendingTurn         *turnState
	pendingUpdates      []json.RawMessage
	pendingStepSteers   []queuedPrompt
	stepInjectHandedOff bool
	queue               bridgekit.PromptQueue[queuedPrompt]

	curStream            *turnStream
	lastReportedStep     int
	subTools             map[string]*trackedTool
	readersOnce          sync.Once
	sharedCache          *agystore.SharedCache
	swarmReader          *agystore.SwarmReader
	agentTreeReader      *agystore.AgentTreeReader
	swarmOutputs         swarmOutputBackfill
	outOfTurnIdleTimeout time.Duration
	afterFunc            func(timerKind, time.Duration, func()) func() bool
	onTurnReleased       func(*turnState)
	// afterPromptReply 仅供测试：session/prompt 的调用协程拿到应答后、继续收尾前回调，用来摆出调用协程晚醒的次序。
	afterPromptReply func(*turnState)
	outOfTurnStop    func() bool
}

// timerKind 是桥里一个定时器的用途：测试换上自己的定时器时按它认是哪一个。
type timerKind int

const (
	timerOutOfTurnIdle      timerKind = iota // 轮外流没有新事件满了时限
	timerMediaRecheck                        // 工具完成后复查写入磁盘的图
	timerSwarmOutputRecheck                  // 协同工具完成后延迟补读记录输出
)

// afterOnLoop 过 d 之后把 fn 投到桥的事件队列上跑，返回撤掉它的函数；测试经 afterFunc 换成自己控制的定时器。
// 没有事件队列（单元测试直接调处理函数）时没处可投，不起定时器。
func (b *bridge) afterOnLoop(kind timerKind, d time.Duration, fn func()) func() bool {
	post := func() { b.PostToLoop(fn) }
	if b.afterFunc != nil {
		return b.afterFunc(kind, d, post)
	}
	if b.Events == nil {
		return func() bool { return false }
	}
	return time.AfterFunc(d, post).Stop
}

func (b *bridge) acpDone() <-chan struct{} {
	return b.acp.Done()
}

func (b *bridge) enqueueACPNotify(method string, params json.RawMessage) {
	b.PostToLoop(func() {
		b.handleACPNotify(method, params)
	})
}

func (b *bridge) enqueueACPRequest(rpcID json.RawMessage, method string, params json.RawMessage) {
	b.PostToLoop(func() {
		b.handleACPRequest(rpcID, method, params)
	})
}

// RunWithOptions 以给定配置在当前进程内运行 agy 桥接，直到 stdin 关闭、ctx 取消或子进程退出，返回退出码。
func RunWithOptions(ctx context.Context, opts RunOptions, stdin io.Reader, stdout, stderr io.Writer) int {
	if ctx == nil {
		ctx = context.Background()
	}
	opts.Options = opts.Options.WithDefaults()
	agyDir := agystore.Dir(opts.Home)
	if _, ok := zetaModeToACP(opts.PermissionMode); !ok {
		_, _ = io.WriteString(stderr, "agybridge: unknown permission mode: "+opts.PermissionMode+"; using the settings default\n")
		opts.PermissionMode = ""
	}
	b := &bridge{
		Runtime:          bridgekit.NewRuntime(ctx, stdout),
		opts:             opts,
		home:             opts.Home,
		agyDir:           agyDir,
		stderr:           stderr,
		userMode:         opts.PermissionMode,
		allowAll:         opts.AllowAll,
		title:            opts.Title,
		commandsReady:    make(chan struct{}, 1),
		lastReportedStep: -1,
	}
	b.initReaders()
	if err := b.start(); err != nil {
		_, _ = io.WriteString(stderr, "agybridge: "+err.Error()+"\n")
		return 1
	}
	defer b.shutdown()

	go b.ReadStdin(stdin, b.inboundHandler())
	return b.WaitExit(b.acpDone())
}

func (b *bridge) start() error {
	b.StartQueues()
	fail := func(err error) error {
		b.acp.Close()
		b.CloseQueues()
		return err
	}
	agyBin := cmp.Or(strings.TrimSpace(b.opts.AgyBin), strings.TrimSpace(os.Getenv("ZETA_AGY_BIN")))
	acp, err := startACP(agyBin, b.home, b.opts.Cwd, b.opts.ExtraDirs, b.opts.Agent, b.opts.Sandbox, b.stderr, b.enqueueACPNotify, b.enqueueACPRequest)
	if err != nil {
		return fail(err)
	}
	b.acp = acp
	initRaw, err := initializeACP(b.acp, b.opts.ClientVersion, map[string]any{
		"fs":          map[string]any{"readTextFile": false, "writeTextFile": false},
		"terminal":    false,
		"elicitation": map[string]any{"form": map[string]any{}},
	})
	if err != nil {
		return fail(err)
	}
	b.supportsAppendSystemPrompt = parseSupportsAppendSystemPrompt(initRaw)
	return nil
}

func parseSupportsAppendSystemPrompt(raw json.RawMessage) bool {
	var res struct {
		AgentCapabilities struct {
			Meta struct {
				Antigravity struct {
					SystemPrompt struct {
						Append bool `json:"append"`
					} `json:"systemPrompt"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"agentCapabilities"`
	}
	return json.Unmarshal(raw, &res) == nil && res.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append
}

func (b *bridge) shutdown() {
	b.Closing.Store(true)
	b.RunOnLoop(func() {
		b.stopOutOfTurnTimerLocked()
	})
	b.cleanupSession(false)
	b.acp.Close()
	b.CloseQueues()
}

func (b *bridge) cleanupSession(closeRemote bool) {
	var sid string
	var unpromptedNew bool
	b.RunOnLoop(func() {
		sid = b.SessionID()
		unpromptedNew = sid != "" && !b.resumed && !b.prompted
		b.sessionReady = false
		b.SetSessionID("")
		b.media.reset()
		b.swarmOutputs.reset()
	})
	if sid == "" {
		return
	}
	if b.swarmReader != nil {
		b.swarmReader.Forget(b.agyDir, sid)
	}
	if b.agentTreeReader != nil {
		b.agentTreeReader.Forget(b.agyDir, sid)
	}
	closeAndDeleteSession(b.acp, b.agyDir, sid, closeRemote, unpromptedNew)
}

func closeAndDeleteSession(acp *bridgekit.Client, agyDir, sid string, closeRemote, deleteEmpty bool) {
	if sid == "" {
		return
	}
	if closeRemote && acp != nil {
		_, _ = acp.Call("session/close", map[string]any{"sessionId": sid})
	}
	if deleteEmpty {
		_, _ = agystore.Delete(agyDir, sid)
	}
}

func (b *bridge) ensureSession() error {
	b.openMu.Lock()
	if call := b.openInFlight; call != nil {
		b.openMu.Unlock()
		<-call.done
		return call.err
	}
	call := &sessionOpenCall{done: make(chan struct{})}
	b.openInFlight = call
	b.openMu.Unlock()

	err := b.openSessionOnce()

	b.openMu.Lock()
	call.err = err
	b.openInFlight = nil
	close(call.done)
	b.openMu.Unlock()
	return err
}

func (b *bridge) openSessionOnce() error {
	var alreadyReady bool
	var resume string
	var forkSession bool
	var forkMessageID string
	if !b.RunOnLoop(func() {
		if b.SessionID() != "" {
			alreadyReady = true
			return
		}
		resume = b.opts.Resume
		forkSession = b.opts.ForkSession
		forkMessageID = b.opts.ForkMessageID
	}) {
		return errors.New("agy bridge closed")
	}
	if alreadyReady {
		return nil
	}

	method, params := b.sessionOpenRequest(resume, forkSession, forkMessageID)
	resRaw, err := b.acp.CallWithTimeout(method, params, defaultRPCTimeout(method), func(m bridgekit.RPCMessage) {
		b.reapLateOpenedSession(m, method, resume)
	})
	if err != nil {
		return err
	}
	var res acpSessionResult
	if json.Unmarshal(resRaw, &res) != nil || res.SessionID == "" {
		return errors.New("agy acp returned empty sessionId")
	}
	b.reportSessionTier(res)
	cat := buildCatalogFromSession(res)
	inherited := resume != ""
	resumed := resume != "" && (!forkSession || res.SessionID == resume)
	mediaBefore := agystore.MediaFiles(b.agyDir, res.SessionID)
	swarmBaseline := 0
	if resumed {
		swarmBaseline = agystore.MaxTranscriptStepIndex(b.agyDir, res.SessionID) + 1
	}
	settings := b.readAgySettings()
	relay, settingsModel := settings.relay, settings.model
	if len(cat.Models) > 0 && !relay && !inherited {
		_ = agystore.SaveModelCatalog(b.home, cat)
	}
	var initModel, initEffort, initMode string
	if !b.RunOnLoop(func() {
		if len(cat.Models) > 0 || len(cat.Variants) > 0 {
			b.catalog = cat
		}
		b.applyConfigOptions(res.ConfigOptions)
		b.allowAllLocked = settings.toolPermission == harnessdef.AgyToolAlwaysProceed
		b.SetSessionID(res.SessionID)
		b.resumed = resumed
		b.media.baseline(mediaBefore)
		b.swarmOutputs.baseline(swarmBaseline)
		b.opts.Resume = ""
		b.opts.ForkSession = false
		b.opts.ForkMessageID = ""
		if b.defaultModel == "" {
			b.defaultModel = b.currentModel
		}
		if b.defaultEffort == "" {
			b.defaultEffort = b.currentEffort
		}
		initModel = b.opts.Model
		initEffort = b.opts.Effort
		initMode = cmp.Or(b.userMode, settings.mode)
	}) {
		return errors.New("agy bridge closed")
	}

	if !inherited && !relay {
		b.syncSettingsDefault(initModel, settingsModel)
	}
	b.applyInitialOptions(initModel, initEffort, initMode)
	var appliedModel, appliedEffort, initTitle string
	if !b.RunOnLoop(func() {
		b.sessionReady = true
		appliedModel, appliedEffort, initTitle = b.currentModel, b.currentEffort, b.title
	}) {
		return errors.New("agy bridge closed")
	}
	agystore.UpdateZetaMeta(b.agyDir, res.SessionID, func(m *agystore.ZetaMeta) {
		if b.opts.Cwd != "" {
			m.Cwd = b.opts.Cwd
		}
		if !resumed && initTitle != "" {
			m.Title = initTitle
		}
		if appliedModel != "" {
			m.Model = appliedModel
		}
		m.Effort = appliedEffort
	})
	return nil
}

func (b *bridge) reapLateOpenedSession(m bridgekit.RPCMessage, method, resume string) {
	if m.Error != nil || len(m.Result) == 0 {
		return
	}
	var res acpSessionResult
	if json.Unmarshal(m.Result, &res) != nil || res.SessionID == "" {
		return
	}
	deleteEmpty := method == "session/new" || (method == "session/fork" && res.SessionID != resume)
	closeAndDeleteSession(b.acp, b.agyDir, res.SessionID, true, deleteEmpty)
}

func (b *bridge) sessionOpenRequest(resume string, forkSession bool, forkMessageID string) (string, map[string]any) {
	params := map[string]any{
		"cwd":        b.opts.Cwd,
		"mcpServers": []any{},
	}
	var meta map[string]any
	if sysPrompt := strings.TrimSpace(b.opts.SystemPrompt); b.supportsAppendSystemPrompt && sysPrompt != "" {
		meta = map[string]any{
			"antigravity": map[string]any{
				"systemPrompt": map[string]any{"append": sysPrompt},
			},
		}
	}
	if resume != "" && forkSession && forkMessageID != "" {
		if meta == nil {
			meta = map[string]any{}
		}
		meta["jetbrains"] = map[string]any{
			"air": map[string]any{
				"fork": map[string]any{
					"messageId": forkMessageID,
				},
			},
		}
	}
	if meta != nil {
		params["_meta"] = meta
	}
	if resume == "" {
		return "session/new", params
	}
	params["sessionId"] = resume
	if forkSession {
		return "session/fork", params
	}
	return "session/resume", params
}

func (b *bridge) reportSessionTier(res acpSessionResult) {
	if b.opts.TierReporter == nil {
		return
	}
	if tier := res.tierName(); tier != "" {
		b.opts.TierReporter(b.home, tier)
	}
}

// syncSettingsDefault 在新会话启动时把 ~/.gemini/antigravity-cli/settings.json 的 model 同步到 ACP。
// agy acp（1.5.19）在 session/new 时不读 settings.json 的 model；若 ACP 当前值已一致则跳过，待 agy acp 自行读取后可删除此段。
func (b *bridge) syncSettingsDefault(initModel, rawSetting string) {
	if rawSetting == "" {
		return
	}
	var cat agystore.ModelCatalog
	var curModel string
	if !b.RunOnLoop(func() {
		cat = b.catalog
		curModel = b.currentModel
	}) {
		return
	}
	targetBase, targetEffort, known := cat.ResolveSetting(rawSetting)
	if initModel != "" && initModel != "default" {
		if known && targetBase != "" {
			b.RunOnLoop(func() {
				b.defaultModel = targetBase
				b.defaultEffort = targetEffort
			})
		}
		return
	}
	if known && targetBase != "" {
		if targetBase != curModel {
			b.setConfigOption("model", targetBase)
		}
		var curEffort string
		b.RunOnLoop(func() { curEffort = b.currentEffort })
		if targetEffort != "" && targetEffort != curEffort {
			b.setConfigOption("thought_level", targetEffort)
		}
	} else {
		// 未知或已下线的展示名：尽力尝试设置，ACP 返回错误（如 -32602）时容错忽略并沿用内置默认。
		b.setConfigOption("model", rawSetting)
	}
	b.RunOnLoop(func() {
		b.defaultModel = b.currentModel
		b.defaultEffort = b.currentEffort
	})
}

// agySettings 是会话开始时从 settings.json 读的：relay 是走中转（GEMINI_API_KEY 或 modelProvider 为 gemini），
// model 是默认模型的原生展示名，mode 是默认模式（只看 agentMode），toolPermission 是默认工具放行。读不到的为零值。
type agySettings struct {
	relay          bool
	model          string
	mode           string
	toolPermission string
}

func (b *bridge) readAgySettings() agySettings {
	var out agySettings
	out.relay = strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != ""
	data, err := os.ReadFile(agystore.SettingsPath(b.agyDir))
	if err != nil {
		return out
	}
	var s struct {
		Model         string `json:"model"`
		ModelProvider string `json:"modelProvider"`
	}
	if json.Unmarshal(data, &s) != nil {
		return out
	}
	out.relay = out.relay || strings.TrimSpace(s.ModelProvider) == "gemini"
	out.model = strings.TrimSpace(s.Model)
	out.mode = claudecfg.AgyDefaultModeFromSettings(data)
	out.toolPermission = claudecfg.AgyToolPermissionFromSettings(data)
	return out
}

func (b *bridge) applyInitialOptions(model, effort, mode string) {
	var curModel, curEffort, curMode string
	if !b.RunOnLoop(func() {
		curModel, curEffort, curMode = b.currentModel, b.currentEffort, b.acpMode
	}) {
		return
	}
	if model != "" && model != "default" && model != curModel {
		b.setConfigOption("model", model)
		b.RunOnLoop(func() { curEffort = b.currentEffort })
	}
	if effort != "" && effort != curEffort {
		b.setConfigOption("thought_level", effort)
	}
	if acpMode, ok := zetaModeToACP(mode); ok && mode != "" {
		b.RunOnLoop(func() { b.userMode = mode })
		if cur, _ := zetaModeToACP(curMode); acpMode != cur {
			b.setConfigOption("mode", acpMode)
		}
	}
}

func (b *bridge) applyConfigOptions(opts []acpConfigOption) {
	var sawModel, sawThought bool
	for _, opt := range opts {
		switch opt.ID {
		case "model":
			sawModel = true
			b.applyModelOption(opt)
		case "thought_level":
			sawThought = true
			b.currentEffort = opt.CurrentValue
		case "mode":
			b.acpMode = cmp.Or(acpModeToZeta(opt.CurrentValue), b.acpMode)
		}
	}
	if sawModel && !sawThought {
		b.currentEffort = ""
	}
}

func (b *bridge) applyModelOption(opt acpConfigOption) {
	if opt.CurrentValue != "" {
		b.currentModel = opt.CurrentValue
		if b.defaultModel == "" {
			b.defaultModel = opt.CurrentValue
		}
	}
	if len(opt.Options) == 0 {
		return
	}
	models := make([]map[string]any, 0, len(opt.Options))
	for _, m := range opt.Options {
		entry := map[string]any{
			"value":       m.Value,
			"displayName": cmp.Or(m.Name, m.Value),
			"description": m.Description,
		}
		if base, ok := b.catalog.FindBase(m.Value); ok {
			entry["defaultEffort"] = base.DefaultEffort
		}
		if levels, hasInfo := b.catalog.EffortLevels(m.Value); hasInfo {
			entry["supportsEffort"] = len(levels) > 0
			entry["supportedEffortLevels"] = levels
		}
		models = append(models, entry)
	}
	b.models, _ = json.Marshal(models)
}

func (b *bridge) setConfigOption(configID, value string) {
	var sid string
	if !b.RunOnLoop(func() { sid = b.SessionID() }) || sid == "" {
		return
	}
	resRaw, err := b.acp.Call("session/set_config_option", map[string]any{
		"sessionId": sid,
		"configId":  configID,
		"value":     value,
	})
	if err != nil {
		return
	}
	var res acpConfigUpdate
	var curModel, curEffort string
	hasOptions := json.Unmarshal(resRaw, &res) == nil && len(res.ConfigOptions) > 0
	if !b.RunOnLoop(func() {
		if hasOptions {
			b.applyConfigOptions(res.ConfigOptions)
		} else {
			switch configID {
			case "model":
				b.currentModel = value
			case "thought_level":
				b.currentEffort = value
			case "mode":
				b.acpMode = acpModeToZeta(value)
			}
		}
		curModel, curEffort = b.currentModel, b.currentEffort
	}) {
		return
	}
	b.saveModelEffortMeta(sid, curModel, curEffort)
}

func (b *bridge) saveModelEffortMeta(sid, model, effort string) {
	agystore.UpdateZetaMeta(b.agyDir, sid, func(m *agystore.ZetaMeta) {
		if model != "" {
			m.Model = model
		}
		m.Effort = effort
	})
}

// zetaModeToACP 把 Zeta 的权限模式换成 agy acp 的 mode 取值；空串是 default。agy 只有这四种模式，
// 别的值 ok 为假，不交给 agy、也不记成当前模式。
func zetaModeToACP(mode string) (acp string, ok bool) {
	switch mode {
	case "acceptEdits":
		return "accept-edits", true
	case "":
		return "default", true
	case "default", "auto", "plan":
		return mode, true
	default:
		return "", false
	}
}

func acpModeToZeta(mode string) string {
	if mode == "accept-edits" {
		return "acceptEdits"
	}
	return mode
}

// applyPermissionModeRPC 把模式切到 mode；mode 须是 zetaModeToACP 认得的。
func (b *bridge) applyPermissionModeRPC(mode string) {
	acp, _ := zetaModeToACP(mode)
	b.RunOnLoop(func() { b.userMode = mode })
	b.setConfigOption("mode", acp)
}

func (b *bridge) effectiveMode() string {
	return cmp.Or(b.acpMode, b.userMode, "default")
}

// allowAllState 是「本对话全部放行」现在的样子：on 是开着（用户开的，或设置锁定的），locked 是设置里已是 always-proceed、关不掉。
func (b *bridge) allowAllState() (on, locked bool) {
	return b.allowAll || b.allowAllLocked, b.allowAllLocked
}

// withModeFields 给 system 行（init、status）填上模式和全部放行开关：permissionMode、allowAll、allowAllLocked。
func (b *bridge) withModeFields(line map[string]any) map[string]any {
	on, locked := b.allowAllState()
	line["permissionMode"] = b.effectiveMode()
	line["allowAll"] = on
	line["allowAllLocked"] = locked
	return line
}

// emitModeStatus 报一行 system status，带上现在的模式和全部放行开关。
func (b *bridge) emitModeStatus() {
	b.Emit(b.withModeFields(map[string]any{"type": "system", "subtype": "status"}))
}
