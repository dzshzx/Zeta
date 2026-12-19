package acctrpc

import (
	"sync"

	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/coreapi"
)

// LoginSource 是一种工具的登录：Last 报最近一次收尾记下了新号的登录，还没有过时 ID 为空。
type LoginSource struct {
	Harness string
	Last    func() clilogin.Saved
}

// LoginPush 是推给订阅了 accounts.watch 的客户端的一行：这种工具最近一次收尾记下了新号的登录，id 同 accounts.login_start
// 结果里的 id。客户端看到自己开始的那次登录在这里，就知道登录已经完成，不必等用户贴码。
type LoginPush struct {
	Type    string         `json:"type"`
	Harness string         `json:"harness"`
	Login   clilogin.Saved `json:"login"`
}

// LoginWatch 管账号的订阅（accounts.watch）：一次订阅管这台主机上的全部工具。
type LoginWatch struct {
	sources []LoginSource

	sendMu  sync.Mutex // 读最近一次登录到发出去之间不让别的推送插进来，客户端最后收到的总是最新的
	mu      sync.Mutex
	clients map[*core.Client]bool
}

func NewLoginWatch(sources []LoginSource) *LoginWatch {
	return &LoginWatch{sources: sources, clients: map[*core.Client]bool{}}
}

// Watch 让客户端 c 订阅或退订。订阅时先补推各工具最近一次登录：登录在客户端断线期间完成时，重连后靠它收尾。
func (w *LoginWatch) Watch(c *core.Client, on bool) {
	if !on {
		w.Gone(c)
		return
	}
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	w.mu.Lock()
	w.clients[c] = true
	w.mu.Unlock()
	for _, s := range w.sources {
		if p, ok := s.push(); ok {
			_ = c.Send(p)
		}
	}
}

func (w *LoginWatch) Gone(c *core.Client) {
	w.mu.Lock()
	delete(w.clients, c)
	w.mu.Unlock()
}

// Saved 在 harness 的登录收尾记下新号后调，推给全部订阅者。
func (w *LoginWatch) Saved(harness string) {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	w.mu.Lock()
	targets := make([]*core.Client, 0, len(w.clients))
	for c := range w.clients {
		targets = append(targets, c)
	}
	w.mu.Unlock()
	if len(targets) == 0 {
		return
	}
	for _, s := range w.sources {
		if s.Harness != harness {
			continue
		}
		if p, ok := s.push(); ok {
			_ = core.SendAll(targets, p)
		}
	}
}

func (s LoginSource) push() (LoginPush, bool) {
	last := s.Last()
	return LoginPush{Type: coreapi.LoginSavedPush, Harness: s.Harness, Login: last}, last.ID != ""
}
