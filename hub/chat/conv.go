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

var nextConvGen atomic.Uint64

const (
	maxItemLogEntries = 512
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
	Core           uint64
	Commands       uint64
	Usage          uint64
	Tasks          uint64
	Todos          uint64
	Artifacts      uint64
	Swarm          uint64
	AgentTree      uint64
	TaskOutput     uint64
	Subagent       uint64
	SwarmBoard     uint64
	AgentTreeBoard uint64
	Workflow       uint64 // 看着的工作流页（WorkflowTarget）
	Prompts        uint64
	Queued         uint64
	Composer       uint64
	StateUrgent    uint64
	ItemsStruct    uint64
	RecordSteps    uint64 // 只在可能改变记录位置或隐藏步骤时推进
	Connected      uint64
}

// Conversation 是 Client 上打开的一个对话。界面按游标用 ReadSince 无副作用地读取推送带来的变化；别的方法把用户的操作发给核心，
// 结果照样经推送回来（发出的消息、改了的模式都从 conv.state、conv.items 里看到）。
type Conversation struct {
	client     *Client
	name       string
	gen        uint64
	slot       string
	fence      uint64
	api        coreapi.Conv
	spec       Spec
	harnessErr error

	// toggling 让逐项权限一次只切一项：下一项要在上一项的结果上算
	toggling sync.Mutex

	mu                    sync.Mutex
	state                 State
	items                 []items.Item
	recordKey             recordKey
	records               map[string]CrewGroup
	connected, opened     bool
	openedWithSlot        bool
	liveStateSeen         bool
	itemsSynced           bool
	observedTurnEnd       int64
	stale                 bool
	closed                bool
	seeded                bool
	syncCursor            SyncCursor
	needCloseBeforeReopen bool
	drops                 int
	turnRunning           bool
	busyBeforeDisconnect  bool
	forked                bool
	itemSeq               uint64
	itemLogBase           uint64
	itemLog               []itemLogEntry
	turnSeq               uint64
	turnLogBase           uint64
	turnLog               []turnLogEntry
	revs                  Revs
	watched               map[Target]any
	watchStreams          map[Target]*watchStream
	watchEpoch            uint64
	wake                  chan struct{}
	closeNotified         atomic.Bool
	optMu                 sync.Mutex
	optSeq                uint64
	sentOptSeq            uint64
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
	Full       bool             `json:"full"`
	At         int              `json:"at"`
	Remove     int              `json:"remove"`
	Items      []items.Item     `json:"items"`
	Append     *items.Append    `json:"append,omitempty"`
	StepPatch  *items.StepPatch `json:"step_patch,omitempty"`
	Epoch      string           `json:"epoch,omitempty"`
	Digest     string           `json:"digest,omitempty"`
	PrevDigest string           `json:"prev_digest,omitempty"`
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
	// StopReason 是本轮结束时的原生停止原因（如 end_turn / max_tokens / refusal / cancelled）。
	StopReason string `json:"stop_reason,omitempty"`
	// TurnEnd 是核心在 conv.turn(finished) 透传的单调完成回合水位。
	TurnEnd int64 `json:"turn_end,omitempty"`
}

// Said 是结局那句用界面语言 locale 说出来的文字，取字规则见 `locales.Msg.InOr`。
func (t Turn) Said(locale string) string {
	return locales.Msg{Key: t.Code}.InOr(locale, t.Text)
}

// OutcomeSaid 按结局名称返回界面语言 locale 下的短语；未知结局返回空串。
func OutcomeSaid(outcome, locale string) string {
	return sessionproto.TurnOutcomeSaid(outcome, locale)
}

const (
	TurnStarted  = "started"
	TurnFinished = "finished"

	OutcomeDone        = sessionproto.TurnOutcomeDone
	OutcomeStopped     = sessionproto.TurnOutcomeStopped
	OutcomeFailed      = sessionproto.TurnOutcomeFailed
	OutcomeInterrupted = sessionproto.TurnOutcomeInterrupted
)

func resolveSpecHarness(spec Spec) (Spec, string, error) {
	if spec.Choices.Harness != nil {
		spec.Harness = *spec.Choices.Harness
	}
	if spec.Harness == "" {
		return spec, sessionproto.DefaultNewHarness(), nil
	}
	parsed, err := sessionproto.ParseHarness(spec.Harness)
	if err != nil {
		return spec, "", err
	}
	spec.Harness = parsed
	return spec, parsed, nil
}

