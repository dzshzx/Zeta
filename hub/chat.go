package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
)

// Chat 是 convTable 中一条活跃对话的只读视图（前台或后台共用）。界面只读它的字段；条目、状态从 Conv 的 Take 取。
type Chat struct {
	// ConvID 是中枢为这条对话分配的稳定编号（设备/序号），重连或切前后台时保持不变。
	ConvID string
	// Backend 是对话在哪台设备上。
	Backend string
	// Session 是点开的会话（新对话时只有 Cwd 和 Backend）。
	Session hostlink.Session
	// Conv 是打开成以后的对话；还在打开、没打开成时为 nil。
	Conv *chat.Conversation
	// Opening：正在打开（连设备、核心载入历史）。
	Opening bool
	// Parked：退后台闲置后已释放远端句柄的前台占位态，回前台或访问时沿用同 ConvID 无缝重接。
	Parked bool
	// Problem 是没打开成的原因，显示时用 locales.ErrorText 说。
	Problem error
	// CwdProblem：新对话的工作目录在设备上进不去，起不了对话进程；显示时用 locales.ErrorText 说。
	CwdProblem error
	// Handoff 是会话正在别处运行时「接管」的状态（handoff.go）。
	Handoff Handoff
	// Unattended 是后台无界面运行（定时任务、通知触发）的元数据；普通对话为 nil。
	Unattended *Unattended
	// KeepAlive 为真表示离焦后继续保留在后台追踪，直到远端关闭或显式 Leave。
	KeepAlive bool
	// Foreground 为真表示聊天窗格当前正看着这条对话。
	Foreground bool
	// MetaRev 是该活跃对话在 Hub 侧元信息（Opening、Problem、CwdProblem、Handoff、Session 等）的单调变更版本号。
	MetaRev uint64
}

// Fresh：新对话（不是接着已有的会话打开的）。
func (c *Chat) Fresh() bool { return c.Session.ID == "" }

// Harness 是这个对话当前用的 CLI 工具（"agy" 或 "codex"）。
func (c *Chat) Harness() string {
	if c == nil {
		return harnessdef.DefaultNew().Name()
	}
	if c.Conv != nil {
		if h, err := sessionproto.ParseHarness(c.Conv.State().Harness); err == nil {
			return h
		}
	}
	if h, err := sessionproto.ParseHarness(c.Session.Harness); err == nil {
		return h
	}
	return c.Session.Harness
}

type chatConn struct {
	id                string
	link              host.ChatLink
	client            *chat.Client
	onQuota           func(coreapi.QuotaState)
	onLoginSaved      func(sessionproto.LoginSavedPush)
	onPhonePush       func(kind string, raw []byte)
	phoneRegMu        sync.Mutex
	phoneRegGen       uint64
	phoneRegistered   bool
	phoneRetryMu      sync.Mutex
	phoneRetryEpoch   uint64
	phoneRetryTimer   *time.Timer
	phoneSyncCancel   context.CancelFunc
	phoneDisconnected bool
	phoneClosed       bool
	problem           string
	problemLogMu      sync.Mutex
	loggedProblem     string
	ever              bool
	harnesses         []sessionproto.HarnessInfo
	reconnMu          sync.Mutex
	reconnGen         uint64
	reconnCancel      context.CancelFunc
	reconnDone        chan struct{}
	searchMu          sync.Mutex
	searchName        int64
	searchHit         func(session, snippet string, item *hostlink.Session)
	remoteInFlight    atomic.Int32
	phoneInFlight     atomic.Int32
	quotaMu           sync.Mutex
	quotaWatched      bool
}

const slowCall = 2 * time.Second

// Call 把请求交给连接：Client 建在连接之前，经它转一手。等了很久的记一行（方法名、等了多久、出的错），
// 对话卡在「正在载入」时从运行日志里看得出在等哪个请求。很快就出错的不记：有些本来就会出错（主机上没有那个工具时订阅它的额度、
// 断开时还在途中的请求），出的错调用方自己处理。
func (c *chatConn) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	start := time.Now()
	result, err := c.link.Call(ctx, method, params)
	if took := time.Since(start); took >= slowCall {
		prefix := "chat info"
		if err != nil {
			prefix = "chat"
		}
		log.Printf("%s: conn[%s] call %s took=%v err=%v", prefix, c.id, method, took.Round(time.Millisecond), err)
	}
	return result, err
}

func (c *chatConn) triggerPhoneProviderSync(h *Hub, timeout time.Duration) {
	if !c.phoneRegMu.TryLock() {
		return
	}
	wantGen, _ := h.phoneSnapshot()
	alreadySynced := wantGen == 0 || c.phoneRegGen == wantGen
	c.phoneRegMu.Unlock()
	if alreadySynced {
		return
	}
	h.run(func() {
		c.syncPhoneProvider(context.Background(), h, timeout)
	})
}

