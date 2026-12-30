// Package readstate 维护跨设备同步的主机权威会话已读水位存储（read_state.json）与 readstate.* RPC 处理器。
package readstate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/filelock"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	schemaVersion = 1
	updateType    = "readstate.update"
)

// ErrBadSession 表示请求携带了非法会话标识。
var ErrBadSession = errors.New("bad session id")

type filePayload struct {
	Version int                                    `json:"version"`
	Entries map[string]sessionproto.ReadStateEntry `json:"entries"`
}

// Store 管理 read_state.json 并向订阅 readstate.watch 的客户端推送 O(1) 增量/全量状态。
//
// 锁顺序固定为 sendMu -> filelock -> mu（极短）-> watchMu（极短），发送消息时不持有 mu 或 watchMu；
// sendMu 串行化「落盘 + 广播」与「订阅登记 + 首推全量快照」，保证订阅方不会用旧全量覆盖新增量。
type Store struct {
	path string

	sendMu sync.Mutex

	mu      sync.Mutex
	entries map[string]sessionproto.ReadStateEntry

	watchMu  sync.Mutex
	watchers map[*core.Client]struct{}
}

// New 创建并从 path 预加载已读水位表；文件不存在时从空表启动，损坏或版本不识别时记录日志但不中断核心启动。
func New(path string) *Store {
	s := &Store{
		path:     path,
		entries:  map[string]sessionproto.ReadStateEntry{},
		watchers: map[*core.Client]struct{}{},
	}
	if path == "" {
		return s
	}
	loaded, err := readFile(path)
	if err == nil {
		s.entries = loaded
		return s
	}
	if !errors.Is(err, fs.ErrNotExist) {
		log.Printf("读取已读状态文件 %s 失败：%v", path, err)
	}
	return s
}

// MergeEntry 对同一会话的两条已读状态执行单调格合并：
// TurnEnd 取较大值并保留对应 TurnOutcome/TurnPreview；SeenAt 取较大值；已全部读完时清空 TurnPreview。
func MergeEntry(a, b sessionproto.ReadStateEntry) sessionproto.ReadStateEntry {
	out := a
	if b.TurnEnd > out.TurnEnd {
		out.TurnEnd = b.TurnEnd
		out.TurnOutcome = b.TurnOutcome
		out.TurnPreview = b.TurnPreview
	} else if b.TurnEnd == out.TurnEnd {
		if out.TurnOutcome == "" {
			out.TurnOutcome = b.TurnOutcome
		}
		if out.TurnPreview == "" {
			out.TurnPreview = b.TurnPreview
		}
	}
	if b.SeenAt > out.SeenAt {
		out.SeenAt = b.SeenAt
	}
	if out.TurnEnd > 0 && out.SeenAt >= out.TurnEnd {
		out.TurnPreview = ""
	}
	return out
}

