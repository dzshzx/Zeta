// Package chat 是桌面版的对话：接主机上 zeta-helper serve 的对话协议（conv.*），
// 把核心推来的状态、条目、一轮的起止整理成界面要的样子，并把用户的操作（发消息、停止、插话、回应确认等）
// 发回去。对话的逻辑都在核心里，这里不另存一份对话状态，只照推送合并。
//
// 一个 Client 对应一台主机上的一条 serve 连接。连接本身（SSH 通道、ping、重连）由调用方做：它实现 coreapi.Caller，
// 把收到的每一行推送交给 Client.Handle；断线时调 Disconnected，重连上以后调 Reconnected，让各对话重新打开。
package chat

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// OpenTimeout 是打开一个对话最多等多久（核心可能要先拉起来、载入历史）。
const OpenTimeout = 30 * time.Second

// Client 管一条 serve 连接上打开的各个对话。方法可以在任何 goroutine 里调。
type Client struct {
	api    *coreapi.Client
	notify func()

	reopenSem chan struct{}
	stateRefs *stateRefCache

	mu        sync.Mutex
	seq       int
	convs     map[string]*Conversation
	slotFence map[string]uint64
	events    Events
}

const maxStateRefEntries = 128

type stateRefKey struct {
	field  string
	digest string
}

type stateRefEntry struct {
	key stateRefKey
	raw json.RawMessage
}

// stateRefCache 保存本条连接收过的低频静态元数据（commands / models）原文，
// 供 conv.state 在仅下发 *_digest 时直接回填，断线（Disconnected）时清空。
type stateRefCache struct {
	mu    sync.Mutex
	byKey map[stateRefKey]*list.Element
	order *list.List // Front=MRU, Back=LRU
}

func newStateRefCache() *stateRefCache {
	return &stateRefCache{
		byKey: map[stateRefKey]*list.Element{},
		order: list.New(),
	}
}

