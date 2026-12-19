package conv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// event 是 Claude Code 输出（stream-json）的一行里对话用到的部分；各类型只用到自己那几项。
type event struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`

	// system init、status 等
	Model             string            `json:"model"`
	AllowAllLocked    *bool             `json:"allowAllLocked"` // 只有 Antigravity 的桥报：设置里已是全部放行，本对话全部放行关不掉
	ConfigPermissions map[string]string `json:"config_permissions"`
	Capabilities      []string          `json:"capabilities"`
	Status            json.RawMessage   `json:"status"`
	Title             string            `json:"title"`
	Attempt           int               `json:"attempt"`
	Commands          json.RawMessage   `json:"commands"`
	Todos             json.RawMessage   `json:"todos"`
	// system init：没加载上的插件
	PluginErrors []pluginError `json:"plugin_errors"`

	// system turn_bound：用户消息归入的原生轮次（Codex 的桥接报）
	TurnID      string `json:"turn_id"`
	CommandUUID string `json:"command_uuid"`

	// stream_event、assistant、user
	Event           *transcript.StreamEvent   `json:"event"`
	Message         *transcript.Message       `json:"message"`
	ParentToolUseID string                    `json:"parent_tool_use_id"`
	ToolUseResult   *transcript.ToolUseResult `json:"tool_use_result"`
	IsReplay        bool                      `json:"isReplay"`

	// system status（压缩结果）
	CompactResult string `json:"compact_result"`
	CompactError  string `json:"compact_error"`

	// system session_writes_lost
	ErrorCode string   `json:"error_code"`
	Lost      []string `json:"lost"`

	// system model_fallback 与 instruction_size_warning
	Trigger       string `json:"trigger"`
	OriginalModel string `json:"original_model"`
	FallbackModel string `json:"fallback_model"`
	Content       string `json:"content"`

	// system api_error
	Error         *apiErrorDetail `json:"error"`
	IsNetworkDown bool            `json:"is_network_down"`
	Connection    *apiErrorConn   `json:"connection"`
	RateLimits    *apiRateLimits  `json:"rate_limits"`

	// system permission_denied
	ToolName     string `json:"tool_name"`
	DenialReason string `json:"denial_reason"`
	ReasonCode   string `json:"reason_code"`

	// system elicitation_complete
	MCPServerName string `json:"mcp_server_name"`

	// system instruction_size_warning
	FilePath string `json:"file_path"`
	Size     int    `json:"size"`
	Limit    int    `json:"limit"`

	// apply_flag_settings（输出方向）
	Settings map[string]json.RawMessage `json:"settings"`

	// result
	IsError       bool              `json:"is_error"`
	Result        json.RawMessage   `json:"result"`
	Errors        []json.RawMessage `json:"errors"`
	FastModeState string            `json:"fast_mode_state"`
	ForkMessageID string            `json:"fork_message_id"`
	// LocalCommand：这一轮是不用模型的本地斜杠命令时是它的名字（如 "effort"）
	LocalCommand string `json:"local_command"`

	// control_request、control_response、permission_denied
	RequestID string           `json:"request_id"`
	Reason    string           `json:"reason"`
	Request   json.RawMessage  `json:"request"`
	Response  *controlResponse `json:"response"`

	// rate_limit_event：订阅额度，原样交给工具给的 Harness.Quota
	RateLimitInfo json.RawMessage `json:"rate_limit_info"`

	// system hook_response：hook 事件名、带触发缘由的名字（SessionStart:compact）和它写到标准输出的原文
	HookEvent string `json:"hook_event"`
	HookName  string `json:"hook_name"`
	Stdout    string `json:"stdout"`

	// system peer_message_hold 与实时用户消息标识
	UUID              string           `json:"uuid"`
	IsCompactSummary  bool             `json:"isCompactSummary"`
	MessageUUID       string           `json:"message_uuid"`
	State             string           `json:"state"`
	HoldID            string           `json:"hold_id"`
	From              string           `json:"from"`
	FromName          string           `json:"from_name"`
	Cause             string           `json:"cause"`
	CanDeliver        bool             `json:"can_deliver"`
	AlwaysScope       string           `json:"always_scope"`
	SessionClass      string           `json:"session_class"`
	VerifiedPID       int              `json:"verified_pid"`
	VerifiedProcStart string           `json:"verified_proc_start"`
	Outcome           string           `json:"outcome"`
	Preview           *peerHoldPreview `json:"preview"`
}

type apiErrorDetail struct {
	Formatted string `json:"formatted"`
	Message   string `json:"message"`
}

type apiErrorConn struct {
	IsSSLError bool `json:"is_ssl_error"`
}

type apiRateLimits struct {
	ResetsAt string `json:"resets_at"`
}

func (c *Conversation) receive(p *process, line []byte) {
	if p != c.proc {
		return
	}
	// 进程有了输出：交给它的消息已经送到了
	if m := c.pendingStart(); m != nil && m.phase == handed {
		m.phase = awaitingStart
	}
	now := c.deps.now()
	if bytes.Contains(line, []byte(`"result"`)) {
		c.usage.SetLiveTurnID(c.latestUserTurnID())
	}
	if c.usage.ObserveAt(line, now) {
		c.changed()
	}
	if c.tasks.Observe(line, now) {
		c.changed()
	}
	lf, _ := host.ParseLifecycleFrame(line)
	var e event
	if json.Unmarshal(line, &e) != nil {
		return
	}
	c.subagents.observe(e, line)
	if c.handle(p, e, lf, line) {
		c.status = locales.Msg{}
		c.lastActivity = now
		c.changed()
	}
}

func (c *Conversation) handle(p *process, e event, lf host.LifecycleFrame, line []byte) bool {
	// 子代理内部的消息不进主列表，只显示发起它的那一步
	fromSubagent := e.ParentToolUseID != ""
	switch e.Type {
	case "system":
		return c.handleSystem(p, e, lf, line)
	case "stream_event":
		if e.Event == nil {
			return false
		}
		if e.Event.Type == "message_start" && e.Event.Message != nil {
			c.replyStarted(e.Event.Message.ID)
		}
		if fromSubagent {
			return false
		}
		if e.Event.Type == "message_start" && e.Event.Message != nil && e.Event.Message.ID != "" {
			c.delegatedMainReplyID = e.Event.Message.ID
		}
		c.delegatedLastErr = ""
		c.observeDelegatedStreamProgress(e.Event)
		c.r.ApplyStream(*e.Event, c.deps.now())
		return true
	case "assistant":
		if e.Message == nil {
			return false
		}
		c.replyStarted(e.Message.ID)
		if fromSubagent {
			return false
		}
		if e.Message.ID != "" {
			c.delegatedMainReplyID = e.Message.ID
		}
		c.delegatedLastErr = ""
		c.observeDelegatedAssistantProgress(e.Message)
		c.r.ApplyAssistantAt(*e.Message, false, c.deps.now())
		c.swarm.observeAssistant(e.Message)
		return true
	case "user":
		return c.handleUser(e, lf, fromSubagent)
	case "command_lifecycle":
		return c.handleLifecycle(lf)
	case "result":
		c.refreshMCP()
		// /effort（含 /effort ultracode on|off）改了思考强度或 Ultracode 也不另发事件，问一次实际生效的
		if e.LocalCommand == "effort" {
			c.querySettings(p)
		}
		return c.handleResult(e, lf)
	case "control_request":
		c.handleControlRequest(e, lf, line)
	case "control_cancel_request":
		// Claude Code 自己撤回的（这一轮被打断、子代理被停）；Antigravity 的桥因用户发了新消息撤回的，留一句提示，不让卡片悄悄消失
		if id := lf.DropsPromptID(); id != "" && c.dropPrompt(id) && lf.CancelReason == CancelReasonNewMessage {
			c.r.AddNoticeMsg(locales.M("noticePromptCancelledByMessage"), false)
			return true
		}
	case "conversation_reset":
		// /clear：Claude Code 换了一个新会话，之前的内容它已经看不到了
		if c.session != "" && c.mgr != nil {
			c.mgr.markSessionReset(c.session)
		}
		c.subagents.sessionCleared(c.session) // 之前的子代理记录在原来的会话目录里
		if lf.SessionID == "" || lf.SessionID == c.session {
			c.clearPeerAlwaysOnReset()
		}
		c.stopLiveUsagePoll()
		for _, it := range c.r.Items {
			it.ForkAnchor = ""
		}
		c.setSession(lf.SessionID)
		if len(c.delegatedPrompts) > 0 {
			c.delegatedPrompts = nil
			c.changedUrgent()
		}
		c.sendPeerDeliveryConfig(p)
		c.hookContextCleared(p)
		c.livePlan = livePlanState{}
		c.title, c.preview = "", ""
		c.awaitingFirst = true
		c.userRenamed = false
		c.autoName = nil
		c.queryUsage(p)
		c.r.AddNoticeMsg(locales.M("noticeContextCleared"), false)
		return true
	case "control_response":
		if e.Response != nil {
			p.answer(*e.Response)
		}
	case "rate_limit_event":
		// 模型请求的响应头里带着 5 小时和每周窗口的数，变了 Claude Code 就发一条（子代理的请求也算）
		if q := c.quotaSink(); q != nil && len(e.RateLimitInfo) > 0 {
			q.RateLimit(e.RateLimitInfo)
		}
	case "apply_flag_settings":
		c.handleApplyFlagSettings(e.Settings)
	}
	return false
}

// handleApplyFlagSettings 同步进程通过斜杠命令（如 /effort、/fast）发回的 flag settings 变更。
func (c *Conversation) handleApplyFlagSettings(settings map[string]json.RawMessage) {
	if len(settings) == 0 {
		return
	}
	changed := false
	if rawEffort, ok := settings["effortLevel"]; ok {
		var lv *string
		if json.Unmarshal(rawEffort, &lv) == nil {
			next := ""
			if lv != nil {
				next = *lv
			}
			if next != c.effort {
				c.effort = next
				c.saveSessionEffort()
				changed = true
			}
		}
	}
	if rawFast, ok := settings["fastMode"]; ok {
		var on *bool
		if json.Unmarshal(rawFast, &on) == nil {
			next := "off"
			if on != nil && *on {
				next = "on"
			}
			if next != c.fastModeState {
				c.fastModeState = next
				changed = true
			}
		}
	}
	if rawUltracode, ok := settings["ultracode"]; ok && c.def().Caps().Ultracode {
		var on bool
		if json.Unmarshal(rawUltracode, &on) == nil && on != c.ultracode.on {
			c.ultracode.on = on
			changed = true
		}
	}
	if changed {
		c.changed()
	}
}

func (c *Conversation) handleSystem(p *process, e event, lf host.LifecycleFrame, line []byte) bool {
	switch e.Subtype {
	case "init":
		c.handleInit(e, lf)
		hooks := c.showHookContext(p)
		return c.noticePluginErrors(p, e.PluginErrors) || hooks
	case "hook_response":
		p.collectHookContext(e)
	case "turn_bound":
		c.bindTurn(e.CommandUUID, e.TurnID)
	case "task_notification":
		if e.ParentToolUseID == "" {
			c.refreshMCP()
		}
	case "background_tasks_changed":
		c.handleBackgroundTasksChanged(lf.TaskCount)
	case "status":
		return c.handleSystemStatus(e, lf)
	case "compact_boundary":
		notice, meta := usage.CompactNoticeAndMeta(line)
		comp := compactionFromMeta(meta, c.turnsSinceLastCompaction(), e.UUID)
		if comp.Anchor != "" {
			comp.HasSummary = true
		}
		c.r.AddCompactionNotice(notice, comp)
		c.hookContextCompacted(p)
		// 压缩后的 post_tokens 不含系统提示和工具，问 Claude Code 要含这些的估算
		c.queryUsage(p)
		return true
	case "session_title_changed":
		if strings.TrimSpace(e.Title) != "" && !c.userRenamed && (!c.def().Caps().ProcessAutoTitle || c.autoTitleEnabled()) {
			c.applyProcessTitle(e.Title)
		}
	case "commands_changed", "commands_updated":
		if len(e.Commands) > 0 {
			rawList := visibleCommands(e.Commands)
			c.deps.Store.Commands.RememberFor(c.harness, c.cwd, rawList)
			c.setCommands(rawList)
			c.changed()
		}
	case "plan_updated":
		if todos, ok := parsePlanTodos(e.Todos); ok {
			if c.setLivePlan(todos) {
				c.lastActivity = c.deps.now()
				c.changed()
			}
		}
	case "api_retry":
		c.status = locales.M("statusRetrying", "attempt", max(e.Attempt, 0))
		c.lastActivity = c.deps.now()
		c.changed()
	case "session_writes_lost":
		c.r.AddNoticeMsg(sessionWritesLostMsg(e), true)
		return true
	case "model_fallback":
		if e.FallbackModel != "" {
			c.reportedModel = e.FallbackModel
		}
		c.addErrorNotice(modelFallbackMsg(e), strings.TrimSpace(e.Content))
		return true
	case "api_error":
		c.status = locales.Msg{}
		c.noteDelegatedProgress()
		msg, raw := apiErrorNotice(e)
		if c.delegatedTaskID != "" {
			c.delegatedLastErr = cmp.Or(strings.TrimSpace(raw), strings.TrimSpace(msg.In("en")))
		}
		c.addErrorNotice(msg, raw)
		return true
	case "permission_denied":
		c.r.AddNoticeMsg(permissionDeniedMsg(e), true)
		return true
	case "elicitation_complete":
		return c.handleElicitationComplete(e, lf)
	case "session_state_changed":
		c.handleSessionStateChanged(lf)
	case "notice":
		c.r.AddNotice(strings.TrimSpace(e.Content), true)
		return true
	case "instruction_size_warning":
		c.addErrorNotice(instructionSizeMsg(e), strings.TrimSpace(e.Content))
		return true
	case "peer_message_hold":
		return c.handlePeerMessageHold(e)
	}
	return false
}

func (c *Conversation) handleBackgroundTasksChanged(n int) {
	// 每次都是完整的清单（不含前台运行的命令），数一下就是还在跑的
	if n == c.backgroundTasks {
		return
	}
	finished := n < c.backgroundTasks
	c.backgroundTasks = n
	if finished {
		c.refreshLiveUsage()
	} else {
		c.syncLiveUsagePoll()
	}
	c.changed()
}

func (c *Conversation) handleSystemStatus(e event, lf host.LifecycleFrame) bool {
	if lf.PermissionMode != "" {
		c.modes.reported(lf.PermissionMode)
	}
	c.observeAllowAllLocked(e.AllowAllLocked)
	if e.ConfigPermissions != nil {
		c.configPermissions = e.ConfigPermissions
	}
	if e.CompactResult == "failed" || strings.TrimSpace(e.CompactError) != "" {
		c.status = locales.Msg{}
		c.addActionError(locales.M("noticeCompactFailed"), e.CompactError)
		return true
	}
	if len(e.Status) > 0 {
		var status *string
		if json.Unmarshal(e.Status, &status) == nil {
			if status != nil && *status == "compacting" {
				c.status = locales.M("statusCompacting")
				c.lastActivity = c.deps.now()
			} else if (status == nil || *status == "") && c.status.Key == "statusCompacting" {
				c.status = locales.Msg{}
			}
		}
	}
	c.changed()
	return false
}

func (c *Conversation) handleElicitationComplete(e event, lf host.LifecycleFrame) bool {
	if id := lf.DropsPromptID(); id != "" {
		c.dropPrompt(id)
	}
	msg := locales.M("noticeMcpAuthDone")
	if srv := strings.TrimSpace(e.MCPServerName); srv != "" {
		msg = locales.M("noticeMcpServerAuthDone", "server", srv)
	}
	c.r.AddNoticeMsg(msg, false)
	return true
}

func (c *Conversation) handleSessionStateChanged(lf host.LifecycleFrame) {
	if lf.StartsTurn(c.onlyContextNotes(lf.UserMessageUUIDs)) {
		c.startTurn()
		return
	}
	if lf.State == "idle" || lf.State == "requires_action" {
		if c.status.Key != "" {
			c.status = locales.Msg{}
		}
		c.changed()
	}
}

// sessionWritesLostMsg 是 session_writes_lost 的提示：原因认得的（写入失败、磁盘满、配额满）按语言说，别的错误码原样；
// 丢了的东西认得的（会话记录、全局配置）按语言说，别的原样。
func sessionWritesLostMsg(e event) locales.Msg {
	var reason any = locales.M("noticeWritesLostFailed")
	switch e.ErrorCode {
	case "ENOSPC":
		reason = locales.M("noticeWritesLostNoSpace")
	case "EDQUOT":
		reason = locales.M("noticeWritesLostQuota")
	default:
		if code := strings.TrimSpace(e.ErrorCode); code != "" {
			reason = code
		}
	}
	var targets []any
	for _, item := range e.Lost {
		switch item {
		case "transcript":
			targets = append(targets, locales.M("noticeWritesLostTranscript"))
		case "global_config":
			targets = append(targets, locales.M("noticeWritesLostGlobalConfig"))
		default:
			if item != "" {
				targets = append(targets, item)
			}
		}
	}
	if len(targets) > 0 {
		return locales.M("noticeWritesLostTargets", "reason", reason, "targets", locales.List(targets...))
	}
	return locales.M("noticeWritesLost", "reason", reason)
}

// addErrorNotice 加一条出错提示：raw（Claude Code 给的原文）非空时原样显示，否则按 m 出字。
func (c *Conversation) addErrorNotice(m locales.Msg, raw string) {
	if raw != "" {
		c.r.AddNotice(raw, true)
		return
	}
	c.r.AddNoticeMsg(m, true)
}

func modelFallbackMsg(e event) locales.Msg {
	var notice locales.Msg
	switch {
	case e.OriginalModel != "" && e.FallbackModel != "":
		notice = locales.M("noticeModelFallback", "from", e.OriginalModel, "to", e.FallbackModel)
	case e.FallbackModel != "":
		notice = locales.M("noticeModelFallbackTo", "to", e.FallbackModel)
	default:
		notice = locales.M("noticeModelFallbackUnknown")
	}
	if trigger := strings.TrimSpace(e.Trigger); trigger != "" {
		return locales.M("noticeModelFallbackTrigger", "notice", notice, "trigger", trigger)
	}
	return notice
}

// apiErrorNotice 是 api_error 的提示：只有 Claude Code 给的报错原文时原样显示（返回原文，这时不用前一个返回值）；
// 有网络、证书、限流线索时按语言说，原文放在后面。
func apiErrorNotice(e event) (locales.Msg, string) {
	var detail string
	if e.Error != nil {
		detail = strings.TrimSpace(e.Error.Formatted)
		if detail == "" {
			detail = strings.TrimSpace(e.Error.Message)
		}
	}
	var hints []any
	if e.IsNetworkDown {
		hints = append(hints, locales.M("noticeApiErrorNetworkDown"))
	}
	if e.Connection != nil && e.Connection.IsSSLError {
		hints = append(hints, locales.M("noticeApiErrorSSL"))
	}
	if e.RateLimits != nil && strings.TrimSpace(e.RateLimits.ResetsAt) != "" {
		hints = append(hints, locales.M("noticeApiErrorRateLimited", "resetsAt", strings.TrimSpace(e.RateLimits.ResetsAt)))
	}
	switch {
	case detail != "" && len(hints) > 0:
		return locales.M("noticeApiErrorHintsDetail", "hints", locales.List(hints...), "detail", detail), ""
	case detail != "":
		return locales.Msg{}, detail
	case len(hints) > 0:
		return locales.M("noticeApiErrorHints", "hints", locales.List(hints...)), ""
	default:
		return locales.M("noticeApiError"), ""
	}
}

func permissionDeniedMsg(e event) locales.Msg {
	reason := strings.TrimSpace(e.DenialReason)
	if reason == "" {
		reason = strings.TrimSpace(e.Reason)
	}
	if reason == "" {
		reason = strings.TrimSpace(e.ReasonCode)
	}
	tool := strings.TrimSpace(e.ToolName)
	switch {
	case tool != "" && reason != "":
		return locales.M("noticeToolDeniedReason", "tool", tool, "reason", reason)
	case tool != "":
		return locales.M("noticeToolDenied", "tool", tool)
	case reason != "":
		return locales.M("noticeToolCallDeniedReason", "reason", reason)
	default:
		return locales.M("noticeToolCallDenied")
	}
}

func instructionSizeMsg(e event) locales.Msg {
	file := strings.TrimSpace(e.FilePath)
	switch {
	case file != "" && e.Size > 0 && e.Limit > 0:
		return locales.M("noticeInstructionTooLargeSize", "file", file, "size", strconv.Itoa(e.Size), "limit", strconv.Itoa(e.Limit))
	case file != "":
		return locales.M("noticeInstructionTooLargeFile", "file", file)
	default:
		return locales.M("noticeInstructionTooLarge")
	}
}

func (c *Conversation) handleInit(e event, lf host.LifecycleFrame) {
	c.setSession(lf.SessionID)
	// 实际在用的模型：没指定时（接着旧会话）是 Claude Code 照会话记录恢复的那个
	if e.Model != "" {
		c.reportedModel = e.Model
	}
	// 起进程时没指定模式才要 init 报的；之后的变化看 status
	if lf.PermissionMode != "" {
		c.modes.reportedAtStart(lf.PermissionMode)
	}
	c.observeAllowAllLocked(e.AllowAllLocked)
	if e.ConfigPermissions != nil {
		c.configPermissions = e.ConfigPermissions
	}
	if e.Capabilities != nil {
		if c.proc != nil {
			c.proc.subagentControl = slices.Contains(e.Capabilities, sessionproto.SubagentControlCapability)
		}
		c.stepInjectNonCancellable = slices.Contains(e.Capabilities, "step_inject_non_cancellable_v1")
	}
	c.inited = true
	// 每一轮开头都有 init。闲着时来的是 Claude Code 自己起的一轮：后台任务跑完（或后台子代理交回结果）后
	// 它会接着处理，这一轮没有 Zeta 发的消息，也没有 command_lifecycle，同样以 result 结束。
	// 交回去只进上下文的 ! 命令那一行也有一个 init（带它的 uuid），它不算一轮
	if lf.StartsTurn(c.onlyContextNotes(lf.UserMessageUUIDs)) {
		c.startTurn()
		// 自己那一轮的 init 在 started 之后，仍在等开始回执的消息排在这一轮后面。
		if m := c.pendingStart(); m != nil && !slices.Contains(lf.UserMessageUUIDs, m.sendUUID()) {
			m.phase = behindTurn
		}
	}
	c.changed()
}

func (c *Conversation) handleUser(e event, lf host.LifecycleFrame, fromSubagent bool) bool {
	if e.Message == nil {
		return false
	}
	c.dropAnsweredPrompts(lf.ToolResultIDs)
	if fromSubagent {
		return false
	}
	if e.IsCompactSummary {
		if summary := strings.TrimSpace(e.Message.Content.Flatten()); summary != "" {
			for i := len(c.r.Items) - 1; i >= 0; i-- {
				it := c.r.Items[i]
				if it.Kind == transcript.KindUser {
					break
				}
				if it.Kind == transcript.KindNotice && it.Compaction != nil && it.Compaction.Summary == "" {
					clipped, trunc := fsutil.ClipBytesUTF8(summary, noticeDetailMaxBytes)
					return it.SetCompactionSummary(clipped, e.UUID, trunc)
				}
			}
		}
		return false
	}
	if e.Subtype == "async_question_reply" && c.harness == sessionproto.HarnessCodex && e.Message.Content.Text != "" {
		c.r.AddUser(e.Message.Content.Text, nil, nil, e.UUID)
		return true
	}
	if c.handleLivePeerUser(e) {
		return true
	}
	// Zeta 不让进程回放普通用户消息，回放出来的只有 ! 命令和它的输出
	if e.IsReplay {
		if e.Message.Content.Blocks != nil || !c.r.ApplyShellAt(e.Message.Content.Text, c.deps.now()) {
			return false
		}
		c.shellIntoContext(e.Message.Content.Text)
		return true
	}
	c.observeDelegatedUserProgress(e.Message)
	opts := transcript.UserOptions{Result: e.ToolUseResult, At: c.deps.now()}
	if hasImageRef(e.Message) {
		// 工具结果里写入磁盘的图只带位置时（Antigravity 的桥给的 agy-media:），同会话记录里读出来的一样按这份记录去取
		opts.SessionFile = c.deps.Store.sessionFile(c.session)
	}
	c.r.ApplyUser(*e.Message, false, opts)
	c.swarm.observeUser(e.Message)
	return true
}

func hasImageRef(m *transcript.Message) bool {
	for _, b := range m.Content.Blocks {
		for _, inner := range b.Content.Blocks {
			if inner.Type == "image" && inner.Ref != "" {
				return true
			}
		}
	}
	return false
}

func (c *Conversation) handleLifecycle(lf host.LifecycleFrame) bool {
	id := lf.CommandUUID
	pending := c.pendingStart()
	if id == "" || c.contextNotes[id] {
		return false
	}
	if c.shellCommands[id] {
		if lf.State == "completed" || lf.State == "cancelled" {
			delete(c.shellCommands, id)
			if c.interruptRequested && len(c.queued) > 0 {
				c.endWithdrawn(false)
			} else {
				c.finishShell()
			}
			return true
		}
		return false
	}
	switch {
	case lf.StartsTurn(false):
		c.startTurn()
		if pending != nil && pending.matchesStartUUID(id) {
			c.markStarted(pending)
		}
		i := slices.IndexFunc(c.queued, func(m *outgoing) bool { return m.matchesStartUUID(id) })
		if i < 0 {
			return false
		}
		m := c.queued[i]
		c.queued = slices.Delete(c.queued, i, i+1)
		c.clearSteeringIfDone(m.uuid)
		m.item = c.addUserItem(m)
		if c.session == "" {
			m.phase = started
			c.inFlight = append(c.inFlight, m)
		}
		return true
	case lf.State == "cancelled" && pending != nil && pending.sendUUID() == id:
		c.withdrawStarting(pending)
		return true
	case lf.State == "cancelled":
		i := slices.IndexFunc(c.queued, func(m *outgoing) bool { return m.sendUUID() == id })
		if i < 0 {
			return false
		}
		m := c.queued[i]
		c.queued = slices.Delete(c.queued, i, i+1)
		if m.phase == recalling || m.asyncAnswer {
			c.recalled = merge(c.recalled, m)
		}
		c.clearSteeringIfDone(m.uuid)
		c.endWithdrawn(false)
		c.changed()
	}
	return false
}

// withdrawStarting：开一轮的那条还没开始就被撤回了（停止和它一起被 Claude Code 读到）。这一轮不会有 result，
// 消息移出列表放回输入框，后面排着的也处理完就结束。
func (c *Conversation) withdrawStarting(m *outgoing) {
	c.inFlight = slices.DeleteFunc(c.inFlight, func(u *outgoing) bool { return u == m })
	if m.item != nil {
		c.r.Remove(m.item)
		later := c.recalled // 排在后面的可能先撤回了，这条发得早，放在它们前面
		c.recalled = nil
		c.recallOrRequeueOutgoing(m, false)
		if later != nil {
			c.recalled = merge(c.recalled, later)
		}
	}
	if m.phase == behindTurn {
		return // 在跑的是 Claude Code 自己起的一轮，等它的 result
	}
	c.status = locales.Msg{}
	c.turnActive = false
	c.endWithdrawn(true)
}

// endWithdrawn：一轮没有开始就撤回了，不会有 result，收尾在这里做。已交出去的还在排队时等它自己的 started 或 cancelled；
// 只剩暂扣的时，停止就一并放回输入框、按停止结束，插话就接着发。turn：撤回的是开一轮的那条（客户端已经收到这一轮开始），
// 为假且没点停止时只是撤掉了排队的，不说「已停止」。
func (c *Conversation) endWithdrawn(turn bool) {
	if c.turnActive || len(c.shellCommands) > 0 || !c.busy || slices.ContainsFunc(c.queued, func(m *outgoing) bool { return m.phase != held }) {
		return
	}
	if !turn && !c.interruptRequested || len(c.queued) > 0 && (!c.interruptRequested || c.steeringUUID != "") {
		c.finishShell()
		return
	}
	for _, m := range c.queued {
		c.recallOrRequeueOutgoing(m, false)
	}
	c.queued = nil
	c.interruptRequested = false
	c.steeringUUID = ""
	c.r.FinishTurnAt(false, c.deps.now())
	c.endTurn(outcomeStopped)
}

func (c *Conversation) clearSteeringIfDone(id string) {
	if len(c.queued) == 0 {
		c.steeringUUID = ""
		return
	}
	if id == c.steeringUUID {
		if c.interruptRequested {
			c.steeringUUID = c.queued[0].uuid
		} else {
			c.steeringUUID = ""
		}
	}
}

// shellIntoContext 把 ! 命令的两行交回给进程（Claude Code、Antigravity、Codex 统一）：命令那行 shouldQuery 为假，
// 只进上下文、不算一轮；输出那行是普通用户消息，模型照它回一轮。
// stream-json 的 bash_command 自己不进上下文也不请求模型（helper/tests/contract/interaction 的 TestShellCommand 固定）。
func (c *Conversation) shellIntoContext(text string) {
	if strings.HasPrefix(strings.TrimSpace(text), "<bash-input>") {
		c.shellInput = text
		return
	}
	input := c.shellInput
	c.shellInput = ""
	if input == "" {
		return
	}
	id := newUUID()
	c.contextNotes[id] = true
	m := userMessage(id, input)
	m["shouldQuery"] = false
	b, _ := json.Marshal(m)
	c.proc.link.Send(b)
	if c.interruptRequested {
		outID := newUUID()
		c.contextNotes[outID] = true
		outMsg := userMessage(outID, text)
		outMsg["shouldQuery"] = false
		ob, _ := json.Marshal(outMsg)
		c.proc.link.Send(ob)
		return
	}
	c.proc.link.Send(userLine(newUUID(), text))
}

// onlyContextNotes：这个 init 或 result 是不是只为交回去进上下文的 ! 命令那一行出的。和别的消息并成一轮的不算。
func (c *Conversation) onlyContextNotes(ids []string) bool {
	return len(ids) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return !c.contextNotes[id] })
}

// finishShell：! 命令做完了。它没有 result，做完且没有排队或进行中的模型轮时结束忙态；若有暂扣排队消息则立即启动下一轮。
func (c *Conversation) finishShell() {
	if c.turnActive {
		return
	}
	if len(c.queued) > 0 {
		if c.queued[0].phase == held {
			if c.interruptRequested && c.steeringUUID != "" {
				c.r.AddNoticeMsg(locales.M("noticeSteered"), false)
			}
			c.interruptRequested = false
			c.steeringUUID = ""
			c.startNextQueuedTurn()
		}
		return
	}
	c.busy = false
	c.interruptRequested = false
	c.steeringUUID = ""
	c.usage.FinishLiveTurn()
	c.r.FinishTurnAt(false, c.deps.now())
	c.changed()
}

// handleResult：一轮结束。收尾这一轮的列表，说明停止或出错；还有排队的消息时 Claude Code 会接着另起一轮。
func (c *Conversation) handleResult(e event, lf host.LifecycleFrame) bool {
	if e.FastModeState != "" {
		c.fastModeState = e.FastModeState
	}
	notes := c.onlyContextNotes(lf.UserMessageUUIDs)
	for _, id := range lf.UserMessageUUIDs {
		delete(c.contextNotes, id)
	}
	if !lf.EndsTurn(notes) {
		return false
	}
	c.usage.FinishLiveTurn()
	if m := c.pendingStart(); m != nil {
		if m.phase == behindTurn {
			m.phase = awaitingStart
		} else {
			c.markStarted(m)
		}
	}
	c.dropMainPrompts()
	c.r.FinishTurnAt(false, c.deps.now())
	failed := e.IsError || e.Subtype != "success"
	switch {
	case c.interruptRequested && c.steeringUUID != "":
		c.r.AddNoticeMsg(locales.M("noticeSteered"), false)
		c.consumeUnopened(false)
	case c.interruptRequested:
		c.r.AddNoticeMsg(locales.M("noticeStopped"), false)
		c.consumeUnopened(false)
	case failed:
		c.addFailure(e)
		c.consumeUnopened(true)
	default:
		c.consumeUnopened(false)
	}
	stopped := c.interruptRequested
	steered := c.interruptRequested && c.steeringUUID != ""
	c.interruptRequested = false
	c.steeringUUID = ""
	if stopped && !steered && len(c.queued) > 0 {
		// 停止当前轮时，尚未收到 cancelled 回执的残留排队消息一并退回输入框（跨对话消息不并入人类草稿）
		for _, m := range c.queued {
			c.recallOrRequeueOutgoing(m, false)
		}
		c.queued = nil
	}
	if e.ForkMessageID != "" && (!failed || stopped) {
		c.setLastUserForkAnchor(e.ForkMessageID)
	}
	// 插话会并进同一轮、只出一个 result，所以不按发出的条数算
	if len(c.queued) == 0 {
		switch {
		case stopped:
			c.endTurn(outcomeStopped)
		case failed:
			c.endTurn(outcomeFailed)
		default:
			c.endTurn(outcomeDone)
		}
	} else if c.queued[0].phase == held {
		c.startNextQueuedTurn()
	}
	c.swarm.refresh()
	c.agentTree.refreshAsync()
	c.refreshLiveUsage()
	return true
}

func (c *Conversation) lastUserItem() *transcript.Item {
	for i := len(c.r.Items) - 1; i >= 0; i-- {
		if isUser(c.r.Items[i]) {
			return c.r.Items[i]
		}
	}
	return nil
}

func (c *Conversation) setLastUserForkAnchor(anchor string) {
	if it := c.lastUserItem(); it != nil {
		it.ForkAnchor = anchor
	}
}

func (c *Conversation) consumeUnopened(recall bool) {
	if c.session != "" || len(c.inFlight) == 0 || c.inFlight[0].phase != started {
		return
	}
	m := c.inFlight[0]
	c.inFlight = c.inFlight[1:]
	if !recall {
		return
	}
	if m.item != nil {
		c.r.Remove(m.item)
	}
	c.recalled = merge(c.recalled, m)
}

func (c *Conversation) recallAllUnopened() {
	if c.session != "" || len(c.inFlight) == 0 {
		c.inFlight = nil
		return
	}
	for _, m := range c.inFlight {
		if m.item != nil {
			c.r.Remove(m.item)
			c.recallOrRequeueOutgoing(m, true)
		}
	}
	c.inFlight = nil
}

// addFailure 加一轮出错结束时的提示：result 的文字，没有就把 errors 连起来（都是 Claude Code 的原文），都没有就报 subtype。
func (c *Conversation) addFailure(e event) {
	raw := failureText(e)
	m := locales.M("noticeTurnAbnormal", "subtype", e.Subtype)
	if c.delegatedTaskID != "" {
		if ft := strings.TrimSpace(raw); ft != "" {
			c.delegatedLastErr = ft
		} else if c.delegatedLastErr == "" {
			c.delegatedLastErr = strings.TrimSpace(m.In("en"))
		}
	}
	c.addErrorNotice(m, raw)
}

// failureText 是一轮出错结束时 Claude Code 给的原文：result 的文字，没有就把 errors 连起来；都没有时为空。
func failureText(e event) string {
	var text string
	if json.Unmarshal(e.Result, &text) == nil && strings.TrimSpace(text) != "" {
		return text
	}
	var parts []string
	for _, raw := range e.Errors {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			parts = append(parts, s)
		}
	}
	if joined := strings.Join(parts, "\n"); strings.TrimSpace(joined) != "" {
		return joined
	}
	return ""
}

const (
	outcomeDone        = sessionproto.TurnOutcomeDone
	outcomeStopped     = sessionproto.TurnOutcomeStopped
	outcomeFailed      = sessionproto.TurnOutcomeFailed
	outcomeInterrupted = sessionproto.TurnOutcomeInterrupted
)

type turnMsg struct {
	Type    string `json:"type"`
	Conv    string `json:"conv"`
	Phase   string `json:"phase"`
	Outcome string `json:"outcome,omitempty"`
	// Text 是结局那一句的源语言；Code 是它的种类码，客户端按自己的语言出字
	Text string `json:"text,omitempty"`
	Code string `json:"code,omitempty"`
	// Preview 是本轮回答（或失败提示）的纯文本开头预览，用于完成通知正文
	Preview string `json:"preview,omitempty"`
	// Answer 是本轮最终回答正文，供息屏静默未拉取 conv.items 的客户端朗读或后台消费
	Answer string `json:"answer,omitempty"`
}

func (c *Conversation) startTurn() {
	c.turnActive = true
	c.turnStartedAt = c.deps.now()
	c.delegatedLastErr = ""
	if !c.def().Caps().ExternalTiming {
		c.usage.MarkRequestStart(c.turnStartedAt)
	}
	c.setBusy()
}

func (c *Conversation) setBusy() {
	if c.busy {
		return
	}
	c.busy = true
	c.turnOutcome = ""
	c.turnPreview = ""
	c.lastActivity = c.deps.now()
	c.turnStartedAt = c.lastActivity
	// 协同工作板闲着时磁盘轮询排的是空闲间隔，协调者开始回答就换回平时的间隔，不等那一次到点
	c.swarm.syncPoll()
	c.agentTree.syncPoll()
	c.syncLiveUsagePoll()
	c.flush()
	for client, name := range c.holders {
		if c.isClientSilent(client) {
			continue
		}
		c.send(client, &turnMsg{Type: "conv.turn", Conv: name, Phase: "started"})
	}
}

func (c *Conversation) endTurn(outcome string) {
	c.turnActive = false
	c.busy = false
	c.usage.FinishLiveTurn()
	if outcome == outcomeDone {
		c.requestTitle()
	}
	c.turnFinished(outcome)
}

func (c *Conversation) latestUserTurnID() string {
	if it := c.lastUserItem(); it != nil {
		return cmp.Or(it.TurnID, it.ID)
	}
	return ""
}

// bindTurn 把工具的原生轮次编号 turnID 记到用户消息 uuid 上，按轮统计的用量靠它对上。列表里找不到这个 uuid
// （打断重发换过、或 ! 命令交回去的输出）时，记到最后一条还没归轮的。同一轮中途追加了消息时只留在后一条上，与用量显示的位置一致。
func (c *Conversation) bindTurn(uuid, turnID string) {
	if turnID == "" {
		return
	}
	var target *transcript.Item
	for _, it := range c.r.Items {
		if uuid != "" && isUser(it) && it.UUID == uuid {
			target = it
		}
	}
	if target == nil {
		last := c.lastUserItem()
		if last == nil || last.TurnID != "" {
			return
		}
		target = last
	}
	for _, it := range c.r.Items {
		if it != target && isUser(it) && it.TurnID == turnID {
			it.SetTurnID("")
		}
	}
	target.SetTurnID(turnID)
	c.changed()
}

func (c *Conversation) hasSilentHolder() bool {
	for client := range c.holders {
		if c.options[client].Silent {
			return true
		}
	}
	return false
}

func (c *Conversation) turnFinished(outcome string) {
	c.syncRichItems()
	c.turnEnd = c.deps.now()
	c.turnOutcome = outcome
	c.turnPreview = turnPreviewOf(c.r.Items, outcome, c.cwd, c.deps.Store.Home)
	var answer string
	if c.hasSilentHolder() {
		answer = turnAnswerOf(c.r.Items, outcome)
	}
	c.urgentFlush = true
	c.flushSynced()
	said := sessionproto.TurnOutcomeMsg(outcome)
	for client, name := range c.holders {
		msg := &turnMsg{
			Type:    "conv.turn",
			Conv:    name,
			Phase:   "finished",
			Outcome: outcome,
			Text:    said.String(),
			Code:    said.Key,
			Preview: c.turnPreview,
		}
		if c.options[client].Silent {
			msg.Answer = answer
		}
		c.send(client, msg)
	}
	if c.delegatedTaskID != "" && !c.exitingProcess && c.mgr != nil {
		round, gen := c.currentDelegatedRound()
		lastErr := c.delegatedLastErr
		c.delegatedLastErr = ""
		var text string
		if outcome == outcomeFailed {
			text = cmp.Or(lastErr, strings.TrimSpace(c.turnPreview), c.delegatedLastAnswerText())
		} else {
			text = c.delegatedLastAnswerText()
		}
		c.mgr.onDelegatedChildTurnFinished(c, c.delegatedTaskID, round, gen, outcome, text, c.usageView().Total.Total())
	}
}

func lastTurnAnswerItem(items []*transcript.Item, outcome string) *transcript.Item {
	if outcome == outcomeStopped || outcome == outcomeInterrupted || outcome == outcomeFailed {
		return nil
	}
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Kind == transcript.KindUser {
			return nil
		}
		if it.Kind == transcript.KindAnswer && (strings.TrimSpace(it.Text) != "" || strings.TrimSpace(it.DisplayText()) != "") {
			return it
		}
	}
	return nil
}

func turnAnswerOf(items []*transcript.Item, outcome string) string {
	it := lastTurnAnswerItem(items, outcome)
	if it == nil {
		return ""
	}
	return strings.TrimSpace(it.DisplayText())
}

// turnPreviewOf 从本轮（最后一条用户消息之后）提取适合通知展示的纯文本预览；
// 用户叫停或进程中断返回空串，避免把上一轮或半截输出当成新回答展示。
func turnPreviewOf(items []*transcript.Item, outcome, cwd, home string) string {
	if outcome == outcomeStopped || outcome == outcomeInterrupted {
		return ""
	}
	if outcome == outcomeFailed {
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			switch {
			case it.Kind == transcript.KindUser:
				return ""
			case it.Kind == transcript.KindAnswer && (strings.TrimSpace(it.Text) != "" || strings.TrimSpace(it.DisplayText()) != ""):
				return ""
			case it.Kind == transcript.KindNotice && it.Error:
				if src := noticePreviewSource(it); src != "" {
					return sessionproto.TurnPreviewText(src, sessionproto.MaxTurnPreviewRunes)
				}
			}
		}
		return ""
	}
	it := lastTurnAnswerItem(items, outcome)
	if it == nil {
		return ""
	}
	return sessionproto.TurnPreviewText(answerPreviewSource(it, cwd, home), sessionproto.MaxTurnPreviewRunes)
}

// answerPreviewSource 取回答条目适合通知预览的正文：已定稿的 RenderedText/AnswerImages 直接复用；
// 异步 stat 尚未落盘时做纯内存无 I/O 归一，分别补齐未剥离的 Markdown 图片与未改写的 conversation:// 链接。
func answerPreviewSource(it *transcript.Item, cwd, home string) string {
	base := it.DisplayText()
	if it.AnswerImages == nil {
		if parsed := sessionproto.SplitMarkdownImages(base, cwd, home); parsed != nil {
			base = parsed.Text
		}
	}
	if it.RenderedText == "" {
		base, _ = sessionproto.RewriteConversationLinks(base, func(string) bool { return true })
	}
	return base
}

func noticePreviewSource(it *transcript.Item) string {
	if s := strings.TrimSpace(it.Text); s != "" {
		return s
	}
	if it.Code != "" {
		return strings.TrimSpace(locales.Msg{Key: it.Code, Args: it.Args}.String())
	}
	return ""
}

func (c *Conversation) replyStarted(id string) {
	if id == "" || id == c.lastReply {
		return
	}
	c.lastReply = id
}

// setSession：Claude Code 报了会话号（新对话第一次、/clear 换了新会话）。核心按会话号找对话的地方跟着换。
func (c *Conversation) setSession(id string) {
	if id == "" || id == c.session {
		return
	}
	before := c.session
	c.session = id
	if before != "" {
		c.allowPeerAlways = false
		if err := c.deps.Store.PeerLedger.ClearAlwaysDeliver(before); err != nil {
			c.surfaceLedgerError(err)
		}
	}
	c.inFlight = slices.DeleteFunc(c.inFlight, func(m *outgoing) bool { return m.phase == started })
	if c.effort != "" {
		c.saveSessionEffort()
	}
	if c.mgr != nil {
		c.mgr.sessionChanged(c, before, id)
	}
	c.stopLiveUsagePoll()
	c.swarm.refresh()
	c.agentTree.sessionChanged()
	c.refreshLiveUsage()
	c.changed()
}

func (c *Conversation) handleControlRequest(_ event, lf host.LifecycleFrame, line []byte) {
	if lf.IsPromptRequest() {
		if p := prompt.Parse(line); p != nil {
			c.enqueuePrompt(p)
		}
	}
}

// controlSuccess 是答 Claude Code 发来的控制请求的那一行。
func controlSuccess(requestID string, response any) []byte {
	b, _ := json.Marshal(map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": requestID, "response": response}})
	return b
}

// attached：接上托管进程了（连接上的第一个事件，输出行都在它后面）。接上的进程之前已有输出时（接上本包已在跑的进程、
// 重新打开对话接回后台进程），用量基线是它输出日志里接上那一行之前最后一个 result 的累计；接上的是已在跑的进程、
// 它却还一轮没跑完时，起进程前读的基线不是它的，算不知道。
func (c *Conversation) attached(p *process, a host.Attached) {
	if p != c.proc {
		return
	}
	if a.From > 1 && c.deps.Host.OutputPath != nil {
		carried, ok, err := usage.LastResultBefore(c.deps.Host.OutputPath(a.Key), a.From)
		if err == nil && ok {
			c.usage.Rebase(&carried)
			return
		}
	}
	if a.Joined {
		c.usage.Rebase(nil)
	}
}

// pluginError 是 init 的 plugin_errors 里的一项（type、path 不用）。
type pluginError struct {
	Plugin  string `json:"plugin"`
	Message string `json:"message"`
}

func (c *Conversation) noticePluginErrors(p *process, errs []pluginError) bool {
	added := false
	for _, e := range errs {
		if p.pluginErrors[e] {
			continue
		}
		p.pluginErrors[e] = true
		c.r.AddNoticeMsg(locales.M("noticePluginError", "plugin", e.Plugin, "message", e.Message), true)
		added = true
	}
	return added
}
