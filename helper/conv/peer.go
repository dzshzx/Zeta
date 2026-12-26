package conv

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// MaxPeerAutoHops 是无人工介入时允许的连续跨对话自动触发上限，超出后挂起由用户确认，防止互发死循环。
const MaxPeerAutoHops = 8

const peerAckTimeout = 2 * time.Second

var errPeerDeliveryUnverified = errors.New("delivery unconfirmed before link closed")

type peerAckOutcome struct {
	status string
	detail string
	err    error
}

type coreHeldPeer struct {
	from            sessionproto.PeerMeta
	idempotencyKey  string
	fromAutoApprove bool
	fromHop         int
	cause           string
	text            string
	busyMode        sessionproto.BusySendMode
	expiresAt       int64
}

type peerIdleWatch struct {
	msgID         string
	targetSession string
	targetHarness string
	targetTitle   string
	senderSession string
	senderHarness string
	senderName    string
	sawActive     bool
}

// PeerConvSummary 是供核心跨对话路由使用的单条活跃对话快照。
type PeerConvSummary struct {
	SessionID   string
	Harness     string
	Title       string
	Cwd         string
	State       string
	Summary     string
	AutoApprove bool
	Blocked     bool
	Delegated   bool
	HopCount    int
	DeniedAll   bool
	Denied      map[string]bool
}

// IsPeerDenied 报告本回合 conv.send 的 rules 是否禁止调用指定的跨对话工具短名。
func (s PeerConvSummary) IsPeerDenied(tool string) bool {
	if s.DeniedAll {
		return true
	}
	return s.Denied[tool]
}

// PeerDeliveryRequest 描述一次由 Zeta 核心发往目标对话的对等投递。
type PeerDeliveryRequest struct {
	From            sessionproto.PeerMeta
	IdempotencyKey  string
	NotifyWhenIdle  bool
	ExpiresAt       int64
	FromAutoApprove bool
	FromHop         int
	Text            string
	BusyMode        sessionproto.BusySendMode
}

// PeerDeliveryResult 描述一次跨对话投递的结果。
type PeerDeliveryResult struct {
	Status              string `json:"status"`
	MsgID               string `json:"msg_id,omitempty"`
	SessionID           string `json:"session_id,omitempty"`
	Harness             string `json:"harness,omitempty"`
	Title               string `json:"title,omitempty"`
	HoldID              string `json:"hold_id,omitempty"`
	Detail              string `json:"detail,omitempty"`
	Deduplicated        bool   `json:"deduplicated,omitempty"`
	IdleWatchRegistered bool   `json:"idle_watch_registered,omitempty"`
}

// sendPeerDeliveryConfig 在进程启动/接回或 /clear 后恢复台账中本会话持久化的「始终放行」标记。
func (c *Conversation) sendPeerDeliveryConfig(_ *process) {
	rec, hasAlways := c.deps.Store.PeerLedger.AlwaysDeliver(c.session)
	if hasAlways && rec.CoreAlways {
		c.allowPeerAlways = true
	}
}

func (c *Conversation) clearPeerAlwaysOnReset() {
	c.allowPeerAlways = false
	if err := c.deps.Store.PeerLedger.ClearAlwaysDeliver(c.session); err != nil {
		c.surfaceLedgerError(err)
	}
}

func (c *Conversation) surfaceLedgerError(err error) {
	if err == nil {
		return
	}
	c.r.AddNoticeMsg(locales.M("noticeActionFailed", "action", locales.M("noticePeerDeliverFailed"), "detail", locales.ErrArg(err)), true)
	c.changed()
}

func (c *Conversation) answerPeerHold(p *prompt.Prompt, reply prompt.Reply) error {
	if reply.Kind != prompt.ReplyAllow && reply.Kind != prompt.ReplyAllowAlways && reply.Kind != prompt.ReplyDeny {
		return errors.New("跨对话消息确认只支持放行、始终放行或丢弃")
	}
	if reply.Kind != prompt.ReplyDeny && !p.PeerCanDeliver {
		return locales.Err("errPeerDeliverForbidden")
	}
	if h, ok := c.coreHeldPeers[p.RequestID]; ok {
		return c.answerCorePeerHold(p, h, reply)
	}
	return errNoPrompt
}

func (c *Conversation) hasOtherPrompts(exceptRequestID string) bool {
	for _, p := range c.prompts {
		if p.RequestID != exceptRequestID {
			return true
		}
	}
	return false
}

