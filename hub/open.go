package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"sync/atomic"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

// openRequest 是聊天窗格与后台共用的对话打开参数，统一经 openConv 判重、挪对象与分配编号。
type openRequest struct {
	foreground   bool
	backend      string
	session      hostlink.Session
	key          string
	keyOnly      bool
	checkCwd     bool
	phone        *bool
	mcpConfig    json.RawMessage
	unattended   *Unattended
	reuseConvID  string
	keepChat     bool
	fromActivity bool
	done         func(conv *chat.Conversation, convID string, err error)
}

// openingConv 记录一条尚未返回主线程的 conv.open，用于统一判重、沿用编号与汇聚并发调用方。
type openingConv struct {
	backend  string
	conn     *chatConn
	convID   string
	session  hostlink.Session
	key      string
	keyOnly  bool
	checkCwd bool

	// conv 在 client.Open 发出 RPC 之前由 BeforeOpen 写入，供主线程读取最新的会话号与 key。
	conv atomic.Pointer[chat.Conversation]

	// 以下字段只在主线程上读写。
	chat        *Chat
	bg          bool
	abandoned   bool
	unattended  *Unattended
	waiters     []func(conv *chat.Conversation, convID string, err error)
	chatWaiters []func(conv *chat.Conversation, err error)
}

func notifyChatWaiters(waiters *[]func(conv *chat.Conversation, err error), conv *chat.Conversation, err error) {
	if len(*waiters) == 0 {
		return
	}
	list := *waiters
	*waiters = nil
	for _, w := range list {
		w(conv, err)
	}
}

func (op *openingConv) sessionID() string {
	if conv := op.conv.Load(); conv != nil {
		if sid := conv.Session(); sid != "" {
			return sid
		}
	}
	return op.session.ID
}

func (op *openingConv) coreKey() string {
	if conv := op.conv.Load(); conv != nil {
		if k := conv.Key(); k != "" {
			return k
		}
	}
	return op.key
}

func (op *openingConv) matches(backend, sessionID, key string) bool {
	if op.abandoned || op.backend != backend {
		return false
	}
	if sessionID != "" {
		return op.sessionID() == sessionID
	}
	return key != "" && op.coreKey() == key
}

// isConvActive 报告对话此刻是否仍在进行（在回答、等确认或还有运行中的后台任务）。
func isConvActive(conv *chat.Conversation) bool {
	if conv == nil {
		return false
	}
	if conv.Busy() {
		return true
	}
	st := conv.State()
	return len(st.Prompts) > 0 || st.RunningTasks() > 0
}

// openConv 是中枢唯一的对话打开入口：按对话身份（设备加会话号，没有会话号时加 key）统一判重。
// 已经开着或正在打开的直接复用或在前后台之间挪对象，不打开第二份，编号随对话保持不变。主线程上调用。
func (h *Hub) openConv(req openRequest) {
	notify := func(conv *chat.Conversation, convID string, err error) {
		if req.done != nil {
			req.done(conv, convID, err)
		}
	}

	if req.session.ID != "" || req.key != "" {
		if h.reuseOpenOrOpening(req, notify) {
			return
		}
	}

	if req.fromActivity && h.hasUnnamedPending(req.backend) {
		return
	}

	h.startOpen(req, notify)
}

func (h *Hub) reuseOpenOrOpening(req openRequest, notify func(*chat.Conversation, string, error)) bool {
	if h.chatMatches(req.backend, req.session.ID, req.key) {
		c := h.chat
		if c.Conv != nil {
			convID := h.ConvID(c.Backend, c.Conv)
			if req.unattended != nil {
				h.trackConv(c.Backend, c.Conv, req.unattended)
			}
			notify(c.Conv, convID, nil)
			return true
		}
		if c.Opening {
			if op := h.findOpeningForChat(c); op != nil {
				h.attachOpening(op, req)
				return true
			}
		}
		if req.foreground {
			return true
		}
		notify(nil, "", errors.New(h.Unavailable(req.backend)))
		return true
	}

	if bg := h.findBackground(req.backend, req.session.ID, req.key); bg != nil && bg.Conv != nil {
		if req.unattended != nil {
			h.trackConv(bg.Backend, bg.Conv, req.unattended)
			bg.setUnattended(req.unattended)
		}
		if req.foreground {
			h.promoteBackground(bg, req.session, req.key)
		}
		notify(bg.Conv, bg.ConvID, nil)
		return true
	}

	if op := h.findOpening(req.backend, req.session.ID, req.key); op != nil {
		h.attachOpening(op, req)
		return true
	}
	return false
}

