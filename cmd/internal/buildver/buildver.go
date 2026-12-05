// Package buildver 为本仓命令行工具解析版本信息。
package buildver

import (
	"runtime/debug"
	"strings"
)

// Resolve 返回命令打印的版本：构建时经 -ldflags 注入的优先；否则从构建信息里按当前包路径
// 匹配所属模块（兼容 go install …@版本 作为主模块编出，以及作为别的模块的 tool/依赖编出），
// 都没有时返回 "dev"。
func Resolve(injected string) string {
	if injected != "" {
		return injected
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	return resolveInfo(info)
}

func resolveInfo(info *debug.BuildInfo) string {
	var best *debug.Module
	mods := make([]*debug.Module, 0, 1+len(info.Deps))
	mods = append(mods, &info.Main)
	mods = append(mods, info.Deps...)
	for _, m := range mods {
		if m == nil || m.Path == "" {
			continue
		}
		if info.Path != m.Path && !strings.HasPrefix(info.Path, m.Path+"/") {
			continue
		}
		if best == nil || len(m.Path) > len(best.Path) {
			best = m
		}
	}
	if best == nil {
		return "dev"
	}
	if best.Replace != nil {
		best = best.Replace
	}
	if best.Version != "" && best.Version != "(devel)" {
		return best.Version
	}
	return "dev"
}
