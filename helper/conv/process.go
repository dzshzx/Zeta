package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

var errClosed = locales.Err("errConvClosed")

// process 是对话背后接着的那个托管 CLI 桥接进程：托管连接，以及这条连接上发出、还在等应答的 bridgeproto v2 控制请求。
type process struct {
	harness         string
	subagentControl bool
	link            Link
	events          <-chan host.Event
	prefix          string
	seq             int
	waiting         map[string]func(bridgeproto.ControlResponseBody)
	pendingAcks     map[uint64]func(error)
	// SessionStart hook 给的、还没轮到显示的附加上下文；hookHeld：里面有压缩时给的，等压缩标记；
	// hookDue：一轮开头已经到了，等历史载完。见 hookcontext.go
	hookContext []string
	hookHeld    bool
	hookDue     bool
	unanswered  map[*func()]struct{}
}

// requestOr 发一个控制请求；应答到之前这条连接就结束的话改调 dropped（dropUnanswered）。
func (p *process) requestOr(req bridgeproto.ControlRequestBody, onResponse func(bridgeproto.ControlResponseBody), dropped func()) {
	p.unanswered[&dropped] = struct{}{}
	p.request(req, func(r bridgeproto.ControlResponseBody) {
		delete(p.unanswered, &dropped)
		onResponse(r)
	})
}

func (p *process) dropUnanswered() {
	for dropped := range p.unanswered {
		delete(p.unanswered, dropped)
		(*dropped)()
	}
}

func newProcess(harness string) *process {
	return &process{
		harness:     harness,
		prefix:      "zeta-" + newUUID()[:8] + "-",
		waiting:     map[string]func(bridgeproto.ControlResponseBody){},
		pendingAcks: map[uint64]func(error){},
		unanswered:  map[*func()]struct{}{},
	}
}

func (p *process) sendTracked(line []byte, onAck func(error)) error {
	seq, err := p.link.SendTracked(line)
	if err != nil {
		return err
	}
	if onAck != nil && seq > 0 {
		p.pendingAcks[seq] = onAck
	}
	return nil
}

func (p *process) resolveAck(seq uint64, errStr string) {
	fn, ok := p.pendingAcks[seq]
	if !ok {
		return
	}
	delete(p.pendingAcks, seq)
	if errStr != "" {
		fn(errors.New(errStr))
		return
	}
	fn(nil)
}

func (p *process) failUnacked(err error) {
	for seq, fn := range p.pendingAcks {
		delete(p.pendingAcks, seq)
		fn(err)
	}
}

// requestLine 给 req 编上号并编码为 bridgeproto v2 入站帧；onResponse 不为空时记下等应答。
func (p *process) requestLine(req bridgeproto.ControlRequestBody, onResponse func(bridgeproto.ControlResponseBody)) []byte {
	p.seq++
	id := p.prefix + strconv.Itoa(p.seq)
	req.RequestID = id
	if onResponse != nil {
		p.waiting[id] = onResponse
	}
	return encodeBusIn(p.harness, req)
}

func (p *process) request(req bridgeproto.ControlRequestBody, onResponse func(bridgeproto.ControlResponseBody)) {
	_ = p.link.Send(p.requestLine(req, onResponse))
}

func (p *process) answer(r bridgeproto.ControlResponseBody) bool {
	f, ok := p.waiting[r.RequestID]
	if ok {
		delete(p.waiting, r.RequestID)
		f(r)
	}
	return ok
}

func initializeRequest() bridgeproto.ControlRequestBody {
	return bridgeproto.ControlRequestBody{Action: bridgeproto.ControlInitialize}
}

func (c *Conversation) launchOptions() Options {
	if o, ok := c.options[c.starter]; ok {
		return o
	}
	for client := range c.holders {
		return c.options[client]
	}
	return Options{}
}

