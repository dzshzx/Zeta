// Package conv 是核心进程里的对话：一个对话的状态（聊天条目、这一轮、排队的消息、等用户回应的请求、后台任务、用量），
// 背后的 CLI 进程（由 helper/host 的 host-run 托管，经 host.sock 接上），和推给客户端的消息。协议见 docs/core.md「对话」一节。
//
// 每个对话的状态只在它自己的 goroutine 里改：外面（客户端的请求、托管进程的输出、定时器）都经 do 排进来，按到达顺序处理。
package conv

import (
	"encoding/json"
	"maps"
	"sync"
	"time"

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

// clientCursor 维护单个持有客户端独立的推送基线与节流时钟，使不同节奏客户端各自产出轻量增量。
type clientCursor struct {
	lastState     map[string]json.RawMessage
	published     publishedItems
	lastPush      time.Time
	dirty         bool
	needFullItems bool
}

// Conversation 是一个对话。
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
	harness string
	session string
	file    string // 会话记录，载入历史用

	r              *transcript.Reducer
	answerImages   map[*transcript.Item]answerImageStamp
	convLinks      map[*transcript.Item]convLinkStamp
	dirty          bool
	flushTimer     *time.Timer
	awayFlushTimer *time.Timer
	cursors        map[int]*clientCursor
	lastActiveBg   bool
	urgentFlush    bool

	busy               bool
	turnStartedAt      int64                   // 本轮开始（忙碌由假变真）的主机 Unix 毫秒；接回进程时不知道，为 0
	turnActive         bool                    // 模型回答轮正在进行（区分仅在跑 ! 命令与已有模型回答轮）
	status             locales.Msg             // 等待指示旁的一句（正在压缩、正在重试），没有时 Key 为空；推送见 stateFields
	blocked            bool                    // 会话正被 Zeta 之外的 Claude Code 占着
	occupant           *sessionproto.Occupancy // blocked 时占着会话的那个进程的样子，还没查到时为 nil（occupant.go）
	watchingOccupant   bool                    // 在盯着占着会话的进程
	blockedRecord      recordStamp             // 锁上时会话记录的样子，解开时对照它看锁着期间别处写没写过（occupant.go）
	loadingHistory     bool
	earlier            int                // 会话记录里还没载入的更早事件数
	earlierAnchor      string             // 已载入那段之前的一行（uuid），要更早一页时交回去
	earlierFile        string             // 还没载入的那段在哪份会话记录里（分支是原会话的）
	earlierLoading     bool               // 正在载入更早的一页（conv.earlier）
	deferredEarlier    func()             // 剪的期间读出来的更早一页，剪完再接上
	todoSeed           []*transcript.Step // 没载入的更早历史里的清单工具调用（读历史时给的 todo_seed）还原成的工具步骤，任务清单先套用它们
	swarm              swarmObserver      // 协同工作板慢变状态、看板订阅与统一磁盘轮询（见 swarm.go）
	agentTree          agentTreeObserver  // 多代理执行树慢变摘要、看板订阅与自适应磁盘轮询（见 agent_tree.go）
	liveUsage          liveUsageState     // 磁盘主会话与子会话实时用量轮询（见 live_usage.go）
	queued             []*outgoing
	steeringUUID       string
	recalled           *outgoing
	recalling          map[string]bool // 撤回时要放回输入框的排队消息
	interruptRequested bool
	shellCommands      map[string]bool // 在跑的 ! 命令（bash_command 的 uuid）：它们没有 result
	shellInput         string          // 回放出来、还没等到输出的 ! 命令那一行（<bash-input>…）
	contextNotes       map[string]bool // 交回去只进上下文的 ! 命令那一行（shouldQuery 为假的用户消息的 uuid）：它不算一轮
	unsent             []*outgoing     // 交给了新起的进程、还没见它有任何输出的消息
	starting           *outgoing       // 开一轮的那条，已交给进程、还没报 started；这时被撤回就没有 result，见 withdrawStarting
	startingBehind     bool            // starting 交出去时 Claude Code 已自己起了别的一轮，starting 排在它后面
	unopened           []*outgoing     // 新对话拿到会话号前已离开 queued 的在途消息；建会话失败或进程提前退出时按序放回输入框
	hookSeen           map[string]bool // 这个会话的记录里已有的 hook 附加上下文（HookContextKey），见 hookcontext.go
	prompts            []*prompt.Prompt
	claudeHeldPeers    map[string]claudeHeldPeer // Claude 原生 peer_message_hold 待决项（键为 requestID）
	coreHeldPeers      map[string]*coreHeldPeer  // Zeta 核心跨对话权限对等扣留待决项（键为 requestID）
	allowPeerAlways    bool                      // 本对话已授权始终放行跨对话入站消息
	peerHopCount       int                       // 无人工介入时的连续自动跨对话触发跳数，用于防止互发死循环
	seenLivePeers      map[string]bool           // 实时流已上屏的对等消息去重集合
	launchHint         string

	model                  *string // 这个对话指定的模型；nil 是不指定
	reportedModel          string  // Claude Code 报的、实际在用的模型
	switchedInTerminal     string  // 终端里 /model 换的、之后还没回答过的模型
	effort                 string  // 这个对话显式覆盖的思考强度；空串为跟随默认
	effortTouched          bool    // 历史加载完成前用户已调整思考强度，阻止延迟返回的历史记录回填旧的 applied_effort
	ultracode              ultracode
	speed                  speed
	fastModeState          string
	fastModeDisabledReason string
	agent                  string
	extraDirs              []string
	sandbox                bool
	modes                  modes
	allow                  allowAll
	rawCommands            json.RawMessage // 引擎原始顺序的可见命令清单（含内部 skillPath），用于按最新使用记录重排
	commands               json.RawMessage
	models                 json.RawMessage
	usage                  *usage.Tracker
	tasks                  *tasks.Board
	backgroundTasks        int

	proc      *process
	lastReply string // 最近一条回复的消息 id，手机工具据此换控件编号
	// openedSession 是打开时接着的会话号：接着已有会话时选默认模型要明说 default
	openedSession            string
	stepInjectNonCancellable bool // 当前引擎单步插话需提前递入子进程内部信箱，等待期间不可单条撤回/删除（Codex、Antigravity）
	inited                   bool // 这个进程是否已收到 initialize 应答或首帧 system/init
	autoName                 autoTitle
	userRenamed              bool                        // 用户已手动改名，不再被自动标题覆盖
	subagents                subagentObserver            // 子代理观察器与查看页（subagent.go）
	taskOutputs              map[string]*taskOutputWatch // 有客户端看着输出的后台任务（taskoutput.go）

	// forkSource 是分支的原会话号（子代理的记录可能还在原会话下面）；不是分支时为空
	forkSource string
	fork       *forkState     // 还没发过消息的分支要做的剪切，见 fork.go
	rewind     *pendingRewind // 在等 Claude Code 剪会话或还原代码；这期间不收新消息，见 rewind.go

	options map[int]Options // 各客户端给的设置
	starter int             // 起进程用谁的设置：最近一个发消息（或要起进程）的客户端
	device  Device          // starter 是哪台设备（Deps.Coord.ClientDevice）；原子同步到托管元信息见 device.go
	// syncedMeta 记录上次已同步到托管进程的元信息，仅在有变化时做一次原子更新
	syncedMeta struct {
		key        string
		userMode   string
		userEffort string
		ultracode  bool
		allowAll   bool
		device     Device
		valid      bool
	}
	holders        map[int]string  // 拿着这个对话的客户端 → 它给这个对话起的名字（推送里的 conv）
	deniedAllPhone bool            // 当前回合 conv.send 的 rules 是否整服禁用手机工具
	deniedPhone    map[string]bool // 当前回合 conv.send 的 rules 禁用的手机工具短名集合
	deniedAllPeer  bool            // 当前回合 conv.send 的 rules 是否整服禁用跨对话互通工具
	deniedPeer     map[string]bool // 当前回合 conv.send 的 rules 禁用的跨对话互通工具短名集合
	idleFrom       time.Time       // 没人拿着、又闲着的起点；不是这样时为零

	turnEnd         int64    // 最后一轮结束的时刻（Unix 毫秒）
	turnOutcome     string   // 最后一轮结束的结局（done、stopped、failed、interrupted）
	turnPreview     string   // 最后一轮回复（或出错提示）的纯文本预览，供系统通知使用
	reported        Activity // 上次报给对话表的忙闲（conv.activity）
	reportedSession string

	attachAfterHistory *Hosted // 接回的托管进程，历史载完再接上

	// lastActivity 是最近一次有动静的时刻（Unix 毫秒）：发出消息、一轮开始、输出改了列表、重试、压缩。客户端据此显示「已等待 N 秒」
	lastActivity int64
}

