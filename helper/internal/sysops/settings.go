package sysops

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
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
	fastGUIKeysDirname           = "fastgui-keys"
	// MaxThinkingTranslateKeyBytes 是思维链翻译独立密钥文件的最大允许字节数（64 KiB）。
	MaxThinkingTranslateKeyBytes = 64 << 10
	// MaxFastGUIKeyBytes 是 FastGUI 单端点版本化密钥文件的最大允许字节数（64 KiB）。
	MaxFastGUIKeyBytes = 64 << 10
)

type storedFastGUIEndpoint struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	BaseURL         string `json:"base_url"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	KeyRev          uint64 `json:"key_rev,omitempty"`
	AllowFailover   bool   `json:"allow_failover,omitempty"`
}

type storedCoreSettings struct {
	DefaultHarness                   *string                 `json:"default_harness,omitempty"`
	AutoTitle                        *bool                   `json:"auto_title,omitempty"`
	NextSuggestion                   *bool                   `json:"next_suggestion,omitempty"`
	DefaultCwd                       *string                 `json:"default_cwd,omitempty"`
	IdleMinutes                      *int                    `json:"idle_minutes,omitempty"`
	ThinkingTranslateEnabled         *bool                   `json:"thinking_translate_enabled,omitempty"`
	ThinkingTranslateBaseURL         *string                 `json:"thinking_translate_base_url,omitempty"`
	ThinkingTranslateModel           *string                 `json:"thinking_translate_model,omitempty"`
	ThinkingTranslateReasoningEffort *string                 `json:"thinking_translate_reasoning_effort,omitempty"`
	ThinkingTranslateKeyRev          uint64                  `json:"thinking_translate_key_rev,omitempty"`
	FastGUIEnabled                   *bool                   `json:"fastgui_enabled,omitempty"`
	FastGUIActiveID                  *string                 `json:"fastgui_active_id,omitempty"`
	FastGUIEndpoints                 []storedFastGUIEndpoint `json:"fastgui_endpoints,omitempty"`
	FastGUIMaxTurns                  *int                    `json:"fastgui_max_turns,omitempty"`
}

// FastGUIEndpointInput 是新建或编辑单套 FastGUI 端点配置的输入参数。
// EndpointID 为空表示新建（由服务端生成随机安全 ID），非空表示编辑已有端点（不存在时报错拒复活）。
// APIKey 为三态只写字段：nil 沿用旧密钥（换源站且旧项 KeyRev > 0 时拒绝），"" 清空密钥，非空原子写新版本 0o600 密钥文件。
type FastGUIEndpointInput struct {
	EndpointID      string  `json:"endpoint_id,omitempty"`
	Name            string  `json:"name"`
	BaseURL         string  `json:"base_url"`
	Model           string  `json:"model"`
	ReasoningEffort string  `json:"reasoning_effort,omitempty"`
	APIKey          *string `json:"api_key,omitempty"`
	Activate        bool    `json:"activate,omitempty"`
	AllowFailover   bool    `json:"allow_failover,omitempty"`
}

// FastGUIFailoverEntry 是主机侧显式允许故障转移的单套备用端点及其已读版本密钥。
// APIKey 仅供主机核心内存使用，严禁写入日志或任何 RPC 响应。
type FastGUIFailoverEntry struct {
	Endpoint sessionproto.FastGUIEndpoint
	APIKey   string
}

// FastGUIConfig 是在单把锁下原子读取的主机级 FastGUI 运行配置（含仅限主机内存使用的激活端点及备用池 API Key）。
// API Key 严禁写入 settings.json、日志或任何 RPC 响应。
type FastGUIConfig struct {
	Settings     sessionproto.CoreSettings
	Enabled      bool
	Active       sessionproto.FastGUIEndpoint
	HasActive    bool
	APIKey       string
	Failover     []FastGUIFailoverEntry
	MaxTurns     int
	StandbyCount int
}

// FastGUITestInput 是解析 system.test_fastgui 探测目标配置的输入参数。
type FastGUITestInput struct {
	EndpointID      string
	BaseURL         *string
	APIKey          *string
	Model           *string
	ReasoningEffort *string
}

// FastGUITestResolved 是经三态 api_key 与 SameOrigin 校验后可供探测使用的完整端点配置（含仅限内存的 API Key）。
type FastGUITestResolved struct {
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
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

// OnChange 注册主机设置变更监听；仅在实际落盘生效后调用，回调在锁外执行并接收防御克隆副本。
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

// ReadSnapshot 读取当前生效的主机核心设置快照，并将 settings.json 读取失败（err）与思维链独立密钥文件读取失败（keyErr）区分返回。
// 对 FastGUI 端点：KeyRev == 0 为合法无密钥（不碰盘直置 HasKey=false）；KeyRev > 0 且版本密钥文件缺失或不可读时仅降级该条 HasKey=false 并打日志，
// 避免锁死无关设置与密钥覆盖/清除自愈入口。
func (s *SettingsStore) ReadSnapshot() (snap sessionproto.CoreSettings, keyErr error, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.loadLocked()
	if err != nil {
		return s.snapshotLocked(stored, false, nil), nil, err
	}
	fgHasKey, _, _, _ := s.probeFastGUIKeysLocked(stored.FastGUIEndpoints, "", true)
	key, _, _, keyErr := s.readThinkingKeyRawLocked()
	if keyErr != nil {
		return s.snapshotLocked(stored, false, fgHasKey), keyErr, nil
	}
	return s.snapshotLocked(stored, key != "", fgHasKey), nil, nil
}

// ReadThinkingTranslateConfig 在同一把锁下原子读取当前主机核心设置快照与独立密钥文件中的 API Key。
// 跳过无关的 FastGUI 密钥探测；API Key 仅供主机核心内存内部使用，严禁写入 settings.json、日志或任何 RPC 响应。
func (s *SettingsStore) ReadThinkingTranslateConfig() (sessionproto.CoreSettings, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.loadLocked()
	if err != nil {
		return s.snapshotLocked(stored, false, nil), "", err
	}
	key, _, _, err := s.readThinkingKeyRawLocked()
	if err != nil {
		return s.snapshotLocked(stored, false, nil), "", err
	}
	return s.snapshotLocked(stored, key != "", nil), key, nil
}

// ReadFastGUIConfig 在同一把锁下原子读取当前主机 FastGUI 配置快照与激活端点版本化密钥。
// 跳过无关的 thinking-translate-key；若当前激活端点声明了 KeyRev > 0 但对应版本密钥文件缺失或不可读，fail-closed 返回错误，绝不降级为无密钥请求。
func (s *SettingsStore) ReadFastGUIConfig() (FastGUIConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.loadLocked()
	if err != nil {
		return FastGUIConfig{Settings: s.snapshotLocked(stored, false, nil)}, err
	}
	activeID := ""
	if stored.FastGUIActiveID != nil {
		activeID = strings.TrimSpace(*stored.FastGUIActiveID)
	}
	fgHasKey, activeKey, activeHasRev, activeKeyErr := s.probeFastGUIKeysLocked(stored.FastGUIEndpoints, activeID, true)
	snap := s.snapshotLocked(stored, false, fgHasKey)
	active, hasActive := snap.ActiveFastGUIEndpoint()
	var failover []FastGUIFailoverEntry
	for _, ep := range snap.FastGUIFailoverEndpoints() {
		entry := FastGUIFailoverEntry{Endpoint: ep}
		if ep.KeyRev > 0 {
			k, readErr := s.readFastGUIKeyVersionLocked(ep.ID, ep.KeyRev)
			if readErr != nil {
				// 备用端点密钥文件损坏或缺失时仅跳过该条并打日志，绝不反杀主用。
				log.Printf("读取备用 FastGUI 端点 %q 密钥文件（v%d）失败，已从故障转移池跳过：%v", ep.ID, ep.KeyRev, readErr)
				continue
			}
			entry.APIKey = k
		}
		failover = append(failover, entry)
	}
	cfg := FastGUIConfig{
		Settings:     snap.Clone(),
		Enabled:      snap.FastGUIEnabled,
		Active:       active,
		HasActive:    hasActive,
		APIKey:       activeKey,
		Failover:     failover,
		MaxTurns:     snap.EffectiveFastGUIMaxTurns(),
		StandbyCount: snap.FastGUIStandbyCount(),
	}
	if cfg.Enabled && hasActive && activeHasRev && activeKeyErr != nil {
		log.Printf("读取激活 FastGUI 端点 %q 密钥文件（v%d）失败：%v", active.ID, active.KeyRev, activeKeyErr)
		return cfg, locales.Err("errFastGUIKeyUnavailable", "name", active.Name)
	}
	return cfg, nil
}

// ResolveFastGUITestConfig 在单把锁下解析并校验 system.test_fastgui 所需的端点配置：
// - 不传 EndpointID：按新建草稿直测，不碰盘；
// - 传入 EndpointID：校验目标存在，按该端点已存 URL 与版本化密钥执行三态 api_key 与 SameOrigin 校验。
func (s *SettingsStore) ResolveFastGUITestConfig(in FastGUITestInput) (FastGUITestResolved, error) {
	endpointID := strings.TrimSpace(in.EndpointID)
	if endpointID == "" {
		var baseURL, model, effort, apiKey string
		if in.BaseURL != nil {
			baseURL = strings.TrimSpace(*in.BaseURL)
		}
		if in.Model != nil {
			model = strings.TrimSpace(*in.Model)
		}
		if in.ReasoningEffort != nil {
			effort = strings.TrimSpace(*in.ReasoningEffort)
		}
		if in.APIKey != nil {
			var err error
			apiKey, err = ValidateFastGUIAPIKey(*in.APIKey)
			if err != nil {
				return FastGUITestResolved{}, err
			}
		}
		if err := ValidateFastGUIEndpointFields(baseURL, model, effort); err != nil {
			return FastGUITestResolved{}, err
		}
		return FastGUITestResolved{
			BaseURL:         baseURL,
			APIKey:          apiKey,
			Model:           model,
			ReasoningEffort: effort,
		}, nil
	}

	if !sessionproto.ValidFastGUIEndpointID(endpointID) {
		return FastGUITestResolved{}, locales.Err("errFastGUIEndpointID")
	}
	var draftKey string
	if in.APIKey != nil {
		var err error
		draftKey, err = ValidateFastGUIAPIKey(*in.APIKey)
		if err != nil {
			return FastGUITestResolved{}, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := s.loadLocked()
	if err != nil {
		return FastGUITestResolved{}, err
	}
	idx := findStoredFastGUIEndpoint(stored.FastGUIEndpoints, endpointID)
	if idx < 0 {
		return FastGUITestResolved{}, locales.Err("errFastGUIEndpointNotFound")
	}
	ep := stored.FastGUIEndpoints[idx]

	baseURL := ep.BaseURL
	if in.BaseURL != nil {
		baseURL = strings.TrimSpace(*in.BaseURL)
	}
	model := ep.Model
	if in.Model != nil {
		model = strings.TrimSpace(*in.Model)
	}
	effort := ep.ReasoningEffort
	if in.ReasoningEffort != nil {
		effort = strings.TrimSpace(*in.ReasoningEffort)
	}
	if err := ValidateFastGUIEndpointFields(baseURL, model, effort); err != nil {
		return FastGUITestResolved{}, err
	}

	var apiKey string
	if in.APIKey != nil {
		apiKey = draftKey
	} else if ep.KeyRev > 0 {
		if !openaiclient.SameOrigin(ep.BaseURL, baseURL) {
			return FastGUITestResolved{}, locales.Err("errFastGUIOriginKeyRequired")
		}
		key, readErr := s.readFastGUIKeyVersionLocked(ep.ID, ep.KeyRev)
		if readErr != nil {
			log.Printf("测试 FastGUI 端点 %q 读取密钥文件（v%d）失败：%v", ep.ID, ep.KeyRev, readErr)
			return FastGUITestResolved{}, locales.Err("errFastGUIKeyUnavailable", "name", ep.Name)
		}
		apiKey = key
	}

	return FastGUITestResolved{
		BaseURL:         baseURL,
		APIKey:          apiKey,
		Model:           model,
		ReasoningEffort: effort,
	}, nil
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
	if patch.FastGUIActiveID != nil && !(patch.IfUnset && stored.FastGUIActiveID != nil && *stored.FastGUIActiveID != "") {
		wantID := strings.TrimSpace(*patch.FastGUIActiveID)
		if wantID != "" && findStoredFastGUIEndpoint(stored.FastGUIEndpoints, wantID) < 0 {
			return sessionproto.CoreSettings{}, false, locales.Err("errFastGUIEndpointNotFound")
		}
	}

	existingKey, prevKeyBytes, keyFileExists, keyErr := s.readThinkingKeyRawLocked()
	keyPathExists := keyFileExists
	if keyErr != nil {
		if _, statErr := os.Lstat(s.thinkingKeyPath()); statErr == nil || !errors.Is(statErr, os.ErrNotExist) {
			keyPathExists = true
		}
	}
	fgHasKey, _, _, _ := s.probeFastGUIKeysLocked(stored.FastGUIEndpoints, "", false)
	prevSnap := s.snapshotLocked(stored, keyErr == nil && existingKey != "", fgHasKey)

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
	changed = applyOptionalStringPatch(&stored.ThinkingTranslateReasoningEffort, patch.ThinkingTranslateReasoningEffort, patch.IfUnset, strings.TrimSpace) || changed
	changed = applyPtrPatch(&stored.FastGUIEnabled, patch.FastGUIEnabled, patch.IfUnset) || changed
	changed = applyOptionalStringPatch(&stored.FastGUIActiveID, patch.FastGUIActiveID, patch.IfUnset, strings.TrimSpace) || changed
	changed = applyOptionalPositiveIntPatch(&stored.FastGUIMaxTurns, patch.FastGUIMaxTurns, patch.IfUnset) || changed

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

	nextSnap := s.snapshotLocked(stored, finalHasKey, fgHasKey)
	listeners := s.takeListenersLocked(changed)
	locked = false
	s.mu.Unlock()

	notifyListeners(listeners, prevSnap, nextSnap)
	return nextSnap.Clone(), changed, nil
}

// SaveFastGUIEndpoint 新增或编辑单套 FastGUI 端点配置，按不可变版本化密钥文件协议原子落盘：
// - 写新密钥：先原子写 v<nextRev> (0o600) -> 再原子写 settings.json -> 成功删旧版，失败删新版；
// - 清空密钥（KeyRev=0）：先原子落盘 settings.json，成功后顺手清理 <endpoint_id>-v*；
// - 新建时由服务端生成随机安全 ID，首套或 activate==true 同步激活；
// - 显式传入不存在的 endpoint_id 时报错拒绝（防复活已删端点）；
// - 编辑已有端点换源站且省略 api_key 时，只要旧项 KeyRev > 0 即拒绝沿用旧密钥。
func (s *SettingsStore) SaveFastGUIEndpoint(in FastGUIEndpointInput) (sessionproto.CoreSettings, bool, error) {
	endpointID := strings.TrimSpace(in.EndpointID)
	if endpointID != "" && !sessionproto.ValidFastGUIEndpointID(endpointID) {
		return sessionproto.CoreSettings{}, false, locales.Err("errFastGUIEndpointID")
	}
	name := strings.TrimSpace(in.Name)
	if !sessionproto.ValidFastGUIEndpointName(name) {
		return sessionproto.CoreSettings{}, false, locales.Err("errFastGUIEndpointName")
	}
	baseURL := strings.TrimSpace(in.BaseURL)
	model := strings.TrimSpace(in.Model)
	effort := strings.TrimSpace(in.ReasoningEffort)
	if err := ValidateFastGUIEndpointFields(baseURL, model, effort); err != nil {
		return sessionproto.CoreSettings{}, false, err
	}
	var trimmedKey string
	if in.APIKey != nil {
		var err error
		trimmedKey, err = ValidateFastGUIAPIKey(*in.APIKey)
		if err != nil {
			return sessionproto.CoreSettings{}, false, err
		}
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
	ttHasKey := s.readThinkingHasKeyLocked()
	fgHasKey, existingTargetKey, _, existingTargetErr := s.probeFastGUIKeysLocked(stored.FastGUIEndpoints, endpointID, false)
	prevSnap := s.snapshotLocked(stored, ttHasKey, fgHasKey)

	var (
		isCreate       = endpointID == ""
		targetIdx      = -1
		oldEp          storedFastGUIEndpoint
		newKeyRev      uint64
		writeNewKey    bool
		newKeyPath     string
		cleanupAfterOK bool
		finalEpHasKey  bool
	)

	if isCreate {
		if len(stored.FastGUIEndpoints) >= sessionproto.MaxFastGUIEndpoints {
			return sessionproto.CoreSettings{}, false, locales.Err("errFastGUITooManyEndpoints", "max", strconv.Itoa(sessionproto.MaxFastGUIEndpoints))
		}
		endpointID, err = generateFastGUIEndpointID(stored.FastGUIEndpoints)
		if err != nil {
			return sessionproto.CoreSettings{}, false, err
		}
		if in.APIKey != nil && trimmedKey != "" {
			newKeyRev = 1
			writeNewKey = true
			newKeyPath = s.fastGUIKeyPath(endpointID, newKeyRev)
			finalEpHasKey = true
		}
	} else {
		targetIdx = findStoredFastGUIEndpoint(stored.FastGUIEndpoints, endpointID)
		if targetIdx < 0 {
			return sessionproto.CoreSettings{}, false, locales.Err("errFastGUIEndpointNotFound")
		}
		oldEp = stored.FastGUIEndpoints[targetIdx]
		originChanged := !openaiclient.SameOrigin(oldEp.BaseURL, baseURL)
		if originChanged && in.APIKey == nil && oldEp.KeyRev > 0 {
			return sessionproto.CoreSettings{}, false, locales.Err("errFastGUIOriginKeyRequired")
		}

		switch {
		case in.APIKey == nil:
			newKeyRev = oldEp.KeyRev
			finalEpHasKey = fgHasKey[oldEp.ID]
		case trimmedKey == "":
			newKeyRev = 0
			finalEpHasKey = false
			if oldEp.KeyRev > 0 {
				cleanupAfterOK = true
			}
		default:
			sameExisting := oldEp.KeyRev > 0 && existingTargetErr == nil && existingTargetKey == trimmedKey
			if sameExisting {
				newKeyRev = oldEp.KeyRev
				finalEpHasKey = true
			} else {
				newKeyRev = oldEp.KeyRev + 1
				writeNewKey = true
				newKeyPath = s.fastGUIKeyPath(endpointID, newKeyRev)
				cleanupAfterOK = oldEp.KeyRev > 0
				finalEpHasKey = true
			}
		}
	}

	nextEp := storedFastGUIEndpoint{
		ID:              endpointID,
		Name:            name,
		BaseURL:         baseURL,
		Model:           model,
		ReasoningEffort: effort,
		KeyRev:          newKeyRev,
		AllowFailover:   in.AllowFailover,
	}

	changed := false
	if isCreate {
		wasEmpty := len(stored.FastGUIEndpoints) == 0
		stored.FastGUIEndpoints = append(stored.FastGUIEndpoints, nextEp)
		if wasEmpty || in.Activate {
			idCopy := endpointID
			stored.FastGUIActiveID = &idCopy
		}
		changed = true
	} else {
		if stored.FastGUIEndpoints[targetIdx] != nextEp {
			stored.FastGUIEndpoints[targetIdx] = nextEp
			changed = true
		}
		if in.Activate && (stored.FastGUIActiveID == nil || *stored.FastGUIActiveID != endpointID) {
			idCopy := endpointID
			stored.FastGUIActiveID = &idCopy
			changed = true
		}
	}

	if writeNewKey {
		if err := s.writeKeyFile(newKeyPath, []byte(trimmedKey), 0o600); err != nil {
			return sessionproto.CoreSettings{}, false, err
		}
	}

	if changed {
		if err := s.saveLocked(stored); err != nil {
			if writeNewKey {
				if rmErr := s.removeKeyFile(newKeyPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
					return sessionproto.CoreSettings{}, false, errors.Join(err, rmErr)
				}
			}
			return sessionproto.CoreSettings{}, false, err
		}
		if cleanupAfterOK {
			s.cleanupFastGUIKeyFiles(endpointID, newKeyRev)
		}
	}

	nextHasKey := make(map[string]bool, len(stored.FastGUIEndpoints))
	for k, v := range fgHasKey {
		nextHasKey[k] = v
	}
	nextHasKey[endpointID] = finalEpHasKey
	nextSnap := s.snapshotLocked(stored, ttHasKey, nextHasKey)
	listeners := s.takeListenersLocked(changed)
	locked = false
	s.mu.Unlock()

	notifyListeners(listeners, prevSnap, nextSnap)
	return nextSnap.Clone(), changed, nil
}

// DeleteFastGUIEndpoint 删除指定的 FastGUI 端点配置，先原子落盘 settings.json，成功后顺手清理 <endpoint_id>-v* 密钥文件。
// 若删除的是当前激活端点，会清空 FastGUIActiveID，绝不静默切向其他端点。
func (s *SettingsStore) DeleteFastGUIEndpoint(endpointID string) (sessionproto.CoreSettings, bool, error) {
	endpointID = strings.TrimSpace(endpointID)
	if !sessionproto.ValidFastGUIEndpointID(endpointID) {
		return sessionproto.CoreSettings{}, false, locales.Err("errFastGUIEndpointID")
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
	idx := findStoredFastGUIEndpoint(stored.FastGUIEndpoints, endpointID)
	if idx < 0 {
		return sessionproto.CoreSettings{}, false, locales.Err("errFastGUIEndpointNotFound")
	}

	ttHasKey := s.readThinkingHasKeyLocked()
	fgHasKey, _, _, _ := s.probeFastGUIKeysLocked(stored.FastGUIEndpoints, "", false)
	prevSnap := s.snapshotLocked(stored, ttHasKey, fgHasKey)

	nextEndpoints := make([]storedFastGUIEndpoint, 0, len(stored.FastGUIEndpoints)-1)
	nextEndpoints = append(nextEndpoints, stored.FastGUIEndpoints[:idx]...)
	nextEndpoints = append(nextEndpoints, stored.FastGUIEndpoints[idx+1:]...)
	if len(nextEndpoints) == 0 {
		nextEndpoints = nil
	}
	stored.FastGUIEndpoints = nextEndpoints
	if stored.FastGUIActiveID != nil && *stored.FastGUIActiveID == endpointID {
		stored.FastGUIActiveID = nil
	}

	if err := s.saveLocked(stored); err != nil {
		return sessionproto.CoreSettings{}, false, err
	}
	s.cleanupFastGUIKeyFiles(endpointID, 0)

	delete(fgHasKey, endpointID)
	nextSnap := s.snapshotLocked(stored, ttHasKey, fgHasKey)
	listeners := s.takeListenersLocked(true)
	locked = false
	s.mu.Unlock()

	notifyListeners(listeners, prevSnap, nextSnap)
	return nextSnap.Clone(), true, nil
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

func applyOptionalPositiveIntPatch(dst **int, src *int, ifUnset bool) bool {
	if src == nil || (ifUnset && *dst != nil && **dst > 0) {
		return false
	}
	v := *src
	if v == 0 {
		if *dst == nil {
			return false
		}
		*dst = nil
		return true
	}
	if *dst != nil && **dst == v {
		return false
	}
	*dst = &v
	return true
}

func (s *SettingsStore) takeListenersLocked(changed bool) []func(prev, next sessionproto.CoreSettings) {
	if !changed || len(s.onChange) == 0 {
		return nil
	}
	out := make([]func(prev, next sessionproto.CoreSettings), len(s.onChange))
	copy(out, s.onChange)
	return out
}

func notifyListeners(listeners []func(prev, next sessionproto.CoreSettings), prev, next sessionproto.CoreSettings) {
	for _, fn := range listeners {
		fn(prev.Clone(), next.Clone())
	}
}

func validateEndpointBaseAndModel(baseURL, model string, allowEmpty bool, baseURLErr, modelErr error) error {
	if val := strings.TrimSpace(baseURL); val != "" || !allowEmpty {
		if err := openaiclient.ValidateBaseURL(val); err != nil {
			return baseURLErr
		}
	}
	if val := strings.TrimSpace(model); val != "" || !allowEmpty {
		if err := openaiclient.ValidateModel(val); err != nil {
			return modelErr
		}
	}
	return nil
}

func validateAPIKey(raw string, maxBytes int, tooLongErr, invalidErr error) (string, error) {
	val := strings.TrimSpace(raw)
	if len(val) > maxBytes {
		return "", tooLongErr
	}
	if err := openaiclient.ValidateAPIKey(val); err != nil {
		return "", invalidErr
	}
	return val, nil
}

// ValidateThinkingTranslateEndpoint 校验思维链翻译的 BaseURL 与模型名；
// allowEmpty 为 true 时忽略空值（用于局部补丁），为 false 时要求两者均非空且合法。
func ValidateThinkingTranslateEndpoint(baseURL, model string, allowEmpty bool) error {
	return validateEndpointBaseAndModel(baseURL, model, allowEmpty, locales.Err("errThinkingTranslateBaseURL"), locales.Err("errThinkingTranslateModel"))
}

// ValidateThinkingTranslateAPIKey 去除首尾空白并校验思维链翻译 API Key 的长度与字符合法性。
func ValidateThinkingTranslateAPIKey(raw string) (string, error) {
	return validateAPIKey(raw, MaxThinkingTranslateKeyBytes, locales.Err("errThinkingTranslateKeyTooLong"), locales.Err("errThinkingTranslateAPIKey"))
}

// ValidateFastGUIEndpointFields 校验 FastGUI 端点的 BaseURL、模型名与思考强度。
func ValidateFastGUIEndpointFields(baseURL, model, effort string) error {
	if err := validateEndpointBaseAndModel(baseURL, model, false, locales.Err("errFastGUIBaseURL"), locales.Err("errFastGUIModel")); err != nil {
		return err
	}
	if !sessionproto.ValidFastGUIReasoningEffort(strings.TrimSpace(effort)) {
		return locales.Err("errFastGUIReasoningEffort")
	}
	return nil
}

// ValidateFastGUIAPIKey 去除首尾空白并校验 FastGUI API Key 的长度与字符合法性。
func ValidateFastGUIAPIKey(raw string) (string, error) {
	return validateAPIKey(raw, MaxFastGUIKeyBytes, locales.Err("errFastGUIKeyTooLong"), locales.Err("errFastGUIAPIKey"))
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
	if p.ThinkingTranslateReasoningEffort != nil {
		if !sessionproto.ValidOpenAIReasoningEffort(strings.TrimSpace(*p.ThinkingTranslateReasoningEffort)) {
			return locales.Err("errFastGUIReasoningEffort")
		}
	}
	if p.ThinkingTranslateAPIKey != nil {
		if _, err := ValidateThinkingTranslateAPIKey(*p.ThinkingTranslateAPIKey); err != nil {
			return err
		}
	}
	if p.FastGUIActiveID != nil {
		id := strings.TrimSpace(*p.FastGUIActiveID)
		if id != "" && !sessionproto.ValidFastGUIEndpointID(id) {
			return locales.Err("errFastGUIEndpointID")
		}
	}
	if p.FastGUIMaxTurns != nil {
		if !sessionproto.ValidFastGUIMaxTurns(*p.FastGUIMaxTurns) {
			return locales.Err("errFastGUIMaxTurns", "max", strconv.Itoa(sessionproto.MaxFastGUIMaxTurns))
		}
	}
	return nil
}

func findStoredFastGUIEndpoint(list []storedFastGUIEndpoint, id string) int {
	for i, ep := range list {
		if ep.ID == id {
			return i
		}
	}
	return -1
}

func generateFastGUIEndpointID(existing []storedFastGUIEndpoint) (string, error) {
	used := make(map[string]struct{}, len(existing))
	for _, ep := range existing {
		used[ep.ID] = struct{}{}
	}
	var buf [8]byte
	for range 16 {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		candidate := "fg-" + hex.EncodeToString(buf[:])
		if _, exists := used[candidate]; !exists {
			return candidate, nil
		}
	}
	return "", errors.New("failed to generate unique fastgui endpoint id")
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

func (s *SettingsStore) fastGUIKeysDir() string {
	if s.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.path), fastGUIKeysDirname)
}

func (s *SettingsStore) fastGUIKeyPath(endpointID string, keyRev uint64) string {
	dir := s.fastGUIKeysDir()
	if dir == "" || endpointID == "" || keyRev == 0 {
		return ""
	}
	return filepath.Join(dir, endpointID+"-v"+strconv.FormatUint(keyRev, 10))
}

func (s *SettingsStore) readFastGUIKeyVersionLocked(endpointID string, keyRev uint64) (string, error) {
	if keyRev == 0 {
		return "", nil
	}
	p := s.fastGUIKeyPath(endpointID, keyRev)
	if p == "" {
		return "", os.ErrNotExist
	}
	data, err := fsutil.ReadRegularFileLimit(p, MaxFastGUIKeyBytes)
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return "", errors.New("fastgui key file is empty")
	}
	return key, nil
}

func (s *SettingsStore) probeFastGUIKeysLocked(
	endpoints []storedFastGUIEndpoint,
	captureID string,
	logMissing bool,
) (hasKey map[string]bool, capturedKey string, capturedHasRev bool, capturedErr error) {
	if len(endpoints) == 0 {
		return nil, "", false, nil
	}
	hasKey = make(map[string]bool, len(endpoints))
	for _, ep := range endpoints {
		if ep.KeyRev == 0 {
			hasKey[ep.ID] = false
			continue
		}
		k, readErr := s.readFastGUIKeyVersionLocked(ep.ID, ep.KeyRev)
		if readErr != nil {
			hasKey[ep.ID] = false
			if captureID != "" && ep.ID == captureID {
				capturedHasRev = true
				capturedErr = readErr
			} else if logMissing {
				log.Printf("读取 FastGUI 端点 %q 密钥文件（v%d）失败，降级标记为无密钥：%v", ep.ID, ep.KeyRev, readErr)
			}
			continue
		}
		hasKey[ep.ID] = true
		if captureID != "" && ep.ID == captureID {
			capturedKey = k
			capturedHasRev = true
		}
	}
	return hasKey, capturedKey, capturedHasRev, capturedErr
}

func (s *SettingsStore) cleanupFastGUIKeyFiles(endpointID string, keepRev uint64) {
	dir := s.fastGUIKeysDir()
	if dir == "" || !sessionproto.ValidFastGUIEndpointID(endpointID) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := endpointID + "-v"
	keepName := ""
	if keepRev > 0 {
		keepName = prefix + strconv.FormatUint(keepRev, 10)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || name == keepName {
			continue
		}
		// 仅匹配 <endpoint_id>-v<纯数字>，避免误删另一端点（如 ep 与 ep-v2）。
		if !fsutil.IsDigits(strings.TrimPrefix(name, prefix)) {
			continue
		}
		_ = s.removeKeyFile(filepath.Join(dir, name))
	}
}

func (s *SettingsStore) readThinkingHasKeyLocked() bool {
	key, _, _, err := s.readThinkingKeyRawLocked()
	return err == nil && key != ""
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
	if stored.ThinkingTranslateReasoningEffort != nil {
		v := strings.TrimSpace(*stored.ThinkingTranslateReasoningEffort)
		if v == "" || !sessionproto.ValidOpenAIReasoningEffort(v) {
			stored.ThinkingTranslateReasoningEffort = nil
		} else {
			stored.ThinkingTranslateReasoningEffort = &v
		}
	}
	if stored.FastGUIMaxTurns != nil {
		v := *stored.FastGUIMaxTurns
		if !sessionproto.ValidFastGUIMaxTurns(v) || v == 0 {
			stored.FastGUIMaxTurns = nil
		}
	}
	var validIDs map[string]struct{}
	if len(stored.FastGUIEndpoints) > 0 {
		clean := make([]storedFastGUIEndpoint, 0, min(len(stored.FastGUIEndpoints), sessionproto.MaxFastGUIEndpoints))
		validIDs = make(map[string]struct{}, len(stored.FastGUIEndpoints))
		for _, ep := range stored.FastGUIEndpoints {
			if len(clean) >= sessionproto.MaxFastGUIEndpoints {
				break
			}
			ep.ID = strings.TrimSpace(ep.ID)
			ep.Name = strings.TrimSpace(ep.Name)
			ep.BaseURL = strings.TrimSpace(ep.BaseURL)
			ep.Model = strings.TrimSpace(ep.Model)
			ep.ReasoningEffort = strings.TrimSpace(ep.ReasoningEffort)
			if !sessionproto.ValidFastGUIEndpointID(ep.ID) {
				continue
			}
			if _, dup := validIDs[ep.ID]; dup {
				continue
			}
			if !sessionproto.ValidFastGUIEndpointName(ep.Name) {
				continue
			}
			if openaiclient.ValidateBaseURL(ep.BaseURL) != nil {
				continue
			}
			if openaiclient.ValidateModel(ep.Model) != nil {
				continue
			}
			if !sessionproto.ValidFastGUIReasoningEffort(ep.ReasoningEffort) {
				continue
			}
			validIDs[ep.ID] = struct{}{}
			clean = append(clean, ep)
		}
		if len(clean) == 0 {
			stored.FastGUIEndpoints = nil
		} else {
			stored.FastGUIEndpoints = clean
		}
	}
	if stored.FastGUIActiveID != nil {
		v := strings.TrimSpace(*stored.FastGUIActiveID)
		if _, ok := validIDs[v]; v == "" || !ok {
			stored.FastGUIActiveID = nil
		} else {
			stored.FastGUIActiveID = &v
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

func (s *SettingsStore) snapshotLocked(stored storedCoreSettings, hasKey bool, fgHasKey map[string]bool) sessionproto.CoreSettings {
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
	if stored.ThinkingTranslateReasoningEffort != nil {
		out.ThinkingTranslateReasoningEffort = *stored.ThinkingTranslateReasoningEffort
	}
	out.ThinkingTranslateHasKey = hasKey
	out.ThinkingTranslateKeyRev = stored.ThinkingTranslateKeyRev
	if stored.FastGUIEnabled != nil {
		out.FastGUIEnabled = *stored.FastGUIEnabled
	}
	if stored.FastGUIActiveID != nil {
		out.FastGUIActiveID = *stored.FastGUIActiveID
	}
	if stored.FastGUIMaxTurns != nil {
		out.FastGUIMaxTurns = *stored.FastGUIMaxTurns
	}
	if len(stored.FastGUIEndpoints) > 0 {
		out.FastGUIEndpoints = make([]sessionproto.FastGUIEndpoint, len(stored.FastGUIEndpoints))
		for i, ep := range stored.FastGUIEndpoints {
			out.FastGUIEndpoints[i] = sessionproto.FastGUIEndpoint{
				ID:              ep.ID,
				Name:            ep.Name,
				BaseURL:         ep.BaseURL,
				Model:           ep.Model,
				ReasoningEffort: ep.ReasoningEffort,
				HasKey:          fgHasKey[ep.ID],
				KeyRev:          ep.KeyRev,
				AllowFailover:   ep.AllowFailover,
			}
		}
	}
	return out
}