func newConversation(client *Client, name string, spec Spec, slot string, fence uint64) *Conversation {
	resolved, h, harnessErr := resolveSpecHarness(spec)
	return newResolvedConversation(client, name, resolved, h, harnessErr, slot, fence)
}

func newResolvedConversation(client *Client, name string, spec Spec, harness string, harnessErr error, slot string, fence uint64) *Conversation {
	seed := spec.Seed
	spec.BeforeOpen = nil
	spec.Seed = nil
	c := &Conversation{client: client, name: name, gen: nextConvGen.Add(1), slot: slot, fence: fence, openedWithSlot: slot != "", api: client.api.Conv(name), spec: spec, harnessErr: harnessErr,
		state: State{Harness: harness}, watched: map[Target]any{}, watchStreams: map[Target]*watchStream{}, wake: make(chan struct{})}
	if seed != nil {
		seedItems := cloneItems(seed.Items)
		seedState := sanitizeSeedState(seed.State)
		if seedState.Harness == "" {
			seedState.Harness = harness
		}
		seedState.hasItems = len(seedItems) > 0
		c.seeded = true
		c.state = seedState
		c.items = seedItems
		c.syncCursor = seed.Cursor
		c.syncCursor.Count = len(seedItems)
		c.syncCursor.Earlier = seedState.Earlier
		c.itemSeq = 1
		if seedItems == nil {
			seedItems = []items.Item{}
		}
		c.itemLog = []itemLogEntry{{seq: 1, change: ItemsChange{Full: true, Items: seedItems}}}
	}
	return c
}

// Gen 返回本 *Conversation 实例的全局单调代次。
func (c *Conversation) Gen() uint64 { return c.gen }

// CanSwitchHarness 报告这个对话是否尚未开始，仍可切换 CLI 工具。
func (c *Conversation) CanSwitchHarness() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.CanSwitchHarness()
}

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
	u.Background = c.backgroundLocked(locale)
	u.CrewRecords = c.recordsLocked()
	if withActivity && busy {
		s := c.state
		s.Busy = true
		act := s.TurnActivity(c.items, locale)
		u.TurnActivity = &act
	}
	u.Items = c.readItemsLocked(itemCursor, forceFull)
	if withActivity {
		c.fillAppendPreviewsLocked(u.Items)
	}
	if !forceFull {
		u.Turns = c.readTurnsLocked(turnCursor)
	}
	return u
}

// fillAppendPreviewsLocked 给追加思考正文的变化带上追加后的那一行摘要：收的那端只拿到一小段，正文的全貌在这里。
func (c *Conversation) fillAppendPreviewsLocked(changes []ItemsChange) {
	for i := range changes {
		ap := changes[i].Append
		if ap == nil || ap.StepID == "" {
			continue
		}
		// 追加的几乎总在末尾，从后往前找
		at := len(c.items) - 1
		for at >= 0 && c.items[at].ID != ap.ID {
			at--
		}
		if at < 0 {
			continue
		}
		steps := c.items[at].Steps
		for j := len(steps) - 1; j >= 0; j-- {
			if steps[j].ID == ap.StepID {
				filled := *ap // 变化记录还要给别的读者，不能就地改
				filled.Preview = steps[j].LivePreview()
				changes[i].Append = &filled
				break
			}
		}
	}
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
	c.openedWithSlot = false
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

func (c *Conversation) open(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return context.Canceled
	}
	if c.harnessErr != nil {
		err := c.harnessErr
		c.mu.Unlock()
		return err
	}
	spec := c.spec
	if c.state.Session != "" && c.state.Session != spec.Session {
		spec.Session = c.state.Session
		spec.File, spec.Title, spec.Preview = "", "", ""
	}
	key := ""
	if spec.Session == "" {
		key = cmp.Or(c.state.Key, spec.Key)
	}
	drops := c.drops
	optSeq := c.optSeq
	slot, fence := c.slot, c.fence
	syncHint := c.syncHintLocked()
	c.mu.Unlock()
	open := coreapi.OpenSpec{Session: spec.Session, File: spec.File, Key: key, Cwd: spec.Cwd, Title: spec.Title, Preview: spec.Preview,
		Harness: spec.Harness, Options: spec.Options, Choices: spec.Choices, Sync: syncHint, Slot: slot, Fence: fence}
	if c.client.isSlotFenceStale(slot, fence) {
		return context.Canceled
	}
	err := c.api.Open(ctx, open)
	if err != nil && key != "" && !c.forked && !spec.KeyOnly && codeOf(err) == codeConversationGone {
		c.mu.Lock()
		c.spec.Key = ""
		if c.state.Key == key {
			c.state.Key = ""
		}
		c.mu.Unlock()
		open.Key = ""
		if spec.Session == "" {
			open.Sync = nil
		}
		err = c.api.Open(ctx, open)
	}
	if err != nil {
		return err
	}
	connected, becameReady, wasClosed := c.markOpened(drops, optSeq)
	if wasClosed {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeBeforeReopenTimeout)
		_ = c.api.Close(closeCtx)
		cancel()
		c.client.forget(c)
		return nil
	}
	if becameReady {
		if fn := c.client.eventsSnapshot().OnReadReady; fn != nil {
			fn(c)
		}
	}
	if connected {
		c.rewatch(ctx)
		if c.hasPendingOptions() {
			_ = c.FlushOptions(ctx)
		}
	}
	c.client.notify()
	return nil
}

