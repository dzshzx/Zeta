package sshbridge

import (
	"maps"
	"slices"
)

// route 描述一条 zeta-ssh 协议方法：async 为真时在独立 goroutine（带 recover 保护）中执行，
// 否则在读请求主循环上带 recover 保护同步执行。
type route struct {
	async bool
	run   func(s *server, r request)
}

var routes = map[string]route{}

func register(name string, async bool, fn func(s *server, r request)) {
	if _, dup := routes[name]; dup {
		panic("sshbridge: method registered twice: " + name)
	}
	routes[name] = route{async: async, run: fn}
}

// RegisteredMethods 返回所有已注册的 zeta-ssh 协议方法名（按字典序排序），供契约测试与文档校验使用。
func RegisteredMethods() []string {
	return slices.Sorted(maps.Keys(routes))
}

func init() {
	register("start", false, func(s *server, r request) { s.start(r) })
	register("stdin", false, func(s *server, r request) { s.stdin(r) })
	register("ack", false, func(s *server, r request) {
		if p := s.proc(r.P); p != nil {
			p.ack(r.Stream, r.N)
		}
	})
	register("close", false, func(s *server, r request) {
		if p := s.proc(r.P); p != nil {
			p.close()
		}
	})
	register("answer", false, func(s *server, r request) { s.answer(r) })

	register("probe", true, func(s *server, r request) { s.probe(r) })
	register("parse_key", true, func(s *server, r request) { s.parseKey(r) })
	register("parse_ssh_config", true, func(s *server, r request) { s.parseSSHConfig(r) })
	register("probe_candidates", true, func(s *server, r request) { s.probeCandidates(r) })
	register("drop_key", true, func(s *server, r request) { s.dropKey(r.Key) })
	register("retain", true, func(s *server, r request) { s.links.Retain(r.IDs) })
	register("drop_all", true, func(s *server, _ request) { s.links.DropAll() })
}