func (c *chatConn) syncPhoneProvider(ctx context.Context, h *Hub, timeout time.Duration) {
	c.syncPhoneProviderAttempt(ctx, h, timeout, 1)
}

func (c *chatConn) syncPhoneProviderAttempt(ctx context.Context, h *Hub, timeout time.Duration, attempt int) {
	c.phoneRegMu.Lock()
	defer c.phoneRegMu.Unlock()
	for {
		wantGen, cfg := h.phoneSnapshot()
		if wantGen == 0 || c.phoneRegGen == wantGen {
			c.clearPhoneRetryTimer()
			return
		}
		if !cfg.Enabled && !c.phoneRegistered {
			c.phoneRegGen = wantGen
			c.clearPhoneRetryTimer()
			continue
		}
		callCtx, epoch, cleanup, ok := c.beginPhoneSync(ctx)
		if !ok {
			return
		}
		rctx, cancel := context.WithTimeout(callCtx, timeout)
		var err error
		if cfg.Enabled {
			err = coreapi.New(c).PhoneRegister(rctx, coreapi.PhoneRegisterParams{
				Tools:        cfg.Tools,
				Instructions: cfg.Instructions,
				Device:       cfg.Device,
				DeviceID:     cfg.DeviceID,
			})
		} else {
			err = coreapi.New(c).PhoneUnregister(rctx)
		}
		cancel()
		cleanup()
		stillActive := c.phoneSyncStillActive(epoch)
		if err != nil {
			if !stillActive || ctx.Err() != nil {
				return
			}
			delay := h.retryDelay(attempt)
			if cfg.Enabled {
				log.Printf("zeta: phone.register[%s] attempt=%d: %v (retry in %v)", c.id, attempt, err, delay)
			} else {
				log.Printf("zeta: phone.unregister[%s] attempt=%d: %v (retry in %v)", c.id, attempt, err, delay)
			}
			c.schedulePhoneRetry(h, epoch, attempt, timeout, delay)
			return
		}
		if !stillActive {
			return
		}
		c.phoneRegistered = cfg.Enabled
		c.phoneRegGen = wantGen
		if cfg.Enabled {
			curGen, curCfg := h.phoneSnapshot()
			if curGen == wantGen && curCfg.Enabled {
				h.post(func() {
					if !c.phoneSyncStillActive(epoch) {
						return
					}
					latestGen, latestCfg := h.phoneSnapshot()
					if latestGen != wantGen || !latestCfg.Enabled {
						return
					}
					h.emitConvEvent(ConvEvent{Type: EventPhoneProviderReady, Backend: c.id})
				})
			}
		}
	}
}

func (c *chatConn) beginPhoneSync(parent context.Context) (context.Context, uint64, func(), bool) {
	c.phoneRetryMu.Lock()
	if c.phoneClosed || c.phoneDisconnected || parent.Err() != nil {
		c.phoneRetryMu.Unlock()
		return nil, 0, nil, false
	}
	timer := c.phoneRetryTimer
	c.phoneRetryTimer = nil
	epoch := c.phoneRetryEpoch
	ctx, cancel := context.WithCancel(parent)
	c.phoneSyncCancel = cancel
	c.phoneRetryMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	cleanup := func() {
		cancel()
		c.phoneRetryMu.Lock()
		c.phoneSyncCancel = nil
		c.phoneRetryMu.Unlock()
	}
	return ctx, epoch, cleanup, true
}

func (c *chatConn) phoneSyncStillActive(epoch uint64) bool {
	c.phoneRetryMu.Lock()
	defer c.phoneRetryMu.Unlock()
	return !c.phoneClosed && !c.phoneDisconnected && c.phoneRetryEpoch == epoch
}

func (c *chatConn) clearPhoneRetryTimer() {
	c.phoneRetryMu.Lock()
	timer := c.phoneRetryTimer
	c.phoneRetryTimer = nil
	c.phoneRetryMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

func (c *chatConn) schedulePhoneRetry(h *Hub, epoch uint64, attempt int, timeout, delay time.Duration) {
	c.phoneRetryMu.Lock()
	if c.phoneClosed || c.phoneDisconnected || c.phoneRetryEpoch != epoch {
		c.phoneRetryMu.Unlock()
		return
	}
	old := c.phoneRetryTimer
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		c.phoneRetryMu.Lock()
		if c.phoneRetryTimer != timer || c.phoneClosed || c.phoneDisconnected || c.phoneRetryEpoch != epoch {
			c.phoneRetryMu.Unlock()
			return
		}
		c.phoneRetryTimer = nil
		c.phoneRetryMu.Unlock()
		h.run(func() {
			c.syncPhoneProviderAttempt(context.Background(), h, timeout, attempt+1)
		})
	})
	c.phoneRetryTimer = timer
	c.phoneRetryMu.Unlock()
	if old != nil {
		old.Stop()
	}
}

