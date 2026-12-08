package conv

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"sync"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// EffortStore 按会话号持久化用户在 Zeta 中显式覆盖的思考强度（session -> level），与历史记录里实际运行的默认档位区分。
// 未显式覆盖或已恢复默认的会话不记录。多个对话 goroutine 共用同一份，自带锁。
type EffortStore struct {
	path  string
	mu    sync.Mutex
	known map[string]string
}

// LoadEffortStore 读取 path 处的显式思考强度覆盖表。文件不存在或不可读时按空表使用，同时返回错误原因。
func LoadEffortStore(path string) (*EffortStore, error) {
	s := &EffortStore{path: path, known: map[string]string{}}
	known, err := readEffortStore(path)
	if known != nil {
		s.known = known
	}
	return s, err
}

func readEffortStore(path string) (map[string]string, error) {
	if path == "" {
		return map[string]string{}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	known := map[string]string{}
	if err := json.Unmarshal(data, &known); err != nil {
		return nil, err
	}
	if known == nil {
		known = map[string]string{}
	}
	for id, lv := range known {
		if id == "" || !slices.Contains(sessionproto.KnownEffortLevels, lv) {
			delete(known, id)
		}
	}
	return known, nil
}

// Get 返回会话 session 持久化的显式思考强度覆盖；未覆盖时返回空串。
func (s *EffortStore) Get(session string) string {
	if s == nil || session == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.known[session]
}

// Set 记录或清除会话 session 的显式思考强度覆盖；level 为空时删除记录。与现值一致时不写盘。
func (s *EffortStore) Set(session, level string) error {
	if s == nil || session == "" {
		return nil
	}
	if level != "" && !slices.Contains(sessionproto.KnownEffortLevels, level) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.known[session] == level {
		return nil
	}
	if fresh, err := readEffortStore(s.path); err == nil {
		s.known = fresh
	}
	if level == "" {
		delete(s.known, session)
	} else {
		s.known[session] = level
	}
	if s.path == "" {
		return nil
	}
	data, err := json.Marshal(s.known)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, data, 0o600)
}

// Delete 删除已删除会话的显式思考强度记录。
func (s *EffortStore) Delete(sessions ...string) error {
	if s == nil || len(sessions) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, id := range sessions {
		if _, ok := s.known[id]; ok {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	if fresh, err := readEffortStore(s.path); err == nil {
		s.known = fresh
	}
	for _, id := range sessions {
		delete(s.known, id)
	}
	if s.path == "" {
		return nil
	}
	data, err := json.Marshal(s.known)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, data, 0o600)
}