func (c *Conversation) answerCorePeerHold(p *prompt.Prompt, h *coreHeldPeer, reply prompt.Reply) error {
	if reply.Kind == prompt.ReplyDeny {
		if h.from.MsgID != "" {
			if err := c.deps.Store.PeerLedger.UpdateStatus(h.from.MsgID, PeerStatusRejected, "denied_by_user"); err != nil {
				c.surfaceLedgerError(err)
			}
		}
		delete(c.coreHeldPeers, p.RequestID)
		c.dropPrompt(p.RequestID)
		return nil
	}
	if c.blocked {
		return errBlocked
	}
	// 仅在「本对话始终放行」时重置跳数基线；「允许这一次」保留跳数，防止单次放行意外重启完整 8 跳自动额度
	hop := min(h.fromHop+1, MaxPeerAutoHops)
	if h.cause == "loop-guard" {
		hop = MaxPeerAutoHops
	}
	if reply.Kind == prompt.ReplyAllowAlways && p.PeerCanAlways {
		hop = 0
	}
	if c.hasOtherPrompts(p.RequestID) {
		if err := c.deps.Store.PeerLedger.RequeuePending(c.session, QueuedPeerMessage{
			MsgID:           h.from.MsgID,
			IdempotencyKey:  h.idempotencyKey,
			From:            h.from,
			FromAutoApprove: true,
			FromHop:         max(hop-1, 0),
			Text:            h.text,
			BusyMode:        h.busyMode,
			Status:          PeerStatusQueuedWaiting,
			ExpiresAt:       h.expiresAt,
		}); err != nil {
			return err
		}
	} else {
		if _, _, err := c.deliverPeerNow(PeerDeliveryRequest{
			From:            h.from,
			IdempotencyKey:  h.idempotencyKey,
			FromAutoApprove: true,
			FromHop:         max(hop-1, 0),
			ExpiresAt:       h.expiresAt,
			Text:            h.text,
			BusyMode:        h.busyMode,
		}, hop); err != nil {
			return err
		}
	}
	if reply.Kind == prompt.ReplyAllowAlways && p.PeerCanAlways {
		c.allowPeerAlways = true
		rec, _ := c.deps.Store.PeerLedger.AlwaysDeliver(c.session)
		rec.CoreAlways = true
		if err := c.deps.Store.PeerLedger.SetAlwaysDeliver(c.session, rec); err != nil {
			c.surfaceLedgerError(err)
		}
	}
	delete(c.coreHeldPeers, p.RequestID)
	c.dropPrompt(p.RequestID)
	return nil
}

// handleLivePeerText 在实时回放文本中识别 Zeta 核心注入的跨对话信封并同步台账投递态。
func (c *Conversation) handleLivePeerText(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	meta, _, ok := sessionproto.ParsePeerEnvelope(raw)
	if !ok || !meta.IsZeta {
		return false
	}
	entry, known := c.deps.Store.PeerLedger.Lookup(meta.MsgID)
	if known && peerEntryMatchesTarget(entry, c.session) {
		if entry.Status == PeerStatusSending || entry.Status == PeerStatusUnverified || entry.Status == PeerStatusQueued {
			_ = c.deps.Store.PeerLedger.UpdateStatus(meta.MsgID, PeerStatusDelivered, "")
		}
		return true
	}
	return false
}

func (c *Conversation) isAutoApproveMode() bool {
	if c.allow.process {
		return true
	}
	if v := c.allowAllView(); v != nil && v.On {
		return true
	}
	auto := c.tool().AutoApproves
	if auto == nil {
		auto = func(mode string, _ map[string]string, _ *bridgeproto.ConfigPermissionsMeta) bool {
			return harnessdef.IsAutoApproveMode(c.def(), mode)
		}
	}
	return c.modes.process != "" && auto(c.modes.process, c.configPermissions, c.configPermsMeta) || auto(c.modes.view().Shown, c.configPermissions, c.configPermsMeta)
}

func isPeerOutgoing(m *outgoing) bool {
	return m != nil && (m.peer.Name != "" || m.peer.Session != "")
}

func (c *Conversation) addUserItem(m *outgoing) *transcript.Item {
	if isPeerOutgoing(m) {
		return c.r.AddPeerUser(m.text, m.inlineImages(), m.files, m.uuid, m.peer)
	}
	return c.r.AddUser(m.text, m.inlineImages(), m.files, m.uuid)
}

func (c *Conversation) markPeerRejected(m *outgoing, detail string) {
	if !isPeerOutgoing(m) {
		return
	}
	m.peerCancelled = true
	msgID := cmp.Or(m.peer.MsgID, m.uuid)
	if err := c.deps.Store.PeerLedger.UpdateStatus(msgID, PeerStatusRejected, detail); err != nil {
		c.surfaceLedgerError(err)
	}
	if m.peerAck != nil {
		select {
		case m.peerAck <- peerAckOutcome{status: PeerStatusRejected, detail: detail}:
		default:
		}
	}
}

func (c *Conversation) recallOrDropPeer(m *outgoing, rejectDetail string) {
	if isPeerOutgoing(m) {
		c.markPeerRejected(m, rejectDetail)
		return
	}
	c.recalled = merge(c.recalled, m)
}

func (c *Conversation) recallOrRequeueOutgoing(m *outgoing) {
	if !isPeerOutgoing(m) {
		c.recalled = merge(c.recalled, m)
		return
	}
	if c.session == "" {
		return
	}
	msgID := cmp.Or(m.peer.MsgID, m.uuid)
	meta := m.peer
	meta.MsgID = msgID
	meta.IsZeta = true
	if err := c.deps.Store.PeerLedger.RequeuePending(c.session, QueuedPeerMessage{
		MsgID:           msgID,
		IdempotencyKey:  m.peerIdemKey,
		From:            meta,
		FromAutoApprove: m.peerFromAutoApprove,
		FromHop:         m.peerFromHop,
		Text:            m.text,
		BusyMode:        m.waitMode,
		Status:          PeerStatusQueuedForOpen,
		ExpiresAt:       m.peerExpiresAt,
	}); err != nil {
		c.surfaceLedgerError(err)
	}
}

