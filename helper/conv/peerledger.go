package conv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const maxLedgerEntries = 2000

// PeerLedgerEntry 记录一条已登记的跨对话消息，用于历史防伪造还原、发信进程退出后的卡片跳转与重启保活。
type PeerLedgerEntry struct {
	MsgID       string `json:"msg_id"`
	FromSession string `json:"from_session,omitempty"`
	FromHarness string `json:"from_harness,omitempty"`
	FromName    string `json:"from_name,omitempty"`
	ToSession   string `json:"to_session,omitempty"`
	Hop         int    `json:"hop,omitempty"`
	Status      string `json:"status,omitempty"`
}

// QueuedPeerMessage 记录目标进程未运行时暂存在台账里、等待用户打开对话后投递的消息。
type QueuedPeerMessage struct {
	MsgID           string                    `json:"msg_id"`
	From            sessionproto.PeerMeta     `json:"from"`
	FromAutoApprove bool                      `json:"from_auto_approve,omitempty"`
	FromHop         int                       `json:"from_hop,omitempty"`
	Text            string                    `json:"text"`
	BusyMode        sessionproto.BusySendMode `json:"busy_mode,omitempty"`
}

// AlwaysDeliverRecord 记录某会话用户亲手授权的「本对话始终放行」设置。
type AlwaysDeliverRecord struct {
	Scope        string `json:"scope,omitempty"`
	SessionClass string `json:"session_class,omitempty"`
	CoreAlways   bool   `json:"core_always,omitempty"`
}

type peerLedgerFile struct {
	Entries       []PeerLedgerEntry              `json:"entries,omitempty"`
	Pending       map[string][]QueuedPeerMessage `json:"pending,omitempty"`
	AlwaysDeliver map[string]AlwaysDeliverRecord `json:"always_deliver,omitempty"`
}

// PeerLedger 维护本机跨对话互通的持久化台账（消息号登记、待打开排队与本对话始终放行）。
type PeerLedger struct {
	path string

	// 锁序恒定：saveMu -> mu（先抢写盘锁再短暂 RLock 拍最新快照，杜绝旧快照乱序覆盖新快照）。
	saveMu        sync.Mutex
	mu            sync.RWMutex
	order         []string
	entries       map[string]PeerLedgerEntry
	pending       map[string][]QueuedPeerMessage
	alwaysDeliver map[string]AlwaysDeliverRecord
}

// LoadPeerLedger 从 path 读取持久化台账；path 为空时仅在内存运行，文件不存在时返回空台账。
func LoadPeerLedger(path string) *PeerLedger {
	l := &PeerLedger{
		path:          path,
		entries:       map[string]PeerLedgerEntry{},
		pending:       map[string][]QueuedPeerMessage{},
		alwaysDeliver: map[string]AlwaysDeliverRecord{},
	}
	if path == "" {
		return l
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return l
	}
	var disk peerLedgerFile
	if json.Unmarshal(raw, &disk) != nil {
		return l
	}
	for _, e := range disk.Entries {
		if e.MsgID == "" {
			continue
		}
		l.entries[e.MsgID] = e
		l.order = append(l.order, e.MsgID)
	}
	for sid, list := range disk.Pending {
		if len(list) > 0 {
			l.pending[sid] = slices.Clone(list)
		}
	}
	for sid, rec := range disk.AlwaysDeliver {
		if sid != "" {
			l.alwaysDeliver[sid] = rec
		}
	}
	return l
}

