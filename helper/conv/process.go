package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/usage"
)

var errClosed = locales.Err("errConvClosed")

// process 是对话背后接着的那个 Claude Code 进程：托管连接，和这条连接上发出、还在等应答的控制请求。
type process struct {
	link    Link
	events  <-chan host.Event
	prefix  string // 请求号的开头：每条连接随机起头再递增，重新接上的进程的输出里可能还有上一条连接的请求的应答
	seq     int
	waiting map[string]func(controlResponse)
	// 已经提示过的插件错误（plugin_errors 每一轮的 init 里都有，同一个进程每条只提示一次）
	pluginErrors map[pluginError]bool
	// SessionStart hook 给的、还没轮到显示的附加上下文；hookHeld：里面有压缩时给的，等压缩标记；
	// hookDue：一轮开头已经到了，等历史载完。见 hookcontext.go
	hookContext []string
	hookHeld    bool
	hookDue     bool
	// unanswered 是问了额度、还在等应答的请求：这条连接结束时各调一次里面的函数（之后到的应答不再读）。
	unanswered map[*func()]struct{}
}

// requestOr 发一个控制请求；应答到之前这条连接就结束的话改调 dropped（dropUnanswered）。Claude Code 取额度要联网，
// 拿到模型清单就结束的临时对话等不到 get_usage 的应答。
func (p *process) requestOr(body any, onResponse func(controlResponse), dropped func()) {
	p.unanswered[&dropped] = struct{}{}
	p.request(body, func(r controlResponse) {
		delete(p.unanswered, &dropped)
		onResponse(r)
	})
}

// dropUnanswered：这条连接到此为止，还在等应答的额度请求各自收尾。
func (p *process) dropUnanswered() {
	for dropped := range p.unanswered {
		delete(p.unanswered, dropped)
		(*dropped)()
	}
}

// controlResponse 是 control_response 里的 response 一项。
type controlResponse struct {
	Subtype   string          `json:"subtype"`
	RequestID string          `json:"request_id"`
	Error     string          `json:"error"`
	Response  json.RawMessage `json:"response"`
	// initialize 的应答：还没答的工具确认与 MCP 表单（接回进程时以它们为准）
	PendingPermissionRequests  []json.RawMessage `json:"pending_permission_requests"`
	PendingElicitationRequests []json.RawMessage `json:"pending_elicitation_requests"`
}

func (r controlResponse) ok() bool { return r.Subtype == "success" }

func newProcess() *process {
	return &process{prefix: "zeta-" + newUUID()[:8] + "-", waiting: map[string]func(controlResponse){}, pluginErrors: map[pluginError]bool{},
		unanswered: map[*func()]struct{}{}}
}

// requestLine 给 body（control_request 的 request 一项）编上号，组成整行；onResponse 不为空时记下等应答。
func (p *process) requestLine(body any, onResponse func(controlResponse)) []byte {
	p.seq++
	id := p.prefix + strconv.Itoa(p.seq)
	if onResponse != nil {
		p.waiting[id] = onResponse
	}
	b, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id, "request": body})
	return b
}

// request 发一个控制请求。
func (p *process) request(body any, onResponse func(controlResponse)) {
	p.link.Send(p.requestLine(body, onResponse))
}

// answer：这一行是等着的某个请求的应答就交给它的回调（只调一次），返回 true。
func (p *process) answer(r controlResponse) bool {
	f, ok := p.waiting[r.RequestID]
	if ok {
		delete(p.waiting, r.RequestID)
		f(r)
	}
	return ok
}

// control 是控制请求的 request 一项：subtype 加上别的字段。
func control(subtype string, fields ...any) map[string]any {
	m := map[string]any{"subtype": subtype}
	for i := 0; i+1 < len(fields); i += 2 {
		m[fields[i].(string)] = fields[i+1]
	}
	return m
}