// persistPeerStateOnHandover 在核心热交班（Manager.Release）前把内存中的核心扣留与尚未发送的跨对话排队项写回台账。
func (c *Conversation) persistPeerStateOnHandover() {
	if c.session != "" {
		for _, m := range c.queued {
			if isPeerOutgoing(m) && m.phase == held && !m.everHanded {
				c.recallOrRequeueOutgoing(m)
			}
		}
	}
	c.requeueHeldPeersOnExit()
}

// requeueHeldPeersOnExit 在进程退出清空 c.prompts 前把核心待审批消息回写台账，防止丢失与泄漏。
func (c *Conversation) requeueHeldPeersOnExit() {
	if len(c.coreHeldPeers) == 0 {
		return
	}
	if c.session != "" {
		for _, p := range c.prompts {
			if p.Kind != prompt.KindPeerHold {
				continue
			}
			h, ok := c.coreHeldPeers[p.RequestID]
			if !ok {
				continue
			}
			msgID := cmp.Or(h.from.MsgID, newUUID())
			meta := h.from
			meta.MsgID = msgID
			meta.IsZeta = true
			if err := c.deps.Store.PeerLedger.RequeuePending(c.session, QueuedPeerMessage{
				MsgID:           msgID,
				IdempotencyKey:  h.idempotencyKey,
				From:            meta,
				FromAutoApprove: h.fromAutoApprove,
				FromHop:         h.fromHop,
				Text:            h.text,
				BusyMode:        h.busyMode,
				Status:          PeerStatusQueuedForOpen,
				ExpiresAt:       h.expiresAt,
			}); err != nil {
				c.surfaceLedgerError(err)
			}
		}
	}
	clear(c.coreHeldPeers)
}

func (c *Conversation) recordZetaPeer(from sessionproto.PeerMeta, idemKey string, hop int, status, detail string) error {
	if from.MsgID == "" {
		return nil
	}
	return c.deps.Store.PeerLedger.Record(PeerLedgerEntry{
		MsgID:          from.MsgID,
		IdempotencyKey: idemKey,
		ReplyTo:        from.ReplyTo,
		FromSession:    from.Session,
		FromHarness:    from.Harness,
		FromName:       from.Name,
		ToSession:      c.session,
		Hop:            hop,
		Status:         status,
		Detail:         detail,
		UpdatedAt:      c.deps.now(),
	})
}

// ParsePeerBusyMode 校验并规整跨对话投递的 busy_mode：
// 空值默认走 after_step，仅显式允许 after_step / after_turn；其余值（含 interrupt / steer / 拼写错误）一律拒绝。
func ParsePeerBusyMode(raw string) (sessionproto.BusySendMode, error) {
	switch strings.TrimSpace(raw) {
	case "", string(sessionproto.BusySendAfterStep):
		return sessionproto.BusySendAfterStep, nil
	case string(sessionproto.BusySendAfterTurn):
		return sessionproto.BusySendAfterTurn, nil
	default:
		return "", fmt.Errorf("unsupported busy_mode %q (only after_step and after_turn are supported)", strings.TrimSpace(raw))
	}
}

func normalizePeerRequest(targetSession string, req PeerDeliveryRequest) (PeerDeliveryRequest, string, error) {
	body := strings.TrimSpace(req.Text)
	if body == "" {
		return PeerDeliveryRequest{}, "", errors.New("消息内容不能为空")
	}
	if req.From.Session != "" && targetSession != "" && req.From.Session == targetSession {
		return PeerDeliveryRequest{}, "", errors.New("不能向当前对话自身发送跨对话消息")
	}
	busyMode, err := ParsePeerBusyMode(string(req.BusyMode))
	if err != nil {
		return PeerDeliveryRequest{}, "", err
	}
	req.BusyMode = busyMode
	if req.From.MsgID == "" {
		req.From.MsgID = newUUID()
	}
	req.From.IsZeta = true
	return req, body, nil
}

func buildQueuedPeerMessage(req PeerDeliveryRequest, body, status string, createdAt int64) QueuedPeerMessage {
	return QueuedPeerMessage{
		MsgID:           req.From.MsgID,
		IdempotencyKey:  req.IdempotencyKey,
		From:            req.From,
		FromAutoApprove: req.FromAutoApprove,
		FromHop:         req.FromHop,
		Text:            body,
		BusyMode:        req.BusyMode,
		Status:          status,
		CreatedAt:       createdAt,
		ExpiresAt:       req.ExpiresAt,
	}
}