// Record 登记一条已由核心或 Claude 原生互通送达的消息；内容未变时跳过落盘。
func (l *PeerLedger) Record(e PeerLedgerEntry) {
	if l == nil || e.MsgID == "" {
		return
	}
	l.mu.Lock()
	if cur, exists := l.entries[e.MsgID]; exists {
		if cur == e {
			l.mu.Unlock()
			return
		}
	} else {
		l.order = append(l.order, e.MsgID)
	}
	l.entries[e.MsgID] = e
	for len(l.order) > maxLedgerEntries {
		old := l.order[0]
		l.order = l.order[1:]
		delete(l.entries, old)
	}
	l.mu.Unlock()
	l.persist()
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

// EnqueuePending 把目标进程未运行时的跨对话消息存入待打开队列，并同时登记消息号。
func (l *PeerLedger) EnqueuePending(targetSession string, q QueuedPeerMessage) {
	if l == nil || targetSession == "" || q.MsgID == "" {
		return
	}
	l.mu.Lock()
	l.pending[targetSession] = append(l.pending[targetSession], q)
	if _, exists := l.entries[q.MsgID]; !exists {
		l.order = append(l.order, q.MsgID)
	}
	l.entries[q.MsgID] = PeerLedgerEntry{
		MsgID:       q.MsgID,
		FromSession: q.From.Session,
		FromHarness: q.From.Harness,
		FromName:    q.From.Name,
		ToSession:   targetSession,
		Hop:         q.FromHop + 1,
		Status:      "queued_for_open",
	}
	l.mu.Unlock()
	l.persist()
}

// PrependPending 在投递失败或中途受阻时把未投递的队列项按原序放回待打开队列头部。
func (l *PeerLedger) PrependPending(targetSession string, items []QueuedPeerMessage) {
	if l == nil || targetSession == "" || len(items) == 0 {
		return
	}
	l.mu.Lock()
	existing := l.pending[targetSession]
	combined := make([]QueuedPeerMessage, 0, len(items)+len(existing))
	combined = append(combined, items...)
	combined = append(combined, existing...)
	l.pending[targetSession] = combined
	l.mu.Unlock()
	l.persist()
}

// DrainPending 取出并清空某会话在台账中待打开投递的全部消息。
func (l *PeerLedger) DrainPending(sessionID string) []QueuedPeerMessage {
	if l == nil || sessionID == "" {
		return nil
	}
	l.mu.Lock()
	list := l.pending[sessionID]
	if len(list) == 0 {
		l.mu.Unlock()
		return nil
	}
	delete(l.pending, sessionID)
	l.mu.Unlock()
	l.persist()
	return list
}

// SetAlwaysDeliver 持久化某会话的「本对话始终放行」记录；rec 为零值时清除，无变更时跳过落盘。
func (l *PeerLedger) SetAlwaysDeliver(sessionID string, rec AlwaysDeliverRecord) {
	if l == nil || sessionID == "" {
		return
	}
	l.mu.Lock()
	cur, existed := l.alwaysDeliver[sessionID]
	if rec == (AlwaysDeliverRecord{}) {
		if !existed {
			l.mu.Unlock()
			return
		}
		delete(l.alwaysDeliver, sessionID)
	} else {
		if existed && cur == rec {
			l.mu.Unlock()
			return
		}
		l.alwaysDeliver[sessionID] = rec
	}
	l.mu.Unlock()
	l.persist()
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
func (l *PeerLedger) ClearAlwaysDeliver(sessionID string) {
	l.SetAlwaysDeliver(sessionID, AlwaysDeliverRecord{})
}

func (l *PeerLedger) persist() {
	if l.path == "" {
		return
	}
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	l.mu.RLock()
	raw := l.marshalLocked()
	l.mu.RUnlock()
	if len(raw) == 0 {
		return
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o700)
	_ = atomicfile.Write(l.path, raw, 0o600)
}

func (l *PeerLedger) marshalLocked() []byte {
	disk := peerLedgerFile{
		Entries:       make([]PeerLedgerEntry, 0, len(l.order)),
		Pending:       l.pending,
		AlwaysDeliver: l.alwaysDeliver,
	}
	for _, id := range l.order {
		if e, ok := l.entries[id]; ok {
			disk.Entries = append(disk.Entries, e)
		}
	}
	raw, err := json.Marshal(disk)
	if err != nil {
		return nil
	}
	return raw
}
