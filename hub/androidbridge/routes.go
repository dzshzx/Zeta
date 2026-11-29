package androidbridge

import (
	"maps"
	"slices"
)

// route 描述一条 zeta-hub 管道协议方法：async 为真时在独立 goroutine（带 recover 保护）中执行，
// 否则在读循环主线程中带 recover 保护同步执行。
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
	// 必须在读循环上同步处理：answer 解锁等待反向回调的 goroutine，shutdown 立即停止读循环。
	register("answer", false, (*server).answer)
	register("shutdown", false, (*server).handleShutdown)

	// 其余请求在带 recover 保护的独立 goroutine 中并发执行，避免任何阻塞操作卡住反向回调读取。
	register("init", true, (*server).handleInit)
	register("call", true, (*server).handleCall)
	register("drop_all", true, (*server).handleDropAll)
	register("drop_key", true, (*server).handleDropKey)
	register("parse_key", true, (*server).handleParseKey)
	register("parse_ssh_config", true, (*server).handleParseSSHConfig)
	register("probe_candidates", true, (*server).handleProbeCandidates)
	register("set_lang", true, (*server).handleSetLang)
}
