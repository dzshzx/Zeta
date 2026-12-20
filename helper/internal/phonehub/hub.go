// Package phonehub 实现 zeta-helper core 内的手机工具反向中转（phone.*）：
// 接收手机提供端注册（并原子缓存工具清单）、把独立 MCP 进程 zeta-phone-use 发来的 phone.call
// 解析到活跃对话（附带无人值守规则实时拦截）后转发给手机端，并把对话的主机级取消事件（phone.cancel）
// 直接推送给提供端。
package phonehub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/phonemcp"
)

// LookupFunc 按托管进程 host_key 反查当前活跃对话快照；providerClient 为当前提供端的客户端 ID（<=0 表示不填 Conv）。
type LookupFunc func(hostKey string, providerClient int) (conv.PhoneBinding, bool)

// Options 是建 Hub 时的配置。
type Options struct {
	ZetaName   string                                                    // 当前核心所属包名（如 zeta / zeta-dev），用于校验 ZETA_HOST 前缀
	CachePath  string                                                    // 手机工具本地缓存文件路径（<coreDir>/phone-tools-cache.json）
	DataDir    string                                                    // 主机侧持久数据目录（~/.local/share/<zetaName>），用于保存手机同步通知等数据
	ConfigDir  string                                                    // 主机侧配置目录（~/.config/<zetaName>），用于实时读取 phone-wake.json
	WakeConfig func() WakeConfig                                         // 可选，自定义读取按需唤醒配置；非 nil 时优先于 ConfigDir
	WakeRunner func(ctx context.Context, cmd string, env []string) error // 可选，测试注入唤醒命令执行器；默认 sh -c <cmd>
	Lookup     LookupFunc                                                // 反查活跃对话，可为 nil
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
	messageID string
	clientKey string
}

// Hub 挂在 core.Mux 的 "phone." 前缀上，管理按 device_id 注册的手机提供端与在途工具调用。
type Hub struct {
	zetaName            string
	cachePath           string
	dataDir             string
	configDir           string
	wakeConfigFn        func() WakeConfig
	wakeRunner          func(ctx context.Context, cmd string, env []string) error
	wakeTimeoutOverride time.Duration
	lookup              LookupFunc
	now                 func() time.Time

	notifMu sync.Mutex
	cacheMu sync.Mutex

	mu                 sync.Mutex
	providers          map[string]*deviceProvider
	clientDevice       map[*core.Client]string
	lastSnapshots      map[string]ToolCache
	regOrder           []string
	lastDeviceID       string
	slotGen            map[string]uint64
	cachePtrGen        uint64
	seq                uint64
	pending            map[string]*pendingCall
	waiters            []*wakeWaiter
	wakeFlights        map[string]*wakeFlight
	dispatching        int
	dispatchingWaiters map[*wakeWaiter]struct{}
}

type deviceProvider struct {
	client   *core.Client
	snapshot ToolCache
}

type cancelPush struct {
	prov *core.Client
	msg  map[string]any
}

// New 建一个新的手机工具中转处理器。
func New(opts Options) *Hub {
	name := opts.ZetaName
	if name == "" {
		name = "zeta"
	}
	return &Hub{
		zetaName:           name,
		cachePath:          opts.CachePath,
		dataDir:            opts.DataDir,
		configDir:          opts.ConfigDir,
		wakeConfigFn:       opts.WakeConfig,
		wakeRunner:         opts.WakeRunner,
		lookup:             opts.Lookup,
		now:                time.Now,
		providers:          map[string]*deviceProvider{},
		clientDevice:       map[*core.Client]string{},
		lastSnapshots:      map[string]ToolCache{},
		slotGen:            map[string]uint64{},
		pending:            map[string]*pendingCall{},
		wakeFlights:        map[string]*wakeFlight{},
		dispatchingWaiters: map[*wakeWaiter]struct{}{},
	}
}

