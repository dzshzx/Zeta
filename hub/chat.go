package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
)

// Chat 是聊天窗格里的对话：侧栏点开的会话，或新对话。界面只读它的字段；条目、状态从 Conv 的 Take 取。
type Chat struct {
	// Backend 是对话在哪台设备上。
	Backend string
	// Session 是点开的会话（新对话时只有 Cwd 和 Backend）。
	Session hostlink.Session
	// Conv 是打开成以后的对话；还在打开、没打开成时为 nil。
	Conv *chat.Conversation
	// Opening：正在打开（连设备、核心载入历史）。
	Opening bool
	// Problem 是没打开成的原因，显示时用 locales.ErrorText 说。
	Problem error
	// CwdProblem：新对话的工作目录在设备上进不去，起不了 Claude Code；显示时用 locales.ErrorText 说。
	CwdProblem error
	// Handoff 是会话正在别处运行时「接管」的状态（handoff.go）。
	Handoff Handoff
	// convID、key 记录对话尚未拿到 Conv 或断开占位时的编号与核心 key，供重开时沿用编号并按 key 接回。
	convID string
	key    string
}

// Fresh：新对话（不是接着已有的会话打开的）。
func (c *Chat) Fresh() bool { return c.Session.ID == "" }

// Harness 是这个对话当前用的 CLI 工具（"claude" 或 "agy"）。
func (c *Chat) Harness() string {
	if c == nil {
		return harnessdef.Default.Name()
	}
	if c.Conv != nil {
		if h := c.Conv.State().Harness; h != "" {
			return sessionproto.NormalizeHarness(h)
		}
	}
	return sessionproto.NormalizeHarness(c.Session.Harness)
}

// chatConn 是一台设备上给对话用的 serve 连接，和它上面的对话协议层。
type chatConn struct {
	id      string
	link    host.ChatLink
	client  *chat.Client
	onQuota func(coreapi.QuotaState)
	// problem 是连接现在的问题（断了、连不上），空是连着；ever：连上过。只在主线程上读写。
	problem string
	ever    bool
	// harnesses 是这台的核心下发的工具描述，还没问到时是 nil（harnesses.go）。只在主线程上读写。
	harnesses []sessionproto.HarnessInfo
	// 重连恢复的代次与取消控制：断连、关闭或新一轮连上时取消上一轮未完成的 Reconnected，并按代次串行执行。
	reconnMu     sync.Mutex
	reconnGen    uint64
	reconnCancel context.CancelFunc
	reconnDone   chan struct{}
	// 这条连接上最近一次搜索（sessions.search）：searchName 是给它起的名字，推来的 sessions.match 里 search 等于它的交给 searchHit；
	// 搜完了 searchHit 为 nil（search.go）。
	searchMu   sync.Mutex
	searchName int64
	searchHit  func(session, snippet string, item *hostlink.Session)
	// 在途的 Remote.Core RPC 数量（含 system.*_update 等长时核心调用）：> 0 时 SetAway 不关连接，归零且仍 away 时再收。
	// 只由 remoteCaller.Call 计入，避免连接初始化探针（system.harnesses）把空闲连接拖着不关。
	remoteInFlight atomic.Int32
}

// slowCall：一个请求等应答超过这么久就记进运行日志。
const slowCall = 2 * time.Second

// Call 把请求交给连接：Client 建在连接之前，经它转一手。等了很久的记一行（方法名、等了多久、出的错），
// 对话卡在「正在载入」时从运行日志里看得出在等哪个请求。很快就出错的不记：有些本来就会出错（主机上没有那个工具时订阅它的额度、
// 断开时还在途中的请求），出的错调用方自己处理。
func (c *chatConn) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	start := time.Now()
	result, err := c.link.Call(ctx, method, params)
	if took := time.Since(start); took >= slowCall {
		log.Printf("chat: conn[%s] call %s took=%v err=%v", c.id, method, took.Round(time.Millisecond), err)
	}
	return result, err
}

// Chat 是聊天窗格里的对话；没有时是 nil。
func (h *Hub) Chat() *Chat { return h.chat }

// ChatConvID 返回当前聊天窗格对话的稳定编号；尚未拿到 Conv（如正在打开、分支或离线占位）时返回预分配的 convID，没有对话时返回空串。主线程上调用。
func (h *Hub) ChatConvID() string {
	c := h.chat
	if c == nil {
		return ""
	}
	if c.Conv != nil {
		return h.ConvID(c.Backend, c.Conv)
	}
	return c.convID
}

