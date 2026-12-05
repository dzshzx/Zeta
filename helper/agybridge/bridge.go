package agybridge

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

type options struct {
	cwd            string
	resume         string
	forkSession    bool
	model          string
	permissionMode string
	effort         string
	systemPrompt   string
	title          string
	agent          string
	extraDirs      []string
	sandbox        bool
	phoneMCP       bool
	helperBin      string

	// allowAll 是「本对话全部放行」（--allow-all）：核心起桥时照它在这个对话里记着的开关带上，桥换了进程也接着开着
	allowAll bool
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
	uuid   string
	blocks []map[string]any
	text   string
	clear  bool
	waitCh <-chan struct{}
}

type turnState struct {
	seq      int
	q        queuedPrompt
	stream   *turnStream
	start    time.Time
	sid      string
	steered  bool // 已被后续 steering prompt 接管，本 prompt 返回时不收尾整轮
	finished bool
	released bool
}

// bridgeCapabilities 是桥向 helper/conv 声明的能力列表（出现在 initialize 应答与每轮 system/init 中）。
var bridgeCapabilities = []string{"interrupt_send_now_v1"}

// UsageQueryFunc 由外部（如 agyacct）提供订阅额度查询结果，供 get_usage 控制请求返回。
var UsageQueryFunc func(ctx context.Context, home string) (json.RawMessage, error)

// TierReporterFunc 在 ACP session/new 返回 _meta.antigravity.tier.name 时回调，持久化真实套餐展示名。
var TierReporterFunc func(home, tierName string)

type bridge struct {
	opts     options
	home     string
	agyDir   string
	acp      *acpClient
	mcp      *mcpRelay
	out      *bufio.Writer
	stderr   io.Writer
	exitCh   chan int
	exitOnce sync.Once
	closing  atomic.Bool

	// events 是单一有序事件循环，拥有下面全部对话/流式/确认/队列状态与 stdout 输出；
	// configRPC 串行执行会发起 ACP RPC 的会话与配置控制请求，绝不阻塞 events 或 ACP 读循环。
	events    *eventQueue
	configRPC *eventQueue
	sessMu    sync.Mutex

	sessionID                  string
	media                      toolMedia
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
	contextNotes               []string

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
	// claimedSubagents：本会话里已认给某次 invoke_subagent 的子代理会话号，按参数反查时不再认给别的调用。
	claimedSubagents map[string]bool
	// unresolvedSubagents：完成时还没认出子代理的 invoke_subagent（结果还没写进父会话记录），由异步轮询接着找。
	unresolvedSubagents []*unresolvedSubagent
	subagentTask        map[string]string
	subagentLabels      map[string]string
	asyncWatchRunning   bool
	asyncPollInterval   time.Duration
	deniedTools         []string
	allowedTools        []string

	promptSeq int
	prompts   []*pendingPrompt

	turnSeq        int
	activeTurn     *turnState
	inFlightTurns  int
	preemptedTurn  *turnState
	pendingTurn    *turnState
	pendingUpdates []json.RawMessage
	queue          []queuedPrompt

	curStream            *turnStream
	subTools             map[string]*trackedTool
	swarmReader          *agystore.SwarmReader
	nowFunc              func() time.Time
	outOfTurnIdleTimeout time.Duration
	afterFunc            func(timerKind, time.Duration, func()) func() bool
	outOfTurnStop        func() bool
}

// runOnLoop 在桥的事件队列上同步执行 fn；未启动事件队列的单元测试直接执行。
func (b *bridge) runOnLoop(fn func()) bool {
	if b.events == nil {
		fn()
		return true
	}
	return b.events.do(fn)
}

// timerKind 是桥里一个定时器的用途：测试换上自己的定时器时按它认是哪一个。
type timerKind int

const (
	timerOutOfTurnIdle timerKind = iota // 轮外流没有新事件满了时限
	timerMediaRecheck                   // 工具完成后复查落盘的图
)

// afterOnLoop 过 d 之后把 fn 投到桥的事件队列上跑，返回撤掉它的函数；测试经 afterFunc 换成自己控制的定时器。
// 没有事件队列（单元测试直接调处理函数）时没处可投，不起定时器。
func (b *bridge) afterOnLoop(kind timerKind, d time.Duration, fn func()) func() bool {
	post := func() { b.postToLoop(fn) }
	if b.afterFunc != nil {
		return b.afterFunc(kind, d, post)
	}
	if b.events == nil {
		return func() bool { return false }
	}
	return time.AfterFunc(d, post).Stop
}

// postToLoop 把 fn 投递到桥的事件队列；未启动事件队列的单元测试直接执行。
func (b *bridge) postToLoop(fn func()) bool {
	if b.events == nil {
		fn()
		return true
	}
	return b.events.post(fn)
}

// postConfigRPC 把需要发起 ACP RPC 的控制任务投递到串行配置队列；单元测试未启动队列时直接执行。
func (b *bridge) postConfigRPC(fn func()) {
	if b.configRPC == nil {
		fn()
		return
	}
	b.configRPC.post(fn)
}

func (b *bridge) acpDone() <-chan struct{} {
	if b.acp == nil {
		return nil
	}
	return b.acp.done
}

func (b *bridge) enqueueACPNotify(method string, params json.RawMessage) {
	b.postToLoop(func() {
		b.handleACPNotify(method, params)
	})
}

func (b *bridge) enqueueACPRequest(rpcID json.RawMessage, method string, params json.RawMessage) {
	b.postToLoop(func() {
		b.handleACPRequest(rpcID, method, params)
	})
}

func (b *bridge) emitFromExternal(v any) {
	b.postToLoop(func() {
		b.emit(v)
	})
}

// Run 执行 `zeta-helper agy-bridge [flags]`，返回进程退出码。
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts := parseArgs(args)
	home, _ := os.UserHomeDir()
	if h, ok := os.LookupEnv("HOME"); ok && h != "" {
		home = h
	}
	agyDir := agystore.Dir(home)
	if _, ok := zetaModeToACP(opts.permissionMode); !ok {
		_, _ = io.WriteString(stderr, "agy-bridge: unknown permission mode: "+opts.permissionMode+"; using the settings default\n")
		opts.permissionMode = ""
	}
	b := &bridge{
		opts:          opts,
		home:          home,
		agyDir:        agyDir,
		out:           bufio.NewWriterSize(stdout, 64*1024),
		stderr:        stderr,
		exitCh:        make(chan int, 1),
		userMode:      opts.permissionMode,
		allowAll:      opts.allowAll,
		title:         opts.title,
		commandsReady: make(chan struct{}, 1),
	}
	if err := b.start(); err != nil {
		_, _ = io.WriteString(stderr, "agy-bridge: "+err.Error()+"\n")
		return 1
	}
	defer b.shutdown()

	go b.readStdin(stdin)
	select {
	case code := <-b.exitCh:
		return code
	case <-b.acp.done:
		if b.closing.Load() {
			return <-b.exitCh
		}
		select {
		case code := <-b.exitCh:
			return code
		default:
			return 1
		}
	}
}

