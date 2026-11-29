package chat

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"sync"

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
	// connected：连接在、核心那边这个对话开着；opened：打开成过（重连后要重新打开的只有这些）。
	connected, opened bool
	// forked：这是分支（conv.fork 来的），还没有会话号时按 key 重新打开。
	forked bool
	// pending 是上次 Take 以后的变化。
	pending Update
	// watched 是看着的东西（watch.go）和它们最近推来的样子（*Subagent、*tasks.Output），还没推来时为 nil。
	watched map[Target]any
	// wake 在每次推送带来变化时关上、换一个新的，Wait 等它。
	wake chan struct{}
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

// ItemsChange 是条目的一次变化（conv.items）：Full 时 Items 是整份，否则从 At 起去掉 Remove 项、换成 Items。
type ItemsChange struct {
	Full   bool         `json:"full"`
	At     int          `json:"at"`
	Remove int          `json:"remove"`
	Items  []items.Item `json:"items"`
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

// Said 是结局那句用界面语言 locale 说出来的文字：核心给了种类码时从核心的文字表取，旧核心没给时是 Text。
func (t Turn) Said(locale string) string {
	if t.Code == "" {
		return t.Text
	}
	return locales.Msg{Key: t.Code}.In(locale)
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

func newConversation(client *Client, name string, spec Spec) *Conversation {
	h := sessionproto.NormalizeHarness(spec.Harness)
	if spec.Choices.Harness != nil {
		h = sessionproto.NormalizeHarness(*spec.Choices.Harness)
	}
	spec.Harness = h
	return &Conversation{client: client, name: name, api: client.api.Conv(name), spec: spec,
		state: State{Harness: h}, watched: map[Target]any{}, wake: make(chan struct{})}
}

// CanSwitchHarness 报告这个对话是否尚未开始，仍可切换 CLI 工具。
func (c *Conversation) CanSwitchHarness() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.CanSwitchHarness() && len(c.items) == 0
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

// Items 是此刻的整份条目（副本）。界面和推送对不上时用它整份重来。
func (c *Conversation) Items() []items.Item {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.items)
}

// open 发 conv.open。重连后再发一次时，接着的是此前收到的会话号（新对话第一轮以后才有）。
func (c *Conversation) open(ctx context.Context) error {
	c.mu.Lock()
	spec := c.spec
	if c.state.Session != "" {
		spec.Session = c.state.Session
	}
	if c.state.Harness != "" {
		spec.Harness = c.state.Harness
	}
	key := ""
	if c.forked && spec.Session == "" {
		key = c.state.Key
	}
	c.mu.Unlock()
	harness := ""
	if sessionproto.NormalizeHarness(spec.Harness) == sessionproto.HarnessAgy {
		harness = sessionproto.HarnessAgy
	}
	open := coreapi.OpenSpec{Session: spec.Session, File: spec.File, Key: key, Cwd: spec.Cwd, Title: spec.Title,
		Harness: harness, Options: spec.Options, Choices: spec.Choices}
	if err := c.api.Open(ctx, open); err != nil {
		return err
	}
	c.mu.Lock()
	c.connected, c.opened = true, true
	c.mu.Unlock()
	c.replayLaunchChoices(ctx, spec)
	c.rewatch(ctx)
	c.client.notify()
	return nil
}

func (c *Conversation) replayLaunchChoices(ctx context.Context, spec Spec) {
	if spec.Session != "" {
		return
	}
	if spec.Agent != nil {
		_ = c.api.SetAgent(ctx, *spec.Agent)
	}
	if spec.ExtraDirs != nil {
		_ = c.api.SetExtraDirs(ctx, *spec.ExtraDirs)
	}
	if spec.Sandbox != nil {
		_ = c.api.SetSandbox(ctx, *spec.Sandbox)
	}
}

// disconnected 标成没连上，返回它打开成过没有（重连后要不要重新打开）。
func (c *Conversation) disconnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connected = false
	return c.opened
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
	case "conv.turn":
		var t Turn
		if json.Unmarshal(line, &t) != nil {
			return false
		}
		c.mu.Lock()
		c.pending.Turns = append(c.pending.Turns, t)
		c.mu.Unlock()
		return true
	}
	// conv.mcp、conv.reply、conv.phone_cancel 只发给声明了手机能力的客户端；桌面版不声明，收不到。
	return false
}

func (c *Conversation) applyState(line []byte) bool {
	var msg struct {
		Full bool `json:"full"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	state, err := applyState(c.state, line, msg.Full)
	if err != nil {
		log.Printf("chat: %s 的 conv.state 解不开：%v", c.name, err)
		return false
	}
	c.state = state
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

// State 是此刻的状态（同 Take 给的那份，不取走变化）。可以在任何 goroutine 里调。
func (c *Conversation) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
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
