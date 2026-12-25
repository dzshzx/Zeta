package sysops

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	thinkingTranslateKeyFilename = "thinking-translate-key"
	// MaxThinkingTranslateKeyBytes 是思维链翻译独立密钥文件的最大允许字节数（64 KiB）。
	MaxThinkingTranslateKeyBytes = 64 << 10
)

type storedCoreSettings struct {
	DefaultHarness           *string `json:"default_harness,omitempty"`
	AutoTitle                *bool   `json:"auto_title,omitempty"`
	NextSuggestion           *bool   `json:"next_suggestion,omitempty"`
	DefaultCwd               *string `json:"default_cwd,omitempty"`
	IdleMinutes              *int    `json:"idle_minutes,omitempty"`
	ThinkingTranslateEnabled *bool   `json:"thinking_translate_enabled,omitempty"`
	ThinkingTranslateBaseURL *string `json:"thinking_translate_base_url,omitempty"`
	ThinkingTranslateModel   *string `json:"thinking_translate_model,omitempty"`
	ThinkingTranslateKeyRev  uint64  `json:"thinking_translate_key_rev,omitempty"`
}

// SettingsStore 管理一台主机上的 ~/.config/<ZETA_NAME>/settings.json，并在首次读取时自动吸收旧版 idle-minutes 文件。
type SettingsStore struct {
	path           string
	legacyIdlePath string
	detectDefault  func() string

	// 包内测试钩子，用于确定性命中双写第一/第二阶段失败路径。
	writeKey     func(path string, data []byte, perm os.FileMode) error
	removeKey    func(path string) error
	saveSettings func(path string, data []byte) error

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
	snap, keyErr, err := s.ReadSnapshot()
	if err != nil {
		return snap, err
	}
	return snap, keyErr
}

// ReadSnapshot 读取当前生效的主机核心设置快照，并将 settings.json 读取失败（err）与独立密钥文件读取失败（keyErr）区分返回。
// 供主机设置查询与监听在密钥文件异常时降级下发 settings.json 快照（ThinkingTranslateHasKey=false），避免锁死无关设置与密钥覆盖/清除自愈入口。
func (s *SettingsStore) ReadSnapshot() (snap sessionproto.CoreSettings, keyErr error, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.loadLocked()
	if err != nil {
		return s.snapshotLocked(stored, false), nil, err
	}
	key, _, _, keyErr := s.readThinkingKeyRawLocked()
	if keyErr != nil {
		return s.snapshotLocked(stored, false), keyErr, nil
	}
	return s.snapshotLocked(stored, key != ""), nil, nil
}

// ReadThinkingTranslateConfig 在同一把锁下原子读取当前主机核心设置快照与独立密钥文件中的 API Key。
// API Key 仅供主机核心内存内部使用，严禁写入 settings.json、日志或任何 RPC 响应。
func (s *SettingsStore) ReadThinkingTranslateConfig() (sessionproto.CoreSettings, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.loadLocked()
	if err != nil {
		return s.snapshotLocked(stored, false), "", err
	}
	key, _, _, err := s.readThinkingKeyRawLocked()
	if err != nil {
		return s.snapshotLocked(stored, false), "", err
	}
	return s.snapshotLocked(stored, key != ""), key, nil
}

