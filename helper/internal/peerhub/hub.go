package peerhub

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// SessionEntry 描述磁盘或内存中可被跨对话发现的一条本机会话。
type SessionEntry struct {
	SessionID string
	Harness   string
	Title     string
	Cwd       string
	Summary   string
}

// Options 是建 Hub 时的依赖注入配置。
type Options struct {
	ZetaName            string
	HostName            string
	SenderByHostKey     func(hostKey string) (conv.PeerConvSummary, bool)
	ActiveConvs         func() []conv.PeerConvSummary
	LookupActive        func(sessionID string) (conv.PeerConvSummary, bool)
	ListSessions        func(wantHarness string, limit int) []SessionEntry
	ListSessionsContext func(ctx context.Context, wantHarness string, limit int) []SessionEntry
	LookupSession       func(sessionID string) (SessionEntry, bool)
	ScanOccupancy       func() map[string]bool
	Deliver             func(sessionID, harness, title string, req conv.PeerDeliveryRequest) (conv.PeerDeliveryResult, error)
	DeliverContext      func(ctx context.Context, sessionID, harness, title string, req conv.PeerDeliveryRequest) (conv.PeerDeliveryResult, error)
	Delegate            func(req conv.DelegationRequest) (conv.DelegationTask, bool, error)
	DelegationState     func(parentSession, taskID string) (any, error)
	Followup            func(req conv.DelegationFollowupRequest) (conv.DelegationTask, bool, error)
	Cancel              func(req conv.DelegationCancelRequest) (conv.DelegationTask, error)
}

// Hub 挂在 core.Mux 的 "peer." 前缀上，处理 zeta-peers 发来的 peer.call。
type Hub struct {
	opts     Options
	zetaName string
	hostName string
}

// New 创建单机跨对话互通路由器。
func New(opts Options) *Hub {
	hostName := strings.TrimSpace(opts.HostName)
	if hostName == "" {
		if h, err := os.Hostname(); err == nil {
			hostName = h
		}
	}
	return &Hub{
		opts:     opts,
		zetaName: cmp.Or(strings.TrimSpace(opts.ZetaName), "zeta"),
		hostName: hostName,
	}
}

// Request 处理 core.Mux 分发来的 peer.* 请求。
func (h *Hub) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

// RequestContext 实现 core.ContextHandler，在客户端断开或核心排空时取消在途 peer.* 请求。
func (h *Hub) RequestContext(ctx context.Context, _ *core.Client, r core.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.Method == "peer.call" {
		return h.handleCall(ctx, r.Raw)
	}
	return nil, fmt.Errorf("unknown method %s", r.Method)
}

// Gone 在客户端断连时调用；peer.call 为无状态短调用，无需额外清理。
func (*Hub) Gone(*core.Client) {}

// Idle 恒为 true：短调用不阻塞核心闲置回收。
func (*Hub) Idle() bool { return true }

type mcpRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"params"`
}

func (h *Hub) handleCall(ctx context.Context, raw []byte) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var p struct {
		Host    string          `json:"host"`
		Message json.RawMessage `json:"message"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(p.Message)) == 0 {
		return nil, errors.New("缺 message")
	}
	var req mcpRequest
	if err := json.Unmarshal(p.Message, &req); err != nil {
		return nil, err
	}
	if req.Method != "tools/call" {
		return map[string]any{"response": json.RawMessage(rpcError(req.ID, -32601, "Method not found"))}, nil
	}
	sender, ok := h.resolveSender(p.Host)
	if !ok {
		return map[string]any{"response": json.RawMessage(toolError(req.ID, "zeta-peers 仅在 Zeta 托管的对话中可用（未识别到当前对话的 ZETA_HOST）"))}, nil
	}
	if sender.IsPeerDenied(req.Params.Name) {
		return map[string]any{"response": json.RawMessage(toolError(req.ID, "当前回合权限规则已禁用该跨对话工具"))}, nil
	}
	result, err := h.dispatchTool(ctx, sender, req.Params.Name, req.Params.Arguments)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return map[string]any{"response": json.RawMessage(toolError(req.ID, err.Error()))}, nil
	}
	return map[string]any{"response": json.RawMessage(toolSuccess(req.ID, result))}, nil
}

func (h *Hub) resolveSender(hostEnv string) (conv.PeerConvSummary, bool) {
	key := h.extractHostKey(hostEnv)
	if key == "" || h.opts.SenderByHostKey == nil {
		return conv.PeerConvSummary{}, false
	}
	return h.opts.SenderByHostKey(key)
}

func (h *Hub) extractHostKey(hostEnv string) string {
	s := strings.TrimSpace(hostEnv)
	prefix, key, ok := strings.Cut(s, "/")
	if !ok || key == "" || prefix != h.zetaName {
		return ""
	}
	return key
}

