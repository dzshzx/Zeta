package main

import (
	"bytes"
	"encoding/json"
	"log"
	"sync"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/core"
)

// quotaWatch 管额度的订阅（quota.watch）：按 harness（claude / agy）分桶维护订阅者与最近一次推送，
// 订阅时先推一份在用账号的额度（在用中转时不带额度、带中转名，在用的登录已经结束时不带额度、loginEnded 为真），之后存了新数或换了号且内容变化时推给对应引擎的订阅客户端。
type quotaWatch struct {
	buckets map[string]*quotaBucket // 工具名 → 桶，每种工具（harnesses）一个
}

type quotaBucket struct {
	harness string
	read    func() (quotaPush, error)

	// syncMu 串行化读取磁盘与更新 last，防止并发 changedFor/watchFor 乱序覆写 last 或漏推；锁序恒为 syncMu -> mu。
	syncMu  sync.Mutex
	mu      sync.Mutex
	clients map[*core.Client]bool
	last    []byte
}

// quotaPush 是推给订阅的客户端的一行。
type quotaPush struct {
	Type     string             `json:"type"`    // quota.snapshot
	Harness  string             `json:"harness"` // claude | agy
	Snapshot *accounts.Snapshot `json:"snapshot"`
	// Relay 是在用的中转名；在用中转时没有订阅额度，Snapshot 为 nil，客户端不显示额度。在用账号时为空。
	Relay string `json:"relay"`
	// LoginEnded：在用的登录已经结束（Claude Code 把续期令牌清空了），Snapshot 为 nil，客户端只说「登录已失效」。
	LoginEnded bool `json:"loginEnded"`
}

func newQuotaWatch(e *env) *quotaWatch {
	w := &quotaWatch{buckets: map[string]*quotaBucket{}}
	for _, h := range harnesses {
		w.buckets[h.Name()] = newQuotaBucket(h.quota(e))
	}
	return w
}

func newQuotaBucket(b quotaBackend) *quotaBucket {
	return &quotaBucket{
		harness: b.harness,
		clients: map[*core.Client]bool{},
		read: func() (quotaPush, error) {
			push := quotaPush{Type: "quota.snapshot", Harness: b.harness}
			if push.Relay = b.currentRelay(); push.Relay != "" {
				return push, nil
			}
			if push.LoginEnded = b.isLoginEnded(); push.LoginEnded {
				return push, nil
			}
			var err error
			push.Snapshot, err = b.store.Get()
			return push, err
		},
	}
}

func (w *quotaWatch) bucket(harness string) *quotaBucket {
	return w.buckets[harnessFor(harness).Name()]
}

func (b *quotaBucket) current() (quotaPush, []byte) {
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

// watchFor：客户端 c 订阅或退订指定 harness 的额度推送。
func (w *quotaWatch) watchFor(c *core.Client, harness string, on bool) {
	b := w.bucket(harness)
	if !on {
		b.gone(c)
		return
	}
	b.syncMu.Lock()
	b.mu.Lock()
	b.clients[c] = true
	b.mu.Unlock()
	_, encoded := b.current()
	if len(encoded) > 0 {
		b.mu.Lock()
		b.last = encoded
		b.mu.Unlock()
	}
	b.syncMu.Unlock()
	if len(encoded) > 0 {
		_ = c.Send(json.RawMessage(encoded))
	}
}

func (b *quotaBucket) gone(c *core.Client) {
	b.mu.Lock()
	delete(b.clients, c)
	b.mu.Unlock()
}

func (w *quotaWatch) gone(c *core.Client) {
	for _, b := range w.buckets {
		b.gone(c)
	}
}

// changedFor：指定 harness 存额度或换号之后调，和上次推的一样时不推。
func (w *quotaWatch) changedFor(harness string) {
	b := w.bucket(harness)
	b.syncMu.Lock()
	b.mu.Lock()
	if len(b.clients) == 0 {
		b.mu.Unlock()
		b.syncMu.Unlock()
		return
	}
	b.mu.Unlock()
	_, encoded := b.current()
	if len(encoded) == 0 {
		b.syncMu.Unlock()
		return
	}
	b.mu.Lock()
	if bytes.Equal(encoded, b.last) {
		b.mu.Unlock()
		b.syncMu.Unlock()
		return
	}
	b.last = encoded
	clients := make([]*core.Client, 0, len(b.clients))
	for c := range b.clients {
		clients = append(clients, c)
	}
	b.mu.Unlock()
	b.syncMu.Unlock()
	_ = core.SendAll(clients, json.RawMessage(encoded))
}