func (c *chatConn) takePhoneSyncLocked() (*time.Timer, context.CancelFunc) {
	c.phoneRetryEpoch++
	timer := c.phoneRetryTimer
	c.phoneRetryTimer = nil
	cancel := c.phoneSyncCancel
	c.phoneSyncCancel = nil
	return timer, cancel
}

func (c *chatConn) stopPhoneSync(closed bool) {
	c.phoneRetryMu.Lock()
	if closed {
		c.phoneClosed = true
	} else {
		c.phoneDisconnected = true
	}
	timer, cancel := c.takePhoneSyncLocked()
	c.phoneRetryMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	if cancel != nil {
		cancel()
	}
}

func (c *chatConn) markPhoneConnected() {
	c.phoneRetryMu.Lock()
	if c.phoneClosed {
		c.phoneRetryMu.Unlock()
		return
	}
	c.phoneDisconnected = false
	timer, cancel := c.takePhoneSyncLocked()
	c.phoneRetryMu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	if cancel != nil {
		cancel()
	}
}

func (c *chatConn) decPhoneInFlight() {
	for {
		cur := c.phoneInFlight.Load()
		if cur <= 0 {
			return
		}
		if c.phoneInFlight.CompareAndSwap(cur, cur-1) {
			return
		}
	}
}

func (c *chatConn) resetPhoneRegistered() {
	c.phoneRegMu.Lock()
	c.phoneRegGen = 0
	c.phoneRegistered = false
	c.phoneRegMu.Unlock()
}

// ForegroundID 返回聊天窗格当前看着的对话稳定编号；没有前台对话时返回空串。主线程上调用。
func (h *Hub) ForegroundID() string { return h.convs.foregroundID }

// Conv 按稳定 convID 查询活跃对话的只读快照；convID 为空或不在注册表中时返回 nil。主线程上调用。
func (h *Hub) Conv(convID string) *Chat {
	e := h.convs.get(convID)
	if e == nil {
		return nil
	}
	return e.snapshot(e.id == h.convs.foregroundID)
}

// Convs 返回注册表中全部活跃对话的只读快照（按 ConvID 排序）。主线程上调用。
func (h *Hub) Convs() []*Chat {
	entries := h.convs.list()
	out := make([]*Chat, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.snapshot(e.id == h.convs.foregroundID))
	}
	return out
}

// ConvLinkProblem 返回 convID 所在设备的连接问题（断了、正在重连）；连着或找不到对话时返回空串。主线程上调用。
func (h *Hub) ConvLinkProblem(convID string) string {
	e := h.convs.get(convID)
	if e == nil {
		return ""
	}
	if c := h.conns[e.backend]; c != nil {
		return c.problem
	}
	return ""
}

// OpenSession 在聊天窗格里打开会话 s，离开原来的（带 keepAlive 或开启追踪且还在进行时留在后台，其余释放），返回稳定 convID。
// 已经开着它时直接聚焦并复用同一对象与编号。主线程上调用。
func (h *Hub) OpenSession(s hostlink.Session) string {
	if s.Harness == "" && s.ID != "" {
		s.Harness = h.listed(s.Backend, s.ID).Harness
	}
	if s.ID == "" && s.Harness == "" {
		s.Harness = h.DefaultHarness(s.Backend)
	} else if parsed, err := sessionproto.ParseHarness(s.Harness); err == nil {
		s.Harness = parsed
	}
	h.seen(s)
	return h.openConv(openRequest{
		foreground: true,
		backend:    s.Backend,
		session:    s,
	})
}

// NewChat 在 Backend 那台设备上开一个新对话，返回稳定 convID；没有可用设备时返回空串。主线程上调用。
func (h *Hub) NewChat() string { return h.NewChatIn("") }

// NewChatOn 在设备 id 上开一个新对话，工作目录是那台的默认工作目录；以后的新对话也开在这台，返回稳定 convID。
// 没有这台设备时什么也不做并返回空串。主线程上调用。
func (h *Hub) NewChatOn(id string) string {
	if h.UseBackend(id) {
		return h.NewChatIn("")
	}
	return ""
}

// UseBackend 是 NewChatOn 换设备的那一步：以后的新对话开在设备 id 上，不开对话。没有这台设备时返回 false。
func (h *Hub) UseBackend(id string) bool {
	if _, ok := h.Host(id); !ok {
		return false
	}
	if id != h.Backend() {
		logSave(h.settings.SetBackend(id))
		h.revs.Backend++
		if !h.AllHosts() {
			h.revs.Listed++
			h.revs.Side++
			h.Refresh()
		}
	}
	return true
}

