package conv

import (
	"cmp"
	"encoding/json"
	"path"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

var (
	errBlocked = locales.Err("errConvBlocked")
	errLoading = locales.Err("errHistoryLoading")
)

// Message 是 conv.send 的参数。Mode、AllowAll、Rules 是后台运行（定时任务、通知触发）这一条用的权限模式、全部放行开关和叠加的规则，用户自己发的不带。
// Steer 为真且当前正在回复时，发出后立即插话。
type Message struct {
	Text     string          `json:"text"`
	Images   []Image         `json:"images"`
	Files    []string        `json:"files"`
	Mode     string          `json:"mode"`
	AllowAll bool            `json:"allow_all,omitempty"`
	Rules    json.RawMessage `json:"rules"`
	Steer    bool            `json:"steer,omitempty"`
}

// empty：没有字（只有空白也算没有）、没有图、没有文件。
func (m Message) empty() bool {
	return strings.TrimSpace(m.Text) == "" && len(m.Images) == 0 && len(m.Files) == 0
}

// isExitCommand：这条消息只是 /exit 或 /quit（去掉首尾空白后），不带图片和文件。
func isExitCommand(text string, m Message) bool {
	return sessionproto.IsExitCommand(text, len(m.Images)+len(m.Files))
}

// sendMessage 发一条消息；回答进行中时排队，Claude Code 在下一个工具边界把它并进这一轮，没有可等的就在这一轮结束后另起一轮。
func (c *Conversation) sendMessage(client int, m Message) error {
	text := strings.TrimSpace(m.Text)
	switch {
	case text == "" && len(m.Images) == 0 && len(m.Files) == 0:
		return nil
	case c.blocked:
		return errBlocked
	case c.rewind != nil:
		return errRewinding
	}
	// /exit（别名 /quit，同 Claude Code 2.1.330 的 exit 命令）：照终端里那样结束进程，不发给 Claude Code
	// （它在 stream-json 下答「isn't available in this environment」），也不进会话记录。下次发消息时 --resume 接上
	if isExitCommand(text, m) {
		c.end()
		return nil
	}
	c.startedBy(client)
	// ! 开头的一行：直接执行命令并回放，随后由 shellIntoContext 交回上下文并触发模型接着回复
	if m.Mode == "" && !m.AllowAll && len(m.Images) == 0 && len(m.Files) == 0 && len(text) > 1 && text[0] == '!' {
		c.runShell(strings.TrimSpace(text[1:]), m.Text)
		return nil
	}
	if strings.TrimSpace(c.title) == "" {
		c.title = placeholderTitle(text, m, c.deps.Coord.langOf(client))
		c.autoName.arm(c.title)
	}
	p := c.authorize(m.Mode, m.AllowAll, m.Rules)
	if p == nil {
		return nil
	}
	wasBusy := c.busy
	out := c.stage(text, m.Images, m.Files)
	c.deliver(p, out)
	if wasBusy && m.Steer && !c.forkPending() {
		out.steer = true
		if c.inited {
			c.steerMessage(out.uuid)
		}
	}
	if m.Mode == "" && !m.AllowAll && len(m.Rules) == 0 {
		c.recordCommandUsage(text)
	}
	return nil
}

// placeholderTitle 是新对话第一句话截出来的临时标题，等 Claude Code 起好标题再换。只有图时用发消息的客户端的语言 lang 写「图片」。
func placeholderTitle(text string, m Message, lang string) string {
	first, _, _ := strings.Cut(text, "\n")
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
	mode, allow := normalizeMode(runMode), c.allow.user
	if mode == "" {
		mode = c.modes.forUser()
	}
	if c.def().Caps().AllowAll && (runMode != "" || runAllowAll || len(rules) > 0) {
		allow = runAllowAll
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
	// 后台运行的权限规则走 apply_flag_settings 的 permissions：和用户 settings.json 里的规则叠加，撤时只撤这一层；
	// 同时在核心侧同步记录手机工具拒绝表，供独立 MCP 入口实时拦截。
	c.setPhoneDenied(rules)
	if len(rules) == 0 {
		rules = json.RawMessage("null")
	}
	p.request(control("apply_flag_settings", "settings", map[string]any{"permissions": rules}), func(r controlResponse) {
		if r.ok() || p != c.proc {
			return
		}
		c.addControlError("应用权限规则失败", r.Error)
		c.changed()
	})
	return p
}

func (c *Conversation) switchMode(p *process, mode string) {
	c.switchModeWithRollback(p, mode, nil)
}

func (c *Conversation) switchModeWithRollback(p *process, mode string, onFail func()) {
	mode = normalizeMode(mode)
	prevProcess := c.modes.process
	if c.modes.switchTo(mode) {
		p.request(control("set_permission_mode", "mode", mode), func(r controlResponse) {
			if r.ok() || p != c.proc {
				return
			}
			if c.modes.process == mode {
				c.modes.process = prevProcess
			}
			if onFail != nil {
				onFail()
			}
			c.addControlError("切换权限模式失败", r.Error)
			c.changed()
		})
	}
}

func (c *Conversation) addControlError(action, detail string) {
	msg := action
	if d := strings.TrimSpace(detail); d != "" {
		msg += "：" + d
	}
	c.r.AddNotice(msg, true)
}

// stage：一条要发的消息先进列表（回答进行中时进排队，等 Claude Code 真正取走才进列表）。
func (c *Conversation) stage(text string, images []Image, files []string) *outgoing {
	m := &outgoing{uuid: newUUID(), text: text, images: orderImages(images, files), files: files}
	if c.busy {
		c.queued = append(c.queued, m)
	} else {
		m.item = c.r.AddUser(text, m.inlineImages(), files, m.uuid)
	}
	c.interruptRequested = false
	c.status = locales.Msg{}
	// 回答进行中排队的也算有动静（setBusy 只管一轮开始）
	c.lastActivity = c.deps.now()
	if !c.busy {
		c.startTurn()
	}
	c.changed()
	return m
}

func (c *Conversation) transmit(p *process, m *outgoing) {
	if p != c.proc {
		return
	}
	c.unsent = append(c.unsent, m)
	if c.session == "" && m.item != nil {
		c.unopened = append(c.unopened, m)
	}
	p.link.Send(m.line())
}

// runShell 执行输入栏里 ! 开头的命令（stream-json 的 bash_command）。回答进行中不收，原样放回输入框。
func (c *Conversation) runShell(command, typed string) {
	var refuse locales.Msg
	switch {
	case c.busy:
		refuse = locales.M("noticeShellWhileBusy")
	case c.shellInput != "":
		// Claude Code 同时只跑一条 ! 命令，第二条它答「Not run」：先在这里拦下，免得两条的命令和输出配错对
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
	c.setBusy()
	b, _ := json.Marshal(map[string]string{"type": "bash_command", "uuid": id, "command": command})
	p.link.Send(b)
	c.changed()
}

// interrupt 停止这一轮：排队的消息一并撤回放回输入框（和终端里按 Esc 一样），等着的请求一并拒绝。
func (c *Conversation) interrupt() {
	c.cancelPhone()
	p := c.proc
	// 改写的消息还在等 Claude Code 剪会话、没有交出去时，没有可打断的
	if p == nil || !c.busy || c.rewind != nil {
		return
	}
	for _, m := range c.queued {
		c.cancelQueued(m.uuid, true)
	}
	c.steeringUUID = ""
	c.interruptRequested = true
	p.request(control("interrupt", "cancel_queued", true, "reason", "interrupt"), nil)
	c.dismissPrompts()
	c.changed()
}

// cancelPhone：暂停、接管着的手机操作一并作废，否则放开后它会接着点下去。
func (c *Conversation) cancelPhone() {
	if c.deps.Coord.PhoneCancel != nil {
		c.deps.Coord.PhoneCancel(c.phoneHostEvent(""))
	}
}

// steer 立即插话，同终端里排队提示上的 send now：排队的消息马上交给 Claude Code，不必等手上的工具跑完。
// Claude Code 认 send_now 时由它决定怎么交：正在跑的工具能挪到后台就挪走，消息并进这一轮，这一轮不停（delivering）；
// 挪不了就停下这一轮，排队的消息接着开始（stopped、interrupted），这时才提示「已打断」。不认的只能发普通的 interrupt。
func (c *Conversation) steer() {
	if len(c.queued) == 0 {
		return
	}
	c.steerMessage(c.queued[0].uuid)
}

func (c *Conversation) steerNextPending() {
	if !c.inited || !c.busy || c.steeringUUID != "" {
		return
	}
	for _, m := range c.queued {
		if m.steer {
			c.steerMessage(m.uuid)
			return
		}
	}
}

func (c *Conversation) steerMessage(targetUUID string) {
	p := c.proc
	if p == nil || !c.busy || targetUUID == "" || c.steeringUUID != "" {
		return
	}
	idx := slices.IndexFunc(c.queued, func(m *outgoing) bool { return m.uuid == targetUUID })
	if idx < 0 {
		return
	}
	c.queued[idx].steer = false
	c.steeringUUID = targetUUID
	c.changed()
	if !c.sendNow {
		c.stopForSteer()
		p.request(control("interrupt"), nil)
		return
	}
	body := control("interrupt", "send_now", true, "message_uuid", targetUUID)
	p.request(body, func(r controlResponse) {
		var answer struct {
			SendNow string `json:"send_now"`
		}
		_ = json.Unmarshal(r.Response, &answer)
		switch answer.SendNow {
		case "delivering":
		case "stopped", "interrupted":
			if c.busy {
				c.stopForSteer()
			}
		default: // nothing_waiting（已经开始了，或已被撤回）、出错
			if c.steeringUUID == targetUUID {
				c.steeringUUID = ""
				c.steerNextPending()
			}
		}
		c.changed()
	})
}

// stopForSteer：插话停下了这一轮，以「已打断，先处理插话」收尾；等着的确认和手机操作一并作废。
func (c *Conversation) stopForSteer() {
	c.cancelPhone()
	c.interruptRequested = true
	c.dismissPrompts()
}

// cancelQueued 撤回一条排队的消息；recall 时放回输入框，否则丢掉。已被取走的撤不回，照常出现在列表里。
func (c *Conversation) cancelQueued(id string, recall bool) {
	if c.proc == nil || !slices.ContainsFunc(c.queued, func(m *outgoing) bool { return m.uuid == id }) {
		return
	}
	if recall {
		c.recalling[id] = true
	}
	c.proc.request(control("cancel_async_message", "message_uuid", id), nil)
}

// takeRecalled：输入框取走了撤回的消息。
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

// defaultModel 是选择器里 Claude Code 默认模型那一项，也是 set_model、--model 认的写法。
const defaultModel = "default"

// chooseModel：用户在这个对话里选了模型（空是默认模型），只管这个对话。新对话选默认就是不指定；
// 接着已有会话的要明说 default，否则 Claude Code 会照会话记录恢复原来的模型。
func (c *Conversation) chooseModel(value string) {
	prevModel, prevReported, prevEffort, prevReset := c.model, c.reportedModel, c.effort, c.effortReset
	nextModel := c.modelFor(value)
	c.model = nextModel
	// 上次 init 报的模型作废，下一轮的 init 再报实际用的
	c.reportedModel = ""
	if c.proc == nil {
		c.usage.ClearAppliedEffort()
	}
	effortCleared := false
	if c.effort != "" {
		if known, levels := c.modelSupportedEfforts(value); known && !slices.Contains(levels, c.effort) {
			c.effort = ""
			effortCleared = true
			if c.proc == nil {
				c.effortReset = true
			}
			c.saveSessionEffort()
		}
	}
	if p := c.proc; p != nil {
		p.request(control("set_model", "model", cmp.Or(value, defaultModel)), func(r controlResponse) {
			if r.ok() || p != c.proc {
				return
			}
			if sameModel(c.model, nextModel) {
				c.model = prevModel
				c.reportedModel = prevReported
				if effortCleared && c.effort == "" {
					c.effort = prevEffort
					c.effortReset = prevReset
					c.saveSessionEffort()
					p.request(control("apply_flag_settings", "settings", map[string]any{"effortLevel": prevEffort}), nil)
					c.querySettings(p)
				}
			}
			c.addControlError("切换模型失败", r.Error)
			c.changed()
		})
		if effortCleared {
			p.request(control("apply_flag_settings", "settings", map[string]any{"effortLevel": nil}), nil)
		}
		c.queryUsage(p)
	}
	c.changed()
}

func (c *Conversation) modelSupportedEfforts(model string) (known bool, levels []string) {
	if model == "" || model == defaultModel {
		return false, nil
	}
	if sessionproto.IsOrchestratorModel(model) {
		return true, []string{}
	}
	if len(c.models) == 0 {
		return false, nil
	}
	var list []struct {
		Value                 string   `json:"value"`
		ResolvedModel         string   `json:"resolvedModel"`
		SupportsEffort        *bool    `json:"supportsEffort"`
		SupportedEffortLevels []string `json:"supportedEffortLevels"`
	}
	if json.Unmarshal(c.models, &list) != nil {
		return false, nil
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
	if known, levels, matched := matchModel(model); matched {
		return known, levels
	}
	if base, _, ok := sessionproto.SplitEffortVariant(model); ok {
		if known, levels, matched := matchModel(base); matched {
			return known, levels
		}
	}
	return false, nil
}

// modelFor 是选了 value（空或 "default" 是默认模型）以后 c.model 该是的样子，见 chooseModel。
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

// resumed：接着已有的会话（打开时有会话号）。
func (c *Conversation) resumed() bool { return c.openedSession != "" }

// Choices 是客户端替一个还没有会话号的对话（新对话、还没发过消息的分支）记着的、在里面选的模型、思考强度和权限模式，
// 以及定时任务、数字助理预设的追加说明（conv.preset 的 hint），每次 conv.open 都带上（choices）。
// 值的写法同 conv.model、conv.effort、conv.mode 的 value；nil 是没选过，空串是选回默认。
//
// 这时选的只在核心的内存里：核心收掉没人拿着的对话、换了核心，或者选的那次请求没送到（连接刚好断着），选择就没了，
// 客户端重新打开时靠它补回来。有了会话号以后进程已经按选的起过，之后 Claude Code 照会话记录接着，不再看它。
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
}

// chooseHarness 在对话尚未开始时切换引擎（claude / agy）。
func (c *Conversation) chooseHarness(value string) error {
	if c.session != "" || len(c.r.Items) > 0 || c.proc != nil || c.busy || c.fork != nil {
		return locales.Err("errHarnessLocked")
	}
	next := sessionproto.NormalizeHarness(value)
	if next == c.harness {
		return nil
	}
	c.harness = next
	c.setCommands(c.deps.Store.Commands.recallRawFor(c.harness, c.cwd))
	c.models = nil
	if fn := c.tool().CachedModels; fn != nil {
		c.models = fn()
	}
	c.model = nil
	c.reportedModel = ""
	c.effort = ""
	c.effortReset = false
	c.usage.ClearAppliedEffort()
	c.modes.user = ""
	c.agent = ""
	c.sandbox = false
	c.allow.user = false
	c.changed()
	return nil
}

// restoreChoices：打开时照客户端记着的选择定下来，和现在的一样的不动（不重复问用量、发控制请求）。已有会话号的不看。
func (c *Conversation) restoreChoices(ch Choices) {
	if c.session != "" {
		return
	}
	if v := ch.Harness; v != nil && len(c.r.Items) == 0 && c.proc == nil && !c.busy && c.fork == nil {
		_ = c.chooseHarness(*v)
	}
	if v := ch.Model; v != nil && !sameModel(c.modelFor(*v), c.model) {
		c.chooseModel(*v)
	}
	if v := ch.Effort; v != nil && *v != c.effort {
		c.chooseEffort(*v)
	}
	if v := ch.Mode; v != nil && *v != c.modes.user {
		c.chooseMode(*v)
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
// 未连接进程期间从显式覆盖切回默认时记录 effortReset，以便接回空闲托管进程时下发 effortLevel: null 解除旧覆盖。
func (c *Conversation) chooseEffort(value string) {
	prevEffort, prevReset := c.effort, c.effortReset
	c.effort = value
	if c.proc == nil {
		if value == "" && prevEffort != "" {
			c.effortReset = true
			c.usage.ClearAppliedEffort()
		} else if value != "" {
			c.effortReset = false
		}
	} else {
		c.effortReset = false
	}
	c.saveSessionEffort()
	c.changed()
	p := c.proc
	if p == nil {
		return
	}
	var level any
	if value != "" {
		level = value
	}
	p.request(control("apply_flag_settings", "settings", map[string]any{"effortLevel": level}), func(r controlResponse) {
		if r.ok() || p != c.proc {
			return
		}
		if c.effort == value {
			c.effort = prevEffort
			c.effortReset = prevReset
			c.saveSessionEffort()
		}
		c.addControlError("调整思考强度失败", r.Error)
		c.changed()
	})
	c.querySettings(p)
}

// chooseMode：用户在输入栏选的权限模式，只管这个对话，之后按它跑（后台运行这一轮剩下的部分也是）。
func (c *Conversation) chooseMode(value string) {
	value = normalizeMode(value)
	prevUser := c.modes.user
	c.modes.user = value
	if p := c.proc; p != nil {
		c.switchModeWithRollback(p, value, func() {
			if c.modes.user == value {
				c.modes.user = prevUser
			}
		})
	}
	c.changed()
}

// preset：定时任务、数字助理给这个对话定的模型、思考强度和追加给系统提示的说明（下次起进程时生效）；空的那项照旧。
func (c *Conversation) preset(model, effort, hint string) {
	c.launchHint = hint
	if model != "" {
		prevModel := c.model
		nextModel := &model
		c.model = nextModel
		if p := c.proc; p != nil {
			p.request(control("set_model", "model", model), func(r controlResponse) {
				if r.ok() || p != c.proc {
					return
				}
				if sameModel(c.model, nextModel) {
					c.model = prevModel
				}
				c.addControlError("切换模型失败", r.Error)
				c.changed()
			})
		}
	}
	if effort != "" {
		c.chooseEffort(effort)
	}
	c.changed()
}

// compact 一键压缩：和在输入框里发 /compact 一样，只是列表里不留这条命令。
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
	c.startTurn()
	p.link.Send(userLine(newUUID(), []map[string]string{{"type": "text", "text": "/compact"}}))
	c.changed()
	return nil
}

// prepare 只把进程起好、不发消息，好让 commands、models 在第一次发消息前就有（输入斜杠命令、看模型清单时）。
// 已有进程、会话被别处占着、历史还在载入、正在剪会话时什么也不做；起不来时和发消息时一样在列表里说明原因。
// 起好的进程闲着，没人拿着时照常满 releaseAfter 断开。
func (c *Conversation) prepare(client int) {
	if c.proc != nil || c.blocked || c.loadingHistory || c.rewind != nil {
		return
	}
	c.startedBy(client)
	c.ensureProcess(c.modes.forUser())
}

// stopTask 停掉后台任务 id；结果看随后的 task_updated、task_notification。
func (c *Conversation) stopTask(id string) {
	p := c.proc
	if p == nil {
		return
	}
	c.tasks.StopRequested(id)
	p.request(control("stop_task", "task_id", id), func(r controlResponse) {
		if c.tasks.StopAnswered(id, raw(r)) {
			c.changed()
		}
	})
	c.changed()
}

// taskOutput 读后台命令、监视器 id 输出的最后 8 KiB；应答到了从返回的通道里给出来（进程不在时马上给 nil）。
func (c *Conversation) taskOutput(id string) <-chan answer {
	out := make(chan answer, 1)
	p := c.proc
	if p == nil {
		out <- answer{}
		return out
	}
	p.request(control("get_task_output", "task_id", id), func(r controlResponse) {
		o := tasks.ParseOutput(raw(r))
		o.Text = tasks.PlainTerminalText(o.Text)
		out <- answer{v: o}
	})
	return out
}

var errNoProcess = locales.Err("errNoProcess")

// errNoSubscription 是 conv.quota 时这台主机在用中转或登录已经结束，没有订阅额度可问（出错应答的 code 是 sessionproto.CodeNoSubscription）。
var errNoSubscription = locales.Err("errNoSubscription")

// usageRequest 是问订阅额度的控制请求：skip_behaviors 让 Claude Code 不去扫本机的会话记录，只取额度。
func usageRequest() map[string]any { return control("get_usage", "skip_behaviors", true) }

// queryQuota 借这个对话开着的进程问一次所在主机的订阅额度（get_usage），应答里的 response 原样交回客户端。进程没等到
// 应答就结束时答 errNoProcess，同没有进程（客户端改请核心自己问）。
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
				raw, err := ask()
				if err == nil && q != nil {
					q.Usage(raw)
				}
				out <- answer{v: raw, err: err}
			}()
			return out
		}
		out <- answer{err: errNoProcess}
		return out
	}
	p.requestOr(usageRequest(), func(r controlResponse) {
		if !r.ok() {
			out <- answer{err: locales.Err("errNoQuotaAnswer", "detail", r.Error)}
			return
		}
		out <- answer{v: r.Response}
	}, func() { out <- answer{err: errNoProcess} })
	return out
}
