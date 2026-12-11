package conv

import (
	"cmp"
	"errors"
	"maps"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// MaxPeerAutoHops 是无人工介入时允许的连续跨对话自动触发上限，超出后挂起由用户确认，防止互发死循环。
const MaxPeerAutoHops = 8

type peerHoldPreview struct {
	Text        string `json:"text"`
	TotalChars  int    `json:"total_chars"`
	OtherBlocks int    `json:"other_blocks"`
	IsWhole     bool   `json:"is_whole"`
}

type claudeHeldPeer struct {
	holdID       string
	messageUUID  string
	alwaysScope  string
	sessionClass string
	peerFrom     string
	peerSession  string
}

type coreHeldPeer struct {
	from     sessionproto.PeerMeta
	text     string
	busyMode sessionproto.BusySendMode
	hop      int
}

// PeerConvSummary 是供核心跨对话路由使用的单条活跃对话快照。
type PeerConvSummary struct {
	ConvKey     string
	HostKey     string
	SessionID   string
	Harness     string
	Title       string
	Cwd         string
	State       string
	AutoApprove bool
	Blocked     bool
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
	FromAutoApprove bool
	FromHop         int
	Text            string
	BusyMode        sessionproto.BusySendMode
}

// PeerDeliveryResult 描述一次跨对话投递的结果。
type PeerDeliveryResult struct {
	Status    string `json:"status"`
	SessionID string `json:"session_id,omitempty"`
	Harness   string `json:"harness,omitempty"`
	Title     string `json:"title,omitempty"`
	HoldID    string `json:"hold_id,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// sendPeerDeliveryConfig 在进程启动/接回或 /clear 后同步跨对话投递设置：
// 恢复台账中本会话持久化的「始终放行」标记，并向支持原生对等扣留的进程发送 set_peer_delivery。
func (c *Conversation) sendPeerDeliveryConfig(p *process) {
	rec, hasAlways := c.deps.Store.PeerLedger.AlwaysDeliver(c.session)
	if hasAlways && rec.CoreAlways {
		c.allowPeerAlways = true
	}
	if p == nil || !c.def().Caps().PeerDelivery {
		return
	}
	fields := []any{"shows_held_messages", true}
	if hasAlways && rec.Scope != "" && rec.SessionClass != "" && c.session != "" {
		fields = append(fields, "session", map[string]any{
			"session_id": c.session,
			"scope":      rec.Scope,
			"made_in":    rec.SessionClass,
		})
	}
	p.request(control("set_peer_delivery", fields...), func(controlResponse) {})
}

// clearPeerAlwaysOnReset 在 /clear 换会话号前清空旧会话号的始终放行状态与持久化台账。
func (c *Conversation) clearPeerAlwaysOnReset() {
	c.allowPeerAlways = false
	c.deps.Store.PeerLedger.ClearAlwaysDeliver(c.session)
}

func (c *Conversation) resolveClaudePeer(pid int, procStart, from, name string) (sessionID, displayName string) {
	if c.deps.Coord.ResolveClaudePeer != nil {
		sessionID, displayName = c.deps.Coord.ResolveClaudePeer(pid, procStart, from)
	}
	if displayName == "" {
		displayName = strings.TrimSpace(name)
	}
	if displayName == "" {
		displayName = strings.TrimSpace(from)
	}
	return sessionID, displayName
}

// handlePeerMessageHold 处理 Claude Code stream-json 推来的 system/peer_message_hold 帧。
func (c *Conversation) handlePeerMessageHold(e event) bool {
	if e.HoldID == "" {
		return false
	}
	reqID := "peer:" + e.HoldID
	if e.State == "held" {
		sessID, fromName := c.resolveClaudePeer(e.VerifiedPID, e.VerifiedProcStart, e.From, e.FromName)
		preview, truncated := "", false
		if e.Preview != nil {
			preview = e.Preview.Text
			truncated = !e.Preview.IsWhole || e.Preview.OtherBlocks > 0
		}
		if c.claudeHeldPeers == nil {
			c.claudeHeldPeers = map[string]claudeHeldPeer{}
		}
		c.claudeHeldPeers[reqID] = claudeHeldPeer{
			holdID:       e.HoldID,
			messageUUID:  e.MessageUUID,
			alwaysScope:  e.AlwaysScope,
			sessionClass: e.SessionClass,
			peerFrom:     fromName,
			peerSession:  sessID,
		}
		p := prompt.NewPeerHold(prompt.PeerHoldParams{
			RequestID:  reqID,
			From:       fromName,
			Session:    sessID,
			Harness:    sessionproto.HarnessClaude,
			Cause:      e.Cause,
			Preview:    preview,
			Truncated:  truncated,
			CanDeliver: e.CanDeliver,
			CanAlways:  e.AlwaysScope != "" && e.SessionClass != "",
		})
		c.enqueuePrompt(p)
		return false
	}
	held, existed := c.claudeHeldPeers[reqID]
	delete(c.claudeHeldPeers, reqID)
	dropped := c.dropPrompt(reqID)
	if e.Outcome == "expired" && (existed || dropped) {
		peerName := cmp.Or(held.peerFrom, e.FromName, e.From, locales.M("peerOtherSession").String())
		c.r.AddNoticeMsg(locales.M("noticePeerHoldExpired", "peer", peerName), false)
		return true
	}
	return false
}

// answerPeerHold 处理用户对 KindPeerHold（Claude 原生或 Zeta 核心跨对话扣留）的放行/丢弃决策。
func (c *Conversation) answerPeerHold(p *prompt.Prompt, reply prompt.Reply) error {
	if reply.Kind != prompt.ReplyAllow && reply.Kind != prompt.ReplyAllowAlways && reply.Kind != prompt.ReplyDeny {
		return errors.New("跨对话消息确认只支持放行、始终放行或丢弃")
	}
	if reply.Kind != prompt.ReplyDeny && !p.PeerCanDeliver {
		return errors.New("当前配置禁止直接放行该跨对话消息")
	}
	if h, ok := c.claudeHeldPeers[p.RequestID]; ok {
		return c.answerClaudePeerHold(p, h, reply)
	}
	if h, ok := c.coreHeldPeers[p.RequestID]; ok {
		return c.answerCorePeerHold(p, h, reply)
	}
	return errNoPrompt
}

func (c *Conversation) answerClaudePeerHold(p *prompt.Prompt, h claudeHeldPeer, reply prompt.Reply) error {
	if c.proc == nil {
		delete(c.claudeHeldPeers, p.RequestID)
		c.dropPrompt(p.RequestID)
		return errClosed
	}
	fields := []any{"hold_id", h.holdID}
	if reply.Kind == prompt.ReplyDeny {
		fields = append(fields, "decision", "drop")
	} else {
		fields = append(fields, "decision", "deliver")
		if h.messageUUID != "" && h.peerSession != "" {
			c.deps.Store.PeerLedger.Record(PeerLedgerEntry{
				MsgID:       h.messageUUID,
				FromSession: h.peerSession,
				FromHarness: sessionproto.HarnessClaude,
				FromName:    h.peerFrom,
				ToSession:   c.session,
				Status:      "delivered",
			})
		}
		if reply.Kind == prompt.ReplyAllowAlways && h.alwaysScope != "" && h.sessionClass != "" {
			fields = append(fields, "always", map[string]any{
				"scope":   h.alwaysScope,
				"made_in": h.sessionClass,
			})
			rec, _ := c.deps.Store.PeerLedger.AlwaysDeliver(c.session)
			rec.Scope = h.alwaysScope
			rec.SessionClass = h.sessionClass
			c.deps.Store.PeerLedger.SetAlwaysDeliver(c.session, rec)
		}
	}
	delete(c.claudeHeldPeers, p.RequestID)
	c.dropPrompt(p.RequestID)
	proc := c.proc
	proc.request(control("decide_held_peer_message", fields...), func(r controlResponse) {
		if r.ok() || proc != c.proc {
			return
		}
		c.addControlError("处理跨对话消息失败", r.Error)
		c.changed()
	})
	return nil
}

func (c *Conversation) answerCorePeerHold(p *prompt.Prompt, h *coreHeldPeer, reply prompt.Reply) error {
	delete(c.coreHeldPeers, p.RequestID)
	c.dropPrompt(p.RequestID)
	if reply.Kind == prompt.ReplyDeny {
		return nil
	}
	if reply.Kind == prompt.ReplyAllowAlways && p.PeerCanAlways {
		c.allowPeerAlways = true
		rec, _ := c.deps.Store.PeerLedger.AlwaysDeliver(c.session)
		rec.CoreAlways = true
		c.deps.Store.PeerLedger.SetAlwaysDeliver(c.session, rec)
	}
	// 用户手动放行后重置自动跳数基线，允许后续正常协作
	_, err := c.deliverPeerNow(h.from, h.text, h.busyMode, 0)
	return err
}

// handleLivePeerUser 在实时流中识别 Claude 原生 <cross-session-message> 对等消息并直接渲染为「来自对话」卡片。
func (c *Conversation) handleLivePeerUser(e event) bool {
	if e.Message == nil {
		return false
	}
	raw := rawMessageText(e.Message)
	if raw == "" {
		return false
	}
	meta, body, ok := sessionproto.ParsePeerEnvelope(raw)
	if !ok {
		return false
	}
	// Zeta 核心注入的信封只有在投递台账登记过才视为已由 stagePeer 上屏，否则按普通用户输入处理以防伪造
	if meta.IsZeta {
		_, known := c.deps.Store.PeerLedger.Lookup(meta.MsgID)
		return known
	}
	dedupKey := cmp.Or(e.UUID, meta.Name+"\x00"+body)
	if c.seenLivePeers[dedupKey] {
		return true
	}
	if c.seenLivePeers == nil {
		c.seenLivePeers = map[string]bool{}
	}
	c.seenLivePeers[dedupKey] = true
	if meta.Session == "" && meta.Harness == sessionproto.HarnessClaude {
		sessID, resolvedName := c.resolveClaudePeer(0, "", sessionproto.ParseClaudePeerFrom(raw), meta.Name)
		meta.Session = sessID
		if resolvedName != "" {
			meta.Name = resolvedName
		}
	}
	if meta.Name == "" {
		meta.Name = locales.M("peerOtherSession").String()
	}
	if msgID := cmp.Or(e.UUID, meta.MsgID); msgID != "" && meta.Session != "" {
		c.deps.Store.PeerLedger.Record(PeerLedgerEntry{
			MsgID:       msgID,
			FromSession: meta.Session,
			FromHarness: meta.Harness,
			FromName:    meta.Name,
			ToSession:   c.session,
			Status:      "delivered",
		})
	}
	c.r.AddPeerUser(body, nil, nil, e.UUID, meta)
	if !c.busy {
		c.startTurn()
	}
	return true
}

func rawMessageText(m *transcript.Message) string {
	if m == nil {
		return ""
	}
	if m.Content.Blocks == nil {
		return strings.TrimSpace(m.Content.Text)
	}
	var parts []string
	for _, b := range m.Content.Blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

// isAutoApproveMode 报告对话当前是否处于免人工逐项审批的执行模式（用于跨对话权限对等检查）。
func (c *Conversation) isAutoApproveMode() bool {
	if v := c.allowAllView(); v != nil && v.On {
		return true
	}
	switch strings.TrimSpace(cmp.Or(c.modes.process, c.modes.view().Shown)) {
	case "bypassPermissions", "auto", "danger-full-access", "never":
		return true
	}
	return false
}

// addUserItem 按是否为对等消息把 outgoing 写入聊天时间线。
func (c *Conversation) addUserItem(m *outgoing) *transcript.Item {
	if m.peer.Name != "" {
		return c.r.AddPeerUser(m.text, m.inlineImages(), m.files, m.uuid, m.peer)
	}
	return c.r.AddUser(m.text, m.inlineImages(), m.files, m.uuid)
}

func (c *Conversation) recordZetaPeer(from sessionproto.PeerMeta, hop int, status string) {
	if from.MsgID == "" {
		return
	}
	c.deps.Store.PeerLedger.Record(PeerLedgerEntry{
		MsgID:       from.MsgID,
		FromSession: from.Session,
		FromHarness: from.Harness,
		FromName:    from.Name,
		ToSession:   c.session,
		Hop:         hop,
		Status:      status,
	})
}

func (c *Conversation) receivePeerMessage(req PeerDeliveryRequest, allowStart bool) (PeerDeliveryResult, error) {
	body := strings.TrimSpace(req.Text)
	if body == "" {
		return PeerDeliveryResult{}, errors.New("消息内容不能为空")
	}
	if c.blocked {
		return PeerDeliveryResult{
			Status:    "blocked_elsewhere",
			SessionID: c.session,
			Harness:   c.harness,
			Title:     c.title,
			Detail:    errBlocked.Error(),
		}, nil
	}
	if c.rewind != nil {
		return PeerDeliveryResult{}, errRewinding
	}
	if req.From.Session != "" && c.session != "" && req.From.Session == c.session {
		return PeerDeliveryResult{}, errors.New("不能向当前对话自身发送跨对话消息")
	}
	busyMode := req.BusyMode
	if busyMode == "" {
		busyMode = sessionproto.BusySendAfterTurn
	}
	if req.From.MsgID == "" {
		req.From.MsgID = newUUID()
	}
	req.From.IsZeta = true
	if c.proc == nil && !allowStart {
		c.deps.Store.PeerLedger.EnqueuePending(c.session, QueuedPeerMessage{
			MsgID:           req.From.MsgID,
			From:            req.From,
			FromAutoApprove: req.FromAutoApprove,
			FromHop:         req.FromHop,
			Text:            body,
			BusyMode:        busyMode,
		})
		return PeerDeliveryResult{
			Status:    "queued_for_open",
			SessionID: c.session,
			Harness:   c.harness,
			Title:     c.title,
		}, nil
	}
	nextHop := req.FromHop + 1
	if nextHop > MaxPeerAutoHops {
		c.recordZetaPeer(req.From, nextHop, "held_for_approval")
		return c.holdCorePeer(req.From, body, busyMode, nextHop, "loop-guard", false), nil
	}
	if !req.FromAutoApprove && c.isAutoApproveMode() && !c.allowPeerAlways {
		c.recordZetaPeer(req.From, nextHop, "held_for_approval")
		return c.holdCorePeer(req.From, body, busyMode, nextHop, "permission-mismatch", true), nil
	}
	return c.deliverPeerNow(req.From, body, busyMode, nextHop)
}

func (c *Conversation) holdCorePeer(from sessionproto.PeerMeta, body string, busyMode sessionproto.BusySendMode, hop int, cause string, canAlways bool) PeerDeliveryResult {
	holdID := newUUID()
	reqID := "zpeer:" + holdID
	if c.coreHeldPeers == nil {
		c.coreHeldPeers = map[string]*coreHeldPeer{}
	}
	c.coreHeldPeers[reqID] = &coreHeldPeer{
		from:     from,
		text:     body,
		busyMode: busyMode,
		hop:      hop,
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
		Status:    "held_for_approval",
		SessionID: c.session,
		Harness:   c.harness,
		Title:     c.title,
		HoldID:    holdID,
		Detail:    cause,
	}
}

func truncatePeerPreview(text string, limit int) (string, bool) {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes), false
	}
	return string(runes[:limit]), true
}

func (c *Conversation) deliverPeerNow(from sessionproto.PeerMeta, body string, busyMode sessionproto.BusySendMode, hop int) (PeerDeliveryResult, error) {
	p := c.ensureProcess(c.modes.forUser())
	if p == nil {
		return PeerDeliveryResult{}, errors.New("启动目标对话进程失败")
	}
	wasBusy := c.busy
	c.peerHopCount = hop
	status := "delivered"
	if wasBusy {
		status = "queued"
	}
	c.recordZetaPeer(from, hop, status)
	out := c.stagePeer(from, body, busyMode)
	switch {
	case !wasBusy:
		out.delivered = true
		c.deliver(p, out)
	case busyMode == sessionproto.BusySendInterrupt:
		if !c.forkPending() {
			c.steer()
		}
	case busyMode == sessionproto.BusySendAfterStep:
		if !c.forkPending() && c.steeringUUID == "" && !c.hasHeldQueuedBefore(out) {
			out.delivered = true
			c.deliver(p, out)
			c.changed()
		}
	}
	return PeerDeliveryResult{
		Status:    status,
		SessionID: c.session,
		Harness:   c.harness,
		Title:     c.title,
	}, nil
}

func (c *Conversation) stagePeer(from sessionproto.PeerMeta, body string, waitMode sessionproto.BusySendMode) *outgoing {
	meta := from
	if meta.Name == "" {
		meta.Name = cmp.Or(sessionproto.ShortConversationID(meta.Session), locales.M("peerOtherSession").String())
	}
	m := &outgoing{
		uuid:     newUUID(),
		text:     body,
		wireText: sessionproto.FormatPeerEnvelope(meta, body),
		peer:     meta,
		waitMode: waitMode,
	}
	if c.busy {
		c.queued = append(c.queued, m)
	} else {
		m.item = c.addUserItem(m)
		c.interruptRequested = false
	}
	c.status = locales.Msg{}
	c.lastActivity = c.deps.now()
	if !c.busy {
		c.startTurn()
	}
	c.changed()
	return m
}

// drainQueuedPeers 在用户打开对话（且历史加载完成、未被外部占用）时取出台账里待打开的跨对话消息并投递。
func (c *Conversation) drainQueuedPeers() {
	if c.blocked || c.loadingHistory || c.session == "" || len(c.holders) == 0 {
		return
	}
	if rec, ok := c.deps.Store.PeerLedger.AlwaysDeliver(c.session); ok && rec.CoreAlways {
		c.allowPeerAlways = true
	}
	queued := c.deps.Store.PeerLedger.DrainPending(c.session)
	for _, q := range queued {
		_, _ = c.receivePeerMessage(PeerDeliveryRequest{
			From:            q.From,
			FromAutoApprove: q.FromAutoApprove,
			FromHop:         q.FromHop,
			Text:            q.Text,
			BusyMode:        q.BusyMode,
		}, true)
	}
}

func (c *Conversation) peerSummaryLocked() PeerConvSummary {
	return PeerConvSummary{
		ConvKey:     c.ID,
		HostKey:     c.currentHostKey(),
		SessionID:   c.session,
		Harness:     c.harness,
		Title:       c.title,
		Cwd:         c.cwd,
		State:       c.activity().State,
		AutoApprove: c.isAutoApproveMode(),
		Blocked:     c.blocked,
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
	m.mu.Lock()
	convs := make([]*Conversation, 0, len(m.all))
	for c := range m.all {
		convs = append(convs, c)
	}
	m.mu.Unlock()
	for _, c := range convs {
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

// PeerSnapshots 返回当前核心内存里所有对话的摘要列表。
func (m *Manager) PeerSnapshots() []PeerConvSummary {
	m.mu.Lock()
	convs := make([]*Conversation, 0, len(m.all))
	for c := range m.all {
		convs = append(convs, c)
	}
	m.mu.Unlock()
	out := make([]PeerConvSummary, 0, len(convs))
	for _, c := range convs {
		v, err := c.Call(func() (any, error) {
			return c.peerSummaryLocked(), nil
		})
		if err == nil && v != nil {
			out = append(out, v.(PeerConvSummary))
		}
	}
	return out
}

// DeliverPeer 向指定本机会话投递一条跨对话消息；目标进程未运行时不由核心自行拉起，改为写入台账排队等待用户打开后投递。
func (m *Manager) DeliverPeer(sessionID, _, _, harness, title string, req PeerDeliveryRequest) (PeerDeliveryResult, error) {
	if strings.TrimSpace(sessionID) == "" {
		return PeerDeliveryResult{}, errors.New("缺目标会话号")
	}
	body := strings.TrimSpace(req.Text)
	if body == "" {
		return PeerDeliveryResult{}, errors.New("消息内容不能为空")
	}
	if req.From.Session != "" && req.From.Session == sessionID {
		return PeerDeliveryResult{}, errors.New("不能向当前对话自身发送跨对话消息")
	}
	if m.occupancy(sessionID).Status != nil {
		return PeerDeliveryResult{
			Status:    "blocked_elsewhere",
			SessionID: sessionID,
			Harness:   harness,
			Title:     title,
			Detail:    errBlocked.Error(),
		}, nil
	}
	if req.From.MsgID == "" {
		req.From.MsgID = newUUID()
	}
	req.From.IsZeta = true
	req.Text = body
	if req.BusyMode == "" {
		req.BusyMode = sessionproto.BusySendAfterTurn
	}
	m.mu.Lock()
	c := m.bySession[sessionID]
	m.mu.Unlock()
	if c == nil {
		m.deps.Store.PeerLedger.EnqueuePending(sessionID, QueuedPeerMessage{
			MsgID:           req.From.MsgID,
			From:            req.From,
			FromAutoApprove: req.FromAutoApprove,
			FromHop:         req.FromHop,
			Text:            req.Text,
			BusyMode:        req.BusyMode,
		})
		return PeerDeliveryResult{
			Status:    "queued_for_open",
			SessionID: sessionID,
			Harness:   harness,
			Title:     title,
		}, nil
	}
	v, err := c.Call(func() (any, error) {
		return c.receivePeerMessage(req, false)
	})
	if err != nil {
		return PeerDeliveryResult{}, err
	}
	return v.(PeerDeliveryResult), nil
}