// Get 返回内存中缓存的当前会话水位。
func (s *Store) Get(session string) sessionproto.ReadStateEntry {
	if s == nil || !fsutil.IsSessionID(session) {
		return sessionproto.ReadStateEntry{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[session]
}

// RecordTurnFinish 记录一次非停止回合的完成水位，保证 TurnEnd 严格大于先前 TurnEnd 与 SeenAt。
func (s *Store) RecordTurnFinish(session string, nowMs int64, outcome, preview string) (sessionproto.ReadStateEntry, bool) {
	if s == nil || !fsutil.IsSessionID(session) || outcome == "" || outcome == sessionproto.TurnOutcomeStopped {
		return sessionproto.ReadStateEntry{}, false
	}
	entry, changed, err := s.mutate(session, func(entries map[string]sessionproto.ReadStateEntry) (sessionproto.ReadStateEntry, bool) {
		prev := entries[session]
		turnEnd := max(nowMs, prev.TurnEnd+1, prev.SeenAt+1)
		next := MergeEntry(prev, sessionproto.ReadStateEntry{
			TurnEnd:     turnEnd,
			TurnOutcome: outcome,
			TurnPreview: preview,
		})
		entries[session] = next
		return next, true
	})
	if err != nil {
		log.Printf("写入回合完成已读状态失败（%s）：%v", session, err)
		return sessionproto.ReadStateEntry{}, false
	}
	return entry, changed
}

// MarkRead 将会话的已读水位单调推进至 min(upTo, TurnEnd)；未变化或无受跟踪回合时为安全空操作。
func (s *Store) MarkRead(session string, upTo int64) (sessionproto.ReadStateEntry, bool) {
	entry, changed, err := s.markRead(session, upTo)
	if err != nil {
		log.Printf("写入会话已读水位失败（%s）：%v", session, err)
		return sessionproto.ReadStateEntry{}, false
	}
	return entry, changed
}

func (s *Store) markRead(session string, upTo int64) (sessionproto.ReadStateEntry, bool, error) {
	if s == nil || !fsutil.IsSessionID(session) {
		return sessionproto.ReadStateEntry{}, false, ErrBadSession
	}
	if upTo <= 0 {
		return s.Get(session), false, nil
	}
	return s.mutate(session, func(entries map[string]sessionproto.ReadStateEntry) (sessionproto.ReadStateEntry, bool) {
		prev := entries[session]
		if prev.TurnEnd == 0 {
			return prev, false
		}
		if upTo > prev.TurnEnd {
			upTo = prev.TurnEnd
		}
		if upTo <= prev.SeenAt {
			return prev, false
		}
		next := MergeEntry(prev, sessionproto.ReadStateEntry{SeenAt: upTo})
		entries[session] = next
		return next, true
	})
}

// MarkArchived 在会话归档时将其当前未读回合标记为已读。
func (s *Store) MarkArchived(session string) {
	if s == nil || !fsutil.IsSessionID(session) {
		return
	}
	_, _, err := s.mutate(session, func(entries map[string]sessionproto.ReadStateEntry) (sessionproto.ReadStateEntry, bool) {
		prev := entries[session]
		if !prev.IsUnread() {
			return prev, false
		}
		next := MergeEntry(prev, sessionproto.ReadStateEntry{SeenAt: prev.TurnEnd})
		entries[session] = next
		return next, true
	})
	if err != nil {
		log.Printf("归档同步已读状态失败（%s）：%v", session, err)
	}
}

// Forget 在会话删除时移除其水位记录并推送 remove 增量。
// 变异始终以文件锁内最新磁盘内容为准，不回填旧内存条目，避免跨实例或重启后复活已删会话。
func (s *Store) Forget(session string) {
	if s == nil || !fsutil.IsSessionID(session) {
		return
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()

	var removed bool
	err := s.withLockedEntries(func(entries map[string]sessionproto.ReadStateEntry) (bool, error) {
		if _, ok := entries[session]; !ok {
			return false, nil
		}
		delete(entries, session)
		removed = true
		return true, nil
	})
	if err != nil {
		log.Printf("删除会话已读状态失败（%s）：%v", session, err)
		return
	}
	if !removed {
		return
	}
	s.broadcast(sessionproto.ReadStateUpdate{
		Type:   updateType,
		Full:   false,
		Remove: []string{session},
	})
}

// Request 处理 readstate.watch、readstate.unwatch 与 readstate.mark_read。
func (s *Store) Request(c *core.Client, r core.Request) (any, error) {
	switch r.Method {
	case "readstate.watch":
		s.sendMu.Lock()
		if c != nil {
			s.watchMu.Lock()
			s.watchers[c] = struct{}{}
			s.watchMu.Unlock()
		}
		s.mu.Lock()
		snapshot := maps.Clone(s.entries)
		s.mu.Unlock()
		if c != nil {
			_ = c.Send(sessionproto.ReadStateUpdate{
				Type:    updateType,
				Full:    true,
				Entries: snapshot,
			})
		}
		s.sendMu.Unlock()
		return nil, nil
	case "readstate.unwatch":
		s.Gone(c)
		return nil, nil
	case "readstate.mark_read":
		var p struct {
			Session string `json:"session"`
			UpTo    int64  `json:"up_to"`
		}
		if err := json.Unmarshal(r.Raw, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
		entry, _, err := s.markRead(p.Session, p.UpTo)
		if err != nil {
			return nil, err
		}
		return entry, nil
	default:
		return nil, errors.New("unknown method: " + r.Method)
	}
}

// Gone 移除断开的订阅连接。
func (s *Store) Gone(c *core.Client) {
	if s == nil || c == nil {
		return
	}
	s.watchMu.Lock()
	delete(s.watchers, c)
	s.watchMu.Unlock()
}

// Idle 恒返回 true，订阅连接不阻止闲置核心退出。
func (s *Store) Idle() bool { return true }

func (s *Store) mutate(session string, fn func(entries map[string]sessionproto.ReadStateEntry) (sessionproto.ReadStateEntry, bool)) (sessionproto.ReadStateEntry, bool, error) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()

	var (
		next    sessionproto.ReadStateEntry
		changed bool
	)
	err := s.withLockedEntries(func(entries map[string]sessionproto.ReadStateEntry) (bool, error) {
		next, changed = fn(entries)
		return changed, nil
	})
	if err != nil {
		return sessionproto.ReadStateEntry{}, false, err
	}
	if changed {
		s.broadcast(sessionproto.ReadStateUpdate{
			Type:    updateType,
			Full:    false,
			Entries: map[string]sessionproto.ReadStateEntry{session: next},
		})
	}
	return next, changed, nil
}

func (s *Store) withLockedEntries(edit func(entries map[string]sessionproto.ReadStateEntry) (bool, error)) error {
	if s.path == "" {
		s.mu.Lock()
		entries := maps.Clone(s.entries)
		s.mu.Unlock()
		if entries == nil {
			entries = map[string]sessionproto.ReadStateEntry{}
		}
		dirty, err := edit(entries)
		if err != nil {
			return err
		}
		if dirty {
			s.mu.Lock()
			s.entries = entries
			s.mu.Unlock()
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return filelock.WithFileLockContext(context.Background(), s.path+".lock", func() error {
		entries, err := readFile(s.path)
		if errors.Is(err, fs.ErrNotExist) {
			entries = map[string]sessionproto.ReadStateEntry{}
		} else if err != nil {
			return err
		}
		dirty, err := edit(entries)
		if err != nil {
			return err
		}
		if dirty {
			data, err := json.Marshal(filePayload{
				Version: schemaVersion,
				Entries: entries,
			})
			if err != nil {
				return err
			}
			if err := atomicfile.Write(s.path, data, 0o600); err != nil {
				return err
			}
		}
		s.mu.Lock()
		s.entries = entries
		s.mu.Unlock()
		return nil
	})
}

func (s *Store) broadcast(msg sessionproto.ReadStateUpdate) {
	s.watchMu.Lock()
	if len(s.watchers) == 0 {
		s.watchMu.Unlock()
		return
	}
	targets := make([]*core.Client, 0, len(s.watchers))
	for c := range s.watchers {
		targets = append(targets, c)
	}
	s.watchMu.Unlock()
	_ = core.SendAll(targets, msg)
}

func readFile(path string) (map[string]sessionproto.ReadStateEntry, error) {
	data, err := fsutil.ReadRegularFile(path)
	if err != nil {
		return nil, err
	}
	var payload filePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	if payload.Version != schemaVersion {
		return nil, fmt.Errorf("unsupported read_state version %d", payload.Version)
	}
	out := make(map[string]sessionproto.ReadStateEntry, len(payload.Entries))
	for id, entry := range payload.Entries {
		if !fsutil.IsSessionID(id) || entry.Empty() {
			continue
		}
		out[id] = MergeEntry(sessionproto.ReadStateEntry{}, entry)
	}
	return out, nil
}
