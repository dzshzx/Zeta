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
	"github.com/dzshzx/Zeta/helper/locales"
)

type options struct {
	cwd            string
	resume         string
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

type acpPromptResult struct {
	StopReason string `json:"stopReason"`
	Usage      *struct {
		InputTokens       int64 `json:"inputTokens"`
		OutputTokens      int64 `json:"outputTokens"`
		CachedReadTokens  int64 `json:"cachedReadTokens"`
		CachedWriteTokens int64 `json:"cachedWriteTokens"`
		ThoughtTokens     int64 `json:"thoughtTokens"`
	} `json:"usage"`
}

type queuedPrompt struct {
	uuid   string
	blocks []map[string]any
	text   string
	clear  bool
}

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
	outM     sync.Mutex
	out      *bufio.Writer
	stderr   io.Writer
	exitCh   chan int
	exitOnce sync.Once
	closing  atomic.Bool

	sessMu                     sync.Mutex
	mu                         sync.Mutex
	sessionID                  string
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
	allowAll       bool
	allowAllLocked bool

	cumInput      int64
	cumOutput     int64
	cumCacheRead  int64
	cumCacheWrite int64

	activeTasks       map[string]*bgTask
	subagentTask      map[string]string
	subagentLabels    map[string]string
	asyncWatchRunning bool
	asyncPollInterval time.Duration
	deniedTools       []string

	promptSeq int
	prompts   []*pendingPrompt

	turnM      sync.Mutex
	turnSeq    int
	turnActive bool
	queue      []queuedPrompt

	streamM   sync.Mutex
	curStream *turnStream
	subTools  map[string]*trackedTool
}

// Run 执行 `zeta-helper agy-bridge [flags]`，返回进程退出码。
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts := parseArgs(args)
	home, _ := os.UserHomeDir()
	if h, ok := os.LookupEnv("HOME"); ok && h != "" {
		home = h
	}
	agyDir := agystore.Dir(home)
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
	if b.opts.phoneMCP && b.opts.helperBin != "" {
		relay, err := startMCPRelay(b.emit)
		if err != nil {
			return err
		}
		b.mcp = relay
	}
	acp, err := startACP(os.Getenv("ZETA_AGY_BIN"), "", b.opts.cwd, b.opts.extraDirs, b.opts.agent, b.opts.sandbox, b.stderr, b.handleACPNotify, b.handleACPRequest)
	if err != nil {
		b.mcp.close()
		return err
	}
	b.acp = acp
	initRaw, err := b.acp.initialize(map[string]any{
		"fs":          map[string]any{"readTextFile": false, "writeTextFile": false},
		"terminal":    false,
		"elicitation": map[string]any{"form": map[string]any{}},
	})
	if err != nil {
		b.acp.close()
		b.mcp.close()
		return err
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
	b.cleanupSession(false)
	b.mcp.close()
	if b.acp != nil {
		b.acp.close()
	}
}

