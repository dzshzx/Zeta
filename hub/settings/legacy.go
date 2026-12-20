package settings

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/filelock"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	// SchemaVersion 是中枢设置文件（zeta.json）当前支持的架构版本号。
	SchemaVersion = 2

	keySchemaVersion    = "schemaVersion"
	keyRemoteClaude     = "remoteClaude"
	keyScheduledTasks   = "scheduledTasks"
	keyNotifyRules      = "notifyRules"
	keyDefaultHarness   = "defaultHarness"
	keyAssistantHarness = "assistantHarness"

	// 全部中枢侧 v1 "claude" 字面量严格隔离在本文件内；不再硬编码默认升级目标。
	legacyV1Tool = "claude"
)

var (
	// ErrCorruptSettings 表示设置文件损坏、截断、为 null 或内部结构非法（fail-closed，不修改原文件）。
	ErrCorruptSettings = errors.New("设置文件损坏或格式非法")
	// ErrUnsupportedSchema 表示设置文件架构版本高于当前支持版本（fail-closed，不修改原文件）。
	ErrUnsupportedSchema = errors.New("设置文件架构版本高于当前支持版本")
)

// PreV2BackupPath 返回设置文件 path 对应的不可变 v1 备份路径（<path>.pre-v2.bak）。
func PreV2BackupPath(path string) string { return path + ".pre-v2.bak" }

func migrateStagePath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".v2.stage")
}

func migrateCommitPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".v2.committed")
}

type migrateV2CommitRecord struct {
	SchemaVersion int    `json:"schema_version"`
	BackupSHA256  string `json:"backup_sha256,omitempty"`
	TargetSHA256  string `json:"target_sha256"`
}

type migrateCrashPoint int

const (
	crashNone migrateCrashPoint = iota
	crashAfterBackup
	crashAfterStageWrite
	crashAfterTargetCommit
	crashBeforeCommitLog
)

type migrateHooks struct {
	onStage func(migrateCrashPoint) error
}

func (h migrateHooks) fire(point migrateCrashPoint) error {
	if h.onStage == nil {
		return nil
	}
	return h.onStage(point)
}

// MigrateV2 对目录 dir 下的 zeta.json 执行一次性事务升级（v1 -> v2）。
// 文件不存在时为空操作；已是 v2 且提交完成时幂等返回 nil（不改写原文件，保持 inode 与 mtime 不变）。
// 遇到损坏 JSON、截断、null、只读目录或更高版本（>2）时 fail-closed 报错且绝不修改原文件。
func MigrateV2(dir string) error {
	return MigrateV2File(filepath.Join(dir, settingsFile))
}

// MigrateV2File 对指定设置文件 path 执行一次性事务升级（v1 -> v2）。
func MigrateV2File(path string) error {
	return migrateV2File(path, migrateHooks{})
}

func migrateV2File(path string, hooks migrateHooks) error {
	if strings.TrimSpace(path) == "" {
		return os.ErrInvalid
	}
	backupPath := PreV2BackupPath(path)
	stagePath := migrateStagePath(path)
	commitPath := migrateCommitPath(path)

	origInfo, statErr := os.Lstat(path)
	if errors.Is(statErr, fs.ErrNotExist) {
		if !fileExists(backupPath) && !fileExists(stagePath) && !fileExists(commitPath) {
			return nil
		}
		return fmt.Errorf("%w: 缺少主设置文件 %s，但存在迁移状态文件", ErrCorruptSettings, path)
	}
	if statErr != nil {
		return statErr
	}
	if origInfo.IsDir() {
		return fmt.Errorf("%w: %s 是目录", ErrCorruptSettings, path)
	}

	// 稳态只读快检：已提交且无残留暂存文件时，直接只读校验版本为 v2 后返回，不创建或触碰锁文件与主文件。
	if hooks.onStage == nil && fileExists(commitPath) && !fileExists(stagePath) && !fileExists(path+".tmp") {
		if origBytes, err := os.ReadFile(path); err == nil {
			if _, ver, err := parseStrictSettingsDoc(origBytes); err == nil && ver == SchemaVersion {
				return nil
			}
		}
	}

	return filelock.WithFileLock(storeLockPath(path), func() error {
		return migrateV2Locked(path, backupPath, stagePath, commitPath, hooks)
	})
}

