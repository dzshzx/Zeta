// Package phonehub 实现 zeta-helper core 内的手机工具反向中转（phone.*）：
// 接收手机提供端注册（并原子缓存工具清单）、把独立 MCP 进程 zeta-phone-use 发来的 phone.call
// 解析到活跃对话（附带无人值守规则实时拦截）后转发给手机端，并把对话的主机级取消事件（phone.cancel）
// 直接推送给提供端。
package phonehub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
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
	"github.com/dzshzx/Zeta/helper/fastgui"
	"github.com/dzshzx/Zeta/helper/internal/phonemcp"
)

// LookupFunc 按托管进程 host_key 反查当前活跃对话快照；providerClient 为当前提供端的客户端 ID（<=0 表示不填 Conv）。
type LookupFunc func(hostKey string, providerClient int) (conv.PhoneBinding, bool)

// StandbyEndpointFunc 返回推荐备用端点的非敏感 (id, name)，供失败卡片一键切换并重试。
type StandbyEndpointFunc func(failedEndpointID string) (id, name string)

// GUIProgressEvent 是活跃 run_gui_task 的实时步进进度与尾日志快照。
type GUIProgressEvent struct {
	ConvKey string
	HostKey string
	Hint    string
	Output  string
	Done    bool
}

// Options 是建 Hub 时的配置。
type Options struct {
	ZetaName        string                                                    // 当前核心所属包名（如 zeta / zeta-dev），用于校验 ZETA_HOST 前缀
	CachePath       string                                                    // 手机工具本地缓存文件路径（<coreDir>/phone-tools-cache.json）
	DataDir         string                                                    // 主机侧持久数据目录（~/.local/share/<zetaName>），用于保存手机同步通知等数据
	ConfigDir       string                                                    // 主机侧配置目录（~/.config/<zetaName>），用于实时读取 phone-wake.json
	WakeConfig      func() WakeConfig                                         // 可选，自定义读取按需唤醒配置；非 nil 时优先于 ConfigDir
	WakeRunner      func(ctx context.Context, cmd string, env []string) error // 可选，测试注入唤醒命令执行器；默认 sh -c <cmd>
	Lookup          LookupFunc                                                // 反查活跃对话，可为 nil
	FastGUI         *fastgui.Service                                          // 可选，托管视觉小模型执行服务（run_gui_task）
	StandbyEndpoint StandbyEndpointFunc                                       // 可选，解析推荐备用端点（仅非敏感 id/name）
	OnGUIProgress   func(GUIProgressEvent)                                    // 可选，向 conv 推送活跃 run_gui_task 实时阶段与步进日志
}

type internalCallOutcome struct {
	resp json.RawMessage
	err  error
}

type pendingCall struct {
	reqID      string
	caller     *core.Client // 外部调用非 nil；内部 fastgui 子步必须为 nil
	replyID    json.RawMessage
	provider   *core.Client
	conv       string
	convKey    string
	hostKey    string
	sessionID  string
	harness    string
	messageID  string
	clientKey  string
	guiSlotKey string // 仅外部 GUI 互斥调用非空

	// 以下字段仅内部子步（caller == nil）使用：
	taskID    string
	isCleanup bool
	doneOnce  sync.Once
	doneCh    chan internalCallOutcome
	sendMu    sync.Mutex
	sent      bool
	canceled  bool
}

// complete 统一收口外部与内部调用的最终结果：外部走 caller.Reply，内部写入一次性缓冲通道，绝不误调外层 caller.Reply。
func (p *pendingCall) complete(resp json.RawMessage, err error) {
	if p.caller != nil {
		if err != nil {
			p.caller.Reply(p.replyID, nil, err)
		} else {
			p.caller.Reply(p.replyID, map[string]any{"response": resp}, nil)
		}
		return
	}
	if p.doneCh != nil {
		p.doneOnce.Do(func() {
			p.doneCh <- internalCallOutcome{resp: resp, err: err}
		})
	}
}

