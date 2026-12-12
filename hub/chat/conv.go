package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// nextConvGen 为每个新建的 *Conversation 分配全局单调递增的实例代次，供游标识别重连/重建换对象。
var nextConvGen atomic.Uint64

const (
	// maxItemLogEntries 是有界条目变更日志最多保留的条数；消费者游标落后超出窗口时自动回退 Full: true。
	maxItemLogEntries = 512
	// maxTurnLogEntries 是有界轮次事件日志最多保留的条数。
	maxTurnLogEntries = 64
)

type itemLogEntry struct {
	seq    uint64
	change ItemsChange
}

type turnLogEntry struct {
	seq  uint64
	turn Turn
}

// Revs 是对话各状态块与退后台唤醒源头的单调版本号快照，由真实写点（applyState、applyItems、applyTurn、连接通断）推进。
type Revs struct {
	Core        uint64
	Commands    uint64
	Usage       uint64
	Tasks       uint64
	Todos       uint64
	Artifacts   uint64
	Swarm       uint64
	AgentTree   uint64
	Watched     uint64
	Prompts     uint64
	Queued      uint64
	Composer    uint64
	StateUrgent uint64
	ItemsStruct uint64
	RecordSteps uint64 // 只在可能改变记录位置或隐藏步骤时推进
	Connected   uint64
}

// Conversation 是 Client 上打开的一个对话。界面按游标用 ReadSince 无副作用地读取推送带来的变化；别的方法把用户的操作发给核心，
// 结果照样经推送回来（发出的消息、改了的模式都从 conv.state、conv.items 里看到）。
type Conversation struct {
	client *Client
	name   string
	gen    uint64
	// api 是发请求用的句柄，自动带上 name。
	api  coreapi.Conv
	spec Spec

	mu sync.Mutex
	// state 是核心推来的 conv.state 合并到现在的样子（applyState）。
	state     State
	items     []items.Item
	recordKey recordKey
	records   map[string]CrewGroup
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
	// busyBeforeDisconnect：断线前对话正处于 busy（含 turnRunning），在重连并拿到新状态前保持租约不因断线清 busy 误拆连接。
	busyBeforeDisconnect bool
	// forked：这是分支（conv.fork 来的），还没有会话号时按 key 重新打开。
	forked bool
	// 非破坏性有界条目与轮次变更日志（受 mu 保护）：ReadSince 按游标切片，绝不消费修改。
	itemSeq     uint64
	itemLogBase uint64
	itemLog     []itemLogEntry
	turnSeq     uint64
	turnLogBase uint64
	turnLog     []turnLogEntry
	revs        Revs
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

// Update 是 ReadSince 在同一把锁内原子读出的状态、版本号与游标增量。
type Update struct {
	// CrewRecords 与对话缓存共享，调用方只读。
	CrewRecords map[string]CrewGroup
	// State 是此刻的状态（整份，每次推送都是新解的，界面拿着不会被后来的推送改掉；只读）。
	State State
	// Connected：连接在、核心那边这个对话开着。断线重连期间为假，界面照旧显示，但操作会失败。
	Connected bool
	// Busy 报告该对话此刻是否仍处于回答轮次中（同 Busy()）。
	Busy bool
	// CanSwitchHarness 报告该对话此刻是否尚未开始、仍可切换工具。
	CanSwitchHarness bool
	// Background 是同一把锁内按本轮基线算好的「后台与多代理」状态。
	Background BackgroundStatus
	// TurnActivity 仅在经 ReadSinceIn 读取且 Busy 为真时在同一把锁内按当前状态与条目原子算出。
	TurnActivity *TurnActivity
	// Revs 是此刻各状态块与退后台唤醒源头的单调版本号。
	Revs Revs
	// ItemSeq 与 TurnSeq 是本次读取锚定到的最新条目/轮次游标，调用方下次原样传回 ReadSince。
	ItemSeq uint64
	TurnSeq uint64
	// Items 是自 itemCursor 以来的条目变化（连续 Append 已在读侧合并）；超窗或 forceFull 时为单条 Full: true 完整副本。
	Items []ItemsChange
	// Turns 是自 turnCursor 以来到达的 conv.turn，按到达顺序（forceFull 时为空）。
	Turns []Turn
}

// ItemsChange 是条目的一次变化（conv.items）：Full 时 Items 是整份，Append 非空时是单条流式文本追加，StepPatch 非空时是单个工作组单步变更，否则从 At 起去掉 Remove 项、换成 Items。
type ItemsChange struct {
	Full      bool             `json:"full"`
	At        int              `json:"at"`
	Remove    int              `json:"remove"`
	Items     []items.Item     `json:"items"`
	Append    *items.Append    `json:"append,omitempty"`
	StepPatch *items.StepPatch `json:"step_patch,omitempty"`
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
	// Preview 是本轮回答（或失败提示）的纯文本开头预览，用于完成通知正文。
	Preview string `json:"preview,omitempty"`
	// Answer 是核心在 conv.turn(finished) 附带的本轮最终回答正文，供息屏静默未拉取 conv.items 的客户端使用。
	Answer string `json:"answer,omitempty"`
}

// Said 是结局那句用界面语言 locale 说出来的文字，取字规则见 `locales.Msg.InOr`。
func (t Turn) Said(locale string) string {
	return locales.Msg{Key: t.Code}.InOr(locale, t.Text)
}

// OutcomeSaid 按结局名称返回界面语言 locale 下的短语；未知结局返回空串。
func OutcomeSaid(outcome, locale string) string {
	return sessionproto.TurnOutcomeSaid(outcome, locale)
}

// conv.turn 的 phase 和 outcome。
const (
	TurnStarted  = "started"
	TurnFinished = "finished"

	OutcomeDone        = sessionproto.TurnOutcomeDone
	OutcomeStopped     = sessionproto.TurnOutcomeStopped
	OutcomeFailed      = sessionproto.TurnOutcomeFailed
	OutcomeInterrupted = sessionproto.TurnOutcomeInterrupted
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
	return &Conversation{client: client, name: name, gen: nextConvGen.Add(1), api: client.api.Conv(name), spec: spec,
		state: State{Harness: h}, watched: map[Target]any{}, wake: make(chan struct{})}
}

// Gen 返回本 *Conversation 实例的全局单调代次。
func (c *Conversation) Gen() uint64 { return c.gen }

// CanSwitchHarness 报告这个对话是否尚未开始，仍可切换 CLI 工具。
func (c *Conversation) CanSwitchHarness() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.CanSwitchHarness()
}