func (c *Conversation) markOpened(drops int, optSeq uint64) (connected, becameReady, wasClosed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false, false, true
	}
	wasReady := c.readyForReadLocked()
	prevConn := c.connected
	c.opened = true
	c.slot = ""
	c.fence = 0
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
		c.resetWatchStreamsLocked()
	}
	return c.connected, !wasReady && c.readyForReadLocked(), false
}

func (c *Conversation) hasPendingOptions() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.optSeq > c.sentOptSeq
}

func (c *Conversation) disconnected() {
	c.mu.Lock()
	defer c.mu.Unlock()
	prevConn := c.connected
	prevBusy := c.state.Busy || c.turnRunning
	c.connected = false
	c.liveStateSeen = false
	c.itemsSynced = false
	c.observedTurnEnd = 0
	c.turnRunning = false
	c.state.Busy, c.state.TurnStartedAt, c.state.TurnEnd = false, 0, 0
	c.busyBeforeDisconnect = c.busyBeforeDisconnect || prevBusy
	c.sentOptSeq = 0
	c.drops++
	c.stale = c.stale || c.opened
	c.needCloseBeforeReopen = false
	c.resetWatchStreamsLocked()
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
		if t.Outcome != OutcomeStopped && t.TurnEnd > c.observedTurnEnd {
			c.observedTurnEnd = t.TurnEnd
		}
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
	var msg statePush
	if err := msg.decode(line, c.client.stateRefs); err != nil {
		log.Printf("chat: %s 的 conv.state 解不开：%v", c.name, err)
		return false
	}
	c.mu.Lock()
	prev := c.state
	msg.applyTo(&c.state)
	state := c.state
	c.liveStateSeen = true
	if prev.Session != "" && state.Session != prev.Session {
		if _, has := msg.present["turn_end"]; !has && !msg.Full {
			c.state.TurnEnd = 0
			state.TurnEnd = 0
		}
		c.observedTurnEnd = c.state.TurnEnd
		c.itemsSynced = false
	} else if state.TurnEnd > c.observedTurnEnd {
		c.observedTurnEnd = state.TurnEnd
	}
	if state.LoadingHistory {
		c.itemsSynced = false
	}
	if msg.Full {
		c.turnRunning = state.Busy
		c.busyBeforeDisconnect = false
	}
	if _, hasSync := msg.present["items_sync"]; hasSync && msg.ItemsSync == "unchanged" {
		c.syncCursor = SyncCursor{
			Epoch:      msg.ItemsEpoch,
			Count:      len(c.items),
			Digest:     msg.ItemsDigest,
			PrevDigest: msg.ItemsPrevDigest,
			Earlier:    state.Earlier,
		}
		if !state.LoadingHistory {
			c.itemsSynced = true
			c.openedWithSlot = false
		}
	} else if _, hasEarlier := msg.present["earlier"]; hasEarlier {
		c.syncCursor.Earlier = state.Earlier
	}
	prevRevs := c.revs
	bumpStateRevs(&c.revs, prev, state, msg.present, msg.Full)
	c.bumpWatchedByState(prevRevs, prev, state)
	if live := state.SessionAlive(); live != prev.SessionAlive() {
		if b, _ := watchedAs[AgentTreeBoard](c, AgentTreeTarget()); b != nil {
			source := b.source
			source.live = live
			c.followAgentTreeLocked(source)
		}
	}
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
		case "type", "conv", "full", "last_activity", "turn_end":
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
		case "prompts", "delegated_prompts":
			r.Prompts++
			promptsTouched = true
		case "queued":
			r.Queued++
			composerDirty = true
		case "models", "config_options", "effort", "speed", "speed_inherited", "agent", "extra_dirs", "sandbox", "allow_all", "steering", "stop_reason":
			composerDirty = true
		case "process", "agent_control", "model", "reported_model", "mode", "harness", "session", "busy", "loading_history", "earlier":
			coreDirty = true
			composerDirty = true
		case "next_suggestion":
			coreDirty = true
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
	if (prev.SessionAlive() != next.SessionAlive() || prev.Harness != next.Harness) && next.AgentTree != nil {
		r.AgentTree++
	}
	if prev.Process != next.Process && next.Swarm != nil {
		r.Swarm++
	}
	prevSharedBlocked := prev.Blocked && prev.Occupant != nil && prev.Occupant.Shared
	nextSharedBlocked := next.Blocked && next.Occupant != nil && next.Occupant.Shared
	urgent := prev.Busy != next.Busy ||
		prev.Blocked != next.Blocked ||
		prevSharedBlocked != nextSharedBlocked ||
		prev.Status != next.Status ||
		prev.StatusCode != next.StatusCode ||
		prev.ActiveBackgroundCount() != next.ActiveBackgroundCount() ||
		swarmWorkingCount(prev) != swarmWorkingCount(next) ||
		agentTreeActiveCount(prev) != agentTreeActiveCount(next) ||
		(promptsTouched && (len(prev.Prompts) > 0 || len(next.Prompts) > 0 || len(prev.DelegatedPrompts) > 0 || len(next.DelegatedPrompts) > 0))
	if urgent {
		r.StateUrgent++
	}
}

