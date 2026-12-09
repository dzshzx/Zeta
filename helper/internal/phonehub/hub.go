// Package phonehub 实现 zeta-helper core 内的手机工具反向中转（phone.*）：
// 接收手机提供端注册（并原子缓存工具清单）、把独立 MCP 进程 zeta-phone-use 发来的 phone.call
// 解析到活跃对话（附带无人值守规则实时拦截）后转发给手机端，并把对话的主机级事件（reply_started / cancel）
// 直接推送给提供端。
package phonehub

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
)

// LookupFunc 按托管进程 host_key 反查当前活跃对话快照；providerClient 为当前提供端的客户端 ID（<=0 表示不填 Conv）。
type LookupFunc func(hostKey string, providerClient int) (conv.PhoneBinding, bool)

// emptyClientKeySentinel 用于在 usedHosts 中记录 client_key 为空的手机工具调用。
const emptyClientKeySentinel = "\x00"

func normalizeClientKey(k string) string {
	if k == "" {
		return emptyClientKeySentinel
	}
	return k
}

// Options 是建 Hub 时的配置。
type Options struct {
	ZetaName        string                                 // 当前核心所属包名（如 zeta / zeta-dev），用于校验 ZETA_HOST 前缀
	CachePath       string                                 // 手机工具本地缓存文件路径（<coreDir>/phone-tools-cache.json）
	Lookup          LookupFunc                             // 反查活跃对话，可为 nil
	SyncHostClients func(hostKey string, clients []string) // 持久化某托管进程使用过手机工具的 client_key 集合，供 core.handover 交接
}

type pendingCall struct {
	reqID     string
	caller    *core.Client
	replyID   json.RawMessage
	provider  *core.Client
	conv      string
	convKey   string
	hostKey   string
	sessionID string
	harness   string
	clientKey string
}

// Hub 挂在 core.Mux 的 "phone." 前缀上，管理单一活跃手机提供端与在途工具调用。
type Hub struct {
	zetaName        string
	cachePath       string
	lookup          LookupFunc
	syncHostClients func(hostKey string, clients []string)

	mu        sync.Mutex
	provider  *core.Client
	device    string
	hasSnap   bool
	snapshot  ToolCache
	seq       uint64
	pending   map[string]*pendingCall
	usedHosts map[string]map[string]struct{}
}

// New 建一个新的手机工具中转处理器。
func New(opts Options) *Hub {
	name := opts.ZetaName
	if name == "" {
		name = "zeta"
	}
	return &Hub{
		zetaName:        name,
		cachePath:       opts.CachePath,
		lookup:          opts.Lookup,
		syncHostClients: opts.SyncHostClients,
		pending:         map[string]*pendingCall{},
		usedHosts:       map[string]map[string]struct{}{},
	}
}

// Request 处理 core.Mux 分发来的 phone.* 请求。
func (h *Hub) Request(c *core.Client, r core.Request) (any, error) {
	switch r.Method {
	case "phone.register":
		return h.handleRegister(c, r.Raw)
	case "phone.unregister":
		return h.handleUnregister(c)
	case "phone.tools":
		return h.handleTools()
	case "phone.call":
		return h.handleCall(c, r)
	case "phone.reply":
		return h.handleReply(c, r.Raw)
	case "phone.client_closed":
		return h.handleClientClosed(r.Raw)
	default:
		return nil, fmt.Errorf("unknown method %s", r.Method)
	}
}

// Gone 在任意客户端连接断开时被核心调用：
// 提供端断连立即失败结束全部在途 phone.call；调用方断连则清理等待并通知提供端取消。
func (h *Hub) Gone(c *core.Client) {
	var failCalls []*pendingCall
	var cancelPushes []map[string]any
	var provForCancel *core.Client

	h.mu.Lock()
	if h.provider == c {
		failCalls = h.detachProviderLocked(c)
	} else {
		for id, p := range h.pending {
			if p.caller == c {
				delete(h.pending, id)
				if h.provider != nil && p.provider == h.provider {
					provForCancel = h.provider
					cancelPushes = append(cancelPushes, p.pushBase("phone.cancel"))
				}
			}
		}
	}
	h.mu.Unlock()

	errGone := errors.New("手机端连接已断开，手机工具调用中止")
	for _, p := range failCalls {
		p.caller.Reply(p.replyID, nil, errGone)
	}
	if provForCancel != nil {
		for _, msg := range cancelPushes {
			_ = provForCancel.Send(msg)
		}
	}
}