// Name 是这个对话在这条连接上的名字（conv）。
func (c *Conversation) Name() string { return c.name }

// AwayRevs 返回用于退后台唤醒判定的三个正交版本号（可在任意 goroutine 调用）。
func (c *Conversation) AwayRevs() (stateUrgent, itemsStruct, connected uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revs.StateUrgent, c.revs.ItemsStruct, c.revs.Connected
}

// ReadSince 在同一把 conv.mu 锁内原子读取当前状态、各块版本号，并按 (itemCursor, turnCursor) 提取条目与轮次增量。
// 读取完全无副作用且幂等：不消费也不修改任何内部游标。
// 当 forceFull 为真、itemCursor 落后于有界日志保留下限或大于当前 itemSeq 时，Items 自动回退为单条 Full: true 完整快照。
func (c *Conversation) ReadSince(itemCursor, turnCursor uint64, forceFull bool) Update {
	return c.readSince(itemCursor, turnCursor, forceFull, false, "")
}

// ReadSinceIn 在 ReadSince 的同一把锁内额外按界面语言 locale 计算活跃轮次的 TurnActivity，
// 避免调用方二次加锁导致 Busy / Items / WorkRow 错拍。
func (c *Conversation) ReadSinceIn(itemCursor, turnCursor uint64, forceFull bool, locale string) Update {
	return c.readSince(itemCursor, turnCursor, forceFull, true, locale)
}

func (c *Conversation) readSince(itemCursor, turnCursor uint64, forceFull, withActivity bool, locale string) Update {
	c.mu.Lock()
	defer c.mu.Unlock()
	busy := c.state.Busy || c.turnRunning
	u := Update{
		State:            c.state,
		Connected:        c.connected,
		Busy:             busy,
		CanSwitchHarness: c.state.CanSwitchHarness(),
		Revs:             c.revs,
		ItemSeq:          c.itemSeq,
		TurnSeq:          c.turnSeq,
	}
	u.Background = c.backgroundLocked()
	u.CrewRecords = c.recordsLocked()
	if withActivity && busy {
		s := c.state
		s.Busy = true
		act := s.TurnActivity(c.items, locale)
		u.TurnActivity = &act
	}
	u.Items = c.readItemsLocked(itemCursor, forceFull)
	if !forceFull {
		u.Turns = c.readTurnsLocked(turnCursor)
	}
	return u
}