// bumpWatchedByState 在这次 conv.state 变化影响已订阅扩展视图的读取结果时推进对应目标的序号：
// TaskOutput 仅依赖 conv.task_output；Subagent 与未加载的看板还会读取 state.Tasks/Swarm/AgentTree/SessionAlive；
// 工作流页只看自己那次运行的摘要、任务和会话有没有进程在跑。
func (c *Conversation) bumpWatchedByState(prevRevs Revs, prev, next State) {
	tasksChanged := c.revs.Tasks != prevRevs.Tasks
	swarmChanged := c.revs.Swarm != prevRevs.Swarm
	agentTreeChanged := c.revs.AgentTree != prevRevs.AgentTree
	aliveChanged := prev.SessionAlive() != next.SessionAlive()
	harnessChanged := prev.Harness != next.Harness
	if !tasksChanged && !swarmChanged && !agentTreeChanged && !aliveChanged && !harnessChanged {
		return
	}
	for target, val := range c.watched {
		switch target.kind {
		case watchSubagent:
			if tasksChanged || swarmChanged || agentTreeChanged || harnessChanged {
				c.revs.Subagent = prevRevs.Subagent + 1
			}
		case watchSwarm:
			if swarmChanged {
				if b, _ := val.(*SwarmBoard); b == nil || !b.Loaded {
					c.revs.SwarmBoard = prevRevs.SwarmBoard + 1
				}
			}
		case watchAgentTree:
			if b, _ := val.(*AgentTreeBoard); harnessChanged || (b == nil && (swarmChanged || agentTreeChanged || aliveChanged)) {
				c.revs.AgentTreeBoard = prevRevs.AgentTreeBoard + 1
			}
		case watchWorkflow:
			if c.revs.Workflow == prevRevs.Workflow && (aliveChanged || harnessChanged ||
				(tasksChanged || agentTreeChanged) && !sameWorkflowInputs(prev, next, target.ID)) {
				c.revs.Workflow = prevRevs.Workflow + 1
			}
		}
	}
}

