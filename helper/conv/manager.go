package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// releaseAfter：没人拿着、又闲着的对话过这么久断开背后的进程（看门狗约十分钟后收掉它），也从核心里去掉。
// 还没发过消息的分支没有会话号、会话记录里也没有它，收掉就没了：留 forkReleaseAfter，客户端断线重连时按 key 重新打开。
const (
	releaseAfter     = 30 * time.Second
	forkReleaseAfter = 10 * time.Minute
)

var (
	errGone      = codedError{"conversation_gone", locales.Err("errConvGone")}
	errStaleOpen = errors.New("stale conv.open fence")
)

// Manager 是核心进程里的全部对话。客户端用自己起的名字（请求里的 conv）指一个对话，只在它那条连接里有效；
// 几个客户端打开同一个会话号拿到的是同一个对话。
type Manager struct {
	deps Deps
	send Send

	mu        sync.Mutex
	seq       int
	all       map[*Conversation]bool
	bySession map[string]*Conversation
	byName    map[int]map[string]*Conversation

	activity         map[*Conversation]sessionActivity
	activityWatchers map[int]bool
	idleWatches      map[string][]peerIdleWatch
	stateRefs        *stateRefCache

	proxyMu      sync.Mutex
	proxyByReqID map[string]*proxyApprovalEntry

	delegMu             sync.Mutex
	activeDelegations   map[string]*activeDelegation
	resetSessions       map[string]bool
	resetOrder          []string
	fallbackDelegations *DelegationStore

	fenceMu         sync.Mutex
	clientSlotFence map[int]map[string]uint64

	released    atomic.Bool
	bgMu        sync.Mutex
	bgClosing   bool
	bgWG        sync.WaitGroup
	releaseOnce sync.Once
	releaseCh   chan struct{}
	stopOnce    sync.Once
	stopSweep   chan struct{}
	sweepDone   chan struct{}
}

func (m *Manager) isReleased() bool {
	return m == nil || m.released.Load()
}

func (m *Manager) runBg(fn func()) bool {
	if m == nil {
		return false
	}
	m.bgMu.Lock()
	if m.released.Load() || m.bgClosing {
		m.bgMu.Unlock()
		return false
	}
	m.bgWG.Add(1)
	m.bgMu.Unlock()
	go func() {
		defer m.bgWG.Done()
		fn()
	}()
	return true
}

// NewManager 建一个空的对话表，并开始定时收掉没人拿着的闲对话。
func NewManager(deps Deps, send Send) *Manager {
	m := &Manager{deps: deps, send: send, all: map[*Conversation]bool{}, bySession: map[string]*Conversation{},
		byName: map[int]map[string]*Conversation{}, activity: map[*Conversation]sessionActivity{},
		activityWatchers: map[int]bool{},
		idleWatches:      map[string][]peerIdleWatch{},
		stateRefs:        newStateRefCache(),
		clientSlotFence:  map[int]map[string]uint64{},
		releaseCh:        make(chan struct{}),
		stopSweep:        make(chan struct{}), sweepDone: make(chan struct{})}
	go func() {
		defer close(m.sweepDone)
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				m.sweep()
			case <-m.stopSweep:
				return
			}
		}
	}()
	return m
}

func (m *Manager) stopSweeper() {
	m.stopOnce.Do(func() { close(m.stopSweep) })
	<-m.sweepDone
}

