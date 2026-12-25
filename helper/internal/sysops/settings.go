package sysops

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

type storedCoreSettings struct {
	DefaultHarness *string `json:"default_harness,omitempty"`
	AutoTitle      *bool   `json:"auto_title,omitempty"`
	NextSuggestion *bool   `json:"next_suggestion,omitempty"`
	DefaultCwd     *string `json:"default_cwd,omitempty"`
	IdleMinutes    *int    `json:"idle_minutes,omitempty"`
}

// SettingsStore 管理一台主机上的 ~/.config/<ZETA_NAME>/settings.json，并在首次读取时自动吸收旧版 idle-minutes 文件。
type SettingsStore struct {
	path           string
	legacyIdlePath string
	detectDefault  func() string

	mu       sync.Mutex
	onChange []func(prev, next sessionproto.CoreSettings)
}

// OnChange 注册主机设置变更监听；仅在 Update 实际落盘生效后调用，回调在锁外执行。
func (s *SettingsStore) OnChange(fn func(prev, next sessionproto.CoreSettings)) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	s.onChange = append(s.onChange, fn)
	s.mu.Unlock()
}

// NewSettingsStore 构造主机核心设置存储。detectDefault 可为空，为空时未显式设置默认 CLI 时使用 DefaultNewHarness()。
func NewSettingsStore(path, legacyIdlePath string, detectDefault func() string) *SettingsStore {
	return &SettingsStore{
		path:           path,
		legacyIdlePath: legacyIdlePath,
		detectDefault:  detectDefault,
	}
}

// Read 返回当前生效的主机核心设置快照。
func (s *SettingsStore) Read() (sessionproto.CoreSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.loadLocked()
	return s.snapshotLocked(stored), err
}

// Update 校验并按补丁原子更新主机核心设置；返回最新快照、是否有字段实际变动及错误。
func (s *SettingsStore) Update(patch sessionproto.CoreSettingsPatch) (sessionproto.CoreSettings, bool, error) {
	if err := validateCoreSettingsPatch(patch); err != nil {
		return sessionproto.CoreSettings{}, false, err
	}

	s.mu.Lock()
	stored, err := s.loadLocked()
	if err != nil {
		s.mu.Unlock()
		return sessionproto.CoreSettings{}, false, err
	}
	prevSnap := s.snapshotLocked(stored)
	changed := false

	changed = applyOptionalStringPatch(&stored.DefaultHarness, patch.DefaultHarness, patch.IfUnset, strings.TrimSpace) || changed
	changed = applyPtrPatch(&stored.AutoTitle, patch.AutoTitle, patch.IfUnset) || changed
	changed = applyPtrPatch(&stored.NextSuggestion, patch.NextSuggestion, patch.IfUnset) || changed
	changed = applyOptionalStringPatch(&stored.DefaultCwd, patch.DefaultCwd, patch.IfUnset, func(raw string) string {
		clean, _ := sessionproto.NormalizeDefaultCwd(raw)
		return clean
	}) || changed
	changed = applyPtrPatch(&stored.IdleMinutes, patch.IdleMinutes, patch.IfUnset) || changed

	if changed {
		if err := s.saveLocked(stored); err != nil {
			s.mu.Unlock()
			return sessionproto.CoreSettings{}, false, err
		}
		if s.legacyIdlePath != "" && stored.IdleMinutes != nil {
			_ = os.Remove(s.legacyIdlePath)
		}
	}

	nextSnap := s.snapshotLocked(stored)
	var listeners []func(prev, next sessionproto.CoreSettings)
	if changed && len(s.onChange) > 0 {
		listeners = append(listeners, s.onChange...)
	}
	s.mu.Unlock()

	for _, fn := range listeners {
		fn(prevSnap, nextSnap)
	}
	return nextSnap, changed, nil
}

func applyPtrPatch[T comparable](dst **T, src *T, ifUnset bool) bool {
	if src == nil || (ifUnset && *dst != nil) {
		return false
	}
	v := *src
	if *dst != nil && **dst == v {
		return false
	}
	*dst = &v
	return true
}

