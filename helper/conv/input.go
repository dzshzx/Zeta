package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
)

var (
	errBlocked = locales.Err("errConvBlocked")
	errLoading = locales.Err("errHistoryLoading")
)

// Message 是 conv.send 的参数。Mode、AllowAll、Rules 是后台运行（定时任务、通知触发）这一条用的权限模式、全部放行开关和叠加的规则，用户自己发的不带。
// BusyMode 指定回答进行中发新消息的时机（after_step / interrupt / after_turn）。
type Message struct {
	Text     string          `json:"text"`
	Images   []Image         `json:"images"`
	Files    []string        `json:"files"`
	Mode     string          `json:"mode"`
	AllowAll bool            `json:"allow_all,omitempty"`
	Rules    json.RawMessage `json:"rules"`
	BusyMode string          `json:"busy_mode,omitempty"`
}

func isClearCommand(text string, images []Image, files []string) bool {
	return strings.TrimSpace(text) == "/clear" && len(images) == 0 && len(files) == 0
}

func isCompactCommand(text string, images []Image, files []string) bool {
	if len(images) > 0 || len(files) > 0 {
		return false
	}
	t := strings.TrimSpace(text)
	return t == "/compact" || strings.HasPrefix(t, "/compact ") || strings.HasPrefix(t, "/compact\t") || strings.HasPrefix(t, "/compact\n")
}

func (m Message) empty() bool {
	return strings.TrimSpace(m.Text) == "" && len(m.Images) == 0 && len(m.Files) == 0
}

// isExitCommand：这条消息只是 /exit 或 /quit（去掉首尾空白后），不带图片和文件。
func isExitCommand(text string, m Message) bool {
	return sessionproto.IsExitCommand(text, len(m.Images)+len(m.Files))
}

// 历史读取和新一轮写盘不能重叠，否则同一轮会同时出现在磁盘快照和实时列表中。
// 只挂起这次请求的应答，其他请求仍可进入对话循环。
func (c *Conversation) startSend(client int, m Message) (any, error) {
	if !c.loadingHistory || m.empty() || isExitCommand(strings.TrimSpace(m.Text), m) {
		return nil, c.sendMessage(client, m)
	}
	done := make(chan error, 1)
	c.afterHistory = append(c.afterHistory, func(err error) {
		if err == nil {
			err = c.sendMessage(client, m)
		}
		done <- err
	})
	return Pending(func() (any, error) {
		select {
		case err := <-done:
			return nil, err
		case <-c.quit:
			return nil, errClosed
		}
	}), nil
}

func (c *Conversation) finishWaitingSends(err error) {
	waiting := c.afterHistory
	c.afterHistory = nil
	for _, send := range waiting {
		send(err)
	}
}

// sendMessage 发一条消息；回答进行中时排队，CLI 在下一个工具边界把它并进这一轮，没有可等的就在这一轮结束后另起一轮。
func (c *Conversation) sendMessage(client int, m Message) error {
	text := strings.TrimSpace(m.Text)
	switch {
	case text == "" && len(m.Images) == 0 && len(m.Files) == 0:
		return nil
	case c.blocked:
		return errBlocked
	}
	// /exit（别名 /quit）：照终端里那样结束进程，不发给 CLI
	// （在非交互流式模式下不可用），也不进会话记录。下次发消息时 --resume 接上
	if isExitCommand(text, m) {
		c.end()
		return nil
	}
	c.startedBy(client)
	// 仅真实人工输入重置自动跳数基线，后台无人值守任务不重置
	if m.Mode == "" && !m.AllowAll && len(m.Rules) == 0 {
		c.peerHopCount = 0
	}
	clearCmd := isClearCommand(text, m.Images, m.Files)
	if c.awaitingFirst && !clearCmd {
		c.initTitle(text, m, client)
	}
	// ! 开头的一行：直接执行命令并回放，随后由 shellIntoContext 交回上下文并触发模型接着回复
	if m.Mode == "" && !m.AllowAll && len(m.Images) == 0 && len(m.Files) == 0 && len(text) > 1 && text[0] == '!' {
		c.runShell(strings.TrimSpace(text[1:]), m.Text)
		return nil
	}
	p := c.authorize(m.Mode, m.AllowAll, m.Rules)
	if p == nil {
		return nil
	}
	wasBusy := c.busy
	busyMode := sessionproto.ParseBusySendMode(m.BusyMode)
	if wasBusy && clearCmd {
		// /clear 覆盖此前暂扣在会话层、尚未写入进程的排队消息，并清掉可能指向已丢弃项的插话标记
		c.dropHeldQueued()
		c.steeringUUID = ""
		busyMode = sessionproto.BusySendAfterStep
	}
	out := c.stage(text, m.Images, m.Files, busyMode)
	if c.deliverStaged(p, out, !wasBusy || clearCmd) && wasBusy && !clearCmd && busyMode == sessionproto.BusySendAfterStep && m.Mode == "" && !m.AllowAll && len(m.Rules) == 0 {
		c.supplementPhone()
	}
	if m.Mode == "" && !m.AllowAll && len(m.Rules) == 0 {
		c.recordCommandUsage(text)
	}
	return nil
}