// Request 处理 core.Mux 分发来的 phone.* 请求。
func (h *Hub) Request(c *core.Client, r core.Request) (any, error) {
	switch r.Method {
	case "phone.register":
		return h.register(c, r.ID, r.Raw)
	case "phone.unregister":
		return h.handleUnregister(c)
	case "phone.tools":
		return h.handleTools(r.Raw)
	case "phone.call":
		return h.handleCall(c, r)
	case "phone.reply":
		return h.handleReply(c, r.Raw)
	case "phone.client_closed":
		return h.handleClientClosed(r.Raw)
	case "phone.sync_notifications":
		return h.handleSyncNotifications(r.Raw)
	default:
		return nil, fmt.Errorf("unknown method %s", r.Method)
	}
}

// Gone 在任意客户端连接断开时被核心调用：
// 提供端断连立即失败结束全部在途 phone.call；调用方断连则清理等待并通知提供端取消。
func (h *Hub) Gone(c *core.Client) {
	var failCalls []*pendingCall
	var cancels []cancelPush
	var flightCancels []context.CancelFunc

	h.mu.Lock()
	if _, isProvider := h.clientDevice[c]; isProvider {
		failCalls = h.detachClientLocked(c)
	} else {
		for id, p := range h.pending {
			if p.caller == c {
				delete(h.pending, id)
				if p.provider != nil && h.clientDevice[p.provider] != "" {
					cancels = append(cancels, cancelPush{
						prov: p.provider,
						msg:  p.pushBase("phone.cancel"),
					})
				}
			}
		}
		if len(h.waiters) > 0 {
			h.removeWaitersLocked(func(w *wakeWaiter) bool { return w.caller == c })
			flightCancels = h.cancelOrphanFlightsLocked()
		}
		for w := range h.dispatchingWaiters {
			if w.caller == c {
				w.canceled = true
			}
		}
	}
	h.mu.Unlock()

	for _, cancel := range flightCancels {
		cancel()
	}
	errGone := errors.New("手机端连接已断开，手机工具调用中止")
	for _, p := range failCalls {
		p.caller.Reply(p.replyID, nil, errGone)
	}
	for _, cp := range cancels {
		_ = cp.prov.Send(cp.msg)
	}
}

// Idle 报告是否没有在途手机工具调用或唤醒等待者。
func (h *Hub) Idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.pending) == 0 && len(h.waiters) == 0 && h.dispatching == 0
}

// Registered 报告当前是否有活跃的手机提供端。
func (h *Hub) Registered() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.providers) > 0
}