func (h *Hub) chatMatches(backend, sessionID, key string) bool {
	c := h.chat
	if c == nil || c.Backend != backend {
		return false
	}
	// 上次打开失败且当前既不在打开也未断开时允许重新尝试打开
	if c.Conv == nil && !c.Opening && !h.Off(backend) {
		return false
	}
	if sessionID != "" {
		return holds(c.Session, c.Conv, sessionID)
	}
	if key == "" {
		return false
	}
	if c.Conv != nil && c.Conv.Key() == key {
		return true
	}
	return c.key == key
}

func (h *Hub) findBackground(backend, sessionID, key string) *BackgroundSession {
	if sessionID != "" {
		return h.findBackgroundBySession(backend, sessionID)
	}
	return h.findBackgroundByKey(backend, key)
}

func (h *Hub) findOpening(backend, sessionID, key string) *openingConv {
	if sessionID == "" && key == "" {
		return nil
	}
	for _, op := range h.opening {
		if op.matches(backend, sessionID, key) {
			return op
		}
	}
	return nil
}

func (h *Hub) findOpeningForChat(c *Chat) *openingConv {
	for _, op := range h.opening {
		if !op.abandoned && op.chat == c {
			return op
		}
	}
	return nil
}

func (h *Hub) removeOpening(op *openingConv) {
	h.opening = slices.DeleteFunc(h.opening, func(item *openingConv) bool { return item == op })
}

func (h *Hub) attachOpening(op *openingConv, req openRequest) {
	if req.unattended != nil {
		op.unattended = cloneUnattended(req.unattended)
		if conv := op.conv.Load(); conv != nil {
			h.trackConv(op.backend, conv, req.unattended)
		}
	}
	if req.foreground {
		if op.chat == nil || h.chat != op.chat {
			if !req.keepChat {
				h.leaveChat()
			}
			c := &Chat{
				Backend: op.backend,
				Session: mergeSession(op.session, req.session),
				Opening: true,
				convID:  op.convID,
				key:     cmp.Or(req.key, op.key),
			}
			h.chat = c
			op.chat = c
		}
	} else if !req.fromActivity {
		op.bg = true
	}
	if req.done != nil {
		op.waiters = append(op.waiters, req.done)
	}
}

func (h *Hub) promoteBackground(bg *BackgroundSession, reqSession hostlink.Session, reqKey string) {
	h.leaveChat()
	delete(h.bg, bg.ConvID)
	sess := mergeSession(bg.Session, reqSession)
	sess.Backend = bg.Backend
	if bg.Conv != nil {
		st := bg.Conv.State()
		sess.ID = cmp.Or(st.Session, bg.Conv.Session(), sess.ID)
		sess.Cwd = cmp.Or(st.Cwd, sess.Cwd)
		sess.Title = cmp.Or(st.Title, sess.Title)
		sess.Harness = sessionproto.NormalizeHarness(cmp.Or(st.Harness, sess.Harness))
	}
	h.chat = &Chat{
		Backend: bg.Backend,
		Session: sess,
		Conv:    bg.Conv,
		convID:  bg.ConvID,
		key:     cmp.Or(convKey(bg.Conv), reqKey),
	}
}

func mergeSession(base, incoming hostlink.Session) hostlink.Session {
	out := base
	if incoming.Backend != "" {
		out.Backend = incoming.Backend
	}
	if incoming.ID != "" {
		out.ID = incoming.ID
	}
	if incoming.File != "" {
		out.File = incoming.File
	}
	if incoming.Cwd != "" {
		out.Cwd = incoming.Cwd
	}
	if incoming.Title != "" {
		out.Title = incoming.Title
	}
	if incoming.Harness != "" {
		out.Harness = sessionproto.NormalizeHarness(incoming.Harness)
	}
	return out
}

func convKey(conv *chat.Conversation) string {
	if conv == nil {
		return ""
	}
	return conv.Key()
}

