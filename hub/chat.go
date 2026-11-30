package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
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
	// CwdProblem：新对话的工作目录在设备上进不去，起不了 Claude Code；给人看的原因。
	CwdProblem string
	// Handoff 是会话正在别处运行时「接管」的状态（handoff.go）。
	Handoff Handoff
	// reattachKey 是按核心 key 接回时的 key（ReopenChat）：打开成之前不知道它的会话号，后台接回进行中的会话要等它打开成再判断
	reattachKey string
}

// Fresh：新对话（不是接着已有的会话打开的）。
func (c *Chat) Fresh() bool { return c.Session.ID == "" }

// Harness 是这个对话当前用的 CLI 工具（"claude" 或 "agy"）。
func (c *Chat) Harness() string {
	if c == nil {
		return sessionproto.HarnessClaude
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
	// 重连恢复的代次与取消控制：断连、关闭或新一轮连上时取消上一轮未完成的 Reconnected，并按代次串行执行。
	reconnMu     sync.Mutex
	reconnGen    uint64
	reconnCancel context.CancelFunc
	reconnDone   chan struct{}
	// 这条连接上最近一次搜索（sessions.search）：searchName 是给它起的名字，推来的 sessions.match 里 search 等于它的交给 searchHit；
	// 搜完了 searchHit 为 nil（search.go）。
	searchMu   sync.Mutex
	searchName int64
	searchHit  func(session, snippet string)
}

// Call 把请求交给连接：Client 建在连接之前，经它转一手。
func (c *chatConn) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	return c.link.Call(ctx, method, params)
}

// Chat 是聊天窗格里的对话；没有时是 nil。
func (h *Hub) Chat() *Chat { return h.chat }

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

// OpenSession 在聊天窗格里打开会话 s，关掉原来的。已经开着它时什么也不做。
func (h *Hub) OpenSession(s hostlink.Session) {
	if s.Harness == "" && s.ID != "" {
		s.Harness = h.listed(s.Backend, s.ID).Harness
	}
	s.Harness = sessionproto.NormalizeHarness(s.Harness)
	h.seen(s)
	if h.showing(s.Backend, s.ID) && s.ID != "" {
		return
	}
	if h.adoptBackground(s, h.findBackgroundBySession(s.Backend, s.ID)) {
		return
	}
	h.open(&Chat{Backend: s.Backend, Session: s},
		chat.Spec{Session: s.ID, File: s.File, Cwd: s.Cwd, Title: s.Title, Harness: s.Harness, Options: h.options(s.Backend, s.Harness)}, false)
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
	h.open(&Chat{Backend: x.ID, Session: hostlink.Session{Cwd: cwd, Backend: x.ID, Harness: harness}},
		chat.Spec{Cwd: cwd, Harness: harness, Options: h.options(x.ID, harness)}, true)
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
	s := hostlink.Session{Cwd: cwd, Backend: backend, Harness: harness}
	if h.adoptBackground(s, h.findBackgroundByKey(backend, key)) {
		return
	}
	h.open(&Chat{Backend: backend, Session: s, reattachKey: key},
		chat.Spec{Key: key, Cwd: cwd, Harness: harness, Options: h.options(backend, harness)}, false)
}