// Idle 报告是否没有在途手机工具调用。
func (h *Hub) Idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.pending) == 0
}

// Registered 报告当前是否有活跃的手机提供端。
func (h *Hub) Registered() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.provider != nil
}

// OnReplyStarted 把对话新回复开始事件推给当前注册的手机提供端；仅对已登记使用过手机工具的托管进程转发。
func (h *Hub) OnReplyStarted(ev conv.PhoneHostEvent) {
	if ev.HostKey == "" {
		return
	}
	h.mu.Lock()
	used := len(h.usedHosts[ev.HostKey]) > 0
	h.mu.Unlock()
	if !used {
		return
	}
	h.pushHostEvent("phone.reply_started", ev)
}

// OnHostExited 在托管进程退出时清理其手机工具使用登记。
func (h *Hub) OnHostExited(hostKey string) {
	if hostKey == "" {
		return
	}
	h.mu.Lock()
	delete(h.usedHosts, hostKey)
	h.mu.Unlock()
}

// AdoptHosted 在核心启动或 core.handover 交接时恢复仍存活托管进程的手机工具使用登记。
func (h *Hub) AdoptHosted(hosted []conv.Hosted) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, item := range hosted {
		if item.Key == "" || len(item.PhoneClients) == 0 {
			continue
		}
		set := h.usedHosts[item.Key]
		if set == nil {
			set = map[string]struct{}{}
			h.usedHosts[item.Key] = set
		}
		for _, ck := range item.PhoneClients {
			set[normalizeClientKey(ck)] = struct{}{}
		}
	}
}