// NewChatIn 同 NewChat，工作目录是 cwd（空是设备的默认工作目录），返回稳定 convID。主线程上调用。
func (h *Hub) NewChatIn(cwd string) string {
	x, ok := h.Host(h.Backend())
	if !ok {
		return ""
	}
	harness := h.DefaultHarness(x.ID)
	if fg := h.convs.foreground(); cwd != "" && fg != nil && fg.backend == x.ID && fg.session.ID == "" {
		harness = fg.harness()
	}
	cwd = cmp.Or(cwd, x.DefaultCwd, x.Home)
	return h.openConv(openRequest{
		foreground: true,
		backend:    x.ID,
		session:    hostlink.Session{Cwd: cwd, Backend: x.ID, Harness: harness},
		checkCwd:   true,
	})
}

// ReopenChat 在聊天窗格里接回设备 backend 上核心里还没有会话号的对话 key（conv.state 的 key），返回稳定 convID；
// 核心里已经没有它时照新对话打开。设备不存在时返回空串。主线程上调用。
func (h *Hub) ReopenChat(backend, key, cwd, harness string) string {
	x, ok := h.Host(backend)
	if !ok {
		return ""
	}
	if parsed, err := sessionproto.ParseHarness(cmp.Or(harness, h.DefaultHarness(backend))); err == nil {
		harness = parsed
	} else {
		harness = h.DefaultHarness(backend)
	}
	cwd = cmp.Or(cwd, x.DefaultCwd, x.Home)
	return h.openConv(openRequest{
		foreground: true,
		backend:    backend,
		session:    hostlink.Session{Cwd: cwd, Backend: backend, Harness: harness},
		key:        key,
	})
}

// Focus 将注册表中已存在的对话 convID 切到聊天窗格前台，并按离焦策略处理原前台对话（带 keepAlive 或开启追踪且忙时留在后台，其余释放）。
// convID 不存在时返回 false。主线程上调用。
func (h *Hub) Focus(convID string) bool {
	e := h.convs.get(convID)
	if e == nil {
		return false
	}
	seenConv := func() {
		sid := e.session.ID
		if sid == "" && e.conv != nil {
			sid = e.conv.Session()
		}
		if sid != "" {
			s := e.session
			s.Backend = cmp.Or(s.Backend, e.backend)
			s.ID = sid
			if h.seen(s) {
				h.changed()
			}
		}
	}
	if h.convs.foregroundID == convID {
		seenConv()
		return true
	}
	h.defocusCurrent()
	h.setForeground(convID)
	seenConv()
	if h.effectiveAway() {
		h.scheduleAwayParkForeground()
	}
	return true
}

// CloseChat 强制关掉聊天窗格里当前的对话（conv.close）。主线程上调用。
func (h *Hub) CloseChat() {
	if id := h.convs.foregroundID; id != "" {
		h.Leave(id, true, nil)
	}
}

// Leave 放开编号为 convID 的活跃对话：清除其 keepAlive 标记；若在前台则同时清空 foregroundID。
// force 为真时立即关闭；force 为假且开启 trackRunning 且对话仍在进行时留在后台并标记 closeWhenIdle，等变闲后自动回收。
// convID 为空或不存在时为空操作并回调 done(nil)。主线程上调用。
func (h *Hub) Leave(convID string, force bool, done func(error)) {
	if done == nil {
		done = func(error) {}
	}
	if convID == "" {
		done(nil)
		return
	}
	e := h.convs.get(convID)
	if e == nil {
		done(nil)
		return
	}
	e.keepAlive = false
	if h.convs.foregroundID == convID {
		h.setForeground("")
	}
	if !force && h.trackRunning && e.isActive() {
		e.closeWhenIdle = true
		h.detachForegroundForBackground(e)
		done(nil)
		return
	}
	h.closeEntry(e, "closed", done)
}

// MarkKeepAlive 在 convTable 中将 convID 置为显式保活（keepAlive = true，清除 closeWhenIdle）
// 并按需更新 unattended 元数据，用于后台续发消息等需防止离焦/变闲自动回收的场景。主线程上调用。
func (h *Hub) MarkKeepAlive(convID string, u *Unattended) bool {
	e := h.convs.get(convID)
	if e == nil {
		return false
	}
	e.keepAlive = true
	e.closeWhenIdle = false
	e.setUnattended(u)
	return true
}