func (sc *stateRefCache) store(field, digest string, raw json.RawMessage) {
	if sc == nil || digest == "" || len(raw) == 0 {
		return
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.byKey == nil {
		sc.byKey = map[stateRefKey]*list.Element{}
	}
	if sc.order == nil {
		sc.order = list.New()
	}
	k := stateRefKey{field: field, digest: digest}
	if el, exists := sc.byKey[k]; exists {
		el.Value.(*stateRefEntry).raw = raw
		sc.order.MoveToFront(el)
		return
	}
	if sc.order.Len() >= maxStateRefEntries {
		back := sc.order.Back()
		delete(sc.byKey, back.Value.(*stateRefEntry).key)
		sc.order.Remove(back)
	}
	el := sc.order.PushFront(&stateRefEntry{key: k, raw: raw})
	sc.byKey[k] = el
}

func (sc *stateRefCache) load(field, digest string) (json.RawMessage, bool) {
	if sc == nil || digest == "" {
		return nil, false
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	el, ok := sc.byKey[stateRefKey{field: field, digest: digest}]
	if !ok {
		return nil, false
	}
	sc.order.MoveToFront(el)
	return el.Value.(*stateRefEntry).raw, true
}

func (sc *stateRefCache) observeStateLine(line []byte) {
	if sc == nil || !bytes.Contains(line, []byte("_digest")) {
		return
	}
	var msg struct {
		Commands       json.RawMessage `json:"commands"`
		CommandsDigest string          `json:"commands_digest"`
		Models         json.RawMessage `json:"models"`
		ModelsDigest   string          `json:"models_digest"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	sc.resolve("commands", msg.CommandsDigest, msg.Commands)
	sc.resolve("models", msg.ModelsDigest, msg.Models)
}

// resolve 接收解码器独立分配的只读原文，只有遇到引用时才返回要回填的定义。
func (sc *stateRefCache) resolve(field, digest string, raw json.RawMessage) (json.RawMessage, bool) {
	if digest == "" {
		return nil, false
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		sc.store(field, digest, raw)
		return nil, false
	}
	return sc.load(field, digest)
}

func (sc *stateRefCache) clear() {
	if sc == nil {
		return
	}
	sc.mu.Lock()
	clear(sc.byKey)
	if sc.order != nil {
		sc.order.Init()
	}
	sc.mu.Unlock()
}

// SetEvents 设置结构化生命周期与手机工具事件回调（桌面版不调用时保持零行为变化）。
func (c *Client) SetEvents(e Events) {
	c.mu.Lock()
	c.events = e
	c.mu.Unlock()
}

func (c *Client) eventsSnapshot() Events {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.events
}

// NewClient 建一个 Client。notify 在任何对话有了变化以后调（在收推送或发请求的 goroutine 里），
// 界面据此在主线程上 Take、重画；它不能阻塞，也不能回头调 Client 的方法等结果。
func NewClient(link coreapi.Caller, notify func()) *Client {
	if notify == nil {
		notify = func() {}
	}
	return &Client{
		api:       coreapi.New(link),
		notify:    notify,
		reopenSem: make(chan struct{}, 1),
		stateRefs: newStateRefCache(),
		convs:     map[string]*Conversation{},
	}
}

// Spec 是打开对话时给核心的。
type Spec struct {
	// Session 是接着的会话号，新对话为空。
	Session string
	// Key 是核心里一个还没有会话号的对话（conv.state 的 key）：Session 为空时按它接回那个对话，比如切回一个
	// 还不知道会话号的对话；它已经不在核心里时照新对话打开（KeyOnly 时出错）。
	Key string
	// KeyOnly：只接回 Key 指的那个对话，核心里已经没有它时打开出错，不照新对话打开（为回送应答、打断去找它时用）。
	KeyOnly bool
	// File 是它的会话记录在主机上的路径，载入历史用。
	File    string
	Cwd     string
	Title   string
	Preview string
	Harness string
	// Options 是起进程用的设置，打开以后可以用 SetOptions 改。
	Options coreapi.Options
	// Choices 是用户在这个对话里选的模型、思考强度、权限模式、工具及新对话启动项，Set* 记下，每次打开都带上。
	Choices coreapi.Choices
	// BeforeOpen 在新建 *Conversation 后、发出 conv.open 之前同步调用（可为 nil），
	// 让调用方在首条 conv.state 推送到达之前完成编号与元数据绑定。
	BeforeOpen func(*Conversation)
	// Seed 是可选的跨切换 SWR 缓存快照：Prepare 时立即可供 UI 预渲染，Open/Attach 时带其 Cursor 给核心做条件校验。
	Seed *Snapshot
	// Slot 是可选的可抢占槽位名（如前台对话 "fg"）；同连接同槽位新打开会递增隔离令牌并过滤旧快照。
	Slot string
}

func (c *Client) prepareResolved(spec Spec, harness string, harnessErr error) *Conversation {
	c.mu.Lock()
	c.seq++
	var fence uint64
	if spec.Slot != "" {
		if c.slotFence == nil {
			c.slotFence = map[string]uint64{}
		}
		fence = c.slotFence[spec.Slot] + 1
		c.slotFence[spec.Slot] = fence
	}
	conv := newResolvedConversation(c, "w"+strconv.Itoa(c.seq), spec, harness, harnessErr, spec.Slot, fence)
	c.convs[conv.name] = conv
	c.mu.Unlock()
	if spec.BeforeOpen != nil {
		spec.BeforeOpen(conv)
	}
	return conv
}

// Prepare 创建并登记一个 *Conversation（若 Spec.Seed 非空则同步写入 SWR 快照），但尚未向核心发送 conv.open。
func (c *Client) Prepare(spec Spec) *Conversation {
	resolved, harness, harnessErr := resolveSpecHarness(spec)
	return c.prepareResolved(resolved, harness, harnessErr)
}

// Attach 对 Prepare 好的对话向核心发出 conv.open；失败时从客户端登记表中移除。
func (c *Client) Attach(ctx context.Context, conv *Conversation) error {
	if err := conv.open(ctx); err != nil {
		c.forget(conv)
		return err
	}
	return nil
}

// Forget 从客户端登记表中注销尚未打开或已放弃的对话。
func (c *Client) Forget(conv *Conversation) {
	if conv != nil {
		c.forget(conv)
	}
}

// Open 打开一个对话。核心里已有这个会话时拿到的就是它（别的客户端也开着时，大家看到的是同一份）。
// 返回时第一份整份的状态和条目通常已经到了。
func (c *Client) Open(ctx context.Context, spec Spec) (*Conversation, error) {
	resolved, harness, err := resolveSpecHarness(spec)
	if err != nil {
		return nil, err
	}
	conv := c.prepareResolved(resolved, harness, nil)
	if err := c.Attach(ctx, conv); err != nil {
		return nil, err
	}
	return conv, nil
}

// Conversations 是现在打开着的对话，按打开的先后。
func (c *Client) Conversations() []*Conversation {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*Conversation, 0, len(c.convs))
	for i := 1; i <= c.seq; i++ {
		if conv := c.convs["w"+strconv.Itoa(i)]; conv != nil {
			out = append(out, conv)
		}
	}
	return out
}

// Disconnected：连接断了。清空按连接缓存的状态去重表，各对话标成没连上，等 Reconnected。
func (c *Client) Disconnected() {
	c.stateRefs.clear()
	for _, conv := range c.Conversations() {
		conv.disconnected()
	}
	c.notify()
}

// HasStale 报告是否存在断线后尚未在新连接上重新打开的对话。
func (c *Client) HasStale() bool {
	for _, conv := range c.Conversations() {
		if conv.needsReopen() {
			return true
		}
	}
	return false
}

func (c *Client) reopenOne(ctx context.Context, conv *Conversation) error {
	if !conv.needsReopen() {
		return nil
	}
	err := conv.reopen(ctx)
	if err != nil {
		log.Printf("chat: reopen conv=%s session=%s err=%v", conv.name, conv.Session(), err)
		return err
	}
	log.Printf("chat info: reopen conv=%s session=%s ok", conv.name, conv.Session())
	return nil
}

func (c *Client) Reconnected(ctx context.Context) error {
	select {
	case c.reopenSem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.reopenSem }()

	var first error
	for _, conv := range c.Conversations() {
		if err := ctx.Err(); err != nil {
			if first == nil {
				first = err
			}
			return first
		}
		if err := c.reopenOne(ctx, conv); err != nil {
			if first == nil {
				first = err
			}
			if ctx.Err() != nil {
				return first
			}
		}
	}
	return first
}

func (c *Client) find(name string) *Conversation {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.convs[name]
}

func (c *Client) forget(conv *Conversation) {
	c.mu.Lock()
	if c.convs[conv.name] == conv {
		delete(c.convs, conv.name)
	}
	c.mu.Unlock()
}

func (c *Client) isSlotFenceStale(slot string, fence uint64) bool {
	if slot == "" || fence == 0 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return fence < c.slotFence[slot]
}

type push struct {
	Type  string `json:"type"`
	Conv  string `json:"conv"`
	Slot  string `json:"slot"`
	Fence uint64 `json:"fence"`
}

// Handle 处理 serve 推来的一行（不是 zeta_reply 的那些）。是对话的推送时返回 true，别的（会话列表等）返回 false，
// 由调用方交给别处。推送里的对话已经关掉时照样返回 true，什么也不做。
func (c *Client) Handle(line []byte) bool {
	var p push
	if json.Unmarshal(line, &p) != nil || !isConvPush(p.Type) {
		return false
	}
	if p.Type == "conv.items" && p.Slot != "" && p.Fence > 0 && c.isSlotFenceStale(p.Slot, p.Fence) {
		return true
	}
	conv := c.find(p.Conv)
	if conv == nil {
		if p.Type == "conv.state" {
			c.stateRefs.observeStateLine(line)
		}
		return true
	}
	if conv.apply(p.Type, line) {
		conv.changed()
		c.notify()
	}
	return true
}

// ConversationByName 按连接内对话名（如 w1）查找当前打开的对话。
func (c *Client) ConversationByName(name string) *Conversation {
	if name == "" {
		return nil
	}
	return c.find(name)
}

func isConvPush(t string) bool {
	switch t {
	case "conv.state", "conv.items", "conv.turn", "conv.subagent", "conv.task_output", coreapi.EventConvSwarm, coreapi.EventConvAgentTree:
		return true
	}
	return false
}