func (c *Conversation) launchArgs(mode string, o Options) []string {
	model := ""
	if c.model != nil {
		model = *c.model
	}
	effort := c.effort
	if c.fork != nil && c.session == "" {
		if c.model == nil {
			model = cmp.Or(model, c.fork.model)
		}
		effort = cmp.Or(effort, c.fork.effort)
	}
	sysPrompt := strings.TrimSpace(o.SystemPrompt + " " + c.launchHint)
	if c.isMainSession() && c.nextSuggestionEnabled() && c.usesInlineNextSuggestion() {
		if sp := strings.TrimSpace(nextsuggest.SystemPrompt()); sp != "" {
			if sysPrompt != "" {
				sysPrompt += "\n\n" + sp
			} else {
				sysPrompt = sp
			}
		}
	}
	l := harnessdef.Launch{
		Cwd: c.cwd, Title: c.title, Session: c.session, ForkSource: c.forkSource, ForkMessageID: c.forkMessageID(),
		Model: model, Mode: mode, Effort: effort, SystemPrompt: sysPrompt,
		Agent: c.agent, ExtraDirs: c.extraDirs, Sandbox: c.sandbox, AllowAll: c.allow.process,
	}
	if c.delegatedProfile != nil {
		l.CliDirName = c.delegatedProfile.cliDirName
		l.Sandbox = l.Sandbox || c.delegatedProfile.sandbox
		l.WorktreeRoot = c.delegatedProfile.worktreeRoot
		l.AllowAll = false
	}
	return c.def().LaunchArgs(l)
}

// joinRequests：host.Manager.Start 没起新进程、接上了本包已在跑这个会话的进程时先发的请求：
// 起进程的参数里这个对话自己定的权限模式、模型和思考强度（Antigravity 另有本对话全部放行），在那个进程上照样定下来。
func (c *Conversation) joinRequests(mode string) []bridgeproto.ControlRequestBody {
	var out []bridgeproto.ControlRequestBody
	if mode != "" {
		out = append(out, bridgeproto.ControlRequestBody{
			Action:     bridgeproto.ControlSetPermissionMode,
			Mode:       mode,
			NativeMode: bridgeproto.CanonicalModeToACP(mode),
		})
	}
	if c.def().Caps().AllowAll {
		allow := c.allow.process
		out = append(out, bridgeproto.ControlRequestBody{
			Action:   bridgeproto.ControlSetAllowAll,
			AllowAll: &allow,
		})
	}
	if c.model != nil {
		out = append(out, bridgeproto.ControlRequestBody{
			Action: bridgeproto.ControlSetModel,
			Model:  *c.model,
		})
	}
	if c.effort != "" {
		out = append(out, effortSettingsControl(c.effort))
	}
	return out
}

// ensureProcess：进程没起来就起一个，权限模式是 mode，Antigravity 的本对话全部放行照用户的开关；起来了就直接用，不切模式。
// 起不来时在列表里说明原因、返回 nil。
func (c *Conversation) ensureProcess(mode string) *process {
	return c.ensureProcessFor(mode, c.allow.user)
}

func (c *Conversation) defaultJoinMode() string {
	if c.modes.defaultMode != nil {
		if d := c.modes.normalize(c.modes.defaultMode()); d != "" {
			return d
		}
	}
	if c.harness == sessionproto.HarnessCodex {
		return harnessdef.CodexModeConfig
	}
	return "default"
}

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
	if c.delegatedProfile != nil {
		for k, v := range c.delegatedProfile.env {
			env[k] = v
		}
	}
	p := newProcess(c.harness)
	var join [][]byte
	for _, req := range c.joinRequests(mode) {
		join = append(join, p.requestLine(req, nil))
	}
	keepProcessMode := mode == "" && c.delegatedProfile != nil && c.delegatedProfile.mode == ""
	// 升级前起的进程闲着时核心不接（Adopt），到这里才碰上：权限没变就接着用，要换就让它退出、续上会话起新的
	retired := false
	replace := func(s host.Snapshot) bool {
		_, old := c.def().Info().ModeAliases[s.Mode]
		want := mode
		if want == "" && !keepProcessMode {
			want = cmp.Or(c.modes.normalize(s.Meta.UserMode), c.defaultJoinMode())
		}
		retired = old && c.modes.normalize(s.Mode) == want
		return old && !retired
	}
	var joinedUserMode, joinedProcessMode string
	onJoinFor := func(meta host.Meta) [][]byte {
		var extra [][]byte
		joinedUserMode, joinedProcessMode = "", ""
		userMode := c.modes.user
		if userMode == "" && meta.UserMode != "" {
			userMode = c.modes.normalize(meta.UserMode)
			joinedUserMode = userMode
		}
		if mode == "" && !keepProcessMode && !retired {
			wantMode := cmp.Or(userMode, c.defaultJoinMode())
			joinedProcessMode = wantMode
			extra = append(extra, p.requestLine(bridgeproto.ControlRequestBody{
				Action:     bridgeproto.ControlSetPermissionMode,
				Mode:       wantMode,
				NativeMode: bridgeproto.CanonicalModeToACP(wantMode),
			}, nil))
		}
		if c.effort == "" && meta.UserEffort != "" {
			extra = append(extra, p.requestLine(effortSettingsControl(""), nil))
		}
		return extra
	}
	optsKey := newUUID()
	link, err := c.deps.Host.Start(host.StartOptions{Key: optsKey, Cwd: c.cwd, Title: c.title, Harness: c.harness,
		Args: c.launchArgs(mode, o), Env: env, OnJoin: join, OnJoinFor: onJoinFor, Replace: replace})
	if err != nil {
		c.r.AddNoticeMsg(startFailedNotice(err, c.cwd, c.def().DisplayName()), true)
		c.changed()
		return nil
	}
	if link.Key() != optsKey {
		if joinedUserMode != "" && c.modes.user == "" {
			c.modes.user = joinedUserMode
		}
		if joinedProcessMode != "" && c.modes.process == "" {
			c.modes.process = joinedProcessMode
		}
	}
	c.modes.retired, c.modes.wanted = retired, ""
	p.link = link
	p.events = link.Events()
	c.proc = p
	c.processStarted(p)
	return p
}