func migrateV2Locked(path, backupPath, stagePath, commitPath string, hooks migrateHooks) error {
	origInfo, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if origInfo.IsDir() {
		return fmt.Errorf("%w: %s 是目录", ErrCorruptSettings, path)
	}
	origBytes, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	raw, ver, err := parseStrictSettingsDoc(origBytes)
	if err != nil {
		return fmt.Errorf("迁移 %s 失败：%w", path, err)
	}

	// 已处于 v2：绝不覆写或回滚主文件（既保证重复运行 0 字节差异/inode/mtime 不变，也保护崩溃窗口期新写入）。
	if ver == SchemaVersion {
		if fileExists(commitPath) {
			return cleanupPostCommit(path, stagePath)
		}
		if fileExists(backupPath) || fileExists(stagePath) {
			return finalizeCommit(path, backupPath, stagePath, commitPath, origBytes, hooks)
		}
		return nil
	}

	// 先在内存中完整校验并构造 v2 字节，任何非法内容直接 fail-closed，不触碰磁盘。
	v2Bytes, err := transformV1ToV2(raw)
	if err != nil {
		return fmt.Errorf("迁移 %s 失败：%w", path, err)
	}

	mode := origInfo.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}

	// 1. 生成不可变 .pre-v2.bak 备份；崩溃重启时若备份已存在则保持原样绝不覆盖。
	if err := ensureImmutableBackup(backupPath, origBytes); err != nil {
		return err
	}
	if err := hooks.fire(crashAfterBackup); err != nil {
		return err
	}

	// 2. 写入暂存临时文件（fsync 落盘）。
	if err := atomicfile.WriteDurable(stagePath, v2Bytes, mode); err != nil {
		return err
	}
	if err := hooks.fire(crashAfterStageWrite); err != nil {
		return err
	}

	// 3. 原子替换目标 zeta.json（提交点）。
	if err := atomicfile.WriteDurable(path, v2Bytes, mode); err != nil {
		return err
	}
	if err := hooks.fire(crashAfterTargetCommit); err != nil {
		return err
	}

	// 4. 写入提交标记日志，并在落盘后清理暂存与旧版遗留临时文件。
	return finalizeCommit(path, backupPath, stagePath, commitPath, v2Bytes, hooks)
}

func finalizeCommit(path, backupPath, stagePath, commitPath string, targetBytes []byte, hooks migrateHooks) error {
	commitBytes, err := buildCommitRecord(backupPath, targetBytes)
	if err != nil {
		return err
	}
	if err := hooks.fire(crashBeforeCommitLog); err != nil {
		return err
	}
	if err := atomicfile.WriteDurable(commitPath, commitBytes, 0o600); err != nil {
		return err
	}
	return cleanupPostCommit(path, stagePath)
}

func ensureImmutableBackup(backupPath string, origBytes []byte) error {
	fi, err := os.Lstat(backupPath)
	if errors.Is(err, fs.ErrNotExist) {
		return atomicfile.WriteDurable(backupPath, origBytes, 0o600)
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: 备份路径 %s 不是常规文件", ErrCorruptSettings, backupPath)
	}
	return nil
}

