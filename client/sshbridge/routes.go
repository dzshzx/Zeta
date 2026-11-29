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

// routes 是方法表；写成字面量，方法名重复时编译不过。
var routes = map[string]route{
	"start": {run: (*server).start},
	"stdin": {run: (*server).stdin},
	"ack": {run: func(s *server, r request) {
		if p := s.proc(r.P); p != nil {
			p.ack(r.Stream, r.N)
		}
	}},
	"close": {run: func(s *server, r request) {
		if p := s.proc(r.P); p != nil {
			p.close()
		}
	}},
	"answer": {run: (*server).answer},

	"probe":            {async: true, run: (*server).probe},
	"parse_key":        {async: true, run: (*server).parseKey},
	"parse_ssh_config": {async: true, run: (*server).parseSSHConfig},
	"probe_candidates": {async: true, run: (*server).probeCandidates},
	"drop_key":         {async: true, run: func(s *server, r request) { s.dropKey(r.Key) }},
	"retain":           {async: true, run: func(s *server, r request) { s.links.Retain(r.IDs) }},
	"drop_all":         {async: true, run: func(s *server, _ request) { s.links.DropAll() }},
}

// RegisteredMethods 返回所有已注册的 zeta-ssh 协议方法名（按字典序排序），供契约测试与文档校验使用。
func RegisteredMethods() []string {
	return slices.Sorted(maps.Keys(routes))
}
