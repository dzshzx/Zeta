package androidbridge

import (
	"maps"
	"slices"
)

type route struct {
	async bool
	run   func(s *server, r request)
}

var routes = map[string]route{}

func register(name string, async bool, fn func(s *server, r request)) {
	if _, dup := routes[name]; dup {
		panic("androidbridge: method registered twice: " + name)
	}
	routes[name] = route{async: async, run: fn}
}

// RegisteredMethods 返回所有已注册的 zeta-hub 管道方法名（按字典序排序），供契约测试校验。
func RegisteredMethods() []string {
	return slices.Sorted(maps.Keys(routes))
}

func init() {
	register("answer", false, (*server).answer)
	register("shutdown", false, (*server).handleShutdown)

	register("init", true, (*server).handleInit)
	register("call", true, (*server).handleCall)
	register("drop_all", true, (*server).handleDropAll)
	register("drop_key", true, (*server).handleDropKey)
	register("parse_key", true, (*server).handleParseKey)
	register("parse_ssh_config", true, (*server).handleParseSSHConfig)
	register("probe_candidates", true, (*server).handleProbeCandidates)
	register("set_lang", true, (*server).handleSetLang)
}