func (c *Conversation) receivePeerMessage(req PeerDeliveryRequest, allowStart bool) (PeerDeliveryResult, chan peerAckOutcome, error) {
	req, body, err := normalizePeerRequest(c.session, req)
	if err != nil {
		return PeerDeliveryResult{}, nil, err
	}
	if req.IdempotencyKey != "" && !allowStart {
		if existing, ok := c.deps.Store.PeerLedger.LookupByIdempotency(req.From.Session, c.session, req.IdempotencyKey); ok {
			return PeerDeliveryResult{
				Status:       existing.Status,
				MsgID:        existing.MsgID,
				SessionID:    c.session,
				Harness:      c.harness,
				Title:        c.displayTitle(),
				Detail:       existing.Detail,
				Deduplicated: true,
			}, nil, nil
		}
	}
	if c.blocked {
		return blockedPeerResult(c.session, c.harness, c.displayTitle()), nil, nil
	}
	// 无客户端持有或历史仍在载入时不由核心自行拉起进程，写入台账等待打开后投递；用户已打开且历史已载完时直接起进程投递
	canStart := allowStart || (len(c.holders) > 0 && !c.loadingHistory)
	if c.proc == nil && !canStart {
		entry, dedup, err := c.deps.Store.PeerLedger.EnqueuePending(c.session, buildQueuedPeerMessage(req, body, PeerStatusQueuedForOpen, c.deps.now()))
		if err != nil {
			return PeerDeliveryResult{}, nil, fmt.Errorf("failed to persist pending delivery queue: %w", err)
		}
		res := queuedForOpenResult(c.session, c.harness, c.displayTitle(), entry.MsgID)
		res.Deduplicated = dedup
		return res, nil, nil
	}
	nextHop := req.FromHop + 1
	if nextHop > MaxPeerAutoHops {
		if err := c.recordZetaPeer(req.From, req.IdempotencyKey, nextHop, PeerStatusHeld, "loop-guard"); err != nil {
			return PeerDeliveryResult{}, nil, fmt.Errorf("failed to persist delivery ledger: %w", err)
		}
		return c.holdCorePeer(req.From, req.IdempotencyKey, req.FromAutoApprove, req.FromHop, body, req.BusyMode, req.ExpiresAt, "loop-guard", false), nil, nil
	}
	if !req.FromAutoApprove && c.isAutoApproveMode() && !c.allowPeerAlways {
		if err := c.recordZetaPeer(req.From, req.IdempotencyKey, nextHop, PeerStatusHeld, "permission-mismatch"); err != nil {
			return PeerDeliveryResult{}, nil, fmt.Errorf("failed to persist delivery ledger: %w", err)
		}
		return c.holdCorePeer(req.From, req.IdempotencyKey, req.FromAutoApprove, req.FromHop, body, req.BusyMode, req.ExpiresAt, "permission-mismatch", true), nil, nil
	}
	// waiting 态禁自动注入守卫（与 c.blocked 并列）：目标对话正挂着待用户确认的弹窗时，禁止抢占注入，
	// 暂存持久化队列，待确认清零后由 drainQueuedPeers 按两阶段 Peek→Deliver→Ack 补投。
	if len(c.prompts) > 0 {
		entry, dedup, err := c.deps.Store.PeerLedger.EnqueuePending(c.session, buildQueuedPeerMessage(req, body, PeerStatusQueuedWaiting, c.deps.now()))
		if err != nil {
			return PeerDeliveryResult{}, nil, fmt.Errorf("failed to persist waiting delivery queue: %w", err)
		}
		return PeerDeliveryResult{
			Status:       PeerStatusQueuedWaiting,
			MsgID:        entry.MsgID,
			SessionID:    c.session,
			Harness:      c.harness,
			Title:        c.displayTitle(),
			Detail:       "target conversation is waiting for user confirmation",
			Deduplicated: dedup,
		}, nil, nil
	}
	req.Text = body
	return c.deliverPeerNow(req, nextHop)
}

func blockedPeerResult(sessionID, harness, title string) PeerDeliveryResult {
	return PeerDeliveryResult{
		Status:    PeerStatusBlockedElsewhere,
		SessionID: sessionID,
		Harness:   harness,
		Title:     title,
		Detail:    errBlocked.Error(),
	}
}

func queuedForOpenResult(sessionID, harness, title, msgID string) PeerDeliveryResult {
	return PeerDeliveryResult{
		Status:    PeerStatusQueuedForOpen,
		MsgID:     msgID,
		SessionID: sessionID,
		Harness:   harness,
		Title:     title,
	}
}

func (c *Conversation) holdCorePeer(
	from sessionproto.PeerMeta,
	idemKey string,
	fromAutoApprove bool,
	fromHop int,
	body string,
	busyMode sessionproto.BusySendMode,
	expiresAt int64,
	cause string,
	canAlways bool,
) PeerDeliveryResult {
	holdID := newUUID()
	reqID := "zpeer:" + holdID
	if c.coreHeldPeers == nil {
		c.coreHeldPeers = map[string]*coreHeldPeer{}
	}
	c.coreHeldPeers[reqID] = &coreHeldPeer{
		from:            from,
		idempotencyKey:  idemKey,
		fromAutoApprove: fromAutoApprove,
		fromHop:         fromHop,
		cause:           cause,
		text:            body,
		busyMode:        busyMode,
		expiresAt:       expiresAt,
	}
	preview, truncated := truncatePeerPreview(body, 600)
	p := prompt.NewPeerHold(prompt.PeerHoldParams{
		RequestID:  reqID,
		From:       cmp.Or(from.Name, sessionproto.ShortConversationID(from.Session)),
		Session:    from.Session,
		Harness:    from.Harness,
		Cause:      cause,
		Preview:    preview,
		Truncated:  truncated,
		CanDeliver: true,
		CanAlways:  canAlways,
	})
	c.enqueuePrompt(p)
	return PeerDeliveryResult{
		Status:    PeerStatusHeld,
		MsgID:     from.MsgID,
		SessionID: c.session,
		Harness:   c.harness,
		Title:     c.displayTitle(),
		HoldID:    holdID,
		Detail:    cause,
	}
}