func (h *Hub) startOpen(req openRequest, notify func(*chat.Conversation, string, error)) {
	x, ok := h.Host(req.backend)
	if !ok {
		notify(nil, "", errors.New(h.Unavailable(req.backend)))
		return
	}
	if req.foreground && !req.keepChat {
		h.leaveChat()
	}

	sess := req.session
	sess.Backend = req.backend
	if sess.ID == "" || sess.Harness != "" {
		sess.Harness = sessionproto.NormalizeHarness(sess.Harness)
	}

	convID := req.reuseConvID
	if req.foreground && convID == "" {
		convID = h.allocConvID(req.backend)
	}
	if x.Off {
		if req.foreground {
			h.chat = &Chat{Backend: req.backend, Session: sess, convID: convID, key: req.key}
		}
		notify(nil, "", errors.New(h.Unavailable(req.backend)))
		return
	}
	if !h.Usable(req.backend) {
		why := errors.New(h.Unavailable(req.backend))
		if req.foreground {
			h.chat = &Chat{Backend: req.backend, Session: sess, Problem: why, convID: convID, key: req.key}
		}
		notify(nil, "", why)
		return
	}
	if convID == "" {
		convID = h.allocConvID(req.backend)
	}
	conn := h.chatConn(req.backend)
	op := &openingConv{
		backend:    req.backend,
		conn:       conn,
		convID:     convID,
		session:    sess,
		key:        req.key,
		keyOnly:    req.keyOnly,
		checkCwd:   req.checkCwd,
		bg:         !req.foreground,
		unattended: cloneUnattended(req.unattended),
	}
	if req.done != nil {
		op.waiters = []func(*chat.Conversation, string, error){req.done}
	}
	if req.foreground {
		c := &Chat{
			Backend: req.backend,
			Session: sess,
			Opening: true,
			convID:  convID,
			key:     req.key,
		}
		h.chat = c
		op.chat = c
	}
	h.opening = append(h.opening, op)
	log.Printf("chat: open start conv=%s backend=%s session=%s key=%s foreground=%v", convID, req.backend, sess.ID, req.key, req.foreground)

	opts := h.options(req.backend, sess.Harness)
	if req.phone != nil {
		opts.Phone = *req.phone
	}
	mcpCfg := h.phoneCfg.MCPConfig
	if len(req.mcpConfig) > 0 {
		mcpCfg = req.mcpConfig
	}
	initUnattended := cloneUnattended(req.unattended)
	initIdent := cmp.Or(sess.ID, req.key)
	chatSpec := chat.Spec{
		Session:   sess.ID,
		Key:       req.key,
		KeyOnly:   req.keyOnly,
		File:      sess.File,
		Cwd:       sess.Cwd,
		Title:     sess.Title,
		Harness:   sess.Harness,
		Options:   opts,
		Phone:     opts.Phone,
		MCPConfig: mcpCfg,
		BeforeOpen: func(conv *chat.Conversation) {
			h.bindConv(req.backend, convID, conv, initIdent, initUnattended)
			op.conv.Store(conv)
		},
	}

	h.run(func() {
		var cwdProblem error
		if op.checkCwd {
			// 查不成（连不上等）时不拦：打开时会报连不上
			cwdProblem, _ = h.devices.CheckDir(x, chatSpec.Cwd)
		}
		ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
		defer cancel()
		conv, err := conn.client.Open(ctx, chatSpec)
		h.post(func() {
			h.finishOpening(op, conv, cwdProblem, err)
		})
	})
}