// initializeRequest 声明后台任务页有逐个停止的按钮（接 stop_task）：声明了，停止一轮（interrupt）只停这一轮，
// 后台子代理接着跑；不声明时 Claude Code 会把后台子代理一起结束。一个进程只认第一次 initialize 里的声明。
func initializeRequest() map[string]any { return control("initialize", "perTaskStopAffordance", true) }

// launchOptions 是现在起进程用的客户端设置。
func (c *Conversation) launchOptions() Options {
	if o, ok := c.options[c.starter]; ok {
		return o
	}
	for client := range c.holders {
		return c.options[client]
	}
	return Options{}
}

// launchArgs 是起进程的参数（harnessdef.Harness.LaunchArgs）。没指定模型时不指定：接着已有会话时照记录用原来的模型；
// 终端里换过模型、之后还没有回答的指定换成的那个。
func (c *Conversation) launchArgs(mode string, o Options) []string {
	model := c.switchedInTerminal
	if c.model != nil {
		model = *c.model
	}
	return c.def().LaunchArgs(harnessdef.Launch{
		Cwd: c.cwd, Title: c.title, Session: c.session, ForkSource: c.forkSource, ForkMessageID: c.forkMessageID(),
		Model: model, Mode: mode, Effort: c.effort, SystemPrompt: o.SystemPrompt + " " + c.launchHint,
		Agent: c.agent, ExtraDirs: c.extraDirs, Sandbox: c.sandbox, AllowAll: c.allow.process,
	})
}

// joinRequests：host.Manager.Start 没起新进程、接上了本包已在跑这个会话的进程时先发的请求：
// 起进程的参数里这个对话自己定的权限模式、模型和思考强度（Antigravity 另有本对话全部放行），在那个进程上照样定下来。
func (c *Conversation) joinRequests(mode string) []map[string]any {
	var out []map[string]any
	if mode != "" {
		out = append(out, control("set_permission_mode", "mode", mode))
	}
	if c.def().Caps().AllowAll {
		out = append(out, control("set_allow_all", "allow_all", c.allow.process))
	}
	if c.model != nil {
		out = append(out, control("set_model", "model", *c.model))
	}
	if c.effort != "" {
		out = append(out, control("apply_flag_settings", "settings", map[string]any{"effortLevel": c.effort}))
	}
	return out
}

// ensureProcess：进程没起来就起一个，权限模式是 mode，Antigravity 的本对话全部放行照用户的开关；起来了就直接用，不切模式。
// 起不来时在列表里说明原因、返回 nil。
func (c *Conversation) ensureProcess(mode string) *process {
	return c.ensureProcessFor(mode, c.allow.user)
}

// ensureProcessFor 同 ensureProcess，本对话全部放行是 allow（后台运行按它自己的定）。
func (c *Conversation) ensureProcessFor(mode string, allow bool) *process {
	if c.proc != nil {
		return c.proc
	}
	c.modes.process = mode
	c.allow.process, c.allow.processUnknown = allow, false
	c.allow.reportedLocked = nil
	o := c.launchOptions()
	env := map[string]string{}
	for k, v := range o.Env {
		env[k] = v
	}
	for k, v := range c.def().LaunchEnv() {
		env[k] = v
	}
	p := newProcess()
	var join [][]byte
	for _, body := range c.joinRequests(mode) {
		join = append(join, p.requestLine(body, nil))
	}
	var onJoinFor func(host.Meta) [][]byte
	if c.effort == "" {
		onJoinFor = func(meta host.Meta) [][]byte {
			if meta.UserEffort == "" {
				return nil
			}
			return [][]byte{p.requestLine(effortSettingsControl(""), nil)}
		}
	}
	link, err := c.deps.Host.Start(host.StartOptions{Key: newUUID(), Cwd: c.cwd, Title: c.title, Harness: c.harness,
		Args: c.launchArgs(mode, o), Env: env, OnJoin: join, OnJoinFor: onJoinFor})
	if err != nil {
		c.r.AddNoticeMsg(startFailedNotice(err, c.cwd, c.def().DisplayName()), true)
		c.changed()
		return nil
	}
	p.link = link
	p.events = link.Events()
	c.proc = p
	c.processStarted(p, c.carriedUsage(), o.CompactPercent)
	return p
}