func (c *Conversation) onHostEvent(p *process, ev host.Event) {
	switch x := ev.(type) {
	case host.Attached:
		c.attached(p, x)
	case host.Line:
		c.receive(p, x.Data)
	case host.InputAck:
		p.resolveAck(x.Seq, x.Err)
	case host.Exit:
		c.onExit(p, x)
	}
}

func (c *Conversation) processStarted(p *process) {
	c.stepInjectNonCancellable = false
	c.inited = false
	p.request(initializeRequest(), func(r bridgeproto.ControlResponseBody) { c.initialized(r) })
	c.sendPeerDeliveryConfig(p)
	c.applySpeed(p)
	c.usage.ProcessStarted(0)
	c.queryUsage(p)
	c.autoQueryQuota(p)
	c.swarm.refresh()
	c.agentTree.refreshAsync()
	c.refreshLiveUsage()
	c.changed()
}

func (c *Conversation) autoQueryQuota(p *process) {
	q := c.quotaSink()
	if q == nil || !q.ClaimQuery() {
		return
	}
	p.requestOr(usageRequest(), func(r bridgeproto.ControlResponseBody) {
		if !r.OK || len(r.Result) == 0 {
			return
		}
		snap, err := accounts.UnmarshalSnapshot(r.Result)
		if err != nil {
			return
		}
		q.Usage(snap)
	}, q.QueryDropped)
}

func (c *Conversation) applyModeState(ms bridgeproto.ModeState, atStart bool) {
	if atStart {
		c.modes.reportedAtStartBus(ms)
	} else {
		c.modes.reportedBus(ms)
	}
	if ms.AllowAllLocked || (c.def().Caps().AllowAll && c.allow.reportedLocked != nil) {
		locked := ms.AllowAllLocked
		c.observeAllowAllLocked(&locked)
	} else if c.def().Caps().AllowAll && (ms.Native != "" || ms.Canonical != "" || ms.AllowAll) {
		locked := ms.AllowAllLocked
		c.observeAllowAllLocked(&locked)
	}
	if ms.ConfigPermissions != nil {
		c.configPermissions = ms.ConfigPermissions
		c.configPermsMeta = ms.ConfigPermissionsMeta
	}
	if c.inPlanMode() {
		c.clearNextSuggestion()
	}
}

func (c *Conversation) initialized(r bridgeproto.ControlResponseBody) {
	var body bridgeproto.InitializeResult
	if r.OK && len(r.Result) > 0 && bridgeproto.DecodeControlResult(r, &body) == nil {
		if body.SessionID != "" {
			c.setSession(body.SessionID)
		}
		if c.proc != nil {
			c.proc.subagentControl = slices.Contains(body.Capabilities, sessionproto.SubagentControlCapability)
		}
		if body.ConfigOptions != nil {
			c.configOptions = slices.Clone(body.ConfigOptions)
		}
		if body.Models != nil {
			c.models = busModelsToJSON(body.Models)
		}
		if len(body.Commands) > 0 {
			rawList := busCommandsToJSON(body.Commands)
			c.deps.Store.Commands.RememberFor(c.harness, c.cwd, rawList)
			c.setCommands(rawList)
		}
		if body.CurrentModel != "" {
			c.reportedModel = body.CurrentModel
		}
		c.syncAppliedEffort(body.CurrentModel, body.CurrentEffort, body.ConfigOptions)
		c.applyModeState(body.Mode, true)
		if slices.Contains(body.Capabilities, "step_inject_non_cancellable_v1") {
			c.stepInjectNonCancellable = true
		}
		if body.ServiceTier != "" && c.def().Caps().Speed {
			c.speed.setKnown(shownSpeed(body.ServiceTier))
		}
	}
	c.inited = true
	// 接回进程时：还在等的工具确认与表单征询以桥接报的 PendingPrompts 为准。
	// 旧版桥接在空表时受 omitempty 影响会漏发 pending_prompts，initialize 成功时仍按空表收口，
	// 避免升级热交班时滞留已回答的旧弹窗。
	if r.PendingPrompts != nil || r.OK {
		c.reconcileBusPrompts(r.PendingPrompts)
	}
	c.changed()
}