func truncatePeerPreview(text string, limit int) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) <= limit {
		return trimmed, false
	}
	count := 0
	for i := range trimmed {
		if count == limit {
			return trimmed[:i], true
		}
		count++
	}
	return trimmed, false
}

func (c *Conversation) deliverPeerNow(req PeerDeliveryRequest, hop int) (PeerDeliveryResult, chan peerAckOutcome, error) {
	// 通过 authorize("", false, nil) 复用或拉起进程，确保清理上一轮后台任务可能残留的 rules 与权限覆盖
	p := c.authorize("", false, nil)
	if p == nil {
		return PeerDeliveryResult{}, nil, locales.Err("errPeerStartFailed")
	}
	wasBusy := c.busy
	c.peerHopCount = hop
	willHand := !wasBusy || (req.BusyMode == sessionproto.BusySendAfterStep && !c.forkPending() && !c.interruptRequested && c.steeringUUID == "" && !c.hasHeldQueued())
	initialStatus := PeerStatusQueued
	var ackCh chan peerAckOutcome
	if willHand {
		initialStatus = PeerStatusSending
		ackCh = make(chan peerAckOutcome, 1)
	}
	if err := c.recordZetaPeer(req.From, req.IdempotencyKey, hop, initialStatus, ""); err != nil {
		return PeerDeliveryResult{}, nil, fmt.Errorf("failed to persist delivery ledger: %w", err)
	}
	out := c.stagePeer(req, ackCh)
	c.deliverStaged(p, out, !wasBusy)
	// 若 immediate 或 after_step 立即发送并立刻同步报错（例如连接已关闭），无需等通道
	if ackCh != nil {
		select {
		case res := <-ackCh:
			if res.err != nil {
				return PeerDeliveryResult{
					Status:    res.status,
					MsgID:     req.From.MsgID,
					SessionID: c.session,
					Harness:   c.harness,
					Title:     c.displayTitle(),
					Detail:    res.err.Error(),
				}, nil, res.err
			}
			return PeerDeliveryResult{
				Status:    res.status,
				MsgID:     req.From.MsgID,
				SessionID: c.session,
				Harness:   c.harness,
				Title:     c.displayTitle(),
				Detail:    res.detail,
			}, nil, nil
		default:
		}
	}
	if out.phase != handed {
		ackCh = nil
	}
	return PeerDeliveryResult{
		Status:    initialStatus,
		MsgID:     req.From.MsgID,
		SessionID: c.session,
		Harness:   c.harness,
		Title:     c.displayTitle(),
	}, ackCh, nil
}

func (c *Conversation) transmitPeer(p *process, m *outgoing) {
	msgID := cmp.Or(m.peer.MsgID, m.uuid)
	finish := func(status, detail string, outErr error) {
		if m.peerCancelled {
			return
		}
		if perr := c.deps.Store.PeerLedger.UpdateStatus(msgID, status, detail); perr != nil {
			c.surfaceLedgerError(perr)
		}
		if m.peerAck != nil {
			select {
			case m.peerAck <- peerAckOutcome{status: status, detail: detail, err: outErr}:
			default:
			}
		}
	}
	err := p.sendTracked(m.line(c.harness), func(ackErr error) {
		switch {
		case ackErr == nil:
			finish(PeerStatusDelivered, "", nil)
		case errors.Is(ackErr, errPeerDeliveryUnverified):
			finish(PeerStatusUnverified, ackErr.Error(), nil)
		default:
			finish(PeerStatusFailed, ackErr.Error(), ackErr)
		}
	})
	if err != nil {
		finish(PeerStatusFailed, err.Error(), err)
	}
}

func (c *Conversation) stagePeer(req PeerDeliveryRequest, ackCh chan peerAckOutcome) *outgoing {
	meta := req.From
	if meta.Name == "" {
		meta.Name = cmp.Or(sessionproto.ShortConversationID(meta.Session), locales.M("peerOtherSession").String())
	}
	return c.stageOutgoing(&outgoing{
		uuid:                newUUID(),
		text:                req.Text,
		wireText:            sessionproto.FormatPeerEnvelope(meta, req.Text),
		peer:                meta,
		peerIdemKey:         req.IdempotencyKey,
		peerFromAutoApprove: req.FromAutoApprove,
		peerFromHop:         req.FromHop,
		peerExpiresAt:       req.ExpiresAt,
		peerAck:             ackCh,
		waitMode:            req.BusyMode,
	})
}

