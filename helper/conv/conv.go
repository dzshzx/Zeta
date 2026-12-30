// Package conv 是核心进程里的对话：一个对话的状态（聊天条目、这一轮、排队的消息、等用户回应的请求、后台任务、用量），
// 背后的 CLI 进程（由 helper/host 的 host-run 托管，经 host.sock 接上），和推给客户端的消息。
//
// 每个对话的状态只在它自己的 goroutine 里改：外面（客户端的请求、托管进程的输出、定时器）都经 do 排进来，按到达顺序处理。
package conv

import (
	"encoding/json"
	"maps"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// publishDelay：托管进程的输出攒多久推一次。流式回答时每推一次客户端就要重排一次版，
// 回答的字由客户端的逐字显现平滑带出来，合并得粗一点看不出来；远程主机上也省流量。
// 所有持有者都不在前台观看（options.away）时放宽到 awayPublishDelay，降低移动网络射频唤醒。
const (
	publishDelay     = 100 * time.Millisecond
	awayPublishDelay = 2 * time.Second
)

// Send 把一条消息发给一个客户端（编号由核心定）。要在调用时就编成 JSON：消息里的条目之后还会在对话的 goroutine 里改。
type Send func(client int, msg any)

type clientCursor struct {
	slot          string
	fence         uint64
	lastState     map[string]json.RawMessage
	published     publishedItems
	lastPush      time.Time
	dirty         bool
	needFullItems bool
	pendingSync   *sessionproto.SyncHint
}

type Conversation struct {
	ID string

	deps Deps
	send Send
	in   chan func()
	quit chan struct{}
	done chan struct{}
	once sync.Once
	bg   sync.WaitGroup

	cwd     string
	title   string
	preview string // 首条消息，仅用于显示
	harness string
	session string
	file    string

	r              *transcript.Reducer
	answerImages   map[*transcript.Item]answerImageStamp
	convLinks      map[*transcript.Item]convLinkStamp
	epochGen       uint64
	itemHashes     map[itemHashKey]itemHashVal
	dirty          bool
	flushTimer     *time.Timer
	awayFlushTimer *time.Timer
	cursors        map[int]*clientCursor
	lastActiveBg   bool
	urgentFlush    bool

	busy                   bool
	turnStartedAt          int64 // 本轮开始（忙碌由假变真）的主机 Unix 毫秒；接回进程时不知道，为 0
	turnActive             bool
	status                 locales.Msg             // 等待指示旁的一句（正在压缩、正在重试），没有时 Key 为空；推送见 stateFields
	blocked                bool                    // 会话正被 Zeta 之外的 CLI 进程占着
	occupant               *sessionproto.Occupancy // blocked 时占着会话的那个进程的样子，还没查到时为 nil（occupant.go）
	watchingOccupant       bool
	blockedRecord          recordStamp
	loadingHistory         bool
	afterHistory           []func(error) // 打开会话期间收到的发送请求，按到达顺序执行
	earlier                int
	earlierAnchor          string // 已载入那段之前的一行（uuid），要更早一页时交回去
	earlierFile            string // 还没载入的那段在哪份会话记录里（分支是原会话的）
	earlierLoading         bool
	todoSeed               []*transcript.Step // 没载入的更早历史里的清单工具调用（读历史时给的 todo_seed）还原成的工具步骤，任务清单先套用它们
	livePlan               livePlanState      // 仅存于内存的实时计划（如 Antigravity 不落盘 ACP plan 通知），有效时优先喂给 conv.state.todos
	swarm                  swarmObserver
	agentTree              agentTreeObserver
	liveUsage              liveUsageState
	queued                 []*outgoing
	steeringUUID           string
	recalled               *outgoing
	interruptRequested     bool
	shellCommands          map[string]bool // 在跑的 ! 命令（bash_command 的 uuid）：它们没有 result
	shellInput             string          // 回放出来、还没等到输出的 ! 命令那一行（<bash-input>…）
	contextNotes           map[string]bool // 交回去只进上下文的 ! 命令那一行（shouldQuery 为假的用户消息的 uuid）：它不算一轮
	inFlight               []*outgoing     // 已离开排队列表，尚在等开始回执或新会话号，按发送顺序排列
	hookSeen               map[string]bool // 这个会话的记录里已有的 hook 附加上下文（HookContextKey），见 hookcontext.go
	prompts                []*prompt.Prompt
	delegatedPrompts       []*prompt.Prompt // 独立代理审批表投影：与 c.prompts / waiting 态 / dismissPrompts 彻底隔离
	delegatedTaskID        string           // 非空时表示本对话是核心托管的单层只读跨工具委派子会话
	delegatedParentSession string
	delegatedRound         int
	delegatedGeneration    int
	delegatedTurnRound     int // 当前正在执行的委派轮次/代次（随 transmit 推进，避免旧轮迟到中断误杀新轮）
	delegatedTurnGen       int
	delegatedProfile       *delegatedLaunchProfile
	delegatedDenial        delegatedDenialState
	delegatedMainReplyID   string // 主会话最近一条非子代理 assistant/stream 消息 ID（供委派拒绝推进比对，避免被子代理污染）
	delegatedLastErr       string // 本轮最近一次真实终态/上游 API 错误原文（与渲染层通知解耦）
	delegatedWaitingDrain  bool   // 委派子会话主轮已完成但仍在等待嵌套后台子代理排水
	exitingProcess         bool   // closeProcess/onExit/handedAway 清理期间避免 turnFinished(interrupted) 与 DelegatedExited 竞态
	closing                bool   // sweep 判定 releasable 为真后置位，阻止回收空窗期内被复接拉起新进程
	leaseCount             int    // 核心租约计数：>0 时不被 sweep 闲置回收
	coreHeldPeers          map[string]*coreHeldPeer
	allowPeerAlways        bool
	peerHopCount           int             // 无人工介入时的连续自动跨对话触发跳数，用于防止互发死循环
	inFlightPeers          map[string]bool // drainQueuedPeers 异步等 InputAck 期间在途的 (session\x00msgID) 集合，防重入双发
	launchHint             string
	liveOutputReducer      *transcript.Reducer
	liveOutputActive       map[*transcript.Step]*transcript.Item
	liveOutputRev          map[*transcript.Item]int
	liveOutputBg           map[string]bool
	phoneGUIHints          map[string]string

	model              *string // 这个对话指定的模型；nil 是不指定
	reportedModel      string  // CLI 报的、实际在用的模型
	switchedInTerminal string
	effort             string // 这个对话显式覆盖的思考强度；空串为跟随默认
	effortTouched      bool   // 历史加载完成前用户已调整思考强度，阻止延迟返回的历史记录回填旧的 applied_effort
	modelGen           uint64 // 模型/强度/模式变更代际，用于丢弃晚到的 set_config_option 过期回包
	effortGen          uint64
	modeGen            uint64
	speed              speed
	configOptions      []bridgeproto.ConfigOption // ACP 动态下发的会话配置项（能力 1）
	lastStopReason     string                     // 本轮或上一轮的原生 stop_reason（能力 2）
	agent              string
	extraDirs          []string
	sandbox            bool
	modes              modes
	configPermissions  map[string]string
	configPermsMeta    *bridgeproto.ConfigPermissionsMeta
	allow              allowAll
	rawCommands        json.RawMessage
	commands           json.RawMessage
	models             json.RawMessage
	usage              *usage.Tracker
	tasks              *tasks.Board
	backgroundTasks    int

	proc      *process
	lastReply string // 最近一条回复的消息 id，手机工具据此换控件编号
	// openedSession 是打开时接着的会话号：接着已有会话时选默认模型要明说 default
	openedSession            string
	stepInjectNonCancellable bool // 当前引擎单步插话需提前递入子进程内部信箱，等待期间不可单条撤回/删除（Codex、Antigravity）
	inited                   bool // 这个进程是否已收到 initialize 应答或首帧 system/init
	awaitingFirst            bool
	autoName                 *autoTitle
	userRenamed              bool
	subagents                subagentObserver
	taskOutputs              map[string]*taskOutputWatch

	forkSource string
	fork       *forkState

	options map[int]Options
	starter int
	device  Device // starter 是哪台设备（Deps.Coord.ClientDevice）；原子同步到托管元信息见 device.go
	// syncedMeta 记录上次已同步到托管进程的元信息，仅在有变化时做一次原子更新
	syncedMeta struct {
		title      string
		key        string
		userMode   string
		userEffort string
		allowAll   bool
		device     Device
		valid      bool
	}
	holders        map[int]string
	deniedAllPhone bool            // 当前回合 conv.send 的 rules 是否整服禁用手机工具
	deniedPhone    map[string]bool // 当前回合 conv.send 的 rules 禁用的手机工具短名集合
	deniedAllPeer  bool            // 当前回合 conv.send 的 rules 是否整服禁用跨对话互通工具
	deniedPeer     map[string]bool // 当前回合 conv.send 的 rules 禁用的跨对话互通工具短名集合
	idleFrom       time.Time       // 没人拿着、又闲着的起点；不是这样时为零

	turnEnd             int64  // 最后一轮结束的时刻（Unix 毫秒）
	turnOutcome         string // 最后一轮结束的结局（done、stopped、failed、interrupted）
	turnPreview         string // 最后一轮回复（或出错提示）的纯文本预览，供系统通知使用
	nextSuggestion      string // 本轮结束后给空输入框的下一句建议（无条件在 conv.state 中输出，清空时显式发出 ""）
	turnSuggestion      string // 当前轮次最后一个非空文本块抽取到的候选下一句建议
	turnIsCompact       bool   // 当前轮次是否为 /compact 压缩轮
	turnSuppressSuggest bool
	lastTurnID          string
	suggestGen          uint64
	suggestPending      bool
	suggestMsgID        string // 当前流式消息 ID（供 ContentDeltaBody 缺省 MessageID 时回落）
	suggestStreams      map[suggestStreamKey]*suggestStreamEntry
	suggestStreamOrder  []suggestStreamKey
	reported            Activity
	reportedSession     string

	attachAfterHistory *Hosted // 接回的托管进程，历史载完再接上

	// lastActivity 是最近一次有动静的时刻（Unix 毫秒）：发出消息、一轮开始、输出改了列表、重试、压缩。客户端据此显示「已等待 N 秒」
	lastActivity int64
	mgr          *Manager
	stateRefs    *stateRefCache
	isFenceStale func(client int, slot string, fence uint64) bool
}

// Options 是客户端按连接给出的会话推送与进程附加设置（见 docs/core.md 的 options）。
type Options struct {
	Env          map[string]string `json:"env"`
	SystemPrompt string            `json:"system_prompt"`
	// ImageRefs：推给这个客户端的条目里实时收到的图只带 key、不带原文，要看时用 conv.image 取（images.go）
	ImageRefs bool `json:"image_refs"`
	// Away：这个客户端当前不在前台观看对话；单客户端独立按 awayPublishDelay 节流推送，全员 Away/Silent 时暂停磁盘轮询
	Away bool `json:"away"`
	// Silent：这个客户端当前处于息屏静默态，暂停流式 conv.items 与非紧急 conv.state，仅即时放行关键状态与 turnFinished
	Silent bool `json:"silent"`
	// LeanSteps：推给这个客户端的工具步骤和确认请求只带轻量摘要，完整参数按需经 conv.tool_detail 取
	LeanSteps bool `json:"lean_steps"`
	// StateRefs：同一连接按摘要复用已登记的命令和模型列表，超出容量的新列表直接发送原文。
	StateRefs bool `json:"state_refs"`
}

// Spec 是打开一个对话时给的。
type Spec struct {
	Session                string // 接着已有的会话时是它的会话号
	File                   string
	Cwd                    string
	Title                  string
	Preview                string
	Harness                string
	Blocked                bool                    // 打开时会话正被 Zeta 之外的进程占着：输入栏先锁着，等 conv.handoff 或那边自己退出
	Occupant               *sessionproto.Occupancy // Blocked 时已经查到的那边的样子
	attach                 *Hosted                 // 接回的托管进程（Manager.Adopt）
	delegatedTaskID        string                  // Adopt 复接委派子会话时在首帧重放前就绪，确保 Pending 审批同步到父会话
	delegatedParentSession string
	delegatedRound         int
	delegatedGeneration    int
	delegatedTurnRound     int
	delegatedTurnGen       int
	delegatedDenial        delegatedDenialState
	delegatedWaitingDrain  bool
	leaseCount             int
	mgr                    *Manager
	stateRefs              *stateRefCache                                   // 同连接跨对话复用的 conv.state 静态字段缓存
	isFenceStale           func(client int, slot string, fence uint64) bool // 槽位令牌过期判定（Manager 注入）
}

// New 建一个对话并开始它的 goroutine；有会话记录时先在后台载入历史。
func New(id string, spec Spec, deps Deps, send Send) *Conversation {
	harness, err := sessionproto.ParseHarness(spec.Harness)
	if err != nil {
		harness = sessionproto.DefaultNewHarness()
	}
	stateRefs := spec.stateRefs
	if stateRefs == nil {
		stateRefs = newStateRefCache()
	}
	c := &Conversation{
		ID: id, deps: deps, send: send, in: make(chan func(), 256), quit: make(chan struct{}), done: make(chan struct{}),
		cwd: spec.Cwd, title: spec.Title, preview: spec.Preview, harness: harness, session: spec.Session, file: spec.File, openedSession: spec.Session,
		awaitingFirst: spec.Session == "" && spec.File == "" && spec.attach == nil,
		r:             transcript.New(""), shellCommands: map[string]bool{}, contextNotes: map[string]bool{},
		options: map[int]Options{}, holders: map[int]string{},
		cursors:                map[int]*clientCursor{},
		tasks:                  tasks.New(),
		delegatedTaskID:        spec.delegatedTaskID,
		delegatedParentSession: spec.delegatedParentSession,
		delegatedRound:         spec.delegatedRound,
		delegatedGeneration:    spec.delegatedGeneration,
		delegatedTurnRound:     spec.delegatedTurnRound,
		delegatedTurnGen:       spec.delegatedTurnGen,
		delegatedDenial:        spec.delegatedDenial,
		delegatedWaitingDrain:  spec.delegatedWaitingDrain,
		leaseCount:             spec.leaseCount,
		mgr:                    spec.mgr,
		turnEnd:                deps.readStateTurnEnd(spec.Session),
		stateRefs:              stateRefs, isFenceStale: spec.isFenceStale,
	}
	c.usage = c.newUsageTracker()
	c.initObservers()
	c.modes.defaultMode = c.defaultModeFunc()
	c.modes.normalize = func(mode string) string { return c.def().NormalizeMode(mode) }
	c.setCommands(deps.Store.Commands.recallRawFor(harness, spec.Cwd))
	if fn := c.tool().CachedModels; fn != nil {
		c.models = fn()
	}
	if spec.Blocked {
		c.block(spec.Occupant)
	}
	if spec.attach != nil {
		c.adopt(spec.attach)
	} else if explicit := deps.Store.Efforts.Get(spec.Session); sessionproto.ValidEffort(harness, explicit) {
		c.effort = explicit
	}
	if spec.File != "" {
		c.loadingHistory = true
	}
	go c.loop()
	if spec.File != "" {
		go c.loadHistory(spec.File, spec.Title == "")
	}
	return c
}

func (c *Conversation) initObservers() {
	c.swarm = newSwarmObserver(swarmHost{
		do:      c.do,
		bgAdd:   c.bg.Add,
		bgDone:  c.bg.Done,
		poll:    c.deps.Poll,
		session: func() string { return c.session },
		reader:  func() func(string) *sessionproto.SwarmSnapshot { return c.tool().Swarm },
		context: func() (bool, bool, bool, int) {
			return c.proc != nil, c.busy, c.allHoldersAway(), len(c.holders)
		},
		allSilent: c.allHoldersSilent,
		isSilent:  c.isClientSilent,
		holderName: func(client int) (string, bool) {
			name, ok := c.holders[client]
			return name, ok
		},
		send:      c.send,
		onChanged: c.changed,
		onLiveUsage: func(stateChanged bool) {
			if stateChanged {
				c.refreshLiveUsage()
			} else {
				c.syncLiveUsagePoll()
			}
		},
		onSnapshot: func(snap *sessionproto.SwarmSnapshot) {
			c.subagents.syncSwarm(snap)
		},
	})
	c.agentTree = newAgentTreeObserver(agentTreeHost{
		do:          c.do,
		bgAdd:       c.bg.Add,
		bgDone:      c.bg.Done,
		poll:        c.deps.Poll,
		session:     func() string { return c.session },
		allSessions: func() []string { return c.subagents.allSessions() },
		reader:      c.mergedAgentTreeReader,
		context: func() (bool, bool, bool, bool, bool, int) {
			return c.proc != nil, c.busy, c.loadingHistory, c.blocked, c.allHoldersAway(), len(c.holders)
		},
		allSilent: c.allHoldersSilent,
		isSilent:  c.isClientSilent,
		holderName: func(client int) (string, bool) {
			name, ok := c.holders[client]
			return name, ok
		},
		send:      c.send,
		onChanged: c.changed,
		onLiveUsage: func(stateChanged bool) {
			if stateChanged {
				c.refreshLiveUsage()
			} else {
				c.syncLiveUsagePoll()
			}
		},
		onSnapshot: func(snap *sessionproto.AgentTreeSnapshot) {
			c.subagents.syncAgentTree(snap)
		},
	})
	c.subagents = newSubagentObserver(subagentHost{
		do:          c.do,
		bgAdd:       c.bg.Add,
		bgDone:      c.bg.Done,
		now:         c.deps.now,
		send:        c.send,
		cwd:         func() string { return c.cwd },
		home:        c.deps.Store.Home,
		fileVersion: c.deps.Store.FileVersion,
		sessionFile: c.deps.Store.sessionFile,
		reader:      func() func(SubagentRequest) (SubagentResult, error) { return c.deps.Store.Subagent },
		sessions: func() []string {
			var out []string
			for _, s := range []string{c.session, c.forkSource} {
				if s != "" {
					out = append(out, s)
				}
			}
			return out
		},
		holderName: func(client int) (string, bool) {
			name, ok := c.holders[client]
			return name, ok
		},
		holderOpts: func(client int) Options { return c.options[client] },
		mainItems:  func() []*transcript.Item { return c.r.Items },
		subagentID: func(toolUseID string) string { return c.r.SubagentID(toolUseID) },
		hasTask: func(id string) bool {
			for _, t := range c.tasks.Tasks() {
				if t.ID == id {
					return true
				}
			}
			return false
		},
		runState:        func() (bool, bool, int) { return c.proc != nil, c.busy, c.activeBackgroundCount() },
		lookupSwarm:     c.swarm.lookupMember,
		lookupAgentTree: c.agentTree.lookupNode,
		lookupDelegated: c.lookupDelegatedSubagent,
		onMarkSubagent: func(toolUse, taskID string) {
			if c.r.MarkSubagent(toolUse, taskID) {
				c.changed()
			}
		},
	})
}

func (c *Conversation) loop() {
	defer close(c.done)
	for {
		var hostEvents <-chan host.Event
		var proc *process
		if c.proc != nil {
			proc = c.proc
			hostEvents = proc.events
		}
		select {
		case f := <-c.in:
			f()
		case ev, ok := <-hostEvents:
			if !ok {
				if c.proc == proc {
					proc.events = nil
				}
				continue
			}
			c.onHostEvent(proc, ev)
		case <-c.quit:
			if c.awayFlushTimer != nil {
				c.awayFlushTimer.Stop()
				c.awayFlushTimer = nil
			}
			c.swarm.stopPoll()
			c.agentTree.stopPoll()
			c.subagents.stopTimers()
			c.stopLiveUsagePoll()
			return
		}
	}
}

func (c *Conversation) do(f func()) {
	select {
	case c.in <- f:
	case <-c.quit:
	}
}

// Call 在对话的 goroutine 里跑 f，等它跑完返回结果；跑完马上把变化推出去。
// 当对话已被 sweep 置为 closing 或已退出时返回 errClosed，且保证返回 errClosed 时 f 未曾执行。
func (c *Conversation) Call(f func() (any, error)) (any, error) {
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	c.do(func() {
		if c.closing {
			done <- result{nil, errClosed}
			return
		}
		v, err := f()
		c.flush()
		done <- result{v, err}
	})
	select {
	case r := <-done:
		return r.v, r.err
	case <-c.quit:
		<-c.done
		select {
		case r := <-done:
			return r.v, r.err
		default:
			return nil, errClosed
		}
	}
}

func (c *Conversation) close() {
	c.once.Do(func() { close(c.quit) })
	<-c.done
}

func (c *Conversation) allHoldersAway() bool {
	if len(c.holders) == 0 {
		return false
	}
	for client := range c.holders {
		o := c.options[client]
		if !o.Away && !o.Silent {
			return false
		}
	}
	return true
}

func (c *Conversation) allHoldersSilent() bool {
	if len(c.holders) == 0 {
		return false
	}
	for client := range c.holders {
		if !c.options[client].Silent {
			return false
		}
	}
	return true
}

func (c *Conversation) isClientSilent(client int) bool {
	return c.options[client].Silent
}

func (c *Conversation) anyHolderAwayOrSilent() bool {
	for client := range c.holders {
		o := c.options[client]
		if o.Away || o.Silent {
			return true
		}
	}
	return false
}

func (c *Conversation) publishDelay() time.Duration {
	if c.allHoldersAway() {
		return awayPublishDelay
	}
	if c.deps.PublishDelay > 0 {
		return c.deps.PublishDelay
	}
	return publishDelay
}

func (c *Conversation) changed() {
	c.dirty = true
	if c.flushTimer == nil {
		c.flushTimer = time.AfterFunc(c.publishDelay(), func() { c.do(c.flush) })
	}
}

// changedUrgent 记下关键状态变化（如等待用户确认）：存在后台或静默客户端时立刻推出不延迟，避免提醒被节流。
func (c *Conversation) changedUrgent() {
	if c.anyHolderAwayOrSilent() {
		c.urgentFlush = true
		c.flush()
		return
	}
	c.changed()
}

func (c *Conversation) flush() {
	if !c.allHoldersSilent() {
		c.syncRichItems()
	}
	c.flushSynced()
}

func (c *Conversation) syncRichItems() {
	c.syncHostMeta()
	c.syncAnswerImages()
	c.syncConversationLinks()
}

func (c *Conversation) flushSynced() {
	if c.flushTimer != nil {
		c.flushTimer.Stop()
		c.flushTimer = nil
	}
	urgent := c.urgentFlush
	c.urgentFlush = false
	c.dirty = false
	c.syncLiveOutputSteps()
	c.markRounds()
	c.reportActivity()
	activeBg := c.activeBackgroundCount() > 0
	activeBgToggled := activeBg != c.lastActiveBg
	c.lastActiveBg = activeBg
	if len(c.holders) == 0 {
		return
	}
	var nowState map[string]json.RawMessage
	getNowState := func() map[string]json.RawMessage {
		if nowState == nil {
			nowState = c.stateFields()
		}
		return nowState
	}
	now := time.UnixMilli(c.deps.now())
	for client, name := range c.holders {
		c.flushClient(client, name, c.options[client], getNowState, now, urgent, activeBgToggled)
	}
}

func (c *Conversation) cursorFenceStale(client int, cur *clientCursor) bool {
	if cur == nil || cur.slot == "" || cur.fence == 0 || c.isFenceStale == nil {
		return false
	}
	return c.isFenceStale(client, cur.slot, cur.fence)
}

func (c *Conversation) flushClient(
	client int,
	name string,
	opts Options,
	getNowState func() map[string]json.RawMessage,
	now time.Time,
	urgent, activeBgToggled bool,
) {
	cur := c.cursors[client]
	if cur == nil {
		c.initClientSnapshot(client, name, opts, getNowState(), now, nil, "", 0)
		return
	}
	if c.cursorFenceStale(client, cur) {
		return
	}
	if opts.Silent {
		c.flushSilentClient(client, name, opts, cur, getNowState(), activeBgToggled)
		return
	}
	if opts.Away && !urgent && !cur.lastPush.IsZero() && now.Sub(cur.lastPush) < awayPublishDelay {
		cur.dirty = true
		c.scheduleAwayFlush()
		return
	}
	c.pushClientDelta(client, name, opts, cur, getNowState(), now)
}

func (c *Conversation) flushSilentClient(
	client int,
	name string,
	opts Options,
	cur *clientCursor,
	nowState map[string]json.RawMessage,
	activeBgToggled bool,
) {
	delta := stateDeltaFrom(cur.lastState, nowState)
	if len(delta) > 0 {
		if crit := filterSilentState(delta, activeBgToggled); len(crit) > 0 {
			cur.lastState = maps.Clone(cur.lastState)
			for k, v := range crit {
				cur.lastState[k] = v
			}
			c.sendStateToClient(client, name, crit, opts)
		}
	}
	cur.dirty = true
}

func (c *Conversation) pushClientDelta(
	client int,
	name string,
	opts Options,
	cur *clientCursor,
	nowState map[string]json.RawMessage,
	now time.Time,
) {
	if c.cursorFenceStale(client, cur) {
		return
	}
	if cur.pendingSync != nil {
		if c.loadingHistory {
			if delta := stateDeltaFrom(cur.lastState, nowState); len(delta) > 0 {
				var deferredTurnEnd json.RawMessage
				if c.turnEnd > 0 {
					if rawTE, ok := delta["turn_end"]; ok {
						deferredTurnEnd = rawTE
						delete(delta, "turn_end")
					}
				}
				if len(delta) > 0 {
					cur.lastState = stateWithoutDeferredTurnEnd(cur.lastState, nowState, deferredTurnEnd != nil)
					c.sendStateToClient(client, name, delta, opts)
				}
			}
			cur.dirty = false
			return
		}
		hint := cur.pendingSync
		cur.pendingSync = nil
		c.applySyncStateFields(client, name, opts, cur, nowState, hint, false, now)
		return
	}
	delta := stateDeltaFrom(cur.lastState, nowState)
	var itemDelta *itemsMsg
	if !cur.needFullItems {
		itemDelta = cur.published.delta(c.r.Items)
	}
	if _, hasLoading := delta["loading_history"]; hasLoading && !c.loadingHistory && !cur.needFullItems && itemDelta == nil {
		epoch, digest, prevDigest, _ := c.syncState(opts, 0, itemsFor(opts, c.r.Items))
		delta["items_sync"] = raw("unchanged")
		delta["items_epoch"] = raw(epoch)
		delta["items_digest"] = raw(digest)
		delta["items_prev_digest"] = raw(prevDigest)
	}
	// 本次推送含 conv.items 时，把正数 turn_end 延后到 conv.items 之后下发，防止客户端尚未收到回复正文就提前自动标已读。
	hasItems := cur.needFullItems || itemDelta != nil
	var deferredTurnEnd json.RawMessage
	if hasItems && c.turnEnd > 0 {
		if rawTE, ok := delta["turn_end"]; ok {
			deferredTurnEnd = rawTE
			delete(delta, "turn_end")
		}
	}
	if len(delta) > 0 {
		cur.lastState = stateWithoutDeferredTurnEnd(cur.lastState, nowState, deferredTurnEnd != nil)
		c.sendStateToClient(client, name, delta, opts)
	}
	if cur.needFullItems {
		if c.cursorFenceStale(client, cur) {
			return
		}
		msg := &itemsMsg{Type: "conv.items", Conv: name, Slot: cur.slot, Fence: cur.fence, Full: true, Items: nonNilSlice(itemsFor(opts, c.r.Items))}
		c.attachSyncCursor(opts, msg)
		if c.cursorFenceStale(client, cur) {
			return
		}
		c.send(client, msg)
		cur.published.update(c.r.Items, 0, 0)
		cur.needFullItems = false
	} else if itemDelta != nil {
		if c.cursorFenceStale(client, cur) {
			return
		}
		d := itemDelta
		if d.StepPatch != nil {
			d = stepPatchFor(opts, d)
		} else if d.Append == nil {
			d = itemsMsgFor(opts, d)
		}
		d.Type, d.Conv, d.Slot, d.Fence = "conv.items", name, cur.slot, cur.fence
		c.attachSyncCursor(opts, d)
		if c.cursorFenceStale(client, cur) {
			cur.needFullItems = true
			return
		}
		c.send(client, d)
	}
	if deferredTurnEnd != nil {
		cur.lastState = nowState
		c.sendStateToClient(client, name, map[string]json.RawMessage{"turn_end": deferredTurnEnd}, opts)
	}
	c.finishClientPush(cur, opts, now)
}

func (c *Conversation) finishClientPush(cur *clientCursor, opts Options, now time.Time) {
	cur.dirty = false
	if !c.loadingHistory && cur.pendingSync == nil && !cur.needFullItems {
		cur.slot = ""
		cur.fence = 0
	}
	if opts.Away {
		cur.lastPush = now
	}
}

func (c *Conversation) initClientSnapshot(
	client int,
	name string,
	opts Options,
	nowState map[string]json.RawMessage,
	now time.Time,
	hint *sessionproto.SyncHint,
	slot string,
	fence uint64,
) {
	cur := &clientCursor{slot: slot, fence: fence, lastState: nowState}
	if c.cursorFenceStale(client, cur) {
		return
	}
	if opts.Silent || (c.loadingHistory && hint != nil) {
		cur.dirty = opts.Silent
		state := maps.Clone(nowState)
		state["full"] = raw(true)
		if c.turnEnd > 0 {
			delete(state, "turn_end")
			cur.lastState = stateWithoutDeferredTurnEnd(nil, nowState, true)
		}
		c.sendStateToClient(client, name, state, opts)
		cur.needFullItems = true
		cur.pendingSync = cloneSyncHint(hint)
		c.cursors[client] = cur
		return
	}
	c.cursors[client] = cur
	c.applySyncStateFields(client, name, opts, cur, nowState, hint, true, now)
}

func stateWithoutDeferredTurnEnd(prev, now map[string]json.RawMessage, deferred bool) map[string]json.RawMessage {
	if !deferred {
		return now
	}
	cp := maps.Clone(now)
	if prevTE, ok := prev["turn_end"]; ok {
		cp["turn_end"] = prevTE
	} else {
		delete(cp, "turn_end")
	}
	return cp
}

func (c *Conversation) scheduleAwayFlushAfter(d time.Duration) {
	if c.awayFlushTimer != nil {
		return
	}
	if d <= 0 {
		d = awayPublishDelay
	}
	c.awayFlushTimer = time.AfterFunc(d, func() { c.do(c.flushAwayClients) })
}

func (c *Conversation) scheduleAwayFlush() {
	c.scheduleAwayFlushAfter(awayPublishDelay)
}

func (c *Conversation) flushAwayClients() {
	c.awayFlushTimer = nil
	if c.dirty {
		c.flush()
	}
	var nowState map[string]json.RawMessage
	now := time.UnixMilli(c.deps.now())
	var nextWait time.Duration
	for client, name := range c.holders {
		opts := c.options[client]
		cur := c.cursors[client]
		if opts.Silent || !opts.Away || cur == nil || !cur.dirty {
			continue
		}
		if !cur.lastPush.IsZero() {
			if rem := awayPublishDelay - now.Sub(cur.lastPush); rem > 0 {
				if nextWait == 0 || rem < nextWait {
					nextWait = rem
				}
				continue
			}
		}
		if nowState == nil {
			nowState = c.stateFields()
		}
		c.pushClientDelta(client, name, opts, cur, nowState, now)
	}
	if nextWait > 0 {
		c.scheduleAwayFlushAfter(nextWait)
	}
}

// Hold：客户端 client 拿起这个对话。先把攒着的变化推给已经拿着的，再给它整份的状态和条目，之后按其独立游标推增量。
func (c *Conversation) Hold(client int, name string, opts Options) error {
	return c.HoldWithSyncFence(client, name, opts, nil, "", 0)
}

// HoldWithSyncFence：带可选缓存游标与槽位令牌的 Hold，供 conv.open 绑定可抢占槽位并拦截过期快照。
func (c *Conversation) HoldWithSyncFence(client int, name string, opts Options, hint *sessionproto.SyncHint, slot string, fence uint64) error {
	if slot != "" && fence > 0 && c.isFenceStale != nil && c.isFenceStale(client, slot, fence) {
		return errStaleOpen
	}
	_, err := c.Call(func() (any, error) {
		if slot != "" && fence > 0 && c.isFenceStale != nil && c.isFenceStale(client, slot, fence) {
			return nil, errStaleOpen
		}
		if c.mgr != nil && c.session != "" {
			c.delegatedPrompts = c.mgr.delegatedPromptsForParent(c.session)
			if len(c.delegatedPrompts) > 0 {
				c.clearNextSuggestion()
			}
		}
		c.swarm.refreshOnly()
		c.flush()
		c.holders[client] = name
		c.options[client] = opts
		c.initClientSnapshot(client, name, opts, c.stateFields(), time.UnixMilli(c.deps.now()), hint, slot, fence)
		c.idleFrom = time.Time{}
		c.swarm.syncPoll()
		c.agentTree.ensureLoaded()
		c.syncLiveUsagePoll()
		c.resumeOccupantWatch()
		return nil, nil
	})
	return err
}

func (c *Conversation) delegationsStore() *DelegationStore {
	if c.mgr != nil {
		return c.mgr.delegationsStore()
	}
	return c.deps.Store.Delegations
}

func (c *Conversation) mergedAgentTreeReader() func(string, bool) *sessionproto.AgentTreeSnapshot {
	native := c.tool().AgentTree
	store := c.delegationsStore()
	if native == nil && store == nil {
		return nil
	}
	return func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
		var nSnap, dSnap *sessionproto.AgentTreeSnapshot
		if native != nil {
			nSnap = native(session, includeMessages)
		}
		if store != nil {
			dSnap = delegatedAgentTreeSnapshotFromStore(store, session, includeMessages)
		}
		return mergeAgentTreeSnapshots(nSnap, dSnap)
	}
}

