package acctrpc

import (
	"bytes"
	"encoding/json"
	"log"
	"sync"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/core"
)

// QuotaWatch 管额度的订阅（quota.watch）：按 harness 分桶维护订阅者与最近一次推送。
type QuotaWatch struct {
	buckets map[string]*quotaBucket
	resolve func(string) string
}

type quotaBucket struct {
	harness string
	read    func() (QuotaPush, error)

	syncMu  sync.Mutex
	mu      sync.Mutex
	clients map[*core.Client]bool
	last    []byte
}

// QuotaPush 是推给订阅的客户端的一行。Login 是最近一次收尾记下了新号的登录（id 同 accounts.login_start
// 结果里的 id），还没有过时省略：客户端看到自己开始的那次登录在这里，就知道登录已经完成，不必等用户贴码。
type QuotaPush struct {
	Type       string             `json:"type"`
	Harness    string             `json:"harness"`
	Snapshot   *accounts.Snapshot `json:"snapshot"`
	Relay      string             `json:"relay"`
	LoginEnded bool               `json:"loginEnded"`
	Login      *clilogin.Saved    `json:"login,omitempty"`
}

// NewQuotaWatch 为各引擎构造额度推送监听器；resolve 将输入 harness 名规范化为桶键。
func NewQuotaWatch(backends []QuotaBackend, resolve func(string) string) *QuotaWatch {
	w := &QuotaWatch{buckets: map[string]*quotaBucket{}, resolve: resolve}
	for _, b := range backends {
		w.buckets[b.Harness] = newQuotaBucket(b)
	}
	return w
}

func newQuotaBucket(b QuotaBackend) *quotaBucket {
	return &quotaBucket{
		harness: b.Harness,
		clients: map[*core.Client]bool{},
		read: func() (QuotaPush, error) {
			push := QuotaPush{Type: "quota.snapshot", Harness: b.Harness}
			if b.LastLogin != nil {
				if s := b.LastLogin(); s.ID != "" {
					push.Login = &s
				}
			}
			if push.Relay = b.CurrentRelay(); push.Relay != "" {
				return push, nil
			}
			if push.LoginEnded = b.isLoginEnded(); push.LoginEnded {
				return push, nil
			}
			var err error
			push.Snapshot, err = b.Store.Get()
			return push, err
		},
	}
}

func (w *QuotaWatch) bucket(harness string) *quotaBucket {
	name := harness
	if w.resolve != nil {
		name = w.resolve(harness)
	}
	return w.buckets[name]
}

func (b *quotaBucket) current() (QuotaPush, []byte) {
	push, err := b.read()
	if err != nil {
		log.Print("读额度（"+b.harness+"）：", err)
	}
	encoded, err := json.Marshal(push)
	if err != nil {
		log.Print("编码额度（"+b.harness+"）：", err)
		return push, nil
	}
	return push, encoded
}

// Snapshot 读取指定 harness 当前应推送的额度快照。
func (w *QuotaWatch) Snapshot(harness string) QuotaPush {
	b := w.bucket(harness)
	if b == nil {
		return QuotaPush{}
	}
	push, _ := b.current()
	return push
}

// WatchFor：客户端 c 订阅或退订指定 harness 的额度推送。
func (w *QuotaWatch) WatchFor(c *core.Client, harness string, on bool) {
	b := w.bucket(harness)
	if b == nil {
		return
	}
	if !on {
		b.gone(c)
		return
	}
	b.syncMu.Lock()
	defer b.syncMu.Unlock()
	b.mu.Lock()
	b.clients[c] = true
	b.mu.Unlock()
	_, encoded := b.current()
	if len(encoded) > 0 {
		b.mu.Lock()
		b.last = encoded
		b.mu.Unlock()
		_ = c.Send(json.RawMessage(encoded))
	}
}

func (b *quotaBucket) gone(c *core.Client) {
	b.mu.Lock()
	delete(b.clients, c)
	b.mu.Unlock()
}

func (w *QuotaWatch) Gone(c *core.Client) {
	for _, b := range w.buckets {
		b.gone(c)
	}
}

// ChangedFor：指定 harness 存额度或换号之后调，和上次推的一样时不推。
func (w *QuotaWatch) ChangedFor(harness string) {
	b := w.bucket(harness)
	if b == nil {
		return
	}
	b.syncMu.Lock()
	defer b.syncMu.Unlock()
	b.mu.Lock()
	if len(b.clients) == 0 {
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	_, encoded := b.current()
	if len(encoded) == 0 {
		return
	}
	b.mu.Lock()
	if bytes.Equal(encoded, b.last) {
		b.mu.Unlock()
		return
	}
	b.last = encoded
	clients := make([]*core.Client, 0, len(b.clients))
	for c := range b.clients {
		clients = append(clients, c)
	}
	b.mu.Unlock()
	_ = core.SendAll(clients, json.RawMessage(encoded))
}