func (c *Conversation) readItemsLocked(itemCursor uint64, forceFull bool) []ItemsChange {
	if forceFull || itemCursor < c.itemLogBase || itemCursor > c.itemSeq {
		cp := slices.Clone(c.items)
		if cp == nil {
			cp = []items.Item{}
		}
		return []ItemsChange{{Full: true, Items: cp}}
	}
	if itemCursor == c.itemSeq {
		return nil
	}
	if itemCursor == 0 && len(c.itemLog) > 1 {
		cp := slices.Clone(c.items)
		if cp == nil {
			cp = []items.Item{}
		}
		return []ItemsChange{{Full: true, Items: cp}}
	}
	var out []ItemsChange
	// merged 攒着 out 末项正在合并的连续 Append 文本，换条目或读完时一次写回，避免逐段拼接的平方级复制。
	// out 末项的 Append 指针仍指向日志里的原件，写回时换成新的副本，不改日志。
	var merged strings.Builder
	merging := false
	flush := func() {
		if !merging {
			return
		}
		last := &out[len(out)-1]
		a := *last.Append
		a.Text = merged.String()
		last.Append = &a
		merged.Reset()
		merging = false
	}
	for _, e := range c.itemLog {
		if e.seq <= itemCursor {
			continue
		}
		ch := e.change
		if ch.Append != nil && len(out) > 0 {
			last := &out[len(out)-1]
			if !last.Full && last.Append != nil && last.At == ch.At &&
				last.Append.ID == ch.Append.ID && last.Append.StepID == ch.Append.StepID {
				if !merging {
					merged.WriteString(last.Append.Text)
					merging = true
				}
				merged.WriteString(ch.Append.Text)
				continue
			}
		}
		flush()
		out = append(out, ch)
	}
	flush()
	return out
}

// Versions 是 ReadSince 会锚定的各块版本号与条目、轮次游标，不复制状态与条目。调用方先比它，有变化再 ReadSince。
func (c *Conversation) Versions() (revs Revs, itemSeq, turnSeq uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revs, c.itemSeq, c.turnSeq
}

func (c *Conversation) readTurnsLocked(turnCursor uint64) []Turn {
	if turnCursor >= c.turnSeq {
		return nil
	}
	var out []Turn
	for _, e := range c.turnLog {
		if e.seq > turnCursor {
			out = append(out, e.turn)
		}
	}
	return out
}

func (c *Conversation) appendTurnLocked(t Turn) {
	c.turnSeq++
	c.turnLog = append(c.turnLog, turnLogEntry{seq: c.turnSeq, turn: t})
	if len(c.turnLog) > maxTurnLogEntries {
		drop := len(c.turnLog) - maxTurnLogEntries
		c.turnLogBase = c.turnLog[drop-1].seq
		c.turnLog = slices.Clone(c.turnLog[drop:])
	}
}

func (c *Conversation) appendItemLogLocked(msg ItemsChange) {
	c.itemSeq++
	if msg.Full {
		c.itemLog = []itemLogEntry{{seq: c.itemSeq, change: msg}}
		c.itemLogBase = c.itemSeq - 1
		return
	}
	c.itemLog = append(c.itemLog, itemLogEntry{seq: c.itemSeq, change: msg})
	if len(c.itemLog) > maxItemLogEntries {
		drop := len(c.itemLog) - maxItemLogEntries
		c.itemLogBase = c.itemLog[drop-1].seq
		c.itemLog = slices.Clone(c.itemLog[drop:])
	}
}

// Items 是此刻的整份条目（副本）。界面和推送对不上时用它整份重来。
func (c *Conversation) Items() []items.Item {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.items)
}