func (h *Hub) finishOpening(op *openingConv, conv *chat.Conversation, cwdProblem error, err error) {
	h.removeOpening(op)
	wasUnnamed := op.session.ID == ""
	// done 记下这次打开落到了哪：abandoned 是途中被放弃（聊天窗格换成了别的对话、关掉了），failed 是没打开，
	// foreground、background 是成了聊天窗格里的、后台的对话，dropped 是打开了但已经没人要它、收掉了。
	done := func(outcome string) {
		log.Printf("chat: open done conv=%s backend=%s session=%s outcome=%s err=%v", op.convID, op.backend, op.session.ID, outcome, err)
	}

	if op.abandoned {
		done("abandoned")
		h.finishAbandonedOpening(op, conv, err)
		if wasUnnamed {
			h.retryPendingActivity(op.backend)
		}
		return
	}

	if err != nil {
		done("failed")
		if created := op.conv.Load(); created != nil {
			h.unbindConv(created)
		}
		h.finishFailedOpening(op, cwdProblem, err)
		if wasUnnamed {
			h.retryPendingActivity(op.backend)
		}
		return
	}

	if op.unattended != nil {
		h.trackConv(op.backend, conv, op.unattended)
	}
	st := conv.State()
	sess := op.session
	sess.ID = cmp.Or(st.Session, conv.Session(), sess.ID)
	sess.Cwd = cmp.Or(st.Cwd, sess.Cwd)
	sess.Title = cmp.Or(st.Title, sess.Title)
	sess.Harness = sessionproto.NormalizeHarness(cmp.Or(st.Harness, sess.Harness))

	switch {
	case op.chat != nil && h.chat == op.chat:
		done("foreground")
		op.chat.Opening = false
		op.chat.Conv = conv
		op.chat.CwdProblem = cwdProblem
		op.chat.key = cmp.Or(conv.Key(), op.chat.key)
		notifyChatWaiters(&op.chatWaiters, conv, nil)
	case op.bg:
		done("background")
		h.bg[op.convID] = &BackgroundSession{
			ConvID:     op.convID,
			Backend:    op.backend,
			Session:    sess,
			Conv:       conv,
			Unattended: cloneUnattended(op.unattended),
		}
		notifyChatWaiters(&op.chatWaiters, nil, locales.Err(locales.MobileChatNotOpen))
	default:
		// 打开途中前台已经换走且没有后台调用方在等：静默收掉
		done("dropped")
		h.unbindConv(conv)
		h.closeConv(conv, nil)
		werr := locales.Err(locales.MobileChatNotOpen)
		for _, w := range op.waiters {
			w(nil, "", werr)
		}
		notifyChatWaiters(&op.chatWaiters, nil, werr)
		if wasUnnamed {
			h.retryPendingActivity(op.backend)
		}
		return
	}

	h.refreshOpenedOptions(op, conv, sess.Harness)
	h.syncOneConvAway(conv)
	for _, w := range op.waiters {
		w(conv, op.convID, nil)
	}
	if wasUnnamed {
		h.retryPendingActivity(op.backend)
	}
}

func (h *Hub) refreshOpenedOptions(op *openingConv, conv *chat.Conversation, harness string) {
	if op.session.Harness != "" || harness == "" || harness == h.Harness(op.backend, "").Name {
		return
	}
	o := h.options(op.backend, harness)
	h.runTimed(chat.OpenTimeout, func(ctx context.Context) error { return conv.SetOptions(ctx, o) }, func(err error) {
		if err != nil {
			log.Printf("hub: failed to refresh opened options for conv %s: %v", op.convID, err)
		}
	})
}

func (h *Hub) finishAbandonedOpening(op *openingConv, conv *chat.Conversation, err error) {
	if conv != nil {
		h.unbindConv(conv)
		h.closeConv(conv, nil)
	} else {
		if created := op.conv.Load(); created != nil {
			h.unbindConv(created)
		}
		h.closeIdleConnsIfAway()
	}
	if len(op.waiters) == 0 && len(op.chatWaiters) == 0 {
		return
	}
	werr := locales.Err(locales.MobileChatNotOpen)
	if err != nil {
		werr = locales.Wrap(err, locales.HubOpenFailed)
	}
	for _, w := range op.waiters {
		w(nil, "", werr)
	}
	notifyChatWaiters(&op.chatWaiters, nil, werr)
}

func (h *Hub) finishFailedOpening(op *openingConv, cwdProblem error, err error) {
	wrapped := locales.Wrap(err, locales.HubOpenFailed)
	h.dropDeadConn(op.backend, op.conn)
	for _, w := range op.waiters {
		w(nil, "", wrapped)
	}
	notifyChatWaiters(&op.chatWaiters, nil, wrapped)
	if op.chat == nil || h.chat != op.chat {
		h.closeIdleConnsIfAway()
		return
	}
	if op.keyOnly && isConversationGone(err) {
		h.chat = nil
		h.openConv(openRequest{
			foreground:  true,
			backend:     op.backend,
			session:     op.session,
			checkCwd:    true,
			reuseConvID: op.convID,
			keepChat:    true,
		})
		return
	}
	op.chat.Opening = false
	op.chat.Problem = wrapped
	op.chat.CwdProblem = cwdProblem
	h.closeIdleConnsIfAway()
}