// carriedUsage 是要起的进程带着的累计用量（usage.Carried）：新对话从零起；续上会话、分支时是 --resume 的那份会话记录里
// 最后一行 cost-state 记的，Claude Code 从它接着累计。找不到、读不了记录时不知道（nil）。
func (c *Conversation) carriedUsage() *usage.Carried {
	resumed := cmp.Or(c.session, c.forkSource) // 同起进程时接着的（harnessdef.Launch 的 Session、ForkSource）
	if resumed == "" {
		return &usage.Carried{}
	}
	if !c.def().Caps().CarriedUsage {
		return nil
	}
	file := c.deps.Store.sessionFile(resumed)
	if file == "" {
		return nil
	}
	carried, err := usage.LastCostState(file)
	if err != nil {
		return nil
	}
	return &carried
}

// onHostEvent 按到达顺序处理托管连接交回的事件（host.Attached、host.Line、host.Exit）。
func (c *Conversation) onHostEvent(p *process, ev host.Event) {
	switch x := ev.(type) {
	case host.Attached:
		c.attached(p, x)
	case host.Line:
		c.receive(p, x.Data)
	case host.Exit:
		c.onExit(p, x)
	}
}

// processStarted：刚起或刚接上的进程，要模型清单、斜杠命令清单，问用量，顺便问订阅额度。控制请求按顺序处理，之后发的都排在它后面。
// carried 是它带着的累计用量，不知道时为 nil。
func (c *Conversation) processStarted(p *process, carried *usage.Carried, compactPercent int) {
	c.stepInjectNonCancellable = false
	c.inited = false
	p.request(initializeRequest(), func(r controlResponse) { c.initialized(r) })
	c.sendPeerDeliveryConfig(p)
	if !c.def().Caps().AutoCompact {
		compactPercent = 0
	}
	c.applyUltracode(p)
	c.applySpeed(p)
	c.usage.ProcessStarted(carried, compactPercent)
	c.queryUsage(p)
	c.autoQueryQuota(p)
	c.swarm.refresh()
	c.agentTree.refreshAsync()
	c.refreshLiveUsage()
	c.changed()
}

// autoQueryQuota：起进程时顺便问一次订阅额度，应答交给工具给的 Harness.Quota 存起来，客户端不用再问。多久问一次由它定；
// 答的是错误（比如这种登录没有额度可查）时不算数。
func (c *Conversation) autoQueryQuota(p *process) {
	q := c.quotaSink()
	if q == nil || !q.ClaimQuery() {
		return
	}
	p.requestOr(usageRequest(), func(r controlResponse) {
		if r.ok() {
			q.Usage(r.Response)
		}
	}, q.QueryDropped)
}

// initializeResponse 是 initialize 应答里用到的部分。
type initializeResponse struct {
	Models                 []json.RawMessage `json:"models"`
	Commands               json.RawMessage   `json:"commands"`
	CurrentModel           string            `json:"current_model"`
	CurrentPermissionMode  string            `json:"current_permission_mode"`
	Capabilities           []string          `json:"capabilities"`
	FastModeState          string            `json:"fast_mode_state"`
	FastModeDisabledReason string            `json:"fast_mode_disabled_reason"`
	// AllowAllLocked 只有 Antigravity 的桥报：设置里已是全部放行，本对话全部放行关不掉
	AllowAllLocked *bool `json:"allow_all_locked"`
}

