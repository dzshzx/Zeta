package acctrpc

import (
	"bytes"
	"encoding/json"
	"log"
	"sync"

	"github.com/dzshzx/Zeta/helper/accounts"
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

// QuotaPush 是推给订阅的客户端的一行。
type QuotaPush struct {
	Type       string             `json:"type"`
	Harness    string             `json:"harness"`
	Snapshot   *accounts.Snapshot `json:"snapshot"`
	Relay      string             `json:"relay"`
	LoginEnded bool               `json:"loginEnded"`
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

// current 读出此刻该推的一行；编码失败时为空。
func (b *quotaBucket) current() []byte {
	push, err := b.read()
	if err != nil {
		log.Print("读额度（"+b.harness+"）：", err)
	}
	encoded, err := json.Marshal(push)
	if err != nil {
		log.Print("编码额度（"+b.harness+"）：", err)
		return nil
	}
	return encoded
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
	b.push(c)
}

// push 把此刻的一份推给全部订阅者，和上次推的一样时只推给刚订阅的 joined（可以是 nil）。调用方拿着 syncMu。
func (b *quotaBucket) push(joined *core.Client) {
	encoded := b.current()
	if len(encoded) == 0 {
		return
	}
	var targets []*core.Client
	b.mu.Lock()
	if !bytes.Equal(encoded, b.last) {
		b.last = encoded
		for c := range b.clients {
			targets = append(targets, c)
		}
	} else if joined != nil {
		targets = []*core.Client{joined}
	}
	b.mu.Unlock()
	if len(targets) > 0 {
		_ = core.SendAll(targets, json.RawMessage(encoded))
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
	watched := len(b.clients) > 0
	b.mu.Unlock()
	if !watched {
		return
	}
	b.push(nil)
}