func buildCommitRecord(backupPath string, targetBytes []byte) ([]byte, error) {
	rec := migrateV2CommitRecord{
		SchemaVersion: SchemaVersion,
		TargetSHA256:  sha256Hex(targetBytes),
	}
	if backupBytes, err := os.ReadFile(backupPath); err == nil {
		rec.BackupSHA256 = sha256Hex(backupBytes)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return marshal(rec)
}

func cleanupPostCommit(path, stagePath string) error {
	var errs []error
	for _, p := range []string{stagePath, path + ".tmp"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func isJSONNull(data []byte) bool {
	return bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}

func unmarshalStrict(data []byte, dst any) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ErrCorruptSettings
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return fmt.Errorf("%w: %w", ErrCorruptSettings, err)
	}
	return nil
}

func parseStrictSettingsDoc(data []byte) (map[string]json.RawMessage, int, error) {
	var raw map[string]json.RawMessage
	if err := unmarshalStrict(data, &raw); err != nil {
		return nil, 0, err
	}
	if raw == nil {
		return nil, 0, ErrCorruptSettings
	}
	ver, err := parseSchemaVersion(raw)
	if err != nil {
		return nil, 0, err
	}
	return raw, ver, nil
}

func parseSchemaVersion(raw map[string]json.RawMessage) (int, error) {
	val, ok := raw[keySchemaVersion]
	if !ok {
		return 0, nil
	}
	var e entry
	if err := unmarshalStrict(val, &e); err != nil {
		return 0, fmt.Errorf("%w: schemaVersion 条目非法", ErrCorruptSettings)
	}
	if e.T != typeInt && e.T != typeLong {
		return 0, fmt.Errorf("%w: schemaVersion 类型 %q 非法", ErrCorruptSettings, e.T)
	}
	var ver int
	if err := unmarshalStrict(e.V, &ver); err != nil {
		return 0, fmt.Errorf("%w: schemaVersion 数值非法", ErrCorruptSettings)
	}
	if ver < 1 {
		return 0, fmt.Errorf("%w: schemaVersion=%d 无效", ErrCorruptSettings, ver)
	}
	if ver > SchemaVersion {
		return ver, fmt.Errorf("%w: schemaVersion=%d（当前仅支持 <= %d）", ErrUnsupportedSchema, ver, SchemaVersion)
	}
	return ver, nil
}

func decodeTypedEntry(raw json.RawMessage, wantType string, dst any) error {
	var e entry
	if err := unmarshalStrict(raw, &e); err != nil {
		return err
	}
	if e.T != wantType {
		return fmt.Errorf("%w: 字段类型为 %q，期望 %q", ErrCorruptSettings, e.T, wantType)
	}
	return unmarshalStrict(e.V, dst)
}

func encodeTypedEntry(t string, v any) (json.RawMessage, error) {
	vb, err := marshal(v)
	if err != nil {
		return nil, err
	}
	eb, err := marshal(entry{T: t, V: vb})
	if err != nil {
		return nil, err
	}
	return json.RawMessage(eb), nil
}

func transformV1ToV2(raw map[string]json.RawMessage) ([]byte, error) {
	out := make(map[string]json.RawMessage, len(raw)+1)
	for k, v := range raw {
		out[k] = v
	}

	// 1. 提取旧 keyRemoteClaude 中的主机默认 harness 与 autoTitle，并在新文档中移除该遗留键。
	legacyHostHarness := map[string]string{}
	legacyHostAutoTitle := map[string]bool{}
	if rcRaw, ok := out[keyRemoteClaude]; ok {
		var entries []string
		if err := decodeTypedEntry(rcRaw, typeSet, &entries); err != nil {
			return nil, fmt.Errorf("解析 %s 失败：%w", keyRemoteClaude, err)
		}
		for _, item := range entries {
			k, v, hasEq := strings.Cut(item, "=")
			if !hasEq {
				continue
			}
			hostID, field, hasSlash := strings.Cut(k, "/")
			if !hasSlash || hostID == "" {
				continue
			}
			switch field {
			case "defaultHarness":
				legacyHostHarness[hostID] = strings.ToLower(strings.TrimSpace(v))
			case "autoTitle":
				switch strings.ToLower(strings.TrimSpace(v)) {
				case "true":
					legacyHostAutoTitle[hostID] = true
				case "false":
					legacyHostAutoTitle[hostID] = false
				}
			}
		}
		delete(out, keyRemoteClaude)
	}

	// 2. 升级宿主机清单：缺失或为 "claude"（忽略大小写）的 defaultHarness 删键交运行时探测；保留显式 "agy"/"codex" 等与 autoTitle 待首次连核心上迁。
	if hostsRaw, ok := out[keyHosts]; ok {
		upgraded, err := migrateRemoteHostsEntry(hostsRaw, legacyHostHarness, legacyHostAutoTitle)
		if err != nil {
			return nil, fmt.Errorf("迁移 %s 失败：%w", keyHosts, err)
		}
		out[keyHosts] = upgraded
	}

	// 3. 升级顶层 defaultHarness / assistantHarness：若为缺失/空或 "claude"（忽略大小写）则删键交运行时探测，保留显式 "agy"/"codex" 等。
	for _, key := range []string{keyDefaultHarness, keyAssistantHarness} {
		if hRaw, ok := out[key]; ok {
			var val string
			if err := decodeTypedEntry(hRaw, typeString, &val); err != nil {
				return nil, fmt.Errorf("迁移 %s 失败：%w", key, err)
			}
			if kept, ok := normalizeV2DefaultHarness(val); ok {
				upgraded, err := encodeTypedEntry(typeString, kept)
				if err != nil {
					return nil, fmt.Errorf("迁移 %s 失败：%w", key, err)
				}
				out[key] = upgraded
			} else {
				delete(out, key)
			}
		}
	}

	// 4. 迁移定时任务（scheduledTasks）与通知规则（notifyRules）：
	// 旧 Claude 项（缺失/空/"claude"）必须显式标记 "harness":"claude" + "enabled":false + "archived":true，绝不静默改为 "agy"。
	for _, key := range []string{keyScheduledTasks, keyNotifyRules} {
		if listRaw, ok := out[key]; ok {
			upgraded, err := migrateAutomationListEntry(listRaw)
			if err != nil {
				return nil, fmt.Errorf("迁移 %s 失败：%w", key, err)
			}
			out[key] = upgraded
		}
	}

	// 5. 规范化桌面工作区记录中缺失 harness 的旧项为显式 "claude"（绝不静默改为 "agy"）。
	if wsRaw, ok := out[keyWorkspaces]; ok {
		upgraded, err := migrateWorkspacesEntry(wsRaw)
		if err != nil {
			return nil, fmt.Errorf("迁移 %s 失败：%w", keyWorkspaces, err)
		}
		out[keyWorkspaces] = upgraded
	}

	// 6. 写入 v2 架构版本号。
	verEntry, err := encodeTypedEntry(typeInt, SchemaVersion)
	if err != nil {
		return nil, err
	}
	out[keySchemaVersion] = verEntry

	return marshal(out)
}

func normalizeV2DefaultHarness(raw string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" || norm == legacyV1Tool {
		return "", false
	}
	return norm, true
}