// ChatLinkProblem 是对话所在设备的连接现在的问题（断了、正在重连），连着时是空。
func (h *Hub) ChatLinkProblem() string {
	if h.chat == nil {
		return ""
	}
	if c := h.conns[h.chat.Backend]; c != nil {
		return c.problem
	}
	return ""
}

// OpenSession 在聊天窗格里打开会话 s，离开原来的（还在进行的移到后台，闲着的关掉）。已经开着它时什么也不做。
func (h *Hub) OpenSession(s hostlink.Session) {
	if s.Harness == "" && s.ID != "" {
		s.Harness = h.listed(s.Backend, s.ID).Harness
	}
	if s.ID == "" || s.Harness != "" {
		s.Harness = sessionproto.NormalizeHarness(s.Harness)
	}
	h.seen(s)
	h.openConv(openRequest{
		foreground: true,
		backend:    s.Backend,
		session:    s,
	})
}

// NewChat 在 Backend 那台设备上开一个新对话（只列一台时是侧栏列着的那台，列着全部设备时是上次选的那台，见 NewChatOn），
// 工作目录是它的默认工作目录；先在设备上看进不进得去。
func (h *Hub) NewChat() { h.NewChatIn("") }

// NewChatOn 在设备 id 上开一个新对话，工作目录是那台的默认工作目录；以后的新对话也开在这台（Backend 记成它，同手机版
// 空白页上的设备胶囊）。侧栏列着全部设备时列表不变；只列一台时侧栏跟着换成这台。没有这台设备时什么也不做。
func (h *Hub) NewChatOn(id string) {
	if h.UseBackend(id) {
		h.NewChatIn("")
	}
}

// UseBackend 是 NewChatOn 换设备的那一步：以后的新对话开在设备 id 上，不开对话。没有这台设备时返回 false。
func (h *Hub) UseBackend(id string) bool {
	if _, ok := h.Host(id); !ok {
		return false
	}
	if id != h.Backend() {
		logSave(h.settings.SetBackend(id))
		if !h.AllHosts() {
			h.Refresh()
		}
	}
	return true
}

// NewChatIn 同 NewChat，工作目录是 cwd（空是设备的默认工作目录）：新对话还没发消息时在顶栏换目录用。
func (h *Hub) NewChatIn(cwd string) {
	x, ok := h.Host(h.Backend())
	if !ok {
		return
	}
	harness := h.DefaultHarness(x.ID)
	if cwd != "" && h.chat != nil && h.chat.Backend == x.ID && h.chat.Fresh() {
		harness = h.chat.Harness()
	}
	cwd = cmp.Or(cwd, x.DefaultCwd, x.Home)
	h.openConv(openRequest{
		foreground: true,
		backend:    x.ID,
		session:    hostlink.Session{Cwd: cwd, Backend: x.ID, Harness: harness},
		checkCwd:   true,
	})
}

// ReopenChat 在聊天窗格里接回设备 backend 上核心里还没有会话号的对话 key（conv.state 的 key），比如切回一个
// 发出第一条就切走、还不知道会话号的对话；核心里已经没有它时照新对话打开。cwd、harness 是它的工作目录与引擎，空时用设备的默认。
func (h *Hub) ReopenChat(backend, key, cwd, harness string) {
	x, ok := h.Host(backend)
	if !ok {
		return
	}
	harness = sessionproto.NormalizeHarness(cmp.Or(harness, h.DefaultHarness(backend)))
	cwd = cmp.Or(cwd, x.DefaultCwd, x.Home)
	h.openConv(openRequest{
		foreground: true,
		backend:    backend,
		session:    hostlink.Session{Cwd: cwd, Backend: backend, Harness: harness},
		key:        key,
	})
}

// findBackgroundByKey 查找设备 backend 上核心 key 是 key 的后台对话。
func (h *Hub) findBackgroundByKey(backend, key string) *BackgroundSession {
	if key == "" {
		return nil
	}
	for _, bg := range h.bg {
		if bg.Backend == backend && bg.Conv != nil && bg.Conv.Key() == key {
			return bg
		}
	}
	return nil
}