func (c *Conversation) deliverStaged(p *process, out *outgoing, immediate bool) bool {
	switch {
	case immediate:
		c.deliver(p, out)
		return true
	case c.forkPending():
		return false
	case out.waitMode == sessionproto.BusySendInterrupt:
		c.steer()
		return false
	case out.waitMode == sessionproto.BusySendAfterStep && !c.interruptRequested && c.steeringUUID == "" && !c.hasHeldQueuedBefore(out):
		c.deliver(p, out)
		c.changed()
		return true
	default:
		return false
	}
}

// placeholderTitle 是新对话第一句话截出来的临时标题，等 CLI 起好标题再换。只有图时用发消息的客户端的语言 lang 写「图片」。
func placeholderTitle(text string, m Message, lang string) string {
	first, _, _ := strings.Cut(sessionproto.PromptPreview(text), "\n")
	if r := []rune(first); len(r) > 40 {
		first = string(r[:40])
	}
	switch {
	case strings.TrimSpace(first) != "":
		return first
	case len(m.Files) > 0:
		return path.Base(strings.TrimSuffix(strings.TrimPrefix(m.Files[0], "@"), "/"))
	}
	return locales.M("convImageTitle").In(lang)
}

// authorize：这一条按发的人的权限跑。后台运行的切到它的权限模式、加上它的规则；用户自己的切到用户的、撤掉规则。
// 每条都做，不记上一条是谁发的；模式没变就不发。进程还没起来时按这个模式起。返回进程，起不来时为 nil。
// Antigravity 的本对话全部放行同样按发的人定：用户的照用户的开关（c.allow.user），后台运行的照这条消息的 runAllowAll。
func (c *Conversation) authorize(runMode string, runAllowAll bool, rules json.RawMessage) *process {
	mode, allow := c.modes.normalize(runMode), c.allow.user
	// 可写委派下的 Antigravity（mode=""）保留本机 settings.json 默认权限模式，不回落发送 "default" 覆盖。
	keepProcessMode := runMode == "" && c.delegatedProfile != nil && c.delegatedProfile.mode == ""
	if mode == "" && !keepProcessMode {
		mode = c.modes.forUser()
	}
	if c.def().Caps().AllowAll && (runMode != "" || runAllowAll || len(rules) > 0) {
		allow = runAllowAll
	}
	if c.modes.retired && mode != c.modes.process && !c.busy {
		c.closeProcess(true)
	}
	p := c.proc
	if p == nil {
		if p = c.ensureProcessFor(mode, allow); p == nil {
			return nil
		}
	} else {
		c.switchMode(p, mode)
		c.switchAllowAll(p, allow)
	}
	// 后台运行的权限规则走 apply_flag_settings 的 RawSettings：和用户设置里的规则叠加，撤时只撤这一层；
	// 同时在核心侧同步记录手机工具拒绝表，供独立 MCP 入口实时拦截。
	c.setPhoneDenied(rules)
	rawPerms := rules
	if len(rawPerms) == 0 {
		rawPerms = json.RawMessage("null")
	}
	rawSettings, _ := json.Marshal(map[string]json.RawMessage{"permissions": rawPerms})
	p.request(bridgeproto.ControlRequestBody{
		Action:      bridgeproto.ControlApplyFlagSettings,
		RawSettings: rawSettings,
	}, func(r bridgeproto.ControlResponseBody) {
		if r.OK || p != c.proc {
			return
		}
		c.addActionError(locales.M("noticeApplyRulesFailed"), r.Error)
		c.changed()
	})
	return p
}

func (c *Conversation) switchMode(p *process, mode string) {
	c.switchModeWithRollback(p, mode, nil)
}

func (c *Conversation) switchModeWithRollback(p *process, mode string, onFail func()) {
	mode = c.modes.normalize(mode)
	prevProcess := c.modes.process
	if c.modes.switchTo(mode) {
		p.request(bridgeproto.ControlRequestBody{
			Action:     bridgeproto.ControlSetPermissionMode,
			Mode:       mode,
			NativeMode: bridgeproto.CanonicalModeToACP(mode),
		}, func(r bridgeproto.ControlResponseBody) {
			if r.OK || p != c.proc {
				return
			}
			if c.modes.process == mode {
				c.modes.process = prevProcess
			}
			if onFail != nil {
				onFail()
			}
			c.addActionError(locales.M("noticeSetModeFailed"), r.Error)
			c.changed()
		})
	}
}

// addActionError 加一条「做什么失败了」的出错提示：action 是做什么失败了，detail（CLI 给的原文）非空时原样跟在后面。
func (c *Conversation) addActionError(action locales.Msg, detail string) {
	if d := strings.TrimSpace(detail); d != "" {
		action = locales.M("noticeActionFailed", "action", action, "detail", d)
	}
	c.r.AddNoticeMsg(action, true)
}

func (c *Conversation) stage(text string, images []Image, files []string, waitMode sessionproto.BusySendMode) *outgoing {
	return c.stageOutgoing(&outgoing{
		uuid:     newUUID(),
		text:     text,
		images:   orderImages(images, files),
		files:    files,
		waitMode: waitMode,
	})
}