// Update 校验并按补丁原子更新主机核心设置；返回最新快照、是否有字段实际变动及错误。
func (s *SettingsStore) Update(patch sessionproto.CoreSettingsPatch) (sessionproto.CoreSettings, bool, error) {
	if err := validateCoreSettingsPatch(patch); err != nil {
		return sessionproto.CoreSettings{}, false, err
	}

	s.mu.Lock()
	locked := true
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	stored, err := s.loadLocked()
	if err != nil {
		return sessionproto.CoreSettings{}, false, err
	}
	existingKey, prevKeyBytes, keyFileExists, keyErr := s.readThinkingKeyRawLocked()
	keyPathExists := keyFileExists
	if keyErr != nil {
		if _, statErr := os.Lstat(s.thinkingKeyPath()); statErr == nil || !errors.Is(statErr, os.ErrNotExist) {
			keyPathExists = true
		}
	}
	prevSnap := s.snapshotLocked(stored, keyErr == nil && existingKey != "")

	oldBaseURL := ""
	if stored.ThinkingTranslateBaseURL != nil {
		oldBaseURL = *stored.ThinkingTranslateBaseURL
	}
	nextBaseURL := oldBaseURL
	if patch.ThinkingTranslateBaseURL != nil && !(patch.IfUnset && oldBaseURL != "") {
		nextBaseURL = strings.TrimSpace(*patch.ThinkingTranslateBaseURL)
	}
	willApplyKey := patch.ThinkingTranslateAPIKey != nil && !(patch.IfUnset && keyErr == nil && existingKey != "")
	originChanged := nextBaseURL != "" && !openaiclient.SameOrigin(oldBaseURL, nextBaseURL)
	if originChanged && !willApplyKey && (existingKey != "" || (keyErr != nil && keyPathExists)) {
		return sessionproto.CoreSettings{}, false, locales.Err("errThinkingTranslateOriginKeyRequired")
	}
	// 无法确认现有密钥状态时，IfUnset 不得盲目覆盖不可读密钥文件；
	// 显式写/删密钥（自愈）及无关设置更新允许继续，换源站已在上方 originChanged 拦截。
	if keyErr != nil && patch.ThinkingTranslateAPIKey != nil && patch.IfUnset {
		return sessionproto.CoreSettings{}, false, keyErr
	}

	type keyOp int
	const (
		keyOpNone keyOp = iota
		keyOpWrite
		keyOpDelete
	)
	op := keyOpNone
	var newKey string
	finalHasKey := keyErr == nil && existingKey != ""
	keyChanged := false
	if willApplyKey {
		newKey = strings.TrimSpace(*patch.ThinkingTranslateAPIKey)
		if newKey == "" {
			if keyPathExists {
				op = keyOpDelete
				keyChanged = true
			}
			finalHasKey = false
		} else {
			if keyErr != nil || !keyFileExists || newKey != existingKey {
				op = keyOpWrite
				keyChanged = true
			}
			finalHasKey = true
		}
	}

	changed := false
	changed = applyOptionalStringPatch(&stored.DefaultHarness, patch.DefaultHarness, patch.IfUnset, strings.TrimSpace) || changed
	changed = applyPtrPatch(&stored.AutoTitle, patch.AutoTitle, patch.IfUnset) || changed
	changed = applyPtrPatch(&stored.NextSuggestion, patch.NextSuggestion, patch.IfUnset) || changed
	changed = applyOptionalStringPatch(&stored.DefaultCwd, patch.DefaultCwd, patch.IfUnset, func(raw string) string {
		clean, _ := sessionproto.NormalizeDefaultCwd(raw)
		return clean
	}) || changed
	changed = applyPtrPatch(&stored.IdleMinutes, patch.IdleMinutes, patch.IfUnset) || changed
	changed = applyPtrPatch(&stored.ThinkingTranslateEnabled, patch.ThinkingTranslateEnabled, patch.IfUnset) || changed
	changed = applyOptionalStringPatch(&stored.ThinkingTranslateBaseURL, patch.ThinkingTranslateBaseURL, patch.IfUnset, strings.TrimSpace) || changed
	changed = applyOptionalStringPatch(&stored.ThinkingTranslateModel, patch.ThinkingTranslateModel, patch.IfUnset, strings.TrimSpace) || changed

	if keyChanged {
		stored.ThinkingTranslateKeyRev++
		changed = true
	}

	// 双写顺序：先原子写/删 0o600 密钥文件，成功后再写 settings.json，避免留下新端点配旧密钥的半更新状态。
	switch op {
	case keyOpWrite:
		if err := s.writeKeyFile(s.thinkingKeyPath(), []byte(newKey), 0o600); err != nil {
			return sessionproto.CoreSettings{}, false, err
		}
	case keyOpDelete:
		if err := s.removeKeyFile(s.thinkingKeyPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return sessionproto.CoreSettings{}, false, err
		}
	}

	if changed {
		if err := s.saveLocked(stored); err != nil {
			if op != keyOpNone && keyErr == nil {
				var rollbackErr error
				if keyFileExists {
					rollbackErr = s.writeKeyFile(s.thinkingKeyPath(), prevKeyBytes, 0o600)
				} else if rmErr := s.removeKeyFile(s.thinkingKeyPath()); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
					rollbackErr = rmErr
				}
				if rollbackErr != nil {
					return sessionproto.CoreSettings{}, false, errors.Join(err, rollbackErr)
				}
			}
			return sessionproto.CoreSettings{}, false, err
		}
		if s.legacyIdlePath != "" && stored.IdleMinutes != nil {
			_ = os.Remove(s.legacyIdlePath)
		}
	}

	nextSnap := s.snapshotLocked(stored, finalHasKey)
	var listeners []func(prev, next sessionproto.CoreSettings)
	if changed && len(s.onChange) > 0 {
		listeners = append(listeners, s.onChange...)
	}
	locked = false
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

