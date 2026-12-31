package agybridge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnesscfg"
	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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
	Category     string `json:"category,omitempty"`
	Name         string `json:"name,omitempty"`
	Description  string `json:"description,omitempty"`
	Type         string `json:"type,omitempty"`
	CurrentValue string `json:"currentValue"`
	Options      []struct {
		Value       string `json:"value"`
		Name        string `json:"name,omitempty"`
		Description string `json:"description,omitempty"`
		Group       string `json:"group,omitempty"`
	} `json:"options,omitempty"`
}

func toBridgeConfigOptions(opts []acpConfigOption) []bridgeproto.ConfigOption {
	if len(opts) == 0 {
		return nil
	}
	out := make([]bridgeproto.ConfigOption, 0, len(opts))
	for _, opt := range opts {
		co := bridgeproto.ConfigOption{
			ID:           opt.ID,
			Category:     opt.Category,
			Name:         opt.Name,
			Description:  opt.Description,
			Type:         opt.Type,
			CurrentValue: opt.CurrentValue,
		}
		if len(opt.Options) > 0 {
			co.Options = make([]bridgeproto.ConfigOptionChoice, 0, len(opt.Options))
			for _, c := range opt.Options {
				co.Options = append(co.Options, bridgeproto.ConfigOptionChoice{
					Value:       c.Value,
					Name:        c.Name,
					Description: c.Description,
					Group:       c.Group,
				})
			}
		}
		out = append(out, co)
	}
	return out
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
	blocks []bridgeproto.ContentBlock
	text   string
	notes  []string
}

type turnState struct {
	seq         int
	q           queuedPrompt
	stream      *turnStream
	start       time.Time
	sid         string
	steered     bool
	interrupted bool
	finished    bool
	released    bool
}

var bridgeCapabilities = []string{"step_inject_non_cancellable_v1"}

type sessionOpenCall struct {
	done chan struct{}
	err  error
}

type bridge struct {
	bridgekit.Runtime
	bus    bridgekit.BusRuntime
	opts   RunOptions
	home   string
	agyDir string
	acp    *bridgekit.Client
	stderr io.Writer

	openMu       sync.Mutex
	openInFlight *sessionOpenCall

	media            toolMedia
	sessionReady     bool
	resumed          bool
	prompted         bool
	title            string
	userRenamed      bool
	tierName         string
	currentModel     string
	defaultModel     string
	defaultEffort    string
	acpInitModel     string
	acpInitEffort    string
	currentEffort    string
	effortOverridden bool
	userMode         string
	acpMode          string
	nativeMode       string
	windowSize       int64
	contextTokens    int64
	catalog          agystore.ModelCatalog
	configOptions    []bridgeproto.ConfigOption
	models           []bridgeproto.ModelOption
	commands         []bridgeproto.SlashCommand
	commandsReady    chan struct{}
	commandsWait     time.Duration

	// allowAll 是这个对话的「本对话全部放行」开关：开着时工具确认自动批准（提问类除外），和模式无关。
	// allowAllLocked：会话开始时设置里的 toolPermission 已是 always-proceed，开关当开着、关不掉。
	// pendingAllowAll：会话未建好前排在 configRPC 里的 set_allow_all 个数，用来保证连续切换不乱序。
	allowAll        bool
	allowAllLocked  bool
	pendingAllowAll int

	cumInput      int64
	cumOutput     int64
	cumThought    int64
	cumCacheRead  int64
	cumCacheWrite int64

	activeTasks         map[string]*bgTask
	knownSubagents      map[string]knownSubagent
	claimedSubagents    map[string]bool
	unresolvedSubagents []*unresolvedSubagent
	unresolvedCommands  map[string]*unresolvedCommand
	bgDiscoverSID       string
	bgDiscoverStat      fsutil.FileStat
	hasBgDiscoverStat   bool
	bgDiscoverGen       uint64
	subagentTask        map[string]string
	subagentLabels      map[string]string
	asyncWatchRunning   bool
	asyncPollInterval   time.Duration
	deniedTools         []bridgekit.PermRule
	askTools            []bridgekit.PermRule
	allowedTools        []bridgekit.PermRule

	prompts bridgekit.PromptStore[pendingPrompt]
	ids     bridgekit.IDSource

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
	afterPromptReply     func(*turnState)
	outOfTurnStop        func() bool
}