func (c *Conversation) stageOutgoing(m *outgoing) *outgoing {
	wasBusy := c.busy
	c.clearNextSuggestion()
	if wasBusy {
		c.queued = append(c.queued, m)
	} else {
		m.item = c.addUserItem(m)
		c.interruptRequested = false
	}
	c.status = locales.Msg{}
	// 回答进行中排队的也算有动静（setBusy 只管一轮开始）
	c.lastActivity = c.deps.now()
	if !wasBusy {
		c.startTurn()
		if isCompactCommand(m.text, m.images, m.files) {
			c.turnIsCompact = true
		}
	}
	c.changed()
	return m
}

func (c *Conversation) hasHeldQueued() bool {
	return slices.ContainsFunc(c.queued, func(m *outgoing) bool { return m.phase == held })
}

func (c *Conversation) hasHeldQueuedBefore(target *outgoing) bool {
	for _, m := range c.queued {
		if m == target {
			return false
		}
		if m.phase == held {
			return true
		}
	}
	return false
}

func (c *Conversation) dropHeldQueued() {
	for _, m := range c.queued {
		if m.phase == held {
			c.markPeerRejected(m, "cancelled_by_user")
		}
	}
	c.queued = slices.DeleteFunc(c.queued, func(m *outgoing) bool { return m.phase == held })
}

func (c *Conversation) transmit(p *process, m *outgoing) {
	if p != c.proc {
		return
	}
	m.phase = handed
	m.everHanded = true
	if m.delegatedRound > 0 {
		c.delegatedTurnRound = m.delegatedRound
		c.delegatedTurnGen = m.delegatedGeneration
	}
	if m.item != nil {
		c.trackStart(m)
	}
	if isPeerOutgoing(m) {
		c.transmitPeer(p, m)
		return
	}
	_ = p.link.Send(m.line(c.harness))
}

// runShell 执行输入栏里 ! 开头的命令（bridgeproto v2 bash_command）。回答进行中不收，原样放回输入框。
func (c *Conversation) runShell(command, typed string) {
	var refuse locales.Msg
	switch {
	case c.busy:
		refuse = locales.M("noticeShellWhileBusy")
	case c.shellInput != "":
		refuse = locales.M("noticeShellRunning")
	}
	if refuse.Key != "" {
		c.recalled = merge(c.recalled, &outgoing{uuid: newUUID(), text: typed})
		c.r.AddNoticeMsg(refuse, true)
		c.changed()
		return
	}
	p := c.authorize("", false, nil)
	if p == nil {
		return
	}
	id := newUUID()
	c.shellCommands[id] = true
	c.interruptRequested = false
	c.status = locales.Msg{}
	c.clearNextSuggestion()
	c.setBusy()
	_ = p.link.Send(encodeBusIn(c.harness, bridgeproto.BashCommandBody{
		CommandUUID: id,
		Command:     command,
		Cwd:         c.cwd,
	}))
	c.changed()
}

func (c *Conversation) interrupt() {
	c.finishWaitingSends(errClosed)
	c.cancelPhone()
	p := c.proc
	if p == nil || !c.busy {
		return
	}
	if len(c.queued) > 0 && c.queued[0].phase == held {
		for _, m := range c.queued {
			c.recallOrDropPeer(m, "cancelled_by_interrupt")
		}
		clear(c.queued)
		c.queued = nil
	} else {
		for _, m := range c.queued {
			if m.phase == held {
				continue
			}
			m.phase = recalling
			if c.canCancelQueued(m) {
				p.request(bridgeproto.ControlRequestBody{
					Action:      bridgeproto.ControlCancelQueuedMessage,
					CommandUUID: m.sendUUID(),
				}, nil)
			}
		}
	}
	c.steeringUUID = ""
	c.interruptRequested = true
	p.request(bridgeproto.ControlRequestBody{
		Action:       bridgeproto.ControlInterrupt,
		CancelQueued: true,
	}, nil)
	c.dismissPrompts()
	c.changed()
}

// cancelPhone：暂停、接管着的手机操作一并作废，否则放开后它会接着点下去。
func (c *Conversation) cancelPhone() {
	if c.deps.Coord.PhoneCancel != nil {
		c.deps.Coord.PhoneCancel(c.phoneHostEvent())
	}
}

// isStepInjectNonCancellable 报告当前引擎在单步插话递入子进程后是否不可单条撤回/删除。
// initialize / system/init 到达后以能力声明为准，到达前由 harnessdef.Caps 给出一致默认值。
func (c *Conversation) isStepInjectNonCancellable() bool {
	if c.inited {
		return c.stepInjectNonCancellable
	}
	return c.def().Caps().StepInjectNonCancellable
}

func (c *Conversation) canCancelQueued(m *outgoing) bool {
	if m.phase == held || m.waitMode != sessionproto.BusySendAfterStep || isClearCommand(m.text, m.images, m.files) {
		return true
	}
	return !c.isStepInjectNonCancellable()
}

func (c *Conversation) isSteerable(m *outgoing) bool {
	if m.asyncAnswer {
		return false
	}
	if m.phase == held {
		return true
	}
	return !isPeerOutgoing(m) || c.canCancelQueued(m)
}