// SendUser 发送用户主动发出的消息，并按中枢全局设置 BusySendMode 填写 Outgoing.BusyMode；
// 发送成功后，若实际发出了新内容且该会话处于已归档状态，则自动取消归档使其回到侧栏主列表。
func (h *Hub) SendUser(ctx context.Context, conv *chat.Conversation, m coreapi.Outgoing) error {
	m.BusyMode = string(h.Settings().BusySendMode())
	if err := conv.Send(ctx, m); err != nil {
		return err
	}
	if shouldUnarchiveOnSend(m) {
		h.post(func() { h.unarchiveOnSend(conv) })
	}
	return nil
}

func shouldUnarchiveOnSend(m coreapi.Outgoing) bool {
	if len(m.Images) > 0 || len(m.Files) > 0 {
		return true
	}
	return strings.TrimSpace(m.Text) != "" && !sessionproto.IsExitCommand(m.Text, 0)
}

func (h *Hub) unarchiveOnSend(conv *chat.Conversation) {
	e := h.convs.findByConv(conv)
	if e == nil {
		return
	}
	sid := e.sessionID()
	if sid == "" {
		return
	}
	s, ok := h.Session(e.backend, sid)
	if !ok || s.ID != sid {
		if e.session.ID != sid {
			return
		}
		s = e.session
		s.Backend = e.backend
		s.ID = sid
	}
	if !s.Archived {
		if h.unarchiving[Key(s)] <= 0 {
			return
		}
		s.Archived = true
	}
	if s.Ended {
		s.Ended = false
		h.patch(s, func(x *hostlink.Session) { x.Ended = false })
	}
	h.SetArchived([]hostlink.Session{s}, false, func(err error) {
		log.Printf("chat: auto-unarchive %s/%s failed: %v", s.Backend, s.ID, err)
	})
}

// WaitReady 等待编号为 convID 的活跃对话就绪：
// 已就绪时检查 ctx 后立即回调；正在打开时挂进等待队列，并与 ctx 超时/取消在主循环内严格原子互斥；
// convID 为空、未打开或已失败时立即报错。主线程上调用。
func (h *Hub) WaitReady(ctx context.Context, convID string, done func(conv *chat.Conversation, err error)) {
	if done == nil {
		return
	}
	e := h.convs.get(convID)
	if e == nil {
		done(nil, chatNotOpenErr())
		return
	}
	switch e.status {
	case convReady:
		if e.conv == nil {
			done(nil, chatNotOpenErr())
			return
		}
		if ctx != nil && ctx.Err() != nil {
			done(nil, ctx.Err())
			return
		}
		done(e.conv, nil)
	case convOpening:
		h.registerReadyWaiter(e, ctx, done)
	case convParked:
		if ctx != nil && ctx.Err() != nil {
			done(nil, ctx.Err())
			return
		}
		h.registerReadyWaiter(e, ctx, done)
		h.reopenEntry(e)
	default:
		if e.problem != nil {
			done(nil, e.problem)
			return
		}
		done(nil, chatNotOpenErr())
	}
}

// RunOnConv 在共享 ctx 预算内等待编号为 convID 的对话就绪并执行 op，完成后在主线程把结果交给 done。
// ctx 无 deadline 时默认补上 chat.OpenTimeout（30s）覆盖 WaitReady + 执行全过程；超时/取消与启动执行在主循环内原子互斥。主线程上调用。
func (h *Hub) RunOnConv(ctx context.Context, convID string, op func(context.Context, *chat.Conversation) error, done func(error)) {
	var cancel context.CancelFunc
	if ctx == nil {
		ctx, cancel = context.WithTimeout(context.Background(), chat.OpenTimeout)
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		ctx, cancel = context.WithTimeout(ctx, chat.OpenTimeout)
	}
	finish := func(err error) {
		if cancel != nil {
			cancel()
		}
		if done != nil {
			done(err)
		}
	}
	h.WaitReady(ctx, convID, func(conv *chat.Conversation, err error) {
		if err != nil {
			finish(err)
			return
		}
		if ctx.Err() != nil {
			finish(ctx.Err())
			return
		}
		h.run(func() {
			rerr := op(ctx, conv)
			h.post(func() { finish(rerr) })
		})
	})
}