func (c *Conversation) scheduleDrainQueuedPeers() {
	if c.session == "" || c.deps.Store.PeerLedger == nil {
		return
	}
	if len(c.deps.Store.PeerLedger.PeekPending(c.session)) == 0 {
		return
	}
	c.do(func() {
		c.drainQueuedPeers()
		c.flush()
	})
}

func peerInFlightKey(sessionID, msgID string) string {
	return sessionID + "\x00" + msgID
}

func (c *Conversation) drainQueuedPeers() {
	if c.blocked || c.loadingHistory || c.session == "" || len(c.holders) == 0 || len(c.prompts) > 0 {
		return
	}
	if rec, ok := c.deps.Store.PeerLedger.AlwaysDeliver(c.session); ok && rec.CoreAlways {
		c.allowPeerAlways = true
	}
	now := c.deps.now()
	queued := c.deps.Store.PeerLedger.PeekPending(c.session)
	for _, q := range queued {
		inFlightKey := peerInFlightKey(c.session, q.MsgID)
		if q.MsgID != "" && c.inFlightPeers[inFlightKey] {
			continue
		}
		if q.ExpiresAt > 0 && now > q.ExpiresAt {
			if err := c.deps.Store.PeerLedger.UpdateStatus(q.MsgID, PeerStatusExpired, "expired_in_queue"); err != nil {
				c.surfaceLedgerError(err)
			}
			if err := c.deps.Store.PeerLedger.AckPending(c.session, q.MsgID); err != nil {
				c.surfaceLedgerError(err)
			}
			continue
		}
		res, ackCh, err := c.receivePeerMessage(PeerDeliveryRequest{
			From:            q.From,
			IdempotencyKey:  q.IdempotencyKey,
			FromAutoApprove: q.FromAutoApprove,
			FromHop:         q.FromHop,
			Text:            q.Text,
			BusyMode:        q.BusyMode,
			ExpiresAt:       q.ExpiresAt,
		}, true)
		if err != nil || res.Status == PeerStatusBlockedElsewhere || res.Status == PeerStatusQueuedWaiting {
			if err != nil {
				c.surfaceLedgerError(err)
			}
			return
		}
		if ackCh != nil {
			// 异步写入子进程：仅在收到 InputAck（或明确进入 unverified 防双发）后再从队列 Ack；若写失败则保留队列项
			sid, msgID, ledger := c.session, q.MsgID, c.deps.Store.PeerLedger
			if msgID != "" {
				if c.inFlightPeers == nil {
					c.inFlightPeers = map[string]bool{}
				}
				c.inFlightPeers[inFlightKey] = true
			}
			c.bg.Add(1)
			go func() {
				defer c.bg.Done()
				if msgID != "" {
					defer c.do(func() {
						delete(c.inFlightPeers, inFlightKey)
					})
				}
				select {
				case out := <-ackCh:
					if out.err != nil {
						return
					}
					_ = ledger.AckPending(sid, msgID)
				case <-c.quit:
					select {
					case out := <-ackCh:
						if out.err == nil {
							_ = ledger.AckPending(sid, msgID)
						}
					default:
					}
				case <-time.After(peerAckTimeout):
					_ = ledger.UpdateStatus(msgID, PeerStatusUnverified, "timed out waiting for stdin confirmation")
					_ = ledger.AckPending(sid, msgID)
				}
			}()
		} else {
			if err := c.deps.Store.PeerLedger.AckPending(c.session, q.MsgID); err != nil {
				c.surfaceLedgerError(err)
			}
		}
		// 若刚刚触发了扣留（len(c.prompts) > 0），后续队列项等待用户处理完再补投，不抢占
		if len(c.prompts) > 0 {
			return
		}
	}
}

func (c *Conversation) peerWorkingSummaryLocked() string {
	s := cmp.Or(strings.TrimSpace(c.turnPreview), strings.TrimSpace(c.preview))
	if s == "" {
		return ""
	}
	out, _ := truncatePeerPreview(s, sessionproto.MaxTurnPreviewRunes)
	return out
}

func (c *Conversation) peerSummaryLocked() PeerConvSummary {
	return PeerConvSummary{
		SessionID:   c.session,
		Harness:     c.harness,
		Title:       c.displayTitle(),
		Cwd:         c.cwd,
		State:       c.activity().State,
		Summary:     c.peerWorkingSummaryLocked(),
		AutoApprove: c.isAutoApproveMode(),
		Blocked:     c.blocked,
		Delegated:   c.delegatedTaskID != "",
		HopCount:    c.peerHopCount,
		DeniedAll:   c.deniedAllPeer,
		Denied:      maps.Clone(c.deniedPeer),
	}
}

// PeerSenderByHostKey 按托管进程 host_key 查找发信对话的摘要（供 zeta-peers 反查调用方身份）。
func (m *Manager) PeerSenderByHostKey(hostKey string) (PeerConvSummary, bool) {
	if hostKey == "" {
		return PeerConvSummary{}, false
	}
	for _, c := range m.allConversations() {
		v, err := c.Call(func() (any, error) {
			if c.currentHostKey() != hostKey {
				return nil, nil
			}
			return c.peerSummaryLocked(), nil
		})
		if err == nil && v != nil {
			return v.(PeerConvSummary), true
		}
	}
	return PeerConvSummary{}, false
}