// steer 统一三家引擎的「立即打断并发送」：
// 撤回/作废所有可撤回的已提前写入子进程 stdin 的排队消息并换新线协议 UUID，发 interrupt(cancel_queued=true) 中断当前轮，
// 等当前轮 result 到达后由 handleResult 统一调用 startNextQueuedTurn 以新轮发出。
// 已写入不可撤回桥接的跨对话消息严守 at-most-once，不轮换 wireUUID 强行重发。
func (c *Conversation) steer() {
	p := c.proc
	if p == nil || !c.busy || len(c.queued) == 0 || c.steeringUUID != "" {
		return
	}
	firstSteerable := ""
	for _, m := range c.queued {
		if c.isSteerable(m) {
			firstSteerable = m.uuid
			break
		}
	}
	if firstSteerable == "" {
		return
	}
	c.steeringUUID = firstSteerable
	c.stopForSteer()
	for _, m := range c.queued {
		if m.phase == held || !c.isSteerable(m) {
			continue
		}
		oldWire := m.sendUUID()
		if c.canCancelQueued(m) {
			p.request(bridgeproto.ControlRequestBody{
				Action:      bridgeproto.ControlCancelQueuedMessage,
				CommandUUID: oldWire,
			}, nil)
		}
		m.staleWireUUIDs = append(m.staleWireUUIDs, oldWire)
		m.phase = held
		m.wireUUID = newUUID()
	}
	p.request(bridgeproto.ControlRequestBody{
		Action:       bridgeproto.ControlInterrupt,
		CancelQueued: true,
	}, nil)
	c.changed()
}

// renewRetired：旧版本起的进程忙着时换过权限的，这一轮结束后收掉它、续上会话起新的，暂扣的消息留给新进程。
// 不用换时就是现在的进程；起不来时把消息退回去、收尾这一轮，返回 nil。
func (c *Conversation) renewRetired() *process {
	mode := c.modes.wanted
	if !c.modes.retired || mode == "" || mode == c.modes.process {
		return c.proc
	}
	queued := c.queued
	c.queued = nil
	c.busy = false // 这一轮是正常结束的，收进程时不报成中断
	c.closeProcess(true)
	p := c.ensureProcessFor(mode, c.allow.user)
	if p == nil {
		for _, m := range queued {
			if isPeerOutgoing(m) && (m.phase != held || m.everHanded) {
				continue
			}
			c.recallOrRequeueOutgoing(m)
		}
		c.endTurn(outcomeDone)
		c.changed()
		return nil
	}
	c.queued, c.busy = queued, true
	return p
}

func (c *Conversation) startNextQueuedTurn() {
	if c.proc == nil || len(c.queued) == 0 || c.queued[0].phase != held {
		return
	}
	p := c.renewRetired()
	if p == nil {
		return
	}
	head := c.queued[0]
	c.queued = c.queued[1:]
	head.item = c.addUserItem(head)
	c.beginTurnSuggestState(isCompactCommand(head.text, head.images, head.files))
	c.startTurn()
	c.deliver(p, head)

	if !isClearCommand(head.text, head.images, head.files) {
		for _, m := range c.queued {
			if m.phase != held {
				continue
			}
			if m.waitMode != sessionproto.BusySendAfterStep {
				break
			}
			c.deliver(p, m)
		}
	}
	c.changed()
}

func (c *Conversation) stopForSteer() {
	c.cancelPhone()
	c.interruptRequested = true
	c.dismissPrompts()
}

// cancelQueued 撤回一条排队的消息；recall 时放回输入框，否则丢掉。
// 未写入子进程的消息直接本地撤回；已递入不可撤回子进程（Codex / Antigravity 单步等待）的消息拒绝撤回。
func (c *Conversation) cancelQueued(id string, recall bool) {
	i := slices.IndexFunc(c.queued, func(m *outgoing) bool { return m.uuid == id })
	if i < 0 {
		return
	}
	m := c.queued[i]
	if m.phase == held {
		c.queued = slices.Delete(c.queued, i, i+1)
		if isPeerOutgoing(m) {
			c.markPeerRejected(m, "cancelled_by_user")
		} else if recall {
			c.recalled = merge(c.recalled, m)
		}
		if len(c.queued) == 0 {
			c.steeringUUID = ""
		}
		c.endWithdrawn(false)
		c.changed()
		return
	}
	if !c.canCancelQueued(m) || c.proc == nil {
		return
	}
	wireID := m.sendUUID()
	m.phase = handed
	m.everHanded = true
	if recall {
		m.phase = recalling
	}
	c.proc.request(bridgeproto.ControlRequestBody{
		Action:      bridgeproto.ControlCancelQueuedMessage,
		CommandUUID: wireID,
	}, nil)
}

func (c *Conversation) takeRecalled() *messageView {
	m := c.recalled
	c.recalled = nil
	c.changed()
	if m == nil {
		return nil
	}
	v := m.view()
	return &v
}

// defaultModel 是选择器里默认模型那一项，也是 set_model、--model 认的写法。
const defaultModel = "default"