func (h *Hub) snapshotHostClientsLocked(hostKey string) []string {
	set := h.usedHosts[hostKey]
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for k := range set {
		if k == emptyClientKeySentinel {
			out = append(out, "")
		} else {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func (h *Hub) markHostUsed(hostKey, clientKey string) {
	if hostKey == "" {
		return
	}
	ck := normalizeClientKey(clientKey)
	h.mu.Lock()
	set := h.usedHosts[hostKey]
	if set == nil {
		set = map[string]struct{}{}
		h.usedHosts[hostKey] = set
	}
	_, existed := set[ck]
	var clients []string
	if !existed {
		set[ck] = struct{}{}
		if h.syncHostClients != nil {
			clients = h.snapshotHostClientsLocked(hostKey)
		}
	}
	syncFn := h.syncHostClients
	h.mu.Unlock()
	if !existed && syncFn != nil {
		syncFn(hostKey, clients)
	}
}

func (h *Hub) unmarkHostClient(hostKey, clientKey string) {
	if hostKey == "" {
		return
	}
	ck := normalizeClientKey(clientKey)
	h.mu.Lock()
	set := h.usedHosts[hostKey]
	_, existed := set[ck]
	var clients []string
	if existed {
		delete(set, ck)
		if len(set) == 0 {
			delete(h.usedHosts, hostKey)
		}
		if h.syncHostClients != nil {
			clients = h.snapshotHostClientsLocked(hostKey)
		}
	}
	syncFn := h.syncHostClients
	h.mu.Unlock()
	if existed && syncFn != nil {
		syncFn(hostKey, clients)
	}
}

// OnCancel 把对话被打断/插话事件推给当前注册的手机提供端。
func (h *Hub) OnCancel(ev conv.PhoneHostEvent) {
	h.pushHostEvent("phone.cancel", ev)
}

func (h *Hub) pushHostEvent(typ string, ev conv.PhoneHostEvent) {
	h.mu.Lock()
	prov := h.provider
	h.mu.Unlock()
	if prov == nil {
		return
	}
	msg := map[string]any{
		"type":     typ,
		"conv_key": ev.ConvKey,
	}
	if ev.HostKey != "" {
		msg["host_key"] = ev.HostKey
	}
	if ev.SessionID != "" {
		msg["session_id"] = ev.SessionID
	}
	if ev.Harness != "" {
		msg["harness"] = ev.Harness
	}
	if ev.MessageID != "" {
		msg["message_id"] = ev.MessageID
	}
	if name := ev.Holders[int(prov.ID())]; name != "" {
		msg["conv"] = name
	}
	_ = prov.Send(msg)
}

func (h *Hub) handleRegister(c *core.Client, raw []byte) (any, error) {
	var p struct {
		Tools        []json.RawMessage `json:"tools"`
		Instructions string            `json:"instructions"`
		Device       string            `json:"device"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Tools == nil {
		p.Tools = []json.RawMessage{}
	}
	snap := ToolCache{
		Tools:        p.Tools,
		Instructions: p.Instructions,
	}

	var replaced []*pendingCall
	h.mu.Lock()
	prev := h.provider
	h.provider = c
	h.device = p.Device
	h.snapshot = snap
	h.hasSnap = true
	if prev != nil && prev != c {
		for id, call := range h.pending {
			if call.provider == prev {
				replaced = append(replaced, call)
				delete(h.pending, id)
			}
		}
	}
	cachePath := h.cachePath
	h.mu.Unlock()

	if cachePath != "" {
		if err := WriteCache(cachePath, snap); err != nil {
			log.Printf("phonehub: 写入手机工具缓存失败: %v", err)
		}
	}
	if len(replaced) > 0 {
		errReplaced := errors.New("手机端已重新连接，上一笔调用已中止")
		for _, call := range replaced {
			call.caller.Reply(call.replyID, nil, errReplaced)
		}
	}
	return map[string]any{}, nil
}

func (h *Hub) detachProviderLocked(c *core.Client) []*pendingCall {
	h.provider = nil
	h.device = ""
	var failCalls []*pendingCall
	for id, call := range h.pending {
		if call.provider == c {
			failCalls = append(failCalls, call)
			delete(h.pending, id)
		}
	}
	return failCalls
}

func (h *Hub) handleUnregister(c *core.Client) (any, error) {
	var failCalls []*pendingCall
	h.mu.Lock()
	if h.provider == c {
		failCalls = h.detachProviderLocked(c)
	}
	h.mu.Unlock()

	errOff := errors.New("手机端已关闭手机工具")
	for _, call := range failCalls {
		call.caller.Reply(call.replyID, nil, errOff)
	}
	return map[string]any{}, nil
}

func (h *Hub) handleTools() (any, error) {
	h.mu.Lock()
	registered := h.provider != nil
	hasSnap := h.hasSnap
	snap := h.snapshot
	cachePath := h.cachePath
	h.mu.Unlock()

	if !hasSnap && cachePath != "" {
		if cached, err := ReadCache(cachePath); err == nil {
			snap = cached
			hasSnap = true
		}
	}
	tools := snap.Tools
	if tools == nil {
		tools = []json.RawMessage{}
	}
	instructions := snap.Instructions
	if instructions == "" && !hasSnap {
		instructions = DefaultInstructions
	}
	return map[string]any{
		"tools":        tools,
		"instructions": instructions,
		"registered":   registered,
	}, nil
}

func (h *Hub) handleCall(c *core.Client, r core.Request) (any, error) {
	var p struct {
		Host      string          `json:"host"`
		ClientKey string          `json:"client_key"`
		Message   json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(r.Raw, &p); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(p.Message)) == 0 {
		return nil, errors.New("缺 message")
	}

	h.mu.Lock()
	prov := h.provider
	h.mu.Unlock()

	provID := 0
	if prov != nil {
		provID = int(prov.ID())
	}

	hostKey := h.extractHostKey(p.Host)
	var binding conv.PhoneBinding
	var hasBinding bool
	if hostKey != "" && h.lookup != nil {
		binding, hasBinding = h.lookup(hostKey, provID)
	}

	// 在转发给手机端前，按对话最近一次 conv.send 的 rules 实时拦截被禁用的手机工具。
	var msgHead struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	_ = json.Unmarshal(p.Message, &msgHead)
	if hasBinding && msgHead.Method == "tools/call" && msgHead.Params.Name != "" && binding.IsDenied(msgHead.Params.Name) {
		return map[string]any{
			"response": json.RawMessage(deniedToolCallReply(msgHead.ID, msgHead.Params.Name)),
		}, nil
	}

	h.mu.Lock()
	prov = h.provider
	if prov == nil {
		h.mu.Unlock()
		return nil, errors.New("手机端未连接或未开启手机工具")
	}
	// 如果在 lookup 之后恰好换了提供端，重算一次 conv 字段即可
	if hasBinding && int(prov.ID()) != provID && h.lookup != nil {
		h.mu.Unlock()
		binding, hasBinding = h.lookup(hostKey, int(prov.ID()))
		h.mu.Lock()
		prov = h.provider
		if prov == nil {
			h.mu.Unlock()
			return nil, errors.New("手机端未连接或未开启手机工具")
		}
	}
	h.seq++
	reqID := fmt.Sprintf("ph-%d", h.seq)
	call := &pendingCall{
		reqID:     reqID,
		caller:    c,
		replyID:   r.ID,
		provider:  prov,
		hostKey:   hostKey,
		clientKey: p.ClientKey,
	}
	if hasBinding {
		call.conv = binding.Conv
		call.convKey = binding.ConvKey
		call.sessionID = binding.SessionID
		call.harness = binding.Harness
	}
	h.pending[reqID] = call
	h.mu.Unlock()

	push := call.pushBase("phone.call")
	push["request_id"] = reqID
	push["message"] = p.Message
	if err := prov.Send(push); err != nil {
		h.mu.Lock()
		_, stillPending := h.pending[reqID]
		if stillPending {
			delete(h.pending, reqID)
		}
		h.mu.Unlock()
		if !stillPending {
			return core.Later, nil
		}
		return nil, errors.New("手机端连接已断开，无法发送手机工具调用")
	}
	h.markHostUsed(hostKey, p.ClientKey)
	return core.Later, nil
}

func (h *Hub) handleReply(c *core.Client, raw []byte) (any, error) {
	var p struct {
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.RequestID == "" {
		return nil, errors.New("缺 request_id")
	}
	h.mu.Lock()
	call, ok := h.pending[p.RequestID]
	if ok && call.provider == c {
		delete(h.pending, p.RequestID)
	} else {
		call = nil
	}
	h.mu.Unlock()
	if call != nil {
		call.caller.Reply(call.replyID, map[string]any{"response": p.Response}, nil)
	}
	return map[string]any{}, nil
}

func (h *Hub) handleClientClosed(raw []byte) (any, error) {
	var p struct {
		Host      string `json:"host"`
		ClientKey string `json:"client_key"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	hostKey := h.extractHostKey(p.Host)
	h.unmarkHostClient(hostKey, p.ClientKey)
	h.mu.Lock()
	prov := h.provider
	h.mu.Unlock()
	if prov == nil {
		return map[string]any{}, nil
	}
	msg := map[string]any{
		"type":       "phone.client_closed",
		"client_key": p.ClientKey,
	}
	if hostKey != "" {
		msg["host_key"] = hostKey
	}
	_ = prov.Send(msg)
	return map[string]any{}, nil
}

// extractHostKey 解析环境变量 ZETA_HOST（形如 "<zetaName>/<host_key>"），
// 仅当包名前缀与本核心匹配时返回 host_key，避免同机并存的正式版与测试版串台。
func (h *Hub) extractHostKey(hostEnv string) string {
	hostEnv = strings.TrimSpace(hostEnv)
	if hostEnv == "" {
		return ""
	}
	name, key, ok := strings.Cut(hostEnv, "/")
	if !ok || name != h.zetaName || key == "" {
		return ""
	}
	return key
}

func (p *pendingCall) pushBase(typ string) map[string]any {
	msg := map[string]any{"type": typ}
	if p.conv != "" {
		msg["conv"] = p.conv
	}
	if p.convKey != "" {
		msg["conv_key"] = p.convKey
	}
	if p.hostKey != "" {
		msg["host_key"] = p.hostKey
	}
	if p.sessionID != "" {
		msg["session_id"] = p.sessionID
	}
	if p.harness != "" {
		msg["harness"] = p.harness
	}
	if p.clientKey != "" {
		msg["client_key"] = p.clientKey
	}
	return msg
}

func deniedToolCallReply(id json.RawMessage, name string) []byte {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": true,
			"content": []any{map[string]any{"type": "text", "text": "Tool " + name + " is disabled during unattended runs."}},
		},
	})
	return b
}