func isConversationGone(err error) bool {
	var coded interface{ Code() string }
	return errors.As(err, &coded) && coded.Code() == "conversation_gone"
}

// leaveChat 离开聊天窗格里当前的对话：启用后台追踪且对话还在进行时移到后台，保留对象与编号；否则关掉。
func (h *Hub) leaveChat() {
	ch := h.chat
	if ch == nil {
		return
	}
	if h.trackRunning && ch.Conv != nil && isConvActive(ch.Conv) {
		h.chat = nil
		h.parkChat(ch)
		return
	}
	h.CloseChat()
}

func (h *Hub) parkChat(ch *Chat) {
	conv := ch.Conv
	st := conv.State()
	convID := h.ConvID(ch.Backend, conv)
	sess := ch.Session
	sess.Backend = ch.Backend
	sess.ID = cmp.Or(st.Session, conv.Session(), sess.ID)
	sess.Cwd = cmp.Or(st.Cwd, sess.Cwd)
	sess.Title = cmp.Or(st.Title, sess.Title)
	sess.Harness = sessionproto.NormalizeHarness(cmp.Or(st.Harness, sess.Harness))
	_, u := h.metaSnapshot(ch.Backend, conv)
	h.bg[convID] = &BackgroundSession{
		ConvID:     convID,
		Backend:    ch.Backend,
		Session:    sess,
		Conv:       conv,
		Unattended: u,
	}
}

// hasUnnamedPending 报告设备 backend 上是否存在尚不知道会话号的进行中或打开中对话：
// 此时核心推来带会话号的 conv.activity 可能指的就是它，必须暂缓按忙闲打开，避免重复开第二份。
func (h *Hub) hasUnnamedPending(backend string) bool {
	if c := h.chat; c != nil && c.Backend == backend && c.Conv != nil && c.Conv.Session() == "" && isConvActive(c.Conv) {
		return true
	}
	for _, bg := range h.bg {
		if bg.Backend == backend && bg.Conv != nil && bg.Conv.Session() == "" && isConvActive(bg.Conv) {
			return true
		}
	}
	for _, op := range h.opening {
		if !op.abandoned && op.backend == backend && op.sessionID() == "" {
			return true
		}
	}
	return false
}

// retryPendingActivity 在无会话号对话拿到会话号、停止活跃或结束打开后，按最近一份忙闲补查是否有其他进行中会话需要接回。
func (h *Hub) retryPendingActivity(backend string) {
	if !h.trackRunning || len(h.activity[backend]) == 0 || h.hasUnnamedPending(backend) {
		return
	}
	h.openRunningFromActivity(backend, h.activity[backend])
}

// abandonConnOpenings 在连接 c 关闭时作废其上的在途打开，防止新连接上的重开误命中旧连接的在途请求。
func (h *Hub) abandonConnOpenings(c *chatConn) {
	h.opening = slices.DeleteFunc(h.opening, func(op *openingConv) bool {
		if op.conn != c {
			return false
		}
		op.abandoned = true
		return true
	})
}

// detachChatOpening 在聊天窗格被显式关闭时摘除对应的在途打开（没有后台等待方时直接作废），并立即唤醒前台等待方。
func (h *Hub) detachChatOpening(ch *Chat) {
	h.opening = slices.DeleteFunc(h.opening, func(op *openingConv) bool {
		if op.chat != ch {
			return false
		}
		op.chat = nil
		notifyChatWaiters(&op.chatWaiters, nil, locales.Err(locales.MobileChatNotOpen))
		if op.bg {
			return false
		}
		op.abandoned = true
		return true
	})
}

// cancelBackgroundOpening 在后台离开请求命中在途打开时取消其后台需求。
func (h *Hub) cancelBackgroundOpening(convID string) {
	if convID == "" {
		return
	}
	h.opening = slices.DeleteFunc(h.opening, func(op *openingConv) bool {
		if op.convID != convID {
			return false
		}
		op.bg = false
		if op.chat != nil {
			return false
		}
		op.abandoned = true
		return true
	})
	h.closeIdleConnsIfAway()
}