// OnCancel 把对话被打断/插话事件推给当前注册的手机提供端。
func (h *Hub) OnCancel(ev conv.PhoneHostEvent) {
	h.mu.Lock()
	provs := h.allProvidersLocked()
	h.mu.Unlock()
	for _, prov := range provs {
		msg := map[string]any{
			"type":     "phone.cancel",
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
		if name := ev.Holders[int(prov.ID())]; name != "" {
			msg["conv"] = name
		}
		_ = prov.Send(msg)
	}
}

func (h *Hub) handleRegister(c *core.Client, raw []byte) (any, error) {
	return h.register(c, nil, raw)
}

func (h *Hub) register(c *core.Client, replyID json.RawMessage, raw []byte) (any, error) {
	var p struct {
		Tools        []json.RawMessage `json:"tools"`
		Instructions string            `json:"instructions"`
		Device       string            `json:"device"`
		DeviceID     string            `json:"device_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Tools == nil {
		p.Tools = []json.RawMessage{}
	}
	snap := ToolCache{
		DeviceID:     p.DeviceID,
		Device:       p.Device,
		Tools:        p.Tools,
		Instructions: p.Instructions,
		UpdatedAt:    h.now().UnixMilli(),
	}

	slotKey := phonemcp.MemoryDeviceKey(p.DeviceID)
	var replaced []*pendingCall
	h.mu.Lock()
	h.cachePtrGen++
	ptrGen := h.cachePtrGen
	sGen := h.slotGen[slotKey] + 1
	h.slotGen[slotKey] = sGen
	if c != nil {
		if oldKey, ok := h.clientDevice[c]; ok && oldKey != slotKey {
			if oldDP := h.providers[oldKey]; oldDP != nil && oldDP.client == c {
				delete(h.providers, oldKey)
				h.removeRegOrderLocked(oldKey)
			}
		}
	}
	if existing := h.providers[slotKey]; existing != nil && existing.client != nil && existing.client != c {
		prev := existing.client
		delete(h.clientDevice, prev)
		replaced = h.popPendingForProviderLocked(prev)
	}
	h.providers[slotKey] = &deviceProvider{
		client:   c,
		snapshot: snap,
	}
	h.lastSnapshots[slotKey] = snap
	if c != nil {
		h.clientDevice[c] = slotKey
	}
	h.touchRegOrderLocked(slotKey)
	h.lastDeviceID = p.DeviceID
	cachePath := h.cachePath
	matchedWaiters, flightCancels := h.popMatchingWaitersLocked(slotKey)
	if len(matchedWaiters) > 0 {
		h.dispatching += len(matchedWaiters)
		for _, w := range matchedWaiters {
			h.dispatchingWaiters[w] = struct{}{}
		}
	}
	h.mu.Unlock()

	for _, cancel := range flightCancels {
		cancel()
	}

	if cachePath != "" {
		h.cacheMu.Lock()
		h.mu.Lock()
		writeSlot := sGen == h.slotGen[slotKey]
		writePtr := ptrGen == h.cachePtrGen
		h.mu.Unlock()
		if writeSlot || writePtr {
			if data, err := marshalToolCache(snap); err != nil {
				log.Printf("phonehub: 序列化手机工具缓存失败: %v", err)
			} else {
				if writeSlot {
					devPath := DeviceCachePath(filepath.Dir(cachePath), p.DeviceID)
					_ = ensurePrivateDir(filepath.Dir(devPath))
					if err := writeCacheBytes(devPath, data); err != nil {
						log.Printf("phonehub: 写入设备手机工具缓存失败: %v", err)
					}
				}
				if writePtr {
					if err := writeCacheBytes(cachePath, data); err != nil {
						log.Printf("phonehub: 写入手机工具缓存失败: %v", err)
					}
				}
			}
		}
		h.cacheMu.Unlock()
	}
	if len(replaced) > 0 {
		errReplaced := errors.New("手机端已重新连接，上一笔调用已中止")
		for _, call := range replaced {
			call.caller.Reply(call.replyID, nil, errReplaced)
		}
	}
	if len(matchedWaiters) > 0 && c != nil && len(replyID) > 0 {
		// 先写回 phone.register 应答，再异步转发排队中的 phone.call，确保提供端按先应答后推送的顺序收包。
		c.Reply(replyID, map[string]any{}, nil)
		h.dispatchWaitersAsync(matchedWaiters)
		return core.Later, nil
	}
	h.dispatchWaitersAsync(matchedWaiters)
	return map[string]any{}, nil
}

func (h *Hub) touchRegOrderLocked(slotKey string) {
	h.removeRegOrderLocked(slotKey)
	h.regOrder = append(h.regOrder, slotKey)
}

func (h *Hub) removeRegOrderLocked(slotKey string) {
	if i := slices.Index(h.regOrder, slotKey); i >= 0 {
		h.regOrder = slices.Delete(h.regOrder, i, i+1)
	}
}

func (h *Hub) allProvidersLocked() []*core.Client {
	if len(h.providers) == 0 {
		return nil
	}
	out := make([]*core.Client, 0, len(h.providers))
	for _, key := range h.regOrder {
		if dp := h.providers[key]; dp != nil && dp.client != nil {
			out = append(out, dp.client)
		}
	}
	return out
}

func (h *Hub) resolveProviderLocked(wantDeviceID string) *deviceProvider {
	if wantDeviceID != "" {
		return h.providers[phonemcp.MemoryDeviceKey(wantDeviceID)]
	}
	if n := len(h.regOrder); n > 0 {
		return h.providers[h.regOrder[n-1]]
	}
	return nil
}

func (h *Hub) resolveClientLocked(wantDeviceID string) *core.Client {
	if dp := h.resolveProviderLocked(wantDeviceID); dp != nil {
		return dp.client
	}
	return nil
}

func (h *Hub) popPendingForProviderLocked(prov *core.Client) []*pendingCall {
	var failCalls []*pendingCall
	for id, call := range h.pending {
		if call.provider == prov {
			failCalls = append(failCalls, call)
			delete(h.pending, id)
		}
	}
	return failCalls
}

func (h *Hub) detachClientLocked(c *core.Client) []*pendingCall {
	if slotKey, ok := h.clientDevice[c]; ok {
		delete(h.clientDevice, c)
		if dp := h.providers[slotKey]; dp != nil && dp.client == c {
			delete(h.providers, slotKey)
			h.removeRegOrderLocked(slotKey)
		}
	}
	return h.popPendingForProviderLocked(c)
}

func (h *Hub) handleUnregister(c *core.Client) (any, error) {
	var failCalls []*pendingCall
	h.mu.Lock()
	if _, ok := h.clientDevice[c]; ok {
		failCalls = h.detachClientLocked(c)
	}
	h.mu.Unlock()

	errOff := errors.New("手机端已关闭手机工具")
	for _, call := range failCalls {
		call.caller.Reply(call.replyID, nil, errOff)
	}
	return map[string]any{}, nil
}

func (h *Hub) handleTools(raw []byte) (any, error) {
	var req struct {
		DeviceID string `json:"device_id"`
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
	}
	wantDeviceID := strings.TrimSpace(req.DeviceID)

	h.mu.Lock()
	dp := h.resolveProviderLocked(wantDeviceID)
	registered := dp != nil
	hasSnap := dp != nil
	var snap ToolCache
	if dp != nil {
		snap = dp.snapshot
	}
	lookupDeviceID := wantDeviceID
	if lookupDeviceID == "" {
		lookupDeviceID = h.lastDeviceID
	}
	if !hasSnap {
		if prev, ok := h.lastSnapshots[phonemcp.MemoryDeviceKey(lookupDeviceID)]; ok {
			snap = prev
			hasSnap = true
		}
	}
	cachePath := h.cachePath
	h.mu.Unlock()

	if !hasSnap && cachePath != "" {
		if cached, err := ReadCacheForDevice(filepath.Dir(cachePath), lookupDeviceID); err == nil {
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
	res := map[string]any{
		"tools":        tools,
		"instructions": instructions,
		"registered":   registered,
	}
	if snap.DeviceID != "" {
		res["device_id"] = snap.DeviceID
	}
	if snap.Device != "" {
		res["device"] = snap.Device
	}
	return res, nil
}

func (h *Hub) handleCall(c *core.Client, r core.Request) (any, error) {
	var p struct {
		Host      string          `json:"host"`
		ClientKey string          `json:"client_key"`
		DeviceID  string          `json:"device_id"`
		Message   json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(r.Raw, &p); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(p.Message)) == 0 {
		return nil, errors.New("缺 message")
	}
	wantDeviceID := strings.TrimSpace(p.DeviceID)
	return h.dispatchCall(c, r.ID, p.Host, p.ClientKey, wantDeviceID, p.Message, true)
}

func (h *Hub) dispatchCall(c *core.Client, replyID json.RawMessage, hostEnv, clientKey, wantDeviceID string, message json.RawMessage, allowWake bool) (any, error) {
	return h.dispatchCallForWaiter(c, replyID, hostEnv, clientKey, wantDeviceID, message, allowWake, nil)
}

func (h *Hub) dispatchCallForWaiter(c *core.Client, replyID json.RawMessage, hostEnv, clientKey, wantDeviceID string, message json.RawMessage, allowWake bool, waiter *wakeWaiter) (any, error) {
	offlineErr := func() error {
		if wantDeviceID != "" {
			return fmt.Errorf("手机设备 %s 未连接或未开启手机工具", wantDeviceID)
		}
		return errors.New("手机端未连接或未开启手机工具")
	}

	h.mu.Lock()
	if waiter != nil && waiter.canceled {
		delete(h.dispatchingWaiters, waiter)
		h.mu.Unlock()
		return core.Later, nil
	}
	prov := h.resolveClientLocked(wantDeviceID)
	h.mu.Unlock()

	provID := 0
	if prov != nil {
		provID = int(prov.ID())
	}

	hostKey := h.extractHostKey(hostEnv)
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
	_ = json.Unmarshal(message, &msgHead)
	if hasBinding && msgHead.Method == "tools/call" && msgHead.Params.Name != "" && binding.IsDenied(msgHead.Params.Name) {
		return map[string]any{
			"response": json.RawMessage(deniedToolCallReply(msgHead.ID, msgHead.Params.Name)),
		}, nil
	}

	h.mu.Lock()
	if waiter != nil && waiter.canceled {
		delete(h.dispatchingWaiters, waiter)
		h.mu.Unlock()
		return core.Later, nil
	}
	prov = h.resolveClientLocked(wantDeviceID)
	if prov == nil {
		h.mu.Unlock()
		if !allowWake {
			return nil, offlineErr()
		}
		wakeCfg := h.loadWakeConfig()
		if wakeCfg.Command == "" {
			return nil, offlineErr()
		}
		if h.tryEnqueueWake(c, replyID, hostEnv, clientKey, wantDeviceID, message, wakeCfg) {
			return core.Later, nil
		}
		h.mu.Lock()
		prov = h.resolveClientLocked(wantDeviceID)
		if prov == nil {
			h.mu.Unlock()
			return nil, offlineErr()
		}
	}
	// 如果在 lookup 之后恰好换了提供端，重算一次 conv 字段即可
	if hasBinding && int(prov.ID()) != provID && h.lookup != nil {
		h.mu.Unlock()
		binding, hasBinding = h.lookup(hostKey, int(prov.ID()))
		h.mu.Lock()
		prov = h.resolveClientLocked(wantDeviceID)
		if prov == nil {
			h.mu.Unlock()
			return nil, offlineErr()
		}
	}
	h.seq++
	reqID := fmt.Sprintf("ph-%d", h.seq)
	call := &pendingCall{
		reqID:     reqID,
		caller:    c,
		replyID:   replyID,
		provider:  prov,
		hostKey:   hostKey,
		clientKey: clientKey,
	}
	if hasBinding {
		call.conv = binding.Conv
		call.convKey = binding.ConvKey
		call.sessionID = binding.SessionID
		call.harness = binding.Harness
		call.messageID = binding.MessageID
	}
	if waiter != nil {
		canceled := waiter.canceled
		delete(h.dispatchingWaiters, waiter)
		if canceled {
			h.mu.Unlock()
			return core.Later, nil
		}
	}
	h.pending[reqID] = call
	h.mu.Unlock()

	push := call.pushBase("phone.call")
	push["request_id"] = reqID
	push["message"] = message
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
		DeviceID  string `json:"device_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	wantDeviceID := strings.TrimSpace(p.DeviceID)
	h.mu.Lock()
	var provs []*core.Client
	if wantDeviceID != "" {
		if cl := h.resolveClientLocked(wantDeviceID); cl != nil {
			provs = []*core.Client{cl}
		}
	} else {
		provs = h.allProvidersLocked()
	}
	h.mu.Unlock()
	if len(provs) == 0 {
		return map[string]any{}, nil
	}
	msg := map[string]any{
		"type":       "phone.client_closed",
		"client_key": p.ClientKey,
	}
	if hostKey := h.extractHostKey(p.Host); hostKey != "" {
		msg["host_key"] = hostKey
	}
	for _, prov := range provs {
		_ = prov.Send(msg)
	}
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
	if p.messageID != "" {
		msg["message_id"] = p.messageID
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