// CloseChat 关掉聊天窗格里的对话（conv.close：别的客户端没拿着、又闲着时核心会断开进程）。
func (h *Hub) CloseChat() {
	h.closeChatWithReason("closed")
}

func (h *Hub) closeChatWithReason(reason string) {
	if h.chat == nil {
		return
	}
	ch := h.chat
	h.chat = nil
	log.Printf("chat: close conv=%s backend=%s session=%s opening=%v reason=%s", ch.convID, ch.Backend, ch.Session.ID, ch.Opening, reason)
	h.detachChatOpening(ch)
	h.detachChatForking(ch, reason)
	h.endConv(ch.Backend, ch.Conv, reason)
}

// endConv 以 reason 发出对话 conv 的关闭事件并在后台关掉它；conv 为 nil 时什么也不做。
func (h *Hub) endConv(backend string, conv *chat.Conversation, reason string) {
	if conv == nil {
		return
	}
	h.handleConvClosed(backend, conv, conv.State().Key, conv.Session(), reason)
	h.closeConv(conv, nil)
}

// closeTimeout 是关掉一个对话最多等多久。
const closeTimeout = 10 * time.Second

// closeConv 在后台关掉对话 conv，关完在主线程上把结果交给 done（nil 时出错只记日志）；界面不在眼前时顺手关掉闲下来的对话连接（away.go）。
func (h *Hub) closeConv(conv *chat.Conversation, done func(error)) {
	if conv == nil {
		return
	}
	h.runTimed(closeTimeout, conv.Close, func(err error) {
		h.closeIdleConnsIfAway()
		if done != nil {
			done(err)
		} else if err != nil {
			log.Printf("zeta: 关掉对话：%v", err)
		}
	})
}