// PeerLookupActive 按会话号直接查核心内存中的活跃对话摘要（免遍历全部会话）。
func (m *Manager) PeerLookupActive(sessionID string) (PeerConvSummary, bool) {
	if sessionID == "" {
		return PeerConvSummary{}, false
	}
	m.mu.Lock()
	var c *Conversation
	if !m.isReleased() {
		c = m.bySession[sessionID]
	}
	m.mu.Unlock()
	if c == nil {
		return PeerConvSummary{}, false
	}
	v, err := c.Call(func() (any, error) {
		s := c.peerSummaryLocked()
		if s.Delegated {
			return nil, nil
		}
		return s, nil
	})
	if err == nil && v != nil {
		return v.(PeerConvSummary), true
	}
	return PeerConvSummary{}, false
}

// PeerSnapshots 返回当前核心内存里所有对话的摘要列表（自动过滤委派子会话，避免其泄漏进顶层主会话发现）。
func (m *Manager) PeerSnapshots() []PeerConvSummary {
	convs := m.allConversations()
	out := make([]PeerConvSummary, 0, len(convs))
	for _, c := range convs {
		v, err := c.Call(func() (any, error) {
			s := c.peerSummaryLocked()
			if s.Delegated {
				return nil, nil
			}
			return s, nil
		})
		if err == nil && v != nil {
			out = append(out, v.(PeerConvSummary))
		}
	}
	return out
}

const maxIdleWatches = 256

