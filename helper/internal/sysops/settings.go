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
	DefaultHarness     *string `json:"default_harness,omitempty"`
	AutoTitle          *bool   `json:"auto_title,omitempty"`
	AutoCompactPercent *int    `json:"auto_compact_percent,omitempty"`
	DefaultCwd         *string `json:"default_cwd,omitempty"`
	IdleMinutes        *int    `json:"idle_minutes,omitempty"`
}

// SettingsStore 管理一台主机上的 ~/.config/<ZETA_NAME>/settings.json，并在首次读取时自动吸收旧版 idle-minutes 文件。
type SettingsStore struct {
	path           string
	legacyIdlePath string
	detectDefault  func() string

	mu sync.Mutex
}

// NewSettingsStore 构造主机核心设置存储。detectDefault 可为空，为空时未显式设置默认 CLI 时回退 claude。
func NewSettingsStore(path, legacyIdlePath string, detectDefault func() string) *SettingsStore {
	return &SettingsStore{
		path:           path,
		legacyIdlePath: legacyIdlePath,
		detectDefault:  detectDefault,
	}
}

// Read 返回当前生效的主机核心设置快照。
func (s *SettingsStore) Read() sessionproto.CoreSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := s.loadLocked(true)
	return s.snapshotLocked(stored)
}

// Update 校验并按补丁原子更新主机核心设置；返回最新快照、是否有字段实际变动及错误。
func (s *SettingsStore) Update(patch sessionproto.CoreSettingsPatch) (sessionproto.CoreSettings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := validateCoreSettingsPatch(patch); err != nil {
		return sessionproto.CoreSettings{}, false, err
	}

	stored := s.loadLocked(true)
	changed := false

	if patch.DefaultHarness != nil {
		if !patch.IfUnset || stored.DefaultHarness == nil {
			val := strings.TrimSpace(*patch.DefaultHarness)
			if val == "" {
				if stored.DefaultHarness != nil {
					stored.DefaultHarness = nil
					changed = true
				}
			} else if stored.DefaultHarness == nil || *stored.DefaultHarness != val {
				v := val
				stored.DefaultHarness = &v
				changed = true
			}
		}
	}

	if patch.AutoTitle != nil {
		if !patch.IfUnset || stored.AutoTitle == nil {
			v := *patch.AutoTitle
			if stored.AutoTitle == nil || *stored.AutoTitle != v {
				stored.AutoTitle = &v
				changed = true
			}
		}
	}

	if patch.AutoCompactPercent != nil {
		if !patch.IfUnset || stored.AutoCompactPercent == nil {
			v := *patch.AutoCompactPercent
			if stored.AutoCompactPercent == nil || *stored.AutoCompactPercent != v {
				stored.AutoCompactPercent = &v
				changed = true
			}
		}
	}

	if patch.DefaultCwd != nil {
		if !patch.IfUnset || stored.DefaultCwd == nil || *stored.DefaultCwd == "" {
			clean, _ := sessionproto.NormalizeDefaultCwd(*patch.DefaultCwd)
			if clean == "" {
				if stored.DefaultCwd != nil {
					stored.DefaultCwd = nil
					changed = true
				}
			} else if stored.DefaultCwd == nil || *stored.DefaultCwd != clean {
				v := clean
				stored.DefaultCwd = &v
				changed = true
			}
		}
	}

	if patch.IdleMinutes != nil {
		if !patch.IfUnset || stored.IdleMinutes == nil {
			v := *patch.IdleMinutes
			if stored.IdleMinutes == nil || *stored.IdleMinutes != v {
				stored.IdleMinutes = &v
				changed = true
			}
		}
	}

	if changed {
		if err := s.saveLocked(stored); err != nil {
			return sessionproto.CoreSettings{}, false, err
		}
		if s.legacyIdlePath != "" && stored.IdleMinutes != nil {
			_ = os.Remove(s.legacyIdlePath)
		}
	}

	return s.snapshotLocked(stored), changed, nil
}

func validateCoreSettingsPatch(p sessionproto.CoreSettingsPatch) error {
	if p.DefaultHarness != nil {
		val := strings.TrimSpace(*p.DefaultHarness)
		if val != "" && !sessionproto.ValidHarness(val) {
			return errors.New("不支持的默认命令行工具：" + val)
		}
	}
	if p.AutoCompactPercent != nil {
		v := *p.AutoCompactPercent
		if v < 0 || v > sessionproto.MaxCompactPercent {
			return errors.New("自动压缩触发百分比须在 0～100 之间")
		}
	}
	if p.DefaultCwd != nil {
		if _, ok := sessionproto.NormalizeDefaultCwd(*p.DefaultCwd); !ok {
			return errors.New("默认工作目录须为以 / 开头的绝对路径")
		}
	}
	if p.IdleMinutes != nil {
		v := *p.IdleMinutes
		if v < 0 || v > MaxIdleMinutes {
			return locales.Err("errIdleMinutes", "max", strconv.Itoa(MaxIdleMinutes))
		}
	}
	return nil
}

func (s *SettingsStore) loadLocked(migrateLegacy bool) storedCoreSettings {
	var stored storedCoreSettings
	if data, err := os.ReadFile(s.path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		_ = json.Unmarshal(data, &stored)
		sanitizeStored(&stored)
	}
	if stored.IdleMinutes == nil && s.legacyIdlePath != "" {
		if n, ok := readLegacyIdleFile(s.legacyIdlePath); ok {
			stored.IdleMinutes = &n
			if migrateLegacy {
				if err := s.saveLocked(stored); err == nil {
					_ = os.Remove(s.legacyIdlePath)
				}
			}
		}
	}
	return stored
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
	if stored.AutoCompactPercent != nil {
		v := *stored.AutoCompactPercent
		if v < 0 || v > sessionproto.MaxCompactPercent {
			stored.AutoCompactPercent = nil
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
		if v < 0 || v > MaxIdleMinutes {
			stored.IdleMinutes = nil
		}
	}
}

func readLegacyIdleFile(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 || n > MaxIdleMinutes {
		return 0, false
	}
	return n, true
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
	out := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessClaude,
		AutoTitle:      true,
		IdleMinutes:    DefaultIdleMinutes,
	}
	if stored.DefaultHarness != nil {
		out.DefaultHarness = *stored.DefaultHarness
		out.DefaultHarnessSet = true
	} else if s.detectDefault != nil {
		out.DefaultHarness = sessionproto.NormalizeHarness(s.detectDefault())
	}
	if stored.AutoTitle != nil {
		out.AutoTitle = *stored.AutoTitle
		out.AutoTitleSet = true
	}
	if stored.AutoCompactPercent != nil {
		out.AutoCompactPercent = *stored.AutoCompactPercent
		out.AutoCompactPercentSet = true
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