func migrateRemoteHostsEntry(raw json.RawMessage, legacyHostHarness map[string]string, legacyHostAutoTitle map[string]bool) (json.RawMessage, error) {
	var text string
	if err := decodeTypedEntry(raw, typeString, &text); err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		return encodeTypedEntry(typeString, text)
	}
	var items []json.RawMessage
	if err := unmarshalStrict([]byte(text), &items); err != nil {
		return nil, err
	}
	upgraded := make([]map[string]json.RawMessage, 0, len(items))
	for _, item := range items {
		var obj map[string]json.RawMessage
		if err := unmarshalStrict(item, &obj); err != nil || obj == nil {
			return nil, ErrCorruptSettings
		}
		var hostID string
		if idRaw, ok := obj["id"]; ok && !isJSONNull(idRaw) {
			if err := json.Unmarshal(idRaw, &hostID); err != nil {
				return nil, fmt.Errorf("%w: 主机 id 类型非法", ErrCorruptSettings)
			}
		}
		var currentHarness string
		if dhRaw, ok := obj["defaultHarness"]; ok && !isJSONNull(dhRaw) {
			if err := json.Unmarshal(dhRaw, &currentHarness); err != nil {
				return nil, fmt.Errorf("%w: 主机 defaultHarness 类型非法", ErrCorruptSettings)
			}
		}
		if strings.TrimSpace(currentHarness) == "" && hostID != "" {
			currentHarness = legacyHostHarness[hostID]
		}
		if kept, ok := normalizeV2DefaultHarness(currentHarness); ok {
			hb, err := marshal(kept)
			if err != nil {
				return nil, err
			}
			obj["defaultHarness"] = json.RawMessage(hb)
		} else {
			delete(obj, "defaultHarness")
		}
		if atRaw, ok := obj["autoTitle"]; ok && !isJSONNull(atRaw) {
			var b bool
			if err := json.Unmarshal(atRaw, &b); err != nil {
				return nil, fmt.Errorf("%w: 主机 autoTitle 类型非法", ErrCorruptSettings)
			}
		} else if at, ok := legacyHostAutoTitle[hostID]; ok {
			if at {
				obj["autoTitle"] = json.RawMessage("true")
			} else {
				obj["autoTitle"] = json.RawMessage("false")
			}
		}
		upgraded = append(upgraded, obj)
	}
	encoded, err := marshal(upgraded)
	if err != nil {
		return nil, err
	}
	return encodeTypedEntry(typeString, string(encoded))
}