// request 是 conv.* 请求的参数，和 id、method 平级（见 docs/core.md）。
type request struct {
	Conv        string                 `json:"conv"`
	Session     string                 `json:"session"`
	File        string                 `json:"file"`
	Cwd         string                 `json:"cwd"`
	Title       string                 `json:"title"`
	Preview     string                 `json:"preview"`
	Harness     string                 `json:"harness"`
	Options     *Options               `json:"options"`
	Choices     *Choices               `json:"choices"` // conv.open：客户端替还没有会话号的对话记着的选择（见 Choices）
	Sync        *sessionproto.SyncHint `json:"sync"`    // conv.open：客户端缓存游标，用于条件跳过或增量续传
	Slot        string                 `json:"slot"`    // conv.open：可抢占槽位名（如 "fg"）
	Fence       uint64                 `json:"fence"`   // conv.open：槽位内单调令牌
	UUID        string                 `json:"uuid"`
	Recall      bool                   `json:"recall"`
	Rest        bool                   `json:"rest"`
	Watch       bool                   `json:"watch"`
	Key         string                 `json:"key"`   // conv.open：重新打开核心里标识为 key 的对话（conv.state 的 key）；conv.image / conv.tool_detail：在哪个对话里
	Image       string                 `json:"image"` // conv.image：图的 key
	StepID      string                 `json:"step_id"`
	Operation   string                 `json:"operation"`
	SubagentID  string                 `json:"subagent_id"`
	PromptID    string                 `json:"prompt_id"`
	Full        bool                   `json:"full"`
	NoticeID    string                 `json:"notice_id"`
	Lang        string                 `json:"lang"`
	RequestID   string                 `json:"request_id"`
	Reply       prompt.Reply           `json:"reply"`
	Action      prompt.ElicitAction    `json:"action"`
	Values      map[string][]string    `json:"values"`
	Value       *string                `json:"value"`
	Task        string                 `json:"task"`
	Model       string                 `json:"model"`
	Effort      string                 `json:"effort"`
	Hint        string                 `json:"hint"`
	Target      string                 `json:"target"` // 条目 id：conv.rewrite、conv.drop、conv.code_changes、conv.restore_code 指的那条用户消息
	Drop        bool                   `json:"drop"`
	As          string                 `json:"as"`          // conv.fork：新对话在这个客户端里的名字
	Last        string                 `json:"last"`        // conv.fork：从这一项所在那一轮之后分支
	ToolUseID   string                 `json:"tool_use_id"` // conv.subagent：发起这个子代理的 Agent 调用
	Resend      bool                   `json:"resend"`      // conv.rewrite、conv.restore_code：照 target 原样重发
	ExtraDirs   []string               `json:"extra_dirs"`  // conv.set_extra_dirs
	Sandbox     bool                   `json:"sandbox"`     // conv.set_sandbox
	On          bool                   `json:"on"`          // conv.ultracode
	Name        string                 `json:"name"`        // conv.artifact_read；conv.mcp_* 的服务器名
	Enabled     bool                   `json:"enabled"`
	CallbackURL string                 `json:"callback_url"` // conv.mcp_login_callback：登录后浏览器最后跳到的网址
	BeforeSeq   int                    `json:"beforeSeq"`    // conv.swarm_earlier：取严格早于该序号的帖子
	Limit       int                    `json:"limit"`        // conv.swarm_earlier：单次条数上限
	FromSeq     int                    `json:"fromSeq"`      // conv.swarm_earlier：定位区间起始序号
	BoardEpoch  int                    `json:"boardEpoch"`   // conv.swarm_earlier：客户端持有的 boardEpoch 基线
	NodeID      string                 `json:"node_id"`      // conv.agent_tree_message：消息所属节点会话号
	MessageID   string                 `json:"message_id"`   // conv.agent_tree_message：单条消息标识
	Message                            // conv.send / conv.adopt 等；其中的 AllowAll 也供 conv.set_allow_all 使用
}

var errUnknownConv = locales.Err("errConvNotOpen")

// Request 处理客户端 client 的一个 conv.* 请求，等到应答的 result 为止。
func (m *Manager) Request(client int, method string, line []byte) (any, error) {
	v, err := m.Start(client, method, line)
	if p, ok := v.(Pending); ok && err == nil {
		return p()
	}
	return v, err
}