// HasItems 报告对话当前是否已有条目（无切片拷贝）。
func (c *Conversation) HasItems() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items) > 0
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
	if c.state.Session != "" && c.state.Session != spec.Session {
		// 换过会话号时由核心按新号查记录，不能再传原会话的文件、标题和预览。
		spec.Session = c.state.Session
		spec.File, spec.Title, spec.Preview = "", "", ""
	}
	// 还没有会话号时按核心给的 key 接回核心里那一个（连接重建后），不另开一个：它可能正在回答第一条消息
	key := ""
	if spec.Session == "" {
		key = cmp.Or(c.state.Key, spec.Key)
	}
	drops := c.drops
	optSeq := c.optSeq
	c.mu.Unlock()
	open := coreapi.OpenSpec{Session: spec.Session, File: spec.File, Key: key, Cwd: spec.Cwd, Title: spec.Title, Preview: spec.Preview,
		Harness: spec.Harness, Options: spec.Options, Choices: spec.Choices}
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
	prevConn := c.connected
	c.opened = true
	c.stale = c.drops != drops
	c.connected = !c.stale
	if c.connected != prevConn {
		c.revs.Connected++
		c.revs.Core++
		c.revs.Composer++
	}
	if c.connected {
		c.busyBeforeDisconnect = false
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
	prevConn := c.connected
	prevBusy := c.state.Busy || c.turnRunning
	c.connected = false
	c.turnRunning = false
	c.state.Busy, c.state.TurnStartedAt = false, 0
	c.busyBeforeDisconnect = c.busyBeforeDisconnect || prevBusy
	c.sentOptSeq = 0
	c.drops++
	c.stale = c.stale || c.opened
	c.needCloseBeforeReopen = false
	if prevConn {
		c.revs.Connected++
		c.revs.Core++
		c.revs.Composer++
	}
	if prevBusy {
		c.revs.Core++
		c.revs.StateUrgent++
		c.revs.Composer++
	}
}

// needsReopen：打开成它的那条连接断了，还没在新连接上重新打开。
func (c *Conversation) needsReopen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stale
}

// ReconnectingBusy 报告该对话断线前正处于回答轮次中、且尚未在新连接上重开恢复。
func (c *Conversation) ReconnectingBusy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stale && c.busyBeforeDisconnect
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
	case coreapi.EventConvAgentTree:
		return c.applyAgentTree(line)
	case "conv.turn":
		return c.applyTurn(line)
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
		prevBusy := c.state.Busy || c.turnRunning
		c.turnRunning = true
		c.appendTurnLocked(t)
		if !prevBusy {
			c.revs.Core++
			c.revs.StateUrgent++
			c.revs.Composer++
		}
		c.mu.Unlock()
		return true
	case TurnFinished:
		fn := c.client.eventsSnapshot().OnTurnFinish
		var answer string
		c.mu.Lock()
		c.turnRunning = true
		if fn != nil {
			answer = cmp.Or(t.Answer, lastAnswerText(c.items))
		}
		c.appendTurnLocked(t)
		c.revs.StateUrgent++
		c.mu.Unlock()
		var once sync.Once
		clearBusy := func() {
			once.Do(func() {
				c.mu.Lock()
				c.turnRunning = false
				c.state.Busy, c.state.TurnStartedAt = false, 0
				c.revs.Core++
				c.revs.StateUrgent++
				c.revs.Composer++
				c.mu.Unlock()
				c.changed()
				c.client.notify()
			})
		}
		if fn != nil {
			fn(c, t, answer, clearBusy)
		} else {
			clearBusy()
		}
		return true
	default:
		c.mu.Lock()
		c.appendTurnLocked(t)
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
	state, present, err := applyState(c.state, line, msg.Full)
	if err != nil {
		c.mu.Unlock()
		log.Printf("chat: %s 的 conv.state 解不开：%v", c.name, err)
		return false
	}
	c.state = state
	if msg.Full {
		c.turnRunning = state.Busy
		c.busyBeforeDisconnect = false
	}
	bumpStateRevs(&c.revs, prev, state, present, msg.Full)
	c.mu.Unlock()
	if fn := c.client.eventsSnapshot().OnState; fn != nil {
		fn(c, prev, state)
	}
	return true
}

func swarmWorkingCount(s State) int {
	if s.Swarm == nil {
		return 0
	}
	return s.Swarm.WorkingCount
}

func agentTreeActiveCount(s State) int {
	if s.AgentTree == nil {
		return 0
	}
	return s.AgentTree.ActiveCount
}

