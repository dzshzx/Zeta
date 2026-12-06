package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// Conversation 是 Client 上打开的一个对话。界面用 Take 取走推送带来的变化；别的方法把用户的操作发给核心，
// 结果照样经推送回来（发出的消息、改了的模式都从 conv.state、conv.items 里看到）。
type Conversation struct {
	client *Client
	name   string
	// api 是发请求用的句柄，自动带上 name。
	api  coreapi.Conv
	spec Spec

	mu sync.Mutex
	// state 是核心推来的 conv.state 合并到现在的样子（applyState）。
	state State
	items []items.Item
	// connected：连接在、核心那边这个对话开着；opened：打开成过。
	connected, opened bool
	// stale：打开成它的那条连接已经断了，Reconnected 要重新打开它；在当前连接上打开成的不是。
	stale bool
	// needCloseBeforeReopen：同一条连接上上次 reopen 失败（如超时或同名占位），下次重试前先 conv.close 清掉残留名字。
	needCloseBeforeReopen bool
	// drops 是 disconnected 调过的次数：conv.open 发出到应答记下之间它变了，应答可能是断掉的那条连接上的。
	drops int
	// turnRunning：已收到 conv.turn(started) 或进行中整份状态、尚未完成 turnFinished 清理；保证 turnEnding 触发时 Busy() 仍为 true。
	turnRunning bool
	// forked：这是分支（conv.fork 来的），还没有会话号时按 key 重新打开。
	forked bool
	// pending 是上次 Take 以后的变化。
	pending Update
	// watched 是看着的东西（watch.go）和它们最近推来的样子（*Subagent、*tasks.Output、*SwarmBoard），还没推来时为 nil。
	watched map[Target]any
	// wake 在每次推送带来变化时关上、换一个新的，Wait 等它。
	wake chan struct{}
	// closeNotified 确保每个对话只发一次关闭清理事件（即使主线程先同步通知、后台 Close 再触发 OnClose）。
	closeNotified atomic.Bool
	// optMu 串行化 conv.options 下发，配合 optSeq/sentOptSeq（受 mu 保护）保证并发切换时始终发出最新 Options 快照且失败可重试。
	optMu      sync.Mutex
	optSeq     uint64
	sentOptSeq uint64
}

// ClaimCloseNotify 原子抢占本对话的关闭通知资格，仅首次调用返回 true。
func (c *Conversation) ClaimCloseNotify() bool {
	return c.closeNotified.CompareAndSwap(false, true)
}

// Update 是上次 Take 以后的变化，界面在主线程上照着改自己的样子。
type Update struct {
	// State 是此刻的状态（整份，每次推送都是新解的，界面拿着不会被后来的推送改掉；只读）。
	State State
	// Connected：连接在、核心那边这个对话开着。断线重连期间为假，界面照旧显示，但操作会失败。
	Connected bool
	// Items 是这期间条目的变化，按到达的先后，界面依次套上；有整份的那次时它是第一项，之前的都已丢掉。
	Items []ItemsChange
	// Turns 是这期间到的 conv.turn，按到达的先后。
	Turns []Turn
}

// ItemsChange 是条目的一次变化（conv.items）：Full 时 Items 是整份，Append 非空时是单条流式文本追加，否则从 At 起去掉 Remove 项、换成 Items。
type ItemsChange struct {
	Full   bool          `json:"full"`
	At     int           `json:"at"`
	Remove int           `json:"remove"`
	Items  []items.Item  `json:"items"`
	Append *items.Append `json:"append,omitempty"`
}

// Turn 是 conv.turn：一轮的起止，界面据此提醒（比如回答完了而窗口不在前台时发通知）。
type Turn struct {
	// Phase 是 TurnStarted 或 TurnFinished。
	Phase string `json:"phase"`
	// Outcome 是结束时的结局：OutcomeDone、OutcomeStopped、OutcomeFailed、OutcomeInterrupted。
	Outcome string `json:"outcome"`
	// Text 是结局的一句话（已完成、已停止……，源语言）；Code 是它的种类码，按界面语言出字用 Said。
	Text string `json:"text"`
	Code string `json:"code"`
}

// Said 是结局那句用界面语言 locale 说出来的文字，取字规则见 `locales.Msg.InOr`。
func (t Turn) Said(locale string) string {
	return locales.Msg{Key: t.Code}.InOr(locale, t.Text)
}

// conv.turn 的 phase 和 outcome。
const (
	TurnStarted  = "started"
	TurnFinished = "finished"

	OutcomeDone        = "done"
	OutcomeStopped     = "stopped"
	OutcomeFailed      = "failed"
	OutcomeInterrupted = "interrupted" // 进程意外没了
)