type timerKind int

const (
	timerOutOfTurnIdle timerKind = iota
	timerMediaRecheck
	timerSwarmOutputRecheck
)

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
	b.initBus(stdout)
	b.initReaders()
	if err := b.start(); err != nil {
		_, _ = io.WriteString(stderr, "agybridge: "+err.Error()+"\n")
		return 1
	}
	defer b.shutdown()

	go b.readBusStdin(stdin)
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
	acp, err := startACP(agyBin, b.home, b.opts.Options, b.stderr, b.enqueueACPNotify, b.enqueueACPRequest)
	if err != nil {
		return fail(err)
	}
	b.acp = acp
	if _, err := initializeACP(b.acp, b.opts.ClientVersion, map[string]any{
		"fs":          map[string]any{"readTextFile": false, "writeTextFile": false},
		"terminal":    false,
		"elicitation": map[string]any{"form": map[string]any{}},
	}); err != nil {
		return fail(err)
	}
	return nil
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
	transcriptBaseline := 0
	var transcriptStat fsutil.FileStat
	if resumed {
		transcriptStat = fsutil.StatFile(agystore.TranscriptPath(b.agyDir, res.SessionID))
		transcriptBaseline = agystore.MaxTranscriptStepIndex(b.agyDir, res.SessionID) + 1
	}
	settings := b.readAgySettings()
	relay, settingsModel := settings.relay, settings.model
	if len(cat.Models) > 0 && !relay && !inherited {
		_ = agystore.SaveModelCatalog(b.home, cat)
	}
	var initModel, initEffort, initMode string
	if !b.RunOnLoop(func() {
		b.tierName = res.tierName()
		if len(cat.Models) > 0 || len(cat.Variants) > 0 {
			b.catalog = cat
		}
		b.acpMode = ""
		b.nativeMode = ""
		b.applyConfigOptions(res.ConfigOptions)
		b.allowAllLocked = settings.toolPermission == harnessdef.AgyToolAlwaysProceed
		b.SetSessionID(res.SessionID)
		b.resumed = resumed
		b.media.baseline(mediaBefore, transcriptBaseline, transcriptStat, resumed)
		b.swarmOutputs.baseline(transcriptBaseline)
		b.opts.Resume = ""
		b.opts.ForkSession = false
		b.opts.ForkMessageID = ""
		b.acpInitModel = b.currentModel
		b.acpInitEffort = b.currentEffort
		b.defaultModel = b.currentModel
		b.defaultEffort = ""
		initModel = strings.TrimSpace(b.opts.Model)
		initEffort = strings.TrimSpace(b.opts.Effort)
		initMode = cmp.Or(b.userMode, settings.mode)
	}) {
		return errors.New("agy bridge closed")
	}

	if !relay {
		b.syncSettingsDefault(resume, settingsModel, initModel)
	} else if resume != "" && initModel == "" {
		b.restoreMetaModel(resume)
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
	if sysPrompt := strings.TrimSpace(b.opts.SystemPrompt); sysPrompt != "" {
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

// syncSettingsDefault 同步 ~/.gemini/antigravity-cli/settings.json 的默认模型与思考强度到桥接默认态，
// 并补齐 ACP 的初始模型：agy acp 在 session/new、session/resume 与 session/fork 下均不读 settings.json，
// 恢复/分支时也不会还原原会话模型与思考强度。
func (b *bridge) syncSettingsDefault(resume, rawSetting, initModel string) {
	inherited := resume != ""
	var cat agystore.ModelCatalog
	var curModel string
	if !b.RunOnLoop(func() {
		cat = b.catalog
		curModel = b.currentModel
	}) {
		return
	}

	var targetBase, targetEffort string
	var known bool
	if rawSetting != "" {
		targetBase, targetEffort, known = cat.ResolveSetting(rawSetting)
	}

	switch {
	case initModel != "" && initModel != "default":
		// 显式指定模型由 applyInitialOptions 切换；默认强度也在那里按最终模型补齐。
		if known && targetBase != "" {
			b.RunOnLoop(func() {
				b.defaultModel = targetBase
				b.defaultEffort = targetEffort
			})
		}
	case !inherited || initModel == "default":
		if rawSetting == "" {
			return
		}
		if known && targetBase != "" {
			if targetBase == curModel || b.setConfigOption("model", targetBase) == nil {
				b.RunOnLoop(func() {
					b.defaultModel = targetBase
					b.defaultEffort = targetEffort
				})
			}
			return
		}
		if b.setConfigOption("model", rawSetting) == nil {
			b.RunOnLoop(func() {
				b.defaultModel = b.currentModel
				b.defaultEffort = b.currentEffort
			})
		}
	default:
		if known && targetBase != "" {
			b.RunOnLoop(func() {
				b.defaultModel = targetBase
				b.defaultEffort = targetEffort
			})
		}
		// 恢复/分支且未显式指定模型：先按 .zeta_meta.json 还原原会话模型（仍在当前目录中时）。
		b.restoreMetaModel(resume)
	}
}

func (b *bridge) restoreMetaModel(resume string) {
	if resume == "" {
		return
	}
	var curModel string
	var cat agystore.ModelCatalog
	if !b.RunOnLoop(func() {
		curModel = b.currentModel
		cat = b.catalog
	}) {
		return
	}
	prev := strings.TrimSpace(agystore.ReadZetaMeta(b.agyDir, resume).Model)
	if prev == "" || prev == curModel {
		return
	}
	if len(cat.Models) > 0 {
		if _, ok := cat.FindBase(prev); !ok {
			return
		}
	}
	_ = b.setConfigOption("model", prev)
}

type agySettings struct {
	relay          bool
	model          string
	mode           string
	toolPermission string
}

func (b *bridge) readAgySettings() agySettings {
	var out agySettings
	out.relay = strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != ""
	settingsPath := agystore.SettingsPath(b.agyDir)
	if dirName := bridgekit.CleanCliDirName(b.opts.CliDirName); dirName != "" {
		settingsPath = agystore.SettingsPath(filepath.Join(b.agyDir, dirName))
	}
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return out
	}
	data = agyparse.StripUTF8BOM(data)
	var s struct {
		Model         string `json:"model"`
		ModelProvider string `json:"modelProvider"`
	}
	if json.Unmarshal(data, &s) != nil {
		return out
	}
	out.relay = out.relay || strings.TrimSpace(s.ModelProvider) == "gemini"
	out.model = strings.TrimSpace(s.Model)
	out.mode = harnesscfg.AgyDefaultModeFromSettings(data)
	out.toolPermission = harnesscfg.AgyToolPermissionFromSettings(data)
	return out
}

// readLocalDenyRules 在复用本机默认 settings.json（CliDirName 为空）时读取用户配置的 permissions.deny。
func (b *bridge) readLocalDenyRules() []bridgekit.PermRule {
	if bridgekit.CleanCliDirName(b.opts.CliDirName) != "" || b.agyDir == "" {
		return nil
	}
	data, err := os.ReadFile(agystore.SettingsPath(b.agyDir))
	if err != nil {
		return nil
	}
	data = agyparse.StripUTF8BOM(data)
	var s struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if json.Unmarshal(data, &s) != nil || len(s.Permissions.Deny) == 0 {
		return nil
	}
	return bridgekit.ParsePermRules(s.Permissions.Deny)
}

func (b *bridge) hasConfigOptionLocked(id string) bool {
	return slices.ContainsFunc(b.configOptions, func(o bridgeproto.ConfigOption) bool { return o.ID == id })
}

// defaultEffortForModelLocked 返回 model 应采用的默认思考强度：
// 若 settings.json 解析出用户默认强度且 model 支持该档位，则沿用该默认强度；
// 否则回退模型目录里该模型的 DefaultEffort（不可调模型为空）；目录缺少该模型且为初始模型时回退 ACP 初始强度。
func (b *bridge) defaultEffortForModelLocked(model string) string {
	if model == "" || (b.currentEffort == "" && !b.hasConfigOptionLocked("thought_level")) {
		return ""
	}
	if b.defaultEffort != "" && b.catalog.SupportsEffortLevel(model, b.defaultEffort) {
		return b.defaultEffort
	}
	if m, ok := b.catalog.FindBase(model); ok {
		if len(m.SupportedEffortLevels) == 0 && len(b.catalog.Variants) > 0 {
			return ""
		}
		if m.DefaultEffort != "" {
			return m.DefaultEffort
		}
	}
	if model == b.defaultModel && b.defaultEffort != "" {
		return b.defaultEffort
	}
	if model == b.acpInitModel {
		return b.acpInitEffort
	}
	return ""
}

func (b *bridge) applyInitialOptions(model, effort, mode string) {
	var curModel, curEffort string
	if !b.RunOnLoop(func() {
		curModel, curEffort = b.currentModel, b.currentEffort
	}) {
		return
	}
	if model != "" && model != "default" && model != curModel {
		_ = b.setConfigOption("model", model)
		b.RunOnLoop(func() {
			curEffort = b.currentEffort
		})
	}
	if effort != "" {
		if effort == curEffort {
			b.RunOnLoop(func() { b.effortOverridden = true })
		} else if err := b.setConfigOption("thought_level", effort); err == nil {
			b.RunOnLoop(func() { b.effortOverridden = true })
		}
	} else {
		_ = b.restoreDefaultEffort()
		if b.Closing.Load() {
			return
		}
	}
	if mode != "" {
		var acpMode, curACP, canon string
		var ok bool
		if !b.RunOnLoop(func() {
			acpMode, ok = b.resolveModeForACP(mode, "")
			if ok {
				canon = bridgeproto.ACPModeToCanonical(acpMode)
				curACP, _ = b.resolveModeForACP(b.acpMode, "")
				if acpMode == curACP {
					b.userMode = canon
				}
			}
		}) {
			return
		}
		if ok && acpMode != curACP {
			if err := b.setConfigOption("mode", acpMode); err == nil {
				b.RunOnLoop(func() { b.userMode = canon })
			}
		}
	}
}

func (b *bridge) applyConfigOptions(opts []acpConfigOption) {
	if len(opts) > 0 {
		b.configOptions = toBridgeConfigOptions(opts)
	}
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
			if opt.CurrentValue != "" {
				b.nativeMode = opt.CurrentValue
				b.acpMode = bridgeproto.ACPModeToCanonical(opt.CurrentValue)
			}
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
	models := make([]bridgeproto.ModelOption, 0, len(opt.Options))
	for _, m := range opt.Options {
		entry := bridgeproto.ModelOption{
			Value:       m.Value,
			DisplayName: cmp.Or(m.Name, m.Value),
			Description: m.Description,
		}
		if base, ok := b.catalog.FindBase(m.Value); ok {
			entry.DefaultEffort = base.DefaultEffort
		}
		if levels, hasInfo := b.catalog.EffortLevels(m.Value); hasInfo {
			entry.SupportsEffort = len(levels) > 0
			entry.SupportedEffortLevels = levels
		}
		models = append(models, entry)
	}
	b.models = models
}

func (b *bridge) setConfigOption(configID, value string) error {
	var sid string
	if !b.RunOnLoop(func() { sid = b.SessionID() }) || sid == "" {
		return nil
	}
	resRaw, err := b.acp.Call("session/set_config_option", map[string]any{
		"sessionId": sid,
		"configId":  configID,
		"value":     value,
	})
	if err != nil {
		return err
	}
	var res acpConfigUpdate
	var curModel, curEffort string
	hasOptions := json.Unmarshal(resRaw, &res) == nil && len(res.ConfigOptions) > 0
	if !b.RunOnLoop(func() {
		if hasOptions {
			b.applyConfigOptions(res.ConfigOptions)
		} else {
			for i := range b.configOptions {
				if b.configOptions[i].ID == configID {
					b.configOptions[i].CurrentValue = value
				}
			}
			switch configID {
			case "model":
				b.currentModel = value
			case "thought_level":
				b.currentEffort = value
			case "mode":
				b.nativeMode = value
				b.acpMode = bridgeproto.ACPModeToCanonical(value)
			}
		}
		curModel, curEffort = b.currentModel, b.currentEffort
	}) {
		return nil
	}
	b.saveModelEffortMeta(sid, curModel, curEffort)
	return nil
}

func (b *bridge) saveModelEffortMeta(sid, model, effort string) {
	agystore.UpdateZetaMeta(b.agyDir, sid, func(m *agystore.ZetaMeta) {
		if model != "" {
			m.Model = model
		}
		m.Effort = effort
	})
}

// zetaModeToACP 把 Zeta 规范权限模式无损换成 agy acp 的 mode 取值。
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

// resolveModeForACP 在已知模式之外，也允许选择 ACP 当前 configOptions["mode"] 动态宣告的任意模式（能力 1）。
func (b *bridge) resolveModeForACP(canonical, native string) (acp string, ok bool) {
	if strings.TrimSpace(native) != "" {
		return strings.TrimSpace(native), true
	}
	if mapped, known := zetaModeToACP(canonical); known {
		return mapped, true
	}
	for _, opt := range b.configOptions {
		if opt.ID != "mode" {
			continue
		}
		for _, c := range opt.Options {
			if c.Value == canonical || bridgeproto.ACPModeToCanonical(c.Value) == canonical {
				return c.Value, true
			}
		}
	}
	return "", false
}

func (b *bridge) applyPermissionModeRPC(mode string) {
	var acp string
	var ok bool
	b.RunOnLoop(func() {
		acp, ok = b.resolveModeForACP(mode, "")
		if ok {
			b.userMode = bridgeproto.ACPModeToCanonical(acp)
		}
	})
	if !ok {
		return
	}
	_ = b.setConfigOption("mode", acp)
}

func (b *bridge) effectiveMode() string {
	return cmp.Or(b.acpMode, b.userMode, "default")
}

func (b *bridge) currentModeState() bridgeproto.ModeState {
	on, locked := b.allowAllState()
	canonical := b.effectiveMode()
	native := cmp.Or(b.nativeMode, bridgeproto.CanonicalModeToACP(canonical))
	return bridgeproto.ModeState{
		Native:         native,
		Canonical:      canonical,
		AllowAll:       on,
		AllowAllLocked: locked,
	}
}

// allowAllState 是「本对话全部放行」现在的样子：on 是开着（用户开的，或设置锁定的），locked 是设置里已是 always-proceed、关不掉。
func (b *bridge) allowAllState() (on, locked bool) {
	return b.allowAll || b.allowAllLocked, b.allowAllLocked
}

func (b *bridge) emitModeStatus() {
	ms := b.currentModeState()
	b.emitBus(bridgeproto.Header{}, bridgeproto.StatusUpdateBody{
		Mode: &ms,
	})
}

func (b *bridge) emitConfigOptionsUpdatedLocked() {
	ms := b.currentModeState()
	b.emitBus(bridgeproto.Header{}, bridgeproto.ConfigOptionsUpdatedBody{
		ConfigOptions: slices.Clone(b.configOptions),
		Mode:          &ms,
		CurrentModel:  b.currentModel,
		CurrentEffort: b.currentEffort,
		Models:        slices.Clone(b.models),
	})
}