// chooseModel：用户在这个对话里选了模型（空是默认模型），只管这个对话。新对话选默认就是不指定；
// 接着已有会话的要明说 default，否则 CLI 会照会话记录恢复原来的模型。
func (c *Conversation) chooseModel(value string) {
	prevModel, prevReported, prevEffort := c.model, c.reportedModel, c.effort
	prevForkEffort := ""
	if c.fork != nil {
		prevForkEffort = c.fork.effort
	}
	nextModel := c.modelFor(value)
	c.modelGen++
	c.model = nextModel
	if c.fork != nil {
		c.fork.model = ""
	}
	// 上次 init 报的模型作废，下一轮的 init 再报实际用的
	c.reportedModel = ""
	effortCleared, forkEffortCleared, _, _ := c.clearUnsupportedEfforts(value, c.proc == nil)
	if c.proc == nil && (c.fork == nil || c.fork.effort == "") {
		c.usage.ClearAppliedEffort()
	}
	if p := c.proc; p != nil {
		p.request(bridgeproto.ControlRequestBody{
			Action: bridgeproto.ControlSetModel,
			Model:  cmp.Or(value, defaultModel),
		}, func(r bridgeproto.ControlResponseBody) {
			if r.OK || p != c.proc {
				return
			}
			if sameModel(c.model, nextModel) {
				c.model = prevModel
				c.reportedModel = prevReported
				if effortCleared && c.effort == "" {
					c.effortGen++
					c.effort = prevEffort
					c.saveSessionEffort()
					p.request(effortSettingsControl(prevEffort), nil)
					c.querySettings(p)
				} else if forkEffortCleared && c.fork != nil && c.fork.effort == "" && c.effort == "" {
					c.effortGen++
					c.fork.effort = prevForkEffort
					p.request(effortSettingsControl(prevForkEffort), nil)
					c.querySettings(p)
				}
			}
			c.addActionError(locales.M("noticeSetModelFailed"), r.Error)
			c.changed()
		})
		if effortCleared || forkEffortCleared {
			p.request(effortSettingsControl(""), nil)
		}
		c.queryUsage(p)
	}
	c.changed()
}

func (c *Conversation) clearUnsupportedEfforts(target string, markTouched bool) (effortCleared, forkEffortCleared, known bool, levels []string) {
	hasForkEffort := c.fork != nil && c.fork.effort != ""
	if !hasForkEffort && c.effort == "" {
		return false, false, false, nil
	}
	var matched bool
	known, matched, levels = c.modelSupportedEfforts(target)
	if hasForkEffort && effortUnsupported(c.fork.effort, known, matched, levels) {
		c.fork.effort = ""
		forkEffortCleared = c.effort == ""
	}
	if effortUnsupported(c.effort, known, matched, levels) {
		c.effort = ""
		effortCleared = true
		if markTouched {
			c.effortTouched = true
		}
		c.saveSessionEffort()
	}
	if effortCleared || forkEffortCleared {
		c.effortGen++
	}
	return effortCleared, forkEffortCleared, known, levels
}

func effortUnsupported(effort string, known, matched bool, levels []string) bool {
	if effort == "" {
		return false
	}
	if known {
		return !slices.Contains(levels, effort)
	}
	return matched && sessionproto.IsCodexMode(effort)
}

func (c *Conversation) modelSupportedEfforts(model string) (known, matched bool, levels []string) {
	if model == "" || model == defaultModel {
		return false, false, nil
	}
	if sessionproto.IsOrchestratorModel(model) {
		return true, true, []string{}
	}
	if len(c.models) == 0 {
		return false, false, nil
	}
	var list []struct {
		Value                 string   `json:"value"`
		ResolvedModel         string   `json:"resolvedModel"`
		SupportsEffort        *bool    `json:"supportsEffort"`
		SupportedEffortLevels []string `json:"supportedEffortLevels"`
	}
	if json.Unmarshal(c.models, &list) != nil {
		return false, false, nil
	}
	matchModel := func(target string) (bool, []string, bool) {
		for _, m := range list {
			if m.Value != target && (m.ResolvedModel == "" || m.ResolvedModel != target) {
				continue
			}
			if m.SupportsEffort != nil && !*m.SupportsEffort {
				return true, []string{}, true
			}
			if len(m.SupportedEffortLevels) > 0 {
				return true, m.SupportedEffortLevels, true
			}
			return false, nil, true
		}
		return false, nil, false
	}
	if known, levels, ok := matchModel(model); ok {
		return known, true, levels
	}
	if base, _, ok := sessionproto.SplitEffortVariant(model); ok {
		if known, levels, ok := matchModel(base); ok {
			return known, true, levels
		}
	}
	return false, false, nil
}

func (c *Conversation) modelFor(value string) *string {
	switch {
	case value != "" && value != defaultModel:
		return &value
	case c.resumed():
		d := defaultModel
		return &d
	}
	return nil
}

func (c *Conversation) resumed() bool { return c.openedSession != "" }

// Choices 是客户端替一个还没有会话号的对话（新对话、还没发过消息的分支）记着的、在里面选的模型、思考强度和权限模式，
// 以及定时任务、数字助理预设的追加说明（conv.preset 的 hint），每次 conv.open 都带上（choices）。
// 值的写法同 conv.model、conv.effort、conv.mode 的 value；nil 是没选过，空串是选回默认。
//
// 这时选的只在核心的内存里：核心收掉没人拿着的对话、换了核心，或者选的那次请求没送到（连接刚好断着），选择就没了，
// 客户端重新打开时靠它补回来。有了会话号以后进程已经按选的起过，之后 CLI 照会话记录接着，不再看它。
type Choices struct {
	Harness   *string   `json:"harness,omitempty"`
	Model     *string   `json:"model"`
	Effort    *string   `json:"effort"`
	Mode      *string   `json:"mode"`
	Hint      *string   `json:"hint"`
	Agent     *string   `json:"agent,omitempty"`
	ExtraDirs *[]string `json:"extra_dirs,omitempty"`
	Sandbox   *bool     `json:"sandbox,omitempty"`
	// AllowAll 是 Antigravity 对话的「本对话全部放行」（conv.set_allow_all）
	AllowAll *bool `json:"allow_all,omitempty"`
	// Speed 是 Codex 对话的速度档（conv.speed）
	Speed *string `json:"speed,omitempty"`
}

