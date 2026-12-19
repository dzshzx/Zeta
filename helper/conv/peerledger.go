package conv

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	maxLedgerEntries = 2000

	PeerStatusQueuedForOpen    = "queued_for_open"
	PeerStatusQueuedWaiting    = "queued_waiting"
	PeerStatusQueued           = "queued"
	PeerStatusHeld             = "held_for_approval"
	PeerStatusSending          = "sending"
	PeerStatusDelivered        = "delivered"
	PeerStatusBlockedElsewhere = "blocked_elsewhere"
	PeerStatusUnverified       = "unverified"
	PeerStatusRejected         = "rejected"
	PeerStatusExpired          = "expired"
	PeerStatusFailed           = "failed"
)

// PeerLedgerEntry 记录一条已登记的跨对话消息，用于历史防伪造还原、发信进程退出后的卡片跳转、幂等去重与投递状态核验。
type PeerLedgerEntry struct {
	MsgID          string `json:"msg_id"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	ReplyTo        string `json:"reply_to,omitempty"`
	FromSession    string `json:"from_session,omitempty"`
	FromHarness    string `json:"from_harness,omitempty"`
	FromName       string `json:"from_name,omitempty"`
	ToSession      string `json:"to_session,omitempty"`
	Hop            int    `json:"hop,omitempty"`
	Status         string `json:"status,omitempty"`
	Detail         string `json:"detail,omitempty"`
	UpdatedAt      int64  `json:"updated_at,omitempty"`
}

// QueuedPeerMessage 记录暂存在持久化投递队列中、等待目标对话打开或退出 waiting 态后投递的消息。
type QueuedPeerMessage struct {
	MsgID           string                    `json:"msg_id"`
	IdempotencyKey  string                    `json:"idempotency_key,omitempty"`
	From            sessionproto.PeerMeta     `json:"from"`
	FromAutoApprove bool                      `json:"from_auto_approve,omitempty"`
	FromHop         int                       `json:"from_hop,omitempty"`
	Text            string                    `json:"text"`
	BusyMode        sessionproto.BusySendMode `json:"busy_mode,omitempty"`
	Status          string                    `json:"status,omitempty"`
	CreatedAt       int64                     `json:"created_at,omitempty"`
	ExpiresAt       int64                     `json:"expires_at,omitempty"`
}

// AlwaysDeliverRecord 记录某会话用户亲手授权的「本对话始终放行」设置。
type AlwaysDeliverRecord struct {
	Scope        string `json:"scope,omitempty"`
	SessionClass string `json:"session_class,omitempty"`
	CoreAlways   bool   `json:"core_always,omitempty"`
}

type peerAuditFile struct {
	Entries       []PeerLedgerEntry              `json:"entries,omitempty"`
	AlwaysDeliver map[string]AlwaysDeliverRecord `json:"always_deliver,omitempty"`
	// LegacyPending 仅用于向上兼容旧版单文件台账中的 pending 字段，加载时迁移至独立队列文件。
	LegacyPending map[string][]QueuedPeerMessage `json:"pending,omitempty"`
}

type peerQueueFile struct {
	Pending map[string][]QueuedPeerMessage `json:"pending,omitempty"`
}

// PeerLedger 维护本机跨对话互通的持久化底座：
// 将执行/审计台账（entries + always_deliver）与投递队列（pending）拆分为两份独立原子落盘文件，
// 写盘错误显式上浮，支持 idempotency_key 去重与 Peek→Deliver→Ack 两阶段投递。
type PeerLedger struct {
	auditPath string
	queuePath string

	// 锁序恒定：saveAuditMu / saveQueueMu -> mu（先抢写盘锁再短暂 RLock 拍最新快照，杜绝旧快照覆盖新快照）。
	saveAuditMu   sync.Mutex
	saveQueueMu   sync.Mutex
	mu            sync.RWMutex
	order         []string
	entries       map[string]PeerLedgerEntry
	byIdem        map[string]string
	pending       map[string][]QueuedPeerMessage
	alwaysDeliver map[string]AlwaysDeliverRecord
}

func peerQueuePathFor(auditPath string) string {
	if auditPath == "" {
		return ""
	}
	if strings.HasSuffix(auditPath, ".json") {
		return strings.TrimSuffix(auditPath, ".json") + ".queue.json"
	}
	return auditPath + ".queue.json"
}

// LoadPeerLedger 从 path 读取持久化审计台账与独立投递队列；path 为空时仅在内存运行，文件不存在时返回空台账。
func LoadPeerLedger(path string) *PeerLedger {
	l := &PeerLedger{
		auditPath:     path,
		queuePath:     peerQueuePathFor(path),
		entries:       map[string]PeerLedgerEntry{},
		byIdem:        map[string]string{},
		pending:       map[string][]QueuedPeerMessage{},
		alwaysDeliver: map[string]AlwaysDeliverRecord{},
	}
	if path == "" {
		return l
	}
	if raw, err := os.ReadFile(path); err == nil {
		var disk peerAuditFile
		if json.Unmarshal(raw, &disk) == nil {
			for _, e := range disk.Entries {
				if e.MsgID == "" {
					continue
				}
				l.entries[e.MsgID] = e
				l.order = append(l.order, e.MsgID)
				if e.IdempotencyKey != "" {
					l.byIdem[e.IdempotencyKey] = e.MsgID
				}
			}
			for sid, rec := range disk.AlwaysDeliver {
				if sid != "" {
					l.alwaysDeliver[sid] = rec
				}
			}
			for sid, list := range disk.LegacyPending {
				if len(list) > 0 {
					l.pending[sid] = slices.Clone(list)
				}
			}
		}
	}
	if l.queuePath != "" {
		if raw, err := os.ReadFile(l.queuePath); err == nil {
			var qf peerQueueFile
			if json.Unmarshal(raw, &qf) == nil {
				for sid, list := range qf.Pending {
					if len(list) > 0 {
						l.pending[sid] = slices.Clone(list)
					}
				}
			}
		}
	}
	return l
}

// Record 登记或更新一条跨对话消息的审计台账记录；内容未变时跳过落盘，写盘失败时返回错误。
func (l *PeerLedger) Record(e PeerLedgerEntry) error {
	if l == nil || e.MsgID == "" {
		return nil
	}
	if e.UpdatedAt == 0 {
		e.UpdatedAt = time.Now().UnixMilli()
	}
	l.mu.Lock()
	if cur, exists := l.entries[e.MsgID]; exists {
		cmpCur := cur
		cmpCur.UpdatedAt = e.UpdatedAt
		if cmpCur == e {
			l.mu.Unlock()
			return nil
		}
		if cur.IdempotencyKey != "" && cur.IdempotencyKey != e.IdempotencyKey {
			delete(l.byIdem, cur.IdempotencyKey)
		}
	} else {
		l.order = append(l.order, e.MsgID)
	}
	l.entries[e.MsgID] = e
	if e.IdempotencyKey != "" {
		l.byIdem[e.IdempotencyKey] = e.MsgID
	}
	l.evictOverflowLocked()
	l.mu.Unlock()
	return l.persistAudit()
}

func (l *PeerLedger) evictOverflowLocked() {
	for len(l.order) > maxLedgerEntries {
		old := l.order[0]
		l.order = l.order[1:]
		if prev, ok := l.entries[old]; ok {
			if prev.IdempotencyKey != "" && l.byIdem[prev.IdempotencyKey] == old {
				delete(l.byIdem, prev.IdempotencyKey)
			}
			delete(l.entries, old)
		}
	}
}

// UpdateStatus 更新已登记消息的状态与详情并落盘；消息不存在时忽略并返回 nil。
func (l *PeerLedger) UpdateStatus(msgID, status, detail string) error {
	if l == nil || msgID == "" {
		return nil
	}
	l.mu.Lock()
	cur, ok := l.entries[msgID]
	if !ok {
		l.mu.Unlock()
		return nil
	}
	if cur.Status == status && cur.Detail == detail {
		l.mu.Unlock()
		return nil
	}
	cur.Status = status
	cur.Detail = detail
	cur.UpdatedAt = time.Now().UnixMilli()
	l.entries[msgID] = cur
	l.mu.Unlock()
	return l.persistAudit()
}

// Lookup 按消息号查询台账记录；未登记时 ok 为假（历史中同形信封按普通文本处理）。
func (l *PeerLedger) Lookup(msgID string) (PeerLedgerEntry, bool) {
	if l == nil || msgID == "" {
		return PeerLedgerEntry{}, false
	}
	l.mu.RLock()
	e, ok := l.entries[msgID]
	l.mu.RUnlock()
	return e, ok
}

// LookupByIdempotency 按幂等键查找已登记的跨对话投递记录，防止重连或重试造成重复投递。
func (l *PeerLedger) LookupByIdempotency(key string) (PeerLedgerEntry, bool) {
	if l == nil || strings.TrimSpace(key) == "" {
		return PeerLedgerEntry{}, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	msgID, ok := l.byIdem[key]
	if !ok {
		return PeerLedgerEntry{}, false
	}
	e, ok := l.entries[msgID]
	return e, ok
}

// EnqueuePending 将一条跨对话消息原子写入独立投递队列并登记审计台账。
// 若 idempotency_key 或 msg_id 已在队列或台账中存在，返回既有记录与 deduplicated=true 且不重复入队。
func (l *PeerLedger) EnqueuePending(targetSession string, q QueuedPeerMessage) (PeerLedgerEntry, bool, error) {
	if l == nil || targetSession == "" || q.MsgID == "" {
		return PeerLedgerEntry{}, false, nil
	}
	status := q.Status
	if status == "" {
		status = PeerStatusQueuedForOpen
	}
	now := time.Now().UnixMilli()
	if q.CreatedAt == 0 {
		q.CreatedAt = now
	}
	q.Status = status

	l.mu.Lock()
	if q.IdempotencyKey != "" {
		if existingID, ok := l.byIdem[q.IdempotencyKey]; ok {
			if e, ok := l.entries[existingID]; ok {
				l.mu.Unlock()
				return e, true, nil
			}
		}
	}
	for _, item := range l.pending[targetSession] {
		if item.MsgID == q.MsgID || (q.IdempotencyKey != "" && item.IdempotencyKey == q.IdempotencyKey) {
			existing := l.entries[item.MsgID]
			if existing.MsgID == "" {
				existing = PeerLedgerEntry{
					MsgID:          item.MsgID,
					IdempotencyKey: item.IdempotencyKey,
					ReplyTo:        item.From.ReplyTo,
					FromSession:    item.From.Session,
					FromHarness:    item.From.Harness,
					FromName:       item.From.Name,
					ToSession:      targetSession,
					Hop:            item.FromHop + 1,
					Status:         item.Status,
					UpdatedAt:      item.CreatedAt,
				}
			}
			l.mu.Unlock()
			return existing, true, nil
		}
	}
	l.pending[targetSession] = append(l.pending[targetSession], q)
	entry := PeerLedgerEntry{
		MsgID:          q.MsgID,
		IdempotencyKey: q.IdempotencyKey,
		ReplyTo:        q.From.ReplyTo,
		FromSession:    q.From.Session,
		FromHarness:    q.From.Harness,
		FromName:       q.From.Name,
		ToSession:      targetSession,
		Hop:            q.FromHop + 1,
		Status:         status,
		UpdatedAt:      now,
	}
	if _, exists := l.entries[q.MsgID]; !exists {
		l.order = append(l.order, q.MsgID)
	}
	l.entries[q.MsgID] = entry
	if q.IdempotencyKey != "" {
		l.byIdem[q.IdempotencyKey] = q.MsgID
	}
	l.evictOverflowLocked()
	l.mu.Unlock()

	errQ := l.persistQueue()
	errA := l.persistAudit()
	if err := errors.Join(errQ, errA); err != nil {
		return entry, false, err
	}
	return entry, false, nil
}

// PeekPending 无破坏地读取某会话在投递队列中等待投递的消息快照（Peek→Deliver→Ack 第一阶段）。
func (l *PeerLedger) PeekPending(sessionID string) []QueuedPeerMessage {
	if l == nil || sessionID == "" {
		return nil
	}
	l.mu.RLock()
	list := slices.Clone(l.pending[sessionID])
	l.mu.RUnlock()
	return list
}

// AckPending 在消息已确认投递、进入审批、被拒绝或过期后将其从投递队列移除并落盘（Peek→Deliver→Ack 第二阶段）。
func (l *PeerLedger) AckPending(sessionID, msgID string) error {
	if l == nil || sessionID == "" || msgID == "" {
		return nil
	}
	l.mu.Lock()
	list := l.pending[sessionID]
	if !slices.ContainsFunc(list, func(q QueuedPeerMessage) bool { return q.MsgID == msgID }) {
		l.mu.Unlock()
		return nil
	}
	next := slices.DeleteFunc(slices.Clone(list), func(q QueuedPeerMessage) bool { return q.MsgID == msgID })
	if len(next) == 0 {
		delete(l.pending, sessionID)
	} else {
		l.pending[sessionID] = next
	}
	l.mu.Unlock()
	return l.persistQueue()
}

// SetAlwaysDeliver 持久化某会话的「本对话始终放行」记录；rec 为零值时清除，无变更时跳过落盘，写盘失败上浮错误。
func (l *PeerLedger) SetAlwaysDeliver(sessionID string, rec AlwaysDeliverRecord) error {
	if l == nil || sessionID == "" {
		return nil
	}
	l.mu.Lock()
	cur, existed := l.alwaysDeliver[sessionID]
	if rec == (AlwaysDeliverRecord{}) {
		if !existed {
			l.mu.Unlock()
			return nil
		}
		delete(l.alwaysDeliver, sessionID)
	} else {
		if existed && cur == rec {
			l.mu.Unlock()
			return nil
		}
		l.alwaysDeliver[sessionID] = rec
	}
	l.mu.Unlock()
	return l.persistAudit()
}

// AlwaysDeliver 读取某会话的「本对话始终放行」记录。
func (l *PeerLedger) AlwaysDeliver(sessionID string) (AlwaysDeliverRecord, bool) {
	if l == nil || sessionID == "" {
		return AlwaysDeliverRecord{}, false
	}
	l.mu.RLock()
	rec, ok := l.alwaysDeliver[sessionID]
	l.mu.RUnlock()
	return rec, ok
}

// ClearAlwaysDeliver 在会话 /clear 换号时清除旧会话号的始终放行记录。
func (l *PeerLedger) ClearAlwaysDeliver(sessionID string) error {
	return l.SetAlwaysDeliver(sessionID, AlwaysDeliverRecord{})
}

func (l *PeerLedger) persistAudit() error {
	if l.auditPath == "" {
		return nil
	}
	l.saveAuditMu.Lock()
	defer l.saveAuditMu.Unlock()
	l.mu.RLock()
	raw, err := l.marshalAuditLocked()
	l.mu.RUnlock()
	if err != nil {
		return err
	}
	return atomicfile.Write(l.auditPath, raw, 0o600)
}

func (l *PeerLedger) persistQueue() error {
	if l.queuePath == "" {
		return nil
	}
	l.saveQueueMu.Lock()
	defer l.saveQueueMu.Unlock()
	l.mu.RLock()
	raw, err := json.Marshal(peerQueueFile{Pending: l.pending})
	l.mu.RUnlock()
	if err != nil {
		return err
	}
	return atomicfile.Write(l.queuePath, raw, 0o600)
}

func (l *PeerLedger) marshalAuditLocked() ([]byte, error) {
	disk := peerAuditFile{
		Entries:       make([]PeerLedgerEntry, 0, len(l.order)),
		AlwaysDeliver: l.alwaysDeliver,
	}
	for _, id := range l.order {
		if e, ok := l.entries[id]; ok {
			disk.Entries = append(disk.Entries, e)
		}
	}
	return json.Marshal(disk)
}