func (c *Conversation) reconcileBusPrompts(lines []json.RawMessage) {
	listed := map[string]bool{}
	var waiting []*prompt.Prompt
	for _, line := range lines {
		f, body, err := bridgeproto.Decode(line)
		if err != nil {
			continue
		}
		if p := prompt.ParseBusFrame(f, body); p != nil {
			listed[p.RequestID] = true
			waiting = append(waiting, p)
		}
	}
	prevLen := len(c.prompts)
	c.prompts = slices.DeleteFunc(c.prompts, func(p *prompt.Prompt) bool {
		return p.Kind != prompt.KindPeerHold && !listed[p.RequestID]
	})
	keptLen := len(c.prompts)
	for _, p := range waiting {
		c.enqueuePrompt(p)
	}
	if keptLen < prevLen && len(c.prompts) == keptLen {
		c.afterPromptsDropped()
	}
}

// busModelsToJSON 将 bridgeproto.ModelOption 转为客户端期望的 camelCase 模型列表 JSON。
func busModelsToJSON(models []bridgeproto.ModelOption) json.RawMessage {
	type wireModel struct {
		Value                 string   `json:"value"`
		DisplayName           string   `json:"displayName,omitempty"`
		Description           string   `json:"description,omitempty"`
		DefaultEffort         string   `json:"defaultEffort,omitempty"`
		SupportsEffort        bool     `json:"supportsEffort"`
		SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
		SpeedTiers            []string `json:"speedTiers,omitempty"`
	}
	out := make([]wireModel, 0, len(models))
	for _, m := range models {
		out = append(out, wireModel{
			Value:                 m.Value,
			DisplayName:           m.DisplayName,
			Description:           m.Description,
			DefaultEffort:         m.DefaultEffort,
			SupportsEffort:        m.SupportsEffort,
			SupportedEffortLevels: m.SupportedEffortLevels,
			SpeedTiers:            m.SpeedTiers,
		})
	}
	return raw(out)
}

// busCommandsToJSON 将 bridgeproto.SlashCommand 过滤内部命令后转为客户端期望的命令列表 JSON。
func busCommandsToJSON(cmds []bridgeproto.SlashCommand) json.RawMessage {
	type wireCmd struct {
		Name         string `json:"name"`
		Description  string `json:"description,omitempty"`
		ArgumentHint string `json:"argumentHint,omitempty"`
		Kind         string `json:"kind,omitempty"`
	}
	out := make([]wireCmd, 0, len(cmds))
	for _, cmd := range cmds {
		if cmd.Name == "" || strings.HasPrefix(cmd.Name, "__") {
			continue
		}
		out = append(out, wireCmd{
			Name:         cmd.Name,
			Description:  cmd.Description,
			ArgumentHint: cmd.ArgumentHint,
			Kind:         cmd.Kind,
		})
	}
	return raw(out)
}

// queryUsage 问进程上下文窗口和实际生效的思考强度。
func (c *Conversation) queryUsage(p *process) {
	p.request(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlGetContextUsage}, func(r bridgeproto.ControlResponseBody) {
		if c.usage.ContextUsageAnsweredBus(r) {
			c.changed()
		}
	})
	c.querySettings(p)
}

func (c *Conversation) querySettings(p *process) {
	p.request(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlGetSettings}, func(r bridgeproto.ControlResponseBody) {
		effortChanged := c.usage.SettingsAnsweredBus(r)
		speedChanged := c.speedAnswered(r)
		if effortChanged || speedChanged {
			c.changed()
		}
	})
}