func (c *Conversation) initialized(r controlResponse) {
	var body initializeResponse
	if json.Unmarshal(r.Response, &body) == nil {
		if body.Models != nil {
			c.models = raw(body.Models)
		}
		if len(body.Commands) > 0 {
			rawList := visibleCommands(body.Commands)
			c.deps.Store.Commands.RememberFor(c.harness, c.cwd, rawList)
			c.setCommands(rawList)
		}
		if body.CurrentModel != "" {
			c.reportedModel = body.CurrentModel
		}
		if body.CurrentPermissionMode != "" {
			c.modes.reportedAtStart(body.CurrentPermissionMode)
		}
		if slices.Contains(body.Capabilities, "step_inject_non_cancellable_v1") {
			c.stepInjectNonCancellable = true
		}
		if body.FastModeState != "" {
			c.fastModeState = body.FastModeState
			c.fastModeDisabledReason = body.FastModeDisabledReason
		}
		c.observeAllowAllLocked(body.AllowAllLocked)
	}
	c.inited = true
	// 接回进程时：还在等的工具确认与 MCP 表单以 Claude Code 报的为准（输出里看不出答没答过）
	if r.PendingPermissionRequests != nil {
		c.reconcilePrompts(prompt.KindPermission, r.PendingPermissionRequests)
	}
	if r.PendingElicitationRequests != nil {
		c.reconcilePrompts(prompt.KindElicitation, r.PendingElicitationRequests)
	}
	c.changed()
}

func (c *Conversation) reconcilePrompts(kind prompt.Kind, lines []json.RawMessage) {
	listed := map[string]bool{}
	var waiting []*prompt.Prompt
	for _, line := range lines {
		if p := prompt.Parse(line); p != nil && p.Kind == kind {
			listed[p.RequestID] = true
			waiting = append(waiting, p)
		}
	}
	kept := c.prompts[:0]
	for _, p := range c.prompts {
		if p.Kind != kind || listed[p.RequestID] {
			kept = append(kept, p)
		}
	}
	c.prompts = kept
	for _, p := range waiting {
		c.enqueuePrompt(p)
	}
}

// queryUsage 问 Claude Code 上下文窗口和实际生效的思考强度。
func (c *Conversation) queryUsage(p *process) {
	p.request(control("get_context_usage"), func(r controlResponse) {
		if c.usage.ContextUsageAnswered(raw(r)) {
			c.changed()
		}
	})
	c.querySettings(p)
}

func (c *Conversation) querySettings(p *process) {
	p.request(control("get_settings"), func(r controlResponse) {
		effortChanged := c.usage.SettingsAnswered(raw(r))
		speedChanged := c.speedAnswered(r)
		if c.ultracodeAnswered(r) || effortChanged || speedChanged {
			c.changed()
		}
	})
}

// 这边不再接着背后的进程，进程照常跑，什么时候结束由看门狗按闲置超时定（Link.Leave）；end 时真结束它（等于终端里 /exit）。
func (c *Conversation) closeProcess(end bool) {
	p := c.proc
	if p == nil {
		return
	}
	c.proc = nil
	c.unopened = nil
	p.dropUnanswered()
	c.abortRewind(errClosed.Msg)
	if end {
		p.link.Stop()
	} else {
		p.link.Leave()
	}
	c.endTurnState()
}

// endTurnState：进程没了，这一轮也就结束了。排队的消息放回输入框，后台任务跟着没了，等着的请求作废。
// 在回答时推 conv.turn finished（interrupted）：中枢照 started、finished 记着在不在回答，少了 finished 它一直当这个对话在忙。
func (c *Conversation) endTurnState() {
	wasBusy := c.busy
	for _, m := range c.queued {
		c.recallOrRequeueOutgoing(m, true)
	}
	c.queued = nil
	c.starting, c.startingBehind = nil, false
	clear(c.recalling)
	c.steeringUUID = ""
	c.busy = false
	c.turnActive = false
	c.backgroundTasks = 0
	c.tasks.ProcessEnded(c.deps.now())
	c.status = locales.Msg{}
	c.requeueHeldPeersOnExit()
	c.prompts = nil
	clear(c.shellCommands)
	clear(c.contextNotes)
	c.shellInput = ""
	c.interruptRequested = false
	c.r.FinishTurnAt(false, c.deps.now())
	c.subagents.processEnded()
	c.taskOutputsProcessEnded()
	c.swarm.processEnded()
	c.agentTree.processEnded()
	c.ultracodeProcessEnded()
	c.refreshLiveUsage()
	c.changed()
	if wasBusy {
		c.turnFinished(outcomeInterrupted)
	}
}