func (m *Manager) registerIdleWatch(w peerIdleWatch) bool {
	if w.targetSession == "" || w.senderSession == "" || w.targetSession == w.senderSession {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.isReleased() {
		return false
	}
	if m.idleWatches == nil {
		m.idleWatches = map[string][]peerIdleWatch{}
	}
	total := 0
	for _, list := range m.idleWatches {
		total += len(list)
	}
	for _, cur := range m.idleWatches[w.targetSession] {
		if cur.senderSession == w.senderSession && cur.msgID == w.msgID {
			return true
		}
	}
	if total >= maxIdleWatches {
		for k := range m.idleWatches {
			delete(m.idleWatches, k)
			break
		}
	}
	m.idleWatches[w.targetSession] = append(m.idleWatches[w.targetSession], w)
	return true
}

func (m *Manager) checkIdleWatchesLocked(session string, a Activity) []peerIdleWatch {
	if session == "" || len(m.idleWatches[session]) == 0 {
		return nil
	}
	isActive := a.State == "answering" || a.State == "waiting" || a.State == "background"
	isExited := a.State == ""
	isIdle := a.State == "idle"
	list := m.idleWatches[session]
	var keep, fire []peerIdleWatch
	for _, w := range list {
		if isActive {
			w.sawActive = true
			keep = append(keep, w)
			continue
		}
		if isExited || (isIdle && w.sawActive) {
			fire = append(fire, w)
			continue
		}
		keep = append(keep, w)
	}
	if len(keep) == 0 {
		delete(m.idleWatches, session)
	} else {
		m.idleWatches[session] = keep
	}
	return fire
}

func (m *Manager) fireIdleWatches(watches []peerIdleWatch) {
	if m.isReleased() {
		return
	}
	for _, w := range watches {
		w := w
		m.runBg(func() {
			if m.isReleased() {
				return
			}
			targetLabel := cmp.Or(w.targetTitle, sessionproto.ShortConversationID(w.targetSession), w.targetHarness)
			body := fmt.Sprintf("Conversation %s (%s) is now idle or exited (for msg_id %s). This idle notification only indicates idle/exit state and does NOT imply that any delegated task succeeded.", targetLabel, w.targetSession, w.msgID)
			_, _ = m.DeliverPeer(w.senderSession, w.senderHarness, w.senderName, PeerDeliveryRequest{
				From: sessionproto.PeerMeta{
					MsgID:   newUUID(),
					ReplyTo: w.msgID,
					Name:    targetLabel,
					Session: w.targetSession,
					Harness: w.targetHarness,
				},
				IdempotencyKey:  "idle-notify:" + w.msgID + ":" + w.senderSession,
				FromAutoApprove: false,
				FromHop:         0,
				Text:            body,
				BusyMode:        sessionproto.BusySendAfterTurn, // 低优先级空闲通知保留整轮后投递，避免并入发信方当前步骤
			})
		})
	}
}

func (m *Manager) registerIdleWatchForResult(sessionID, harness, title string, req PeerDeliveryRequest, res *PeerDeliveryResult) {
	if !req.NotifyWhenIdle || res.Deduplicated || res.Status == PeerStatusBlockedElsewhere || res.Status == PeerStatusFailed || res.Status == PeerStatusRejected {
		return
	}
	res.IdleWatchRegistered = m.registerIdleWatch(peerIdleWatch{
		msgID:         res.MsgID,
		targetSession: sessionID,
		targetHarness: cmp.Or(res.Harness, harness),
		targetTitle:   cmp.Or(res.Title, title),
		senderSession: req.From.Session,
		senderHarness: req.From.Harness,
		senderName:    req.From.Name,
		sawActive:     res.Status == PeerStatusDelivered || res.Status == PeerStatusQueued || res.Status == PeerStatusSending,
	})
}

// DeliverPeer 向指定本机会话投递一条跨对话消息；目标进程未运行且无客户端持有时不由核心自行拉起，改为写入台账排队等待用户打开后投递。
func (m *Manager) DeliverPeer(sessionID, harness, title string, req PeerDeliveryRequest) (PeerDeliveryResult, error) {
	return m.DeliverPeerContext(context.Background(), sessionID, harness, title, req)
}

// DeliverPeerContext 同 DeliverPeer，在等待投递回执期间额外响应 ctx 取消。
func (m *Manager) DeliverPeerContext(ctx context.Context, sessionID, harness, title string, req PeerDeliveryRequest) (PeerDeliveryResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return PeerDeliveryResult{}, err
	}
	if strings.TrimSpace(sessionID) == "" {
		return PeerDeliveryResult{}, errors.New("缺目标会话号")
	}
	req, body, err := normalizePeerRequest(sessionID, req)
	if err != nil {
		return PeerDeliveryResult{}, err
	}
	if req.IdempotencyKey != "" {
		if existing, ok := m.deps.Store.PeerLedger.LookupByIdempotency(req.From.Session, sessionID, req.IdempotencyKey); ok {
			return PeerDeliveryResult{
				Status:       existing.Status,
				MsgID:        existing.MsgID,
				SessionID:    sessionID,
				Harness:      harness,
				Title:        title,
				Detail:       existing.Detail,
				Deduplicated: true,
			}, nil
		}
	}
	if m.occupancy(sessionID).Status != nil {
		return blockedPeerResult(sessionID, harness, title), nil
	}
	m.mu.Lock()
	var c *Conversation
	if !m.isReleased() {
		c = m.bySession[sessionID]
	}
	m.mu.Unlock()
	if c != nil {
		type callRes struct {
			res   PeerDeliveryResult
			ackCh chan peerAckOutcome
			err   error
		}
		v, err := c.Call(func() (any, error) {
			res, ackCh, rerr := c.receivePeerMessage(req, false)
			return callRes{res: res, ackCh: ackCh, err: rerr}, nil
		})
		if err == nil {
			cr := v.(callRes)
			if cr.err != nil {
				return cr.res, cr.err
			}
			res := cr.res
			if cr.ackCh != nil {
				var out peerAckOutcome
				haveAck := false
				select {
				case out = <-cr.ackCh:
					haveAck = true
				case <-m.releaseCh:
					select {
					case out = <-cr.ackCh:
						haveAck = true
					default:
						res.Status = PeerStatusUnverified
						res.Detail = "core handover before stdin confirmation"
						return res, nil
					}
				case <-ctx.Done():
					select {
					case out = <-cr.ackCh:
						haveAck = true
					default:
						// 并发交班时 Release() 与 Drain() 同时就绪，优先按交班语义返回未确认结果。
						select {
						case <-m.releaseCh:
							res.Status = PeerStatusUnverified
							res.Detail = "core handover before stdin confirmation"
							return res, nil
						default:
						}
						res.Status = PeerStatusUnverified
						res.Detail = "caller canceled before stdin confirmation"
						if uerr := m.deps.Store.PeerLedger.UpdateStatus(res.MsgID, PeerStatusUnverified, res.Detail); uerr != nil {
							res.Detail += "; ledger update failed: " + uerr.Error()
						}
						return res, ctx.Err()
					}
				case <-time.After(peerAckTimeout):
					res.Status = PeerStatusUnverified
					res.Detail = "timed out waiting for stdin confirmation"
					if uerr := m.deps.Store.PeerLedger.UpdateStatus(res.MsgID, PeerStatusUnverified, res.Detail); uerr != nil {
						res.Detail += "; ledger update failed: " + uerr.Error()
					}
				}
				if haveAck {
					res.Status = out.status
					if out.detail != "" {
						res.Detail = out.detail
					}
					if out.err != nil {
						res.Detail = out.err.Error()
						return res, out.err
					}
				}
			}
			m.registerIdleWatchForResult(sessionID, harness, title, req, &res)
			return res, nil
		}
		if !errors.Is(err, errClosed) {
			return PeerDeliveryResult{}, err
		}
	}
	entry, dedup, err := m.deps.Store.PeerLedger.EnqueuePending(sessionID, buildQueuedPeerMessage(req, body, PeerStatusQueuedForOpen, m.deps.now()))
	if err != nil {
		return PeerDeliveryResult{}, fmt.Errorf("failed to persist pending delivery queue: %w", err)
	}
	res := queuedForOpenResult(sessionID, harness, title, entry.MsgID)
	res.Deduplicated = dedup
	m.registerIdleWatchForResult(sessionID, harness, title, req, &res)
	return res, nil
}