// ValidateThinkingTranslateEndpoint 校验思维链翻译的 BaseURL 与模型名；
// allowEmpty 为 true 时忽略空值（用于局部补丁），为 false 时要求两者均非空且合法。
func ValidateThinkingTranslateEndpoint(baseURL, model string, allowEmpty bool) error {
	if val := strings.TrimSpace(baseURL); val != "" || !allowEmpty {
		if err := openaiclient.ValidateBaseURL(val); err != nil {
			return locales.Err("errThinkingTranslateBaseURL")
		}
	}
	if val := strings.TrimSpace(model); val != "" || !allowEmpty {
		if err := openaiclient.ValidateModel(val); err != nil {
			return locales.Err("errThinkingTranslateModel")
		}
	}
	return nil
}

// ValidateThinkingTranslateAPIKey 去除首尾空白并校验思维链翻译 API Key 的长度与字符合法性。
func ValidateThinkingTranslateAPIKey(raw string) (string, error) {
	val := strings.TrimSpace(raw)
	if len(val) > MaxThinkingTranslateKeyBytes {
		return "", locales.Err("errThinkingTranslateKeyTooLong")
	}
	if err := openaiclient.ValidateAPIKey(val); err != nil {
		return "", locales.Err("errThinkingTranslateAPIKey")
	}
	return val, nil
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
	var baseURL, model string
	if p.ThinkingTranslateBaseURL != nil {
		baseURL = *p.ThinkingTranslateBaseURL
	}
	if p.ThinkingTranslateModel != nil {
		model = *p.ThinkingTranslateModel
	}
	if err := ValidateThinkingTranslateEndpoint(baseURL, model, true); err != nil {
		return err
	}
	if p.ThinkingTranslateAPIKey != nil {
		if _, err := ValidateThinkingTranslateAPIKey(*p.ThinkingTranslateAPIKey); err != nil {
			return err
		}
	}
	return nil
}

func (s *SettingsStore) writeKeyFile(path string, data []byte, perm os.FileMode) error {
	if s.writeKey != nil {
		return s.writeKey(path, data, perm)
	}
	return atomicfile.Write(path, data, perm)
}

func (s *SettingsStore) removeKeyFile(path string) error {
	if s.removeKey != nil {
		return s.removeKey(path)
	}
	return os.Remove(path)
}

func (s *SettingsStore) thinkingKeyPath() string {
	if s.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.path), thinkingTranslateKeyFilename)
}

func (s *SettingsStore) readThinkingKeyRawLocked() (string, []byte, bool, error) {
	p := s.thinkingKeyPath()
	if p == "" {
		return "", nil, false, nil
	}
	data, err := fsutil.ReadRegularFileLimit(p, MaxThinkingTranslateKeyBytes)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	return strings.TrimSpace(string(data)), data, true, nil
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
	if stored.ThinkingTranslateBaseURL != nil {
		v := strings.TrimSpace(*stored.ThinkingTranslateBaseURL)
		if v == "" || openaiclient.ValidateBaseURL(v) != nil {
			stored.ThinkingTranslateBaseURL = nil
		} else {
			stored.ThinkingTranslateBaseURL = &v
		}
	}
	if stored.ThinkingTranslateModel != nil {
		v := strings.TrimSpace(*stored.ThinkingTranslateModel)
		if v == "" || openaiclient.ValidateModel(v) != nil {
			stored.ThinkingTranslateModel = nil
		} else {
			stored.ThinkingTranslateModel = &v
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
	if s.saveSettings != nil {
		return s.saveSettings(s.path, data)
	}
	return fsutil.WriteFileAtomic(s.path, data)
}

func (s *SettingsStore) snapshotLocked(stored storedCoreSettings, hasKey bool) sessionproto.CoreSettings {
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
	if stored.ThinkingTranslateEnabled != nil {
		out.ThinkingTranslateEnabled = *stored.ThinkingTranslateEnabled
	}
	if stored.ThinkingTranslateBaseURL != nil {
		out.ThinkingTranslateBaseURL = *stored.ThinkingTranslateBaseURL
	}
	if stored.ThinkingTranslateModel != nil {
		out.ThinkingTranslateModel = *stored.ThinkingTranslateModel
	}
	out.ThinkingTranslateHasKey = hasKey
	out.ThinkingTranslateKeyRev = stored.ThinkingTranslateKeyRev
	return out
}