// cancelBackgroundOpeningsForBackend 清理设备 id 上全部在途后台打开。
func (h *Hub) cancelBackgroundOpeningsForBackend(id string) {
	h.opening = slices.DeleteFunc(h.opening, func(op *openingConv) bool {
		if op.backend != id {
			return false
		}
		op.bg = false
		if op.chat != nil {
			return false
		}
		op.abandoned = true
		return true
	})
	h.closeIdleConnsIfAway()
}

// reopen 在新的连接上重新打开聊天窗格的对话 c（改连法、重开「连接」开关）：
// 沿用原来的编号，还没有会话号的按核心 key 接回。
func (h *Hub) reopen(c *Chat) {
	s := c.Session
	if c.Conv != nil {
		if ch := c.Conv.State().Harness; ch != "" {
			s.Harness = sessionproto.NormalizeHarness(ch)
		}
	}
	if s.ID == "" || s.Harness != "" {
		s.Harness = sessionproto.NormalizeHarness(s.Harness)
	}
	convID := c.convID
	key := c.key
	var u *Unattended
	if c.Conv != nil {
		if sid := c.Conv.Session(); sid != "" {
			s.ID = sid
		}
		key = cmp.Or(c.Conv.Key(), key)
		prevID, prevU := h.unbindConv(c.Conv)
		convID = cmp.Or(prevID, convID)
		u = prevU
	}
	h.chat = nil // 原来的连接已经关了，不再发 conv.close
	if s.ID != "" {
		key = ""
	}
	h.openConv(openRequest{
		foreground:  true,
		backend:     c.Backend,
		session:     s,
		key:         key,
		checkCwd:    s.ID == "" && key == "",
		reuseConvID: convID,
		unattended:  u,
		keepChat:    true,
	})
}

// reopenBackground 在新的连接上重新打开后台对话 bg，沿用原来的编号。
func (h *Hub) reopenBackground(bg *BackgroundSession) {
	s := bg.Session
	convID := bg.ConvID
	var key string
	u := cloneUnattended(bg.Unattended)
	if bg.Conv != nil {
		if sid := bg.Conv.Session(); sid != "" {
			s.ID = sid
		}
		key = bg.Conv.Key()
		prevID, prevU := h.unbindConv(bg.Conv)
		convID = cmp.Or(prevID, convID)
		if prevU != nil {
			u = prevU
		}
	}
	delete(h.bg, bg.ConvID)
	if s.ID != "" {
		key = ""
	}
	h.openConv(openRequest{
		foreground:  false,
		backend:     bg.Backend,
		session:     s,
		key:         key,
		keyOnly:     s.ID == "" && key != "",
		reuseConvID: convID,
		unattended:  u,
	})
}

// WaitChatReady 等当前聊天窗格里的对话打开成或分支完成：已有 Conv 时立即交回；
// 正在打开或分支时挂进在途请求，完成或失败后在主线程回调；未打开或已失败时立即报错。主线程上调用。
func (h *Hub) WaitChatReady(done func(conv *chat.Conversation, err error)) {
	if done == nil {
		return
	}
	c := h.chat
	if c == nil {
		done(nil, locales.Err(locales.MobileChatNotOpen))
		return
	}
	if c.Conv != nil {
		done(c.Conv, nil)
		return
	}
	if c.Opening {
		if op := h.findOpeningForChat(c); op != nil {
			op.chatWaiters = append(op.chatWaiters, done)
			return
		}
		if fk := h.findForkingForChat(c); fk != nil {
			fk.waiters = append(fk.waiters, done)
			return
		}
	}
	if c.Problem != nil {
		done(nil, c.Problem)
		return
	}
	done(nil, locales.Err(locales.MobileChatNotOpen))
}

// reopenBackend 在设备 id 更换连接后，在新连接上重开该设备当前的聊天窗格对话与后台对话，编号保持不变。
func (h *Hub) reopenBackend(id string) {
	if c := h.chat; c != nil && c.Backend == id {
		h.reopen(c)
	}
	var bgs []*BackgroundSession
	for _, bg := range h.bg {
		if bg.Backend == id {
			bgs = append(bgs, bg)
		}
	}
	for _, bg := range bgs {
		h.reopenBackground(bg)
	}
}