func isSilentCriticalField(k string, activeBgToggled bool) bool {
	switch k {
	case "prompts", "delegated_prompts", "blocked", "session", "title", "process", "busy", "turn_started_at", "status", "status_code", "status_args":
		return true
	case "tasks", "swarm", "agent_tree":
		return activeBgToggled
	default:
		return false
	}
}

func filterSilentState(fields map[string]json.RawMessage, activeBgToggled bool) map[string]json.RawMessage {
	var crit map[string]json.RawMessage
	for k, v := range fields {
		if isSilentCriticalField(k, activeBgToggled) {
			if crit == nil {
				crit = map[string]json.RawMessage{}
			}
			crit[k] = v
		}
	}
	return crit
}

func (c *Conversation) sendStateToClient(client int, name string, fields map[string]json.RawMessage, opts Options) {
	fields["type"] = raw("conv.state")
	fields["conv"] = raw(name)
	if _, hasPrompts := fields["prompts"]; hasPrompts && len(c.prompts) > 0 && opts.LeanSteps {
		fields["prompts"] = raw(leanPrompts(c.prompts))
	}
	if _, hasDel := fields["delegated_prompts"]; hasDel && len(c.delegatedPrompts) > 0 && opts.LeanSteps {
		fields["delegated_prompts"] = raw(leanPrompts(c.delegatedPrompts))
	}
	if opts.StateRefs && c.stateRefs != nil {
		c.stateRefs.sendState(client, fields, c.send)
		return
	}
	c.send(client, fields)
}

func stateDeltaFrom(prev, now map[string]json.RawMessage) map[string]json.RawMessage {
	var delta map[string]json.RawMessage
	for k, v := range now {
		if old, ok := prev[k]; !ok || string(old) != string(v) {
			if delta == nil {
				delta = map[string]json.RawMessage{}
			}
			delta[k] = v
		}
	}
	return delta
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (c *Conversation) tool() *Harness {
	if h := c.deps.Harnesses[c.harness]; h != nil {
		return h
	}
	return &Harness{}
}

func (c *Conversation) def() harnessdef.Harness {
	if h, err := harnessdef.Lookup(c.harness); err == nil {
		return h
	}
	return harnessdef.DefaultNew()
}

func (c *Conversation) newUsageTracker() *usage.Tracker {
	t := usage.New()
	t.SetLedgerMode(c.tool().LiveUsage != nil)
	return t
}

func (c *Conversation) quotaSink() Quota { return c.tool().Quota }

func (c *Conversation) defaultModeFunc() func() string {
	return func() string {
		if f := c.tool().DefaultMode; f != nil {
			return f()
		}
		return ""
	}
}