// newConversation：spec.Harness 只记调用方说了的工具（规范化过的名字），没说时留空，打开时照传，由核心按会话记录认
// （列表外的会话不知道是哪种工具，补成默认工具会让核心照默认工具打开）；状态里的工具名补成默认工具，界面照它画。
func newConversation(client *Client, name string, spec Spec) *Conversation {
	if spec.Choices.Harness != nil {
		spec.Harness = *spec.Choices.Harness
	}
	if spec.Harness != "" {
		spec.Harness = sessionproto.NormalizeHarness(spec.Harness)
	}
	h := sessionproto.NormalizeHarness(spec.Harness)
	spec.BeforeOpen = nil
	return &Conversation{client: client, name: name, api: client.api.Conv(name), spec: spec,
		state: State{Harness: h}, watched: map[Target]any{}, wake: make(chan struct{})}
}

// CanSwitchHarness 报告这个对话是否尚未开始，仍可切换 CLI 工具。
func (c *Conversation) CanSwitchHarness() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.CanSwitchHarness()
}

// Name 是这个对话在这条连接上的名字（conv）。
func (c *Conversation) Name() string { return c.name }

// Take 取走上次取走以后的变化。Items、Turns 只有新到的；State、Connected 总是此刻的。
func (c *Conversation) Take() Update {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.pending
	c.pending = Update{}
	u.State, u.Connected = c.state, c.connected
	return u
}

// TakeAll 同 Take，只是 Items 换成此刻的整份条目：在同一把锁里取，整份和之后的 Take 之间不漏也不重。界面开始看这个对话时用。
func (c *Conversation) TakeAll() Update {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.pending
	c.pending = Update{}
	u.State, u.Connected = c.state, c.connected
	u.Items = []ItemsChange{{Full: true, Items: slices.Clone(c.items)}}
	return u
}

// Items 是此刻的整份条目（副本）。界面和推送对不上时用它整份重来。
func (c *Conversation) Items() []items.Item {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.items)
}

const closeBeforeReopenTimeout = 5 * time.Second

// reopen 在重连后重新打开本对话；同一连接上先前重试失败过时先尽力 conv.close 清掉核心可能残留的同名占位。
func (c *Conversation) reopen(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if !c.stale {
		c.mu.Unlock()
		return nil
	}
	needClose := c.needCloseBeforeReopen
	drops := c.drops
	c.mu.Unlock()
	if needClose {
		closeCtx, cancel := context.WithTimeout(ctx, closeBeforeReopenTimeout)
		_ = c.api.Close(closeCtx)
		cancel()
		c.mu.Lock()
		if c.drops == drops {
			c.needCloseBeforeReopen = false
		}
		c.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	err := c.open(ctx)
	if err != nil {
		c.mu.Lock()
		if c.drops == drops && c.stale {
			c.needCloseBeforeReopen = true
		}
		c.mu.Unlock()
	}
	return err
}

// open 发 conv.open。重连后再发一次时，接着的是此前收到的会话号（新对话第一轮以后才有）。
func (c *Conversation) open(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	spec := c.spec
	if c.state.Session != "" {
		spec.Session = c.state.Session
	}
	// 还没有会话号时按核心给的 key 接回核心里那一个（连接重建后），不另开一个：它可能正在回答第一条消息
	key := ""
	if spec.Session == "" {
		key = cmp.Or(c.state.Key, spec.Key)
	}
	drops := c.drops
	optSeq := c.optSeq
	c.mu.Unlock()
	opts := MergeOptions(spec.Options, OpenOptions{Phone: spec.Phone, MCPConfig: spec.MCPConfig})
	open := coreapi.OpenSpec{Session: spec.Session, File: spec.File, Key: key, Cwd: spec.Cwd, Title: spec.Title,
		Harness: spec.Harness, Options: opts, Choices: spec.Choices}
	err := c.api.Open(ctx, open)
	if err != nil && key != "" && !c.forked && !spec.KeyOnly && codeOf(err) == codeConversationGone {
		// 按 key 接回的对话核心里已经没有了（没人拿着、闲着时被收掉）：照新对话打开，核心推来新的 key 后以后按新的接回
		c.mu.Lock()
		c.spec.Key = ""
		if c.state.Key == key {
			c.state.Key = ""
		}
		c.mu.Unlock()
		open.Key = ""
		err = c.api.Open(ctx, open)
	}
	if err != nil {
		return err
	}
	if c.markOpened(drops, optSeq) {
		c.rewatch(ctx)
		if c.hasPendingOptions() {
			_ = c.FlushOptions(ctx)
		}
	}
	c.client.notify()
	return nil
}

// markOpened 记下打开成了，drops 是发 conv.open 之前的 c.drops。这期间连接断过时应答是断掉的那条连接上的
// （hostlink 断开时在途的请求出错返回、不重发；断开总是在重连之前报，重连至少隔一秒）：标成没连上、留给 Reconnected
// 重新打开，返回 false。
func (c *Conversation) markOpened(drops int, optSeq uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opened = true
	c.stale = c.drops != drops
	c.connected = !c.stale
	if c.connected {
		c.needCloseBeforeReopen = false
		if c.sentOptSeq < optSeq {
			c.sentOptSeq = optSeq
		}
	}
	return c.connected
}

func (c *Conversation) hasPendingOptions() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.optSeq > c.sentOptSeq
}

