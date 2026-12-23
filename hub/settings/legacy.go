package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	// SchemaVersion 是中枢设置文件（zeta.json）当前支持的架构版本号。
	SchemaVersion = 2

	keySchemaVersion = "schemaVersion"
)

var (
	// ErrCorruptSettings 表示设置文件损坏、截断、为 null 或内部结构非法（fail-closed，不修改原文件）。
	ErrCorruptSettings = errors.New("设置文件损坏或格式非法")
	// ErrUnsupportedSchema 表示设置文件架构版本高于当前支持版本（fail-closed，不修改原文件）。
	ErrUnsupportedSchema = errors.New("设置文件架构版本高于当前支持版本")
)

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

// LegacyHostSettings 读取本地 zeta.json 残留的旧版主机级设置（remoteHosts 中的 defaultHarness/autoTitle 与 host.DefaultCwd）。
func (s *Settings) LegacyHostSettings(backend, remoteCwd, remoteHome string) LegacyHostSettings {
	var out LegacyHostSettings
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

// ClearLegacyHostSettings 从本地 zeta.json 清理该主机在 remoteHosts 中待上迁的 defaultHarness/autoTitle。
func (s *Settings) ClearLegacyHostSettings(backend string) error {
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