// adoptBackground：后台已经开着要打开的那个对话 bg（比如按核心推来的忙闲先在后台打开了、为回送应答按 key 接回了）
// 时把它换到聊天窗格，不在核心里另开一份（另开时两份各推一次答完，后台那份一直拿着进程）。bg 为 nil 时什么也不做、返回 false。
func (h *Hub) adoptBackground(s hostlink.Session, bg *BackgroundSession) bool {
	if bg == nil || bg.Conv == nil {
		return false
	}
	h.CloseChat()
	delete(h.bg, bg.ConvID)
	h.chat = &Chat{Backend: bg.Backend, Session: s, Conv: bg.Conv}
	return true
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

// open 换成对话 c：关掉原来的，在后台连设备、打开，结果回主线程填进 c。checkCwd 时先看工作目录进不进得去。
func (h *Hub) open(c *Chat, spec chat.Spec, checkCwd bool) {
	h.CloseChat()
	x, ok := h.Host(c.Backend)
	if !ok {
		return
	}
	h.chat = c
	if x.Off {
		return // 聊天窗格说已断开，打开连接时再打开（SetConnected）
	}
	if !h.Usable(c.Backend) {
		c.Problem = errors.New(h.Unavailable(c.Backend))
		return
	}
	c.Opening = true
	conn := h.chatConn(c.Backend)
	h.run(func() {
		var cwdProblem string
		if checkCwd {
			// 查不成（连不上等）时不拦：打开时会报连不上
			cwdProblem, _ = h.devices.CheckDir(x, spec.Cwd)
		}
		ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
		defer cancel()
		conv, err := conn.client.Open(ctx, spec)
		h.post(func() {
			if h.chat != c {
				h.closeConv(conv) // 打开的时候已经换走了
				return
			}
			c.Opening, c.Conv, c.CwdProblem = false, conv, cwdProblem
			if err != nil {
				c.Problem = locales.Wrap(err, locales.HubOpenFailed)
				h.dropDeadConn(c.Backend, conn)
				return
			}
			h.trackConv(c.Backend, conv, nil)
			if c.reattachKey != "" {
				// 打开期间推来的忙闲没接回会话（见 openRunningFromActivity）：现在知道了会话号，按最近一份补做
				h.openRunningFromActivity(c.Backend, h.activity[c.Backend])
			}
		})
	})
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
	h.endConv(ch.Backend, ch.Conv, reason)
}

// endConv 以 reason 发出对话 conv 的关闭事件并在后台关掉它；conv 为 nil 时什么也不做。
func (h *Hub) endConv(backend string, conv *chat.Conversation, reason string) {
	if conv == nil {
		return
	}
	h.handleConvClosed(backend, conv, conv.State().Key, conv.Session(), reason)
	h.closeConv(conv)
}

// closeTimeout 是关掉一个对话最多等多久。
const closeTimeout = 10 * time.Second

func (h *Hub) closeConv(conv *chat.Conversation) {
	if conv == nil {
		return
	}
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		defer cancel()
		if err := conv.Close(ctx); err != nil {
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
	if !c.reopenStale(h, ctx, gen) {
		return
	}
	if ctx.Err() != nil || !c.isCurrentGen(gen) {
		return
	}
	qctx, qcancel := context.WithTimeout(ctx, chat.OpenTimeout)
	defer qcancel()
	api := coreapi.New(c)
	_ = api.WatchQuota(qctx, true)
	_ = api.WithHarness(sessionproto.HarnessAgy).WatchQuota(qctx, true)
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
		c.cancelReconnect()
		_ = c.link.Close()
	}
}

// imageTimeout 是取一张图最多等多久（图可能有几十 MB）。
const imageTimeout = 2 * time.Minute

// ImageLoader 是聊天列表取会话记录里图片的办法（sessions.image，走取大块数据的连接，见 bulk.go；在后台 goroutine 上调用）。
func (h *Hub) ImageLoader(backend string) func(file, ref string) ([]byte, error) {
	core := h.bulkCall(backend)
	return func(file, ref string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), imageTimeout)
		defer cancel()
		return imageData(core.SessionImage(ctx, file, ref))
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

// reopen 在新的连接上重新打开对话 c（设备的连法改了）：接着它已经有的会话号。
func (h *Hub) reopen(c *Chat) {
	s := c.Session
	s.Harness = c.Harness()
	if c.Conv != nil {
		s.ID = c.Conv.Session()
	}
	h.chat = nil // 原来的连接已经关了，不再发 conv.close
	if s.ID == "" {
		h.open(&Chat{Backend: c.Backend, Session: s}, chat.Spec{Cwd: s.Cwd, Harness: s.Harness, Options: h.options(c.Backend, s.Harness)}, true)
		return
	}
	h.open(&Chat{Backend: c.Backend, Session: s}, chat.Spec{Session: s.ID, File: s.File, Cwd: s.Cwd, Title: s.Title, Harness: s.Harness, Options: h.options(c.Backend, s.Harness)}, false)
}