// sendOnProvider 在 sendMu 内串行化发送与取消，返回 canceled（已取消未发）与 sendErr。
func (p *pendingCall) sendOnProvider(ctx context.Context, push map[string]any) (canceled bool, sendErr error) {
	p.sendMu.Lock()
	defer p.sendMu.Unlock()
	if p.canceled || (ctx != nil && ctx.Err() != nil) {
		p.canceled = true
		return true, nil
	}
	if p.provider == nil {
		return false, errors.New("provider is nil")
	}
	if err := p.provider.Send(push); err != nil {
		return false, err
	}
	p.sent = true
	return false, nil
}

// cancelIfSent 在单条调用的小锁内串行化 send 与 cancel，确保 phone.cancel 绝不先于 phone.call 发出且至多发一次。
func (p *pendingCall) cancelIfSent() bool {
	return p.cancelIfSentWithConv("")
}

// cancelIfSentWithConv 同 cancelIfSent，但支持按主机取消事件的 Holders 覆盖推送给提供端的 conv 字段。
func (p *pendingCall) cancelIfSentWithConv(convOverride string) bool {
	p.sendMu.Lock()
	if p.canceled {
		p.sendMu.Unlock()
		return false
	}
	p.canceled = true
	shouldSend := p.sent && p.provider != nil
	if shouldSend {
		msg := p.pushBase("phone.cancel")
		msg["request_id"] = p.reqID
		if convOverride != "" {
			msg["conv"] = convOverride
		}
		_ = p.provider.Send(msg)
	}
	p.sendMu.Unlock()
	return shouldSend
}

// Hub 挂在 core.Mux 的 "phone." 前缀上，管理按 device_id 注册的手机提供端与在途工具调用。
type Hub struct {
	zetaName            string
	instPrefix          string
	cachePath           string
	dataDir             string
	configDir           string
	wakeConfigFn        func() WakeConfig
	wakeRunner          func(ctx context.Context, cmd string, env []string) error
	wakeTimeoutOverride time.Duration
	lookup              LookupFunc
	fastGUI             *fastgui.Service
	standbyEndpoint     StandbyEndpointFunc
	onGUIProgress       func(GUIProgressEvent)
	now                 func() time.Time

	notifMu sync.Mutex
	cacheMu sync.Mutex
	guiWG   sync.WaitGroup

	mu                 sync.Mutex
	draining           bool
	providers          map[string]*deviceProvider
	clientDevice       map[*core.Client]string
	lastSnapshots      map[string]ToolCache
	regOrder           []string
	lastDeviceID       string
	slotGen            map[string]uint64
	cachePtrGen        uint64
	seq                uint64
	taskSeq            uint64
	pending            map[string]*pendingCall
	waiters            []*wakeWaiter
	wakeFlights        map[string]*wakeFlight
	dispatching        int
	dispatchingWaiters map[*wakeWaiter]struct{}
	guiTasks           map[string]*activeGUITask
	activeGUISlots     map[string]string
	externalGUICalls   map[string]int
	mainDisplayTasks   map[string]string
}

var (
	_ core.Handler = (*Hub)(nil)
	_ core.Drainer = (*Hub)(nil)
)

type deviceProvider struct {
	client   *core.Client
	snapshot ToolCache
}

type pendingCancel struct {
	call *pendingCall
	conv string
}

func buildSessionCancelMsg(ev conv.PhoneHostEvent, prov *core.Client) map[string]any {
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
	if prov != nil {
		if name := ev.Holders[int(prov.ID())]; name != "" {
			msg["conv"] = name
		}
	}
	return msg
}

func newInstancePrefix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(b[:])
}