// Options 是客户端给的、起 Claude Code 进程用的设置（见 docs/core.md 的 options）。
type Options struct {
	Env            map[string]string `json:"env"`
	SystemPrompt   string            `json:"system_prompt"`
	AutoTitle      bool              `json:"auto_title"`
	CompactPercent int               `json:"compact_percent"`
	// ImageRefs：推给这个客户端的条目里实时收到的图只带 key、不带原文，要看时用 conv.image 取（images.go）
	ImageRefs bool `json:"image_refs"`
	// ItemAppend：推给这个客户端的 conv.items 对流式增长的文本/思考只发追加增量（append）
	ItemAppend bool `json:"item_append"`
	// Away：这个客户端当前不在前台观看对话；单客户端独立按 awayPublishDelay 节流推送，全员 Away/Silent 时暂停磁盘轮询
	Away bool `json:"away"`
	// Silent：这个客户端当前处于息屏静默态，暂停流式 conv.items 与非紧急 conv.state，仅即时放行关键状态与 turnFinished
	Silent bool `json:"silent"`
	// LeanSteps：推给这个客户端的工具步骤和确认请求只带轻量摘要，完整参数按需经 conv.tool_detail 取
	LeanSteps bool `json:"lean_steps"`
	// StepPatch：工作组内步骤变更与追加改为 step_patch 单步增量推送
	StepPatch bool `json:"step_patch"`
}