// disconnected 标成没连上；打开成过的要在重连后重新打开。
func (c *Conversation) disconnected() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connected = false
	c.turnRunning = false
	c.sentOptSeq = 0
	c.drops++
	c.stale = c.stale || c.opened
	c.needCloseBeforeReopen = false
}

// needsReopen：打开成它的那条连接断了，还没在新连接上重新打开。
func (c *Conversation) needsReopen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stale
}

// apply 合并一条推送，有变化时返回 true。
func (c *Conversation) apply(kind string, line []byte) bool {
	switch kind {
	case "conv.state":
		return c.applyState(line)
	case "conv.items":
		return c.applyItems(line)
	case "conv.subagent":
		return c.applySubagent(line)
	case "conv.task_output":
		return c.applyTaskOutput(line)
	case coreapi.EventConvSwarm:
		return c.applySwarm(line)
	case "conv.turn":
		return c.applyTurn(line)
	case "conv.mcp", "conv.reply", "conv.phone_cancel":
		if fn := c.client.eventsSnapshot().OnPhone; fn != nil {
			fn(c, kind, slices.Clone(line))
		}
		return false
	}
	return false
}

func (c *Conversation) applyTurn(line []byte) bool {
	var t Turn
	if json.Unmarshal(line, &t) != nil {
		return false
	}
	switch t.Phase {
	case TurnStarted:
		c.mu.Lock()
		c.turnRunning = true
		c.pending.Turns = append(c.pending.Turns, t)
		c.mu.Unlock()
		return true
	case TurnFinished:
		c.mu.Lock()
		c.turnRunning = true
		answer := lastAnswerText(c.items)
		c.pending.Turns = append(c.pending.Turns, t)
		c.mu.Unlock()
		var once sync.Once
		clearBusy := func() {
			once.Do(func() {
				c.mu.Lock()
				c.turnRunning = false
				c.state.Busy = false
				c.mu.Unlock()
				c.changed()
				c.client.notify()
			})
		}
		if fn := c.client.eventsSnapshot().OnTurnFinish; fn != nil {
			fn(c, t, answer, clearBusy)
		} else {
			clearBusy()
		}
		return true
	default:
		c.mu.Lock()
		c.pending.Turns = append(c.pending.Turns, t)
		c.mu.Unlock()
		return true
	}
}