func (h *Hub) dispatchTool(ctx context.Context, sender conv.PeerConvSummary, name string, args json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 单层委派（depth=1）强制边界：委派子会话禁止再委派、禁止跨对话操控或发信
	if sender.Delegated {
		return nil, errors.New("单层委派子会话（depth=1）禁止调用跨对话或再委派工具")
	}
	switch name {
	case "list_conversations":
		return h.listConversations(ctx, sender, args)
	case "send_to_conversation":
		return h.sendToConversation(ctx, sender, args)
	case "delegate_task":
		return h.delegateTask(ctx, sender, args)
	case "get_delegation_status":
		return h.getDelegationStatus(ctx, sender, args)
	case "followup_delegation":
		return h.followupDelegation(ctx, sender, args)
	case "cancel_delegation":
		return h.cancelDelegation(ctx, sender, args)
	default:
		return nil, fmt.Errorf("未知跨对话工具 %q", name)
	}
}

type listedPeer struct {
	SessionID   string    `json:"session_id"`
	Harness     string    `json:"harness"`
	Title       string    `json:"title,omitempty"`
	Cwd         string    `json:"cwd,omitempty"`
	Scope       peerScope `json:"scope,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	Summary     string    `json:"summary,omitempty"`
	State       string    `json:"state"`
	AutoApprove bool      `json:"auto_approve,omitempty"`
	Blocked     bool      `json:"blocked,omitempty"`
}

func (h *Hub) listConversations(ctx context.Context, sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var p struct {
		Harness        string `json:"harness"`
		IncludeOffline *bool  `json:"include_offline"`
		Limit          int    `json:"limit"`
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("参数格式错误: %w", err)
		}
	}
	includeOffline := p.IncludeOffline == nil || *p.IncludeOffline
	limit := clampLimit(p.Limit, 20, 50)
	var blockedSet map[string]bool
	if includeOffline && h.opts.ScanOccupancy != nil {
		blockedSet = h.opts.ScanOccupancy()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	filter := listFilter{
		selfSid:     sender.SessionID,
		wantHarness: strings.TrimSpace(p.Harness),
	}

	seen := map[string]bool{}
	scopeCache := map[string]resolvedScope{}
	out := h.collectActivePeers(filter, seen, scopeCache)
	if includeOffline && len(out) < limit {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out = h.appendOfflinePeers(ctx, out, filter, seen, blockedSet, scopeCache, limit)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []listedPeer{}
	}
	return map[string]any{
		"self": map[string]any{
			"session_id": sender.SessionID,
			"harness":    sender.Harness,
			"title":      sender.Title,
		},
		"conversations": out,
	}, nil
}

type listFilter struct {
	selfSid     string
	wantHarness string
}

func (f listFilter) accept(sid, harness string) bool {
	if sid == "" || sid == f.selfSid {
		return false
	}
	if f.wantHarness != "" && harness != f.wantHarness {
		return false
	}
	return true
}

type resolvedScope struct {
	scope  peerScope
	branch string
}

func (h *Hub) scopeAndBranch(cwd string, cache map[string]resolvedScope) (peerScope, string) {
	key := strings.TrimSpace(cwd)
	if r, ok := cache[key]; ok {
		return r.scope, r.branch
	}
	sc, br := resolveScopeAndBranch(h.hostName, key)
	cache[key] = resolvedScope{scope: sc, branch: br}
	return sc, br
}

func (h *Hub) collectActivePeers(f listFilter, seen map[string]bool, cache map[string]resolvedScope) []listedPeer {
	if h.opts.ActiveConvs == nil {
		return nil
	}
	var out []listedPeer
	for _, c := range h.opts.ActiveConvs() {
		if !f.accept(c.SessionID, c.Harness) {
			continue
		}
		seen[c.SessionID] = true
		scope, branch := h.scopeAndBranch(c.Cwd, cache)
		out = append(out, listedPeer{
			SessionID:   c.SessionID,
			Harness:     c.Harness,
			Title:       c.Title,
			Cwd:         c.Cwd,
			Scope:       scope,
			Branch:      branch,
			Summary:     c.Summary,
			State:       cmp.Or(c.State, "idle"),
			AutoApprove: c.AutoApprove,
			Blocked:     c.Blocked,
		})
	}
	return out
}

func (h *Hub) appendOfflinePeers(ctx context.Context, out []listedPeer, f listFilter, seen, blocked map[string]bool, cache map[string]resolvedScope, limit int) []listedPeer {
	if (h.opts.ListSessionsContext == nil && h.opts.ListSessions == nil) || ctx.Err() != nil {
		return out
	}
	var listed []SessionEntry
	if h.opts.ListSessionsContext != nil {
		listed = h.opts.ListSessionsContext(ctx, f.wantHarness, limit*2)
	} else {
		listed = h.opts.ListSessions(f.wantHarness, limit*2)
	}
	for _, s := range listed {
		if len(out) >= limit || ctx.Err() != nil {
			break
		}
		if seen[s.SessionID] || !f.accept(s.SessionID, s.Harness) {
			continue
		}
		seen[s.SessionID] = true
		scope, branch := h.scopeAndBranch(s.Cwd, cache)
		out = append(out, listedPeer{
			SessionID: s.SessionID,
			Harness:   s.Harness,
			Title:     s.Title,
			Cwd:       s.Cwd,
			Scope:     scope,
			Branch:    branch,
			Summary:   s.Summary,
			State:     "offline",
			Blocked:   blocked[s.SessionID],
		})
	}
	return out
}

func (h *Hub) sendToConversation(ctx context.Context, sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var p struct {
		TargetSessionID string `json:"target_session_id"`
		Message         string `json:"message"`
		BusyMode        string `json:"busy_mode"`
		MsgID           string `json:"msg_id"`
		ReplyTo         string `json:"reply_to"`
		IdempotencyKey  string `json:"idempotency_key"`
		NotifyWhenIdle  bool   `json:"notify_when_idle"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("参数格式错误: %w", err)
	}
	target := strings.TrimSpace(p.TargetSessionID)
	msg := strings.TrimSpace(p.Message)
	if target == "" || msg == "" {
		return nil, errors.New("target_session_id 与 message 均不能为空")
	}
	if target == sender.SessionID {
		return nil, errors.New("不能向当前对话自身发消息")
	}
	if h.opts.DeliverContext == nil && h.opts.Deliver == nil {
		return nil, errors.New("核心未启用跨对话投递")
	}
	busyMode := sessionproto.BusySendAfterTurn
	if strings.TrimSpace(p.BusyMode) == string(sessionproto.BusySendAfterStep) {
		busyMode = sessionproto.BusySendAfterStep
	}
	entry := h.findTargetMeta(target)
	if entry.SessionID == "" {
		return nil, fmt.Errorf("未在本机找到会话 %s", target)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fromName := cmp.Or(strings.TrimSpace(sender.Title), sessionproto.ShortConversationID(sender.SessionID), sender.Harness)
	req := conv.PeerDeliveryRequest{
		From: sessionproto.PeerMeta{
			MsgID:   strings.TrimSpace(p.MsgID),
			ReplyTo: strings.TrimSpace(p.ReplyTo),
			Name:    fromName,
			Session: sender.SessionID,
			Harness: sender.Harness,
		},
		IdempotencyKey:  strings.TrimSpace(p.IdempotencyKey),
		NotifyWhenIdle:  p.NotifyWhenIdle,
		FromAutoApprove: sender.AutoApprove,
		FromHop:         sender.HopCount,
		Text:            msg,
		BusyMode:        busyMode,
	}
	if h.opts.DeliverContext != nil {
		return h.opts.DeliverContext(ctx, entry.SessionID, entry.Harness, entry.Title, req)
	}
	return h.opts.Deliver(entry.SessionID, entry.Harness, entry.Title, req)
}

