package fsutil

import (
	"slices"
	"strings"
)

// ReplaceEnv 按 KEY= 前缀（大小写精确匹配）移除 base 中将被 overrides 覆盖的环境变量，并在末尾追加 overrides。
func ReplaceEnv(base []string, overrides ...string) []string {
	if len(overrides) == 0 {
		return slices.Clone(base)
	}
	keys := make(map[string]struct{}, len(overrides))
	for _, kv := range overrides {
		if k, _, ok := strings.Cut(kv, "="); ok && k != "" {
			keys[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok {
			if _, drop := keys[k]; drop {
				continue
			}
		}
		out = append(out, kv)
	}
	return append(out, overrides...)
}