// onExit：托管进程的连接到此为止。
func (c *Conversation) onExit(p *process, e host.Exit) {
	if p != c.proc {
		return
	}
	c.proc = nil
	p.dropUnanswered()
	c.abortRewind(locales.M("rewindProcessExited"))
	// 连接意外断开时进程可能还活着：照样留给看门狗按闲置超时收
	p.link.Leave()
	if e.Reason == host.ReasonReleased || e.Reason == host.ReasonHeldElsewhere {
		c.handedAway(e.Reason == host.ReasonReleased)
		return
	}
	wasBusy, ultracodeOn := c.busy, c.ultracode.on
	c.recallAllUnopened()
	c.endTurnState()
	if e.Code == host.ExitDisconnected && c.session != "" {
		// 进程可能还活着：Ultracode 先照旧显示，清扫时核对（recheckUltracode）
		c.ultracode.on = ultracodeOn
	}
	if wasBusy || e.Code != 0 {
		c.r.AddNoticeMsg(exitNotice(e, c.session == "", c.def().DisplayName()), true)
	}
	c.changed()
}

// exitNotice 是进程意外退出时列表里的那句，tool 是工具的名字（harnessdef.Harness.DisplayName）。
func exitNotice(e host.Exit, fresh bool, tool string) locales.Msg {
	detail := strings.TrimSpace(e.Stderr)
	if n := len([]rune(detail)); n > 600 {
		detail = string([]rune(detail)[n-600:])
	}
	switch {
	case e.Code == 1 && detail == "" && fresh:
		return locales.M("noticeClaudeNotStarted", "tool", tool)
	case e.Code == 143 || e.Code == 137:
		return locales.M("noticeClaudeKilled", "tool", tool)
	case detail != "":
		return locales.M("noticeClaudeExitedDetail", "tool", tool, "code", strconv.Itoa(e.Code), "detail", detail)
	}
	return locales.M("noticeClaudeExited", "tool", tool, "code", strconv.Itoa(e.Code))
}

// startFailedNotice 是进程没起来时列表里的那句：工作目录进不去（host.ErrNoWorkDir，Manager.Start 起 host-run 前查的）时
// 说清是哪个目录、去哪改，别的原因照原样带上。
func startFailedNotice(err error, cwd, tool string) locales.Msg {
	if errors.Is(err, host.ErrNoWorkDir) {
		return locales.M("noticeNoWorkDir", "tool", tool, "cwd", cwd)
	}
	return locales.M("noticeStartFailed", "reason", locales.ErrArg(err))
}

// handedAway：会话到了别处（终端里接回去了，或要起进程时它正被别处占着）。没送到的消息放回输入框，输入栏锁住，
// 等客户端经交接把会话接过来（conv.handoff，见 handOff）。
func (c *Conversation) handedAway(released bool) {
	ultracode := c.ultracode
	c.endTurnState()
	if !released && ultracode.picked != nil {
		// 没起成进程，用户选的还没用上：留着，接管后起进程时下发
		c.ultracode = ultracode
	}
	for _, m := range c.unsent {
		if m.item != nil {
			c.r.Remove(m.item)
		}
		c.recallOrRequeueOutgoing(m, true)
	}
	c.unsent = nil
	c.unopened = nil
	if released {
		c.r.AddNoticeMsg(locales.M("noticeHandedToTerminal"), false)
	}
	c.block(nil)
}