// Start 同 Request，只是要等的请求（等 Claude Code 应答的、载入更早历史、从别处接过会话）在请求的顺序里发出去后返回 Pending，
// 不在这里等：服务端一条连接的请求是一个一个处理的，在这里等会挡住这个客户端后面的请求（比如等后台任务输出时发不了消息）。
func (m *Manager) Start(client int, method string, line []byte) (any, error) {
	var r request
	if err := json.Unmarshal(line, &r); err != nil {
		return nil, err
	}
	if method == "conv.activity" {
		// 不带 watch 时是订阅：客户端可以把它和 sessions.watch 一样当作只发方法名的订阅
		watch := watchParam(line)
		m.watchActivity(client, watch == nil || *watch)
		return nil, nil
	}
	if method == "conv.image" {
		return m.image(r)
	}
	if method == "conv.tool_detail" {
		return m.toolDetail(client, r)
	}
	if method == "conv.notice_detail" {
		return m.noticeDetail(client, r)
	}
	if method == "conv.agent_tree_message" {
		return m.agentTreeMessage(r)
	}
	if r.Conv == "" {
		return nil, errors.New("缺 conv")
	}
	if method == "conv.open" {
		return nil, m.open(client, r)
	}
	c := m.find(client, r.Conv)
	if c == nil {
		return nil, errUnknownConv
	}
	if method == "conv.close" {
		m.release(client, r.Conv, c)
		return nil, nil
	}
	if method == "conv.fork" {
		return nil, m.fork(client, r, c)
	}
	if v, handled, err := m.startSpecial(c, client, method, r, line); handled {
		return v, err
	}
	if a, ok := asks[method]; ok {
		return startAsk(c, cmp.Or(a.wait, 30*time.Second), func() <-chan answer { return a.ask(c, client, r) })
	}
	handler, ok := handlers[method]
	if !ok {
		return nil, errors.New("不认识的方法 " + method)
	}
	return c.Call(func() (any, error) { return handler(c, client, r) })
}

func watchParam(line []byte) *bool {
	var p struct {
		Watch *bool `json:"watch"`
	}
	_ = json.Unmarshal(line, &p)
	return p.Watch
}

// startSpecial 处理不按 handlers、asks 的一般写法做的请求：要等别的事做完才有结果的，和按参数另走一条路的
// （带 watch 的 conv.task_output、带 resend 的 conv.rewrite 和 conv.restore_code）。不是这些时 handled 为假。
func (m *Manager) startSpecial(c *Conversation, client int, method string, r request, line []byte) (v any, handled bool, err error) {
	switch method {
	case "conv.answer":
		if handled, perr := m.tryAnswerProxyPrompt(c, r.RequestID, r.Reply); handled {
			return nil, true, perr
		}
		return nil, false, nil
	case "conv.elicit":
		if handled, problems, perr := m.tryElicitProxyPrompt(c, client, r.RequestID, r.Action, r.Values); handled {
			if problems != nil {
				return map[string]any{"errors": problems}, true, perr
			}
			return nil, true, perr
		}
		return nil, false, nil
	case "conv.earlier":
		v, err = startEarlier(c, r.Rest)
	case "conv.swarm_earlier":
		v, err = startSwarmEarlier(c, r)
	case "conv.occupant":
		v, err = c.Call(func() (any, error) { return c.session, nil })
		if err == nil {
			session := v.(string)
			v = Pending(func() (any, error) { return m.occupancy(session), nil })
		}
	case "conv.handoff":
		v, err = m.handOff(c)
	case "conv.task_output":
		watch := watchParam(line)
		if watch == nil {
			return nil, false, nil
		}
		v, err = c.Call(func() (any, error) { return nil, c.watchTaskOutput(client, r.Task, *watch) })
	case "conv.rewrite", "conv.restore_code":
		if !r.Resend {
			return nil, false, nil
		}
		v, err = m.resend(c, client, method, r)
	default:
		return nil, false, nil
	}
	return v, true, err
}

func startEarlier(c *Conversation, rest bool) (any, error) {
	v, err := c.Call(func() (any, error) { return c.loadEarlier(rest) })
	if err != nil {
		return nil, err
	}
	return Pending(func() (any, error) {
		select {
		case err := <-v.(<-chan error):
			return nil, err
		case <-c.quit:
			return nil, errClosed
		}
	}), nil
}