// 这边不再接着背后的进程，进程照常跑，什么时候结束由看门狗按闲置超时定（Link.Leave）；end 时真结束它（等于终端里 /exit）。
func (c *Conversation) closeProcess(end bool) <-chan struct{} {
	p := c.proc
	if p == nil {
		return nil
	}
	c.proc = nil
	p.dropUnanswered()
	p.failUnacked(errPeerDeliveryUnverified)
	var stopDone <-chan struct{}
	if end {
		stopDone = p.link.Stop()
	} else {
		p.link.Leave()
	}
	c.exitingProcess = true
	c.endTurnState()
	c.exitingProcess = false
	if end && c.delegatedTaskID != "" && c.mgr != nil {
		c.mgr.onDelegatedChildExited(c.delegatedTaskID, c.delegatedRound, c.delegatedGeneration, "delegated child process stopped")
	}
	return stopDone
}

// endTurnState：进程没了，这一轮也就结束了。排队的消息放回输入框，后台任务跟着没了，等着的请求作废。
// 在回答时推 conv.turn finished（interrupted）：中枢照 started、finished 记着在不在回答，少了 finished 它一直当这个对话在忙。
func (c *Conversation) endTurnState() {
	wasBusy := c.busy
	for _, m := range c.queued {
		if isPeerOutgoing(m) && (m.phase != held || m.everHanded) {
			continue
		}
		c.recallOrRequeueOutgoing(m)
	}
	c.queued = nil
	c.inFlight = nil
	c.steeringUUID = ""
	c.busy = false
	c.turnActive = false
	c.backgroundTasks = 0
	c.tasks.ProcessEnded(c.deps.now())
	c.status = locales.Msg{}
	c.delegatedLastErr = ""
	c.requeueHeldPeersOnExit()
	c.prompts = nil
	c.syncDelegatedPrompts()
	clear(c.shellCommands)
	clear(c.contextNotes)
	c.shellInput = ""
	c.interruptRequested = false
	now := c.deps.now()
	c.finishReducerTurn(now)
	c.resetTurnSuggestState(false)
	c.suggestGen++
	c.suggestPending = false
	c.usage.FinishLiveTurn()
	c.subagents.processEnded()
	c.taskOutputsProcessEnded()
	c.swarm.processEnded()
	c.agentTree.processEnded()
	c.refreshLiveUsage()
	c.changed()
	if wasBusy {
		c.turnFinished(outcomeInterrupted)
	}
}

func (c *Conversation) onExit(p *process, e host.Exit) {
	if p != c.proc {
		return
	}
	c.proc = nil
	p.dropUnanswered()
	p.failUnacked(errPeerDeliveryUnverified)
	// 连接意外断开时进程可能还活着：照样留给看门狗按闲置超时收
	p.link.Leave()
	if e.Reason == host.ReasonReleased || e.Reason == host.ReasonHeldElsewhere {
		c.handedAway(e.Reason == host.ReasonReleased)
		return
	}
	wasBusy := c.busy
	c.recallAllUnopened()
	c.exitingProcess = true
	c.endTurnState()
	c.exitingProcess = false
	if c.delegatedTaskID != "" && c.mgr != nil {
		c.mgr.onDelegatedChildExited(c.delegatedTaskID, c.delegatedRound, c.delegatedGeneration, e.Stderr)
	}
	if wasBusy || e.Code != 0 {
		c.r.AddNoticeMsg(exitNotice(e, c.session == "", c.def().DisplayName()), true)
	}
	c.changed()
}

func exitNotice(e host.Exit, fresh bool, tool string) locales.Msg {
	detail := strings.TrimSpace(e.Stderr)
	if n := len([]rune(detail)); n > 600 {
		detail = string([]rune(detail)[n-600:])
	}
	switch {
	case e.Code == 1 && detail == "" && fresh:
		return locales.M("noticeHarnessNotStarted", "tool", tool)
	case e.Code == 143 || e.Code == 137:
		return locales.M("noticeHarnessKilled", "tool", tool)
	case detail != "":
		return locales.M("noticeHarnessExitedDetail", "tool", tool, "code", strconv.Itoa(e.Code), "detail", detail)
	}
	return locales.M("noticeHarnessExited", "tool", tool, "code", strconv.Itoa(e.Code))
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
	for _, m := range c.inFlight {
		if m.phase == handed && m.item != nil {
			c.r.Remove(m.item)
			if !isPeerOutgoing(m) {
				c.recallOrRequeueOutgoing(m)
			}
		}
	}
	c.exitingProcess = true
	c.endTurnState()
	c.exitingProcess = false
	if released {
		c.r.AddNoticeMsg(locales.M("noticeHandedToTerminal"), false)
	}
	c.block(nil)
}