func (h *Hub) findTargetMeta(sessionID string) SessionEntry {
	if h.opts.LookupActive != nil {
		if c, ok := h.opts.LookupActive(sessionID); ok {
			return SessionEntry{
				SessionID: c.SessionID,
				Harness:   c.Harness,
				Title:     c.Title,
				Cwd:       c.Cwd,
			}
		}
	} else if h.opts.ActiveConvs != nil {
		for _, c := range h.opts.ActiveConvs() {
			if c.SessionID == sessionID {
				return SessionEntry{
					SessionID: c.SessionID,
					Harness:   c.Harness,
					Title:     c.Title,
					Cwd:       c.Cwd,
				}
			}
		}
	}
	if h.opts.LookupSession != nil {
		if disk, ok := h.opts.LookupSession(sessionID); ok {
			return disk
		}
	}
	return SessionEntry{}
}

func clampLimit(v, def, maxVal int) int {
	if v <= 0 {
		return def
	}
	return min(v, maxVal)
}

func toolSuccess(id json.RawMessage, payload any) []byte {
	text, _ := json.Marshal(payload)
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      normalizeID(id),
		"result": map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(text)}},
		},
	})
	return b
}

func toolError(id json.RawMessage, msg string) []byte {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      normalizeID(id),
		"result": map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": msg}},
		},
	})
	return b
}

func rpcError(id json.RawMessage, code int, msg string) []byte {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      normalizeID(id),
		"error":   map[string]any{"code": code, "message": msg},
	})
	return b
}

func normalizeID(id json.RawMessage) any {
	if len(bytes.TrimSpace(id)) == 0 {
		return nil
	}
	return id
}