// startAsk 在对话的 goroutine 上发出要等 Claude Code 应答的请求，Pending 等应答，最多 wait。
func startAsk(c *Conversation, wait time.Duration, ask func() <-chan answer) (any, error) {
	v, err := c.Call(func() (any, error) { return ask(), nil })
	if err != nil {
		return nil, err
	}
	return Pending(func() (any, error) {
		select {
		case a := <-v.(<-chan answer):
			return a.v, a.err
		case <-c.quit:
			return nil, errClosed
		case <-time.After(wait):
			return nil, locales.Err("errClaudeNoAnswer")
		}
	}), nil
}

type answer struct {
	v   any
	err error
}

// askSpec 是 asks 里的一项：ask 在对话的 goroutine 上发出控制请求，返回等应答的 channel；wait 是最多等多久，0 是 30 秒。
type askSpec struct {
	ask  func(c *Conversation, client int, r request) <-chan answer
	wait time.Duration
}

// mcpWait 是管理 MCP 服务器的请求最多等多久：重连、登录后换令牌再重连要连远程服务器。
const mcpWait = 2 * time.Minute

var asks = map[string]askSpec{
	"conv.stop_task": {ask: func(c *Conversation, _ int, r request) <-chan answer {
		if c.harness == sessionproto.HarnessCodex {
			return c.controlSubagent(r.Task, "stop", "")
		}
		c.stopTask(r.Task)
		out := make(chan answer, 1)
		out <- answer{}
		return out
	}},
	"conv.subagent_control": {wait: 45 * time.Second, ask: func(c *Conversation, _ int, r request) <-chan answer {
		return c.controlSubagent(r.SubagentID, r.Operation, r.Text)
	}},
	"conv.task_output":  {ask: func(c *Conversation, _ int, r request) <-chan answer { return c.taskOutput(r.Task) }},
	"conv.quota":        {ask: func(c *Conversation, _ int, _ request) <-chan answer { return c.queryQuota() }},
	"conv.code_changes": {ask: func(c *Conversation, client int, r request) <-chan answer { return c.codeChanges(client, r.Target) }},
	"conv.mcp_status": {wait: mcpWait, ask: func(c *Conversation, client int, _ request) <-chan answer {
		return c.mcpAsk(client, control("mcp_status"))
	}},
	"conv.mcp_toggle": {wait: mcpWait, ask: func(c *Conversation, client int, r request) <-chan answer {
		return c.mcpAsk(client, control("mcp_toggle", "serverName", r.Name, "enabled", r.Enabled))
	}},
	"conv.mcp_reconnect": {wait: mcpWait, ask: func(c *Conversation, client int, r request) <-chan answer {
		return c.mcpAsk(client, control("mcp_reconnect", "serverName", r.Name))
	}},
	"conv.mcp_logout": {wait: mcpWait, ask: func(c *Conversation, client int, r request) <-chan answer {
		return c.mcpAsk(client, control("mcp_clear_auth", "serverName", r.Name))
	}},
	"conv.mcp_login": {wait: mcpWait, ask: func(c *Conversation, client int, r request) <-chan answer {
		return c.mcpLogin(client, r.Name)
	}},
	"conv.mcp_login_callback": {wait: mcpWait, ask: func(c *Conversation, client int, r request) <-chan answer {
		return c.mcpLoginCallback(client, r.Name, r.CallbackURL)
	}},
}