func (c *Conversation) chooseHarness(value string) error {
	if c.session != "" || len(c.r.Items) > 0 || c.proc != nil || c.busy || c.fork != nil {
		return locales.Err("errHarnessLocked")
	}
	next, err := sessionproto.ParseHarness(value)
	if err != nil {
		return err
	}
	if next == c.harness {
		return nil
	}
	c.harness = next
	c.usage.SetLedgerMode(c.tool().LiveUsage != nil)
	c.setCommands(c.deps.Store.Commands.recallRawFor(c.harness, c.cwd))
	c.models = nil
	if fn := c.tool().CachedModels; fn != nil {
		c.models = fn()
	}
	c.modelGen++
	c.effortGen++
	c.modeGen++
	c.model = nil
	c.reportedModel = ""
	c.effort = ""
	c.effortTouched = false
	c.usage.ClearAppliedEffort()
	c.modes.user = ""
	c.modes.native = ""
	c.configOptions = nil
	c.lastStopReason = ""
	c.agent = ""
	c.sandbox = false
	c.allow.user = false
	c.speed = speed{}
	c.changed()
	return nil
}

func (c *Conversation) hasStartedTurn() bool {
	base := 0
	if c.fork != nil {
		base = min(c.fork.baseItems, len(c.r.Items))
	}
	return slices.ContainsFunc(c.r.Items[base:], func(it *transcript.Item) bool {
		return it.Kind != transcript.KindNotice
	})
}

func (c *Conversation) restoreChoices(ch Choices) {
	if c.session != "" || c.busy || c.hasStartedTurn() {
		return
	}
	if v := ch.Harness; v != nil {
		if c.proc != nil || c.fork != nil || len(c.r.Items) > 0 {
			if parsed, err := sessionproto.ParseHarness(*v); err != nil || parsed != c.harness {
				return
			}
		} else if err := c.chooseHarness(*v); err != nil {
			return
		}
	}
	if v := ch.Model; v != nil && !sameModel(c.modelFor(*v), c.model) {
		c.chooseModel(*v)
	}
	if v := ch.Effort; v != nil && (*v != c.effort || (*v == "" && c.fork != nil && c.fork.effort != "")) {
		c.chooseEffort(*v)
	}
	if v := ch.Mode; v != nil && *v != c.modes.user {
		c.chooseMode(*v)
	}
	if v := ch.Speed; v != nil && *v != c.speed.picked {
		_ = c.chooseSpeed(*v)
	}
	if v := ch.Hint; v != nil {
		c.launchHint = *v
	}
	if v := ch.Agent; v != nil {
		_ = c.chooseAgent(*v)
	}
	if v := ch.ExtraDirs; v != nil {
		_ = c.chooseExtraDirs(*v)
	}
	if v := ch.Sandbox; v != nil {
		_ = c.chooseSandbox(*v)
	}
	if v := ch.AllowAll; v != nil && c.def().Caps().AllowAll && *v != c.allow.user {
		_ = c.chooseAllowAll(*v)
	}
}