// RunOnConvThen 在后台对编号为 convID（空则解析为 ForegroundID）的对话执行 do，
// 返回的 apply（非 nil 时）交回主线程执行；若回到主线程时 convID 对应的对话已离开或换对象则跳过，防止异步回调串页。
// 放弃时（找不到对话、等不到对话就绪、apply 因对话换走被跳过）在主线程把原因交给 abandoned（可为 nil），
// 调用方据此复位「进行中」的状态、放回草稿；do 跑完且 apply 为 nil 时不调。主线程上调用。
func (h *Hub) RunOnConvThen(convID string, do func(ctx context.Context, conv *chat.Conversation) func(), abandoned func(error)) {
	giveUp := func(err error) {
		if abandoned != nil {
			h.post(func() { abandoned(err) })
		}
	}
	resolvedID := h.convs.resolveID(convID)
	if resolvedID == "" {
		giveUp(chatNotOpenErr())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
	h.WaitReady(ctx, resolvedID, func(conv *chat.Conversation, err error) {
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			cancel()
			giveUp(err)
			return
		}
		h.run(func() {
			defer cancel()
			apply := do(ctx, conv)
			if apply == nil {
				return
			}
			h.post(func() {
				if e := h.convs.get(resolvedID); e != nil && e.conv == conv {
					apply()
				} else if abandoned != nil {
					abandoned(chatNotOpenErr())
				}
			})
		})
	})
}

func (h *Hub) detachForegroundForBackground(e *convEntry) {
	if e == nil {
		return
	}
	if e.status == convOpening && e.opening != nil && e.opening.slot != "" {
		h.reopenEntry(e)
		return
	}
	if e.status == convReady && e.conv != nil && e.conv.ClaimSlotDetach() {
		conv := e.conv
		h.run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
			defer cancel()
			_ = conv.DetachSlot(ctx)
		})
	}
}

func (h *Hub) defocusCurrent() {
	e := h.convs.foreground()
	if e == nil {
		return
	}
	h.setForeground("")
	if e.keepAlive {
		h.detachForegroundForBackground(e)
		return
	}
	if h.trackRunning && e.isActive() {
		if e.conv != nil {
			e.syncBackgroundState(e.conv.State())
		}
		h.detachForegroundForBackground(e)
		return
	}
	h.closeEntry(e, "closed", nil)
}

func (h *Hub) removeConvEntry(id string) {
	_, fgCleared := h.convs.remove(id)
	if fgCleared {
		h.revs.Foreground++
		h.revs.Sessions++
		h.revs.Side++
		h.notifyForegroundChange()
	}
}

func (h *Hub) abandonEntryOpen(e *convEntry, sendClose bool) {
	if e.opening != nil {
		att := e.opening
		e.opening = nil
		if e.conv != att.conv.Load() {
			h.convs.unbindConv(att.conv.Load())
		}
		h.abandonOpenAttempt(att, sendClose)
	}
	werr := locales.Err(locales.MobileChatNotOpen)
	notifyReadyWaiters(e, nil, werr)
	notifyOpenWaiters(e, nil, "", werr)
}

func (h *Hub) closeEntry(e *convEntry, reason string, done func(error)) {
	if e == nil {
		if done != nil {
			done(nil)
		}
		return
	}
	wasReady := e.status == convReady
	h.removeConvEntry(e.id)
	log.Printf("chat info: close conv=%s backend=%s session=%s status=%d reason=%s", e.id, e.backend, e.session.ID, e.status, reason)
	h.abandonEntryOpen(e, true)

	conv := e.conv
	e.conv = nil
	if conv == nil || !wasReady {
		if conv != nil {
			h.convs.unbindConv(conv)
		}
		h.reconcileAllHosts()
		if done != nil {
			done(nil)
		}
		return
	}
	if sid := cmp.Or(conv.Session(), e.session.ID); sid != "" {
		switch reason {
		case "deleted":
			h.snapshotCache().Delete(e.backend, sid)
		case "host_removed":
		default:
			h.syncSnapshotCache(e.backend, sid, conv)
		}
	}
	h.handleConvClosed(e.backend, conv, conv.State().Key, conv.Session(), reason)
	h.closeConv(conv, done)
}

func (h *Hub) closeBackendConvs(id, reason string) {
	for _, e := range h.convs.forBackend(id) {
		h.closeEntry(e, reason, nil)
	}
}

const closeTimeout = 10 * time.Second

func (h *Hub) closeConv(conv *chat.Conversation, done func(error)) {
	if conv == nil {
		return
	}
	h.runTimed(closeTimeout, conv.Close, func(err error) {
		h.reconcileAllHosts()
		if done != nil {
			done(err)
		} else if err != nil {
			log.Printf("zeta: 关掉对话：%v", err)
		}
	})
}

func (h *Hub) quotaUpdater(id string, c *chatConn) func(coreapi.QuotaState) {
	return func(st coreapi.QuotaState) {
		h.post(func() {
			if h.conns[id] == c {
				if r := h.Remote(id); r != nil {
					svc := r.AccountsFor(st.Harness)
					before := svc.ModelRevision()
					r.QuotaFor(st.Harness).ApplyState(st)
					if svc.ModelRevision() != before {
						h.revs.Models++
					}
					h.quotaSeq.Add(1)
				}
			}
		})
	}
}