func normalizeLegacyHarnessField(obj map[string]json.RawMessage) (isLegacy bool, badType bool, err error) {
	var rawHarness string
	if hRaw, ok := obj["harness"]; ok && !isJSONNull(hRaw) {
		if err := json.Unmarshal(hRaw, &rawHarness); err != nil {
			return false, true, nil
		}
	}
	norm := strings.ToLower(strings.TrimSpace(rawHarness))
	isLegacy = norm == "" || norm == legacyV1Tool
	if isLegacy {
		norm = legacyV1Tool
	}
	hb, err := marshal(norm)
	if err != nil {
		return false, false, err
	}
	obj["harness"] = json.RawMessage(hb)
	return isLegacy, false, nil
}

func migrateAutomationListEntry(raw json.RawMessage) (json.RawMessage, error) {
	var text string
	if err := decodeTypedEntry(raw, typeString, &text); err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		// 纯空白字符串视作空列表（与 Android 端一致，不报 corrupt，规整为空数组）。
		return encodeTypedEntry(typeString, "[]")
	}
	var items []json.RawMessage
	if err := unmarshalStrict([]byte(text), &items); err != nil {
		return nil, err
	}
	upgraded := make([]map[string]json.RawMessage, 0, len(items))
	for _, item := range items {
		var obj map[string]json.RawMessage
		if err := unmarshalStrict(item, &obj); err != nil || obj == nil {
			return nil, ErrCorruptSettings
		}
		isLegacy, badType, err := normalizeLegacyHarnessField(obj)
		if err != nil {
			return nil, err
		}
		if badType {
			return nil, fmt.Errorf("%w: 任务/规则 harness 字段类型非法", ErrCorruptSettings)
		}
		if isLegacy {
			obj["enabled"] = json.RawMessage("false")
			obj["archived"] = json.RawMessage("true")
			delete(obj, "allowAll")
		}
		upgraded = append(upgraded, obj)
	}
	encoded, err := marshal(upgraded)
	if err != nil {
		return nil, err
	}
	return encodeTypedEntry(typeString, string(encoded))
}

