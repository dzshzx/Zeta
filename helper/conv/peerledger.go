package conv

import (
	"encoding/json"
	"errors"
	"maps"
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
	// LegacyPending 仅用于向上兼容旧版单文件台账中的 pending 字段，加载时立即迁移至独立队列文件。
	LegacyPending map[string][]QueuedPeerMessage `json:"pending,omitempty"`
}

type peerQueueFile struct {
	Pending map[string][]QueuedPeerMessage `json:"pending,omitempty"`
}

// PeerLedger 维护本机跨对话互通的持久化底座：
// 将执行/审计台账（entries + always_deliver）与投递队列（pending）拆分为两份独立原子落盘文件，
// 写盘错误显式上浮并回滚内存，支持按 (from, to, idempotency_key) 分域去重与 Peek→Deliver→Ack 两阶段投递。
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

func peerIdemKey(fromSession, toSession, key string) string {
	return strings.TrimSpace(fromSession) + "\x00" + strings.TrimSpace(toSession) + "\x00" + strings.TrimSpace(key)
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
// 若旧版单文件内含 LegacyPending，立即合并并落盘到独立队列文件以保证升级迁移不丢数据。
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
	var legacyPending map[string][]QueuedPeerMessage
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
					l.byIdem[peerIdemKey(e.FromSession, e.ToSession, e.IdempotencyKey)] = e.MsgID
				}
			}
			for sid, rec := range disk.AlwaysDeliver {
				if sid != "" {
					l.alwaysDeliver[sid] = rec
				}
			}
			legacyPending = disk.LegacyPending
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
	// 合并旧版单文件中的 pending（按 MsgID 去重保留旧项）并立即落盘到独立队列文件
	migrated := false
	for sid, list := range legacyPending {
		if len(list) == 0 {
			continue
		}
		existing := l.pending[sid]
		seen := make(map[string]bool, len(existing))
		for _, q := range existing {
			seen[q.MsgID] = true
		}
		var merged []QueuedPeerMessage
		for _, q := range list {
			if !seen[q.MsgID] {
				merged = append(merged, q)
				seen[q.MsgID] = true
			}
		}
		merged = append(merged, existing...)
		l.pending[sid] = merged
		migrated = true
	}
	if migrated && l.queuePath != "" {
		if err := l.persistQueue(); err == nil {
			_ = l.persistAudit()
		}
	}
	return l
}

type auditSnapshot struct {
	order         []string
	entries       map[string]PeerLedgerEntry
	byIdem        map[string]string
	alwaysDeliver map[string]AlwaysDeliverRecord
}

func (l *PeerLedger) snapshotAuditLocked() auditSnapshot {
	return auditSnapshot{
		order:         slices.Clone(l.order),
		entries:       maps.Clone(l.entries),
		byIdem:        maps.Clone(l.byIdem),
		alwaysDeliver: maps.Clone(l.alwaysDeliver),
	}
}

func (l *PeerLedger) restoreAuditLocked(s auditSnapshot) {
	l.order = s.order
	l.entries = s.entries
	l.byIdem = s.byIdem
	l.alwaysDeliver = s.alwaysDeliver
}

func (l *PeerLedger) evictOverflowLocked() {
	for len(l.order) > maxLedgerEntries {
		old := l.order[0]
		l.order = l.order[1:]
		if prev, ok := l.entries[old]; ok {
			if prev.IdempotencyKey != "" {
				ik := peerIdemKey(prev.FromSession, prev.ToSession, prev.IdempotencyKey)
				if l.byIdem[ik] == old {
					delete(l.byIdem, ik)
				}
			}
			delete(l.entries, old)
		}
	}
}