func (b *bridge) cleanupSession(closeRemote bool) {
	b.mu.Lock()
	sid := b.sessionID
	unpromptedNew := sid != "" && !b.resumed && !b.prompted
	b.sessionID = ""
	b.mu.Unlock()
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

	b.mu.Lock()
	if b.sessionID != "" {
		b.mu.Unlock()
		return nil
	}
	resume := b.opts.resume
	b.mu.Unlock()

	params := map[string]any{
		"cwd":        b.opts.cwd,
		"mcpServers": b.mcpServersParam(),
	}
	sysPrompt := strings.TrimSpace(b.opts.systemPrompt)
	withMetaPrompt := b.supportsAppendSystemPrompt && sysPrompt != ""
	if withMetaPrompt {
		params["_meta"] = map[string]any{
			"antigravity": map[string]any{
				"systemPrompt": map[string]any{"append": sysPrompt},
			},
		}
	}
	method := "session/new"
	if resume != "" {
		method = "session/resume"
		params["sessionId"] = resume
	}
	resRaw, err := b.acp.call(method, params)
	if err != nil {
		return err
	}
	var res acpSessionResult
	if json.Unmarshal(resRaw, &res) != nil || res.SessionID == "" {
		return errors.New("agy acp returned empty sessionId")
	}
	if res.Meta != nil && res.Meta.Antigravity != nil && res.Meta.Antigravity.Tier != nil {
		if tier := strings.TrimSpace(res.Meta.Antigravity.Tier.Name); tier != "" && TierReporterFunc != nil {
			TierReporterFunc(b.home, tier)
		}
	}
	cat := buildCatalogFromSession(res)
	b.mu.Lock()
	if len(cat.Models) > 0 || len(cat.Variants) > 0 {
		b.catalog = cat
	}
	b.mu.Unlock()
	resumed := resume != ""
	settings := b.readAgySettings()
	relay, settingsModel := settings.relay, settings.model
	if len(cat.Models) > 0 && !relay {
		_ = agystore.SaveModelCatalog(b.home, cat)
	}
	b.applyConfigOptions(res.ConfigOptions)
	b.mu.Lock()
	b.allowAllLocked = settings.toolPermission == claudecfg.AgyToolAlwaysProceed
	b.sessionID = res.SessionID
	b.resumed = resumed
	b.opts.resume = ""
	if b.defaultModel == "" {
		b.defaultModel = b.currentModel
	}
	if b.defaultEffort == "" {
		b.defaultEffort = b.currentEffort
	}
	initModel := b.opts.model
	initEffort := b.opts.effort
	initMode := cmp.Or(b.userMode, settings.mode)
	initTitle := b.title
	b.mu.Unlock()

	if !resumed && !relay {
		b.syncSettingsDefault(initModel, settingsModel)
	}
	b.applyInitialOptions(initModel, initEffort, initMode)
	b.mu.Lock()
	appliedModel, appliedEffort := b.currentModel, b.currentEffort
	b.mu.Unlock()
	agystore.WriteZetaMeta(b.agyDir, res.SessionID, agystore.ZetaMeta{
		Cwd:    b.opts.cwd,
		Title:  initTitle,
		Model:  appliedModel,
		Effort: appliedEffort,
	})
	return nil
}