// New 建一个新的手机工具中转处理器。
func New(opts Options) *Hub {
	name := opts.ZetaName
	if name == "" {
		name = "zeta"
	}
	return &Hub{
		zetaName:           name,
		instPrefix:         newInstancePrefix(),
		cachePath:          opts.CachePath,
		dataDir:            opts.DataDir,
		configDir:          opts.ConfigDir,
		wakeConfigFn:       opts.WakeConfig,
		wakeRunner:         opts.WakeRunner,
		lookup:             opts.Lookup,
		fastGUI:            opts.FastGUI,
		standbyEndpoint:    opts.StandbyEndpoint,
		onGUIProgress:      opts.OnGUIProgress,
		now:                time.Now,
		providers:          map[string]*deviceProvider{},
		clientDevice:       map[*core.Client]string{},
		lastSnapshots:      map[string]ToolCache{},
		slotGen:            map[string]uint64{},
		pending:            map[string]*pendingCall{},
		wakeFlights:        map[string]*wakeFlight{},
		dispatchingWaiters: map[*wakeWaiter]struct{}{},
		guiTasks:           map[string]*activeGUITask{},
		activeGUISlots:     map[string]string{},
		externalGUICalls:   map[string]int{},
		mainDisplayTasks:   map[string]string{},
	}
}

func (h *Hub) nextReqIDLocked() string {
	h.seq++
	return fmt.Sprintf("ph-%s-%d", h.instPrefix, h.seq)
}

func (h *Hub) deletePendingLocked(reqID string) (*pendingCall, bool) {
	call, ok := h.pending[reqID]
	if !ok {
		return nil, false
	}
	delete(h.pending, reqID)
	h.releaseExternalGUISlotLocked(call)
	return call, true
}

func (h *Hub) releaseExternalGUISlotLocked(call *pendingCall) {
	if call == nil || call.guiSlotKey == "" {
		return
	}
	if n := h.externalGUICalls[call.guiSlotKey]; n <= 1 {
		delete(h.externalGUICalls, call.guiSlotKey)
	} else {
		h.externalGUICalls[call.guiSlotKey] = n - 1
	}
	call.guiSlotKey = ""
}

func (h *Hub) collectTaskInternalCancelsLocked(match func(taskID string) bool) []*pendingCall {
	var out []*pendingCall
	for _, p := range h.pending {
		if p.caller != nil || p.isCleanup || p.taskID == "" {
			continue
		}
		if match == nil || match(p.taskID) {
			out = append(out, p)
		}
	}
	return out
}

func (h *Hub) clearWaiterLocked(w *wakeWaiter) {
	if w != nil {
		delete(h.dispatchingWaiters, w)
	}
}

func (h *Hub) clearWaiter(w *wakeWaiter) {
	if w == nil {
		return
	}
	h.mu.Lock()
	delete(h.dispatchingWaiters, w)
	h.mu.Unlock()
}