var handlers = map[string]func(c *Conversation, client int, r request) (any, error){
	"conv.options": func(c *Conversation, client int, r request) (any, error) {
		if r.Options == nil {
			return nil, nil
		}
		c.applyOptions(client, *r.Options)
		return nil, nil
	},
	"conv.detach_slot": func(c *Conversation, client int, _ request) (any, error) {
		if cur := c.cursors[client]; cur != nil {
			// 核心入队后就会清除槽位。客户端尚未收到的旧帧仍可能被取消。
			if cur.slot == "" {
				cur.needFullItems = true
			}
			cur.slot = ""
			cur.fence = 0
			cur.dirty = true
		}
		return nil, nil
	},
	"conv.send": func(c *Conversation, client int, r request) (any, error) {
		return c.startSend(client, r.Message)
	},
	"conv.interrupt": func(c *Conversation, _ int, _ request) (any, error) { c.interrupt(); return nil, nil },
	"conv.steer":     func(c *Conversation, _ int, _ request) (any, error) { c.steer(); return nil, nil },
	"conv.cancel": func(c *Conversation, _ int, r request) (any, error) {
		c.cancelQueued(r.UUID, r.Recall)
		return nil, nil
	},
	"conv.take_recalled": func(c *Conversation, _ int, _ request) (any, error) { return c.takeRecalled(), nil },
	"conv.answer": func(c *Conversation, _ int, r request) (any, error) {
		return nil, c.answer(r.RequestID, r.Reply)
	},
	"conv.elicit": func(c *Conversation, client int, r request) (any, error) {
		problems, err := c.elicit(client, r.RequestID, r.Action, r.Values)
		if problems != nil {
			return map[string]any{"errors": problems}, err
		}
		return nil, err
	},
	"conv.model":     func(c *Conversation, _ int, r request) (any, error) { c.chooseModel(value(r)); return nil, nil },
	"conv.effort":    func(c *Conversation, _ int, r request) (any, error) { c.chooseEffort(value(r)); return nil, nil },
	"conv.ultracode": func(c *Conversation, _ int, r request) (any, error) { return nil, c.chooseUltracode(r.On) },
	"conv.speed":     func(c *Conversation, _ int, r request) (any, error) { return nil, c.chooseSpeed(value(r)) },
	"conv.mode":      func(c *Conversation, _ int, r request) (any, error) { c.chooseMode(value(r)); return nil, nil },
	"conv.harness":   func(c *Conversation, _ int, r request) (any, error) { return nil, c.chooseHarness(value(r)) },
	"conv.preset": func(c *Conversation, _ int, r request) (any, error) {
		c.preset(r.Model, r.Effort, r.Hint)
		return nil, nil
	},
	"conv.compact": func(c *Conversation, client int, _ request) (any, error) { return nil, c.compact(client) },
	"conv.prepare": func(c *Conversation, client int, _ request) (any, error) { c.prepare(client); return nil, nil },
	"conv.rewrite": func(c *Conversation, client int, r request) (any, error) {
		return nil, c.rewrite(client, r.Target, r.Message)
	},
	"conv.drop": func(c *Conversation, client int, r request) (any, error) { return nil, c.drop(client, r.Target) },
	"conv.restore_code": func(c *Conversation, client int, r request) (any, error) {
		return nil, c.restoreCode(client, r.Target, r.Drop, r.Message)
	},
	"conv.end": func(c *Conversation, _ int, _ request) (any, error) { c.end(); return nil, nil },
	"conv.subagent": func(c *Conversation, client int, r request) (any, error) {
		return nil, c.subagents.watch(client, r.ToolUseID, r.Watch)
	},
	"conv.swarm": func(c *Conversation, client int, r request) (any, error) {
		return nil, c.swarm.watch(client, r.Watch)
	},
	"conv.agent_tree": func(c *Conversation, client int, r request) (any, error) {
		return nil, c.agentTree.watch(client, r.Watch)
	},
	"conv.set_agent": func(c *Conversation, _ int, r request) (any, error) {
		return nil, c.chooseAgent(value(r))
	},
	"conv.set_extra_dirs": func(c *Conversation, _ int, r request) (any, error) {
		return nil, c.chooseExtraDirs(r.ExtraDirs)
	},
	"conv.set_sandbox": func(c *Conversation, _ int, r request) (any, error) {
		return nil, c.chooseSandbox(r.Sandbox)
	},
	"conv.set_allow_all": func(c *Conversation, _ int, r request) (any, error) {
		return nil, c.chooseAllowAll(r.AllowAll)
	},
	"conv.artifacts": func(c *Conversation, _ int, _ request) (any, error) {
		return c.listArtifacts(), nil
	},
	"conv.artifact_read": func(c *Conversation, _ int, r request) (any, error) {
		return c.readArtifact(r.Name)
	},
}