func (h *Hub) loginSavedUpdater(id string, c *chatConn) func(sessionproto.LoginSavedPush) {
	return func(p sessionproto.LoginSavedPush) {
		h.post(func() {
			if h.conns[id] != c {
				return
			}
			if r := h.Remote(id); r != nil {
				r.AccountsFor(p.Harness).ApplyLoginSaved(p.Login)
				h.quotaSeq.Add(1)
			}
		})
	}
}

func defaultReconnectRetry(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return 500 * time.Millisecond
	case attempt <= 5:
		return time.Second << (attempt - 2)
	default:
		return 15 * time.Second
	}
}

func (h *Hub) retryDelay(attempt int) time.Duration {
	if h.reconnectRetry != nil {
		return h.reconnectRetry(attempt)
	}
	return defaultReconnectRetry(attempt)
}

func (c *chatConn) isCurrentGen(gen uint64) bool {
	c.reconnMu.Lock()
	defer c.reconnMu.Unlock()
	return c.reconnGen == gen
}

func (c *chatConn) cancelReconnect() {
	c.reconnMu.Lock()
	c.reconnGen++
	cancel := c.reconnCancel
	c.reconnCancel = nil
	c.reconnMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *chatConn) resetQuotaWatched() {
	c.quotaMu.Lock()
	c.quotaWatched = false
	c.quotaMu.Unlock()
}

func (c *chatConn) syncQuotaWatch(ctx context.Context, wantFn func() bool) {
	c.quotaMu.Lock()
	defer c.quotaMu.Unlock()
	api := coreapi.New(c)
	for {
		want := wantFn()
		if c.quotaWatched == want {
			return
		}
		for _, info := range builtinHarnesses {
			_ = api.WithHarness(info.Name).WatchQuota(ctx, want)
		}
		if ctx.Err() != nil {
			return
		}
		c.quotaWatched = want
	}
}

func (c *chatConn) handleConnected(h *Hub) {
	c.resetQuotaWatched()
	c.markPhoneConnected()
	c.reconnMu.Lock()
	c.reconnGen++
	gen := c.reconnGen
	prevCancel := c.reconnCancel
	prevDone := c.reconnDone
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.reconnCancel = cancel
	c.reconnDone = done
	c.reconnMu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
	h.run(func() {
		defer close(done)
		defer cancel()
		if prevDone != nil {
			select {
			case <-prevDone:
			case <-ctx.Done():
				return
			}
		}
		c.runConnected(h, ctx, gen)
	})
}

func (c *chatConn) runConnected(h *Hub, ctx context.Context, gen uint64) {
	api := coreapi.New(c)
	c.syncPhoneProvider(ctx, h, 10*time.Second)
	h.run(func() {
		hctx, hcancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
		defer hcancel()
		h.fetchHarnesses(hctx, c, api, gen)
	})
	if !c.reopenStale(h, ctx, gen) {
		return
	}
	if ctx.Err() != nil || !c.isCurrentGen(gen) {
		return
	}
	if h.silent.Load() && !h.grace.Load() {
		h.post(func() { h.reconcileHost(c.id) })
	}
	qctx, qcancel := context.WithTimeout(ctx, chat.OpenTimeout)
	defer qcancel()
	c.syncQuotaWatch(qctx, func() bool { return !h.Silent() })
}

