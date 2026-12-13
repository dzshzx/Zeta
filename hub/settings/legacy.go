package settings

import (
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// LegacyHostSettings 是旧版客户端曾存在本地 zeta.json 里的单台主机设置，
// 仅在首次连上新版核心时用于一次性无损上迁到核心，迁移完成后从本地清除。
type LegacyHostSettings struct {
	DefaultHarness     *string
	AutoTitle          *bool
	AutoCompactPercent *int
	DefaultCwd         *string
	HasRawEntries      bool
}

// Empty 报告这台主机在本地是否没有任何待迁出的旧配置项。
func (l LegacyHostSettings) Empty() bool {
	return l.DefaultHarness == nil &&
		l.AutoTitle == nil &&
		l.AutoCompactPercent == nil &&
		l.DefaultCwd == nil
}

// Patch 转为带 IfUnset 的核心设置补丁，避免覆盖核心里已由其他客户端设好的值。
func (l LegacyHostSettings) Patch() sessionproto.CoreSettingsPatch {
	return sessionproto.CoreSettingsPatch{
		DefaultHarness:     l.DefaultHarness,
		AutoTitle:          l.AutoTitle,
		AutoCompactPercent: l.AutoCompactPercent,
		DefaultCwd:         l.DefaultCwd,
		IfUnset:            true,
	}
}

// LegacyHostSettings 读取本地 zeta.json 残留的旧版主机级设置（remoteClaude 与 localCwd / host.DefaultCwd）。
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
		case "autoCompactPercent":
			if v == "default" {
				zero := 0
				out.AutoCompactPercent = &zero
			} else if n, err := strconv.Atoi(v); err == nil && n >= sessionproto.MinCompactPercent && n <= sessionproto.MaxCompactPercent {
				out.AutoCompactPercent = &n
			}
		}
	}
	if backend == Local {
		if cwd := strings.TrimSpace(s.store.StringOr(keyLocalCwd, "")); cwd != "" {
			if clean, ok := sessionproto.NormalizeDefaultCwd(cwd); ok && clean != "" {
				out.DefaultCwd = &clean
			}
			out.HasRawEntries = true
		}
	} else if remoteCwd != "" {
		if clean, ok := sessionproto.NormalizeDefaultCwd(remoteCwd); ok && clean != "" {
			if clean != strings.TrimRight(remoteHome, "/") {
				out.DefaultCwd = &clean
			}
			out.HasRawEntries = true
		}
	}
	return out
}

// ClearLegacyHostSettings 从本地 zeta.json 清理该主机的旧版 remoteClaude 条目与本机 localCwd 键。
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
	if backend == Local && s.store.StringOr(keyLocalCwd, "") != "" {
		return s.store.Delete(keyLocalCwd)
	}
	return nil
}