func value(r request) string {
	if r.Value == nil {
		return ""
	}
	return *r.Value
}

func (m *Manager) advanceSlotFence(client int, slot string, fence uint64) (stale bool) {
	if slot == "" || fence == 0 {
		return false
	}
	m.fenceMu.Lock()
	defer m.fenceMu.Unlock()
	slots := m.clientSlotFence[client]
	if slots == nil {
		slots = map[string]uint64{}
		m.clientSlotFence[client] = slots
	}
	cur := slots[slot]
	if fence < cur {
		return true
	}
	if fence > cur {
		slots[slot] = fence
	}
	return false
}

func (m *Manager) isFenceStale(client int, slot string, fence uint64) bool {
	if m == nil || slot == "" || fence == 0 {
		return false
	}
	m.fenceMu.Lock()
	defer m.fenceMu.Unlock()
	return fence < m.clientSlotFence[client][slot]
}

func (m *Manager) open(client int, r request) error {
	if r.Slot != "" && r.Fence > 0 && m.advanceSlotFence(client, r.Slot, r.Fence) {
		return errStaleOpen
	}
	// 只给会话号时核心自己找它的会话记录，客户端不用拼路径
	if r.File == "" && r.Session != "" {
		r.File = m.deps.Store.sessionFile(r.Session)
	}
	// 核心里还没有这个会话、或已有的对话背后没有自己的进程时要看别处占用。接着自己进程的不用看：终端里 --resume 接回时
	// SessionStart hook 让这边的进程退出，核心随之锁上（handedAway）；没进程的（结束了、还没发过消息）不知道别处后来又开了它
	m.mu.Lock()
	existing := m.bySession[r.Session]
	m.mu.Unlock()
	var occupant sessionproto.Occupancy
	if existing == nil || existing.withoutProcess() {
		occupant = m.occupancy(r.Session)
	}
	blocked := occupant.Status != nil
	ultracode := existing == nil && m.runningUltracode(r.Session)
	m.mu.Lock()
	if r.Slot != "" && r.Fence > 0 && m.isFenceStale(client, r.Slot, r.Fence) {
		m.mu.Unlock()
		return errStaleOpen
	}
	if m.byName[client][r.Conv] != nil {
		m.mu.Unlock()
		return errors.New("这条连接已经有叫 " + r.Conv + " 的对话")
	}
	c := m.bySession[r.Session]
	if r.Key != "" {
		c = m.byKeyLocked(r.Key)
		if c == nil && r.Session == "" {
			m.mu.Unlock()
			return errGone
		}
		if c == nil {
			c = m.bySession[r.Session]
		}
	}
	if c == nil {
		var cs *sessionproto.CoreSettings
		getCS := func() sessionproto.CoreSettings {
			if cs == nil {
				v := m.deps.coreSettings()
				cs = &v
			}
			return *cs
		}
		harness := m.resolveOpenHarness(r, getCS)
		cwd := r.Cwd
		if cwd == "" && r.Session == "" && r.File == "" {
			cwd = getCS().DefaultCwd
		}
		c = m.registerConvLocked(Spec{Session: r.Session, File: r.File, Cwd: cwd, Title: r.Title, Preview: r.Preview,
			Harness: harness, Blocked: blocked, Occupant: &occupant, Ultracode: ultracode})
	}
	if m.byName[client] == nil {
		m.byName[client] = map[string]*Conversation{}
	}
	m.byName[client][r.Conv] = c
	m.mu.Unlock()
	rollbackName := func() {
		m.mu.Lock()
		if m.byName[client][r.Conv] == c {
			delete(m.byName[client], r.Conv)
		}
		m.mu.Unlock()
	}
	if blocked && c == existing {
		if err := c.blockReopened(occupant); err != nil {
			rollbackName()
			return err
		}
	}
	if r.Choices != nil {
		if _, err := c.Call(func() (any, error) { c.restoreChoices(*r.Choices); return nil, nil }); err != nil {
			rollbackName()
			return err
		}
	}
	var opts Options
	if r.Options != nil {
		opts = *r.Options
	}
	if err := c.HoldWithSyncFence(client, r.Conv, opts, r.Sync, r.Slot, r.Fence); err != nil {
		rollbackName()
		return err
	}
	if r.Session != "" {
		_, _ = c.Call(func() (any, error) {
			c.drainQueuedPeers()
			return nil, nil
		})
	}
	return nil
}

