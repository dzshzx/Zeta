// Package settings 读写桌面版的设置：%APPDATA%\Zeta 下的 JSON 文件。
//
// 文件格式：一个 JSON 对象，每项是 {"t":类型,"v":值}，类型是 s（字符串）、i、l（整数：i 是 32 位，l 是 64 位）、
// f（小数）、b（真假）、set（字符串数组）。不是这个样子的项读的时候跳过。键和取值和手机版的设置一样（app/.../core/Settings.kt），
// 比如设备清单 remoteHosts 是字符串类型的 JSON 数组，格式见 client/sshlink 的 DecodeHosts。
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/filelock"
)

const (
	typeString = "s"
	typeInt    = "i"
	typeLong   = "l"
	typeBool   = "b"
	typeSet    = "set"
)

type entry struct {
	T string          `json:"t"`
	V json.RawMessage `json:"v"`
}

// Store 是一个设置文件：整份在内存里，改一项就整份重写（先写临时文件再换名，写到一半断电也不坏）。
// 认不得的项原样留着，别的版本存的、这一版不用的设置不丢。哪个 goroutine 上读写都行。
type Store struct {
	path       string
	mu         sync.Mutex
	items      map[string]entry
	unreadable error
	loadErr    error
	dirty      bool
}

// Open 打开设置文件 path。文件不在是空的设置；读不了或坏了也给一份空的 Store，同时返回原因。原文件不拿空的盖掉
// （设备清单、草稿只有这一份）：坏了的挪成旁边的 path.bad-<时间> 留着，之后照常写新的一份；读不了、挪不走的，这次运行里
// 写它的调用都报错。
func Open(path string) (*Store, error) {
	s := &Store{path: path, items: map[string]entry{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		s.unreadable = err
		s.loadErr = err
		return s, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		if err == nil {
			err = errors.New("顶层不是 JSON 对象")
		}
		err = fmt.Errorf("设置文件 %s 坏了：%w", path, err)
		kept := path + ".bad-" + time.Now().Format("20060102-150405")
		moveErr := filelock.WithFileLock(storeLockPath(path), func() error {
			return os.Rename(path, kept)
		})
		if moveErr != nil {
			s.unreadable = err
			joined := errors.Join(err, moveErr)
			s.loadErr = joined
			return s, joined
		}
		wrapped := fmt.Errorf("%w（原文件留在 %s）", err, kept)
		s.loadErr = wrapped
		return s, wrapped
	}
	if _, err := parseSchemaVersion(raw); err != nil {
		s.unreadable = err
		s.loadErr = err
		return s, err
	}
	for key, value := range raw {
		var e entry
		if json.Unmarshal(value, &e) == nil && e.T != "" && e.V != nil {
			s.items[key] = e
		}
	}
	return s, nil
}

// LoadError 返回打开设置文件时的错误（损坏或不可读）；正常打开或文件不存在时为 nil。
func (s *Store) LoadError() error {
	s.mu.Lock()
	err := s.loadErr
	s.mu.Unlock()
	return err
}

// ClearLoadError 在用户主动成功重写有效数据后清除启动加载降级标记；不可读或仍有未落盘写入时不清除。
func (s *Store) ClearLoadError() {
	s.mu.Lock()
	if s.unreadable == nil && !s.dirty {
		s.loadErr = nil
	}
	s.mu.Unlock()
}

func (s *Store) value(key string, v any, types ...string) bool {
	s.mu.Lock()
	e, ok := s.items[key]
	s.mu.Unlock()
	if !ok {
		return false
	}
	for _, t := range types {
		if e.T == t {
			return json.Unmarshal(e.V, v) == nil
		}
	}
	return false
}

// String 是字符串项 key；没有时 ok 为 false。
func (s *Store) String(key string) (v string, ok bool) {
	ok = s.value(key, &v, typeString)
	return v, ok
}

// StringOr 是字符串项 key；没有或读不出时是 def。
func (s *Store) StringOr(key, def string) string {
	if v, ok := s.String(key); ok {
		return v
	}
	return def
}

// Bool 是真假项 key。
func (s *Store) Bool(key string) (v bool, ok bool) {
	ok = s.value(key, &v, typeBool)
	return v, ok
}

// BoolOr 是真假项 key；没有或读不出时是 def。
func (s *Store) BoolOr(key string, def bool) bool {
	if v, ok := s.Bool(key); ok {
		return v
	}
	return def
}

// Int 是整数项 key（i、l 两种都算）。
func (s *Store) Int(key string) (v int64, ok bool) {
	ok = s.value(key, &v, typeInt, typeLong)
	return v, ok
}

// IntOr 是整数项 key；没有或读不出时是 def。
func (s *Store) IntOr(key string, def int64) int64 {
	if v, ok := s.Int(key); ok {
		return v
	}
	return def
}

// Strings 是字符串集合项 key，按文件里的先后。
func (s *Store) Strings(key string) (v []string, ok bool) {
	ok = s.value(key, &v, typeSet)
	return v, ok
}

// StringsOr 是字符串集合项 key；没有或读不出时是 def。
func (s *Store) StringsOr(key string, def []string) []string {
	if v, ok := s.Strings(key); ok {
		return v
	}
	return def
}

// SetString 存字符串项。
func (s *Store) SetString(key, v string) error { return s.put(key, typeString, v) }

// SetBool 存真假项。
func (s *Store) SetBool(key string, v bool) error { return s.put(key, typeBool, v) }

// SetInt 存 32 位整数项（i）。
func (s *Store) SetInt(key string, v int) error { return s.put(key, typeInt, v) }

// SetLong 存 64 位整数项（l）。
func (s *Store) SetLong(key string, v int64) error { return s.put(key, typeLong, v) }

// SetStrings 存字符串集合项；nil 存成空集合。
func (s *Store) SetStrings(key string, v []string) error {
	if v == nil {
		v = []string{}
	}
	return s.put(key, typeSet, v)
}

// UpdateStrings 在锁内读出字符串集合项 key（没有或类型不对时给 fn 传 nil），用 fn 的结果换掉它并写盘。
// 读改写整个过程拿着锁，几个 goroutine 同时改同一项里的不同条目时不会互相盖掉。
func (s *Store) UpdateStrings(key string, fn func([]string) []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cur []string
	if e, ok := s.items[key]; ok && e.T == typeSet {
		_ = json.Unmarshal(e.V, &cur)
	}
	next := fn(cur)
	if next == nil {
		next = []string{}
	}
	data, err := marshal(next)
	if err != nil {
		return err
	}
	if !s.dirty && s.unreadable == nil {
		if old, ok := s.items[key]; ok && old.T == typeSet && bytes.Equal(old.V, data) {
			return nil
		}
	}
	s.items[key] = entry{T: typeSet, V: data}
	return s.save()
}

// Delete 删掉一项；本来就没有时什么也不写。
func (s *Store) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty && s.unreadable == nil {
		if _, ok := s.items[key]; !ok {
			return nil
		}
	}
	delete(s.items, key)
	return s.save()
}

func (s *Store) put(key, t string, v any) error {
	data, err := marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty && s.unreadable == nil {
		if old, ok := s.items[key]; ok && old.T == t && bytes.Equal(old.V, data) {
			return nil
		}
	}
	s.items[key] = entry{T: t, V: data}
	return s.save()
}

func (s *Store) save() error {
	if s.unreadable != nil {
		s.dirty = true
		return fmt.Errorf("设置文件 %s 打开时没读出来，这次运行不写它：%w", s.path, s.unreadable)
	}
	data, err := marshal(s.items)
	if err != nil {
		s.dirty = true
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		s.dirty = true
		return err
	}
	err = filelock.WithFileLock(storeLockPath(s.path), func() error {
		return atomicfile.WriteDurable(s.path, data, 0o644)
	})
	if err != nil {
		s.dirty = true
		return err
	}
	s.dirty = false
	return nil
}

func storeLockPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".lock")
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}