// chatConn 是设备 id 上给对话用的连接，没有就起一条（「连接」关着时是答已断开的假连接，见 gated）。推送、招呼和连接的变化在读的 goroutine 上来：推送交给协议层，招呼经 post 补上主机名（setHostname），
// 连上时经 run 在后台让打开过的对话重新打开（Call 的应答要靠读的那个 goroutine 送回来，不能就地等），
// 界面要重画的经 post 回主线程。
func (h *Hub) quotaUpdater(id string, c *chatConn) func(coreapi.QuotaState) {
	return func(st coreapi.QuotaState) {
		h.post(func() {
			if h.conns[id] == c {
				if r := h.Remote(id); r != nil {
					r.QuotaFor(st.Harness).ApplyState(st)
					h.accountsSeq.Add(1)
				}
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

func (c *chatConn) handleConnected(h *Hub) {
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
	// 工具描述另起一路取，不挡重开对话和订阅额度（没取到之前用编进去的那份），重开一直不成时也照样取到。
	// 不用 ctx：这一轮做完它就取消了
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
	qctx, qcancel := context.WithTimeout(ctx, chat.OpenTimeout)
	defer qcancel()
	// 额度照中枢编进去的描述订阅：中枢只认得这几种工具，不用等核心下发的那份
	for _, info := range builtinHarnesses {
		_ = api.WithHarness(info.Name).WatchQuota(qctx, true)
	}
}

// reopenStale 在当前连接仍存活（ctx 未取消且代次未过期）时，按退避持续重试重新打开所有 stale 对话。
func (c *chatConn) reopenStale(h *Hub, ctx context.Context, gen uint64) bool {
	if !c.client.HasStale() {
		return true
	}
	log.Printf("chat: conn[%s] reopen start gen=%d", c.id, gen)
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil || !c.isCurrentGen(gen) {
			log.Printf("chat: conn[%s] reopen canceled gen=%d attempt=%d", c.id, gen, attempt)
			return false
		}
		if !c.client.HasStale() {
			return true
		}
		attemptCtx, cancel := context.WithTimeout(ctx, chat.OpenTimeout)
		err := c.client.Reconnected(attemptCtx)
		cancel()
		if err == nil && !c.client.HasStale() {
			log.Printf("chat: conn[%s] reopen done gen=%d attempt=%d", c.id, gen, attempt)
			return true
		}
		if ctx.Err() != nil || !c.isCurrentGen(gen) {
			log.Printf("chat: conn[%s] reopen canceled gen=%d attempt=%d err=%v", c.id, gen, attempt, err)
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

func (c *chatConn) handleProblem(h *Hub, why string, ready bool) {
	if why == "" {
		log.Printf("chat: conn[%s] state=connected ready=%v", c.id, ready)
		if ready {
			c.handleConnected(h)
		}
	} else {
		log.Printf("chat: conn[%s] state=disconnected why=%s", c.id, why)
		c.cancelReconnect()
		c.client.Disconnected()
	}
	h.post(func() {
		c.problem = why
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
	c.client = chat.NewClient(c, func() { h.post(func() {}) })
	h.wireClientEvents(id, c.client)
	var mu sync.Mutex
	var pendingConnect bool
	link := h.devices.OpenChat(x,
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

// dropDeadConn：一次都没连上的连接已经停了（见 hostlink.Serve），丢掉，下次打开时重新连。
func (h *Hub) dropDeadConn(id string, c *chatConn) {
	if h.conns[id] == c && !c.ever {
		h.closeConn(id)
	}
}

// closeConn 关掉设备 id 上给对话用的连接。
func (h *Hub) closeConn(id string) {
	if c := h.conns[id]; c != nil {
		delete(h.conns, id)
		h.abandonConnOpenings(c)
		c.cancelReconnect()
		_ = c.link.Close()
	}
}

// imageTimeout 是取一张图最多等多久（图可能有几十 MB）。
const imageTimeout = 2 * time.Minute

// ImageLoader 是聊天列表取会话记录里图片的办法（sessions.image，走取大块数据的连接，见 bulk.go；在后台 goroutine 上调用）。
// maxEdge 大于 0 时取最长边不超过这么多像素的缩略图（items.Image.MaxEdge）。
func (h *Hub) ImageLoader(backend string) func(file, ref string, maxEdge int) ([]byte, error) {
	core := h.bulkCall(backend)
	return func(file, ref string, maxEdge int) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), imageTimeout)
		defer cancel()
		return imageData(core.SessionImage(ctx, file, ref, maxEdge))
	}
}

// Uploader 是往设备 backend 上传附件的办法（在后台 goroutine 上调用，见 Devices.Upload）。
func (h *Hub) Uploader(backend string) func(ctx context.Context, u host.Upload, progress func(int64)) (string, error) {
	x, _ := h.Host(backend)
	devices := h.devices
	return func(ctx context.Context, u host.Upload, progress func(int64)) (string, error) {
		return devices.Upload(ctx, x, u, progress)
	}
}

// UploadRemover 是删掉设备 backend 上已传附件的办法：传好了、还没发就从输入栏移除的（在后台 goroutine 上调用，
// 见 Devices.RemoveUploaded）。
func (h *Hub) UploadRemover(backend string) func(path string) {
	x, _ := h.Host(backend)
	devices := h.devices
	return func(path string) { devices.RemoveUploaded(x, path) }
}

// PathChecker 是查设备 backend 上路径的办法（在后台 goroutine 上调用）。
func (h *Hub) PathChecker(backend string) func(path string) (hostlink.PathKind, error) {
	x, _ := h.Host(backend)
	devices := h.devices
	return func(path string) (hostlink.PathKind, error) { return devices.CheckPath(x, path) }
}

// RunChat 在后台对聊天窗格里的对话做一件事（发消息、停止、回应确认……），出错时把原因交回主线程的 failed。
// 对话已经换走时什么也不做。
func (h *Hub) RunChat(do func(ctx context.Context, conv *chat.Conversation) error, failed func(err error)) {
	h.RunChatThen(func(ctx context.Context, conv *chat.Conversation) func() {
		if err := do(ctx, conv); err != nil && failed != nil {
			return func() { failed(err) }
		}
		return nil
	})
}

// RunChatThen 在后台对聊天窗格里的对话做一件事，do 返回的函数（可以是 nil）交回主线程跑；那时对话已经换走了就不跑，
// 结果不会落到别的对话上。对话已经换走时什么也不做。
func (h *Hub) RunChatThen(do func(ctx context.Context, conv *chat.Conversation) func()) {
	c := h.chat
	if c == nil || c.Conv == nil {
		return
	}
	conv := c.Conv
	h.background(chat.OpenTimeout, func(ctx context.Context) func() {
		apply := do(ctx, conv)
		if apply == nil {
			return nil
		}
		return func() {
			if h.chat == c && c.Conv == conv {
				apply()
			}
		}
	})
}