// Record 登记或更新一条跨对话消息的审计台账记录；内容未变时跳过落盘，写盘失败回滚内存并返回错误。
func (l *PeerLedger) Record(e PeerLedgerEntry) error {
	if l == nil || e.MsgID == "" {
		return nil
	}
	if e.UpdatedAt == 0 {
		e.UpdatedAt = time.Now().UnixMilli()
	}
	l.saveAuditMu.Lock()
	defer l.saveAuditMu.Unlock()

	l.mu.Lock()
	if cur, exists := l.entries[e.MsgID]; exists {
		cmpCur := cur
		cmpCur.UpdatedAt = e.UpdatedAt
		if cmpCur == e {
			l.mu.Unlock()
			return nil
		}
	}
	prev := l.snapshotAuditLocked()
	if cur, exists := l.entries[e.MsgID]; exists {
		if cur.IdempotencyKey != "" {
			oldIK := peerIdemKey(cur.FromSession, cur.ToSession, cur.IdempotencyKey)
			if l.byIdem[oldIK] == e.MsgID {
				delete(l.byIdem, oldIK)
			}
		}
	} else {
		l.order = append(l.order, e.MsgID)
	}
	l.entries[e.MsgID] = e
	if e.IdempotencyKey != "" {
		l.byIdem[peerIdemKey(e.FromSession, e.ToSession, e.IdempotencyKey)] = e.MsgID
	}
	l.evictOverflowLocked()
	raw, err := l.marshalAuditLocked()
	l.mu.Unlock()

	if err == nil {
		err = l.writeAuditRawLocked(raw)
	}
	if err != nil {
		l.mu.Lock()
		l.restoreAuditLocked(prev)
		l.mu.Unlock()
		return err
	}
	return nil
}