func (c *Conversation) applyItems(line []byte) bool {
	var msg ItemsChange
	if err := json.Unmarshal(line, &msg); err != nil {
		log.Printf("chat: %s 的 conv.items 解不开：%v", c.name, err)
		return false
	}
	epoch, digest, prevDigest := msg.Epoch, msg.Digest, msg.PrevDigest
	msg.Epoch, msg.Digest, msg.PrevDigest = "", "", ""
	c.mu.Lock()
	wasReady := c.readyForReadLocked()
	prevHasItems := c.state.hasItems
	updateCursor := func() {
		if epoch != "" {
			c.syncCursor = SyncCursor{
				Epoch:      epoch,
				Count:      len(c.items),
				Digest:     digest,
				PrevDigest: prevDigest,
				Earlier:    c.state.Earlier,
			}
		}
	}
	var (
		next          []items.Item
		err           error
		structChanged = true
	)
	switch {
	case msg.Full:
		c.revs.RecordSteps++
		next = msg.Items
	case msg.Append != nil:
		next, err = items.ApplyAppend(c.items, msg.At, *msg.Append)
		structChanged = false
	case msg.StepPatch != nil:
		next, err = items.ApplyStepPatch(c.items, msg.At, *msg.StepPatch)
		if err == nil && changesRecordSteps(c.items[msg.At].Steps, *msg.StepPatch) {
			c.revs.RecordSteps++
		}
	default:
		next, err = items.Splice(c.items, msg.At, msg.Remove, msg.Items)
		if err == nil && (containsSteps(c.items[msg.At:msg.At+msg.Remove]) || containsSteps(msg.Items)) {
			c.revs.RecordSteps++
		}
	}
	if err != nil {
		c.syncCursor = SyncCursor{}
		c.mu.Unlock()
		log.Printf("chat: %s：%v，重新打开", c.name, err)
		go c.resync()
		return false
	}
	c.items = next
	c.state.hasItems = len(c.items) > 0
	if !c.state.LoadingHistory {
		c.itemsSynced = true
		c.openedWithSlot = false
	}
	updateCursor()
	c.appendItemLogLocked(msg)
	if structChanged {
		c.revs.ItemsStruct++
	}
	if c.state.hasItems != prevHasItems {
		c.revs.Core++
		c.revs.Composer++
	}
	becameReady := !wasReady && c.readyForReadLocked()
	c.mu.Unlock()
	if becameReady {
		if fn := c.client.eventsSnapshot().OnReadReady; fn != nil {
			fn(c)
		}
	}
	return true
}

func (c *Conversation) resync() {
	c.mu.Lock()
	c.syncCursor = SyncCursor{}
	c.itemsSynced = false
	c.openedWithSlot = false
	c.mu.Unlock()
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

func (c *Conversation) readyForReadLocked() bool {
	return c.connected && c.liveStateSeen && c.itemsSynced && !c.state.LoadingHistory
}

// ReadyForRead 报告本对话是否已在当前连接完成实时状态与条目同步且不在载入历史中（排除离线或 SWR 快照态）。
func (c *Conversation) ReadyForRead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readyForReadLocked()
}

// ObservedTurnEnd 返回当前会话在当前连接上观测到的最大完成回合水位（取 conv.state 与 conv.turn 的最大值）。
func (c *Conversation) ObservedTurnEnd() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return max(c.state.TurnEnd, c.observedTurnEnd)
}

// OpenedWithSlot 报告该对话当前打开时是否绑定了可抢占槽位（如前台 "fg"），且尚未解除绑定或无槽位重开。
func (c *Conversation) OpenedWithSlot() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.openedWithSlot
}

// ClaimSlotDetach 原子抢占解除可抢占槽位的资格：仅在当前仍带槽位标记时清除并返回 true，避免重复派发 conv.detach_slot。
func (c *Conversation) ClaimSlotDetach() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.openedWithSlot {
		return false
	}
	c.openedWithSlot = false
	return true
}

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

const codeConversationGone = "conversation_gone"

func codeOf(err error) string {
	var coded interface{ Code() string }
	if errors.As(err, &coded) {
		return coded.Code()
	}
	return ""
}