func (c *chatConn) reopenStale(h *Hub, ctx context.Context, gen uint64) bool {
	if !c.client.HasStale() {
		return true
	}
	log.Printf("chat info: conn[%s] reopen start gen=%d", c.id, gen)
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil || !c.isCurrentGen(gen) {
			log.Printf("chat info: conn[%s] reopen canceled gen=%d attempt=%d", c.id, gen, attempt)
			return false
		}
		if !c.client.HasStale() {
			return true
		}
		attemptCtx, cancel := context.WithTimeout(ctx, chat.OpenTimeout)
		err := c.client.Reconnected(attemptCtx)
		cancel()
		if err == nil && !c.client.HasStale() {
			log.Printf("chat info: conn[%s] reopen done gen=%d attempt=%d", c.id, gen, attempt)
			return true
		}
		if ctx.Err() != nil || !c.isCurrentGen(gen) {
			log.Printf("chat info: conn[%s] reopen canceled gen=%d attempt=%d err=%v", c.id, gen, attempt, err)
			return false
		}
		delay := h.retryDelay(attempt)
		log.Printf("chat: conn[%s] reopen failed gen=%d attempt=%d err=%v retry=%v", c.id, gen, attempt, err, delay)
		if !sleepContext(ctx, delay) {
			return false
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (c *chatConn) updateLoggedProblem(why string) bool {
	c.problemLogMu.Lock()
	defer c.problemLogMu.Unlock()
	if c.loggedProblem == why {
		return false
	}
	c.loggedProblem = why
	return true
}

func (c *chatConn) handleProblem(h *Hub, why string, ready bool) {
	if why == "" {
		c.updateLoggedProblem("")
		log.Printf("chat info: conn[%s] state=connected ready=%v", c.id, ready)
		if ready {
			c.handleConnected(h)
		}
	} else {
		if c.updateLoggedProblem(why) {
			log.Printf("chat: conn[%s] state=disconnected why=%s", c.id, why)
		}
		c.phoneInFlight.Store(0)
		c.stopPhoneSync(false)
		c.resetPhoneRegistered()
		c.cancelReconnect()
		c.client.Disconnected()
	}
	h.post(func() {
		if c.problem != why {
			c.problem = why
			h.connProblemRev[c.id]++
			h.convs.urgentRev++
		}
		c.ever = c.ever || why == ""
	})
}

func (h *Hub) chatConn(id string) *chatConn {
	if c := h.conns[id]; c != nil {
		return c
	}
	x, _ := h.Host(id)
	c := &chatConn{id: id}
	c.onQuota = h.quotaUpdater(id, c)
	c.onLoginSaved = h.loginSavedUpdater(id, c)
	c.onPhonePush = func(kind string, raw []byte) {
		if !h.hasEventHandler.Load() {
			return
		}
		if kind == EventPhoneCall {
			c.phoneInFlight.Add(1)
		}
		cp := append([]byte(nil), raw...)
		h.post(func() { h.handleHostPhonePush(id, c, kind, cp) })
	}
	c.client = chat.NewClient(c, func() { h.post(func() {}) })
	h.wireClientEvents(id, c.client)
	var mu sync.Mutex
	var pendingConnect bool
	link := h.conn.OpenChat(x,
		c.received,
		func(hello hostlink.Hello) {
			h.post(func() {
				if h.conns[id] == c {
					h.setHostname(id, hello.Hostname)
				}
			})
		},
		func(why string) {
			mu.Lock()
			ready := c.link != nil
			if why == "" && !ready {
				pendingConnect = true
			} else if why != "" {
				pendingConnect = false
			}
			mu.Unlock()
			c.handleProblem(h, why, ready)
		})
	mu.Lock()
	c.link = link
	fire := pendingConnect
	mu.Unlock()
	if fire {
		c.handleConnected(h)
	}
	h.conns[id] = c
	return c
}

func (h *Hub) dropDeadConn(id string, c *chatConn) {
	if h.conns[id] == c && !c.ever {
		h.closeConn(id)
	}
}

func (h *Hub) closeConn(id string) {
	if c := h.conns[id]; c != nil {
		if c.problem != "" {
			h.connProblemRev[id]++
			h.convs.urgentRev++
		}
		delete(h.conns, id)
		h.abandonConnOpenings(c)
		c.stopPhoneSync(true)
		c.cancelReconnect()
		_ = c.link.Close()
	}
}

const imageTimeout = 2 * time.Minute

// ImageLoader 是聊天列表取会话记录里图片的办法（sessions.image，走取大块数据的连接，见 bulk.go；在后台 goroutine 上调用）。
// minEdge 大于 0 时取短边不低于 minEdge 的缩略图，maxEdge 大于 0 时限制最长边上限（见 items.Image）。
func (h *Hub) ImageLoader(backend string) func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
	core := h.bulkCall(backend)
	return func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), imageTimeout)
		defer cancel()
		return imageData(core.SessionImageSized(ctx, file, ref, maxEdge, minEdge))
	}
}

// Uploader 是往设备 backend 上传附件的办法（在后台 goroutine 上调用，见 Files.Upload）。
func (h *Hub) Uploader(backend string) func(ctx context.Context, u host.Upload, progress func(int64)) (string, error) {
	x, _ := h.Host(backend)
	files := h.files
	return func(ctx context.Context, u host.Upload, progress func(int64)) (string, error) {
		return files.Upload(ctx, x, u, progress)
	}
}

// UploadRemover 是删掉设备 backend 上已传附件的办法：传好了、还没发就从输入栏移除的（在后台 goroutine 上调用，
// 见 Files.RemoveUploaded）。
func (h *Hub) UploadRemover(backend string) func(path string) {
	x, _ := h.Host(backend)
	files := h.files
	return func(path string) { files.RemoveUploaded(x, path) }
}

// PathChecker 是查设备 backend 上路径的办法（在后台 goroutine 上调用）。
func (h *Hub) PathChecker(backend string) func(path string) (hostlink.PathKind, error) {
	x, _ := h.Host(backend)
	files := h.files
	return func(path string) (hostlink.PathKind, error) { return files.CheckPath(x, path) }
}