// UpdateStatus 更新已登记消息的状态与详情并落盘；消息不存在或无变化时返回 nil，写盘失败回滚内存。
func (l *PeerLedger) UpdateStatus(msgID, status, detail string) error {
	if l == nil || msgID == "" {
		return nil
	}
	l.saveAuditMu.Lock()
	defer l.saveAuditMu.Unlock()

	l.mu.Lock()
	cur, ok := l.entries[msgID]
	if !ok || (cur.Status == status && cur.Detail == detail) {
		l.mu.Unlock()
		return nil
	}
	prevEntry := cur
	cur.Status = status
	cur.Detail = detail
	cur.UpdatedAt = time.Now().UnixMilli()
	l.entries[msgID] = cur
	raw, err := l.marshalAuditLocked()
	l.mu.Unlock()

	if err == nil {
		err = l.writeAuditRawLocked(raw)
	}
	if err != nil {
		l.mu.Lock()
		l.entries[msgID] = prevEntry
		l.mu.Unlock()
		return err
	}
	return nil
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

// LookupByIdempotency 按 (fromSession, toSession, key) 查找已登记的跨对话投递记录，防止重连或重试造成重复投递。
func (l *PeerLedger) LookupByIdempotency(fromSession, toSession, key string) (PeerLedgerEntry, bool) {
	if l == nil || strings.TrimSpace(key) == "" {
		return PeerLedgerEntry{}, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	msgID, ok := l.byIdem[peerIdemKey(fromSession, toSession, key)]
	if !ok {
		return PeerLedgerEntry{}, false
	}
	e, ok := l.entries[msgID]
	return e, ok
}

// EnqueuePending 将一条新提交的跨对话消息原子写入独立投递队列并登记审计台账。
// 若同源同目标的 idempotency_key 或队列内 msg_id 已存在，返回既有记录与 deduplicated=true；写盘失败回滚内存。
func (l *PeerLedger) EnqueuePending(targetSession string, q QueuedPeerMessage) (PeerLedgerEntry, bool, error) {
	return l.enqueuePending(targetSession, q, true)
}

// RequeuePending 将已在核心内存中登记的消息（例如热交班、进程退出、审批放行时另遇 waiting 态）安全写回投递队列，
// 跳过全局 byIdem 早退拦截（仅按目标队列内 MsgID 去重），并更新审计台账状态。
func (l *PeerLedger) RequeuePending(targetSession string, q QueuedPeerMessage) error {
	_, _, err := l.enqueuePending(targetSession, q, false)
	return err
}

func (l *PeerLedger) enqueuePending(targetSession string, q QueuedPeerMessage, checkIdem bool) (PeerLedgerEntry, bool, error) {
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

	l.saveQueueMu.Lock()
	defer l.saveQueueMu.Unlock()
	l.saveAuditMu.Lock()
	defer l.saveAuditMu.Unlock()

	l.mu.Lock()
	ik := ""
	if q.IdempotencyKey != "" {
		ik = peerIdemKey(q.From.Session, targetSession, q.IdempotencyKey)
	}
	if checkIdem && ik != "" {
		if existingID, ok := l.byIdem[ik]; ok {
			if e, ok := l.entries[existingID]; ok {
				l.mu.Unlock()
				return e, true, nil
			}
		}
	}
	for _, item := range l.pending[targetSession] {
		if item.MsgID == q.MsgID || (checkIdem && q.IdempotencyKey != "" && item.IdempotencyKey == q.IdempotencyKey && item.From.Session == q.From.Session) {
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

	prevQueue := slices.Clone(l.pending[targetSession])
	prevHasQueue := len(l.pending[targetSession]) > 0
	prevAudit := l.snapshotAuditLocked()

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
	if ik != "" {
		l.byIdem[ik] = q.MsgID
	}
	l.evictOverflowLocked()

	rawQ, errQ := json.Marshal(peerQueueFile{Pending: l.pending})
	rawA, errA := l.marshalAuditLocked()
	l.mu.Unlock()

	auditWritten := false
	if errA == nil && errQ == nil {
		errA = l.writeAuditRawLocked(rawA)
		if errA == nil {
			auditWritten = true
			errQ = l.writeQueueRawLocked(rawQ)
		}
	}
	if err := errors.Join(errA, errQ); err != nil {
		l.mu.Lock()
		if prevHasQueue {
			l.pending[targetSession] = prevQueue
		} else {
			delete(l.pending, targetSession)
		}
		l.restoreAuditLocked(prevAudit)
		var rbRaw []byte
		var rbErr error
		if auditWritten {
			rbRaw, rbErr = l.marshalAuditLocked()
		}
		l.mu.Unlock()
		if auditWritten {
			if rbErr != nil {
				err = errors.Join(err, rbErr)
			} else if werr := l.writeAuditRawLocked(rbRaw); werr != nil {
				err = errors.Join(err, werr)
			}
		}
		return PeerLedgerEntry{}, false, err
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

// AckPending 在消息已确认投递、进入审批、被拒绝或过期后将其从投递队列移除并落盘；写盘失败回滚内存。
func (l *PeerLedger) AckPending(sessionID, msgID string) error {
	if l == nil || sessionID == "" || msgID == "" {
		return nil
	}
	l.saveQueueMu.Lock()
	defer l.saveQueueMu.Unlock()

	l.mu.Lock()
	list := l.pending[sessionID]
	if !slices.ContainsFunc(list, func(q QueuedPeerMessage) bool { return q.MsgID == msgID }) {
		l.mu.Unlock()
		return nil
	}
	prev := list
	next := slices.DeleteFunc(slices.Clone(list), func(q QueuedPeerMessage) bool { return q.MsgID == msgID })
	if len(next) == 0 {
		delete(l.pending, sessionID)
	} else {
		l.pending[sessionID] = next
	}
	raw, err := json.Marshal(peerQueueFile{Pending: l.pending})
	l.mu.Unlock()

	if err == nil {
		err = l.writeQueueRawLocked(raw)
	}
	if err != nil {
		l.mu.Lock()
		l.pending[sessionID] = prev
		l.mu.Unlock()
		return err
	}
	return nil
}

// SetAlwaysDeliver 持久化某会话的「本对话始终放行」记录；rec 为零值时清除，无变更时跳过落盘，写盘失败回滚内存并上浮错误。
func (l *PeerLedger) SetAlwaysDeliver(sessionID string, rec AlwaysDeliverRecord) error {
	if l == nil || sessionID == "" {
		return nil
	}
	l.saveAuditMu.Lock()
	defer l.saveAuditMu.Unlock()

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
	raw, err := l.marshalAuditLocked()
	l.mu.Unlock()

	if err == nil {
		err = l.writeAuditRawLocked(raw)
	}
	if err != nil {
		l.mu.Lock()
		if existed {
			l.alwaysDeliver[sessionID] = cur
		} else {
			delete(l.alwaysDeliver, sessionID)
		}
		l.mu.Unlock()
		return err
	}
	return nil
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
	return l.writeAuditRawLocked(raw)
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
	return l.writeQueueRawLocked(raw)
}

func (l *PeerLedger) writeAuditRawLocked(raw []byte) error {
	if l.auditPath == "" {
		return nil
	}
	return atomicfile.Write(l.auditPath, raw, 0o600)
}

func (l *PeerLedger) writeQueueRawLocked(raw []byte) error {
	if l.queuePath == "" {
		return nil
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