func (c *Conversation) applyState(line []byte) bool {
	var msg struct {
		Full bool `json:"full"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return false
	}
	c.mu.Lock()
	prev := c.state
	state, err := applyState(c.state, line, msg.Full)
	if err != nil {
		c.mu.Unlock()
		log.Printf("chat: %s 的 conv.state 解不开：%v", c.name, err)
		return false
	}
	c.state = state
	if msg.Full {
		c.turnRunning = state.Busy
	}
	c.mu.Unlock()
	if fn := c.client.eventsSnapshot().OnState; fn != nil {
		fn(c, prev, state)
	}
	return true
}

func (c *Conversation) applyItems(line []byte) bool {
	var msg ItemsChange
	if err := json.Unmarshal(line, &msg); err != nil {
		log.Printf("chat: %s 的 conv.items 解不开：%v", c.name, err)
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if msg.Full {
		c.items = msg.Items
		c.state.hasItems = len(c.items) > 0
		c.pending.Items = []ItemsChange{msg}
		return true
	}
	if msg.Append != nil {
		next, err := items.ApplyAppend(c.items, msg.At, *msg.Append)
		if err != nil {
			log.Printf("chat: %s：%v，重新打开", c.name, err)
			go c.resync()
			return false
		}
		c.items = next
		c.state.hasItems = len(c.items) > 0
		if n := len(c.pending.Items); n > 0 {
			last := &c.pending.Items[n-1]
			if !last.Full && last.Append != nil && last.At == msg.At &&
				last.Append.ID == msg.Append.ID && last.Append.StepID == msg.Append.StepID {
				merged := *last.Append
				merged.Text += msg.Append.Text
				last.Append = &merged
				return true
			}
		}
		c.pending.Items = append(c.pending.Items, msg)
		return true
	}
	next, err := items.Splice(c.items, msg.At, msg.Remove, msg.Items)
	if err != nil {
		// 和核心那份对不上了（不该发生）：重新打开，核心再推一份整份的
		log.Printf("chat: %s：%v，重新打开", c.name, err)
		go c.resync()
		return false
	}
	c.items = next
	c.state.hasItems = len(c.items) > 0
	c.pending.Items = append(c.pending.Items, msg)
	return true
}

// resync 关掉再打开这个对话，拿到整份的状态和条目。
func (c *Conversation) resync() {
	ctx, cancel := context.WithTimeout(context.Background(), OpenTimeout)
	defer cancel()
	_ = c.api.Close(ctx)
	if err := c.open(ctx); err != nil {
		log.Printf("chat: %s 重新打开失败：%v", c.name, err)
		c.disconnected()
		c.client.notify()
	}
}

// Session 是这个对话此刻的会话号：接着旧会话时是它；新对话第一轮以后才有，之前为空。
func (c *Conversation) Session() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Session != "" {
		return c.state.Session
	}
	return c.spec.Session
}

// Key 是核心给这个对话的 key（还没收到推送时回退到打开时的 spec.Key，conversation_gone 退回新对话时已清空），不复制整份状态。可以在任何 goroutine 里调。
func (c *Conversation) Key() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cmp.Or(c.state.Key, c.spec.Key)
}

// State 是此刻的状态（同 Take 给的那份，不取走变化）。可以在任何 goroutine 里调。
func (c *Conversation) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Connected 报告连接是否在且核心那边这个对话正开着。可以在任何 goroutine 里调。
func (c *Conversation) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected
}

// StepSig 是对话末尾条目与工作组末尾步骤的轻量只读签名（不含流式正文 Text，零分配），
// 供退后台推送节流在忽略纯流式吐字的同时，及时感知工具步骤与条目切换。
type StepSig struct {
	ItemCount  int
	LastKind   items.Kind
	LastID     string
	StepCount  int
	StepID     string
	StepKind   items.StepKind
	StepName   string
	StepStatus items.ToolStatus
	StepRun    bool
}

// StepSignature 返回对话当前末尾条目与步骤的轻量签名（可在任意 goroutine 调用）。
func (c *Conversation) StepSignature() StepSig {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(c.items)
	if n == 0 {
		return StepSig{}
	}
	last := c.items[n-1]
	sig := StepSig{ItemCount: n, LastKind: last.Kind, LastID: last.ID}
	if last.Kind == items.Work && len(last.Steps) > 0 {
		st := last.Steps[len(last.Steps)-1]
		sig.StepCount = len(last.Steps)
		sig.StepID = st.ID
		sig.StepKind = st.Kind
		sig.StepName = st.Name
		sig.StepStatus = st.Status
		sig.StepRun = st.Running()
	}
	return sig
}

// changed 叫醒在 Wait 的：推送带来了变化。
func (c *Conversation) changed() {
	c.mu.Lock()
	close(c.wake)
	c.wake = make(chan struct{})
	c.mu.Unlock()
}

// Wait 等到 done 对此刻的状态和条目为真（推送每带来一次变化看一回），或 ctx 到期（返回 ctx 的错误）。done 持锁调用，
// 不能回头调这个对话的方法。
func (c *Conversation) Wait(ctx context.Context, done func(s State, list []items.Item) bool) error {
	for {
		c.mu.Lock()
		ok, wake := done(c.state, c.items), c.wake
		c.mu.Unlock()
		if ok {
			return nil
		}
		select {
		case <-wake:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// codeConversationGone 是 conv.open 带的 key 指的对话已经不在核心里时应答的 code（docs/core.md「对话」）。
const codeConversationGone = "conversation_gone"

// codeOf 是核心应答出错带的 code（hostlink.ReplyError），别的错误为空。
func codeOf(err error) string {
	var coded interface{ Code() string }
	if errors.As(err, &coded) {
		return coded.Code()
	}
	return ""
}