func migrateWorkspacesEntry(raw json.RawMessage) (json.RawMessage, error) {
	var rows []string
	if err := decodeTypedEntry(raw, typeSet, &rows); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, line := range rows {
		var obj map[string]json.RawMessage
		if err := unmarshalStrict([]byte(line), &obj); err != nil || obj == nil {
			out = append(out, line)
			continue
		}
		_, badType, err := normalizeLegacyHarnessField(obj)
		if err != nil {
			return nil, err
		}
		if badType {
			out = append(out, line)
			continue
		}
		encoded, err := marshal(obj)
		if err != nil {
			return nil, err
		}
		out = append(out, string(encoded))
	}
	return encodeTypedEntry(typeSet, out)
}

// ArchivedAutomation 表示从 v1 迁移归档的历史旧版定时任务或通知规则（仅只读展示，禁止执行）。
type ArchivedAutomation struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Prompt   string `json:"prompt"`
	Backend  string `json:"backend,omitempty"`
	Harness  string `json:"harness"`
	Enabled  bool   `json:"enabled"`
	Archived bool   `json:"archived"`
}

// ArchivedScheduledTasks 返回已禁用归档的历史定时任务只读视图（恒为 Enabled=false、Archived=true，绝不用于调度执行）。
func (s *Settings) ArchivedScheduledTasks() []ArchivedAutomation {
	if s == nil || s.store == nil {
		return nil
	}
	return decodeArchivedAutomations(s.store.StringOr(keyScheduledTasks, ""))
}

// ArchivedNotifyRules 返回已禁用归档的历史通知规则只读视图（恒为 Enabled=false、Archived=true，绝不用于触发执行）。
func (s *Settings) ArchivedNotifyRules() []ArchivedAutomation {
	if s == nil || s.store == nil {
		return nil
	}
	return decodeArchivedAutomations(s.store.StringOr(keyNotifyRules, ""))
}