// syncSettingsDefault 在新会话启动时把 ~/.gemini/antigravity-cli/settings.json 的 model 同步到 ACP。
// agy acp（1.5.19）在 session/new 时不读 settings.json 的 model；若 ACP 当前值已一致则跳过，待 agy acp 自行读取后可删除此段。
func (b *bridge) syncSettingsDefault(initModel, rawSetting string) {
	if rawSetting == "" {
		return
	}
	b.mu.Lock()
	cat := b.catalog
	curModel := b.currentModel
	b.mu.Unlock()
	targetBase, targetEffort, known := cat.ResolveSetting(rawSetting)
	if initModel != "" && initModel != "default" {
		if known && targetBase != "" {
			b.mu.Lock()
			b.defaultModel = targetBase
			b.defaultEffort = targetEffort
			b.mu.Unlock()
		}
		return
	}
	if known && targetBase != "" {
		if targetBase != curModel {
			b.setConfigOption("model", targetBase)
		}
		b.mu.Lock()
		curEffort := b.currentEffort
		b.mu.Unlock()
		if targetEffort != "" && targetEffort != curEffort {
			b.setConfigOption("thought_level", targetEffort)
		}
	} else {
		// 未知或已下线的展示名：尽力尝试设置，ACP 返回错误（如 -32602）时容错忽略并沿用内置默认。
		b.setConfigOption("model", rawSetting)
	}
	b.mu.Lock()
	b.defaultModel = b.currentModel
	b.defaultEffort = b.currentEffort
	b.mu.Unlock()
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
	b.mu.Lock()
	curModel, curEffort, curMode := b.currentModel, b.currentEffort, b.acpMode
	b.mu.Unlock()
	if model != "" && model != "default" && model != curModel {
		b.setConfigOption("model", model)
		b.mu.Lock()
		curEffort = b.currentEffort
		b.mu.Unlock()
	}
	if effort != "" && effort != curEffort {
		b.setConfigOption("thought_level", effort)
	}
	if mode != "" {
		b.mu.Lock()
		b.userMode = mode
		b.mu.Unlock()
		acpMode := zetaModeToACP(mode)
		if acpMode != zetaModeToACP(curMode) {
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
	b.mu.Lock()
	defer b.mu.Unlock()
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
	b.mu.Lock()
	sid := b.sessionID
	b.mu.Unlock()
	if sid == "" {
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
	if json.Unmarshal(resRaw, &res) == nil && len(res.ConfigOptions) > 0 {
		b.applyConfigOptions(res.ConfigOptions)
		b.mu.Lock()
		curModel, curEffort := b.currentModel, b.currentEffort
		b.mu.Unlock()
		agystore.WriteZetaMeta(b.agyDir, sid, agystore.ZetaMeta{Model: curModel, Effort: curEffort})
		return
	}
	b.mu.Lock()
	switch configID {
	case "model":
		b.currentModel = value
	case "thought_level":
		b.currentEffort = value
	case "mode":
		b.acpMode = acpModeToZeta(value)
	}
	curModel, curEffort := b.currentModel, b.currentEffort
	b.mu.Unlock()
	agystore.WriteZetaMeta(b.agyDir, sid, agystore.ZetaMeta{Model: curModel, Effort: curEffort})
}

func zetaModeToACP(mode string) string {
	switch mode {
	case "acceptEdits":
		return "accept-edits"
	case "":
		return "default"
	default:
		return mode
	}
}

func acpModeToZeta(mode string) string {
	if mode == "accept-edits" {
		return "acceptEdits"
	}
	return mode
}

func (b *bridge) applyPermissionMode(mode string) {
	b.mu.Lock()
	b.userMode = mode
	b.mu.Unlock()
	b.setConfigOption("mode", zetaModeToACP(mode))
}

func (b *bridge) effectiveMode() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cmp.Or(b.acpMode, b.userMode, "default")
}

// allowAllState 是「本对话全部放行」现在的样子：on 是开着（用户开的，或设置锁定的），locked 是设置里已是 always-proceed、关不掉。
func (b *bridge) allowAllState() (on, locked bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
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
// 应答和随后的 status 行报开关现在的样子。
func (b *bridge) controlSetAllowAll(reqID string, on bool) {
	_ = b.ensureSession()
	b.mu.Lock()
	b.allowAll = on
	b.mu.Unlock()
	b.emitModeStatus()
	on, locked := b.allowAllState()
	b.replyControlSuccess(reqID, map[string]any{"allow_all": on, "allow_all_locked": locked})
}

func (b *bridge) readStdin(stdin io.Reader) {
	br := bufio.NewReaderSize(stdin, 256*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			b.handleInboundLine(trimmed)
		}
		if err != nil {
			b.requestExit(0)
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
		go b.handleControlRequest(hdr.RequestID, hdr.Request)
	case "control_response":
		b.handleControlResponse(hdr.Response)
	case "bash_command":
		go b.handleBashCommand(hdr.UUID, hdr.Command)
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
		Settings    json.RawMessage `json:"settings"`
		AllowAll    bool            `json:"allow_all"`
	}
	if json.Unmarshal(rawReq, &req) != nil {
		b.replyControlError(reqID, "invalid control request")
		return
	}
	switch req.Subtype {
	case "initialize":
		b.controlInitialize(reqID)
	case "get_context_usage":
		b.controlContextUsage(reqID)
	case "get_settings":
		b.mu.Lock()
		effort := b.currentEffort
		b.mu.Unlock()
		b.replyControlSuccess(reqID, map[string]any{"applied": map[string]any{"effort": effort}})
	case "get_usage":
		b.controlGetUsage(reqID)
	case "set_model":
		if err := b.ensureSession(); err == nil {
			b.controlSetModel(req.Model)
		}
		b.replyControlSuccess(reqID, map[string]any{})
	case "set_permission_mode":
		if err := b.ensureSession(); err == nil {
			b.applyPermissionMode(req.Mode)
			b.emitModeStatus()
		}
		b.replyControlSuccess(reqID, map[string]any{})
	case "set_allow_all":
		b.controlSetAllowAll(reqID, req.AllowAll)
	case "apply_flag_settings":
		b.controlApplyFlagSettings(reqID, req.Settings)
	case "interrupt":
		b.controlInterrupt(reqID)
	case "cancel_async_message":
		b.cancelQueuedMessage(req.MessageUUID)
		b.replyControlSuccess(reqID, map[string]any{})
	case "rename_session":
		b.controlRename(reqID, req.Title)
	case "stop_task":
		b.replyControlError(reqID, locales.M("errAgyStopTaskUnsupported").String())
	case "get_task_output":
		b.controlGetTaskOutput(reqID, req.TaskID)
	case "end_session":
		b.controlEndSession(reqID)
	default:
		b.replyControlSuccess(reqID, map[string]any{})
	}
}

func (b *bridge) controlGetTaskOutput(reqID, taskID string) {
	if !agystore.IsSessionID(taskID) {
		b.replyControlError(reqID, locales.M("errAgyTaskOutputMissing").String())
		return
	}
	path := agystore.TranscriptPath(b.agyDir, taskID)
	text, err := agystore.ReadAssistantText(path)
	if err != nil {
		b.replyControlError(reqID, locales.M("errAgyTaskOutputMissing").String())
		return
	}
	const maxOut = 8192
	total := len(text)
	truncated := false
	if len(text) > maxOut {
		text = text[len(text)-maxOut:]
		truncated = true
	}
	b.replyControlSuccess(reqID, map[string]any{
		"output":      text,
		"total_bytes": total,
		"truncated":   truncated,
	})
}

func (b *bridge) controlInitialize(reqID string) {
	if err := b.ensureSession(); err != nil {
		b.replyControlError(reqID, err.Error())
		return
	}
	b.mu.Lock()
	hasCmds := len(b.commands) > 0
	b.mu.Unlock()
	if !hasCmds {
		select {
		case <-b.commandsReady:
		case <-time.After(250 * time.Millisecond):
		}
	}
	b.mu.Lock()
	models := b.models
	cmds := b.commands
	b.mu.Unlock()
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
}

func (b *bridge) controlContextUsage(reqID string) {
	b.mu.Lock()
	win := b.windowSize
	tok := b.contextTokens
	model := b.currentModel
	b.mu.Unlock()
	res := map[string]any{
		"maxTokens":            win,
		"model":                model,
		"isAutoCompactEnabled": false,
	}
	if tok > 0 {
		res["totalTokens"] = tok
	}
	b.replyControlSuccess(reqID, res)
}

func (b *bridge) controlGetUsage(reqID string) {
	if UsageQueryFunc == nil {
		b.replyControlError(reqID, "quota query unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	raw, err := UsageQueryFunc(ctx, b.home)
	if err != nil {
		b.replyControlError(reqID, err.Error())
		return
	}
	b.replyControlSuccess(reqID, raw)
}

func (b *bridge) controlSetModel(model string) {
	isDefault := model == "" || model == "default"
	val := model
	var defEffort string
	if isDefault {
		b.mu.Lock()
		val = b.defaultModel
		defEffort = b.defaultEffort
		b.mu.Unlock()
	}
	if val == "" {
		return
	}
	b.setConfigOption("model", val)
	if isDefault && defEffort != "" {
		b.mu.Lock()
		curEffort := b.currentEffort
		b.mu.Unlock()
		if curEffort != defEffort {
			b.setConfigOption("thought_level", defEffort)
		}
	}
}

func (b *bridge) controlApplyFlagSettings(reqID string, rawSettings json.RawMessage) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(rawSettings, &fields) == nil {
		if rawEffort, hasEffort := fields["effortLevel"]; hasEffort {
			b.applyEffortFlag(rawEffort)
		}
		if rawPerms, ok := fields["permissions"]; ok {
			var p struct {
				Deny []string `json:"deny"`
			}
			if json.Unmarshal(rawPerms, &p) == nil {
				if b.mcp != nil {
					b.mcp.setDeniedTools(extractDeniedPhoneTools(p.Deny))
				}
				b.mu.Lock()
				b.deniedTools = extractDeniedNonPhoneTools(p.Deny)
				b.mu.Unlock()
			}
		}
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
	b.mu.Lock()
	curModel, curEffort := b.currentModel, b.currentEffort
	defModel, defEffort := b.defaultModel, b.defaultEffort
	cat := b.catalog
	b.mu.Unlock()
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
		if name, ok := strings.CutPrefix(strings.TrimSpace(r), "mcp__phone__"); ok && name != "" {
			denied = append(denied, name)
		}
	}
	return denied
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

func (b *bridge) controlInterrupt(reqID string) {
	b.cancelPendingPrompts()
	b.mu.Lock()
	sid := b.sessionID
	b.mu.Unlock()
	if sid != "" {
		_, _ = b.acp.call("session/cancel", map[string]any{"sessionId": sid})
	}
	b.replyControlSuccess(reqID, map[string]any{})
}

func (b *bridge) controlRename(reqID, title string) {
	b.mu.Lock()
	sid := b.sessionID
	b.title = title
	b.mu.Unlock()
	if sid != "" && strings.TrimSpace(title) != "" {
		_ = agystore.Rename(b.agyDir, sid, strings.TrimSpace(title))
	}
	b.replyControlSuccess(reqID, map[string]any{})
}

func (b *bridge) controlEndSession(reqID string) {
	b.closing.Store(true)
	b.cancelPendingPrompts()
	b.cleanupSession(true)
	b.replyControlSuccess(reqID, map[string]any{})
	b.requestExit(0)
}

func (b *bridge) handleUserMessage(uuid string, shouldQuery *bool, rawContent json.RawMessage) {
	acpBlocks, text := parseInboundUserContent(rawContent)
	if shouldQuery != nil && !*shouldQuery {
		if strings.TrimSpace(text) != "" {
			b.mu.Lock()
			b.contextNotes = append(b.contextNotes, text)
			sid := b.sessionID
			b.mu.Unlock()
			b.emit(map[string]any{"type": "system", "subtype": "init", "session_id": sid, "user_message_uuids": []string{uuid}})
			b.emit(map[string]any{"type": "result", "subtype": "success", "session_id": sid, "num_turns": 0, "user_message_uuids": []string{uuid}})
		}
		return
	}
	if strings.TrimSpace(text) == "/clear" && len(acpBlocks) <= 1 {
		b.enqueueClear(uuid)
		return
	}
	b.enqueuePrompt(queuedPrompt{uuid: uuid, blocks: acpBlocks, text: text})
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
	b.turnM.Lock()
	b.queue = append(b.queue, q)
	if b.turnActive {
		b.turnM.Unlock()
		return
	}
	b.turnActive = true
	b.turnM.Unlock()
	go b.drainQueue()
}

func (b *bridge) cancelQueuedMessage(uuid string) {
	if uuid == "" {
		return
	}
	b.turnM.Lock()
	idx := slices.IndexFunc(b.queue, func(q queuedPrompt) bool { return q.uuid == uuid })
	if idx >= 0 {
		b.queue = slices.Delete(b.queue, idx, idx+1)
	}
	b.turnM.Unlock()
	if idx >= 0 {
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "cancelled"})
	}
}

func (b *bridge) enqueueClear(uuid string) {
	b.turnM.Lock()
	dropped := b.queue
	b.queue = []queuedPrompt{{uuid: uuid, clear: true}}
	active := b.turnActive
	if !active {
		b.turnActive = true
	}
	b.turnM.Unlock()

	for _, q := range dropped {
		if !q.clear && q.uuid != "" {
			b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": q.uuid, "state": "cancelled"})
		}
	}
	if !active {
		go b.drainQueue()
		return
	}
	b.cancelPendingPrompts()
	b.mu.Lock()
	sid := b.sessionID
	b.mu.Unlock()
	if sid != "" {
		go func() {
			_, _ = b.acp.call("session/cancel", map[string]any{"sessionId": sid})
		}()
	}
}

func (b *bridge) hasQueuedClear() bool {
	b.turnM.Lock()
	defer b.turnM.Unlock()
	for _, q := range b.queue {
		if q.clear {
			return true
		}
	}
	return false
}

func (b *bridge) drainQueue() {
	for {
		b.turnM.Lock()
		if len(b.queue) == 0 {
			b.turnActive = false
			b.turnM.Unlock()
			return
		}
		q := b.queue[0]
		b.queue = b.queue[1:]
		if q.clear {
			b.turnSeq = 0
			b.turnM.Unlock()
			b.runClear(q.uuid)
			continue
		}
		b.turnSeq++
		seq := b.turnSeq
		b.turnM.Unlock()

		b.runPromptTurn(seq, q)
	}
}

func (b *bridge) runPromptTurn(seq int, q queuedPrompt) {
	start := time.Now()
	if q.uuid != "" {
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": q.uuid, "state": "started"})
	}
	if err := b.ensureSession(); err != nil {
		b.emit(map[string]any{
			"type":     "result",
			"subtype":  "error_during_execution",
			"is_error": true,
			"result":   err.Error(),
		})
		return
	}
	b.mu.Lock()
	b.prompted = true
	sid := b.sessionID
	model := b.currentModel
	notes := b.contextNotes
	b.contextNotes = nil
	sysPrompt := strings.TrimSpace(b.opts.systemPrompt)
	if seq > 1 || b.supportsAppendSystemPrompt {
		sysPrompt = ""
	}
	b.mu.Unlock()

	b.emit(b.withModeFields(map[string]any{
		"type":       "system",
		"subtype":    "init",
		"session_id": sid,
		"model":      model,
	}))

	if b.hasQueuedClear() {
		b.emitPromptResult(sid, acpPromptResult{StopReason: "cancelled"}, time.Since(start).Milliseconds())
		return
	}

	blocks := prependPromptContext(q.blocks, notes, sysPrompt)
	b.savePromptImages(sid, q.blocks)
	ts := newTurnStream(seq)
	b.streamM.Lock()
	b.curStream = ts
	b.streamM.Unlock()

	resRaw, err := b.acp.call("session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    blocks,
	})

	b.streamM.Lock()
	b.closeOpenBlock(ts)
	b.curStream = nil
	b.streamM.Unlock()
	b.cancelPendingPrompts()

	if err != nil {
		b.reconcileActiveTasksAfterTurn("", err)
		b.emit(map[string]any{
			"type":       "result",
			"subtype":    "error_during_execution",
			"is_error":   true,
			"session_id": sid,
			"result":     err.Error(),
		})
		return
	}

	var pr acpPromptResult
	_ = json.Unmarshal(resRaw, &pr)
	if isCompactPrompt(q.text) && pr.StopReason != "cancelled" {
		b.emit(map[string]any{
			"type":       "system",
			"subtype":    "compact_boundary",
			"session_id": sid,
		})
	}
	b.reconcileActiveTasksAfterTurn(pr.StopReason, nil)
	b.emitPromptResult(sid, pr, time.Since(start).Milliseconds())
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

func (b *bridge) emitPromptResult(sid string, pr acpPromptResult, durationMs int64) {
	b.mu.Lock()
	model := cmp.Or(b.currentModel, "agy")
	win := b.windowSize
	var inTok, outTok, cacheRead, cacheWrite int64
	if pr.Usage != nil {
		cacheRead = pr.Usage.CachedReadTokens
		cacheWrite = pr.Usage.CachedWriteTokens
		inTok = max(0, pr.Usage.InputTokens-cacheRead)
		outTok = pr.Usage.OutputTokens + pr.Usage.ThoughtTokens
		b.cumInput += inTok
		b.cumOutput += outTok
		b.cumCacheRead += cacheRead
		b.cumCacheWrite += cacheWrite
	}
	cumIn, cumOut, cumCache, cumWrite := b.cumInput, b.cumOutput, b.cumCacheRead, b.cumCacheWrite
	used := b.contextTokens
	b.mu.Unlock()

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
	b.stopAllActiveTasks()
	b.mu.Lock()
	model := b.currentModel
	effort := b.currentEffort
	mode := b.userMode
	b.contextTokens = 0
	b.cumInput, b.cumOutput, b.cumCacheRead, b.cumCacheWrite = 0, 0, 0, 0
	b.contextNotes = nil
	b.subagentTask = nil
	b.subagentLabels = nil
	b.mu.Unlock()

	b.streamM.Lock()
	b.subTools = nil
	b.streamM.Unlock()

	b.turnM.Lock()
	b.turnSeq = 0
	b.turnM.Unlock()

	b.cleanupSession(true)
	b.mu.Lock()
	b.resumed = false
	b.prompted = false
	b.opts.model = model
	b.opts.effort = effort
	b.userMode = mode
	b.mu.Unlock()
	if uuid != "" {
		b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "started"})
	}
	if err := b.ensureSession(); err != nil {
		b.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": err.Error()})
		return
	}
	b.mu.Lock()
	newID := b.sessionID
	curModel := cmp.Or(b.currentModel, model)
	b.mu.Unlock()
	b.emit(map[string]any{"type": "conversation_reset", "new_conversation_id": newID})
	b.emit(b.withModeFields(map[string]any{"type": "system", "subtype": "init", "session_id": newID, "model": curModel}))
	b.emit(map[string]any{"type": "result", "subtype": "success", "session_id": newID})
}

func (b *bridge) handleBashCommand(uuid, command string) {
	b.mu.Lock()
	b.prompted = true
	b.mu.Unlock()
	b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "started"})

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
	b.emit(map[string]any{
		"type":     "user",
		"isReplay": true,
		"message":  map[string]any{"content": inText},
	})
	outText := "<bash-stdout>" + stdoutBuf.String() + "</bash-stdout><bash-stderr>" + stderrBuf.String() + "</bash-stderr>"
	if exitCode != 0 {
		outText += fmt.Sprintf("<bash-exit-code>%d</bash-exit-code>", exitCode)
	}
	b.emit(map[string]any{
		"type":     "user",
		"isReplay": true,
		"message":  map[string]any{"content": outText},
	})
	b.mu.Lock()
	b.contextNotes = append(b.contextNotes, inText+"\n"+outText)
	b.mu.Unlock()
	b.emit(map[string]any{
		"type":      "result",
		"subtype":   "success",
		"is_error":  false,
		"num_turns": 0,
	})
	b.emit(map[string]any{"type": "command_lifecycle", "command_uuid": uuid, "state": "completed"})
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
		if _, has := m["session_id"]; !has {
			b.mu.Lock()
			sid := b.sessionID
			b.mu.Unlock()
			if sid != "" {
				m["session_id"] = sid
			}
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	b.emitRaw(data)
}

func (b *bridge) emitRaw(data []byte) {
	b.outM.Lock()
	defer b.outM.Unlock()
	_, _ = b.out.Write(data)
	_ = b.out.WriteByte('\n')
	_ = b.out.Flush()
}

func (b *bridge) requestExit(code int) {
	b.exitOnce.Do(func() {
		b.exitCh <- code
	})
}
