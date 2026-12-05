package main

import "github.com/dzshzx/Zeta/cmd/internal/buildver"

// version 可在构建时经 -ldflags "-X main.version=…" 注入；没注入时取构建信息里所属模块的版本。
var version = ""

// buildVersion 是 agent-usage version 打印的版本：注入的优先；否则取构建信息里所属模块的版本；都没有时是 dev。
func buildVersion(injected string) string {
	return buildver.Resolve(injected)
}