func (m *Manager) runningUltracode(session string) bool {
	if session == "" || m.deps.Host.Running == nil {
		return false
	}
	meta, ok := m.deps.Host.Running(session)
	return ok && meta.Ultracode
}

func (m *Manager) byKeyLocked(key string) *Conversation {
	for c := range m.all {
		if c.ID == key {
			return c
		}
	}
	return nil
}

func (m *Manager) resolveOpenHarness(r request, coreSettings func() sessionproto.CoreSettings) string {
	if r.Harness != "" {
		return sessionproto.NormalizeHarness(r.Harness)
	}
	if (r.Session != "" || r.File != "") && m.deps.Store.SessionHarness != nil {
		return sessionproto.NormalizeHarness(m.deps.Store.SessionHarness(r.Session, r.File))
	}
	return sessionproto.NormalizeHarness(coreSettings().DefaultHarness)
}

func (m *Manager) find(client int, name string) *Conversation {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byName[client][name]
}

func (m *Manager) release(client int, name string, c *Conversation) {
	m.mu.Lock()
	delete(m.byName[client], name)
	m.mu.Unlock()
	_, _ = c.Call(func() (any, error) {
		if c.holders[client] != name {
			return nil, nil
		}
		delete(c.holders, client)
		delete(c.options, client)
		delete(c.cursors, client)
		c.subagents.unwatchClient(client)
		c.unwatchTaskOutputs(client)
		c.swarm.unwatch(client)
		c.swarm.syncPoll()
		c.agentTree.unwatch(client)
		c.agentTree.syncPoll()
		c.syncLiveUsagePoll()
		return nil, nil
	})
}

// Gone：客户端断开了，放开它拿着的全部对话。
func (m *Manager) Gone(client int) {
	m.mu.Lock()
	held := m.byName[client]
	delete(m.byName, client)
	delete(m.activityWatchers, client)
	m.mu.Unlock()
	for name, c := range held {
		m.release(client, name, c)
	}
	m.stateRefs.gone(client)
	m.fenceMu.Lock()
	delete(m.clientSlotFence, client)
	m.fenceMu.Unlock()
}

func (c *Conversation) applyOptions(client int, next Options) {
	prev := c.options[client]
	wasAway := c.allHoldersAway()
	wasSilent := c.allHoldersSilent()
	c.options[client] = next
	c.syncLiveUsagePoll()
	c.agentTree.syncPoll()
	c.swarm.syncPoll()
	c.subagents.syncSilent()
	leftSilent := prev.Silent && !next.Silent
	c.syncTaskOutputSilent(client, leftSilent)

	wokeFromAway := wasAway && !c.allHoldersAway()
	if wokeFromAway {
		if c.dirty {
			c.flush()
		}
		c.agentTree.wakeFromAway()
		c.swarm.wakeFromAway()
		if _, ok := c.liveUsagePollInterval(); ok || c.liveUsage.dirty {
			c.refreshLiveUsage()
		}
	}
	leftAway := prev.Away && !next.Away && !next.Silent
	if leftSilent || leftAway {
		c.wakeClientOnOptions(client, next, wasSilent, leftSilent, wokeFromAway)
	}
	c.updateClientCursorPushTime(client, prev, next)
}