func bumpStateRevs(r *Revs, prev, next State, present map[string]json.RawMessage, full bool) {
	if full {
		r.Core++
		r.Commands++
		r.Usage++
		r.Tasks++
		r.Todos++
		r.Artifacts++
		r.Swarm++
		r.AgentTree++
		r.Prompts++
		r.Queued++
		r.Composer++
		r.StateUrgent++
		return
	}
	var coreDirty, composerDirty, promptsTouched bool
	for key := range present {
		switch key {
		case "type", "conv", "full", "last_activity":
			continue
		case "commands":
			r.Commands++
		case "usage":
			r.Usage++
			composerDirty = true
		case "tasks":
			r.Tasks++
		case "todos":
			r.Todos++
		case "artifacts":
			r.Artifacts++
		case "swarm":
			r.Swarm++
		case "agent_tree":
			r.AgentTree++
		case "prompts":
			r.Prompts++
			promptsTouched = true
		case "queued":
			r.Queued++
			composerDirty = true
		case "models", "effort", "ultracode", "speed", "agent", "extra_dirs", "sandbox", "allow_all", "steering":
			composerDirty = true
		case "process", "model", "reported_model", "mode", "harness", "session", "busy", "loading_history", "earlier":
			coreDirty = true
			composerDirty = true
		default:
			if _, known := stateFields[key]; known {
				coreDirty = true
			}
		}
	}
	if coreDirty {
		r.Core++
	}
	if composerDirty {
		r.Composer++
	}
	if prev.Process != next.Process {
		if next.AgentTree != nil {
			r.AgentTree++
		}
		if next.Swarm != nil {
			r.Swarm++
		}
	}
	urgent := prev.Busy != next.Busy ||
		prev.Blocked != next.Blocked ||
		prev.Rewinding != next.Rewinding ||
		prev.Status != next.Status ||
		prev.StatusCode != next.StatusCode ||
		prev.ActiveBackgroundCount() != next.ActiveBackgroundCount() ||
		swarmWorkingCount(prev) != swarmWorkingCount(next) ||
		agentTreeActiveCount(prev) != agentTreeActiveCount(next) ||
		(promptsTouched && (len(prev.Prompts) > 0 || len(next.Prompts) > 0))
	if urgent {
		r.StateUrgent++
	}
}

func (c *Conversation) applyItems(line []byte) bool {
	var msg ItemsChange
	if err := json.Unmarshal(line, &msg); err != nil {
		log.Printf("chat: %s 的 conv.items 解不开：%v", c.name, err)
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	prevHasItems := c.state.hasItems
	if msg.Full {
		c.revs.RecordSteps++
		c.items = msg.Items
		c.state.hasItems = len(c.items) > 0
		c.appendItemLogLocked(msg)
		c.revs.ItemsStruct++
		if c.state.hasItems != prevHasItems {
			c.revs.Core++
			c.revs.Composer++
		}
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
		c.appendItemLogLocked(msg)
		if c.state.hasItems != prevHasItems {
			c.revs.Core++
			c.revs.Composer++
		}
		return true
	}
	if msg.StepPatch != nil {
		next, err := items.ApplyStepPatch(c.items, msg.At, *msg.StepPatch)
		if err != nil {
			log.Printf("chat: %s：%v，重新打开", c.name, err)
			go c.resync()
			return false
		}
		if changesRecordSteps(c.items[msg.At].Steps, *msg.StepPatch) {
			c.revs.RecordSteps++
		}
		c.items = next
		c.state.hasItems = len(c.items) > 0
		c.appendItemLogLocked(msg)
		c.revs.ItemsStruct++
		if c.state.hasItems != prevHasItems {
			c.revs.Core++
			c.revs.Composer++
		}
		return true
	}
	next, err := items.Splice(c.items, msg.At, msg.Remove, msg.Items)
	if err != nil {
		// 和核心那份对不上了（不该发生）：重新打开，核心再推一份整份的
		log.Printf("chat: %s：%v，重新打开", c.name, err)
		go c.resync()
		return false
	}
	if containsSteps(c.items[msg.At:msg.At+msg.Remove]) || containsSteps(msg.Items) {
		c.revs.RecordSteps++
	}
	c.items = next
	c.state.hasItems = len(c.items) > 0
	c.appendItemLogLocked(msg)
	c.revs.ItemsStruct++
	if c.state.hasItems != prevHasItems {
		c.revs.Core++
		c.revs.Composer++
	}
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