// Spec 是打开一个对话时给的。
type Spec struct {
	Session   string // 接着已有的会话时是它的会话号
	File      string // 会话记录，载入历史用
	Cwd       string
	Title     string
	Harness   string
	Blocked   bool                    // 打开时会话正被 Zeta 之外的进程占着：输入栏先锁着，等 conv.handoff 或那边自己退出
	Occupant  *sessionproto.Occupancy // Blocked 时已经查到的那边的样子
	Ultracode bool                    // 打开时会话的进程还在跑、开着 Ultracode（这边还没接上它，发消息时才接）
	attach    *Hosted                 // 接回的托管进程（Manager.Adopt）
}

// New 建一个对话并开始它的 goroutine；有会话记录时先在后台载入历史。
func New(id string, spec Spec, deps Deps, send Send) *Conversation {
	harness := sessionproto.NormalizeHarness(spec.Harness)
	c := &Conversation{
		ID: id, deps: deps, send: send, in: make(chan func(), 256), quit: make(chan struct{}), done: make(chan struct{}),
		cwd: spec.Cwd, title: spec.Title, harness: harness, session: spec.Session, file: spec.File, openedSession: spec.Session,
		r: transcript.New(""), recalling: map[string]bool{}, shellCommands: map[string]bool{}, contextNotes: map[string]bool{},
		options: map[int]Options{}, holders: map[int]string{},
		cursors: map[int]*clientCursor{},
		usage:   usage.New(), tasks: tasks.New(),
	}
	c.ultracode.on = spec.Ultracode
	c.initObservers()
	c.modes.claudeDefault = c.defaultModeFunc()
	c.modes.normalize = func(mode string) string { return c.def().NormalizeMode(mode) }
	// 还没起进程时先给这台主机上记着的斜杠命令与模型清单，起了进程换成它报的
	c.setCommands(deps.Store.Commands.recallRawFor(harness, spec.Cwd))
	if fn := c.tool().CachedModels; fn != nil {
		c.models = fn()
	}
	if spec.Blocked {
		c.block(spec.Occupant)
	}
	if spec.attach != nil {
		c.adopt(spec.attach)
	} else if explicit := deps.Store.Efforts.Get(spec.Session); explicit != "" {
		c.effort = explicit
	}
	if spec.File != "" {
		c.loadingHistory = true
		if c.harness == sessionproto.HarnessCodex {
			c.usage.AwaitHistory()
		}
	}
	go c.loop()
	if spec.File != "" {
		go c.loadHistory(spec.File)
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
		reader:      func() func(string, bool) *sessionproto.AgentTreeSnapshot { return c.tool().AgentTree },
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
		onForkedCommand: func(taskID, name string, at int64) {
			c.r.ApplyAssistantAt(transcript.ForkedCommandCall(taskID, name), false, at)
		},
		onForkedFinished: func(taskID string, failed bool, at int64) {
			m, opts := transcript.ForkedCommandResult(taskID, failed)
			opts.At = at
			c.r.ApplyUser(m, false, opts)
			c.changed()
		},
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

// do 把 f 排进对话的 goroutine。对话已关闭时丢掉。
func (c *Conversation) do(f func()) {
	select {
	case c.in <- f:
	case <-c.quit:
	}
}

// Call 在对话的 goroutine 里跑 f，等它跑完返回结果；跑完马上把变化推出去。
func (c *Conversation) Call(f func() (any, error)) (any, error) {
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	c.do(func() {
		v, err := f()
		c.flush()
		done <- result{v, err}
	})
	select {
	case r := <-done:
		return r.v, r.err
	case <-c.quit:
		return nil, errClosed
	}
}

// close 停掉对话的 goroutine 并等它退出（进程该断开的由调用方先做）。
func (c *Conversation) close() {
	c.once.Do(func() { close(c.quit) })
	<-c.done
}

// allHoldersAway 报告是否有持有者且全部持有者当前都不在前台观看（Away 或 Silent）。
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

// allHoldersSilent 报告是否有持有者且全部持有者当前都处于静默态（Silent）。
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

// isClientSilent 报告给定客户端当前是否处于静默态（Silent）。
func (c *Conversation) isClientSilent(client int) bool {
	return c.options[client].Silent
}

// anyHolderAwayOrSilent 报告是否有任意持有者处于 Away 或 Silent。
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

// changed 记下有变化，稍后合成一次推出去。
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

// flush 把攒下的变化推出去：先状态、再条目。忙闲先记进对话表再推：客户端看到回答就可能马上发 sessions.delete，
// 核心拿对话表判断这一轮还在不在跑，表里得已经是回答中。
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
		c.initClientSnapshot(client, name, opts, getNowState(), now)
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
	if delta := stateDeltaFrom(cur.lastState, nowState); len(delta) > 0 {
		cur.lastState = nowState
		c.sendStateToClient(client, name, delta, opts)
	}
	if cur.needFullItems {
		c.send(client, &itemsMsg{Type: "conv.items", Conv: name, Full: true, Items: nonNilSlice(itemsFor(opts, c.r.Items))})
		cur.published.update(c.r.Items, 0, 0)
		cur.needFullItems = false
	} else if d, ap, sp := cur.published.delta(c.r.Items); d != nil {
		c.sendItemsDelta(client, name, opts, d, ap, sp)
	}
	cur.dirty = false
	if opts.Away {
		cur.lastPush = now
	}
}

func (c *Conversation) sendItemsDelta(client int, name string, opts Options, d, ap, sp *itemsMsg) {
	d.Type = "conv.items"
	if ap != nil && opts.ItemAppend {
		ap.Type = "conv.items"
		ap.Conv = name
		c.send(client, ap)
		return
	}
	var msg *itemsMsg
	if sp != nil && opts.StepPatch {
		sp.Type = "conv.items"
		msg = stepPatchFor(opts, sp)
	} else {
		msg = itemsMsgFor(opts, d)
	}
	msg.Conv = name
	c.send(client, msg)
}

// initClientSnapshot 向新持有客户端下发整份快照，并建立其独立的增量游标基线。
func (c *Conversation) initClientSnapshot(
	client int,
	name string,
	opts Options,
	nowState map[string]json.RawMessage,
	now time.Time,
) {
	state := maps.Clone(nowState)
	state["full"] = raw(true)
	c.sendStateToClient(client, name, state, opts)
	if opts.Silent {
		c.cursors[client] = &clientCursor{
			lastState:     nowState,
			dirty:         true,
			needFullItems: true,
		}
		return
	}
	c.send(client, &itemsMsg{Type: "conv.items", Conv: name, Full: true, Items: nonNilSlice(itemsFor(opts, c.r.Items))})
	cur := &clientCursor{lastState: nowState}
	cur.published.update(c.r.Items, 0, 0)
	if opts.Away {
		cur.lastPush = now
	}
	c.cursors[client] = cur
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
	_, err := c.Call(func() (any, error) {
		c.swarm.refreshOnly()
		c.flush()
		c.holders[client] = name
		c.options[client] = opts
		c.initClientSnapshot(client, name, opts, c.stateFields(), time.UnixMilli(c.deps.now()))
		c.idleFrom = time.Time{}
		c.swarm.syncPoll()
		c.agentTree.ensureLoaded()
		c.syncLiveUsagePoll()
		c.resumeOccupantWatch()
		return nil, nil
	})
	return err
}

func isSilentCriticalField(k string, activeBgToggled bool) bool {
	switch k {
	case "prompts", "blocked", "session", "title", "process", "busy", "turn_started_at", "status", "status_code", "status_args":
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
	c.send(client, fields)
}

// stateDeltaFrom 计算 now 相对于 prev 发生变化的字段。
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

// tool 是这个对话的工具给的部件（Deps.Harnesses），没有时是全空的。
func (c *Conversation) tool() *Harness {
	if h := c.deps.Harnesses[c.harness]; h != nil {
		return h
	}
	return &Harness{}
}

// def 是这个对话的工具不依赖主机的那部分：能做什么、进程怎么起。
func (c *Conversation) def() harnessdef.Harness { return harnessdef.For(c.harness) }

func (c *Conversation) quotaSink() Quota { return c.tool().Quota }

func (c *Conversation) defaultModeFunc() func() string {
	return func() string {
		if f := c.tool().DefaultMode; f != nil {
			return f()
		}
		return ""
	}
}