func applyOptionalStringPatch(dst **string, src *string, ifUnset bool, normalize func(string) string) bool {
	if src == nil || (ifUnset && *dst != nil && **dst != "") {
		return false
	}
	val := normalize(*src)
	if val == "" {
		if *dst == nil {
			return false
		}
		*dst = nil
		return true
	}
	if *dst != nil && **dst == val {
		return false
	}
	*dst = &val
	return true
}

func validateCoreSettingsPatch(p sessionproto.CoreSettingsPatch) error {
	if p.DefaultHarness != nil {
		val := strings.TrimSpace(*p.DefaultHarness)
		if val != "" && !sessionproto.ValidHarness(val) {
			return errors.New("不支持的默认命令行工具：" + val)
		}
	}
	if p.DefaultCwd != nil {
		if _, ok := sessionproto.NormalizeDefaultCwd(*p.DefaultCwd); !ok {
			return errors.New("默认工作目录须为以 / 开头的绝对路径")
		}
	}
	if p.IdleMinutes != nil {
		v := *p.IdleMinutes
		if v < 0 || v > sessionproto.MaxIdleMinutes {
			return locales.Err("errIdleMinutes", "max", strconv.Itoa(sessionproto.MaxIdleMinutes))
		}
	}
	return nil
}

func (s *SettingsStore) loadLocked() (storedCoreSettings, error) {
	var stored storedCoreSettings
	data, err := fsutil.ReadRegularFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return stored, err
	}
	if err == nil {
		if err := json.Unmarshal(data, &stored); err != nil {
			return storedCoreSettings{}, err
		}
		if strings.TrimSpace(string(data)) == "null" {
			return storedCoreSettings{}, errors.New("主机设置必须是 JSON 对象")
		}
		sanitizeStored(&stored)
	}
	if stored.IdleMinutes == nil && s.legacyIdlePath != "" {
		n, err := readLegacyIdleFile(s.legacyIdlePath)
		if err != nil {
			return stored, err
		}
		if n != nil {
			stored.IdleMinutes = n
			if err := s.saveLocked(stored); err == nil {
				_ = os.Remove(s.legacyIdlePath)
			}
		}
	}
	return stored, nil
}

func sanitizeStored(stored *storedCoreSettings) {
	if stored.DefaultHarness != nil {
		v := strings.TrimSpace(*stored.DefaultHarness)
		if !sessionproto.ValidHarness(v) {
			stored.DefaultHarness = nil
		} else {
			stored.DefaultHarness = &v
		}
	}
	if stored.DefaultCwd != nil {
		clean, ok := sessionproto.NormalizeDefaultCwd(*stored.DefaultCwd)
		if !ok || clean == "" {
			stored.DefaultCwd = nil
		} else {
			stored.DefaultCwd = &clean
		}
	}
	if stored.IdleMinutes != nil {
		v := *stored.IdleMinutes
		if v < 0 || v > sessionproto.MaxIdleMinutes {
			stored.IdleMinutes = nil
		}
	}
}

func readLegacyIdleFile(path string) (*int, error) {
	data, err := fsutil.ReadRegularFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 || n > sessionproto.MaxIdleMinutes {
		return nil, nil
	}
	return &n, nil
}

func (s *SettingsStore) saveLocked(stored storedCoreSettings) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o777); err != nil {
		return err
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return fsutil.WriteFileAtomic(s.path, data)
}

func (s *SettingsStore) snapshotLocked(stored storedCoreSettings) sessionproto.CoreSettings {
	out := sessionproto.DefaultCoreSettings("")
	if stored.DefaultHarness != nil {
		out.DefaultHarness = *stored.DefaultHarness
		out.DefaultHarnessSet = true
	} else if s.detectDefault != nil {
		if h, err := sessionproto.ParseHarness(s.detectDefault()); err == nil {
			out.DefaultHarness = h
		}
	}
	if stored.AutoTitle != nil {
		out.AutoTitle = *stored.AutoTitle
		out.AutoTitleSet = true
	}
	if stored.NextSuggestion != nil {
		out.NextSuggestion = *stored.NextSuggestion
		out.NextSuggestionSet = true
	}
	if stored.DefaultCwd != nil {
		out.DefaultCwd = *stored.DefaultCwd
	}
	if stored.IdleMinutes != nil {
		out.IdleMinutes = *stored.IdleMinutes
		out.IdleMinutesSet = true
	}
	return out
}