func (h *Hub) abortTasksForProviderLocked(prov *core.Client, reason string) []context.CancelFunc {
	var cancels []context.CancelFunc
	for _, task := range h.guiTasks {
		if task.provider == prov {
			task.setAbortReason(reason)
			cancels = append(cancels, task.taskCancel)
		}
	}
	return cancels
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
// 提供端断连立即失败结束全部在途 phone.call 与绑定该提供端的 run_gui_task；
// 调用方断连则清理等待、取消在途 run_gui_task 并通知提供端取消。
func (h *Hub) Gone(c *core.Client) {
	var failCalls []*pendingCall
	var extCancels []*pendingCall
	var internalCancels []*pendingCall
	var flightCancels []context.CancelFunc
	var taskCancels []context.CancelFunc

	h.mu.Lock()
	if _, isProvider := h.clientDevice[c]; isProvider {
		failCalls = h.detachClientLocked(c)
		taskCancels = h.abortTasksForProviderLocked(c, "手机端连接已断开，操作已中止")
	} else {
		for id, p := range h.pending {
			if p.caller == c {
				h.deletePendingLocked(id)
				if p.provider != nil && h.clientDevice[p.provider] != "" {
					extCancels = append(extCancels, p)
				}
			}
		}
		var canceledTaskIDs map[string]struct{}
		for id, task := range h.guiTasks {
			if task.caller == c {
				task.markCallerGone()
				taskCancels = append(taskCancels, task.taskCancel)
				if canceledTaskIDs == nil {
					canceledTaskIDs = map[string]struct{}{}
				}
				canceledTaskIDs[id] = struct{}{}
			}
		}
		if len(canceledTaskIDs) > 0 {
			internalCancels = h.collectTaskInternalCancelsLocked(func(taskID string) bool {
				_, ok := canceledTaskIDs[taskID]
				return ok
			})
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
	for _, cancel := range taskCancels {
		cancel()
	}
	errGone := errors.New("手机端连接已断开，手机工具调用中止")
	for _, p := range failCalls {
		p.complete(nil, errGone)
	}
	for _, p := range extCancels {
		p.cancelIfSent()
	}
	for _, p := range internalCancels {
		p.cancelIfSent()
	}
}

// Idle 报告是否没有在途手机工具调用、唤醒等待者或 FastGUI 任务。
func (h *Hub) Idle() bool {
	h.mu.Lock()
	busy := len(h.pending) > 0 || len(h.waiters) > 0 || h.dispatching > 0 || len(h.guiTasks) > 0
	fg := h.fastGUI
	h.mu.Unlock()
	if busy {
		return false
	}
	if fg != nil && !fg.Idle() {
		return false
	}
	return true
}

// Drain 拒绝新的任务与唤醒等待、取消所有在途 run_gui_task 与非清理子步，并等待 fastgui.Service 与兜底 release_gui 收尾。
func (h *Hub) Drain() {
	var (
		waiters         []*wakeWaiter
		flightCancels   []context.CancelFunc
		taskCancels     []context.CancelFunc
		internalCancels []*pendingCall
		fg              *fastgui.Service
	)
	h.mu.Lock()
	h.draining = true
	if len(h.waiters) > 0 {
		waiters = h.removeWaitersLocked(func(*wakeWaiter) bool { return true })
		flightCancels = h.cancelOrphanFlightsLocked()
	}
	for _, task := range h.guiTasks {
		taskCancels = append(taskCancels, task.taskCancel)
	}
	internalCancels = h.collectTaskInternalCancelsLocked(nil)
	fg = h.fastGUI
	h.mu.Unlock()

	for _, cancel := range flightCancels {
		cancel()
	}
	errDraining := errors.New("核心正在退出，手机工具唤醒已取消")
	for _, w := range waiters {
		w.caller.Reply(w.replyID, nil, errDraining)
	}
	for _, cancel := range taskCancels {
		cancel()
	}
	for _, p := range internalCancels {
		p.cancelIfSent()
	}
	if fg != nil {
		fg.Drain()
	}
	h.guiWG.Wait()
}

// Registered 报告当前是否有活跃的手机提供端。
func (h *Hub) Registered() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.providers) > 0
}

// OnCancel 把对话被打断/插话事件推给当前注册的手机提供端，并立即取消匹配的在途 run_gui_task 及其非清理子步。
func (h *Hub) OnCancel(ev conv.PhoneHostEvent) {
	var (
		provs           []*core.Client
		taskCancels     []context.CancelFunc
		internalCancels []*pendingCall
		extCancels      []pendingCancel
		skipBroadcast   map[*core.Client]bool
	)

	h.mu.Lock()
	provs = h.allProvidersLocked()
	var matchedTaskIDs map[string]struct{}
	for id, task := range h.guiTasks {
		if task.matchesCancelEvent(ev) {
			task.recordHostCancel(ev)
			taskCancels = append(taskCancels, task.taskCancel)
			if matchedTaskIDs == nil {
				matchedTaskIDs = map[string]struct{}{}
			}
			matchedTaskIDs[id] = struct{}{}
			if skipBroadcast == nil {
				skipBroadcast = map[*core.Client]bool{}
			}
			skipBroadcast[task.provider] = true
		}
	}
	if len(matchedTaskIDs) > 0 {
		internalCancels = h.collectTaskInternalCancelsLocked(func(taskID string) bool {
			_, ok := matchedTaskIDs[taskID]
			return ok
		})
	}
	for _, p := range h.pending {
		if p.caller == nil || p.provider == nil || h.clientDevice[p.provider] == "" {
			continue
		}
		if cancelEventMatches(ev, p.convKey, p.hostKey, p.sessionID) {
			extCancels = append(extCancels, pendingCancel{
				call: p,
				conv: ev.Holders[int(p.provider.ID())],
			})
		}
	}
	h.mu.Unlock()

	for _, cancel := range taskCancels {
		cancel()
	}
	for _, p := range internalCancels {
		p.cancelIfSent()
	}
	for _, ec := range extCancels {
		ec.call.cancelIfSentWithConv(ec.conv)
	}
	for _, prov := range provs {
		if skipBroadcast[prov] {
			continue
		}
		_ = prov.Send(buildSessionCancelMsg(ev, prov))
	}
}

func cancelEventMatches(ev conv.PhoneHostEvent, convKey, hostKey, sessionID string) bool {
	if ev.ConvKey != "" && convKey != "" && ev.ConvKey == convKey {
		return true
	}
	if ev.HostKey != "" && hostKey != "" && ev.HostKey == hostKey {
		return true
	}
	if ev.SessionID != "" && sessionID != "" && ev.SessionID == sessionID {
		return true
	}
	return false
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
	var replacedTaskCancels []context.CancelFunc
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
			replaced = append(replaced, h.popPendingForProviderLocked(c)...)
			replacedTaskCancels = append(replacedTaskCancels, h.abortTasksForProviderLocked(c, "手机端设备标识已变更，上一笔操作已中止")...)
		}
	}
	if existing := h.providers[slotKey]; existing != nil && existing.client != nil && existing.client != c {
		prev := existing.client
		delete(h.clientDevice, prev)
		replaced = append(replaced, h.popPendingForProviderLocked(prev)...)
		replacedTaskCancels = append(replacedTaskCancels, h.abortTasksForProviderLocked(prev, "手机端已重新连接，上一笔操作已中止")...)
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
	for _, cancel := range replacedTaskCancels {
		cancel()
	}
	if len(replaced) > 0 {
		errReplaced := errors.New("手机端已重新连接，上一笔调用已中止")
		for _, call := range replaced {
			call.complete(nil, errReplaced)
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
			h.deletePendingLocked(id)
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
	var taskCancels []context.CancelFunc
	h.mu.Lock()
	if _, ok := h.clientDevice[c]; ok {
		failCalls = h.detachClientLocked(c)
		taskCancels = h.abortTasksForProviderLocked(c, "手机端已关闭手机工具，操作已中止")
	}
	h.mu.Unlock()

	for _, cancel := range taskCancels {
		cancel()
	}
	errOff := errors.New("手机端已关闭手机工具")
	for _, call := range failCalls {
		call.complete(nil, errOff)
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

type dispatchTarget struct {
	provider     *core.Client
	slot         string
	providerSnap ToolCache
	binding      conv.PhoneBinding
	hasBinding   bool
}

// resolveDispatchTarget 统一处理 waiter.canceled / h.draining 守卫、提供端解析、按需唤醒、
// 切端重查 binding 与权限复核，以及重查后的固定连接一致性校验。
// - locked == true 时仍持有 h.mu，调用方须负责解锁并在退出/提交前调用 clearWaiterLocked；
// - locked == false 时 h.mu 已释放且 waiter（如有）已从 dispatchingWaiters 清理。
func (h *Hub) resolveDispatchTarget(
	c *core.Client,
	replyID json.RawMessage,
	mcpID json.RawMessage,
	toolName string,
	argsMap map[string]any,
	hostEnv, hostKey, clientKey, wantDeviceID string,
	message json.RawMessage,
	allowWake bool,
	waiter *wakeWaiter,
	binding conv.PhoneBinding,
	hasBinding bool,
	provID int,
	drainingMsg string,
	offlineErr func() error,
) (target dispatchTarget, reply any, err error, locked bool) {
	h.mu.Lock()
	if waiter != nil && waiter.canceled {
		h.clearWaiterLocked(waiter)
		h.mu.Unlock()
		return dispatchTarget{}, core.Later, nil, false
	}
	if h.draining {
		h.clearWaiterLocked(waiter)
		h.mu.Unlock()
		return dispatchTarget{}, nil, errors.New(drainingMsg), false
	}
	dp := h.resolveProviderLocked(wantDeviceID)
	if dp == nil || dp.client == nil {
		if !allowWake {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return dispatchTarget{}, nil, offlineErr(), false
		}
		h.mu.Unlock()
		wakeCfg := h.loadWakeConfig()
		if wakeCfg.Command == "" {
			h.clearWaiter(waiter)
			return dispatchTarget{}, nil, offlineErr(), false
		}
		if h.tryEnqueueWake(c, replyID, hostEnv, clientKey, wantDeviceID, message, wakeCfg) {
			h.clearWaiter(waiter)
			return dispatchTarget{}, core.Later, nil, false
		}
		h.mu.Lock()
		if waiter != nil && waiter.canceled {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return dispatchTarget{}, core.Later, nil, false
		}
		if h.draining {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return dispatchTarget{}, nil, errors.New(drainingMsg), false
		}
		dp = h.resolveProviderLocked(wantDeviceID)
		if dp == nil || dp.client == nil {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return dispatchTarget{}, nil, offlineErr(), false
		}
	}

	fixedProv := dp.client
	fixedSlot := h.clientDevice[fixedProv]
	providerSnap := dp.snapshot

	// 若 lookup 之后提供端发生切换，解锁按固定提供端刷新一次 binding，并重新校验对话归属、权限与固定连接。
	if hasBinding && int(fixedProv.ID()) != provID && h.lookup != nil {
		prevConvKey := binding.ConvKey
		h.mu.Unlock()
		binding, hasBinding = h.lookup(hostKey, int(fixedProv.ID()))
		if !hasBinding || (prevConvKey != "" && binding.ConvKey != prevConvKey) {
			h.clearWaiter(waiter)
			return dispatchTarget{}, nil, errors.New("所属对话已结束或切换，已中止手机操作"), false
		}
		if toolName != "" {
			if deniedName, denied := deniedToolInCall(binding, toolName, argsMap); denied {
				h.clearWaiter(waiter)
				return dispatchTarget{}, map[string]any{
					"response": json.RawMessage(deniedToolCallReply(mcpID, deniedName)),
				}, nil, false
			}
		}
		h.mu.Lock()
		if waiter != nil && waiter.canceled {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return dispatchTarget{}, core.Later, nil, false
		}
		if h.draining {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return dispatchTarget{}, nil, errors.New(drainingMsg), false
		}
		cur := h.providers[fixedSlot]
		if cur == nil || cur.client != fixedProv {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return dispatchTarget{}, nil, offlineErr(), false
		}
		providerSnap = cur.snapshot
	}

	return dispatchTarget{
		provider:     fixedProv,
		slot:         fixedSlot,
		providerSnap: providerSnap,
		binding:      binding,
		hasBinding:   hasBinding,
	}, nil, nil, true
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
		h.clearWaiterLocked(waiter)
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

	// 在转发给手机端前解析一次 argsMap，供初检与切端复核复用，拦截被禁用的手机工具（含一层 run_steps op/action）。
	var msgHead struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	_ = json.Unmarshal(message, &msgHead)
	toolName := ""
	var argsMap map[string]any
	if msgHead.Method == "tools/call" {
		toolName = msgHead.Params.Name
		if len(bytes.TrimSpace(msgHead.Params.Arguments)) > 0 {
			switch toolName {
			case "run_steps", "open_app", "screen", "press_key":
				_ = json.Unmarshal(msgHead.Params.Arguments, &argsMap)
			}
		}
	}
	if hasBinding && toolName != "" {
		if deniedName, denied := deniedToolInCall(binding, toolName, argsMap); denied {
			h.clearWaiter(waiter)
			return map[string]any{
				"response": json.RawMessage(deniedToolCallReply(msgHead.ID, deniedName)),
			}, nil
		}
	}

	// 单一入口拦截 tools/call("run_gui_task")（天然覆盖 wake.go 重派）。
	if toolName == runGUITaskToolName {
		return h.handleRunGUITask(
			c, replyID, msgHead.ID, msgHead.Params.Arguments,
			hostEnv, hostKey, clientKey, wantDeviceID,
			message, allowWake, waiter, binding, hasBinding, provID, offlineErr,
		)
	}

	isGUIExclusive := toolName != "" && isGUIExclusiveTool(toolName)
	touchesMain := toolName != "" && touchesMainDisplay(toolName, argsMap)

	target, reply, err, locked := h.resolveDispatchTarget(
		c, replyID, msgHead.ID, toolName, argsMap,
		hostEnv, hostKey, clientKey, wantDeviceID,
		message, allowWake, waiter, binding, hasBinding, provID,
		"核心正在退出，手机工具调用已中止", offlineErr,
	)
	if !locked {
		return reply, err
	}
	if touchesMain && h.mainDisplayTasks[target.slot] != "" {
		h.clearWaiterLocked(waiter)
		h.mu.Unlock()
		return mcpTextToolReply(msgHead.ID, "该设备物理主屏正被另一项 run_gui_task 占用，请等待完成或改用 display: \"auto\" 在后台虚拟屏执行。", true), nil
	}
	var extGUISlotKey string
	if isGUIExclusive {
		extGUISlotKey = guiMutexKey(target.slot, sessionSlotKey(target.hasBinding, target.binding, hostKey, clientKey))
		if h.activeGUISlots[extGUISlotKey] != "" {
			h.clearWaiterLocked(waiter)
			h.mu.Unlock()
			return mcpTextToolReply(msgHead.ID, "当前会话正在运行 run_gui_task，请等待其完成或取消后再直接调用手机界面工具。", true), nil
		}
	}
	reqID := h.nextReqIDLocked()
	call := &pendingCall{
		reqID:      reqID,
		caller:     c,
		replyID:    replyID,
		provider:   target.provider,
		hostKey:    hostKey,
		clientKey:  clientKey,
		guiSlotKey: extGUISlotKey,
	}
	if target.hasBinding {
		call.conv = target.binding.Conv
		call.convKey = target.binding.ConvKey
		call.sessionID = target.binding.SessionID
		call.harness = target.binding.Harness
		call.messageID = target.binding.MessageID
	}
	h.clearWaiterLocked(waiter)
	if extGUISlotKey != "" {
		h.externalGUICalls[extGUISlotKey]++
	}
	h.pending[reqID] = call
	h.mu.Unlock()

	push := call.pushBase("phone.call")
	push["request_id"] = reqID
	push["message"] = message

	canceled, sendErr := call.sendOnProvider(context.Background(), push)
	if canceled {
		h.mu.Lock()
		_, stillPending := h.deletePendingLocked(reqID)
		h.mu.Unlock()
		if !stillPending {
			return core.Later, nil
		}
		return nil, errors.New("所属对话已取消，手机工具调用已中止")
	}
	if sendErr != nil {
		h.mu.Lock()
		_, stillPending := h.deletePendingLocked(reqID)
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
		h.deletePendingLocked(p.RequestID)
	} else {
		call = nil
	}
	h.mu.Unlock()
	if call != nil {
		call.complete(p.Response, nil)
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
	return mcpTextResultJSON(id, "Tool "+name+" is disabled during unattended runs.", true)
}