func sameModel(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// chooseEffort：思考强度只管这个对话，空是回到工具自己的设置。进程已经起来就当场改，没起来时起进程的参数带上；
// 未连接进程期间从显式覆盖切回默认时会清掉持久化覆盖，后续接回空闲托管进程时由 OnJoinFor 对照 meta.json 的 user_effort 按需下发 effortLevel: null。
func (c *Conversation) chooseEffort(value string) {
	if value != "" {
		model := c.reportedModel
		if model == "" && c.model != nil {
			model = *c.model
		}
		known, _, levels := c.modelSupportedEfforts(model)
		if known && len(levels) == 0 {
			return
		}
		if sessionproto.IsCodexMode(value) {
			if c.harness != sessionproto.HarnessCodex {
				return
			}
			if known && !slices.Contains(levels, value) {
				return
			}
		}
	}
	prevEffort := c.effort
	hadForkEffort := c.fork != nil && c.fork.effort != ""
	c.effortGen++
	c.effort = value
	if c.fork != nil {
		c.fork.effort = ""
	}
	if c.proc == nil {
		c.effortTouched = true
		if value == "" && (prevEffort != "" || hadForkEffort) {
			c.usage.ClearAppliedEffort()
		}
	}
	c.saveSessionEffort()
	c.changed()
	c.pushSetting(effortSettingsControl(value), locales.M("noticeSetEffortFailed"), func() {
		if c.effort == value {
			c.effort = prevEffort
			c.saveSessionEffort()
		}
	})
}

// pushSetting 把用户刚改的设置 req 当场告诉进程（没起来时不发，由起进程时带上），再问实际生效的。
// 没改成时调 undo 退回原来的（之后又选过的由 undo 自己认出来不动），并报 failed 这句。
func (c *Conversation) pushSetting(req bridgeproto.ControlRequestBody, failed locales.Msg, undo func()) {
	p := c.proc
	if p == nil {
		return
	}
	p.request(req, func(r bridgeproto.ControlResponseBody) {
		if r.OK || p != c.proc {
			return
		}
		undo()
		c.addActionError(failed, r.Error)
		c.changed()
	})
	c.querySettings(p)
}

func effortSettingsControl(level string) bridgeproto.ControlRequestBody {
	v := level
	return bridgeproto.ControlRequestBody{
		Action:      bridgeproto.ControlApplyFlagSettings,
		EffortLevel: &v,
	}
}

// setConfigOption 动态修改 ACP configOptions[] 中指定配置项（能力 1）。
func (c *Conversation) setConfigOption(configID, val string) <-chan answer {
	out := make(chan answer, 1)
	if strings.TrimSpace(configID) == "" {
		out <- answer{err: errors.New("missing config_id")}
		return out
	}
	p := c.proc
	if p == nil {
		out <- answer{err: errNoProcess}
		return out
	}
	var reqGen uint64
	switch configID {
	case "model":
		c.modelGen++
		reqGen = c.modelGen
	case "thought_level":
		c.effortGen++
		reqGen = c.effortGen
	case "mode":
		c.modeGen++
		reqGen = c.modeGen
	}
	reqModelGen := c.modelGen
	p.requestOr(bridgeproto.ControlRequestBody{
		Action:   bridgeproto.ControlSetConfigOption,
		ConfigID: configID,
		Value:    val,
	}, func(r bridgeproto.ControlResponseBody) {
		if !r.OK {
			out <- answer{err: errors.New(cmp.Or(strings.TrimSpace(r.Error), "set_config_option failed"))}
			return
		}
		if p == c.proc {
			var updated bridgeproto.ConfigOptionsUpdatedBody
			var decodedOK bool
			if len(r.Result) > 0 {
				var decoded bridgeproto.ConfigOptionsUpdatedBody
				if bridgeproto.DecodeControlResult(r, &decoded) == nil {
					updated = decoded
					decodedOK = true
				}
			}
			stale := (configID == "model" && c.modelGen != reqGen) ||
				(configID == "thought_level" && c.effortGen != reqGen) ||
				(configID == "mode" && c.modeGen != reqGen)
			if !stale {
				modelChanged := configID == "thought_level" && c.modelGen != reqModelGen
				if modelChanged {
					if wanted := cmp.Or(updated.CurrentEffort, strings.TrimSpace(val)); strings.TrimSpace(val) != "" && wanted != "" {
						target := c.reportedModel
						if target == "" && c.model != nil {
							target = *c.model
						}
						known, matched, levels := c.modelSupportedEfforts(target)
						if effortUnsupported(wanted, known, matched, levels) {
							p.request(effortSettingsControl(""), nil)
							out <- answer{}
							return
						}
					}
				} else if decodedOK {
					c.handleConfigOptionsUpdated(updated)
				}
				c.syncConfigOptionApplied(p, configID, val, updated)
			}
		}
		out <- answer{}
	}, func() { out <- answer{err: errNoProcess} })
	return out
}

func (c *Conversation) syncConfigOptionApplied(p *process, configID, val string, updated bridgeproto.ConfigOptionsUpdatedBody) {
	switch configID {
	case "model":
		c.model = c.modelFor(val)
		if c.fork != nil {
			c.fork.model = ""
		}
		target := cmp.Or(updated.CurrentModel, val)
		if updated.CurrentModel == "" {
			c.reportedModel = ""
		}
		effortCleared, forkEffortCleared, known, levels := c.clearUnsupportedEfforts(target, false)
		if effortCleared || forkEffortCleared {
			p.request(effortSettingsControl(""), nil)
			if updated.CurrentEffort == "" {
				c.usage.ClearAppliedEffort()
			}
		} else if updated.CurrentEffort == "" {
			if !known {
				known, _, levels = c.modelSupportedEfforts(target)
			}
			if known && len(levels) == 0 {
				c.usage.ClearAppliedEffort()
			}
		}
		c.queryUsage(p)
		c.changed()
	case "thought_level":
		trimmed := strings.TrimSpace(val)
		if trimmed == "" {
			c.effort = ""
		} else {
			c.effort = cmp.Or(updated.CurrentEffort, trimmed)
		}
		if c.fork != nil {
			c.fork.effort = ""
		}
		c.saveSessionEffort()
		if c.effort == "" && updated.CurrentEffort == "" {
			c.usage.ClearAppliedEffort()
		}
		c.querySettings(p)
		c.changed()
	case "mode":
		canon := ""
		if updated.Mode != nil {
			canon = cmp.Or(updated.Mode.Canonical, bridgeproto.ACPModeToCanonical(updated.Mode.Native))
		}
		if canon == "" {
			canon = bridgeproto.ACPModeToCanonical(val)
		}
		if norm := c.modes.normalize(canon); norm != "" {
			if updated.Mode == nil {
				c.modes.reportedBus(bridgeproto.ModeState{Canonical: norm, Native: strings.TrimSpace(val)})
			}
			c.modes.user = norm
		}
		if c.inPlanMode() {
			c.clearNextSuggestion()
		}
		c.changed()
	}
}

func (c *Conversation) chooseMode(value string) {
	value = c.modes.normalize(value)
	prevUser := c.modes.user
	c.modeGen++
	c.modes.user = value
	if c.inPlanMode() {
		c.clearNextSuggestion()
	}
	if p := c.proc; p != nil {
		c.switchModeWithRollback(p, value, func() {
			if c.modes.user == value {
				c.modes.user = prevUser
			}
		})
	}
	c.changed()
}

func (c *Conversation) preset(model, effort, hint string) {
	c.launchHint = hint
	if model != "" {
		c.chooseModel(model)
	}
	if effort != "" {
		c.chooseEffort(effort)
	}
	c.changed()
}

func (c *Conversation) compact(client int) error {
	switch {
	case c.blocked:
		return errBlocked
	case c.loadingHistory:
		return errLoading
	case c.busy || len(c.r.Items) == 0:
		return nil
	}
	c.startedBy(client)
	p := c.ensureProcess(c.modes.forUser())
	if p == nil {
		return nil
	}
	c.interruptRequested = false
	c.status = locales.M("statusCompacting")
	c.clearNextSuggestion()
	c.startTurn()
	c.turnIsCompact = true
	m := &outgoing{uuid: newUUID(), text: "/compact"}
	m.phase = awaitingStart
	c.trackStart(m)
	_ = p.link.Send(userPromptLine(c.harness, m.uuid, m.text, nil))
	c.changed()
	return nil
}

// prepare 只把进程起好、不发消息，好让 commands、models 在第一次发消息前就有（输入斜杠命令、看模型清单时）。
func (c *Conversation) prepare(client int) {
	if c.proc != nil || c.blocked || c.loadingHistory {
		return
	}
	c.startedBy(client)
	c.ensureProcess(c.modes.forUser())
}

// stopTask 停掉后台任务 id；结果看随后的 task_completed / background_tasks_changed。
func (c *Conversation) stopTask(id string) {
	p := c.proc
	if p == nil {
		return
	}
	c.tasks.StopRequested(id)
	p.request(bridgeproto.ControlRequestBody{
		Action: bridgeproto.ControlStopTask,
		TaskID: id,
	}, func(r bridgeproto.ControlResponseBody) {
		if c.tasks.StopAnsweredBus(id, r) {
			c.changed()
		}
	})
	c.changed()
}

// taskOutput 读后台命令、监视器 id 输出的最后 8 KiB；应答到了从返回的通道里给出来（进程不在时马上给 nil）。
func (c *Conversation) taskOutput(id string) <-chan answer {
	out := make(chan answer, 1)
	if c.isPhoneGUIStep(id) {
		if text, ok := c.lookupPhoneTaskOutput(c.ID); ok {
			out <- answer{v: tasks.Output{Text: text}}
		} else {
			out <- answer{}
		}
		return out
	}
	p := c.proc
	if p == nil {
		out <- answer{}
		return out
	}
	queryID, _ := c.resolveTaskOutputID(id)
	p.request(bridgeproto.ControlRequestBody{
		Action: bridgeproto.ControlGetTaskOutput,
		TaskID: queryID,
	}, func(r bridgeproto.ControlResponseBody) {
		o := tasks.ParseBusOutput(r)
		o.Text = tasks.PlainTerminalText(o.Text)
		out <- answer{v: o}
	})
	return out
}

var errNoProcess = locales.Err("errNoProcess")

// errNoSubscription 是 conv.quota 时这台主机在用中转或登录已经结束，没有订阅额度可问（出错应答的 code 是 sessionproto.CodeNoSubscription）。
var errNoSubscription = locales.Err("errNoSubscription")

func usageRequest() bridgeproto.ControlRequestBody {
	return bridgeproto.ControlRequestBody{Action: bridgeproto.ControlGetUsage}
}

// queryQuota 借这个对话开着的进程问一次所在主机的订阅额度（get_usage），应答里的 result 原样交回客户端。
func (c *Conversation) queryQuota() <-chan answer {
	out := make(chan answer, 1)
	if q := c.quotaSink(); q != nil && !q.Subscribed() {
		out <- answer{err: errNoSubscription}
		return out
	}
	p := c.proc
	if p == nil {
		if ask := c.tool().QueryQuota; ask != nil {
			q := c.quotaSink()
			go func() {
				snap, err := ask()
				if err != nil && q != nil && !q.Subscribed() {
					q.NotifyChanged()
					out <- answer{err: errNoSubscription}
					return
				}
				if err == nil && snap != nil && q != nil {
					q.Usage(*snap)
				}
				out <- answer{v: snap, err: err}
			}()
			return out
		}
		out <- answer{err: errNoProcess}
		return out
	}
	p.requestOr(usageRequest(), func(r bridgeproto.ControlResponseBody) {
		if !r.OK {
			if q := c.quotaSink(); q != nil && !q.Subscribed() {
				q.NotifyChanged()
				out <- answer{err: errNoSubscription}
				return
			}
			out <- answer{err: locales.Err("errNoQuotaAnswer", "detail", r.Error)}
			return
		}
		out <- answer{v: r.Result}
	}, func() { out <- answer{err: errNoProcess} })
	return out
}