func (c *Conversation) wakeClientOnOptions(client int, next Options, wasSilent, leftSilent, wokeFromAway bool) {
	if c.dirty {
		c.flush()
	} else if wasSilent && !c.allHoldersSilent() {
		c.syncRichItems()
	}
	if cur := c.cursors[client]; cur != nil && (cur.dirty || cur.needFullItems) {
		if name, ok := c.holders[client]; ok {
			c.pushClientDelta(client, name, next, cur, c.stateFields(), time.UnixMilli(c.deps.now()))
		}
	}
	if !leftSilent {
		return
	}
	c.subagents.wakeClient(client)
	if wokeFromAway {
		c.agentTree.republishWatcher(client)
		c.swarm.republishWatcher(client)
	} else {
		c.agentTree.wakeClient(client)
		c.swarm.wakeClient(client)
	}
	c.resumeOccupantWatch()
}

func (c *Conversation) updateClientCursorPushTime(client int, prev, next Options) {
	cur := c.cursors[client]
	if cur == nil {
		return
	}
	if !next.Away && !next.Silent {
		cur.lastPush = time.Time{}
	} else if next.Away && !next.Silent && (prev.Silent || !prev.Away) {
		cur.lastPush = time.UnixMilli(c.deps.now())
	}
}

// Idle：核心里没有对话了（没人拿着、闲着的都已收掉）。
func (m *Manager) Idle() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.all) == 0
}

// ForgetSessionEffort 清除已删除会话持久化的显式思考强度覆盖记录。
func (m *Manager) ForgetSessionEffort(sessions ...string) {
	if m == nil || m.deps.Store.Efforts == nil {
		return
	}
	_ = m.deps.Store.Efforts.Delete(sessions...)
}

func (m *Manager) sweep() {
	m.mu.Lock()
	all := make([]*Conversation, 0, len(m.all))
	for c := range m.all {
		all = append(all, c)
	}
	m.mu.Unlock()
	now := time.Now()
	for _, c := range all {
		v, err := c.Call(func() (any, error) { return c.releasable(now), nil })
		if err != nil || v != true {
			m.recheckUltracode(c)
			continue
		}
		m.mu.Lock()
		delete(m.all, c)
		if m.bySession[c.session] == c {
			delete(m.bySession, c.session)
		}
		if _, ok := m.activity[c]; ok {
			delete(m.activity, c)
			m.pushActivityLocked()
		}
		m.mu.Unlock()
		c.close()
	}
}

func (c *Conversation) releasable(now time.Time) bool {
	if len(c.holders) > 0 || c.active() || c.leaseCount > 0 {
		c.idleFrom = time.Time{}
		return false
	}
	if c.idleFrom.IsZero() {
		c.idleFrom = now
	}
	after := releaseAfter
	if c.forkSource != "" && c.session == "" {
		after = forkReleaseAfter
	}
	if now.Sub(c.idleFrom) < after {
		return false
	}
	c.closeProcess(false)
	c.closing = true
	return true
}

func (c *Conversation) active() bool {
	return c.busy || len(c.prompts) > 0 || c.activeBackgroundCount() > 0
}

func (m *Manager) newConv(id string, spec Spec) *Conversation {
	spec.mgr = m
	spec.stateRefs = m.stateRefs
	spec.isFenceStale = m.isFenceStale
	return New(id, spec, m.deps, m.send)
}

func (m *Manager) registerConvLocked(spec Spec) *Conversation {
	m.seq++
	c := m.newConv("c"+strconv.Itoa(m.seq), spec)
	m.all[c] = true
	if spec.Session != "" {
		m.bySession[spec.Session] = c
	}
	return c
}

func (m *Manager) sessionChanged(c *Conversation, before, after string) {
	m.mu.Lock()
	if before != "" && m.bySession[before] == c {
		delete(m.bySession, before)
	}
	if strings.TrimSpace(after) != "" {
		m.bySession[after] = c
	}
	m.mu.Unlock()
	if c != nil && c.delegatedTaskID != "" && strings.TrimSpace(after) != "" {
		round, gen := c.delegatedRound, c.delegatedGeneration
		_, _ = m.delegationsStore().Update(c.delegatedTaskID, func(t *DelegationTask) error {
			if (round > 0 && !t.MatchesRound(round, gen)) || t.ChildSession == after {
				return nil
			}
			t.ChildSession = after
			return nil
		})
		m.refreshParentAgentTree(c.delegatedParentSession)
	}
}