func decodeArchivedAutomations(raw string) []ArchivedAutomation {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var rawItems []json.RawMessage
	if json.Unmarshal([]byte(raw), &rawItems) != nil {
		return nil
	}
	var (
		out  []ArchivedAutomation
		seen = make(map[string]struct{}, len(rawItems))
	)
	for _, elem := range rawItems {
		var it ArchivedAutomation
		if json.Unmarshal(elem, &it) != nil {
			continue
		}
		if !it.Archived {
			continue
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		it.ID = id
		it.Enabled = false
		it.Archived = true
		out = append(out, it)
	}
	return out
}

// LegacyHostSettings 是旧版客户端曾存在本地 zeta.json 里的单台主机设置，
// 仅在首次连上新版核心时用于一次性无损上迁到核心，迁移完成后从本地清除。
type LegacyHostSettings struct {
	DefaultHarness *string
	AutoTitle      *bool
	DefaultCwd     *string
	HasRawEntries  bool
}

// Empty 报告这台主机在本地是否没有任何待迁出的旧配置项。
func (l LegacyHostSettings) Empty() bool {
	return l.DefaultHarness == nil &&
		l.AutoTitle == nil &&
		l.DefaultCwd == nil
}

// Patch 转为带 IfUnset 的核心设置补丁，避免覆盖核心里已由其他客户端设好的值。
func (l LegacyHostSettings) Patch() sessionproto.CoreSettingsPatch {
	return sessionproto.CoreSettingsPatch{
		DefaultHarness: l.DefaultHarness,
		AutoTitle:      l.AutoTitle,
		DefaultCwd:     l.DefaultCwd,
		IfUnset:        true,
	}
}

// LegacyHostSettings 读取本地 zeta.json 残留的旧版主机级设置（remoteClaude、v2 remoteHosts 中的 defaultHarness/autoTitle 与 host.DefaultCwd）。
func (s *Settings) LegacyHostSettings(backend, remoteCwd, remoteHome string) LegacyHostSettings {
	var out LegacyHostSettings
	prefix := backend + "/"
	for _, entry := range s.store.StringsOr(keyRemoteClaude, nil) {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || !strings.HasPrefix(k, prefix) {
			continue
		}
		out.HasRawEntries = true
		item := strings.TrimPrefix(k, prefix)
		switch item {
		case "defaultHarness":
			if sessionproto.ValidHarness(v) {
				val := v
				out.DefaultHarness = &val
			}
		case "autoTitle":
			if v == "true" || v == "false" {
				b := v == "true"
				out.AutoTitle = &b
			}
		}
	}
	if hostsText := s.store.StringOr(keyHosts, ""); strings.TrimSpace(hostsText) != "" {
		var items []map[string]json.RawMessage
		if json.Unmarshal([]byte(hostsText), &items) == nil {
			for _, obj := range items {
				var id string
				if idRaw, ok := obj["id"]; !ok || json.Unmarshal(idRaw, &id) != nil || id != backend {
					continue
				}
				if dhRaw, ok := obj["defaultHarness"]; ok && !isJSONNull(dhRaw) {
					out.HasRawEntries = true
					var dh string
					if json.Unmarshal(dhRaw, &dh) == nil {
						dh = strings.TrimSpace(dh)
						if out.DefaultHarness == nil && sessionproto.ValidHarness(dh) {
							val := dh
							out.DefaultHarness = &val
						}
					}
				}
				if atRaw, ok := obj["autoTitle"]; ok && !isJSONNull(atRaw) {
					out.HasRawEntries = true
					var at bool
					if json.Unmarshal(atRaw, &at) == nil && out.AutoTitle == nil {
						b := at
						out.AutoTitle = &b
					}
				}
				break
			}
		}
	}
	if remoteCwd != "" {
		if clean, ok := sessionproto.NormalizeDefaultCwd(remoteCwd); ok && clean != "" {
			if clean != strings.TrimRight(remoteHome, "/") {
				out.DefaultCwd = &clean
			}
			out.HasRawEntries = true
		}
	}
	return out
}

// ClearLegacyHostSettings 从本地 zeta.json 清理该主机的旧版 remoteClaude 条目与 v2 remoteHosts 中待上迁的 defaultHarness/autoTitle。
func (s *Settings) ClearLegacyHostSettings(backend string) error {
	prefix := backend + "/"
	entries := s.store.StringsOr(keyRemoteClaude, nil)
	if len(entries) > 0 {
		left := slices.DeleteFunc(slices.Clone(entries), func(entry string) bool {
			k, _, _ := strings.Cut(entry, "=")
			return strings.HasPrefix(k, prefix)
		})
		if len(left) == 0 {
			if err := s.store.Delete(keyRemoteClaude); err != nil {
				return err
			}
		} else if len(left) != len(entries) {
			if err := s.store.SetStrings(keyRemoteClaude, left); err != nil {
				return err
			}
		}
	}
	if hostsText := s.store.StringOr(keyHosts, ""); strings.TrimSpace(hostsText) != "" {
		var items []map[string]json.RawMessage
		if json.Unmarshal([]byte(hostsText), &items) == nil {
			changed := false
			for _, obj := range items {
				var id string
				if idRaw, ok := obj["id"]; !ok || json.Unmarshal(idRaw, &id) != nil || id != backend {
					continue
				}
				if _, ok := obj["defaultHarness"]; ok {
					delete(obj, "defaultHarness")
					changed = true
				}
				if _, ok := obj["autoTitle"]; ok {
					delete(obj, "autoTitle")
					changed = true
				}
				break
			}
			if changed {
				encoded, err := marshal(items)
				if err != nil {
					return err
				}
				if err := s.store.SetString(keyHosts, string(encoded)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// SetLegacyHostSettingsRaw 供兼容与迁移测试写入旧版单设备配置条目。
func (s *Settings) SetLegacyHostSettingsRaw(entries []string) error {
	return s.store.SetStrings(keyRemoteClaude, entries)
}

// LegacyHostSettingsRaw 读取本地 zeta.json 尚未清理的旧版单设备配置条目。
func (s *Settings) LegacyHostSettingsRaw() []string {
	return s.store.StringsOr(keyRemoteClaude, nil)
}