func parseArgs(args []string) options {
	cwd, _ := os.Getwd()
	exe, _ := os.Executable()
	o := options{cwd: cwd, helperBin: cmp.Or(os.Getenv("ZETA_HELPER_BIN"), exe)}
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch a {
		case "--cwd":
			o.cwd = next()
		case "--resume":
			o.resume = next()
		case "--fork-session":
			o.forkSession = true
		case "--model":
			o.model = next()
		case "--permission-mode":
			o.permissionMode = next()
		case "--effort":
			o.effort = next()
		case "--append-system-prompt":
			o.systemPrompt = next()
		case "--title":
			o.title = next()
		case "--agent":
			o.agent = next()
		case "--add-dir":
			if dir := next(); dir != "" {
				o.extraDirs = append(o.extraDirs, dir)
			}
		case "--sandbox":
			o.sandbox = true
		case "--allow-all":
			o.allowAll = true
		case "--phone-mcp":
			o.phoneMCP = true
		case "--mcp-config", "--settings", "--name":
			_ = next()
		}
	}
	return o
}

func (b *bridge) start() error {
	b.events = newEventQueue()
	b.configRPC = newEventQueue()
	fail := func(err error) error {
		b.mcp.close()
		if b.acp != nil {
			b.acp.close()
		}
		b.configRPC.close()
		b.events.close()
		return err
	}
	if b.opts.phoneMCP && b.opts.helperBin != "" {
		relay, err := startMCPRelay(b.emitFromExternal)
		if err != nil {
			return fail(err)
		}
		b.mcp = relay
	}
	acp, err := startACP(os.Getenv("ZETA_AGY_BIN"), "", b.opts.cwd, b.opts.extraDirs, b.opts.agent, b.opts.sandbox, b.stderr, b.enqueueACPNotify, b.enqueueACPRequest)
	if err != nil {
		return fail(err)
	}
	b.acp = acp
	initRaw, err := b.acp.initialize(map[string]any{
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
	b.closing.Store(true)
	b.runOnLoop(func() {
		b.stopOutOfTurnTimerLocked()
	})
	b.cleanupSession(false)
	b.mcp.close()
	if b.acp != nil {
		b.acp.close()
	}
	if b.configRPC != nil {
		b.configRPC.close()
	}
	if b.events != nil {
		b.events.close()
	}
}

func (b *bridge) cleanupSession(closeRemote bool) {
	var sid string
	var unpromptedNew bool
	b.runOnLoop(func() {
		sid = b.sessionID
		unpromptedNew = sid != "" && !b.resumed && !b.prompted
		b.sessionID = ""
		b.media.reset()
	})
	if sid == "" {
		return
	}
	if closeRemote && b.acp != nil {
		_, _ = b.acp.call("session/close", map[string]any{"sessionId": sid})
	}
	if unpromptedNew {
		_, _ = agystore.Delete(b.agyDir, sid)
	}
}

func (b *bridge) ensureSession() error {
	b.sessMu.Lock()
	defer b.sessMu.Unlock()

	var alreadyReady bool
	var resume string
	var forkSession bool
	if !b.runOnLoop(func() {
		if b.sessionID != "" {
			alreadyReady = true
			return
		}
		resume = b.opts.resume
		forkSession = b.opts.forkSession
	}) {
		return errors.New("agy bridge closed")
	}
	if alreadyReady {
		return nil
	}

	method, params := b.sessionOpenRequest(resume, forkSession)
	resRaw, err := b.acp.call(method, params)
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
	settings := b.readAgySettings()
	relay, settingsModel := settings.relay, settings.model
	if len(cat.Models) > 0 && !relay {
		_ = agystore.SaveModelCatalog(b.home, cat)
	}
	var initModel, initEffort, initMode, initTitle string
	if !b.runOnLoop(func() {
		if len(cat.Models) > 0 || len(cat.Variants) > 0 {
			b.catalog = cat
		}
		b.applyConfigOptions(res.ConfigOptions)
		b.allowAllLocked = settings.toolPermission == harnessdef.AgyToolAlwaysProceed
		b.sessionID = res.SessionID
		b.resumed = resumed
		b.media.baseline(mediaBefore)
		b.opts.resume = ""
		b.opts.forkSession = false
		if b.defaultModel == "" {
			b.defaultModel = b.currentModel
		}
		if b.defaultEffort == "" {
			b.defaultEffort = b.currentEffort
		}
		initModel = b.opts.model
		initEffort = b.opts.effort
		initMode = cmp.Or(b.userMode, settings.mode)
		initTitle = b.title
	}) {
		return errors.New("agy bridge closed")
	}

	if !inherited && !relay {
		b.syncSettingsDefault(initModel, settingsModel)
	}
	b.applyInitialOptions(initModel, initEffort, initMode)
	var appliedModel, appliedEffort string
	b.runOnLoop(func() {
		appliedModel, appliedEffort = b.currentModel, b.currentEffort
	})
	agystore.WriteZetaMeta(b.agyDir, res.SessionID, agystore.ZetaMeta{
		Cwd:    b.opts.cwd,
		Title:  initTitle,
		Model:  appliedModel,
		Effort: appliedEffort,
	})
	return nil
}

func (b *bridge) sessionOpenRequest(resume string, forkSession bool) (string, map[string]any) {
	params := map[string]any{
		"cwd":        b.opts.cwd,
		"mcpServers": b.mcpServersParam(),
	}
	if sysPrompt := strings.TrimSpace(b.opts.systemPrompt); b.supportsAppendSystemPrompt && sysPrompt != "" {
		params["_meta"] = map[string]any{
			"antigravity": map[string]any{
				"systemPrompt": map[string]any{"append": sysPrompt},
			},
		}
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
	if TierReporterFunc == nil || res.Meta == nil || res.Meta.Antigravity == nil || res.Meta.Antigravity.Tier == nil {
		return
	}
	if tier := strings.TrimSpace(res.Meta.Antigravity.Tier.Name); tier != "" {
		TierReporterFunc(b.home, tier)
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
	if !b.runOnLoop(func() {
		cat = b.catalog
		curModel = b.currentModel
	}) {
		return
	}
	targetBase, targetEffort, known := cat.ResolveSetting(rawSetting)
	if initModel != "" && initModel != "default" {
		if known && targetBase != "" {
			b.runOnLoop(func() {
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
		b.runOnLoop(func() { curEffort = b.currentEffort })
		if targetEffort != "" && targetEffort != curEffort {
			b.setConfigOption("thought_level", targetEffort)
		}
	} else {
		// 未知或已下线的展示名：尽力尝试设置，ACP 返回错误（如 -32602）时容错忽略并沿用内置默认。
		b.setConfigOption("model", rawSetting)
	}
	b.runOnLoop(func() {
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
	if !b.runOnLoop(func() {
		curModel, curEffort, curMode = b.currentModel, b.currentEffort, b.acpMode
	}) {
		return
	}
	if model != "" && model != "default" && model != curModel {
		b.setConfigOption("model", model)
		b.runOnLoop(func() { curEffort = b.currentEffort })
	}
	if effort != "" && effort != curEffort {
		b.setConfigOption("thought_level", effort)
	}
	if acpMode, ok := zetaModeToACP(mode); ok && mode != "" {
		b.runOnLoop(func() { b.userMode = mode })
		if cur, _ := zetaModeToACP(curMode); acpMode != cur {
			b.setConfigOption("mode", acpMode)
		}
	}
}

func (b *bridge) mcpServersParam() []any {
	if b.mcp == nil || b.opts.helperBin == "" {
		return []any{}
	}
	return []any{
		map[string]any{
			"name":    "phone",
			"command": b.opts.helperBin,
			"args":    []string{"mcp-sock", b.mcp.sockPath},
			"env":     []any{},
		},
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
	if !b.runOnLoop(func() { sid = b.sessionID }) || sid == "" {
		return
	}
	resRaw, err := b.acp.call("session/set_config_option", map[string]any{
		"sessionId": sid,
		"configId":  configID,
		"value":     value,
	})
	if err != nil {
		return
	}
	var res acpConfigUpdate
	var curModel, curEffort string
	if json.Unmarshal(resRaw, &res) == nil && len(res.ConfigOptions) > 0 {
		if !b.runOnLoop(func() {
			b.applyConfigOptions(res.ConfigOptions)
			curModel, curEffort = b.currentModel, b.currentEffort
		}) {
			return
		}
		agystore.WriteZetaMeta(b.agyDir, sid, agystore.ZetaMeta{Model: curModel, Effort: curEffort})
		return
	}
	if !b.runOnLoop(func() {
		switch configID {
		case "model":
			b.currentModel = value
		case "thought_level":
			b.currentEffort = value
		case "mode":
			b.acpMode = acpModeToZeta(value)
		}
		curModel, curEffort = b.currentModel, b.currentEffort
	}) {
		return
	}
	agystore.WriteZetaMeta(b.agyDir, sid, agystore.ZetaMeta{Model: curModel, Effort: curEffort})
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
	b.runOnLoop(func() { b.userMode = mode })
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
	b.emit(b.withModeFields(map[string]any{"type": "system", "subtype": "status"}))
}

// controlSetAllowAll 开关「本对话全部放行」（set_allow_all）：只管这个对话，不写设置文件；锁定时关了也照样开着。
// 会话已就绪且前面没有排队中的开关时就在事件循环上立即生效，确保紧随其后的确认请求立即可见；
// 否则先在 configRPC 上建好会话再回到事件循环生效。
func (b *bridge) controlSetAllowAll(reqID string, on bool) {
	if b.sessionID != "" && b.pendingAllowAll == 0 {
		b.applyAllowAllAndReply(reqID, on)
		return
	}
	b.pendingAllowAll++
	b.postConfigRPC(func() {
		_ = b.ensureSession()
		b.runOnLoop(func() {
			b.pendingAllowAll--
			if b.closing.Load() {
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

func (b *bridge) readStdin(stdin io.Reader) {
	br := bufio.NewReaderSize(stdin, 256*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			b.postToLoop(func() {
				b.handleInboundLine(trimmed)
			})
		}
		if err != nil {
			if !b.postToLoop(func() { b.requestExit(0) }) {
				b.requestExit(0)
			}
			return
		}
	}
}

func (b *bridge) handleInboundLine(line []byte) {
	var hdr struct {
		Type        string          `json:"type"`
		UUID        string          `json:"uuid"`
		Command     string          `json:"command"`
		ShouldQuery *bool           `json:"shouldQuery"`
		RequestID   string          `json:"request_id"`
		Request     json.RawMessage `json:"request"`
		Response    json.RawMessage `json:"response"`
		Message     struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &hdr) != nil {
		return
	}
	switch hdr.Type {
	case "control_request":
		b.handleControlRequest(hdr.RequestID, hdr.Request)
	case "control_response":
		b.handleControlResponse(hdr.Response)
	case "bash_command":
		b.prompted = true
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": hdr.UUID, "state": "started"})
		go b.runBashCommand(hdr.UUID, hdr.Command)
	case "user":
		b.handleUserMessage(hdr.UUID, hdr.ShouldQuery, hdr.Message.Content)
	}
}

func (b *bridge) handleControlResponse(rawResp json.RawMessage) {
	var r struct {
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
	}
	if json.Unmarshal(rawResp, &r) != nil || r.RequestID == "" {
		return
	}
	if b.mcp != nil && strings.HasPrefix(r.RequestID, "agy-mcp-") {
		var mr struct {
			MCPResponse json.RawMessage `json:"mcp_response"`
		}
		_ = json.Unmarshal(r.Response, &mr)
		b.mcp.handleReply(r.RequestID, mr.MCPResponse)
		return
	}
	b.handlePromptResponse(r.RequestID, r.Response)
}

func (b *bridge) handleControlRequest(reqID string, rawReq json.RawMessage) {
	var req struct {
		Subtype     string          `json:"subtype"`
		Model       string          `json:"model"`
		Mode        string          `json:"mode"`
		Title       string          `json:"title"`
		TaskID      string          `json:"task_id"`
		MessageUUID string          `json:"message_uuid"`
		SendNow     bool            `json:"send_now"`
		Settings    json.RawMessage `json:"settings"`
		AllowAll    bool            `json:"allow_all"`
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
		b.replyControlSuccess(reqID, map[string]any{"applied": map[string]any{"effort": b.currentEffort}})
	case "get_usage":
		if UsageQueryFunc == nil {
			b.replyControlError(reqID, "quota query unavailable")
			return
		}
		go b.controlGetUsage(reqID)
	case "set_model":
		b.postConfigRPC(func() { b.controlSetModelRPC(reqID, req.Model) })
	case "set_permission_mode":
		b.postConfigRPC(func() { b.controlSetPermissionModeRPC(reqID, req.Mode) })
	case "set_allow_all":
		b.controlSetAllowAll(reqID, req.AllowAll)
	case "apply_flag_settings":
		b.controlApplyFlagSettings(reqID, req.Settings)
	case "interrupt":
		b.controlInterrupt(reqID, req.SendNow, req.MessageUUID)
	case "cancel_async_message":
		b.cancelQueuedMessage(req.MessageUUID)
		b.replyControlSuccess(reqID, map[string]any{})
	case "rename_session":
		b.controlRename(reqID, req.Title)
	case "stop_task":
		b.replyControlError(reqID, locales.M("errAgyStopTaskUnsupported").String())
	case "get_task_output":
		go b.controlGetTaskOutput(reqID, req.TaskID)
	case "end_session":
		b.controlEndSession(reqID)
	default:
		b.replyControlSuccess(reqID, map[string]any{})
	}
}

func (b *bridge) controlGetTaskOutput(reqID, taskID string) {
	if !agystore.IsSessionID(taskID) {
		b.postToLoop(func() { b.replyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
		return
	}
	path := agystore.TranscriptPath(b.agyDir, taskID)
	text, err := agystore.ReadAssistantText(path)
	if err != nil {
		b.postToLoop(func() { b.replyControlError(reqID, locales.M("errAgyTaskOutputMissing").String()) })
		return
	}
	const maxOut = 8192
	total := len(text)
	truncated := false
	if len(text) > maxOut {
		text = text[len(text)-maxOut:]
		truncated = true
	}
	b.postToLoop(func() {
		b.replyControlSuccess(reqID, map[string]any{
			"output":      text,
			"total_bytes": total,
			"truncated":   truncated,
		})
	})
}

func (b *bridge) controlInitialize(reqID string) {
	if err := b.ensureSession(); err != nil {
		if !b.closing.Load() {
			b.postToLoop(func() { b.replyControlError(reqID, err.Error()) })
		}
		return
	}
	var hasCmds bool
	if !b.runOnLoop(func() { hasCmds = len(b.commands) > 0 }) {
		return
	}
	if !hasCmds {
		select {
		case <-b.commandsReady:
		case <-b.acpDone():
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
	b.runOnLoop(func() {
		if b.closing.Load() {
			return
		}
		models := b.models
		cmds := b.commands
		if len(models) == 0 {
			models = json.RawMessage(`[]`)
		}
		if len(cmds) == 0 {
			cmds = json.RawMessage(`[]`)
		}
		allowAll, allowAllLocked := b.allowAllState()
		resp := map[string]any{
			"models":                  models,
			"commands":                cmds,
			"current_permission_mode": b.effectiveMode(),
			"allow_all":               allowAll,
			"allow_all_locked":        allowAllLocked,
			"capabilities":            bridgeCapabilities,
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

// controlContextUsage 答 get_context_usage：窗口和压缩点都是 agy 的自动压缩窗口（见 compactWindow），到了它 agy 就压缩。
func (b *bridge) controlContextUsage(reqID string) {
	win := b.contextWindow()
	res := map[string]any{
		"maxTokens":            win,
		"model":                b.currentModel,
		"isAutoCompactEnabled": win > 0,
	}
	if win > 0 {
		res["autoCompactThreshold"] = win
	}
	if b.contextTokens > 0 {
		res["totalTokens"] = b.contextTokens
	}
	b.replyControlSuccess(reqID, res)
}

func (b *bridge) controlGetUsage(reqID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	raw, err := UsageQueryFunc(ctx, b.home)
	if err != nil {
		b.postToLoop(func() { b.replyControlError(reqID, err.Error()) })
		return
	}
	b.postToLoop(func() { b.replyControlSuccess(reqID, raw) })
}

func (b *bridge) controlSetModelRPC(reqID, model string) {
	if err := b.ensureSession(); err == nil {
		b.controlSetModel(model)
	}
	if b.closing.Load() {
		return
	}
	b.runOnLoop(func() { b.replyControlSuccess(reqID, map[string]any{}) })
}

func (b *bridge) controlSetPermissionModeRPC(reqID, mode string) {
	if _, ok := zetaModeToACP(mode); !ok {
		b.runOnLoop(func() { b.replyControlError(reqID, "unknown permission mode: "+mode) })
		return
	}
	applied := b.ensureSession() == nil
	if applied {
		b.applyPermissionModeRPC(mode)
	}
	if b.closing.Load() {
		return
	}
	b.runOnLoop(func() {
		if applied {
			b.emitModeStatus()
		}
		b.replyControlSuccess(reqID, map[string]any{})
	})
}

func (b *bridge) controlSetModel(model string) {
	isDefault := model == "" || model == "default"
	val := model
	var defEffort string
	if isDefault {
		if !b.runOnLoop(func() {
			val = b.defaultModel
			defEffort = b.defaultEffort
		}) {
			return
		}
	}
	if val == "" {
		return
	}
	b.setConfigOption("model", val)
	if isDefault && defEffort != "" {
		var curEffort string
		b.runOnLoop(func() { curEffort = b.currentEffort })
		if curEffort != defEffort {
			b.setConfigOption("thought_level", defEffort)
		}
	}
}

func (b *bridge) controlApplyFlagSettings(reqID string, rawSettings json.RawMessage) {
	var fields map[string]json.RawMessage
	var rawEffort json.RawMessage
	var hasEffort bool
	if json.Unmarshal(rawSettings, &fields) == nil {
		rawEffort, hasEffort = fields["effortLevel"]
		if rawPerms, ok := fields["permissions"]; ok {
			var p struct {
				Allow []string `json:"allow"`
				Deny  []string `json:"deny"`
			}
			if json.Unmarshal(rawPerms, &p) == nil {
				if b.mcp != nil {
					b.mcp.setDeniedTools(extractDeniedPhoneTools(p.Deny))
				}
				b.deniedTools = extractNonEmptyRules(p.Deny)
				b.allowedTools = extractNonEmptyRules(p.Allow)
			}
		}
	}
	if hasEffort {
		b.postConfigRPC(func() {
			b.applyEffortFlag(rawEffort)
			if b.closing.Load() {
				return
			}
			b.runOnLoop(func() { b.replyControlSuccess(reqID, map[string]any{}) })
		})
		return
	}
	b.replyControlSuccess(reqID, map[string]any{})
}

func (b *bridge) applyEffortFlag(rawEffort json.RawMessage) {
	if err := b.ensureSession(); err != nil {
		return
	}
	var lv string
	_ = json.Unmarshal(rawEffort, &lv)
	lv = strings.TrimSpace(lv)
	if lv != "" {
		b.setConfigOption("thought_level", lv)
		return
	}
	b.restoreDefaultEffort()
}

func (b *bridge) restoreDefaultEffort() {
	var curModel, curEffort, defModel, defEffort string
	var cat agystore.ModelCatalog
	if !b.runOnLoop(func() {
		curModel, curEffort = b.currentModel, b.currentEffort
		defModel, defEffort = b.defaultModel, b.defaultEffort
		cat = b.catalog
	}) {
		return
	}
	target := ""
	if curModel == defModel && defEffort != "" {
		target = defEffort
	} else if m, ok := cat.FindBase(curModel); ok {
		target = m.DefaultEffort
	}
	if target != "" && target != curEffort {
		b.setConfigOption("thought_level", target)
	}
}

func extractDeniedPhoneTools(rules []string) []string {
	var denied []string
	for _, r := range rules {
		r = strings.TrimSpace(r)
		if name, ok := strings.CutPrefix(r, "mcp__phone__"); ok && name != "" {
			denied = append(denied, name)
			continue
		}
		if name, target, hasPat, ok := parsePermRule(r); ok && hasPat && name == "mcp" {
			if tool, ok := strings.CutPrefix(target, "phone/"); ok && tool != "" && !strings.Contains(tool, "*") {
				denied = append(denied, tool)
			}
		}
	}
	return denied
}

func extractNonEmptyRules(rules []string) []string {
	var out []string
	for _, r := range rules {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

func (b *bridge) controlInterrupt(reqID string, sendNow bool, msgUUID string) {
	if sendNow {
		b.controlSteer(reqID, msgUUID)
		return
	}
	b.cancelPendingPrompts(true)
	if b.curStream != nil && b.curStream.outOfTurn {
		b.finishOutOfTurnLocked("cancelled")
	}
	sid := b.sessionID
	if sid == "" {
		b.replyControlSuccess(reqID, map[string]any{})
		return
	}
	go func() {
		_ = b.acp.notify("session/cancel", map[string]any{"sessionId": sid})
		b.postToLoop(func() { b.replyControlSuccess(reqID, map[string]any{}) })
	}()
}

func (b *bridge) controlSteer(reqID, msgUUID string) {
	idx := b.findQueuedPrompt(msgUUID)
	if idx < 0 || !b.canSteerActiveTurnLocked() {
		b.replyControlSuccess(reqID, map[string]any{"send_now": "nothing_waiting"})
		return
	}
	q := b.queue[idx]
	b.queue = slices.Delete(b.queue, idx, idx+1)
	b.startSteeringTurnLocked(reqID, q)
}

func (b *bridge) findQueuedPrompt(msgUUID string) int {
	if msgUUID != "" {
		return slices.IndexFunc(b.queue, func(q queuedPrompt) bool {
			return !q.clear && q.uuid == msgUUID
		})
	}
	return slices.IndexFunc(b.queue, func(q queuedPrompt) bool {
		return !q.clear
	})
}

// canSteerActiveTurnLocked 判断当前是否可以向进行中的轮次并发发送 steering prompt：
// 要求已有活跃非 /clear 轮次、会话已就绪、未排队 /clear、且不在 swarm 抢占交接期间。
func (b *bridge) canSteerActiveTurnLocked() bool {
	if b.activeTurn == nil || b.activeTurn.q.clear || b.activeTurn.finished {
		return false
	}
	if b.sessionID == "" || b.hasQueuedClear() {
		return false
	}
	if b.preemptedTurn != nil || b.pendingTurn != nil {
		return false
	}
	ts := b.curStream
	return ts != nil && !ts.outOfTurn && ts == b.activeTurn.stream
}

// startSteeringTurnLocked 将当前活跃轮次的归属交棒给 steering prompt：
// 原 prompt 继续在后台等到 ACP 返回 end_turn（不收尾整轮），共享同一条 turnStream 以承接进行中的工具结果，
// 先关闭当前文字/思考块并推进消息号，使插话后的模型输出排在插话用户消息之后。
func (b *bridge) startSteeringTurnLocked(reqID string, q queuedPrompt) {
	prev := b.activeTurn
	prev.steered = true
	b.closeOpenBlock(prev.stream)
	prev.stream.advanceMsg()
	b.replyControlSuccess(reqID, map[string]any{"send_now": "delivering"})
	if q.uuid != "" {
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": q.uuid, "state": "started"})
	}
	t := &turnState{
		seq:    prev.seq,
		q:      q,
		stream: prev.stream,
		start:  prev.start,
		sid:    b.sessionID,
	}
	b.activeTurn = t
	b.inFlightTurns++
	go b.runSteeringTurn(t)
}

func (b *bridge) runSteeringTurn(t *turnState) {
	defer func() {
		b.postToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if !b.waitConfigBarrier(t.q.waitCh) {
		return
	}
	var (
		sid       string
		notes     []string
		cancelled bool
	)
	if !b.runOnLoop(func() {
		b.prompted = true
		sid = b.sessionID
		t.sid = sid
		notes = b.contextNotes
		b.contextNotes = nil
		if b.hasQueuedClear() {
			cancelled = true
		}
	}) {
		return
	}
	if cancelled {
		b.completePromptTurn(t, json.RawMessage(`{"stopReason":"cancelled"}`), nil)
		return
	}
	blocks := prependPromptContext(t.q.blocks, notes, "")
	b.savePromptImages(sid, t.q.blocks)
	resRaw, err := b.acp.call("session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})
	b.completePromptTurn(t, resRaw, err)
}

func (b *bridge) controlRename(reqID, title string) {
	sid := b.sessionID
	b.title = title
	if sid != "" && strings.TrimSpace(title) != "" {
		_ = agystore.Rename(b.agyDir, sid, strings.TrimSpace(title))
	}
	b.replyControlSuccess(reqID, map[string]any{})
}

func (b *bridge) controlEndSession(reqID string) {
	b.closing.Store(true)
	b.stopOutOfTurnTimerLocked()
	b.cancelPendingPrompts(true)
	go func() {
		b.cleanupSession(true)
		b.runOnLoop(func() { b.replyControlSuccess(reqID, map[string]any{}) })
		b.requestExit(0)
	}()
}

func (b *bridge) handleUserMessage(uuid string, shouldQuery *bool, rawContent json.RawMessage) {
	acpBlocks, text := parseInboundUserContent(rawContent)
	if shouldQuery != nil && !*shouldQuery {
		if strings.TrimSpace(text) != "" {
			b.contextNotes = append(b.contextNotes, text)
			b.emit(map[string]any{"type": "system", "subtype": "init", "session_id": b.sessionID, "user_message_uuids": []string{uuid}})
			b.emit(map[string]any{"type": "result", "subtype": "success", "session_id": b.sessionID, "num_turns": 0, "user_message_uuids": []string{uuid}})
		}
		return
	}
	if strings.TrimSpace(text) == "/clear" && len(acpBlocks) <= 1 {
		b.enqueueClear(uuid)
		return
	}
	q := queuedPrompt{uuid: uuid, blocks: acpBlocks, text: text}
	if b.configRPC != nil {
		q.waitCh = b.configRPC.barrier()
	}
	b.enqueuePrompt(q)
}

func parseInboundUserContent(raw json.RawMessage) ([]map[string]any, string) {
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return []map[string]any{{"type": "text", "text": plain}}, plain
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
	var out []map[string]any
	var texts []string
	for _, blk := range list {
		switch blk.Type {
		case "text":
			out = append(out, map[string]any{"type": "text", "text": blk.Text})
			texts = append(texts, blk.Text)
		case "image":
			if blk.Source.Data != "" {
				out = append(out, map[string]any{
					"type":     "image",
					"mimeType": cmp.Or(blk.Source.MediaType, "image/png"),
					"data":     blk.Source.Data,
				})
			}
		}
	}
	return out, strings.Join(texts, "\n")
}

func (b *bridge) enqueuePrompt(q queuedPrompt) {
	if b.curStream != nil && b.curStream.outOfTurn {
		// 协调者自己醒来输出时用户发了新消息：新消息抢占这段输出，当时挂着的确认随之撤回，告诉界面是因为新消息
		b.cancelPendingPromptsFor(false, cancelReasonNewMessage)
		b.finishOutOfTurnLocked("end_turn")
	}
	if b.canPreemptActiveTurn() {
		b.startPreemptingTurnLocked(q)
		return
	}
	b.queue = append(b.queue, q)
	b.scheduleNextLocked()
}

func (b *bridge) cancelQueuedMessage(uuid string) {
	if uuid == "" {
		return
	}
	idx := slices.IndexFunc(b.queue, func(q queuedPrompt) bool { return q.uuid == uuid })
	if idx >= 0 {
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
	wasOutOfTurn := b.curStream != nil && b.curStream.outOfTurn
	if wasOutOfTurn {
		b.finishOutOfTurnLocked("cancelled")
	}
	if b.activeTurn == nil && b.inFlightTurns == 0 {
		if wasOutOfTurn && b.sessionID != "" {
			sid := b.sessionID
			go func() { _ = b.acp.notify("session/cancel", map[string]any{"sessionId": sid}) }()
		}
		b.scheduleNextLocked()
		return
	}
	b.cancelPendingPrompts(true)
	if sid := b.sessionID; sid != "" {
		go func() {
			_ = b.acp.notify("session/cancel", map[string]any{"sessionId": sid})
		}()
	}
}

func (b *bridge) hasQueuedClear() bool {
	for _, q := range b.queue {
		if q.clear {
			return true
		}
	}
	return false
}

func (b *bridge) scheduleNextLocked() {
	if b.activeTurn != nil || b.inFlightTurns > 0 || len(b.queue) == 0 {
		return
	}
	q := b.queue[0]
	b.queue = b.queue[1:]
	if q.clear {
		b.turnSeq = 0
		t := &turnState{q: q, start: b.now()}
		b.activeTurn = t
		b.inFlightTurns++
		go b.runClearTurn(t)
		return
	}
	b.turnSeq++
	t := &turnState{seq: b.turnSeq, q: q, stream: newTurnStream(b.turnSeq), start: b.now()}
	b.activeTurn = t
	b.inFlightTurns++
	go b.runPromptTurn(t)
}

func (b *bridge) startPreemptingTurnLocked(q queuedPrompt) {
	b.preemptedTurn = b.activeTurn
	b.turnSeq++
	t := &turnState{
		seq:    b.turnSeq,
		q:      q,
		stream: newTurnStream(b.turnSeq),
		start:  b.now(),
		sid:    b.sessionID,
	}
	b.activeTurn = t
	b.pendingTurn = t
	b.inFlightTurns++
	go b.runPreemptingTurn(t)
}

func (b *bridge) releaseTurnLocked(t *turnState) {
	if t.released {
		return
	}
	t.released = true
	b.inFlightTurns--
	if b.activeTurn == t {
		b.activeTurn = nil
	}
	b.scheduleNextLocked()
}

func (b *bridge) runClearTurn(t *turnState) {
	defer func() {
		b.postToLoop(func() { b.releaseTurnLocked(t) })
	}()
	b.runClear(t.q.uuid)
}

func (b *bridge) runPromptTurn(t *turnState) {
	defer func() {
		b.postToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if t.q.uuid != "" {
		if !b.runOnLoop(func() {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": t.q.uuid, "state": "started"})
		}) {
			return
		}
	}
	if !b.waitConfigBarrier(t.q.waitCh) {
		return
	}
	if err := b.ensureSession(); err != nil {
		b.postToLoop(func() {
			b.emit(map[string]any{
				"type":     "result",
				"subtype":  "error_during_execution",
				"is_error": true,
				"result":   err.Error(),
			})
		})
		return
	}

	var (
		sid       string
		notes     []string
		sysPrompt string
		cancelled bool
	)
	if !b.runOnLoop(func() {
		b.prompted = true
		sid = b.sessionID
		t.sid = sid
		b.beginTurnToolMedia()
		model := b.currentModel
		notes = b.contextNotes
		b.contextNotes = nil
		sysPrompt = strings.TrimSpace(b.opts.systemPrompt)
		if t.seq > 1 || b.supportsAppendSystemPrompt {
			sysPrompt = ""
		}
		b.emit(b.withModeFields(map[string]any{
			"type":         "system",
			"subtype":      "init",
			"session_id":   sid,
			"model":        model,
			"capabilities": bridgeCapabilities,
		}))
		if b.hasQueuedClear() {
			t.finished = true
			b.emitPromptResult(sid, acpPromptResult{StopReason: "cancelled"}, b.now().Sub(t.start).Milliseconds())
			cancelled = true
			return
		}
		b.curStream = t.stream
	}) || cancelled {
		return
	}

	blocks := prependPromptContext(t.q.blocks, notes, sysPrompt)
	b.savePromptImages(sid, t.q.blocks)
	resRaw, err := b.acp.call("session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})
	b.completePromptTurn(t, resRaw, err)
}

// runPreemptingTurn 在 swarm 等待期间并发发出新的 session/prompt 抢占前轮；
// 对外事件（started / init / curStream 切换）推迟到前轮收尾之后再发出，保证时间线有序。
func (b *bridge) runPreemptingTurn(t *turnState) {
	defer func() {
		b.postToLoop(func() { b.releaseTurnLocked(t) })
	}()
	if !b.waitConfigBarrier(t.q.waitCh) {
		return
	}
	var (
		sid       string
		notes     []string
		cancelled bool
	)
	if !b.runOnLoop(func() {
		b.prompted = true
		sid = b.sessionID
		t.sid = sid
		notes = b.contextNotes
		b.contextNotes = nil
		if b.hasQueuedClear() {
			cancelled = true
		}
	}) {
		return
	}
	if cancelled {
		b.completePromptTurn(t, json.RawMessage(`{"stopReason":"cancelled"}`), nil)
		return
	}
	blocks := prependPromptContext(t.q.blocks, notes, "")
	b.savePromptImages(sid, t.q.blocks)
	resRaw, err := b.acp.call("session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})
	b.completePromptTurn(t, resRaw, err)
}

func (b *bridge) waitConfigBarrier(waitCh <-chan struct{}) bool {
	if waitCh == nil {
		return true
	}
	select {
	case <-waitCh:
		return true
	case <-b.acpDone():
		return false
	}
}

func (b *bridge) completePromptTurn(t *turnState, resRaw json.RawMessage, err error) {
	var pr acpPromptResult
	if err == nil {
		_ = json.Unmarshal(resRaw, &pr)
	}
	// 先在事件队列里关闭本轮的流（并仅在 curStream 仍指向本轮时置 nil），绝不误关新轮的流。
	var alreadyFinished bool
	if !b.runOnLoop(func() {
		if t.steered {
			// 本 prompt 已将活跃轮次交棒给后续 steering prompt：只累计用量并释放占位，
			// 不关闭共享流、不取消进行中的权限确认、也不提前发出整轮 result。
			alreadyFinished = true
			t.finished = true
			b.accumulateUsageLocked(pr)
			b.releaseTurnLocked(t)
			return
		}
		if t.finished {
			alreadyFinished = true
			b.accumulateUsageLocked(pr)
			b.releaseTurnLocked(t)
			return
		}
		if b.pendingTurn == t {
			// 防御性兜底：若新轮早于被抢占的前轮返回，先收尾前轮再激活本轮。
			b.forceFinishPreemptedLocked()
			b.activatePendingTurnLocked()
		}
		b.closeOpenBlock(t.stream)
		if b.curStream == t.stream {
			b.curStream = nil
		}
		cancelAll := err != nil || pr.StopReason == "cancelled"
		b.cancelPendingPrompts(cancelAll)
	}) || alreadyFinished {
		return
	}

	if err != nil {
		b.reconcileActiveTasksAfterTurn("", err)
		b.runOnLoop(func() {
			b.emitTurnErrorAndFinishLocked(t, err)
		})
		return
	}

	b.reconcileActiveTasksAfterTurn(pr.StopReason, nil)
	b.runOnLoop(func() {
		b.emitTurnSuccessAndFinishLocked(t, pr)
	})
}

func (b *bridge) emitTurnErrorAndFinishLocked(t *turnState, err error) {
	if !t.finished {
		t.finished = true
		b.emit(map[string]any{
			"type":       "result",
			"subtype":    "error_during_execution",
			"is_error":   true,
			"session_id": t.sid,
			"result":     err.Error(),
		})
	}
	b.finishPreemptionHandoffLocked(t)
	b.releaseTurnLocked(t)
}

func (b *bridge) emitTurnSuccessAndFinishLocked(t *turnState, pr acpPromptResult) {
	if !t.finished {
		t.finished = true
		if isCompactPrompt(t.q.text) && pr.StopReason != "cancelled" {
			b.emit(map[string]any{
				"type":       "system",
				"subtype":    "compact_boundary",
				"session_id": t.sid,
			})
		}
		b.emitPromptResult(t.sid, pr, max(int64(0), b.now().Sub(t.start).Milliseconds()))
	}
	b.finishPreemptionHandoffLocked(t)
	b.releaseTurnLocked(t)
}

func (b *bridge) finishPreemptionHandoffLocked(t *turnState) {
	if b.preemptedTurn != t {
		return
	}
	b.preemptedTurn = nil
	if b.pendingTurn != nil {
		b.activatePendingTurnLocked()
	}
}

func (b *bridge) forceFinishPreemptedLocked() {
	prev := b.preemptedTurn
	if prev == nil {
		return
	}
	b.preemptedTurn = nil
	if prev.finished {
		return
	}
	prev.finished = true
	b.closeOpenBlock(prev.stream)
	if b.curStream == prev.stream {
		b.curStream = nil
	}
	b.cancelPendingPrompts(false)
	b.emitPromptResult(prev.sid, acpPromptResult{StopReason: "end_turn"}, max(int64(0), b.now().Sub(prev.start).Milliseconds()))
}

func (b *bridge) activatePendingTurnLocked() {
	next := b.pendingTurn
	if next == nil {
		return
	}
	b.pendingTurn = nil
	if next.q.uuid != "" {
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": next.q.uuid, "state": "started"})
	}
	b.emit(b.withModeFields(map[string]any{
		"type":         "system",
		"subtype":      "init",
		"session_id":   cmp.Or(next.sid, b.sessionID),
		"model":        b.currentModel,
		"capabilities": bridgeCapabilities,
	}))
	b.curStream = next.stream
	updates := b.pendingUpdates
	b.pendingUpdates = nil
	for _, raw := range updates {
		b.handleACPNotify("session/update", raw)
	}
}

func isCompactPrompt(text string) bool {
	trimmed := strings.TrimSpace(text)
	return trimmed == "/compact" || strings.HasPrefix(trimmed, "/compact ")
}

func (b *bridge) savePromptImages(sid string, blocks []map[string]any) {
	var imgs []agystore.ImageInput
	for _, blk := range blocks {
		if blk["type"] != "image" {
			continue
		}
		data, _ := blk["data"].(string)
		mt, _ := blk["mimeType"].(string)
		if data != "" {
			imgs = append(imgs, agystore.ImageInput{MediaType: mt, Data: data})
		}
	}
	if len(imgs) == 0 {
		return
	}
	turn := 0
	if tl, err := agystore.ReadTimeline(agystore.TranscriptPath(b.agyDir, sid)); err == nil {
		for _, ev := range tl.Events {
			if ev["type"] == "user" {
				if _, ok := ev["uuid"]; ok {
					turn++
				}
			}
		}
	}
	agystore.SaveUserImages(b.agyDir, sid, turn, imgs)
}

func prependPromptContext(blocks []map[string]any, notes []string, sysPrompt string) []map[string]any {
	var extra []map[string]any
	if sysPrompt != "" {
		extra = append(extra, map[string]any{"type": "text", "text": sysPrompt})
	}
	for _, n := range notes {
		extra = append(extra, map[string]any{"type": "text", "text": n})
	}
	if len(extra) == 0 {
		return blocks
	}
	return append(extra, blocks...)
}

func (b *bridge) accumulateUsageLocked(pr acpPromptResult) (inTok, outTok, cacheRead, cacheWrite int64) {
	if pr.Usage == nil {
		return 0, 0, 0, 0
	}
	inTok, outTok, cacheRead, cacheWrite = agystore.NormalizeUsage(
		pr.Usage.InputTokens, pr.Usage.OutputTokens, pr.Usage.CachedReadTokens, pr.Usage.CachedWriteTokens, pr.Usage.ThoughtTokens,
	)
	b.cumInput += inTok
	b.cumOutput += outTok
	b.cumCacheRead += cacheRead
	b.cumCacheWrite += cacheWrite
	return inTok, outTok, cacheRead, cacheWrite
}

func (b *bridge) emitPromptResult(sid string, pr acpPromptResult, durationMs int64) {
	b.settleToolMedia()
	model := cmp.Or(b.currentModel, "agy")
	win := b.contextWindow()
	inTok, outTok, cacheRead, cacheWrite := b.accumulateUsageLocked(pr)
	cumIn, cumOut, cumCache, cumWrite := b.cumInput, b.cumOutput, b.cumCacheRead, b.cumCacheWrite
	used := b.contextTokens

	subtype := "success"
	isErr := false
	switch pr.StopReason {
	case "max_tokens":
		subtype = "error_max_turns"
	case "refusal":
		subtype = "error_during_execution"
		isErr = true
	}
	res := map[string]any{
		"type":        "result",
		"subtype":     subtype,
		"is_error":    isErr,
		"session_id":  sid,
		"duration_ms": durationMs,
	}
	if pr.StopReason != "" {
		res["stop_reason"] = pr.StopReason
	}
	if pr.Usage != nil {
		usageMap := map[string]any{
			"input_tokens":                inTok,
			"output_tokens":               outTok,
			"cache_read_input_tokens":     cacheRead,
			"cache_creation_input_tokens": cacheWrite,
		}
		res["usage"] = usageMap
		// pr.Usage 是整轮多次请求的累计用量，缓存读取会重复计入，只用于计费；
		// 上下文占用只认 usage_update 报的 used。
		msg := map[string]any{"model": model}
		if used > 0 {
			msg["usage"] = map[string]any{"input_tokens": used}
		}
		b.emit(map[string]any{"type": "assistant", "message": msg})
		mu := map[string]any{
			"inputTokens":              cumIn,
			"outputTokens":             cumOut,
			"cacheReadInputTokens":     cumCache,
			"cacheCreationInputTokens": cumWrite,
		}
		if win > 0 {
			mu["contextWindow"] = win
		}
		res["modelUsage"] = map[string]any{model: mu}
	}
	b.emit(res)
}

func (b *bridge) runClear(uuid string) {
	var model, effort, mode, oldSID string
	if !b.runOnLoop(func() {
		b.stopOutOfTurnTimerLocked()
		b.stopAllActiveTasks()
		oldSID = b.sessionID
		model = b.currentModel
		effort = b.currentEffort
		mode = b.userMode
		b.contextTokens = 0
		b.cumInput, b.cumOutput, b.cumCacheRead, b.cumCacheWrite = 0, 0, 0, 0
		b.contextNotes = nil
		b.subagentTask = nil
		b.subagentLabels = nil
		b.claimedSubagents = nil
		b.unresolvedSubagents = nil
		b.subTools = nil
		b.turnSeq = 0
		if b.swarmReader != nil && oldSID != "" {
			b.swarmReader.Forget(b.agyDir, oldSID)
		}
	}) {
		return
	}

	b.cleanupSession(true)
	if !b.runOnLoop(func() {
		b.resumed = false
		b.prompted = false
		b.opts.model = model
		b.opts.effort = effort
		b.userMode = mode
		if uuid != "" {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "started"})
		}
	}) {
		return
	}
	if err := b.ensureSession(); err != nil {
		b.postToLoop(func() {
			b.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error()})
		})
		return
	}
	b.runOnLoop(func() {
		newID := b.sessionID
		curModel := cmp.Or(b.currentModel, model)
		b.emit(map[string]any{"type": "conversation_reset", "new_conversation_id": newID})
		b.emit(b.withModeFields(map[string]any{
			"type":         "system",
			"subtype":      "init",
			"session_id":   newID,
			"model":        curModel,
			"capabilities": bridgeCapabilities,
		}))
		b.emit(map[string]any{"type": "result", "subtype": "success", "session_id": newID})
	})
}

func (b *bridge) runBashCommand(uuid, command string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-lc", command)
	cmd.Dir = b.opts.cwd
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err := cmd.Run()
	exitCode := 0
	if ctx.Err() == context.DeadlineExceeded {
		exitCode = 124
	} else if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		exitCode = ee.ExitCode()
	} else if err != nil {
		exitCode = 1
	}

	inText := "<bash-input>" + command + "</bash-input>"
	outText := "<bash-stdout>" + stdoutBuf.String() + "</bash-stdout><bash-stderr>" + stderrBuf.String() + "</bash-stderr>"
	if exitCode != 0 {
		outText += fmt.Sprintf("<bash-exit-code>%d</bash-exit-code>", exitCode)
	}
	b.runOnLoop(func() {
		b.emit(map[string]any{
			"type":     "user",
			"isReplay": true,
			"message":  map[string]any{"content": inText},
		})
		b.emit(map[string]any{
			"type":     "user",
			"isReplay": true,
			"message":  map[string]any{"content": outText},
		})
		b.contextNotes = append(b.contextNotes, inText+"\n"+outText)
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "completed"})
	})
}

func (b *bridge) replyControlSuccess(reqID string, resp any) {
	b.emit(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": reqID,
			"response":   resp,
		},
	})
}

func (b *bridge) replyControlError(reqID, errMsg string) {
	b.emit(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "error",
			"request_id": reqID,
			"error":      errMsg,
		},
	})
}

func (b *bridge) emit(v any) {
	if m, ok := v.(map[string]any); ok {
		if _, has := m["session_id"]; !has && b.sessionID != "" {
			m["session_id"] = b.sessionID
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	b.emitRaw(data)
}

func (b *bridge) emitRaw(data []byte) {
	_, _ = b.out.Write(data)
	_ = b.out.WriteByte('\n')
	_ = b.out.Flush()
}

func (b *bridge) requestExit(code int) {
	b.exitOnce.Do(func() {
		b.exitCh <- code
	})
}
